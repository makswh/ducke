<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    ArrowsIn,
    ArrowsOut,
    ClosedCaptioning,
    Copy,
    DownloadSimple,
    List,
    MonitorPlay,
    Pause,
    Play,
    Rewind,
    FastForward,
    SpeakerHigh,
    SpeakerX,
    Users,
    Warning,
    X,
    ArrowsClockwise,
    FolderOpen
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { formatSpeedRu } from '../../utils/downloadFormatters';
  import {
    formatPlayerTime,
    getWatchProgress,
    isMkvPath,
    saveWatchProgress
  } from '../../utils/videoStream';
  import type {
    ExternalPlayerDTO,
    ShareDTO,
    StreamSessionDTO
  } from '../../types/community';

  let {
    roomId,
    share,
    initialRelPath = '',
    preserveTitleBar = true,
    onClose = () => {},
    onToast = (_msg: string) => {}
  }: {
    roomId: string;
    share: ShareDTO;
    initialRelPath?: string;
    preserveTitleBar?: boolean;
    onClose: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  let containerEl: HTMLDivElement | null = $state(null);
  let videoEl: HTMLVideoElement | null = $state(null);

  let session = $state<StreamSessionDTO | null>(null);
  let externalPlayers = $state<ExternalPlayerDTO[]>([]);
  let preferredPlayerId = $state('');
  let alwaysExternalForMkv = $state(false);
  let isReconnectingP2P = $state(false);
  let isLoading = $state(true);
  let loadError = $state('');
  let playbackError = $state('');
  let openedExternal = $state(false);

  let isPlaying = $state(false);
  let isBuffering = $state(false);
  let isMuted = $state(false);
  let volume = $state(1);
  let currentTime = $state(0);
  let isScrubbing = $state(false);
  let scrubTime = $state(0);
  let duration = $state(0);
  let bufferedRanges = $state<{ start: number; end: number }[]>([]);
  let isFullscreen = $state(false);

  let showControls = $state(true);
  let showPlaylist = $state(false);
  let showPlayersMenu = $state(false);
  let showSubsMenu = $state(false);
  let activeSubIndex = $state(-1); // -1 = off
  let hideTimer: ReturnType<typeof setTimeout> | null = null;
  let saveTimer: ReturnType<typeof setInterval> | null = null;
  let pendingResumeTime = 0;

  let displayTime = $derived(isScrubbing ? scrubTime : currentTime);
  let activeDownload = $derived(downloadsStore.getDownloadForShare(share.shareId, share.manifestHash));
  let downloadError = $derived(
    !session?.streamOnly && activeDownload?.status === 'failed'
      ? activeDownload.errorMessage || 'Ошибка загрузки видео'
      : ''
  );
  let currentVideoIndex = $derived(
    session ? session.videos.findIndex((v) => v.relPath === session!.relPath) : -1
  );
  let showMkvHint = $derived(Boolean(session && isMkvPath(session.relPath) && !playbackError));

  function bumpControls() {
    showControls = true;
    if (hideTimer) clearTimeout(hideTimer);
    if (isPlaying && !showPlaylist && !showPlayersMenu && !showSubsMenu) {
      hideTimer = setTimeout(() => {
        showControls = false;
      }, 2500);
    }
  }

  function closeMenus() {
    showPlayersMenu = false;
    showSubsMenu = false;
  }

  async function loadStream(relPath: string) {
    if (session?.token && !openedExternal) {
      void CommunityAPI.StopCommunityVideoStream(session.token);
    }
    if (session?.relPath && videoEl && currentTime > 2) {
      saveWatchProgress(share.shareId, session.relPath, currentTime, duration);
    }

    isLoading = true;
    loadError = '';
    playbackError = '';
    openedExternal = false;
    activeSubIndex = -1;
    currentTime = 0;
    duration = 0;
    bufferedRanges = [];

    try {
      const next = (await CommunityAPI.StartCommunityVideoStream(roomId, share.shareId, relPath)) as StreamSessionDTO;
      session = next;
      const saved = getWatchProgress(share.shareId, next.relPath);
      pendingResumeTime = saved ? saved.time : 0;
      if (next.subtitles.length > 0) {
        activeSubIndex = 0;
      }
      if (alwaysExternalForMkv && isMkvPath(next.relPath) && externalPlayers.length > 0) {
        const chosen =
          externalPlayers.find((p) => p.id === preferredPlayerId) ??
          externalPlayers[0];
        if (chosen) {
          void openExternal(chosen.id, chosen.name);
        }
      }
    } catch (e: any) {
      loadError = e?.message || String(e);
    } finally {
      isLoading = false;
      bumpControls();
    }
  }

  async function saveToDisk() {
    try {
      await CommunityAPI.StartCommunityShareDownload(roomId, share.shareId, '');
      onToast('Загрузка сохраняется на диск');
      if (session) {
        session = { ...session, streamOnly: false };
      }
    } catch (e: any) {
      onToast(e?.message || 'Не удалось начать загрузку на диск');
    }
  }

  function applySubtitleTrack(idx: number) {
    activeSubIndex = idx;
    showSubsMenu = false;
    if (!videoEl) return;
    const tracks = videoEl.textTracks;
    for (let i = 0; i < tracks.length; i++) {
      tracks[i].mode = i === idx ? 'showing' : 'hidden';
    }
  }

  function handleLoadedMetadata() {
    if (!videoEl) return;
    duration = videoEl.duration || 0;
    if (pendingResumeTime > 5 && (!duration || pendingResumeTime < duration * 0.95)) {
      videoEl.currentTime = pendingResumeTime;
      pendingResumeTime = 0;
    }
    applySubtitleTrack(activeSubIndex);
    videoEl.volume = volume;
    videoEl.muted = isMuted;
    videoEl.play().catch(() => {});
  }

  function updateBuffered() {
    if (!videoEl || !duration || duration <= 0) return;
    const out: { start: number; end: number }[] = [];
    for (let i = 0; i < videoEl.buffered.length; i++) {
      out.push({
        start: (videoEl.buffered.start(i) / duration) * 100,
        end: (videoEl.buffered.end(i) / duration) * 100
      });
    }
    bufferedRanges = out;
  }

  function togglePlay() {
    if (!videoEl || !session) return;
    if (videoEl.paused) {
      videoEl.play().catch(() => {});
    } else {
      videoEl.pause();
    }
    bumpControls();
  }

  function seekBy(deltaSec: number) {
    if (!videoEl) return;
    const next = Math.max(0, Math.min(duration || 0, videoEl.currentTime + deltaSec));
    videoEl.currentTime = next;
    currentTime = next;
    bumpControls();
  }

  function handleSeekInput(e: Event) {
    const val = Number((e.currentTarget as HTMLInputElement).value);
    if (Number.isFinite(val)) {
      isScrubbing = true;
      scrubTime = val;
    }
    bumpControls();
  }

  function handleSeekCommit(e: Event) {
    const val = Number((e.currentTarget as HTMLInputElement).value);
    isScrubbing = false;
    if (videoEl && Number.isFinite(val)) {
      videoEl.currentTime = val;
      currentTime = val;
    }
    bumpControls();
  }

  function toggleMute() {
    if (!videoEl) return;
    isMuted = !isMuted;
    videoEl.muted = isMuted;
    bumpControls();
  }

  function handleVolumeInput(e: Event) {
    if (!videoEl) return;
    const val = Number((e.currentTarget as HTMLInputElement).value);
    volume = val;
    videoEl.volume = val;
    if (val > 0 && isMuted) {
      isMuted = false;
      videoEl.muted = false;
    }
    bumpControls();
  }

  function toggleFullscreen() {
    if (!containerEl) return;
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
    } else {
      containerEl.requestFullscreen().catch(() => {});
    }
    bumpControls();
  }

  function handleEnded() {
    if (session?.relPath) {
      saveWatchProgress(share.shareId, session.relPath, duration || currentTime, duration || currentTime);
    }
    if (session && currentVideoIndex >= 0 && currentVideoIndex < session.videos.length - 1) {
      const next = session.videos[currentVideoIndex + 1];
      void loadStream(next.relPath);
    }
  }

  async function openExternal(playerId: string, playerName: string) {
    if (!session?.streamUrl) return;
    showPlayersMenu = false;
    if (videoEl && !videoEl.paused) {
      videoEl.pause();
    }
    try {
      await CommunityAPI.OpenStreamInExternalPlayer(
        playerId,
        session.streamUrl,
        `${session.title} — ${session.fileName}`
      );
      openedExternal = true;
      onToast(`Открыто в ${playerName}`);
    } catch (e: any) {
      onToast(e?.message || String(e));
    }
  }

  function copyStreamUrl() {
    if (!session?.streamUrl) return;
    navigator.clipboard?.writeText(session.streamUrl).catch(() => {});
    openedExternal = true;
    showPlayersMenu = false;
    onToast('Ссылка на локальный поток скопирована');
  }

  async function pickCustomPlayerAndOpen() {
    showPlayersMenu = false;
    try {
      const path = await CommunityAPI.SelectExternalVideoPlayer();
      if (!path) return;
      const s = await AppAPI.GetSettings();
      if (s) {
        await AppAPI.SaveSettings({
          ...s,
          community: {
            ...(s.community || {}),
            customVideoPlayerPath: path,
            preferredVideoPlayerId: 'custom'
          }
        });
      }
      const list = await CommunityAPI.GetExternalVideoPlayers();
      externalPlayers = Array.isArray(list) ? (list as ExternalPlayerDTO[]) : [];
      preferredPlayerId = 'custom';
      const custom = externalPlayers.find((p) => p.id === 'custom');
      if (custom && session?.streamUrl) {
        await openExternal('custom', custom.name);
      } else {
        onToast('Внешний плеер сохранён');
      }
    } catch (e: any) {
      onToast(e?.message || String(e));
    }
  }

  async function reconnectAndRetry() {
    isReconnectingP2P = true;
    try {
      const n = await CommunityAPI.ReconnectRelayedRoomPeers(roomId);
      onToast(n > 0 ? `Переподключение P2P (${n})…` : 'Повторное подключение…');
      await new Promise((r) => setTimeout(r, 1200));
      void loadStream(session?.relPath || initialRelPath);
    } catch (e: any) {
      onToast(e?.message || String(e));
    } finally {
      isReconnectingP2P = false;
    }
  }

  function retryDownloadAndPlay() {
    playbackError = '';
    void loadStream(session?.relPath || initialRelPath);
  }

  function handleClose() {
    if (session?.relPath && currentTime > 2) {
      saveWatchProgress(share.shareId, session.relPath, currentTime, duration);
    }
    if (session?.token && !openedExternal) {
      void CommunityAPI.StopCommunityVideoStream(session.token);
    }
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
    }
    onClose();
  }

  function handleKeydown(e: KeyboardEvent) {
    const target = e.target as HTMLElement | null;
    if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) {
      return;
    }
    switch (e.key) {
      case ' ':
        e.preventDefault();
        togglePlay();
        break;
      case 'ArrowLeft':
        e.preventDefault();
        seekBy(-10);
        break;
      case 'ArrowRight':
        e.preventDefault();
        seekBy(10);
        break;
      case 'ArrowUp':
        if (videoEl) {
          e.preventDefault();
          volume = Math.min(1, Number((volume + 0.1).toFixed(2)));
          videoEl.volume = volume;
          if (isMuted) {
            isMuted = false;
            videoEl.muted = false;
          }
          bumpControls();
        }
        break;
      case 'ArrowDown':
        if (videoEl) {
          e.preventDefault();
          volume = Math.max(0, Number((volume - 0.1).toFixed(2)));
          videoEl.volume = volume;
          bumpControls();
        }
        break;
      case 'm':
      case 'M':
      case 'ь':
      case 'Ь':
        toggleMute();
        break;
      case 'f':
      case 'F':
      case 'а':
      case 'А':
        toggleFullscreen();
        break;
      case 'Escape':
        if (showPlayersMenu || showSubsMenu || showPlaylist) {
          closeMenus();
          showPlaylist = false;
        } else if (document.fullscreenElement) {
          document.exitFullscreen().catch(() => {});
        } else {
          handleClose();
        }
        break;
    }
  }

  function handleFullscreenChange() {
    isFullscreen = Boolean(document.fullscreenElement);
  }

  onMount(() => {
    document.addEventListener('fullscreenchange', handleFullscreenChange);
    void Promise.all([
      CommunityAPI.GetExternalVideoPlayers().catch(() => []),
      AppAPI.GetSettings().catch(() => null)
    ]).then(([list, settings]) => {
      externalPlayers = Array.isArray(list) ? (list as ExternalPlayerDTO[]) : [];
      preferredPlayerId = settings?.community?.preferredVideoPlayerId || '';
      alwaysExternalForMkv = Boolean(settings?.community?.alwaysExternalForMkv);
      void loadStream(initialRelPath);
    });
    saveTimer = setInterval(() => {
      if (session?.relPath && videoEl && !videoEl.paused && currentTime > 2) {
        saveWatchProgress(share.shareId, session.relPath, currentTime, duration);
      }
    }, 5000);

    const onBtnA = (e: Event) => {
      togglePlay();
      e.preventDefault();
    };
    const onBtnX = (e: Event) => {
      toggleMute();
      e.preventDefault();
    };
    const onBtnY = (e: Event) => {
      if (session && session.subtitles.length > 0) {
        const nextIdx = activeSubIndex >= session.subtitles.length - 1 ? -1 : activeSubIndex + 1;
        applySubtitleTrack(nextIdx);
        onToast(nextIdx === -1 ? 'Субтитры выключены' : `Субтитры: ${session.subtitles[nextIdx].label}`);
      }
      e.preventDefault();
    };
    const onGamepadDir = (e: CustomEvent) => {
      const dir = e.detail?.dir;
      if (dir === 'LEFT') {
        seekBy(-10);
        e.preventDefault();
      } else if (dir === 'RIGHT') {
        seekBy(10);
        e.preventDefault();
      } else if (dir === 'UP' && videoEl) {
        volume = Math.min(1, Number((volume + 0.1).toFixed(2)));
        videoEl.volume = volume;
        if (isMuted) {
          isMuted = false;
          videoEl.muted = false;
        }
        bumpControls();
        e.preventDefault();
      } else if (dir === 'DOWN' && videoEl) {
        volume = Math.max(0, Number((volume - 0.1).toFixed(2)));
        videoEl.volume = volume;
        bumpControls();
        e.preventDefault();
      }
    };
    const onSubtabPrev = (e: Event) => {
      seekBy(-60);
      e.preventDefault();
    };
    const onSubtabNext = (e: Event) => {
      seekBy(60);
      e.preventDefault();
    };
    const onBack = (e: Event) => {
      if (showPlayersMenu || showSubsMenu || showPlaylist) {
        closeMenus();
        showPlaylist = false;
      } else {
        handleClose();
      }
      e.preventDefault();
      e.stopImmediatePropagation();
    };

    window.addEventListener('app:btn-a', onBtnA);
    window.addEventListener('app:btn-x', onBtnX);
    window.addEventListener('app:btn-y', onBtnY);
    window.addEventListener('app:gamepad-dir', onGamepadDir as EventListener);
    window.addEventListener('app:subtab-prev', onSubtabPrev);
    window.addEventListener('app:subtab-next', onSubtabNext);
    window.addEventListener('app:modal-close', onBack, true);
    window.addEventListener('app:go-back', onBack, true);

    return () => {
      window.removeEventListener('app:btn-a', onBtnA);
      window.removeEventListener('app:btn-x', onBtnX);
      window.removeEventListener('app:btn-y', onBtnY);
      window.removeEventListener('app:gamepad-dir', onGamepadDir as EventListener);
      window.removeEventListener('app:subtab-prev', onSubtabPrev);
      window.removeEventListener('app:subtab-next', onSubtabNext);
      window.removeEventListener('app:modal-close', onBack, true);
      window.removeEventListener('app:go-back', onBack, true);
    };
  });

  onDestroy(() => {
    document.removeEventListener('fullscreenchange', handleFullscreenChange);
    if (hideTimer) clearTimeout(hideTimer);
    if (saveTimer) clearInterval(saveTimer);
    if (session?.relPath && currentTime > 2) {
      saveWatchProgress(share.shareId, session.relPath, currentTime, duration);
    }
    if (session?.token && !openedExternal) {
      void CommunityAPI.StopCommunityVideoStream(session.token);
    }
  });
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  bind:this={containerEl}
  data-surface="dark"
  data-nav-zone="modal"
  onmousemove={bumpControls}
  onmousedown={closeMenus}
  class="fixed {preserveTitleBar && !isFullscreen ? 'inset-x-0 bottom-0 top-10 z-40' : 'inset-0 z-50'} bg-black flex flex-col select-none text-white"
