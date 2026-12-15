/**
 * Fast catalog index, unified FTP+Torrent deduplication pool,
 * and favorite entity enrichment helpers.
 */
import type { GameEntity } from '../types/game';
import { cleanCanonicalKey, deduplicateGames } from './gameDeduplication';
import { getDisplayTitle } from './titleUtils';
import { sanitizeMediaUrl } from './mediaUtils';

export interface CatalogIndex {
  byId: Map<number, any>;
  byAppId: Map<number, any>;
  byTitle: Map<string, any>;
  byCanonical: Map<string, any>;
  all: any[];
}

function normTitle(raw: string | undefined | null): string {
  return (raw || '').replace(/\[.*?\]|\(.*?\)/g, '').trim().toLowerCase();
}

/**
 * Builds O(1) lookup maps across FTP and Torrent catalogs in a single pass.
 */
export function buildCatalogIndex(games: any[] = [], torrentGames: any[] = []): CatalogIndex {
  const byId = new Map<number, any>();
  const byAppId = new Map<number, any>();
  const byTitle = new Map<string, any>();
  const byCanonical = new Map<string, any>();
  const all: any[] = [];

  const indexList = (list: any[]) => {
    for (let i = 0; i < list.length; i++) {
      const g = list[i];
      if (!g) continue;
      all.push(g);
      const id = Number(g.id);
      const appId = Number(g.steamAppId);
      const display = (g.cleanTitle || g.steamTitle || '').toLowerCase().trim();
      const stripped = normTitle(display || g.rawName);
      const cKey = cleanCanonicalKey(g.cleanTitle || g.rawName || '');

      if (id > 0 && !byId.has(id)) byId.set(id, g);
      if (appId > 0 && !byAppId.has(appId)) byAppId.set(appId, g);
      if (display && !byTitle.has(display)) byTitle.set(display, g);
      if (stripped && !byTitle.has(stripped)) byTitle.set(stripped, g);
      if (cKey && !byCanonical.has(cKey)) byCanonical.set(cKey, g);
    }
  };

  if (Array.isArray(games) && games.length > 0) indexList(games);
  if (Array.isArray(torrentGames) && torrentGames.length > 0) indexList(torrentGames);

  return { byId, byAppId, byTitle, byCanonical, all };
}

/**
 * Finds the richest matching game entity in the catalog index.
 */
export function findGameInCatalog(
  index: CatalogIndex,
  query: { gameId?: number; steamAppId?: number; title?: string }
): any | null {
  if (query.gameId && index.byId.has(query.gameId)) {
    return index.byId.get(query.gameId) || null;
  }
  if (query.steamAppId && query.steamAppId > 0 && index.byAppId.has(query.steamAppId)) {
    return index.byAppId.get(query.steamAppId) || null;
  }
  if (query.title) {
    const exact = query.title.trim().toLowerCase();
    if (index.byTitle.has(exact)) return index.byTitle.get(exact) || null;
    const stripped = normTitle(query.title);
    if (stripped && index.byTitle.has(stripped)) return index.byTitle.get(stripped) || null;
    const cKey = cleanCanonicalKey(query.title);
    if (cKey && index.byCanonical.has(cKey)) return index.byCanonical.get(cKey) || null;
  }
  return null;
}

/**
 * Merges FTP and Torrent catalogs into one deduplicated pool while avoiding unnecessary re-dedup.
 */
export function mergeCatalogPools(games: any[] = [], torrentGames: any[] = []): any[] {
  const combined = [...(games || []), ...(torrentGames || [])].filter(Boolean);
  if (combined.length === 0) return [];
  const hasUndeduplicated = combined.some((g) => !Array.isArray(g.variants));
  if (!hasUndeduplicated && (games?.length === 0 || torrentGames?.length === 0)) {
    return combined;
  }
  return deduplicateGames(combined);
}

/**
 * Enriches a favorite DB row with live catalog metadata (artwork, movies, size, reviews).
 */
export function enrichFavoriteEntity(fav: any, index: CatalogIndex): GameEntity {
  const g = fav?.game || (fav?.cleanTitle ? fav : {});
  const gameId = Number(g.id || fav?.gameId || fav?.id || 0);
  const steamAppId = Number(g.steamAppId || fav?.steamAppId || 0);
  const rawDisplay = getDisplayTitle(g) || fav?.cleanTitle || g.rawName || '';

  const match = findGameInCatalog(index, {
    gameId: gameId > 0 ? gameId : undefined,
    steamAppId: steamAppId > 0 ? steamAppId : undefined,
    title: rawDisplay
  });

  const cap = sanitizeMediaUrl(
    g.capsuleImage || match?.capsuleImage || g.headerImage || match?.headerImage || g.backgroundImage || match?.backgroundImage || ''
  );
  const hdr = sanitizeMediaUrl(
    g.headerImage || match?.headerImage || g.capsuleImage || match?.capsuleImage || g.backgroundImage || match?.backgroundImage || ''
  );
  const bg = sanitizeMediaUrl(
    g.backgroundImage || match?.backgroundImage || g.headerImage || match?.headerImage || g.capsuleImage || match?.capsuleImage || ''
  );

  return {
    ...(match || {}),
    ...g,
    id: gameId || match?.id || 0,
    steamAppId: steamAppId || match?.steamAppId || 0,
    cleanTitle: rawDisplay || match?.cleanTitle || 'Игра',
    rawName: g.rawName || fav?.rawName || match?.rawName || rawDisplay,
    capsuleImage: cap,
    headerImage: hdr,
    backgroundImage: bg,
    shortDescription: g.shortDescription || match?.shortDescription || '',
    detailedDescription: g.detailedDescription || match?.detailedDescription || '',
    genres: g.genres || match?.genres || [],
    releaseDate: g.releaseDate || match?.releaseDate || '',
    developers: g.developers || match?.developers || [],
    publishers: g.publishers || match?.publishers || [],
    reviewPercent: g.reviewPercent ?? match?.reviewPercent ?? 0,
    reviewScoreDesc: g.reviewScoreDesc || match?.reviewScoreDesc || '',
    totalReviews: g.totalReviews ?? match?.totalReviews ?? 0,
    sizeBytes: g.sizeBytes || match?.sizeBytes || 0,
    sizeDisplay: g.sizeDisplay || match?.sizeDisplay || '',
    movies: g.movies && g.movies.length > 0 ? g.movies : match?.movies || [],
    screenshots: g.screenshots && g.screenshots.length > 0 ? g.screenshots : match?.screenshots || [],
    sourceType: g.sourceType || match?.sourceType || 'favorite',
    favoriteStatus: fav?.status || g.favoriteStatus || 'planned',
    updatedAt: fav?.updatedAt || g.updatedAt || match?.updatedAt,
    createdAt: fav?.createdAt || g.createdAt || match?.createdAt
  } as GameEntity;
}
