/**
 * Bounded LRU cache for base64 data URLs and media strings, constrained by both
 * entry count and total UTF-16 character length.
 */
export class BoundedMediaCache {
  private map = new Map<string, string>();
  private totalLength = 0;
  private readonly maxEntries: number;
  private readonly maxChars: number;

  constructor(maxEntries = 120, maxChars = 32 * 1024 * 1024) {
    this.maxEntries = maxEntries;
    this.maxChars = maxChars;
  }

  get size(): number {
    return this.map.size;
  }

  get totalChars(): number {
    return this.totalLength;
  }

  has(key: string): boolean {
    return this.map.has(key);
  }

  get(key: string): string | undefined {
    const val = this.map.get(key);
    if (val === undefined) return undefined;
    // Refresh recency
    this.map.delete(key);
    this.map.set(key, val);
    return val;
  }

  set(key: string, value: string): void {
    if (!key) return;
    const prev = this.map.get(key);
    if (prev !== undefined) {
      this.totalLength -= prev.length;
      this.map.delete(key);
    }
    this.map.set(key, value);
    this.totalLength += value.length;

    while (
      this.map.size > this.maxEntries ||
      (this.map.size > 1 && this.totalLength > this.maxChars)
    ) {
      const oldestKey = this.map.keys().next().value;
      if (oldestKey === undefined) break;
      const oldestVal = this.map.get(oldestKey);
      this.map.delete(oldestKey);
      if (oldestVal !== undefined) {
        this.totalLength -= oldestVal.length;
      }
    }
  }

  clear(): void {
    this.map.clear();
    this.totalLength = 0;
  }

  snapshot(): Record<string, string> {
    return Object.fromEntries(this.map);
  }
}

/**
 * Inserts or refreshes an entry in a Map while evicting oldest entries above maxSize.
 */
export function setBoundedMap<K, V>(
  map: Map<K, V>,
  key: K,
  value: V,
  maxSize: number
): void {
  if (map.has(key)) {
    map.delete(key);
  }
  map.set(key, value);
  while (map.size > maxSize) {
    const oldestKey = map.keys().next().value;
    if (oldestKey === undefined) break;
    map.delete(oldestKey);
  }
}

/**
 * Returns a new shallow object containing key->value with at most maxSize entries,
 * evicting the oldest inserted keys when over capacity.
 */
export function setBoundedRecord<V>(
  record: Record<number, V>,
  key: number,
  value: V,
  maxSize: number
): Record<number, V> {
  const next: Record<number, V> = { ...record };
  if (Object.prototype.hasOwnProperty.call(next, key)) {
    delete next[key];
  }
  next[key] = value;
  const keys = Object.keys(next);
  if (keys.length > maxSize) {
    const removeCount = keys.length - maxSize;
    for (let i = 0; i < removeCount; i++) {
      delete next[Number(keys[i])];
    }
  }
  return next;
}
