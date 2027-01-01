import { compareMessages, mergeMembers, mergeShares, MESSAGE_PAGE_SIZE, prependHistory } from '../utils/communityData';
import { BoundedMediaCache } from '../utils/lruCache';
import { onAppEvent, type AppEventMap, type AppEventName } from '../wails/events';
import * as AppAPI from '../../../bindings/gamevault/app';
import * as CommunityAPI from '../../../bindings/gamevault/communityapi';
import { playMessageSound, formatNotificationBody } from '../utils/notifySound';
import type {
  CommunityStatus,
  RoomSummary,
  RoomMember,
  CommunityMessage,
  CommunityDM,
  DMConversation,
  ShareDTO,
  IndexProgressEvent,
  IndexTaskDTO,
  UploadSessionDTO,
  ChatFileStatusDTO,
  ChatFileIndexProgressEvent,
  PinnedMessageDTO
} from '../types/community';

const MAX_LIVE_MESSAGES = 400;

class CommunityStore {
  status = $state<CommunityStatus>({
    enabled: true,
    state: 'disconnected',
    signalUrl: '',
    peerId: '',
    nickname: '',
    avatarHash: '',
    turnEnabled: false,
    publicDir: false,
    connectedPeers: 0,
    totalUnread: 0
  });
  rooms = $state<RoomSummary[]>([]);
  dmConversations = $state<DMConversation[]>([]);
  activeMode = $state<'room' | 'dm'>('room');
  activeRoomId = $state<string>('');
  activeDmPeerId = $state<string>('');
  activeRoomTab = $state<'chat' | 'shares' | 'members' | 'activity' | 'manage'>('chat');

  roomMessages = $state<CommunityMessage[]>([]);
  dmMessages = $state<CommunityDM[]>([]);
  pinnedMessages = $state<PinnedMessageDTO[]>([]);
  unreadBoundaryMsgId = $state<string | null>(null);
  roomMembers = $state<RoomMember[]>([]);
  roomShares = $state<ShareDTO[]>([]);
  allShares = $state<ShareDTO[]>([]);
  publications = $state<ShareDTO[]>([]);
  qualityRevision = $state(0);
  allMembers = $state<RoomMember[]>([]);
  indexTasks = $state<IndexTaskDTO[]>([]);
  roomUploads = $state<UploadSessionDTO[]>([]);
  indexProgress = $state<IndexProgressEvent | null>(null);
  chatFileStatuses = $state<Record<string, ChatFileStatusDTO>>({});
  chatFileIndexing = $state<ChatFileIndexProgressEvent | null>(null);
  mediaCache = $state<Record<string, string>>({});
  isViewVisible = $state(false);
  muteNotifySound = $state(false);
  muteDesktopNotify = $state(false);
  notificationSettings = $state({
    enabled: true,
    downloadComplete: true,
    directMessages: true,
    roomMentions: true,
    roomAllMessages: false,
    sound: true,
    onlyWhenInactive: false,
    configured: true
  });

  private initialized = false;
  private unsubs: (() => void)[] = [];
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryAttempts = 0;
  private mediaLRU = new BoundedMediaCache(120, 32 * 1024 * 1024);
  private inFlightMedia = new Map<string, Promise<string>>();

  applyNotificationSettings(c?: { muteNotifySound?: boolean; muteDesktopNotify?: boolean }) {
    if (!c) return;
    this.muteNotifySound = Boolean(c.muteNotifySound);
    this.muteDesktopNotify = Boolean(c.muteDesktopNotify);
  }

  applyGlobalNotificationSettings(n?: {
    enabled?: boolean;
    downloadComplete?: boolean;
    directMessages?: boolean;
    roomMentions?: boolean;
    roomAllMessages?: boolean;
    sound?: boolean;
    onlyWhenInactive?: boolean;
    configured?: boolean;
  }) {
    if (!n) return;
    this.notificationSettings = {
      enabled: n.enabled !== undefined ? Boolean(n.enabled) : this.notificationSettings.enabled,
      downloadComplete:
        n.downloadComplete !== undefined
          ? Boolean(n.downloadComplete)
          : this.notificationSettings.downloadComplete,
      directMessages:
        n.directMessages !== undefined
          ? Boolean(n.directMessages)
          : this.notificationSettings.directMessages,
      roomMentions:
        n.roomMentions !== undefined
          ? Boolean(n.roomMentions)
          : this.notificationSettings.roomMentions,
      roomAllMessages:
        n.roomAllMessages !== undefined
          ? Boolean(n.roomAllMessages)
          : this.notificationSettings.roomAllMessages,
      sound: n.sound !== undefined ? Boolean(n.sound) : this.notificationSettings.sound,
      onlyWhenInactive:
        n.onlyWhenInactive !== undefined
          ? Boolean(n.onlyWhenInactive)
          : this.notificationSettings.onlyWhenInactive,
      configured: true
    };
    this.muteNotifySound = !this.notificationSettings.sound;
    this.muteDesktopNotify = !this.notificationSettings.enabled;
  }

