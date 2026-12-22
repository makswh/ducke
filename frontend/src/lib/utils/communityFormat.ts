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
