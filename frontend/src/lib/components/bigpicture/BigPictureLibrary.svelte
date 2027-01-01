<script module lang="ts">
  export type LibraryFilterType = 'catalog' | 'favorites' | 'all';
  export type FavoriteStatusTab = 'all' | 'planned' | 'playing' | 'completed';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import {
    GameController as Gamepad2,
    HardDrive,
    X,
    ArrowsDownUp,
    SquaresFour as Layers,
    BookmarkSimple,
    Star,
    Play,
    DownloadSimple,
    FolderOpen
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { GetFavorites, SetFavoriteStatus, RemoveFromFavorites, LaunchGameByGameID, OpenGameFolder, QueryCatalogPage, GetCatalogFacets, LookupCatalogGames } from '../../../../bindings/gamevault/app';
  import { catalogStore } from '../../stores/catalog.svelte';
  import { EventsOn } from '../../wails/runtime';
  import {
    buildCatalogIndex,
    enrichFavoriteEntity,
    mergeCatalogPools
  } from '../../utils/catalogLookup';
  import { getGameAddedTime, getGameUpdatedTime, parseDateToMs } from '../../utils/dateUtils';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import {
    buildGameSearchIndex,
    prepareSearchQuery,
    scoreGameSearch,
    type GameSearchIndex
  } from '../../utils/searchEngine';
  import {
    matchesSourceFilter,
    SOURCE_FILTER_OPTIONS,
    type SourceFilterType
  } from '../../utils/sourceUtils';
  import BigPictureGameCard from './shared/BigPictureGameCard.svelte';
  import BigPicturePopoverDropdown from './shared/BigPicturePopoverDropdown.svelte';
  import BigPictureLibraryCatalog from './library/BigPictureLibraryCatalog.svelte';
  import { computeVirtualGridRange } from '../../utils/virtualList';

  type SortType = 'added_desc' | 'updated_desc' | 'date_desc' | 'rating_desc' | 'popular_desc' | 'name' | 'size_desc';

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    activeDownloads = [] as any[],
    downloadHistory = [] as any[],
    isLoading = false,
    searchQuery = $bindable(''),
    initialFilter = 'catalog' as LibraryFilterType,
    downloadPath = '',
    onSelectGame = (() => {}) as (game: any) => void,
    onStartDownload = (() => {}) as (gameId: number, targetPath: string) => void
  }: {
    games?: any[];
    torrentGames?: any[];
    hasFtpServers?: boolean;
    hasTorrentSources?: boolean;
    activeDownloads?: any[];
    downloadHistory?: any[];
    isLoading?: boolean;
    searchQuery?: string;
    initialFilter?: LibraryFilterType;
    downloadPath?: string;
    onSelectGame?: (game: any) => void;
    onStartDownload?: (gameId: number, targetPath: string) => void;
  } = $props();

  let activeFilter = $state<LibraryFilterType>('catalog');
  let favoriteStatusTab = $state<FavoriteStatusTab>('all');
  let selectedSort = $state<SortType>('added_desc');
  let selectedSource = $state<SourceFilterType>('all');
  let selectedGenre = $state<string>('all');

  let isSortDropdownOpen = $state<boolean>(false);
  let isSourceDropdownOpen = $state<boolean>(false);
  let isGenreDropdownOpen = $state<boolean>(false);

  let focusedGame = $state<any | null>(null);
  let isActionSheetOpen = $state<boolean>(false);

  let favorites = $state<any[]>([]);
  let isLoadingFavorites = $state<boolean>(false);
  let isMounted = true;

  // Sync external filter requests from HomeShelves / Shell
  let lastInitialFilter: LibraryFilterType = 'catalog';
  $effect(() => {
    if (initialFilter && initialFilter !== lastInitialFilter) {
      lastInitialFilter = initialFilter;
      activeFilter = initialFilter;
    }
  });

  // Automatically switch to 'all' when a global search query is applied
  $effect(() => {
    if (searchQuery && searchQuery.trim() && activeFilter === 'catalog') {
      activeFilter = 'all';
    }
  });

  // Debounced search query
  let debouncedSearchQuery = $state<string>('');
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    const raw = searchQuery;
    if (debounceTimer) clearTimeout(debounceTimer);
    if (!raw) {
      debouncedSearchQuery = '';
    } else {
      debounceTimer = setTimeout(() => {
        debouncedSearchQuery = raw;
      }, 140);
    }
  });

  async function loadFavorites() {
    try {
      isLoadingFavorites = true;
      const res = await GetFavorites();
      if (isMounted) {
        favorites = Array.isArray(res) ? res : [];
      }
    } catch (e) {
      console.error('Failed to load favorites in Library:', e);
    } finally {
      if (isMounted) {
        isLoadingFavorites = false;
      }
    }
  }

  const SERVER_PAGE_SIZE = 120;
  const useServerAllTab = typeof QueryCatalogPage === 'function' && typeof GetCatalogFacets === 'function';
  let serverAllItems = $state.raw<any[]>([]);
  let serverAllTotal = $state<number>(0);
  let serverAllHasMore = $state<boolean>(false);
  let isServerAllLoading = $state<boolean>(false);
  let isServerAllLoadingMore = $state<boolean>(false);
  let serverAllGenres = $state.raw<{ name: string; count: number }[]>([]);
  let serverAllQuerySeq = 0;
  let serverAllFacetsSeq = 0;

  const useServerFavLookup = typeof LookupCatalogGames === 'function';
  let serverFavLookups = $state.raw<any[]>([]);
  let serverFavLookupSeq = 0;
  let lastFavLookupSig = '';

  let catalogIndex = $derived.by(() => {
    if (activeFilter !== 'favorites') return buildCatalogIndex([], []);
    if (useServerFavLookup) return buildCatalogIndex(serverFavLookups, []);
    return buildCatalogIndex(games, torrentGames);
  });

  $effect(() => {
    if (!useServerFavLookup || activeFilter !== 'favorites') return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const ids = (favorites || [])
      .map((f: any) => Number(f?.gameId || f?.game?.id || f?.id || 0))
      .filter((id: number) => id > 0)
      .slice(0, 120);
    const sig = `${_ver}|${ids.join(',')}`;
    if (sig === lastFavLookupSig) return;
    lastFavLookupSig = sig;
    if (ids.length === 0) {
      serverFavLookups = [];
      return;
    }
    const seq = ++serverFavLookupSeq;
    LookupCatalogGames({ gameIds: ids, steamAppIds: [], titles: [] })
      .then((res) => {
        if (seq !== serverFavLookupSeq || !isMounted) return;
        serverFavLookups = Array.isArray(res) ? res : [];
      })
      .catch(() => {});
  });

  $effect(() => {
    if (!useServerAllTab || activeFilter !== 'all') return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const seq = ++serverAllFacetsSeq;
    GetCatalogFacets('all')
      .then((res) => {
        if (seq !== serverAllFacetsSeq) return;
        serverAllGenres = Array.isArray(res?.genres) ? res.genres.slice(0, 10) : [];
      })
      .catch(() => {});
  });

  $effect(() => {
    if (!useServerAllTab || activeFilter !== 'all') return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const seq = ++serverAllQuerySeq;
    isServerAllLoading = true;
    isServerAllLoadingMore = false;
    QueryCatalogPage({
      scope: 'all',
      query: debouncedSearchQuery,
      source: selectedSource,
      genre: selectedGenre,
      tags: [],
      rating: 'all',
      size: 'all',
      year: 'all',
      controllerOnly: false,
      collectionsOnly: false,
      sort: selectedSort,
      offset: 0,
      limit: SERVER_PAGE_SIZE
    })
      .then((res) => {
        if (seq !== serverAllQuerySeq) return;
        serverAllItems = Array.isArray(res?.items) ? res.items : [];
        serverAllTotal = Number(res?.total || 0);
        serverAllHasMore = !!res?.hasMore;
      })
      .catch(() => {
        if (seq !== serverAllQuerySeq) return;
        serverAllItems = [];
        serverAllTotal = 0;
        serverAllHasMore = false;
      })
      .finally(() => {
        if (seq === serverAllQuerySeq) isServerAllLoading = false;
      });
  });

  function loadMoreServerAllItems() {
    if (!useServerAllTab || activeFilter !== 'all' || !serverAllHasMore || isServerAllLoading || isServerAllLoadingMore) return;
    const seq = serverAllQuerySeq;
    isServerAllLoadingMore = true;
    QueryCatalogPage({
      scope: 'all',
      query: debouncedSearchQuery,
      source: selectedSource,
      genre: selectedGenre,
      tags: [],
      rating: 'all',
      size: 'all',
      year: 'all',
      controllerOnly: false,
      collectionsOnly: false,
      sort: selectedSort,
      offset: serverAllItems.length,
      limit: SERVER_PAGE_SIZE
    })
      .then((res) => {
        if (seq !== serverAllQuerySeq) return;
        const next = Array.isArray(res?.items) ? res.items : [];
        if (next.length > 0) {
          serverAllItems = serverAllItems.concat(next);
        }
        serverAllTotal = Number(res?.total || serverAllItems.length);
        serverAllHasMore = !!res?.hasMore;
      })
      .catch(() => {})
      .finally(() => {
        if (seq === serverAllQuerySeq) isServerAllLoadingMore = false;
      });
  }

  function annotateGame(g: any) {
    const glist = (g.genres || [])
      .map((x: any) => (typeof x === 'string' ? x.toLowerCase().trim() : ''))
      .filter(Boolean);
    const hasSteam = !!((g.steamAppId && g.steamAppId !== 0) || g.capsuleImage || g.steamSynced);
    let releaseYear: number | null = null;
    if (g.releaseDate) {
      const m = String(g.releaseDate).match(/\b(19\d\d|20\d\d)\b/);
      if (m) releaseYear = parseInt(m[1], 10);
    }
    return {
      ...g,
      _searchIndex: buildGameSearchIndex(g),
      _genreLowerSet: new Set(glist),
      _hasSteam: hasSteam,
      _releaseYear: releaseYear,
      _releaseTimeMs: parseDateToMs(g.releaseDate)
    };
  }

  let unifiedCatalogList = $derived.by(() => {
    if (useServerAllTab) return [];
    const merged = mergeCatalogPools(games, torrentGames);
    return merged.map(annotateGame);
  });

  let enrichedFavorites = $derived.by(() => {
    return (favorites || [])
      .filter(Boolean)
      .map((fav) => annotateGame(enrichFavoriteEntity(fav, catalogIndex)));
  });

  let favCounts = $derived.by(() => {
    let planned = 0;
    let playing = 0;
    let completed = 0;
    for (const f of enrichedFavorites) {
      const st = f.favoriteStatus || 'planned';
      if (st === 'planned') planned++;
      else if (st === 'playing') playing++;
      else if (st === 'completed') completed++;
    }
    return { all: enrichedFavorites.length, planned, playing, completed };
  });

  // Base list depends on whether "Избранное" filter is active
  let baseListForFilter = $derived.by(() => {
    if (activeFilter === 'favorites') {
      return enrichedFavorites;
    }
    return unifiedCatalogList;
  });

  let availableGenres = $derived.by(() => {
    if (useServerAllTab && activeFilter === 'all') return serverAllGenres;
    const counts = new Map<string, number>();
    for (const g of baseListForFilter) {
      if (Array.isArray(g.genres)) {
        for (const raw of g.genres) {
          const genre = typeof raw === 'string' ? raw.trim() : '';
          if (genre.length > 1) {
            counts.set(genre, (counts.get(genre) || 0) + 1);
          }
        }
      }
    }
    return Array.from(counts.entries())
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count)
      .slice(0, 10);
  });

  const bpNameCollator = new Intl.Collator(['ru', 'en'], { sensitivity: 'base', numeric: true });

  function compareGames(a: any, b: any, sortKey: SortType): number {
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
    if (sortKey === 'name') {
      return bpNameCollator.compare(getDisplayTitle(a), getDisplayTitle(b));
    }
    if (sortKey === 'size_desc') {
      return (b.sizeBytes || 0) - (a.sizeBytes || 0);
    }
    const at = a._releaseTimeMs || 0;
    const bt = b._releaseTimeMs || 0;
    if (at > 0 && bt > 0 && at !== bt) return bt - at;
    if (at > 0 && bt === 0) return -1;
    if (bt > 0 && at === 0) return 1;
    return (b.id || 0) - (a.id || 0);
  }

  let filteredGames = $derived.by(() => {
    if (useServerAllTab && activeFilter === 'all') return serverAllItems;
    const pq = prepareSearchQuery(debouncedSearchQuery);
    const relevanceScores = pq ? new Map<number, number>() : null;
    const selGenre = selectedGenre !== 'all' ? selectedGenre.toLowerCase() : null;
    const filter = activeFilter;
    const favTab = favoriteStatusTab;

    const result = baseListForFilter.filter((g) => {
      if (!matchesSourceFilter(g, selectedSource)) return false;

      if (filter === 'favorites') {
        if (favTab !== 'all' && (g.favoriteStatus || 'planned') !== favTab) return false;
      }

      if (selGenre && !g._genreLowerSet.has(selGenre)) return false;

      if (pq) {
        const sc = scoreGameSearch(g._searchIndex as GameSearchIndex, pq);
        if (sc <= 0) return false;
        relevanceScores!.set(g.id, sc);
      }

      return true;
    });

    result.sort((a, b) => {
      if (relevanceScores) {
        const diff = (relevanceScores.get(b.id) || 0) - (relevanceScores.get(a.id) || 0);
        if (diff !== 0) return diff;
      }
      return compareGames(a, b, selectedSort);
    });

    return result;
  });

  // Virtualization geometry
  let scrollContainer = $state<HTMLDivElement | null>(null);
  let scrollTop = $state<number>(0);
  let containerWidth = $state<number>(1280);
  let containerHeight = $state<number>(800);
  let measuredCardHeight = $state<number>(0);

  const GAP = 16;
  const OVERSCAN_ROWS = 3;

  let columnCount = $derived.by(() => {
    if (containerWidth >= 1536) return 7;
    if (containerWidth >= 1280) return 6;
    if (containerWidth >= 1024) return 5;
    if (containerWidth >= 768) return 4;
    if (containerWidth >= 640) return 3;
    return 2;
  });

  let availWidth = $derived(Math.max(100, containerWidth - 64));
  let cardWidth = $derived(Math.max(80, (availWidth - (columnCount - 1) * GAP) / columnCount));
  let estimatedCardHeight = $derived(Math.round(cardWidth * 1.5));
  let cardHeight = $derived(measuredCardHeight > 0 ? measuredCardHeight : estimatedCardHeight);

  let totalItems = $derived(filteredGames.length);
  let totalRows = $derived(Math.ceil(totalItems / columnCount));
  let gridVirtual = $derived.by(() =>
    computeVirtualGridRange(totalItems, columnCount, cardHeight, GAP, scrollTop, containerHeight, OVERSCAN_ROWS)
  );
  let rowTotalHeight = $derived(gridVirtual.rowTotalHeight);
  let totalGridHeight = $derived(gridVirtual.totalHeight);
  let startIndex = $derived(gridVirtual.startIndex);
  let endIndex = $derived(gridVirtual.endIndex);
  let visibleGames = $derived(filteredGames.slice(startIndex, endIndex));
  let offsetY = $derived(gridVirtual.offsetY);

  const SORT_OPTIONS = [
    { id: 'added_desc', label: 'По дате добавления' },
    { id: 'updated_desc', label: 'По дате обновления' },
    { id: 'date_desc', label: 'По дате выхода' },
    { id: 'rating_desc', label: 'Оценка Steam' },
    { id: 'popular_desc', label: 'Популярность' },
    { id: 'name', label: 'По названию' },
    { id: 'size_desc', label: 'По размеру' }
  ];

  function getSortLabel(sort: SortType): string {
    return SORT_OPTIONS.find((o) => o.id === sort)?.label || 'По дате добавления';
  }

  function getSourceLabel(src: SourceFilterType): string {
    return SOURCE_FILTER_OPTIONS.find((o) => o.id === src)?.label || 'Все источники';
  }

  function handleScroll() {
    if (scrollContainer) {
      scrollTop = scrollContainer.scrollTop;
      if (useServerAllTab && activeFilter === 'all' && serverAllHasMore && !isServerAllLoadingMore) {
        if (endIndex >= serverAllItems.length - columnCount * 4) {
          loadMoreServerAllItems();
        }
      }
    }
  }

  $effect(() => {
    const _ = [activeFilter, favoriteStatusTab, debouncedSearchQuery, selectedGenre, selectedSort, selectedSource];
    if (scrollContainer) {
      scrollContainer.scrollTop = 0;
      scrollTop = 0;
    }
  });

  // Virtual-grid-aware 2D focus movement (keeps keyboard arrows & gamepad aligned across virtual windows)
  function moveGridFocusToIndex(targetIdx: number) {
    if (!scrollContainer || targetIdx < 0 || targetIdx >= totalItems) return;
    const row = Math.floor(targetIdx / columnCount);
    const rowTop = row * rowTotalHeight;
    const rowBottom = rowTop + cardHeight;
    const pad = 24;

    if (rowTop < scrollContainer.scrollTop) {
      scrollContainer.scrollTop = Math.max(0, rowTop - pad);
      scrollTop = scrollContainer.scrollTop;
    } else if (rowBottom > scrollContainer.scrollTop + containerHeight - pad * 2) {
      scrollContainer.scrollTop = Math.max(0, rowBottom - containerHeight + pad * 2);
      scrollTop = scrollContainer.scrollTop;
    }

    const focusCard = (attempt = 0) => {
      const el = scrollContainer?.querySelector<HTMLElement>(`[data-grid-index="${targetIdx}"]`);
      if (el) {
        gamepad.setFocus(el);
      } else if (attempt < 4) {
        requestAnimationFrame(() => focusCard(attempt + 1));
      }
    };
    requestAnimationFrame(() => focusCard(0));
  }

  function handleDirectionalMove(dir: 'UP' | 'DOWN' | 'LEFT' | 'RIGHT'): boolean {
    const active = (gamepad.getFocusedElement() || document.querySelector('.gamepad-focused') || document.activeElement) as HTMLElement | null;
    const gridIdxAttr = active?.getAttribute('data-grid-index');
    if (gridIdxAttr === null || gridIdxAttr === undefined) return false;

    const idx = Number(gridIdxAttr);
    if (Number.isNaN(idx)) return false;

    if (dir === 'RIGHT') {
      if (idx + 1 < totalItems) {
        moveGridFocusToIndex(idx + 1);
        return true;
      }
      return true; // clamp right edge
    }
    if (dir === 'LEFT') {
      if (idx - 1 >= 0) {
        moveGridFocusToIndex(idx - 1);
        return true;
      }
      return true; // clamp left edge
    }
    if (dir === 'DOWN') {
      if (idx + columnCount < totalItems) {
        moveGridFocusToIndex(idx + columnCount);
        return true;
      }
      // Jump to last item if partial last row exists
      const curRow = Math.floor(idx / columnCount);
      if (curRow < totalRows - 1) {
        moveGridFocusToIndex(totalItems - 1);
        return true;
      }
      return true;
    }
    if (dir === 'UP') {
      if (idx - columnCount >= 0) {
        moveGridFocusToIndex(idx - columnCount);
        return true;
      }
      // Top row: allow escaping UP into filter bar / header cleanly
      return false;
    }
    return false;
  }

  let sortDropdownRef: any = $state(null);
  let sourceDropdownRef: any = $state(null);
  let genreDropdownRef: any = $state(null);
  let imageFailedMap = $state<Record<string, boolean>>({});

  let genreOptions = $derived([
    { id: 'all', label: `Все жанры (${useServerAllTab && activeFilter === 'all' ? serverAllTotal : baseListForFilter.length})` },
    ...availableGenres.map((item) => ({ id: item.name, label: `${item.name} (${item.count})` }))
  ]);

  let favoriteIds = $derived(new Set((favorites || []).map((f: any) => Number(f?.gameId || f?.id || 0)).filter(Boolean)));
  let installedGameIds = $derived.by(() => {
    const map = new Map<number, string>();
    for (const h of downloadHistory || []) {
      if (h?.status === 'completed' && h?.gameId && h?.localPath) {
        map.set(Number(h.gameId), String(h.localPath));
      }
    }
    return map;
  });

  let focusedGameId = $derived(Number(focusedGame?.id || 0));
  let focusedInstalledPath = $derived(focusedGameId ? installedGameIds.get(focusedGameId) || '' : '');
  let focusedIsFavorite = $derived(focusedGameId ? favoriteIds.has(focusedGameId) : false);

  function openActionSheet() {
    if (!focusedGame) return;
    isActionSheetOpen = true;
    window.dispatchEvent(new CustomEvent('app:modal-opened'));
  }

  function closeActionSheet() {
    isActionSheetOpen = false;
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  async function toggleFavorite(game: any) {
    const id = Number(game?.id || 0);
    if (!id) return;
    sound.playSelect();
    try {
      if (favoriteIds.has(id)) await RemoveFromFavorites(id);
      else await SetFavoriteStatus(id, 'planned');
      await loadFavorites();
    } catch {
      // ignore
    }
  }

  async function handlePrimaryAction(game: any) {
    const id = Number(game?.id || 0);
    if (!id) {
      onSelectGame(game);
      return;
    }
    const localPath = installedGameIds.get(id);
    if (localPath) {
      try {
        await LaunchGameByGameID(id);
      } catch {
        onSelectGame(game);
      }
    } else {
      onStartDownload(id, downloadPath);
    }
  }

  function measureCard(node: HTMLElement) {
    const ro = new ResizeObserver(() => {
      if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    });
    ro.observe(node);
    if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    return {
      destroy() {
        ro.disconnect();
      }
    };
  }

  onMount(() => {
    isMounted = true;
    loadFavorites();

    const unsubFav = EventsOn('favorites:updated', () => {
      if (isMounted) loadFavorites();
    });
    const unsubEnriched = EventsOn('metadata:enriched-batch', () => {
      if (isMounted && activeFilter === 'favorites') loadFavorites();
    });

    if (scrollContainer) {
      containerWidth = scrollContainer.clientWidth || 1280;
      containerHeight = scrollContainer.clientHeight || 800;
      const ro = new ResizeObserver(() => {
        if (scrollContainer) {
          containerWidth = scrollContainer.clientWidth;
          containerHeight = scrollContainer.clientHeight;
        }
      });
      ro.observe(scrollContainer);
    }

    const handleBtnY = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      if (activeFilter === 'catalog') {
        if (focusedGame) {
          void toggleFavorite(focusedGame);
          e.preventDefault();
        }
        return;
      }
      sortDropdownRef?.toggle();
      e.preventDefault();
    };

    const handleModalClose = (e: Event) => {
      if (isSortDropdownOpen) {
        sortDropdownRef?.close();
        e.preventDefault();
      } else if (isSourceDropdownOpen) {
        sourceDropdownRef?.close();
        e.preventDefault();
      } else if (isGenreDropdownOpen) {
        genreDropdownRef?.close();
        e.preventDefault();
      }
    };

    const handleGamepadDir = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      const dir = e.detail?.dir as 'UP' | 'DOWN' | 'LEFT' | 'RIGHT' | undefined;
      if (dir && handleDirectionalMove(dir)) {
        e.preventDefault();
      }
    };

    const getAvailableTabs = (): LibraryFilterType[] => ['catalog', 'favorites', 'all'];

    const handleBtnX = (e: CustomEvent) => {
      if (gamepad.isModalActive() || !focusedGame) return;
      openActionSheet();
      e.preventDefault();
    };

    const handleModalCloseWithSheet = (e: Event) => {
      if (isActionSheetOpen) {
        closeActionSheet();
        e.preventDefault();
        return;
      }
      handleModalClose(e);
    };

    const handleSubtabPrev = (e: Event) => {
      if (gamepad.isModalActive()) return;
      const tabs = getAvailableTabs();
      const idx = tabs.indexOf(activeFilter);
      activeFilter = tabs[(idx - 1 + tabs.length) % tabs.length];
      sound.playTab();
      e.preventDefault();
    };

    const handleSubtabNext = (e: Event) => {
      if (gamepad.isModalActive()) return;
      const tabs = getAvailableTabs();
      const idx = tabs.indexOf(activeFilter);
      activeFilter = tabs[(idx + 1) % tabs.length];
      sound.playTab();
      e.preventDefault();
    };

    const handleTriggerLt = (e: Event) => {
      if (gamepad.isModalActive() || !scrollContainer) return;
      const prevRowStart = Math.max(0, startIndex - columnCount * 2);
      moveGridFocusToIndex(prevRowStart);
      e.preventDefault();
    };

    const handleTriggerRt = (e: Event) => {
      if (gamepad.isModalActive() || !scrollContainer) return;
      const currentFirst = startIndex + columnCount;
      const nextRowStart = Math.min(totalItems - 1, currentFirst + columnCount * 2);
      moveGridFocusToIndex(nextRowStart);
      e.preventDefault();
    };

    window.addEventListener('app:btn-x', handleBtnX as EventListener);
    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:modal-close', handleModalCloseWithSheet);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:subtab-prev', handleSubtabPrev);
    window.addEventListener('app:subtab-next', handleSubtabNext);
    window.addEventListener('app:trigger-lt', handleTriggerLt);
    window.addEventListener('app:trigger-rt', handleTriggerRt);

    setTimeout(() => gamepad.retryFocusZone('grid'), 120);

    return () => {
      isMounted = false;
      if (debounceTimer) clearTimeout(debounceTimer);
      if (typeof unsubFav === 'function') unsubFav();
      if (typeof unsubEnriched === 'function') unsubEnriched();
      window.removeEventListener('app:btn-x', handleBtnX as EventListener);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:modal-close', handleModalCloseWithSheet);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:subtab-prev', handleSubtabPrev);
      window.removeEventListener('app:subtab-next', handleSubtabNext);
      window.removeEventListener('app:trigger-lt', handleTriggerLt);
      window.removeEventListener('app:trigger-rt', handleTriggerRt);
    };
  });
