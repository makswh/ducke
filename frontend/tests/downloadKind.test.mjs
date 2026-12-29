import test from 'node:test';
import assert from 'node:assert/strict';
import { getDownloadCategory, isGameDownload } from '../src/lib/utils/downloadKind.ts';

const games = [
  { id: 101, steamAppId: 379720, cleanTitle: 'DOOM', rawName: 'DOOM' },
  { id: 202, steamAppId: 1091500, cleanTitle: 'Cyberpunk 2077', rawName: 'Cyberpunk 2077' }
];
const index = {
  byId: new Map(games.map((g) => [g.id, g])),
  byAppId: new Map(games.map((g) => [g.steamAppId, g])),
  byTitle: new Map(games.map((g) => [g.cleanTitle.toLowerCase(), g])),
  byCanonical: new Map(games.map((g) => [g.cleanTitle.toLowerCase(), g])),
  all: games
};

test('regular catalog game with gameId > 0 is treated as game', () => {
  const item = { downloadId: 'dl-1', gameId: 101, gameTitle: 'DOOM' };
  assert.equal(getDownloadCategory(item), 'game');
  assert.equal(isGameDownload(item, index), true);
});

test('P2P video is never treated as game even when title matches catalog', () => {
  const item = {
    downloadId: 'p2p-1',
    gameId: 0,
    gameTitle: 'DOOM',
    isP2p: true,
    contentCategory: 'video'
  };
  assert.equal(getDownloadCategory(item), 'video');
  assert.equal(isGameDownload(item, index), false);
});

test('P2P non-game categories are non-clickable', () => {
  for (const cat of ['software', 'music', 'books', 'mods', 'other']) {
    const item = {
      downloadId: `p2p-${cat}`,
      gameId: 0,
      gameTitle: 'Cyberpunk 2077',
      isP2p: true,
      contentCategory: cat
    };
    assert.equal(getDownloadCategory(item), cat);
    assert.equal(isGameDownload(item, index), false);
  }
});

test('P2P chat file download is always file and non-clickable', () => {
  assert.equal(
    getDownloadCategory({ downloadId: 'p2pfile-abc', gameId: 0, gameTitle: 'DOOM', isP2p: true }),
    'file'
  );
  assert.equal(
    isGameDownload({ downloadId: 'p2pfile-abc', gameId: 0, gameTitle: 'DOOM', isP2p: true }, index),
    false
  );
  assert.equal(
    isGameDownload({ id: 'x', remotePath: 'p2pfile://room/file1', gameId: 0, gameTitle: 'DOOM' }, index),
    false
  );
});

test('P2P game share is clickable only when matching catalog', () => {
  const matched = {
    downloadId: 'p2p-game-1',
    gameId: 0,
    gameTitle: 'Cyberpunk 2077',
    isP2p: true,
    contentCategory: 'game'
  };
  const unmatched = {
    downloadId: 'p2p-game-2',
    gameId: 0,
    gameTitle: 'Unknown Custom Build',
    isP2p: true,
    contentCategory: 'game'
  };
  assert.equal(getDownloadCategory(matched), 'game');
  assert.equal(isGameDownload(matched, index), true);
  assert.equal(isGameDownload(unmatched, index), false);
});
