import type { GameEntity } from '../types/game';
import { getDisplayTitle } from './titleUtils';
import { getGameUpdatedTime } from './dateUtils';

export interface GenreCategoryDef {
  id: string;
  label: string;
  keywords: string[];
}

export const STOREFRONT_CATEGORIES: GenreCategoryDef[] = [
  { id: 'rpg', label: 'RPG', keywords: ['rpg', 'ролевая', 'ролевые', 'jrpg', 'action rpg', 'crpg'] },
  { id: 'action', label: 'Экшен', keywords: ['action', 'экшен', 'боевик', 'shooter', 'шутер', 'слэшер', 'hack and slash'] },
  { id: 'indie', label: 'Инди', keywords: ['indie', 'инди'] },
  { id: 'strategy', label: 'Стратегии', keywords: ['strategy', 'стратегия', 'стратегии', 'rts', 'turn-based', 'тактика', '4x'] },
  { id: 'adventure', label: 'Приключения', keywords: ['adventure', 'приключение', 'приключения', 'story rich', 'сюжет'] },
  { id: 'simulation', label: 'Симуляторы', keywords: ['simulation', 'симулятор', 'симуляторы', 'sandbox', 'песочница', 'выживание', 'survival'] },
  { id: 'horror', label: 'Хоррор', keywords: ['horror', 'хоррор', 'ужасы', 'psychological horror', 'survival horror'] },
  { id: 'coop', label: 'Кооператив', keywords: ['co-op', 'coop', 'кооператив', 'multiplayer', 'мультиплеер', 'совместная'] }
];

export interface GenreTileStat {
  id: string;
  label: string;
  count: number;
  previewImages: string[];
}

export interface PreparedGame {
  game: GameEntity;
  id: number;
  title: string;
  titleKey: string;
  updatedMs: number;
  qualityScore: number;
  genresLower: string[];
  tagsLower: string[];
  hasWideArt: boolean;
  isGamepad: boolean;
  sizeBytes: number;
  reviewPercent: number;
  totalReviews: number;
  metacriticScore: number;
}

export interface PreparedStorefrontPool {
  items: PreparedGame[];
  byId: Map<number, GameEntity>;
  byAppId: Map<number, GameEntity>;
  byTitleKey: Map<string, GameEntity>;
  byRecent: PreparedGame[];
  byQuality: PreparedGame[];
  byTopRated: PreparedGame[];
  byHiddenGems: PreparedGame[];
  byGamepad: PreparedGame[];
  byCompact: PreparedGame[];
  genreTiles: GenreTileStat[];
}

/**
 * Filter games that have valid visuals (capsule, header, background, or Steam AppID CDN cover)
 */
export function hasValidCover(game: GameEntity): boolean {
  if (!game) return false;
  if (game.steamAppId && game.steamAppId > 0) return true;
  return !!(
    (game.capsuleImage && game.capsuleImage.startsWith('http')) ||
    (game.headerImage && game.headerImage.startsWith('http')) ||
    (game.backgroundImage && game.backgroundImage.startsWith('http'))
  );
}

/**
 * Normalizes title for deduplication comparison
 */
export function normalizeTitleKey(title: string): string {
  if (!title) return '';
  return title
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, '')
    .trim();
}

export function gameMatchesKeywords(game: GameEntity, keywords: string[]): boolean {
  if (!game || !keywords || keywords.length === 0) return false;
  const genres = Array.isArray(game.genres) ? game.genres : [];
  const tags = Array.isArray(game.tags) ? game.tags : [];
  if (genres.length === 0 && tags.length === 0) return false;

  for (let i = 0; i < genres.length; i++) {
    const val = genres[i].toLowerCase();
    for (let k = 0; k < keywords.length; k++) {
      if (val.includes(keywords[k])) return true;
    }
  }
  for (let i = 0; i < tags.length; i++) {
    const val = tags[i].toLowerCase();
    for (let k = 0; k < keywords.length; k++) {
      if (val.includes(keywords[k])) return true;
    }
  }
  return false;
}

