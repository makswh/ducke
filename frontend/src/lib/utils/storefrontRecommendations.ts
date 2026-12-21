import type { GameEntity } from '../types/game';
import type { CompilationDetail } from '../types/collections';
import type { ViewedGameSignal } from '../stores/storefront.svelte';
import { getDisplayTitle, cleanCompilationTitle } from './titleUtils';
import { getGameUpdatedTime } from './dateUtils';
import {
  STOREFRONT_CATEGORIES,
  hasValidCover,
  normalizeTitleKey,
  gameMatchesKeywords,
  isGamepadFriendly,
  getHeroFeaturedGames,
  type PreparedStorefrontPool,
  type PreparedGame
} from './storefrontHelpers';

export interface UserTasteProfile {
  genreWeights: Map<string, number>;
  tagWeights: Map<string, number>;
  devWeights: Map<string, number>;
  devSourceTitle: Map<string, string>;
  ownedIds: Set<number>;
  ownedKeys: Set<string>;
  anchorGames: GameEntity[];
  hasPersonalSignals: boolean;
  hasExplicitSignals: boolean;
}

export interface RecommendedGameItem {
  game: GameEntity;
  score: number;
  reason: string;
}

export interface SimilarShelfResult {
  anchor: GameEntity;
  games: GameEntity[];
  subtitle: string;
}

export interface HeroSlideItem {
  game: GameEntity;
  reasonLabel: string;
  compilationTitle?: string;
}

export interface QuickPickerFilters {
  genreId: string;
  maxSizeGb: number;
  gamepadOnly: boolean;
  highRatedOnly: boolean;
}

function seededHash(seed: number, id: number): number {
  let h = (Math.imul(seed ^ 0x9e3779b9, 0x85ebca6b) + Math.imul(id, 0xc2b2ae35)) | 0;
  h ^= h >>> 16;
  h = Math.imul(h, 0x27d4eb2d);
  h ^= h >>> 15;
  return (h >>> 0) / 4294967296;
}

function addWeight(map: Map<string, number>, rawKey: string, delta: number) {
  const k = (rawKey || '').trim().toLowerCase();
  if (!k) return;
  map.set(k, (map.get(k) || 0) + delta);
}

function parseYear(raw?: string): number {
  if (!raw) return 0;
  const len = raw.length;
  for (let i = 0; i <= len - 4; i++) {
    const c0 = raw.charCodeAt(i);
    const c1 = raw.charCodeAt(i + 1);
    if ((c0 === 49 && c1 === 57) || (c0 === 50 && c1 === 48)) {
      const c2 = raw.charCodeAt(i + 2);
      const c3 = raw.charCodeAt(i + 3);
      if (c2 >= 48 && c2 <= 57 && c3 >= 48 && c3 <= 57) {
        const prev = i > 0 ? raw.charCodeAt(i - 1) : 0;
        const next = i + 4 < len ? raw.charCodeAt(i + 4) : 0;
        if ((prev < 48 || prev > 57) && (next < 48 || next > 57)) {
          return (c0 - 48) * 1000 + (c1 - 48) * 100 + (c2 - 48) * 10 + (c3 - 48);
        }
      }
    }
  }
  return 0;
}

function heapPushTop<T extends { score: number }>(heap: T[], entry: T, cap: number) {
  if (heap.length < cap) {
    heap.push(entry);
    let idx = heap.length - 1;
    while (idx > 0) {
      const parent = (idx - 1) >> 1;
      if (heap[parent].score <= heap[idx].score) break;
      const tmp = heap[parent];
      heap[parent] = heap[idx];
      heap[idx] = tmp;
      idx = parent;
    }
    return;
  }
  if (entry.score <= heap[0].score) return;
  heap[0] = entry;
  let idx = 0;
  const len = heap.length;
  while (true) {
    const left = idx * 2 + 1;
    if (left >= len) break;
    const right = left + 1;
    const smallest = right < len && heap[right].score < heap[left].score ? right : left;
    if (heap[idx].score <= heap[smallest].score) break;
    const tmp = heap[idx];
    heap[idx] = heap[smallest];
    heap[smallest] = tmp;
    idx = smallest;
  }
}

/**
 * Builds a unified taste profile from Favorites, completed downloads, recently viewed games,
 * and manually selected favorite genres.
 */
