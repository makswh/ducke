<script module lang="ts">
  export type LibraryFilterType = 'all' | 'favorites' | 'ftp' | 'torrent' | 'downloading' | 'has_steam';
  export type FavoriteStatusTab = 'all' | 'planned' | 'playing' | 'completed';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import {
    MagnifyingGlass as Search,
    GameController as Gamepad2,
    HardDrive,
    X,
    ArrowsDownUp,
    SquaresFour as Layers,
    BookmarkSimple
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { GetFavorites } from '../../../../wailsjs/go/main/App';
  import { EventsOn } from '../../../../wailsjs/runtime/runtime';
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

  type SortType = 'added_desc' | 'updated_desc' | 'date_desc' | 'rating_desc' | 'popular_desc' | 'name' | 'size_desc';

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    hasFtpServers = false,
    hasTorrentSources = false,
    activeDownloads = [] as any[],
    isLoading = false,
    searchQuery = $bindable(''),
    initialFilter = 'all' as LibraryFilterType,
    onSelectGame = (() => {}) as (game: any) => void,
    onOpenSearch = (() => {}) as () => void
  }: {
    games?: any[];
    torrentGames?: any[];
    hasFtpServers?: boolean;
    hasTorrentSources?: boolean;
    activeDownloads?: any[];
    isLoading?: boolean;
    searchQuery?: string;
    initialFilter?: LibraryFilterType;
    onSelectGame?: (game: any) => void;
    onOpenSearch?: () => void;
  } = $props();

  let activeFilter = $state<LibraryFilterType>('all');
  let favoriteStatusTab = $state<FavoriteStatusTab>('all');
  let selectedSort = $state<SortType>('added_desc');
  let selectedSource = $state<SourceFilterType>('all');
  let selectedGenre = $state<string>('all');

  let isSortDropdownOpen = $state<boolean>(false);
  let isSourceDropdownOpen = $state<boolean>(false);

  let favorites = $state<any[]>([]);
  let isLoadingFavorites = $state<boolean>(false);
  let isMounted = true;

  // Sync external filter requests from HomeShelves / Shell
  let lastInitialFilter: LibraryFilterType = 'all';
  $effect(() => {
    if (initialFilter && initialFilter !== lastInitialFilter) {
      lastInitialFilter = initialFilter;
      activeFilter = initialFilter;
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

  let catalogIndex = $derived.by(() => buildCatalogIndex(games, torrentGames));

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
    const pq = prepareSearchQuery(debouncedSearchQuery);
    const relevanceScores = pq ? new Map<number, number>() : null;
    const selGenre = selectedGenre !== 'all' ? selectedGenre.toLowerCase() : null;
    const filter = activeFilter;
    const favTab = favoriteStatusTab;
    const activeIds = filter === 'downloading' ? new Set((activeDownloads || []).map((d) => d && d.gameId)) : null;

    const result = baseListForFilter.filter((g) => {
      if (!matchesSourceFilter(g, selectedSource)) return false;

      if (filter === 'favorites') {
        if (favTab !== 'all' && (g.favoriteStatus || 'planned') !== favTab) return false;
      } else if (filter === 'downloading') {
        if (!activeIds || !activeIds.has(g.id)) return false;
      } else if (filter === 'has_steam') {
        if (!g._hasSteam) return false;
      } else if (filter === 'ftp') {
        if (!matchesSourceFilter(g, 'ftp') && !matchesSourceFilter(g, 'ddl')) return false;
      } else if (filter === 'torrent') {
        if (!matchesSourceFilter(g, 'torrent')) return false;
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

  const GAP = 24;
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
  let estimatedCardHeight = $derived(Math.round(cardWidth * 1.5 + 56));
  let cardHeight = $derived(measuredCardHeight > 0 ? measuredCardHeight : estimatedCardHeight);
  let rowTotalHeight = $derived(cardHeight + GAP);

  let totalItems = $derived(filteredGames.length);
  let totalRows = $derived(Math.ceil(totalItems / columnCount));
  let totalGridHeight = $derived(totalRows > 0 ? totalRows * rowTotalHeight - GAP : 0);

  let startRow = $derived.by(() => {
    if (totalRows === 0) return 0;
    return Math.max(0, Math.floor(scrollTop / rowTotalHeight) - OVERSCAN_ROWS);
  });

  let endRow = $derived.by(() => {
    if (totalRows === 0) return 0;
    const r = Math.ceil((scrollTop + containerHeight) / rowTotalHeight);
    return Math.min(Math.max(0, totalRows - 1), r + OVERSCAN_ROWS);
  });

  let startIndex = $derived(startRow * columnCount);
  let endIndex = $derived(Math.min(totalItems, (endRow + 1) * columnCount));
  let visibleGames = $derived(filteredGames.slice(startIndex, endIndex));
  let offsetY = $derived(startRow * rowTotalHeight);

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
  let imageFailedMap = $state<Record<string, boolean>>({});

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
      }
    };

    const handleGamepadDir = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      const dir = e.detail?.dir as 'UP' | 'DOWN' | 'LEFT' | 'RIGHT' | undefined;
      if (dir && handleDirectionalMove(dir)) {
        e.preventDefault();
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (gamepad.isModalActive()) return;
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;

      const map: Record<string, 'UP' | 'DOWN' | 'LEFT' | 'RIGHT'> = {
        ArrowUp: 'UP',
        ArrowDown: 'DOWN',
        ArrowLeft: 'LEFT',
        ArrowRight: 'RIGHT'
      };
      const dir = map[e.key];
      if (dir && handleDirectionalMove(dir)) {
        e.preventDefault();
      } else if (e.key === 'PageDown' && scrollContainer) {
        const currentFirst = startIndex + columnCount;
        const nextRowStart = Math.min(totalItems - 1, currentFirst + columnCount * 2);
        moveGridFocusToIndex(nextRowStart);
        e.preventDefault();
      } else if (e.key === 'PageUp' && scrollContainer) {
        const prevRowStart = Math.max(0, startIndex - columnCount * 2);
        moveGridFocusToIndex(prevRowStart);
        e.preventDefault();
      }
    };

    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:modal-close', handleModalClose);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('keydown', handleKeyDown);

    setTimeout(() => gamepad.retryFocusZone('grid'), 120);

    return () => {
      isMounted = false;
      if (debounceTimer) clearTimeout(debounceTimer);
      if (typeof unsubFav === 'function') unsubFav();
      if (typeof unsubEnriched === 'function') unsubEnriched();
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:modal-close', handleModalClose);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('keydown', handleKeyDown);
    };
  });
</script>

<div data-nav-zone="grid" class="flex-1 flex flex-col h-full overflow-hidden bg-[#07080a] text-white select-none relative">
  <!-- Top Controls Ribbon -->
  <div class="px-8 pt-5 pb-3 flex flex-wrap items-center justify-between gap-3 flex-shrink-0 z-10 border-b border-white/[0.04]">
    <div class="flex items-center gap-1.5 flex-wrap">
      <button
        data-nav-item
        type="button"
        class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer {activeFilter === 'all' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => {
          sound.playFocus();
          activeFilter = 'all';
        }}
      >
        Все игры <span class="font-mono opacity-65 ml-1">{unifiedCatalogList.length}</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer flex items-center gap-1.5 {activeFilter === 'favorites' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => {
          sound.playFocus();
          activeFilter = 'favorites';
        }}
      >
        <BookmarkSimple size={14} weight={activeFilter === 'favorites' ? 'fill' : 'regular'} class={activeFilter === 'favorites' ? 'text-amber-400' : ''} />
        <span>Избранное</span>
        {#if favCounts.all > 0}
          <span class="font-mono opacity-75">{favCounts.all}</span>
        {/if}
      </button>

      {#if hasFtpServers}
        <button
          data-nav-item
          type="button"
          class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer {activeFilter === 'ftp' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
          onclick={() => {
            sound.playFocus();
            activeFilter = 'ftp';
          }}
        >
          Каталог FTP
        </button>
      {/if}

      {#if hasTorrentSources}
        <button
          data-nav-item
          type="button"
          class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer {activeFilter === 'torrent' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
          onclick={() => {
            sound.playFocus();
            activeFilter = 'torrent';
          }}
        >
          Торренты
        </button>
      {/if}

      <button
        data-nav-item
        type="button"
        class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer flex items-center gap-1.5 {activeFilter === 'downloading' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => {
          sound.playFocus();
          activeFilter = 'downloading';
        }}
      >
        <span>В загрузках</span>
        {#if (activeDownloads || []).length > 0}
          <span class="font-mono text-sky-400 font-bold">{(activeDownloads || []).length}</span>
        {/if}
      </button>

      <button
        data-nav-item
        type="button"
        class="px-3.5 py-2 rounded-[10px] text-xs font-bold transition-colors cursor-pointer {activeFilter === 'has_steam' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => {
          sound.playFocus();
          activeFilter = 'has_steam';
        }}
      >
        Steam данные
      </button>
    </div>

    <!-- Right Controls: Active Search + Source + Sort -->
    <div class="flex items-center gap-2.5">
      {#if searchQuery}
        <div class="flex items-center gap-2 px-3 py-1.5 rounded-[10px] bg-white/[0.06] text-white text-xs">
          <span>Поиск: «{searchQuery}»</span>
          <button
            data-nav-item
            type="button"
            class="hover:text-white text-[#8e95a2] cursor-pointer"
            onclick={() => (searchQuery = '')}
            title="Сбросить поиск"
          >
            <X size={14} />
          </button>
        </div>
      {:else}
        <button
          data-nav-item
          type="button"
          class="h-9 px-3 rounded-[10px] bg-white/[0.05] hover:bg-white/[0.09] text-[#cbd5e1] hover:text-white flex items-center gap-2 text-xs font-medium cursor-pointer transition-colors"
          onclick={onOpenSearch}
          title="Поиск [X]"
        >
          <Search size={14} class="text-sky-400" />
          <span class="hidden md:inline">Поиск</span>
        </button>
      {/if}

      {#if activeFilter !== 'ftp' && activeFilter !== 'torrent'}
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
          }}
        >
          {#snippet icon()}
            <HardDrive size={14} class="text-sky-400" />
          {/snippet}
        </BigPicturePopoverDropdown>
      {/if}

      <BigPicturePopoverDropdown
        bind:this={sortDropdownRef}
        bind:isOpen={isSortDropdownOpen}
        bind:selectedId={selectedSort}
        label={getSortLabel(selectedSort)}
        options={SORT_OPTIONS}
        title="Сортировка [Y]"
        ariaLabel="Закрыть меню сортировки"
        onOpen={() => {
          if (isSourceDropdownOpen) sourceDropdownRef?.close();
        }}
      >
        {#snippet icon()}
          <ArrowsDownUp size={14} class="text-sky-400" />
        {/snippet}
      </BigPicturePopoverDropdown>
    </div>
  </div>

  <!-- Sub-Ribbon: Favorites Backlog Statuses (only when Избранное active) -->
  {#if activeFilter === 'favorites'}
    <div class="px-8 py-2 flex items-center gap-2 border-b border-white/[0.04] bg-[#07080a] flex-shrink-0">
      <span class="text-[11px] font-bold text-[#64748b] uppercase tracking-wider mr-1">Статус:</span>
      {#each [
        { id: 'all', label: 'Все', count: favCounts.all, cls: 'text-white' },
        { id: 'planned', label: 'В планах', count: favCounts.planned, cls: 'text-amber-400' },
        { id: 'playing', label: 'Прохожу', count: favCounts.playing, cls: 'text-sky-400' },
        { id: 'completed', label: 'Прошел', count: favCounts.completed, cls: 'text-emerald-400' }
      ] as st}
        <button
          data-nav-item
          type="button"
          class="px-3 py-1 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer flex items-center gap-1.5 {favoriteStatusTab === st.id
            ? 'bg-white/[0.12] text-white'
            : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => {
            sound.playFocus();
            favoriteStatusTab = st.id as FavoriteStatusTab;
          }}
        >
          <span>{st.label}</span>
          <span class="font-mono text-[11px] {st.cls}">{st.count}</span>
        </button>
      {/each}
    </div>
  {/if}

  <!-- Genres Strip -->
  {#if availableGenres.length > 0}
    <div class="px-8 py-2 flex items-center gap-2 overflow-x-auto no-scrollbar border-b border-white/[0.04] bg-[#07080a] flex-shrink-0">
      <span class="text-[11px] font-bold text-[#64748b] uppercase tracking-wider mr-1 flex items-center gap-1 flex-shrink-0">
        <Layers class="w-3.5 h-3.5" />
        Жанр:
      </span>
      <button
        data-nav-item
        type="button"
        class="px-3 py-1.5 rounded-[10px] text-xs font-semibold whitespace-nowrap transition-colors cursor-pointer flex-shrink-0 {selectedGenre === 'all' ? 'bg-white/[0.12] text-white font-bold' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
        onclick={() => {
          sound.playFocus();
          selectedGenre = 'all';
        }}
      >
        Все ({baseListForFilter.length})
      </button>
      {#each availableGenres as item}
        <button
          data-nav-item
          type="button"
          class="px-3 py-1.5 rounded-[10px] text-xs font-semibold whitespace-nowrap transition-colors cursor-pointer flex-shrink-0 {selectedGenre.toLowerCase() === item.name.toLowerCase() ? 'bg-white/[0.12] text-white font-bold' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => {
            sound.playFocus();
            selectedGenre = item.name;
          }}
        >
          {item.name} ({item.count})
        </button>
      {/each}
    </div>
  {/if}

  <!-- Virtualized 10-foot Posters Grid -->
  <div
    bind:this={scrollContainer}
    onscroll={handleScroll}
    class="flex-1 overflow-y-auto p-8 pt-6 relative focus:outline-none"
  >
    {#if (isLoading || (activeFilter === 'favorites' && isLoadingFavorites)) && filteredGames.length === 0}
      <div class="h-64 flex flex-col items-center justify-center text-center space-y-3 text-[#8e95a2]">
        <div class="w-10 h-10 rounded-full border border-sky-400 border-t-transparent animate-spin"></div>
        <p class="text-sm font-semibold text-white">Загрузка библиотеки...</p>
      </div>
    {:else if filteredGames.length === 0}
      <div class="h-80 flex flex-col items-center justify-center text-center space-y-4 text-[#8e95a2]">
        <Gamepad2 size={42} weight="duotone" class="text-white/25" />
        <div class="space-y-1">
          <p class="text-base font-bold text-white">
            {activeFilter === 'favorites' ? 'В этой категории избранного пусто' : 'Игры не найдены'}
          </p>
          <p class="text-xs text-[#64748b] max-w-sm">
            {searchQuery
              ? `По запросу «${searchQuery}» ничего не найдено`
              : activeFilter === 'favorites'
                ? 'Добавляйте игры кнопкой «Y» или из меню опций игры'
                : 'Попробуйте изменить активный фильтр или источник'}
          </p>
        </div>
        {#if searchQuery || selectedSource !== 'all' || selectedGenre !== 'all' || activeFilter !== 'all'}
          <button
            data-nav-item
            type="button"
            class="px-5 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 text-white text-xs font-semibold transition-colors cursor-pointer"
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
      <div class="relative w-full" style="height: {totalGridHeight}px;">
        <div
          class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-6 w-full"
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
</div>
