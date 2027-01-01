import { toSteamImageProxyUrl } from './mediaUtils';

const ALLOWED_TAGS = new Set([
  'p', 'br', 'b', 'strong', 'i', 'em', 'u', 's',
  'ul', 'ol', 'li', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'div', 'span', 'blockquote', 'hr', 'table', 'thead',
  'tbody', 'tr', 'th', 'td', 'a', 'img'
]);

const DROP_SUBTREE_TAGS = new Set([
  'script', 'style', 'iframe', 'object', 'embed',
  'svg', 'math', 'form', 'input', 'button',
  'textarea', 'select', 'meta', 'link', 'base',
  'template', 'noscript'
]);

const VOID_TAGS = new Set(['br', 'hr', 'img']);

const ALLOWED_LINK_HOSTS = new Set([
  'store.steampowered.com',
  'steamcommunity.com'
]);

function escapeAttr(val: string): string {
  return val
    .replace(/&/g, '&amp;')
    .replace(/"/g, '&quot;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

function escapeText(val: string): string {
  return val
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

function isAllowedLinkHref(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return '';
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== 'https:') return '';
    if (parsed.username || parsed.password) return '';
    if (!ALLOWED_LINK_HOSTS.has(parsed.hostname.toLowerCase())) return '';
    parsed.hash = '';
    return parsed.toString();
  } catch {
    return '';
  }
}

function serializeSafeNode(node: Node): string {
  if (node.nodeType === Node.TEXT_NODE) {
    return escapeText(node.textContent || '');
  }
  if (node.nodeType !== Node.ELEMENT_NODE) {
    return '';
  }
  const el = node as Element;
  const tag = el.tagName.toLowerCase();
  if (DROP_SUBTREE_TAGS.has(tag)) {
    return '';
  }
  if (!ALLOWED_TAGS.has(tag)) {
    let inner = '';
    el.childNodes.forEach((child) => {
      inner += serializeSafeNode(child);
    });
    return inner;
  }

  if (tag === 'img') {
    const rawSrc = el.getAttribute('src') || '';
    const proxied = toSteamImageProxyUrl(rawSrc);
    if (!proxied || !proxied.startsWith('/api/steam-image')) {
      return '';
    }
    const alt = (el.getAttribute('alt') || '').slice(0, 200);
    return alt
      ? `<img src="${escapeAttr(proxied)}" alt="${escapeAttr(alt)}" loading="lazy" />`
      : `<img src="${escapeAttr(proxied)}" loading="lazy" />`;
  }

  let attrs = '';
  if (tag === 'a') {
    const safeHref = isAllowedLinkHref(el.getAttribute('href') || '');
    if (safeHref) {
      attrs += ` href="${escapeAttr(safeHref)}"`;
    }
    attrs += ' rel="noopener noreferrer" target="_blank"';
  }

  if (VOID_TAGS.has(tag)) {
    return `<${tag}${attrs} />`;
  }

  let children = '';
  el.childNodes.forEach((child) => {
    children += serializeSafeNode(child);
  });
  return `<${tag}${attrs}>${children}</${tag}>`;
}

/**
 * Defense-in-depth client-side HTML sanitizer for Steam descriptions and PC requirements.
 * Rewrites allowlisted Steam/SGDB inline images through the local /api/steam-image proxy.
 */
export function sanitizeSteamHtml(
  raw: string | { minimum?: string; recommended?: string } | undefined | null
): string {
  if (!raw) return '';
  let str: string;
  if (typeof raw === 'object') {
    const parts: string[] = [];
    if (raw.minimum) parts.push(String(raw.minimum));
    if (raw.recommended) parts.push(String(raw.recommended));
    str = parts.join('<br /><br />');
    if (!str) return '';
  } else {
    str = String(raw);
  }
  if (typeof DOMParser === 'undefined') {
    return escapeText(str);
  }
  const doc = new DOMParser().parseFromString(str, 'text/html');
  let out = '';
  doc.body.childNodes.forEach((child) => {
    out += serializeSafeNode(child);
  });
  return out;
}
