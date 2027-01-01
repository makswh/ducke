<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Pause,
    Play,
    X,
    FolderOpen,
    Trash as Trash2,
    ChartBar,
    ChartLineUp,
    Gear as Settings,
    ArrowClockwise as RefreshCw,
    Sliders,
    CaretDown,
    Check,
    ArrowLeft,
    GameController,
    FilmStrip,
    AppWindow,
    MusicNote,
    BookOpen,
    File,
    Folder
  } from 'phosphor-svelte';
  import { downloadsStore } from '../stores/downloads.svelte';
  import { LookupCatalogGames } from '../../../bindings/gamevault/app';
  import { catalogStore } from '../stores/catalog.svelte';
  import { buildCatalogIndex, findGameInCatalog } from '../utils/catalogLookup';
  import { getDownloadCategory, isGameDownload, type DownloadContentCategory, type DownloadKindLike } from '../utils/downloadKind';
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
  import * as AppAPI from '../../../bindings/gamevault/app';
  import * as DownloadsAPI from '../../../bindings/gamevault/downloadsapi';
  import * as SteamAPI from '../../../bindings/gamevault/steamapi';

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
    status: 'queued' | 'scanning' | 'downloading' | 'extracting' | 'paused' | 'completed' | 'failed' | 'cancelled';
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
    isP2p?: boolean;
    p2pSeeds?: number;
    p2pPeers?: number;
    communityShareId?: string;
    contentCategory?: string;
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
    isP2p?: boolean;
    communityShareId?: string;
    contentCategory?: string;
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
  let serverLookups = $state.raw<GameEntity[]>([]);
  let lookupSeq = 0;
  let lastLookupSig = '';
  const useServerLookup = typeof LookupCatalogGames === 'function';

  let catalogIndex = $derived.by(() => {
    if (useServerLookup) return buildCatalogIndex(serverLookups, []);
    return buildCatalogIndex(games, torrentGames);
  });

  $effect(() => {
    if (!useServerLookup) return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const idSet = new Set<number>();
    const titleSet = new Set<string>();
    for (const d of activeDownloads || []) {
      if (d?.gameId > 0) idSet.add(Number(d.gameId));
      if (d?.gameTitle) titleSet.add(String(d.gameTitle));
    }
    for (const h of downloadHistory || []) {
      if (h?.gameId > 0) idSet.add(Number(h.gameId));
      if (h?.gameTitle) titleSet.add(String(h.gameTitle));
    }
    const gameIds = Array.from(idSet).slice(0, 100);
    const titles = Array.from(titleSet).slice(0, 100);
    const sig = `${_ver}|${gameIds.join(',')}|${titles.join('\x1f')}`;
    if (sig === lastLookupSig) return;
    lastLookupSig = sig;
    if (gameIds.length === 0 && titles.length === 0) {
      serverLookups = [];
      return;
    }
    const seq = ++lookupSeq;
    LookupCatalogGames({ gameIds, steamAppIds: [], titles })
      .then((res) => {
        if (seq !== lookupSeq || !isMounted) return;
        serverLookups = Array.isArray(res) ? (res as GameEntity[]) : [];
      })
      .catch(() => {});
  });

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

  function handleOpenGame(item: DownloadKindLike) {
    if (!isGameDownload(item, catalogIndex)) return;
    const target = findGameForDownload(item.gameId, item.gameTitle);
    if (target) {
      selectedGame = target;
    }
  }

  function categoryIcon(cat: DownloadContentCategory) {
    switch (cat) {
      case 'video':
        return FilmStrip;
      case 'software':
        return AppWindow;
      case 'music':
        return MusicNote;
      case 'books':
        return BookOpen;
      case 'file':
        return File;
      case 'mods':
      case 'other':
        return Folder;
      default:
        return GameController;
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
      if (typeof (SteamAPI as any).ResolveGameLogo === 'function') {
        const g = findGameInCatalog(catalogIndex, { gameId, title });
        const appId = g?.steamAppId || 0;
        const gId = g?.id || gameId || 0;

        const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
        const url = await (SteamAPI as any).ResolveGameLogo(gId, searchTitle, appId);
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
      let url = '';
        const g = findGameInCatalog(catalogIndex, { gameId, title });
        const appId = g?.steamAppId || 0;
        const gId = g?.id || gameId || 0;

        const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
        if (typeof (SteamAPI as any).ResolveGameBanner === 'function') {
          url = await (SteamAPI as any).ResolveGameBanner(gId, searchTitle, appId);
        } else if (typeof (SteamAPI as any).ResolveGameCover === 'function') {
          url = await (SteamAPI as any).ResolveGameCover(gId, searchTitle, appId);
        }

      if (isMounted) {
        resolvedCovers[key] = sanitizeMediaUrl(url || '');
      }
    } catch {
      if (isMounted) resolvedCovers[key] = '';
    }
  }

  function getArtworkUrl(
    item: DownloadKindLike | undefined,
    mode: 'bg' | 'banner' | 'logo',
    fallbackCover?: string
  ): string {
    if (!item) return '';
    if (!isGameDownload(item, catalogIndex)) {
      if (mode === 'logo') return '';
      const cleanFallback = sanitizeMediaUrl(fallbackCover);
      return cleanFallback && !imageLoadFailed[cleanFallback] ? cleanFallback : '';
    }
    const gameId = item.gameId;
    const title = item.gameTitle;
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
    return dl ? getArtworkUrl(dl, 'logo', dl.coverImage) : '';
  }

  function getGameBackground(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl, 'bg', dl.coverImage) : '';
  }

  function getGameCover(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl, 'banner', dl.coverImage) : '';
  }

  function getRecordCover(record: DownloadRecord): string {
    return record ? getArtworkUrl(record, 'banner') : '';
  }

  let diskSpace = $state<DiskInfo | null>(null);
  let peakSpeedBytes = $state<number>(0);
  let isSpeedMenuOpen = $state<boolean>(false);

  function getGameBanner(dl: DownloadItem): string {
    return dl ? getArtworkUrl(dl, 'banner', dl.coverImage) : '';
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
  const historySortOptions: { id: HistorySort; label: string }[] = [
    { id: 'date_desc', label: 'Сначала новые' },
    { id: 'date_asc', label: 'Сначала старые' },
    { id: 'name', label: 'По названию' },
    { id: 'size_desc', label: 'По размеру' }
  ];
  let historySort = $state<HistorySort>('date_desc');
  let historySourceFilter = $state<SourceFilterType>('all');
  let isSortMenuOpen = $state<boolean>(false);
  let currentSortLabel = $derived(
    historySortOptions.find((o) => o.id === historySort)?.label || 'Сначала новые'
  );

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
    if (currentDownload?.gameTitle && isGameDownload(currentDownload, catalogIndex)) {
      resolveMissingCover(currentDownload.gameTitle, currentDownload.gameId);
      resolveMissingLogo(currentDownload.gameTitle, currentDownload.gameId);
    }
    for (const item of queuedDownloads) {
      if (item.gameTitle && isGameDownload(item, catalogIndex)) {
        resolveMissingCover(item.gameTitle, item.gameId);
      }
    }
    for (const item of safeDownloadHistory) {
      if (item.gameTitle && isGameDownload(item, catalogIndex)) {
        resolveMissingCover(item.gameTitle, item.gameId);
      }
    }
  });

  let isLinux = $state<boolean>(false);
  let installerMap = $state<Record<string, string>>({});
  let installingId = $state<string | null>(null);

  async function checkInstallers() {
    if (!isLinux) {
      try {
        if (typeof (AppAPI as any).IsLinuxSystem === 'function') {
          isLinux = await (AppAPI as any).IsLinuxSystem();
        }
      } catch {}
    }

    if (!isLinux) return;

    for (const record of safeDownloadHistory) {
      if (record.status === 'completed' && record.localPath && !installerMap[record.id]) {
        try {
          if (typeof (AppAPI as any).FindLinuxInstaller === 'function') {
            const inst = await (AppAPI as any).FindLinuxInstaller(record.localPath);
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
      if (typeof (AppAPI as any).LaunchLinuxInstaller === 'function') {
        await (AppAPI as any).LaunchLinuxInstaller(installerPath);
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
      if ((DownloadsAPI as any).GetDiskSpaceInfo) {
        const info = await (DownloadsAPI as any).GetDiskSpaceInfo(downloadPath);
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
    const maxVal = Math.max(peakSpeedBytes, ...diskHistory, 1024 * 1024);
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
      const curDisk =
        currentDownload?.status === 'extracting'
          ? currentDownload.speedBytesPerSec || 0
          : currentDownload && currentDownload.status === 'downloading'
            ? Math.round(curNet * 0.95)
            : 0;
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
    isSortMenuOpen = false;
  }
}} />

{#if selectedGame}
  <!-- ========================================== -->
  <!-- NATIVE FULL GAME PAGE FROM DOWNLOADS       -->
  <!-- ========================================== -->
  <div class="flex-1 flex flex-col h-full overflow-hidden bg-canvas text-slate-200 select-none font-sans">
    <!-- Breadcrumb Navigation Bar -->
    <header class="px-6 py-3 bg-canvas flex items-center justify-between gap-4 flex-shrink-0 z-20">
      <button
        type="button"
        onclick={() => (selectedGame = null)}
        class="flex items-center gap-2 px-3.5 py-1.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-xs text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        <ArrowLeft class="w-3.5 h-3.5" />
        <span>Назад к загрузкам</span>
      </button>

      <div class="flex items-center gap-2 text-xs text-white/50 truncate max-w-[500px]">
        <span class="w-1.5 h-1.5 rounded-full bg-accent shrink-0"></span>
        <span class="text-white/80 font-medium truncate">{selectedGame.cleanTitle || selectedGame.rawName}</span>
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
  <div data-nav-zone="detail" class="flex-1 flex flex-col h-full overflow-y-auto custom-scrollbar relative select-none bg-canvas text-white font-sans">
  
  <!-- Atmospheric Steam Backdrop with dark scrim for crisp typography contrast -->
  {#if activeBackgroundUrl}
    <div
      class="theme-ambient-backdrop absolute top-0 left-0 right-0 h-[460px] overflow-hidden pointer-events-none z-0 select-none"
      style="contain: strict; transform: translateZ(0);"
    >
      <img
        src={activeBackgroundUrl}
        alt=""
        referrerpolicy="no-referrer"
        class="w-full h-full object-cover object-top opacity-40 transition-opacity duration-500"
        onerror={() => {
          imageLoadFailed[activeBackgroundUrl] = true;
        }}
      />
      <!-- Dark Scrim Gradients matching Ducke sidebar base -->
      <div class="absolute inset-0 bg-gradient-to-b from-canvas/30 via-canvas/75 to-canvas"></div>
      <div class="absolute inset-0 bg-gradient-to-r from-canvas/80 via-transparent to-canvas/80"></div>
    </div>
  {/if}

  <!-- ============================================================ -->
  <!-- 1. TOP ACTIVE DOWNLOAD: FLUSH STEAM-STYLE COMMAND DECK       -->
  <!-- ============================================================ -->
  {#if currentDownload}
    {@const isDownloading = currentDownload.status === 'downloading'}
    {@const isExtracting = currentDownload.status === 'extracting'}
    {@const isPaused = currentDownload.status === 'paused'}
    {@const isScanning = currentDownload.status === 'scanning'}
    {@const isFailed = currentDownload.status === 'failed'}
    {@const percent = (currentDownload.progressPercent || 0).toFixed(1)}
    {@const speedLimitKB = settings?.maxSpeedKBps || 0}
    {@const currentIsGame = isGameDownload(currentDownload, catalogIndex)}
    {@const CurrentIcon = categoryIcon(getDownloadCategory(currentDownload))}
    {@const logoUrl = getGameLogo(currentDownload)}
    {@const bannerUrl = getGameBanner(currentDownload)}
    {@const progressBarClass = isFailed
      ? 'bg-rose-500'
      : isPaused
        ? 'bg-amber-400/80'
        : isExtracting
          ? 'bg-emerald-400'
          : 'bg-accent'}

    <div class="relative z-30 w-full bg-panel flex flex-col md:flex-row items-stretch">

      <!-- Left Artwork Column (fixed aspect proportion, cleanly blended right edge) -->
      {#if currentIsGame}
        <button
          data-surface="dark"
          type="button"
          onclick={() => handleOpenGame(currentDownload)}
          class="relative w-full md:w-[300px] lg:w-[340px] shrink-0 h-[156px] md:h-auto min-h-[168px] overflow-hidden bg-white/[0.025] text-left cursor-pointer group focus:outline-none"
          title="Перейти на страницу игры"
        >
          {#if bannerUrl && !imageLoadFailed[bannerUrl]}
            <img
              src={bannerUrl}
              alt={currentDownload.gameTitle}
              referrerpolicy="no-referrer"
              class="w-full h-full object-cover object-center"
              onerror={() => {
                imageLoadFailed[bannerUrl] = true;
                resolveMissingCover(currentDownload.gameTitle, currentDownload.gameId);
              }}
            />
            <div class="absolute inset-0 bg-black/15 group-hover:bg-transparent transition-colors duration-150 pointer-events-none"></div>
          {:else}
            <div class="w-full h-full flex items-center justify-center text-[#64748b]">
              <GameController size={36} />
            </div>
          {/if}

          <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/25 to-transparent"></div>
          <div class="absolute inset-y-0 right-0 w-20 bg-gradient-to-r from-transparent to-panel hidden md:block"></div>

          {#if logoUrl && !imageLoadFailed[logoUrl]}
            <div class="absolute bottom-3 left-4 right-8 z-10 pointer-events-none">
              <img
                src={logoUrl}
                alt={currentDownload.gameTitle}
                class="max-h-10 object-contain object-left"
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
      {:else}
        <div
          data-surface="dark"
          class="relative w-full md:w-[300px] lg:w-[340px] shrink-0 h-[156px] md:h-auto min-h-[168px] overflow-hidden bg-white/[0.025] text-left"
        >
          {#if bannerUrl && !imageLoadFailed[bannerUrl]}
            <img
              src={bannerUrl}
              alt={currentDownload.gameTitle}
              referrerpolicy="no-referrer"
              class="w-full h-full object-cover object-center"
              onerror={() => {
                imageLoadFailed[bannerUrl] = true;
              }}
            />
          {:else}
            <div class="w-full h-full flex items-center justify-center text-[#64748b]">
              <CurrentIcon size={36} />
            </div>
          {/if}
          <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/25 to-transparent"></div>
          <div class="absolute inset-y-0 right-0 w-20 bg-gradient-to-r from-transparent to-panel hidden md:block"></div>
        </div>
      {/if}

      <!-- Right Unified Command, Telemetry & Graph Deck -->
      <div class="flex-1 min-w-0 flex flex-col justify-between px-5 sm:px-6 lg:px-7 py-4 gap-3.5 relative">

        <!-- Tier 1: Title + Source/Status Meta + Direct Action Controls -->
        <div class="flex flex-wrap items-center justify-between gap-3 min-w-0">
          <div class="flex items-center gap-2.5 min-w-0 flex-1">
            {#if currentIsGame}
              <button
                type="button"
                onclick={() => handleOpenGame(currentDownload)}
                class="text-base sm:text-lg font-semibold text-white hover:text-accent transition-colors truncate text-left cursor-pointer"
                title={currentDownload.gameTitle}
              >
                {currentDownload.gameTitle}
              </button>
            {:else}
              <h2
                class="text-base sm:text-lg font-semibold text-white truncate text-left"
                title={currentDownload.gameTitle}
              >
                {currentDownload.gameTitle}
              </h2>
            {/if}

            {#if currentDownload.isTorrent}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-medium uppercase tracking-wider bg-white/[0.06] text-white/65 shrink-0">
                TORRENT
              </span>
              {#if Array.isArray(settings?.torrentAllowedCountries) && settings.torrentAllowedCountries.length > 0}
                {@const codes = settings.torrentAllowedCountries}
                {@const preview = codes.length <= 3 ? codes.join(', ') : `${codes.slice(0, 2).join(', ')} +${codes.length - 2}`}
                <button
                  type="button"
                  onclick={() => onGoToSettings()}
                  title="Активен строгий фильтр стран: {codes.join(', ')}"
                  class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-medium uppercase tracking-wider bg-accent/15 hover:bg-accent/25 text-accent shrink-0 transition-colors duration-150 cursor-pointer"
                >
                  GEO: {preview}
                </button>
              {/if}
            {:else if currentDownload.isDdl}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-medium uppercase tracking-wider bg-white/[0.06] text-white/65 shrink-0">
                DDL{currentDownload.ddlHost ? ` · ${currentDownload.ddlHost}` : ''}
              </span>
            {:else if currentDownload.isP2p}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-medium uppercase tracking-wider bg-white/[0.06] text-accent shrink-0">
                P2P
              </span>
            {:else}
              <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono font-medium uppercase tracking-wider bg-white/[0.06] text-white/65 shrink-0">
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
                class="h-8 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[11px] font-mono text-white/75 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer whitespace-nowrap"
                onclick={() => (isSpeedMenuOpen = !isSpeedMenuOpen)}
                title="Ограничение скорости загрузки"
              >
                <Sliders class="w-3.5 h-3.5 text-muted" />
                <span>{speedLimitKB > 0 ? formatSpeedRu(speedLimitKB * 1024) : 'Без лимита'}</span>
                <CaretDown class="w-3 h-3 text-muted" />
              </button>

              {#if isSpeedMenuOpen}
                <button
                  type="button"
                  tabindex="-1"
                  aria-hidden="true"
                  class="fixed inset-0 z-40 cursor-default bg-transparent p-0 outline-none"
                  onclick={() => (isSpeedMenuOpen = false)}
                ></button>
                <div class="absolute right-0 top-9 z-50 w-48 rounded-[8px] bg-elevated p-1.5 space-y-0.5 text-xs font-sans">
                  <div class="px-2.5 py-1 text-[10px] font-medium text-white/35 uppercase tracking-wider">
                    Лимит скорости
                  </div>
                  {#each speedPresets as preset}
                    <button
                      type="button"
                      class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between text-xs transition-colors duration-150 cursor-pointer {speedLimitKB === preset.value ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                      onclick={() => handleSelectSpeedLimit(preset.value)}
                    >
                      <span>{preset.label}</span>
                      {#if speedLimitKB === preset.value}
                        <Check class="w-3.5 h-3.5 text-accent" />
                      {/if}
                    </button>
                  {/each}
                </div>
              {/if}
            </div>

            {#if currentDownload.localPath}
              <button
                type="button"
                class="h-8 {currentIsGame ? 'w-8 justify-center' : 'px-2.5 gap-1.5'} rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-white/65 hover:text-white flex items-center transition-colors duration-150 cursor-pointer text-[11.5px] font-medium"
                title="Открыть папку загрузки"
                onclick={() => onOpenFolder(currentDownload.localPath)}
              >
                <FolderOpen class="w-4 h-4" />
                {#if !currentIsGame}
                  <span>Папка</span>
                {/if}
              </button>
            {/if}

            <button
              type="button"
              class="w-8 h-8 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
              title="Настройки загрузок"
              onclick={() => onGoToSettings()}
            >
              <Settings class="w-4 h-4" />
            </button>

            <button
              type="button"
              class="w-8 h-8 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-white/55 hover:text-rose-400 flex items-center justify-center transition-colors duration-150 cursor-pointer"
              title="Отменить загрузку"
              onclick={() => onCancel(currentDownload.downloadId)}
            >
              <X class="w-4 h-4" />
            </button>

            {#if isExtracting}
              <div
                class="ml-1 h-8 px-3.5 bg-white/[0.06] text-emerald-400 flex items-center gap-1.5 rounded-[6px] shrink-0 text-xs font-medium"
                title="Идёт распаковка архива"
              >
                <RefreshCw class="w-3.5 h-3.5 animate-spin" />
                <span>Распаковка</span>
              </div>
            {:else if isDownloading || isScanning}
              <button
                type="button"
                class="ml-1 h-8 px-3.5 bg-accent hover:bg-accent-hover text-accent-fg flex items-center gap-1.5 rounded-[6px] transition-colors duration-150 cursor-pointer shrink-0 text-xs font-semibold"
                onclick={() => onPause(currentDownload.downloadId)}
                title="Пауза"
              >
                <Pause class="w-3.5 h-3.5 fill-current" />
                <span>Пауза</span>
              </button>
            {:else}
              <button
                type="button"
                class="ml-1 h-8 px-3.5 bg-accent hover:bg-accent-hover text-accent-fg flex items-center gap-1.5 rounded-[6px] transition-colors duration-150 cursor-pointer shrink-0 text-xs font-semibold"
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
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-muted">
                <ChartBar size={11} weight="bold" class="text-accent" />
                <span>Сеть</span>
              </div>
              <div class="text-sm font-semibold text-white mt-0.5">
                {formatSpeedRu(totalSpeedBytes)}
              </div>
            </div>

            <div>
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-muted">
                <ChartLineUp size={11} weight="bold" class="text-accent/80" />
                <span>Пик</span>
              </div>
              <div class="text-sm font-semibold text-subtle mt-0.5">
                {formatSpeedRu(peakSpeedBytes)}
              </div>
            </div>

            <div>
              <div class="flex items-center gap-1.5 text-[10px] font-sans font-medium uppercase tracking-wider text-muted">
                <span class="w-2.5 h-[2px] bg-emerald-400 inline-block"></span>
                <span>Диск</span>
              </div>
              <div class="text-sm font-semibold mt-0.5 {isExtracting ? 'text-emerald-400' : 'text-subtle'}">
                {formatSpeedRu(
                  isExtracting
                    ? currentDownload.speedBytesPerSec || 0
                    : isDownloading
                      ? Math.round(totalSpeedBytes * 0.96)
                      : 0
                )}
              </div>
            </div>
          </div>

          <!-- Clean Live Throughput Sparkline/Bars -->
          <div
            bind:clientWidth={graphContainerWidth}
            class="hidden sm:flex flex-1 min-w-[140px] h-[44px] items-end pointer-events-none select-none"
          >
            <svg class="w-full h-[44px] overflow-visible" viewBox="0 0 {graphContainerWidth || 400} 44">
              {#each getHistBars(graphContainerWidth || 400, 44) as bar}
                <rect x={bar.x} y={bar.y} width={bar.w} height={bar.h} fill="var(--color-accent)" opacity="0.75" rx="0.5" />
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
                {:else if isExtracting}
                  <span class="text-emerald-400">Распаковка архива</span>{#if currentDownload.currentFile}&nbsp;·&nbsp;{currentDownload.currentFile}{/if}{#if currentDownload.totalFiles && currentDownload.totalFiles > 1}&nbsp;({currentDownload.fileIndex || 1}/{currentDownload.totalFiles}){/if}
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
                  {:else if currentDownload.isP2p}
                    Сидеры: {currentDownload.p2pSeeds || 0} (пиры: {currentDownload.p2pPeers || 0}){#if currentDownload.currentFile}&nbsp;·&nbsp;{currentDownload.currentFile}{/if}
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

            <div class="flex items-center gap-3 shrink-0 text-[11px] text-subtle">
              {#if isExtracting && currentDownload.totalBytes <= 0}
                <span>Обработка файлов...</span>
              {:else}
                <span>{formatBytesRu(currentDownload.downloadedBytes)} / {formatBytesRu(currentDownload.totalBytes)}</span>
              {/if}
              {#if (isDownloading || isExtracting) && currentDownload.etaSeconds > 0}
                <span class="text-muted">Осталось {formatEta(currentDownload.etaSeconds)}</span>
              {/if}
            </div>
          </div>

          <div class="h-1.5 w-full bg-white/[0.06] rounded-full overflow-hidden">
            <div
              class="h-full rounded-full transition-all duration-300 {progressBarClass} {isExtracting && (currentDownload.progressPercent || 0) <= 0 ? 'animate-pulse w-full' : ''}"
              style={isExtracting && (currentDownload.progressPercent || 0) <= 0 ? undefined : `width: ${percent}%`}
            ></div>
          </div>
        </div>

      </div>
    </div>
  {:else}
    <!-- Clean Flush Empty State Bar when no active download -->
    <div class="relative z-10 w-full bg-panel px-6 sm:px-8 lg:px-10 py-5 flex flex-col sm:flex-row items-center justify-between gap-4">
      <div class="space-y-0.5 text-center sm:text-left">
        <h2 class="text-[13px] font-medium text-white/80">Очередь пуста</h2>
        {#if diskSpace}
          <p class="text-xs text-white/45">
            Свободно на диске: <span class="text-white/90 font-mono font-medium tabular-nums">{diskSpace.freeGB}</span>
          </p>
        {/if}
      </div>
      <button
        data-nav-item
        class="px-4 py-2 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium cursor-pointer transition-colors duration-150"
        onclick={() => onGoToCatalog()}
      >
        Каталог →
      </button>
    </div>
  {/if}

  <!-- Lower Container for Queue and Completed -->
  <div class="relative z-10 w-full max-w-[1440px] mx-auto flex-1 flex flex-col px-5 sm:px-8 py-7 space-y-10 pb-24">

    <!-- ============================================================ -->
    <!-- 2. SECTION "ДАЛЕЕ" (ONLY SHOWN WHEN QUEUE IS NON-EMPTY)      -->
    <!-- ============================================================ -->
    {#if queuedDownloads.length > 0}
      <section class="space-y-3">
        <div class="flex items-center justify-between gap-4">
          <div class="flex items-baseline gap-2.5">
            <h2 class="text-[12px] font-medium uppercase tracking-wider text-white/50">Далее</h2>
            <span class="text-[11.5px] font-mono text-white/35 tabular-nums">{queuedDownloads.length}</span>
          </div>

          {#if safeActiveDownloads.length > 1}
            <div class="flex items-center gap-1.5">
              {#if downloadingCount > 0}
                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[11.5px] font-medium text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
                  onclick={() => onPauseAll()}
                >
                  Пауза всех
                </button>
              {/if}
              {#if pausedCount > 0}
                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[11.5px] font-medium text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
                  onclick={() => onResumeAll()}
                >
                  Возобновить все
                </button>
              {/if}
            </div>
          {/if}
        </div>

        <div class="space-y-1">
          {#each queuedDownloads as qItem, idx (qItem.downloadId)}
            {@const qCover = getGameCover(qItem)}
            {@const qIsGame = isGameDownload(qItem, catalogIndex)}
            {@const QIcon = categoryIcon(getDownloadCategory(qItem))}
            <div class="group rounded-[8px] overflow-hidden pr-3 hover:bg-white/[0.04] transition-colors duration-150 flex items-stretch justify-between gap-4">
              {#if qIsGame}
                <div
                  role="button"
                  tabindex="0"
                  class="flex items-stretch gap-3.5 min-w-0 flex-1 cursor-pointer group/q"
                  onclick={() => handleOpenGame(qItem)}
                  onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(qItem)}
                >
                  <div class="w-[108px] sm:w-[124px] min-h-[58px] bg-panel overflow-hidden shrink-0">
                    {#if qCover && !imageLoadFailed[qCover]}
                      <img
                        src={qCover}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[qCover] = true;
                          resolveMissingCover(qItem.gameTitle, qItem.gameId);
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-white/25">
                        <GameController size={16} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0 flex-1 py-2.5 flex flex-col justify-center">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="text-[11px] font-mono text-white/30 tabular-nums shrink-0">
                        {String(idx + 1).padStart(2, '0')}
                      </span>
                      <h3 class="text-[13.5px] font-medium text-white/90 group-hover/q:text-white transition-colors duration-150 truncate">{qItem.gameTitle}</h3>
                      <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono uppercase tracking-wider bg-white/[0.04] text-white/45 shrink-0">
                        {qItem.isTorrent ? 'TORRENT' : qItem.isDdl ? `DDL${qItem.ddlHost ? ` · ${qItem.ddlHost}` : ''}` : qItem.isP2p ? 'P2P' : 'FTP'}
                      </span>
                    </div>
                    {#if qItem.status === 'paused' || qItem.status === 'failed' || qItem.status === 'extracting' || qItem.localPath}
                      <div class="flex items-center gap-1.5 text-[11.5px] font-mono text-white/35 truncate mt-0.5" title={qItem.localPath}>
                        {#if qItem.status === 'extracting'}
                          <span class="text-emerald-400/90 font-sans shrink-0">Распаковка</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {:else if qItem.status === 'paused'}
                          <span class="text-amber-400/80 font-sans shrink-0">Пауза</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {:else if qItem.status === 'failed'}
                          <span class="text-rose-400/80 font-sans shrink-0">Ошибка</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {/if}
                        {#if qItem.localPath}
                          <span class="truncate">{qItem.localPath}</span>
                        {/if}
                      </div>
                    {/if}
                  </div>
                </div>
              {:else}
                <div class="flex items-stretch gap-3.5 min-w-0 flex-1">
                  <div class="w-[108px] sm:w-[124px] min-h-[58px] bg-panel overflow-hidden shrink-0">
                    {#if qCover && !imageLoadFailed[qCover]}
                      <img
                        src={qCover}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[qCover] = true;
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-white/25">
                        <QIcon size={16} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0 flex-1 py-2.5 flex flex-col justify-center">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="text-[11px] font-mono text-white/30 tabular-nums shrink-0">
                        {String(idx + 1).padStart(2, '0')}
                      </span>
                      <h3 class="text-[13.5px] font-medium text-white/90 truncate">{qItem.gameTitle}</h3>
                      <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono uppercase tracking-wider bg-white/[0.04] text-white/45 shrink-0">
                        {qItem.isTorrent ? 'TORRENT' : qItem.isDdl ? `DDL${qItem.ddlHost ? ` · ${qItem.ddlHost}` : ''}` : qItem.isP2p ? 'P2P' : 'FTP'}
                      </span>
                    </div>
                    {#if qItem.status === 'paused' || qItem.status === 'failed' || qItem.status === 'extracting' || qItem.localPath}
                      <div class="flex items-center gap-1.5 text-[11.5px] font-mono text-white/35 truncate mt-0.5" title={qItem.localPath}>
                        {#if qItem.status === 'extracting'}
                          <span class="text-emerald-400/90 font-sans shrink-0">Распаковка</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {:else if qItem.status === 'paused'}
                          <span class="text-amber-400/80 font-sans shrink-0">Пауза</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {:else if qItem.status === 'failed'}
                          <span class="text-rose-400/80 font-sans shrink-0">Ошибка</span>
                          {#if qItem.localPath}<span class="text-white/20">·</span>{/if}
                        {/if}
                        {#if qItem.localPath}
                          <span class="truncate">{qItem.localPath}</span>
                        {/if}
                      </div>
                    {/if}
                  </div>
                </div>
              {/if}

              <div class="hidden sm:flex items-center justify-end w-24 text-right text-[12px] font-mono text-white/55 tabular-nums shrink-0 py-2.5">
                {formatBytesRu(qItem.totalBytes)}
              </div>

              <div class="flex items-center justify-end gap-1.5 shrink-0 py-2.5">
                {#if !qIsGame && qItem.localPath}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
                    onclick={() => onOpenFolder(qItem.localPath)}
                    title="Открыть папку"
                  >
                    <FolderOpen class="w-3.5 h-3.5 text-white/45" />
                    <span class="hidden sm:inline">Папка</span>
                  </button>
                {/if}
                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-white/85 hover:text-white flex items-center gap-1.5 text-[11.5px] font-medium cursor-pointer transition-colors duration-150"
                  title="Начать сейчас"
                  onclick={() => onResume(qItem.downloadId)}
                >
                  <Play class="w-3 h-3 fill-current" />
                  <span class="hidden sm:inline">Старт</span>
                </button>
                <button
                  data-nav-item
                  type="button"
                  class="w-7 h-7 rounded-[6px] bg-transparent hover:bg-rose-500/15 text-white/35 hover:text-rose-400 flex items-center justify-center cursor-pointer transition-colors duration-150"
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
    <!-- 3. SECTION "ЗАВЕРШЕНО" (COMPLETED HISTORY)                   -->
    <!-- ============================================================ -->
    <section class="space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-baseline gap-2.5">
          <h2 class="text-[12px] font-medium uppercase tracking-wider text-white/50">Завершено</h2>
          <span class="text-[11.5px] font-mono text-white/35 tabular-nums">
            {sortedDownloadHistory.length}{historySourceFilter !== 'all' ? ` / ${safeDownloadHistory.length}` : ''}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          {#if safeDownloadHistory.length > 1}
            <!-- Source Filter Pills -->
            <div class="flex items-center gap-1">
              {#each SOURCE_FILTER_OPTIONS as opt (opt.id)}
                <button
                  data-nav-item
                  type="button"
                  title={opt.label}
                  class="h-7 px-2.5 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer whitespace-nowrap {historySourceFilter === opt.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
                  onclick={() => (historySourceFilter = opt.id)}
                >
                  {opt.shortLabel}
                </button>
              {/each}
            </div>

            <!-- Custom Sort Dropdown -->
            <div class="relative">
              <button
                data-nav-item
                type="button"
                class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[11.5px] text-white/70 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer whitespace-nowrap"
                onclick={() => (isSortMenuOpen = !isSortMenuOpen)}
              >
                <span>{currentSortLabel}</span>
                <CaretDown class="w-3 h-3 text-white/45 transition-transform duration-150 {isSortMenuOpen ? 'rotate-180' : ''}" />
              </button>

              {#if isSortMenuOpen}
                <button
                  type="button"
                  tabindex="-1"
                  aria-hidden="true"
                  class="fixed inset-0 z-40 cursor-default bg-transparent p-0 outline-none"
                  onclick={() => (isSortMenuOpen = false)}
                ></button>
                <div class="absolute right-0 top-8 z-50 w-44 rounded-[8px] bg-elevated p-1.5 space-y-0.5 text-xs font-sans">
                  {#each historySortOptions as opt (opt.id)}
                    <button
                      type="button"
                      class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between text-xs transition-colors duration-150 cursor-pointer {historySort === opt.id ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                      onclick={() => {
                        historySort = opt.id;
                        isSortMenuOpen = false;
                      }}
                    >
                      <span>{opt.label}</span>
                      {#if historySort === opt.id}
                        <Check class="w-3.5 h-3.5 text-accent" />
                      {/if}
                    </button>
                  {/each}
                </div>
              {/if}
            </div>
          {/if}

          {#if safeDownloadHistory.length > 0}
            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-white/50 hover:text-rose-300 text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
              onclick={() => onClearCompleted()}
            >
              Очистить
            </button>
          {/if}
        </div>
      </div>

      {#if safeDownloadHistory.length === 0}
        <p class="text-[12.5px] text-white/40 py-2">История загрузок пуста</p>
      {:else if sortedDownloadHistory.length === 0}
        <div class="flex items-center gap-3 py-2 text-[12.5px] text-white/45">
          <span>Нет завершённых загрузок для выбранного источника</span>
          <button
            type="button"
            class="text-accent hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => (historySourceFilter = 'all')}
          >
            Показать все
          </button>
        </div>
      {:else}
        <div class="space-y-1">
          {#each sortedDownloadHistory as record (record.id)}
            {@const rCover = getRecordCover(record)}
            {@const rIsGame = isGameDownload(record, catalogIndex)}
            {@const RIcon = categoryIcon(getDownloadCategory(record))}
            {@const dlBytes = record.status === 'completed' ? (record.totalBytes || record.downloadedBytes) : (record.downloadedBytes || record.totalBytes)}
            {@const sourceLabel = record.isTorrent ? 'TORRENT' : record.isDdl ? `DDL${record.ddlHost ? ` · ${record.ddlHost}` : ''}` : record.isP2p ? 'P2P' : 'FTP'}
            <div class="group rounded-[8px] overflow-hidden pr-3 hover:bg-white/[0.04] transition-colors duration-150 flex items-stretch justify-between gap-4">

              <!-- Thumbnail, Title, Source Tag & Destination Path -->
              {#if rIsGame}
                <div
                  role="button"
                  tabindex="0"
                  class="flex items-stretch gap-3.5 min-w-0 flex-1 cursor-pointer group/c"
                  onclick={() => handleOpenGame(record)}
                  onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(record)}
                >
                  <div class="w-[108px] sm:w-[124px] min-h-[58px] bg-panel overflow-hidden shrink-0">
                    {#if rCover && !imageLoadFailed[rCover]}
                      <img
                        src={rCover}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[rCover] = true;
                          resolveMissingCover(record.gameTitle, record.gameId);
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-white/25">
                        <GameController size={16} />
                      </div>
                    {/if}
                  </div>

                  <div class="min-w-0 flex-1 py-2.5 flex flex-col justify-center">
                    <div class="flex items-center gap-2 min-w-0">
                      <h3 class="text-[13.5px] font-medium text-white/90 group-hover/c:text-white transition-colors duration-150 truncate">{record.gameTitle}</h3>
                      <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono uppercase tracking-wider bg-white/[0.04] text-white/45 shrink-0">
                        {sourceLabel}
                      </span>
                    </div>
                    <div class="flex items-center gap-2 mt-0.5 text-[11.5px] font-mono text-white/35 min-w-0">
                      {#if record.localPath}
                        <span class="truncate" title={record.localPath}>{record.localPath}</span>
                      {:else}
                        <span class="font-sans">Завершено</span>
                      {/if}
                      <span class="sm:hidden shrink-0 text-white/50 tabular-nums">· {formatBytesRu(dlBytes)}</span>
                    </div>
                  </div>
                </div>
              {:else}
                <div class="flex items-stretch gap-3.5 min-w-0 flex-1">
                  <div class="w-[108px] sm:w-[124px] min-h-[58px] bg-panel overflow-hidden shrink-0">
                    {#if rCover && !imageLoadFailed[rCover]}
                      <img
                        src={rCover}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[rCover] = true;
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-white/25">
                        <RIcon size={16} />
                      </div>
                    {/if}
                  </div>

                  <div class="min-w-0 flex-1 py-2.5 flex flex-col justify-center">
                    <div class="flex items-center gap-2 min-w-0">
                      <h3 class="text-[13.5px] font-medium text-white/90 truncate">{record.gameTitle}</h3>
                      <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-mono uppercase tracking-wider bg-white/[0.04] text-white/45 shrink-0">
                        {sourceLabel}
                      </span>
                    </div>
                    <div class="flex items-center gap-2 mt-0.5 text-[11.5px] font-mono text-white/35 min-w-0">
                      {#if record.localPath}
                        <span class="truncate" title={record.localPath}>{record.localPath}</span>
                      {:else}
                        <span class="font-sans">Завершено</span>
                      {/if}
                      <span class="sm:hidden shrink-0 text-white/50 tabular-nums">· {formatBytesRu(dlBytes)}</span>
                    </div>
                  </div>
                </div>
              {/if}

              <!-- Aligned Size Column -->
              <div class="hidden sm:flex items-center justify-end w-24 text-right text-[12px] font-mono text-white/55 tabular-nums shrink-0 py-2.5">
                {formatBytesRu(dlBytes)}
              </div>

              <!-- Aligned Timestamp Column -->
              <div class="hidden md:flex items-center justify-end w-32 text-right text-[11.5px] font-mono text-white/35 whitespace-nowrap tabular-nums shrink-0 py-2.5">
                {formatDownloadDate(record.updatedAt)}
              </div>

              <!-- Direct Actions -->
              <div class="flex items-center justify-end gap-1.5 shrink-0 py-2.5">
                {#if record.status === 'completed'}
                  {#if isLinux && installerMap[record.id]}
                    <button
                      data-nav-item
                      type="button"
                      class="h-7 px-2.5 rounded-[6px] bg-emerald-500/15 hover:bg-emerald-500/25 text-emerald-300 text-[11.5px] font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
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
                      type="button"
                      class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
                      onclick={() => onOpenFolder(record.localPath)}
                      title="Открыть папку"
                    >
                      <FolderOpen class="w-3.5 h-3.5 text-white/45" />
                      <span class="hidden sm:inline">Папка</span>
                    </button>
                  {/if}
                {:else}
                  {#if !rIsGame && record.localPath}
                    <button
                      data-nav-item
                      type="button"
                      class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
                      onclick={() => onOpenFolder(record.localPath)}
                      title="Открыть папку"
                    >
                      <FolderOpen class="w-3.5 h-3.5 text-white/45" />
                      <span class="hidden sm:inline">Папка</span>
                    </button>
                  {/if}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-2.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-[11.5px] font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
                    onclick={() => onResume(record.id)}
                  >
                    <RefreshCw class="w-3 h-3" />
                    <span>Докачать</span>
                  </button>
                {/if}

                <button
                  data-nav-item
                  type="button"
                  class="w-7 h-7 rounded-[6px] text-white/30 hover:text-rose-400 hover:bg-rose-500/15 flex items-center justify-center transition-colors duration-150 cursor-pointer"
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
