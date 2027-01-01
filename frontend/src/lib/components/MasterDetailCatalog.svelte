<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { fly } from 'svelte/transition';
  import {
    GameController,
    GameController as Gamepad2,
    HardDrive,
    MagnifyingGlass,
    MagnifyingGlass as Search,
    X,
    SquaresFour,
    SquaresFour as Layers,
    Tag,
    CaretDown,
    FolderOpen,
    Check,
    Sliders,
    Star,
    Calendar,
    ArrowLeft,
    ArrowsDownUp,
    ArrowDown
  } from 'phosphor-svelte';
  import type { GameEntity } from '../types/game';
  import { deduplicateGames } from '../utils/gameDeduplication';
  import { getDisplayTitle } from '../utils/titleUtils';
  import { getGameAddedTime, getGameUpdatedTime, parseDateToMs } from '../utils/dateUtils';
  import {
    buildGameSearchIndex,
    prepareSearchQuery,
    scoreGameSearch,
    type GameSearchIndex
  } from '../utils/searchEngine';
  import { QueryCatalogPage, GetCatalogFacets } from '../../../bindings/gamevault/app';
  import { catalogStore } from '../stores/catalog.svelte';
  import { readStorageString, writeStorageString, readStorageJSON, writeStorageJSON, removeStorageKey } from '../utils/storage';
  import { downloadsStore } from '../stores/downloads.svelte';
  import GameDetailView from './GameDetailView.svelte';
  import GameListSidebar from './GameListSidebar.svelte';
  import {
    matchesSourceFilter,
    SOURCE_FILTER_OPTIONS,
    type SourceFilterType
  } from '../utils/sourceUtils';

  let {
    games = [] as GameEntity[],
    catalogScope = null as 'torrent' | 'ftp' | 'all' | null,
    searchQuery = $bindable<string>(''),
    downloadPath = '',
    isLoading = false,
    loadingStatusText = '',
    onStartDownload = (gameId: number, targetPath: string) => {},
    onSelectFolder = async (): Promise<string> => '',
    onUpdateDownloadPath = (path: string) => {}
  } = $props();

  const SAVED_SORT_KEY = 'ducke_catalog_selected_sort';
  const SAVED_GENRE_KEY = 'ducke_catalog_selected_genre';
  const SAVED_TAGS_KEY = 'ducke_catalog_selected_tags';
  const SAVED_RATING_KEY = 'ducke_catalog_selected_rating';
  const SAVED_SIZE_KEY = 'ducke_catalog_selected_size';
  const SAVED_YEAR_KEY = 'ducke_catalog_selected_year';
  const SAVED_SOURCE_KEY = 'ducke_catalog_selected_source';

  function getStoredFilter(key: string, fallback: string): string {
    return readStorageString(key, fallback);
  }

  type CatalogSortType = 'added_desc' | 'updated_desc' | 'date_desc' | 'name' | 'size_desc' | 'size_asc' | 'rating_desc' | 'popular_desc';
  let selectedSort = $state<CatalogSortType>(
    getStoredFilter(SAVED_SORT_KEY, 'added_desc') as CatalogSortType
  );
  let selectedSource = $state<SourceFilterType>(
    getStoredFilter(SAVED_SOURCE_KEY, 'all') as SourceFilterType
  );
  let selectedGenre = $state<string>(getStoredFilter(SAVED_GENRE_KEY, 'all'));
  let selectedTags = $state<string[]>(
    readStorageJSON<unknown[]>(SAVED_TAGS_KEY, []).filter((x): x is string => typeof x === 'string')
  );
  let selectedRating = $state<string>(getStoredFilter(SAVED_RATING_KEY, 'all'));
  let selectedSize = $state<string>(getStoredFilter(SAVED_SIZE_KEY, 'all'));
  let selectedYear = $state<string>(getStoredFilter(SAVED_YEAR_KEY, 'all'));
  let filterController = $state<boolean>(false);
  let filterCollections = $state<boolean>(false);

  // Очищаем сохраненные ключи, чтобы фильтры гарантированно не включались по умолчанию
  removeStorageKey('ducke_catalog_filter_controller');
  removeStorageKey('ducke_catalog_filter_collections');

  let isFilterHubOpen = $state<boolean>(false);
  let isSearchOpen = $state<boolean>(false);
  let genreSearchQuery = $state<string>('');
  let tagSearchQuery = $state<string>('');

  const ratingOptions = [
    { id: 'all', label: 'Любая' },
    { id: '95', label: 'От 95%' },
    { id: '80', label: 'От 80%' },
    { id: '70', label: 'От 70%' },
    { id: 'mixed', label: '40–69%' },
    { id: 'negative', label: '< 40%' }
  ];

  const sizeOptions = [
    { id: 'all', label: 'Любой' },
    { id: 'under5gb', label: 'До 5 ГБ' },
    { id: '5to20gb', label: '5–20 ГБ' },
    { id: '20to50gb', label: '20–50 ГБ' },
    { id: 'over50gb', label: 'Более 50 ГБ' }
  ];

  const yearOptions = [
    { id: 'all', label: 'Любой' },
    { id: '2024_plus', label: '2024 и новее' },
    { id: '2020_2023', label: '2020–2023' },
    { id: '2015_2019', label: '2015–2019' },
    { id: 'before_2015', label: 'До 2015' }
  ];

  $effect(() => {
    writeStorageString(SAVED_SORT_KEY, selectedSort);
    writeStorageString(SAVED_SOURCE_KEY, selectedSource);
    writeStorageString(SAVED_GENRE_KEY, selectedGenre);
    writeStorageJSON(SAVED_TAGS_KEY, selectedTags);
    writeStorageString(SAVED_RATING_KEY, selectedRating);
    writeStorageString(SAVED_SIZE_KEY, selectedSize);
    writeStorageString(SAVED_YEAR_KEY, selectedYear);
  });

  let activeFilterCount = $derived.by(() => {
    let count = 0;
    if (selectedSource !== 'all') count++;
    if (selectedGenre !== 'all') count++;
    if (Array.isArray(selectedTags) && selectedTags.length > 0) count += selectedTags.length;
    if (selectedRating !== 'all') count++;
    if (selectedSize !== 'all') count++;
    if (selectedYear !== 'all') count++;
    if (filterController) count++;
    if (filterCollections) count++;
    return count;
  });

  function resetAllFilters() {
    selectedSource = 'all';
    selectedGenre = 'all';
    selectedTags = [];
    selectedRating = 'all';
    selectedSize = 'all';
    selectedYear = 'all';
    filterController = false;
    filterCollections = false;
    genreSearchQuery = '';
    tagSearchQuery = '';
  }

  function toggleTag(tag: string) {
    const list = Array.isArray(selectedTags) ? selectedTags : [];
    if (list.includes(tag)) {
      selectedTags = list.filter((t) => t !== tag);
    } else {
      selectedTags = [...list, tag];
    }
  }

  function getSourceLabel(val: string): string {
    const opt = SOURCE_FILTER_OPTIONS.find((o) => o.id === val);
    return opt ? opt.label : val;
  }

  function getRatingLabel(val: string): string {
    const opt = ratingOptions.find((o) => o.id === val);
    return opt ? opt.label : val;
  }

  function getSizeLabel(val: string): string {
    const opt = sizeOptions.find((o) => o.id === val);
    return opt ? opt.label : val;
  }

  function getYearLabel(val: string): string {
    const opt = yearOptions.find((o) => o.id === val);
    return opt ? opt.label : val;
  }

  let selectedGameId = $state<number | null>(null);
  let lastSelectedGame = $state<GameEntity | null>(null);
  let imageLoadFailed = $state<Record<string, boolean>>({});

  // Server-side query state (used when catalogScope is set)
  const SERVER_PAGE_SIZE = 200;
  let useServerQuery = $derived(
    catalogScope !== null && typeof QueryCatalogPage === 'function' && typeof GetCatalogFacets === 'function'
  );
  let serverItems = $state.raw<GameEntity[]>([]);
  let serverTotal = $state<number>(0);
  let serverHasMore = $state<boolean>(false);
  let isServerLoading = $state<boolean>(false);
  let isServerLoadingMore = $state<boolean>(false);
  let serverGenres = $state.raw<{ name: string; count: number }[]>([]);
  let serverTags = $state.raw<{ name: string; count: number }[]>([]);
  let serverQuerySeq = 0;
  let serverFacetsSeq = 0;

  // Debounced search query (150ms) to keep input instantaneous on 10k+ libraries
  let debouncedSearchQuery = $state<string>('');
  let debounceTimer: any = null;

  $effect(() => {
    const raw = searchQuery;
    if (debounceTimer) clearTimeout(debounceTimer);
    if (!raw) {
      debouncedSearchQuery = '';
    } else {
      debounceTimer = setTimeout(() => {
        debouncedSearchQuery = raw;
      }, 150);
    }
  });

  onDestroy(() => {
    if (debounceTimer) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
  });

  // Cached Intl.Collator for fast localized sorting across 35k titles without creating regex/locale overhead
  const nameCollator = new Intl.Collator(['ru', 'en'], { sensitivity: 'base', numeric: true });

  function compareGamesBySort(a: any, b: any, sortKey: CatalogSortType): number {
    if (sortKey === 'added_desc') {
      const da = getGameAddedTime(a);
      const db = getGameAddedTime(b);
      if (da !== db) return db - da;
      return (b.id || 0) - (a.id || 0);
    }
    if (sortKey === 'updated_desc') {
      const da = getGameUpdatedTime(a);
      const db = getGameUpdatedTime(b);
      if (da !== db) return db - da;
      return (b.id || 0) - (a.id || 0);
    }
    if (sortKey === 'size_desc') {
      return (b.sizeBytes || 0) - (a.sizeBytes || 0);
    }
    if (sortKey === 'size_asc') {
      const sa = a.sizeBytes || 0;
      const sb = b.sizeBytes || 0;
      if (sa <= 0 && sb <= 0) return (b.id || 0) - (a.id || 0);
      if (sa <= 0) return 1;
      if (sb <= 0) return -1;
      return sa - sb;
    }
    if (sortKey === 'name') {
      return nameCollator.compare(getDisplayTitle(a), getDisplayTitle(b));
    }
    if (sortKey === 'rating_desc') {
      const diff = (b.reviewPercent || 0) - (a.reviewPercent || 0);
      if (diff !== 0) return diff;
      return (b.totalReviews || 0) - (a.totalReviews || 0);
    }
    if (sortKey === 'popular_desc') {
      const scoreA = Math.log10((a.totalReviews || 0) + 1) * ((a.reviewPercent || 0) / 100);
      const scoreB = Math.log10((b.totalReviews || 0) + 1) * ((b.reviewPercent || 0) / 100);
      if (scoreB !== scoreA) return scoreB - scoreA;
      return (b.id || 0) - (a.id || 0);
    }
    const at = a._releaseTimeMs || 0;
    const bt = b._releaseTimeMs || 0;
    if (at > 0 && bt > 0 && at !== bt) return bt - at;
    if (at > 0 && bt === 0) return -1;
    if (bt > 0 && at === 0) return 1;
    return (b.id || 0) - (a.id || 0);
  }

  // Fetch server-side facets when catalogScope or catalogVersion changes
  $effect(() => {
    if (!useServerQuery || !catalogScope) return;
    const scope = catalogScope;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const seq = ++serverFacetsSeq;
    GetCatalogFacets(scope)
      .then((res) => {
        if (seq !== serverFacetsSeq) return;
        serverGenres = Array.isArray(res?.genres) ? res.genres : [];
        serverTags = Array.isArray(res?.tags) ? res.tags : [];
      })
      .catch(() => {});
  });

  // Fetch first page whenever query/filter/sort/scope/catalogVersion changes
  $effect(() => {
    if (!useServerQuery || !catalogScope) return;
    const scope = catalogScope;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const req = {
      scope,
      query: debouncedSearchQuery,
      source: selectedSource,
      genre: selectedGenre,
      tags: Array.isArray(selectedTags) ? selectedTags : [],
      rating: selectedRating,
      size: selectedSize,
      year: selectedYear,
      controllerOnly: filterController,
      collectionsOnly: filterCollections,
      sort: selectedSort,
      offset: 0,
      limit: SERVER_PAGE_SIZE
    };
    const seq = ++serverQuerySeq;
    isServerLoading = true;
    isServerLoadingMore = false;
    QueryCatalogPage(req)
      .then((res) => {
        if (seq !== serverQuerySeq) return;
        serverItems = Array.isArray(res?.items) ? (res.items as GameEntity[]) : [];
        serverTotal = Number(res?.total || 0);
        serverHasMore = !!res?.hasMore;
      })
      .catch(() => {
        if (seq !== serverQuerySeq) return;
        serverItems = [];
        serverTotal = 0;
        serverHasMore = false;
      })
      .finally(() => {
        if (seq === serverQuerySeq) isServerLoading = false;
      });
  });

  function loadMoreServerGames() {
    if (!useServerQuery || !catalogScope || !serverHasMore || isServerLoading || isServerLoadingMore) return;
    const seq = serverQuerySeq;
    isServerLoadingMore = true;
    QueryCatalogPage({
      scope: catalogScope,
      query: debouncedSearchQuery,
      source: selectedSource,
      genre: selectedGenre,
      tags: Array.isArray(selectedTags) ? selectedTags : [],
      rating: selectedRating,
      size: selectedSize,
      year: selectedYear,
      controllerOnly: filterController,
      collectionsOnly: filterCollections,
      sort: selectedSort,
      offset: serverItems.length,
      limit: SERVER_PAGE_SIZE
    })
      .then((res) => {
        if (seq !== serverQuerySeq) return;
        const next = Array.isArray(res?.items) ? (res.items as GameEntity[]) : [];
        if (next.length > 0) {
          serverItems = serverItems.concat(next);
        }
        serverTotal = Number(res?.total || serverItems.length);
        serverHasMore = !!res?.hasMore;
      })
      .catch(() => {})
      .finally(() => {
        if (seq === serverQuerySeq) isServerLoadingMore = false;
      });
  }

  // Deduplicate only when raw 'games' array reference changes and precompute search index & flags with lazy memoization
  let deduplicatedList = $derived.by(() => {
    if (useServerQuery) return [];
    const rawGames = Array.isArray(games) ? games : [];
    // If games are already deduplicated from backend (variants field is populated), skip redundant 20k DSU pass
    const isAlreadyDeduplicated = rawGames.length > 0 && Array.isArray(rawGames[0]?.variants);
    const list = isAlreadyDeduplicated ? rawGames : deduplicateGames(rawGames);
    return list.map((g: any) => {
      if (g._searchIndex !== undefined && g._releaseTimeMs !== undefined) {
        return g;
      }
      const gList = (Array.isArray(g.genres) ? g.genres : []).map((x: any) => typeof x === 'string' ? x.toLowerCase().trim() : '').filter(Boolean);
      const tList = (Array.isArray(g.tags) ? g.tags : []).map((x: any) => typeof x === 'string' ? x.toLowerCase().trim() : '').filter(Boolean);

      const hasController = g.controllerSupport === 'full' || g.controllerSupport === 'partial';
      const isCollection = !!(
        g.isCollection ||
        (g.sourceType === 'ftp' && /series|collection|anthology|trilogy|антология|трилогия|сборник/i.test(g.parentPath || ''))
      );

      let releaseYear: number | null = null;
      if (g.releaseDate) {
        const m = g.releaseDate.match(/\b(19\d\d|20\d\d)\b/);
        if (m) releaseYear = parseInt(m[1], 10);
      }

      g._searchIndex = buildGameSearchIndex(g);
      g._genreLowerSet = new Set(gList);
      g._tagLowerSet = new Set(tList);
      g._hasController = hasController;
      g._isCollection = isCollection;
      g._releaseYear = releaseYear;
      g._releaseTimeMs = parseDateToMs(g.releaseDate);
      g._reviewPercent = g.reviewPercent || 0;
      g._sizeBytes = g.sizeBytes || 0;

      return g;
    });
  });

  let availableGenres = $derived.by(() => {
    if (useServerQuery) return serverGenres;
    const counts = new Map<string, number>();
    for (const g of deduplicatedList) {
      if (g.genres && Array.isArray(g.genres)) {
        for (const raw of g.genres) {
          const genre = raw.trim();
          if (genre) {
            counts.set(genre, (counts.get(genre) || 0) + 1);
          }
        }
      }
    }
    return Array.from(counts.entries())
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count);
  });

  let filteredGenreList = $derived.by(() => {
    if (!genreSearchQuery.trim()) return availableGenres;
    const q = genreSearchQuery.toLowerCase().trim();
    return availableGenres.filter((item) => item.name.toLowerCase().includes(q));
  });

  let availableTags = $derived.by(() => {
    if (useServerQuery) return serverTags;
    const counts = new Map<string, number>();
    for (const g of deduplicatedList) {
      if (g.tags && Array.isArray(g.tags)) {
        for (const raw of g.tags) {
          const tag = raw.trim();
          if (tag) {
            counts.set(tag, (counts.get(tag) || 0) + 1);
          }
        }
      }
    }
    return Array.from(counts.entries())
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count);
  });

  let filteredTagList = $derived.by(() => {
    if (!tagSearchQuery.trim()) {
      return availableTags.slice(0, 30);
    }
    const q = tagSearchQuery.toLowerCase().trim();
    return availableTags.filter((item) => item.name.toLowerCase().includes(q)).slice(0, 50);
  });

  // Single-pass filter over deduplicated list with smart token/translit/typo search & relevance ranking
  let filteredGames = $derived.by(() => {
    if (useServerQuery) return serverItems;
    const pq = prepareSearchQuery(debouncedSearchQuery);
    const relevanceScores = pq ? new Map<number, number>() : null;
    const selSource = selectedSource;
    const selGenre = selectedGenre && selectedGenre !== 'all' ? selectedGenre.toLowerCase() : null;
    const rawTags = Array.isArray(selectedTags) ? selectedTags : [];
    const selTags = rawTags.map((t) => (typeof t === 'string' ? t.toLowerCase() : '')).filter(Boolean);
    const selRating = selectedRating;
    const selSize = selectedSize;
    const selYear = selectedYear;
    const reqController = filterController;
    const reqCollections = filterCollections;

    let result = deduplicatedList.filter((g) => {
      // 0. Source filter match
      if (!matchesSourceFilter(g, selSource)) {
        return false;
      }

      // 1. Smart search match using precomputed search index
      if (pq) {
        const sc = scoreGameSearch(g._searchIndex as GameSearchIndex, pq);
        if (sc <= 0) return false;
        relevanceScores!.set(g.id, sc);
      }

      // 2. Genre match using Set O(1)
      if (selGenre && !g._genreLowerSet.has(selGenre)) {
        return false;
      }

      // 3. Tags match using Set O(1)
      if (selTags.length > 0) {
        for (const t of selTags) {
          if (!g._tagLowerSet.has(t)) return false;
        }
      }

      // 4. Steam Rating match
      if (selRating === '95') {
        if (g._reviewPercent < 95 || (g.totalReviews || 0) < 10) return false;
      } else if (selRating === '80') {
        if (g._reviewPercent < 80 || (g.totalReviews || 0) < 5) return false;
      } else if (selRating === '70') {
        if (g._reviewPercent < 70) return false;
      } else if (selRating === 'mixed') {
        if (g._reviewPercent < 40 || g._reviewPercent >= 70) return false;
      } else if (selRating === 'negative') {
        if (g._reviewPercent >= 40 || (g.totalReviews || 0) === 0) return false;
      }

      // 5. Size Range match (mutually exclusive GB buckets)
      const gb5 = 5 * 1024 * 1024 * 1024;
      const gb20 = 20 * 1024 * 1024 * 1024;
      const gb50 = 50 * 1024 * 1024 * 1024;
      if (selSize === 'under5gb') {
        if (g._sizeBytes <= 0 || g._sizeBytes >= gb5) return false;
      } else if (selSize === '5to20gb') {
        if (g._sizeBytes < gb5 || g._sizeBytes >= gb20) return false;
      } else if (selSize === '20to50gb') {
        if (g._sizeBytes < gb20 || g._sizeBytes >= gb50) return false;
      } else if (selSize === 'over50gb') {
        if (g._sizeBytes < gb50) return false;
      }

      // 6. Release Year match
      if (selYear === '2024_plus') {
        if (!g._releaseYear || g._releaseYear < 2024) return false;
      } else if (selYear === '2020_2023') {
        if (!g._releaseYear || g._releaseYear < 2020 || g._releaseYear > 2023) return false;
      } else if (selYear === '2015_2019') {
        if (!g._releaseYear || g._releaseYear < 2015 || g._releaseYear > 2019) return false;
      } else if (selYear === 'before_2015') {
        if (!g._releaseYear || g._releaseYear >= 2015) return false;
      }

      // 7. Features
      if (reqController && !g._hasController) return false;
      if (reqCollections && !g._isCollection) return false;

      return true;
    });

    result.sort((a, b) => {
      if (relevanceScores) {
        const diff = (relevanceScores.get(b.id) || 0) - (relevanceScores.get(a.id) || 0);
        if (diff !== 0) return diff;
      }
      return compareGamesBySort(a, b, selectedSort);
    });

    return result;
  });

  let sidebarRef = $state<any>(null);

  function ensureGameVisible(gameId: number) {
    sidebarRef?.ensureGameVisible(gameId);
  }

  // Auto-select first game when list loads, and track merged games
  $effect(() => {
    if (filteredGames.length > 0 && selectedGameId === null) {
      selectedGameId = filteredGames[0].id;
      return;
    }

    if (selectedGameId !== null && deduplicatedList.length > 0) {
      const existsDirectly = deduplicatedList.some((g) => g.id === selectedGameId);
      if (!existsDirectly) {
        // Game was merged as a variant into a primary parent game!
        const parent = deduplicatedList.find((g) =>
          g.variants && g.variants.some((v: any) => v.id === selectedGameId)
        );
        if (parent) {
          selectedGameId = parent.id;
          ensureGameVisible(parent.id);
        }
      }
    }
  });

  let selectedGame = $derived.by(() => {
    if (filteredGames.length === 0) return lastSelectedGame;
    if (!selectedGameId) return filteredGames[0];

    // 1. Direct top-level match
    const direct = filteredGames.find((g) => g.id === selectedGameId);
    if (direct) return direct;

    // 2. Merged variant match in filteredGames
    const mergedInFiltered = filteredGames.find((g) =>
      g.variants && g.variants.some((v: any) => v.id === selectedGameId)
    );
    if (mergedInFiltered) return mergedInFiltered;

    if (lastSelectedGame && (lastSelectedGame.id === selectedGameId || (lastSelectedGame.variants && lastSelectedGame.variants.some((v: any) => v.id === selectedGameId)))) {
      return lastSelectedGame;
    }

    // 3. Merged variant match in entire deduplicated list (client fallback mode)
    const mergedInAll = deduplicatedList.find((g) =>
      g.id === selectedGameId || (g.variants && g.variants.some((v: any) => v.id === selectedGameId))
    );
    if (mergedInAll) return mergedInAll;

    // 4. Fallback to first filtered game
    return filteredGames[0];
  });

  $effect(() => {
    if (selectedGame && selectedGame !== lastSelectedGame) {
      lastSelectedGame = selectedGame;
    }
  });


  let recentGame = $derived.by(() => {
    const pool = useServerQuery ? serverItems : deduplicatedList;
    if (downloadsStore.currentDownload) {
      const curGame = pool.find((g) => g.id === downloadsStore.currentDownload?.gameId);
      if (curGame) return curGame;
    }
    try {
      if (typeof localStorage !== 'undefined') {
        const lastLaunchedId = localStorage.getItem('ducke_last_launched_game_id');
        if (lastLaunchedId) {
          const launched = pool.find((g) => g.id === Number(lastLaunchedId));
          if (launched) return launched;
        }
      }
    } catch {}
    const fav = pool.find((g) => g.favoriteStatus === 'favorite');
    if (fav) return fav;
    return null;
  });

  onMount(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && isFilterHubOpen) {
        isFilterHubOpen = false;
        e.stopPropagation();
      }
    };
    window.addEventListener('keydown', handleKeyDown);

    return () => {
      window.removeEventListener('keydown', handleKeyDown);
    };
  });
