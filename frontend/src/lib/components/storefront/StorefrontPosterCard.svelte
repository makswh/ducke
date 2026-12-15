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

  let cardEl: HTMLDivElement | null = $state(null);
  let brokenMap = $state<Record<string, boolean>>({});
  let allCoversFailed = $state<boolean>(false);

  let displayTitle = $derived(title || getDisplayTitle(game));
  let coverSrc = $derived(getVerticalCoverUrl(game, brokenMap));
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
  class="group relative {fluid ? 'w-full' : 'flex-shrink-0 w-[176px] sm:w-[194px]'} aspect-[2/3] rounded-[8px] overflow-hidden cursor-pointer select-none bg-[#0e1118] text-left transition-opacity duration-150"
>
  {#if coverSrc && !allCoversFailed}
    <img
      src={coverSrc}
      alt={displayTitle}
      loading="lazy"
      decoding="async"
      onerror={handleImgError}
      class="absolute inset-0 w-full h-full object-cover brightness-[0.9] group-hover:brightness-100 transition-[filter] duration-150"
    />
  {:else}
    <div class="absolute inset-0 w-full h-full flex flex-col items-center justify-center bg-[#111520] px-3 text-center">
      <span class="text-xl font-medium text-white/30 tracking-wider">{getInitials(displayTitle)}</span>
    </div>
  {/if}

  <div class="absolute inset-0 bg-gradient-to-t from-black/90 via-black/25 to-transparent pointer-events-none"></div>

  <!-- Quiet status mark when idle (no clutter) -->
  {#if isFavorite || isInstalled}
    <div class="absolute top-2.5 right-2.5 flex items-center gap-1.5 pointer-events-none group-hover:opacity-0 transition-opacity duration-150 z-10">
      {#if isInstalled}
        <span class="w-5 h-5 rounded-[5px] bg-black/60 flex items-center justify-center text-white/75" title="Установлено">
          <Check size={12} weight="bold" />
        </span>
      {/if}
      {#if isFavorite}
        <span class="w-5 h-5 rounded-[5px] bg-black/60 flex items-center justify-center text-[#66c0f4]" title="В избранном">
          <BookmarkSimple size={12} weight="fill" />
        </span>
      {/if}
    </div>
  {/if}

  <!-- Subtle Quick Actions on hover/focus -->
  <div class="absolute top-2.5 right-2.5 flex items-center gap-1 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 z-20">
    <button
      type="button"
      title={isFavorite ? 'Убрать из избранного' : 'В избранное'}
      aria-label={isFavorite ? 'Убрать из избранного' : 'В избранное'}
      onclick={(e) => {
        e.stopPropagation();
        onToggleFavorite(game);
      }}
      class="w-7 h-7 rounded-[6px] bg-black/70 hover:bg-black/90 flex items-center justify-center transition-colors cursor-pointer {isFavorite ? 'text-[#66c0f4]' : 'text-white/80 hover:text-white'}"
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
        class="w-7 h-7 rounded-[6px] bg-black/70 hover:bg-black/90 text-white/70 hover:text-white flex items-center justify-center transition-colors cursor-pointer"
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