export function preparedMatchesKeywords(item: PreparedGame, keywords: string[]): boolean {
  const genres = item.genresLower;
  const tags = item.tagsLower;
  if (genres.length === 0 && tags.length === 0) return false;

  for (let i = 0; i < genres.length; i++) {
    const val = genres[i];
    for (let k = 0; k < keywords.length; k++) {
      if (val.includes(keywords[k])) return true;
    }
  }
  for (let i = 0; i < tags.length; i++) {
    const val = tags[i];
    for (let k = 0; k < keywords.length; k++) {
      if (val.includes(keywords[k])) return true;
    }
  }
  return false;
}

export function isGamepadFriendly(game: GameEntity): boolean {
  if (!game) return false;
  if (game.controllerSupport && game.controllerSupport.toLowerCase() === 'full') return true;
  const tags = Array.isArray(game.tags) ? game.tags : [];
  for (let i = 0; i < tags.length; i++) {
    const t = tags[i].toLowerCase();
    if (t.includes('контроллер') || t.includes('controller') || t.includes('gamepad')) {
      return true;
    }
  }
  return false;
}

function computeQualityScore(g: GameEntity): number {
  const pct = g.reviewPercent || 0;
  const count = g.totalReviews || 0;
  return pct * Math.log10(Math.max(10, count)) + (g.metacriticScore || 0) * 0.5;
}

const TEN_GB_BYTES = 10 * 1024 * 1024 * 1024;

const MAX_CATEGORY_COVER_POOL = 16;

interface GenreBucket {
  cat: (typeof STOREFRONT_CATEGORIES)[number];
  count: number;
  top: { score: number; img: string }[];
}

function pushTopCategoryCover(
  top: { score: number; img: string }[],
  score: number,
  img: string
): void {
  if (!img || score < 0) return;
  for (let i = 0; i < top.length; i++) {
    if (top[i].img === img) return;
  }
  if (top.length < MAX_CATEGORY_COVER_POOL) {
    top.push({ score, img });
    top.sort((a, b) => b.score - a.score);
  } else if (score > top[top.length - 1].score) {
    top[top.length - 1] = { score, img };
    top.sort((a, b) => b.score - a.score);
  }
}

function finalizeGenreTiles(buckets: GenreBucket[]): GenreTileStat[] {
  const usedCovers = new Set<string>();
  return buckets.map((b) => {
    const pool = b.top.slice();
    for (let i = pool.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      const tmp = pool[i];
      pool[i] = pool[j];
      pool[j] = tmp;
    }
    const uniqueIdx = pool.findIndex((item) => !usedCovers.has(item.img));
    if (uniqueIdx > 0) {
      const [picked] = pool.splice(uniqueIdx, 1);
      pool.unshift(picked);
    }
    if (pool.length > 0) {
      usedCovers.add(pool[0].img);
    }
    return {
      id: b.cat.id,
      label: b.cat.label,
      count: b.count,
      previewImages: pool.map((t) => t.img)
    };
  });
}

/**
 * Single-pass O(N) precomputation of normalized keys, timestamps, quality scores,
 * genre counts, and pre-sorted buckets so Storefront shelves execute in < 1ms.
 */