>
  <!-- Top Overlay Bar -->
  <div
    class="absolute inset-x-0 top-0 z-20 px-4 py-3 bg-gradient-to-b from-black/85 via-black/45 to-transparent flex items-center justify-between gap-3 transition-opacity duration-200 {showControls || isLoading || Boolean(loadError) || Boolean(playbackError)
      ? 'opacity-100'
      : 'opacity-0 pointer-events-none'}"
  >
    <div class="min-w-0 flex-1">
      <div class="text-[14px] font-semibold text-white truncate">
        {session?.title || share.title}
      </div>
      {#if session?.fileName}
        <div class="text-[11.5px] text-white/55 truncate">
          {session.fileName}
        </div>
      {/if}
    </div>

    <div class="flex items-center gap-1.5 flex-shrink-0">
      <!-- Live P2P Status -->
      {#if session?.isLocal}
        <span class="hidden sm:inline-flex h-7 px-2.5 rounded-none bg-white/[0.08] text-[11px] text-white/75 items-center">
          Локальный файл
        </span>
      {:else if session?.streamOnly}
        <span class="hidden sm:inline-flex h-7 px-2.5 rounded-none bg-white/[0.08] text-[11px] font-mono tabular-nums text-white/80 items-center gap-2">
          <span>Поток · ОЗУ</span>
          <span class="inline-flex items-center gap-0.5 text-white/60">
            <Users size={11} class="text-accent" />
            <span>{share.onlineSeeders || 0}</span>
          </span>
        </span>
        <button
          type="button"
          onclick={saveToDisk}
          title="Сохранить видео на диск"
          aria-label="Сохранить на диск"
          class="h-8 px-2.5 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white/85 inline-flex items-center gap-1.5 text-xs transition-colors cursor-pointer"
        >
          <DownloadSimple size={15} />
          <span class="hidden md:inline">Скачать</span>
        </button>
      {:else if activeDownload}
        <span class="hidden sm:inline-flex h-7 px-2.5 rounded-none bg-white/[0.08] text-[11px] font-mono tabular-nums text-white/80 items-center gap-2">
          <span class="text-accent">{Math.round(activeDownload.progressPercent || 0)}%</span>
          {#if activeDownload.speedBytesPerSec > 0}
            <span>{formatSpeedRu(activeDownload.speedBytesPerSec)}</span>
          {/if}
          <span class="inline-flex items-center gap-0.5 text-white/60">
            <Users size={11} class="text-accent" />
            <span>{activeDownload.p2pSeeds || share.onlineSeeders || 0}</span>
          </span>
        </span>
      {/if}

      <!-- Subtitles Menu -->
      {#if session && session.subtitles.length > 0}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="relative" onmousedown={(e) => e.stopPropagation()}>
          <button
            type="button"
            onclick={() => {
              showSubsMenu = !showSubsMenu;
              showPlayersMenu = false;
            }}
            title="Субтитры"
            aria-label="Субтитры"
            class="h-8 px-2.5 rounded-none inline-flex items-center gap-1.5 text-xs transition-colors cursor-pointer {activeSubIndex >= 0
              ? 'bg-white/[0.15] text-accent'
              : 'bg-white/[0.08] hover:bg-white/[0.14] text-white/80'}"
          >
            <ClosedCaptioning size={15} weight={activeSubIndex >= 0 ? 'fill' : 'regular'} />
            <span class="hidden md:inline">Субтитры</span>
          </button>
          {#if showSubsMenu}
            <div class="absolute right-0 top-full mt-1.5 w-48 rounded-none bg-[#14171f] border border-white/10 p-1 z-30">
              <button
                type="button"
                onclick={() => applySubtitleTrack(-1)}
                class="w-full px-2.5 py-1.5 rounded-none text-left text-xs transition-colors cursor-pointer {activeSubIndex === -1
                  ? 'bg-white/[0.12] text-white font-medium'
                  : 'text-white/70 hover:bg-white/[0.06] hover:text-white'}"
              >
                Выключены
              </button>
              {#each session.subtitles as sub, i (sub.relPath)}
                <button
                  type="button"
                  onclick={() => applySubtitleTrack(i)}
                  class="w-full px-2.5 py-1.5 rounded-none text-left text-xs truncate transition-colors cursor-pointer {activeSubIndex === i
                    ? 'bg-white/[0.12] text-white font-medium'
                    : 'text-white/70 hover:bg-white/[0.06] hover:text-white'}"
                >
                  {sub.label}
                </button>
              {/each}
            </div>
          {/if}
        </div>
      {/if}

      <!-- Episodes Playlist Toggle -->
      {#if session && session.videos.length > 1}
        <button
          type="button"
          onclick={() => (showPlaylist = !showPlaylist)}
          title="Список файлов"
          aria-label="Список файлов"
          class="h-8 px-2.5 rounded-none inline-flex items-center gap-1.5 text-xs transition-colors cursor-pointer {showPlaylist
            ? 'bg-white/[0.18] text-white'
            : 'bg-white/[0.08] hover:bg-white/[0.14] text-white/80'}"
        >
          <List size={15} />
          <span class="hidden md:inline">Серии ({session.videos.length})</span>
        </button>
      {/if}

      <!-- External Players Menu -->
      {#if session}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="relative" onmousedown={(e) => e.stopPropagation()}>
          <button
            type="button"
            onclick={() => {
              showPlayersMenu = !showPlayersMenu;
              showSubsMenu = false;
            }}
            title="Открыть во внешнем плеере"
            aria-label="Открыть во внешнем плеере"
            class="h-8 px-2.5 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white/85 inline-flex items-center gap-1.5 text-xs transition-colors cursor-pointer"
          >
            <MonitorPlay size={15} />
            <span class="hidden md:inline">Плеер</span>
          </button>
          {#if showPlayersMenu}
            <div class="absolute right-0 top-full mt-1.5 w-52 rounded-none bg-[#14171f] border border-white/10 p-1 z-30">
              {#each externalPlayers as pl (pl.id)}
                <button
                  type="button"
                  onclick={() => openExternal(pl.id, pl.name)}
                  class="w-full px-2.5 py-1.5 rounded-none text-left text-xs text-white/80 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
                >
                  {pl.name}
                </button>
              {/each}
              <div class="my-1 h-px bg-white/[0.08]"></div>
              <button
                type="button"
                onclick={pickCustomPlayerAndOpen}
                class="w-full px-2.5 py-1.5 rounded-none text-left text-xs text-white/75 hover:text-white hover:bg-white/[0.08] inline-flex items-center gap-1.5 transition-colors cursor-pointer"
              >
                <FolderOpen size={12} />
                <span>Указать плеер вручную…</span>
              </button>
              <button
                type="button"
                onclick={copyStreamUrl}
                class="w-full px-2.5 py-1.5 rounded-none text-left text-xs text-white/70 hover:text-white hover:bg-white/[0.08] inline-flex items-center gap-1.5 transition-colors cursor-pointer"
              >
                <Copy size={12} />
                <span>Копировать URL потока</span>
              </button>
            </div>
          {/if}
        </div>
      {/if}

      <button
        type="button"
        onclick={handleClose}
        title="Закрыть (Esc)"
        aria-label="Закрыть плеер"
        class="h-8 w-8 rounded-none bg-white/[0.08] hover:bg-white/[0.16] text-white/85 hover:text-white flex items-center justify-center transition-colors cursor-pointer"
      >
        <X size={16} />
      </button>
    </div>
  </div>

  <!-- Main Stage -->
  <div class="flex-1 min-h-0 flex relative">
    <div class="flex-1 min-w-0 relative flex items-center justify-center bg-black">
      {#if isLoading}
        <div class="text-center space-y-2 text-white/70">
          <div class="text-sm font-medium">Подготовка потока…</div>
          <div class="text-xs text-white/40">Запрашиваем первые фрагменты и индекс видео</div>
        </div>
      {:else if loadError}
        <div class="max-w-md px-6 text-center space-y-3">
          <Warning size={28} class="text-amber-400 mx-auto" />
          <div class="text-sm font-medium text-white">Не удалось запустить просмотр</div>
          <div class="text-xs text-white/55">{loadError}</div>
          <div class="flex flex-wrap items-center justify-center gap-2">
            {#if /turn|релей|relay/i.test(loadError)}
              <button
                type="button"
                disabled={isReconnectingP2P}
                onclick={reconnectAndRetry}
                class="h-8 px-3.5 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-50"
              >
                <ArrowsClockwise size={13} class={isReconnectingP2P ? 'animate-spin' : ''} />
                <span>Переподключить P2P и повторить</span>
              </button>
            {/if}
            <button
              type="button"
              onclick={() => void loadStream(initialRelPath)}
              class="h-8 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 transition-colors cursor-pointer"
            >
              Повторить
            </button>
          </div>
        </div>
      {:else if session}
        <!-- svelte-ignore a11y_media_has_caption -->
        <video
          bind:this={videoEl}
          src={session.streamUrl}
          crossorigin="anonymous"
          playsinline
          onclick={togglePlay}
          ondblclick={toggleFullscreen}
          onloadedmetadata={handleLoadedMetadata}
          ontimeupdate={() => {
            if (videoEl) currentTime = videoEl.currentTime;
          }}
          onprogress={updateBuffered}
          onplay={() => {
            isPlaying = true;
            isBuffering = false;
            bumpControls();
          }}
          onplaying={() => {
            isPlaying = true;
            isBuffering = false;
          }}
          onseeking={() => (isBuffering = true)}
          onseeked={() => {
            isBuffering = false;
            updateBuffered();
          }}
          onpause={() => {
            isPlaying = false;
            showControls = true;
            if (session?.relPath && currentTime > 2) {
              saveWatchProgress(share.shareId, session.relPath, currentTime, duration);
            }
          }}
          onwaiting={() => (isBuffering = true)}
          oncanplay={() => (isBuffering = false)}
          onended={handleEnded}
          onerror={() => {
            isBuffering = false;
            if (activeDownload?.status === 'failed') {
              playbackError = activeDownload.errorMessage || 'Ошибка записи или загрузки файла.';
            } else {
              playbackError =
                'Встроенный плеер не поддерживает кодек этого файла (например, HEVC/Dolby Vision, AC3/DTS или AVI).';
            }
          }}
          class="max-h-full max-w-full w-full h-full object-contain cursor-pointer"
        >
          {#each session.subtitles as sub, i (sub.relPath)}
            <track
              kind="subtitles"
              src={sub.url}
              label={sub.label}
              default={i === 0}
            />
          {/each}
        </video>

        {#if playbackError || downloadError}
          <div class="absolute inset-0 bg-black/80 flex items-center justify-center p-6">
            <div class="max-w-md w-full rounded-none bg-[#14171f] border border-white/10 p-5 text-center space-y-3">
              <Warning size={26} class="text-amber-400 mx-auto" />
              <div class="text-sm font-medium text-white">
                {downloadError ? 'Ошибка загрузки видео' : 'Откройте во внешнем плеере'}
              </div>
              <p class="text-xs text-white/55 leading-relaxed break-words">
                {downloadError || playbackError}
              </p>
              <div class="flex flex-wrap justify-center gap-2 pt-1">
                {#if downloadError}
                  <button
                    type="button"
                    onclick={retryDownloadAndPlay}
                    class="h-8 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 transition-colors cursor-pointer"
                  >
                    Повторить
                  </button>
                {/if}
                {#each externalPlayers as pl (pl.id)}
                  <button
                    type="button"
                    onclick={() => openExternal(pl.id, pl.name)}
                    class="h-8 px-3.5 rounded-none {!downloadError && pl.id === externalPlayers[0]?.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.08] text-white/85 hover:bg-white/[0.14]'} text-xs transition-colors cursor-pointer"
                  >
                    {pl.name}
                  </button>
                {/each}
              </div>
            </div>
          </div>
        {:else if isBuffering}
          <div class="pointer-events-none absolute px-3 py-1.5 rounded-none bg-black/75 text-xs text-white/80 font-mono tabular-nums">
            Буферизация P2P…
          </div>
        {/if}

        {#if showMkvHint && showControls}
          <div class="absolute right-4 bottom-[86px] z-10 px-3 py-1.5 rounded-none bg-black/75 text-[11px] text-white/75 flex items-center gap-2">
            <span>Нет звука (AC3/DTS)?</span>
            <button
              type="button"
              onclick={() => {
                const first = externalPlayers[0];
                if (first) void openExternal(first.id, first.name);
              }}
              class="text-accent hover:underline font-medium cursor-pointer"
            >
              Открыть в {externalPlayers[0]?.name || 'плеере'}
            </button>
          </div>
        {/if}
      {/if}
    </div>

    <!-- Playlist Side Drawer -->
    {#if showPlaylist && session && session.videos.length > 1}
      <aside class="w-[280px] flex-shrink-0 bg-[#0d1016] border-l border-white/10 pt-14 pb-4 px-2.5 overflow-y-auto custom-scrollbar">
        <div class="px-2 pb-2 text-[10.5px] font-medium uppercase tracking-wider text-white/40">
          Файлы · {session.videos.length}
        </div>
        <div class="space-y-0.5">
          {#each session.videos as vid (vid.relPath)}
            {@const active = vid.relPath === session.relPath}
            <button
              type="button"
              onclick={() => void loadStream(vid.relPath)}
              class="w-full px-2.5 py-2 rounded-none text-left text-xs flex items-center gap-2 transition-colors cursor-pointer {active
                ? 'bg-white/[0.12] text-white font-medium'
                : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
            >
              <Play size={11} weight={active ? 'fill' : 'regular'} class="{active ? 'text-accent' : 'text-white/35'} flex-shrink-0" />
              <span class="truncate flex-1">{vid.name}</span>
            </button>
          {/each}
        </div>
      </aside>
    {/if}
  </div>

  <!-- Bottom Controls Bar -->
  {#if session && !loadError}
    <div
      class="absolute inset-x-0 bottom-0 z-20 px-4 pb-3 pt-10 bg-gradient-to-t from-black/85 via-black/45 to-transparent space-y-2 transition-opacity duration-200 {showControls
        ? 'opacity-100'
        : 'opacity-0 pointer-events-none'}"
    >
      <!-- Seekbar with Buffered Overlay -->
      <div class="relative h-4 flex items-center group">
        <div class="w-full h-[3px] group-hover:h-[5px] transition-all rounded-none bg-white/20 overflow-hidden relative">
          {#each bufferedRanges as br}
            <div
              class="absolute top-0 bottom-0 bg-white/35"
              style="left: {br.start}%; width: {Math.max(0, br.end - br.start)}%"
            ></div>
          {/each}
          <div
            class="absolute top-0 bottom-0 left-0 bg-accent"
            style="width: {duration > 0 ? Math.min(100, (displayTime / duration) * 100) : 0}%"
          ></div>
        </div>
        <input
          type="range"
          min="0"
          max={duration || 0}
          step="0.5"
          value={displayTime}
          oninput={handleSeekInput}
          onchange={handleSeekCommit}
          aria-label="Позиция воспроизведения"
          class="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
        />
      </div>

      <div class="flex items-center justify-between gap-3">
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            onclick={togglePlay}
            aria-label={isPlaying ? 'Пауза' : 'Воспроизвести'}
            class="h-8 w-8 rounded-none hover:bg-white/[0.12] flex items-center justify-center text-white cursor-pointer"
          >
            {#if isPlaying}
              <Pause size={17} weight="fill" />
            {:else}
              <Play size={17} weight="fill" />
            {/if}
          </button>
          <button
            type="button"
            onclick={() => seekBy(-10)}
            title="Назад 10 сек"
            aria-label="Назад 10 секунд"
            class="h-8 w-8 rounded-none hover:bg-white/[0.12] flex items-center justify-center text-white/75 hover:text-white cursor-pointer"
          >
            <Rewind size={15} weight="fill" />
          </button>
          <button
            type="button"
            onclick={() => seekBy(10)}
            title="Вперёд 10 сек"
            aria-label="Вперёд 10 секунд"
            class="h-8 w-8 rounded-none hover:bg-white/[0.12] flex items-center justify-center text-white/75 hover:text-white cursor-pointer"
          >
            <FastForward size={15} weight="fill" />
          </button>

          <button
            type="button"
            onclick={toggleMute}
            aria-label={isMuted ? 'Включить звук' : 'Выключить звук'}
            class="h-8 w-8 rounded-none hover:bg-white/[0.12] flex items-center justify-center text-white/75 hover:text-white cursor-pointer"
          >
            {#if isMuted || volume === 0}
              <SpeakerX size={16} />
            {:else}
              <SpeakerHigh size={16} />
            {/if}
          </button>
          <input
            type="range"
            min="0"
            max="1"
            step="0.05"
            value={isMuted ? 0 : volume}
            oninput={handleVolumeInput}
            aria-label="Громкость"
            class="w-16 h-1 accent-white cursor-pointer"
          />

          <span class="ml-2 text-[11.5px] font-mono tabular-nums text-white/80">
            {formatPlayerTime(displayTime)} <span class="text-white/35">/ {formatPlayerTime(duration)}</span>
          </span>
        </div>

        <button
          type="button"
          onclick={toggleFullscreen}
          title="Полный экран (F)"
          aria-label="Полный экран"
          class="h-8 w-8 rounded-none hover:bg-white/[0.12] flex items-center justify-center text-white/80 hover:text-white cursor-pointer"
        >
          {#if isFullscreen}
            <ArrowsIn size={16} />
          {:else}
            <ArrowsOut size={16} />
          {/if}
        </button>
      </div>
    </div>
  {/if}
</div>
