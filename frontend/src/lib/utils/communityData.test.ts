import { describe, it, expect } from 'vitest';
import { compareMessages, prependHistory, mergeMembers, mergeShares } from './communityData';

describe('communityData', () => {
  it('orders messages by timestamp then lamportClock', () => {
    const a = { msgId: 'a', timestamp: 100, lamportClock: 2 } as any;
    const b = { msgId: 'b', timestamp: 100, lamportClock: 1 } as any;
    const c = { msgId: 'c', timestamp: 99, lamportClock: 9 } as any;
    expect([a, b, c].sort(compareMessages).map((m) => m.msgId)).toEqual(['c', 'b', 'a']);
  });

  it('deduplicates and sorts when prepending older history', () => {
    const current = [
      { msgId: 'm2', timestamp: 20, lamportClock: 2 },
      { msgId: 'm3', timestamp: 30, lamportClock: 3 }
    ] as any[];
    const older = [
      { msgId: 'm2', timestamp: 20, lamportClock: 2 },
      { msgId: 'm1', timestamp: 10, lamportClock: 1 }
    ] as any[];
    const merged = prependHistory(current, older);
    expect(merged.map((m) => m.msgId)).toEqual(['m1', 'm2', 'm3']);
    // Returns same array reference if nothing new was added
    expect(prependHistory(current, [{ msgId: 'm2', timestamp: 20, lamportClock: 2 } as any])).toBe(current);
  });

  it('merges members preferring online and best connection type', () => {
    const merged = mergeMembers([
      {
        status: 'fulfilled',
        value: [{ peerId: 'p1', nickname: '', avatarHash: 'av1', online: false, connType: 'offline' } as any]
      },
      {
        status: 'fulfilled',
        value: [{ peerId: 'p1', nickname: 'Alice', avatarHash: '', online: true, connType: 'direct-lan' } as any]
      },
      { status: 'rejected', reason: new Error('boom') }
    ]);
    expect(merged).toHaveLength(1);
    expect(merged[0]).toMatchObject({
      peerId: 'p1',
      nickname: 'Alice',
      avatarHash: 'av1',
      online: true,
      connType: 'direct-lan'
    });
  });

  it('merges shares across rooms aggregating seeders and deduplicating tags case-insensitively', () => {
    const merged = mergeShares([
      {
        status: 'fulfilled',
        value: [
          {
            shareId: 's1',
            manifestHash: 'h1',
            description: 'desc',
            tags: ['Action', 'RPG'],
            seederPeerIds: ['p1'],
            onlineSeeders: 1,
            createdAt: 200,
            updatedAt: 200
          } as any
        ]
      },
      {
        status: 'fulfilled',
        value: [
          {
            shareId: 's2',
            manifestHash: 'h1',
            description: '',
            tags: ['action', 'Co-op'],
            seederPeerIds: ['p1', 'p2'],
            onlineSeeders: 2,
            localPath: 'D:\\Games\\X',
            createdAt: 100,
            updatedAt: 300
          } as any
        ]
      }
    ]);
    expect(merged).toHaveLength(1);
    expect(merged[0].seederPeerIds).toEqual(['p1', 'p2']);
    expect(merged[0].tags).toEqual(['Action', 'RPG', 'Co-op']);
    expect(merged[0].onlineSeeders).toBe(2);
    expect(merged[0].createdAt).toBe(100);
    expect(merged[0].updatedAt).toBe(300);
    expect(merged[0].description).toBe('desc');
    expect(merged[0].localPath).toBe('D:\\Games\\X');
  });
});
