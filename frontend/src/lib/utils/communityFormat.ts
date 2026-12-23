const PEER_COLORS = [
  '#66c0f4',
  '#57d18c',
  '#f2748b',
  '#e0a458',
  '#a796f8',
  '#4ecdc4',
  '#e58c73',
  '#7ab8ff'
];

const PEER_COLORS_LIGHT = [
  '#0284c7',
  '#059669',
  '#e11d48',
  '#b45309',
  '#7c3aed',
  '#0d9488',
  '#c2410c',
  '#2563eb'
];

function peerHash(peerId: string): number {
  let h = 2166136261;
  for (let i = 0; i < peerId.length; i++) {
    h ^= peerId.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export function peerColor(peerId: string): string {
  if (!peerId) return PEER_COLORS[0];
  return PEER_COLORS[peerHash(peerId) % PEER_COLORS.length];
}

export function peerColorForTheme(peerId: string, isLight: boolean): string {
  const palette = isLight ? PEER_COLORS_LIGHT : PEER_COLORS;
  if (!peerId) return palette[0];
  return palette[peerHash(peerId) % palette.length];
}

export function peerInitials(name: string): string {
  const cleaned = (name || '').trim();
  if (!cleaned) return '?';
  const parts = cleaned.split(/\s+/).filter(Boolean);
  if (parts.length >= 2) {
    return (parts[0][0] + parts[1][0]).toUpperCase();
  }
  return cleaned.slice(0, 2).toUpperCase();
}

export function formatBytes(bytes: number): string {
  if (!bytes) return '0 Б';
  const units = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'];
  let i = 0;
  let v = bytes;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function shareTimestampMs(ts?: number): number {
  if (!ts || ts <= 0) return 0;
  return ts < 1e12 ? ts * 1000 : ts;
}

export function formatShareDate(ts?: number): string {
  const ms = shareTimestampMs(ts);
  if (!ms) return '';
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';

  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const startOfTarget = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const dayDiff = Math.round((startOfToday - startOfTarget) / 86400000);

  if (dayDiff === 0) return 'сегодня';
  if (dayDiff === 1) return 'вчера';

  if (d.getFullYear() === now.getFullYear()) {
    const shortMonth = d
      .toLocaleDateString('ru-RU', { month: 'short' })
      .replace(/\.$/, '');
    return `${d.getDate()} ${shortMonth}`;
  }

  const dd = String(d.getDate()).padStart(2, '0');
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const yy = String(d.getFullYear()).slice(-2);
  return `${dd}.${mm}.${yy}`;
}

export function formatShareFullDate(ts?: number): string {
  const ms = shareTimestampMs(ts);
  if (!ms) return '';
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  });
}

export function pluralizeRu(n: number, one: string, few: string, many: string): string {
  const abs = Math.abs(n) % 100;
  const last = abs % 10;
  if (abs >= 11 && abs <= 19) return many;
  if (last === 1) return one;
  if (last >= 2 && last <= 4) return few;
  return many;
}
