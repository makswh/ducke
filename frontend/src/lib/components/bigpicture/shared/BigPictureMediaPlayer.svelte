<script module lang="ts">
  import type { SteamMovie } from '../../../types/game';

  export interface UnifiedMediaItem {
    type: 'video' | 'screenshot';
    title: string;
    url: string;
    thumb?: string;
    movie?: SteamMovie;
  }
</script>

<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import type Hls from 'hls.js';
  import { loadHls } from '../../../utils/hlsLoader';
  import {
    Play,
    Pause,
    SpeakerHigh as Volume2,
    SpeakerSlash as VolumeX,
    CaretLeft as ChevronLeft,
    CaretRight as ChevronRight,
    ArrowDown,
    FilmStrip as Film,
    Image as ImageIcon
  } from 'phosphor-svelte';
  import { getGlyphLabel } from '../../../navigation/controllerGlyphs';
  import { inputStore } from '../../../navigation/inputStore.svelte';
  import { sound } from '../../../navigation/audio';
  import { gamepad } from '../../../navigation/gamepad';
  import { sanitizeMediaUrl, pickMovieSource } from '../../../utils/mediaUtils';

  let {
    gameKey = 0 as number | string,
    backdropUrl = '',
    movies = [] as SteamMovie[],
    screenshots = [] as string[],
    ambientEnabled = true,
    ambientDelayMs = 2500,
    pauseBackground = false,
    isTheaterMode = $bindable(false),
    onHasMediaChange = (() => {}) as (hasMedia: boolean) => void
  }: {
    gameKey?: number | string;
    backdropUrl?: string;
    movies?: SteamMovie[];
    screenshots?: string[];
    ambientEnabled?: boolean;
    ambientDelayMs?: number;
    pauseBackground?: boolean;
    isTheaterMode?: boolean;
    onHasMediaChange?: (hasMedia: boolean) => void;
  } = $props();

  let videoEl: HTMLVideoElement | null = $state(null);
  let hlsInstance: Hls | null = null;
  let lastLoadedSource = '';
  let playPromise: Promise<void> | null = null;
  let trailerTimer: ReturnType<typeof setTimeout> | null = null;

  let isAmbientActive = $state<boolean>(false);
  let isAmbientTimerElapsed = $state<boolean>(false);
  let isVideoMuted = $state<boolean>(true);
  let isVideoPlaying = $state<boolean>(true);
  let videoHasRenderedFrame = $state<boolean>(false);
  let currentMediaIndex = $state<number>(0);
  let lastTrackedKey: number | string | null = null;
  let theaterEnterTimestamp = 0;

  let cleanMovies = $derived.by<SteamMovie[]>(() => {
    if (!Array.isArray(movies)) return [];
    return movies.filter((m) => m && (m.mp4 || m.webm || m.hls));
  });

  let cleanScreenshots = $derived.by<string[]>(() => {
    if (!Array.isArray(screenshots)) return [];
    return screenshots
      .map((s: any) => (typeof s === 'string' ? s : s?.url))
      .filter((s: string) => typeof s === 'string' && s.trim() !== '')
      .map((s: string) => sanitizeMediaUrl(s));
  });

  let unifiedMediaList = $derived.by<UnifiedMediaItem[]>(() => {
    const list: UnifiedMediaItem[] = [];
    cleanMovies.forEach((m, idx) => {
      const src = pickMovieSource(m);
      if (src) {
        list.push({
          type: 'video',
          title: m.name || `Трейлер ${idx + 1}`,
          url: src,
          thumb: sanitizeMediaUrl(m.thumbnail || ''),
          movie: m
        });
      }
    });
    cleanScreenshots.forEach((sc, idx) => {
      list.push({
        type: 'screenshot',
        title: `Скриншот ${idx + 1}`,
        url: sc,
        thumb: sc
      });
    });
    return list;
  });

  let videoCount = $derived(unifiedMediaList.filter((m) => m.type === 'video').length);

  let activeMedia = $derived.by<UnifiedMediaItem | null>(() => {
    if (unifiedMediaList.length === 0) return null;
    const idx = ((currentMediaIndex % unifiedMediaList.length) + unifiedMediaList.length) % unifiedMediaList.length;
    return unifiedMediaList[idx] || null;
  });

  let activeVideoUrl = $derived.by<string>(() => {
    if (isTheaterMode) {
      return activeMedia?.type === 'video' ? activeMedia.url : '';
    }
    const firstVideo = unifiedMediaList.find((m) => m.type === 'video');
    return firstVideo ? firstVideo.url : '';
  });

  let activeVideoPoster = $derived.by<string>(() => {
    if (isTheaterMode && activeMedia?.type === 'video') {
      return activeMedia.thumb || '';
    }
    const firstVideo = unifiedMediaList.find((m) => m.type === 'video');
    return firstVideo?.thumb || '';
  });

  $effect(() => {
    onHasMediaChange(unifiedMediaList.length > 0);
  });

  function destroyHls() {
    if (hlsInstance) {
      try {
        hlsInstance.stopLoad();
        hlsInstance.detachMedia();
        hlsInstance.destroy();
      } catch {
        // ignore cleanup race
      }
      hlsInstance = null;
    }
  }

  async function safePlay() {
    if (!videoEl) return;
    try {
      if (hlsInstance) hlsInstance.startLoad();
      videoEl.muted = isVideoMuted;
      const p = videoEl.play();
      if (p !== undefined) {
        playPromise = p;
        await p;
        playPromise = null;
        isVideoPlaying = true;
      }
    } catch (err: any) {
      playPromise = null;
      if (err?.name === 'AbortError') return;
      if (err?.name === 'NotAllowedError' && videoEl) {
        videoEl.muted = true;
        isVideoMuted = true;
        try {
          const p2 = videoEl.play();
          if (p2 !== undefined) {
            playPromise = p2;
            await p2;
            playPromise = null;
            isVideoPlaying = true;
          }
        } catch {
          playPromise = null;
        }
      }
    }
  }

  async function safePause() {
    if (!videoEl) return;
    if (playPromise) {
      try {
        await playPromise;
      } catch {}
      playPromise = null;
    }
    if (videoEl && !videoEl.paused) {
      videoEl.pause();
      isVideoPlaying = false;
    }
  }

  function stopAndUnloadVideo() {
    destroyHls();
    if (videoEl) {
      try {
        videoEl.pause();
        videoEl.removeAttribute('src');
        videoEl.load();
      } catch {}
    }
    lastLoadedSource = '';
    videoHasRenderedFrame = false;
    isVideoPlaying = false;
  }

  function loadMediaSource(targetUrl: string) {
    if (!videoEl) return;
    if (!targetUrl) {
      destroyHls();
      safePause();
      lastLoadedSource = '';
      return;
    }
    if (targetUrl === lastLoadedSource) {
      if ((isTheaterMode || isAmbientActive) && !pauseBackground && videoEl.paused) {
        safePlay();
      }
      return;
    }

    lastLoadedSource = targetUrl;
    videoHasRenderedFrame = false;
    destroyHls();

    const isHls = targetUrl.includes('.m3u8') || targetUrl.includes('hls_264');
    if (isHls) {
      void loadHls().then((HlsCtor) => {
        if (!videoEl || lastLoadedSource !== targetUrl) return;
        if (HlsCtor.isSupported()) {
          const hls = new HlsCtor({
            enableWorker: false,
            lowLatencyMode: false,
            backBufferLength: 30,
            maxBufferLength: 30,
            xhrSetup: (xhr) => {
              xhr.withCredentials = false;
            }
          });
          hlsInstance = hls;
          hls.loadSource(targetUrl);
          hls.attachMedia(videoEl);

          hls.on(HlsCtor.Events.MANIFEST_PARSED, () => {
            if (videoEl && (isTheaterMode || isAmbientActive) && !pauseBackground) {
              safePlay();
            }
          });

          hls.on(HlsCtor.Events.ERROR, (_evt, data) => {
            if (data.fatal) {
              switch (data.type) {
                case HlsCtor.ErrorTypes.NETWORK_ERROR:
                  hls.startLoad();
                  break;
                case HlsCtor.ErrorTypes.MEDIA_ERROR:
                  hls.recoverMediaError();
                  break;
                default:
                  destroyHls();
                  videoHasRenderedFrame = false;
                  handleTrailerEnded();
                  break;
              }
            }
          });
        } else {
          videoEl.src = targetUrl;
          try {
            videoEl.load();
          } catch {}
          if ((isTheaterMode || isAmbientActive) && !pauseBackground) {
            safePlay();
          }
        }
      });
    } else {
      videoEl.src = targetUrl;
      try {
        videoEl.load();
      } catch {}
      if ((isTheaterMode || isAmbientActive) && !pauseBackground) {
        safePlay();
      }
    }
  }

  function handleTrailerEnded() {
    if (isTheaterMode) {
      nextMedia();
      return;
    }
    if (videoCount > 1) {
      currentMediaIndex = (currentMediaIndex + 1) % videoCount;
    } else if (videoEl) {
      videoEl.currentTime = 0;
      safePlay();
    }
  }

  export function nextMedia() {
    if (unifiedMediaList.length <= 1) return;
    sound.playMove();
    currentMediaIndex = (currentMediaIndex + 1) % unifiedMediaList.length;
  }

  export function prevMedia() {
    if (unifiedMediaList.length <= 1) return;
    sound.playMove();
    currentMediaIndex = (currentMediaIndex - 1 + unifiedMediaList.length) % unifiedMediaList.length;
  }

  export function enterTheater(targetIndex?: number) {
    if (unifiedMediaList.length === 0) return;
    if (trailerTimer) {
      clearTimeout(trailerTimer);
      trailerTimer = null;
    }
    if (typeof targetIndex === 'number' && targetIndex >= 0 && targetIndex < unifiedMediaList.length) {
      currentMediaIndex = targetIndex;
    } else if (!activeMedia) {
      currentMediaIndex = 0;
    }
    sound.playSelect();
    theaterEnterTimestamp = Date.now();
    isTheaterMode = true;
    isAmbientActive = true;
    isVideoMuted = false;
    if (videoEl) {
      videoEl.muted = false;
      if (videoEl.paused) safePlay();
    }
    window.dispatchEvent(new CustomEvent('app:theater-mode', { detail: { active: true } }));
    setTimeout(() => gamepad.retryFocusZone('modal'), 50);
  }

  export function exitTheater() {
    if (Date.now() - theaterEnterTimestamp < 420) return;
    sound.playBack();
    isTheaterMode = false;
    isVideoMuted = true;
    if (videoEl) videoEl.muted = true;
    window.dispatchEvent(new CustomEvent('app:theater-mode', { detail: { active: false } }));
    setTimeout(() => gamepad.retryFocusZone('detail'), 50);
  }

  export function togglePlayPause() {
    if (!videoEl || activeMedia?.type !== 'video') return;
    sound.playSelect();
    if (videoEl.paused) {
      safePlay();
    } else {
      safePause();
    }
  }

  export function toggleMute() {
    sound.playSelect();
    isVideoMuted = !isVideoMuted;
    if (videoEl) {
      videoEl.muted = isVideoMuted;
    }
  }

  // Track game change to reset playback timer cleanly
  $effect(() => {
    const k = gameKey;
    if (k !== lastTrackedKey) {
      lastTrackedKey = k;
      if (trailerTimer) clearTimeout(trailerTimer);
      isAmbientTimerElapsed = false;
      isAmbientActive = false;
      currentMediaIndex = 0;
      stopAndUnloadVideo();

      if (ambientEnabled && unifiedMediaList.some((m) => m.type === 'video')) {
        trailerTimer = setTimeout(() => {
          isAmbientTimerElapsed = true;
        }, ambientDelayMs);
      }
    }
  });

  // React to ambient timer + pauseBackground + theater state
  $effect(() => {
    const src = activeVideoUrl;
    const shouldPlay =
      !!src &&
      ((isTheaterMode && activeMedia?.type === 'video') ||
        (!pauseBackground && ambientEnabled && isAmbientTimerElapsed));

    if (shouldPlay) {
      isAmbientActive = true;
      loadMediaSource(src);
      if (videoEl && videoEl.paused && src === lastLoadedSource) {
        safePlay();
      }
    } else {
      if (!isTheaterMode) {
        isAmbientActive = false;
      }
      safePause();
    }
  });

  onMount(() => {
    const onPrev = (e: CustomEvent) => {
      if (!isTheaterMode) return;
      prevMedia();
      e.preventDefault();
    };
    const onNext = (e: CustomEvent) => {
      if (!isTheaterMode) return;
      nextMedia();
      e.preventDefault();
    };

    window.addEventListener('app:gallery-prev', onPrev as EventListener);
    window.addEventListener('app:gallery-next', onNext as EventListener);
    return () => {
      window.removeEventListener('app:gallery-prev', onPrev as EventListener);
      window.removeEventListener('app:gallery-next', onNext as EventListener);
    };
  });

  onDestroy(() => {
    if (trailerTimer) clearTimeout(trailerTimer);
    if (isTheaterMode) {
      window.dispatchEvent(new CustomEvent('app:theater-mode', { detail: { active: false } }));
    }
    stopAndUnloadVideo();
  });
