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
 * Requires high-resolution header/capsule, screenshots, and preferably good reviews.
 */
export function getHeroFeaturedGames(
  games: GameEntity[],
  limit: number = 8,
  isExcluded?: (g: GameEntity) => boolean
): GameEntity[] {
  if (!games || games.length === 0) return [];

  const candidates = games.filter((g) => {
    if (!g || (isExcluded && isExcluded(g))) return false;
    const hasImage = !!(
      (g.headerImage && g.headerImage.startsWith('http')) ||
      (g.backgroundImage && g.backgroundImage.startsWith('http'))
    );
    const hasScreens = Array.isArray(g.screenshots) && g.screenshots.length >= 2;
    const hasTitle = !!getDisplayTitle(g);
    return hasImage && (hasScreens || g.shortDescription) && hasTitle;
  });

  const seenKeys = new Set<string>();
  const seenIds = new Set<number>();

  const sorted = candidates.slice().sort((a, b) => {
    const revA = (a.reviewPercent || 0) * Math.log10(Math.max(10, a.totalReviews || 1));
    const revB = (b.reviewPercent || 0) * Math.log10(Math.max(10, b.totalReviews || 1));
    if (revB !== revA) return revB - revA;

    return getGameUpdatedTime(b) - getGameUpdatedTime(a);
  });

  return collectDeduplicated(sorted, limit, seenIds, seenKeys, isExcluded);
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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || (isExcluded && isExcluded(g))) return false;
      const pct = g.reviewPercent || 0;
      const count = g.totalReviews || 0;
      if (pct < 80 || count < 50 || !hasValidCover(g)) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .sort((a, b) => {
      const scoreA = (a.reviewPercent || 0) * 1000 + Math.min(500, a.totalReviews || 0);
      const scoreB = (b.reviewPercent || 0) * 1000 + Math.min(500, b.totalReviews || 0);
      return scoreB - scoreA;
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .slice()
    .sort((a, b) => {
      const ta = getGameUpdatedTime(a);
      const tb = getGameUpdatedTime(b);
      if (tb !== ta) return tb - ta;
      return (b.id || 0) - (a.id || 0);
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      const pct = g.reviewPercent || 0;
      const count = g.totalReviews || 0;
      if (pct < 85 || count < 30 || count > 2500) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .sort((a, b) => {
      const sa = (a.reviewPercent || 0) * 10 + Math.min(100, a.metacriticScore || 0);
      const sb = (b.reviewPercent || 0) * 10 + Math.min(100, b.metacriticScore || 0);
      if (sb !== sa) return sb - sa;
      return (b.totalReviews || 0) - (a.totalReviews || 0);
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      if (!isGamepadFriendly(g)) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .sort((a, b) => {
      const sa = computeQualityScore(a);
      const sb = computeQualityScore(b);
      if (sb !== sa) return sb - sa;
      return getGameUpdatedTime(b) - getGameUpdatedTime(a);
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
}

const TEN_GB_BYTES = 10 * 1024 * 1024 * 1024;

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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      if (!g.sizeBytes || g.sizeBytes <= 0 || g.sizeBytes > TEN_GB_BYTES) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .sort((a, b) => {
      const aGood = (a.reviewPercent || 0) >= 75 ? 1 : 0;
      const bGood = (b.reviewPercent || 0) >= 75 ? 1 : 0;
      if (bGood !== aGood) return bGood - aGood;
      const sa = computeQualityScore(a);
      const sb = computeQualityScore(b);
      if (sb !== sa) return sb - sa;
      return getGameUpdatedTime(b) - getGameUpdatedTime(a);
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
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

  const candidates = games
    .filter((g) => {
      if (!g || seenIds.has(g.id) || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      if (!gameMatchesKeywords(g, lowerKeywords)) return false;
      const key = normalizeTitleKey(getDisplayTitle(g));
      return !(key && seenKeys.has(key));
    })
    .sort((a, b) => {
      const sa = computeQualityScore(a);
      const sb = computeQualityScore(b);
      if (sb !== sa) return sb - sa;
      return getGameUpdatedTime(b) - getGameUpdatedTime(a);
    });

  return collectDeduplicated(candidates, limit, seenIds, seenKeys, isExcluded);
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
  const buckets = STOREFRONT_CATEGORIES.map((cat) => ({
    cat,
    count: 0,
    top: [] as { score: number; img: string }[]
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
        if (bucket.top.length < 3) {
          bucket.top.push({ score, img });
          bucket.top.sort((a, b) => b.score - a.score);
        } else if (score > bucket.top[2].score) {
          bucket.top[2] = { score, img };
          bucket.top.sort((a, b) => b.score - a.score);
        }
      }
    }
  }

  return buckets.map((b) => ({
    id: b.cat.id,
    label: b.cat.label,
    count: b.count,
    previewImages: b.top.map((t) => t.img)
  }));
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

  const list = games
    .filter((g) => {
      if (!g || !hasValidCover(g) || (isExcluded && isExcluded(g))) return false;
      return gameMatchesKeywords(g, keywords);
    })
    .sort((a, b) => {
      const sa = computeQualityScore(a);
      const sb = computeQualityScore(b);
      if (sb !== sa) return sb - sa;
      return getGameUpdatedTime(b) - getGameUpdatedTime(a);
    });

  return { title, games: list };
}
