<script lang="ts">
  import { onMount, onDestroy, untrack } from 'svelte';
  import {
    ArrowLeft,
    CaretLeft,
    CaretRight,
    GameController,
    ArrowsClockwise,
    BookmarkSimple,
    SlidersHorizontal,
    Eye,
    X
  } from 'phosphor-svelte';

  import type { GameEntity } from '../types/game';
  import type { CompilationDetail, CompilationGame } from '../types/collections';
  import GameDetailView from './GameDetailView.svelte';
  import { GetStopGameCompilations, GetStopGameCompilationDetail, GetGameDetails, GetFavorites, SetFavoriteStatus, RemoveFromFavorites, GetStorefrontPool, QueryStorefrontCategory } from '../../../bindings/gamevault/app';
  import { catalogStore } from '../stores/catalog.svelte';
  import { EventsOn } from '../wails/runtime';
  import { getDisplayTitle, cleanCompilationTitle } from '../utils/titleUtils';
  import { sanitizeMediaUrl, getFavoriteStatusLabel } from '../utils/mediaUtils';
  import { enrichFavoriteEntity, mergeCatalogPools, type CatalogIndex } from '../utils/catalogLookup';
  import {
    storefrontStore,
    type StorefrontCollectionPayload
  } from '../stores/storefront.svelte';
  import {
    STOREFRONT_CATEGORIES,
    prepareStorefrontPool,
    pickFromPrepared,
    pickCategoryFromPrepared,
    getGenreTileStats,
    filterGamesByCategory,
    normalizeTitleKey,
    type PreparedStorefrontPool
  } from '../utils/storefrontHelpers';
  import {
    buildTasteProfile,
    getPersonalizedFromPool,
    getSimilarFromPool,
    buildSmartHeroItems,
    pickSpotlightFromPool,
    type SimilarShelfResult,
    type HeroSlideItem
  } from '../utils/storefrontRecommendations';

  import StorefrontHero from './storefront/StorefrontHero.svelte';
  import StorefrontWideCard from './storefront/StorefrontWideCard.svelte';
  import StorefrontPosterCard from './storefront/StorefrontPosterCard.svelte';
  import StorefrontCategoryGrid from './storefront/StorefrontCategoryGrid.svelte';
  import StorefrontSpotlight from './storefront/StorefrontSpotlight.svelte';
  import StorefrontQuickPicker from './storefront/StorefrontQuickPicker.svelte';
  import StorefrontCollectionView from './storefront/StorefrontCollectionView.svelte';
  import StorefrontHoverPreview from './storefront/StorefrontHoverPreview.svelte';

  let {
    games = [] as GameEntity[],
    torrentGames = [] as GameEntity[],
    downloadHistory = [] as any[],
    isLoading = false,
    downloadPath = 'C:\\Ducke',
    onStartDownload = (gameId: number, targetPath: string) => {},
    onSelectFolder = () => Promise.resolve(''),
    onUpdateDownloadPath = (path: string) => {},
    onSearchInCatalog = (query: string) => {},
    onOpenWizard = () => {}
  }: {
    games?: GameEntity[];
    torrentGames?: GameEntity[];
    downloadHistory?: any[];
    isLoading?: boolean;
    downloadPath?: string;
    onStartDownload?: (gameId: number, targetPath: string) => void;
    onSelectFolder?: () => Promise<string>;
    onUpdateDownloadPath?: (path: string) => void;
    onSearchInCatalog?: (query: string) => void;
    onOpenWizard?: () => void;
  } = $props();

  // Scroll & background update throttling trackers (non-reactive for zero scroll overhead)
  let lastScrollTs = 0;
  let lastPoolCommitTs = 0;
  let lastTotalInputCount = -1;
  let poolSyncTimer: ReturnType<typeof setTimeout> | null = null;
  let scrollMoreTimer: ReturnType<typeof setTimeout> | null = null;

  // Stabilized raw pool: uses server-curated candidate pool (~750 games) instead of 17k+ objects in JS heap
  let stableGames = $state.raw<GameEntity[]>([]);
  let serverGenreTiles = $state.raw<any[]>([]);
  let serverPoolSeq = 0;
  let lastPoolFingerprint = '';
  const useServerStorefrontPool = typeof GetStorefrontPool === 'function';

  function commitCatalogPool(ftpList: GameEntity[], torList: GameEntity[]) {
    if ((!ftpList || ftpList.length === 0) && (!torList || torList.length === 0)) {
      stableGames = [];
    } else if (!ftpList || ftpList.length === 0) {
      stableGames = torList;
    } else if (!torList || torList.length === 0) {
      stableGames = ftpList;
    } else {
      stableGames = mergeCatalogPools(ftpList, torList);
    }
    lastPoolCommitTs = performance.now();
  }

  $effect(() => {
    if (useServerStorefrontPool) return;
    const ftpList = games || [];
    const torList = torrentGames || [];
    const totalCount = ftpList.length + torList.length;

    if (poolSyncTimer) {
      clearTimeout(poolSyncTimer);
      poolSyncTimer = null;
    }

    if (totalCount === 0) {
      if (stableGames.length !== 0) {
        lastTotalInputCount = 0;
        commitCatalogPool(ftpList, torList);
      }
      return;
    }

    // Immediate commit on initial data arrival
    if (stableGames.length === 0) {
      lastTotalInputCount = totalCount;
      commitCatalogPool(ftpList, torList);
      return;
    }

    const now = performance.now();
    const countChanged = totalCount !== lastTotalInputCount;
    const isScrollingRecently = now - lastScrollTs < 1500;
    const delayMs = isScrollingRecently
      ? 1600
      : countChanged
        ? 350
        : Math.max(200, 8000 - (now - lastPoolCommitTs));

    poolSyncTimer = setTimeout(() => {
      poolSyncTimer = null;
      lastTotalInputCount = totalCount;
      commitCatalogPool(ftpList, torList);
    }, delayMs);
  });

  // Single O(N) precomputation of keys, timestamps, quality scores, and pre-sorted buckets
  let preparedPool = $derived.by<PreparedStorefrontPool>(() => prepareStorefrontPool(stableGames));

  // Navigation within Storefront
  let selectedGame = $state<GameEntity | null>(null);
  let activeCollection = $state<StorefrontCollectionPayload | null>(null);
  let scrollContainerEl: HTMLDivElement | null = $state(null);

  // Favorites & Installed state
  let favorites = $state.raw<any[]>([]);
  let isMounted = true;

  // Fetch bounded curated pool + exact full-catalog genre counts from Go backend
  $effect(() => {
    if (!useServerStorefrontPool) return;
    const ver = catalogStore.catalogVersion;
    const favIds = (favorites || [])
      .map((f: any) => Number(f?.gameId || f?.game?.id || 0))
      .filter((id: number) => id > 0)
      .slice(0, 60);
    const histIds = (downloadHistory || [])
      .filter((h: any) => h && (h.status === 'completed' || h.isInstalled) && Number(h.gameId) > 0)
      .map((h: any) => Number(h.gameId))
      .slice(0, 60);
    const recentIds = (storefrontStore.recentlyViewed || [])
      .map((r: any) => Number(r?.id || 0))
      .filter((id: number) => id > 0)
      .slice(0, 30);
    const prefGenres = Array.isArray(storefrontStore.preferredGenres)
      ? storefrontStore.preferredGenres.slice(0, 8)
      : [];

    const fp = `${ver}|${favIds.join(',')}|${histIds.join(',')}|${prefGenres.join(',')}`;
    if (fp === lastPoolFingerprint && stableGames.length > 0) return;
    lastPoolFingerprint = fp;

    const seq = ++serverPoolSeq;
    GetStorefrontPool({
      favoriteIds: favIds,
      historyGameIds: histIds,
      recentlyViewedIds: recentIds,
      preferredGenres: prefGenres,
      limit: 750
    })
      .then((res) => {
        if (seq !== serverPoolSeq || !isMounted) return;
        stableGames = Array.isArray(res?.candidates) ? (res.candidates as GameEntity[]) : [];
        serverGenreTiles = Array.isArray(res?.genreTiles) ? res.genreTiles : [];
        lastPoolCommitTs = performance.now();
      })
      .catch(() => {});
  });

  async function loadFavorites() {
    try {
      const res = await GetFavorites();
      if (isMounted) {
        favorites = Array.isArray(res) ? res : [];
      }
    } catch {
      // ignore
    }
  }

  let favoriteLookup = $derived.by(() => {
    const ids = new Set<number>();
    const keys = new Set<string>();
    for (const f of favorites || []) {
      if (!f) continue;
      const g = f.game || f;
      const id = Number(f.gameId || g?.id || 0);
      if (id > 0) ids.add(id);
      const tk = normalizeTitleKey(getDisplayTitle(g));
      if (tk) keys.add(tk);
    }
    return { ids, keys };
  });

  let installedLookup = $derived.by(() => {
    const ids = new Set<number>();
    const keys = new Set<string>();
    for (const h of downloadHistory || []) {
      if (h && (h.status === 'completed' || h.isInstalled)) {
        if (h.gameId) ids.add(Number(h.gameId));
        if (h.gameTitle) {
          const tk = normalizeTitleKey(String(h.gameTitle));
          if (tk) keys.add(tk);
        }
      }
    }
    return { ids, keys };
  });

  function isGameFavorite(g: GameEntity | null | undefined): boolean {
    if (!g) return false;
    if (favoriteLookup.ids.size === 0 && favoriteLookup.keys.size === 0) return false;
    if (favoriteLookup.ids.has(g.id)) return true;
    const tk = normalizeTitleKey(getDisplayTitle(g));
    return !!(tk && favoriteLookup.keys.has(tk));
  }

  function isGameInstalled(g: GameEntity | null | undefined): boolean {
    if (!g) return false;
    if (installedLookup.ids.size === 0 && installedLookup.keys.size === 0) return false;
    if (installedLookup.ids.has(g.id)) return true;
    const tk = normalizeTitleKey(getDisplayTitle(g));
    return !!(tk && installedLookup.keys.has(tk));
  }

  async function handleToggleFavorite(g: GameEntity) {
    if (!g || !g.id) return;
    const currentlyFav = isGameFavorite(g);
    const targetId = Number(g.id);
    const targetKey = normalizeTitleKey(getDisplayTitle(g));

    if (currentlyFav) {
      favorites = (favorites || []).filter((f: any) => {
        const fId = Number(f?.gameId || f?.game?.id || 0);
        const fKey = normalizeTitleKey(getDisplayTitle(f?.game || f));
        return fId !== targetId && (!targetKey || fKey !== targetKey);
      });
      try {
        await RemoveFromFavorites(targetId);
      } catch {
        loadFavorites();
      }
    } else {
      favorites = [{ gameId: targetId, status: 'planned', game: g }, ...(favorites || [])];
      try {
        await SetFavoriteStatus(targetId, 'planned');
      } catch {
        loadFavorites();
      }
    }
  }

  let backlogGames = $derived.by<Array<{ game: GameEntity; status: string }>>(() => {
    if (!Array.isArray(favorites) || favorites.length === 0) return [];
    const lightIndex: CatalogIndex = {
      byId: preparedPool.byId,
      byAppId: preparedPool.byAppId,
      byTitle: preparedPool.byTitleKey,
      byCanonical: preparedPool.byTitleKey,
      all: stableGames
    };
    const out: Array<{ game: GameEntity; status: string }> = [];
    const seen = new Set<string>();
    for (const f of favorites) {
      if (!f) continue;
      const status = String(f.status || f.game?.favoriteStatus || 'planned');
      if (status !== 'playing' && status !== 'planned') continue;
      const enriched = enrichFavoriteEntity(f, lightIndex);
      if (!enriched || !enriched.id) continue;
      const tk = normalizeTitleKey(getDisplayTitle(enriched)) || String(enriched.id);
      if (seen.has(tk)) continue;
      seen.add(tk);
      out.push({ game: enriched, status });
    }
    out.sort((a, b) => (a.status === 'playing' ? 0 : 1) - (b.status === 'playing' ? 0 : 1));
    return out.slice(0, 12);
  });

  // StopGame multi-category rotation
  const STOPGAME_SORTS = ['week-top', 'month-top', 'stopgame', 'best', 'default'] as const;
  const STOPGAME_SORT_LABELS: Record<string, string> = {
    'week-top': 'Подборка недели',
    'month-top': 'Лучшее за месяц',
    stopgame: 'Выбор редакции',
    best: 'Лучшие подборки',
    default: 'Свежие подборки'
  };

  let isStopGameLoading = $state<boolean>(false);
  let isLoadingMore = $state<boolean>(false);

  function shuffleArray<T>(arr: T[]): T[] {
    const copy = [...arr];
    for (let i = copy.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [copy[i], copy[j]] = [copy[j], copy[i]];
    }
    return copy;
  }

  async function loadInitialCompilations(force = false) {
    if (stableGames.length === 0) return;
    if (storefrontStore.hasLoadedInitialCompilations && !force) return;

    try {
      isStopGameLoading = true;
      let res = await GetStopGameCompilations('week-top', 1).catch(() => null);
      if (!res || !Array.isArray(res.items) || res.items.length === 0) {
        res = await GetStopGameCompilations('best', 1).catch(() => null);
      }
      if (!res || !Array.isArray(res.items) || res.items.length === 0) {
        storefrontStore.hasLoadedInitialCompilations = true;
        return;
      }

      const candidates = shuffleArray(res.items).slice(0, 4);
      const rawDetails = await Promise.all(
        candidates.map((item) => GetStopGameCompilationDetail(item.id, false).catch(() => null))
      );

      const validDetails: CompilationDetail[] = (rawDetails.filter(
        (d): d is any => !!(d && Array.isArray((d as any).games) && (d as any).games.length > 0)
      ) as unknown) as CompilationDetail[];

      const eligibleHeroComps = validDetails
        .map((c) => ({
          comp: c,
          count: (c.games || []).filter((g) => g.inLibrary && g.duckeGame).length
        }))
        .filter((x) => x.count >= 2);

      let chosenHeroId: string | null = null;
      if (eligibleHeroComps.length > 0) {
        const chosen = eligibleHeroComps[Math.floor(Math.random() * eligibleHeroComps.length)].comp;
        chosenHeroId = chosen.id;
        storefrontStore.seenCompilationIds.add(chosen.id);
        storefrontStore.heroCompilation = chosen;
      }

      const remaining = validDetails.filter((d) => d && d.id !== chosenHeroId);
      const top = remaining.slice(0, 1);
      const bottom = remaining.slice(1, 3);
      top.forEach((x) => storefrontStore.seenCompilationIds.add(x.id));
      bottom.forEach((x) => storefrontStore.seenCompilationIds.add(x.id));

      storefrontStore.topCompilations = top;
      storefrontStore.bottomCompilations = bottom;
      storefrontStore.stopGamePages['week-top'] = 1;
      storefrontStore.stopGameSortIndex = 1;
      storefrontStore.hasLoadedInitialCompilations = true;
    } catch (e) {
      console.warn('Failed to load initial StopGame compilations:', e);
    } finally {
      isStopGameLoading = false;
    }
  }

  async function loadMoreCompilations() {
    if (isLoadingMore || isStopGameLoading || stableGames.length === 0) return;
    try {
      isLoadingMore = true;
      const sortKey = STOPGAME_SORTS[storefrontStore.stopGameSortIndex % STOPGAME_SORTS.length];
      storefrontStore.stopGameSortIndex += 1;

      const nextPage = (storefrontStore.stopGamePages[sortKey] || 0) + 1;
      const res = await GetStopGameCompilations(sortKey, nextPage).catch(() => null);
      if (!res || !Array.isArray(res.items) || res.items.length === 0) {
        storefrontStore.stopGamePages[sortKey] = 0;
        return;
      }

      const totalPages = res.totalPages || 1;
      storefrontStore.stopGamePages[sortKey] = nextPage >= totalPages ? 0 : nextPage;

      const unseen = res.items.filter((item) => !storefrontStore.seenCompilationIds.has(item.id));
      const candidates = shuffleArray(unseen.length > 0 ? unseen : res.items).slice(0, 2);
      candidates.forEach((c) => storefrontStore.seenCompilationIds.add(c.id));

      const details = await Promise.all(
        candidates.map((c) => GetStopGameCompilationDetail(c.id, false).catch(() => null))
      );

      const valid = (details.filter(
        (d): d is any => !!(d && Array.isArray((d as any).games) && (d as any).games.length > 0)
      ) as unknown) as CompilationDetail[];

      if (valid.length > 0) {
        const tagged = valid.map((c) => ({
          ...c,
          authorName: STOPGAME_SORT_LABELS[sortKey] || c.authorName
        }));
        storefrontStore.bottomCompilations = [...storefrontStore.bottomCompilations, ...tagged];
      }
    } catch (e) {
      console.warn('Failed to load more compilations:', e);
    } finally {
      isLoadingMore = false;
    }
  }

  // Taste profile (O(1) lookup via preparedPool)
  let tasteProfile = $derived.by(() =>
    buildTasteProfile(
      stableGames,
      favorites,
      downloadHistory,
      storefrontStore.recentlyViewed,
      storefrontStore.preferredGenres,
      preparedPool
    )
  );

  // Core Catalog Shelves (decoupled from anchorOffset, spotlightOffset, StopGame infinite scroll, and activeTabList)
  let coreFeed = $derived.by(() => {
    const seed = storefrontStore.shuffleSeed;
    const isExcluded = storefrontStore.isDismissed;
    const seenIds = new Set<number>();
    const seenKeys = new Set<string>();

    const personalizedFull = getPersonalizedFromPool(preparedPool, tasteProfile, {
      limit: 60,
      seed,
      isExcluded,
      registerSeen: false
    });
    const personalized = personalizedFull.slice(0, 14);
    for (const item of personalized) {
      seenIds.add(item.game.id);
      const tk = normalizeTitleKey(getDisplayTitle(item.game));
      if (tk) seenKeys.add(tk);
    }

    const quickTopForHero = pickFromPrepared(preparedPool.byTopRated, 10, new Set(), new Set(), isExcluded);
    const quickRecentForHero = pickFromPrepared(preparedPool.byRecent, 10, new Set(), new Set(), isExcluded);
    const heroSlides: HeroSlideItem[] = buildSmartHeroItems({
      allGames: stableGames,
      personalized: personalizedFull,
      hasPersonalSignals: tasteProfile.hasPersonalSignals,
      heroCompilation: storefrontStore.heroCompilation,
      recentGames: quickRecentForHero,
      topRatedGames: quickTopForHero,
      seed,
      isExcluded,
      limit: 8
    });
    for (const h of heroSlides) {
      seenIds.add(h.game.id);
      const tk = normalizeTitleKey(getDisplayTitle(h.game));
      if (tk) seenKeys.add(tk);
    }

    const recent = pickFromPrepared(preparedPool.byRecent, 18, seenIds, seenKeys, isExcluded);
    const hiddenGems = pickFromPrepared(preparedPool.byHiddenGems, 18, seenIds, seenKeys, isExcluded);
    const gamepadReady = pickFromPrepared(preparedPool.byGamepad, 18, seenIds, seenKeys, isExcluded);
    const compactHits = pickFromPrepared(preparedPool.byCompact, 18, seenIds, seenKeys, isExcluded);

    return {
      personalized,
      personalizedFull,
      heroSlides,
      recent,
      hiddenGems,
      gamepadReady,
      compactHits,
      coreSeenIds: seenIds,
      coreSeenKeys: seenKeys
    };
  });

  // Independent Anchor Shelves ("Похоже на ...")
  let anchorShelves = $derived.by<{ anchorShelf1: SimilarShelfResult | null; anchorShelf2: SimilarShelfResult | null }>(() => {
    const anchors = tasteProfile.anchorGames;
    if (anchors.length === 0) return { anchorShelf1: null, anchorShelf2: null };

    const seed = storefrontStore.shuffleSeed;
    const isExcluded = storefrontStore.isDismissed;
    const seenIds = new Set<number>(coreFeed.coreSeenIds);
    const seenKeys = new Set<string>(coreFeed.coreSeenKeys);

    let anchorShelf1: SimilarShelfResult | null = null;
    let anchor1Idx = -1;
    const startIdx = storefrontStore.anchorOffset % anchors.length;
    for (let attempt = 0; attempt < anchors.length; attempt++) {
      const idx = (startIdx + attempt) % anchors.length;
      const res = getSimilarFromPool(preparedPool, anchors[idx], {
        limit: 16,
        seed,
        seenIds,
        seenKeys,
        ownedIds: tasteProfile.ownedIds,
        ownedKeys: tasteProfile.ownedKeys,
        isExcluded
      });
      if (res) {
        anchorShelf1 = res;
        anchor1Idx = idx;
        break;
      }
    }

    let anchorShelf2: SimilarShelfResult | null = null;
    if (anchors.length > 1) {
      for (let attempt = 1; attempt < anchors.length; attempt++) {
        const idx = (Math.max(0, anchor1Idx) + attempt) % anchors.length;
        if (idx === anchor1Idx) continue;
        const res = getSimilarFromPool(preparedPool, anchors[idx], {
          limit: 16,
          seed: seed + 7,
          seenIds,
          seenKeys,
          ownedIds: tasteProfile.ownedIds,
          ownedKeys: tasteProfile.ownedKeys,
          isExcluded
        });
        if (res) {
          anchorShelf2 = res;
          break;
        }
      }
    }

    return { anchorShelf1, anchorShelf2 };
  });

  // Independent Spotlight ("В фокусе")
  let spotlight = $derived.by(() =>
    pickSpotlightFromPool(
      preparedPool,
      tasteProfile,
      storefrontStore.shuffleSeed + storefrontStore.spotlightOffset,
      new Set<number>(coreFeed.coreSeenIds),
      new Set<string>(coreFeed.coreSeenKeys),
      storefrontStore.isDismissed
    )
  );

  // Instant Genre Tiles (uses exact full-catalog counts from server when nothing dismissed)
  let genreTiles = $derived.by(() => {
    if (storefrontStore.dismissedCount === 0) {
      if (useServerStorefrontPool && serverGenreTiles.length > 0) return serverGenreTiles;
      return preparedPool.genreTiles;
    }
    return getGenreTileStats(stableGames, storefrontStore.isDismissed);
  });

  // Independent StopGame Shelves (appending on scroll NEVER recomputes catalog shelves)
  function filterCompList(comps: CompilationDetail[]) {
    const isExcluded = storefrontStore.isDismissed;
    const seenIds = new Set<number>(coreFeed.coreSeenIds);
    const seenKeys = new Set<string>(coreFeed.coreSeenKeys);

    return comps
      .map((comp) => {
        const list: CompilationGame[] = [];
        for (const cg of comp.games || []) {
          if (!cg || !cg.inLibrary || !cg.duckeGame) continue;
          if (isExcluded(cg.duckeGame)) continue;
          const tk = normalizeTitleKey(cg.title);
          if (seenIds.has(cg.duckeGame.id) || (tk && seenKeys.has(tk))) continue;
          seenIds.add(cg.duckeGame.id);
          if (tk) seenKeys.add(tk);
          list.push(cg);
        }
        return {
          id: comp.id,
          title: cleanCompilationTitle(comp.title),
          subtitle: comp.authorName && STOPGAME_SORT_LABELS[comp.authorName] ? comp.authorName : undefined,
          games: list
        };
      })
      .filter((s) => s.games.length >= 3);
  }

  let topStopGameShelves = $derived.by(() => filterCompList(storefrontStore.topCompilations));
  let bottomStopGameShelves = $derived.by(() => filterCompList(storefrontStore.bottomCompilations));

  // Lazy Top-10 Tabbed List (computes ONLY the currently active tab)
  type TabKey = 'topRated' | 'recent' | 'rpg' | 'action' | 'indie' | 'strategy' | 'gamepad';
  let activeTabList = $state<TabKey>('topRated');
  const tabDefs: { id: TabKey; label: string }[] = [
    { id: 'topRated', label: 'Лидеры рейтинга' },
    { id: 'recent', label: 'Новинки' },
    { id: 'rpg', label: 'RPG' },
    { id: 'action', label: 'Экшен' },
    { id: 'indie', label: 'Инди' },
    { id: 'strategy', label: 'Стратегии' },
    { id: 'gamepad', label: 'Геймпад' }
  ];

  let currentTabListGames = $derived.by<GameEntity[]>(() => {
    const isExcluded = storefrontStore.isDismissed;
    switch (activeTabList) {
      case 'topRated':
        return pickFromPrepared(preparedPool.byTopRated, 10, new Set(), new Set(), isExcluded);
      case 'recent':
        return pickFromPrepared(preparedPool.byRecent, 10, new Set(), new Set(), isExcluded);
      case 'rpg':
        return pickCategoryFromPrepared(preparedPool, ['rpg', 'ролевая', 'ролевые'], 10, isExcluded);
      case 'action':
        return pickCategoryFromPrepared(preparedPool, ['action', 'экшен', 'боевик', 'shooter', 'шутер'], 10, isExcluded);
      case 'indie':
        return pickCategoryFromPrepared(preparedPool, ['indie', 'инди'], 10, isExcluded);
      case 'strategy':
        return pickCategoryFromPrepared(preparedPool, ['strategy', 'стратегия', 'стратегии'], 10, isExcluded);
      case 'gamepad':
        return pickFromPrepared(preparedPool.byGamepad, 10, new Set(), new Set(), isExcluded);
    }
  });

  // Hero Carousel State & Lazy Screenshot Caching (only active + next + spotlight)
  let heroScreensCache = $state<Record<number, string[]>>({});
  let isHeroHovered = $state<boolean>(false);
  let heroTimer: ReturnType<typeof setInterval> | null = null;

  async function ensureScreenshotsCached(list: GameEntity[]) {
    for (const g of list) {
      if (!g || !g.id || heroScreensCache[g.id]) continue;
      if (Array.isArray(g.screenshots) && g.screenshots.length > 0) {
        heroScreensCache[g.id] = g.screenshots;
        continue;
      }
      const storeCached = storefrontStore.getCachedGameDetails(g.id);
      if (storeCached?.screenshots && storeCached.screenshots.length > 0) {
        heroScreensCache[g.id] = storeCached.screenshots;
        continue;
      }
      try {
        const det = await GetGameDetails(g.id);
        if (det && Array.isArray(det.screenshots) && det.screenshots.length > 0) {
          heroScreensCache[g.id] = det.screenshots;
          storefrontStore.cacheGameDetails(g.id, {
            screenshots: det.screenshots,
            shortDescription: det.shortDescription
          });
        }
      } catch {
        // ignore
      }
    }
  }

  $effect(() => {
    const slides = coreFeed.heroSlides;
    const idx = storefrontStore.currentHeroIndex;
    const spot = spotlight?.game;
    const targets: GameEntity[] = [];
    if (slides.length > 0) {
      const cur = slides[idx % slides.length]?.game;
      const nxt = slides[(idx + 1) % slides.length]?.game;
      if (cur) targets.push(cur);
      if (nxt && nxt.id !== cur?.id) targets.push(nxt);
    }
    if (spot) targets.push(spot);
    if (targets.length > 0) {
      untrack(() => ensureScreenshotsCached(targets));
    }
  });

  $effect(() => {
    if (coreFeed.heroSlides.length > 0 && storefrontStore.currentHeroIndex >= coreFeed.heroSlides.length) {
      storefrontStore.currentHeroIndex = 0;
    }
  });

  function nextHero() {
    const len = coreFeed.heroSlides.length;
    if (len <= 1) return;
    storefrontStore.currentHeroIndex = (storefrontStore.currentHeroIndex + 1) % len;
  }

  function prevHero() {
    const len = coreFeed.heroSlides.length;
    if (len <= 1) return;
    storefrontStore.currentHeroIndex = (storefrontStore.currentHeroIndex - 1 + len) % len;
  }

  // Hover Preview Coordinator (Steam-like popover after 420ms delay)
  let hoverGame = $state<GameEntity | null>(null);
  let hoverRect = $state<DOMRect | null>(null);
  let hoverReason = $state<string>('');
  let hoverVisible = $state<boolean>(false);
  let hoverTimer: ReturnType<typeof setTimeout> | null = null;

  function handleCardHoverStart(g: GameEntity, el: HTMLElement, reason: string = '') {
    if (hoverTimer) clearTimeout(hoverTimer);
    if (!g || !el) return;
    if (hoverVisible && hoverGame?.id === g.id) {
      hoverRect = el.getBoundingClientRect();
      hoverReason = reason;
      return;
    }
    hoverVisible = false;
    hoverTimer = setTimeout(() => {
      if (!el.isConnected) return;
      hoverGame = g;
      hoverRect = el.getBoundingClientRect();
      hoverReason = reason;
      hoverVisible = true;
    }, 420);
  }

  function handleCardHoverEnd() {
    if (hoverTimer !== null) {
      clearTimeout(hoverTimer);
      hoverTimer = null;
    }
    if (hoverVisible) {
      hoverVisible = false;
    }
  }

  // Navigation & Drilldown Helpers
  function openGameDetail(g: GameEntity) {
    handleCardHoverEnd();
    if (scrollContainerEl && !activeCollection && !selectedGame) {
      storefrontStore.savedScrollTop = scrollContainerEl.scrollTop;
    }
    storefrontStore.recordView(g);
    selectedGame = g;
  }

  function closeGameDetail() {
    selectedGame = null;
    if (!activeCollection) {
      restoreScrollPosition();
    }
  }

  function openCollection(payload: StorefrontCollectionPayload) {
    handleCardHoverEnd();
    if (scrollContainerEl && !activeCollection && !selectedGame) {
      storefrontStore.savedScrollTop = scrollContainerEl.scrollTop;
    }
    activeCollection = payload;
  }

  function closeCollection() {
    activeCollection = null;
    restoreScrollPosition();
  }

  function openCategoryById(categoryIdOrLabel: string) {
    if (typeof QueryStorefrontCategory === 'function') {
      const localFallback = filterGamesByCategory(stableGames, categoryIdOrLabel, storefrontStore.isDismissed);
      openCollection({
        id: `cat-${categoryIdOrLabel}`,
        title: localFallback.title,
        subtitle: 'Подборка каталога',
        games: localFallback.games
      });
      QueryStorefrontCategory(categoryIdOrLabel, 240)
        .then((res) => {
          if (!res || !Array.isArray(res.games) || !isMounted) return;
          if (!activeCollection || activeCollection.id !== `cat-${categoryIdOrLabel}`) return;
          const isExcl = storefrontStore.isDismissed;
          const filtered = res.games.filter((g) => g && !isExcl(g as GameEntity)) as GameEntity[];
          activeCollection = {
            id: `cat-${categoryIdOrLabel}`,
            title: res.title || localFallback.title,
            subtitle: 'Подборка каталога',
            games: filtered
          };
        })
        .catch(() => {});
      return;
    }
    const res = filterGamesByCategory(stableGames, categoryIdOrLabel, storefrontStore.isDismissed);
    openCollection({
      id: `cat-${categoryIdOrLabel}`,
      title: res.title,
      subtitle: 'Подборка каталога',
      games: res.games
    });
  }

  function restoreScrollPosition() {
    const targetTop = storefrontStore.savedScrollTop || 0;
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        if (scrollContainerEl) {
          scrollContainerEl.scrollTop = targetTop;
        }
      });
    });
  }

  function scrollShelf(shelfId: string, direction: 'left' | 'right') {
    const el = document.getElementById(shelfId);
    if (!el) return;
    const scrollAmount = direction === 'left' ? -el.clientWidth * 0.75 : el.clientWidth * 0.75;
    el.scrollBy({ left: scrollAmount, behavior: 'smooth' });
  }

  function handleMainScroll(e: Event) {
    lastScrollTs = performance.now();
    if (hoverTimer !== null || hoverVisible) {
      handleCardHoverEnd();
    }
    const target = e.currentTarget as HTMLElement;
    if (!target) return;
    storefrontStore.savedScrollTop = target.scrollTop;

    if (!scrollMoreTimer) {
      scrollMoreTimer = setTimeout(() => {
        scrollMoreTimer = null;
        if (!scrollContainerEl) return;
        const { scrollTop, scrollHeight, clientHeight } = scrollContainerEl;
        if (scrollHeight - (scrollTop + clientHeight) < 420) {
          loadMoreCompilations();
        }
      }, 150);
    }
  }

  function handleRefreshFeed() {
    handleCardHoverEnd();
    storefrontStore.refreshFeed();
  }

  function handleDismissGame(g: GameEntity) {
    handleCardHoverEnd();
    storefrontStore.dismissGame(g);
  }

  let showTasteBar = $derived(
    (!tasteProfile.hasPersonalSignals && !storefrontStore.tasteBarDismissed) ||
      storefrontStore.tasteBarManuallyOpen
  );

  $effect(() => {
    if (stableGames.length > 0 && !storefrontStore.hasLoadedInitialCompilations && !isStopGameLoading) {
      loadInitialCompilations();
    }
  });

  onMount(() => {
    isMounted = true;
    loadFavorites();
    if (stableGames.length > 0) {
      loadInitialCompilations();
    }
    restoreScrollPosition();

    heroTimer = setInterval(() => {
      if (!isHeroHovered && !selectedGame && !activeCollection) {
        nextHero();
      }
    }, 8000);

    const unsubFav = EventsOn('favorites:updated', () => {
      if (isMounted) loadFavorites();
    });

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        handleCardHoverEnd();
        if (selectedGame) {
          closeGameDetail();
          e.stopPropagation();
        } else if (activeCollection) {
          closeCollection();
          e.stopPropagation();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);

    return () => {
      isMounted = false;
      handleCardHoverEnd();
      if (poolSyncTimer) clearTimeout(poolSyncTimer);
      if (scrollMoreTimer) clearTimeout(scrollMoreTimer);
      if (heroTimer) clearInterval(heroTimer);
      if (typeof unsubFav === 'function') unsubFav();
      window.removeEventListener('keydown', handleKeyDown);
    };
  });

  onDestroy(() => {
    isMounted = false;
    handleCardHoverEnd();
    if (poolSyncTimer) clearTimeout(poolSyncTimer);
    if (scrollMoreTimer) clearTimeout(scrollMoreTimer);
    if (heroTimer) clearInterval(heroTimer);
  });
