<script lang="ts">
  import { ArrowsClockwise, BookmarkSimple, DownloadSimple, GameController } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { sanitizeMediaUrl, formatReleaseYear, formatSteamRatingText, getRatingColor } from '../../utils/mediaUtils';

  let {
    game,
    screens = [] as string[],
    reason = '',
    isFavorite = false,
    onSelect = (g: GameEntity) => {},
    onDownload = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onCycle = () => {}
  }: {
    game: GameEntity;
    screens?: string[];
    reason?: string;
    isFavorite?: boolean;
    onSelect?: (g: GameEntity) => void;
    onDownload?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onCycle?: () => void;
  } = $props();

  let activeIdx = $state<number>(0);

  let gallery = $derived.by<string[]>(() => {
    const raw =
      screens && screens.length > 0
        ? screens
        : Array.isArray(game.screenshots) && game.screenshots.length > 0
          ? game.screenshots
          : [];
    const list = raw.slice(0, 3).map((u) => sanitizeMediaUrl(u));
    if (list.length > 0) return list;
    const fallback = sanitizeMediaUrl(game.backgroundImage || game.headerImage || '');
    return fallback ? [fallback] : [];
  });

  $effect(() => {
    const _id = game.id;
    activeIdx = 0;
  });

  let activeImg = $derived(gallery[activeIdx] || gallery[0] || '');
  let year = $derived(formatReleaseYear(game.releaseDate));
  let ratingText = $derived(formatSteamRatingText(game));
  let ratingColor = $derived(getRatingColor(game));
</script>

<section aria-label="В фокусе" class="w-full border-y border-white/[0.06]">
  <div class="px-6 h-10 border-b border-white/[0.06] bg-panel/40 flex items-center justify-between gap-4">
    <div class="flex items-center gap-2 min-w-0">
      <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55 shrink-0">В фокусе</span>
      {#if reason}
        <span class="text-[11px] text-white/25 hidden sm:inline">·</span>
        <span class="text-[12px] text-white/60 truncate">{reason}</span>
      {/if}
    </div>

    <button
      data-nav-item
      type="button"
      onclick={onCycle}
      class="h-full px-4 -mr-6 rounded-none border-l border-white/[0.06] hover:bg-white/[0.06] text-[11px] font-semibold uppercase tracking-[0.08em] text-white/60 hover:text-white inline-flex items-center gap-1.5 transition-colors cursor-pointer shrink-0"
    >
      <ArrowsClockwise size={13} weight="regular" />
      <span>Другая игра</span>
    </button>
  </div>

  <!-- Full-bleed flush 12-column Spotlight Band -->
  <div class="grid grid-cols-12 gap-0 w-full">
    <!-- Left 7 Columns: Main Media Stage + Flush 3-Thumb Strip -->
    <div class="col-span-12 lg:col-span-7 lg:border-r border-white/[0.06] bg-black flex flex-col min-w-0">
      <div
        data-surface="dark"
        role="button"
        tabindex="0"
        onclick={() => onSelect(game)}
        onkeydown={(e) => e.key === 'Enter' && onSelect(game)}
        class="relative flex-1 min-h-[220px] sm:min-h-[280px] w-full overflow-hidden bg-black cursor-pointer group"
      >
        {#if activeImg}
          <img
            src={activeImg}
            alt={getDisplayTitle(game)}
            loading="lazy"
            decoding="async"
            class="absolute inset-0 w-full h-full object-cover brightness-[0.94] group-hover:brightness-100 transition-[filter] duration-150"
          />
        {:else}
          <div class="absolute inset-0 flex items-center justify-center text-white/20">
            <GameController size={36} weight="regular" />
          </div>
        {/if}
      </div>

      {#if gallery.length > 1}
        <div data-surface="dark" class="grid grid-cols-3 gap-[2px] border-t border-white/[0.06] bg-[#07080a] flex-shrink-0">
          {#each gallery as imgUrl, idx}
            <button
              type="button"
              onclick={() => (activeIdx = idx)}
              onmouseenter={() => (activeIdx = idx)}
              class="relative aspect-[16/9] rounded-none overflow-hidden bg-black cursor-pointer transition-opacity duration-150 {activeIdx === idx ? 'opacity-100' : 'opacity-45 hover:opacity-80'}"
            >
              <img src={imgUrl} alt="" class="w-full h-full object-cover" />
              {#if activeIdx === idx}
                <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent z-10"></span>
              {/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <!-- Right 5 Columns: Info + Flush Bottom Action Bar -->
    <div class="col-span-12 lg:col-span-5 flex flex-col min-w-0 bg-canvas border-t lg:border-t-0 border-white/[0.06]">
      <div class="px-6 py-6 space-y-4 flex-1">
        <div class="space-y-1.5">
          <h3 class="text-xl sm:text-2xl font-semibold text-white tracking-tight">
            {getDisplayTitle(game)}
          </h3>
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-white/50">
            {#if game.genres && game.genres.length > 0}
              <span>{game.genres.slice(0, 3).join(' · ')}</span>
            {/if}
            {#if game.genres?.length && year}
              <span>·</span>
            {/if}
            {#if year}
              <span>{year}</span>
            {/if}
          </div>
        </div>

        {#if game.shortDescription}
          <p class="text-[13px] text-white/70 leading-relaxed line-clamp-4">
            {game.shortDescription}
          </p>
        {/if}

        <div class="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
          {#if ratingText}
            <span class={ratingColor}>
              {ratingText}
              {#if game.reviewPercent}
                <span class="font-mono text-white/45 ml-1 tabular-nums">{game.reviewPercent}%</span>
              {/if}
            </span>
          {/if}
          {#if game.sizeDisplay}
            <span class="font-mono text-white/60 tabular-nums">{game.sizeDisplay}</span>
          {/if}
          {#if game.controllerSupport?.toLowerCase() === 'full'}
            <span class="flex items-center gap-1 text-white/60">
              <GameController size={14} weight="regular" />
              <span>Геймпад</span>
            </span>
          {/if}
        </div>
      </div>

      <!-- Flush Action Bar -->
      <div class="border-t border-white/[0.06] flex items-stretch h-12 mt-auto flex-shrink-0">
        <button
          data-nav-item
          type="button"
          onclick={() => onSelect(game)}
          class="flex-1 px-5 rounded-none bg-white text-canvas hover:bg-white/90 text-[11.5px] font-semibold uppercase tracking-[0.08em] cursor-pointer transition-colors"
        >
          Открыть страницу
        </button>

        <button
          data-nav-item
          type="button"
          onclick={() => onToggleFavorite(game)}
          title={isFavorite ? 'Убрать из избранного' : 'В избранное'}
          aria-label={isFavorite ? 'Убрать из избранного' : 'В избранное'}
          class="w-12 h-full rounded-none border-l border-white/[0.06] bg-panel/60 hover:bg-white/[0.08] transition-colors cursor-pointer flex items-center justify-center {isFavorite ? 'text-accent' : 'text-white/75 hover:text-white'}"
        >
          <BookmarkSimple size={16} weight={isFavorite ? 'fill' : 'regular'} />
        </button>

        <button
          data-nav-item
          type="button"
          onclick={() => onDownload(game)}
          title="Скачать"
          aria-label="Скачать"
          class="w-12 h-full rounded-none border-l border-white/[0.06] bg-panel/60 hover:bg-white/[0.08] text-white/75 hover:text-white transition-colors cursor-pointer flex items-center justify-center"
        >
          <DownloadSimple size={16} weight="regular" />
        </button>
      </div>
    </div>
  </div>
</section>
