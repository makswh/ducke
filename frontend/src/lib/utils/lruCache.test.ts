import { describe, it, expect } from 'vitest';
import { BoundedMediaCache, setBoundedMap, setBoundedRecord } from './lruCache';

describe('lruCache', () => {
  it('evicts oldest entry above maxEntries in BoundedMediaCache', () => {
    const cache = new BoundedMediaCache(2, 1000);
    cache.set('a', '111');
    cache.set('b', '222');
    // Touch 'a' so 'b' becomes LRU
    expect(cache.get('a')).toBe('111');
    cache.set('c', '333');
    expect(cache.has('a')).toBe(true);
    expect(cache.has('b')).toBe(false);
    expect(cache.has('c')).toBe(true);
    expect(cache.totalChars).toBe(6);
  });

  it('evicts entries to honor maxChars budget', () => {
    const cache = new BoundedMediaCache(10, 8);
    cache.set('a', '12345');
    cache.set('b', '67890');
    expect(cache.size).toBe(1);
    expect(cache.has('a')).toBe(false);
    expect(cache.has('b')).toBe(true);
  });

  it('bounds Map size via setBoundedMap', () => {
    const m = new Map<string, number>();
    setBoundedMap(m, 'a', 1, 2);
    setBoundedMap(m, 'b', 2, 2);
    setBoundedMap(m, 'c', 3, 2);
    expect(Array.from(m.keys())).toEqual(['b', 'c']);
  });

  it('bounds Record size via setBoundedRecord', () => {
    let rec: Record<number, string> = {};
    rec = setBoundedRecord(rec, 1, 'one', 2);
    rec = setBoundedRecord(rec, 2, 'two', 2);
    rec = setBoundedRecord(rec, 3, 'three', 2);
    expect(rec).toEqual({ 2: 'two', 3: 'three' });
  });
});
