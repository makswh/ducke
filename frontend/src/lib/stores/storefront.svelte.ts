import type { GameEntity } from '../types/game';
import type { CompilationDetail } from '../types/collections';
import { getDisplayTitle } from '../utils/titleUtils';

export interface ViewedGameSignal {
  id: number;
  steamAppId?: number;
  titleKey: string;
  title: string;
  genres: string[];
  tags: string[];
  developers: string[];
  viewedAt: number;
}

export interface StorefrontCollectionPayload {
  id: string;
  title: string;
  subtitle?: string;
  games: GameEntity[];
  reasonMap?: Record<number, string>;
}

const KEY_PREFERRED_GENRES = 'ducke_sf_preferred_genres';
const KEY_DISMISSED_KEYS = 'ducke_sf_dismissed_keys';
const KEY_RECENTLY_VIEWED = 'ducke_sf_recently_viewed';
const KEY_TASTE_DISMISSED = 'ducke_sf_taste_bar_dismissed';

const MAX_DISMISSED_KEYS = 500;
const MAX_RECENTLY_VIEWED = 30;

function normalizeKey(title: string): string {
  if (!title) return '';
  return title
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, '')
    .trim();
}

function readJsonPref<T>(key: string, fallback: T): T {
  if (typeof window === 'undefined') return fallback;
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw);
    return parsed ?? fallback;
  } catch {
    return fallback;
  }
}

function writeJsonPref(key: string, value: unknown): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // ignore storage quota errors
  }
}

function readBoolPref(key: string, fallback: boolean): boolean {
  if (typeof window === 'undefined') return fallback;
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return fallback;
    return raw === 'true';
  } catch {
    return fallback;
  }
}

function writeBoolPref(key: string, value: boolean): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(key, String(value));
  } catch {
    // ignore
  }
}

class StorefrontStore {
  // Persisted user signals
  preferredGenres = $state.raw<string[]>(
    (() => {
      const val = readJsonPref<unknown>(KEY_PREFERRED_GENRES, []);
      return Array.isArray(val) ? val.filter((x): x is string => typeof x === 'string') : [];
    })()
  );

  dismissedKeys = $state.raw<string[]>(
    (() => {
      const val = readJsonPref<unknown>(KEY_DISMISSED_KEYS, []);
      return Array.isArray(val) ? val.filter((x): x is string => typeof x === 'string') : [];
    })()
  );

  recentlyViewed = $state.raw<ViewedGameSignal[]>(
    (() => {
      const val = readJsonPref<unknown>(KEY_RECENTLY_VIEWED, []);
      return Array.isArray(val) ? (val as ViewedGameSignal[]).filter((x) => x && typeof x.id === 'number') : [];
    })()
  );

  tasteBarManuallyOpen = $state<boolean>(false);
  tasteBarDismissed = $state<boolean>(readBoolPref(KEY_TASTE_DISMISSED, false));

  // Fast lookup set for dismissed items
  private dismissedSet = $derived.by(() => new Set<string>(this.dismissedKeys));

  // Session-only cache (preserved across tab switches)
  shuffleSeed = $state<number>(1);
  currentHeroIndex = $state<number>(0);
  anchorOffset = $state<number>(0);
  spotlightOffset = $state<number>(0);
  savedScrollTop: number = 0;

  heroCompilation = $state.raw<CompilationDetail | null>(null);
  topCompilations = $state.raw<CompilationDetail[]>([]);
  bottomCompilations = $state.raw<CompilationDetail[]>([]);
  hasLoadedInitialCompilations = $state<boolean>(false);

  stopGameSortIndex: number = 0;
  stopGamePages: Record<string, number> = {};
  seenCompilationIds = new Set<string>();

  // Shared lazy cache for Hero & Hover Preview details
  detailsCache = new Map<number, Partial<GameEntity>>();

  get dismissedCount(): number {
    let count = 0;
    for (const k of this.dismissedKeys) {
      if (k.startsWith('id:')) count++;
    }
    if (count === 0 && this.dismissedKeys.length > 0) {
      return Math.ceil(this.dismissedKeys.length / 2);
    }
    return count;
  }

