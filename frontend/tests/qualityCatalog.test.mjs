import assert from 'node:assert/strict';
import test from 'node:test';
import {pickSources} from '../src/lib/utils/qualityCatalog.ts';

const publications = ['a','b','c','d'].map(shareId => ({
  shareId, roomId: shareId, manifestHash: shareId === 'b' ? 'a' : shareId
}));
const scores = {
  a: { Stars: 5, Count: 1, Rank: 0.7, Quality: 3.8, Traits: {simple: 1} },
  b: { Stars: 4, Count: 8, Rank: 1.4, Quality: 3.9, Traits: {} },
  d: { Stars: 4.8, Count: 5, Rank: 1.6, Quality: 4.1, Traits: {simple: 2} }
};
const select = (sort='',threshold=0,trait='') =>
  pickSources(publications,scores,sort,threshold,trait).map(s=>s.shareId);
test('select a publication without mixing room-specific ratings',()=>{
  assert.deepEqual(select(),['b','c','d']);
  assert.deepEqual(select('',4.5),['a','d']);
  assert.deepEqual(select('',0,'simple'),['a','d']);
});
test('sort by weighted quality or vote count, unknown scores last',()=>{
  assert.deepEqual(select('quality'),['d','b','c']);
  assert.deepEqual(select('count'),['b','d','c']);
});
