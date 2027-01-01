<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import {
    HardDrive,
    MagnifyingGlass,
    Sliders,
    ArrowsDownUp,
    CaretDown,
    X,
    SquaresFour as Layers,
    ArrowDown
  } from 'phosphor-svelte';
  import type { GameEntity } from '../types/game';
  import { getDisplayTitle } from '../utils/titleUtils';
  import { getGameAddedTime, getGameUpdatedTime } from '../utils/dateUtils';
  import { downloadsStore } from '../stores/downloads.svelte';

  export interface SortOptionItem {
    id: string;
    label: string;
  }

  export interface StatusOptionItem {
    id: string;
    label: string;
    count?: number;
  }

  let {
    title = 'Библиотека',
    games = [] as GameEntity[],
    selectedGameId = $bindable<number | null>(null),
    onSelectGame = (game: GameEntity) => {},
    searchQuery = $bindable<string>(''),
    searchPlaceholder = 'Поиск по названию, тегам...',
    selectedSort = $bindable<string>('added_desc'),
    sortOptions = [
      { id: 'added_desc', label: 'По дате добавления' },
      { id: 'updated_desc', label: 'По дате обновления' },
      { id: 'date_desc', label: 'По дате выхода' },
      { id: 'popular_desc', label: 'Популярные' },
      { id: 'rating_desc', label: 'Оценка Steam' },
      { id: 'name', label: 'По названию (А — Я)' },
      { id: 'size_desc', label: 'По размеру (большие)' },
      { id: 'size_asc', label: 'По размеру (легкие)' }
    ] as SortOptionItem[],
    onSortChange = (sort: string) => {},
    hasFilters = false,
    activeFilterCount = 0,
    onOpenFilters = () => {},
    statusFilterOptions = [] as StatusOptionItem[],
    selectedStatus = $bindable<string>('all'),
    onSelectStatus = (status: string) => {},
    recentGame = null as GameEntity | null,
    isLoading = false,
    loadingStatusText = '',
    totalCount = undefined as number | undefined,
    hasMore = false,
    isLoadingMore = false,
    onLoadMore = (() => {}) as () => void,
    filterPanelSnippet,
    filterChipsSnippet
  }: {
    title?: string;
    games: GameEntity[];
    selectedGameId: number | null;
    onSelectGame?: (game: GameEntity) => void;
    searchQuery?: string;
    searchPlaceholder?: string;
    selectedSort?: string;
    sortOptions?: SortOptionItem[];
    onSortChange?: (sort: string) => void;
    hasFilters?: boolean;
    activeFilterCount?: number;
    onOpenFilters?: () => void;
    statusFilterOptions?: StatusOptionItem[];
    selectedStatus?: string;
    onSelectStatus?: (status: string) => void;
    recentGame?: GameEntity | null;
    isLoading?: boolean;
    loadingStatusText?: string;
    totalCount?: number;
    hasMore?: boolean;
    isLoadingMore?: boolean;
    onLoadMore?: () => void;
    filterPanelSnippet?: Snippet;
    filterChipsSnippet?: Snippet;
  } = $props();

  let isSearchOpen = $state<boolean>(false);
  let isStatusDropdownOpen = $state<boolean>(false);
  let imageLoadFailed = $state<Record<string, boolean>>({});

  // Virtualization constants (flush zero-gap SteamOS 3 rows)
  const ITEM_HEIGHT = 60;
  const GAP = 0;
  const ITEM_SLOT = ITEM_HEIGHT + GAP;
  const HEADER_FIRST_HEIGHT = 30;
  const HEADER_HEIGHT = 34;

  interface VirtualRow {
    key: string;
    type: 'header' | 'game';
    label?: string;
    game?: GameEntity;
    top: number;
    height: number;
  }

  let listContainer = $state<HTMLDivElement | null>(null);
  let rulerTrackEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state<number>(0);
  let containerHeight = $state<number>(600);
  let scrollMarkerTop = $state<number>(0);
  let isDraggingRuler = $state<boolean>(false);

  function getSortLabel(val: string): string {
    const found = sortOptions.find((o) => o.id === val);
    return found ? found.label : val;
  }

  function formatSizeDisplay(game: GameEntity | null): string {
    if (!game) return '';
    if (game.sizeBytes && game.sizeBytes > 0) {
      const gb = game.sizeBytes / (1024 * 1024 * 1024);
      if (gb >= 1) return `${gb.toFixed(1)} GB`;
      const mb = game.sizeBytes / (1024 * 1024);
      return `${mb.toFixed(0)} MB`;
    }
    if (game.sizeDisplay && game.sizeDisplay.trim() !== '' && game.sizeDisplay.toLowerCase() !== 'unknown') {
      return game.sizeDisplay.replace(/(\d+(?:\.\d+)?)\s*([A-Za-zА-Яа-я]+)/, '$1 $2');
    }
    return '';
  }

  function getGameDownloadProgress(gameId: number) {
    const realDl = downloadsStore.safeActiveDownloads.find((d) => d.gameId === gameId);
    if (realDl) return { isDownloading: true, percent: realDl.progressPercent, status: realDl.status };
    return null;
  }

  function getStatusLabel(status?: string): string {
    if (status === 'playing') return 'Прохожу';
    if (status === 'completed') return 'Прошел';
    if (status === 'planned') return 'В планах';
    return '';
  }

  function getGameSubtitle(game: GameEntity): string {
    const statusLabel = getStatusLabel(game.favoriteStatus);
    const genre = (game.isCollection ? 'Сборник' : (game.genres && game.genres.length > 0 ? game.genres[0] : '')).trim();
    let year = '';
    if (game.releaseDate) {
      const ym = game.releaseDate.match(/\b(19\d\d|20\d\d)\b/);
      if (ym) year = ym[1];
    }
    const parts = [statusLabel, genre, year].filter(Boolean);
    return parts.join(' • ');
  }

  function updateScrollPosition() {
    if (!listContainer) return;
    scrollTop = listContainer.scrollTop;
    const scrollHeight = listContainer.scrollHeight;
    const clientHeight = listContainer.clientHeight;
    const maxScrollDist = scrollHeight - clientHeight;
    const trackHeight = rulerTrackEl?.clientHeight || Math.max(100, (containerHeight > 50 ? containerHeight : 600) - 48);
    const effectiveTrack = Math.max(1, trackHeight - 8);
    if (maxScrollDist > 0) {
      scrollMarkerTop = Math.max(0, Math.min(effectiveTrack, (scrollTop / maxScrollDist) * effectiveTrack));
    } else {
      scrollMarkerTop = 0;
    }
  }

  function handleScroll() {
    if (!listContainer) return;
    updateScrollPosition();
    if (hasMore && !isLoadingMore && totalListHeight > 0) {
      if (scrollTop + containerHeight >= totalListHeight - 900) {
        onLoadMore();
      }
    }
  }

  function handleRulerScrollTo(clientY: number) {
    if (!rulerTrackEl || !listContainer) return;
    const rect = rulerTrackEl.getBoundingClientRect();
    const effectiveTrack = Math.max(1, rect.height - 8);
    const offsetY = Math.max(0, Math.min(effectiveTrack, clientY - rect.top));
    const ratio = offsetY / effectiveTrack;
    const maxScrollDist = listContainer.scrollHeight - listContainer.clientHeight;
    if (maxScrollDist > 0) {
      listContainer.scrollTop = ratio * maxScrollDist;
      updateScrollPosition();
    }
  }

  function handleRulerWheel(e: WheelEvent) {
    if (!listContainer) return;
    listContainer.scrollTop += e.deltaY;
  }

  function handleRulerPointerDown(e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    isDraggingRuler = true;

    const target = e.currentTarget as HTMLElement;
    try {
      target.setPointerCapture(e.pointerId);
    } catch {}

    handleRulerScrollTo(e.clientY);

    const onPointerMove = (moveEvent: PointerEvent) => {
      if (!isDraggingRuler) return;
      moveEvent.preventDefault();
      handleRulerScrollTo(moveEvent.clientY);
    };

    const onPointerUp = (upEvent: PointerEvent) => {
      isDraggingRuler = false;
      try {
        target.releasePointerCapture(upEvent.pointerId);
      } catch {}
      window.removeEventListener('pointermove', onPointerMove);
      window.removeEventListener('pointerup', onPointerUp);
    };

    window.addEventListener('pointermove', onPointerMove);
    window.addEventListener('pointerup', onPointerUp);
  }

  // Precomputed coordinates for virtualized rows
  let virtualItems = $derived.by<VirtualRow[]>(() => {
    if (games.length === 0) return [];

    const rows: VirtualRow[] = [];
    let currentTop = 0;

    const isDateSort = selectedSort === 'added_desc' || selectedSort === 'updated_desc';

    if (!isDateSort) {
      for (let i = 0; i < games.length; i++) {
        const g = games[i];
        rows.push({
          key: `game-${g.id}`,
          type: 'game',
          game: g,
          top: currentTop,
          height: ITEM_HEIGHT
        });
        currentTop += ITEM_SLOT;
      }
      return rows;
    }

    const now = Date.now();
    const oneDay = 24 * 60 * 60 * 1000;
    const sevenDays = 7 * oneDay;
    const clockSkewAllowance = -12 * 60 * 60 * 1000;

    const todayList: GameEntity[] = [];
    const thisWeekList: GameEntity[] = [];
    const earlierList: GameEntity[] = [];

    for (const g of games) {
      const t = selectedSort === 'updated_desc' ? getGameUpdatedTime(g) : getGameAddedTime(g);
      if (t > 1e11) {
        const diff = now - t;
        if (diff >= clockSkewAllowance && diff < oneDay) {
          todayList.push(g);
          continue;
        } else if (diff >= oneDay && diff < sevenDays) {
          thisWeekList.push(g);
          continue;
        }
      }
      earlierList.push(g);
    }

    let isFirstGroup = true;

    if (todayList.length > 0) {
      const hHeight = isFirstGroup ? HEADER_FIRST_HEIGHT : HEADER_HEIGHT;
      rows.push({
        key: 'header-today',
        type: 'header',
        label: 'Сегодня',
        top: currentTop,
        height: hHeight
      });
      currentTop += hHeight;
      isFirstGroup = false;

      for (const g of todayList) {
        rows.push({
          key: `game-${g.id}`,
          type: 'game',
          game: g,
          top: currentTop,
          height: ITEM_HEIGHT
        });
        currentTop += ITEM_SLOT;
      }
    }

    if (thisWeekList.length > 0) {
      const hHeight = isFirstGroup ? HEADER_FIRST_HEIGHT : HEADER_HEIGHT;
      rows.push({
        key: 'header-thisweek',
        type: 'header',
        label: 'На этой неделе',
        top: currentTop,
        height: hHeight
      });
      currentTop += hHeight;
      isFirstGroup = false;

      for (const g of thisWeekList) {
        rows.push({
          key: `game-${g.id}`,
          type: 'game',
          game: g,
          top: currentTop,
          height: ITEM_HEIGHT
        });
        currentTop += ITEM_SLOT;
      }
    }

    if (earlierList.length > 0) {
      if (todayList.length > 0 || thisWeekList.length > 0) {
        const hHeight = isFirstGroup ? HEADER_FIRST_HEIGHT : HEADER_HEIGHT;
        rows.push({
          key: 'header-earlier',
          type: 'header',
          label: 'Раньше',
          top: currentTop,
          height: hHeight
        });
        currentTop += hHeight;
        isFirstGroup = false;
      }

      for (const g of earlierList) {
        rows.push({
          key: `game-${g.id}`,
          type: 'game',
          game: g,
          top: currentTop,
          height: ITEM_HEIGHT
        });
        currentTop += ITEM_SLOT;
      }
    }

    return rows;
  });

  let totalListHeight = $derived.by(() => {
    if (virtualItems.length === 0) return 0;
    const last = virtualItems[virtualItems.length - 1];
    return last.top + last.height + 40;
  });

  let rulerTickCount = $derived.by(() => {
    return Math.max(8, Math.floor((containerHeight - 40) / 16));
  });

  let visibleItems = $derived.by<VirtualRow[]>(() => {
    const total = virtualItems.length;
    if (total === 0) return [];

    const effectiveHeight = containerHeight > 50 ? containerHeight : 700;
    const viewportTop = Math.max(0, scrollTop - 350);
    const viewportBottom = scrollTop + effectiveHeight + 350;

    let low = 0;
    let high = total - 1;
    let startIdx = 0;

    while (low <= high) {
      const mid = (low + high) >> 1;
      const it = virtualItems[mid];
      if (it.top + it.height >= viewportTop) {
        startIdx = mid;
        high = mid - 1;
      } else {
        low = mid + 1;
      }
    }

    let endIdx = startIdx;
    while (endIdx < total && virtualItems[endIdx].top <= viewportBottom) {
      endIdx++;
    }

    const clampedStart = Math.max(0, startIdx - 2);
    const clampedEnd = Math.min(total, endIdx + 2);

    return virtualItems.slice(clampedStart, clampedEnd);
  });

  let prevSearch = $state<string>('');
  let prevSort = $state<string>(selectedSort);
  let prevStatus = $state<string>(selectedStatus);

  // Reset scroll position only when search, sort, or status filter actually changes
  $effect(() => {
    if (searchQuery !== prevSearch || selectedSort !== prevSort || selectedStatus !== prevStatus) {
      prevSearch = searchQuery;
      prevSort = selectedSort;
      prevStatus = selectedStatus;
      if (listContainer) {
        listContainer.scrollTop = 0;
      }
    }
  });

  export function ensureGameVisible(gameId: number) {
    if (!listContainer || virtualItems.length === 0) return;
    const vItem = virtualItems.find((it) => it.type === 'game' && it.game?.id === gameId);
    if (!vItem) return;
    const itemTop = vItem.top;
    const itemBottom = itemTop + vItem.height;
    const curTop = listContainer.scrollTop;
    const curBottom = curTop + containerHeight;

    if (itemTop < curTop) {
      listContainer.scrollTop = itemTop;
    } else if (itemBottom > curBottom) {
      listContainer.scrollTop = itemBottom - containerHeight + 10;
    }
  }

  onMount(() => {
    if (!listContainer) return;
    containerHeight = listContainer.clientHeight || 600;
    updateScrollPosition();

    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.target === listContainer) {
          containerHeight = listContainer.clientHeight || 600;
        }
      }
      updateScrollPosition();
    });
    ro.observe(listContainer);
    if (rulerTrackEl) ro.observe(rulerTrackEl);

    return () => ro.disconnect();
  });