</script>

<div class="flex-1 flex h-full overflow-hidden bg-canvas font-sans">
  <!-- 1. LEFT SIDEBAR: Reusable Dark Tactile Game List Sidebar -->
  <GameListSidebar
    bind:this={sidebarRef}
    title="Библиотека"
    games={filteredGames}
    bind:selectedGameId
    bind:searchQuery
    bind:selectedSort
    hasFilters={true}
    activeFilterCount={activeFilterCount}
    onOpenFilters={() => (isFilterHubOpen = true)}
    recentGame={recentGame}
    isLoading={isLoading || (useServerQuery && isServerLoading && serverItems.length === 0)}
    loadingStatusText={loadingStatusText}
    totalCount={useServerQuery ? serverTotal : undefined}
    hasMore={useServerQuery ? serverHasMore : false}
    isLoadingMore={useServerQuery ? isServerLoadingMore : false}
    onLoadMore={loadMoreServerGames}
  >
    {#snippet filterChipsSnippet()}
      <!-- Active Filter Chips Tray (Flush SteamOS 3) -->
      {#if activeFilterCount > 0}
        <div class="px-3 py-2 border-b border-white/[0.06] bg-canvas/50 flex flex-wrap items-center gap-1.5 flex-shrink-0">
          {#if selectedGenre !== 'all'}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span class="truncate max-w-[120px]">{selectedGenre}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (selectedGenre = 'all')}
                title="Сбросить жанр"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#each (Array.isArray(selectedTags) ? selectedTags : []) as tag}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span class="truncate max-w-[120px]">{tag}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => toggleTag(tag)}
                title="Сбросить тег"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/each}

          {#if selectedSource !== 'all'}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>{getSourceLabel(selectedSource)}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (selectedSource = 'all')}
                title="Сбросить источник"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#if selectedRating !== 'all'}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>{getRatingLabel(selectedRating)}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (selectedRating = 'all')}
                title="Сбросить оценку"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#if selectedSize !== 'all'}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>{getSizeLabel(selectedSize)}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (selectedSize = 'all')}
                title="Сбросить размер"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#if selectedYear !== 'all'}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>{getYearLabel(selectedYear)}</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (selectedYear = 'all')}
                title="Сбросить год"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#if filterController}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>Геймпад</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (filterController = false)}
                title="Сбросить фильтр"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          {#if filterCollections}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-none bg-white/[0.06] text-[11px] font-normal text-white/80">
              <span>Сборники</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer ml-0.5"
                onclick={() => (filterCollections = false)}
                title="Сбросить фильтр"
              >
                <X class="w-3 h-3" />
              </button>
            </span>
          {/if}

          <button
            type="button"
            class="text-[10px] uppercase tracking-wider text-white/45 hover:text-white transition-colors cursor-pointer ml-1 font-medium"
            onclick={resetAllFilters}
          >
            Сбросить
          </button>
        </div>
      {/if}
    {/snippet}

    {#snippet filterPanelSnippet()}
      <!-- Offcanvas Filter Panel (Sharp 90° SteamOS 3) -->
      {#if isFilterHubOpen}
        <div
          transition:fly={{ x: -16, duration: 160 }}
          class="absolute inset-0 z-40 bg-panel rounded-none flex flex-col font-sans"
        >
          <!-- Offcanvas Header -->
          <div class="h-11 flex items-stretch justify-between border-b border-white/[0.06] flex-shrink-0">
            <div class="flex items-stretch min-w-0">
              <button
                type="button"
                onclick={() => (isFilterHubOpen = false)}
                class="flex items-center gap-1.5 px-3.5 rounded-none text-xs text-white/65 hover:text-white hover:bg-white/[0.06] transition-colors cursor-pointer"
              >
                <ArrowLeft class="w-3.5 h-3.5" />
                <span>Назад</span>
              </button>
              <div class="px-3.5 flex items-center gap-2 min-w-0">
                <span class="text-[11px] font-bold uppercase tracking-[0.12em] text-white truncate">Фильтры</span>
                {#if activeFilterCount > 0}
                  <span class="px-1.5 py-0.5 rounded-none bg-white/[0.10] text-accent font-mono text-[10px] tabular-nums">
                    {activeFilterCount}
                  </span>
                {/if}
              </div>
            </div>

            {#if activeFilterCount > 0}
              <button
                type="button"
                onclick={resetAllFilters}
                class="px-4 rounded-none text-[11px] text-white/55 hover:bg-rose-500/15 hover:text-rose-300 transition-colors cursor-pointer flex-shrink-0"
              >
                Сбросить
              </button>
            {/if}
          </div>

          <!-- Offcanvas Scrollable Content -->
          <div class="flex-1 overflow-y-auto overflow-x-hidden text-xs select-none">

            <!-- 0. Источник -->
            <div class="p-4 space-y-2.5">
              <div class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Источник</div>
              <div class="space-y-0.5">
                {#each SOURCE_FILTER_OPTIONS as opt}
                  <button
                    type="button"
                    onclick={() => (selectedSource = opt.id)}
                    class="w-full flex items-center justify-between px-3 py-2 rounded-none text-left transition-colors cursor-pointer {selectedSource === opt.id ? 'bg-white text-canvas font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                  >
                    <span>{opt.label}</span>
                    {#if selectedSource === opt.id}
                      <Check class="w-3.5 h-3.5" />
                    {/if}
                  </button>
                {/each}
              </div>
            </div>

            <!-- 1. Оценка Steam -->
            <div class="p-4 space-y-2.5">
              <div class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Оценка Steam</div>
              <div class="grid grid-cols-2 gap-1">
                {#each ratingOptions as opt}
                  <button
                    type="button"
                    onclick={() => (selectedRating = opt.id)}
                    class="px-3 py-2 rounded-none text-left transition-colors cursor-pointer truncate {selectedRating === opt.id ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.035] text-white/60 hover:text-white hover:bg-white/[0.07]'}"
                  >
                    <span class="truncate">{opt.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- 2. Размер -->
            <div class="p-4 space-y-2.5">
              <div class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Размер</div>
              <div class="grid grid-cols-2 gap-1">
                {#each sizeOptions as opt}
                  <button
                    type="button"
                    onclick={() => (selectedSize = opt.id)}
                    class="px-3 py-2 rounded-none text-left transition-colors cursor-pointer truncate {selectedSize === opt.id ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.035] text-white/60 hover:text-white hover:bg-white/[0.07]'}"
                  >
                    <span class="truncate">{opt.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- 3. Год выхода -->
            <div class="p-4 space-y-2.5">
              <div class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Год</div>
              <div class="grid grid-cols-2 gap-1">
                {#each yearOptions as opt}
                  <button
                    type="button"
                    onclick={() => (selectedYear = opt.id)}
                    class="px-3 py-2 rounded-none text-left transition-colors cursor-pointer truncate {selectedYear === opt.id ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.035] text-white/60 hover:text-white hover:bg-white/[0.07]'}"
                  >
                    <span class="truncate">{opt.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- 4. Жанры -->
            <div class="p-4 space-y-2.5">
              <div class="flex items-center justify-between">
                <span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Жанры</span>
                {#if selectedGenre !== 'all'}
                  <span class="text-[10px] text-accent truncate max-w-[150px]">{selectedGenre}</span>
                {/if}
              </div>

              <div class="relative">
                <Search class="w-3.5 h-3.5 text-white/35 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  bind:value={genreSearchQuery}
                  placeholder="Поиск жанра..."
                  class="w-full bg-canvas/70 focus:bg-canvas text-white text-xs placeholder-white/30 rounded-none pl-8 pr-7 py-2 focus:outline-none transition-colors"
                />
                {#if genreSearchQuery}
                  <button
                    type="button"
                    class="absolute right-2 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
                    onclick={() => (genreSearchQuery = '')}
                  >
                    <X class="w-3.5 h-3.5" />
                  </button>
                {/if}
              </div>

              <div class="max-h-[160px] overflow-y-auto bg-canvas/50 no-scrollbar">
                <button
                  type="button"
                  onclick={() => (selectedGenre = 'all')}
                  class="w-full flex items-center justify-between px-3 py-1.5 rounded-none text-left transition-colors cursor-pointer {selectedGenre === 'all' ? 'bg-white text-canvas font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                >
                  <span>Все</span>
                  <span class="text-[10px] font-mono opacity-70 tabular-nums">{deduplicatedList.length}</span>
                </button>
                {#each filteredGenreList as item}
                  {@const isCurrent = selectedGenre.toLowerCase() === item.name.toLowerCase()}
                  <button
                    type="button"
                    onclick={() => (selectedGenre = item.name)}
                    class="w-full flex items-center justify-between px-3 py-1.5 rounded-none text-left transition-colors cursor-pointer {isCurrent ? 'bg-white text-canvas font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                  >
                    <div class="flex items-center gap-2 truncate">
                      {#if isCurrent}
                        <Check class="w-3.5 h-3.5 flex-shrink-0" />
                      {/if}
                      <span class="truncate">{item.name}</span>
                    </div>
                    <span class="text-[10px] font-mono opacity-70 ml-1 flex-shrink-0 tabular-nums">{item.count}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- 5. Теги Steam -->
            <div class="p-4 space-y-2.5">
              <div class="flex items-center justify-between">
                <span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Метки</span>
                {#if Array.isArray(selectedTags) && selectedTags.length > 0}
                  <span class="text-[10px] font-mono text-accent tabular-nums">{selectedTags.length}</span>
                {/if}
              </div>

              <div class="relative">
                <Search class="w-3.5 h-3.5 text-white/35 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  bind:value={tagSearchQuery}
                  placeholder="Поиск метки..."
                  class="w-full bg-canvas/70 focus:bg-canvas text-white text-xs placeholder-white/30 rounded-none pl-8 pr-7 py-2 focus:outline-none transition-colors"
                />
                {#if tagSearchQuery}
                  <button
                    type="button"
                    class="absolute right-2 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
                    onclick={() => (tagSearchQuery = '')}
                  >
                    <X class="w-3.5 h-3.5" />
                  </button>
                {/if}
              </div>

              <div class="max-h-[160px] overflow-y-auto bg-canvas/50 no-scrollbar">
                {#each filteredTagList as item}
                  {@const isSelected = Array.isArray(selectedTags) && selectedTags.includes(item.name)}
                  <button
                    type="button"
                    onclick={() => toggleTag(item.name)}
                    class="w-full flex items-center justify-between px-3 py-1.5 rounded-none text-left transition-colors cursor-pointer {isSelected ? 'bg-white/[0.10] text-white font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                  >
                    <div class="flex items-center gap-2 truncate">
                      <span class="w-3.5 h-3.5 rounded-none border flex items-center justify-center flex-shrink-0 {isSelected ? 'bg-white text-canvas border-white' : 'border-white/25 bg-transparent'}">
                        {#if isSelected}
                          <Check class="w-2.5 h-2.5" />
                        {/if}
                      </span>
                      <span class="truncate">{item.name}</span>
                    </div>
                    <span class="text-[10px] font-mono text-white/40 ml-1 flex-shrink-0 tabular-nums">{item.count}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- 6. Особенности -->
            <div class="p-4 space-y-2.5">
              <div class="text-[10px] font-semibold uppercase tracking-[0.12em] text-white/45">Дополнительно</div>
              <div class="space-y-0.5">
                <button
                  type="button"
                  onclick={() => (filterController = !filterController)}
                  class="w-full flex items-center justify-between px-3 py-2.5 rounded-none text-left transition-colors cursor-pointer {filterController ? 'bg-white/[0.10] text-white font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                >
                  <div class="flex items-center gap-2">
                    <Gamepad2 class="w-3.5 h-3.5 opacity-70" />
                    <span>Геймпад</span>
                  </div>
                  <span class="w-3.5 h-3.5 rounded-none border flex items-center justify-center flex-shrink-0 {filterController ? 'bg-white text-canvas border-white' : 'border-white/25 bg-transparent'}">
                    {#if filterController}
                      <Check class="w-2.5 h-2.5" />
                    {/if}
                  </span>
                </button>

                <button
                  type="button"
                  onclick={() => (filterCollections = !filterCollections)}
                  class="w-full flex items-center justify-between px-3 py-2.5 rounded-none text-left transition-colors cursor-pointer {filterCollections ? 'bg-white/[0.10] text-white font-medium' : 'text-white/65 hover:text-white hover:bg-white/[0.05]'}"
                >
                  <div class="flex items-center gap-2">
                    <FolderOpen class="w-3.5 h-3.5 opacity-70" />
                    <span>Сборники</span>
                  </div>
                  <span class="w-3.5 h-3.5 rounded-none border flex items-center justify-center flex-shrink-0 {filterCollections ? 'bg-white text-canvas border-white' : 'border-white/25 bg-transparent'}">
                    {#if filterCollections}
                      <Check class="w-2.5 h-2.5" />
                    {/if}
                  </span>
                </button>
              </div>
            </div>

          </div>

          <!-- Offcanvas Sticky Footer (Flush Full-Width CTA) -->
          <div class="border-t border-white/[0.06] flex-shrink-0">
            <button
              type="button"
              onclick={() => (isFilterHubOpen = false)}
              class="w-full h-12 rounded-none bg-white hover:bg-white/90 text-canvas font-bold text-xs uppercase tracking-[0.08em] text-center transition-colors cursor-pointer"
            >
              Показать: {filteredGames.length}
            </button>
          </div>
        </div>
      {/if}
    {/snippet}
  </GameListSidebar>

  <!-- 2. MAIN DETAIL VIEW -->
  <GameDetailView
    bind:game={selectedGame}
    {isLoading}
    {loadingStatusText}
    {downloadPath}
    {onStartDownload}
    {onSelectFolder}
    {onUpdateDownloadPath}
    onSelectGenre={(g: string) => {
      selectedGenre = g;
    }}
    onSelectTag={(t: string) => {
      searchQuery = t;
    }}
  />
</div>

<style>
  :global(.no-scrollbar::-webkit-scrollbar) {
    display: none !important;
    width: 0 !important;
    height: 0 !important;
  }
  :global(.no-scrollbar) {
    -ms-overflow-style: none !important;
    scrollbar-width: none !important;
  }
</style>