export function prepareStorefrontPool(games: GameEntity[]): PreparedStorefrontPool {
  const byId = new Map<number, GameEntity>();
  const byAppId = new Map<number, GameEntity>();
  const byTitleKey = new Map<string, GameEntity>();
  const items: PreparedGame[] = [];

  const buckets: GenreBucket[] = STOREFRONT_CATEGORIES.map((cat) => ({
    cat,
    count: 0,
    top: []
  }));

  const topRatedBucket: PreparedGame[] = [];
  const hiddenGemsBucket: PreparedGame[] = [];
  const gamepadBucket: PreparedGame[] = [];
  const compactBucket: PreparedGame[] = [];

  if (Array.isArray(games)) {
    for (let i = 0; i < games.length; i++) {
      const g = games[i];
      if (!g) continue;

      const title = getDisplayTitle(g);
      const titleKey = normalizeTitleKey(title);

      if (g.id > 0 && !byId.has(g.id)) byId.set(g.id, g);
      if (g.steamAppId > 0 && !byAppId.has(g.steamAppId)) byAppId.set(g.steamAppId, g);
      if (titleKey && !byTitleKey.has(titleKey)) byTitleKey.set(titleKey, g);

      if (!title || !hasValidCover(g)) continue;

      const genres = Array.isArray(g.genres) ? g.genres : [];
      const tags = Array.isArray(g.tags) ? g.tags : [];
      const genresLower = new Array<string>(genres.length);
      for (let j = 0; j < genres.length; j++) genresLower[j] = genres[j].toLowerCase();
      const tagsLower = new Array<string>(tags.length);
      for (let j = 0; j < tags.length; j++) tagsLower[j] = tags[j].toLowerCase();

      let isGamepad = !!(g.controllerSupport && g.controllerSupport.toLowerCase() === 'full');
      if (!isGamepad) {
        for (let j = 0; j < tagsLower.length; j++) {
          const t = tagsLower[j];
          if (t.includes('контроллер') || t.includes('controller') || t.includes('gamepad')) {
            isGamepad = true;
            break;
          }
        }
      }

      const pct = g.reviewPercent || 0;
      const count = g.totalReviews || 0;
      const meta = g.metacriticScore || 0;
      const qualityScore = pct * Math.log10(Math.max(10, count)) + meta * 0.5;
      const updatedMs = getGameUpdatedTime(g);
      const hasWideArt = !!(
        (g.headerImage && g.headerImage.startsWith('http')) ||
        (g.backgroundImage && g.backgroundImage.startsWith('http'))
      );
      const sizeBytes = g.sizeBytes || 0;

      const prep: PreparedGame = {
        game: g,
        id: g.id,
        title,
        titleKey,
        updatedMs,
        qualityScore,
        genresLower,
        tagsLower,
        hasWideArt,
        isGamepad,
        sizeBytes,
        reviewPercent: pct,
        totalReviews: count,
        metacriticScore: meta
      };

      items.push(prep);

      if (pct >= 80 && count >= 50) topRatedBucket.push(prep);
      if (pct >= 85 && count >= 30 && count <= 2500) hiddenGemsBucket.push(prep);
      if (isGamepad) gamepadBucket.push(prep);
      if (sizeBytes > 0 && sizeBytes <= TEN_GB_BYTES) compactBucket.push(prep);

      // Accumulate genre tile stats in the same pass
      if (genresLower.length > 0 || tagsLower.length > 0) {
        const img = g.headerImage || g.capsuleImage || g.backgroundImage || '';
        for (let bIdx = 0; bIdx < buckets.length; bIdx++) {
          const bucket = buckets[bIdx];
          if (!preparedMatchesKeywords(prep, bucket.cat.keywords)) continue;
          bucket.count++;
          if (img) {
            pushTopCategoryCover(bucket.top, qualityScore, img);
          }
        }
      }
    }
  }

  // Sort using purely precomputed numeric fields (zero regexes or Date.parse in comparators)
  const byRecent = items.slice().sort((a, b) => {
    if (b.updatedMs !== a.updatedMs) return b.updatedMs - a.updatedMs;
    return b.id - a.id;
  });

  const byQuality = items.slice().sort((a, b) => {
    if (b.qualityScore !== a.qualityScore) return b.qualityScore - a.qualityScore;
    return b.updatedMs - a.updatedMs;
  });

  const byTopRated = topRatedBucket.sort((a, b) => {
    const sa = a.reviewPercent * 1000 + Math.min(500, a.totalReviews);
    const sb = b.reviewPercent * 1000 + Math.min(500, b.totalReviews);
    return sb - sa;
  });

  const byHiddenGems = hiddenGemsBucket.sort((a, b) => {
    const sa = a.reviewPercent * 10 + Math.min(100, a.metacriticScore);
    const sb = b.reviewPercent * 10 + Math.min(100, b.metacriticScore);
    if (sb !== sa) return sb - sa;
    return b.totalReviews - a.totalReviews;
  });

  const byGamepad = gamepadBucket.sort((a, b) => {
    if (b.qualityScore !== a.qualityScore) return b.qualityScore - a.qualityScore;
    return b.updatedMs - a.updatedMs;
  });

  const byCompact = compactBucket.sort((a, b) => {
    const aGood = a.reviewPercent >= 75 ? 1 : 0;
    const bGood = b.reviewPercent >= 75 ? 1 : 0;
    if (bGood !== aGood) return bGood - aGood;
    if (b.qualityScore !== a.qualityScore) return b.qualityScore - a.qualityScore;
    return b.updatedMs - a.updatedMs;
  });

  const genreTiles = finalizeGenreTiles(buckets);

  return {
    items,
    byId,
    byAppId,
    byTitleKey,
    byRecent,
    byQuality,
    byTopRated,
    byHiddenGems,
    byGamepad,
    byCompact,
    genreTiles
  };
}