  get activeIndexingCount(): number {
    return this.indexTasks.filter((t) => t.status === 'indexing').length;
  }

  get activeUploadsCount(): number {
    return this.roomUploads.filter((u) => u.active).length;
  }

  get activeActivityCount(): number {
    return this.activeIndexingCount + this.activeUploadsCount;
  }

  get totalUnread(): number {
    const r = this.rooms.reduce((sum, item) => sum + (item.unreadCount || 0), 0);
    const d = this.dmConversations.reduce((sum, item) => sum + (item.unreadCount || 0), 0);
    return r + d;
  }

  get activeRoom(): RoomSummary | null {
    return this.rooms.find((r) => r.roomId === this.activeRoomId) ?? null;
  }

  get activeDM(): DMConversation | null {
    return this.dmConversations.find((c) => c.peerId === this.activeDmPeerId) ?? null;
  }

  async init() {
    if (this.initialized) {
      if (!this.status.peerId) {
        void this.refreshAll();
      }
      return;
    }
    this.initialized = true;

    const sub = <K extends AppEventName>(name: K, fn: (data: AppEventMap[K]) => void) => {
      const u = onAppEvent(name, fn);
      if (typeof u === 'function') this.unsubs.push(u);
    };

    sub('settings:updated', (updated: any) => {
      if (updated?.notifications) {
        this.applyGlobalNotificationSettings(updated.notifications);
      } else if (updated?.community) {
        this.applyNotificationSettings(updated.community);
      }
    });
    void AppAPI.GetSettings?.()
      .then((s: any) => {
        if (s?.notifications) this.applyGlobalNotificationSettings(s.notifications);
        else if (s?.community) this.applyNotificationSettings(s.community);
      })
      .catch(() => {});

    sub('community:quality:updated', () => { this.qualityRevision++; });
    sub('community:ready', () => {
      this.resetRetry();
      void this.refreshAll();
    });
    sub('community:state', (st: CommunityStatus) => {
      const wasEmpty = !this.status.peerId;
      if (st) this.status = st;
      if (wasEmpty && st?.peerId) {
        this.resetRetry();
        void this.refreshRooms();
        void this.refreshDMConversations();
      }
    });
    sub('community:room:updated', () => {
      this.refreshRooms();
      if (this.activeRoomId) {
        this.refreshMembers(this.activeRoomId);
      }
    });
    sub('community:peers:updated', () => {
      this.refreshRooms();
      this.refreshDMConversations();
      if (this.activeRoomId) {
        this.refreshMembers(this.activeRoomId);
        this.refreshShares(this.activeRoomId);
      }
      if (this.activeMode === 'dm') {
        void this.refreshCrossRoomData();
      }
    });
    sub('community:message', (msg: CommunityMessage) => {
      if (this.activeMode === 'room' && msg.roomId === this.activeRoomId) {
        if (!this.roomMessages.some((m) => m.msgId === msg.msgId)) {
          const next = [...this.roomMessages, msg].sort(compareMessages);
          this.roomMessages =
            next.length > MAX_LIVE_MESSAGES ? next.slice(next.length - MAX_LIVE_MESSAGES) : next;
        }
        CommunityAPI.MarkRoomRead(msg.roomId).catch(() => {});
      } else {
        this.refreshRooms();
      }
    });
    sub('community:dm', (dm: CommunityDM) => {
      if (this.activeMode === 'dm' && dm.peerId === this.activeDmPeerId) {
        if (!this.dmMessages.some((m) => m.msgId === dm.msgId)) {
          const next = [...this.dmMessages, dm];
          this.dmMessages =
            next.length > MAX_LIVE_MESSAGES ? next.slice(next.length - MAX_LIVE_MESSAGES) : next;
        }
      }
      this.refreshDMConversations();
    });
    sub('community:dm:status', (evt: { msgId: string; status: any }) => {
      this.dmMessages = this.dmMessages.map((m) =>
        m.msgId === evt.msgId ? { ...m, deliveryStatus: evt.status } : m
      );
    });
    sub('community:shares:updated', (roomId: string) => {
      if (roomId === this.activeRoomId || !roomId) {
        if (this.activeRoomId) this.refreshShares(this.activeRoomId);
      }
      if (this.activeMode === 'dm') {
        void this.refreshCrossRoomData();
      }
    });
    sub('community:index:progress', (evt: IndexProgressEvent) => {
      this.indexProgress = evt.done ? null : evt;
    });
    sub('community:chatfile:indexing', (evt: ChatFileIndexProgressEvent) => {
      this.chatFileIndexing = evt?.done ? null : evt;
    });
    sub('community:chatfile:updated', (fileId: string) => {
      if (fileId) {
        void this.refreshChatFileStatuses([fileId]);
      }
    });
    sub('community:index:tasks', (roomId: string) => {
      if (this.activeRoomId && (roomId === this.activeRoomId || !roomId)) {
        this.refreshIndexTasks(this.activeRoomId);
      }
    });
    sub('community:uploads:updated', (roomId: string) => {
      if (this.activeRoomId && (roomId === this.activeRoomId || !roomId)) {
        this.refreshRoomUploads(this.activeRoomId);
      }
    });
    sub('community:message:deleted', (evt: { roomId: string; msgId: string }) => {
      if (evt?.roomId && evt?.msgId && evt.roomId === this.activeRoomId) {
        this.roomMessages = this.roomMessages.filter((m) => m.msgId !== evt.msgId);
      }
    });
    sub('community:message:edited', (evt: { roomId: string; msgId: string; body: string; editedAt: number }) => {
      if (!evt?.roomId || !evt?.msgId) return;
      if (evt.roomId === this.activeRoomId) {
        this.roomMessages = this.roomMessages.map((m) =>
          m.msgId === evt.msgId ? { ...m, body: evt.body, editedAt: evt.editedAt } : m
        );
        if (this.pinnedMessages.some((p) => p.msgId === evt.msgId)) {
          void this.refreshPinnedMessages(evt.roomId);
        }
      }
    });
    sub('community:dm:edited', (evt: { peerId: string; msgId: string; body: string; editedAt: number }) => {
      if (!evt?.peerId || !evt?.msgId) return;
      if (evt.peerId === this.activeDmPeerId) {
        this.dmMessages = this.dmMessages.map((m) =>
          m.msgId === evt.msgId ? { ...m, body: evt.body, editedAt: evt.editedAt } : m
        );
      }
      void this.refreshDMConversations();
    });
    sub('community:dm:deleted', (peerId: string) => {
      if (peerId && peerId === this.activeDmPeerId) {
        this.dmMessages = [];
      }
      void this.refreshDMConversations();
    });
    sub('community:pins:updated', (roomId: string) => {
      if (this.activeRoomId && (roomId === this.activeRoomId || !roomId)) {
        void this.refreshPinnedMessages(this.activeRoomId);
      }
    });
    sub('community:banned', (evt: { roomId: string }) => {
      if (evt?.roomId && evt.roomId === this.activeRoomId) {
        this.activeRoomId = '';
        this.activeRoomTab = 'chat';
        this.roomMessages = [];
        this.roomMembers = [];
        this.roomShares = [];
      }
      void this.refreshRooms();
    });
    sub('community:notify', (evt: any) => {
      if (!evt) return;
      const focused = typeof document !== 'undefined' && document.hasFocus() && !document.hidden;
      const viewingSame =
        focused &&
        this.isViewVisible &&
        ((evt.kind === 'room' &&
          this.activeMode === 'room' &&
          this.activeRoomId === evt.roomId &&
          this.activeRoomTab === 'chat') ||
          (evt.kind === 'dm' && this.activeMode === 'dm' && this.activeDmPeerId === evt.peerId));
      if (viewingSame) return;

      const cfg = this.notificationSettings;
      const mentioned = Boolean(evt.mentioned);
      let eligible = false;
      if (evt.kind === 'dm') {
        eligible = cfg.directMessages;
      } else {
        const targetRoom = this.rooms.find((r) => r.roomId === evt.roomId);
        const mode = targetRoom?.notifyMode || 'default';
        if (mode === 'muted') {
          return;
        } else if (mode === 'mentions') {
          eligible = mentioned;
        } else if (mode === 'all') {
          eligible = true;
        } else {
          eligible = (mentioned && cfg.roomMentions) || cfg.roomAllMessages;
        }
      }
      if (!eligible) return;
      if (cfg.onlyWhenInactive && focused) return;

      if (cfg.sound && !this.muteNotifySound) {
        playMessageSound(evt.kind === 'dm' ? 'dm' : 'room');
      }
      if (cfg.enabled && !this.muteDesktopNotify) {
        const sender = evt.sender || 'Участник';
        const title =
          evt.kind === 'dm'
            ? `${sender} · Личное сообщение`
            : mentioned
              ? `${sender} упомянул вас · ${evt.roomTitle || 'Комната'}`
              : `${sender} · ${evt.roomTitle || 'Комната'}`;
        const body = formatNotificationBody(evt.body || '');
        AppAPI.ShowCommunityMessageNotification?.(
          evt.msgId || '',
          evt.kind || 'room',
          evt.roomId || '',
          evt.peerId || '',
          title,
          body,
          mentioned
        )?.catch?.(() => {});
      }
    });

    await this.refreshAll();
  }