</script>

<!-- Background Ambient + Theater Layer -->
<div
  data-surface="dark"
  class="{isTheaterMode
    ? 'fixed inset-0 z-[90] w-screen h-screen bg-black pointer-events-auto'
    : 'absolute inset-0 z-0 pointer-events-none'} overflow-hidden"
>
  {#if backdropUrl && !isTheaterMode}
    <img
      src={sanitizeMediaUrl(backdropUrl)}
      alt=""
      class="w-full h-full object-cover object-center transition-all duration-700 ease-out filter blur-md scale-105 {videoHasRenderedFrame && isAmbientActive ? 'opacity-15' : 'opacity-35'}"
      decoding="async"
    />
  {/if}

  <video
    bind:this={videoEl}
    poster={activeVideoPoster}
    class="absolute inset-0 w-full h-full object-cover transition-all duration-700 ease-out {isTheaterMode && activeMedia?.type === 'video'
      ? 'opacity-100 blur-0 scale-100 brightness-100 z-10'
      : !isTheaterMode && isAmbientActive && activeVideoUrl && videoHasRenderedFrame
        ? 'opacity-30 blur-md scale-105 brightness-75 z-10'
        : 'opacity-0 pointer-events-none'}"
    muted={isVideoMuted}
    playsinline
    preload="auto"
    onplaying={() => {
      isVideoPlaying = true;
      videoHasRenderedFrame = true;
    }}
    ontimeupdate={() => {
      if (videoEl && videoEl.currentTime > 0) {
        videoHasRenderedFrame = true;
      }
    }}
    onerror={() => {
      videoHasRenderedFrame = false;
      isVideoPlaying = false;
    }}
    onended={handleTrailerEnded}
  ></video>

  {#if isTheaterMode && activeMedia?.type === 'screenshot'}
    <img
      src={activeMedia.url}
      alt={activeMedia.title}
      class="absolute inset-0 w-full h-full object-contain bg-black transition-opacity duration-300 ease-out z-10"
    />
  {/if}

  {#if !isTheaterMode}
    <div class="absolute inset-0 bg-gradient-to-t from-canvas via-canvas/75 to-transparent z-10 pointer-events-none"></div>
    <div class="absolute inset-0 bg-gradient-to-r from-canvas/95 via-canvas/60 to-transparent z-10 pointer-events-none"></div>
  {/if}
</div>

<!-- Theater Mode Overlay Controls -->
{#if isTheaterMode}
  <div data-nav-zone="modal" class="fixed inset-0 z-[100] pointer-events-none flex flex-col justify-between p-6 sm:p-10 select-none">
    <!-- Top Info Bar -->
    <div class="flex items-start justify-between">
      <div class="pointer-events-auto flex items-center gap-3 px-4 h-10 rounded-[4px] bg-[#07080a]/90 text-white text-xs font-semibold border border-white/10 max-w-xl">
        {#if activeMedia?.type === 'video'}
          <Film class="w-4 h-4 text-accent flex-shrink-0" />
        {:else}
          <ImageIcon class="w-4 h-4 text-accent flex-shrink-0" />
        {/if}
        <span class="truncate">{activeMedia?.title || 'Медиагалерея'}</span>
        {#if unifiedMediaList.length > 1}
          <span class="text-[#8e95a2] font-mono tabular-nums">({currentMediaIndex + 1}/{unifiedMediaList.length})</span>
        {/if}
      </div>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="pointer-events-auto px-4 h-10 rounded-[4px] bg-[#07080a]/90 hover:bg-[#11141c] text-white text-xs font-semibold flex items-center gap-2 border border-white/10 cursor-pointer transition-colors"
        onclick={exitTheater}
      >
        <ArrowDown class="w-4 h-4 text-accent" />
        <span>Назад</span>
        <span data-row-muted class="px-1.5 h-5 min-w-5 rounded-[3px] bg-white/[0.12] text-[10px] font-mono flex items-center justify-center">{getGlyphLabel('back', inputStore.activeInputKind)}</span>
      </button>
    </div>

    <!-- Side Arrows -->
    {#if unifiedMediaList.length > 1}
      <div class="flex items-center justify-between my-auto">
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="pointer-events-auto w-12 h-12 rounded-[4px] bg-[#07080a]/80 hover:bg-[#07080a] text-white/85 hover:text-white cursor-pointer transition-colors flex items-center justify-center"
          onclick={prevMedia}
          title="Предыдущий"
        >
          <ChevronLeft class="w-6 h-6" />
        </button>
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="pointer-events-auto w-12 h-12 rounded-[4px] bg-[#07080a]/80 hover:bg-[#07080a] text-white/85 hover:text-white cursor-pointer transition-colors flex items-center justify-center"
          onclick={nextMedia}
          title="Следующий"
        >
          <ChevronRight class="w-6 h-6" />
        </button>
      </div>
    {/if}

    <!-- Bottom Controls -->
    <div class="flex items-center justify-between gap-4">
      <div class="pointer-events-auto flex items-center gap-1.5 bg-[#07080a]/95 p-1.5 rounded-[4px] border border-white/10">
        {#if activeMedia?.type === 'video'}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-10 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.16] text-white cursor-pointer transition-colors flex items-center justify-center"
            onclick={togglePlayPause}
            title={isVideoPlaying ? 'Пауза' : 'Играть'}
          >
            {#if isVideoPlaying}
              <Pause class="w-4 h-4 fill-current" />
            {:else}
              <Play class="w-4 h-4 fill-current" />
            {/if}
          </button>

          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-10 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.16] text-white cursor-pointer transition-colors flex items-center justify-center"
            onclick={toggleMute}
            title={isVideoMuted ? 'Включить звук' : 'Выключить звук'}
          >
            {#if isVideoMuted}
              <VolumeX class="w-4 h-4 text-rose-400" />
            {:else}
              <Volume2 class="w-4 h-4 text-accent" />
            {/if}
          </button>
        {/if}

        {#if unifiedMediaList.length > 1}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-10 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.16] text-white cursor-pointer transition-colors flex items-center justify-center"
            onclick={prevMedia}
            title="Предыдущий [←]"
          >
            <ChevronLeft class="w-4 h-4" />
          </button>
          <button
            data-nav-item
            type="button"
            class="p-2.5 rounded-[8px] bg-white/10 hover:bg-white/20 text-white cursor-pointer transition-colors focus:ring-1 focus:ring-white focus:outline-none"
            onclick={nextMedia}
            title="Следующий [→]"
          >
            <ChevronRight class="w-4 h-4" />
          </button>
        {/if}
      </div>

      <div class="pointer-events-auto hidden sm:flex items-center gap-3 px-3.5 py-2 rounded-[10px] bg-canvas/95 text-xs text-muted border border-white/10">
        <span>[← / →] Медиа</span>
        <span>·</span>
        <span>[A / Space] Пауза</span>
        <span>·</span>
        <span>[X] Звук</span>
        <span>·</span>
        <span>[B / ↓] Выход</span>
      </div>
    </div>
  </div>
{/if}