export function buildTasteProfile(
  allGames: GameEntity[],
  favorites: any[],
  downloadHistory: any[],
  recentlyViewed: ViewedGameSignal[],
  preferredGenres: string[],
  precomputedLookup?: {
    byId: Map<number, GameEntity>;
    byAppId: Map<number, GameEntity>;
    byTitleKey: Map<string, GameEntity>;
  }
): UserTasteProfile {
  const genreWeights = new Map<string, number>();
  const tagWeights = new Map<string, number>();
  const devWeights = new Map<string, number>();
  const devSourceTitle = new Map<string, string>();
  const ownedIds = new Set<number>();
  const ownedKeys = new Set<string>();

  // Reuse precomputed lookup maps when available (O(1))
  let byId: Map<number, GameEntity>;
  let byAppId: Map<number, GameEntity>;
  let byTitleKey: Map<string, GameEntity>;
  if (precomputedLookup) {
    byId = precomputedLookup.byId;
    byAppId = precomputedLookup.byAppId;
    byTitleKey = precomputedLookup.byTitleKey;
  } else {
    byId = new Map<number, GameEntity>();
    byAppId = new Map<number, GameEntity>();
    byTitleKey = new Map<string, GameEntity>();
    for (let i = 0; i < allGames.length; i++) {
      const g = allGames[i];
      if (!g) continue;
      if (g.id > 0 && !byId.has(g.id)) byId.set(g.id, g);
      if (g.steamAppId > 0 && !byAppId.has(g.steamAppId)) byAppId.set(g.steamAppId, g);
      const tk = normalizeTitleKey(getDisplayTitle(g));
      if (tk && !byTitleKey.has(tk)) byTitleKey.set(tk, g);
    }
  }

  const resolveCatalogGame = (id?: number, steamAppId?: number, title?: string): GameEntity | null => {
    if (id && byId.has(id)) return byId.get(id)!;
    if (steamAppId && byAppId.has(steamAppId)) return byAppId.get(steamAppId)!;
    if (title) {
      const tk = normalizeTitleKey(title);
      if (tk && byTitleKey.has(tk)) return byTitleKey.get(tk)!;
    }
    return null;
  };

  const anchorCandidates: { game: GameEntity; priority: number }[] = [];
  const anchorSeen = new Set<string>();

  const registerAnchor = (g: GameEntity | null | undefined, priority: number) => {
    if (!g || !g.id) return;
    const hasMeta = (Array.isArray(g.genres) && g.genres.length > 0) || (Array.isArray(g.tags) && g.tags.length > 0);
    if (!hasMeta) return;
    const tk = normalizeTitleKey(getDisplayTitle(g)) || String(g.id);
    if (anchorSeen.has(tk)) return;
    anchorSeen.add(tk);
    anchorCandidates.push({ game: g, priority });
  };

  const applyEntityWeights = (
    g: { genres?: string[]; tags?: string[]; developers?: string[]; publishers?: string[]; cleanTitle?: string; steamTitle?: string; rawName?: string },
    weight: number,
    displayTitle?: string
  ) => {
    const title = displayTitle || getDisplayTitle(g);
    if (Array.isArray(g.genres)) {
      for (const gen of g.genres) addWeight(genreWeights, gen, weight);
    }
    if (Array.isArray(g.tags)) {
      for (let i = 0; i < Math.min(8, g.tags.length); i++) {
        addWeight(tagWeights, g.tags[i], weight * (1 - i * 0.06));
      }
    }
    if (Array.isArray(g.developers)) {
      for (const dev of g.developers) {
        const k = (dev || '').trim().toLowerCase();
        if (!k) continue;
        addWeight(devWeights, k, weight);
        if (title && !devSourceTitle.has(k)) devSourceTitle.set(k, title);
      }
    }
  };

  let hasExplicitSignals = false;

  // 1. Favorites / Backlog
  if (Array.isArray(favorites)) {
    for (const fav of favorites) {
      if (!fav) continue;
      hasExplicitSignals = true;
      const favGame = fav.game || fav;
      const id = Number(fav.gameId || favGame?.id || 0);
      const appId = Number(favGame?.steamAppId || 0);
      const title = getDisplayTitle(favGame);
      const matched = resolveCatalogGame(id, appId, title);
      const source = matched || favGame;

      const status = String(fav.status || favGame?.favoriteStatus || 'planned');
      const weight = status === 'playing' ? 4.0 : status === 'completed' ? 3.5 : 2.0;

      if (source) {
        applyEntityWeights(source, weight, title);
        registerAnchor(matched || source, status === 'playing' ? 100 : status === 'completed' ? 90 : 75);
      }

      if (status === 'completed' || status === 'playing') {
        if (id > 0) ownedIds.add(id);
        if (matched?.id) ownedIds.add(matched.id);
        const tk = normalizeTitleKey(title || getDisplayTitle(source));
        if (tk) ownedKeys.add(tk);
      }
    }
  }

  // 2. Completed Downloads
  if (Array.isArray(downloadHistory)) {
    for (const d of downloadHistory) {
      if (!d || (d.status !== 'completed' && !d.isInstalled)) continue;
      hasExplicitSignals = true;
      const id = Number(d.gameId || 0);
      const appId = Number(d.steamAppId || 0);
      const title = String(d.gameTitle || '');
      const matched = resolveCatalogGame(id, appId, title);

      if (id > 0) ownedIds.add(id);
      if (matched) {
        ownedIds.add(matched.id);
        applyEntityWeights(matched, 3.0);
        registerAnchor(matched, 80);
      }
      const tk = normalizeTitleKey(title || (matched ? getDisplayTitle(matched) : ''));
      if (tk) ownedKeys.add(tk);
    }
  }

  // 3. Recently Viewed
  if (Array.isArray(recentlyViewed)) {
    for (let i = 0; i < recentlyViewed.length; i++) {
      const rv = recentlyViewed[i];
      if (!rv) continue;
      hasExplicitSignals = true;
      const weight = Math.max(0.5, 1.6 - i * 0.06);
      applyEntityWeights(
        { genres: rv.genres, tags: rv.tags, developers: rv.developers },
        weight,
        rv.title
      );
      const matched = resolveCatalogGame(rv.id, rv.steamAppId, rv.title);
      if (matched) {
        registerAnchor(matched, Math.max(20, 60 - i * 2));
      }
    }
  }

  // 4. Explicit Preferred Genres (cold-start / manual tuning)
  if (Array.isArray(preferredGenres) && preferredGenres.length > 0) {
    hasExplicitSignals = true;
    for (const catId of preferredGenres) {
      const cat = STOREFRONT_CATEGORIES.find((c) => c.id === catId);
      if (!cat) continue;
      addWeight(genreWeights, cat.label, 3.5);
      for (const kw of cat.keywords) {
        addWeight(genreWeights, kw, 3.5);
      }
    }
  }

  anchorCandidates.sort((a, b) => b.priority - a.priority);

  return {
    genreWeights,
    tagWeights,
    devWeights,
    devSourceTitle,
    ownedIds,
    ownedKeys,
    anchorGames: anchorCandidates.slice(0, 8).map((x) => x.game),
    hasPersonalSignals: genreWeights.size > 0 || tagWeights.size > 0 || devWeights.size > 0,
    hasExplicitSignals
  };
}

