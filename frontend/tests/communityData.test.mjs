import assert from 'node:assert/strict';
import test from 'node:test';
import { mergeMembers, mergeShares, prependHistory } from '../src/lib/utils/communityData.ts';

test('shares retain local metadata and merge seeders and tags across reachable rooms', async () => {
  const remote = {
    manifestHash: 'hash', shareId: 'remote', description: 'Demo', tags: ['Game'],
    seederPeerIds: ['a'], createdAt: 10, updatedAt: 30, onlineSeeders: 2
  };
  const local = {
    manifestHash: 'hash', shareId: 'local', localPath: 'games', tags: [' game ', 'Action'],
    seederPeerIds: ['a', 'b'], createdAt: 20, updatedAt: 20, onlineSeeders: 1
  };
  const rooms = await Promise.allSettled([[remote], Promise.reject(Error('offline')), [local]]);
  const shares = mergeShares(rooms);
  assert.equal(shares.length, 1);
  assert.equal(shares[0].shareId, 'local');
  assert.equal(shares[0].description, 'Demo');
  assert.deepEqual(shares[0].tags, ['Game', 'Action']);
  assert.deepEqual(shares[0].seederPeerIds, ['a', 'b']);
  assert.equal(shares[0].createdAt, 10);
  assert.equal(shares[0].updatedAt, 30);
  assert.equal(shares[0].onlineSeeders, 2);
  assert.deepEqual(remote.seederPeerIds, ['a']);
});

test('members prefer an online direct connection and retain profile fields', async () => {
  const offline = { peerId: 'p', online: false, connType: 'offline', nickname: 'Ada' };
  const relay = { peerId: 'p', online: true, connType: 'relay-turn', avatarHash: 'pic' };
  const direct = { peerId: 'p', online: true, connType: 'direct-lan' };
  const rooms = await Promise.allSettled([[offline], [relay], [direct]]);
  assert.deepEqual(mergeMembers(rooms), [{ ...direct, nickname: 'Ada', avatarHash: 'pic' }]);
});

test('room history removes overlapping messages and orders ties by Lamport clock', () => {
  const first = { msgId: 'a', timestamp: 10, lamportClock: 1 };
  const last = { msgId: 'b', timestamp: 10, lamportClock: 2 };
  const current = [last];
  assert.deepEqual(prependHistory(current, [last, first, first]), [first, last]);
  assert.equal(prependHistory(current, [last]), current);
});

test('DM history preserves the current delivery status on overlap', () => {
  const first = { msgId: 'a', timestamp: 1 };
  const last = { msgId: 'b', timestamp: 2, deliveryStatus: 'read' };
  assert.deepEqual(prependHistory([last], [{ ...last, deliveryStatus: 'sent' }, first]), [first, last]);
});
