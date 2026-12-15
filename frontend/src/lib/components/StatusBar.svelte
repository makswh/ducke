<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    ArrowsClockwise,
    DownloadSimple,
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
  import { GetDiskSpaceInfo, GetStorageDrives } from '../../../wailsjs/go/main/App';
  import { WindowGetSize, WindowSetSize, WindowIsMaximised } from '../../../wailsjs/runtime/runtime';
  import type { main, downloader } from '../../../wailsjs/go/models';

  let {
    gamesCount = 0,
    hasSources = false,
    activeServerName = '',
    isCatalogLoading = false,
    isRefreshing = false,
    catalogStatusText = '',
    metadataProgress = { isSyncing: false, current: 0, total: 0, currentGame: '' },
    downloadPath = 'C:\\Ducke',
    maxSpeedKBps = 0,
    isGamepadConnected = false,
    appVersion = '1.2.3',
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
    { label: 'Без ограничений', kbps: 0, short: '∞' },
    { label: '25 МБ/с', kbps: 25600, short: '25 МБ/с' },
    { label: '10 МБ/с', kbps: 10240, short: '10 МБ/с' },
    { label: '5 МБ/с', kbps: 5120, short: '5 МБ/с' },
    { label: '2 МБ/с', kbps: 2048, short: '2 МБ/с' },
    { label: '1 МБ/с', kbps: 1024, short: '1 МБ/с' }
  ];

  let openPopover = $state<'speed' | 'storage' | null>(null);
  let diskInfo = $state<main.DiskSpaceInfo | null>(null);
  let drives = $state<downloader.StorageDriveInfo[]>([]);
  let isLoadingDrives = $state(false);
  let isMaximised = $state(false);
  let metadataDoneRecently = $state(false);
  let wasMetaSyncing = $state(false);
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
  let isDlPaused = $derived(
    currentDl
      ? currentDl.status === 'paused' || currentDl.status === 'failed' || (downloadingCount === 0 && pausedCount > 0)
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
    if (wasMetaSyncing && !syncing && metadataProgress.total > 0) {
      metadataDoneRecently = true;
      if (metaDoneTimer) clearTimeout(metaDoneTimer);
      metaDoneTimer = setTimeout(() => {
        metadataDoneRecently = false;
      }, 3000);
    }
    wasMetaSyncing = syncing;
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
    // Refresh free disk space after a download finishes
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
  class="relative h-8 w-full flex items-center justify-between gap-2 pl-3 pr-1.5 bg-[#07080a] border-t border-white/[0.06] text-[11px] text-[#8e95a2] select-none flex-shrink-0 z-30"
>
  <!-- Left Zone: Sources / Catalog & Metadata Progress -->
  <div class="flex items-center gap-2 min-w-0">
    <!-- Catalog & Sources Status -->
    <button
      type="button"
      class="flex items-center gap-1.5 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] hover:text-white transition-colors cursor-pointer min-w-0"
      onclick={() => (hasSources ? onRefreshCatalog() : onOpenSources())}
      title={isCatalogLoading || isRefreshing
        ? catalogStatusText || 'Обновление каталога...'
        : hasSources
          ? `${activeServerName ? `Сервер: ${activeServerName} · ` : ''}${formattedGamesCount} игр (нажмите для обновления)`
          : 'Источники игр не настроены — открыть настройки'}
    >
      {#if isCatalogLoading || isRefreshing || catalogStatusText !== ''}
        <ArrowsClockwise size={13} class="text-sky-400 animate-spin flex-shrink-0" />
        <span class="truncate max-w-[180px] text-[#cbd5e1]">
          {catalogStatusText || 'Обновление...'}
        </span>
      {:else if hasSources}
        <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 flex-shrink-0"></span>
        <span class="font-mono tabular-nums text-[#cbd5e1]">{formattedGamesCount}</span>
        <span class="hidden sm:inline text-[#8e95a2]">игр</span>
      {:else}
        <span class="w-1.5 h-1.5 rounded-full bg-[#64748b] flex-shrink-0"></span>
        <span class="truncate">Нет источников</span>
      {/if}
    </button>

    <!-- Metadata Enrichment Status (only during active sync or brief completion) -->
    {#if metadataProgress.isSyncing || metadataDoneRecently}
      <span class="h-3 w-px bg-white/[0.06] hidden sm:inline-block flex-shrink-0"></span>
      <button
        type="button"
        class="flex items-center gap-2 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] transition-colors cursor-pointer min-w-0"
        onclick={() => onOpenCacheSettings()}
        title={metadataProgress.currentGame
          ? `Синхронизация метаданных: ${metadataProgress.currentGame}`
          : 'Открыть настройки кэша и метаданных'}
      >
        {#if metadataDoneRecently && !metadataProgress.isSyncing}
          <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 flex-shrink-0"></span>
          <span class="text-emerald-400 font-medium truncate">Метаданные обновлены</span>
        {:else}
          <span class="hidden md:inline text-[#8e95a2]">Метаданные</span>
          {#if metadataProgress.total > 0}
            <div class="w-12 h-1 rounded-full bg-white/10 overflow-hidden flex-shrink-0">
              <div
                class="h-full bg-sky-400 transition-all duration-300"
                style="width: {metaPercent}%"
              ></div>
            </div>
            <span class="font-mono tabular-nums text-sky-400 text-[10px]">
              {metadataProgress.current}/{metadataProgress.total}
            </span>
          {:else}
            <ArrowsClockwise size={12} class="text-sky-400 animate-spin" />
          {/if}
          {#if metadataProgress.currentGame}
            <span class="hidden xl:inline text-[#64748b] truncate max-w-[150px]">
              {metadataProgress.currentGame}
            </span>
          {/if}
        {/if}
      </button>
    {/if}
  </div>

  <!-- Center Zone: Active Download Progress Panel (moved from NavRail) & Speed Limit -->
  <div class="flex items-center justify-center gap-1.5 min-w-0 flex-1 max-w-[520px]">
    {#if currentDl}
      <div class="flex items-center gap-1 min-w-0">
        <!-- Main Active Download Progress Segment -->
        <button
          type="button"
          class="flex items-center gap-2 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] transition-colors cursor-pointer min-w-0"
          onclick={() => onNavigateDownloads()}
          title={`${currentDl.gameTitle} — ${dlPercent}% (${isDlPaused ? 'На паузе' : formatSpeedRu(totalSpeed || currentDl.speedBytesPerSec)})`}
        >
          <DownloadSimple
            size={13}
            weight="bold"
            class="flex-shrink-0 {isDlPaused ? 'text-amber-400' : 'text-sky-400'}"
          />
          <span class="text-white font-medium truncate max-w-[120px] sm:max-w-[170px]">
            {currentDl.gameTitle}
          </span>
          <div class="w-16 sm:w-24 h-1.5 rounded-full bg-white/10 overflow-hidden flex-shrink-0">
            <div
              class="h-full transition-all duration-300 {isDlPaused ? 'bg-amber-400' : 'bg-sky-400'}"
              style="width: {dlPercent}%"
            ></div>
          </div>
          <span class="font-mono tabular-nums text-[10px] font-semibold {isDlPaused ? 'text-amber-400' : 'text-sky-400'} flex-shrink-0">
            {dlPercent}%
          </span>
          <span class="font-mono tabular-nums text-[10px] text-[#cbd5e1] flex-shrink-0">
            {#if isDlPaused}
              Пауза
            {:else if totalSpeed > 0 || currentDl.speedBytesPerSec > 0}
              {formatSpeedRu(totalSpeed || currentDl.speedBytesPerSec)}
            {:else if currentDl.speedDisplay}
              {currentDl.speedDisplay}
            {:else}
              Ожидание...
            {/if}
          </span>
          {#if !isDlPaused && currentDl.etaSeconds > 0}
            <span class="hidden lg:inline font-mono tabular-nums text-[10px] text-[#64748b] flex-shrink-0">
              · {formatEta(currentDl.etaSeconds)}
            </span>
          {/if}
          {#if activeCount > 1}
            <span
              class="text-[#8e95a2] font-mono tabular-nums text-[10px] leading-none flex-shrink-0"
              title={`Всего активных/в очереди: ${activeCount}`}
            >
              +{activeCount - 1}
            </span>
          {/if}
        </button>

        <!-- Inline Pause / Resume All Button -->
        <button
          type="button"
          class="w-6 h-6 rounded-[6px] flex items-center justify-center hover:bg-white/[0.08] text-[#cbd5e1] hover:text-white transition-colors cursor-pointer flex-shrink-0"
          onclick={() => (downloadingCount > 0 ? onPauseAll() : onResumeAll())}
          title={downloadingCount > 0 ? 'Приостановить все загрузки' : 'Возобновить загрузки'}
          aria-label={downloadingCount > 0 ? 'Приостановить все загрузки' : 'Возобновить загрузки'}
        >
          {#if downloadingCount > 0}
            <Pause size={12} weight="fill" />
          {:else}
            <Play size={12} weight="fill" />
          {/if}
        </button>
      </div>
    {:else}
      <button
        type="button"
        class="flex items-center gap-1.5 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] hover:text-white transition-colors cursor-pointer"
        onclick={() => onNavigateDownloads()}
        title="Открыть менеджер загрузок"
      >
        <DownloadSimple size={13} class="text-[#64748b]" />
        <span class="hidden lg:inline text-[#64748b]">Загрузок нет</span>
        <span class="lg:hidden text-[#64748b]">Загрузки</span>
      </button>
    {/if}

    <!-- Speed Limit Selector + Popover -->
    <div class="relative flex-shrink-0">
      <button
        type="button"
        class="flex items-center gap-1 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] transition-colors cursor-pointer {maxSpeedKBps > 0 ? 'text-sky-400 bg-sky-400/10' : 'text-[#64748b] hover:text-[#cbd5e1]'}"
        onclick={(e) => {
          e.stopPropagation();
          openPopover = openPopover === 'speed' ? null : 'speed';
        }}
        title={maxSpeedKBps > 0 ? `Лимит скорости: ${speedLabel}` : 'Лимит скорости: Без ограничений'}
        aria-label="Лимит скорости загрузки"
      >
        <Sliders size={12} />
        <span class="font-mono tabular-nums text-[10px]">{speedLabel}</span>
      </button>

      {#if openPopover === 'speed'}
        <div
          class="absolute bottom-8 left-1/2 -translate-x-1/2 w-48 p-1.5 rounded-[8px] bg-[#0d1117] border border-white/10 shadow-xl z-50 flex flex-col gap-0.5"
          role="menu"
        >
          <div class="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-[#64748b]">
            Лимит скорости
          </div>
          {#each SPEED_PRESETS as preset}
            {@const isSelected = (maxSpeedKBps || 0) === preset.kbps}
            <button
              type="button"
              class="w-full px-2 py-1.5 rounded-[5px] flex items-center justify-between text-xs transition-colors cursor-pointer {isSelected ? 'bg-sky-400/15 text-sky-400 font-medium' : 'text-[#cbd5e1] hover:bg-white/[0.06] hover:text-white'}"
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
  </div>

  <!-- Right Zone: Storage Popover, Gamepad, Version/Updates, Shortcuts F1 & 6-dot Resize Grip -->
  <div class="flex items-center gap-1 flex-shrink-0">
    <!-- Storage & Drive Picker Popover -->
    <div class="relative">
      <button
        type="button"
        class="flex items-center gap-1.5 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] transition-colors cursor-pointer {isLowDiskSpace ? 'text-amber-400' : 'hover:text-white'}"
        onclick={(e) => {
          e.stopPropagation();
          toggleStoragePopover();
        }}
        title={diskInfo ? `Свободно на диске (${downloadPath}): ${diskInfo.freeGB}` : `Папка загрузок: ${downloadPath}`}
      >
        <HardDrive size={13} class={isLowDiskSpace ? 'text-amber-400' : 'text-[#8e95a2]'} />
        <span class="font-mono tabular-nums text-[10px] {isLowDiskSpace ? 'text-amber-400 font-semibold' : 'text-[#cbd5e1]'}">
          {diskInfo?.freeGB && diskInfo.freeGB !== '—' ? diskInfo.freeGB : 'Диск'}
        </span>
      </button>

      {#if openPopover === 'storage'}
        <div
          class="absolute bottom-8 right-0 w-72 p-2.5 rounded-[8px] bg-[#0d1117] border border-white/10 shadow-xl z-50 flex flex-col gap-2"
          role="dialog"
          aria-label="Хранилище загрузок"
        >
          <div class="flex items-center justify-between border-b border-white/[0.06] pb-1.5">
            <span class="text-[11px] font-semibold text-white">Папка загрузок</span>
            <span class="font-mono text-[10px] text-[#64748b] truncate max-w-[155px]" title={downloadPath}>
              {downloadPath}
            </span>
          </div>

          {#if isLoadingDrives}
            <div class="py-3 text-center text-[11px] text-[#64748b]">Чтение дисков...</div>
          {:else if drives.length > 0}
            <div class="flex flex-col gap-1 max-h-44 overflow-y-auto">
              {#each drives as d}
                {@const active = isCurrentDrive(d)}
                {@const usedPct = getDriveUsedPercent(d)}
                <button
                  type="button"
                  class="w-full px-2 py-1.5 rounded-[6px] flex flex-col gap-1 text-left transition-colors cursor-pointer {active ? 'bg-sky-400/12' : 'hover:bg-white/[0.05]'}"
                  onclick={() => selectDriveForDownloads(d.path)}
                >
                  <div class="flex items-center justify-between text-[11px]">
                    <span class="text-white font-medium truncate max-w-[140px]">
                      {d.label || d.path}
                    </span>
                    <span class="font-mono tabular-nums text-[10px] {active ? 'text-sky-400' : 'text-[#8e95a2]'}">
                      {d.freeGB} своб.
                    </span>
                  </div>
                  <div class="w-full h-1 rounded-full bg-white/[0.08] overflow-hidden">
                    <div
                      class="h-full {usedPct >= 90 ? 'bg-amber-400' : active ? 'bg-sky-400' : 'bg-white/30'}"
                      style="width: {usedPct}%"
                    ></div>
                  </div>
                </button>
              {/each}
            </div>
          {/if}

          <div class="flex items-center gap-1.5 pt-1 border-t border-white/[0.06]">
            <button
              type="button"
              class="flex-1 h-7 px-2 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-white text-[11px] font-medium flex items-center justify-center gap-1.5 transition-colors cursor-pointer"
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
              class="flex-1 h-7 px-2 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-[#cbd5e1] hover:text-white text-[11px] font-medium flex items-center justify-center gap-1.5 transition-colors cursor-pointer"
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

    <!-- Gamepad Indicator (shown when connected) -->
    {#if isGamepadConnected}
      <button
        type="button"
        class="flex items-center gap-1 px-2 h-6 rounded-[6px] bg-sky-400/10 text-sky-400 hover:bg-sky-400/15 transition-colors cursor-pointer"
        onclick={() => onToggleBigPicture()}
        title="Геймпад подключён — открыть Big Picture (F11)"
      >
        <GameController size={13} weight="fill" />
        <span class="hidden md:inline text-[10px] font-medium">Геймпад</span>
      </button>
    {/if}

    <!-- Version / Available Update Badge -->
    <button
      type="button"
      class="flex items-center gap-1 px-2 h-6 rounded-[6px] hover:bg-white/[0.06] transition-colors cursor-pointer {availableUpdateVersion ? 'text-emerald-400 bg-emerald-400/10' : 'text-[#64748b] hover:text-[#cbd5e1]'}"
      onclick={() => (availableUpdateVersion ? onOpenAbout() : onCheckForUpdates())}
      title={availableUpdateVersion ? `Доступно обновление v${availableUpdateVersion}` : `Версия v${appVersion} — проверить обновления`}
    >
      {#if availableUpdateVersion}
        <ArrowCircleUp size={13} weight="fill" />
        <span class="font-mono tabular-nums text-[10px] font-semibold">v{availableUpdateVersion}</span>
      {:else}
        <span class="font-mono tabular-nums text-[10px]">v{appVersion}</span>
      {/if}
    </button>

    <!-- Shortcuts Help (F1) -->
    <button
      type="button"
      class="hidden md:inline-flex items-center justify-center px-1.5 h-6 rounded-[6px] hover:bg-white/[0.06] text-[#64748b] hover:text-white font-mono text-[10px] transition-colors cursor-pointer"
      onclick={() => onOpenShortcutsHelp()}
      title="Горячие клавиши (F1)"
    >
      F1
    </button>

    <!-- Steam-style 6-Dot Window Resize Grip -->
    {#if !isMaximised}
      <div
        bind:this={resizeGripEl}
        role="button"
        tabindex="-1"
        aria-label="Изменить размер окна"
        title="Потяните для изменения размера окна"
        class="w-4 h-6 ml-0.5 flex items-end justify-end pr-0.5 pb-1 cursor-nwse-resize text-white/30 hover:text-white/75 transition-colors touch-none"
        onpointerdown={handleResizePointerDown}
        onpointermove={handleResizePointerMove}
        onpointerup={handleResizePointerUp}
        onpointercancel={handleResizePointerUp}
      >
        <svg width="11" height="11" viewBox="0 0 11 11" fill="currentColor" aria-hidden="true">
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