/**
 * Computes personalized recommendations across the full catalog.
 */
export function getPersonalizedRecommendations(
  games: GameEntity[],
  profile: UserTasteProfile,
  opts: {
    limit?: number;
    seed?: number;
    seenIds?: Set<number>;
    seenKeys?: Set<string>;
    isExcluded?: (g: GameEntity) => boolean;
    registerSeen?: boolean;
  } = {}
): RecommendedGameItem[] {
  const {
    limit = 16,
    seed = 1,
    seenIds,
    seenKeys,
    isExcluded,
    registerSeen = true
  } = opts;

  if (!games || games.length === 0) return [];

  const scored: RecommendedGameItem[] = [];
  const hasWeights = profile.hasPersonalSignals;

  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || !hasValidCover(g)) continue;
    if (isExcluded && isExcluded(g)) continue;
    if (profile.ownedIds.has(g.id)) continue;
    if (seenIds && seenIds.has(g.id)) continue;

    const title = getDisplayTitle(g);
    if (!title) continue;
    const tk = normalizeTitleKey(title);
    if (tk && profile.ownedKeys.has(tk)) continue;
    if (tk && seenKeys && seenKeys.has(tk)) continue;

    let devBonus = 0;
    let matchedDevTitle = '';
    if (hasWeights && Array.isArray(g.developers)) {
      for (const dev of g.developers) {
        const dk = (dev || '').trim().toLowerCase();
        const w = profile.devWeights.get(dk) || 0;
        if (w > devBonus) {
          devBonus = w;
          matchedDevTitle = profile.devSourceTitle.get(dk) || dev;
        }
      }
    }

    let tagScore = 0;
    let bestTag = '';
    let bestTagW = 0;
    if (hasWeights && Array.isArray(g.tags)) {
      let matchedCount = 0;
      for (let t = 0; t < g.tags.length && matchedCount < 4; t++) {
        const rawTag = g.tags[t];
        const w = profile.tagWeights.get(rawTag.toLowerCase()) || 0;
        if (w > 0) {
          tagScore += w * 8;
          matchedCount++;
          if (w > bestTagW) {
            bestTagW = w;
            bestTag = rawTag;
          }
        }
      }
    }

    let genreScore = 0;
    let bestGenre = '';
    let bestGenreW = 0;
    if (hasWeights && Array.isArray(g.genres)) {
      let matchedCount = 0;
      for (let j = 0; j < g.genres.length && matchedCount < 3; j++) {
        const rawGen = g.genres[j];
        const w = profile.genreWeights.get(rawGen.toLowerCase()) || 0;
        if (w > 0) {
          genreScore += w * 6;
          matchedCount++;
          if (w > bestGenreW) {
            bestGenreW = w;
            bestGenre = rawGen;
          }
        }
      }
    }

    // Also allow preferred genre keywords matching tags if genres are localized differently
    if (hasWeights && genreScore === 0 && Array.isArray(g.tags)) {
      for (let t = 0; t < g.tags.length; t++) {
        const rawTag = g.tags[t];
        const w = profile.genreWeights.get(rawTag.toLowerCase()) || 0;
        if (w > 0) {
          genreScore += w * 4.5;
          if (!bestGenre) bestGenre = rawTag;
          break;
        }
      }
    }

    const pct = g.reviewPercent || 0;
    const count = g.totalReviews || 0;
    const qualityBase =
      pct * 0.28 * Math.log10(Math.max(10, count)) +
      (g.metacriticScore || 0) * 0.15 +
      (g.headerImage || g.backgroundImage ? 6 : 0);

    // If user has personal signals, boost strongly when personal match > 0
    const personalBoost = devBonus * 25 + tagScore + genreScore;
    if (hasWeights && personalBoost === 0 && pct < 75) continue;
    if (!hasWeights && pct < 70 && count < 20) continue;

    const jitter = seededHash(seed, g.id) * 6;
    const totalScore = personalBoost + qualityBase + jitter;

    let reason = '';
    if (matchedDevTitle) {
      reason = `От авторов «${matchedDevTitle}»`;
    } else if (bestTag) {
      reason = pct > 0 ? `${bestTag} · ${pct}%` : bestTag;
    } else if (bestGenre) {
      reason = pct > 0 ? `${bestGenre} · ${pct}%` : bestGenre;
    } else {
      const leadGenre = g.genres?.[0];
      if (leadGenre && pct > 0) reason = `${leadGenre} · ${pct}% обзоров`;
      else if (pct > 0) reason = `Рейтинг ${pct}%`;
      else reason = leadGenre || 'Популярное в каталоге';
    }

    scored.push({ game: g, score: totalScore, reason });
  }

  scored.sort((a, b) => b.score - a.score);

  const result: RecommendedGameItem[] = [];
  const localKeys = new Set<string>();
  for (let i = 0; i < scored.length; i++) {
    const item = scored[i];
    const tk = normalizeTitleKey(getDisplayTitle(item.game));
    if (tk && localKeys.has(tk)) continue;
    if (tk) localKeys.add(tk);

    result.push(item);
    if (registerSeen) {
      if (seenIds) seenIds.add(item.game.id);
      if (seenKeys && tk) seenKeys.add(tk);
    }
    if (result.length >= limit) break;
  }

  return result;
}

