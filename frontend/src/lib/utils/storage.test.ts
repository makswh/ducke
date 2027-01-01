import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import {
  readStorageString,
  writeStorageString,
  readStorageJSON,
  writeStorageJSON,
  removeStorageKey
} from './storage';

describe('storage helpers', () => {
  const originalLocalStorage = globalThis.localStorage;
  let store: Map<string, string>;

  beforeEach(() => {
    store = new Map<string, string>();
    (globalThis as any).localStorage = {
      getItem: (k: string) => (store.has(k) ? store.get(k)! : null),
      setItem: (k: string, v: string) => { store.set(k, String(v)); },
      removeItem: (k: string) => { store.delete(k); },
      clear: () => { store.clear(); }
    };
  });

  afterEach(() => {
    (globalThis as any).localStorage = originalLocalStorage;
  });

  it('round-trips string values and respects fallback', () => {
    expect(readStorageString('missing', 'fallback')).toBe('fallback');
    writeStorageString('theme', 'dark');
    expect(readStorageString('theme', 'light')).toBe('dark');
    removeStorageKey('theme');
    expect(readStorageString('theme', 'light')).toBe('light');
  });

  it('round-trips JSON values and recovers from corrupted payloads', () => {
    writeStorageJSON('tags', ['rpg', 'indie']);
    expect(readStorageJSON<string[]>('tags', [])).toEqual(['rpg', 'indie']);

    store.set('broken', '{not valid json');
    expect(readStorageJSON<string[]>('broken', ['safe'])).toEqual(['safe']);
  });
});
