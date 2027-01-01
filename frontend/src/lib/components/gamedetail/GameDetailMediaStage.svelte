<script lang="ts">
  import {
    Play,
    FilmStrip as Film,
    Image as ImageIcon,
    CaretLeft as ChevronLeft,
    CaretRight as ChevronRight,
    ArrowsOut as Maximize2,
    Disc
  } from 'phosphor-svelte';
  import VideoPlayer from '../VideoPlayer.svelte';
  import type { MediaItem } from '../../types/game';

  let {
    gameTitle = '',
    mediaList = [] as MediaItem[],
    activeMedia = null as MediaItem | null,
    activeMediaIndex = $bindable(0),
    isScreenshotFullscreen = false,
    screenshotViewport = $bindable<HTMLDivElement | null>(null),
    communityOnlyMode = false,
    countryFilterActive = false,
    allowExternalTrailer = $bindable(false),
    headerBannerUrl = '',
    coverUrl = '',
    hasCover = false,
    padIndex = (n: number) => String(n).padStart(2, '0'),
    onOpenLightbox = () => {},
    onToggleFullscreen = () => {},
    onPrev = () => {},
    onNext = () => {}
  }: {
    gameTitle?: string;
    mediaList?: MediaItem[];
    activeMedia?: MediaItem | null;
    activeMediaIndex?: number;
    isScreenshotFullscreen?: boolean;
    screenshotViewport?: HTMLDivElement | null;
    communityOnlyMode?: boolean;
    countryFilterActive?: boolean;
    allowExternalTrailer?: boolean;
    headerBannerUrl?: string;
    coverUrl?: string;
    hasCover?: boolean;
    padIndex?: (n: number) => string;
    onOpenLightbox?: () => void;
    onToggleFullscreen?: () => void;
    onPrev?: () => void;
    onNext?: () => void;
  } = $props();
</script>

