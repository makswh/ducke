<script lang="ts">
  import { onDestroy, onMount, untrack } from 'svelte';
  import {
    ArrowLeft,
    ArrowsDownUp,
    CaretDown,
    CaretRight,
    FolderSimple,
    MagnifyingGlass,
    Plus,
    Rows,
    ShieldCheck,
    SlidersHorizontal,
    SquaresFour,
    Star,
    Users,
    X
  } from 'phosphor-svelte';
  import RoomQuality from './RoomQuality.svelte';
  import CategoryIcon from './CategoryIcon.svelte';
  import {
    SHARE_CATEGORIES,
    buildCategoryOverview,
    buildSubcategoryList,
    filterAndSortCatalogShares,
    formatShareMetaSummary,
    getCategoryDef,
    normalizeShareCategory,
    type CatalogAvailability,
    type CatalogSortMode
  } from '../../utils/communityCatalog';
  import {
    formatRating,
    formatTraitLabel,
    formatVotesCount,
    pickSources,
    quality,
    type Score,
    type Snapshot
  } from '../../utils/quality';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { formatBytes } from '../../utils/communityFormat';
  import type { ShareCategory, ShareDTO } from '../../types/community';

  const VIEW_MODE_KEY = 'ducke_community_catalog_view';

  function readViewMode(): 'grid' | 'list' {
    if (typeof window === 'undefined') return 'grid';
    try {
      return window.localStorage.getItem(VIEW_MODE_KEY) === 'list' ? 'list' : 'grid';
    } catch {
      return 'grid';
    }
  }

  let {
    shares = [],
    onAddShare = (_preset?: { category?: ShareCategory; subcategory?: string }) => {},
    onSelectShare = (_s: ShareDTO) => {}
  }: {
    shares: ShareDTO[];
    onAddShare?: (preset?: { category?: ShareCategory; subcategory?: string }) => void;
    onSelectShare: (s: ShareDTO) => void;
  } = $props();

  let search = $state('');
  let combined = $state(false);
  let viewMode = $state<'grid' | 'list'>(readViewMode());
  let selectedCategory = $state<'' | ShareCategory>('');
  let selectedSubcategory = $state('');
  let availability = $state<CatalogAvailability>('all');
  let sort = $state<CatalogSortMode>('newest');
  let threshold = $state(0);
  let trait = $state('');
  let selectedTag = $state('');
  let isFilterOpen = $state(false);
  let showRoomQuality = $state(false);
  let filterWrapEl: HTMLElement | null = $state(null);

  let scores = $state<Record<string, Score>>({});
  let loadedRoom = $state('');
  let current = $state<Snapshot>();
  let failedCovers = $state<Record<string, boolean>>({});

  let room = $derived(communityStore.activeRoomId);
  let roomTitleById = $derived(new Map(communityStore.rooms.map((r) => [r.roomId, r.title])));
  let casesCount = $derived(
    current?.Items?.filter(
      (i) => i.Kind === 'report' || i.Kind === 'appeal' || i.Kind === 'audit'
    ).length ?? 0
  );
  let list = $derived(
    combined && communityStore.publications.length ? communityStore.publications : shares
  );

  const SORT_LABELS: Record<CatalogSortMode, string> = {
    newest: 'Новые',
    seeders: 'Сидеры',
    size: 'Размер',
    title: 'Имя',
    quality: 'Качество',
    count: 'Оценки'
  };

  const AVAILABILITY_OPTIONS: { id: CatalogAvailability; label: string }[] = [
    { id: 'all', label: 'Все' },
    { id: 'online', label: 'Сидеры' },
    { id: 'downloaded', label: 'Скачано' },
    { id: 'mine', label: 'Мои' }
  ];

  const AVAILABILITY_CHIP_LABELS: Record<Exclude<CatalogAvailability, 'all'>, string> = {
    online: 'С сидерами',
    downloaded: 'Скачано',
    mine: 'Мои'
  };

  const RATING_OPTIONS = [
    { value: 0, label: 'Любая' },
    { value: 3, label: '3+' },
    { value: 4, label: '4+' },
    { value: 4.5, label: '4.5+' },
    { value: 5, label: '5' }
  ];

  function setViewMode(next: 'grid' | 'list') {
    viewMode = next;
    try {
      window.localStorage.setItem(VIEW_MODE_KEY, next);
    } catch {}
  }

  function handleDocMouseDown(e: MouseEvent) {
    if (!isFilterOpen || !filterWrapEl) return;
    if (!filterWrapEl.contains(e.target as Node)) {
      isFilterOpen = false;
    }
  }

  function handleDocKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape' && isFilterOpen) {
      e.stopPropagation();
      isFilterOpen = false;
    }
  }

  onMount(() => {
    document.addEventListener('mousedown', handleDocMouseDown);
    document.addEventListener('keydown', handleDocKeyDown);
  });

  onDestroy(() => {
    document.removeEventListener('mousedown', handleDocMouseDown);
    document.removeEventListener('keydown', handleDocKeyDown);
  });

  $effect(() => {
    const active = room;
    const ids = [...new Set([active, ...list.map((s) => s.roomId)])].filter(Boolean);
    communityStore.qualityRevision;
    let live = true;
    Promise.all(ids.map((id) => quality(id).catch(() => undefined))).then((results) => {
      if (!live) return;
      current = results[ids.indexOf(active)];
      loadedRoom = active;
      scores = Object.assign({}, ...results.map((v) => v?.Scores));
    });
    return () => {
      live = false;
    };
  });

  let categoryOverview = $derived(buildCategoryOverview(list));
  let activeCategoryDef = $derived(selectedCategory ? getCategoryDef(selectedCategory) : null);

  let categoryCounts = $derived.by(() => {
    const counts = new Map<ShareCategory, number>();
    for (const s of list) {
      const cat = normalizeShareCategory(s.category, s.steamAppId);
      counts.set(cat, (counts.get(cat) ?? 0) + 1);
    }
    return counts;
  });

  let switcherCategories = $derived(
    SHARE_CATEGORIES.filter((c) => (categoryCounts.get(c.id) ?? 0) > 0 || selectedCategory === c.id)
  );

  let activeSubcategories = $derived(
    selectedCategory ? buildSubcategoryList(list, selectedCategory) : []
  );

  let allTags = $derived.by(() => {
    const set = new Set<string>();
    for (const s of list) {
      if (selectedCategory && normalizeShareCategory(s.category, s.steamAppId) !== selectedCategory) {
        continue;
      }
      for (const t of s.tags || []) set.add(t);
    }
    return Array.from(set).sort();
  });

  let activePopoverFilterCount = $derived(
    (availability !== 'all' ? 1 : 0) +
      (combined ? 1 : 0) +
      (threshold > 0 ? 1 : 0) +
      (trait ? 1 : 0) +
      (selectedTag ? 1 : 0)
  );

  let isRootCategoryList = $derived(
    selectedCategory === '' && !search.trim() && activePopoverFilterCount === 0
  );

  let hasActiveFilters = $derived(
    Boolean(search.trim() || selectedCategory || selectedSubcategory || activePopoverFilterCount > 0)
  );

  let filtered = $derived(
    filterAndSortCatalogShares({
      shares: list,
      scores,
      category: selectedCategory,
      subcategory: selectedSubcategory,
      availability,
      selectedTag,
      search,
      sort,
      threshold,
      trait,
      qualityPicker: pickSources
    })
  );

  let gridLayout = $derived.by(() => {
    if (selectedCategory === 'video' || selectedCategory === 'books') {
      return {
        gridClass: 'grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5 gap-x-4 gap-y-5',
        aspectClass: 'aspect-[2/3]',
        mode: 'poster' as const
      };
    }
    if (selectedCategory === 'music') {
      return {
        gridClass: 'grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5 gap-x-4 gap-y-5',
        aspectClass: 'aspect-square',
        mode: 'square' as const
      };
    }
    return {
      gridClass: 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4 gap-x-4 gap-y-5',
      aspectClass: 'aspect-[16/9]',
      mode: 'wide' as const
    };
  });

  function coverFor(s: ShareDTO): string {
    if (s.customCoverHash && communityStore.mediaCache[s.customCoverHash]) {
      return communityStore.mediaCache[s.customCoverHash];
    }
    if (s.steamHeaderUrl) return s.steamHeaderUrl;
    if (s.steamAppId > 0) return `https://cdn.akamai.steamstatic.com/steam/apps/${s.steamAppId}/header.jpg`;
    return '';
  }

  function enterCategory(catId: ShareCategory) {
    selectedCategory = catId;
    selectedSubcategory = '';
    selectedTag = '';
  }

  function backToRoot() {
    selectedCategory = '';
    selectedSubcategory = '';
    selectedTag = '';
  }

  function triggerAdd() {
    onAddShare(
      selectedCategory
        ? { category: selectedCategory, subcategory: selectedSubcategory || undefined }
        : undefined
    );
  }

  function resetPopoverFilters() {
    availability = 'all';
    combined = false;
    threshold = 0;
    trait = '';
    selectedTag = '';
  }

  function resetFilters() {
    search = '';
    selectedCategory = '';
    selectedSubcategory = '';
    resetPopoverFilters();
  }

  $effect(() => {
    const visible = list;
    untrack(() => {
      for (const s of visible) {
        if (s.customCoverHash && !communityStore.mediaCache[s.customCoverHash]) {
          communityStore.loadMedia(s.customCoverHash);
        }
      }
    });
  });
