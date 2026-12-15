<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Pause,
    Play,
    X,
    FolderOpen,
    Trash,
    Trash as Trash2,
    HardDrive,
    ChartBar,
    ChartLineUp,
    Gear,
    Gear as Settings,
    ArrowClockwise,
    ArrowClockwise as RefreshCw,
    Sliders,
    CaretDown,
    Check,
    SquaresFour,
    ArrowLeft,
    GameController
  } from 'phosphor-svelte';
  import { downloadsStore } from '../stores/downloads.svelte';
  import { buildCatalogIndex, findGameInCatalog } from '../utils/catalogLookup';
  import { sanitizeMediaUrl } from '../utils/mediaUtils';
  import GameDetailView from './GameDetailView.svelte';
  import type { GameEntity } from '../types/game';
  import {
    matchesDownloadRecordSource,
    SOURCE_FILTER_OPTIONS,
    type SourceFilterType
  } from '../utils/sourceUtils';
  import {
    formatSpeedRu,
    formatBytesRu,
    formatDownloadDate,
    formatEta
  } from '../utils/downloadFormatters';

  interface DownloadItem {
    downloadId: string;
    gameId: number;
    gameTitle: string;
    coverImage?: string;
    downloadedBytes: number;
    totalBytes: number;
    progressPercent: number;
    speedBytesPerSec: number;
    speedDisplay: string;
    etaSeconds: number;
    etaDisplay: string;
    status: 'queued' | 'scanning' | 'downloading' | 'paused' | 'completed' | 'failed' | 'cancelled';
    currentFile: string;
    fileIndex?: number;
    totalFiles?: number;
    localPath: string;
    errorMessage?: string;
    isTorrent?: boolean;
    magnetUri?: string;
    torrentSeeds?: number;
    torrentPeers?: number;
    isDdl?: boolean;
    ddlHost?: string;
    currentPart?: number;
    totalParts?: number;
  }

  interface DownloadRecord {
    id: string;
    gameId: number;
    gameTitle: string;
    remotePath: string;
    localPath: string;
    totalBytes: number;
    downloadedBytes: number;
    status: string;
    errorMessage: string;
    isTorrent?: boolean;
    magnetUri?: string;
    isDdl?: boolean;
    ddlHost?: string;
    currentPart?: number;
    totalParts?: number;
    createdAt: number;
    updatedAt: number;
  }

  interface DiskInfo {
    freeBytes: number;
    totalBytes: number;
    freeGB: string;
    totalGB: string;
  }

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    activeDownloads = [] as DownloadItem[],
    downloadHistory = [] as DownloadRecord[],
    downloadPath = '',
    settings = null as any,
    onStartDownload = (gameId: number, targetPath: string) => {},
    onSelectFolder = () => Promise.resolve(''),
    onUpdateDownloadPath = (path: string) => {},
    onPause = (id: string) => {},
    onResume = (id: string) => {},
    onCancel = (id: string) => {},
    onPauseAll = () => {},
    onResumeAll = () => {},
    onClearCompleted = () => {},
    onDeleteRecord = (id: string, removeFiles: boolean) => {},
    onOpenFolder = (path: string) => {},
    onGoToCatalog = () => {},
    onGoToSettings = () => {},
    onUpdateSpeedLimit = (kbps: number) => {}
  } = $props();

  // Navigation state within Downloads to Game Detail Page
  let selectedGame = $state<GameEntity | null>(null);
  let catalogIndex = $derived.by(() => buildCatalogIndex(games, torrentGames));

  function findGameForDownload(gameId?: number, gameTitle?: string): GameEntity {
    const found = findGameInCatalog(catalogIndex, { gameId, title: gameTitle });
    if (found) return found as GameEntity;

    return {
      id: gameId || 0,
      cleanTitle: gameTitle || 'Игра',
      rawName: gameTitle || 'Игра',
      steamTitle: gameTitle || 'Игра',
      steamAppId: 0
    } as GameEntity;
  }

  function handleOpenGame(gameId?: number, gameTitle?: string) {
    const target = findGameForDownload(gameId, gameTitle);
    if (target) {
      selectedGame = target;
    }
  }

  let isMounted = true;
  let resolvedCovers = $state<Record<string, string>>({});
  let resolvedLogos = $state<Record<string, string>>({});
  let imageLoadFailed = $state<Record<string, boolean>>({});

  onDestroy(() => {
    isMounted = false;
  });

  const inFlightCovers = new Set<string>();
  const inFlightLogos = new Set<string>();

  async function resolveMissingLogo(title: string, gameId?: number) {
    if (!title || !isMounted) return;
    const key = title.trim().toLowerCase();
    if (resolvedLogos[key] !== undefined || inFlightLogos.has(key)) return;
    inFlightLogos.add(key);

    try {
      const app = (window as any)?.go?.main?.App;
      if (app && typeof app.ResolveGameLogo === 'function') {
        const g = findGameInCatalog(catalogIndex, { gameId, title });
        const appId = g?.steamAppId || 0;
        const gId = g?.id || gameId || 0;

        const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
        const url = await app.ResolveGameLogo(gId, searchTitle, appId);
        if (isMounted) {
          resolvedLogos[key] = sanitizeMediaUrl(url || '');
        }
      } else if (isMounted) {
        resolvedLogos[key] = '';
      }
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
      const app = (window as any)?.go?.main?.App;
      if (app) {
        let url = '';
        const g = findGameInCatalog(catalogIndex, { gameId, title });
        const appId = g?.steamAppId || 0;
        const gId = g?.id || gameId || 0;

        const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
        if (typeof app.ResolveGameBanner === 'function') {
          url = await app.ResolveGameBanner(gId, searchTitle, appId);
        } else if (typeof app.ResolveGameCover === 'function') {
          url = await app.ResolveGameCover(gId, searchTitle, appId);
        }

        if (isMounted) {
          resolvedCovers[key] = sanitizeMediaUrl(url || '');
        }
      } else if (isMounted) {
        resolvedCovers[key] = '';
      }
    } catch {
      if (isMounted) resolvedCovers[key] = '';
    }
  }

  function getArtworkUrl(
    gameId: number | undefined,
    title: string | undefined,
    mode: 'bg' | 'banner' | 'logo',
    fallbackCover?: string
  ): string {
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
        : [
            g?.headerImage,
            g?.steamAppId > 0 ? `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg` : undefined,
            g?.backgroundImage,
            g?.screenshots?.[0],
            g?.capsuleImage,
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

  function getGameLogo(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl.gameId, dl.gameTitle, 'logo', dl.coverImage) : '';
  }

  function getGameBackground(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl.gameId, dl.gameTitle, 'bg', dl.coverImage) : '';
  }

  function getGameCover(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl.gameId, dl.gameTitle, 'banner', dl.coverImage) : '';
  }

  function getRecordCover(record: DownloadRecord): string {
    return record ? getArtworkUrl(record.gameId, record.gameTitle, 'banner') : '';
  }

  let diskSpace = $state<DiskInfo | null>(null);
  let peakSpeedBytes = $state<number>(0);
  let isSpeedMenuOpen = $state<boolean>(false);

  function getGameBanner(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl.gameId, dl.gameTitle, 'banner', dl.coverImage) : '';
  }

  // Speed limit presets in KB/s (0 = unlimited)
  const speedPresets = [
    { label: 'Без ограничений', value: 0 },
    { label: '10 МБ/с', value: 10240 },
    { label: '25 МБ/с', value: 25600 },
    { label: '50 МБ/с', value: 51200 },
    { label: '100 МБ/с', value: 102400 }
  ];

  function handleSelectSpeedLimit(kbps: number) {
    isSpeedMenuOpen = false;
    onUpdateSpeedLimit(kbps);
  }

  let safeActiveDownloads = $derived(downloadsStore.safeActiveDownloads);
  let currentDownload = $derived(downloadsStore.currentDownload);
  let queuedDownloads = $derived(downloadsStore.queuedDownloads);
  let safeDownloadHistory = $derived(downloadsStore.completedHistory);
  type HistorySort = 'date_desc' | 'date_asc' | 'name' | 'size_desc';
  let historySort = $state<HistorySort>('date_desc');
  let historySourceFilter = $state<SourceFilterType>('all');

  let sortedDownloadHistory = $derived.by(() => {
    let list = [...safeDownloadHistory];
    if (historySourceFilter !== 'all') {
      list = list.filter((r) => matchesDownloadRecordSource(r, historySourceFilter));
    }
    if (historySort === 'date_desc') {
      list.sort((a, b) => (b.updatedAt || b.createdAt || 0) - (a.updatedAt || a.createdAt || 0));
    } else if (historySort === 'date_asc') {
      list.sort((a, b) => (a.updatedAt || a.createdAt || 0) - (b.updatedAt || b.createdAt || 0));
    } else if (historySort === 'name') {
      list.sort((a, b) => (a.gameTitle || '').localeCompare(b.gameTitle || ''));
    } else if (historySort === 'size_desc') {
      list.sort((a, b) => (b.totalBytes || 0) - (a.totalBytes || 0));
    }
    return list;
  });
  let totalSpeedBytes = $derived(downloadsStore.totalSpeedBytes);

  $effect(() => {
    if (totalSpeedBytes > peakSpeedBytes) {
      peakSpeedBytes = totalSpeedBytes;
    }
  });

  $effect(() => {
    if (currentDownload?.gameTitle) {
      resolveMissingCover(currentDownload.gameTitle, currentDownload.gameId);
      resolveMissingLogo(currentDownload.gameTitle, currentDownload.gameId);
    }
    for (const item of queuedDownloads) {
      if (item.gameTitle) resolveMissingCover(item.gameTitle, item.gameId);
    }
    for (const item of safeDownloadHistory) {
      if (item.gameTitle) resolveMissingCover(item.gameTitle, item.gameId);
    }
  });

  let isLinux = $state<boolean>(false);
  let installerMap = $state<Record<string, string>>({});
  let installingId = $state<string | null>(null);

  async function checkInstallers() {
    const app = (window as any)?.go?.main?.App;
    if (!app) return;

    if (!isLinux) {
      try {
        if (typeof app.IsLinuxSystem === 'function') {
          isLinux = await app.IsLinuxSystem();
        }
      } catch {}
    }

    if (!isLinux) return;

    for (const record of safeDownloadHistory) {
      if (record.status === 'completed' && record.localPath && !installerMap[record.id]) {
        try {
          if (typeof app.FindLinuxInstaller === 'function') {
            const inst = await app.FindLinuxInstaller(record.localPath);
            if (inst) {
              installerMap[record.id] = inst;
            }
          }
        } catch {}
      }
    }
  }

  async function handleLaunchInstaller(installerPath: string, recordId?: string) {
    if (!installerPath) return;
    try {
      if (recordId) installingId = recordId;
      const app = (window as any)?.go?.main?.App;
      if (app && typeof app.LaunchLinuxInstaller === 'function') {
        await app.LaunchLinuxInstaller(installerPath);
      }
    } catch (e) {
      console.error('Failed to launch installer:', e);
    } finally {
      setTimeout(() => {
        if (installingId === recordId) installingId = null;
      }, 3000);
    }
  }

  $effect(() => {
    if (safeDownloadHistory.length > 0) {
      checkInstallers();
    }
  });

  let downloadingCount = $derived.by<number>(() => {
    return safeActiveDownloads.filter((d) => d.status === 'downloading').length;
  });

  let pausedCount = $derived.by<number>(() => {
    return safeActiveDownloads.filter((d) => d.status === 'paused' || d.status === 'failed').length;
  });

  async function loadDiskSpace() {
    try {
      const app = (window as any)?.go?.main?.App;
      if (app && app.GetDiskSpaceInfo) {
        const info = await app.GetDiskSpaceInfo(downloadPath);
        if (isMounted && info && info.freeBytes > 0) {
          diskSpace = info;
        }
      }
    } catch {
      // Ignore
    }
  }

  let activeBackgroundUrl = $derived.by<string>(() => {
    if (!currentDownload) return '';
    return getGameBackground(currentDownload);
  });

  let graphContainerWidth = $state<number>(0);
  let speedHistory = $state<number[]>(Array(300).fill(0));
  let diskHistory = $state<number[]>(Array(300).fill(0));

  const BAR_WIDTH = 3.5;
  const BAR_GAP = 2.5;
  const STEP = BAR_WIDTH + BAR_GAP; // 6px per sample

  function getHistBars(w: number, height = 44) {
    if (w <= 0) return [];
    const maxVal = Math.max(peakSpeedBytes, 1024 * 1024);
    const count = Math.floor(w / STEP);
    if (count <= 0) return [];
    const recent = speedHistory.slice(-count);

    return recent
      .map((val, idx) => {
        if (val <= 0) return null;
        const x = w - (recent.length - idx) * STEP;
        const barH = Math.max(2, (val / maxVal) * (height - 6));
        return {
          x: Math.round(x * 10) / 10,
          y: Math.round((height - barH) * 10) / 10,
          w: BAR_WIDTH,
          h: Math.round(barH * 10) / 10
        };
      })
      .filter((b): b is { x: number; y: number; w: number; h: number } => b !== null);
  }

  let hasGraphActivity = $derived.by(() => {
    return speedHistory.some((v) => v > 0) || diskHistory.some((v) => v > 0);
  });

  function getDiskLine(w: number, height = 44): string {
    if (w <= 0 || !hasGraphActivity) return '';
    const maxVal = Math.max(peakSpeedBytes, 1024 * 1024);
    const count = Math.floor(w / STEP);
    if (count <= 0) return '';
    const recent = diskHistory.slice(-count);

    return recent
      .map((val, idx) => {
        const x = (w - (recent.length - idx) * STEP + BAR_WIDTH / 2).toFixed(1);
        const y = val > 0
          ? (height - (val / maxVal) * (height - 8) - 2).toFixed(1)
          : (height - 1).toFixed(1);
        return `${idx === 0 ? 'M' : 'L'} ${x} ${y}`;
      })
      .join(' ');
  }

  onMount(() => {
    isMounted = true;
    downloadsStore.refresh();
    loadDiskSpace();
    const diskTimer = setInterval(() => {
      if (isMounted) loadDiskSpace();
    }, 5000);
    const speedTimer = setInterval(() => {
      if (!isMounted) return;
      const curNet = totalSpeedBytes;
      const curDisk = (currentDownload && currentDownload.status === 'downloading') ? Math.round(curNet * 0.95) : 0;
      speedHistory = [...speedHistory.slice(1), curNet];
      diskHistory = [...diskHistory.slice(1), curDisk];
    }, 1000);
    return () => {
      isMounted = false;
      clearInterval(diskTimer);
      clearInterval(speedTimer);
    };
  });
