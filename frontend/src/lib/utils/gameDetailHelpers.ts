import type { GameEntity, GamePageDetails } from '../types/game';
import { toSteamImageProxyUrl } from './mediaUtils';

export function formatGameSizeDisplay(g: GameEntity | null): string {
  if (!g) return '';
  if (g.sizeDisplay && g.sizeDisplay.trim() !== '' && g.sizeDisplay.toLowerCase() !== 'unknown') {
    return g.sizeDisplay;
  }
  if (g.sizeBytes && g.sizeBytes > 0) {
    const gb = g.sizeBytes / (1024 * 1024 * 1024);
    if (gb >= 1) return `${gb.toFixed(1)} GB`;
    const mb = g.sizeBytes / (1024 * 1024);
    return `${mb.toFixed(0)} MB`;
  }
  return '';
}

export function formatReviewsCountRu(count: number): string {
  if (!count || count <= 0) return '0 обзоров';
  const n = Math.abs(count) % 100;
  const n1 = n % 10;
  let word = 'обзоров';
  if (n > 10 && n < 20) {
    word = 'обзоров';
  } else if (n1 > 1 && n1 < 5) {
    word = 'обзора';
  } else if (n1 === 1) {
    word = 'обзор';
  }
  return `${count.toLocaleString('ru-RU')} ${word}`;
}

export function cleanSourceDisplayName(name: string): string {
  if (!name) return '';
  const firstPart = name.split('|')[0].trim();
  return firstPart || name;
}

export function getContrastTextColor(colorStr: string): string {
  let r = 102;
  let g = 192;
  let b = 244;
  if (!colorStr) return '#000000';
  if (colorStr.startsWith('#')) {
    const hex = colorStr.replace('#', '');
    if (hex.length === 3) {
      r = parseInt(hex[0] + hex[0], 16);
      g = parseInt(hex[1] + hex[1], 16);
      b = parseInt(hex[2] + hex[2], 16);
    } else if (hex.length >= 6) {
      r = parseInt(hex.slice(0, 2), 16);
      g = parseInt(hex.slice(2, 4), 16);
      b = parseInt(hex.slice(4, 6), 16);
    }
  } else if (colorStr.startsWith('rgb')) {
    const matches = colorStr.match(/\d+/g);
    if (matches && matches.length >= 3) {
      r = parseInt(matches[0], 10);
      g = parseInt(matches[1], 10);
      b = parseInt(matches[2], 10);
    }
  }
  const yiq = (r * 299 + g * 587 + b * 114) / 1000;
  return yiq >= 150 ? '#000000' : '#ffffff';
}

export function isHorizontalAssetUrl(url: string): boolean {
  if (!url) return false;
  return /capsule_231x87|capsule_616x353|capsule_467x181|header\.jpg|header_alt/i.test(url);
}

export function getPrimaryCoverUrl(
  g: GameEntity | null,
  pageDetails: GamePageDetails | null,
  imageLoadFailed: Record<string, boolean>
): string {
  if (!g) return '';
  if (pageDetails?.coverUrl && !imageLoadFailed[pageDetails.coverUrl]) {
    return pageDetails.coverUrl;
  }
  if (g.capsuleImage && !isHorizontalAssetUrl(g.capsuleImage) && !imageLoadFailed[g.capsuleImage]) {
    return g.capsuleImage;
  }
  if (g.steamAppId && g.steamAppId > 0) {
    const libUrl = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_600x900.jpg`;
    if (!imageLoadFailed[libUrl]) return libUrl;
    const akamaiUrl = `https://steamcdn-a.akamaihd.net/steam/apps/${g.steamAppId}/library_600x900.jpg`;
    if (!imageLoadFailed[akamaiUrl]) return akamaiUrl;
  }
  if (g.capsuleImage && !imageLoadFailed[g.capsuleImage]) return g.capsuleImage;
  if (g.headerImage && !imageLoadFailed[g.headerImage]) return g.headerImage;
  return '';
}

export function getHeaderBannerUrl(
  g: GameEntity | null,
  pageDetails: GamePageDetails | null,
  imageLoadFailed: Record<string, boolean>
): string {
  if (!g) return '';
  if (g.steamAppId && g.steamAppId > 0) {
    const header = toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg`,
      g.steamAppId,
      'header'
    );
    if (header && !imageLoadFailed[header]) return header;
  }
  if (g.headerImage && !imageLoadFailed[g.headerImage]) return g.headerImage;
  if (pageDetails?.bannerUrl && !imageLoadFailed[pageDetails.bannerUrl]) return pageDetails.bannerUrl;
  if (g.capsuleImage && !imageLoadFailed[g.capsuleImage]) return g.capsuleImage;
  return getPrimaryCoverUrl(g, pageDetails, imageLoadFailed);
}

export function getHeroBackgroundUrl(
  g: GameEntity | null,
  pageDetails: GamePageDetails | null,
  imageLoadFailed: Record<string, boolean>
): string {
  if (!g) return '';
  if (g.steamAppId && g.steamAppId > 0) {
    const heroUrl = toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_hero.jpg`,
      g.steamAppId,
      'background'
    );
    if (heroUrl && !imageLoadFailed[heroUrl]) return heroUrl;
  }
  if (pageDetails?.backgroundUrl && !imageLoadFailed[pageDetails.backgroundUrl]) {
    return pageDetails.backgroundUrl;
  }
  if (g.backgroundImage && !imageLoadFailed[g.backgroundImage]) {
    return g.backgroundImage;
  }
  if (g.steamAppId && g.steamAppId > 0) {
    const v6b = toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg`,
      g.steamAppId,
      'background'
    );
    if (v6b && !imageLoadFailed[v6b]) return v6b;
    const pageBg = toSteamImageProxyUrl(
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page.bg.jpg`,
      g.steamAppId,
      'background'
    );
    if (pageBg && !imageLoadFailed[pageBg]) return pageBg;
  }
  if (g.headerImage && !imageLoadFailed[g.headerImage]) {
    return g.headerImage;
  }
  if (g.screenshots && g.screenshots.length > 0 && !imageLoadFailed[g.screenshots[0]]) {
    return g.screenshots[0];
  }
  return '';
}
