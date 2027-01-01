<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { MagnifyingGlass as Search, X, ArrowRight } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { SearchCatalogQuick } from '../../../../bindings/gamevault/app';
  import { mergeCatalogPools } from '../../utils/catalogLookup';
  import { buildGameSearchIndex, prepareSearchQuery, scoreGameSearch, type GameSearchIndex } from '../../utils/searchEngine';
  import { emitUIEvent, onUIEvent } from '../../utils/uiBus';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { getInitials, getVerticalCoverUrl, sanitizeMediaUrl } from '../../utils/mediaUtils';
  import { computeFixedVirtualRange } from '../../utils/virtualList';

  let {
    isOpen = false,
    games = [] as any[],
    torrentGames = [] as any[],
    searchQuery = $bindable(''),
    onSelectGame = (() => {}) as (g: any) => void,
    onViewAllInLibrary = (() => {}) as (q: string) => void,
    onClose = (() => {}) as () => void
  }: {
    isOpen?: boolean;
    games?: any[];
    torrentGames?: any[];
    searchQuery?: string;
    onSelectGame?: (g: any) => void;
    onViewAllInLibrary?: (q: string) => void;
    onClose?: () => void;
  } = $props();

  const RESULT_ROW_HEIGHT = 61;
  let resultsScrollEl = $state<HTMLDivElement | null>(null);
  let resultsScrollTop = $state<number>(0);
  let resultsViewportHeight = $state<number>(420);

  let inputEl = $state<HTMLInputElement | null>(null);
  let debouncedQuery = $state<string>('');
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let brokenThumbs = $state<Record<string, boolean>>({});
  let serverResults = $state.raw<{ items: any[]; total: number }>({ items: [], total: 0 });
  let isSearching = $state<boolean>(false);
  let searchSeq = 0;

  const useServerSearch = typeof SearchCatalogQuick === 'function';

  $effect(() => {
    const raw = searchQuery;
    if (debounceTimer) clearTimeout(debounceTimer);
    if (!raw.trim()) {
      debouncedQuery = '';
      serverResults = { items: [], total: 0 };
    } else {
      debounceTimer = setTimeout(() => {
        debouncedQuery = raw;
      }, 100);
    }
  });

  $effect(() => {
    if (!useServerSearch || !isOpen) return;
    const q = debouncedQuery.trim();
    if (!q) {
      serverResults = { items: [], total: 0 };
      isSearching = false;
      return;
    }
    const seq = ++searchSeq;
    isSearching = true;
    SearchCatalogQuick(q, 60)
      .then((res) => {
        if (seq !== searchSeq) return;
        serverResults = {
          items: Array.isArray(res?.items) ? res.items : [],
          total: Number(res?.total || 0)
        };
      })
      .catch(() => {
        if (seq !== searchSeq) return;
        serverResults = { items: [], total: 0 };
      })
      .finally(() => {
        if (seq === searchSeq) isSearching = false;
      });
  });

  let indexedPool = $derived.by(() => {
    if (useServerSearch || !isOpen) return [];
    const pool = mergeCatalogPools(games, torrentGames);
    return pool.map((g) => ({
      game: g,
      index: buildGameSearchIndex(g)
    }));
  });

  let searchResults = $derived.by(() => {
    if (useServerSearch) return serverResults;
    const pq = prepareSearchQuery(debouncedQuery);
    if (!pq) return { items: [] as any[], total: 0 };

    const scored: { game: any; score: number }[] = [];
    for (let i = 0; i < indexedPool.length; i++) {
      const entry = indexedPool[i];
      const sc = scoreGameSearch(entry.index as GameSearchIndex, pq);
      if (sc > 0) {
        scored.push({ game: entry.game, score: sc });
      }
    }

    scored.sort((a, b) => {
      if (b.score !== a.score) return b.score - a.score;
      return (b.game.totalReviews || 0) - (a.game.totalReviews || 0);
    });

    return {
      items: scored.slice(0, 60).map((s) => s.game),
      total: scored.length
    };
  });

  let resultsVirtual = $derived.by(() =>
    computeFixedVirtualRange(searchResults.items.length, RESULT_ROW_HEIGHT, resultsScrollTop, resultsViewportHeight, 6)
  );
  let visibleResults = $derived(searchResults.items.slice(resultsVirtual.startIndex, resultsVirtual.endIndex));

  $effect(() => {
    if (!isOpen || !resultsScrollEl) return;
    resultsViewportHeight = resultsScrollEl.clientHeight || 420;
    const ro = new ResizeObserver(() => {
      if (resultsScrollEl) resultsViewportHeight = resultsScrollEl.clientHeight || 420;
    });
    ro.observe(resultsScrollEl);
    return () => ro.disconnect();
  });

  $effect(() => {
    const _q = debouncedQuery;
    void _q;
    if (resultsScrollEl) {
      resultsScrollEl.scrollTop = 0;
      resultsScrollTop = 0;
    }
  });

  $effect(() => {
    if (isOpen) {
      emitUIEvent('app:modal-opened');
      setTimeout(() => {
        inputEl?.focus();
        inputEl?.select();
      }, 45);
    }
  });

  function closeModal() {
    sound.playBack();
    onClose();
    emitUIEvent('app:modal-closed');
  }

  function openResult(g: any) {
    sound.playSelect();
    onSelectGame(g);
    onClose();
    emitUIEvent('app:modal-closed');
  }

  function showAllInLibrary() {
    sound.playSelect();
    onViewAllInLibrary(searchQuery);
    onClose();
    emitUIEvent('app:modal-closed');
  }

  onMount(() => {
    return onUIEvent('app:modal-close', (_detail, e) => {
      if (!isOpen) return;
      closeModal();
      e.preventDefault();
    });
  });

  onDestroy(() => {
    if (debounceTimer) clearTimeout(debounceTimer);
  });