/**
 * Finds games similar to an anchor game from the user's profile.
 */
export function getSimilarGamesForAnchor(
  games: GameEntity[],
  anchor: GameEntity,
  opts: {
    limit?: number;
    seed?: number;
    seenIds?: Set<number>;
    seenKeys?: Set<string>;
    ownedIds?: Set<number>;
    ownedKeys?: Set<string>;
    isExcluded?: (g: GameEntity) => boolean;
  } = {}
): SimilarShelfResult | null {
  const {
    limit = 16,
    seed = 1,
    seenIds,
    seenKeys,
    ownedIds,
    ownedKeys,
    isExcluded
  } = opts;

  if (!anchor || !games || games.length === 0) return null;

  const anchorTags = new Set((anchor.tags || []).slice(0, 10).map((t) => t.toLowerCase()));
  const anchorGenres = new Set((anchor.genres || []).map((g) => g.toLowerCase()));
  const anchorDevs = new Set((anchor.developers || []).map((d) => d.toLowerCase()));
  const anchorYear = parseYear(anchor.releaseDate);
  const anchorKey = normalizeTitleKey(getDisplayTitle(anchor));

  if (anchorTags.size === 0 && anchorGenres.size === 0) return null;

  const sharedTagHits = new Map<string, number>();
  const scored: { game: GameEntity; score: number }[] = [];

  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || g.id === anchor.id || !hasValidCover(g)) continue;
    if (isExcluded && isExcluded(g)) continue;
    if (ownedIds && ownedIds.has(g.id)) continue;
    if (seenIds && seenIds.has(g.id)) continue;

    const tk = normalizeTitleKey(getDisplayTitle(g));
    if (!tk || tk === anchorKey) continue;
    if (ownedKeys && ownedKeys.has(tk)) continue;
    if (seenKeys && seenKeys.has(tk)) continue;

    let tagMatches = 0;
    const matchedTagLabels: string[] = [];
    if (Array.isArray(g.tags)) {
      for (let t = 0; t < g.tags.length; t++) {
        const raw = g.tags[t];
        if (anchorTags.has(raw.toLowerCase())) {
          tagMatches++;
          matchedTagLabels.push(raw);
        }
      }
    }

    let genreMatches = 0;
    if (Array.isArray(g.genres)) {
      for (let j = 0; j < g.genres.length; j++) {
        if (anchorGenres.has(g.genres[j].toLowerCase())) genreMatches++;
      }
    }

    if (tagMatches === 0 && genreMatches === 0) continue;

    let devMatch = 0;
    if (Array.isArray(g.developers)) {
      for (const dev of g.developers) {
        if (anchorDevs.has(dev.toLowerCase())) {
          devMatch = 18;
          break;
        }
      }
    }

    const y = parseYear(g.releaseDate);
    const yearBonus = anchorYear > 0 && y > 0 && Math.abs(anchorYear - y) <= 4 ? 3 : 0;
    const quality = (g.reviewPercent || 0) * 0.25 * Math.log10(Math.max(10, g.totalReviews || 10));
    const jitter = seededHash(seed, g.id) * 2;

    const score = tagMatches * 7 + genreMatches * 3.5 + devMatch + yearBonus + quality + jitter;
    scored.push({ game: g, score });

    for (const lbl of matchedTagLabels.slice(0, 2)) {
      sharedTagHits.set(lbl, (sharedTagHits.get(lbl) || 0) + 1);
    }
  }

  if (scored.length < 4) return null;

  scored.sort((a, b) => b.score - a.score);

  const picked: GameEntity[] = [];
  const localKeys = new Set<string>();
  for (let i = 0; i < scored.length; i++) {
    const g = scored[i].game;
    const tk = normalizeTitleKey(getDisplayTitle(g));
    if (tk && localKeys.has(tk)) continue;
    if (tk) localKeys.add(tk);

    picked.push(g);
    if (seenIds) seenIds.add(g.id);
    if (seenKeys && tk) seenKeys.add(tk);
    if (picked.length >= limit) break;
  }

  if (picked.length < 4) return null;

  const topSharedTags = Array.from(sharedTagHits.entries())
    .sort((a, b) => b[1] - a[1])
    .slice(0, 2)
    .map(([lbl]) => lbl);

  const subtitle =
    topSharedTags.length > 0
      ? `Общие теги: ${topSharedTags.join(', ')}`
      : (anchor.genres || []).slice(0, 2).join(' · ');

  return { anchor, games: picked, subtitle };
}

/**
 * Builds up to 8 smart Hero slides blending personal picks, StopGame weekly curation,
 * top-rated leaders, and recent releases.
 */
