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
  class="flex-1 overflow-y-auto custom-scrollbar"
>
  <div class="max-w-[1440px] mx-auto px-5 sm:px-8 py-6 space-y-6">
    <!-- Top Header & Controls (no borders, no nested boxes) -->
    <div class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onclick={() => {
              onHoverEnd?.();
              onBack();
            }}
            class="flex items-center gap-2 px-3.5 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[12.5px] text-white/80 hover:text-white transition-colors cursor-pointer shrink-0"
          >
            <ArrowLeft size={15} weight="regular" />
            <span>Назад к Витрине</span>
          </button>

          <div class="min-w-0">
            <h1 class="text-lg sm:text-xl font-medium text-white truncate">{collection.title}</h1>
            {#if collection.subtitle}
              <p class="text-[12px] text-white/45 truncate">{collection.subtitle}</p>
            {/if}
          </div>
        </div>

        <span class="text-[12px] text-white/40 font-mono tabular-nums">
          {filteredGames.length.toLocaleString('ru-RU')} игр
        </span>
      </div>

      <!-- Search + Sort Strip -->
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="relative w-full sm:w-[280px]">
          <MagnifyingGlass size={15} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/40 pointer-events-none" />
          <input
            type="text"
            bind:value={query}
            placeholder="Поиск в подборке..."
            class="w-full h-9 pl-9 pr-8 rounded-[6px] bg-white/[0.04] text-[12.5px] text-white placeholder-white/35 focus:outline-none focus:bg-white/[0.07] transition-colors"
          />
          {#if query}
            <button
              type="button"
              onclick={() => (query = '')}
              aria-label="Очистить"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
            >
              <X size={13} />
            </button>
          {/if}
        </div>

        <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar">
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
              class="px-3 py-1.5 rounded-[6px] text-[11.5px] whitespace-nowrap transition-colors cursor-pointer {sortMode === opt.id ? 'bg-white text-[#07080a] font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
            >
              {opt.label}
            </button>
          {/each}
        </div>
      </div>
    </div>

    <!-- Grid -->
    {#if displayedGames.length > 0}
      <div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 gap-x-4 gap-y-5">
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
        <div class="flex justify-center pt-4 pb-6">
          <button
            type="button"
            onclick={() => (visibleLimit += 48)}
            class="px-5 py-2.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.1] text-[12.5px] font-medium text-white/80 hover:text-white transition-colors cursor-pointer"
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
