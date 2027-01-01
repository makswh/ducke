<script lang="ts">
  import {
    X,
    Play,
    CaretLeft as ChevronLeft,
    CaretRight as ChevronRight,
    ArrowsOut as Maximize2,
    ArrowsIn as Minimize2
  } from 'phosphor-svelte';
  import type { MediaItem } from '../../types/game';

  let {
    gameTitle,
    mediaList,
    activeMedia,
    activeMediaIndex,
    isScreenshotFullscreen,
    onToggleFullscreen,
    onClose,
    onPrev,
    onNext,
    onSelectIndex
  }: {
    gameTitle: string;
    mediaList: MediaItem[];
    activeMedia: MediaItem;
    activeMediaIndex: number;
    isScreenshotFullscreen: boolean;
    onToggleFullscreen: () => void;
    onClose: () => void;
    onPrev: () => void;
    onNext: () => void;
    onSelectIndex: (idx: number, isVideo: boolean) => void;
  } = $props();

  function padIndex(n: number): string {
    return n < 10 ? `0${n}` : `${n}`;
  }
</script>

<div
  data-surface="dark"
  data-nav-zone="modal"
  class="fixed inset-0 z-[120] bg-black/98 flex flex-col select-none animate-fade-in"
  role="dialog"
  aria-modal="true"
  aria-label="Просмотрщик скриншотов"
>
  <!-- Top Flush Bar -->
  <div class="h-12 border-b border-white/[0.06] flex items-stretch justify-between flex-shrink-0">
    <div class="px-5 flex items-center gap-3 min-w-0">
      <span class="text-xs font-medium text-white/90 truncate">{gameTitle}</span>
      <span class="text-white/25">/</span>
      <span class="font-mono text-[11.5px] text-white/60 tabular-nums flex-shrink-0">
        {padIndex(activeMediaIndex + 1)} / {padIndex(mediaList.length)}
      </span>
    </div>

    <div class="flex items-stretch flex-shrink-0">
      <button
        type="button"
        class="w-12 hover:bg-white hover:text-black text-white/80 flex items-center justify-center cursor-pointer transition-colors"
        onclick={onToggleFullscreen}
        title="На весь экран"
      >
        {#if isScreenshotFullscreen}
          <Minimize2 class="w-4 h-4" />
        {:else}
          <Maximize2 class="w-4 h-4" />
        {/if}
      </button>
      <button
        type="button"
        class="w-12 hover:bg-white hover:text-black text-white/80 flex items-center justify-center cursor-pointer transition-colors"
        onclick={onClose}
        title="Закрыть [Esc]"
        aria-label="Закрыть просмотрщик"
      >
        <X class="w-4 h-4" />
      </button>
    </div>
  </div>

  <!-- Center Stage -->
  <div
    class="flex-1 relative flex items-center justify-center overflow-hidden p-4 sm:p-8"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
    role="presentation"
  >
    <img
      src={activeMedia.url}
      alt={activeMedia.name}
      class="max-w-full max-h-full object-contain select-none"
    />

    {#if mediaList.length > 1}
      <button
        type="button"
        class="absolute left-0 top-1/2 -translate-y-1/2 w-12 h-20 rounded-none bg-black/75 hover:bg-white hover:text-black text-white flex items-center justify-center cursor-pointer transition-colors"
        onclick={onPrev}
        title="Предыдущее [←]"
        aria-label="Предыдущее"
      >
        <ChevronLeft class="w-6 h-6 stroke-[2]" />
      </button>
      <button
        type="button"
        class="absolute right-0 top-1/2 -translate-y-1/2 w-12 h-20 rounded-none bg-black/75 hover:bg-white hover:text-black text-white flex items-center justify-center cursor-pointer transition-colors"
        onclick={onNext}
        title="Следующее [→]"
        aria-label="Следующее"
      >
        <ChevronRight class="w-6 h-6 stroke-[2]" />
      </button>
    {/if}
  </div>

  <!-- Bottom Flush Filmstrip -->
  {#if mediaList.length > 1}
    <div class="h-[68px] border-t border-white/[0.06] bg-black flex items-stretch justify-center gap-[2px] overflow-x-auto flex-shrink-0 px-4">
      {#each mediaList as item, idx}
        <button
          type="button"
          class="relative flex-shrink-0 h-full aspect-video rounded-none overflow-hidden bg-black cursor-pointer transition-opacity duration-150 {activeMediaIndex === idx ? 'opacity-100' : 'opacity-40 hover:opacity-85'}"
          onclick={() => onSelectIndex(idx, item.type === 'video')}
          title={item.name}
        >
          <img
            src={item.type === 'video' ? item.thumbnail : item.url}
            alt={item.name}
            class="w-full h-full object-cover"
          />
          {#if item.type === 'video'}
            <div class="absolute inset-0 bg-black/40 flex items-center justify-center text-white">
              <Play size={14} weight="fill" />
            </div>
          {/if}
          {#if activeMediaIndex === idx}
            <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}
</div>
