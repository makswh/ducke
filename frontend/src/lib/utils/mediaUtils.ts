/**
 * Shared media URL sanitization, Steam/SteamGridDB cover fallback,
 * movie stream picking, rating formatting, and monogram utilities.
 */
import type { SteamMovie } from '../types/game';

const HORIZONTAL_ASSET_RE = /capsule_231x87|capsule_616x353|capsule_467x181|header\.jpg|header_alt/i;
const inFlightPortraitLookups = new Set<string>();

/**
 * Normalizes media URLs and switches deprecated Fastly Steam mirrors to Akamai.
 */
export function sanitizeMediaUrl(raw: string | undefined | null): string {
  if (!raw) return '';
  let url = String(raw).trim().replace(/^http:\/\//i, 'https://');
  url = url.replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
  url = url.replace(/shared\.fastly\.steamstatic\.com/gi, 'shared.steamstatic.com');
  url = url.replace(/cdn\.fastly\.steamstatic\.com/gi, 'cdn.akamai.steamstatic.com');
  if (url.startsWith('//')) {
    url = 'https:' + url;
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
    return `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_600x900.jpg`;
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
    return `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg`;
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
  return `https://shared.steamstatic.com/store_item_assets/steam/apps/${steamAppId}/logo.png`;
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
  const gameKey = String(game.id || game.rawName || game.folderName || '');

  if (appId && appId > 0) {
    if (currentSrc.includes('shared.steamstatic.com')) {
      target.src = `https://steamcdn-a.akamaihd.net/steam/apps/${appId}/library_600x900.jpg`;
      return;
    }
    if (currentSrc.includes('steamcdn-a.akamaihd.net')) {
      target.src = `https://cdn.cloudflare.steamstatic.com/steam/apps/${appId}/library_600x900.jpg`;
      return;
    }
    if (currentSrc.includes('cdn.cloudflare.steamstatic.com')) {
      target.src = `https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/${appId}/library_600x900_2x.jpg`;
      return;
    }
  }

  if (game.capsuleImage && !isHorizontalAsset(game.capsuleImage) && currentSrc !== game.capsuleImage) {
    target.src = sanitizeMediaUrl(game.capsuleImage);
    return;
  }

  if (gameKey && !inFlightPortraitLookups.has(gameKey)) {
    inFlightPortraitLookups.add(gameKey);
    try {
      const app = typeof window !== 'undefined' ? (window as any)?.go?.main?.App : null;
      const cleanTitle = game.cleanTitle || game.steamTitle || game.rawName || '';
      if (app && typeof app.ResolveGameCover === 'function' && cleanTitle) {
        const sgdbUrl = await app.ResolveGameCover(game.id || 0, cleanTitle, game.steamAppId || 0);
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
  if (typeof percent !== 'number' || percent <= 0) return 'text-[#8e95a2]';
  return 'text-[#66c0f4]';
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
      return 'text-sky-400';
    case 'completed':
      return 'text-emerald-400';
    case 'planned':
    default:
      return 'text-amber-400';
  }
}