export function buildSmartHeroItems(params: {
  allGames: GameEntity[];
  personalized: RecommendedGameItem[];
  hasPersonalSignals: boolean;
  heroCompilation: CompilationDetail | null;
  recentGames: GameEntity[];
  topRatedGames: GameEntity[];
  seed: number;
  isExcluded?: (g: GameEntity) => boolean;
  limit?: number;
}): HeroSlideItem[] {
  const {
    allGames,
    personalized,
    hasPersonalSignals,
    heroCompilation,
    recentGames,
    topRatedGames,
    isExcluded,
    limit = 8
  } = params;

  const slides: HeroSlideItem[] = [];
  const usedIds = new Set<number>();
  const usedKeys = new Set<string>();

  const hasHeroArt = (g: GameEntity): boolean =>
    !!((g.headerImage && g.headerImage.startsWith('http')) || (g.backgroundImage && g.backgroundImage.startsWith('http')));

  const tryPush = (g: GameEntity | undefined | null, reasonLabel: string, compilationTitle?: string): boolean => {
    if (!g || !g.id || usedIds.has(g.id)) return false;
    if (isExcluded && isExcluded(g)) return false;
    if (!hasHeroArt(g)) return false;
    const tk = normalizeTitleKey(getDisplayTitle(g));
    if (!tk || usedKeys.has(tk)) return false;

    usedIds.add(g.id);
    usedKeys.add(tk);
    slides.push({ game: g, reasonLabel, compilationTitle });
    return true;
  };

  // Pool A: Personalized picks (if user has profile signals)
  const personalPool = hasPersonalSignals
    ? personalized.map((p) => p.game).filter((g) => hasHeroArt(g) && ((g.screenshots?.length || 0) >= 2 || !!g.shortDescription))
    : [];

  // Pool B: StopGame curation
  const compTitle = heroCompilation ? cleanCompilationTitle(heroCompilation.title) : '';
  const compPool = heroCompilation
    ? (heroCompilation.games || [])
        .filter((cg) => cg.inLibrary && cg.duckeGame)
        .map((cg) => cg.duckeGame!)
        .sort((a, b) => (b.reviewPercent || 0) - (a.reviewPercent || 0))
    : [];

  // Pool C: Top rated & Recent
  const topPool = topRatedGames.filter((g) => hasHeroArt(g));
  const recPool = recentGames.filter((g) => hasHeroArt(g));

  let pi = 0;
  let ci = 0;
  let ti = 0;
  let ri = 0;

  while (slides.length < limit) {
    let added = false;

    if (pi < personalPool.length && pi < 3) {
      while (pi < personalPool.length) {
        if (tryPush(personalPool[pi++], 'По вашему вкусу')) {
          added = true;
          break;
        }
      }
      if (slides.length >= limit) break;
    }

    if (ci < compPool.length && ci < 4) {
      while (ci < compPool.length) {
        if (tryPush(compPool[ci++], 'Подборка недели', compTitle)) {
          added = true;
          break;
        }
      }
      if (slides.length >= limit) break;
    }

    if (ti < topPool.length) {
      while (ti < topPool.length) {
        if (tryPush(topPool[ti++], 'Лидер рейтинга')) {
          added = true;
          break;
        }
      }
      if (slides.length >= limit) break;
    }

    if (ri < recPool.length) {
      while (ri < recPool.length) {
        if (tryPush(recPool[ri++], 'Свежий релиз')) {
          added = true;
          break;
        }
      }
      if (slides.length >= limit) break;
    }

    if (!added) break;
  }

  if (slides.length < 3) {
    const fallback = getHeroFeaturedGames(allGames, limit, isExcluded);
    for (const g of fallback) {
      tryPush(g, 'В каталоге');
      if (slides.length >= limit) break;
    }
  }

  return slides;
}

/**
 * Pool-accelerated personalized recommendations (zero regexes, zero string allocations per item).
 */
