/**
 * Safe, typed localStorage helpers that gracefully tolerate restricted/SSR environments
 * and corrupted JSON payloads.
 */
function getStorage(): Storage | null {
  try {
    if (typeof localStorage !== 'undefined') {
      return localStorage;
    }
  } catch {
    // ignore storage access errors
  }
  return null;
}

export function readStorageString(key: string, fallback: string = ''): string {
  const st = getStorage();
  if (!st) return fallback;
  try {
    const value = st.getItem(key);
    return value !== null ? value : fallback;
  } catch {
    return fallback;
  }
}

export function writeStorageString(key: string, value: string): void {
  const st = getStorage();
  if (!st) return;
  try {
    st.setItem(key, value);
  } catch {
    // ignore quota / private mode errors
  }
}

export function readStorageJSON<T>(key: string, fallback: T): T {
  const raw = readStorageString(key, '');
  if (!raw) return fallback;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

export function writeStorageJSON<T>(key: string, value: T): void {
  try {
    writeStorageString(key, JSON.stringify(value));
  } catch {
    // ignore serialization errors
  }
}

export function removeStorageKey(key: string): void {
  const st = getStorage();
  if (!st) return;
  try {
    st.removeItem(key);
  } catch {
    // ignore errors
  }
}