<div class="col-span-12 xl:col-span-8 xl:col-start-1 xl:row-start-1 xl:border-r border-b border-white/[0.06] flex flex-col min-w-0">
  <div
    data-surface="dark"
    bind:this={screenshotViewport}
    class="relative w-full aspect-video overflow-hidden group/viewer flex items-center justify-center select-none rounded-none bg-black {isScreenshotFullscreen ? 'w-screen h-screen max-w-none max-h-none' : 'max-h-[540px]'}"
  >
    {#if activeMedia?.type === 'video'}
      {#if communityOnlyMode}
        <div class="relative w-full h-full flex items-center justify-center bg-black">
          {#if activeMedia.thumbnail}
            <img src={activeMedia.thumbnail} alt={activeMedia.name} class="w-full h-full object-cover opacity-35" />
          {/if}
          <div class="absolute inset-0 flex flex-col items-center justify-center gap-2.5 px-6 text-center bg-black/55">
            <Film class="w-7 h-7 text-white/60" />
            <div class="text-sm font-medium text-white">Видеотрейлеры недоступны</div>
            <p class="text-xs text-white/65 max-w-md">
              Включён режим «Только из сообщества» — внешние видеопотоки Steam отключены. Скриншоты и превью доступны из локального и P2P-кеша.
            </p>
          </div>
        </div>
      {:else if countryFilterActive && !allowExternalTrailer}
        <div class="relative w-full h-full flex items-center justify-center bg-black">
          {#if activeMedia.thumbnail}
            <img src={activeMedia.thumbnail} alt={activeMedia.name} class="w-full h-full object-cover opacity-45" />
          {/if}
          <div class="absolute inset-0 flex flex-col items-center justify-center gap-3 px-6 text-center bg-black/55">
            <Film class="w-7 h-7 text-white/75" />
            <div class="space-y-1">
              <div class="text-sm font-medium text-white">{activeMedia.name}</div>
              <p class="text-xs text-white/70 max-w-md">
                Включён фильтр стран. Видеопоток загружается напрямую с серверов Steam (внешний трафик).
              </p>
            </div>
            <button
              type="button"
              data-nav-item
              onclick={() => (allowExternalTrailer = true)}
              class="h-9 px-5 rounded-none bg-white text-[#07080a] hover:bg-white/90 text-xs font-semibold uppercase tracking-wider inline-flex items-center gap-1.5 cursor-pointer transition-colors"
            >
              <Play class="w-3.5 h-3.5 fill-current" />
              <span>Загрузить трейлер</span>
            </button>
          </div>
        </div>
      {:else}
        <VideoPlayer
          hls={activeMedia.hls}
          mp4={activeMedia.mp4}
          webm={activeMedia.webm}
          poster={activeMedia.thumbnail}
          title={activeMedia.name}
          autoplay={false}
          controls={true}
        />
      {/if}
    {:else if activeMedia?.type === 'image'}
      <button
        type="button"
        class="w-full h-full p-0 m-0 bg-black flex items-center justify-center cursor-zoom-in"
        onclick={onOpenLightbox}
        ondblclick={onToggleFullscreen}
        aria-label="Открыть скриншот в просмотрщике"
      >
        <img
          src={activeMedia.url}
          alt={activeMedia.name}
          class="w-full h-full object-contain select-none"
        />
      </button>

      {#if mediaList.length > 1}
        <button
          type="button"
          data-nav-item
          class="absolute left-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
          onclick={onPrev}
          title="Предыдущее [←]"
          aria-label="Предыдущее медиа"
        >
          <ChevronLeft class="w-5 h-5 stroke-[2.5]" />
        </button>

        <button
          type="button"
          data-nav-item
          class="absolute right-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
          onclick={onNext}
          title="Следующее [→]"
          aria-label="Следующее медиа"
        >
          <ChevronRight class="w-5 h-5 stroke-[2.5]" />
        </button>
      {/if}

      <div class="absolute top-0 right-0 flex items-center opacity-0 group-hover/viewer:opacity-100 focus-within:opacity-100 transition-opacity duration-150 z-20">
        <button
          type="button"
          data-nav-item
          class="p-2.5 rounded-none bg-black/75 hover:bg-white hover:text-black text-white cursor-pointer transition-colors duration-150"
          onclick={onOpenLightbox}
          title="Открыть просмотрщик"
        >
          <Maximize2 class="w-4 h-4" />
        </button>
      </div>

      <div class="absolute bottom-0 left-0 px-3 py-1.5 rounded-none bg-black/80 text-[11px] font-medium text-white/85 pointer-events-none flex items-center gap-2">
        <ImageIcon class="w-3.5 h-3.5 text-white/55" />
        <span class="font-mono text-white/90 tabular-nums">{padIndex(activeMediaIndex + 1)} / {padIndex(mediaList.length)}</span>
      </div>
    {:else if headerBannerUrl}
      <img
        src={headerBannerUrl}
        alt={gameTitle}
        class="w-full h-full object-cover"
      />
    {:else if hasCover}
      <img
        src={coverUrl}
        alt={gameTitle}
        class="w-full h-full object-cover"
      />
    {:else}
      <div class="w-full h-full flex flex-col items-center justify-center p-6 text-center space-y-3">
        <div class="w-12 h-12 rounded-none bg-white/[0.04] flex items-center justify-center text-white/40">
          <Disc class="w-6 h-6 stroke-[1.5]" />
        </div>
        <div class="text-xs text-white/45">
          Нет медиаматериалов
        </div>
      </div>
    {/if}
  </div>

  <!-- Flush Edge-to-Edge Filmstrip -->
  {#if mediaList.length > 1}
    <div
      data-surface="dark"
      class="flex items-stretch gap-[2px] h-[76px] overflow-x-auto border-t border-white/[0.06] bg-[#07080a] flex-shrink-0"
      onwheel={(e) => {
        const el = e.currentTarget as HTMLDivElement;
        if (el.scrollWidth > el.clientWidth && Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
          e.preventDefault();
          el.scrollLeft += e.deltaY;
        }
      }}
    >
      {#each mediaList as item, idx}
        <button
          data-nav-item
          data-surface="dark"
          type="button"
          class="relative flex-shrink-0 h-full aspect-video rounded-none overflow-hidden bg-black transition-opacity duration-150 cursor-pointer group/thumb text-left {activeMediaIndex === idx ? 'opacity-100' : 'opacity-45 hover:opacity-85'}"
          onclick={() => (activeMediaIndex = idx)}
          title={item.name}
        >
          <img
            src={item.type === 'video' ? item.thumbnail : item.url}
            alt={item.name}
            class="w-full h-full object-cover"
          />

          {#if item.type === 'video'}
            <div class="absolute inset-0 pb-4 bg-black/30 flex items-center justify-center group-hover/thumb:bg-black/15 transition-colors duration-150">
              <div class="w-6 h-6 rounded-none bg-black/80 flex items-center justify-center text-white">
                <Play size={11} weight="fill" />
              </div>
            </div>
            <span class="absolute bottom-0 inset-x-0 text-[9px] leading-tight font-medium text-white truncate px-1.5 py-0.5 bg-black/85 rounded-none flex items-center gap-1 z-10">
              <Film class="w-2.5 h-2.5 text-white/80 shrink-0" />
              <span class="truncate">{item.name}</span>
            </span>
          {:else}
            <span class="absolute bottom-0 right-0 text-[9px] leading-tight font-mono font-medium text-white/90 px-1.5 py-0.5 bg-black/85 rounded-none z-10 tabular-nums">
              {padIndex(idx + 1)}
            </span>
          {/if}

          {#if activeMediaIndex === idx}
            <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent z-20"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}
</div>
