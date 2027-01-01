<script lang="ts">
  import { onMount } from 'svelte';
  import {
    ArrowLeft,
    ArrowsClockwise,
    GameController,
    CaretRight
  } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { gamepad } from '../../../navigation/gamepad';
  import { GetStopGameCompilations, GetStopGameCompilationDetail, GetStorefrontPool, QueryStorefrontCategory } from '../../../../../bindings/gamevault/app';
  import { catalogStore } from '../../../stores/catalog.svelte';
  import type { CompilationDetail, CompilationGame } from '../../../types/collections';
  import type { GameEntity } from '../../../types/game';
  import { storefrontStore } from '../../../stores/storefront.svelte';
  import {
    prepareStorefrontPool,
    pickFromPrepared,
    getGenreTileStats,
    filterGamesByCategory,
    normalizeTitleKey,
    type PreparedStorefrontPool
  } from '../../../utils/storefrontHelpers';
  import {
    buildTasteProfile,
    getPersonalizedFromPool,
    getSimilarFromPool,
    type SimilarShelfResult
  } from '../../../utils/storefrontRecommendations';
  import { getDisplayTitle, cleanCompilationTitle } from '../../../utils/titleUtils';
  import {
    getInitials,
    getVerticalCoverUrl,
    handlePortraitCoverError,
    sanitizeMediaUrl
  } from '../../../utils/mediaUtils';
  import { computeVirtualGridRange } from '../../../utils/virtualList';
  import BigPictureGameCard from '../shared/BigPictureGameCard.svelte';

  let {
    games = [] as any[],
    favorites = [] as any[],
    downloadHistory = [] as any[],
    activeDownloads = [] as any[],
    isLoading = false,
    onSelectGame = (() => {}) as (game: any) => void,
    onFocusGame = (() => {}) as (game: any) => void,
    onOpenAll = (() => {}) as () => void
  }: {
    games?: any[];
    favorites?: any[];
    downloadHistory?: any[];
    activeDownloads?: any[];
    isLoading?: boolean;
    onSelectGame?: (game: any) => void;
    onFocusGame?: (game: any) => void;
    onOpenAll?: () => void;
  } = $props();

  const STOPGAME_SORTS = ['week-top', 'month-top', 'stopgame', 'best', 'default'] as const;
  const STOPGAME_SORT_LABELS: Record<string, string> = {
    'week-top': 'Подборка недели',
    'month-top': 'Лучшее за месяц',
    stopgame: 'Выбор редакции',
    best: 'Лучшие подборки',
    default: 'Свежие подборки'
  };

  let activeCollection = $state<{ title: string; subtitle?: string; games: any[] } | null>(null);
  let brokenCovers = $state<Record<string, boolean>>({});
  let isStopGameLoading = $state<boolean>(false);
  let isLoadingMore = $state<boolean>(false);
  let hasMoreCompilations = $state<boolean>(true);
  let consecutiveEmptyLoads = 0;
  let lastAutoLoadTs = 0;
  let catalogScrollEl = $state<HTMLDivElement | null>(null);
  let loadMoreSentinelEl = $state<HTMLDivElement | null>(null);
  let drilldownGridHostEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state<number>(0);
  let containerWidth = $state<number>(1280);
  let containerHeight = $state<number>(720);
  let measuredCardHeight = $state<number>(0);

  const DRILL_GAP = 16;
  const DRILL_OVERSCAN = 3;

  let drillColumns = $derived.by(() => {
    if (containerWidth >= 1536) return 7;
    if (containerWidth >= 1280) return 6;
    if (containerWidth >= 1024) return 5;
    if (containerWidth >= 768) return 4;
    if (containerWidth >= 640) return 3;
    return 2;
  });

  let drillAvailWidth = $derived(Math.max(100, containerWidth - 64));
  let drillCardWidth = $derived(Math.max(80, (drillAvailWidth - (drillColumns - 1) * DRILL_GAP) / drillColumns));
  let drillCardHeight = $derived(measuredCardHeight > 0 ? measuredCardHeight : Math.round(drillCardWidth * 1.5));
  let drillGridOffsetTop = $derived.by(() => {
    if (!activeCollection || !catalogScrollEl || !drilldownGridHostEl) return 0;
    return Math.max(0, drilldownGridHostEl.getBoundingClientRect().top - catalogScrollEl.getBoundingClientRect().top + catalogScrollEl.scrollTop);
  });
  let drillVirtual = $derived.by(() =>
    computeVirtualGridRange(
      activeCollection ? activeCollection.games.length : 0,
      drillColumns,
      drillCardHeight,
      DRILL_GAP,
      Math.max(0, scrollTop - drillGridOffsetTop),
      containerHeight,
      DRILL_OVERSCAN
    )
  );
  let drillVisibleGames = $derived(
    activeCollection ? activeCollection.games.slice(drillVirtual.startIndex, drillVirtual.endIndex) : []
  );

  function measureDrillCard(node: HTMLElement) {
    const ro = new ResizeObserver(() => {
      if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    });
    ro.observe(node);
    if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    return { destroy: () => ro.disconnect() };
  }

  function moveDrillFocusToIndex(targetIdx: number) {
    if (!activeCollection || !catalogScrollEl || targetIdx < 0 || targetIdx >= activeCollection.games.length) return;
    const row = Math.floor(targetIdx / drillColumns);
    const rowTop = drillGridOffsetTop + row * drillVirtual.rowTotalHeight;
    const rowBottom = rowTop + drillCardHeight;
    const pad = 24;
    if (rowTop < catalogScrollEl.scrollTop) {
      catalogScrollEl.scrollTop = Math.max(0, rowTop - pad);
      scrollTop = catalogScrollEl.scrollTop;
    } else if (rowBottom > catalogScrollEl.scrollTop + containerHeight - pad * 2) {
      catalogScrollEl.scrollTop = Math.max(0, rowBottom - containerHeight + pad * 2);
      scrollTop = catalogScrollEl.scrollTop;
    }
    const focusCard = (attempt = 0) => {
      const el = catalogScrollEl?.querySelector<HTMLElement>(`[data-grid-index="${targetIdx}"]`);
      if (el) gamepad.setFocus(el);
      else if (attempt < 4) requestAnimationFrame(() => focusCard(attempt + 1));
    };
    requestAnimationFrame(() => focusCard(0));
  }

  const useServerPool = typeof GetStorefrontPool === 'function';
  let serverCandidates = $state.raw<GameEntity[]>([]);
  let serverGenreTiles = $state.raw<any[]>([]);
  let serverPoolSeq = 0;
  let lastPoolFp = '';
  let effectiveGames = $derived<GameEntity[]>(useServerPool ? serverCandidates : (games as GameEntity[]));

  $effect(() => {
    if (!useServerPool) return;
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
    if (fp === lastPoolFp && serverCandidates.length > 0) return;
    lastPoolFp = fp;
    const seq = ++serverPoolSeq;
    GetStorefrontPool({
      favoriteIds: favIds,
      historyGameIds: histIds,
      recentlyViewedIds: recentIds,
      preferredGenres: prefGenres,
      limit: 750
    })
      .then((res) => {
        if (seq !== serverPoolSeq) return;
        serverCandidates = Array.isArray(res?.candidates) ? (res.candidates as GameEntity[]) : [];
        serverGenreTiles = Array.isArray(res?.genreTiles) ? res.genreTiles : [];
      })
      .catch(() => {});
  });

  let preparedPool = $derived.by<PreparedStorefrontPool>(() => prepareStorefrontPool(effectiveGames));

  let tasteProfile = $derived.by(() =>
    buildTasteProfile(
      effectiveGames,
      favorites,
      downloadHistory,
      storefrontStore.recentlyViewed,
      storefrontStore.preferredGenres,
      preparedPool
    )
  );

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

    const recent = pickFromPrepared(preparedPool.byRecent, 18, seenIds, seenKeys, isExcluded);
    const hiddenGems = pickFromPrepared(preparedPool.byHiddenGems, 18, seenIds, seenKeys, isExcluded);
    const gamepadReady = pickFromPrepared(preparedPool.byGamepad, 18, seenIds, seenKeys, isExcluded);
    const compactHits = pickFromPrepared(preparedPool.byCompact, 18, seenIds, seenKeys, isExcluded);

    return {
      personalized,
      personalizedFull,
      recent,
      hiddenGems,
      gamepadReady,
      compactHits,
      coreSeenIds: seenIds,
      coreSeenKeys: seenKeys
    };
  });

  let anchorShelf = $derived.by<SimilarShelfResult | null>(() => {
    const anchors = tasteProfile.anchorGames;
    if (anchors.length === 0) return null;
    const seed = storefrontStore.shuffleSeed;
    const isExcluded = storefrontStore.isDismissed;
    const seenIds = new Set<number>(coreFeed.coreSeenIds);
    const seenKeys = new Set<string>(coreFeed.coreSeenKeys);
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
      if (res) return res;
    }
    return null;
  });

  let genreTiles = $derived.by(() => {
    if (storefrontStore.dismissedCount === 0) {
      if (useServerPool && serverGenreTiles.length > 0) return serverGenreTiles;
      return preparedPool.genreTiles;
    }
    return getGenreTileStats(effectiveGames, storefrontStore.isDismissed);
  });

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

  let stopGameShelves = $derived.by(() =>
    filterCompList([...storefrontStore.topCompilations, ...storefrontStore.bottomCompilations])
  );

  function shuffleArray<T>(arr: T[]): T[] {
    const copy = [...arr];
    for (let i = copy.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [copy[i], copy[j]] = [copy[j], copy[i]];
    }
    return copy;
  }

  async function loadInitialCompilations(force = false) {
    if (effectiveGames.length === 0 || isStopGameLoading) return;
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

      const picked = validDetails.slice(0, 3);
      picked.forEach((x) => storefrontStore.seenCompilationIds.add(x.id));
      storefrontStore.topCompilations = picked.slice(0, 1);
      storefrontStore.bottomCompilations = picked.slice(1, 3);
      storefrontStore.stopGamePages['week-top'] = 1;
      storefrontStore.stopGameSortIndex = 1;
      storefrontStore.hasLoadedInitialCompilations = true;
    } catch {
      // ignore network failure
    } finally {
      isStopGameLoading = false;
    }
  }

  async function loadMoreCompilations() {
    if (isLoadingMore || isStopGameLoading || !hasMoreCompilations || effectiveGames.length === 0) return;
    const now = Date.now();
    if (now - lastAutoLoadTs < 600) return;
    lastAutoLoadTs = now;
    try {
      isLoadingMore = true;
      const sortKey = STOPGAME_SORTS[storefrontStore.stopGameSortIndex % STOPGAME_SORTS.length];
      storefrontStore.stopGameSortIndex += 1;

      const nextPage = (storefrontStore.stopGamePages[sortKey] || 0) + 1;
      const res = await GetStopGameCompilations(sortKey, nextPage).catch(() => null);
      if (!res || !Array.isArray(res.items) || res.items.length === 0) {
        storefrontStore.stopGamePages[sortKey] = 0;
        consecutiveEmptyLoads += 1;
        if (consecutiveEmptyLoads >= 3) hasMoreCompilations = false;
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
        consecutiveEmptyLoads = 0;
        const tagged = valid.map((c) => ({
          ...c,
          authorName: STOPGAME_SORT_LABELS[sortKey] || c.authorName
        }));
        storefrontStore.bottomCompilations = [...storefrontStore.bottomCompilations, ...tagged];
      } else {
        consecutiveEmptyLoads += 1;
        if (consecutiveEmptyLoads >= 3) hasMoreCompilations = false;
      }
    } catch {
      consecutiveEmptyLoads += 1;
      if (consecutiveEmptyLoads >= 3) hasMoreCompilations = false;
    } finally {
      isLoadingMore = false;
    }
  }

  function handleCatalogScroll() {
    if (!catalogScrollEl) return;
    scrollTop = catalogScrollEl.scrollTop;
    if (activeCollection || !hasMoreCompilations) return;
    if (catalogScrollEl.scrollTop + catalogScrollEl.clientHeight >= catalogScrollEl.scrollHeight - 500) {
      void loadMoreCompilations();
    }
  }

  function refreshCatalog() {
    sound.playSelect();
    hasMoreCompilations = true;
    consecutiveEmptyLoads = 0;
    storefrontStore.refreshFeed();
    storefrontStore.seenCompilationIds.clear();
    void loadInitialCompilations(true);
  }

  function openCollection(title: string, list: any[], subtitle?: string) {
    sound.playSelect();
    activeCollection = { title, subtitle, games: list };
    requestAnimationFrame(() => {
      catalogScrollEl?.scrollTo({ top: 0 });
      gamepad.retryFocusZone('grid');
    });
  }

  function openCategory(categoryIdOrLabel: string) {
    if (typeof QueryStorefrontCategory === 'function') {
      const localRes = filterGamesByCategory(effectiveGames, categoryIdOrLabel, storefrontStore.isDismissed);
      openCollection(localRes.title, localRes.games, `${localRes.games.length} игр`);
      QueryStorefrontCategory(categoryIdOrLabel, 240)
        .then((res) => {
          if (!res || !Array.isArray(res.games) || !activeCollection) return;
          const isExcl = storefrontStore.isDismissed;
          const filtered = res.games.filter((g) => g && !isExcl(g as GameEntity));
          activeCollection = {
            title: res.title || localRes.title,
            subtitle: `${res.total || filtered.length} игр`,
            games: filtered
          };
        })
        .catch(() => {});
      return;
    }
    const res = filterGamesByCategory(effectiveGames, categoryIdOrLabel, storefrontStore.isDismissed);
    openCollection(res.title, res.games, `${res.games.length} игр`);
  }

  function closeCollection() {
    sound.playBack();
    activeCollection = null;
    requestAnimationFrame(() => {
      catalogScrollEl?.scrollTo({ top: 0 });
      gamepad.retryFocusZone('grid');
    });
  }

  function coverForWide(g: any): string {
    return sanitizeMediaUrl(g?.headerImage || g?.backgroundImage || getVerticalCoverUrl(g));
  }

  function coverForPortrait(g: any): string {
    return sanitizeMediaUrl(getVerticalCoverUrl(g) || g?.headerImage);
  }

  $effect(() => {
    if (games.length > 0 && !storefrontStore.hasLoadedInitialCompilations && !isStopGameLoading) {
      void loadInitialCompilations(false);
    }
  });

  $effect(() => {
    if (activeCollection || !catalogScrollEl || !loadMoreSentinelEl || !hasMoreCompilations) return;
    if (typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          void loadMoreCompilations();
        }
      },
      { root: catalogScrollEl, rootMargin: '450px' }
    );
    observer.observe(loadMoreSentinelEl);
    return () => observer.disconnect();
  });

  onMount(() => {
    let ro: ResizeObserver | null = null;
    if (catalogScrollEl) {
      containerWidth = catalogScrollEl.clientWidth || 1280;
      containerHeight = catalogScrollEl.clientHeight || 720;
      ro = new ResizeObserver(() => {
        if (catalogScrollEl) {
          containerWidth = catalogScrollEl.clientWidth;
          containerHeight = catalogScrollEl.clientHeight;
        }
      });
      ro.observe(catalogScrollEl);
    }

    const handleGoBack = (e: CustomEvent) => {
      if (gamepad.isModalActive() || !activeCollection) return;
      closeCollection();
      e.preventDefault();
      e.stopImmediatePropagation();
    };

    const handleGamepadDir = (e: CustomEvent) => {
      if (gamepad.isModalActive() || !activeCollection) return;
      const dir = e.detail?.dir as 'UP' | 'DOWN' | 'LEFT' | 'RIGHT' | undefined;
      if (!dir) return;
      const active = (gamepad.getFocusedElement() || document.activeElement) as HTMLElement | null;
      const attr = active?.getAttribute('data-grid-index');
      if (attr === null || attr === undefined) return;
      const idx = Number(attr);
      if (Number.isNaN(idx)) return;
      const total = activeCollection.games.length;
      if (dir === 'RIGHT') {
        if (idx + 1 < total) moveDrillFocusToIndex(idx + 1);
        e.preventDefault();
      } else if (dir === 'LEFT') {
        if (idx - 1 >= 0) moveDrillFocusToIndex(idx - 1);
        e.preventDefault();
      } else if (dir === 'DOWN') {
        if (idx + drillColumns < total) moveDrillFocusToIndex(idx + drillColumns);
        else if (Math.floor(idx / drillColumns) < Math.ceil(total / drillColumns) - 1) moveDrillFocusToIndex(total - 1);
        e.preventDefault();
      } else if (dir === 'UP' && idx - drillColumns >= 0) {
        moveDrillFocusToIndex(idx - drillColumns);
        e.preventDefault();
      }
    };

    const handleLt = (e: Event) => {
      if (gamepad.isModalActive() || !activeCollection) return;
      moveDrillFocusToIndex(Math.max(0, drillVirtual.startIndex - drillColumns * 2));
      e.preventDefault();
    };
    const handleRt = (e: Event) => {
      if (gamepad.isModalActive() || !activeCollection) return;
      moveDrillFocusToIndex(Math.min(activeCollection.games.length - 1, drillVirtual.startIndex + drillColumns * 3));
      e.preventDefault();
    };

    window.addEventListener('app:go-back', handleGoBack as EventListener, true);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:trigger-lt', handleLt);
    window.addEventListener('app:trigger-rt', handleRt);
    return () => {
      ro?.disconnect();
      window.removeEventListener('app:go-back', handleGoBack as EventListener, true);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:trigger-lt', handleLt);
      window.removeEventListener('app:trigger-rt', handleRt);
    };
  });
