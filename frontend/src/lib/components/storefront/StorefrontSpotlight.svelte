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

<section aria-label="В фокусе" class="space-y-3.5">
  <div class="flex items-center justify-between gap-4">
    <div class="flex items-center gap-2 min-w-0">
      <span class="text-[12px] font-medium text-white/50 uppercase tracking-wider shrink-0">В фокусе</span>
      {#if reason}
        <span class="text-[11px] text-white/25 hidden sm:inline">·</span>
        <span class="text-[12px] text-white/60 truncate">{reason}</span>
      {/if}
    </div>

    <button
      type="button"
      onclick={onCycle}
      class="flex items-center gap-1.5 text-[12px] text-white/50 hover:text-white transition-colors cursor-pointer"
    >
      <ArrowsClockwise size={14} weight="regular" />
      <span>Другая игра</span>
    </button>
  </div>

  <!-- Single flat tonal band (no border, no shadow, no nested boxes) -->
  <div class="rounded-[10px] bg-white/[0.025] p-4 sm:p-6">
    <div class="grid grid-cols-12 gap-5 lg:gap-7 items-center">
      <!-- Left Media -->
      <div class="col-span-12 lg:col-span-7 space-y-2.5">
        <div
          data-surface="dark"
          role="button"
          tabindex="0"
          onclick={() => onSelect(game)}
          onkeydown={(e) => e.key === 'Enter' && onSelect(game)}
          class="relative aspect-[16/9] w-full rounded-[8px] overflow-hidden bg-black/50 cursor-pointer group"
        >
          {#if activeImg}
            <img
              src={activeImg}
              alt={getDisplayTitle(game)}
              loading="lazy"
              decoding="async"
              class="w-full h-full object-cover brightness-[0.94] group-hover:brightness-100 transition-[filter] duration-150"
            />
          {:else}
            <div class="w-full h-full flex items-center justify-center text-white/20">
              <GameController size={36} weight="regular" />
            </div>
          {/if}
        </div>

        {#if gallery.length > 1}
          <div class="grid grid-cols-3 gap-2">
            {#each gallery as imgUrl, idx}
              <button
                type="button"
                onclick={() => (activeIdx = idx)}
                onmouseenter={() => (activeIdx = idx)}
                class="aspect-[16/9] rounded-[6px] overflow-hidden bg-black/40 cursor-pointer transition-opacity duration-150 {activeIdx === idx ? 'opacity-100' : 'opacity-45 hover:opacity-80'}"
              >
                <img src={imgUrl} alt="" class="w-full h-full object-cover" />
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <!-- Right Info -->
      <div class="col-span-12 lg:col-span-5 space-y-4">
        <div class="space-y-1.5">
          <h3 class="text-xl sm:text-2xl font-medium text-white tracking-tight">
            {getDisplayTitle(game)}
          </h3>
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-white/50">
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
          <p class="text-[13px] text-white/65 leading-relaxed line-clamp-4">
            {game.shortDescription}
          </p>
        {/if}

        <div class="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[12px]">
          {#if ratingText}
            <span class={ratingColor}>
              {ratingText}
              {#if game.reviewPercent}
                <span class="font-mono text-white/45 ml-1 tabular-nums">{game.reviewPercent}%</span>
              {/if}
            </span>
          {/if}
          {#if game.sizeDisplay}
            <span class="font-mono text-white/55 tabular-nums">{game.sizeDisplay}</span>
          {/if}
          {#if game.controllerSupport?.toLowerCase() === 'full'}
            <span class="flex items-center gap-1 text-white/55">
              <GameController size={14} weight="regular" />
              <span>Геймпад</span>
            </span>
          {/if}
        </div>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            onclick={() => onSelect(game)}
            class="h-10 px-5 rounded-[6px] bg-white text-canvas font-medium text-[12.5px] hover:bg-white/90 transition-colors cursor-pointer"
          >
            Открыть страницу
          </button>

          <button
            type="button"
            onclick={() => onToggleFavorite(game)}
            title={isFavorite ? 'Убрать из избранного' : 'В избранное'}
            aria-label={isFavorite ? 'Убрать из избранного' : 'В избранное'}
            class="h-10 w-10 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] transition-colors cursor-pointer flex items-center justify-center {isFavorite ? 'text-accent' : 'text-white/80 hover:text-white'}"
          >
            <BookmarkSimple size={16} weight={isFavorite ? 'fill' : 'regular'} />
          </button>

          <button
            type="button"
            onclick={() => onDownload(game)}
            title="Скачать"
            aria-label="Скачать"
            class="h-10 w-10 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white/80 hover:text-white transition-colors cursor-pointer flex items-center justify-center"
          >
            <DownloadSimple size={16} weight="regular" />
          </button>
        </div>
      </div>
    </div>
  </div>
</section>