export function getPersonalizedFromPool(
  pool: PreparedStorefrontPool,
  profile: UserTasteProfile,
  opts: {
    limit?: number;
    seed?: number;
    seenIds?: Set<number>;
    seenKeys?: Set<string>;
    isExcluded?: (g: GameEntity) => boolean;
    registerSeen?: boolean;
  } = {}
): RecommendedGameItem[] {
  const {
    limit = 16,
    seed = 1,
    seenIds,
    seenKeys,
    isExcluded,
    registerSeen = true
  } = opts;

  const src: PreparedGame[] = pool.items;
  if (!src || src.length === 0) return [];

  const hasWeights = profile.hasPersonalSignals;
  const topCap = Math.max(limit * 5, 64);

  interface PoolCandidate {
    item: PreparedGame;
    score: number;
    matchedDevTitle: string;
    bestTag: string;
    bestGenre: string;
  }

  const heap: PoolCandidate[] = [];

  // Fast cold-start path: pool.byQuality is already sorted! Only scan top ~128 quality items.
  if (!hasWeights) {
    const qSrc = pool.byQuality;
    const maxScan = Math.min(qSrc.length, limit * 8);
    for (let i = 0; i < maxScan; i++) {
      const item = qSrc[i];
      const g = item.game;
      if (profile.ownedIds.has(item.id)) continue;
      if (seenIds && seenIds.has(item.id)) continue;
      if (item.titleKey && (profile.ownedKeys.has(item.titleKey) || (seenKeys && seenKeys.has(item.titleKey)))) continue;
      if (isExcluded && isExcluded(g)) continue;
      if (item.reviewPercent < 70 && item.totalReviews < 20) continue;

      const totalScore = item.qualityScore + (item.hasWideArt ? 6 : 0) + seededHash(seed, item.id) * 6;
      if (heap.length < topCap || totalScore > heap[0].score) {
        heapPushTop(heap, { item, score: totalScore, matchedDevTitle: '', bestTag: '', bestGenre: '' }, topCap);
      }
    }
  } else {
    const hasDevs = profile.devWeights.size > 0;
    const hasTags = profile.tagWeights.size > 0;
    const hasGenres = profile.genreWeights.size > 0;

    for (let i = 0; i < src.length; i++) {
      const item = src[i];
      const g = item.game;
      if (profile.ownedIds.has(item.id)) continue;
      if (seenIds && seenIds.has(item.id)) continue;
      if (item.titleKey && (profile.ownedKeys.has(item.titleKey) || (seenKeys && seenKeys.has(item.titleKey)))) continue;
      if (isExcluded && isExcluded(g)) continue;

      let devBonus = 0;
      let matchedDevTitle = '';
      if (hasDevs && Array.isArray(g.developers)) {
        for (let d = 0; d < g.developers.length; d++) {
          const dev = g.developers[d];
          const dk = (dev || '').trim().toLowerCase();
          const w = profile.devWeights.get(dk) || 0;
          if (w > devBonus) {
            devBonus = w;
            matchedDevTitle = profile.devSourceTitle.get(dk) || dev;
          }
        }
      }

      let tagScore = 0;
      let bestTag = '';
      let bestTagW = 0;
      if (hasTags && item.tagsLower.length > 0) {
        let matchedCount = 0;
        for (let t = 0; t < item.tagsLower.length && matchedCount < 4; t++) {
          const w = profile.tagWeights.get(item.tagsLower[t]) || 0;
          if (w > 0) {
            tagScore += w * 8;
            matchedCount++;
            if (w > bestTagW) {
              bestTagW = w;
              bestTag = g.tags![t];
            }
          }
        }
      }

      let genreScore = 0;
      let bestGenre = '';
      let bestGenreW = 0;
      if (hasGenres && item.genresLower.length > 0) {
        let matchedCount = 0;
        for (let j = 0; j < item.genresLower.length && matchedCount < 3; j++) {
          const w = profile.genreWeights.get(item.genresLower[j]) || 0;
          if (w > 0) {
            genreScore += w * 6;
            matchedCount++;
            if (w > bestGenreW) {
              bestGenreW = w;
              bestGenre = g.genres![j];
            }
          }
        }
      }

      if (genreScore === 0 && hasGenres && item.tagsLower.length > 0) {
        for (let t = 0; t < item.tagsLower.length; t++) {
          const w = profile.genreWeights.get(item.tagsLower[t]) || 0;
          if (w > 0) {
            genreScore += w * 4.5;
            if (!bestGenre) bestGenre = g.tags![t];
            break;
          }
        }
      }

      const personalBoost = devBonus * 25 + tagScore + genreScore;
      if (personalBoost === 0 && item.reviewPercent < 75) continue;

      const qualityBase = item.qualityScore * 0.28 + (item.hasWideArt ? 6 : 0);
      const totalScore = personalBoost + qualityBase + seededHash(seed, item.id) * 6;

      if (heap.length < topCap || totalScore > heap[0].score) {
        heapPushTop(heap, { item, score: totalScore, matchedDevTitle, bestTag, bestGenre }, topCap);
      }
    }
  }

  heap.sort((a, b) => b.score - a.score);

  const result: RecommendedGameItem[] = [];
  const localKeys = new Set<string>();
  for (let i = 0; i < heap.length; i++) {
    const entry = heap[i];
    const item = entry.item;
    const tk = item.titleKey;
    if (tk && localKeys.has(tk)) continue;
    if (tk) localKeys.add(tk);

    const g = item.game;
    let reason = '';
    if (entry.matchedDevTitle) {
      reason = `От авторов «${entry.matchedDevTitle}»`;
    } else if (entry.bestTag) {
      reason = item.reviewPercent > 0 ? `${entry.bestTag} · ${item.reviewPercent}%` : entry.bestTag;
    } else if (entry.bestGenre) {
      reason = item.reviewPercent > 0 ? `${entry.bestGenre} · ${item.reviewPercent}%` : entry.bestGenre;
    } else {
      const leadGenre = g.genres?.[0];
      if (leadGenre && item.reviewPercent > 0) reason = `${leadGenre} · ${item.reviewPercent}% обзоров`;
      else if (item.reviewPercent > 0) reason = `Рейтинг ${item.reviewPercent}%`;
      else reason = leadGenre || 'Популярное в каталоге';
    }

    result.push({ game: g, score: entry.score, reason });
    if (registerSeen) {
      if (seenIds) seenIds.add(item.id);
      if (seenKeys && tk) seenKeys.add(tk);
    }
    if (result.length >= limit) break;
  }

  return result;
}

/**
 * Pool-accelerated similarity shelf for an anchor game.
 */