</script>

<div data-nav-zone="grid" class="flex-1 flex flex-col h-full overflow-hidden bg-[#07080a] text-white select-none relative">
  <!-- SteamOS 3 Library: strictly 3 clean tabs (Каталог, Избранное, Все) -->
  <div class="h-12 px-6 sm:px-8 flex items-stretch justify-between gap-3 flex-shrink-0 z-10 bg-[#0d1117]/60 border-b border-white/[0.06]">
    <div data-nav-orientation="horizontal" class="flex items-stretch gap-5 overflow-x-auto no-scrollbar">
      <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
        {getGlyphLabel('lb', inputStore.activeInputKind)}
      </span>

      <button
        data-nav-item
        type="button"
        class="h-full relative text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer whitespace-nowrap {activeFilter === 'catalog' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
        onclick={() => {
          sound.playTab();
          activeFilter = 'catalog';
        }}
      >
        <span>Каталог</span>
        {#if activeFilter === 'catalog'}
          <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
        {/if}
      </button>

      <button
        data-nav-item
        type="button"
        class="h-full relative text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer flex items-center gap-1.5 whitespace-nowrap {activeFilter === 'favorites' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
        onclick={() => {
          sound.playTab();
          activeFilter = 'favorites';
        }}
      >
        <BookmarkSimple size={14} weight={activeFilter === 'favorites' ? 'fill' : 'regular'} />
        <span>Избранное</span>
        {#if favCounts.all > 0}
          <span class="font-mono text-[11px] opacity-60 tabular-nums">{favCounts.all}</span>
        {/if}
        {#if activeFilter === 'favorites'}
          <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
        {/if}
      </button>

      <button
        data-nav-item
        type="button"
        class="h-full relative text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer flex items-center gap-1.5 whitespace-nowrap {activeFilter === 'all' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
        onclick={() => {
          sound.playTab();
          activeFilter = 'all';
        }}
      >
        <span>Все</span>
        <span class="font-mono text-[11px] opacity-60 tabular-nums">{unifiedCatalogList.length}</span>
        {#if activeFilter === 'all'}
          <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
        {/if}
      </button>

      <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
        {getGlyphLabel('rb', inputStore.activeInputKind)}
      </span>
    </div>

    <!-- Right Controls: Active Search Pill + Filters (only on Избранное / Все) -->
    <div data-nav-orientation="horizontal" class="flex items-center gap-2">
      {#if searchQuery}
        <div class="flex items-center gap-2 h-8 px-3 rounded-none bg-white/[0.08] border border-white/[0.08] text-white text-xs">
          <span class="truncate max-w-[160px]">«{searchQuery}»</span>
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="hover:text-white text-[#94a3b8] cursor-pointer"
            onclick={() => (searchQuery = '')}
            title="Сбросить поиск"
          >
            <X size={13} />
          </button>
        </div>
      {/if}

      {#if activeFilter !== 'catalog'}
        <BigPicturePopoverDropdown
          bind:this={sourceDropdownRef}
          bind:isOpen={isSourceDropdownOpen}
          bind:selectedId={selectedSource}
          label={getSourceLabel(selectedSource)}
          highlighted={selectedSource !== 'all'}
          options={SOURCE_FILTER_OPTIONS.map((o) => ({ id: o.id, label: o.label }))}
          title="Фильтр по источнику"
          ariaLabel="Закрыть меню источников"
          onOpen={() => {
            if (isSortDropdownOpen) sortDropdownRef?.close();
            if (isGenreDropdownOpen) genreDropdownRef?.close();
          }}
        >
          {#snippet icon()}
            <HardDrive size={14} class="text-[#94a3b8]" />
          {/snippet}
        </BigPicturePopoverDropdown>

        {#if availableGenres.length > 0}
          <BigPicturePopoverDropdown
            bind:this={genreDropdownRef}
            bind:isOpen={isGenreDropdownOpen}
            bind:selectedId={selectedGenre}
            label={selectedGenre === 'all' ? 'Все жанры' : selectedGenre}
            highlighted={selectedGenre !== 'all'}
            options={genreOptions}
            title="Фильтр по жанру"
            ariaLabel="Закрыть меню жанров"
            onOpen={() => {
              if (isSourceDropdownOpen) sourceDropdownRef?.close();
              if (isSortDropdownOpen) sortDropdownRef?.close();
            }}
          >
            {#snippet icon()}
              <Layers size={14} class="text-[#94a3b8]" />
            {/snippet}
          </BigPicturePopoverDropdown>
        {/if}

        <BigPicturePopoverDropdown
          bind:this={sortDropdownRef}
          bind:isOpen={isSortDropdownOpen}
          bind:selectedId={selectedSort}
          label={getSortLabel(selectedSort)}
          options={SORT_OPTIONS}
          title="Сортировка"
          ariaLabel="Закрыть меню сортировки"
          onOpen={() => {
            if (isSourceDropdownOpen) sourceDropdownRef?.close();
            if (isGenreDropdownOpen) genreDropdownRef?.close();
          }}
        >
          {#snippet icon()}
            <ArrowsDownUp size={14} class="text-[#94a3b8]" />
          {/snippet}
        </BigPicturePopoverDropdown>
      {/if}
    </div>
  </div>

  {#if activeFilter === 'catalog'}
    <BigPictureLibraryCatalog
      games={unifiedCatalogList}
      {favorites}
      {downloadHistory}
      {activeDownloads}
      {isLoading}
      {onSelectGame}
      onFocusGame={(g) => (focusedGame = g)}
      onOpenAll={() => (activeFilter = 'all')}
    />
  {:else}
  <!-- Sub-Ribbon: Favorites Backlog Statuses (only when Избранное active) -->
  {#if activeFilter === 'favorites'}
    <div data-nav-orientation="horizontal" class="px-6 sm:px-8 py-2 flex items-center gap-2 border-b border-white/[0.06] bg-[#07080a] flex-shrink-0 overflow-x-auto no-scrollbar">
      <span class="text-[11px] font-semibold text-[#8e95a2] uppercase tracking-wider mr-1">Статус:</span>
      {#each [
        { id: 'all', label: 'Все', count: favCounts.all },
        { id: 'planned', label: 'В планах', count: favCounts.planned },
        { id: 'playing', label: 'Прохожу', count: favCounts.playing },
        { id: 'completed', label: 'Прошёл', count: favCounts.completed }
      ] as st}
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="px-3 h-7 rounded-none text-xs font-medium transition-colors cursor-pointer flex items-center gap-1.5 whitespace-nowrap {favoriteStatusTab === st.id
            ? 'bg-white text-[#07080a]'
            : 'bg-white/[0.04] text-[#8e95a2] hover:text-white hover:bg-white/[0.08]'}"
          onclick={() => {
            sound.playFocus();
            favoriteStatusTab = st.id as FavoriteStatusTab;
          }}
        >
          <span>{st.label}</span>
          <span data-row-muted class="font-mono text-[11px] text-[#94a3b8] tabular-nums">{st.count}</span>
        </button>
      {/each}
    </div>
  {/if}

  <!-- Virtualized 10-foot Posters Grid -->
  <div
    bind:this={scrollContainer}
    onscroll={handleScroll}
    class="flex-1 overflow-y-auto px-6 sm:px-8 py-6 relative focus:outline-none"
  >
    {#if (isLoading || (activeFilter === 'favorites' && isLoadingFavorites)) && filteredGames.length === 0}
      <div class="h-64 flex flex-col items-center justify-center text-center space-y-3 text-[#94a3b8]">
        <div class="w-8 h-8 rounded-full border-2 border-accent border-t-transparent animate-spin"></div>
        <p class="text-sm font-medium text-white">Загрузка библиотеки...</p>
      </div>
    {:else if filteredGames.length === 0}
      <div class="h-80 flex flex-col items-center justify-center text-center space-y-4 text-[#94a3b8]">
        <Gamepad2 size={42} weight="duotone" class="text-white/25" />
        <div class="space-y-1">
          <p class="text-base font-bold text-white">
            {activeFilter === 'favorites' ? 'В этой категории избранного пусто' : 'Игры не найдены'}
          </p>
          <p class="text-xs text-[#8e95a2] max-w-sm">
            {searchQuery
              ? `По запросу «${searchQuery}» ничего не найдено`
              : activeFilter === 'favorites'
                ? 'Добавляйте игры из меню опций игры'
                : 'Попробуйте изменить активный фильтр или источник'}
          </p>
        </div>
        {#if searchQuery || selectedSource !== 'all' || selectedGenre !== 'all' || activeFilter !== 'all'}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-5 h-9 rounded-none bg-white/[0.10] hover:bg-white/[0.16] border border-white/[0.08] text-white text-xs font-semibold uppercase tracking-[0.06em] transition-colors cursor-pointer"
            onclick={() => {
              sound.playSelect();
              searchQuery = '';
              selectedSource = 'all';
              selectedGenre = 'all';
              activeFilter = 'all';
              favoriteStatusTab = 'all';
            }}
          >
            Сбросить все фильтры
          </button>
        {/if}
      </div>
    {:else}
      <div class="relative w-full py-3 px-2 -mx-2" style="height: {totalGridHeight + 24}px;">
        <div
          class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-4 w-full"
          style="transform: translateY({offsetY}px); will-change: transform;"
        >
          {#each visibleGames as game, idx (game.id || game.rawName || idx)}
            {@const absIndex = startIndex + idx}
            {@const gameKey = String(game.id || game.rawName || absIndex)}
            {@const isDownloading = (activeDownloads || []).some((d) => d && d.gameId === game.id && d.status === 'downloading')}
            <BigPictureGameCard
              {game}
              gridIndex={absIndex}
              {isDownloading}
              showFavoriteStatus={activeFilter === 'favorites'}
              isFailed={!!imageFailedMap[gameKey]}
              onMeasure={idx === 0 ? measureCard : undefined}
              onFocus={(g) => (focusedGame = g)}
              onImageFailed={(k) => {
                imageFailedMap[k] = true;
              }}
              onSelect={onSelectGame}
            />
          {/each}
        </div>
      </div>
    {/if}
  </div>
  {/if}
</div>

<!-- Flat SteamOS Library Quick Action Sheet -->
{#if isActionSheetOpen && focusedGame}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-6 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeActionSheet();
    }}
  >
    <div
      data-nav-orientation="vertical"
      class="w-full max-w-sm rounded-none bg-[#0d1117] border border-white/10 py-0 bp-modal-panel"
    >
      <div class="flex items-center justify-between px-5 py-3.5 border-b border-white/[0.06]">
        <span class="text-sm font-semibold text-white truncate">{getDisplayTitle(focusedGame) || focusedGame?.rawName || 'Игра'}</span>
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={closeActionSheet}
          class="w-8 h-8 rounded-none text-[#8e95a2] hover:text-white flex items-center justify-center cursor-pointer"
        >
          <X size={16} />
        </button>
      </div>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          const g = focusedGame;
          closeActionSheet();
          onSelectGame(g);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        <Gamepad2 size={17} class="text-[#94a3b8]" />
        <span>Открыть страницу</span>
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          const g = focusedGame;
          closeActionSheet();
          void handlePrimaryAction(g);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        {#if focusedInstalledPath}
          <Play size={17} weight="fill" class="text-accent" />
          <span>Играть</span>
        {:else}
          <DownloadSimple size={17} class="text-accent" />
          <span>Установить</span>
        {/if}
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          const g = focusedGame;
          closeActionSheet();
          void toggleFavorite(g);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        <Star size={17} weight={focusedIsFavorite ? 'fill' : 'regular'} class={focusedIsFavorite ? 'text-accent' : 'text-[#94a3b8]'} />
        <span>{focusedIsFavorite ? 'Убрать из избранного' : 'В избранное'}</span>
      </button>

      {#if focusedInstalledPath}
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={() => {
            const id = Number(focusedGame?.id || 0);
            closeActionSheet();
            if (id > 0) void OpenGameFolder(id);
          }}
          class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
        >
          <FolderOpen size={17} class="text-[#94a3b8]" />
          <span>Открыть папку</span>
        </button>
      {/if}
    </div>
  </div>
{/if}
