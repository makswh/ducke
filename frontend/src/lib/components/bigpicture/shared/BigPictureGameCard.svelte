<script lang="ts">
  import { DownloadSimple, GameController } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { getDisplayTitle } from '../../../utils/titleUtils';
  import {
    getInitials,
    getVerticalCoverUrl,
    handlePortraitCoverError,
    getFavoriteStatusLabel
  } from '../../../utils/mediaUtils';

  let {
    game,
    gridIndex = 0,
    isDownloading = false,
    showFavoriteStatus = false,
    isFailed = false,
    onImageFailed = (() => {}) as (key: string) => void,
    onSelect = (() => {}) as (game: any) => void,
    onFocus = (() => {}) as (game: any) => void,
    onMeasure = undefined as ((node: HTMLElement) => any) | undefined
  }: {
    game: any;
    gridIndex?: number;
    isDownloading?: boolean;
    showFavoriteStatus?: boolean;
    isFailed?: boolean;
    onImageFailed?: (key: string) => void;
    onSelect?: (game: any) => void;
    onFocus?: (game: any) => void;
    onMeasure?: (node: HTMLElement) => any;
  } = $props();

  let title = $derived(getDisplayTitle(game) || game?.rawName || 'Игра');
  let cover = $derived(getVerticalCoverUrl(game));
  let localFailed = $state(false);

  $effect(() => {
    const _ = cover;
    localFailed = false;
  });

  function measureAction(node: HTMLElement) {
    return onMeasure ? onMeasure(node) : {};
  }
</script>

<button
  data-nav-item
  data-nav-card
  data-grid-index={gridIndex}
  type="button"
  use:measureAction
  class="group relative aspect-[2/3] w-full rounded-[4px] overflow-hidden text-left cursor-pointer transition-transform duration-150 bg-[#11141c] border border-white/[0.06] focus:outline-none"
  onfocus={() => onFocus(game)}
  onmouseenter={() => onFocus(game)}
  onclick={() => {
    sound.playSelect();
    onSelect(game);
  }}
>
  {#if cover && !isFailed && !localFailed}
    <img
      src={cover}
      alt={title}
      decoding="async"
      referrerpolicy="no-referrer"
      class="w-full h-full object-cover"
      onerror={(e) =>
        handlePortraitCoverError(e, game, (k) => {
          localFailed = true;
          onImageFailed(k);
        })}
    />
  {:else}
    <div class="w-full h-full flex flex-col items-center justify-between p-3.5 text-center bg-[#11141c]">
      <div class="w-full flex justify-end">
        <GameController size={15} class="text-white/20" />
      </div>
      <div class="my-auto flex flex-col items-center space-y-1.5">
        <div class="text-xl font-bold text-white/75 tracking-tight select-none">
          {getInitials(title)}
        </div>
        <span class="text-xs font-semibold text-white line-clamp-3 leading-snug">
          {title}
        </span>
      </div>
      <span class="text-[10px] text-[#8e95a2]">Нет обложки</span>
    </div>
  {/if}

  {#if isDownloading}
    <div class="absolute top-2 right-2 w-6 h-6 rounded-[4px] bg-[#07080a]/90 text-accent flex items-center justify-center z-20" title="Загрузка">
      <DownloadSimple size={13} weight="bold" />
    </div>
  {:else if showFavoriteStatus && game?.favoriteStatus}
    <div class="absolute top-2 left-2 px-1.5 py-0.5 rounded-[4px] bg-[#07080a]/90 text-[10px] font-medium text-[#e2e8f0] z-20">
      {getFavoriteStatusLabel(game.favoriteStatus)}
    </div>
  {/if}

  <!-- Pure SteamOS poster: title overlay only on focus/hover -->
  {#if cover && !isFailed && !localFailed}
    <div class="absolute inset-x-0 bottom-0 px-2.5 py-2 bg-gradient-to-t from-[#07080a]/95 via-[#07080a]/75 to-transparent opacity-0 group-hover:opacity-100 group-focus:opacity-100 group-[.gamepad-focused]:opacity-100 transition-opacity duration-150 z-10">
      <span class="block text-xs font-semibold text-white truncate">{title}</span>
    </div>
  {/if}
</button>