  private resetRetry() {
    if (this.retryTimer) {
      clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
    this.retryAttempts = 0;
  }

  destroy() {
    this.resetRetry();
    for (const u of this.unsubs) u();
    this.unsubs = [];
    this.inFlightMedia.clear();
    this.mediaLRU.clear();
    this.mediaCache = {};
    this.roomMessages = [];
    this.dmMessages = [];
    this.chatFileStatuses = {};
    this.initialized = false;
  }

  async refreshAll() {
    try {
      const [stRes, rmsRes, dmsRes] = await Promise.allSettled([
        CommunityAPI.GetCommunityStatus(),
        CommunityAPI.GetCommunityRooms(),
        CommunityAPI.GetDMConversations()
      ]);
      if (stRes.status === 'fulfilled' && stRes.value) {
        const st = stRes.value as CommunityStatus;
        if (st.peerId || !this.status.peerId) {
          this.status = st;
        }
      }
      if (rmsRes.status === 'fulfilled' && Array.isArray(rmsRes.value)) {
        this.rooms = rmsRes.value as RoomSummary[];
      }
      if (dmsRes.status === 'fulfilled' && Array.isArray(dmsRes.value)) {
        this.dmConversations = dmsRes.value;
      }
      if (!this.activeRoomId && this.rooms.length > 0 && this.activeMode === 'room') {
        await this.selectRoom(this.rooms[0].roomId);
      }
      if (this.rooms.length > 0) {
        void this.refreshCrossRoomData();
      }
    } catch (e) {
      console.warn('[CommunityStore] refreshAll error:', e);
    }

    if (this.status.peerId) {
      this.resetRetry();
    } else if (this.initialized && this.retryAttempts < 15 && !this.retryTimer) {
      this.retryAttempts += 1;
      this.retryTimer = setTimeout(() => {
        this.retryTimer = null;
        void this.refreshAll();
      }, 400);
    }
  }

  async refreshRooms() {
    try {
      const rms = await CommunityAPI.GetCommunityRooms();
      if (Array.isArray(rms)) this.rooms = rms as RoomSummary[];
    } catch {}
  }

  async refreshDMConversations() {
    try {
      const dms = await CommunityAPI.GetDMConversations();
      if (Array.isArray(dms)) this.dmConversations = dms;
    } catch {}
  }

  async refreshMembers(roomId: string) {
    try {
      const m = await CommunityAPI.GetRoomMembers(roomId);
      if (Array.isArray(m)) this.roomMembers = m as RoomMember[];
    } catch {}
  }

  async refreshShares(roomId: string) {
    try {
      const s = await CommunityAPI.GetRoomShares(roomId);
      if (Array.isArray(s)) this.roomShares = s as ShareDTO[];
    } catch {}
  }

  async refreshIndexTasks(roomId: string) {
    try {
      const t = await CommunityAPI.GetCommunityIndexTasks(roomId);
      if (Array.isArray(t)) this.indexTasks = t as IndexTaskDTO[];
    } catch {}
  }

  async refreshRoomUploads(roomId: string) {
    try {
      const u = await CommunityAPI.GetRoomUploadActivity(roomId);
      if (Array.isArray(u)) this.roomUploads = u;
    } catch {}
  }

  async refreshPinnedMessages(roomId: string) {
    if (!roomId) {
      this.pinnedMessages = [];
      return;
    }
    try {
      const list = await CommunityAPI.GetRoomPinnedMessages(roomId);
      if (this.activeRoomId === roomId) {
        this.pinnedMessages = Array.isArray(list) ? (list as PinnedMessageDTO[]) : [];
      }
    } catch {}
  }

  async refreshCrossRoomData() {
    const roomsSnapshot = this.rooms;
    if (roomsSnapshot.length === 0) {
      this.allShares = [];
      this.publications = [];
      this.allMembers = [];
      return;
    }
    try {
      const sharePromises = roomsSnapshot.map((r) => CommunityAPI.GetRoomShares(r.roomId) as Promise<ShareDTO[]>);
      const memberPromises = roomsSnapshot.map((r) => CommunityAPI.GetRoomMembers(r.roomId) as Promise<RoomMember[]>);
      const [shareResults, memberResults] = await Promise.all([
        Promise.allSettled(sharePromises),
        Promise.allSettled(memberPromises)
      ]);

      this.publications = shareResults.flatMap((result) =>
        result.status === 'fulfilled' && Array.isArray(result.value) ? result.value : []
      );
      this.allShares = mergeShares(shareResults);
      this.allMembers = mergeMembers(memberResults);
    } catch (e) {
      console.warn('[CommunityStore] refreshCrossRoomData error:', e);
    }
  }

  async selectRoom(roomId: string) {
    const prevUnread = this.rooms.find((r) => r.roomId === roomId)?.unreadCount ?? 0;
    this.activeMode = 'room';
    this.activeRoomId = roomId;
    this.unreadBoundaryMsgId = null;
    try {
      const [msgs, members, shares, tasks, uploads, pins] = await Promise.all([
        CommunityAPI.GetRoomMessages(roomId, 0, MESSAGE_PAGE_SIZE),
        CommunityAPI.GetRoomMembers(roomId),
        CommunityAPI.GetRoomShares(roomId),
        CommunityAPI.GetCommunityIndexTasks(roomId),
        CommunityAPI.GetRoomUploadActivity(roomId),
        CommunityAPI.GetRoomPinnedMessages(roomId).catch(() => [])
      ]);
      const loadedMsgs = Array.isArray(msgs) ? (msgs as CommunityMessage[]) : [];
      this.roomMessages = loadedMsgs;
      if (prevUnread > 0 && loadedMsgs.length > 0) {
        const selfId = this.status.peerId;
        let count = 0;
        let boundary: string | null = null;
        for (let i = loadedMsgs.length - 1; i >= 0; i--) {
          const m = loadedMsgs[i];
          if (m.kind === 'system' || (selfId && m.senderPeerId === selfId)) continue;
          boundary = m.msgId;
          count++;
          if (count >= prevUnread) break;
        }
        this.unreadBoundaryMsgId = boundary;
      }
      this.roomMembers = Array.isArray(members) ? (members as RoomMember[]) : [];
      this.roomShares = Array.isArray(shares) ? (shares as ShareDTO[]) : [];
      this.indexTasks = Array.isArray(tasks) ? (tasks as IndexTaskDTO[]) : [];
      this.roomUploads = Array.isArray(uploads) ? uploads : [];
      this.pinnedMessages = Array.isArray(pins) ? (pins as PinnedMessageDTO[]) : [];
      await CommunityAPI.MarkRoomRead(roomId);
      this.rooms = this.rooms.map((r) => (r.roomId === roomId ? { ...r, unreadCount: 0 } : r));
    } catch (e) {
      console.warn('[CommunityStore] selectRoom error:', e);
    }
  }

  async selectDM(peerId: string) {
    this.activeMode = 'dm';
    this.activeDmPeerId = peerId;
    this.unreadBoundaryMsgId = null;
    try {
      const [dms] = await Promise.all([
        CommunityAPI.GetDMMessages(peerId, 0, MESSAGE_PAGE_SIZE),
        this.refreshDMConversations(),
        this.refreshCrossRoomData()
      ]);
      this.dmMessages = Array.isArray(dms) ? (dms as CommunityDM[]) : [];
    } catch (e) {
      console.warn('[CommunityStore] selectDM error:', e);
    }
  }

  async loadOlderRoomMessages(roomId: string): Promise<boolean> {
    if (!roomId || this.roomMessages.length === 0) return false;
    const oldest = this.roomMessages[0];
    if (!oldest?.timestamp) return false;
    try {
      const older = await CommunityAPI.GetRoomMessages(roomId, oldest.timestamp, MESSAGE_PAGE_SIZE);
      if (!Array.isArray(older) || older.length === 0) return false;
      if (this.activeRoomId !== roomId) return false;
      const merged = prependHistory(this.roomMessages, older as CommunityMessage[]);
      if (merged === this.roomMessages) return false;
      this.roomMessages = merged;
      return older.length >= MESSAGE_PAGE_SIZE;
    } catch {
      return false;
    }
  }

  async loadOlderDMMessages(peerId: string): Promise<boolean> {
    if (!peerId || this.dmMessages.length === 0) return false;
    const oldest = this.dmMessages[0];
    if (!oldest?.timestamp) return false;
    try {
      const older = await CommunityAPI.GetDMMessages(peerId, oldest.timestamp, MESSAGE_PAGE_SIZE);
      if (!Array.isArray(older) || older.length === 0) return false;
      if (this.activeDmPeerId !== peerId) return false;
      const merged = prependHistory(this.dmMessages, older as CommunityDM[]);
      if (merged === this.dmMessages) return false;
      this.dmMessages = merged;
      return older.length >= MESSAGE_PAGE_SIZE;
    } catch {
      return false;
    }
  }

  async refreshChatFileStatuses(fileIds: string[]): Promise<void> {
    const clean = Array.from(new Set(fileIds.filter(Boolean)));
    if (clean.length === 0) return;
    try {
      const res = await CommunityAPI.GetChatFileStatuses(clean);
      if (res && typeof res === 'object') {
        this.chatFileStatuses = { ...this.chatFileStatuses, ...(res as Record<string, ChatFileStatusDTO>) };
      }
    } catch {}
  }

  async loadMedia(hash: string, scope?: 'room' | 'dm', targetId?: string): Promise<string> {
    if (!hash) return '';
    const cached = this.mediaLRU.get(hash);
    if (cached) return cached;

    const pending = this.inFlightMedia.get(hash);
    if (pending) return pending;

    const req = (async () => {
      try {
        const url =
          scope && targetId
            ? await CommunityAPI.GetCommunityMediaDataURLScoped(hash, scope, targetId)
            : await CommunityAPI.GetCommunityMediaDataURL(hash);
        if (url) {
          this.mediaLRU.set(hash, url);
          this.mediaCache = this.mediaLRU.snapshot();
          return url;
        }
      } catch {
      } finally {
        this.inFlightMedia.delete(hash);
      }
      return '';
    })();

    this.inFlightMedia.set(hash, req);
    return req;
  }

  peerNickname(peerId: string): string {
    if (peerId === this.status.peerId) return this.status.nickname || 'Вы';
    const member = this.roomMembers.find((m) => m.peerId === peerId);
    if (member?.nickname) return member.nickname;
    const anyMember = this.allMembers.find((m) => m.peerId === peerId);
    if (anyMember?.nickname) return anyMember.nickname;
    const conv = this.dmConversations.find((c) => c.peerId === peerId);
    if (conv?.nickname) return conv.nickname;
    return peerId.slice(0, 8);
  }

  peerAvatarHash(peerId: string): string {
    if (peerId === this.status.peerId) return this.status.avatarHash || '';
    const member = this.roomMembers.find((m) => m.peerId === peerId);
    if (member?.avatarHash) return member.avatarHash;
    const anyMember = this.allMembers.find((m) => m.peerId === peerId);
    if (anyMember?.avatarHash) return anyMember.avatarHash;
    const conv = this.dmConversations.find((c) => c.peerId === peerId);
    return conv?.avatarHash || '';
  }

  peerRole(peerId: string): 'owner' | 'moderator' | 'member' {
    return this.roomMembers.find((m) => m.peerId === peerId)?.role || 'member';
  }
}

export const communityStore = new CommunityStore();