/**
 * O(K) deduplicated picker from a pre-sorted PreparedGame array.
 */
export function pickFromPrepared(
  sortedItems: PreparedGame[],
  limit: number,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  const result: GameEntity[] = [];
  for (let i = 0; i < sortedItems.length; i++) {
    const item = sortedItems[i];
    if (seenIds.has(item.id)) continue;
    if (item.titleKey && seenKeys.has(item.titleKey)) continue;
    if (isExcluded && isExcluded(item.game)) continue;

    result.push(item.game);
    seenIds.add(item.id);
    if (item.titleKey) seenKeys.add(item.titleKey);
    if (result.length >= limit) break;
  }
  return result;
}

/**
 * Early-exit category picker from pre-sorted quality items.
 */
export function pickCategoryFromPrepared(
  pool: PreparedStorefrontPool,
  keywords: string[],
  limit: number,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  const lowerKw = keywords.map((k) => k.toLowerCase());
  const seenKeys = new Set<string>();
  const result: GameEntity[] = [];
  const src = pool.byQuality;

  for (let i = 0; i < src.length; i++) {
    const item = src[i];
    if (item.titleKey && seenKeys.has(item.titleKey)) continue;
    if (isExcluded && isExcluded(item.game)) continue;
    if (!preparedMatchesKeywords(item, lowerKw)) continue;

    result.push(item.game);
    if (item.titleKey) seenKeys.add(item.titleKey);
    if (result.length >= limit) break;
  }
  return result;
}

function collectDeduplicated(
  candidates: GameEntity[],
  limit: number,
  seenIds: Set<number>,
  seenKeys: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  const result: GameEntity[] = [];
  for (const g of candidates) {
    if (!g || seenIds.has(g.id) || (isExcluded && isExcluded(g))) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    result.push(g);
    seenIds.add(g.id);
    if (key) seenKeys.add(key);
    if (result.length >= limit) break;
  }
  return result;
}

/**
 * Featured games for the top Hero carousel.
 */
export function getHeroFeaturedGames(
  games: GameEntity[],
  limit: number = 8,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; score: number; updated: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || (isExcluded && isExcluded(g))) continue;
    const hasImage = !!(
      (g.headerImage && g.headerImage.startsWith('http')) ||
      (g.backgroundImage && g.backgroundImage.startsWith('http'))
    );
    const hasScreens = Array.isArray(g.screenshots) && g.screenshots.length >= 2;
    const hasTitle = !!getDisplayTitle(g);
    if (!hasImage || (!hasScreens && !g.shortDescription) || !hasTitle) continue;

    decorated.push({
      g,
      score: (g.reviewPercent || 0) * Math.log10(Math.max(10, g.totalReviews || 1)),
      updated: getGameUpdatedTime(g)
    });
  }

  decorated.sort((a, b) => (b.score !== a.score ? b.score - a.score : b.updated - a.updated));
  return collectDeduplicated(decorated.map((d) => d.g), limit, new Set(), new Set(), isExcluded);
}

