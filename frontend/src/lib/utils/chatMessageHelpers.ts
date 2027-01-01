import type { ChatFileAttachment, ChatFileStatusDTO } from '../types/community';

const EMOJI_ONLY_RE =
  /^(?:[\p{Extended_Pictographic}\u{1F3FB}-\u{1F3FF}\u{200D}\u{FE0F}\u{20E3}]+(?:\s+|$)){1,4}$/u;
const URL_SPLIT_RE = /https?:\/\/[^\s<>"')]+/gi;

export function isSameDay(aSec: number, bSec: number): boolean {
  if (!aSec || !bSec) return false;
  const a = new Date(aSec * 1000);
  const b = new Date(bSec * 1000);
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

export function formatTime(ts: number): string {
  if (!ts) return '';
  return new Date(ts * 1000).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
}

export function formatTooltipTime(ts: number): string {
  if (!ts) return '';
  const d = new Date(ts * 1000);
  return `${d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' })} ${formatTime(ts)}`;
}

export function formatDayDivider(ts: number): string {
  if (!ts) return '';
  const nowSec = Date.now() / 1000;
  if (isSameDay(ts, nowSec)) return 'Сегодня';
  if (isSameDay(ts, nowSec - 86400)) return 'Вчера';
  return new Date(ts * 1000).toLocaleDateString('ru-RU', {
    day: 'numeric',
    month: 'long',
    year: new Date(ts * 1000).getFullYear() === new Date().getFullYear() ? undefined : 'numeric'
  });
}

export function parseAtt(jsonStr?: string): any {
  if (!jsonStr) return null;
  try {
    return JSON.parse(jsonStr);
  } catch {
    return null;
  }
}

export function isEmojiOnly(text: string): boolean {
  const t = (text || '').trim();
  if (!t) return false;
  return EMOJI_ONLY_RE.test(t);
}

export function splitTextWithLinks(text: string): Array<{ isUrl: boolean; value: string }> {
  const parts: Array<{ isUrl: boolean; value: string }> = [];
  let last = 0;
  URL_SPLIT_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = URL_SPLIT_RE.exec(text)) !== null) {
    if (m.index > last) {
      parts.push({ isUrl: false, value: text.slice(last, m.index) });
    }
    parts.push({ isUrl: true, value: m[0] });
    last = m.index + m[0].length;
  }
  if (last < text.length) {
    parts.push({ isUrl: false, value: text.slice(last) });
  }
  return parts;
}

export function splitTextWithMentions(
  text: string,
  enabled: boolean,
  selfNickRaw: string,
  knownMentionNicks: Set<string>
): Array<{ kind: 'text' | 'mention' | 'self'; value: string }> {
  if (!enabled || !text.includes('@')) {
    return [{ kind: 'text', value: text }];
  }
  const selfNick = selfNickRaw.trim().toLowerCase();
  const out: Array<{ kind: 'text' | 'mention' | 'self'; value: string }> = [];
  const re = /@([^\s@.,:;!?()[\]]{1,32})/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text)) !== null) {
    const idx = m.index;
    if (idx > 0 && !/[\s([,.:;!?-]/.test(text[idx - 1])) {
      continue;
    }
    const lower = m[1].toLowerCase();
    if (!knownMentionNicks.has(lower)) {
      continue;
    }
    if (idx > last) {
      out.push({ kind: 'text', value: text.slice(last, idx) });
    }
    const isSelf =
      lower === 'all' ||
      lower === 'everyone' ||
      lower === 'все' ||
      (selfNick !== '' && lower === selfNick);
    out.push({ kind: isSelf ? 'self' : 'mention', value: m[0] });
    last = idx + m[0].length;
  }
  if (last < text.length) {
    out.push({ kind: 'text', value: text.slice(last) });
  }
  return out.length > 0 ? out : [{ kind: 'text', value: text }];
}

export function isArchiveExt(name: string): boolean {
  return /\.(zip|rar|7z|tar|gz|tgz|bz2|xz|zst|iso|img|cab)$/i.test(name || '');
}

export function isCodeOrConfigExt(name: string): boolean {
  return /\.(cfg|ini|json|xml|yaml|yml|toml|log|md|sh|py|rs|go|ts|css|html)$/i.test(name || '');
}

export function isTextExt(name: string): boolean {
  return /\.(txt|pdf|doc|docx|xls|xlsx|csv|rtf)$/i.test(name || '');
}

export function fileEffectiveRisk(
  att: ChatFileAttachment,
  statuses: Record<string, ChatFileStatusDTO>
): { level: 'safe' | 'warning' | 'blocked'; reason: string } {
  const status = statuses[att.fileId];
  if (status?.riskLevel) {
    return { level: status.riskLevel, reason: status.riskReason || '' };
  }
  return { level: att.riskLevel || 'safe', reason: '' };
}
