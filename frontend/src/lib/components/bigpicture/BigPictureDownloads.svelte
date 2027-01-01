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
    GameController,
    FilmStrip,
    AppWindow,
    MusicNote,
    BookOpen,
    File,
    Folder
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { buildCatalogIndex, findGameInCatalog } from '../../utils/catalogLookup';
  import { getDownloadCategory, isGameDownload, type DownloadContentCategory, type DownloadKindLike } from '../../utils/downloadKind';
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
  import { computeFixedVirtualRange } from '../../utils/virtualList';
  import BigPictureSpeedChart from './downloads/BigPictureSpeedChart.svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import { catalogStore } from '../../stores/catalog.svelte';
  import * as DownloadsAPI from '../../../../bindings/gamevault/downloadsapi';
  import * as SteamAPI from '../../../../bindings/gamevault/steamapi';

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

  let serverLookups = $state.raw<any[]>([]);
  let lookupSeq = 0;
  let lastLookupSig = '';
  const useServerLookup = typeof (AppAPI as any).LookupCatalogGames === 'function';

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
    for (const d of _propActiveDownloads || []) {
      if (d?.gameId > 0) idSet.add(Number(d.gameId));
      if (d?.gameTitle) titleSet.add(String(d.gameTitle));
    }
    for (const h of _propDownloadHistory || []) {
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
    (AppAPI as any).LookupCatalogGames({ gameIds, steamAppIds: [], titles })
      .then((res: any) => {
        if (seq !== lookupSeq || !isMounted) return;
        serverLookups = Array.isArray(res) ? res : [];
      })
      .catch(() => {});
  });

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

  function handleOpenGame(item: DownloadKindLike) {
    if (!isGameDownload(item, catalogIndex)) return;
    sound.playSelect();
    onSelectGame(findGame(item.gameId, item.gameTitle));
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

  async function resolveMissingLogo(title: string, gameId?: number) {
    if (!title || !isMounted) return;
    const key = title.trim().toLowerCase();
    if (resolvedLogos[key] !== undefined || inFlightLogos.has(key)) return;
    inFlightLogos.add(key);
    try {
      const g = findGameInCatalog(catalogIndex, { gameId, title });
      const searchTitle = title.replace(/\[.*?\]|\(.*?\)/g, '').trim() || title;
      const url = await SteamAPI.ResolveGameLogo(g?.id || gameId || 0, searchTitle, g?.steamAppId || 0);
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
      const url = (await SteamAPI.ResolveGameBanner(gId, searchTitle, appId)) || (await SteamAPI.ResolveGameCover(gId, searchTitle, appId));
      if (isMounted) resolvedCovers[key] = sanitizeMediaUrl(url || '');
    } catch {
      if (isMounted) resolvedCovers[key] = '';
    }
  }

  function getArtwork(item: DownloadKindLike | undefined, mode: 'bg' | 'banner' | 'cover' | 'logo', fallbackCover?: string): string {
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
      const info = await DownloadsAPI.GetDiskSpaceInfo(downloadPath);
      if (isMounted && info && info.freeBytes > 0) diskSpace = info;
    } catch {}
  }

  let activeBackgroundUrl = $derived(
    currentDownload ? getArtwork(currentDownload, 'bg', currentDownload.coverImage) : ''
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

    const handleGamepadDir = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      const dir = e.detail?.dir as 'UP' | 'DOWN' | undefined;
      if (dir !== 'UP' && dir !== 'DOWN') return;
      const active = (gamepad.getFocusedElement() || document.activeElement) as HTMLElement | null;
      const listKind = active?.getAttribute('data-vrow-list') as 'queue' | 'history' | null;
      const idxAttr = active?.getAttribute('data-vrow-index');
      if (!listKind || idxAttr === null || idxAttr === undefined) return;
      const idx = Number(idxAttr);
      if (Number.isNaN(idx)) return;
      const nextIdx = dir === 'DOWN' ? idx + 1 : idx - 1;
      const total = listKind === 'queue' ? queuedDownloads.length : sortedDownloadHistory.length;
      if (nextIdx >= 0 && nextIdx < total) {
        moveDownloadRowFocus(listKind, nextIdx);
        e.preventDefault();
      }
    };

    const handleLt = (e: Event) => {
      if (gamepad.isModalActive() || sortedDownloadHistory.length === 0) return;
      moveDownloadRowFocus('history', Math.max(0, historyVirtual.startIndex));
      e.preventDefault();
    };
    const handleRt = (e: Event) => {
      if (gamepad.isModalActive() || sortedDownloadHistory.length === 0) return;
      moveDownloadRowFocus('history', Math.min(sortedDownloadHistory.length - 1, historyVirtual.endIndex - 1));
      e.preventDefault();
    };

    let ro: ResizeObserver | null = null;
    if (scrollContainer) {
      viewportHeight = scrollContainer.clientHeight || 720;
      ro = new ResizeObserver(() => {
        if (scrollContainer) viewportHeight = scrollContainer.clientHeight || 720;
      });
      ro.observe(scrollContainer);
    }

    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:trigger-lt', handleLt);
    window.addEventListener('app:trigger-rt', handleRt);
    setTimeout(() => gamepad.retryFocusZone('detail'), 100);

    return () => {
      isMounted = false;
      ro?.disconnect();
      clearInterval(diskTimer);
      clearInterval(speedTimer);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:trigger-lt', handleLt);
      window.removeEventListener('app:trigger-rt', handleRt);
    };
  });

  const DL_ROW_HEIGHT = 73;
  let scrollContainer = $state<HTMLDivElement | null>(null);
  let queueListEl = $state<HTMLDivElement | null>(null);
  let historyListEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state<number>(0);
  let viewportHeight = $state<number>(720);

  let queueOffsetTop = $derived.by(() => {
    if (!scrollContainer || !queueListEl) return 0;
    return Math.max(0, queueListEl.getBoundingClientRect().top - scrollContainer.getBoundingClientRect().top + scrollContainer.scrollTop);
  });
  let historyOffsetTop = $derived.by(() => {
    if (!scrollContainer || !historyListEl) return 0;
    return Math.max(0, historyListEl.getBoundingClientRect().top - scrollContainer.getBoundingClientRect().top + scrollContainer.scrollTop);
  });

  let queueVirtual = $derived.by(() =>
    computeFixedVirtualRange(
      queuedDownloads.length,
      DL_ROW_HEIGHT,
      Math.max(0, scrollTop - queueOffsetTop),
      viewportHeight,
      8
    )
  );
  let historyVirtual = $derived.by(() =>
    computeFixedVirtualRange(
      sortedDownloadHistory.length,
      DL_ROW_HEIGHT,
      Math.max(0, scrollTop - historyOffsetTop),
      viewportHeight,
      8
    )
  );
  let visibleQueued = $derived(queuedDownloads.slice(queueVirtual.startIndex, queueVirtual.endIndex));
  let visibleHistory = $derived(sortedDownloadHistory.slice(historyVirtual.startIndex, historyVirtual.endIndex));

  function moveDownloadRowFocus(listKind: 'queue' | 'history', targetIdx: number) {
    if (!scrollContainer) return;
    const baseOffset = listKind === 'queue' ? queueOffsetTop : historyOffsetTop;
    const rowTop = baseOffset + targetIdx * DL_ROW_HEIGHT;
    const rowBottom = rowTop + DL_ROW_HEIGHT;
    const pad = 24;
    if (rowTop < scrollContainer.scrollTop) {
      scrollContainer.scrollTop = Math.max(0, rowTop - pad);
      scrollTop = scrollContainer.scrollTop;
    } else if (rowBottom > scrollContainer.scrollTop + viewportHeight - pad) {
      scrollContainer.scrollTop = Math.max(0, rowBottom - viewportHeight + pad);
      scrollTop = scrollContainer.scrollTop;
    }
    const focusRow = (attempt = 0) => {
      const btn = scrollContainer?.querySelector<HTMLElement>(
        `[data-vrow-list="${listKind}"][data-vrow-index="${targetIdx}"]`
      );
      if (btn) gamepad.setFocus(btn);
      else if (attempt < 4) requestAnimationFrame(() => focusRow(attempt + 1));
    };
    requestAnimationFrame(() => focusRow(0));
  }
