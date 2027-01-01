<script lang="ts">
  import { ArrowLeft, MagnifyingGlass, X } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import type { StorefrontCollectionPayload } from '../../stores/storefront.svelte';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { getGameUpdatedTime } from '../../utils/dateUtils';
  import StorefrontPosterCard from './StorefrontPosterCard.svelte';

  let {
    collection,
    isFavorite = (g: GameEntity) => false,
    isInstalled = (g: GameEntity) => false,
    onBack = () => {},
    onSelectGame = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onDismiss = (g: GameEntity) => {},
    onHoverStart = undefined as ((g: GameEntity, el: HTMLElement, reason?: string) => void) | undefined,
    onHoverEnd = undefined as (() => void) | undefined
  }: {
    collection: StorefrontCollectionPayload;
    isFavorite?: (g: GameEntity) => boolean;
    isInstalled?: (g: GameEntity) => boolean;
    onBack?: () => void;
    onSelectGame?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onDismiss?: (g: GameEntity) => void;
    onHoverStart?: ((g: GameEntity, el: HTMLElement, reason?: string) => void) | undefined;
    onHoverEnd?: (() => void) | undefined;
  } = $props();

  type SortMode = 'default' | 'rating' | 'recent' | 'size' | 'title';

  let query = $state<string>('');
  let sortMode = $state<SortMode>('default');
  let visibleLimit = $state<number>(48);

  $effect(() => {
    const _id = collection.id;
    query = '';
    sortMode = 'default';
    visibleLimit = 48;
  });

  let filteredGames = $derived.by<GameEntity[]>(() => {
    const q = query.trim().toLowerCase();
    let list = collection.games;
    if (q) {
      list = list.filter((g) => {
        const title = getDisplayTitle(g).toLowerCase();
        if (title.includes(q)) return true;
        if (Array.isArray(g.genres) && g.genres.some((gen) => gen.toLowerCase().includes(q))) return true;
        return false;
      });
    }

    if (sortMode === 'default') return list;

    const copy = list.slice();
    switch (sortMode) {
      case 'rating':
        copy.sort((a, b) => {
          const sa = (a.reviewPercent || 0) * Math.log10(Math.max(10, a.totalReviews || 1));
          const sb = (b.reviewPercent || 0) * Math.log10(Math.max(10, b.totalReviews || 1));
          return sb - sa;
        });
        break;
      case 'recent':
        copy.sort((a, b) => getGameUpdatedTime(b) - getGameUpdatedTime(a));
        break;
      case 'size':
        copy.sort((a, b) => (a.sizeBytes || Number.MAX_SAFE_INTEGER) - (b.sizeBytes || Number.MAX_SAFE_INTEGER));
        break;
      case 'title':
        copy.sort((a, b) => getDisplayTitle(a).localeCompare(getDisplayTitle(b), 'ru'));
        break;
    }
    return copy;
  });

  let displayedGames = $derived(filteredGames.slice(0, visibleLimit));
</script>

<div
  onscroll={() => onHoverEnd?.()}
  class="flex-1 overflow-y-auto custom-scrollbar bg-canvas"
>
  <!-- Sticky Flush Top Header -->
  <div class="sticky top-0 z-20 bg-canvas/95 backdrop-blur-md border-b border-white/[0.06]">
    <!-- Row 1: Back + Title + Count -->
    <div class="h-12 border-b border-white/[0.06] bg-panel/60 flex items-stretch justify-between gap-4">
      <button
        data-nav-item
        type="button"
        onclick={() => {
          onHoverEnd?.();
          onBack();
        }}
        class="px-5 h-full rounded-none border-r border-white/[0.06] bg-transparent hover:bg-white/[0.06] text-xs font-medium text-white/80 hover:text-white flex items-center gap-2 transition-colors cursor-pointer shrink-0"
      >
        <ArrowLeft size={15} weight="regular" />
        <span>Назад к Витрине</span>
      </button>

      <div class="px-4 flex items-center gap-3 min-w-0 flex-1">
        <h1 class="text-sm sm:text-base font-semibold text-white truncate">{collection.title}</h1>
        {#if collection.subtitle}
          <span class="text-xs text-white/45 truncate hidden md:inline">{collection.subtitle}</span>
        {/if}
      </div>

      <span class="px-6 flex items-center text-xs text-white/45 font-mono tabular-nums shrink-0">
        {filteredGames.length.toLocaleString('ru-RU')} игр
      </span>
    </div>

    <!-- Row 2: Search + Flush Sort Tabs -->
    <div class="flex flex-col sm:flex-row items-stretch justify-between bg-canvas">
      <div class="relative flex-1 sm:max-w-[360px] border-b sm:border-b-0 sm:border-r border-white/[0.06]">
        <MagnifyingGlass size={15} class="absolute left-4 top-1/2 -translate-y-1/2 text-white/40 pointer-events-none" />
        <input
          type="text"
          bind:value={query}
          placeholder="Поиск в подборке..."
          class="w-full h-10 pl-10 pr-9 rounded-none bg-transparent focus:bg-white/[0.04] text-xs text-white placeholder-white/35 focus:outline-none transition-colors"
        />
        {#if query}
          <button
            type="button"
            onclick={() => (query = '')}
            aria-label="Очистить"
            class="absolute right-3 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
          >
            <X size={13} />
          </button>
        {/if}
      </div>

      <div class="flex items-stretch overflow-x-auto no-scrollbar">
        {#each [
          { id: 'default', label: 'По умолчанию' },
          { id: 'rating', label: 'По рейтингу' },
          { id: 'recent', label: 'Новинки' },
          { id: 'size', label: 'Компактные' },
          { id: 'title', label: 'А–Я' }
        ] as opt (opt.id)}
          <button
            type="button"
            onclick={() => (sortMode = opt.id as SortMode)}
            class="h-10 px-4 rounded-none text-[11px] font-semibold uppercase tracking-[0.08em] whitespace-nowrap transition-colors cursor-pointer {sortMode === opt.id ? 'bg-white text-canvas' : 'text-white/55 hover:text-white hover:bg-white/[0.06]'}"
          >
            {opt.label}
          </button>
        {/each}
      </div>
    </div>
  </div>

  <!-- Full-width Poster Grid -->
  <div class="w-full px-6 py-6">
    {#if displayedGames.length > 0}
      <div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7 gap-3">
        {#each displayedGames as g (g.id)}
          {@const reason = collection.reasonMap?.[g.id]}
          <StorefrontPosterCard
            game={g}
            fluid={true}
            subtitle={reason || ''}
            isFavorite={isFavorite(g)}
            isInstalled={isInstalled(g)}
            onSelect={onSelectGame}
            onToggleFavorite={onToggleFavorite}
            onDismiss={onDismiss}
            onHoverStart={(gameItem, el) => onHoverStart?.(gameItem, el, reason)}
            onHoverEnd={onHoverEnd}
          />
        {/each}
      </div>

      {#if displayedGames.length < filteredGames.length}
        <div class="flex justify-center pt-6 pb-4">
          <button
            type="button"
            onclick={() => (visibleLimit += 48)}
            class="px-6 py-2.5 rounded-none border border-white/[0.08] bg-white/[0.04] hover:bg-white hover:text-canvas text-[11.5px] font-semibold uppercase tracking-[0.08em] text-white/85 transition-colors cursor-pointer"
          >
            Показать ещё ({Math.min(48, filteredGames.length - displayedGames.length)})
          </button>
        </div>
      {/if}
    {:else}
      <div class="py-16 text-center text-[13px] text-white/45">
        Ничего не найдено по запросу «{query}».
      </div>
    {/if}
  </div>
</div>