  togglePreferredGenre(genreId: string): void {
    if (!genreId) return;
    if (this.preferredGenres.includes(genreId)) {
      this.preferredGenres = this.preferredGenres.filter((id) => id !== genreId);
    } else {
      this.preferredGenres = [...this.preferredGenres, genreId];
    }
    writeJsonPref(KEY_PREFERRED_GENRES, this.preferredGenres);
  }

  setTasteBarDismissed(dismissed: boolean): void {
    this.tasteBarDismissed = dismissed;
    writeBoolPref(KEY_TASTE_DISMISSED, dismissed);
  }

  toggleTasteBarManual(): void {
    this.tasteBarManuallyOpen = !this.tasteBarManuallyOpen;
  }

  dismissGame(game: GameEntity | null | undefined): void {
    if (!game) return;
    const keysToAdd: string[] = [];
    if (game.id) keysToAdd.push(`id:${game.id}`);
    const titleKey = normalizeKey(getDisplayTitle(game));
    if (titleKey) keysToAdd.push(`key:${titleKey}`);
    if (keysToAdd.length === 0) return;

    const existing = new Set(this.dismissedKeys);
    let changed = false;
    for (const k of keysToAdd) {
      if (!existing.has(k)) {
        existing.add(k);
        changed = true;
      }
    }
    if (!changed) return;

    let next = Array.from(existing);
    if (next.length > MAX_DISMISSED_KEYS) {
      next = next.slice(next.length - MAX_DISMISSED_KEYS);
    }
    this.dismissedKeys = next;
    writeJsonPref(KEY_DISMISSED_KEYS, next);
  }

  isDismissed = (game: GameEntity | null | undefined): boolean => {
    if (!game) return false;
    const set = this.dismissedSet;
    if (set.size === 0) return false;
    if (game.id && set.has(`id:${game.id}`)) return true;
    const titleKey = normalizeKey(getDisplayTitle(game));
    if (titleKey && set.has(`key:${titleKey}`)) return true;
    return false;
  };

  clearDismissed(): void {
    this.dismissedKeys = [];
    writeJsonPref(KEY_DISMISSED_KEYS, []);
  }

  recordView(game: GameEntity | null | undefined): void {
    if (!game || !game.id) return;
    const title = getDisplayTitle(game);
    const titleKey = normalizeKey(title);
    const entry: ViewedGameSignal = {
      id: game.id,
      steamAppId: game.steamAppId || 0,
      titleKey,
      title,
      genres: Array.isArray(game.genres) ? game.genres.slice(0, 6) : [],
      tags: Array.isArray(game.tags) ? game.tags.slice(0, 12) : [],
      developers: Array.isArray(game.developers) ? game.developers.slice(0, 4) : [],
      viewedAt: Date.now()
    };

    const filtered = this.recentlyViewed.filter(
      (item) => item.id !== entry.id && (!titleKey || item.titleKey !== titleKey)
    );
    const next = [entry, ...filtered].slice(0, MAX_RECENTLY_VIEWED);
    this.recentlyViewed = next;
    writeJsonPref(KEY_RECENTLY_VIEWED, next);
  }

  refreshFeed(): void {
    this.shuffleSeed += 1;
    this.currentHeroIndex = 0;
    this.anchorOffset = 0;
    this.spotlightOffset += 1;
  }

  cycleAnchor(): void {
    this.anchorOffset += 1;
  }

  cycleSpotlight(): void {
    this.spotlightOffset += 1;
  }

  cacheGameDetails(id: number, partial: Partial<GameEntity>): void {
    if (!id) return;
    const prev = this.detailsCache.get(id) || {};
    this.detailsCache.set(id, { ...prev, ...partial });
  }

  getCachedGameDetails(id: number): Partial<GameEntity> | undefined {
    return this.detailsCache.get(id);
  }
}

export const storefrontStore = new StorefrontStore();
