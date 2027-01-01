<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import type Hls from 'hls.js';
  import { loadHls } from '../utils/hlsLoader';
  import { Play, Pause, SpeakerHigh, SpeakerX, ArrowsOut, ArrowsIn, Warning, ArrowClockwise } from 'phosphor-svelte';

  interface Props {
    src?: string;
    hls?: string;
    mp4?: string;
    webm?: string;
    poster?: string;
    title?: string;
    autoplay?: boolean;
    muted?: boolean;
    controls?: boolean;
    class?: string;
  }

  let {
    src = '',
    hls = '',
    mp4 = '',
    webm = '',
    poster = '',
    title = '',
    autoplay = false,
    muted = false,
    controls = true,
    class: className = ''
  }: Props = $props();

  let playerContainer = $state<HTMLDivElement | null>(null);
  let isFullscreen = $state(false);

  let videoElement = $state<HTMLVideoElement | null>(null);
  let hlsInstance: Hls | null = null;
  let hlsManifestReady = false;
  let pendingPlayRequest = false;
  let isPlaying = $state(false);
  let isMuted = $state(false);
  let currentTime = $state(0);
  let duration = $state(0);
  let hasError = $state(false);
  let errorMessage = $state('');
  let isBuffering = $state(false);

  let lastLoadedSource = '';

  // Determine effective primary URL
  function computeTargetUrl(): string {
    let url = '';
    if (hls && hls.trim() !== '') url = hls.trim();
    else if (src && (src.includes('.m3u8') || src.includes('hls_264'))) url = src.trim();
    else if (mp4 && mp4.trim() !== '' && !mp4.includes('/apps/')) url = mp4.trim();
    else if (webm && webm.trim() !== '') url = webm.trim();
    else if (src && src.trim() !== '' && !src.includes('/apps/')) url = src.trim();
    else if (mp4 && mp4.trim() !== '') url = mp4.trim();
    else if (src && src.trim() !== '') url = src.trim();

    if (url) {
      url = url.replace(/^http:\/\//i, 'https://');
      url = url.replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
      url = url.replace(/shared\.fastly\.steamstatic\.com/gi, 'shared.steamstatic.com');
    }
    return url;
  }

  function destroyHls() {
    hlsManifestReady = false;
    if (hlsInstance) {
      try {
        hlsInstance.stopLoad();
        hlsInstance.detachMedia();
        hlsInstance.destroy();
      } catch (e) {
        console.warn('HLS destroy notice:', e);
      }
      hlsInstance = null;
    }
  }

  let playPromise: Promise<void> | null = null;

  async function safePlay() {
    if (!videoElement) return;
    if (hlsInstance) {
      hlsInstance.startLoad();
    }
    try {
      const p = videoElement.play();
      if (p !== undefined) {
        playPromise = p;
        await p;
        playPromise = null;
        isPlaying = true;
        isBuffering = false;
      }
    } catch (err: any) {
      playPromise = null;
      if (err?.name === 'AbortError') {
        // Play was aborted intentionally by pause() or source change - do not retry
        isPlaying = false;
        return;
      }
      if (err?.name === 'NotAllowedError') {
        // Autoplay policy prevented playback with audio; retry muted once
        if (videoElement) {
          videoElement.muted = true;
          isMuted = true;
          try {
            const p2 = videoElement.play();
            if (p2 !== undefined) {
              playPromise = p2;
              await p2;
              playPromise = null;
              isPlaying = true;
              isBuffering = false;
            }
          } catch (err2: any) {
            playPromise = null;
            if (err2?.name !== 'AbortError') {
              hasError = true;
              errorMessage = 'Не удалось воспроизвести видео';
            }
            isPlaying = false;
            isBuffering = false;
          }
        }
        return;
      }
      console.warn('[VideoPlayer] Playback error:', err);
      hasError = true;
      errorMessage = 'Не удалось воспроизвести видео';
      isPlaying = false;
      isBuffering = false;
    }
  }

  async function safePause() {
    if (!videoElement) return;
    if (playPromise) {
      try {
        await playPromise;
      } catch {
        // Ignored, user intended to pause
      }
      playPromise = null;
    }
    if (videoElement) {
      videoElement.pause();
      isPlaying = false;
    }
  }

  function loadMediaSource(targetUrl: string) {
    if (!videoElement) return;
    if (!targetUrl) {
      destroyHls();
      if (videoElement) {
        videoElement.pause();
        videoElement.removeAttribute('src');
        videoElement.load();
      }
      lastLoadedSource = '';
      isPlaying = false;
      isBuffering = false;
      return;
    }
    if (targetUrl === lastLoadedSource) return;

    lastLoadedSource = targetUrl;
    hasError = false;
    errorMessage = '';
    isBuffering = false;
    destroyHls();

    const isHlsStream = targetUrl.includes('.m3u8') || targetUrl.includes('hls_264');

    if (isHlsStream) {
      void loadHls().then((HlsCtor) => {
        if (!videoElement || lastLoadedSource !== targetUrl) return;
        if (HlsCtor.isSupported()) {
          const hls = new HlsCtor({
            enableWorker: false, // Prevents WebKitGTK worker blob / cross-origin worker exceptions
            lowLatencyMode: false,
            backBufferLength: 30,
            maxBufferLength: 30,
            xhrSetup: (xhr) => {
              xhr.withCredentials = false;
            }
          });
          hlsInstance = hls;

          hls.loadSource(targetUrl);
          hls.attachMedia(videoElement);

          hls.on(HlsCtor.Events.MANIFEST_PARSED, () => {
            hlsManifestReady = true;
            hasError = false;
            isBuffering = false;
            if (autoplay || pendingPlayRequest) {
              pendingPlayRequest = false;
              safePlay();
            }
          });

          hls.on(HlsCtor.Events.ERROR, (_event, data) => {
            if (data.fatal) {
              console.warn('[Hls Fatal Error]', data.type, data.details);
              switch (data.type) {
                case HlsCtor.ErrorTypes.NETWORK_ERROR:
                  hls.startLoad();
                  break;
                case HlsCtor.ErrorTypes.MEDIA_ERROR:
                  hls.recoverMediaError();
                  break;
                default:
                  destroyHls();
                  if (videoElement) {
                    videoElement.src = targetUrl;
                    videoElement.load();
                  }
                  break;
              }
            }
          });
        } else {
          videoElement.src = targetUrl;
          if (autoplay || pendingPlayRequest) {
            pendingPlayRequest = false;
            safePlay();
          }
        }
      });
    } else {
      videoElement.src = targetUrl;
      if (autoplay || pendingPlayRequest) {
        pendingPlayRequest = false;
        safePlay();
      }
    }
  }

  // Reactive effect strictly checking for target URL changes
  $effect(() => {
    const target = computeTargetUrl();
    if (videoElement && target !== lastLoadedSource) {
      loadMediaSource(target);
    }
  });

  onDestroy(() => {
    const fsEl = document.fullscreenElement || (document as any).webkitFullscreenElement;
    if (fsEl && (fsEl === playerContainer || fsEl === videoElement)) {
      document.exitFullscreen?.().catch(() => {});
    }
    destroyHls();
  });

  function videoRefAction(node: HTMLVideoElement) {
    videoElement = node;
    node.muted = muted;
    isMuted = muted;

    const target = computeTargetUrl();
    if (target) {
      loadMediaSource(target);
    }

    return {
      destroy() {
        destroyHls();
        videoElement = null;
      }
    };
  }

  function togglePlay(e?: Event) {
    if (e) e.stopPropagation();
    if (!videoElement) return;

    const target = computeTargetUrl();
    if (!target) {
      // Stream URL is still being resolved by backend GetGameMovies; queue play request
      pendingPlayRequest = true;
      isBuffering = true;
      return;
    }

    if (!lastLoadedSource || lastLoadedSource !== target) {
      pendingPlayRequest = true;
      isBuffering = true;
      loadMediaSource(target);
      return;
    }

    if (hlsInstance && !hlsManifestReady) {
      pendingPlayRequest = true;
      isBuffering = true;
      hlsInstance.startLoad();
      return;
    }

    if (videoElement.paused) {
      safePlay();
    } else {
      pendingPlayRequest = false;
      safePause();
    }
  }

  function toggleMute(e?: Event) {
    if (e) e.stopPropagation();
    if (!videoElement) return;
    videoElement.muted = !videoElement.muted;
    isMuted = videoElement.muted;
  }

  onMount(() => {
    const handleFs = () => {
      const fsEl = document.fullscreenElement || (document as any).webkitFullscreenElement;
      isFullscreen = !!fsEl && (fsEl === playerContainer || fsEl === videoElement);
    };
    const handleFsKeyDown = (e: KeyboardEvent) => {
      if (!isFullscreen) return;
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) {
        return;
      }
      if (e.ctrlKey || e.altKey || e.metaKey) return;

      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        document.exitFullscreen?.().catch(() => {});
      } else if (e.key === 'f' || e.key === 'F' || e.key === 'а' || e.key === 'А') {
        e.preventDefault();
        e.stopPropagation();
        handleFullscreen(e);
      } else if (e.code === 'Space' || e.key === ' ') {
        e.preventDefault();
        e.stopPropagation();
        togglePlay(e);
      } else if (e.key === 'm' || e.key === 'M' || e.key === 'ь' || e.key === 'Ь') {
        e.preventDefault();
        e.stopPropagation();
        toggleMute(e);
      }
    };
    document.addEventListener('fullscreenchange', handleFs);
    document.addEventListener('webkitfullscreenchange', handleFs);
    window.addEventListener('keydown', handleFsKeyDown);
    return () => {
      document.removeEventListener('fullscreenchange', handleFs);
      document.removeEventListener('webkitfullscreenchange', handleFs);
      window.removeEventListener('keydown', handleFsKeyDown);
    };
  });

  function handleFullscreen(e?: Event) {
    if (e) e.stopPropagation();
    const targetEl = playerContainer || videoElement;
    if (!targetEl) return;

    if (!document.fullscreenElement) {
      if (targetEl.requestFullscreen) {
        targetEl.requestFullscreen().catch((err) => {
          console.warn('[VideoPlayer] requestFullscreen fallback to video element:', err);
          videoElement?.requestFullscreen?.().catch(console.error);
        });
      } else if ((videoElement as any)?.webkitEnterFullscreen) {
        (videoElement as any).webkitEnterFullscreen();
      }
    } else {
      if (document.exitFullscreen) {
        document.exitFullscreen().catch(console.error);
      }
    }
  }
