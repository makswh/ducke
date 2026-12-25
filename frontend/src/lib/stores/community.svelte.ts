import { EventsOn } from '../wails/runtime';
import * as AppAPI from '../../../bindings/gamevault/app';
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
  ChatFileIndexProgressEvent
} from '../types/community';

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
  roomMembers = $state<RoomMember[]>([]);
  roomShares = $state<ShareDTO[]>([]);
  allShares = $state<ShareDTO[]>([]);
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

    const sub = (name: string, fn: (data: any) => void) => {
      const u = EventsOn(name, fn);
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

    sub('community:ready', () => {
      this.retryAttempts = 0;
      if (this.retryTimer) {
        clearTimeout(this.retryTimer);
        this.retryTimer = null;
      }
      void this.refreshAll();
    });
    sub('community:state', (st: CommunityStatus) => {
      const wasEmpty = !this.status.peerId;
      if (st) this.status = st;
      if (wasEmpty && st?.peerId) {
        this.retryAttempts = 0;
        if (this.retryTimer) {
          clearTimeout(this.retryTimer);
          this.retryTimer = null;
        }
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
          this.roomMessages = [...this.roomMessages, msg].sort(
            (a, b) => a.timestamp - b.timestamp || a.lamportClock - b.lamportClock
          );
        }
        AppAPI.MarkRoomRead(msg.roomId).catch(() => {});
      } else {
        this.refreshRooms();
      }
    });
    sub('community:dm', (dm: CommunityDM) => {
      if (this.activeMode === 'dm' && dm.peerId === this.activeDmPeerId) {
        if (!this.dmMessages.some((m) => m.msgId === dm.msgId)) {
          this.dmMessages = [...this.dmMessages, dm];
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
      const eligible =
        evt.kind === 'dm'
          ? cfg.directMessages
          : (mentioned && cfg.roomMentions) || cfg.roomAllMessages;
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

  destroy() {
    if (this.retryTimer) {
      clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
    this.retryAttempts = 0;
    for (const u of this.unsubs) u();
    this.unsubs = [];
    this.initialized = false;
  }

  async refreshAll() {
    try {
      const [stRes, rmsRes, dmsRes] = await Promise.allSettled([
        (AppAPI as any).GetCommunityStatus?.(),
        (AppAPI as any).GetCommunityRooms?.(),
        (AppAPI as any).GetDMConversations?.()
      ]);
      if (stRes.status === 'fulfilled' && stRes.value) {
        const st = stRes.value as CommunityStatus;
        if (st.peerId || !this.status.peerId) {
          this.status = st;
        }
      }
      if (rmsRes.status === 'fulfilled' && Array.isArray(rmsRes.value)) {
        this.rooms = rmsRes.value;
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
      this.retryAttempts = 0;
      if (this.retryTimer) {
        clearTimeout(this.retryTimer);
        this.retryTimer = null;
      }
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
      const rms = await (AppAPI as any).GetCommunityRooms?.();
      if (Array.isArray(rms)) this.rooms = rms;
    } catch {}
  }

  async refreshDMConversations() {
    try {
      const dms = await (AppAPI as any).GetDMConversations?.();
      if (Array.isArray(dms)) this.dmConversations = dms;
    } catch {}
  }

  async refreshMembers(roomId: string) {
    try {
      const m = await (AppAPI as any).GetRoomMembers?.(roomId);
      if (Array.isArray(m)) this.roomMembers = m;
    } catch {}
  }

  async refreshShares(roomId: string) {
    try {
      const s = await (AppAPI as any).GetRoomShares?.(roomId);
      if (Array.isArray(s)) this.roomShares = s;
    } catch {}
  }

  async refreshIndexTasks(roomId: string) {
    try {
      const t = await (AppAPI as any).GetCommunityIndexTasks?.(roomId);
      if (Array.isArray(t)) this.indexTasks = t;
    } catch {}
  }

  async refreshRoomUploads(roomId: string) {
    try {
      const u = await (AppAPI as any).GetRoomUploadActivity?.(roomId);
      if (Array.isArray(u)) this.roomUploads = u;
    } catch {}
  }

  async refreshCrossRoomData() {
    const roomsSnapshot = this.rooms;
    if (roomsSnapshot.length === 0) {
      this.allShares = [];
      this.allMembers = [];
      return;
    }
    try {
      const sharePromises = roomsSnapshot.map((r) => (AppAPI as any).GetRoomShares?.(r.roomId));
      const memberPromises = roomsSnapshot.map((r) => (AppAPI as any).GetRoomMembers?.(r.roomId));
      const [shareResults, memberResults] = await Promise.all([
        Promise.allSettled(sharePromises),
        Promise.allSettled(memberPromises)
      ]);

      const shareMap = new Map<string, ShareDTO>();
      for (const res of shareResults) {
        if (res.status !== 'fulfilled' || !Array.isArray(res.value)) continue;
        for (const s of res.value as ShareDTO[]) {
          const key = s.manifestHash || s.shareId;
          const existing = shareMap.get(key);
          if (!existing) {
            shareMap.set(key, {
              ...s,
              seederPeerIds: [...(s.seederPeerIds || [])],
              tags: [...(s.tags || [])]
            });
            continue;
          }

          const seederSet = new Set([...(existing.seederPeerIds || []), ...(s.seederPeerIds || [])]);
          const tagMap = new Map<string, string>();
          for (const raw of [...(existing.tags || []), ...(s.tags || [])]) {
            const trimmed = (raw || '').trim();
            if (!trimmed) continue;
            const tKey = trimmed.toLowerCase();
            if (!tagMap.has(tKey)) tagMap.set(tKey, trimmed);
          }

          const preferNew =
            (!existing.localPath && Boolean(s.localPath)) ||
            ((s.files?.length || 0) > (existing.files?.length || 0) &&
              Boolean(existing.localPath) === Boolean(s.localPath));
          const base = preferNew ? s : existing;
          const other = preferNew ? existing : s;

          const createdA = existing.createdAt > 0 ? existing.createdAt : Infinity;
          const createdB = s.createdAt > 0 ? s.createdAt : Infinity;
          const minCreated = Math.min(createdA, createdB);

          shareMap.set(key, {
            ...base,
            description: base.description || other.description,
            version: base.version || other.version,
            customCoverHash: base.customCoverHash || other.customCoverHash,
            steamCapsuleUrl: base.steamCapsuleUrl || other.steamCapsuleUrl,
            steamHeaderUrl: base.steamHeaderUrl || other.steamHeaderUrl,
            seederPeerIds: Array.from(seederSet),
            tags: Array.from(tagMap.values()),
            onlineSeeders: Math.max(existing.onlineSeeders || 0, s.onlineSeeders || 0),
            createdAt: Number.isFinite(minCreated) ? minCreated : 0,
            updatedAt: Math.max(existing.updatedAt || 0, s.updatedAt || 0)
          });
        }
      }

      const CONN_RANK: Record<string, number> = {
        'direct-lan': 5,
        'direct-stun': 4,
        'relay-turn': 3,
        self: 2,
        connecting: 1,
        offline: 0
      };
      const memberMap = new Map<string, RoomMember>();
      for (const res of memberResults) {
        if (res.status !== 'fulfilled' || !Array.isArray(res.value)) continue;
        for (const m of res.value as RoomMember[]) {
          const existing = memberMap.get(m.peerId);
          if (!existing) {
            memberMap.set(m.peerId, { ...m });
            continue;
          }
          const existingOnline = existing.online !== false;
          const nextOnline = m.online !== false;
          const preferNew =
            (!existingOnline && nextOnline) ||
            (existingOnline === nextOnline &&
              (CONN_RANK[m.connType] ?? 0) > (CONN_RANK[existing.connType] ?? 0));
          const base = preferNew ? m : existing;
          const other = preferNew ? existing : m;
          memberMap.set(m.peerId, {
            ...base,
            nickname: base.nickname || other.nickname,
            avatarHash: base.avatarHash || other.avatarHash,
            online: existingOnline || nextOnline
          });
        }
      }

      this.allShares = Array.from(shareMap.values());
      this.allMembers = Array.from(memberMap.values());
    } catch (e) {
      console.warn('[CommunityStore] refreshCrossRoomData error:', e);
    }
  }

  async selectRoom(roomId: string) {
    this.activeMode = 'room';
    this.activeRoomId = roomId;
    try {
      const [msgs, members, shares, tasks, uploads] = await Promise.all([
        (AppAPI as any).GetRoomMessages?.(roomId, 0, 80),
        (AppAPI as any).GetRoomMembers?.(roomId),
        (AppAPI as any).GetRoomShares?.(roomId),
        (AppAPI as any).GetCommunityIndexTasks?.(roomId),
        (AppAPI as any).GetRoomUploadActivity?.(roomId)
      ]);
      this.roomMessages = Array.isArray(msgs) ? msgs : [];
      this.roomMembers = Array.isArray(members) ? members : [];
      this.roomShares = Array.isArray(shares) ? shares : [];
      this.indexTasks = Array.isArray(tasks) ? tasks : [];
      this.roomUploads = Array.isArray(uploads) ? uploads : [];
      await (AppAPI as any).MarkRoomRead?.(roomId);
      this.rooms = this.rooms.map((r) => (r.roomId === roomId ? { ...r, unreadCount: 0 } : r));
    } catch (e) {
      console.warn('[CommunityStore] selectRoom error:', e);
    }
  }

  async selectDM(peerId: string) {
    this.activeMode = 'dm';
    this.activeDmPeerId = peerId;
    try {
      const [dms] = await Promise.all([
        (AppAPI as any).GetDMMessages?.(peerId, 0, 80),
        this.refreshDMConversations(),
        this.refreshCrossRoomData()
      ]);
      this.dmMessages = Array.isArray(dms) ? dms : [];
    } catch (e) {
      console.warn('[CommunityStore] selectDM error:', e);
    }
  }

  async loadOlderRoomMessages(roomId: string): Promise<boolean> {
    if (!roomId || this.roomMessages.length === 0) return false;
    const oldest = this.roomMessages[0];
    if (!oldest?.timestamp) return false;
    try {
      const older = await (AppAPI as any).GetRoomMessages?.(roomId, oldest.timestamp, 80);
      if (!Array.isArray(older) || older.length === 0) return false;
      if (this.activeRoomId !== roomId) return false;
      const existing = new Set(this.roomMessages.map((m) => m.msgId));
      const unique = older.filter((m: CommunityMessage) => !existing.has(m.msgId));
      if (unique.length === 0) return false;
      this.roomMessages = [...unique, ...this.roomMessages].sort(
        (a, b) => a.timestamp - b.timestamp || a.lamportClock - b.lamportClock
      );
      return older.length >= 80;
    } catch {
      return false;
    }
  }

  async loadOlderDMMessages(peerId: string): Promise<boolean> {
    if (!peerId || this.dmMessages.length === 0) return false;
    const oldest = this.dmMessages[0];
    if (!oldest?.timestamp) return false;
    try {
      const older = await (AppAPI as any).GetDMMessages?.(peerId, oldest.timestamp, 80);
      if (!Array.isArray(older) || older.length === 0) return false;
      if (this.activeDmPeerId !== peerId) return false;
      const existing = new Set(this.dmMessages.map((m) => m.msgId));
      const unique = older.filter((m: CommunityDM) => !existing.has(m.msgId));
      if (unique.length === 0) return false;
      this.dmMessages = [...unique, ...this.dmMessages].sort(
        (a, b) => a.timestamp - b.timestamp
      );
      return older.length >= 80;
    } catch {
      return false;
    }
  }

  async refreshChatFileStatuses(fileIds: string[]): Promise<void> {
    const clean = Array.from(new Set(fileIds.filter(Boolean)));
    if (clean.length === 0) return;
    try {
      const res = await (AppAPI as any).GetChatFileStatuses?.(clean);
      if (res && typeof res === 'object') {
        this.chatFileStatuses = { ...this.chatFileStatuses, ...res };
      }
    } catch {}
  }

  async loadMedia(hash: string, scope?: 'room' | 'dm', targetId?: string): Promise<string> {
    if (!hash) return '';
    if (this.mediaCache[hash]) return this.mediaCache[hash];
    try {
      let url = '';
      if (scope && targetId && typeof (AppAPI as any).GetCommunityMediaDataURLScoped === 'function') {
        url = await (AppAPI as any).GetCommunityMediaDataURLScoped(hash, scope, targetId);
      } else {
        url = await (AppAPI as any).GetCommunityMediaDataURL?.(hash);
      }
      if (url) {
        this.mediaCache = { ...this.mediaCache, [hash]: url };
        return url;
      }
    } catch {}
    return '';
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
