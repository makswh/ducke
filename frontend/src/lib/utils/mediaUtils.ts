/**
 * Shared media URL sanitization, Steam/SteamGridDB cover fallback,
 * movie stream picking, rating formatting, and monogram utilities.
 */
import type { SteamMovie } from '../types/game';
import { ResolveGameCover } from '../../../bindings/gamevault/steamapi';

const HORIZONTAL_ASSET_RE = /capsule_231x87|capsule_616x353|capsule_467x181|header\.jpg|header_alt/i;
const inFlightPortraitLookups = new Set<string>();

const ALLOWED_STEAM_IMAGE_HOSTS = new Set([
  'shared.steamstatic.com',
  'shared.akamai.steamstatic.com',
  'cdn.akamai.steamstatic.com',
  'cdn.cloudflare.steamstatic.com',
  'steamcdn-a.akamaihd.net',
  'media.steampowered.com',
  'avatars.steamstatic.com',
  'avatars.akamai.steamstatic.com',
  'cdn2.steamgriddb.com',
  'cdn.steamgriddb.com'
]);

const VIDEO_EXT_RE = /\.(m3u8|mpd|mp4|webm)(\?|$)/i;

function normalizeSteamCdnUrl(raw: string): string {
  let url = String(raw).trim().replace(/^http:\/\//i, 'https://');
  url = url.replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
  url = url.replace(/shared\.fastly\.steamstatic\.com/gi, 'shared.steamstatic.com');
  url = url.replace(/cdn\.fastly\.steamstatic\.com/gi, 'cdn.akamai.steamstatic.com');
  if (url.startsWith('//')) {
    url = 'https:' + url;
  }
  return url;
}

/**
 * Checks whether a URL points to an allowlisted Steam or SteamGridDB image host (excluding video streams).
 */
export function isSteamOrSgdbImageHost(raw: string | undefined | null): boolean {
  if (!raw) return false;
  const s = String(raw).trim();
  if (s.startsWith('/api/steam-image')) return false;
  const normalized = normalizeSteamCdnUrl(s);
  if (VIDEO_EXT_RE.test(normalized)) return false;
  try {
    const parsed = new URL(normalized);
    if (parsed.protocol !== 'https:') return false;
    return ALLOWED_STEAM_IMAGE_HOSTS.has(parsed.hostname.toLowerCase());
  } catch {
    return false;
  }
}

/**
 * Wraps an allowlisted Steam/SteamGridDB image URL in the local /api/steam-image proxy
 * so WebView serves from local/P2P cache and honors CommunityOnly mode.
 */
export function toSteamImageProxyUrl(
  raw: string | undefined | null,
  appId?: number,
  kind?: string
): string {
  if (!raw) return '';
  const s = String(raw).trim();
  if (!s) return '';
  if (s.startsWith('/api/steam-image')) return s;
  const normalized = normalizeSteamCdnUrl(s);
  if (!isSteamOrSgdbImageHost(normalized)) {
    return '';
  }
  const params = new URLSearchParams({ url: normalized });
  if (appId && appId !== 0) params.set('appId', String(appId));
  if (kind) params.set('kind', kind);
  return `/api/steam-image?${params.toString()}`;
}

function unwrapSteamImageProxyUrl(src: string): string {
  if (!src || !src.includes('/api/steam-image')) return src;
  try {
    const parsed = new URL(src, window.location.origin);
    return parsed.searchParams.get('url') || src;
  } catch {
    return src;
  }
}

/**
 * Normalizes media URLs, switches deprecated Fastly Steam mirrors to Akamai,
 * and proxies Steam/SteamGridDB image assets through /api/steam-image.
 * Video streams (.m3u8/.mp4/.webm, video.akamai.steamstatic.com) are left direct.
 */
export function sanitizeMediaUrl(raw: string | undefined | null): string {
  if (!raw) return '';
  const s = String(raw).trim();
  if (!s) return '';
  if (s.startsWith('/api/steam-image')) return s;
  const url = normalizeSteamCdnUrl(s);
  if (isSteamOrSgdbImageHost(url)) {
    return toSteamImageProxyUrl(url);
  }
  return url;
}

export function isHorizontalAsset(url: string | undefined | null): boolean {
  if (!url) return false;
  return HORIZONTAL_ASSET_RE.test(url);
}

/**
 * Selects the best playable stream URL from a SteamMovie (HLS H.264 first, then MP4/WebM).
 */
export function pickMovieSource(m: SteamMovie | undefined | null): string {
  if (!m) return '';
  if (m.hls) return sanitizeMediaUrl(m.hls);
  if (m.mp4 && !m.mp4.includes('/apps/') && !m.mp4.includes('movie_max.mp4')) {
    return sanitizeMediaUrl(m.mp4);
  }
  if (m.webm) return sanitizeMediaUrl(m.webm);
  if (m.mp4) return sanitizeMediaUrl(m.mp4);
  return '';
}

/**
 * Resolves vertical 2:3 poster artwork URL for a game card or detail cover.
 */
export function getVerticalCoverUrl(
  g: any,
  brokenMap: Record<string, boolean> = {},
  pageCoverUrl?: string
): string {
  if (!g) return '';
  if (g.capsuleImage && !isHorizontalAsset(g.capsuleImage) && !brokenMap[g.capsuleImage]) {
    return sanitizeMediaUrl(g.capsuleImage);
  }
  if (pageCoverUrl && !isHorizontalAsset(pageCoverUrl) && !brokenMap[pageCoverUrl]) {
    return sanitizeMediaUrl(pageCoverUrl);
  }
  if (g.steamAppId && g.steamAppId > 0 && !brokenMap[`steam_${g.steamAppId}`]) {
    return toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_600x900.jpg`,
      g.steamAppId,
      'cover'
    );
  }
  if (g.libraryCover && !isHorizontalAsset(g.libraryCover) && !brokenMap[g.libraryCover]) {
    return sanitizeMediaUrl(g.libraryCover);
  }
  if (g.coverUrl && !isHorizontalAsset(g.coverUrl) && !brokenMap[g.coverUrl]) {
    return sanitizeMediaUrl(g.coverUrl);
  }
  if (g.capsuleImage && !brokenMap[g.capsuleImage]) {
    return sanitizeMediaUrl(g.capsuleImage);
  }
  if (g.headerImage && !brokenMap[g.headerImage]) {
    return sanitizeMediaUrl(g.headerImage);
  }
  return '';
}

/**
 * Resolves wide backdrop URL for hero / detail backgrounds.
 */
export function getHeroBackdropUrl(
  g: any,
  opts?: { screenshotPreview?: string | null; pageBackgroundUrl?: string | null; brokenMap?: Record<string, boolean> }
): string {
  if (opts?.screenshotPreview) return sanitizeMediaUrl(opts.screenshotPreview);
  const broken = opts?.brokenMap || {};
  if (opts?.pageBackgroundUrl && !broken[opts.pageBackgroundUrl]) {
    return sanitizeMediaUrl(opts.pageBackgroundUrl);
  }
  if (!g) return '';
  if (g.backgroundImage && !broken[g.backgroundImage]) return sanitizeMediaUrl(g.backgroundImage);
  if (g.headerImage && !broken[g.headerImage]) return sanitizeMediaUrl(g.headerImage);
  if (g.steamAppId && g.steamAppId > 0) {
    return toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg`,
      g.steamAppId,
      'background'
    );
  }
  if (Array.isArray(g.screenshots) && g.screenshots.length > 0 && g.screenshots[0]) {
    return sanitizeMediaUrl(g.screenshots[0]);
  }
  return '';
}