</script>

<div
  bind:this={scrollContainer}
  onscroll={() => {
    if (scrollContainer) scrollTop = scrollContainer.scrollTop;
  }}
  data-nav-zone="detail"
  class="flex-1 flex flex-col h-full overflow-y-auto relative select-none bg-canvas text-white font-sans"
>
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
    {@const currentIsGame = isGameDownload(currentDownload, catalogIndex)}
    {@const CurrentIcon = categoryIcon(getDownloadCategory(currentDownload))}
    {@const logoUrl = getArtwork(currentDownload, 'logo')}
    {@const bannerUrl = getArtwork(currentDownload, 'banner', currentDownload.coverImage)}

    <div class="relative z-10 w-full bg-panel border-b border-white/[0.06] overflow-hidden flex flex-col md:flex-row items-stretch min-h-[175px]">
      {#if currentIsGame}
        <button
          data-surface="dark"
          data-nav-item
          type="button"
          onclick={() => handleOpenGame(currentDownload)}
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
      {:else}
        <div
          data-surface="dark"
          class="relative w-full md:w-[400px] lg:w-[460px] shrink-0 h-[175px] overflow-hidden bg-canvas text-left"
        >
          {#if bannerUrl && !imageLoadFailed[bannerUrl]}
            <img
              src={bannerUrl}
              alt={currentDownload.gameTitle}
              referrerpolicy="no-referrer"
              class="w-full h-full object-cover brightness-90"
              onerror={() => {
                imageLoadFailed[bannerUrl] = true;
              }}
            />
          {:else}
            <div class="w-full h-full flex items-center justify-center text-[#64748b]">
              <CurrentIcon size={40} />
            </div>
          {/if}
          <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/30 to-transparent"></div>
          <div class="absolute top-0 bottom-0 right-0 w-16 bg-gradient-to-r from-transparent to-panel hidden md:block"></div>
          <div class="absolute bottom-3.5 left-5 right-5 flex items-end z-20">
            <span class="text-lg sm:text-xl font-black text-white uppercase tracking-wider line-clamp-2">
              {currentDownload.gameTitle}
            </span>
          </div>
        </div>
      {/if}

      <!-- Live Telemetry Graph -->
      <div class="absolute bottom-0 left-[260px] sm:left-[300px] md:left-[340px] right-[400px] sm:right-[440px] md:right-[480px] h-[100px] z-10 pointer-events-none overflow-hidden hidden sm:flex items-end">
        <BigPictureSpeedChart {speedHistory} {diskHistory} {peakSpeedBytes} />
      </div>

      <!-- Middle Tactical Controls -->
      <div class="hidden md:flex flex-col justify-center py-4 px-3 relative z-20 shrink-0 space-y-2">
        {#if currentIsGame}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-10 h-10 rounded-none bg-white/[0.08] hover:bg-white/[0.14] flex items-center justify-center text-[#94a3b8] hover:text-white transition-colors cursor-pointer"
            onclick={() => handleOpenGame(currentDownload)}
            title="Страница игры"
          >
            <GameController class="w-4 h-4" />
          </button>
        {/if}
        {#if currentDownload.localPath}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="w-10 h-10 rounded-none bg-white/[0.08] hover:bg-white/[0.14] flex items-center justify-center text-[#94a3b8] hover:text-white transition-colors cursor-pointer"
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
          data-nav-row
          type="button"
          class="w-10 h-10 rounded-none bg-white/[0.08] hover:bg-rose-500/20 flex items-center justify-center text-[#94a3b8] hover:text-rose-400 transition-colors cursor-pointer"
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
      <div class="flex-1 min-w-0 md:max-w-[480px] ml-auto flex flex-col justify-between px-5 sm:px-7 py-4 bg-[#0d1117] relative z-20 border-t md:border-t-0 md:border-l border-white/[0.06]">
        <div class="flex flex-col items-start min-w-0">
          <div class="flex items-center gap-5 text-xs font-mono tabular-nums">
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold uppercase tracking-wider text-accent">
                <ChartBar size={12} weight="bold" />
                <span>Сеть</span>
              </div>
              <span class="text-sm font-mono font-bold text-white">{formatSpeedRu(totalSpeedBytes)}</span>
            </div>
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold uppercase tracking-wider text-[#94a3b8]">
                <ChartLineUp size={12} weight="bold" />
                <span>Пик</span>
              </div>
              <span class="text-sm font-mono font-bold text-white">{formatSpeedRu(peakSpeedBytes)}</span>
            </div>
            <div class="flex flex-col">
              <div class="flex items-center gap-1 text-[10px] font-sans font-semibold uppercase tracking-wider text-emerald-400">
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
            <div class="text-[11px] font-sans text-[#8e95a2] mt-1.5 flex items-center gap-1.5">
              <HardDrive class="w-3.5 h-3.5 text-[#8e95a2]" />
              <span>Свободно: <strong class="text-white font-mono font-medium tabular-nums">{diskSpace.freeGB}</strong></span>
            </div>
          {/if}
        </div>

        <div class="space-y-2 my-2">
          <div class="flex items-center justify-between text-xs font-mono tabular-nums">
            <span class="text-white font-bold">{percent}%</span>
            <div class="flex items-center gap-1.5 text-xs font-mono text-[#cbd5e1]">
              <span>{formatBytesRu(currentDownload.downloadedBytes)} / {formatBytesRu(currentDownload.totalBytes)}</span>
              <Download class="w-3.5 h-3.5 text-[#8e95a2]" />
            </div>
          </div>
          <div class="h-1 w-full bg-white/[0.10] rounded-none overflow-hidden">
            <div
              class="h-full transition-all duration-300 {isExtracting ? 'bg-emerald-400' : 'bg-accent'} {isExtracting && (currentDownload.progressPercent || 0) <= 0 ? 'animate-pulse w-full' : ''}"
              style={isExtracting && (currentDownload.progressPercent || 0) <= 0 ? undefined : `width: ${percent}%`}
            ></div>
          </div>
          {#if currentDownload.currentFile || (currentDownload.totalFiles && currentDownload.totalFiles > 0)}
            <div class="flex items-center justify-between gap-2 text-[11px] font-mono text-[#8e95a2] truncate">
              <span class="truncate">{currentDownload.currentFile || 'Подготовка файлов'}</span>
              {#if currentDownload.totalFiles && currentDownload.totalFiles > 0}
                <span class="shrink-0 tabular-nums">{currentDownload.fileIndex || 1} / {currentDownload.totalFiles}</span>
              {/if}
            </div>
          {/if}
        </div>

        <div class="flex items-center justify-between gap-3 pt-1 min-w-0">
          <span class="text-xs font-mono truncate tabular-nums {isExtracting ? 'text-emerald-400' : 'text-[#94a3b8]'}">
            {#if isPaused}Пауза{:else if isExtracting}{currentDownload.etaSeconds > 0 ? `Распаковка · ${formatEta(currentDownload.etaSeconds)}` : 'Распаковка архива...'}{:else if isDownloading}{currentDownload.etaSeconds > 0 ? `Осталось ${formatEta(currentDownload.etaSeconds)}` : 'Загрузка...'}{:else if isScanning}Проверка файлов...{:else if isFailed}<span class="text-rose-400">Ошибка: {currentDownload.errorMessage || 'Сбой'}</span>{:else}В очереди{/if}
          </span>

          {#if isExtracting}
            <div
              class="w-11 h-11 bg-white/[0.06] text-emerald-400 flex items-center justify-center rounded-none shrink-0"
              title="Распаковка архива"
            >
              <RefreshCw class="w-5 h-5 animate-spin" />
            </div>
          {:else}
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="w-11 h-11 bg-accent hover:bg-accent-hover text-accent-fg flex items-center justify-center rounded-none transition-colors cursor-pointer shrink-0"
              onclick={() => {
                sound.playSelect();
                if (isDownloading || isScanning) onPause(currentDownload.downloadId);
                else onResume(currentDownload.downloadId);
              }}
              title={isDownloading || isScanning ? 'Пауза' : 'Продолжить'}
            >
              {#if isDownloading || isScanning}
                <Pause class="w-5 h-5 fill-current" />
              {:else}
                <Play class="w-5 h-5 fill-current ml-0.5" />
              {/if}
            </button>
          {/if}
        </div>
      </div>
    </div>
  {:else}
    <div class="relative z-10 w-full bg-[#0d1117] border-b border-white/[0.06] px-8 py-7 flex flex-col sm:flex-row items-center justify-between gap-6">
      <div class="space-y-1 text-center sm:text-left">
        <h2 class="text-lg font-bold text-white">Очередь пуста</h2>
        {#if diskSpace}
          <p class="text-xs text-[#94a3b8]">
            Свободно на диске: <span class="text-white font-mono font-semibold tabular-nums">{diskSpace.freeGB}</span>
          </p>
        {/if}
      </div>
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-5 h-9 rounded-none bg-white/[0.10] hover:bg-white/[0.16] text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2"
        onclick={() => {
          sound.playSelect();
          onGoToCatalog();
        }}
      >
        <span>Открыть библиотеку</span>
        <ArrowRight class="w-3.5 h-3.5" />
      </button>
    </div>
  {/if}

  <!-- Lower Queued & Completed History -->
  <div class="relative z-10 w-full flex-1 flex flex-col px-6 sm:px-10 lg:px-12 py-6 space-y-8 pb-20">
    <div class="flex items-center justify-between flex-wrap gap-4 border-b border-white/[0.06] pb-3.5">
      <div class="flex items-center gap-3 text-xs text-[#94a3b8]">
        <span>В очереди: <strong class="text-white font-mono font-semibold tabular-nums">{safeActiveDownloads.length}</strong></span>
        <span>•</span>
        <span>В архиве: <strong class="text-white font-mono font-semibold tabular-nums">{safeDownloadHistory.length}</strong></span>
      </div>

      <div data-nav-orientation="horizontal" class="flex items-center gap-2">
        {#if downloadingCount > 0}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-3.5 h-8 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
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
            data-nav-row
            type="button"
            class="px-3.5 h-8 rounded-none bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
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
            data-nav-row
            type="button"
            class="px-3.5 h-8 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-[#94a3b8] hover:text-rose-300 text-xs font-medium flex items-center gap-2 cursor-pointer transition-colors"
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
      <section class="space-y-2">
        <div class="flex items-center gap-3 pb-1">
          <span class="text-[11px] font-semibold uppercase text-[#8e95a2] tracking-wider whitespace-nowrap">Далее ({queuedDownloads.length})</span>
          <div class="flex-1 h-px bg-white/[0.06]"></div>
        </div>

        <div bind:this={queueListEl} class="relative w-full" style="height: {queueVirtual.totalHeight}px;">
          <div style="transform: translateY({queueVirtual.offsetY}px); will-change: transform;">
          {#each visibleQueued as qItem, idx (qItem.downloadId)}
            {@const absIdx = queueVirtual.startIndex + idx}
            {@const qCover = getArtwork(qItem, 'cover', qItem.coverImage)}
            {@const qIsGame = isGameDownload(qItem, catalogIndex)}
            {@const QIcon = categoryIcon(getDownloadCategory(qItem))}
            <div class="w-full h-[73px] border-b border-white/[0.06] px-2 flex items-center justify-between gap-4 hover:bg-white/[0.03] transition-colors">
              {#if qIsGame}
                <div
                  role="button"
                  tabindex="0"
                  class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/title"
                  onclick={() => handleOpenGame(qItem)}
                  onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(qItem)}
                >
                  <span class="text-xs font-mono text-[#8e95a2] w-6 text-center font-semibold tabular-nums">#{absIdx + 1}</span>
                  <div class="w-24 h-12 rounded-none bg-[#11141c] overflow-hidden flex-shrink-0">
                    {#if qCover && !imageLoadFailed[qCover]}
                      <img
                        src={qCover}
                        alt=""
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[qCover] = true;
                          resolveMissingCover(qItem.gameTitle, qItem.gameId);
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-[#8e95a2]">
                        <GameController size={18} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0">
                    <h4 class="text-sm font-semibold text-white group-hover/title:text-accent transition-colors truncate">{qItem.gameTitle}</h4>
                    <span class="text-[11px] font-mono text-[#8e95a2] block mt-0.5 tabular-nums">{formatBytesRu(qItem.totalBytes)}</span>
                  </div>
                </div>
              {:else}
                <div class="flex items-center gap-3.5 min-w-0 flex-1">
                  <span class="text-xs font-mono text-[#8e95a2] w-6 text-center font-semibold tabular-nums">#{absIdx + 1}</span>
                  <div class="w-24 h-12 rounded-none bg-[#11141c] overflow-hidden flex-shrink-0">
                    {#if qCover && !imageLoadFailed[qCover]}
                      <img
                        src={qCover}
                        alt=""
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[qCover] = true;
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-[#8e95a2]">
                        <QIcon size={18} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0">
                    <h4 class="text-sm font-semibold text-white truncate">{qItem.gameTitle}</h4>
                    <span class="text-[11px] font-mono text-[#8e95a2] block mt-0.5 tabular-nums">{formatBytesRu(qItem.totalBytes)}</span>
                  </div>
                </div>
              {/if}

              <div class="flex items-center gap-2 flex-shrink-0">
                {#if !qIsGame && qItem.localPath}
                  <button
                    data-nav-item
                    data-nav-row
                    type="button"
                    class="h-8 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-[#cbd5e1] text-xs font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
                    onclick={() => {
                      sound.playSelect();
                      onOpenFolder(qItem.localPath);
                    }}
                  >
                    <FolderOpen class="w-3.5 h-3.5" />
                    <span>Папка</span>
                  </button>
                {/if}
                <button
                  data-nav-item
                  data-nav-row
                  data-vrow-list="queue"
                  data-vrow-index={absIdx}
                  type="button"
                  class="h-8 px-3 rounded-none bg-white/[0.08] hover:bg-accent hover:text-accent-fg text-white flex items-center gap-1.5 text-xs font-semibold cursor-pointer transition-colors"
                  onclick={() => {
                    sound.playSelect();
                    onResume(qItem.downloadId);
                  }}
                >
                  <Play class="w-3.5 h-3.5 fill-current" />
                  <span>Старт</span>
                </button>
                <button
                  data-nav-item
                  data-nav-row
                  type="button"
                  class="w-8 h-8 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-[#94a3b8] hover:text-rose-400 flex items-center justify-center cursor-pointer transition-colors"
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
        </div>
      </section>
    {/if}

    <section class="space-y-2">
      <div class="flex items-center gap-3 pb-1">
        <span class="text-[11px] font-semibold uppercase text-[#8e95a2] tracking-wider whitespace-nowrap">
          Завершено ({safeDownloadHistory.length})
        </span>
        <div class="flex-1 h-px bg-white/[0.06]"></div>
        {#if safeDownloadHistory.length > 1}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="h-7 bg-white/[0.06] hover:bg-white/[0.12] {historySourceFilter !== 'all' ? 'text-white bg-white/[0.12]' : 'text-[#94a3b8]'} text-xs px-3 rounded-none cursor-pointer transition-colors"
            onclick={cycleHistorySource}
          >
            {#if historySourceFilter === 'all'}Все источники{:else if historySourceFilter === 'ddl'}DDL{:else if historySourceFilter === 'torrent'}Торрент{:else}FTP{/if}
          </button>
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="h-7 bg-white/[0.06] hover:bg-white/[0.12] text-[#94a3b8] hover:text-white text-xs px-3 rounded-none cursor-pointer transition-colors"
            onclick={cycleHistorySort}
            title="Сортировка [{getGlyphLabel('action_y', inputStore.activeInputKind)}]"
          >
            {#if historySort === 'date_desc'}Сначала новые{:else if historySort === 'date_asc'}Сначала старые{:else if historySort === 'name'}По названию{:else}По размеру{/if}
          </button>
        {/if}
      </div>

      {#if safeDownloadHistory.length === 0}
        <p class="text-xs text-[#8e95a2] py-2">История пуста</p>
      {:else}
        <div bind:this={historyListEl} class="relative w-full" style="height: {historyVirtual.totalHeight}px;">
          <div style="transform: translateY({historyVirtual.offsetY}px); will-change: transform;">
          {#each visibleHistory as record, idx (record.id)}
            {@const absIdx = historyVirtual.startIndex + idx}
            {@const rCover = getArtwork(record, 'cover')}
            {@const rIsGame = isGameDownload(record, catalogIndex)}
            {@const RIcon = categoryIcon(getDownloadCategory(record))}
            <div class="w-full h-[73px] border-b border-white/[0.06] px-2 flex items-center justify-between gap-4 hover:bg-white/[0.03] transition-colors">
              {#if rIsGame}
                <div
                  role="button"
                  tabindex="0"
                  class="flex items-center gap-3.5 min-w-0 flex-1 cursor-pointer group/hist"
                  onclick={() => handleOpenGame(record)}
                  onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && handleOpenGame(record)}
                >
                  <div class="w-24 h-12 rounded-none bg-[#11141c] overflow-hidden flex-shrink-0">
                    {#if rCover && !imageLoadFailed[rCover]}
                      <img
                        src={rCover}
                        alt=""
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[rCover] = true;
                          resolveMissingCover(record.gameTitle, record.gameId);
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-[#8e95a2]">
                        <GameController size={18} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0">
                    <h4 class="text-sm font-semibold text-white group-hover/hist:text-accent transition-colors truncate">{record.gameTitle}</h4>
                    <span class="text-[11px] font-mono text-[#8e95a2] block mt-0.5 tabular-nums">
                      {formatBytesRu(record.downloadedBytes || record.totalBytes)}
                    </span>
                  </div>
                </div>
              {:else}
                <div class="flex items-center gap-3.5 min-w-0 flex-1">
                  <div class="w-24 h-12 rounded-none bg-[#11141c] overflow-hidden flex-shrink-0">
                    {#if rCover && !imageLoadFailed[rCover]}
                      <img
                        src={rCover}
                        alt=""
                        class="w-full h-full object-cover"
                        onerror={() => {
                          imageLoadFailed[rCover] = true;
                        }}
                      />
                    {:else}
                      <div class="w-full h-full flex items-center justify-center text-[#8e95a2]">
                        <RIcon size={18} />
                      </div>
                    {/if}
                  </div>
                  <div class="min-w-0">
                    <h4 class="text-sm font-semibold text-white truncate">{record.gameTitle}</h4>
                    <span class="text-[11px] font-mono text-[#8e95a2] block mt-0.5 tabular-nums">
                      {formatBytesRu(record.downloadedBytes || record.totalBytes)}
                    </span>
                  </div>
                </div>
              {/if}

              <div class="text-[11px] font-mono text-[#8e95a2] hidden sm:block whitespace-nowrap tabular-nums">
                {formatDownloadDate(record.updatedAt)}
              </div>

              <div class="flex items-center gap-2 flex-shrink-0">
                {#if record.status === 'completed'}
                  {#if isLinux && installerMap[record.id]}
                    <button
                      data-nav-item
                      data-nav-row
                      type="button"
                      class="bg-emerald-500 hover:bg-emerald-400 text-[#07080a] font-semibold text-xs px-3 h-8 rounded-none flex items-center gap-1.5 cursor-pointer transition-colors"
                      onclick={() => handleLaunchInstaller(installerMap[record.id], record.id)}
                    >
                      <Play class="w-3.5 h-3.5 fill-current" />
                      <span>{installingId === record.id ? 'Запуск...' : 'Установить'}</span>
                    </button>
                  {/if}

                  {#if record.localPath}
                    <button
                      data-nav-item
                      data-nav-row
                      type="button"
                      class="bg-white/[0.06] hover:bg-white/[0.12] text-[#cbd5e1] text-xs font-medium px-3 h-8 rounded-none flex items-center gap-1.5 transition-colors cursor-pointer"
                      onclick={() => {
                        sound.playSelect();
                        onOpenFolder(record.localPath);
                      }}
                    >
                      <FolderOpen class="w-3.5 h-3.5" />
                      <span>Папка</span>
                    </button>
                  {/if}
                {:else}
                  {#if !rIsGame && record.localPath}
                    <button
                      data-nav-item
                      data-nav-row
                      type="button"
                      class="bg-white/[0.06] hover:bg-white/[0.12] text-[#cbd5e1] text-xs font-medium px-3 h-8 rounded-none flex items-center gap-1.5 transition-colors cursor-pointer"
                      onclick={() => {
                        sound.playSelect();
                        onOpenFolder(record.localPath);
                      }}
                    >
                      <FolderOpen class="w-3.5 h-3.5" />
                      <span>Папка</span>
                    </button>
                  {/if}
                  <button
                    data-nav-item
                    data-nav-row
                    type="button"
                    class="bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold px-3 h-8 rounded-none flex items-center gap-1.5 cursor-pointer transition-colors"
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
                  data-nav-row
                  data-vrow-list="history"
                  data-vrow-index={absIdx}
                  type="button"
                  class="w-8 h-8 text-[#8e95a2] hover:text-rose-400 transition-colors cursor-pointer rounded-none hover:bg-white/[0.06] flex items-center justify-center"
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
        </div>
      {/if}
    </section>
  </div>
</div>
