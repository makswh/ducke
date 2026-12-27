import assert from 'node:assert/strict';
import test from 'node:test';
import { BoundedMediaCache, setBoundedMap, setBoundedRecord } from '../src/lib/utils/lruCache.ts';

test('BoundedMediaCache evicts least-recently-used entry when over entry limit', () => {
  const cache = new BoundedMediaCache(2, 100);
  cache.set('a', '111');
  cache.set('b', '222');
  assert.equal(cache.get('a'), '111');
  cache.set('c', '333');
  assert.equal(cache.has('b'), false);
  assert.equal(cache.has('a'), true);
  assert.equal(cache.has('c'), true);
  assert.equal(cache.totalChars, 6);
});

test('BoundedMediaCache evicts oldest entries when over character budget', () => {
  const cache = new BoundedMediaCache(10, 10);
  cache.set('a', '12345');
  cache.set('b', '67890');
  cache.set('c', 'abcde');
  assert.equal(cache.size, 2);
  assert.equal(cache.has('a'), false);
  assert.equal(cache.has('b'), true);
  assert.equal(cache.has('c'), true);
  assert.equal(cache.totalChars, 10);
  cache.clear();
  assert.equal(cache.size, 0);
  assert.equal(cache.totalChars, 0);
});

test('setBoundedMap keeps newest entries and refreshes recency', () => {
  const map = new Map();
  setBoundedMap(map, 1, 'one', 2);
  setBoundedMap(map, 2, 'two', 2);
  setBoundedMap(map, 1, 'ONE', 2);
  setBoundedMap(map, 3, 'three', 2);
  assert.deepEqual([...map.entries()], [[1, 'ONE'], [3, 'three']]);
});

test('setBoundedRecord evicts oldest keys above maxSize', () => {
  let rec = {};
  rec = setBoundedRecord(rec, 1, 'a', 2);
  rec = setBoundedRecord(rec, 2, 'b', 2);
  rec = setBoundedRecord(rec, 3, 'c', 2);
  assert.deepEqual(rec, { 2: 'b', 3: 'c' });
});
