<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { fade } from 'svelte/transition';
  import {
    ArrowsClockwise,
    Pause,
    Play,
    HardDrive,
    FolderOpen,
    Gear,
    GameController,
    Sliders,
    Check,
    ArrowCircleUp
  } from 'phosphor-svelte';
  import { downloadsStore } from '../stores/downloads.svelte';
  import { formatSpeedRu, formatEta } from '../utils/downloadFormatters';
  import { GetDiskSpaceInfo, GetStorageDrives } from '../../../bindings/gamevault/downloadsapi';
  import { WindowGetSize, WindowSetSize, WindowIsMaximised } from '../wails/runtime';
  import type * as main from '../../../bindings/gamevault/models';
  import type * as downloader from '../../../bindings/gamevault/pkg/downloader/models';

  let {
    gamesCount = 0,
    hasSources = false,
    activeServerName = '',
    isCatalogLoading = false,
    isRefreshing = false,
    catalogStatusText = '',
    metadataProgress = { isSyncing: false, isPaused: false, current: 0, total: 0, currentGame: '' },
    downloadPath = 'C:\\Ducke',
    maxSpeedKBps = 0,
    isGamepadConnected = false,
    appVersion = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '',
    availableUpdateVersion = '',
    onNavigateDownloads = () => {},
    onOpenSources = () => {},
    onOpenStorageSettings = () => {},
    onOpenCacheSettings = () => {},
    onOpenAbout = () => {},
    onRefreshCatalog = () => {},
    onPauseAll = () => {},
    onResumeAll = () => {},
    onUpdateSpeedLimit = (kbps: number) => {},
    onUpdateDownloadPath = (path: string) => {},
    onOpenFolder = (path: string) => {},
    onCheckForUpdates = () => {},
    onOpenShortcutsHelp = () => {},
    onToggleBigPicture = () => {}
  } = $props();

  const SPEED_PRESETS = [
    { label: 'Без ограничений', kbps: 0 },
    { label: '25 МБ/с', kbps: 25600 },
    { label: '10 МБ/с', kbps: 10240 },
    { label: '5 МБ/с', kbps: 5120 },
    { label: '2 МБ/с', kbps: 2048 },
    { label: '1 МБ/с', kbps: 1024 }
  ];

  let openPopover = $state<'speed' | 'storage' | null>(null);
  let diskInfo = $state<main.DiskSpaceInfo | null>(null);
  let drives = $state<downloader.StorageDriveInfo[]>([]);
  let isLoadingDrives = $state(false);
  let isMaximised = $state(false);
  let metadataDoneRecently = $state(false);
  let wasMetaSyncing = false;
  let metaDisplayMode = $state<'progress' | 'detail'>('progress');
  let isMetaHovered = $state(false);
  let metaDoneTimer: any = null;
  let diskPollTimer: any = null;
  let rootEl = $state<HTMLElement | null>(null);

  // Resize grip drag state
  let isResizing = $state(false);
  let resizeStartX = 0;
  let resizeStartY = 0;
  let resizeStartW = 1280;
  let resizeStartH = 800;
  let resizeRaf: number | null = null;
  let resizeGripEl = $state<HTMLElement | null>(null);

  // Derived telemetry
  let currentDl = $derived(downloadsStore.currentDownload);
  let activeCount = $derived(downloadsStore.activeCount);
  let downloadingCount = $derived(downloadsStore.downloadingCount);
  let pausedCount = $derived(downloadsStore.pausedCount);
  let totalSpeed = $derived(downloadsStore.totalSpeedBytes);

  let dlPercent = $derived(currentDl ? Math.min(100, Math.max(0, Math.round(currentDl.progressPercent || 0))) : 0);
  let isDlExtracting = $derived(currentDl?.status === 'extracting');
  let isDlPaused = $derived(
    currentDl
      ? !isDlExtracting &&
          (currentDl.status === 'paused' ||
            currentDl.status === 'failed' ||
            (downloadingCount === 0 && pausedCount > 0))
      : false
  );

  let metaPercent = $derived.by(() => {
    if (!metadataProgress.total || metadataProgress.total <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round((metadataProgress.current / metadataProgress.total) * 100)));
  });

  let speedLabel = $derived.by(() => {
    if (!maxSpeedKBps || maxSpeedKBps <= 0) return '∞';
    if (maxSpeedKBps >= 1024) {
      const mb = maxSpeedKBps / 1024;
      return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} МБ/с`;
    }
    return `${maxSpeedKBps} КБ/с`;
  });

  let isLowDiskSpace = $derived(
    !!(diskInfo && diskInfo.freeBytes > 0 && diskInfo.freeBytes < 20 * 1024 * 1024 * 1024)
  );

  let formattedGamesCount = $derived(
    gamesCount > 0 ? gamesCount.toLocaleString('ru-RU') : '0'
  );

  $effect(() => {
    const syncing = metadataProgress.isSyncing;
    const paused = !!metadataProgress.isPaused;
    if (syncing || paused) {
      if (!wasMetaSyncing && !paused) {
        metaDisplayMode = 'progress';
      }
      if (paused) {
        isMetaHovered = false;
      }
      if (metadataDoneRecently) {
        metadataDoneRecently = false;
        if (metaDoneTimer) {
          clearTimeout(metaDoneTimer);
          metaDoneTimer = null;
        }
      }
    } else {
      isMetaHovered = false;
      if (wasMetaSyncing && metadataProgress.total > 0) {
        metadataDoneRecently = true;
        if (metaDoneTimer) clearTimeout(metaDoneTimer);
        metaDoneTimer = setTimeout(() => {
          metadataDoneRecently = false;
        }, 2600);
      }
    }
    wasMetaSyncing = syncing && !paused;
  });

  $effect(() => {
    if (!metadataProgress.isSyncing || metadataProgress.isPaused || isMetaHovered) return;
    const timer = setInterval(() => {
      metaDisplayMode = metaDisplayMode === 'progress' ? 'detail' : 'progress';
    }, 2800);
    return () => clearInterval(timer);
  });

  async function refreshDiskInfo() {
    try {
      if (typeof GetDiskSpaceInfo === 'function') {
        diskInfo = await GetDiskSpaceInfo(downloadPath || '');
      }
    } catch {}
  }

  $effect(() => {
    const _path = downloadPath;
    refreshDiskInfo();
  });

  $effect(() => {
    const _histLen = downloadsStore.completedHistory.length;
    refreshDiskInfo();
  });

  async function toggleStoragePopover() {
    if (openPopover === 'storage') {
      openPopover = null;
      return;
    }
    openPopover = 'storage';
    isLoadingDrives = true;
    try {
      await refreshDiskInfo();
      if (typeof GetStorageDrives === 'function') {
        const res = await GetStorageDrives();
        drives = Array.isArray(res) ? res : [];
      }
    } catch {
      drives = [];
    } finally {
      isLoadingDrives = false;
    }
  }

  async function syncMaximisedState() {
    try {
      if (typeof WindowIsMaximised === 'function') {
        isMaximised = await WindowIsMaximised();
      }
    } catch {}
  }

  function handleWindowClick(e: MouseEvent) {
    if (!openPopover) return;
    const target = e.target as Node | null;
    if (rootEl && target && !rootEl.contains(target)) {
      openPopover = null;
    }
  }

  function handleWindowKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && openPopover) {
      openPopover = null;
    }
  }

  async function handleResizePointerDown(e: PointerEvent) {
    if (e.button !== 0 || isMaximised) return;
    e.preventDefault();
    e.stopPropagation();

    openPopover = null;
    try {
      const size = await WindowGetSize();
      resizeStartW = size?.w || window.innerWidth;
      resizeStartH = size?.h || window.innerHeight;
    } catch {
      resizeStartW = window.innerWidth;
      resizeStartH = window.innerHeight;
    }
    resizeStartX = e.screenX;
    resizeStartY = e.screenY;
    isResizing = true;

    if (resizeGripEl) {
      try {
        resizeGripEl.setPointerCapture(e.pointerId);
      } catch {}
    }
  }

  function handleResizePointerMove(e: PointerEvent) {
    if (!isResizing) return;
    const nextW = Math.max(1024, Math.round(resizeStartW + (e.screenX - resizeStartX)));
    const nextH = Math.max(640, Math.round(resizeStartH + (e.screenY - resizeStartY)));

    if (resizeRaf !== null) {
      cancelAnimationFrame(resizeRaf);
    }
    resizeRaf = requestAnimationFrame(() => {
      resizeRaf = null;
      try {
        WindowSetSize(nextW, nextH);
      } catch {}
    });
  }

  function handleResizePointerUp(e: PointerEvent) {
    if (!isResizing) return;
    isResizing = false;
    if (resizeRaf !== null) {
      cancelAnimationFrame(resizeRaf);
      resizeRaf = null;
    }
    if (resizeGripEl) {
      try {
        if (resizeGripEl.hasPointerCapture(e.pointerId)) {
          resizeGripEl.releasePointerCapture(e.pointerId);
        }
      } catch {}
    }
    syncMaximisedState();
  }

  function selectDriveForDownloads(drivePath: string) {
    if (!drivePath) return;
    const clean = drivePath.replace(/[\\/]+$/, '');
    const nextPath = /^[a-zA-Z]:$/.test(clean) ? `${clean}\\Ducke` : `${clean}/Ducke`;
    onUpdateDownloadPath(nextPath);
    openPopover = null;
  }

  function getDriveUsedPercent(d: downloader.StorageDriveInfo): number {
    if (!d.totalBytes || d.totalBytes <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round(((d.totalBytes - d.freeBytes) / d.totalBytes) * 100)));
  }

  function isCurrentDrive(d: downloader.StorageDriveInfo): boolean {
    if (!d.path || !downloadPath) return false;
    const normDrive = d.path.toLowerCase().replace(/[\\/]+$/, '');
    const normDl = downloadPath.toLowerCase();
    return normDl.startsWith(normDrive);
  }

  onMount(() => {
    refreshDiskInfo();
    syncMaximisedState();
    diskPollTimer = setInterval(() => {
      if (!document.hidden) {
        refreshDiskInfo();
      }
    }, 30000);
    window.addEventListener('resize', syncMaximisedState);
  });

  onDestroy(() => {
    if (diskPollTimer) clearInterval(diskPollTimer);
    if (metaDoneTimer) clearTimeout(metaDoneTimer);
    if (resizeRaf !== null) cancelAnimationFrame(resizeRaf);
    window.removeEventListener('resize', syncMaximisedState);
  });
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<footer
  bind:this={rootEl}
  class="relative h-7 w-full grid grid-cols-[1fr_auto_1fr] items-center gap-2 pl-3 pr-1.5 bg-canvas theme-chrome-bottom text-[11px] text-white/40 select-none flex-shrink-0 z-30"
>
  <!-- Left Zone: Catalog Count & Active Metadata Progress -->
  <div class="flex items-center gap-2 min-w-0 justify-self-start overflow-hidden max-w-full">
    <button
      type="button"
      class="flex items-center gap-1.5 px-2 h-5 rounded-[6px] hover:bg-white/[0.06] hover:text-white/85 transition-colors duration-150 cursor-pointer min-w-0"
      onclick={() => (hasSources ? onRefreshCatalog() : onOpenSources())}
      title={isCatalogLoading || isRefreshing
        ? catalogStatusText || 'Обновление каталога...'
        : hasSources
          ? `${activeServerName ? `Сервер: ${activeServerName} · ` : ''}${formattedGamesCount} игр (нажмите для обновления)`
          : 'Источники игр не настроены — открыть настройки'}
    >
      {#if isCatalogLoading || isRefreshing || catalogStatusText !== ''}
        <ArrowsClockwise size={12} class="text-accent animate-spin flex-shrink-0" />
        <span class="truncate max-w-[180px] text-white/75">
          {catalogStatusText || 'Обновление...'}
        </span>
      {:else if hasSources}
        <span class="font-mono tabular-nums text-white/55">{formattedGamesCount}</span>
        <span class="hidden sm:inline text-white/35">игр</span>
      {:else}
        <span class="truncate">Нет источников</span>
      {/if}
    </button>

    {#if metadataProgress.isSyncing || metadataProgress.isPaused || metadataDoneRecently}
      {@const showMetaProgress = metaDisplayMode === 'progress' && metadataProgress.total > 0}
      <button
        type="button"
        transition:fade={{ duration: 240 }}
        onmouseenter={() => (isMetaHovered = true)}
        onmouseleave={() => (isMetaHovered = false)}
        class="flex items-center px-2 h-5 rounded-[6px] hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer min-w-0"
        onclick={() => onOpenCacheSettings()}
        title={metadataProgress.isPaused
          ? `Метаданные на паузе (${metadataProgress.current}/${metadataProgress.total}) — открыть Настройки → Метаданные`
          : metadataProgress.isSyncing
            ? metadataProgress.currentGame
              ? `Метаданные (${metadataProgress.current}/${metadataProgress.total}): ${metadataProgress.currentGame} — Настройки → Метаданные`
              : `Синхронизация метаданных (${metadataProgress.current}/${metadataProgress.total}) — Настройки → Метаданные`
            : 'Метаданные обновлены — открыть Настройки → Метаданные'}
      >
        <span class="grid items-center overflow-hidden">
          {#if metadataDoneRecently && !metadataProgress.isSyncing && !metadataProgress.isPaused}
            <span
              in:fade={{ duration: 260, delay: 60 }}
              out:fade={{ duration: 180 }}
              class="[grid-area:1/1] flex items-center gap-1.5 text-white/75 whitespace-nowrap"
            >
              <Check size={11} weight="bold" class="text-accent flex-shrink-0" />
              <span>Метаданные обновлены</span>
            </span>
          {:else if metadataProgress.isPaused}
            <span
              in:fade={{ duration: 260, delay: 60 }}
              out:fade={{ duration: 180 }}
              class="[grid-area:1/1] flex items-center gap-1.5 text-amber-300/90 whitespace-nowrap"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-amber-400 flex-shrink-0"></span>
              <span>Пауза</span>
              {#if metadataProgress.total > 0}
                <span class="text-white/25">·</span>
                <span class="font-mono tabular-nums text-[10px]">
                  {metadataProgress.current}/{metadataProgress.total}
                </span>
              {/if}
            </span>
          {:else if showMetaProgress}
            <span
              in:fade={{ duration: 260, delay: 60 }}
              out:fade={{ duration: 180 }}
              class="[grid-area:1/1] flex items-center gap-2 whitespace-nowrap"
            >
              <span class="w-16 h-1 rounded-full bg-white/[0.08] overflow-hidden flex-shrink-0">
                <span
                  class="block h-full bg-accent transition-all duration-300"
                  style="width: {metaPercent}%"
                ></span>
              </span>
              <span class="font-mono tabular-nums text-accent text-[10px]">
                {metadataProgress.current}/{metadataProgress.total}
              </span>
            </span>
          {:else}
            <span
              in:fade={{ duration: 260, delay: 60 }}
              out:fade={{ duration: 180 }}
              class="[grid-area:1/1] flex items-center gap-1.5 min-w-0 max-w-[185px]"
            >
              {#if metadataProgress.total <= 0}
                <ArrowsClockwise size={11} class="text-accent animate-spin flex-shrink-0" />
              {:else}
                <span class="w-1.5 h-1.5 rounded-full bg-accent flex-shrink-0"></span>
              {/if}
              {#if metadataProgress.currentGame}
                <span class="text-white/40 flex-shrink-0 hidden sm:inline">Метаданные</span>
                <span class="text-white/20 flex-shrink-0 hidden sm:inline">·</span>
                <span class="text-white/65 truncate">{metadataProgress.currentGame}</span>
              {:else}
                <span class="text-white/55 truncate">Метаданные</span>
              {/if}
            </span>
          {/if}
        </span>
      </button>
    {/if}
  </div>

  <!-- Center Zone: Contextual (fixed center track so left metadata changes never shift it) -->
  <div class="flex items-center justify-center gap-1 min-w-0 justify-self-center">
    {#if currentDl}
      {#if isDlPaused}
        <div class="flex items-center gap-1 min-w-0">
          <button
            type="button"
            class="flex items-center gap-1.5 px-1.5 h-5 rounded-[5px] text-white/50 hover:text-white/85 hover:bg-white/[0.05] transition-colors duration-150 cursor-pointer min-w-0"
            onclick={() => onNavigateDownloads()}
            title={`${currentDl.gameTitle} — ${dlPercent}% (На паузе)`}
          >
            <span class="truncate max-w-[140px] sm:max-w-[200px]">
              {currentDl.gameTitle}
            </span>
            {#if activeCount > 1}
              <span
                class="text-white/30 font-mono tabular-nums text-[10px] leading-none flex-shrink-0"
                title={`Всего активных/в очереди: ${activeCount}`}
              >
                +{activeCount - 1}
              </span>
            {/if}
          </button>

          <button
            type="button"
            class="flex items-center gap-1 px-1.5 h-5 rounded-[5px] text-white/50 hover:text-white/85 hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer flex-shrink-0"
            onclick={() => onResumeAll()}
            title="Возобновить загрузки"
            aria-label="Возобновить загрузки"
          >
            <Play size={9} weight="fill" />
            <span>Возобновить</span>
          </button>
        </div>
      {:else}
        <div class="flex items-center gap-0.5 min-w-0">
          <button
            type="button"
            class="flex items-center gap-2 px-1.5 h-5 rounded-[5px] hover:bg-white/[0.05] transition-colors duration-150 cursor-pointer min-w-0"
            onclick={() => onNavigateDownloads()}
            title={`${currentDl.gameTitle} — ${dlPercent}% (${formatSpeedRu(totalSpeed || currentDl.speedBytesPerSec)}${currentDl.etaSeconds > 0 ? ` · ${formatEta(currentDl.etaSeconds)}` : ''})`}
          >
            <span class="text-white/60 truncate max-w-[120px] sm:max-w-[170px]">
              {currentDl.gameTitle}
            </span>
            <div class="w-14 h-[3px] rounded-full bg-white/[0.08] overflow-hidden flex-shrink-0">
              <div
                class="h-full transition-all duration-300 {isDlExtracting ? 'bg-emerald-400' : 'bg-accent/65'} {isDlExtracting && dlPercent <= 0 ? 'animate-pulse w-full' : ''}"
                style={isDlExtracting && dlPercent <= 0 ? undefined : `width: ${dlPercent}%`}
              ></div>
            </div>
            <span class="font-mono tabular-nums text-[10px] {isDlExtracting ? 'text-emerald-400' : 'text-white/45'} flex-shrink-0">
              {dlPercent}%
            </span>
            <span class="font-mono tabular-nums text-[10px] text-white/35 flex-shrink-0">
              {#if isDlExtracting}
                Распаковка
              {:else if totalSpeed > 0 || currentDl.speedBytesPerSec > 0}
                {formatSpeedRu(totalSpeed || currentDl.speedBytesPerSec)}
              {:else if currentDl.speedDisplay}
                {currentDl.speedDisplay}
              {:else}
                Ожидание...
              {/if}
            </span>
            {#if activeCount > 1}
              <span
                class="text-white/30 font-mono tabular-nums text-[10px] leading-none flex-shrink-0"
                title={`Всего активных/в очереди: ${activeCount}`}
              >
                +{activeCount - 1}
              </span>
            {/if}
          </button>

          <button
            type="button"
            class="w-5 h-5 rounded-[5px] flex items-center justify-center hover:bg-white/[0.06] text-white/40 hover:text-white/80 transition-colors duration-150 cursor-pointer flex-shrink-0"
            onclick={() => onPauseAll()}
            title="Приостановить все загрузки"
            aria-label="Приостановить все загрузки"
          >
            <Pause size={10} weight="fill" />
          </button>
        </div>
      {/if}
    {/if}

    {#if (currentDl && !isDlPaused) || (!currentDl && maxSpeedKBps > 0)}
      <div class="relative flex-shrink-0">
        <button
          type="button"
          class="flex items-center gap-1 px-1.5 h-5 rounded-[5px] text-white/35 hover:text-white/75 hover:bg-white/[0.05] transition-colors duration-150 cursor-pointer"
          onclick={(e) => {
            e.stopPropagation();
            openPopover = openPopover === 'speed' ? null : 'speed';
          }}
          title={maxSpeedKBps > 0 ? `Лимит скорости: ${speedLabel}` : 'Лимит скорости: Без ограничений'}
          aria-label="Лимит скорости загрузки"
        >
          <Sliders size={11} />
          <span class="font-mono tabular-nums text-[10px]">{speedLabel}</span>
        </button>

        {#if openPopover === 'speed'}
          <div
            class="absolute bottom-7 left-1/2 -translate-x-1/2 w-48 p-1.5 rounded-[8px] bg-elevated z-50 flex flex-col gap-0.5 animate-fade-in"
            role="menu"
          >
            <div class="px-2.5 py-1 text-[10px] font-medium uppercase tracking-wider text-white/35">
              Лимит скорости
            </div>
            {#each SPEED_PRESETS as preset}
              {@const isSelected = (maxSpeedKBps || 0) === preset.kbps}
              <button
                type="button"
                class="w-full px-2.5 py-1.5 rounded-[6px] flex items-center justify-between text-[12px] transition-colors duration-150 cursor-pointer {isSelected ? 'bg-white/[0.08] text-accent font-medium' : 'text-white/75 hover:bg-white/[0.06] hover:text-white'}"
                onclick={() => {
                  onUpdateSpeedLimit(preset.kbps);
                  openPopover = null;
                }}
              >
                <span>{preset.label}</span>
                {#if isSelected}
                  <Check size={12} weight="bold" />
                {/if}
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}
  </div>

  <!-- Right Zone: Storage, Gamepad (when connected), Version & Resize Grip -->
  <div class="flex items-center justify-end gap-1 min-w-0 justify-self-end">
    <!-- Storage & Drive Picker Popover -->
    <div class="relative">
      <button
        type="button"
        class="flex items-center gap-1.5 px-2 h-5 rounded-[6px] hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer {isLowDiskSpace ? 'text-amber-400' : 'text-white/45 hover:text-white/85'}"
        onclick={(e) => {
          e.stopPropagation();
          toggleStoragePopover();
        }}
        title={diskInfo ? `Свободно на диске (${downloadPath}): ${diskInfo.freeGB}` : `Папка загрузок: ${downloadPath}`}
      >
        <HardDrive size={12} />
        <span class="font-mono tabular-nums text-[10px] {isLowDiskSpace ? 'text-amber-400 font-medium' : ''}">
          {diskInfo?.freeGB && diskInfo.freeGB !== '—' ? diskInfo.freeGB : 'Диск'}
        </span>
      </button>

      {#if openPopover === 'storage'}
        <div
          class="absolute bottom-7 right-0 w-72 p-3 rounded-[8px] bg-elevated z-50 flex flex-col gap-3 animate-fade-in"
          role="dialog"
          aria-label="Хранилище загрузок"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="text-[11.5px] font-medium text-white">Папка загрузок</span>
            <span class="font-mono text-[10px] text-white/40 truncate max-w-[155px]" title={downloadPath}>
              {downloadPath}
            </span>
          </div>

          {#if isLoadingDrives}
            <div class="py-3 text-center text-[11px] text-white/40">Чтение дисков...</div>
          {:else if drives.length > 0}
            <div class="flex flex-col gap-1 max-h-44 overflow-y-auto">
              {#each drives as d}
                {@const active = isCurrentDrive(d)}
                {@const usedPct = getDriveUsedPercent(d)}
                <button
                  type="button"
                  class="w-full px-2.5 py-1.5 rounded-[6px] flex flex-col gap-1 text-left transition-colors duration-150 cursor-pointer {active ? 'bg-white/[0.08]' : 'hover:bg-white/[0.05]'}"
                  onclick={() => selectDriveForDownloads(d.path)}
                >
                  <div class="flex items-center justify-between text-[11px]">
                    <span class="text-white/90 font-medium truncate max-w-[140px]">
                      {d.label || d.path}
                    </span>
                    <span class="font-mono tabular-nums text-[10px] {active ? 'text-accent' : 'text-white/45'}">
                      {d.freeGB} своб.
                    </span>
                  </div>
                  <div class="w-full h-1 rounded-full bg-white/[0.08] overflow-hidden">
                    <div
                      class="h-full {usedPct >= 90 ? 'bg-amber-400' : active ? 'bg-accent' : 'bg-white/30'}"
                      style="width: {usedPct}%"
                    ></div>
                  </div>
                </button>
              {/each}
            </div>
          {/if}

          <div class="flex items-center gap-1.5">
            <button
              type="button"
              class="flex-1 h-7 px-2 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white/90 text-[11px] font-medium flex items-center justify-center gap-1.5 transition-colors duration-150 cursor-pointer"
              onclick={() => {
                onOpenFolder(downloadPath);
                openPopover = null;
              }}
            >
              <FolderOpen size={13} />
              <span>Открыть</span>
            </button>
            <button
              type="button"
              class="flex-1 h-7 px-2 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white/75 hover:text-white text-[11px] font-medium flex items-center justify-center gap-1.5 transition-colors duration-150 cursor-pointer"
              onclick={() => {
                onOpenStorageSettings();
                openPopover = null;
              }}
            >
              <Gear size={13} />
              <span>Настроить</span>
            </button>
          </div>
        </div>
      {/if}
    </div>

    <!-- Gamepad Indicator (only when connected) -->
    {#if isGamepadConnected}
      <button
        type="button"
        class="flex items-center gap-1 px-2 h-5 rounded-[6px] text-accent hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
        onclick={() => onToggleBigPicture()}
        title="Геймпад подключён — открыть Big Picture (F11)"
      >
        <GameController size={12} weight="fill" />
        <span class="hidden md:inline text-[10px] font-medium">Геймпад</span>
      </button>
    {/if}

    <!-- Version / Update Indicator -->
    <button
      type="button"
      class="flex items-center gap-1 px-2 h-5 rounded-[6px] hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer {availableUpdateVersion ? 'text-accent' : 'text-white/35 hover:text-white/80'}"
      onclick={() => (availableUpdateVersion ? onOpenAbout() : onCheckForUpdates())}
      title={availableUpdateVersion ? `Доступно обновление v${availableUpdateVersion}` : `Версия v${appVersion} — проверить обновления`}
    >
      {#if availableUpdateVersion}
        <ArrowCircleUp size={12} weight="fill" />
        <span class="font-mono tabular-nums text-[10px] font-medium">v{availableUpdateVersion}</span>
      {:else}
        <span class="font-mono tabular-nums text-[10px]">v{appVersion}</span>
      {/if}
    </button>

    <!-- Minimal 6-Dot Window Resize Grip -->
    {#if !isMaximised}
      <div
        bind:this={resizeGripEl}
        role="button"
        tabindex="-1"
        aria-label="Изменить размер окна"
        title="Потяните для изменения размера окна"
        class="w-4 h-5 ml-0.5 flex items-end justify-end pr-0.5 pb-0.5 cursor-nwse-resize text-white/20 hover:text-white/60 transition-colors duration-150 touch-none"
        onpointerdown={handleResizePointerDown}
        onpointermove={handleResizePointerMove}
        onpointerup={handleResizePointerUp}
        onpointercancel={handleResizePointerUp}
      >
        <svg width="10" height="10" viewBox="0 0 11 11" fill="currentColor" aria-hidden="true">
          <rect x="8" y="2" width="2" height="2" rx="0.4" />
          <rect x="5" y="5" width="2" height="2" rx="0.4" />
          <rect x="8" y="5" width="2" height="2" rx="0.4" />
          <rect x="2" y="8" width="2" height="2" rx="0.4" />
          <rect x="5" y="8" width="2" height="2" rx="0.4" />
          <rect x="8" y="8" width="2" height="2" rx="0.4" />
        </svg>
      </div>
    {/if}
  </div>
</footer>