/**
 * Resolves Steam logo PNG URL when steamAppId is valid.
 */
export function getSteamLogoUrl(steamAppId: number | undefined | null): string {
  if (!steamAppId || steamAppId <= 0) return '';
  return toSteamImageProxyUrl(
    `https://shared.steamstatic.com/store_item_assets/steam/apps/${steamAppId}/logo.png`,
    steamAppId,
    'logo'
  );
}

/**
 * Cascade error handler for 2:3 portrait covers:
 * tries Steam CDN mirrors -> local capsule fallback -> SteamGridDB via backend.
 */
export async function handlePortraitCoverError(
  e: Event,
  game: any,
  onAllFailed: (gameKey: string, game: any) => void
): Promise<void> {
  const target = e.currentTarget as HTMLImageElement | null;
  if (!target || !game) return;
  const appId = game.steamAppId;
  const currentSrc = target.src || '';
  const innerUrl = unwrapSteamImageProxyUrl(currentSrc);
  const gameKey = String(game.id || game.rawName || game.folderName || '');

  if (appId && appId > 0) {
    if (innerUrl.includes('shared.steamstatic.com')) {
      target.src = toSteamImageProxyUrl(
        `https://steamcdn-a.akamaihd.net/steam/apps/${appId}/library_600x900.jpg`,
        appId,
        'cover'
      );
      return;
    }
    if (innerUrl.includes('steamcdn-a.akamaihd.net')) {
      target.src = toSteamImageProxyUrl(
        `https://cdn.cloudflare.steamstatic.com/steam/apps/${appId}/library_600x900.jpg`,
        appId,
        'cover'
      );
      return;
    }
    if (innerUrl.includes('cdn.cloudflare.steamstatic.com')) {
      target.src = toSteamImageProxyUrl(
        `https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/${appId}/library_600x900_2x.jpg`,
        appId,
        'cover'
      );
      return;
    }
  }

  if (game.capsuleImage && !isHorizontalAsset(game.capsuleImage) && innerUrl !== normalizeSteamCdnUrl(game.capsuleImage)) {
    target.src = sanitizeMediaUrl(game.capsuleImage);
    return;
  }

  if (gameKey && !inFlightPortraitLookups.has(gameKey)) {
    inFlightPortraitLookups.add(gameKey);
    try {
      const cleanTitle = game.cleanTitle || game.steamTitle || game.rawName || '';
      if (cleanTitle) {
        const sgdbUrl = await ResolveGameCover(game.id || 0, cleanTitle, game.steamAppId || 0);
        if (sgdbUrl && sgdbUrl !== currentSrc) {
          target.src = sanitizeMediaUrl(sgdbUrl);
          return;
        }
      }
    } catch {
      // Fallback to monogram below
    }
  }

  onAllFailed(gameKey, game);
}