export function getSimilarFromPool(
  pool: PreparedStorefrontPool,
  anchor: GameEntity,
  opts: {
    limit?: number;
    seed?: number;
    seenIds?: Set<number>;
    seenKeys?: Set<string>;
    ownedIds?: Set<number>;
    ownedKeys?: Set<string>;
    isExcluded?: (g: GameEntity) => boolean;
  } = {}
): SimilarShelfResult | null {
  const {
    limit = 16,
    seed = 1,
    seenIds,
    seenKeys,
    ownedIds,
    ownedKeys,
    isExcluded
  } = opts;

  const src = pool.items;
  if (!anchor || !src || src.length === 0) return null;

  const anchorTags = new Set((anchor.tags || []).slice(0, 10).map((t) => t.toLowerCase()));
  const anchorGenres = new Set((anchor.genres || []).map((g) => g.toLowerCase()));
  const anchorDevs = new Set((anchor.developers || []).map((d) => d.toLowerCase()));
  const anchorYear = parseYear(anchor.releaseDate);
  const anchorKey = normalizeTitleKey(getDisplayTitle(anchor));

  if (anchorTags.size === 0 && anchorGenres.size === 0) return null;

  const topCap = Math.max(limit * 5, 64);
  const heap: { item: PreparedGame; score: number }[] = [];

  for (let i = 0; i < src.length; i++) {
    const item = src[i];
    const g = item.game;
    if (item.id === anchor.id) continue;
    if (ownedIds && ownedIds.has(item.id)) continue;
    if (seenIds && seenIds.has(item.id)) continue;
    if (item.titleKey === anchorKey) continue;
    if (item.titleKey && ((ownedKeys && ownedKeys.has(item.titleKey)) || (seenKeys && seenKeys.has(item.titleKey)))) continue;
    if (isExcluded && isExcluded(g)) continue;

    let tagMatches = 0;
    for (let t = 0; t < item.tagsLower.length; t++) {
      if (anchorTags.has(item.tagsLower[t])) tagMatches++;
    }

    let genreMatches = 0;
    for (let j = 0; j < item.genresLower.length; j++) {
      if (anchorGenres.has(item.genresLower[j])) genreMatches++;
    }

    if (tagMatches === 0 && genreMatches === 0) continue;

    let devMatch = 0;
    if (anchorDevs.size > 0 && Array.isArray(g.developers)) {
      for (const dev of g.developers) {
        if (anchorDevs.has(dev.toLowerCase())) {
          devMatch = 18;
          break;
        }
      }
    }

    const y = parseYear(g.releaseDate);
    const yearBonus = anchorYear > 0 && y > 0 && Math.abs(anchorYear - y) <= 4 ? 3 : 0;
    const quality = item.qualityScore * 0.25;
    const jitter = seededHash(seed, item.id) * 2;
    const totalScore = tagMatches * 7 + genreMatches * 3.5 + devMatch + yearBonus + quality + jitter;

    if (heap.length < topCap || totalScore > heap[0].score) {
      heapPushTop(heap, { item, score: totalScore }, topCap);
    }
  }

  if (heap.length < 4) return null;
  heap.sort((a, b) => b.score - a.score);

  const picked: GameEntity[] = [];
  const localKeys = new Set<string>();
  const sharedTagHits = new Map<string, number>();

  for (let i = 0; i < heap.length; i++) {
    const item = heap[i].item;
    if (item.titleKey && localKeys.has(item.titleKey)) continue;
    if (item.titleKey) localKeys.add(item.titleKey);

    const g = item.game;
    picked.push(g);
    if (seenIds) seenIds.add(item.id);
    if (seenKeys && item.titleKey) seenKeys.add(item.titleKey);

    let recordedTags = 0;
    for (let t = 0; t < item.tagsLower.length && recordedTags < 2; t++) {
      if (anchorTags.has(item.tagsLower[t])) {
        const lbl = g.tags![t];
        sharedTagHits.set(lbl, (sharedTagHits.get(lbl) || 0) + 1);
        recordedTags++;
      }
    }

    if (picked.length >= limit) break;
  }

  if (picked.length < 4) return null;

  const topSharedTags = Array.from(sharedTagHits.entries())
    .sort((a, b) => b[1] - a[1])
    .slice(0, 2)
    .map(([lbl]) => lbl);

  const subtitle =
    topSharedTags.length > 0
      ? `Общие теги: ${topSharedTags.join(', ')}`
      : (anchor.genres || []).slice(0, 2).join(' · ');

  return { anchor, games: picked, subtitle };
}

/**
 * Pool-accelerated Spotlight picker: scans top quality games and exits early.
 */
export function pickSpotlightFromPool(
  pool: PreparedStorefrontPool,
  profile: UserTasteProfile,
  seed: number,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): { game: GameEntity; reason: string } | null {
  const src = pool.byQuality;
  if (!src || src.length === 0) return null;

  const candidates: { item: PreparedGame; score: number; reason: string }[] = [];
  const maxInspect = profile.hasPersonalSignals ? Math.min(src.length, 600) : Math.min(src.length, 80);

  for (let i = 0; i < maxInspect; i++) {
    const item = src[i];
    const g = item.game;
    if (!g.shortDescription || item.reviewPercent < 78) continue;
    if (!item.hasWideArt && !(g.screenshots && g.screenshots.length >= 2)) continue;
    if (profile.ownedIds.has(item.id)) continue;
    if (seenIds && seenIds.has(item.id)) continue;
    if (item.titleKey && (profile.ownedKeys.has(item.titleKey) || (seenKeys && seenKeys.has(item.titleKey)))) continue;
    if (isExcluded && isExcluded(g)) continue;

    let tasteScore = 0;
    let matchedLabel = '';
    if (profile.hasPersonalSignals && profile.tagWeights.size > 0) {
      for (let t = 0; t < Math.min(5, item.tagsLower.length); t++) {
        const w = profile.tagWeights.get(item.tagsLower[t]) || 0;
        if (w > 0) {
          tasteScore += w * 10;
          if (!matchedLabel) matchedLabel = g.tags![t];
        }
      }
    }
    if (profile.hasPersonalSignals && profile.genreWeights.size > 0) {
      for (let j = 0; j < item.genresLower.length; j++) {
        const w = profile.genreWeights.get(item.genresLower[j]) || 0;
        if (w > 0) {
          tasteScore += w * 7;
          if (!matchedLabel) matchedLabel = g.genres![j];
        }
      }
    }

    const reason = matchedLabel
      ? `${matchedLabel} · ${item.reviewPercent}% обзоров`
      : `${g.genres?.[0] || 'Игра в фокусе'} · ${item.reviewPercent}% обзоров`;

    candidates.push({
      item,
      score: tasteScore + item.qualityScore + (g.screenshots?.length ? 15 : 0),
      reason
    });

    if (!profile.hasPersonalSignals && candidates.length >= 25) break;
  }

  if (candidates.length === 0) return null;
  candidates.sort((a, b) => b.score - a.score);

  const poolSize = Math.min(20, candidates.length);
  const idx = Math.abs(seed) % poolSize;
  const chosen = candidates[idx];

  if (seenIds) seenIds.add(chosen.item.id);
  if (seenKeys && chosen.item.titleKey) seenKeys.add(chosen.item.titleKey);

  return { game: chosen.item.game, reason: chosen.reason };
}

