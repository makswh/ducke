<script lang="ts">
  import { DownloadSimple as Download, GameController } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { getDisplayTitle } from '../../../utils/titleUtils';
  import {
    getInitials,
    getVerticalCoverUrl,
    handlePortraitCoverError,
    getFavoriteStatusLabel,
    getFavoriteStatusTextClass
  } from '../../../utils/mediaUtils';

  let {
    game,
    gridIndex = 0,
    isDownloading = false,
    showFavoriteStatus = false,
    isFailed = false,
    onImageFailed = (() => {}) as (key: string) => void,
    onSelect = (() => {}) as (game: any) => void,
    onMeasure = undefined as ((node: HTMLElement) => any) | undefined
  }: {
    game: any;
    gridIndex?: number;
    isDownloading?: boolean;
    showFavoriteStatus?: boolean;
    isFailed?: boolean;
    onImageFailed?: (key: string) => void;
    onSelect?: (game: any) => void;
    onMeasure?: (node: HTMLElement) => any;
  } = $props();

  let title = $derived(getDisplayTitle(game) || game?.rawName || 'Игра');
  let cover = $derived(getVerticalCoverUrl(game));

  function measureAction(node: HTMLElement) {
    return onMeasure ? onMeasure(node) : {};
  }
</script>

<button
  data-nav-item
  data-grid-index={gridIndex}
  type="button"
  use:measureAction
  class="group relative flex flex-col rounded-[14px] overflow-hidden text-left cursor-pointer transition-all duration-150 focus:scale-[1.04] focus:ring-2 focus:ring-white focus:outline-none focus:z-20 hover:scale-[1.02] bg-[#0d1117] border border-white/[0.06] focus:border-white"
  onclick={() => {
    sound.playSelect();
    onSelect(game);
  }}
>
  <div class="relative aspect-[2/3] w-full bg-[#11141c] overflow-hidden">
    {#if cover && !isFailed}
      <img
        src={cover}
        alt={title}
        decoding="async"
        referrerpolicy="no-referrer"
        class="w-full h-full object-cover transition-transform duration-300 group-hover:scale-103"
        onerror={(e) =>
          handlePortraitCoverError(e, game, (k) => {
            onImageFailed(k);
          })}
      />
    {:else}
      <div class="w-full h-full flex flex-col items-center justify-between p-4 text-center bg-gradient-to-b from-[#181d28] via-[#10141d] to-[#0a0c12]">
        <div class="w-full flex justify-end">
          <GameController size={16} class="text-white/20" />
        </div>
        <div class="my-auto flex flex-col items-center space-y-2">
          <div class="text-2xl font-black text-white/75 tracking-tight select-none">
            {getInitials(title)}
          </div>
          <span class="text-xs font-bold text-[#e2e8f0] line-clamp-3 leading-snug px-1">
            {title}
          </span>
        </div>
        <div class="w-full text-center">
          <span class="text-[9px] font-mono uppercase tracking-widest text-[#64748b]">Без обложки</span>
        </div>
      </div>
    {/if}

    {#if isDownloading}
      <div class="absolute top-2.5 right-2.5 px-2 py-0.5 rounded-[6px] bg-[#07080a]/90 text-sky-400 text-[9px] font-bold tracking-wider flex items-center gap-1 z-20">
        <Download class="w-3 h-3" />
        <span>СКАЧИВАЕТСЯ</span>
      </div>
    {:else if showFavoriteStatus && game?.favoriteStatus}
      <div class="absolute top-2.5 left-2.5 px-2 py-0.5 rounded-[6px] bg-[#07080a]/90 text-[10px] font-semibold z-20 {getFavoriteStatusTextClass(game.favoriteStatus)}">
        {getFavoriteStatusLabel(game.favoriteStatus)}
      </div>
    {/if}

    {#if game?.reviewPercent && game.reviewPercent > 0}
      <div class="absolute bottom-2 left-2 px-1.5 py-0.5 rounded-[6px] bg-[#07080a]/90 text-[10px] font-mono font-bold z-20 {game.reviewPercent >= 70 ? 'text-sky-400' : 'text-[#94a3b8]'}">
        ★ {game.reviewPercent}%
      </div>
    {/if}

    {#if game?.sizeDisplay}
      <div class="absolute bottom-2 right-2 px-1.5 py-0.5 rounded-[6px] bg-[#07080a]/90 text-[10px] font-mono text-white/90 z-20">
        {game.sizeDisplay}
      </div>
    {/if}
  </div>

  <div class="p-3 bg-[#07080a] flex flex-col space-y-1">
    <span class="text-xs font-bold text-white truncate group-hover:text-sky-400 transition-colors">
      {title}
    </span>
    {#if Array.isArray(game?.genres) && game.genres.length > 0}
      <span class="text-[10px] text-[#64748b] truncate">
        {game.genres.slice(0, 2).join(' · ')}
      </span>
    {:else if game?.sourceType === 'torrent' || game?.magnetUri}
      <span class="text-[10px] text-sky-400/75 font-mono truncate">Торрент</span>
    {:else}
      <span class="text-[10px] text-[#64748b] font-mono truncate">Каталог</span>
    {/if}
  </div>
</button>