/**
 * Top rated games (Steam reviews >= 80% or high score), excluding games already shown.
 */
export function getTopRatedGames(
  games: GameEntity[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; score: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || (isExcluded && isExcluded(g))) continue;
    const pct = g.reviewPercent || 0;
    const count = g.totalReviews || 0;
    if (pct < 80 || count < 50 || !hasValidCover(g)) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({ g, score: pct * 1000 + Math.min(500, count) });
  }

  decorated.sort((a, b) => b.score - a.score);
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

/**
 * Recently added/updated games, excluding games already shown.
 */
export function getRecentGames(
  games: GameEntity[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; updated: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({ g, updated: getGameUpdatedTime(g) });
  }

  decorated.sort((a, b) => (b.updated !== a.updated ? b.updated - a.updated : (b.g.id || 0) - (a.g.id || 0)));
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

/**
 * Hidden Gems: high Steam rating (>= 85%) with modest review counts (30..2500).
 */
export function getHiddenGems(
  games: GameEntity[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; score: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    const pct = g.reviewPercent || 0;
    const count = g.totalReviews || 0;
    if (pct < 85 || count < 30 || count > 2500) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({ g, score: pct * 10 + Math.min(100, g.metacriticScore || 0) });
  }

  decorated.sort((a, b) => (b.score !== a.score ? b.score - a.score : (b.g.totalReviews || 0) - (a.g.totalReviews || 0)));
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

/**
 * Games with full controller / gamepad support.
 */
export function getGamepadReadyGames(
  games: GameEntity[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; score: number; updated: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    if (!isGamepadFriendly(g)) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({ g, score: computeQualityScore(g), updated: getGameUpdatedTime(g) });
  }

  decorated.sort((a, b) => (b.score !== a.score ? b.score - a.score : b.updated - a.updated));
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

/**
 * Compact games up to 10 GB, prioritizing well-reviewed titles.
 */
export function getCompactHits(
  games: GameEntity[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const decorated: { g: GameEntity; good: number; score: number; updated: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    if (!g.sizeBytes || g.sizeBytes <= 0 || g.sizeBytes > TEN_GB_BYTES) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({
      g,
      good: (g.reviewPercent || 0) >= 75 ? 1 : 0,
      score: computeQualityScore(g),
      updated: getGameUpdatedTime(g)
    });
  }

  decorated.sort((a, b) => {
    if (b.good !== a.good) return b.good - a.good;
    if (b.score !== a.score) return b.score - a.score;
    return b.updated - a.updated;
  });
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

/**
 * Filter games by specific genre or tag keywords with deduplication
 */
export function getGamesByGenre(
  games: GameEntity[],
  keywords: string[],
  limit: number = 18,
  seenIds: Set<number> = new Set(),
  seenKeys: Set<string> = new Set(),
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0 || !keywords || keywords.length === 0) return [];

  const lowerKeywords = keywords.map((k) => k.toLowerCase());
  const decorated: { g: GameEntity; score: number; updated: number }[] = [];

  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    if (!gameMatchesKeywords(g, lowerKeywords)) continue;
    const key = normalizeTitleKey(getDisplayTitle(g));
    if (key && seenKeys.has(key)) continue;

    decorated.push({ g, score: computeQualityScore(g), updated: getGameUpdatedTime(g) });
  }

  decorated.sort((a, b) => (b.score !== a.score ? b.score - a.score : b.updated - a.updated));
  return collectDeduplicated(decorated.map((d) => d.g), limit, seenIds, seenKeys, isExcluded);
}

export function getIndieHighlights(
  games: GameEntity[],
  limit: number = 18,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  return getGamesByGenre(games, ['indie', 'инди'], limit, seenIds, seenKeys, isExcluded);
}

export function getRpgHighlights(
  games: GameEntity[],
  limit: number = 18,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  return getGamesByGenre(games, ['rpg', 'ролевая', 'ролевые'], limit, seenIds, seenKeys, isExcluded);
}

export function getActionHighlights(
  games: GameEntity[],
  limit: number = 18,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  return getGamesByGenre(games, ['action', 'экшен', 'боевик', 'shooter', 'шутер'], limit, seenIds, seenKeys, isExcluded);
}

export function getStrategyHighlights(
  games: GameEntity[],
  limit: number = 18,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  return getGamesByGenre(games, ['strategy', 'стратегия', 'стратегии'], limit, seenIds, seenKeys, isExcluded);
}

/**
 * Single-pass computation of category counts and preview cover images for category tiles.
 */
export function getGenreTileStats(
  games: GameEntity[],
  isExcluded?: (g: GameEntity) => boolean
): GenreTileStat[] {
  const buckets: GenreBucket[] = STOREFRONT_CATEGORIES.map((cat) => ({
    cat,
    count: 0,
    top: []
  }));

  if (!games || games.length === 0) {
    return buckets.map((b) => ({ id: b.cat.id, label: b.cat.label, count: 0, previewImages: [] }));
  }

  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || (isExcluded && isExcluded(g))) continue;

    const genres = Array.isArray(g.genres) ? g.genres : [];
    const tags = Array.isArray(g.tags) ? g.tags : [];
    if (genres.length === 0 && tags.length === 0) continue;

    const combinedLower: string[] = [];
    for (let j = 0; j < genres.length; j++) combinedLower.push(genres[j].toLowerCase());
    for (let j = 0; j < tags.length; j++) combinedLower.push(tags[j].toLowerCase());

    const img = g.headerImage || g.capsuleImage || g.backgroundImage || '';
    const score = img ? computeQualityScore(g) : -1;

    for (let bIdx = 0; bIdx < buckets.length; bIdx++) {
      const bucket = buckets[bIdx];
      const kw = bucket.cat.keywords;
      let matched = false;
      for (let c = 0; c < combinedLower.length && !matched; c++) {
        const text = combinedLower[c];
        for (let k = 0; k < kw.length; k++) {
          if (text.includes(kw[k])) {
            matched = true;
            break;
          }
        }
      }
      if (!matched) continue;

      bucket.count++;
      if (img && score >= 0) {
        pushTopCategoryCover(bucket.top, score, img);
      }
    }
  }

  return finalizeGenreTiles(buckets);
}

/**
 * Full filtered list for an opened category/genre tile or genre tag click.
 */
export function filterGamesByCategory(
  games: GameEntity[],
  categoryIdOrLabel: string,
  isExcluded?: (g: GameEntity) => boolean
): { title: string; games: GameEntity[] } {
  const norm = (categoryIdOrLabel || '').trim().toLowerCase();
  const matchedCat = STOREFRONT_CATEGORIES.find(
    (c) => c.id === norm || c.label.toLowerCase() === norm
  );
  const keywords = matchedCat ? matchedCat.keywords : [norm];
  const title = matchedCat ? matchedCat.label : categoryIdOrLabel;

  const decorated: { g: GameEntity; score: number; updated: number }[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || !hasValidCover(g) || (isExcluded && isExcluded(g))) continue;
    if (!gameMatchesKeywords(g, keywords)) continue;
    decorated.push({ g, score: computeQualityScore(g), updated: getGameUpdatedTime(g) });
  }

  decorated.sort((a, b) => (b.score !== a.score ? b.score - a.score : b.updated - a.updated));
  return { title, games: decorated.map((d) => d.g) };
}
