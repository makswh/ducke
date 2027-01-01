<script lang="ts">
  import { BookmarkSimple, EyeSlash, Check } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import {
    getVerticalCoverUrl,
    handlePortraitCoverError,
    getInitials,
    formatReleaseYear
  } from '../../utils/mediaUtils';

  let {
    game,
    title = '',
    subtitle = '',
    isFavorite = false,
    isInstalled = false,
    showDismiss = true,
    fluid = false,
    onSelect = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onDismiss = undefined as ((g: GameEntity) => void) | undefined,
    onHoverStart = undefined as ((g: GameEntity, el: HTMLElement) => void) | undefined,
    onHoverEnd = undefined as (() => void) | undefined
  }: {
    game: GameEntity;
    title?: string;
    subtitle?: string;
    isFavorite?: boolean;
    isInstalled?: boolean;
    showDismiss?: boolean;
    fluid?: boolean;
    onSelect?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onDismiss?: ((g: GameEntity) => void) | undefined;
    onHoverStart?: ((g: GameEntity, el: HTMLElement) => void) | undefined;
    onHoverEnd?: (() => void) | undefined;
  } = $props();

  const EMPTY_BROKEN_MAP: Record<string, boolean> = {};

  let cardEl: HTMLDivElement | null = $state(null);
  let allCoversFailed = $state<boolean>(false);

  let displayTitle = $derived(title || getDisplayTitle(game));
  let coverSrc = $derived(getVerticalCoverUrl(game, EMPTY_BROKEN_MAP));
  let hasCover = $derived(Boolean(coverSrc && !allCoversFailed));
  let captionMeta = $derived.by(() => {
    if (subtitle) return subtitle;
    const year = formatReleaseYear(game.releaseDate);
    const genre = game.genres && game.genres.length > 0 ? game.genres[0] : '';
    if (year && genre) return `${year} · ${genre}`;
    if (game.reviewPercent) return `${game.reviewPercent}% · ${game.sizeDisplay || ''}`.replace(/\s·\s$/, '');
    return year || genre || game.sizeDisplay || '';
  });

  function handleImgError(e: Event) {
    handlePortraitCoverError(e, game, () => {
      allCoversFailed = true;
    });
  }
</script>

<div
  data-surface={hasCover ? 'dark' : undefined}
  bind:this={cardEl}
  data-nav-item
  role="button"
  tabindex="0"
  onclick={() => {
    onHoverEnd?.();
    onSelect(game);
  }}
  onkeydown={(e) => {
    if (e.key === 'Enter') {
      onHoverEnd?.();
      onSelect(game);
    }
  }}
  onmouseenter={() => cardEl && onHoverStart?.(game, cardEl)}
  onmouseleave={() => onHoverEnd?.()}
  onmousedown={() => onHoverEnd?.()}
  class="group relative {fluid ? 'w-full' : 'flex-shrink-0 w-[176px] sm:w-[194px]'} aspect-[2/3] rounded-none overflow-hidden cursor-pointer select-none {hasCover ? 'bg-panel' : 'bg-panel border border-white/[0.06]'} text-left ring-1 ring-inset ring-transparent hover:ring-white/35 focus-visible:ring-2 focus-visible:ring-white transition-shadow duration-150 [contain:layout_style_paint]"
>
  {#if hasCover}
    <img
      src={coverSrc}
      alt={displayTitle}
      loading="lazy"
      decoding="async"
      onerror={handleImgError}
      class="absolute inset-0 w-full h-full object-cover"
    />
    <div class="absolute inset-0 bg-gradient-to-t from-black/95 via-black/30 to-transparent pointer-events-none"></div>
  {:else}
    <div class="absolute inset-0 w-full h-full flex flex-col items-center justify-center bg-panel px-3 text-center">
      <span class="text-xl font-medium text-white/30 tracking-wider">{getInitials(displayTitle)}</span>
    </div>
  {/if}

  <!-- Quiet status mark when idle (no clutter) -->
  {#if isFavorite || isInstalled}
    <div class="absolute top-0 right-0 flex items-center gap-[1px] pointer-events-none group-hover:opacity-0 transition-opacity duration-150 z-10">
      {#if isInstalled}
        <span class="w-5 h-5 rounded-none {hasCover ? 'bg-black/80 text-white/80' : 'bg-white/[0.08] text-white/80'} flex items-center justify-center" title="Установлено">
          <Check size={12} weight="bold" />
        </span>
      {/if}
      {#if isFavorite}
        <span class="w-5 h-5 rounded-none {hasCover ? 'bg-black/80' : 'bg-white/[0.08]'} flex items-center justify-center text-accent" title="В избранном">
          <BookmarkSimple size={12} weight="fill" />
        </span>
      {/if}
    </div>
  {/if}

  <!-- Subtle Quick Actions on hover/focus -->
  <div class="absolute top-0 right-0 flex items-center gap-[1px] opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 z-20">
    <button
      type="button"
      title={isFavorite ? 'Убрать из избранного' : 'В избранное'}
      aria-label={isFavorite ? 'Убрать из избранного' : 'В избранное'}
      onclick={(e) => {
        e.stopPropagation();
        onToggleFavorite(game);
      }}
      class="w-7 h-7 rounded-none {hasCover ? 'bg-black/80 hover:bg-white hover:text-black' : 'bg-white/[0.08] hover:bg-white hover:text-canvas'} flex items-center justify-center transition-colors cursor-pointer {isFavorite ? 'text-accent' : 'text-white/85'}"
    >
      <BookmarkSimple size={14} weight={isFavorite ? 'fill' : 'regular'} />
    </button>

    {#if showDismiss && onDismiss}
      <button
        type="button"
        title="Не интересно"
        aria-label="Не интересно"
        onclick={(e) => {
          e.stopPropagation();
          onHoverEnd?.();
          onDismiss(game);
        }}
        class="w-7 h-7 rounded-none {hasCover ? 'bg-black/80 hover:bg-white hover:text-black' : 'bg-white/[0.08] hover:bg-white hover:text-canvas'} text-white/75 flex items-center justify-center transition-colors cursor-pointer"
      >
        <EyeSlash size={14} weight="regular" />
      </button>
    {/if}
  </div>

  <!-- Clean Bottom Caption -->
  <div class="absolute bottom-0 inset-x-0 p-3 pointer-events-none z-10">
    <h4 class="text-[13px] font-medium text-white truncate">{displayTitle}</h4>
    {#if captionMeta}
      <span class="text-[11px] text-white/55 truncate block mt-0.5">{captionMeta}</span>
    {/if}
  </div>
</div>
