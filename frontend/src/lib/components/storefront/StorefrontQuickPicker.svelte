<script lang="ts">
  import { untrack } from 'svelte';
  import { Shuffle, BookmarkSimple, GameController, ArrowRight } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import { STOREFRONT_CATEGORIES } from '../../utils/storefrontHelpers';
  import { pickRandomDiscoveryGame, type QuickPickerFilters } from '../../utils/storefrontRecommendations';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { sanitizeMediaUrl, formatReleaseYear } from '../../utils/mediaUtils';

  let {
    games = [] as GameEntity[],
    isExcluded = (g: GameEntity) => false,
    isFavorite = (g: GameEntity) => false,
    onSelectGame = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onHoverStart = undefined as ((g: GameEntity, el: HTMLElement) => void) | undefined,
    onHoverEnd = undefined as (() => void) | undefined
  }: {
    games?: GameEntity[];
    isExcluded?: (g: GameEntity) => boolean;
    isFavorite?: (g: GameEntity) => boolean;
    onSelectGame?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onHoverStart?: ((g: GameEntity, el: HTMLElement) => void) | undefined;
    onHoverEnd?: (() => void) | undefined;
  } = $props();

  let selectedGenreId = $state<string>('all');
  let maxSizeGb = $state<number>(0); // 0 = any, 10, 40
  let gamepadOnly = $state<boolean>(false);
  let highRatedOnly = $state<boolean>(true);

  let pickedGame = $state<GameEntity | null>(null);
  let totalMatches = $state<number>(0);
  let historyIds = new Set<number>();
  let resultCardEl: HTMLDivElement | null = $state(null);
  let lastFilterKey = '';

  let filters = $derived<QuickPickerFilters>({
    genreId: selectedGenreId,
    maxSizeGb,
    gamepadOnly,
    highRatedOnly
  });

  function rollGame() {
    if (!games || games.length === 0) {
      pickedGame = null;
      totalMatches = 0;
      return;
    }
    const res = pickRandomDiscoveryGame(games, filters, historyIds, isExcluded);
    totalMatches = res.totalMatches;
    pickedGame = res.game;
    if (res.game) {
      if (historyIds.size > 40) historyIds.clear();
      historyIds.add(res.game.id);
    }
  }

  // Auto-pick once games arrive, or re-roll cleanly when filters change (not on background catalog updates)
  $effect(() => {
    const len = games.length;
    const filterKey = `${selectedGenreId}|${maxSizeGb}|${gamepadOnly}|${highRatedOnly}`;
    if (len === 0) {
      pickedGame = null;
      totalMatches = 0;
      lastFilterKey = '';
      return;
    }
    const currentPicked = untrack(() => pickedGame);
    if (!currentPicked || filterKey !== lastFilterKey) {
      lastFilterKey = filterKey;
      historyIds.clear();
      rollGame();
    }
  });

  const genreChips = [
    { id: 'all', label: 'Любой жанр' },
    ...STOREFRONT_CATEGORIES.slice(0, 6).map((c) => ({ id: c.id, label: c.label }))
  ];
</script>

