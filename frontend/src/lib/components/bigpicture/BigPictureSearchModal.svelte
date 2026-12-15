<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { MagnifyingGlass as Search, X, ArrowRight } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { mergeCatalogPools } from '../../utils/catalogLookup';
  import { buildGameSearchIndex, prepareSearchQuery, scoreGameSearch, type GameSearchIndex } from '../../utils/searchEngine';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { getInitials, getVerticalCoverUrl, sanitizeMediaUrl } from '../../utils/mediaUtils';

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

  let inputEl = $state<HTMLInputElement | null>(null);
  let debouncedQuery = $state<string>('');
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let brokenThumbs = $state<Record<string, boolean>>({});

  $effect(() => {
    const raw = searchQuery;
    if (debounceTimer) clearTimeout(debounceTimer);
    if (!raw.trim()) {
      debouncedQuery = '';
    } else {
      debounceTimer = setTimeout(() => {
        debouncedQuery = raw;
      }, 100);
    }
  });

  // Pre-index unified catalog when modal is open
  let indexedPool = $derived.by(() => {
    if (!isOpen) return [];
    const pool = mergeCatalogPools(games, torrentGames);
    return pool.map((g) => ({
      game: g,
      index: buildGameSearchIndex(g)
    }));
  });

  let searchResults = $derived.by(() => {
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
      items: scored.slice(0, 12).map((s) => s.game),
      total: scored.length
    };
  });

  $effect(() => {
    if (isOpen) {
      window.dispatchEvent(new CustomEvent('app:modal-opened'));
      setTimeout(() => {
        inputEl?.focus();
        inputEl?.select();
      }, 45);
    }
  });

  function closeModal() {
    sound.playBack();
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  function openResult(g: any) {
    sound.playSelect();
    onSelectGame(g);
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  function showAllInLibrary() {
    sound.playSelect();
    onViewAllInLibrary(searchQuery);
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  onMount(() => {
    const onModalClose = (e: Event) => {
      if (!isOpen) return;
      closeModal();
      e.preventDefault();
    };
    window.addEventListener('app:modal-close', onModalClose);
    return () => window.removeEventListener('app:modal-close', onModalClose);
  });

  onDestroy(() => {
    if (debounceTimer) clearTimeout(debounceTimer);
  });
</script>

{#if isOpen}
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/85 backdrop-blur-md bp-modal-backdrop-3d flex flex-col items-center pt-16 sm:pt-20 px-4 sm:px-8 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeModal();
    }}
    role="presentation"
  >
    <div class="bp-modal-content-3d w-full max-w-3xl bg-[#0d1117] border border-white/10 rounded-[18px] shadow-2xl overflow-hidden flex flex-col max-h-[78vh]">
      <!-- Top Input Row -->
      <div class="px-5 py-4 border-b border-white/[0.06] flex items-center gap-3.5">
        <Search class="w-5 h-5 text-sky-400 flex-shrink-0" />
        <input
          data-nav-item
          bind:this={inputEl}
          type="text"
          bind:value={searchQuery}
          placeholder="Быстрый поиск игр по всему каталогу..."
          class="flex-1 bg-transparent text-white text-base sm:text-lg font-semibold focus:outline-none placeholder-[#64748b]"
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
            type="button"
            class="p-1.5 rounded-[8px] text-[#8e95a2] hover:text-white hover:bg-white/[0.06] cursor-pointer"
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
          type="button"
          class="px-3 py-1.5 rounded-[10px] text-xs font-bold bg-white/10 hover:bg-white/20 text-white cursor-pointer transition-colors"
          onclick={closeModal}
        >
          Закрыть [B]
        </button>
      </div>

      <!-- Instant Results Area -->
      <div class="flex-1 overflow-y-auto divide-y divide-white/[0.05]">
        {#if !debouncedQuery.trim()}
          <div class="px-6 py-10 text-center text-xs text-[#64748b] space-y-1.5">
            <p class="text-sm font-medium text-[#cbd5e1]">Начните вводить название игры</p>
            <p>Поиск сразу проверяет каталог FTP и все торрент-источники (с учётом раскладки и опечаток)</p>
          </div>
        {:else if searchResults.items.length === 0}
          <div class="px-6 py-10 text-center text-xs text-[#8e95a2]">
            По запросу «{debouncedQuery}» ничего не найдено
          </div>
        {:else}
          {#each searchResults.items as item (item.id || item.rawName)}
            {@const title = getDisplayTitle(item) || item.rawName}
            {@const thumb = getVerticalCoverUrl(item, brokenThumbs) || sanitizeMediaUrl(item.headerImage)}
            <button
              data-nav-item
              data-search-result-btn
              type="button"
              class="w-full px-5 py-3 text-left flex items-center justify-between gap-4 hover:bg-white/[0.05] focus:bg-white/[0.09] focus:outline-none transition-colors cursor-pointer group"
              onclick={() => openResult(item)}
            >
              <div class="flex items-center gap-3.5 min-w-0 flex-1">
                <div class="w-10 h-12 rounded-[6px] bg-white/[0.04] overflow-hidden flex-shrink-0 flex items-center justify-center">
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
                    <span class="text-xs font-black text-white/60">{getInitials(title)}</span>
                  {/if}
                </div>

                <div class="min-w-0 flex-1">
                  <div class="text-sm font-semibold text-white truncate group-hover:text-sky-300 transition-colors">
                    {title}
                  </div>
                  <div class="flex items-center gap-2 text-[11px] text-[#8e95a2] mt-0.5">
                    <span>{item.sourceType === 'torrent' || item.magnetUri ? 'Торрент' : 'Каталог'}</span>
                    {#if item.sizeDisplay}
                      <span class="text-white/20">·</span>
                      <span class="font-mono">{item.sizeDisplay}</span>
                    {/if}
                    {#if item.reviewPercent && item.reviewPercent > 0}
                      <span class="text-white/20">·</span>
                      <span class="font-mono {item.reviewPercent >= 70 ? 'text-sky-400' : 'text-[#94a3b8]'}">★ {item.reviewPercent}%</span>
                    {/if}
                  </div>
                </div>
              </div>

              <ArrowRight class="w-4 h-4 text-[#64748b] group-hover:text-white flex-shrink-0" />
            </button>
          {/each}
        {/if}
      </div>

      <!-- Footer Action to Filter Full Library -->
      {#if searchResults.total > 0}
        <div class="px-5 py-3 border-t border-white/[0.06] bg-[#090c12] flex items-center justify-between">
          <span class="text-xs text-[#8e95a2] font-mono tabular-nums">
            Найдено: {searchResults.total}
          </span>
          <button
            data-nav-item
            type="button"
            class="px-4 py-1.5 rounded-[10px] bg-white/[0.08] hover:bg-white/[0.14] text-xs font-bold text-white cursor-pointer transition-colors"
            onclick={showAllInLibrary}
          >
            Открыть все в Библиотеке →
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}