</script>

<div
  data-surface="dark"
  bind:this={playerContainer}
  class="relative bg-black flex items-center justify-center overflow-hidden group select-none {isFullscreen ? 'w-screen h-screen max-w-none max-h-none rounded-none' : 'w-full h-full'} {className}"
>
  <!-- HTML5 Video Element -->
  <video
    use:videoRefAction
    {poster}
    playsinline
    preload="auto"
    class="w-full h-full object-contain cursor-pointer"
    onclick={togglePlay}
    ondblclick={handleFullscreen}
    onplay={() => { isPlaying = true; isBuffering = false; }}
    onplaying={() => { isPlaying = true; isBuffering = false; }}
    onpause={() => { isPlaying = false; isBuffering = false; }}
    onwaiting={() => { if (isPlaying) isBuffering = true; }}
    oncanplay={() => { isBuffering = false; }}
    onseeking={() => { isBuffering = true; }}
    onseeked={() => { isBuffering = false; }}
    ontimeupdate={() => {
      if (videoElement) {
        currentTime = videoElement.currentTime;
        duration = videoElement.duration || 0;
        if (videoElement.currentTime > 0) isBuffering = false;
      }
    }}
    onerror={() => {
      const err = videoElement?.error;
      console.warn('[Ducke VideoPlayer] Native video error:', err?.code, err?.message);

      // Fallback 1: If HLS.js errored, try native GStreamer HTML5 playback directly
      if (hlsInstance) {
        destroyHls();
        if (videoElement && lastLoadedSource) {
          videoElement.src = lastLoadedSource;
          videoElement.load();
          return;
        }
      }

      // Fallback 2: Alternate CDN fallback (e.g. video.akamai -> video.steamstatic)
      if (videoElement && lastLoadedSource) {
        let altUrl = '';
        if (lastLoadedSource.includes('video.fastly.steamstatic.com')) {
          altUrl = lastLoadedSource.replace('video.fastly.steamstatic.com', 'video.akamai.steamstatic.com');
        } else if (lastLoadedSource.includes('video.akamai.steamstatic.com')) {
          altUrl = lastLoadedSource.replace('video.akamai.steamstatic.com', 'video.steamstatic.com');
        }
        if (altUrl && altUrl !== lastLoadedSource) {
          lastLoadedSource = altUrl;
          destroyHls();
          videoElement.src = altUrl;
          videoElement.load();
          return;
        }
      }

      hasError = true;
      errorMessage = 'Ошибка воспроизведения';
      isBuffering = false;
    }}
  >
    <track kind="captions" />
  </video>

  <!-- Buffering Spinner -->
  {#if isBuffering}
    <div class="absolute inset-0 flex items-center justify-center bg-black/40 pointer-events-none z-20">
      <ArrowClockwise size={32} weight="regular" class="text-white animate-spin" />
    </div>
  {/if}

  <!-- Error State Overlay -->
  {#if hasError}
    <div class="absolute inset-0 flex flex-col items-center justify-center bg-black/90 p-4 text-center z-20 space-y-2">
      <Warning size={32} weight="regular" class="text-rose-400" />
      <p class="text-xs font-semibold text-white">{errorMessage || 'Не удалось воспроизвести видео'}</p>
      <button
        type="button"
        class="px-3 py-1.5 rounded-none border border-white/15 bg-white/10 hover:bg-white/20 text-xs text-white transition-colors cursor-pointer"
        onclick={() => {
          lastLoadedSource = '';
          const target = computeTargetUrl();
          if (target) loadMediaSource(target);
        }}
      >
        Повторить
      </button>
    </div>
  {/if}

  <!-- Center Big Play Button (Visible when paused) -->
  {#if !isPlaying && !hasError}
    <button
      type="button"
      class="absolute inset-0 flex items-center justify-center bg-black/25 hover:bg-black/35 transition-colors cursor-pointer z-10"
      onclick={togglePlay}
      aria-label="Воспроизвести"
    >
      <div class="w-14 h-14 rounded-none bg-black/80 hover:bg-white hover:text-black border border-white/25 flex items-center justify-center text-white transition-colors duration-150">
        <Play size={24} weight="fill" class="ml-0.5 fill-current" />
      </div>
    </button>
  {/if}

  <!-- Tactile SteamOS Control Bar (Hover & Focus) -->
  {#if controls && !hasError}
    <div class="absolute bottom-0 inset-x-0 bg-black/80 border-t border-white/10 px-3 py-2 flex items-center justify-between gap-2.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-150 z-30">
      <!-- Play/Pause -->
      <button
        type="button"
        data-nav-item
        class="w-8 h-8 rounded-none flex items-center justify-center bg-white/10 hover:bg-white/20 text-white cursor-pointer transition-colors"
        onclick={togglePlay}
        title={isPlaying ? "Пауза" : "Воспроизведение"}
      >
        {#if isPlaying}
          <Pause size={16} weight="fill" class="fill-white" />
        {:else}
          <Play size={16} weight="fill" class="fill-white ml-0.5" />
        {/if}
      </button>

      <!-- Mute/Unmute -->
      <button
        type="button"
        data-nav-item
        class="w-8 h-8 rounded-none flex items-center justify-center bg-white/10 hover:bg-white/20 text-white cursor-pointer transition-colors"
        onclick={toggleMute}
        title={isMuted ? "Включить звук" : "Выключить звук"}
      >
        {#if isMuted}
          <SpeakerX size={16} weight="regular" class="text-rose-400" />
        {:else}
          <SpeakerHigh size={16} weight="regular" />
        {/if}
      </button>

      <!-- Timeline Progress -->
      {#if duration > 0}
        <div class="flex-1 flex items-center gap-2 px-1">
          <input
            type="range"
            min="0"
            max={duration}
            step="0.1"
            value={currentTime}
            class="w-full h-1 bg-white/20 rounded-none appearance-none cursor-pointer accent-white"
            oninput={(e) => {
              const val = parseFloat((e.target as HTMLInputElement).value);
              if (videoElement) videoElement.currentTime = val;
            }}
          />
        </div>
      {:else}
        <div class="flex-1"></div>
      {/if}

      <!-- Fullscreen -->
      <button
        type="button"
        data-nav-item
        class="w-8 h-8 rounded-none flex items-center justify-center bg-white/10 hover:bg-white/20 text-white cursor-pointer transition-colors"
        onclick={handleFullscreen}
        title={isFullscreen ? "Оконный режим (Esc)" : "Во весь экран (F)"}
      >
        {#if isFullscreen}
          <ArrowsIn size={16} weight="regular" />
        {:else}
          <ArrowsOut size={16} weight="regular" />
        {/if}
      </button>
    </div>
  {/if}
</div>