/**
 * Returns 1-2 uppercase initials for clean console monogram fallback cards.
 */
export function getInitials(title: string | undefined | null): string {
  if (!title) return 'D';
  const clean = title.replace(/[^a-zA-Zа-яА-Я0-9\s]/g, '').trim();
  const words = clean.split(/\s+/).filter(Boolean);
  if (words.length >= 2) {
    return (words[0][0] + words[1][0]).toUpperCase();
  }
  return clean.slice(0, 2).toUpperCase() || 'D';
}

export function formatReleaseYear(rawDate: string | undefined | null): string {
  if (!rawDate) return '';
  const match = rawDate.match(/\b(19\d\d|20\d\d)\b/);
  return match ? match[0] : rawDate;
}

export function formatSteamRatingText(game: any): string {
  if (!game) return '';
  const desc = (game.reviewScoreDesc || '').trim();
  const percent = typeof game.reviewPercent === 'number' ? game.reviewPercent : 0;

  if (desc) {
    const lower = desc.toLowerCase();
    if (lower.includes('крайне полож') || lower.includes('overwhelmingly positive')) return 'Крайне положительные';
    if (lower.includes('очень полож') || lower.includes('very positive')) return 'Очень положительные';
    if (lower.includes('в основном полож') || lower.includes('mostly positive')) return 'В основном положительные';
    if (lower.includes('полож') || lower.includes('positive')) return 'Положительные';
    if (lower.includes('смешан') || lower.includes('mixed')) return 'Смешанные';
    if (lower.includes('крайне отриц') || lower.includes('overwhelmingly negative')) return 'Крайне отрицательные';
    if (lower.includes('очень отриц') || lower.includes('very negative')) return 'Очень отрицательные';
    if (lower.includes('в основном отриц') || lower.includes('mostly negative')) return 'В основном отрицательные';
    if (lower.includes('отриц') || lower.includes('negative')) return 'Отрицательные';
    if (/[а-яА-ЯёЁ]/.test(desc)) return desc;
  }

  if (percent > 0) {
    if (percent >= 95) return 'Крайне положительные';
    if (percent >= 80) return 'Очень положительные';
    if (percent >= 70) return 'Положительные';
    if (percent >= 40) return 'Смешанные';
    if (percent >= 20) return 'В основном отрицательные';
    return 'Крайне отрицательные';
  }

  return '';
}

export function getRatingColor(percentOrGame: number | any): string {
  const percent = typeof percentOrGame === 'number' ? percentOrGame : (percentOrGame?.reviewPercent ?? percentOrGame?.ratingPercent ?? 0);
  const desc = typeof percentOrGame === 'object' && percentOrGame ? (percentOrGame.reviewScoreDesc || '').toLowerCase() : '';
  if (desc.includes('отриц') || desc.includes('negative') || (percent > 0 && percent < 40)) {
    return 'text-rose-400';
  }
  if (desc.includes('смешан') || desc.includes('mixed') || (percent >= 40 && percent < 70)) {
    return 'text-amber-400';
  }
  if (typeof percent !== 'number' || percent <= 0) return 'text-muted';
  return 'text-accent';
}

export function getFavoriteStatusLabel(status: string | undefined | null): string {
  switch (status) {
    case 'planned':
      return 'В планах';
    case 'playing':
      return 'Прохожу';
    case 'completed':
      return 'Прошел';
    default:
      return 'В планах';
  }
}

export function getFavoriteStatusTextClass(status: string | undefined | null): string {
  switch (status) {
    case 'playing':
      return 'text-accent';
    case 'completed':
      return 'text-emerald-400';
    case 'planned':
    default:
      return 'text-amber-400';
  }
}
