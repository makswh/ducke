<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Pause,
    Play,
    X,
    FolderOpen,
    Trash as Trash2,
    HardDrive,
    DownloadSimple as Download,
    ArrowClockwise as RefreshCw,
    ArrowRight,
    ChartBar,
    ChartLineUp,
    GameController
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { buildCatalogIndex, findGameInCatalog } from '../../utils/catalogLookup';
  import { sanitizeMediaUrl } from '../../utils/mediaUtils';
  import {
    matchesDownloadRecordSource,
    type SourceFilterType
  } from '../../utils/sourceUtils';
  import {
    formatSpeedRu,
    formatBytesRu,
    formatDownloadDate,
    formatEta
  } from '../../utils/downloadFormatters';
  import BigPictureSpeedChart from './downloads/BigPictureSpeedChart.svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    activeDownloads: _propActiveDownloads = [] as any[],
    downloadHistory: _propDownloadHistory = [] as any[],
    downloadPath = '',
    onPause = (_id: string) => {},
    onResume = (_id: string) => {},
    onCancel = (_id: string) => {},
    onPauseAll = () => {},
    onResumeAll = () => {},
    onClearCompleted = () => {},
    onDeleteRecord = (_id: string, _removeFiles: boolean) => {},
    onOpenFolder = (_path: string) => {},
    onSelectGame = (_game: any) => {},
    onGoToCatalog = () => {}
  } = $props();

  let isMounted = true;
  let resolvedCovers = $state<Record<string, string>>({});
  let resolvedLogos = $state<Record<string, string>>({});
  let imageLoadFailed = $state<Record<string, boolean>>({});
  const inFlightCovers = new Set<string>();
  const inFlightLogos = new Set<string>();

  let catalogIndex = $derived.by(() => buildCatalogIndex(games, torrentGames));

  function findGame(gameId?: number, gameTitle?: string): any {
    const found = findGameInCatalog(catalogIndex, { gameId, title: gameTitle });
    if (found) return found;
    return {
      id: gameId || 0,
      cleanTitle: gameTitle || 'Игра',
      rawName: gameTitle || 'Игра',
      steamTitle: gameTitle || 'Игра',
      steamAppId: 0
    };
  }

  function handleOpenGame(gameId?: number, gameTitle?: string) {
    sound.playSelect();
    onSelectGame(findGame(gameId, gameTitle));
  }

  async function resolveMissingLogo(title: string, gameId?: number) {
    if (!title || !isMounted) return;
    const key = title.trim().toLowerCase();
    if (resolvedLogos[key] !== undefined || inFlightLogos.has(key)) return;
    inFlightLogos.add(key);
    try {
      const g = findGameInCatalog(catalogIndex, { gameId, title });
      const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
      const url = await AppAPI.ResolveGameLogo(g?.id || gameId || 0, searchTitle, g?.steamAppId || 0);
      if (isMounted) resolvedLogos[key] = sanitizeMediaUrl(url || '');
    } catch {
      if (isMounted) resolvedLogos[key] = '';
    }
  }

  async function resolveMissingCover(title: string, gameId?: number) {
    if (!title || !isMounted) return;
    const key = title.trim().toLowerCase();
    if (resolvedCovers[key] !== undefined || inFlightCovers.has(key)) return;
    inFlightCovers.add(key);
    try {
      const g = findGameInCatalog(catalogIndex, { gameId, title });
      const appId = g?.steamAppId || 0;
      const gId = g?.id || gameId || 0;
      const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
      const url = (await AppAPI.ResolveGameBanner(gId, searchTitle, appId)) || (await AppAPI.ResolveGameCover(gId, searchTitle, appId));
      if (isMounted) resolvedCovers[key] = sanitizeMediaUrl(url || '');
    } catch {
      if (isMounted) resolvedCovers[key] = '';
    }
  }

  function getArtwork(gameId: number | undefined, title: string | undefined, mode: 'bg' | 'banner' | 'cover' | 'logo', fallbackCover?: string): string {
    const key = (title || '').trim().toLowerCase();
    const g = findGameInCatalog(catalogIndex, { gameId, title });

    if (mode === 'logo') {
      if (resolvedLogos[key] !== undefined) {
        return resolvedLogos[key] && !imageLoadFailed[resolvedLogos[key]] ? resolvedLogos[key] : '';
      }
      if (g?.steamAppId && g.steamAppId > 0) {
        const steamLogo = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/logo.png`;
        if (!imageLoadFailed[steamLogo]) return steamLogo;
      }
      if (title) resolveMissingLogo(title, gameId);
      return '';
    }

    const candidates: (string | undefined)[] =
      mode === 'bg'
        ? [
            g?.backgroundImage,
            g?.screenshots?.[0],
            g?.steamAppId > 0 ? `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg` : undefined,
            g?.steamAppId > 0 ? `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page.bg.jpg` : undefined,
            fallbackCover
          ]
        : mode === 'banner'
          ? [
              g?.headerImage,
              g?.steamAppId > 0 ? `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg` : undefined,
              g?.backgroundImage,
              g?.capsuleImage,
              fallbackCover
            ]
          : [
              g?.capsuleImage,
              g?.headerImage,
              g?.backgroundImage,
              g?.steamAppId > 0 ? `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg` : undefined,
              fallbackCover
            ];

    for (const raw of candidates) {
      const url = sanitizeMediaUrl(raw);
      if (url && !imageLoadFailed[url]) return url;
    }

    if (resolvedCovers[key] !== undefined && resolvedCovers[key] && !imageLoadFailed[resolvedCovers[key]]) {
      return resolvedCovers[key];
    }
    if (title) resolveMissingCover(title, gameId);
    return '';
  }

  let diskSpace = $state<{ freeBytes: number; totalBytes: number; freeGB: string; totalGB: string } | null>(null);
  let peakSpeedBytes = $state<number>(0);

  let safeActiveDownloads = $derived(downloadsStore.safeActiveDownloads);
  let currentDownload = $derived(downloadsStore.currentDownload);
  let queuedDownloads = $derived(downloadsStore.queuedDownloads);
  let safeDownloadHistory = $derived(downloadsStore.completedHistory);
  let totalSpeedBytes = $derived(downloadsStore.totalSpeedBytes);

  type HistorySort = 'date_desc' | 'date_asc' | 'name' | 'size_desc';
  let historySort = $state<HistorySort>('date_desc');
  let historySourceFilter = $state<SourceFilterType>('all');

  let sortedDownloadHistory = $derived.by(() => {
    let list = [...safeDownloadHistory];
    if (historySourceFilter !== 'all') {
      list = list.filter((r) => matchesDownloadRecordSource(r, historySourceFilter));
    }
    if (historySort === 'date_desc') list.sort((a, b) => (b.updatedAt || b.createdAt || 0) - (a.updatedAt || a.createdAt || 0));
    else if (historySort === 'date_asc') list.sort((a, b) => (a.updatedAt || a.createdAt || 0) - (b.updatedAt || b.createdAt || 0));
    else if (historySort === 'name') list.sort((a, b) => (a.gameTitle || '').localeCompare(b.gameTitle || ''));
    else if (historySort === 'size_desc') list.sort((a, b) => (b.totalBytes || 0) - (a.totalBytes || 0));
    return list;
  });

  $effect(() => {
    if (totalSpeedBytes > peakSpeedBytes) peakSpeedBytes = totalSpeedBytes;
  });

  let isLinux = $state<boolean>(false);
  let installerMap = $state<Record<string, string>>({});
  let installingId = $state<string | null>(null);

  async function checkInstallers() {
    if (!isLinux) {
      try {
        isLinux = await AppAPI.IsLinuxSystem();
      } catch {}
    }
    if (!isLinux) return;
    for (const record of safeDownloadHistory) {
      if (record.status === 'completed' && record.localPath && !installerMap[record.id]) {
        try {
          const inst = await AppAPI.FindLinuxInstaller(record.localPath);
          if (inst) installerMap[record.id] = inst;
        } catch {}
      }
    }
  }

  async function handleLaunchInstaller(installerPath: string, recordId?: string) {
    if (!installerPath) return;
    sound.playSelect();
    try {
      if (recordId) installingId = recordId;
      await AppAPI.LaunchLinuxInstaller(installerPath);
    } finally {
      setTimeout(() => {
        if (installingId === recordId) installingId = null;
      }, 3000);
    }
  }

  $effect(() => {
    if (safeDownloadHistory.length > 0) checkInstallers();
  });

  let downloadingCount = $derived(safeActiveDownloads.filter((d) => d.status === 'downloading').length);
  let pausedCount = $derived(safeActiveDownloads.filter((d) => d.status === 'paused' || d.status === 'failed').length);

  async function loadDiskSpace() {
    try {
      const info = await AppAPI.GetDiskSpaceInfo(downloadPath);
      if (isMounted && info && info.freeBytes > 0) diskSpace = info;
    } catch {}
  }

  let activeBackgroundUrl = $derived(
    currentDownload ? getArtwork(currentDownload.gameId, currentDownload.gameTitle, 'bg', currentDownload.coverImage) : ''
  );

  let speedHistory = $state<number[]>(Array(90).fill(0));
  let diskHistory = $state<number[]>(Array(90).fill(0));

  function cycleHistorySort() {
    const sorts: HistorySort[] = ['date_desc', 'date_asc', 'name', 'size_desc'];
    historySort = sorts[(sorts.indexOf(historySort) + 1) % sorts.length];
    sound.playTab();
  }

  function cycleHistorySource() {
    const sources: SourceFilterType[] = ['all', 'ddl', 'torrent', 'ftp'];
    historySourceFilter = sources[(sources.indexOf(historySourceFilter) + 1) % sources.length];
    sound.playTab();
  }

  onMount(() => {
    isMounted = true;
    downloadsStore.refresh();
    loadDiskSpace();
    const diskTimer = setInterval(() => isMounted && loadDiskSpace(), 5000);
    const speedTimer = setInterval(() => {
      if (!isMounted) return;
      const curNet = totalSpeedBytes;
      const curDisk =
        currentDownload?.status === 'extracting'
          ? currentDownload.speedBytesPerSec || 0
          : currentDownload?.status === 'downloading'
            ? Math.round(curNet * 0.95)
            : 0;
      speedHistory = [...speedHistory.slice(1), curNet];
      diskHistory = [...diskHistory.slice(1), curDisk];
    }, 1000);

    const handleBtnY = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      if (safeDownloadHistory.length > 1) {
        cycleHistorySort();
        e.preventDefault();
      }
    };

    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    setTimeout(() => gamepad.retryFocusZone('detail'), 100);

    return () => {
      isMounted = false;
      clearInterval(diskTimer);
      clearInterval(speedTimer);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
    };
  });
</script>

<div data-nav-zone="detail" class="flex-1 flex flex-col h-full overflow-y-auto relative select-none bg-canvas text-white font-sans">
  {#if activeBackgroundUrl}
    <div
      class="theme-ambient-backdrop absolute top-0 left-0 right-0 h-[600px] overflow-hidden pointer-events-none z-0 select-none"
      style="mask-image: linear-gradient(to bottom, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.7) 35%, rgba(0,0,0,0.2) 75%, rgba(0,0,0,0) 100%); -webkit-mask-image: linear-gradient(to bottom, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.7) 35%, rgba(0,0,0,0.2) 75%, rgba(0,0,0,0) 100%);"
    >
      <img
        src={activeBackgroundUrl}
        alt=""
        referrerpolicy="no-referrer"
        class="w-full h-full object-cover object-top brightness-60 contrast-105 opacity-70"
        onerror={() => (imageLoadFailed[activeBackgroundUrl] = true)}
      />
      <div class="absolute inset-0 bg-gradient-to-b from-canvas/40 via-canvas/75 to-canvas"></div>
      <div class="absolute inset-0 bg-gradient-to-r from-canvas/80 via-transparent to-canvas/80"></div>
    </div>
  {/if}

  <!-- Top Active Download Deck -->
  {#if currentDownload}
    {@const isDownloading = currentDownload.status === 'downloading'}
    {@const isExtracting = currentDownload.status === 'extracting'}
    {@const isPaused = currentDownload.status === 'paused'}
    {@const isScanning = currentDownload.status === 'scanning'}
    {@const isFailed = currentDownload.status === 'failed'}
    {@const percent = (currentDownload.progressPercent || 0).toFixed(1)}
    {@const logoUrl = getArtwork(currentDownload.gameId, currentDownload.gameTitle, 'logo')}
    {@const bannerUrl = getArtwork(currentDownload.gameId, currentDownload.gameTitle, 'banner', currentDownload.coverImage)}

    <div class="relative z-10 w-full bg-panel border-b border-white/[0.06] overflow-hidden flex flex-col md:flex-row items-stretch min-h-[175px]">
      <button
        data-surface="dark"
        data-nav-item
        type="button"
        onclick={() => handleOpenGame(currentDownload.gameId, currentDownload.gameTitle)}
        class="relative w-full md:w-[400px] lg:w-[460px] shrink-0 h-[175px] overflow-hidden bg-canvas text-left cursor-pointer group focus:outline-none focus:ring-1 focus:ring-white/40"
        title="Страница игры"
      >
        {#if bannerUrl && !imageLoadFailed[bannerUrl]}
          <img
            src={bannerUrl}
            alt={currentDownload.gameTitle}
            referrerpolicy="no-referrer"
            class="w-full h-full object-cover brightness-90 group-hover:scale-105 transition-transform duration-300"
            onerror={() => {
              imageLoadFailed[bannerUrl] = true;
              resolveMissingCover(currentDownload.gameTitle, currentDownload.gameId);
            }}
          />
        {/if}
        <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/30 to-transparent"></div>
        <div class="absolute top-0 bottom-0 right-0 w-16 bg-gradient-to-r from-transparent to-panel hidden md:block"></div>

        <div class="absolute bottom-3.5 left-5 right-5 flex items-end z-20">
          {#if logoUrl && !imageLoadFailed[logoUrl]}
            <img
              src={logoUrl}
              alt={currentDownload.gameTitle}
              class="max-h-12 sm:max-h-14 max-w-[85%] object-contain object-left filter drop-shadow-[0_2px_8px_rgba(0,0,0,0.95)]"
              onerror={() => {
                imageLoadFailed[logoUrl] = true;
                resolveMissingLogo(currentDownload.gameTitle, currentDownload.gameId);
              }}
            />
          {:else}
            <span class="text-lg sm:text-xl font-black text-white uppercase tracking-wider line-clamp-2">
              {currentDownload.gameTitle}
            </span>
          {/if}
        </div>
      </button>

      <!-- Live Telemetry Graph -->
      <div class="absolute bottom-0 left-[260px] sm:left-[300px] md:left-[340px] right-[400px] sm:right-[440px] md:right-[480px] h-[100px] z-10 pointer-events-none overflow-hidden hidden sm:flex items-end">
        <BigPictureSpeedChart {speedHistory} {diskHistory} {peakSpeedBytes} />
      </div>

      <!-- Middle Tactical Controls -->
      <div class="hidden md:flex flex-col justify-center py-4 px-3 relative z-20 shrink-0 space-y-2">
        <button
          data-nav-item
          type="button"
          class="w-10 h-10 rounded-[12px] bg-white/5 hover:bg-white/10 focus:ring-1 focus:ring-white focus:outline-none flex items-center justify-center text-muted hover:text-white transition-colors cursor-pointer"
          onclick={() => handleOpenGame(currentDownload.gameId, currentDownload.gameTitle)}
          title="Страница игры"
        >
          <GameController class="w-4 h-4" />
        </button>
        {#if currentDownload.localPath}
          <button
            data-nav-item
            type="button"
            class="w-10 h-10 rounded-[12px] bg-white/5 hover:bg-white/10 focus:ring-1 focus:ring-white focus:outline-none flex items-center justify-center text-muted hover:text-white transition-colors cursor-pointer"
            onclick={() => {
              sound.playSelect();
              onOpenFolder(currentDownload.localPath);
            }}
            title="Открыть папку"
          >
            <FolderOpen class="w-4 h-4" />
          </button>
        {/if}
        <button
          data-nav-item
          type="button"
          class="w-10 h-10 rounded-[12px] bg-white/5 hover:bg-rose-500/20 focus:ring-1 focus:ring-rose-400 focus:outline-none flex items-center justify-center text-muted hover:text-rose-400 transition-colors cursor-pointer"
          onclick={() => {
            sound.playBack();
            onCancel(currentDownload.downloadId);
          }}
          title="Отменить загрузку"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <!-- Right Progress & Speed Panel -->
      <div class="flex-1 min-w-0 md:max-w-[480px] ml-auto flex flex-col justify-between px-5 sm:px-7 py-4 bg-panel relative z-20 border-t md:border-t-0 md:border-l border-white/[0.06]">
        <div class="flex flex-col items-start min-w-0">
          <div class="flex items-center gap-5 text-xs font-mono tabular-nums">
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold text-sky-400">
                <ChartBar size={12} weight="bold" />
                <span>Сеть</span>
              </div>
              <span class="text-sm font-mono font-bold text-white">{formatSpeedRu(totalSpeedBytes)}</span>
            </div>
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold text-sky-400">
                <ChartLineUp size={12} weight="bold" />
                <span>Пик</span>
              </div>
              <span class="text-sm font-mono font-bold text-white">{formatSpeedRu(peakSpeedBytes)}</span>
            </div>
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold text-emerald-400">
                <span class="w-2.5 h-0.5 bg-emerald-400 inline-block"></span>
                <span>Диск</span>
              </div>
              <span class="text-sm font-mono font-bold {isExtracting ? 'text-emerald-400' : 'text-white'}">
                {formatSpeedRu(
                  isExtracting
                    ? currentDownload.speedBytesPerSec || 0
                    : isDownloading
                      ? Math.round(totalSpeedBytes * 0.96)
                      : 0
                )}
              </span>
            </div>
          </div>

          {#if diskSpace}
            <div class="text-[11px] font-sans text-muted mt-1.5 flex items-center gap-1.5">
              <HardDrive class="w-3.5 h-3.5 text-[#64748b]" />
              <span>Свободно: <strong class="text-white font-mono font-medium tabular-nums">{diskSpace.freeGB}</strong></span>
            </div>
          {/if}
        </div>

        <div class="space-y-2 my-2">
          <div class="flex items-center justify-between text-xs font-mono tabular-nums">
            <span class="text-white font-bold">{percent}%</span>
            <div class="flex items-center gap-1.5 text-xs font-mono text-subtle">
              <span>{formatBytesRu(currentDownload.downloadedBytes)} / {formatBytesRu(currentDownload.totalBytes)}</span>
              <Download class="w-3.5 h-3.5 text-muted" />
            </div>
          </div>
          <div class="h-1.5 w-full bg-white/[0.08] rounded-full overflow-hidden">
            <div
              class="h-full transition-all duration-300 {isExtracting ? 'bg-emerald-400' : 'bg-sky-400'} {isExtracting && (currentDownload.progressPercent || 0) <= 0 ? 'animate-pulse w-full' : ''}"
              style={isExtracting && (currentDownload.progressPercent || 0) <= 0 ? undefined : `width: ${percent}%`}
            ></div>
          </div>
          {#if currentDownload.currentFile || (currentDownload.totalFiles && currentDownload.totalFiles > 0)}
            <div class="flex items-center justify-between gap-2 text-[11px] font-mono text-[#64748b] truncate">
              <span class="truncate">{currentDownload.currentFile || 'Подготовка файлов'}</span>
              {#if currentDownload.totalFiles && currentDownload.totalFiles > 0}
                <span class="shrink-0 tabular-nums">{currentDownload.fileIndex || 1} / {currentDownload.totalFiles}</span>
              {/if}
            </div>
          {/if}
        </div>

        <div class="flex items-center justify-between gap-3 pt-1 min-w-0">
          <span class="text-xs font-mono truncate tabular-nums {isExtracting ? 'text-emerald-400' : 'text-muted'}">
            {#if isPaused}Пауза{:else if isExtracting}{currentDownload.etaSeconds > 0 ? `Распаковка · ${formatEta(currentDownload.etaSeconds)}` : 'Распаковка архива...'}{:else if isDownloading}{currentDownload.etaSeconds > 0 ? `Осталось ${formatEta(currentDownload.etaSeconds)}` : 'Загрузка...'}{:else if isScanning}Проверка файлов...{:else if isFailed}<span class="text-rose-400">Ошибка: {currentDownload.errorMessage || 'Сбой'}</span>{:else}В очереди{/if}
          </span>

          {#if isExtracting}
            <div
              class="w-11 h-11 bg-white/[0.06] text-emerald-400 flex items-center justify-center rounded-[12px] shrink-0"
              title="Распаковка архива"
            >
              <RefreshCw class="w-5 h-5 animate-spin" />
            </div>
          {:else}
            <button
              data-nav-item
              type="button"
              class="w-11 h-11 bg-accent hover:bg-accent-hover focus:ring-1 focus:ring-white focus:outline-none text-white flex items-center justify-center rounded-[12px] transition-all cursor-pointer shrink-0"
              onclick={() => {
                sound.playSelect();
                if (isDownloading || isScanning) onPause(currentDownload.downloadId);
                else onResume(currentDownload.downloadId);
              }}
              title={isDownloading || isScanning ? 'Пауза' : 'Продолжить'}
            >
              {#if isDownloading || isScanning}
                <Pause class="w-5 h-5 fill-white text-white" />
              {:else}
                <Play class="w-5 h-5 fill-white text-white ml-0.5" />
              {/if}
            </button>
          {/if}
        </div>
      </div>
    </div>
  {:else}
    <div class="relative z-10 w-full bg-panel border-b border-white/[0.06] px-8 py-7 flex flex-col sm:flex-row items-center justify-between gap-6">
      <div class="space-y-1 text-center sm:text-left">
        <h2 class="text-base font-bold text-white uppercase tracking-wider">Очередь пуста</h2>
        {#if diskSpace}
          <p class="text-xs text-muted">
            Свободно на диске: <span class="text-white font-mono font-semibold tabular-nums">{diskSpace.freeGB}</span>
          </p>
        {/if}
      </div>
      <button
        data-nav-item
        type="button"
        class="px-5 py-2.5 rounded-[10px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-medium cursor-pointer transition-colors flex items-center gap-2"
        onclick={() => {
          sound.playSelect();
          onGoToCatalog();
        }}
      >
        <span>Открыть Библиотеку</span>
        <ArrowRight class="w-3.5 h-3.5" />
      </button>
    </div>
  {/if}

  <!-- Lower Queued & Completed History -->
  <div class="relative z-10 w-full flex-1 flex flex-col px-6 sm:px-10 lg:px-12 py-8 space-y-8 pb-24">
    <div class="flex items-center justify-between flex-wrap gap-4 border-b border-white/[0.06] pb-4">
      <div class="flex items-center gap-3 text-xs text-muted font-mono">
        <span>В очереди: <strong class="text-white font-bold">{safeActiveDownloads.length}</strong></span>
        <span>•</span>
        <span>В архиве: <strong class="text-white font-bold">{safeDownloadHistory.length}</strong></span>
      </div>

      <div class="flex items-center gap-3">
        {#if downloadingCount > 0}
          <button
            data-nav-item
            type="button"
            class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 text-white text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
            onclick={() => {
              sound.playSelect();
              onPauseAll();
            }}
          >
            <Pause class="w-3.5 h-3.5" />
            <span>Пауза всех</span>
          </button>
        {/if}

        {#if pausedCount > 0}
          <button
            data-nav-item
            type="button"
            class="px-4 py-2 rounded-[10px] bg-accent hover:bg-accent-hover text-white text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
            onclick={() => {
              sound.playSelect();
              onResumeAll();
            }}
          >
            <Play class="w-3.5 h-3.5 fill-current" />
            <span>Возобновить все</span>
          </button>
        {/if}

        {#if safeDownloadHistory.length > 0}
          <button
            data-nav-item
            type="button"
            class="px-4 py-2 rounded-[10px] bg-white/5 hover:bg-rose-500/20 text-muted hover:text-rose-300 text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
            onclick={() => {
              sound.playBack();
              onClearCompleted();
            }}
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>Очистить историю</span>
          </button>
        {/if}
      </div>
    </div>

    {#if queuedDownloads.length > 0}
      <section class="space-y-4">
        <div class="flex items-center gap-3">
          <span class="text-xs font-semibold uppercase text-muted tracking-wider whitespace-nowrap">Далее ({queuedDownloads.length})</span>
          <div class="flex-1 h-px bg-white/[0.06]"></div>
        </div>

        <div class="space-y-2.5">
          {#each queuedDownloads as qItem, idx (qItem.downloadId)}
            {@const qCover = getArtwork(qItem.gameId, qItem.gameTitle, 'cover', qItem.coverImage)}
            <div class="w-full p-3.5 sm:p-4 rounded-[12px] bg-panel hover:bg-card border border-white/[0.06] transition-colors flex items-center justify-between gap-4">
              <div
                role="button"
                tabindex="0"
                class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/title"
                onclick={() => handleOpenGame(qItem.gameId, qItem.gameTitle)}
                onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(qItem.gameId, qItem.gameTitle)}
              >
                <span class="text-xs font-mono text-[#64748b] w-6 text-center font-bold tabular-nums">#{idx + 1}</span>
                <div class="w-24 h-12 rounded-[8px] bg-black/50 overflow-hidden flex-shrink-0">
                  {#if qCover && !imageLoadFailed[qCover]}
                    <img
                      src={qCover}
                      alt=""
                      class="w-full h-full object-cover group-hover/title:scale-105 transition-transform"
                      onerror={() => {
                        imageLoadFailed[qCover] = true;
                        resolveMissingCover(qItem.gameTitle, qItem.gameId);
                      }}
                    />
                  {:else}
                    <div class="w-full h-full flex items-center justify-center text-[#64748b]">
                      <GameController size={18} />
                    </div>
                  {/if}
                </div>
                <div class="min-w-0">
                  <h4 class="text-sm font-semibold text-white group-hover/title:text-sky-300 transition-colors truncate">{qItem.gameTitle}</h4>
                  <span class="text-[11px] font-mono text-muted block mt-0.5 tabular-nums">{formatBytesRu(qItem.totalBytes)}</span>
                </div>
              </div>

              <div class="flex items-center gap-2.5 flex-shrink-0">
                <button
                  data-nav-item
                  type="button"
                  class="h-9 px-3.5 rounded-[10px] bg-white/[0.06] hover:bg-accent hover:text-white text-subtle flex items-center gap-1.5 text-xs font-semibold cursor-pointer transition-colors"
                  onclick={() => {
                    sound.playSelect();
                    onResume(qItem.downloadId);
                  }}
                >
                  <Play class="w-3.5 h-3.5 fill-current ml-0.5" />
                  <span>Старт</span>
                </button>
                <button
                  data-nav-item
                  type="button"
                  class="w-9 h-9 rounded-[10px] bg-white/[0.06] hover:bg-rose-600/30 text-muted hover:text-rose-400 flex items-center justify-center cursor-pointer transition-colors"
                  onclick={() => {
                    sound.playBack();
                    onCancel(qItem.downloadId);
                  }}
                  title="Удалить"
                >
                  <X class="w-4 h-4" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      </section>
    {/if}

    <section class="space-y-4">
      <div class="flex items-center gap-3">
        <span class="text-xs font-semibold uppercase text-muted tracking-wider whitespace-nowrap">
          Завершено ({safeDownloadHistory.length})
        </span>
        <div class="flex-1 h-px bg-white/[0.06]"></div>
        {#if safeDownloadHistory.length > 1}
          <button
            data-nav-item
            type="button"
            class="h-8 bg-white/[0.05] hover:bg-white/10 {historySourceFilter !== 'all' ? 'text-white bg-white/10' : 'text-muted'} text-xs px-3 rounded-[8px] cursor-pointer transition-colors"
            onclick={cycleHistorySource}
          >
            {#if historySourceFilter === 'all'}Все источники{:else if historySourceFilter === 'ddl'}DDL{:else if historySourceFilter === 'torrent'}Торрент{:else}FTP{/if}
          </button>
          <button
            data-nav-item
            type="button"
            class="h-8 bg-white/[0.05] hover:bg-white/10 text-muted hover:text-white text-xs px-3 rounded-[8px] cursor-pointer transition-colors"
            onclick={cycleHistorySort}
            title="Сортировка [Y]"
          >
            {#if historySort === 'date_desc'}Сначала новые{:else if historySort === 'date_asc'}Сначала старые{:else if historySort === 'name'}По названию{:else}По размеру{/if}
          </button>
        {/if}
      </div>

      {#if safeDownloadHistory.length === 0}
        <p class="text-xs text-[#64748b] py-2">История пуста</p>
      {:else}
        <div class="space-y-2.5">
          {#each sortedDownloadHistory as record (record.id)}
            {@const rCover = getArtwork(record.gameId, record.gameTitle, 'cover')}
            <div class="w-full p-3.5 sm:p-4 rounded-[12px] bg-panel hover:bg-card border border-white/[0.06] transition-colors flex items-center justify-between gap-4">
              <div
                role="button"
                tabindex="0"
                class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/hist"
                onclick={() => handleOpenGame(record.gameId, record.gameTitle)}
                onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(record.gameId, record.gameTitle)}
              >
                <div class="w-24 h-12 rounded-[8px] bg-black/50 overflow-hidden flex-shrink-0">
                  {#if rCover && !imageLoadFailed[rCover]}
                    <img
                      src={rCover}
                      alt=""
                      class="w-full h-full object-cover group-hover/hist:scale-105 transition-transform"
                      onerror={() => {
                        imageLoadFailed[rCover] = true;
                        resolveMissingCover(record.gameTitle, record.gameId);
                      }}
                    />
                  {:else}
                    <div class="w-full h-full bg-card flex items-center justify-center text-[#64748b]">
                      <GameController size={18} />
                    </div>
                  {/if}
                </div>
                <div class="min-w-0">
                  <h4 class="text-sm font-semibold text-white group-hover/hist:text-sky-300 transition-colors truncate">{record.gameTitle}</h4>
                  <span class="text-[11px] font-mono text-muted block mt-0.5 tabular-nums">
                    {formatBytesRu(record.downloadedBytes || record.totalBytes)}
                  </span>
                </div>
              </div>

              <div class="text-[11px] font-mono text-muted hidden sm:block whitespace-nowrap tabular-nums">
                {formatDownloadDate(record.updatedAt)}
              </div>

              <div class="flex items-center gap-2.5 flex-shrink-0">
                {#if record.status === 'completed'}
                  {#if isLinux && installerMap[record.id]}
                    <button
                      data-nav-item
                      type="button"
                      class="bg-emerald-500 hover:bg-emerald-400 text-black font-bold text-xs px-3.5 py-2 rounded-[10px] flex items-center gap-1.5 cursor-pointer transition-colors"
                      onclick={() => handleLaunchInstaller(installerMap[record.id], record.id)}
                    >
                      <Play class="w-3.5 h-3.5 fill-black stroke-[2]" />
                      <span>{installingId === record.id ? 'Запуск...' : 'Установить'}</span>
                    </button>
                  {/if}

                  {#if record.localPath}
                    <button
                      data-nav-item
                      type="button"
                      class="bg-white/[0.06] hover:bg-white/[0.12] text-subtle hover:text-white text-xs font-medium px-3.5 py-2 rounded-[10px] flex items-center gap-1.5 transition-colors cursor-pointer"
                      onclick={() => {
                        sound.playSelect();
                        onOpenFolder(record.localPath);
                      }}
                    >
                      <FolderOpen class="w-3.5 h-3.5 text-muted" />
                      <span>Папка</span>
                    </button>
                  {/if}
                {:else}
                  <button
                    data-nav-item
                    type="button"
                    class="bg-accent hover:bg-[#2cb2ff] text-white text-xs font-bold px-3.5 py-2 rounded-[10px] flex items-center gap-1.5 cursor-pointer transition-colors"
                    onclick={() => {
                      sound.playSelect();
                      onResume(record.id);
                    }}
                  >
                    <RefreshCw class="w-3.5 h-3.5" />
                    <span>Докачать</span>
                  </button>
                {/if}

                <button
                  data-nav-item
                  type="button"
                  class="p-2 text-[#64748b] hover:text-rose-400 transition-colors cursor-pointer rounded-[8px] hover:bg-white/[0.05]"
                  onclick={() => {
                    sound.playBack();
                    onDeleteRecord(record.id, false);
                  }}
                  title="Удалить"
                >
                  <Trash2 class="w-4 h-4" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  </div>
</div>
