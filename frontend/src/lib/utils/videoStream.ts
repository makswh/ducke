const VIDEO_EXTENSIONS = ['.mp4', '.m4v', '.webm', '.mkv', '.mov', '.avi', '.ogv'];
const WATCH_PROGRESS_KEY = 'ducke_community_watch_progress';
const MAX_PROGRESS_ENTRIES = 100;

interface WatchProgressEntry {
  time: number;
  duration: number;
  updatedAt: number;
}

export function isVideoFilePath(relPath: string): boolean {
  const lower = (relPath || '').toLowerCase();
  return VIDEO_EXTENSIONS.some((ext) => lower.endsWith(ext));
}

export function isMkvPath(relPath: string): boolean {
  return (relPath || '').toLowerCase().endsWith('.mkv');
}

export function formatPlayerTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
  const total = Math.floor(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  if (h > 0) return `${h}:${pad(m)}:${pad(s)}`;
  return `${m}:${pad(s)}`;
}

function readProgressMap(): Record<string, WatchProgressEntry> {
  if (typeof window === 'undefined') return {};
  try {
    const raw = window.localStorage.getItem(WATCH_PROGRESS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

function writeProgressMap(map: Record<string, WatchProgressEntry>) {
  if (typeof window === 'undefined') return;
  try {
    const entries = Object.entries(map);
    if (entries.length > MAX_PROGRESS_ENTRIES) {
      entries.sort((a, b) => (b[1]?.updatedAt || 0) - (a[1]?.updatedAt || 0));
      map = Object.fromEntries(entries.slice(0, MAX_PROGRESS_ENTRIES));
    }
    window.localStorage.setItem(WATCH_PROGRESS_KEY, JSON.stringify(map));
  } catch {}
}

function progressKey(shareId: string, relPath: string): string {
  return `${shareId}::${relPath}`;
}

export function getWatchProgress(shareId: string, relPath: string): WatchProgressEntry | null {
  if (!shareId || !relPath) return null;
  const map = readProgressMap();
  const entry = map[progressKey(shareId, relPath)];
  if (!entry || !Number.isFinite(entry.time) || entry.time < 5) return null;
  if (entry.duration > 0 && entry.time / entry.duration > 0.95) return null;
  return entry;
}

export function saveWatchProgress(shareId: string, relPath: string, time: number, duration: number) {
  if (!shareId || !relPath || !Number.isFinite(time) || time < 2) return;
  const map = readProgressMap();
  const key = progressKey(shareId, relPath);
  if (duration > 0 && time / duration > 0.95) {
    delete map[key];
  } else {
    map[key] = { time, duration: Number.isFinite(duration) ? duration : 0, updatedAt: Date.now() };
  }
  writeProgressMap(map);
}

export function getLastWatchedForShare(shareId: string): { relPath: string; time: number; duration: number } | null {
  if (!shareId) return null;
  const prefix = `${shareId}::`;
  const map = readProgressMap();
  let best: { relPath: string; time: number; duration: number; updatedAt: number } | null = null;
  for (const [k, v] of Object.entries(map)) {
    if (!k.startsWith(prefix) || !v || v.time < 5) continue;
    if (v.duration > 0 && v.time / v.duration > 0.95) continue;
    if (!best || (v.updatedAt || 0) > best.updatedAt) {
      best = { relPath: k.slice(prefix.length), time: v.time, duration: v.duration, updatedAt: v.updatedAt || 0 };
    }
  }
  return best ? { relPath: best.relPath, time: best.time, duration: best.duration } : null;
}