</script>

<!-- SIDEBAR: Flush SteamOS 3 Master Game List -->
<aside
  data-nav-zone="list"
  class="panel-master relative z-20 w-[356px] min-w-[356px] max-w-[356px] flex flex-col flex-shrink-0 h-full select-none bg-panel border-r border-white/[0.06] font-sans"
>
  <!-- Band 1: Title + Flush Sort Trigger -->
  <div class="h-11 flex items-stretch justify-between flex-shrink-0">
    <div class="px-4 flex items-baseline gap-2 min-w-0 flex-shrink-0 self-center">
      <span class="text-[11px] font-bold uppercase tracking-[0.12em] text-white">{title}</span>
      <span class="text-[11px] font-mono text-white/40 tabular-nums">{(totalCount !== undefined ? totalCount : games.length).toLocaleString('ru-RU')}</span>
    </div>

    <div class="h-full px-3 rounded-none bg-transparent hover:bg-white/[0.06] flex items-center gap-1.5 relative cursor-pointer transition-colors min-w-0">
      <ArrowsDownUp size={12} weight="regular" class="text-white/50 flex-shrink-0 pointer-events-none" />
      <span class="text-[11px] font-medium text-white/80 truncate max-w-[138px]">{getSortLabel(selectedSort)}</span>
      <CaretDown size={10} weight="regular" class="text-white/40 flex-shrink-0 pointer-events-none" />
      <select
        data-nav-item
        bind:value={selectedSort}
        onchange={(e) => onSortChange((e.target as HTMLSelectElement).value)}
        class="absolute inset-0 opacity-0 cursor-pointer w-full h-full"
        title="Сортировка"
      >
        {#each sortOptions as opt}
          <option value={opt.id} class="bg-panel text-white">{opt.label}</option>
        {/each}
      </select>
    </div>
  </div>

  <!-- Band 2: Edge-to-Edge Search + Flush Filter Square -->
  <div class="h-10 flex items-stretch flex-shrink-0 border-b border-white/[0.06] bg-canvas/50">
    <div class="relative flex-1 flex items-center px-3.5 focus-within:bg-white/[0.04] transition-colors">
      <MagnifyingGlass size={14} weight="regular" class="text-white/45 mr-2 flex-shrink-0 pointer-events-none" />
      <input
        type="text"
        data-nav-item
        data-nav-search
        bind:value={searchQuery}
        placeholder={searchPlaceholder}
        class="w-full bg-transparent text-white placeholder-white/30 text-xs font-normal focus:outline-none"
      />
      {#if searchQuery}
        <button
          type="button"
          class="w-6 h-6 rounded-none flex items-center justify-center text-white/45 hover:text-white hover:bg-white/10 cursor-pointer transition-colors flex-shrink-0"
          onclick={() => (searchQuery = '')}
          title="Очистить поиск"
        >
          <X size={12} weight="regular" />
        </button>
      {/if}
    </div>

    {#if hasFilters}
      <button
        type="button"
        data-nav-item
        data-nav-filter
        onclick={onOpenFilters}
        class="w-11 flex-shrink-0 rounded-none flex items-center justify-center gap-1 relative transition-colors cursor-pointer {activeFilterCount > 0 ? 'bg-white text-canvas font-semibold' : 'bg-transparent text-white/55 hover:text-white hover:bg-white/[0.06]'}"
        title="Фильтры"
      >
        <Sliders size={14} weight="regular" />
        {#if activeFilterCount > 0}
          <span class="text-[10px] font-mono font-bold leading-none">{activeFilterCount}</span>
        {/if}
      </button>
    {/if}
  </div>

  <!-- Band 3: Flush Status Filter Tabs -->
  {#if statusFilterOptions.length > 0}
    <div class="flex items-stretch flex-shrink-0 border-b border-white/[0.06] overflow-x-auto no-scrollbar">
      {#each statusFilterOptions as st}
        {@const isActiveStatus = selectedStatus === st.id}
        <button
          type="button"
          onclick={() => {
            selectedStatus = st.id;
            onSelectStatus(st.id);
          }}
          class="relative flex-1 h-9 px-2.5 rounded-none text-[11px] font-medium transition-colors cursor-pointer whitespace-nowrap flex items-center justify-center gap-1 {isActiveStatus ? 'bg-white/[0.08] text-white' : 'bg-transparent text-white/50 hover:text-white hover:bg-white/[0.03]'}"
        >
          <span>{st.label}</span>
          {#if st.count !== undefined}
            <span class="text-[10px] font-mono opacity-65 tabular-nums">{st.count}</span>
          {/if}
          {#if isActiveStatus}
            <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  <!-- Band 4: Flush «Недавно запущено» Row -->
  {#if !searchQuery && recentGame}
    {@const isRecentSelected = selectedGameId === recentGame.id}
    {@const recentDl = getGameDownloadProgress(recentGame.id)}
    {@const recentArt = recentGame.headerImage || recentGame.capsuleImage || recentGame.iconUrl}
    <div
      data-nav-item
      role="button"
      tabindex="0"
      class="group relative h-[76px] flex-shrink-0 overflow-hidden rounded-none border-b border-white/[0.06] px-3.5 pr-6 flex items-center gap-3 transition-colors duration-100 cursor-pointer select-none {isRecentSelected ? 'bg-white/[0.10]' : 'bg-white/[0.03] hover:bg-white/[0.06]'}"
      onclick={() => {
        selectedGameId = recentGame.id;
        onSelectGame(recentGame);
      }}
      onkeydown={(e) => {
        if (e.key === 'Enter') {
          selectedGameId = recentGame.id;
          onSelectGame(recentGame);
        }
      }}
    >
      <div class="w-[50px] h-[50px] squircle overflow-hidden flex-shrink-0 flex items-center justify-center bg-white/[0.04]">
        {#if recentArt && !imageLoadFailed[recentArt]}
          <img
            src={recentArt}
            alt=""
            decoding="async"
            style="filter: saturate(0.85) brightness(0.9);"
            class="w-full h-full object-cover"
            onerror={() => {
              if (recentArt) {
                imageLoadFailed[recentArt] = true;
              }
            }}
          />
        {:else}
          <div class="w-full h-full squircle bg-white/[0.04]"></div>
        {/if}
      </div>

      <div class="flex-1 min-w-0 flex flex-col justify-center gap-[2px]">
        <div class="text-[10px] font-semibold uppercase tracking-wider text-accent leading-tight">
          Недавно запущено
        </div>
        <div
          class="text-white/[0.95] font-medium break-words"
          style="display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; font-size: 13px; line-height: 1.22;"
        >
          {getDisplayTitle(recentGame)}
        </div>
        {#if getGameSubtitle(recentGame)}
          <div class="text-[11px] text-white/45 leading-tight truncate">
            {getGameSubtitle(recentGame)}
          </div>
        {/if}
      </div>

      <div class="w-[62px] min-w-[62px] flex items-center justify-end text-right flex-shrink-0 gap-1 font-mono text-[11px] tabular-nums">
        {#if recentDl && recentDl.isDownloading}
          <ArrowDown size={13} weight="regular" class="text-accent flex-shrink-0" />
          <span class="text-accent whitespace-nowrap">
            {Math.round(recentDl.percent)}%
          </span>
        {:else if formatSizeDisplay(recentGame)}
          <span class="text-white/45 whitespace-nowrap">
            {formatSizeDisplay(recentGame)}
          </span>
        {/if}
      </div>
    </div>
  {/if}

  <!-- Band 5: Optional Filter Chips Tray -->
  {#if filterChipsSnippet}
    {@render filterChipsSnippet()}
  {/if}

  <!-- Optional Offcanvas Filter Panel Slot -->
  {#if filterPanelSnippet}
    {@render filterPanelSnippet()}
  {/if}

  <!-- Master Game List Items with Tactile Ruler Gauge & Bottom Fade -->
  <div class="relative flex-1 min-h-0">
    <!-- Functional Tactile Vertical Ruler Gauge -->
    <div
      bind:this={rulerTrackEl}
      role="scrollbar"
      aria-orientation="vertical"
      aria-controls="master-game-list"
      aria-valuenow={Math.round(scrollTop)}
      aria-valuemin={0}
      aria-valuemax={listContainer ? Math.max(0, listContainer.scrollHeight - listContainer.clientHeight) : 100}
      tabindex="-1"
      onpointerdown={handleRulerPointerDown}
      onwheel={handleRulerWheel}
      class="group/ruler absolute right-0 top-2 bottom-10 w-[20px] z-30 select-none flex items-stretch justify-end pr-[2px] {isDraggingRuler ? 'cursor-grabbing' : 'cursor-pointer'}"
      title="Шкала прокрутки: нажмите или перетащите для навигации"
    >
      <div class="w-[10px] h-full flex flex-col justify-between items-end py-1 pointer-events-none">
        {#each Array(rulerTickCount) as _, i}
          {#if (i + 1) % 5 === 0}
            <div class="w-[8px] h-[1px] bg-white/[0.18] transition-colors group-hover/ruler:bg-white/[0.32]"></div>
          {:else}
            <div class="w-[4px] h-[1px] bg-white/[0.10] transition-colors group-hover/ruler:bg-white/[0.20]"></div>
          {/if}
        {/each}
      </div>

      <div
        class="absolute right-[2px] w-[12px] rounded-none pointer-events-none transition-all duration-75 {isDraggingRuler ? 'h-[4px] bg-accent' : 'h-[2px] bg-accent group-hover/ruler:h-[4px]'}"
        style="top: {scrollMarkerTop}px;"
      ></div>
    </div>

    <!-- Bottom Fade -->
    <div
      class="absolute bottom-0 left-0 right-0 h-[56px] pointer-events-none z-10"
      style="background: linear-gradient(to bottom, transparent, var(--color-panel));"
    ></div>

    <!-- Scrollable Virtual List (Flush edge-to-edge, zero horizontal padding) -->
    <div
      id="master-game-list"
      bind:this={listContainer}
      onscroll={handleScroll}
      style="scrollbar-width: none; -ms-overflow-style: none;"
      class="h-full overflow-y-auto px-0 select-none no-scrollbar"
    >
      {#if isLoading && games.length === 0}
        <div class="px-4 py-2.5 text-[10px] uppercase tracking-wider text-white/40 font-mono truncate">
          {loadingStatusText || 'Загрузка...'}
        </div>
        <div class="flex flex-col w-full pointer-events-none select-none">
          {#each Array(10) as _, i}
            {@const opacity = (Math.max(0.06, 1 - Math.pow(i / 9, 1.25) * 0.94)).toFixed(3)}
            <div
              class="h-[60px] rounded-none px-3.5 flex items-center gap-3 transition-opacity duration-300"
              style="animation-delay: {i * 60}ms; opacity: {opacity};"
            >
              <div class="w-[42px] h-[42px] squircle bg-white/[0.04]"></div>
              <div class="flex-1 space-y-1.5">
                <div class="h-2 w-16 rounded-none bg-white/[0.04]"></div>
                <div class="h-3 w-3/4 rounded-none bg-white/[0.06]"></div>
              </div>
            </div>
          {/each}
        </div>
      {:else if games.length === 0}
        <div class="p-8 text-center text-xs text-white/40 space-y-2">
          <Layers class="w-6 h-6 mx-auto text-white/30" />
          <p class="font-normal">Игр не найдено</p>
        </div>
      {:else}
        <div
          style="height: {totalListHeight}px; position: relative; width: 100%;"
          class="select-none"
        >
          {#each visibleItems as item (item.key)}
            {#if item.type === 'header'}
              <div
                style="position: absolute; top: {item.top}px; left: 0; right: 0; height: {item.height}px;"
                class="px-4 pt-2 flex items-center text-[10px] font-semibold uppercase tracking-[0.12em] text-white/40 select-none pointer-events-none"
              >
                {item.label}
              </div>
            {:else if item.game}
              {@const g = item.game}
              {@const isSelected = selectedGameId === g.id}
              {@const dl = getGameDownloadProgress(g.id)}
              <div
                style="position: absolute; top: {item.top}px; left: 0; right: 0; height: 60px;"
              >
                <div
                  data-nav-item
                  role="button"
                  tabindex="0"
                  class="group relative h-[60px] min-h-[60px] max-h-[60px] overflow-hidden rounded-none cursor-pointer transition-colors duration-100 select-none outline-none focus:outline-none focus-visible:outline-none {isSelected
                    ? 'bg-white/[0.11] text-white'
                    : 'bg-transparent hover:bg-white/[0.05]'}"
                  onclick={() => {
                    selectedGameId = g.id;
                    onSelectGame(g);
                  }}
                  onkeydown={(e) => {
                    if (e.key === 'Enter') {
                      selectedGameId = g.id;
                      onSelectGame(g);
                    }
                  }}
                >
                  <!-- Downloading Progress Layer -->
                  {#if dl && dl.isDownloading}
                    <div
                      class="absolute inset-y-0 left-0 bg-accent/[0.10] rounded-none pointer-events-none transition-all duration-300 overflow-hidden"
                      style="width: {Math.max(0, Math.min(100, dl.percent))}%;"
                    >
                      <div class="absolute right-0 top-0 bottom-0 w-[1px] bg-accent/50 pointer-events-none"></div>
                    </div>
                  {/if}

                  <!-- Card Content -->
                  <div class="relative z-10 px-3.5 pr-6 h-full flex items-center gap-3">
                    <!-- 42px Sharp Thumbnail -->
                    <div class="w-[42px] h-[42px] squircle overflow-hidden flex-shrink-0 flex items-center justify-center bg-white/[0.04]">
                      {#if g.iconUrl && !imageLoadFailed[g.iconUrl]}
                        <img
                          src={g.iconUrl}
                          alt=""
                          decoding="async"
                          style="filter: saturate(0.85) brightness(0.9);"
                          class="w-full h-full object-cover"
                          onerror={() => {
                            if (g.iconUrl) {
                              imageLoadFailed[g.iconUrl] = true;
                            }
                          }}
                        />
                      {:else if (g.headerImage || g.capsuleImage) && !imageLoadFailed[g.headerImage || g.capsuleImage || '']}
                        {@const fallbackArt = g.headerImage || g.capsuleImage || ''}
                        <img
                          src={fallbackArt}
                          alt=""
                          decoding="async"
                          style="filter: saturate(0.85) brightness(0.9);"
                          class="w-full h-full object-cover"
                          onerror={() => {
                            imageLoadFailed[fallbackArt] = true;
                          }}
                        />
                      {:else}
                        <div class="w-full h-full rounded-none bg-white/[0.03]"></div>
                      {/if}
                    </div>

                    <!-- Text Block -->
                    <div class="flex-1 min-w-0 flex flex-col justify-center gap-[2px]">
                      {#if getGameSubtitle(g)}
                        <div class="text-[11px] font-normal text-white/45 leading-tight truncate">
                          {getGameSubtitle(g)}
                        </div>
                      {/if}
                      <div
                        class="font-medium break-words {isSelected ? 'text-white' : 'text-white/90 group-hover:text-white'}"
                        style="display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; font-size: 13px; line-height: 1.22;"
                      >
                        {getDisplayTitle(g)}
                      </div>
                    </div>

                    <!-- Right Column: Tabular Size / Progress -->
                    <div class="w-[62px] min-w-[62px] max-w-[62px] flex-shrink-0 flex items-center justify-end text-right gap-1 font-mono text-[11px] tabular-nums">
                      {#if dl && dl.isDownloading}
                        <ArrowDown size={13} weight="regular" class="text-accent flex-shrink-0" />
                        <span class="text-accent whitespace-nowrap">
                          {Math.round(dl.percent)}%
                        </span>
                      {:else if formatSizeDisplay(g)}
                        <span class="whitespace-nowrap {isSelected ? 'text-white/75' : 'text-white/40'}">
                          {formatSizeDisplay(g)}
                        </span>
                      {/if}
                    </div>
                  </div>
                </div>
              </div>
            {/if}
          {/each}
        </div>
      {/if}
    </div>
  </div>
</aside>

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