</script>

{#if isOpen}
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/75 flex flex-col items-center pt-6 sm:pt-8 px-4 sm:px-8 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeModal();
    }}
    role="presentation"
  >
    <div
      data-nav-orientation="vertical"
      class="bp-modal-panel w-full max-w-4xl bg-[#0d1117] border border-white/10 rounded-none overflow-hidden flex flex-col max-h-[82vh]"
    >
      <!-- Top SteamOS Search Bar -->
      <div class="px-5 py-3.5 border-b border-white/[0.06] flex items-center gap-3.5 bg-[#07080a]">
        <Search class="w-5 h-5 text-accent flex-shrink-0" />
        <input
          data-nav-item
          data-nav-default
          bind:this={inputEl}
          type="text"
          bind:value={searchQuery}
          placeholder="Поиск игр и раздач..."
          class="flex-1 bg-transparent text-white text-base sm:text-lg font-medium focus:outline-none placeholder-[#8e95a2]"
          onkeydown={(e) => {
            if (e.key === 'Escape') {
              closeModal();
              e.preventDefault();
            } else if (e.key === 'Enter' && searchResults.items.length > 0) {
              openResult(searchResults.items[0]);
              e.preventDefault();
            } else if (e.key === 'ArrowDown' && searchResults.items.length > 0) {
              const firstBtn = document.querySelector<HTMLElement>('[data-search-result-btn]');
              if (firstBtn) {
                gamepad.setFocus(firstBtn);
                e.preventDefault();
              }
            }
          }}
        />
        {#if searchQuery}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-8 h-8 rounded-none text-[#94a3b8] hover:text-white hover:bg-white/[0.08] cursor-pointer flex items-center justify-center"
            onclick={() => {
              searchQuery = '';
              inputEl?.focus();
            }}
            title="Очистить"
          >
            <X class="w-4 h-4" />
          </button>
        {/if}
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="px-3 h-8 rounded-none text-xs font-semibold bg-white/[0.08] hover:bg-white/[0.14] text-white cursor-pointer transition-colors flex items-center gap-2 shrink-0"
          onclick={closeModal}
        >
          <span>Закрыть</span>
          <span data-row-muted class="px-1.5 h-5 min-w-5 rounded-none bg-white/[0.12] font-mono text-[10px] flex items-center justify-center">
            {getGlyphLabel('back', inputStore.activeInputKind)}
          </span>
        </button>
      </div>

      <!-- Instant Results Area (Virtualized) -->
      <div
        bind:this={resultsScrollEl}
        onscroll={() => {
          if (resultsScrollEl) resultsScrollTop = resultsScrollEl.scrollTop;
        }}
        class="flex-1 overflow-y-auto"
      >
        {#if !debouncedQuery.trim()}
          <div class="px-6 py-10 text-center text-xs text-[#8e95a2] space-y-1">
            <p class="text-sm font-medium text-[#cbd5e1]">Начните вводить название игры</p>
            <p>Поиск проверяет каталог FTP и все торрент-источники</p>
          </div>
        {:else if searchResults.items.length === 0}
          <div class="px-6 py-10 text-center text-xs text-[#8e95a2]">
            По запросу «{debouncedQuery}» ничего не найдено
          </div>
        {:else}
          <div class="relative w-full" style="height: {resultsVirtual.totalHeight}px;">
            <div style="transform: translateY({resultsVirtual.offsetY}px); will-change: transform;">
            {#each visibleResults as item, idx (item.id || item.rawName)}
              {@const absIdx = resultsVirtual.startIndex + idx}
              {@const title = getDisplayTitle(item) || item.rawName}
              {@const thumb = sanitizeMediaUrl(item.headerImage) || getVerticalCoverUrl(item, brokenThumbs)}
              <button
                data-nav-item
                data-nav-row
                data-search-result-btn
                data-search-index={absIdx}
                type="button"
                class="w-full h-[61px] border-b border-white/[0.06] px-5 text-left flex items-center justify-between gap-4 hover:bg-white/[0.05] transition-colors cursor-pointer"
                onclick={() => openResult(item)}
              >
                <div class="flex items-center gap-3.5 min-w-0 flex-1">
                  <div class="w-20 h-10 rounded-none bg-[#11141c] overflow-hidden flex-shrink-0 flex items-center justify-center">
                    {#if thumb && !brokenThumbs[thumb]}
                      <img
                        src={thumb}
                        alt=""
                        class="w-full h-full object-cover"
                        onerror={() => {
                          brokenThumbs[thumb] = true;
                        }}
                      />
                    {:else}
                      <span class="text-xs font-bold text-white/50">{getInitials(title)}</span>
                    {/if}
                  </div>

                  <div class="min-w-0 flex-1">
                    <div class="text-sm font-semibold text-white truncate">
                      {title}
                    </div>
                    <div data-row-muted class="flex items-center gap-2 text-[11px] text-[#8e95a2] mt-0.5">
                      <span>{item.sourceType === 'torrent' || item.magnetUri ? 'Торрент' : 'Каталог'}</span>
                      {#if item.sizeDisplay}
                        <span>·</span>
                        <span class="font-mono tabular-nums">{item.sizeDisplay}</span>
                      {/if}
                      {#if item.reviewPercent && item.reviewPercent > 0}
                        <span>·</span>
                        <span class="font-mono tabular-nums">{item.reviewPercent}%</span>
                      {/if}
                    </div>
                  </div>
                </div>

                <ArrowRight class="w-4 h-4 text-[#8e95a2] flex-shrink-0" />
              </button>
            {/each}
            </div>
          </div>
        {/if}
      </div>

      <!-- Footer Action to Filter Full Library -->
      {#if searchResults.total > 0}
        <div class="px-5 py-3 border-t border-white/[0.06] bg-[#07080a] flex items-center justify-between gap-4">
          <span class="text-xs text-[#8e95a2] font-mono tabular-nums">
            Найдено: {searchResults.total}
          </span>
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-4 h-8 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-xs font-semibold text-white cursor-pointer transition-colors"
            onclick={showAllInLibrary}
          >
            Показать все в библиотеке →
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}