</script>

<svelte:window onkeydown={(e) => {
  if (e.key === 'Escape') {
    isSpeedMenuOpen = false;
  }
}} />

{#if selectedGame}
  <!-- ========================================== -->
  <!-- NATIVE FULL GAME PAGE FROM DOWNLOADS       -->
  <!-- ========================================== -->
  <div class="flex-1 flex flex-col h-full overflow-hidden bg-[#07080a] text-slate-200 select-none font-sans">
    <!-- Breadcrumb Navigation Bar -->
    <header class="px-6 py-3 bg-[#07080a] flex items-center justify-between gap-4 flex-shrink-0 border-b border-white/[0.06]">
      <button
        type="button"
        onclick={() => (selectedGame = null)}
        class="flex items-center gap-2 px-3.5 py-1.5 rounded-[6px] bg-[#0d1117] hover:bg-white/10 text-xs font-medium text-slate-200 transition-colors cursor-pointer border border-white/[0.06]"
      >
        <ArrowLeft class="w-3.5 h-3.5" />
        <span>Назад к загрузкам</span>
      </button>

      <div class="flex items-center gap-2 text-xs text-[#8e95a2] truncate max-w-[500px]">
        <span>Страница игры:</span>
        <strong class="text-white font-semibold truncate">{selectedGame.cleanTitle || selectedGame.rawName}</strong>
      </div>
    </header>

    <div class="flex-1 overflow-hidden">
      <GameDetailView
        game={selectedGame}
        {downloadPath}
        {onStartDownload}
        {onSelectFolder}
        {onUpdateDownloadPath}
      />
    </div>
  </div>
{:else}
  <div data-nav-zone="detail" class="flex-1 flex flex-col h-full overflow-y-auto relative select-none bg-[#07080a] text-[#ededed] font-sans">
  
  <!-- Atmospheric Steam Backdrop with dark scrim for crisp typography contrast -->
  {#if activeBackgroundUrl}
    <div
      class="absolute top-0 left-0 right-0 h-[600px] overflow-hidden pointer-events-none z-0 select-none"
      style="mask-image: linear-gradient(to bottom, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.7) 35%, rgba(0,0,0,0.2) 75%, rgba(0,0,0,0) 100%); -webkit-mask-image: linear-gradient(to bottom, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0.7) 35%, rgba(0,0,0,0.2) 75%, rgba(0,0,0,0) 100%);"
    >
      <img
        src={activeBackgroundUrl}
        alt=""
        referrerpolicy="no-referrer"
        class="w-full h-full object-cover object-top brightness-60 contrast-105 opacity-70 transition-opacity duration-500"
        onerror={() => {
          imageLoadFailed[activeBackgroundUrl] = true;
        }}
      />
      <!-- Dark Scrim Gradients matching Ducke sidebar base -->
      <div class="absolute inset-0 bg-gradient-to-b from-[#07080a]/30 via-[#07080a]/70 to-[#07080a]"></div>
      <div class="absolute inset-0 bg-gradient-to-r from-[#07080a]/80 via-transparent to-[#07080a]/80"></div>
    </div>
  {/if}

  <!-- ============================================================ -->
  <!-- 1. TOP ACTIVE DOWNLOAD: FLUSH STEAM-STYLE COMMAND DECK       -->
  <!-- ============================================================ -->
  {#if currentDownload}
    {@const isDownloading = currentDownload.status === 'downloading'}
    {@const isPaused = currentDownload.status === 'paused'}
    {@const isScanning = currentDownload.status === 'scanning'}
    {@const isFailed = currentDownload.status === 'failed'}
    {@const percent = (currentDownload.progressPercent || 0).toFixed(1)}
    {@const speedLimitKB = settings?.maxSpeedKBps || 0}
    {@const logoUrl = getGameLogo(currentDownload)}
    {@const bannerUrl = getGameBanner(currentDownload)}
    {@const progressBarClass = isFailed
      ? 'bg-rose-500'
      : isPaused
        ? 'bg-amber-400/75'
        : 'bg-sky-400'}

    <div class="relative z-30 w-full bg-[#0d1117] border-b border-white/[0.06] flex flex-col md:flex-row items-stretch">

      <!-- Left Artwork Column (fixed aspect proportion, cleanly blended right edge) -->
      <button
        type="button"
        onclick={() => handleOpenGame(currentDownload.gameId, currentDownload.gameTitle)}
        class="relative w-full md:w-[300px] lg:w-[340px] shrink-0 h-[156px] md:h-auto min-h-[168px] overflow-hidden bg-white/[0.025] text-left cursor-pointer group focus:outline-none focus:ring-1 focus:ring-white/30"
        title="Перейти на страницу игры"
      >
        {#if bannerUrl && !imageLoadFailed[bannerUrl]}
          <img
            src={bannerUrl}
            alt={currentDownload.gameTitle}
            referrerpolicy="no-referrer"
            class="w-full h-full object-cover object-center brightness-90 group-hover:scale-[1.03] transition-transform duration-300"
            onerror={() => {
              imageLoadFailed[bannerUrl] = true;
              resolveMissingCover(currentDownload.gameTitle, currentDownload.gameId);
            }}
          />
        {:else}
          <div class="w-full h-full flex items-center justify-center text-[#64748b]">
            <GameController size={36} />
          </div>
        {/if}

        <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/25 to-transparent"></div>
        <div class="absolute inset-y-0 right-0 w-20 bg-gradient-to-r from-transparent to-[#0d1117] hidden md:block"></div>

        <!-- Logo overlay (if resolved) or subtle hover prompt -->
        {#if logoUrl && !imageLoadFailed[logoUrl]}
          <div class="absolute bottom-3 left-4 right-8 z-10 pointer-events-none">
            <img
              src={logoUrl}
              alt={currentDownload.gameTitle}
              class="max-h-10 object-contain object-left drop-shadow-[0_2px_6px_rgba(0,0,0,0.9)]"
              onerror={() => {
                imageLoadFailed[logoUrl] = true;
                resolveMissingLogo(currentDownload.gameTitle, currentDownload.gameId);
              }}
            />
          </div>
        {/if}

        <div class="absolute top-3 left-3 z-20 opacity-0 group-hover:opacity-100 transition-opacity flex items-center gap-1.5 px-2.5 py-1 rounded-[5px] bg-black/80 text-white text-[11px] font-medium">
          <GameController size={13} />
          <span>Страница игры</span>
        </div>
      </button>

      <!-- Right Unified Command, Telemetry & Graph Deck -->
      <div class="flex-1 min-w-0 flex flex-col justify-between px-5 sm:px-6 lg:px-7 py-4 gap-3.5 relative">

        <!-- Tier 1: Title + Source/Status Meta + Direct Action Controls -->
        <div class="flex flex-wrap items-center justify-between gap-3 min-w-0">
          <div class="flex items-center gap-2.5 min-w-0 flex-1">
            <button
              type="button"
              onclick={() => handleOpenGame(currentDownload.gameId, currentDownload.gameTitle)}
              class="text-base sm:text-lg font-semibold text-white hover:text-sky-300 transition-colors truncate text-left cursor-pointer"
              title={currentDownload.gameTitle}
            >
              {currentDownload.gameTitle}
            </button>

            {#if currentDownload.isTorrent}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-semibold uppercase tracking-wider bg-white/[0.07] text-[#cbd5e1] shrink-0">
                TORRENT
              </span>
            {:else if currentDownload.isDdl}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-semibold uppercase tracking-wider bg-white/[0.07] text-[#cbd5e1] shrink-0">
                DDL{currentDownload.ddlHost ? ` · ${currentDownload.ddlHost}` : ''}
              </span>
            {:else}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-semibold uppercase tracking-wider bg-white/[0.07] text-[#cbd5e1] shrink-0">
                FTP
              </span>
            {/if}
          </div>

          <!-- Action Toolbar + Primary Play/Pause Button -->
          <div class="flex items-center gap-1.5 shrink-0">
            <!-- Speed Limit Dropdown -->
            <div class="relative">
              <button
                type="button"
                class="h-8 px-2.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.11] text-[11px] font-mono text-[#cbd5e1] hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
                onclick={() => (isSpeedMenuOpen = !isSpeedMenuOpen)}
                title="Ограничение скорости загрузки"
              >
                <Sliders class="w-3.5 h-3.5 text-[#8e95a2]" />
                <span>{speedLimitKB > 0 ? formatSpeedRu(speedLimitKB * 1024) : 'Без лимита'}</span>
                <CaretDown class="w-3 h-3 text-[#8e95a2]" />
              </button>

              {#if isSpeedMenuOpen}
                <button
                  type="button"
                  tabindex="-1"
                  aria-hidden="true"
                  class="fixed inset-0 z-40 cursor-default bg-transparent border-none p-0 outline-none"
                  onclick={() => (isSpeedMenuOpen = false)}
                ></button>
                <div class="absolute right-0 top-9 z-50 w-48 rounded-[6px] bg-[#11161f] border border-white/10 shadow-xl py-1 text-xs font-sans">
                  <div class="px-3 py-1.5 text-[10px] font-semibold text-[#8e95a2] uppercase tracking-wider border-b border-white/[0.06]">
                    Лимит скорости
                  </div>
                  {#each speedPresets as preset}
                    <button
                      type="button"
                      class="w-full text-left px-3 py-1.5 flex items-center justify-between text-xs hover:bg-white/[0.08] transition-colors cursor-pointer {speedLimitKB === preset.value ? 'text-sky-400 font-semibold' : 'text-[#cbd5e1]'}"
                      onclick={() => handleSelectSpeedLimit(preset.value)}
                    >
                      <span>{preset.label}</span>
                      {#if speedLimitKB === preset.value}
                        <Check class="w-3.5 h-3.5 text-sky-400" />
                      {/if}
                    </button>
                  {/each}
                </div>
              {/if}
            </div>

            {#if currentDownload.localPath}
              <button
                type="button"
                class="w-8 h-8 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.11] text-[#8e95a2] hover:text-white flex items-center justify-center transition-colors cursor-pointer"
                title="Открыть папку загрузки"
                onclick={() => onOpenFolder(currentDownload.localPath)}
              >
                <FolderOpen class="w-4 h-4" />
              </button>
            {/if}

            <button
              type="button"
              class="w-8 h-8 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.11] text-[#8e95a2] hover:text-white flex items-center justify-center transition-colors cursor-pointer"
              title="Настройки загрузок"
              onclick={() => onGoToSettings()}
            >
              <Settings class="w-4 h-4" />
            </button>

            <button
              type="button"
              class="w-8 h-8 rounded-[6px] bg-white/[0.05] hover:bg-rose-500/15 text-[#8e95a2] hover:text-rose-400 flex items-center justify-center transition-colors cursor-pointer"
              title="Отменить загрузку"
              onclick={() => onCancel(currentDownload.downloadId)}
            >
              <X class="w-4 h-4" />
            </button>

            <div class="w-px h-5 bg-white/[0.08] mx-0.5"></div>

            {#if isDownloading || isScanning}
              <button
                type="button"
                class="h-8 px-3.5 bg-sky-500 hover:bg-sky-400 active:bg-sky-600 text-slate-950 flex items-center gap-1.5 rounded-[6px] transition-colors cursor-pointer shrink-0 text-xs font-semibold"
                onclick={() => onPause(currentDownload.downloadId)}
                title="Пауза"
              >
                <Pause class="w-3.5 h-3.5 fill-current" />
                <span>Пауза</span>
              </button>
            {:else}
              <button
                type="button"
                class="h-8 px-3.5 bg-sky-500 hover:bg-sky-400 active:bg-sky-600 text-slate-950 flex items-center gap-1.5 rounded-[6px] transition-colors cursor-pointer shrink-0 text-xs font-semibold"
                onclick={() => onResume(currentDownload.downloadId)}
                title="Продолжить"
              >
                <Play class="w-3.5 h-3.5 fill-current" />
                <span>Продолжить</span>
              </button>
            {/if}
          </div>
        </div>

        <!-- Tier 2: Speed Telemetry Metrics + Live Proportional Throughput Chart -->
        <div class="flex flex-col sm:flex-row sm:items-end justify-between gap-4">
          <div class="flex items-center gap-6 sm:gap-8 text-xs font-mono tabular-nums shrink-0">
            <div>
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-[#8e95a2]">
                <ChartBar size={11} weight="bold" class="text-sky-400" />
                <span>Сеть</span>
              </div>
              <div class="text-sm font-semibold text-white mt-0.5">
                {formatSpeedRu(totalSpeedBytes)}
              </div>
            </div>

            <div>
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-[#8e95a2]">
                <ChartLineUp size={11} weight="bold" class="text-sky-400/80" />
                <span>Пик</span>
              </div>
              <div class="text-sm font-semibold text-[#cbd5e1] mt-0.5">
                {formatSpeedRu(peakSpeedBytes)}
              </div>
            </div>

            <div>
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-[#8e95a2]">
                <span class="w-2.5 h-[2px] bg-emerald-400 inline-block"></span>
                <span>Диск</span>
              </div>
              <div class="text-sm font-semibold text-[#cbd5e1] mt-0.5">
                {formatSpeedRu(isDownloading ? Math.round(totalSpeedBytes * 0.96) : 0)}
              </div>
            </div>
          </div>

          <!-- Clean Live Throughput Sparkline/Bars -->
          <div
            bind:clientWidth={graphContainerWidth}
            class="hidden sm:flex flex-1 min-w-[140px] h-[44px] items-end border-b border-white/[0.06] pointer-events-none select-none"
          >
            <svg class="w-full h-[44px] overflow-visible" viewBox="0 0 {graphContainerWidth || 400} 44">
              {#each getHistBars(graphContainerWidth || 400, 44) as bar}
                <rect x={bar.x} y={bar.y} width={bar.w} height={bar.h} fill="#38bdf8" opacity="0.75" rx="0.5" />
              {/each}
              {#if hasGraphActivity}
                <path d={getDiskLine(graphContainerWidth || 400, 44)} fill="none" stroke="#34d399" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" opacity="0.85" />
              {/if}
            </svg>
          </div>
        </div>

        <!-- Tier 3: Full-Width Progress Bar & File / Peer Status Line -->
        <div class="space-y-1.5">
          <div class="flex items-center justify-between gap-4 text-xs font-mono tabular-nums min-w-0">
            <div class="flex items-center gap-2.5 min-w-0">
              <span class="text-white font-semibold shrink-0">{percent}%</span>
              <span class="text-[#64748b] truncate text-[11px] font-sans">
                {#if isFailed}
                  <span class="text-rose-400">Ошибка: {currentDownload.errorMessage || 'Сбой'}</span>
                {:else if isPaused}
                  <span class="text-amber-300/90">Пауза</span>{#if currentDownload.currentFile}&nbsp;·&nbsp;{currentDownload.currentFile}{/if}
                {:else if isScanning}
                  {currentDownload.isTorrent ? 'Поиск пиров и метаданных...' : 'Проверка файлов...'}
                {:else if isDownloading}
                  {#if currentDownload.isTorrent}
                    Пиры: {currentDownload.torrentPeers || 0} (сиды: {currentDownload.torrentSeeds || 0}){#if currentDownload.totalFiles && currentDownload.totalFiles > 1}&nbsp;·&nbsp;Файлов: {currentDownload.totalFiles}{/if}
                  {:else if currentDownload.isDdl}
                    {#if currentDownload.totalParts && currentDownload.totalParts > 1}
                      Часть {currentDownload.currentPart || 1} из {currentDownload.totalParts}{#if currentDownload.currentFile}&nbsp;·&nbsp;{currentDownload.currentFile}{/if}
                    {:else}
                      {currentDownload.currentFile || 'Загрузка...'}
                    {/if}
                  {:else}
                    {currentDownload.currentFile || 'Загрузка...'}
                    {#if currentDownload.totalFiles && currentDownload.totalFiles > 1}
                      &nbsp;({currentDownload.fileIndex || 1}/{currentDownload.totalFiles})
                    {/if}
                  {/if}
                {:else}
                  В очереди
                {/if}
              </span>
            </div>

            <div class="flex items-center gap-3 shrink-0 text-[11px] text-[#cbd5e1]">
              <span>{formatBytesRu(currentDownload.downloadedBytes)} / {formatBytesRu(currentDownload.totalBytes)}</span>
              {#if isDownloading && currentDownload.etaSeconds > 0}
                <span class="text-[#8e95a2]">Осталось {formatEta(currentDownload.etaSeconds)}</span>
              {/if}
            </div>
          </div>

          <div class="h-1.5 w-full bg-white/[0.06] rounded-full overflow-hidden">
            <div
              class="h-full rounded-full transition-all duration-300 {progressBarClass}"
              style="width: {percent}%"
            ></div>
          </div>
        </div>

      </div>
    </div>
  {:else}
    <!-- Clean Flush Empty State Bar when no active download -->
    <div class="relative z-10 w-full rounded-none bg-[#0d1117] border-b border-white/[0.06] px-6 sm:px-8 lg:px-10 py-5 flex flex-col sm:flex-row items-center justify-between gap-4">
      <div class="space-y-0.5 text-center sm:text-left">
        <h2 class="text-xs font-semibold uppercase tracking-wider text-[#cbd5e1]">Очередь пуста</h2>
        {#if diskSpace}
          <p class="text-xs text-[#8e95a2]">
            Свободно на диске: <span class="text-white font-mono font-medium tabular-nums">{diskSpace.freeGB}</span>
          </p>
        {/if}
      </div>
      <button
        data-nav-item
        class="px-4 py-2 rounded-[6px] bg-white/10 hover:bg-white/15 text-white text-xs font-medium border border-white/10 cursor-pointer transition-colors"
        onclick={() => onGoToCatalog()}
      >
        Каталог →
      </button>
    </div>
  {/if}

  <!-- Lower Container for Queue and Completed -->
  <div class="relative z-10 w-full flex-1 flex flex-col px-6 sm:px-8 lg:px-10 py-6 space-y-6 pb-28">

    <!-- ============================================================ -->
    <!-- 2. SECTION "ДАЛЕЕ (X)" (ONLY SHOWN WHEN QUEUE IS NON-EMPTY)  -->
    <!-- ============================================================ -->
    {#if queuedDownloads.length > 0}
      <section class="space-y-3">
        <div class="flex items-center gap-3">
          <h2 class="text-xs font-semibold uppercase tracking-wider text-[#cbd5e1] whitespace-nowrap">
            Далее ({queuedDownloads.length})
          </h2>
          <div class="flex-1 h-px bg-white/[0.06]"></div>

          {#if safeActiveDownloads.length > 1}
            <div class="flex items-center gap-2">
              {#if downloadingCount > 0}
                <button
                  data-nav-item
                  class="text-xs font-medium text-[#8e95a2] hover:text-white bg-white/5 hover:bg-white/10 px-3 py-1.5 rounded-[6px] border border-white/10 transition-colors cursor-pointer"
                  onclick={() => onPauseAll()}
                >
                  Пауза всех
                </button>
              {/if}
              {#if pausedCount > 0}
                <button
                  data-nav-item
                  class="text-xs font-medium text-[#8e95a2] hover:text-white bg-white/5 hover:bg-white/10 px-3 py-1.5 rounded-[6px] border border-white/10 transition-colors cursor-pointer"
                  onclick={() => onResumeAll()}
                >
                  Возобновить все
                </button>
              {/if}
            </div>
          {/if}
        </div>

        <div class="rounded-[8px] bg-[#0d1117] border border-white/[0.06] divide-y divide-white/[0.05] overflow-hidden">
          {#each queuedDownloads as qItem (qItem.downloadId)}
            {@const qCover = getGameCover(qItem)}
            <div class="px-4 py-2.5 hover:bg-white/[0.03] transition-colors flex items-center justify-between gap-4 group">
              <div
                role="button"
                tabindex="0"
                class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/q"
                onclick={() => handleOpenGame(qItem.gameId, qItem.gameTitle)}
                onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(qItem.gameId, qItem.gameTitle)}
              >
                <div class="w-24 h-11 rounded-[4px] bg-black/50 overflow-hidden shrink-0">
                  {#if qCover && !imageLoadFailed[qCover]}
                    <img
                      src={qCover}
                      alt=""
                      class="w-full h-full object-cover group-hover/q:scale-105 transition-transform duration-200"
                      onerror={() => {
                        imageLoadFailed[qCover] = true;
                        resolveMissingCover(qItem.gameTitle, qItem.gameId);
                      }}
                    />
                  {:else}
                    <div class="w-full h-full flex items-center justify-center text-[#64748b]">
                      <GameController size={16} />
                    </div>
                  {/if}
                </div>
                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-2 min-w-0">
                    <h3 class="text-[13px] font-medium text-white group-hover/q:text-sky-300 transition-colors truncate">{qItem.gameTitle}</h3>
                    <span class="px-1.5 py-0.5 rounded-[3px] text-[9px] font-mono font-semibold uppercase tracking-wider bg-white/[0.06] text-[#8e95a2] shrink-0">
                      {qItem.isTorrent ? 'TORRENT' : qItem.isDdl ? `DDL${qItem.ddlHost ? ` · ${qItem.ddlHost}` : ''}` : 'FTP'}
                    </span>
                  </div>
                  {#if qItem.localPath}
                    <div class="text-[11px] font-mono text-[#64748b] truncate mt-0.5" title={qItem.localPath}>
                      {qItem.localPath}
                    </div>
                  {/if}
                </div>
              </div>

              <div class="hidden sm:block w-24 text-right text-xs font-mono text-[#cbd5e1] tabular-nums shrink-0">
                {formatBytesRu(qItem.totalBytes)}
              </div>

              <div class="flex items-center justify-end gap-1.5 shrink-0">
                <button
                  data-nav-item
                  class="h-7 px-3 rounded-[5px] bg-white/[0.07] hover:bg-white/[0.14] text-white flex items-center gap-1.5 text-[11px] font-medium cursor-pointer transition-colors"
                  title="Начать сейчас"
                  onclick={() => onResume(qItem.downloadId)}
                >
                  <Play class="w-3 h-3 fill-current" />
                  <span class="hidden sm:inline">Старт</span>
                </button>
                <button
                  data-nav-item
                  class="w-7 h-7 rounded-[5px] bg-transparent hover:bg-rose-500/15 text-[#64748b] hover:text-rose-400 flex items-center justify-center cursor-pointer transition-colors"
                  title="Удалить из очереди"
                  onclick={() => onCancel(qItem.downloadId)}
                >
                  <X class="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      </section>
    {/if}

    <!-- ============================================================ -->
    <!-- 3. SECTION "ЗАВЕРШЕНО (X)" (COMPLETED HISTORY)              -->
    <!-- ============================================================ -->
    <section class="space-y-3">
      <div class="flex items-center gap-3">
        <h2 class="text-xs font-semibold uppercase tracking-wider text-[#cbd5e1] whitespace-nowrap">
          Завершено ({sortedDownloadHistory.length}{historySourceFilter !== 'all' ? ` / ${safeDownloadHistory.length}` : ''})
        </h2>
        <div class="flex-1 h-px bg-white/[0.06]"></div>
        {#if safeDownloadHistory.length > 1}
          <select
            data-nav-item
            bind:value={historySourceFilter}
            class="h-7 bg-[#0d1117] text-[#9ca3af] hover:text-white text-[11px] font-medium px-2 rounded-[5px] border border-white/[0.08] focus:outline-none focus:border-white/20 cursor-pointer transition-colors"
            title="Источник"
          >
            {#each SOURCE_FILTER_OPTIONS as opt}
              <option value={opt.id}>{opt.label}</option>
            {/each}
          </select>
          <select
            data-nav-item
            bind:value={historySort}
            class="h-7 bg-[#0d1117] text-[#9ca3af] hover:text-white text-[11px] font-medium px-2 rounded-[5px] border border-white/[0.08] focus:outline-none focus:border-white/20 cursor-pointer transition-colors"
          >
            <option value="date_desc">Сначала новые</option>
            <option value="date_asc">Сначала старые</option>
            <option value="name">По названию</option>
            <option value="size_desc">По размеру</option>
          </select>
        {/if}
        {#if safeDownloadHistory.length > 0}
          <button
            data-nav-item
            class="h-7 px-3 rounded-[5px] bg-white/[0.05] hover:bg-white/[0.1] text-[#8e95a2] hover:text-white text-[11px] font-medium border border-white/[0.08] transition-colors cursor-pointer"
            onclick={() => onClearCompleted()}
          >
            Очистить
          </button>
        {/if}
      </div>

      {#if safeDownloadHistory.length === 0}
        <p class="text-xs text-[#64748b] py-1">История пуста</p>
      {:else if sortedDownloadHistory.length === 0}
        <p class="text-xs text-[#64748b] py-1">Нет завершённых загрузок для выбранного источника</p>
      {:else}
        <div class="rounded-[8px] bg-[#0d1117] border border-white/[0.06] divide-y divide-white/[0.05] overflow-hidden">
          {#each sortedDownloadHistory as record (record.id)}
            {@const rCover = getRecordCover(record)}
            {@const dlBytes = record.status === 'completed' ? (record.totalBytes || record.downloadedBytes) : (record.downloadedBytes || record.totalBytes)}
            {@const sourceLabel = record.isTorrent ? 'TORRENT' : record.isDdl ? `DDL${record.ddlHost ? ` · ${record.ddlHost}` : ''}` : 'FTP'}
            <div class="px-4 py-2.5 hover:bg-white/[0.03] transition-colors flex items-center justify-between gap-4 group">

              <!-- Game Thumbnail, Title, Source Tag & Destination Path -->
              <div
                role="button"
                tabindex="0"
                class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/c"
                onclick={() => handleOpenGame(record.gameId, record.gameTitle)}
                onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(record.gameId, record.gameTitle)}
              >
                <div class="w-24 h-11 rounded-[4px] bg-black/50 overflow-hidden shrink-0">
                  {#if rCover && !imageLoadFailed[rCover]}
                    <img
                      src={rCover}
                      alt=""
                      class="w-full h-full object-cover group-hover/c:scale-105 transition-transform duration-200"
                      onerror={() => {
                        imageLoadFailed[rCover] = true;
                        resolveMissingCover(record.gameTitle, record.gameId);
                      }}
                    />
                  {:else}
                    <div class="w-full h-full bg-white/[0.02] flex items-center justify-center text-[#64748b]">
                      <GameController size={16} />
                    </div>
                  {/if}
                </div>

                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-2 min-w-0">
                    <h3 class="text-[13px] font-medium text-white group-hover/c:text-sky-300 transition-colors truncate">{record.gameTitle}</h3>
                    <span class="px-1.5 py-0.5 rounded-[3px] text-[9px] font-mono font-semibold uppercase tracking-wider bg-white/[0.06] text-[#8e95a2] shrink-0">
                      {sourceLabel}
                    </span>
                  </div>
                  <div class="flex items-center gap-2 mt-0.5 text-[11px] font-mono text-[#64748b] min-w-0">
                    {#if record.localPath}
                      <span class="truncate" title={record.localPath}>{record.localPath}</span>
                    {:else}
                      <span>Завершено</span>
                    {/if}
                    <span class="sm:hidden shrink-0 text-[#8e95a2] tabular-nums">· {formatBytesRu(dlBytes)}</span>
                  </div>
                </div>
              </div>

              <!-- Aligned Size Column -->
              <div class="hidden sm:block w-24 text-right text-xs font-mono text-[#cbd5e1] tabular-nums shrink-0">
                {formatBytesRu(dlBytes)}
              </div>

              <!-- Aligned Timestamp Column -->
              <div class="hidden md:block w-32 text-right text-[11px] font-mono text-[#8e95a2] whitespace-nowrap tabular-nums shrink-0">
                {formatDownloadDate(record.updatedAt)}
              </div>

              <!-- Direct Actions -->
              <div class="flex items-center justify-end gap-1.5 shrink-0">
                {#if record.status === 'completed'}
                  {#if isLinux && installerMap[record.id]}
                    <button
                      data-nav-item
                      class="h-7 px-2.5 rounded-[5px] bg-emerald-500/20 hover:bg-emerald-500/30 text-emerald-300 text-[11px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
                      onclick={() => handleLaunchInstaller(installerMap[record.id], record.id)}
                      title="Установить (.run)"
                    >
                      <Play class="w-3 h-3 fill-current" />
                      <span>{installingId === record.id ? 'Запуск...' : 'Установить'}</span>
                    </button>
                  {/if}

                  {#if record.localPath}
                    <button
                      data-nav-item
                      class="h-7 px-2.5 rounded-[5px] bg-white/[0.06] hover:bg-white/[0.12] text-[#cbd5e1] hover:text-white text-[11px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
                      onclick={() => onOpenFolder(record.localPath)}
                      title="Открыть папку"
                    >
                      <FolderOpen class="w-3.5 h-3.5 text-[#8e95a2]" />
                      <span class="hidden sm:inline">Папка</span>
                    </button>
                  {/if}
                {:else}
                  <button
                    data-nav-item
                    class="h-7 px-2.5 rounded-[5px] bg-sky-500/20 hover:bg-sky-500/30 text-sky-300 text-[11px] font-medium flex items-center gap-1 transition-colors cursor-pointer"
                    onclick={() => onResume(record.id)}
                  >
                    <RefreshCw class="w-3 h-3" />
                    <span>Докачать</span>
                  </button>
                {/if}

                <button
                  data-nav-item
                  class="w-7 h-7 rounded-[5px] text-[#64748b] hover:text-rose-400 hover:bg-rose-500/10 flex items-center justify-center transition-colors cursor-pointer"
                  onclick={() => onDeleteRecord(record.id, record.status !== 'completed')}
                  title={record.status !== 'completed' ? 'Удалить и очистить файлы' : 'Удалить из истории'}
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </button>
              </div>

            </div>
          {/each}
        </div>
      {/if}
    </section>

  </div>
</div>
{/if}