{#if games.length > 0}
  <section aria-label="Во что поиграть" class="w-full border-b border-white/[0.06]">
    <!-- Header Bar -->
    <div class="px-6 h-10 border-b border-white/[0.06] bg-panel/40 flex items-center justify-between gap-4">
      <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55">Во что поиграть?</span>
      {#if totalMatches > 0}
        <span class="text-[11px] font-mono text-white/40 tabular-nums">
          Подходит игр: {totalMatches.toLocaleString('ru-RU')}
        </span>
      {/if}
    </div>

    <!-- Filter Strip -->
    <div class="px-6 py-3 border-b border-white/[0.06] bg-canvas flex flex-wrap items-center gap-1">
      {#each genreChips as chip (chip.id)}
        <button
          type="button"
          onclick={() => (selectedGenreId = chip.id)}
          class="px-3 py-1.5 rounded-none text-[11.5px] transition-colors cursor-pointer {selectedGenreId === chip.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/60 hover:text-white hover:bg-white/[0.08]'}"
        >
          {chip.label}
        </button>
      {/each}

      <span class="w-px h-4 bg-white/[0.08] mx-1 hidden sm:inline-block"></span>

      {#each [
        { val: 0, label: 'Любой размер' },
        { val: 10, label: 'до 10 ГБ' },
        { val: 40, label: 'до 40 ГБ' }
      ] as sizeOpt (sizeOpt.val)}
        <button
          type="button"
          onclick={() => (maxSizeGb = sizeOpt.val)}
          class="px-3 py-1.5 rounded-none text-[11.5px] transition-colors cursor-pointer {maxSizeGb === sizeOpt.val ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/60 hover:text-white hover:bg-white/[0.08]'}"
        >
          {sizeOpt.label}
        </button>
      {/each}

      <span class="w-px h-4 bg-white/[0.08] mx-1 hidden sm:inline-block"></span>

      <button
        type="button"
        onclick={() => (gamepadOnly = !gamepadOnly)}
        class="px-3 py-1.5 rounded-none text-[11.5px] transition-colors cursor-pointer flex items-center gap-1.5 {gamepadOnly ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/60 hover:text-white hover:bg-white/[0.08]'}"
      >
        <GameController size={13} weight="regular" />
        <span>Геймпад</span>
      </button>

      <button
        type="button"
        onclick={() => (highRatedOnly = !highRatedOnly)}
        class="px-3 py-1.5 rounded-none text-[11.5px] transition-colors cursor-pointer {highRatedOnly ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/60 hover:text-white hover:bg-white/[0.08]'}"
      >
        80%+ рейтинг
      </button>
    </div>

    <!-- Flush Result Row -->
    {#if pickedGame}
      {@const g = pickedGame}
      {@const thumb = sanitizeMediaUrl(g.headerImage || g.backgroundImage || g.capsuleImage || '')}
      {@const fav = isFavorite(g)}
      {@const year = formatReleaseYear(g.releaseDate)}

      <div
        bind:this={resultCardEl}
        role="button"
        tabindex="0"
        onclick={() => {
          onHoverEnd?.();
          onSelectGame(g);
        }}
        onkeydown={(e) => {
          if (e.key === 'Enter') {
            onHoverEnd?.();
            onSelectGame(g);
          }
        }}
        onmouseenter={() => resultCardEl && onHoverStart?.(g, resultCardEl)}
        onmouseleave={() => onHoverEnd?.()}
        onmousedown={() => onHoverEnd?.()}
        class="group bg-panel/25 hover:bg-white/[0.035] flex flex-col sm:flex-row items-stretch justify-between transition-colors duration-150 cursor-pointer"
      >
        <div class="flex flex-col sm:flex-row items-stretch sm:items-center min-w-0 flex-1">
          <div class="w-full sm:w-[220px] aspect-[460/215] rounded-none overflow-hidden bg-black flex-shrink-0">
            {#if thumb}
              <img src={thumb} alt={getDisplayTitle(g)} class="w-full h-full object-cover" />
            {:else}
              <div class="w-full h-full flex items-center justify-center text-white/20">
                <GameController size={24} />
              </div>
            {/if}
          </div>

          <div class="px-5 py-4 min-w-0 flex-1 flex flex-col justify-center space-y-1">
            <div class="flex items-center gap-2">
              <h4 class="text-[15px] font-medium text-white truncate">{getDisplayTitle(g)}</h4>
              {#if year}
                <span class="text-[11px] font-mono text-white/40 shrink-0 tabular-nums">{year}</span>
              {/if}
            </div>

            {#if g.shortDescription}
              <p class="text-[12px] text-white/55 line-clamp-1 sm:line-clamp-2 leading-relaxed">
                {g.shortDescription}
              </p>
            {/if}

            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-white/45 pt-0.5">
              {#if g.genres && g.genres.length > 0}
                <span>{g.genres.slice(0, 3).join(' · ')}</span>
              {/if}
              {#if g.reviewPercent}
                <span class="font-mono text-accent tabular-nums">{g.reviewPercent}%</span>
              {/if}
              {#if g.sizeDisplay}
                <span class="font-mono tabular-nums">{g.sizeDisplay}</span>
              {/if}
            </div>
          </div>
        </div>

        <div class="border-t sm:border-t-0 sm:border-l border-white/[0.06] flex items-stretch flex-shrink-0">
          <button
            type="button"
            onclick={(e) => {
              e.stopPropagation();
              onToggleFavorite(g);
            }}
            title={fav ? 'Убрать из избранного' : 'В избранное'}
            aria-label={fav ? 'Убрать из избранного' : 'В избранное'}
            class="w-12 min-h-[44px] rounded-none hover:bg-white/[0.08] flex items-center justify-center transition-colors cursor-pointer {fav ? 'text-accent' : 'text-white/75 hover:text-white'}"
          >
            <BookmarkSimple size={15} weight={fav ? 'fill' : 'regular'} />
          </button>

          <button
            type="button"
            onclick={(e) => {
              e.stopPropagation();
              rollGame();
            }}
            class="px-4 min-h-[44px] rounded-none border-l border-white/[0.06] hover:bg-white/[0.08] text-xs font-medium text-white/80 hover:text-white inline-flex items-center gap-1.5 transition-colors cursor-pointer flex-1 sm:flex-initial justify-center"
          >
            <Shuffle size={14} weight="regular" />
            <span>Другая</span>
          </button>

          <button
            type="button"
            onclick={(e) => {
              e.stopPropagation();
              onHoverEnd?.();
              onSelectGame(g);
            }}
            class="px-5 min-h-[44px] rounded-none border-l border-white/[0.06] bg-white text-canvas hover:bg-white/90 text-[11.5px] font-semibold uppercase tracking-[0.08em] inline-flex items-center gap-1.5 transition-colors cursor-pointer flex-1 sm:flex-initial justify-center"
          >
            <span>Открыть</span>
            <ArrowRight size={13} weight="bold" />
          </button>
        </div>
      </div>
    {:else}
      <div class="px-6 py-8 text-center text-xs text-white/45 bg-panel/20">
        По выбранным фильтрам игр не найдено. Попробуйте ослабить ограничения.
      </div>
    {/if}
  </section>
{/if}