</script>

{#snippet posterShelf(title: string, subtitle: string | undefined, list: any[], onViewAll?: () => void)}
  {#if list.length > 0}
    <section class="space-y-1.5" style="content-visibility: auto; contain-intrinsic-size: auto 290px;">
      <div class="flex items-baseline justify-between gap-4">
        <div class="flex items-baseline gap-2.5 min-w-0">
          <h2 class="text-[11px] font-semibold uppercase tracking-[0.14em] text-[#cbd5e1] truncate">
            {title}
          </h2>
          {#if subtitle}
            <span class="text-xs text-[#8e95a2] truncate hidden sm:inline">{subtitle}</span>
          {/if}
        </div>
        {#if onViewAll}
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={onViewAll}
            class="h-7 px-2.5 rounded-none text-[11px] font-semibold uppercase tracking-[0.08em] text-[#94a3b8] hover:text-white flex items-center gap-1 cursor-pointer transition-colors shrink-0"
          >
            <span>Все</span>
            <CaretRight size={13} />
          </button>
        {/if}
      </div>

      <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
        {#each list as g, idx (g?.id || idx)}
          {@const img = coverForPortrait(g)}
          {@const key = String(g?.id || g?.rawName || idx)}
          {@const label = getDisplayTitle(g) || g?.rawName || 'Игра'}
          <button
            data-nav-item
            data-nav-card
            type="button"
            onfocus={() => onFocusGame(g)}
            onmouseenter={() => onFocusGame(g)}
            onclick={() => {
              sound.playSelect();
              onSelectGame(g);
            }}
            class="group shrink-0 w-[144px] sm:w-[152px] h-[216px] sm:h-[228px] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] relative cursor-pointer transition-transform duration-150 focus:outline-none text-left"
          >
            {#if img && !brokenCovers[key] && !brokenCovers[img]}
              <img
                src={img}
                alt={label}
                loading="lazy"
                decoding="async"
                referrerpolicy="no-referrer"
                class="w-full h-full object-cover"
                onerror={(e) =>
                  handlePortraitCoverError(e, g, (k) => {
                    brokenCovers[k] = true;
                    brokenCovers[key] = true;
                    brokenCovers[img] = true;
                  })}
              />
              <div class="absolute inset-x-0 bottom-0 px-2.5 py-2 bg-gradient-to-t from-[#07080a]/95 via-[#07080a]/75 to-transparent opacity-0 group-hover:opacity-100 group-focus:opacity-100 group-[.gamepad-focused]:opacity-100 transition-opacity duration-150">
                <span class="block text-xs font-semibold text-white truncate">{label}</span>
              </div>
            {:else}
              <div class="w-full h-full flex flex-col items-center justify-between p-3.5 text-center bg-[#11141c]">
                <div class="w-full flex justify-end">
                  <GameController size={15} class="text-white/20" />
                </div>
                <div class="my-auto flex flex-col items-center space-y-1.5">
                  <div class="text-xl font-bold text-white/75 tracking-tight select-none">
                    {getInitials(label)}
                  </div>
                  <span class="text-xs font-semibold text-white line-clamp-3 leading-snug">
                    {label}
                  </span>
                </div>
                <span class="text-[10px] text-[#8e95a2]">Нет обложки</span>
              </div>
            {/if}
          </button>
        {/each}
      </div>
    </section>
  {/if}
{/snippet}

<div bind:this={catalogScrollEl} onscroll={handleCatalogScroll} class="flex-1 overflow-y-auto px-6 sm:px-8 py-6 pb-16 space-y-7 relative focus:outline-none">
  {#if isLoading && games.length === 0}
    <div class="h-64 flex flex-col items-center justify-center text-center space-y-3 text-[#94a3b8]">
      <div class="w-8 h-8 rounded-full border-2 border-accent border-t-transparent animate-spin"></div>
      <p class="text-sm font-medium text-white">Загрузка каталога...</p>
    </div>
  {:else if games.length === 0}
    <div class="h-80 flex flex-col items-center justify-center text-center space-y-3 text-[#94a3b8]">
      <GameController size={42} weight="duotone" class="text-white/25" />
      <p class="text-base font-bold text-white">Каталог пуст</p>
      <p class="text-xs text-[#8e95a2] max-w-sm">
        Подключите FTP-сервер или торрент-источники в настройках, чтобы появились подборки игр.
      </p>
    </div>
  {:else if activeCollection}
    <!-- Inline Collection / Genre Drilldown -->
    <div class="space-y-5">
      <div class="h-12 -mx-6 sm:-mx-8 -mt-6 px-6 sm:px-8 flex items-center justify-between gap-4 border-b border-white/[0.06] bg-[#0d1117]/60">
        <div class="flex items-center gap-4 min-w-0 h-full">
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={closeCollection}
            class="h-full -ml-6 sm:-ml-8 px-5 rounded-none border-r border-white/[0.06] bg-transparent hover:bg-white/[0.08] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors shrink-0"
          >
            <ArrowLeft size={15} />
            <span>Назад</span>
          </button>
          <div class="min-w-0">
            <h1 class="text-lg sm:text-xl font-bold text-white truncate">{activeCollection.title}</h1>
            {#if activeCollection.subtitle}
              <p class="text-xs text-[#8e95a2] truncate">{activeCollection.subtitle}</p>
            {/if}
          </div>
        </div>
        <span class="text-xs font-mono text-[#94a3b8] tabular-nums shrink-0">
          {activeCollection.games.length} игр
        </span>
      </div>

      {#if activeCollection.games.length === 0}
        <p class="text-sm text-[#8e95a2] py-8">В этой подборке пока нет игр.</p>
      {:else}
        <div bind:this={drilldownGridHostEl} class="relative w-full py-3 px-2 -mx-2" style="height: {drillVirtual.totalHeight + 24}px;">
          <div
            class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-4 w-full"
            style="transform: translateY({drillVirtual.offsetY}px); will-change: transform;"
          >
            {#each drillVisibleGames as g, idx (g?.id || drillVirtual.startIndex + idx)}
              {@const absIdx = drillVirtual.startIndex + idx}
              {@const key = String(g?.id || g?.rawName || absIdx)}
              {@const isDl = (activeDownloads || []).some((d) => d && d.gameId === g?.id && d.status === 'downloading')}
              <BigPictureGameCard
                game={g}
                gridIndex={absIdx}
                isDownloading={isDl}
                isFailed={!!brokenCovers[key]}
                onMeasure={idx === 0 ? measureDrillCard : undefined}
                onFocus={onFocusGame}
                onImageFailed={(k) => (brokenCovers[k] = true)}
                onSelect={onSelectGame}
              />
            {/each}
          </div>
        </div>
      {/if}
    </div>
  {:else}
    <!-- Top Catalog Utility Row -->
    <div data-nav-orientation="horizontal" class="-mx-6 sm:-mx-8 -mt-6 px-6 sm:px-8 h-11 bg-[#0d1117]/40 border-b border-white/[0.06] flex items-center justify-between gap-4">
      <span class="text-xs text-[#8e95a2] truncate">Подборки на основе вашей библиотеки и редакции</span>
      <div class="flex items-stretch h-full shrink-0 -mr-6 sm:-mr-8 border-l border-white/[0.06] divide-x divide-white/[0.06]">
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={refreshCatalog}
          class="h-full px-4 rounded-none bg-transparent hover:bg-white/[0.08] text-[#cbd5e1] hover:text-white text-xs font-medium flex items-center gap-1.5 cursor-pointer transition-colors"
        >
          <ArrowsClockwise size={13} class={isStopGameLoading ? 'animate-spin' : ''} />
          <span>Обновить</span>
        </button>
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={() => {
            sound.playTab();
            onOpenAll();
          }}
          class="h-full px-4 rounded-none bg-transparent hover:bg-white/[0.08] text-[#cbd5e1] hover:text-white text-xs font-medium flex items-center gap-1 cursor-pointer transition-colors"
        >
          <span>Все игры</span>
          <CaretRight size={13} />
        </button>
      </div>
    </div>

    <!-- 1. Personalized Wide Shelf -->
    {#if coreFeed.personalized.length > 0}
      <section class="space-y-1.5">
        <div class="flex items-baseline justify-between gap-4">
          <h2 class="text-[11px] font-semibold uppercase tracking-[0.14em] text-[#cbd5e1]">
            {tasteProfile.hasPersonalSignals ? 'Подобрано для вас' : 'Стоит обратить внимание'}
          </h2>
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={() =>
              openCollection(
                tasteProfile.hasPersonalSignals ? 'Подобрано для вас' : 'Стоит обратить внимание',
                coreFeed.personalizedFull.map((x) => x.game),
                'На основе ваших жанров и библиотеки'
              )}
            class="h-7 px-2.5 rounded-none text-[11px] font-semibold uppercase tracking-[0.08em] text-[#94a3b8] hover:text-white flex items-center gap-1 cursor-pointer transition-colors shrink-0"
          >
            <span>Все</span>
            <CaretRight size={13} />
          </button>
        </div>

        <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
          {#each coreFeed.personalized as rec (rec.game.id)}
            {@const img = coverForWide(rec.game)}
            {@const key = String(rec.game?.id || rec.game?.rawName || '')}
            {@const title = getDisplayTitle(rec.game) || rec.game.rawName || 'Игра'}
            <button
              data-nav-item
              data-nav-card
              type="button"
              onfocus={() => onFocusGame(rec.game)}
              onmouseenter={() => onFocusGame(rec.game)}
              onclick={() => {
                sound.playSelect();
                onSelectGame(rec.game);
              }}
              class="shrink-0 w-[300px] sm:w-[340px] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] text-left cursor-pointer transition-transform duration-150 focus:outline-none"
            >
              <div class="aspect-[460/215] w-full bg-[#0d1117] overflow-hidden">
                {#if img && !brokenCovers[key] && !brokenCovers[img]}
                  <img
                    src={img}
                    alt={title}
                    loading="lazy"
                    decoding="async"
                    referrerpolicy="no-referrer"
                    class="w-full h-full object-cover"
                    onerror={() => {
                      brokenCovers[key] = true;
                      brokenCovers[img] = true;
                    }}
                  />
                {:else}
                  <div class="w-full h-full flex flex-col items-center justify-center p-4 text-center gap-1.5 bg-[#11141c]">
                    <GameController size={20} class="text-white/25" />
                    <span class="text-base font-bold text-white/75 tracking-tight">{getInitials(title)}</span>
                    <span class="text-[11px] text-[#8e95a2] truncate max-w-full">{title}</span>
                  </div>
                {/if}
              </div>
              <div class="px-3 py-2 space-y-0.5">
                <div class="text-xs font-semibold text-white truncate">{title}</div>
                {#if rec.reason}
                  <div class="text-[11px] text-[#8e95a2] truncate">{rec.reason}</div>
                {/if}
              </div>
            </button>
          {/each}
        </div>
      </section>
    {/if}

    <!-- 2. Similar to anchor game -->
    {#if anchorShelf}
      {@render posterShelf(
        `Похоже на «${getDisplayTitle(anchorShelf.anchor)}»`,
        anchorShelf.subtitle,
        anchorShelf.games,
        () =>
          openCollection(
            `Похоже на «${getDisplayTitle(anchorShelf!.anchor)}»`,
            anchorShelf!.games,
            anchorShelf!.subtitle
          )
      )}
    {/if}

    <!-- 3. SteamOS 3 Hairline Genre Matrix -->
    {#if genreTiles.filter((t) => t.count > 0).length > 0}
      <section class="-mx-6 sm:-mx-8 border-y border-white/[0.06]">
        <div class="px-6 sm:px-8 h-9 border-b border-white/[0.06] bg-[#0d1117]/40 flex items-center">
          <h2 class="text-[11px] font-semibold uppercase tracking-[0.14em] text-[#cbd5e1]">
            Категории и жанры
          </h2>
        </div>
        <div data-nav-orientation="horizontal" class="grid grid-cols-2 sm:grid-cols-4 gap-[1px] bg-white/[0.06]">
          {#each genreTiles.filter((t) => t.count > 0) as tile (tile.id)}
            {@const abs = Math.abs(tile.count) % 100}
            {@const last = abs % 10}
            {@const word = (abs >= 11 && abs <= 19) ? 'игр' : (last === 1 ? 'игра' : (last >= 2 && last <= 4 ? 'игры' : 'игр'))}
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => openCategory(tile.id)}
              class="h-[72px] px-5 rounded-none bg-[#07080a] hover:bg-[#0d1117] flex flex-col items-start justify-center text-left cursor-pointer transition-colors"
            >
              <span class="text-sm font-semibold text-white whitespace-nowrap truncate max-w-full">{tile.label}</span>
              <span data-row-muted class="text-[11px] font-mono text-[#8e95a2] tabular-nums mt-0.5">{tile.count.toLocaleString('ru-RU')} {word}</span>
            </button>
          {/each}
        </div>
      </section>
    {/if}

    <!-- 4. Curated Core Shelves -->
    {@render posterShelf(
      'Свежие релизы и обновления',
      undefined,
      coreFeed.recent,
      () =>
        openCollection(
          'Свежие релизы и обновления',
          pickFromPrepared(preparedPool.byRecent, 120, new Set(), new Set(), storefrontStore.isDismissed)
        )
    )}

    {@render posterShelf(
      'Скрытые жемчужины',
      'Высокие оценки при небольшом числе отзывов',
      coreFeed.hiddenGems,
      () =>
        openCollection(
          'Скрытые жемчужины',
          pickFromPrepared(preparedPool.byHiddenGems, 120, new Set(), new Set(), storefrontStore.isDismissed),
          'Высокие оценки при небольшом числе отзывов'
        )
    )}

    {@render posterShelf(
      'Для геймпада и Steam Deck',
      'Полная поддержка контроллера',
      coreFeed.gamepadReady,
      () =>
        openCollection(
          'Для геймпада и Steam Deck',
          pickFromPrepared(preparedPool.byGamepad, 120, new Set(), new Set(), storefrontStore.isDismissed),
          'Полная поддержка контроллера'
        )
    )}

    {@render posterShelf(
      'Компактные до 10 ГБ',
      undefined,
      coreFeed.compactHits,
      () =>
        openCollection(
          'Компактные до 10 ГБ',
          pickFromPrepared(preparedPool.byCompact, 120, new Set(), new Set(), storefrontStore.isDismissed)
        )
    )}

    <!-- 5. StopGame Editorial Compilations -->
    {#each stopGameShelves as shelf (shelf.id)}
      {@const shelfGames = shelf.games.map((cg) => cg.duckeGame).filter(Boolean)}
      {@render posterShelf(
        shelf.title,
        shelf.subtitle,
        shelfGames,
        () => openCollection(shelf.title, shelfGames, shelf.subtitle)
      )}
    {/each}

    {#if hasMoreCompilations}
      <div bind:this={loadMoreSentinelEl} class="h-10 flex items-center justify-center text-xs text-[#8e95a2] gap-2">
        {#if isLoadingMore || isStopGameLoading}
          <ArrowsClockwise size={14} class="animate-spin text-accent" />
          <span>Загрузка подборок...</span>
        {/if}
      </div>
    {/if}
  {/if}
</div>
