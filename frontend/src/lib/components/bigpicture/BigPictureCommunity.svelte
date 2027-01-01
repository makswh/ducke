<script lang="ts">
  import { onMount } from 'svelte';
  import {
    UsersThree,
    DownloadSimple,
    FolderOpen,
    Play,
    Users,
    HardDrive,
    FilmStrip,
    AppWindow,
    MusicNote,
    BookOpen,
    Folder,
    X
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { formatSpeedRu, formatBytesRu } from '../../utils/downloadFormatters';
  import { computeVirtualGridRange } from '../../utils/virtualList';
  import { isVideoFilePath } from '../../utils/videoStream';
  import CommunityVideoPlayer from '../community/CommunityVideoPlayer.svelte';
  import type { ShareDTO } from '../../types/community';

  let {
    onNotify = (_msg: string) => {},
    onOpenFolder = (_path: string) => {}
  }: {
    onNotify?: (msg: string) => void;
    onOpenFolder?: (path: string) => void;
  } = $props();

  let selectedShare = $state<ShareDTO | null>(null);
  let playingShare = $state<ShareDTO | null>(null);
  let isDownloading = $state(false);
  let selectedShareDownload = $derived(
    selectedShare
      ? downloadsStore.getDownloadForShare(selectedShare.shareId, selectedShare.manifestHash)
      : null
  );

  function isVideoShare(s: ShareDTO | null): boolean {
    if (!s) return false;
    if (s.category === 'video') return true;
    const files = (s as any).files;
    if (Array.isArray(files)) {
      return files.some((f: any) => isVideoFilePath(f?.relPath || f?.name || ''));
    }
    return false;
  }

  function categoryIcon(s: ShareDTO) {
    switch (s.category) {
      case 'video':
        return FilmStrip;
      case 'software':
        return AppWindow;
      case 'music':
        return MusicNote;
      case 'books':
        return BookOpen;
      case 'mods':
      case 'other':
        return Folder;
      default:
        return HardDrive;
    }
  }

  function coverFor(s: ShareDTO): string {
    if (s.customCoverHash && communityStore.mediaCache[s.customCoverHash]) {
      return communityStore.mediaCache[s.customCoverHash];
    }
    if (s.steamHeaderUrl) return s.steamHeaderUrl;
    if (s.steamAppId > 0) return `https://cdn.akamai.steamstatic.com/steam/apps/${s.steamAppId}/header.jpg`;
    return '';
  }

  function openShareModal(share: ShareDTO) {
    sound.playSelect();
    selectedShare = share;
    window.dispatchEvent(new CustomEvent('app:modal-opened'));
  }

  function closeShareModal() {
    if (!selectedShare) return;
    sound.playBack();
    selectedShare = null;
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  function startWatching(share: ShareDTO) {
    sound.playSelect();
    selectedShare = null;
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
    playingShare = share;
    window.dispatchEvent(new CustomEvent('app:bp-video-player', { detail: { active: true } }));
  }

  function stopWatching() {
    playingShare = null;
    window.dispatchEvent(new CustomEvent('app:bp-video-player', { detail: { active: false } }));
    gamepad.retryFocusZone('grid');
  }

  async function download(share: ShareDTO) {
    isDownloading = true;
    try {
      await downloadsStore.startP2P(share.roomId, share.shareId, '');
      onNotify(`Загрузка «${share.title}» добавлена в очередь`);
    } catch (e: any) {
      onNotify(e?.message || 'Ошибка запуска загрузки');
    } finally {
      isDownloading = false;
    }
  }

  function switchRoomByDelta(delta: number) {
    const rooms = communityStore.rooms;
    if (rooms.length <= 1) return;
    const idx = rooms.findIndex((r) => r.roomId === communityStore.activeRoomId);
    const nextIdx = (Math.max(0, idx) + delta + rooms.length) % rooms.length;
    sound.playTab();
    void communityStore.selectRoom(rooms[nextIdx].roomId);
  }

  onMount(() => {
    void communityStore.init().then(async () => {
      if (communityStore.rooms.length > 0 && !communityStore.activeRoomId) {
        await communityStore.selectRoom(communityStore.rooms[0].roomId);
      }
      gamepad.retryFocusZone('grid');
    });

    const onModalClose = (e: Event) => {
      if (selectedShare) {
        closeShareModal();
        e.preventDefault();
      }
    };
    const onSubtabPrev = (e: Event) => {
      if (gamepad.isModalActive() || playingShare) return;
      if (communityStore.rooms.length > 1) {
        switchRoomByDelta(-1);
        e.preventDefault();
      }
    };
    const onSubtabNext = (e: Event) => {
      if (gamepad.isModalActive() || playingShare) return;
      if (communityStore.rooms.length > 1) {
        switchRoomByDelta(1);
        e.preventDefault();
      }
    };
    const onGamepadDir = (e: CustomEvent) => {
      if (gamepad.isModalActive() || playingShare) return;
      const dir = e.detail?.dir as 'UP' | 'DOWN' | 'LEFT' | 'RIGHT' | undefined;
      if (!dir) return;
      const active = (gamepad.getFocusedElement() || document.activeElement) as HTMLElement | null;
      const attr = active?.getAttribute('data-grid-index');
      if (attr === null || attr === undefined) return;
      const idx = Number(attr);
      if (Number.isNaN(idx)) return;
      const total = communityStore.roomShares.length;
      if (dir === 'RIGHT') {
        if (idx + 1 < total) moveShareFocusToIndex(idx + 1);
        e.preventDefault();
      } else if (dir === 'LEFT') {
        if (idx - 1 >= 0) moveShareFocusToIndex(idx - 1);
        e.preventDefault();
      } else if (dir === 'DOWN') {
        if (idx + shareColumns < total) moveShareFocusToIndex(idx + shareColumns);
        else if (Math.floor(idx / shareColumns) < Math.ceil(total / shareColumns) - 1) moveShareFocusToIndex(total - 1);
        e.preventDefault();
      } else if (dir === 'UP' && idx - shareColumns >= 0) {
        moveShareFocusToIndex(idx - shareColumns);
        e.preventDefault();
      }
    };
    const onLt = (e: Event) => {
      if (gamepad.isModalActive() || playingShare || communityStore.roomShares.length === 0) return;
      moveShareFocusToIndex(Math.max(0, shareVirtual.startIndex - shareColumns * 2));
      e.preventDefault();
    };
    const onRt = (e: Event) => {
      if (gamepad.isModalActive() || playingShare || communityStore.roomShares.length === 0) return;
      moveShareFocusToIndex(Math.min(communityStore.roomShares.length - 1, shareVirtual.startIndex + shareColumns * 3));
      e.preventDefault();
    };

    let ro: ResizeObserver | null = null;
    if (scrollContainer) {
      containerWidth = scrollContainer.clientWidth || 1280;
      containerHeight = scrollContainer.clientHeight || 720;
      ro = new ResizeObserver(() => {
        if (scrollContainer) {
          containerWidth = scrollContainer.clientWidth;
          containerHeight = scrollContainer.clientHeight;
        }
      });
      ro.observe(scrollContainer);
    }

    window.addEventListener('app:modal-close', onModalClose);
    window.addEventListener('app:subtab-prev', onSubtabPrev);
    window.addEventListener('app:subtab-next', onSubtabNext);
    window.addEventListener('app:gamepad-dir', onGamepadDir as EventListener);
    window.addEventListener('app:trigger-lt', onLt);
    window.addEventListener('app:trigger-rt', onRt);
    return () => {
      ro?.disconnect();
      window.removeEventListener('app:modal-close', onModalClose);
      window.removeEventListener('app:subtab-prev', onSubtabPrev);
      window.removeEventListener('app:subtab-next', onSubtabNext);
      window.removeEventListener('app:gamepad-dir', onGamepadDir as EventListener);
      window.removeEventListener('app:trigger-lt', onLt);
      window.removeEventListener('app:trigger-rt', onRt);
      if (playingShare) {
        window.dispatchEvent(new CustomEvent('app:bp-video-player', { detail: { active: false } }));
      }
    };
  });

  let scrollContainer = $state<HTMLDivElement | null>(null);
  let sharesGridHostEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state<number>(0);
  let containerWidth = $state<number>(1280);
  let containerHeight = $state<number>(720);
  let measuredCardHeight = $state<number>(0);

  const SHARE_GAP = 16;
  let shareColumns = $derived.by(() => {
    if (containerWidth >= 1280) return 4;
    if (containerWidth >= 1024) return 3;
    return 2;
  });
  let shareAvailWidth = $derived(Math.max(100, containerWidth - 64));
  let shareCardWidth = $derived(Math.max(120, (shareAvailWidth - (shareColumns - 1) * SHARE_GAP) / shareColumns));
  let shareCardHeight = $derived(measuredCardHeight > 0 ? measuredCardHeight : Math.round(shareCardWidth * (9 / 16) + 58));
  let sharesOffsetTop = $derived.by(() => {
    if (!scrollContainer || !sharesGridHostEl) return 0;
    return Math.max(0, sharesGridHostEl.getBoundingClientRect().top - scrollContainer.getBoundingClientRect().top + scrollContainer.scrollTop);
  });
  let shareVirtual = $derived.by(() =>
    computeVirtualGridRange(
      communityStore.roomShares.length,
      shareColumns,
      shareCardHeight,
      SHARE_GAP,
      Math.max(0, scrollTop - sharesOffsetTop),
      containerHeight,
      2
    )
  );
  let visibleShares = $derived(communityStore.roomShares.slice(shareVirtual.startIndex, shareVirtual.endIndex));

  function measureShareCard(node: HTMLElement) {
    const ro = new ResizeObserver(() => {
      if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    });
    ro.observe(node);
    if (node.offsetHeight > 0) measuredCardHeight = node.offsetHeight;
    return { destroy: () => ro.disconnect() };
  }

  function moveShareFocusToIndex(targetIdx: number) {
    if (!scrollContainer || targetIdx < 0 || targetIdx >= communityStore.roomShares.length) return;
    const row = Math.floor(targetIdx / shareColumns);
    const rowTop = sharesOffsetTop + row * shareVirtual.rowTotalHeight;
    const rowBottom = rowTop + shareCardHeight;
    const pad = 24;
    if (rowTop < scrollContainer.scrollTop) {
      scrollContainer.scrollTop = Math.max(0, rowTop - pad);
      scrollTop = scrollContainer.scrollTop;
    } else if (rowBottom > scrollContainer.scrollTop + containerHeight - pad * 2) {
      scrollContainer.scrollTop = Math.max(0, rowBottom - containerHeight + pad * 2);
      scrollTop = scrollContainer.scrollTop;
    }
    const focusCard = (attempt = 0) => {
      const el = scrollContainer?.querySelector<HTMLElement>(`[data-grid-index="${targetIdx}"]`);
      if (el) gamepad.setFocus(el);
      else if (attempt < 4) requestAnimationFrame(() => focusCard(attempt + 1));
    };
    requestAnimationFrame(() => focusCard(0));
  }
</script>

<div
  bind:this={scrollContainer}
  onscroll={() => {
    if (scrollContainer) scrollTop = scrollContainer.scrollTop;
  }}
  data-nav-zone="grid"
  class="h-full w-full flex flex-col px-6 sm:px-8 py-5 space-y-5 overflow-y-auto bg-[#07080a] text-white select-none"
>
  {#if communityStore.rooms.length === 0}
    <div class="flex-1 flex flex-col items-center justify-center text-center text-[#8e95a2] gap-2">
      <UsersThree size={40} class="text-white/20" />
      <div class="text-sm font-medium text-white/85">Вы ещё не состоите ни в одной комнате</div>
      <div class="text-xs">Перейдите в Desktop-режим, чтобы создать комнату или войти по приглашению.</div>
    </div>
  {:else}
    <!-- SteamOS Room Selector Tabs with flanking LB/RB -->
    <div data-nav-orientation="horizontal" class="h-11 flex items-stretch gap-5 border-b border-white/[0.06] overflow-x-auto flex-shrink-0">
      <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
        {getGlyphLabel('lb', inputStore.activeInputKind)}
      </span>
      {#each communityStore.rooms as room (room.roomId)}
        {@const isActive = communityStore.activeRoomId === room.roomId}
        <button
          data-nav-item
          type="button"
          onclick={() => {
            sound.playTab();
            communityStore.selectRoom(room.roomId);
          }}
          class="relative h-full text-[11.5px] font-semibold uppercase tracking-[0.1em] whitespace-nowrap transition-colors cursor-pointer {isActive
            ? 'text-white'
            : 'text-[#8e95a2] hover:text-white'}"
        >
          <span>{room.title}</span>
          {#if isActive}
            <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
          {/if}
        </button>
      {/each}
      <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
        {getGlyphLabel('rb', inputStore.activeInputKind)}
      </span>
    </div>

    <!-- Shared Folders Grid -->
    {#if communityStore.roomShares.length === 0}
      <div class="flex-1 flex flex-col items-center justify-center text-center text-[#8e95a2] gap-2">
        <HardDrive size={36} class="text-white/20" />
        <div class="text-sm text-white/80">В этой комнате пока нет раздач</div>
      </div>
    {:else}
      <div bind:this={sharesGridHostEl} class="relative w-full pb-12" style="height: {shareVirtual.totalHeight + 48}px;">
        <div
          class="grid grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4 w-full"
          style="transform: translateY({shareVirtual.offsetY}px); will-change: transform;"
        >
        {#each visibleShares as share, idx (share.shareId)}
          {@const absIdx = shareVirtual.startIndex + idx}
          {@const img = coverFor(share)}
          {@const Icon = categoryIcon(share)}
          {@const dl = downloadsStore.getDownloadForShare(share.shareId, share.manifestHash)}
          {@const dlPct = dl ? Math.min(100, Math.max(0, dl.progressPercent || 0)) : 0}
          <button
            data-nav-item
            data-nav-card
            data-grid-index={absIdx}
            type="button"
            use:measureShareCard
            onclick={() => openShareModal(share)}
            class="text-left rounded-none bg-[#11141c] border border-white/[0.06] overflow-hidden cursor-pointer flex flex-col transition-transform duration-150 focus:outline-none"
          >
            <div class="relative w-full aspect-[16/9] bg-[#0d1117] flex items-center justify-center overflow-hidden">
              {#if img}
                <img src={img} alt={share.title} loading="lazy" class="w-full h-full object-cover" />
              {:else}
                <Icon size={32} class="text-white/20" />
              {/if}
              {#if dl}
                <span class="absolute top-0 right-0 px-1.5 py-0.5 rounded-none bg-[#07080a]/90 text-[10px] font-mono tabular-nums font-medium {dl.status === 'failed' ? 'text-rose-300' : dl.status === 'paused' ? 'text-amber-300/90' : 'text-accent'}">
                  {dl.status === 'failed' ? 'Ошибка' : `${Math.round(dlPct)}%`}
                </span>
                <div class="absolute inset-x-0 bottom-0 h-[3px] bg-black/50">
                  <div
                    class="h-full transition-all duration-200 {dl.status === 'failed' ? 'bg-rose-500' : dl.status === 'paused' ? 'bg-amber-400/80' : 'bg-accent'}"
                    style="width: {dlPct}%"
                  ></div>
                </div>
              {/if}
            </div>
            <div class="p-3 space-y-1">
              <div class="text-sm font-semibold text-white truncate">{share.title}</div>
              <div class="flex items-center justify-between text-[11px] font-mono text-[#8e95a2] tabular-nums">
                <span>{formatBytesRu(share.totalBytes)}</span>
                <span class="flex items-center gap-1"><Users size={12} /> {share.onlineSeeders}</span>
              </div>
            </div>
          </button>
        {/each}
        </div>
      </div>
    {/if}
  {/if}
</div>

{#if selectedShare}
  {@const canStream = isVideoShare(selectedShare)}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/80 flex items-center justify-center p-6 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeShareModal();
    }}
  >
    <div
      data-nav-orientation="vertical"
      class="w-full max-w-lg rounded-none bg-[#0d1117] border border-white/10 p-6 space-y-4 bp-modal-panel"
    >
      <div class="flex items-start justify-between gap-4">
        <div class="min-w-0">
          <h2 class="text-lg font-bold text-white truncate">{selectedShare.title}</h2>
          <div class="text-xs text-[#8e95a2] font-mono mt-0.5 tabular-nums">
            {selectedShare.version ? `${selectedShare.version} · ` : ''}{formatBytesRu(selectedShare.totalBytes)} · сидеры: {selectedShare.onlineSeeders}
          </div>
        </div>
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={closeShareModal}
          class="w-8 h-8 rounded-none text-[#8e95a2] hover:text-white hover:bg-white/[0.08] flex items-center justify-center cursor-pointer shrink-0"
        >
          <X size={17} />
        </button>
      </div>

      {#if selectedShare.description}
        <p class="text-sm text-[#cbd5e1] whitespace-pre-wrap leading-relaxed line-clamp-6">
          {selectedShare.description}
        </p>
      {/if}

      {#if selectedShareDownload && !selectedShare.localPath}
        {@const modalPct = Math.min(100, Math.max(0, selectedShareDownload.progressPercent || 0))}
        <div class="rounded-none bg-[#11141c] border border-white/[0.06] p-3.5 space-y-2">
          <div class="flex items-center justify-between text-xs">
            <span class="font-medium {selectedShareDownload.status === 'failed' ? 'text-rose-300' : selectedShareDownload.status === 'paused' ? 'text-amber-300/90' : 'text-accent'}">
              {selectedShareDownload.status === 'failed' ? 'Ошибка' : selectedShareDownload.status === 'paused' ? 'На паузе' : selectedShareDownload.status === 'queued' ? 'В очереди' : 'Скачивание'}
            </span>
            <span class="font-mono tabular-nums text-white">{modalPct.toFixed(1)}%</span>
          </div>
          <div class="h-[3px] rounded-none bg-white/[0.08] overflow-hidden">
            <div
              class="h-full transition-all duration-200 {selectedShareDownload.status === 'failed' ? 'bg-rose-500' : selectedShareDownload.status === 'paused' ? 'bg-amber-400/80' : 'bg-accent'}"
              style="width: {modalPct}%"
            ></div>
          </div>
          <div class="flex items-center justify-between text-[11px] font-mono tabular-nums text-[#8e95a2]">
            <span>{formatBytesRu(selectedShareDownload.downloadedBytes)} / {formatBytesRu(selectedShareDownload.totalBytes || selectedShare.totalBytes)}</span>
            {#if selectedShareDownload.status === 'downloading' && selectedShareDownload.speedBytesPerSec > 0}
              <span class="text-white/85">{formatSpeedRu(selectedShareDownload.speedBytesPerSec)}</span>
            {/if}
          </div>
        </div>
      {/if}

      <div class="flex flex-col gap-2 pt-1">
        {#if canStream}
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={() => startWatching(selectedShare!)}
            class="w-full h-11 rounded-none bg-accent text-accent-fg text-xs uppercase tracking-[0.08em] font-semibold hover:bg-accent-hover flex items-center justify-center gap-2 cursor-pointer transition-colors"
          >
            <Play size={16} weight="fill" />
            <span>Смотреть</span>
          </button>
        {/if}

        {#if selectedShare.localPath}
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={() => {
              const p = selectedShare?.localPath || '';
              closeShareModal();
              if (p) onOpenFolder(p);
            }}
            class="w-full h-10 rounded-none bg-[#11141c] border border-white/10 hover:bg-white/[0.08] text-white text-sm font-medium flex items-center justify-center gap-2 cursor-pointer transition-colors"
          >
            <FolderOpen size={16} />
            <span>Открыть папку</span>
          </button>
        {:else if !selectedShareDownload}
          <button
            data-nav-item
            data-nav-row
            type="button"
            disabled={isDownloading}
            onclick={() => download(selectedShare!)}
            class="w-full h-10 rounded-none {canStream ? 'bg-[#11141c] border border-white/10 text-white hover:bg-white/[0.08]' : 'bg-accent text-accent-fg hover:bg-accent-hover'} text-xs uppercase tracking-[0.08em] font-semibold flex items-center justify-center gap-2 disabled:opacity-50 cursor-pointer transition-colors"
          >
            <DownloadSimple size={16} weight="bold" />
            <span>{isDownloading ? 'Запуск...' : 'Скачать'}</span>
          </button>
        {/if}
      </div>
    </div>
  </div>
{/if}

{#if playingShare}
  <CommunityVideoPlayer
    roomId={playingShare.roomId}
    share={playingShare}
    preserveTitleBar={false}
    onClose={stopWatching}
    onToast={onNotify}
  />
{/if}
