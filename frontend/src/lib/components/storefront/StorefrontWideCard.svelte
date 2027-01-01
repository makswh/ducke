<script lang="ts">
  import { BookmarkSimple, EyeSlash, GameController } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { sanitizeMediaUrl } from '../../utils/mediaUtils';

  let {
    game,
    reason = '',
    isFavorite = false,
    onSelect = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onDismiss = (g: GameEntity) => {},
    onHoverStart = undefined as ((g: GameEntity, el: HTMLElement, reason?: string) => void) | undefined,
    onHoverEnd = undefined as (() => void) | undefined
  }: {
    game: GameEntity;
    reason?: string;
    isFavorite?: boolean;
    onSelect?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onDismiss?: (g: GameEntity) => void;
    onHoverStart?: ((g: GameEntity, el: HTMLElement, reason?: string) => void) | undefined;
    onHoverEnd?: (() => void) | undefined;
  } = $props();

  let cardEl: HTMLDivElement | null = $state(null);
  let imgFailed = $state<boolean>(false);

  let displayTitle = $derived(getDisplayTitle(game));
  let artUrl = $derived(
    sanitizeMediaUrl(
      game.headerImage || game.backgroundImage || game.screenshots?.[0] || game.capsuleImage || ''
    )
  );
  let hasArt = $derived(Boolean(artUrl && !imgFailed));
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
  onmouseenter={() => cardEl && onHoverStart?.(game, cardEl, reason)}
  onmouseleave={() => onHoverEnd?.()}
  onmousedown={() => onHoverEnd?.()}
  class="group flex-shrink-0 w-[290px] sm:w-[330px] cursor-pointer select-none text-left"
>
  <!-- Steam Header 460x215 Art (sharp SteamOS 3) -->
  <div data-surface={hasArt ? 'dark' : undefined} class="relative aspect-[460/215] w-full rounded-none overflow-hidden ring-1 ring-inset ring-transparent group-hover:ring-white/30 transition-shadow duration-150 {hasArt ? 'bg-panel' : 'bg-panel border border-white/[0.06]'}">
    {#if hasArt}
      <img
        src={artUrl}
        alt={displayTitle}
        loading="lazy"
        decoding="async"
        onerror={() => (imgFailed = true)}
        class="w-full h-full object-cover"
      />
      <div class="absolute inset-0 bg-black/10 group-hover:bg-transparent transition-colors duration-150 pointer-events-none"></div>
    {:else}
      <div class="w-full h-full flex items-center justify-center bg-panel text-white/25">
        <GameController size={30} weight="regular" />
      </div>
    {/if}

    {#if isFavorite}
      <div class="absolute top-0 right-0 pointer-events-none group-hover:opacity-0 transition-opacity duration-150">
        <span class="w-6 h-6 rounded-none {hasArt ? 'bg-black/80' : 'bg-white/[0.08]'} flex items-center justify-center text-accent">
          <BookmarkSimple size={13} weight="fill" />
        </span>
      </div>
    {/if}

    <div class="absolute top-0 right-0 flex items-center gap-[1px] opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 z-10">
      <button
        type="button"
        title={isFavorite ? 'Убрать из избранного' : 'В избранное'}
        aria-label={isFavorite ? 'Убрать из избранного' : 'В избранное'}
        onclick={(e) => {
          e.stopPropagation();
          onToggleFavorite(game);
        }}
        class="w-7 h-7 rounded-none {hasArt ? 'bg-black/80 hover:bg-white hover:text-black' : 'bg-white/[0.08] hover:bg-white hover:text-canvas'} flex items-center justify-center transition-colors cursor-pointer {isFavorite ? 'text-accent' : 'text-white/85'}"
      >
        <BookmarkSimple size={14} weight={isFavorite ? 'fill' : 'regular'} />
      </button>

      <button
        type="button"
        title="Не интересно"
        aria-label="Не интересно"
        onclick={(e) => {
          e.stopPropagation();
          onHoverEnd?.();
          onDismiss(game);
        }}
        class="w-7 h-7 rounded-none {hasArt ? 'bg-black/80 hover:bg-white hover:text-black' : 'bg-white/[0.08] hover:bg-white hover:text-canvas'} text-white/75 flex items-center justify-center transition-colors cursor-pointer"
      >
        <EyeSlash size={14} weight="regular" />
      </button>
    </div>
  </div>

  <!-- Clean Open Caption Below -->
  <div class="pt-2.5 px-0.5 space-y-0.5">
    <h4 class="text-[13.5px] font-medium text-white/90 group-hover:text-white truncate transition-colors">
      {displayTitle}
    </h4>
    <div class="flex items-center justify-between gap-2 text-[11.5px]">
      <span class="text-white/45 truncate">{reason || (game.genres?.[0] ?? '')}</span>
      {#if game.sizeDisplay}
        <span class="text-white/35 font-mono text-[11px] shrink-0 tabular-nums">{game.sizeDisplay}</span>
      {/if}
    </div>
  </div>
</div>