</script>

<div class="flex-1 flex flex-col h-full bg-canvas text-white select-none overflow-hidden font-sans">
  {#if selectedGame}
    <!-- DRILLDOWN: FULL GAME DETAIL VIEW -->
    <div class="flex-1 flex flex-col h-full overflow-hidden">
      <header class="h-11 bg-panel/60 border-b border-white/[0.06] flex items-stretch justify-between gap-4 flex-shrink-0 z-20">
        <button
          data-nav-item
          type="button"
          onclick={closeGameDetail}
          class="flex items-center gap-2 px-5 h-full rounded-none border-r border-white/[0.06] bg-transparent hover:bg-white/[0.06] text-xs font-medium text-white/80 hover:text-white transition-colors cursor-pointer shrink-0"
        >
          <ArrowLeft size={14} weight="regular" />
          <span>{activeCollection ? `Назад к «${activeCollection.title}»` : 'Назад к Витрине'}</span>
        </button>

        <div class="px-6 flex items-center min-w-0 text-xs text-white/65">
          <span class="truncate max-w-[360px] font-medium text-white/85">{getDisplayTitle(selectedGame)}</span>
        </div>
      </header>

      <div class="flex-1 overflow-hidden">
        <GameDetailView
          game={selectedGame}
          {downloadPath}
          {onStartDownload}
          {onSelectFolder}
          {onUpdateDownloadPath}
          onSelectGenre={(genre: string) => {
            selectedGame = null;
            openCategoryById(genre);
          }}
          onSelectTag={(tag: string) => {
            selectedGame = null;
            openCategoryById(tag);
          }}
        />
      </div>
    </div>
  {:else if activeCollection}
    <!-- DRILLDOWN: INLINE COLLECTION / CATEGORY VIEW -->
    <StorefrontCollectionView
      collection={activeCollection}
      isFavorite={isGameFavorite}
      isInstalled={isGameInstalled}
      onBack={closeCollection}
      onSelectGame={openGameDetail}
      onToggleFavorite={handleToggleFavorite}
      onDismiss={handleDismissGame}
      onHoverStart={handleCardHoverStart}
      onHoverEnd={handleCardHoverEnd}
    />
  {:else}
    <!-- MAIN STOREFRONT CANVAS -->
    <div
      bind:this={scrollContainerEl}
      onscroll={handleMainScroll}
      data-nav-zone="grid"
      class="flex-1 overflow-y-auto custom-scrollbar relative"
    >
      <div class="w-full relative z-10 pb-10">
        {#if isLoading && stableGames.length === 0}
          {@render storefrontSkeleton()}
        {:else if stableGames.length === 0}
          <div class="py-24 px-6 text-center text-xs space-y-4 max-w-md mx-auto">
            <GameController size={36} weight="regular" class="mx-auto text-white/30" />
            <div class="space-y-1">
              <p class="font-medium text-sm text-white">Нет подключённых источников</p>
              <p class="text-xs text-muted leading-relaxed">
                Подключите JSON-каталог или FTP/SFTP-сервер для отображения игр.
              </p>
            </div>
            <button
              data-nav-item
              type="button"
              class="px-5 py-2.5 rounded-none bg-white text-canvas hover:bg-white/90 text-xs font-semibold uppercase tracking-[0.08em] transition-colors cursor-pointer"
              onclick={onOpenWizard}
            >
              Настроить источники
            </button>
          </div>
        {:else}
          <!-- 1. FLUSH STICKY TOP COMMAND STRIP & OPTIONAL TASTE DRAWER -->
          <div class="sticky top-0 z-30 bg-canvas/95 backdrop-blur-md border-b border-white/[0.06]">
            <div class="h-11 flex items-stretch justify-between gap-4">
              <div class="px-6 flex items-center gap-2 min-w-0">
                <h1 class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/60">Витрина</h1>
                <span class="text-[11px] text-white/25">·</span>
                <span class="text-[11px] font-mono text-white/40 tabular-nums">
                  {stableGames.length.toLocaleString('ru-RU')}
                </span>
              </div>

              <div class="flex items-stretch divide-x divide-white/[0.06] border-l border-white/[0.06]">
                {#if storefrontStore.dismissedCount > 0}
                  <button
                    type="button"
                    onclick={() => storefrontStore.clearDismissed()}
                    title="Вернуть скрытые игры"
                    class="px-4 h-full rounded-none bg-transparent hover:bg-white/[0.06] text-[11.5px] text-white/60 hover:text-white inline-flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
                  >
                    <Eye size={13} weight="regular" />
                    <span>Скрыто: {storefrontStore.dismissedCount} · Сбросить</span>
                  </button>
                {/if}

                <button
                  type="button"
                  onclick={() => storefrontStore.toggleTasteBarManual()}
                  class="px-4 h-full rounded-none text-[11.5px] inline-flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap {showTasteBar ? 'bg-white text-canvas font-medium' : 'bg-transparent hover:bg-white/[0.06] text-white/65 hover:text-white'}"
                >
                  <SlidersHorizontal size={13} weight="regular" />
                  <span>Вкусы</span>
                  {#if storefrontStore.preferredGenres.length > 0}
                    <span class="font-mono tabular-nums {showTasteBar ? 'text-canvas/70' : 'text-accent'}">({storefrontStore.preferredGenres.length})</span>
                  {/if}
                </button>

                <button
                  type="button"
                  onclick={handleRefreshFeed}
                  class="px-4 h-full rounded-none bg-transparent hover:bg-white/[0.06] text-[11.5px] text-white/65 hover:text-white inline-flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
                >
                  <ArrowsClockwise size={13} weight="regular" />
                  <span>Обновить ленту</span>
                </button>
              </div>
            </div>

            {#if showTasteBar}
              <div class="border-t border-white/[0.06] bg-panel/70 px-6 py-2.5 flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-wrap items-center gap-1">
                  <span class="text-[11px] font-semibold uppercase tracking-[0.08em] text-white/45 mr-2">Любимые жанры:</span>
                  {#each STOREFRONT_CATEGORIES as cat (cat.id)}
                    {@const active = storefrontStore.preferredGenres.includes(cat.id)}
                    <button
                      type="button"
                      onclick={() => storefrontStore.togglePreferredGenre(cat.id)}
                      class="px-3 py-1 rounded-none text-[11.5px] transition-colors cursor-pointer {active ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/60 hover:text-white hover:bg-white/[0.08]'}"
                    >
                      {cat.label}
                    </button>
                  {/each}
                </div>

                {#if !tasteProfile.hasPersonalSignals}
                  <button
                    type="button"
                    aria-label="Скрыть панель жанров"
                    onclick={() => {
                      storefrontStore.setTasteBarDismissed(true);
                      storefrontStore.tasteBarManuallyOpen = false;
                    }}
                    class="p-1.5 rounded-none text-white/40 hover:text-white hover:bg-white/[0.06] transition-colors cursor-pointer"
                  >
                    <X size={14} />
                  </button>
                {/if}
              </div>
            {/if}
          </div>

          <!-- 2. SMART HERO -->
          <StorefrontHero
            slides={coreFeed.heroSlides}
            bind:currentIndex={storefrontStore.currentHeroIndex}
            {heroScreensCache}
            isFavorite={isGameFavorite}
            onSelectGame={openGameDetail}
            onStartDownload={(g) => onStartDownload(g.id, downloadPath)}
            onToggleFavorite={handleToggleFavorite}
            onNext={nextHero}
            onPrev={prevHero}
            onHoverChange={(h) => (isHeroHovered = h)}
          />

          <!-- 3. BACKLOG QUICK RETURN -->
          {#if backlogGames.length > 0}
            <section aria-label="Из вашего бэклога" class="sf-section py-7 space-y-4">
              {@render shelfHeader('Из вашего бэклога', 'shelf-backlog')}
              <div id="shelf-backlog" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each backlogGames as item (item.game.id)}
                  {@const thumb = sanitizeMediaUrl(item.game.headerImage || item.game.backgroundImage || item.game.capsuleImage || '')}
                  {@const statusLabel = getFavoriteStatusLabel(item.status)}
                  <div
                    role="button"
                    tabindex="0"
                    onclick={() => openGameDetail(item.game)}
                    onkeydown={(e) => e.key === 'Enter' && openGameDetail(item.game)}
                    onmouseenter={(e) => handleCardHoverStart(item.game, e.currentTarget as HTMLElement, statusLabel)}
                    onmouseleave={handleCardHoverEnd}
                    onmousedown={handleCardHoverEnd}
                    class="group flex-shrink-0 w-[216px] sm:w-[236px] cursor-pointer select-none text-left"
                  >
                    <div data-surface={thumb ? 'dark' : undefined} class="relative aspect-[460/215] w-full rounded-none overflow-hidden ring-1 ring-inset ring-transparent group-hover:ring-white/30 transition-shadow duration-150 {thumb ? 'bg-panel' : 'bg-panel border border-white/[0.06]'}">
                      {#if thumb}
                        <img
                          src={thumb}
                          alt={getDisplayTitle(item.game)}
                          loading="lazy"
                          decoding="async"
                          class="w-full h-full object-cover"
                        />
                        <div class="absolute inset-0 bg-black/10 group-hover:bg-transparent transition-colors duration-150 pointer-events-none"></div>
                      {:else}
                        <div class="w-full h-full flex items-center justify-center text-white/20">
                          <GameController size={22} />
                        </div>
                      {/if}
                    </div>
                    <div class="pt-2 px-0.5 space-y-0.5">
                      <h4 class="text-[13px] font-medium text-white/90 group-hover:text-white truncate">
                        {getDisplayTitle(item.game)}
                      </h4>
                      <span class="text-[11px] text-accent block truncate">{statusLabel}</span>
                    </div>
                  </div>
                {/each}
              </div>
            </section>
          {/if}

          <!-- 4. PERSONALIZED WIDE CARDS ("Подобрано для вас") -->
          {#if coreFeed.personalized.length > 0}
            <section aria-label="Подобрано для вас" class="sf-section py-7 space-y-4">
              {@render shelfHeader(
                tasteProfile.hasPersonalSignals ? 'Подобрано для вас' : 'Стоит обратить внимание',
                'shelf-personalized',
                () => {
                  const reasonMap: Record<number, string> = {};
                  for (const item of coreFeed.personalizedFull) reasonMap[item.game.id] = item.reason;
                  openCollection({
                    id: 'personalized',
                    title: tasteProfile.hasPersonalSignals ? 'Подобрано для вас' : 'Стоит обратить внимание',
                    subtitle: 'На основе ваших жанров и библиотеки',
                    games: coreFeed.personalizedFull.map((x) => x.game),
                    reasonMap
                  });
                }
              )}
              <div id="shelf-personalized" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each coreFeed.personalized as rec (rec.game.id)}
                  <StorefrontWideCard
                    game={rec.game}
                    reason={rec.reason}
                    isFavorite={isGameFavorite(rec.game)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          <!-- 5. CONTEXTUAL "SIMILAR TO <GAME 1>" OR WEEKLY STOPGAME -->
          {#if anchorShelves.anchorShelf1}
            {@const sim = anchorShelves.anchorShelf1}
            <section aria-label="Похоже на {getDisplayTitle(sim.anchor)}" class="sf-section py-7 space-y-4">
              <div class="px-6 flex items-center justify-between gap-4">
                <div class="flex items-baseline gap-2.5 min-w-0">
                  <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55 shrink-0">
                    Похоже на «{getDisplayTitle(sim.anchor)}»
                  </span>
                  {#if sim.subtitle}
                    <span class="text-[11.5px] text-white/35 truncate hidden sm:inline">{sim.subtitle}</span>
                  {/if}
                </div>

                <div class="flex items-center gap-3 shrink-0">
                  {#if tasteProfile.anchorGames.length > 1}
                    <button
                      type="button"
                      onclick={() => storefrontStore.cycleAnchor()}
                      class="text-[11px] font-semibold uppercase tracking-[0.1em] text-white/50 hover:text-white transition-colors cursor-pointer"
                    >
                      Другая игра
                    </button>
                  {/if}
                  <button
                    type="button"
                    onclick={() =>
                      openCollection({
                        id: `similar-${sim.anchor.id}`,
                        title: `Похоже на «${getDisplayTitle(sim.anchor)}»`,
                        subtitle: sim.subtitle,
                        games: sim.games
                      })}
                    class="text-[11px] font-semibold uppercase tracking-[0.1em] text-white/50 hover:text-white transition-colors cursor-pointer"
                  >
                    Все →
                  </button>
                  {@render shelfArrows('shelf-similar-1')}
                </div>
              </div>

              <div id="shelf-similar-1" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each sim.games as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {:else if topStopGameShelves.length > 0}
            {@render stopGameShelf(topStopGameShelves[0])}
          {/if}

          <!-- 6. GENRE & CATEGORY TILES -->
          <div class="sf-section">
            <StorefrontCategoryGrid
              categories={genreTiles}
              onSelectCategory={openCategoryById}
            />
          </div>

          <!-- 7. CURATED SHELVES #1: RECENT & HIDDEN GEMS -->
          {#if coreFeed.recent.length > 0}
            <section aria-label="Свежие релизы и обновления" class="sf-section py-7 space-y-4">
              {@render shelfHeader('Свежие релизы и обновления', 'shelf-recent', () =>
                openCollection({
                  id: 'recent-all',
                  title: 'Свежие релизы и обновления',
                  games: pickFromPrepared(preparedPool.byRecent, 120, new Set(), new Set(), storefrontStore.isDismissed)
                })
              )}
              <div id="shelf-recent" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each coreFeed.recent as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          {#if coreFeed.hiddenGems.length > 0}
            <section aria-label="Скрытые жемчужины" class="sf-section py-7 space-y-4">
              {@render shelfHeader('Скрытые жемчужины', 'shelf-gems', () =>
                openCollection({
                  id: 'gems-all',
                  title: 'Скрытые жемчужины',
                  subtitle: 'Высокие оценки при небольшом числе отзывов',
                  games: pickFromPrepared(preparedPool.byHiddenGems, 120, new Set(), new Set(), storefrontStore.isDismissed)
                })
              )}
              <div id="shelf-gems" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each coreFeed.hiddenGems as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          <!-- 8. SPOTLIGHT BANNER ("В фокусе") -->
          {#if spotlight}
            <div class="sf-section">
              <StorefrontSpotlight
                game={spotlight.game}
                screens={heroScreensCache[spotlight.game.id] || spotlight.game.screenshots || []}
                reason={spotlight.reason}
                isFavorite={isGameFavorite(spotlight.game)}
                onSelect={openGameDetail}
                onDownload={(g) => onStartDownload(g.id, downloadPath)}
                onToggleFavorite={handleToggleFavorite}
                onCycle={() => storefrontStore.cycleSpotlight()}
              />
            </div>
          {/if}

          <!-- 9. INTERACTIVE QUICK PICKER ("Во что поиграть?") -->
          <div class="sf-section">
            <StorefrontQuickPicker
              games={stableGames}
              isExcluded={storefrontStore.isDismissed}
              isFavorite={isGameFavorite}
              onSelectGame={openGameDetail}
              onToggleFavorite={handleToggleFavorite}
              onHoverStart={handleCardHoverStart}
              onHoverEnd={handleCardHoverEnd}
            />
          </div>

          <!-- 10. CURATED SHELVES #2: GAMEPAD, COMPACT <=10GB, SIMILAR #2 -->
          {#if coreFeed.gamepadReady.length > 0}
            <section aria-label="Для геймпада и Steam Deck" class="sf-section py-7 space-y-4">
              {@render shelfHeader('Для геймпада и Steam Deck', 'shelf-gamepad', () =>
                openCollection({
                  id: 'gamepad-all',
                  title: 'Для геймпада и Steam Deck',
                  subtitle: 'Полная поддержка контроллера',
                  games: pickFromPrepared(preparedPool.byGamepad, 120, new Set(), new Set(), storefrontStore.isDismissed)
                })
              )}
              <div id="shelf-gamepad" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each coreFeed.gamepadReady as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          {#if coreFeed.compactHits.length > 0}
            <section aria-label="Компактные до 10 ГБ" class="sf-section py-7 space-y-4">
              {@render shelfHeader('Компактные до 10 ГБ', 'shelf-compact', () =>
                openCollection({
                  id: 'compact-all',
                  title: 'Компактные до 10 ГБ',
                  games: pickFromPrepared(preparedPool.byCompact, 120, new Set(), new Set(), storefrontStore.isDismissed)
                })
              )}
              <div id="shelf-compact" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each coreFeed.compactHits as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          {#if anchorShelves.anchorShelf2}
            {@const sim2 = anchorShelves.anchorShelf2}
            <section aria-label="Похоже на {getDisplayTitle(sim2.anchor)}" class="sf-section py-7 space-y-4">
              {@render shelfHeader(`Похоже на «${getDisplayTitle(sim2.anchor)}»`, 'shelf-similar-2', () =>
                openCollection({
                  id: `similar2-${sim2.anchor.id}`,
                  title: `Похоже на «${getDisplayTitle(sim2.anchor)}»`,
                  subtitle: sim2.subtitle,
                  games: sim2.games
                })
              )}
              <div id="shelf-similar-2" class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
                {#each sim2.games as g (g.id)}
                  <StorefrontPosterCard
                    game={g}
                    isFavorite={isGameFavorite(g)}
                    isInstalled={isGameInstalled(g)}
                    onSelect={openGameDetail}
                    onToggleFavorite={handleToggleFavorite}
                    onDismiss={handleDismissGame}
                    onHoverStart={handleCardHoverStart}
                    onHoverEnd={handleCardHoverEnd}
                  />
                {/each}
              </div>
            </section>
          {/if}

          <!-- 11. EXTENDED TOP-10 TABBED LEDGER -->
          <section aria-label="Топ-10 по категориям" class="sf-section border-t border-white/[0.06]">
            <div class="w-full border-b border-white/[0.06] bg-panel/60 flex items-stretch overflow-x-auto no-scrollbar">
              {#each tabDefs as tab (tab.id)}
                {@const isActive = activeTabList === tab.id}
                <button
                  data-nav-item
                  type="button"
                  onclick={() => (activeTabList = tab.id)}
                  class="h-11 px-5 rounded-none text-[11px] font-semibold uppercase tracking-[0.1em] relative inline-flex items-center transition-colors duration-150 cursor-pointer whitespace-nowrap {isActive ? 'text-white bg-white/[0.03]' : 'text-white/45 hover:text-white/85 hover:bg-white/[0.02]'}"
                >
                  <span>{tab.label}</span>
                  {#if isActive}
                    <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
                  {/if}
                </button>
              {/each}
            </div>

            <div class="grid grid-cols-1 md:grid-cols-2 border-b border-white/[0.06]">
              {#each currentTabListGames as g, idx (g.id)}
                {@const thumb = sanitizeMediaUrl(g.headerImage || g.capsuleImage || g.iconUrl || '')}
                {@const fav = isGameFavorite(g)}
                <div
                  role="button"
                  tabindex="0"
                  onclick={() => openGameDetail(g)}
                  onkeydown={(e) => e.key === 'Enter' && openGameDetail(g)}
                  onmouseenter={(e) => handleCardHoverStart(g, e.currentTarget as HTMLElement)}
                  onmouseleave={handleCardHoverEnd}
                  onmousedown={handleCardHoverEnd}
                  class="group h-[64px] rounded-none border-b border-white/[0.05] md:odd:border-r md:border-white/[0.05] hover:bg-white/[0.035] px-6 flex items-center justify-between gap-3 transition-colors duration-150 cursor-pointer select-none"
                >
                  <div class="flex items-center gap-3 min-w-0">
                    <span class="w-5 text-[11px] font-mono text-white/30 text-center tabular-nums flex-shrink-0">
                      {String(idx + 1).padStart(2, '0')}
                    </span>
                    <div class="w-[78px] h-[44px] rounded-none overflow-hidden bg-panel flex-shrink-0 flex items-center justify-center">
                      {#if thumb}
                        <img src={thumb} alt="" loading="lazy" decoding="async" class="w-full h-full object-cover" />
                      {:else}
                        <GameController size={16} class="text-white/25" />
                      {/if}
                    </div>

                    <div class="min-w-0 flex flex-col justify-center gap-0.5">
                      <h4 class="text-[13.5px] font-medium text-white/90 group-hover:text-white truncate">
                        {getDisplayTitle(g)}
                      </h4>
                      {#if g.genres && g.genres.length > 0}
                        <div class="text-[11px] text-white/45 truncate">
                          {g.genres.slice(0, 2).join(' · ')}
                        </div>
                      {/if}
                    </div>
                  </div>

                  <div class="flex items-center gap-3 flex-shrink-0 tabular-nums">
                    {#if g.reviewPercent}
                      <span class="text-[11.5px] font-mono text-accent">{g.reviewPercent}%</span>
                    {/if}
                    {#if g.sizeDisplay}
                      <span class="text-[11.5px] font-mono text-white/40 hidden sm:inline">{g.sizeDisplay}</span>
                    {/if}
                    <button
                      type="button"
                      title={fav ? 'Убрать из избранного' : 'В избранное'}
                      aria-label={fav ? 'Убрать из избранного' : 'В избранное'}
                      onclick={(e) => {
                        e.stopPropagation();
                        handleToggleFavorite(g);
                      }}
                      class="w-7 h-7 rounded-none hover:bg-white/[0.08] flex items-center justify-center transition-opacity cursor-pointer {fav ? 'text-accent opacity-100' : 'text-white/45 hover:text-white opacity-0 group-hover:opacity-100'}"
                    >
                      <BookmarkSimple size={14} weight={fav ? 'fill' : 'regular'} />
                    </button>
                  </div>
                </div>
              {/each}
            </div>
          </section>

          <!-- 12. INFINITE SCROLL: MULTI-CATEGORY STOPGAME COMPILATIONS -->
          {#if anchorShelves.anchorShelf1 && topStopGameShelves.length > 0}
            {#each topStopGameShelves as compShelf (compShelf.id)}
              {@render stopGameShelf(compShelf)}
            {/each}
          {/if}

          {#each bottomStopGameShelves as compShelf (compShelf.id)}
            {@render stopGameShelf(compShelf)}
          {/each}

          {#if isLoadingMore}
            <div class="flex items-center justify-center gap-2 py-6 text-xs text-white/45">
              <ArrowsClockwise size={15} class="animate-spin text-accent" />
              <span>Загрузка следующих подборок...</span>
            </div>
          {/if}
        {/if}
      </div>
    </div>
  {/if}

  <!-- Single Floating Steam-Style Hover Preview Popover -->
  <StorefrontHoverPreview
    game={hoverGame}
    anchorRect={hoverRect}
    visible={hoverVisible}
    reason={hoverReason}
  />
</div>

{#snippet shelfArrows(shelfId: string)}
  <div class="flex items-center gap-[2px]">
    <button
      type="button"
      aria-label="Прокрутить назад"
      onclick={() => scrollShelf(shelfId, 'left')}
      class="w-7 h-7 rounded-none bg-white/[0.04] hover:bg-white hover:text-canvas text-white/65 flex items-center justify-center cursor-pointer transition-colors"
    >
      <CaretLeft size={15} weight="regular" />
    </button>
    <button
      type="button"
      aria-label="Прокрутить вперёд"
      onclick={() => scrollShelf(shelfId, 'right')}
      class="w-7 h-7 rounded-none bg-white/[0.04] hover:bg-white hover:text-canvas text-white/65 flex items-center justify-center cursor-pointer transition-colors"
    >
      <CaretRight size={15} weight="regular" />
    </button>
  </div>
{/snippet}

{#snippet shelfHeader(title: string, shelfId: string, onShowAll?: () => void)}
  <div class="px-6 flex items-center justify-between gap-4">
    <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55 truncate">{title}</span>
    <div class="flex items-center gap-3 shrink-0">
      {#if onShowAll}
        <button
          type="button"
          onclick={onShowAll}
          class="text-[11px] font-semibold uppercase tracking-[0.1em] text-white/50 hover:text-white transition-colors cursor-pointer"
        >
          Все →
        </button>
      {/if}
      {@render shelfArrows(shelfId)}
    </div>
  </div>
{/snippet}

{#snippet stopGameShelf(compShelf: { id: string; title: string; subtitle?: string; games: CompilationGame[] })}
  <section aria-label={compShelf.title} class="sf-section py-7 space-y-4">
    <div class="px-6 flex items-center justify-between gap-4">
      <div class="flex items-baseline gap-2.5 min-w-0">
        <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55 truncate">
          {compShelf.title}
        </span>
        {#if compShelf.subtitle}
          <span class="text-[11.5px] text-white/35 shrink-0 hidden sm:inline">{compShelf.subtitle}</span>
        {/if}
      </div>

      <div class="flex items-center gap-3 shrink-0">
        <button
          type="button"
          onclick={() =>
            openCollection({
              id: `sg-${compShelf.id}`,
              title: compShelf.title,
              subtitle: compShelf.subtitle,
              games: compShelf.games.filter((cg) => cg.duckeGame).map((cg) => cg.duckeGame!)
            })}
          class="text-[11px] font-semibold uppercase tracking-[0.1em] text-white/50 hover:text-white transition-colors cursor-pointer"
        >
          Все →
        </button>
        {@render shelfArrows(`shelf-sg-${compShelf.id}`)}
      </div>
    </div>

    <div id={`shelf-sg-${compShelf.id}`} class="px-6 flex gap-3 overflow-x-auto no-scrollbar scroll-smooth pb-1">
      {#each compShelf.games as cg (cg.stopGameId || cg.title)}
        {#if cg.duckeGame}
          <StorefrontPosterCard
            game={cg.duckeGame}
            title={cg.title}
            isFavorite={isGameFavorite(cg.duckeGame)}
            isInstalled={isGameInstalled(cg.duckeGame)}
            onSelect={openGameDetail}
            onToggleFavorite={handleToggleFavorite}
            onDismiss={handleDismissGame}
            onHoverStart={handleCardHoverStart}
            onHoverEnd={handleCardHoverEnd}
          />
        {/if}
      {/each}
    </div>
  </section>
{/snippet}

{#snippet storefrontSkeleton()}
  <div class="select-none pointer-events-none">
    <div class="grid grid-cols-12 gap-0 border-b border-white/[0.06]">
      <div class="col-span-12 lg:col-span-8 min-h-[410px] rounded-none bg-white/[0.03] animate-pulse lg:border-r border-white/[0.06]"></div>
      <div class="col-span-12 lg:col-span-4 flex flex-col">
        <div class="grid grid-cols-2 gap-[2px] bg-[#07080a] border-b border-white/[0.06]">
          {#each Array(4) as _}
            <div class="aspect-[16/9] rounded-none bg-white/[0.03] animate-pulse"></div>
          {/each}
        </div>
        <div class="p-6 space-y-3 flex-1">
          <div class="h-16 rounded-none bg-white/[0.03] animate-pulse"></div>
          <div class="h-4 w-2/3 rounded-none bg-white/[0.03] animate-pulse"></div>
        </div>
        <div class="h-11 rounded-none bg-white/[0.04] animate-pulse border-t border-white/[0.06]"></div>
      </div>
    </div>

    <div class="px-6 py-7 flex gap-3 overflow-hidden">
      {#each Array(7) as _, i}
        <div
          class="w-[186px] aspect-[2/3] flex-shrink-0 rounded-none bg-white/[0.03] animate-pulse"
          style="opacity: {Math.max(0.15, 1 - i * 0.12)};"
        ></div>
      {/each}
    </div>
  </div>
{/snippet}

<style>
  .sf-section {
    content-visibility: auto;
    contain-intrinsic-size: auto 340px;
  }
  .no-scrollbar::-webkit-scrollbar {
    display: none;
  }
  .no-scrollbar {
    -ms-overflow-style: none;
    scrollbar-width: none;
  }
</style>
