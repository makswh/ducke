import { EventsOn } from '../../../wailsjs/runtime/runtime';
import * as AppAPI from '../../../wailsjs/go/main/App';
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
  UploadSessionDTO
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
  activeRoomTab = $state<'chat' | 'shares' | 'members' | 'activity'>('chat');

  roomMessages = $state<CommunityMessage[]>([]);
  dmMessages = $state<CommunityDM[]>([]);
  roomMembers = $state<RoomMember[]>([]);
  roomShares = $state<ShareDTO[]>([]);
  indexTasks = $state<IndexTaskDTO[]>([]);
  roomUploads = $state<UploadSessionDTO[]>([]);
  indexProgress = $state<IndexProgressEvent | null>(null);
  mediaCache = $state<Record<string, string>>({});
  isViewVisible = $state(false);
  muteNotifySound = $state(false);
  muteDesktopNotify = $state(false);

  private initialized = false;
  private unsubs: (() => void)[] = [];

  applyNotificationSettings(c?: { muteNotifySound?: boolean; muteDesktopNotify?: boolean }) {
    if (!c) return;
    this.muteNotifySound = Boolean(c.muteNotifySound);
    this.muteDesktopNotify = Boolean(c.muteDesktopNotify);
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
    if (this.initialized) return;
    this.initialized = true;
    await this.refreshAll();

    const sub = (name: string, fn: (data: any) => void) => {
      const u = EventsOn(name, fn);
      if (typeof u === 'function') this.unsubs.push(u);
    };

    sub('community:state', (st: CommunityStatus) => {
      if (st) this.status = st;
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
    });
    sub('community:index:progress', (evt: IndexProgressEvent) => {
      this.indexProgress = evt.done ? null : evt;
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

      if (!this.muteNotifySound) {
        playMessageSound(evt.kind === 'dm' ? 'dm' : 'room');
      }
      if (!this.muteDesktopNotify) {
        const title =
          evt.kind === 'dm'
            ? `${evt.sender || 'Участник'} · Личное сообщение`
            : `${evt.sender || 'Участник'} · ${evt.roomTitle || 'Комната'}`;
        const body = formatNotificationBody(evt.body || '');
        (AppAPI as any).ShowCommunityNotification?.(title, body)?.catch?.(() => {});
      }
    });
  }

  destroy() {
    for (const u of this.unsubs) u();
    this.unsubs = [];
    this.initialized = false;
  }

  async refreshAll() {
    try {
      const [st, rms, dms] = await Promise.all([
        (AppAPI as any).GetCommunityStatus?.(),
        (AppAPI as any).GetCommunityRooms?.(),
        (AppAPI as any).GetDMConversations?.()
      ]);
      if (st) this.status = st;
      if (Array.isArray(rms)) this.rooms = rms;
      if (Array.isArray(dms)) this.dmConversations = dms;
      if (!this.activeRoomId && this.rooms.length > 0 && this.activeMode === 'room') {
        await this.selectRoom(this.rooms[0].roomId);
      }
    } catch (e) {
      console.warn('[CommunityStore] refreshAll error:', e);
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
      const dms = await (AppAPI as any).GetDMMessages?.(peerId, 0, 80);
      this.dmMessages = Array.isArray(dms) ? dms : [];
      await this.refreshDMConversations();
    } catch (e) {
      console.warn('[CommunityStore] selectDM error:', e);
    }
  }

  async loadMedia(hash: string): Promise<string> {
    if (!hash) return '';
    if (this.mediaCache[hash]) return this.mediaCache[hash];
    try {
      const url = await (AppAPI as any).GetCommunityMediaDataURL?.(hash);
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
    const conv = this.dmConversations.find((c) => c.peerId === peerId);
    if (conv?.nickname) return conv.nickname;
    return peerId.slice(0, 8);
  }

  peerAvatarHash(peerId: string): string {
    if (peerId === this.status.peerId) return this.status.avatarHash || '';
    const member = this.roomMembers.find((m) => m.peerId === peerId);
    if (member?.avatarHash) return member.avatarHash;
    const conv = this.dmConversations.find((c) => c.peerId === peerId);
    return conv?.avatarHash || '';
  }

  peerRole(peerId: string): 'owner' | 'moderator' | 'member' {
    return this.roomMembers.find((m) => m.peerId === peerId)?.role || 'member';
  }
}

export const communityStore = new CommunityStore();