</script>

<div class="h-full flex flex-col">
  <!-- Single Unified Top Bar -->
  <div class="px-6 pt-4 pb-3 flex items-center gap-2 flex-shrink-0">
    <!-- Search -->
    <div class="flex-1 min-w-[140px] max-w-[320px] h-8 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus-within:bg-white/[0.08] px-2.5 flex items-center gap-1.5 transition-colors duration-150">
      <MagnifyingGlass size={13} class="text-white/35 flex-shrink-0" />
      <input
        type="text"
        data-nav-item
        bind:value={search}
        onkeydown={(e) => {
          if (e.key === 'Escape' && search) {
            e.stopPropagation();
            search = '';
          }
        }}
        placeholder={selectedCategory ? `Поиск в «${activeCategoryDef?.shortLabel}»…` : 'Поиск по всему каталогу…'}
        aria-label="Поиск в каталоге"
        class="flex-1 min-w-0 bg-transparent text-xs text-white placeholder:text-white/30 focus:outline-none"
      />
      {#if search}
        <button
          type="button"
          onclick={() => (search = '')}
          aria-label="Очистить поиск"
          class="text-white/35 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
        >
          <X size={11} />
        </button>
      {/if}
    </div>

    <!-- Right Controls Cluster -->
    <div class="flex items-center gap-1.5 ml-auto flex-shrink-0">
      {#if !isRootCategoryList}
        <!-- Compact Sort -->
        <div class="relative h-8 px-2.5 rounded-none bg-white/[0.04] hover:bg-white/[0.08] flex items-center gap-1.5 transition-colors duration-150 cursor-pointer">
          <ArrowsDownUp size={12} class="text-white/45 shrink-0 pointer-events-none" />
          <span class="text-xs text-white/80 whitespace-nowrap">{SORT_LABELS[sort]}</span>
          <CaretDown size={10} class="text-white/40 shrink-0 pointer-events-none" />
          <select
            data-nav-item
            aria-label="Сортировка"
            bind:value={sort}
            class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
          >
            <option value="newest" class="bg-panel text-white">Новые</option>
            <option value="seeders" class="bg-panel text-white">Сидеры</option>
            <option value="size" class="bg-panel text-white">Размер</option>
            <option value="title" class="bg-panel text-white">Имя</option>
            <option value="quality" class="bg-panel text-white">Качество</option>
            <option value="count" class="bg-panel text-white">Оценки</option>
          </select>
        </div>
      {/if}

      <!-- Anchored Filter Popover -->
      <div class="relative" bind:this={filterWrapEl}>
        <button
          type="button"
          data-nav-item
          aria-expanded={isFilterOpen}
          onclick={() => (isFilterOpen = !isFilterOpen)}
          class="h-8 px-2.5 rounded-none text-xs inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer whitespace-nowrap {isFilterOpen || activePopoverFilterCount > 0
            ? 'bg-white/[0.10] text-white'
            : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/70 hover:text-white'}"
        >
          <SlidersHorizontal size={13} class={activePopoverFilterCount > 0 ? 'text-accent' : 'text-white/45'} />
          <span>Фильтры</span>
          {#if activePopoverFilterCount > 0}
            <span class="min-w-[16px] h-[16px] px-1 rounded-none bg-accent text-accent-fg text-[10px] font-semibold font-mono tabular-nums leading-[16px] text-center">
              {activePopoverFilterCount}
            </span>
          {/if}
        </button>

        {#if isFilterOpen}
          <div
            role="dialog"
            aria-label="Фильтры каталога"
            class="absolute right-0 top-full mt-1.5 z-30 w-[300px] rounded-none bg-elevated border border-white/[0.08] p-3.5 space-y-3.5 select-none"
          >
            <!-- Availability -->
            <div class="space-y-1.5">
              <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">Доступность</div>
              <div class="grid grid-cols-4 gap-1 p-0.5 rounded-none bg-white/[0.04]">
                {#each AVAILABILITY_OPTIONS as opt (opt.id)}
                  <button
                    type="button"
                    onclick={() => (availability = opt.id)}
                    class="h-6 rounded-none text-[11px] transition-colors cursor-pointer {availability === opt.id
                      ? 'bg-white/[0.12] text-white font-medium'
                      : 'text-white/50 hover:text-white/85'}"
                  >
                    {opt.label}
                  </button>
                {/each}
              </div>
            </div>

            <!-- Scope -->
            <div class="space-y-1.5">
              <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">Область</div>
              <div class="grid grid-cols-2 gap-1 p-0.5 rounded-none bg-white/[0.04]">
                <button
                  type="button"
                  onclick={() => (combined = false)}
                  class="h-6 rounded-none text-[11px] transition-colors cursor-pointer {!combined
                    ? 'bg-white/[0.12] text-white font-medium'
                    : 'text-white/50 hover:text-white/85'}"
                >
                  Эта комната
                </button>
                <button
                  type="button"
                  onclick={() => {
                    combined = true;
                    void communityStore.refreshCrossRoomData();
                  }}
                  class="h-6 rounded-none text-[11px] transition-colors cursor-pointer {combined
                    ? 'bg-white/[0.12] text-white font-medium'
                    : 'text-white/50 hover:text-white/85'}"
                >
                  Все комнаты
                </button>
              </div>
            </div>

            <!-- Min Rating -->
            <div class="space-y-1.5">
              <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">Минимальная оценка</div>
              <div class="flex flex-wrap gap-1">
                {#each RATING_OPTIONS as opt (opt.value)}
                  <button
                    type="button"
                    onclick={() => (threshold = opt.value)}
                    class="h-6 px-2 rounded-none text-[11px] tabular-nums transition-colors cursor-pointer {threshold === opt.value
                      ? 'bg-white text-canvas font-medium'
                      : 'bg-white/[0.05] hover:bg-white/[0.10] text-white/60 hover:text-white'}"
                  >
                    {opt.label}
                  </button>
                {/each}
              </div>
            </div>

            <!-- Quality Trait -->
            {#if (current?.Traits ?? []).length > 0}
              <div class="space-y-1.5">
                <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">Характеристика</div>
                <select
                  aria-label="Характеристика"
                  bind:value={trait}
                  class="w-full h-8 px-2.5 rounded-none bg-white/[0.05] text-xs text-white focus:outline-none cursor-pointer"
                >
                  <option value="" class="bg-panel text-white">Все характеристики</option>
                  {#each current?.Traits ?? [] as t}
                    <option value={t} class="bg-panel text-white">{formatTraitLabel(t)}</option>
                  {/each}
                </select>
              </div>
            {/if}

            <!-- Tags -->
            {#if allTags.length > 0}
              <div class="space-y-1.5">
                <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">Теги</div>
                <div class="flex flex-wrap gap-1 max-h-[96px] overflow-y-auto custom-scrollbar">
                  {#each allTags as tag}
                    <button
                      type="button"
                      onclick={() => (selectedTag = selectedTag === tag ? '' : tag)}
                      class="h-6 px-2 rounded-none text-[11px] transition-colors cursor-pointer {selectedTag === tag
                        ? 'bg-white text-canvas font-medium'
                        : 'bg-white/[0.05] hover:bg-white/[0.10] text-white/60 hover:text-white'}"
                    >
                      {tag}
                    </button>
                  {/each}
                </div>
              </div>
            {/if}

            {#if activePopoverFilterCount > 0}
              <div class="pt-2 border-t border-white/[0.06]">
                <button
                  type="button"
                  onclick={resetPopoverFilters}
                  class="w-full h-7 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[11.5px] text-white/75 hover:text-white transition-colors cursor-pointer"
                >
                  Сбросить фильтры
                </button>
              </div>
            {/if}
          </div>
        {/if}
      </div>

      <!-- Quality Cases Icon Button -->
      {#if current && loadedRoom === room}
        <button
          type="button"
          data-nav-item
          aria-expanded={showRoomQuality}
          onclick={() => (showRoomQuality = !showRoomQuality)}
          title="Обращения и настройки качества"
          aria-label="Обращения и настройки качества"
          class="h-8 {casesCount > 0 ? 'px-2' : 'w-8'} rounded-none inline-flex items-center justify-center gap-1 transition-colors duration-150 cursor-pointer {showRoomQuality
            ? 'bg-white/[0.10] text-white'
            : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
        >
          <ShieldCheck size={14} class={showRoomQuality ? 'text-accent' : ''} />
          {#if casesCount > 0}
            <span class="text-[10.5px] font-mono tabular-nums text-white/80">{casesCount}</span>
          {/if}
        </button>
      {/if}

      {#if !isRootCategoryList}
        <!-- Grid / List Switch -->
        <div class="flex items-center h-8 p-0.5 rounded-none bg-white/[0.04]">
          <button
            type="button"
            onclick={() => setViewMode('grid')}
            title="Сетка"
            aria-label="Вид сеткой"
            aria-pressed={viewMode === 'grid'}
            class="h-7 w-7 rounded-none flex items-center justify-center transition-colors cursor-pointer {viewMode === 'grid'
              ? 'bg-white/[0.12] text-white'
              : 'text-white/40 hover:text-white/85'}"
          >
            <SquaresFour size={14} weight={viewMode === 'grid' ? 'fill' : 'regular'} />
          </button>
          <button
            type="button"
            onclick={() => setViewMode('list')}
            title="Список"
            aria-label="Вид списком"
            aria-pressed={viewMode === 'list'}
            class="h-7 w-7 rounded-none flex items-center justify-center transition-colors cursor-pointer {viewMode === 'list'
              ? 'bg-white/[0.12] text-white'
              : 'text-white/40 hover:text-white/85'}"
          >
            <Rows size={14} weight={viewMode === 'list' ? 'fill' : 'regular'} />
          </button>
        </div>
      {/if}

      <!-- Primary Add Button -->
      <button
        type="button"
        data-nav-item
        onclick={triggerAdd}
        class="h-8 px-3 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
      >
        <Plus size={13} weight="bold" />
        <span>Добавить</span>
      </button>
    </div>
  </div>

  <!-- Top Category Switcher when inside a category -->
  {#if !isRootCategoryList && selectedCategory !== ''}
    <div class="px-6 pb-2.5 flex items-center gap-1.5 overflow-x-auto no-scrollbar flex-shrink-0">
      <button
        type="button"
        data-nav-item
        onclick={backToRoot}
        class="h-7 px-2 rounded-none text-[11.5px] text-white/55 hover:text-white hover:bg-white/[0.06] inline-flex items-center gap-1 flex-shrink-0 whitespace-nowrap transition-colors cursor-pointer"
      >
        <ArrowLeft size={12} />
        <span>Каталог</span>
      </button>

      <span class="w-px h-4 bg-white/[0.08] flex-shrink-0"></span>

      {#each switcherCategories as cat (cat.id)}
        {@const active = selectedCategory === cat.id}
        {@const count = categoryCounts.get(cat.id) ?? 0}
        <button
          type="button"
          data-nav-item
          aria-pressed={active}
          onclick={() => enterCategory(cat.id)}
          class="relative h-10 px-4 rounded-none text-[11.5px] inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {active
            ? 'bg-white/[0.05] text-white font-medium'
            : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
        >
          <CategoryIcon category={cat.id} size={13} weight={active ? 'fill' : 'regular'} class={active ? 'text-accent' : ''} />
          <span>{cat.shortLabel}</span>
          {#if count > 0}
            <span class="text-[10.5px] font-mono tabular-nums text-white/30">{count}</span>
          {/if}
          {#if active}
            <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
          {/if}
        </button>
      {/each}
    </div>

    {#if selectedSubcategory}
      <div class="px-6 pb-2.5 flex items-center gap-1.5 text-[11.5px] text-white/40 flex-shrink-0">
        <button
          type="button"
          onclick={backToRoot}
          class="hover:text-white transition-colors cursor-pointer"
        >
          Каталог
        </button>
        <span class="text-white/20">/</span>
        <button
          type="button"
          onclick={() => (selectedSubcategory = '')}
          class="hover:text-white transition-colors cursor-pointer"
        >
          {activeCategoryDef?.label}
        </button>
        <span class="text-white/20">/</span>
        <span class="text-white/85 font-medium truncate">{selectedSubcategory}</span>
      </div>
    {/if}
  {/if}

  <!-- Active Filter Chips (only when popover filters are applied) -->
  {#if activePopoverFilterCount > 0}
    <div class="px-6 pb-2.5 flex flex-wrap items-center gap-1.5 flex-shrink-0">
      {#if availability !== 'all'}
        <button
          type="button"
          onclick={() => (availability = 'all')}
          class="h-6 px-2 rounded-none bg-white/[0.06] hover:bg-white/[0.10] text-[11px] text-white/75 inline-flex items-center gap-1 transition-colors cursor-pointer"
        >
          <span>{AVAILABILITY_CHIP_LABELS[availability]}</span>
          <X size={10} class="text-white/45" />
        </button>
      {/if}
      {#if combined}
        <button
          type="button"
          onclick={() => (combined = false)}
          class="h-6 px-2 rounded-none bg-white/[0.06] hover:bg-white/[0.10] text-[11px] text-white/75 inline-flex items-center gap-1 transition-colors cursor-pointer"
        >
          <span>Все комнаты</span>
          <X size={10} class="text-white/45" />
        </button>
      {/if}
      {#if threshold > 0}
        <button
          type="button"
          onclick={() => (threshold = 0)}
          class="h-6 px-2 rounded-none bg-white/[0.06] hover:bg-white/[0.10] text-[11px] text-white/75 inline-flex items-center gap-1 tabular-nums transition-colors cursor-pointer"
        >
          <span>от {threshold}★</span>
          <X size={10} class="text-white/45" />
        </button>
      {/if}
      {#if trait}
        <button
          type="button"
          onclick={() => (trait = '')}
          class="h-6 px-2 rounded-none bg-white/[0.06] hover:bg-white/[0.10] text-[11px] text-white/75 inline-flex items-center gap-1 transition-colors cursor-pointer"
        >
          <span>{formatTraitLabel(trait)}</span>
          <X size={10} class="text-white/45" />
        </button>
      {/if}
      {#if selectedTag}
        <button
          type="button"
          onclick={() => (selectedTag = '')}
          class="h-6 px-2 rounded-none bg-white/[0.06] hover:bg-white/[0.10] text-[11px] text-white/75 inline-flex items-center gap-1 transition-colors cursor-pointer"
        >
          <span>#{selectedTag}</span>
          <X size={10} class="text-white/45" />
        </button>
      {/if}
    </div>
  {/if}

  <!-- Content Area -->
  <div class="flex-1 overflow-y-auto custom-scrollbar px-0 pb-8">
    {#if showRoomQuality && current && loadedRoom === room}
      <div class="border-b border-white/[0.06]">
        {#key room}
          <RoomQuality data={current} {room} />
        {/key}
      </div>
    {/if}

    {#if isRootCategoryList}
      <!-- Root Screen: Flush Vertical Ledger of All Categories -->
      <div class="w-full">
        {#each categoryOverview as item (item.def.id)}
          {@const isEmpty = item.count === 0}
          <button
            type="button"
            data-nav-item
            onclick={() => enterCategory(item.def.id)}
            class="group w-full px-6 py-3.5 rounded-none flex items-center gap-4 text-left transition-colors duration-150 cursor-pointer {isEmpty
              ? 'opacity-50 hover:opacity-85 hover:bg-white/[0.03]'
              : 'hover:bg-white/[0.04]'}"
          >
            <div
              class="w-9 h-9 squircle flex items-center justify-center flex-shrink-0 transition-colors {isEmpty
                ? 'bg-white/[0.03] text-white/40'
                : 'bg-white/[0.05] text-accent group-hover:bg-white/[0.09]'}"
            >
              <CategoryIcon category={item.def.id} size={18} />
            </div>

            <div class="min-w-0 flex-1">
              <div class="text-[13.5px] font-medium {isEmpty ? 'text-white/70' : 'text-white/95 group-hover:text-white'} truncate">
                {item.def.label}
              </div>
              <div class="text-[11.5px] text-white/40 truncate mt-0.5">
                {#if isEmpty}
                  Пока пусто
                {:else if item.subcategories.length > 0}
                  {item.subcategories.map((sc) => sc.name).join(' · ')}
                {:else}
                  {item.def.subcategories.slice(0, 3).join(' · ')}
                {/if}
              </div>
            </div>

            <div class="flex items-center gap-4 flex-shrink-0">
              {#if !isEmpty}
                <span class="hidden sm:inline text-[11.5px] font-mono tabular-nums text-white/40">
                  {formatBytes(item.totalBytes)}
                </span>
                <span class="inline-flex items-center gap-1 text-[11.5px] font-mono tabular-nums text-white/50 w-[38px] justify-end" title="Сидеры онлайн">
                  <Users size={11} class="text-accent" />
                  <span>{item.onlineSeeders}</span>
                </span>
              {/if}
              <span class="text-[12px] font-mono tabular-nums {isEmpty ? 'text-white/30' : 'text-white/80 font-medium'} min-w-[24px] text-right">
                {item.count}
              </span>
              <CaretRight size={13} class="text-white/25 group-hover:text-white/60 transition-colors" />
            </div>
          </button>
        {/each}
      </div>
    {:else}
      <!-- Subcategories block inside a category -->
      {#if selectedCategory !== '' && selectedSubcategory === '' && activeSubcategories.length > 0}
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-1.5 px-6 py-3">
          {#each activeSubcategories as sub (sub.name)}
            <button
              type="button"
              data-nav-item
              onclick={() => (selectedSubcategory = sub.name)}
              class="group h-11 px-5 rounded-none bg-white/[0.035] hover:bg-white/[0.075] flex items-center justify-between gap-2 text-left transition-colors cursor-pointer"
            >
              <span class="flex items-center gap-2 min-w-0">
                <FolderSimple size={14} class="text-accent/80 flex-shrink-0" />
                <span class="text-[12.5px] font-medium text-white/85 group-hover:text-white truncate">
                  {sub.name}
                </span>
              </span>
              <span class="flex items-center gap-2.5 flex-shrink-0 text-[11px] font-mono tabular-nums text-white/40">
                <span>{sub.count}</span>
                <CaretRight size={11} class="text-white/25 group-hover:text-white/60" />
              </span>
            </button>
          {/each}
        </div>
      {/if}

      {#if filtered.length === 0}
        <div class="h-full min-h-[240px] flex flex-col items-center justify-center text-center py-12 text-white/40 gap-2.5">
          <CategoryIcon category={selectedCategory || 'other'} size={28} class="text-white/15" />
          {#if selectedCategory && !search.trim() && activePopoverFilterCount === 0}
            <div class="text-[13.5px] text-white/75 font-medium">
              В разделе «{selectedSubcategory || activeCategoryDef?.label}» пока пусто
            </div>
            <button
              type="button"
              onclick={triggerAdd}
              class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/85 hover:text-white transition-colors cursor-pointer"
            >
              Добавить сюда
            </button>
          {:else if hasActiveFilters}
            <div class="text-[13.5px] text-white/75 font-medium">Ничего не найдено</div>
            <button
              type="button"
              onclick={resetFilters}
              class="h-7 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/80 hover:text-white transition-colors cursor-pointer"
            >
              Сбросить фильтры
            </button>
          {:else}
            <div class="text-[13.5px] text-white/75 font-medium">Каталог пуст</div>
            <button
              type="button"
              onclick={triggerAdd}
              class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/85 hover:text-white transition-colors cursor-pointer"
            >
              Добавить папку
            </button>
          {/if}
        </div>
      {:else if viewMode === 'list'}
        <div>
          {#each filtered as share (share.shareId)}
            {@const img = coverFor(share)}
            {@const sc = scores[share.shareId]}
            {@const showImg = img && !failedCovers[share.shareId]}
            {@const catDef = getCategoryDef(share.category, share.steamAppId)}
            {@const metaSummary = formatShareMetaSummary(share)}
            {@const secondaryText = [metaSummary, combined ? roomTitleById.get(share.roomId) : ''].filter(Boolean).join(' · ') || share.ownerNickname}
            {@const dl = downloadsStore.getDownloadForShare(share.shareId, share.manifestHash)}
            {@const dlPct = dl ? Math.min(100, Math.max(0, dl.progressPercent || 0)) : 0}
            <button
              type="button"
              data-nav-item
              onclick={() => onSelectShare(share)}
              class="group w-full h-[50px] px-6 rounded-none hover:bg-white/[0.04] flex items-center gap-3 text-left transition-colors duration-150 cursor-pointer"
            >
              <div class="w-11 h-7 rounded-none overflow-hidden bg-panel flex-shrink-0 flex items-center justify-center text-white/35">
                {#if showImg}
                  <img
                    src={img}
                    alt={share.title}
                    loading="lazy"
                    decoding="async"
                    onerror={() => (failedCovers[share.shareId] = true)}
                    class="w-full h-full {catDef.aspect === 'wide' ? 'object-cover' : 'object-contain'}"
                  />
                {:else}
                  <CategoryIcon category={share.category} steamAppId={share.steamAppId} size={14} />
                {/if}
              </div>

              <div class="min-w-0 flex-1 flex items-baseline gap-2">
                <span class="text-[13px] font-medium text-white/90 group-hover:text-white truncate">
                  {share.title}
                </span>
                {#if secondaryText}
                  <span class="text-[11.5px] text-white/40 truncate flex-shrink">
                    {secondaryText}
                  </span>
                {/if}
              </div>

              {#if sc?.Count}
                <span
                  class="hidden sm:inline-flex items-center gap-1 text-[11px] text-white/75 tabular-nums flex-shrink-0"
                  title={formatVotesCount(sc.Count)}
                >
                  <Star size={11} weight="fill" class="text-amber-400" />
                  <span>{formatRating(sc.Stars, 1)}</span>
                </span>
              {/if}

              {#if dl}
                <span class="text-[10.5px] font-mono tabular-nums flex-shrink-0 {dl.status === 'failed' ? 'text-rose-300' : dl.status === 'paused' ? 'text-amber-300' : 'text-accent'}">
                  {dl.status === 'failed' ? 'Ошибка' : dl.status === 'paused' ? `Пауза ${Math.round(dlPct)}%` : `${Math.round(dlPct)}%`}
                </span>
              {:else if share.isSeeding}
                <span class="text-[10.5px] text-accent flex-shrink-0">Раздаётся</span>
              {:else if share.localPath}
                <span class="text-[10.5px] text-white/50 flex-shrink-0">Скачано</span>
              {/if}

              <span class="text-[11px] font-mono tabular-nums text-white/45 w-[68px] text-right flex-shrink-0">
                {formatBytes(share.totalBytes)}
              </span>

              <span class="flex items-center gap-1 text-[11px] font-mono tabular-nums text-white/55 w-[34px] justify-end flex-shrink-0" title="Сидеры онлайн">
                <Users size={11} class="text-accent" />
                <span>{share.onlineSeeders}</span>
              </span>
            </button>
          {/each}
        </div>
      {:else}
        <div class="px-6 py-5 grid {gridLayout.gridClass}">
          {#each filtered as share (share.shareId)}
            {@const img = coverFor(share)}
            {@const sc = scores[share.shareId]}
            {@const showImg = img && !failedCovers[share.shareId]}
            {@const catDef = getCategoryDef(share.category, share.steamAppId)}
            {@const isTallOrSquare = catDef.aspect === 'poster' || catDef.aspect === 'square'}
            {@const imgFit = gridLayout.mode === 'wide' && isTallOrSquare ? 'object-contain bg-panel' : 'object-cover'}
            {@const metaSummary = formatShareMetaSummary(share)}
            {@const captionLeft = metaSummary || (combined ? roomTitleById.get(share.roomId) : '') || share.ownerNickname}
            {@const dl = downloadsStore.getDownloadForShare(share.shareId, share.manifestHash)}
            {@const dlPct = dl ? Math.min(100, Math.max(0, dl.progressPercent || 0)) : 0}
            <button
              type="button"
              data-nav-item
              onclick={() => onSelectShare(share)}
              class="group w-full cursor-pointer select-none text-left"
            >
              <div
                data-surface={showImg ? 'dark' : undefined}
                class="relative {gridLayout.aspectClass} w-full rounded-none overflow-hidden {showImg ? 'bg-panel' : 'bg-card group-hover:bg-elevated'} transition-colors duration-150"
              >
                {#if showImg}
                  <img
                    src={img}
                    alt={share.title}
                    loading="lazy"
                    decoding="async"
                    onerror={() => (failedCovers[share.shareId] = true)}
                    class="w-full h-full {imgFit}"
                  />
                  <div class="absolute inset-0 bg-black/10 group-hover:bg-transparent transition-colors duration-150 pointer-events-none"></div>
                {:else}
                  <div class="w-full h-full flex items-center justify-center bg-card text-white/25">
                    <CategoryIcon category={share.category} steamAppId={share.steamAppId} size={28} />
                  </div>
                {/if}

                {#if dl}
                  {@const isFailed = dl.status === 'failed'}
                  {@const isPaused = dl.status === 'paused'}
                  {@const isQueued = dl.status === 'queued'}
                  <span
                    class="absolute top-2 right-2 px-1.5 py-0.5 rounded-none {showImg ? 'bg-black/75' : 'bg-panel'} text-[10.5px] font-mono tabular-nums font-medium pointer-events-none {isFailed
                      ? 'text-rose-300'
                      : isPaused
                        ? 'text-amber-300'
                        : isQueued
                          ? 'text-white/80'
                          : 'text-accent'}"
                  >
                    {#if isFailed}
                      Ошибка
                    {:else if isPaused}
                      Пауза · {Math.round(dlPct)}%
                    {:else if isQueued}
                      В очереди
                    {:else}
                      {Math.round(dlPct)}%
                    {/if}
                  </span>
                  <div class="absolute inset-x-0 bottom-0 h-[3px] {showImg ? 'bg-black/50' : 'bg-white/15'} pointer-events-none">
                    <div
                      class="h-full transition-all duration-200 {isFailed
                        ? 'bg-rose-500'
                        : isPaused
                          ? 'bg-amber-400'
                          : 'bg-accent'}"
                      style="width: {dlPct}%"
                    ></div>
                  </div>
                {:else if share.isSeeding}
                  <span class="absolute top-2 right-2 px-1.5 py-0.5 rounded-none {showImg ? 'bg-black/70 text-accent' : 'bg-panel text-accent'} text-[10px] font-medium pointer-events-none">
                    Раздаётся
                  </span>
                {:else if share.localPath}
                  <span class="absolute top-2 right-2 px-1.5 py-0.5 rounded-none {showImg ? 'bg-black/70 text-white/90' : 'bg-panel text-white/85'} text-[10px] font-medium pointer-events-none">
                    Скачано
                  </span>
                {/if}
              </div>

              <!-- Strict 2-Line Caption -->
              <div class="pt-2 px-0.5 space-y-0.5">
                <div class="flex items-center justify-between gap-2 min-w-0">
                  <h4 class="text-[13px] font-medium text-white/90 group-hover:text-white truncate flex-1 min-w-0 transition-colors">
                    {share.title}
                  </h4>
                  {#if sc?.Count}
                    <span
                      class="inline-flex items-center gap-0.5 text-[11px] text-white/75 tabular-nums flex-shrink-0"
                      title={formatVotesCount(sc.Count)}
                    >
                      <Star size={11} weight="fill" class="text-amber-400" />
                      <span>{formatRating(sc.Stars, 1)}</span>
                    </span>
                  {/if}
                </div>
                <div class="flex items-center justify-between gap-2 text-[11.5px]">
                  <span class="flex items-center gap-1 text-white/45 min-w-0">
                    {#if selectedCategory === ''}
                      <CategoryIcon category={share.category} steamAppId={share.steamAppId} size={11} class="text-white/35 flex-shrink-0" />
                    {/if}
                    <span class="truncate">{captionLeft}</span>
                  </span>
                  <span class="flex items-center gap-2 text-white/35 font-mono text-[11px] shrink-0 tabular-nums">
                    <span>{formatBytes(share.totalBytes)}</span>
                    <span class="flex items-center gap-0.5 text-white/45" title="Сидеры онлайн">
                      <Users size={11} class="text-accent" />
                      <span>{share.onlineSeeders}</span>
                    </span>
                  </span>
                </div>
              </div>
            </button>
          {/each}
        </div>
      {/if}
    {/if}
  </div>
</div>