/**
 * Picks 1 standout game for the mid-page "В фокусе" Spotlight section.
 */
export function pickSpotlightGame(
  games: GameEntity[],
  profile: UserTasteProfile,
  seed: number,
  seenIds?: Set<number>,
  seenKeys?: Set<string>,
  isExcluded?: (g: GameEntity) => boolean
): { game: GameEntity; reason: string } | null {
  if (!games || games.length === 0) return null;

  const candidates: { game: GameEntity; score: number; reason: string }[] = [];

  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || !g.shortDescription || (g.reviewPercent || 0) < 78 || !hasValidCover(g)) continue;
    if (isExcluded && isExcluded(g)) continue;
    if (profile.ownedIds.has(g.id)) continue;
    if (seenIds && seenIds.has(g.id)) continue;

    const hasWide = !!((g.headerImage && g.headerImage.startsWith('http')) || (g.screenshots && g.screenshots.length >= 2));
    if (!hasWide) continue;

    const tk = normalizeTitleKey(getDisplayTitle(g));
    if (!tk || profile.ownedKeys.has(tk) || (seenKeys && seenKeys.has(tk))) continue;

    let tasteScore = 0;
    let matchedLabel = '';
    if (profile.hasPersonalSignals && Array.isArray(g.tags)) {
      for (const t of g.tags.slice(0, 5)) {
        const w = profile.tagWeights.get(t.toLowerCase()) || 0;
        if (w > 0) {
          tasteScore += w * 10;
          if (!matchedLabel) matchedLabel = t;
        }
      }
    }
    if (profile.hasPersonalSignals && Array.isArray(g.genres)) {
      for (const gen of g.genres) {
        const w = profile.genreWeights.get(gen.toLowerCase()) || 0;
        if (w > 0) {
          tasteScore += w * 7;
          if (!matchedLabel) matchedLabel = gen;
        }
      }
    }

    const quality =
      (g.reviewPercent || 0) * Math.log10(Math.max(10, g.totalReviews || 10)) +
      (g.screenshots?.length ? 15 : 0);

    const reason = matchedLabel
      ? `${matchedLabel} · ${g.reviewPercent}% обзоров`
      : `${g.genres?.[0] || 'Игра в фокусе'} · ${g.reviewPercent}% обзоров`;

    candidates.push({ game: g, score: tasteScore + quality, reason });
  }

  if (candidates.length === 0) return null;
  candidates.sort((a, b) => b.score - a.score);

  const poolSize = Math.min(20, candidates.length);
  const idx = Math.abs(seed) % poolSize;
  const chosen = candidates[idx];

  const tk = normalizeTitleKey(getDisplayTitle(chosen.game));
  if (seenIds) seenIds.add(chosen.game.id);
  if (seenKeys && tk) seenKeys.add(tk);

  return { game: chosen.game, reason: chosen.reason };
}

/**
 * Picks a matching game for the interactive "Во что поиграть?" picker.
 */
export function pickRandomDiscoveryGame(
  games: GameEntity[],
  filters: QuickPickerFilters,
  excludeIds: Set<number>,
  isExcluded?: (g: GameEntity) => boolean
): { game: GameEntity | null; totalMatches: number } {
  if (!games || games.length === 0) return { game: null, totalMatches: 0 };

  const cat = filters.genreId && filters.genreId !== 'all'
    ? STOREFRONT_CATEGORIES.find((c) => c.id === filters.genreId)
    : null;
  const maxBytes = filters.maxSizeGb > 0 ? filters.maxSizeGb * 1024 * 1024 * 1024 : 0;

  const allMatching: GameEntity[] = [];
  for (let i = 0; i < games.length; i++) {
    const g = games[i];
    if (!g || !hasValidCover(g)) continue;
    if (isExcluded && isExcluded(g)) continue;
    if (cat && !gameMatchesKeywords(g, cat.keywords)) continue;
    if (maxBytes > 0 && (!g.sizeBytes || g.sizeBytes <= 0 || g.sizeBytes > maxBytes)) continue;
    if (filters.gamepadOnly && !isGamepadFriendly(g)) continue;
    if (filters.highRatedOnly && (g.reviewPercent || 0) < 80) continue;
    allMatching.push(g);
  }

  if (allMatching.length === 0) {
    return { game: null, totalMatches: 0 };
  }

  const unseen = allMatching.filter((g) => !excludeIds.has(g.id));
  const pool = unseen.length > 0 ? unseen : allMatching;
  const chosen = pool[Math.floor(Math.random() * pool.length)];

  return { game: chosen, totalMatches: allMatching.length };
}
