import type { CommunityDM, CommunityMessage, RoomMember, ShareDTO } from '../types/community';

const CONN_RANK: Record<RoomMember['connType'], number> = {
  'direct-lan': 5,
  'direct-stun': 4,
  'relay-turn': 3,
  self: 2,
  connecting: 1,
  offline: 0
};

export function mergeShares(rooms: PromiseSettledResult<ShareDTO[]>[]): ShareDTO[] {
  const shareMap = new Map<string, ShareDTO>();
  for (const result of rooms) {
    if (result.status !== 'fulfilled' || !Array.isArray(result.value)) continue;
    for (const s of result.value) {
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
  return Array.from(shareMap.values());
}

export function mergeMembers(rooms: PromiseSettledResult<RoomMember[]>[]): RoomMember[] {
  const memberMap = new Map<string, RoomMember>();
  for (const result of rooms) {
    if (result.status !== 'fulfilled' || !Array.isArray(result.value)) continue;
    for (const m of result.value) {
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
  return Array.from(memberMap.values());
}

export const MESSAGE_PAGE_SIZE = 80;

type ChatMessage = CommunityMessage | CommunityDM;

export function compareMessages(a: ChatMessage, b: ChatMessage): number {
  return a.timestamp - b.timestamp ||
    ('lamportClock' in a && 'lamportClock' in b ? a.lamportClock - b.lamportClock : 0);
}

export function prependHistory<T extends ChatMessage>(current: T[], older: T[]): T[] {
  const seen = new Set(current.map((message) => message.msgId));
  const unique = older.filter(({ msgId }) => {
    if (seen.has(msgId)) return false;
    seen.add(msgId);
    return true;
  });
  return unique.length ? [...unique, ...current].sort(compareMessages) : current;
}
