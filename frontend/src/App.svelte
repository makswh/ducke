<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { createLazyView } from './lib/utils/lazyComponent.svelte';
  import TitleBar from './lib/components/TitleBar.svelte';
  import NavRail from './lib/components/NavRail.svelte';
  import MasterDetailCatalog from './lib/components/MasterDetailCatalog.svelte';
  import StorefrontView from './lib/components/StorefrontView.svelte';
  import GamepadHUD from './lib/components/GamepadHUD.svelte';
  import StatusBar from './lib/components/StatusBar.svelte';
  import { gamepad } from './lib/navigation/gamepad';
  import { downloadsStore } from './lib/stores/downloads.svelte';
  import { catalogStore } from './lib/stores/catalog.svelte';
  import { communityStore } from './lib/stores/community.svelte';
  import { settingsStore } from './lib/stores/settings.svelte';
  import { themeStore } from './lib/stores/theme.svelte';
  import { unlockNotificationAudio } from './lib/utils/notifySound';
  import { onUIEvent } from './lib/utils/uiBus';
  import ErrorBoundary from './lib/components/ErrorBoundary.svelte';

  // Lazily loaded heavy views and modals (keeps Desktop startup fast and lean)
  const lazyBigPicture = createLazyView(() => import('./lib/components/bigpicture/BigPictureShell.svelte'));
  const lazyCommunity = createLazyView(() => import('./lib/components/community/CommunityView.svelte'));
  const lazySettings = createLazyView(() => import('./lib/components/SettingsView.svelte'));
  const lazyDownloads = createLazyView(() => import('./lib/components/DownloadsView.svelte'));
  const lazyCollections = createLazyView(() => import('./lib/components/CollectionsView.svelte'));
  const lazyFavorites = createLazyView(() => import('./lib/components/FavoritesView.svelte'));
  const lazyWelcomeWizard = createLazyView(() => import('./lib/components/WelcomeWizardView.svelte'));
  const lazyUpdateModal = createLazyView(() => import('./lib/components/UpdateModal.svelte'));
  const lazyShortcutsHelp = createLazyView(() => import('./lib/components/ShortcutsHelpModal.svelte'));

  import {
    GetCatalog, GetGameDetails, GetSettings, SaveSettings, ImportFileZillaXML, TestConnection, SelectDirectory, OpenLocalFolder, TriggerSteamOSKeyboard, GetTorrentCatalog, GetTorrentCatalogChunk, GetTorrentCatalogCount, GetTorrentSources, AddTorrentSource, RemoveTorrentSource, ToggleTorrentSource, SyncTorrentSourcesDetailed, GetFavorites, LogMessage, CheckForUpdates, ExportLogs, GetAppInfo, UpdateSpeedLimit, QuitApp, StartAutoUpdate, GetUpdateStatus, LaunchGame, UpdateDownloadPath, ImportFileZillaFile, OpenConfigFolder } from '../bindings/gamevault/app';
  import { UpdateSteamAppID, GetMetadataProgress, ClearMetadataCache } from '../bindings/gamevault/steamapi';
  import { StartDownload, PauseDownload, ResumeDownload, CancelDownload, GetDownloads, GetDownloadHistory, StartTorrentDownload } from '../bindings/gamevault/downloadsapi';

  import { EventsOn, Quit, WindowFullscreen, WindowUnfullscreen, WindowIsFullscreen } from './lib/wails/runtime';

  // Application State (Svelte 5 Runes)
  let displayMode = $state<'desktop' | 'bigpicture'>('desktop');
  let activeTab = $state<'home' | 'library' | 'storefront' | 'catalog' | 'torrents' | 'collections' | 'favorites' | 'community' | 'downloads' | 'settings'>('storefront');

  $effect(() => {
    communityStore.isViewVisible = activeTab === 'community';
  });

  $effect(() => {
    if (displayMode === 'bigpicture') {
      void lazyBigPicture.load();
    } else if (activeTab === 'community') {
      void lazyCommunity.load();
    } else if (activeTab === 'settings') {
      void lazySettings.load();
    } else if (activeTab === 'downloads') {
      void lazyDownloads.load();
    } else if (activeTab === 'collections') {
      void lazyCollections.load();
    } else if (activeTab === 'favorites') {
      void lazyFavorites.load();
    }
  });

  $effect(() => {
    if (isWelcomeWizardOpen || (!hasFtpServers && !hasTorrentSources && activeTab === 'storefront' && !hasDismissedWizard)) {
      void lazyWelcomeWizard.load();
    }
    if (isUpdateModalOpen) {
      void lazyUpdateModal.load();
    }
    if (isShortcutsHelpOpen) {
      void lazyShortcutsHelp.load();
    }
  });

  $effect(() => {
    if (settings?.community) {
      communityStore.applyNotificationSettings(settings.community);
    }
  });

  $effect(() => {
    if (settings) {
      themeStore.syncFromSettings(settings);
    }
  });

  async function handleQuickToggleTheme() {
    const nextTheme = themeStore.resolvedTheme === 'light' ? 'dark' : 'light';
    themeStore.apply(nextTheme);
    if (settings) {
      const updated = { ...settings, theme: nextTheme };
      try {
        await settingsStore.save(updated);
      } catch (e: any) {
        showToast('Ошибка сохранения темы: ' + (e?.message || e));
      }
    }
  }

  function switchToBigPicture() {
    enteredWindowFullscreenForMedia = false;
    if (document.fullscreenElement) {
      document.exitFullscreen?.().catch(() => {});
    }
    displayMode = 'bigpicture';
    if (activeTab === 'catalog' || activeTab === 'torrents' || activeTab === 'favorites') {
      activeTab = 'library';
    } else if (activeTab !== 'downloads' && activeTab !== 'settings' && activeTab !== 'community') {
      activeTab = 'home';
    }
    try {
      WindowFullscreen();
    } catch (e) {
      console.warn('Failed to enter fullscreen:', e);
    }
  }

  function switchToDesktop() {
    enteredWindowFullscreenForMedia = false;
    if (document.fullscreenElement) {
      document.exitFullscreen?.().catch(() => {});
    }
    displayMode = 'desktop';
    if (activeTab === 'home' || activeTab === 'library') {
      activeTab = hasFtpServers ? 'catalog' : (hasTorrentSources ? 'torrents' : 'settings');
    }
    try {
      WindowUnfullscreen();
    } catch (e) {
      console.warn('Failed to exit fullscreen:', e);
    }
  }
  let searchQuery = $state<string>('');
  let games = $derived(catalogStore.ftpGames);
  let torrentGames = $derived(catalogStore.torrentGames);
  let activeDownloads = $derived(downloadsStore.activeDownloads);
  let downloadHistory = $derived(downloadsStore.downloadHistory);
  let settings = $derived(settingsStore.data);
  let isRefreshing = $state<boolean>(false);
  let isCatalogLoading = $derived(catalogStore.isFtpLoading);
  let isTorrentsLoading = $derived(catalogStore.isTorrentsLoading);
  let catalogStatusText = $derived(catalogStore.catalogStatusText);
  let isGamepadConnected = $state<boolean>(false);
  let toastMessage = $state<string>('');
  let activeSettingsSubTab = $state<string>('storage');
  let activeFavoritesTab = $state<string>('all');
  let hasFavorites = $state<boolean>(false);

  async function refreshHasFavorites() {
    try {
      const favs = await GetFavorites();
      hasFavorites = Array.isArray(favs) && favs.length > 0;
      if (!hasFavorites && activeTab === 'favorites') {
        activeTab = 'storefront';
      }
    } catch {}
  }
  let isShortcutsHelpOpen = $state<boolean>(false);
  let isWelcomeWizardOpen = $state<boolean>(false);
  let hasDismissedWizard = $state<boolean>(false);
  let appVersion = $state<string>(typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '');
  let availableUpdateVersion = $state<string>('');
  let isUpdateModalOpen = $state<boolean>(false);
  let updateModalInfo = $state<any>(null);
  let updateModalStatus = $state<'available' | 'downloading' | 'applying' | 'error'>('available');
  let updateModalProgress = $state<any>(null);
  let updateModalError = $state<string>('');
  let dismissedUpdateVersion = $state<string>('');
  let metadataProgress = $state<{
    isSyncing: boolean;
    isPaused?: boolean;
    current: number;
    total: number;
    currentGame?: string;
    speedPerMin?: number;
    etaSeconds?: number;
  }>({
    isSyncing: false,
    isPaused: false,
    current: 0,
    total: 0,
    currentGame: '',
    speedPerMin: 0,
    etaSeconds: 0
  });

  // Batch buffer for real-time metadata/review/icon updates to prevent constant 10k array recreation
  const pendingEnrichments = new Map<number | string, any>();
  const pendingReviews = new Map<number | string, any>();
  const pendingIcons = new Map<number | string, string>();
  let batchFlushTimer: any = null;

  function flushBatchedGameUpdates() {
    batchFlushTimer = null;
    if (isTorrentsLoading) {
      // Defer flush until initial torrent catalog load finishes
      scheduleBatchFlush();
      return;
    }
    if (pendingEnrichments.size === 0 && pendingReviews.size === 0 && pendingIcons.size === 0) return;

    const enrichments = new Map(pendingEnrichments);
    const reviews = new Map(pendingReviews);
    const icons = new Map(pendingIcons);
    pendingEnrichments.clear();
    pendingReviews.clear();
    pendingIcons.clear();

    catalogStore.applyMetadataUpdates(enrichments, reviews, icons);
  }

  function scheduleBatchFlush() {
    if (!batchFlushTimer) {
      batchFlushTimer = setTimeout(flushBatchedGameUpdates, 1000);
    }
  }

  let isInitialLoadComplete = $state(false);

  let hasFtpServers = $derived(settingsStore.hasFtpServers);

  let hasTorrentSources = $derived.by(() => {
    if (settings && Array.isArray(settings.torrentSources)) {
      return settingsStore.hasTorrentSources;
    }
    return catalogStore.torrentTotalCount > 0 || (Array.isArray(torrentGames) && torrentGames.length > 0);
  });

  let statusGamesCount = $derived.by(() => {
    const torrentsCount = catalogStore.torrentTotalCount > 0 ? catalogStore.torrentTotalCount : torrentGames.length;
    const ftpCount = hasFtpServers ? (catalogStore.ftpTotalCount > 0 ? catalogStore.ftpTotalCount : games.length) : 0;
    return torrentsCount + ftpCount;
  });

  let activeDownloadProgress = $derived.by(() => {
    const list = activeDownloads || [];
    const downloading = list.find(
      (d) => d && (d.status === 'downloading' || d.status === 'scanning' || d.status === 'extracting')
    );
    if (downloading) {
      return {
        isDownloading: true,
        percent: Math.round(downloading.progressPercent || 0),
        title: downloading.gameTitle || '',
        speed: downloading.speedDisplay || ''
      };
    }
    const queued = list.find((d) => d && d.status === 'queued');
    if (queued) {
      return {
        isDownloading: true,
        percent: Math.round(queued.progressPercent || 0),
        title: queued.gameTitle || '',
        speed: 'В очереди...'
      };
    }
    return { isDownloading: false, percent: 0, title: '', speed: '' };
  });

  $effect(() => {
    if (!isInitialLoadComplete || isTorrentsLoading || isCatalogLoading) return;
    if (!hasFtpServers && activeTab === 'catalog') {
      activeTab = hasTorrentSources ? 'torrents' : 'settings';
    }
    if (!hasTorrentSources && activeTab === 'torrents') {
      activeTab = hasFtpServers ? 'catalog' : 'settings';
    }
  });

  $effect(() => {
    if (activeTab !== 'storefront' && isWelcomeWizardOpen) {
      isWelcomeWizardOpen = false;
    }
  });

  function showToast(msg: string) {
    toastMessage = msg;
    setTimeout(() => {
      if (toastMessage === msg) toastMessage = '';
    }, 3000);
  }

  function logApp(level: 'INFO' | 'WARN' | 'ERROR' | 'DEBUG', message: string) {
    const prefix = `[Frontend] ${message}`;
    if (level === 'ERROR') {
      console.error(prefix);
    } else if (level === 'WARN') {
      console.warn(prefix);
    } else {
      console.log(prefix);
    }
    try {
      if (typeof LogMessage === 'function') {
        LogMessage(level, 'Frontend', message);
      }
    } catch {}
  }

  function withTimeout<T>(promise: Promise<T>, timeoutMs: number, fallbackValue: T, operationName: string): Promise<T> {
    return new Promise<T>((resolve) => {
      let settled = false;
      const timer = setTimeout(() => {
        if (!settled) {
          settled = true;
          logApp('WARN', `${operationName} timed out after ${timeoutMs}ms, using fallback`);
          resolve(fallbackValue);
        }
      }, timeoutMs);

      promise
        .then((val) => {
          if (!settled) {
            settled = true;
            clearTimeout(timer);
            resolve(val);
          }
        })
        .catch((err) => {
          if (!settled) {
            settled = true;
            clearTimeout(timer);
            logApp('ERROR', `${operationName} failed: ${err?.message || err}`);
            resolve(fallbackValue);
          }
        });
    });
  }

  function handleLoadTorrentCatalog(forceRefresh: boolean = false) {
    return catalogStore.loadTorrentCatalog(forceRefresh);
  }

  async function ensureWailsReady(timeoutMs = 4000): Promise<boolean> {
    const start = Date.now();
    while (Date.now() - start < timeoutMs) {
      if (typeof GetSettings === 'function') {
        try {
          // Verify Wails v3 HTTP/IPC transport responds cleanly
          return true;
        } catch {}
      }
      await new Promise((r) => setTimeout(r, 25));
    }
    return false;
  }

  async function loadInitialData() {
    const startInit = Date.now();
    logApp('INFO', 'Starting loadInitialData');
    try {
      const wailsReady = await ensureWailsReady();
      logApp('INFO', `Wails bridge ready: ${wailsReady} (took ${Date.now() - startInit}ms)`);

      // Retry fetching settings with backoff to ensure IPC bridge is fully initialized
      let fetchedSettings: any = null;
      for (let attempt = 0; attempt < 5; attempt++) {
        try {
          fetchedSettings = await withTimeout(GetSettings(), 10000, null, `GetSettings(attempt ${attempt + 1})`);
          if (fetchedSettings) break;
        } catch (err: any) {
          logApp('WARN', `GetSettings attempt ${attempt + 1} failed: ${err?.message || err}`);
          await new Promise((r) => setTimeout(r, 100 * (attempt + 1)));
        }
      }

      // 1. Fetch torrent sources, app info and initialize downloadsStore
      const [_, fetchedSources, appInfo] = await Promise.all([
        downloadsStore.refresh(),
        withTimeout(GetTorrentSources(), 15000, [], 'GetTorrentSources'),
        withTimeout(GetAppInfo(), 5000, null as any, 'GetAppInfo')
      ]);
      if (appInfo?.version) {
        appVersion = String(appInfo.version).replace(/^v/i, '');
      }

      if (fetchedSettings) {
        if ((!fetchedSettings.torrentSources || fetchedSettings.torrentSources.length === 0) && Array.isArray(fetchedSources) && fetchedSources.length > 0) {
          fetchedSettings.torrentSources = fetchedSources;
        }
        settingsStore.setData(fetchedSettings);
      } else if (Array.isArray(fetchedSources) && fetchedSources.length > 0) {
        settingsStore.setData({ torrentSources: fetchedSources, savedServers: [] } as any);
      }

      logApp('INFO', `Downloads count: ${downloadsStore.activeDownloads.length}, History count: ${downloadsStore.downloadHistory.length}, Torrent sources: ${settings?.torrentSources?.length || 0}`);

      if (settings && settings.steamDeckMode) {
        switchToBigPicture();
      }

      // Automatically select initial active tab based on configured sources
      const ftpAvailable = (settings?.savedServers || []).some((s: any) => s && s.host && s.host.trim() !== '') ||
        !!(settings?.activeServer && settings.activeServer.host && settings.activeServer.host.trim() !== '');
      const torrentAvailable = (settings?.torrentSources || []).some((s: any) => s && s.enabled) ||
        (Array.isArray(fetchedSources) && fetchedSources.some((s: any) => s && s.enabled));

      if (!ftpAvailable && !torrentAvailable) {
        isWelcomeWizardOpen = true;
        activeTab = 'storefront';
      } else {
        activeTab = 'storefront';
      }
      logApp('INFO', `Initial tab determined: "${activeTab}" (ftpAvailable=${ftpAvailable}, torrentAvailable=${torrentAvailable})`);

      // 2. Fetch game catalog and torrent catalog concurrently and independently
      if (ftpAvailable) {
        catalogStore.loadFtpCatalog(false);
      }

      // Load torrent catalog via streaming/chunked loader and await first chunk display
      await catalogStore.loadTorrentCatalog(false);
    } catch (e: any) {
      logApp('ERROR', `loadInitialData uncaught exception: ${e?.message || e}`);
    } finally {
      isInitialLoadComplete = true;
      logApp('INFO', `loadInitialData completed (total ${Date.now() - startInit}ms)`);
    }
  }

  async function handleRefreshCatalog() {
    if (isRefreshing) return;
    isRefreshing = true;
    try {
      if (activeTab === 'torrents') {
        const report = await SyncTorrentSourcesDetailed(false);
        if (report && report.totalSources > 0 && report.failed === report.totalSources) {
          showToast(`Ошибка обновления источников (${report.failed}/${report.totalSources})`);
        } else if (report && report.dataChanged) {
          // Backend emits torrents:updated which reloads the catalog once via debounce
          if (report.failed > 0) {
            showToast(`Каталог обновлён (ошибок: ${report.failed})`);
          } else {
            showToast('Каталог торрентов обновлён');
          }
        } else if (report && report.failed > 0) {
          showToast(`Часть источников недоступна (ошибок: ${report.failed})`);
        } else {
          showToast('Каталог торрентов актуален');
        }
      } else {
        await catalogStore.loadFtpCatalog(true);
        showToast('Каталог обновлен');
      }
    } catch (e: any) {
      showToast('Ошибка обновления: ' + (e?.message || e));
    } finally {
      isRefreshing = false;
    }
  }

  async function handleStartDownload(gameId: number, targetPath: string) {
    try {
      await downloadsStore.start(gameId, targetPath);
      activeTab = 'downloads';
      showToast('Загрузка добавлена в очередь');
    } catch (e: any) {
      showToast('Не удалось начать загрузку: ' + (e?.message || e));
    }
  }

  async function handlePauseDownload(id: string) {
    try {
      await downloadsStore.pause(id);
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleResumeDownload(id: string) {
    try {
      await downloadsStore.resume(id);
      showToast('Загрузка возобновлена');
    } catch (e: any) {
      showToast('Ошибка возобновления: ' + (e?.message || e));
    }
  }

  async function handleCancelDownload(id: string) {
    try {
      await downloadsStore.cancel(id);
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleOpenFolder(folderPath: string) {
    try {
      await OpenLocalFolder(folderPath);
    } catch (e: any) {
      showToast('Не удалось открыть папку: ' + (e?.message || e));
    }
  }

  async function handlePauseAll() {
    try {
      await downloadsStore.pauseAll();
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleResumeAll() {
    try {
      await downloadsStore.resumeAll();
      showToast('Все загрузки возобновлены');
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleClearCompleted() {
    try {
      await downloadsStore.clearCompleted();
      showToast('Завершенные загрузки очищены');
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleDeleteRecord(id: string, removeFiles: boolean = false) {
    try {
      await downloadsStore.deleteRecord(id, removeFiles);
    } catch (e: any) {
      console.error(e);
    }
  }

  async function handleLaunchGame(path: string) {
    try {
      await LaunchGame(path);
    } catch (e: any) {
      console.warn('Failed to launch game executable, falling back to folder:', e);
      handleOpenFolder(path);
    }
  }

  async function handleSaveSettings(newSettings: any) {
    try {
      const oldServerSig = settings?.activeServer ? `${settings.activeServer.protocol}|${settings.activeServer.host}|${settings.activeServer.port}|${settings.activeServer.remoteDir}` : '';
      await settingsStore.save(newSettings);
      showToast('Настройки успешно сохранены');

      const newServerSig = newSettings?.activeServer ? `${newSettings.activeServer.protocol}|${newSettings.activeServer.host}|${newSettings.activeServer.port}|${newSettings.activeServer.remoteDir}` : '';
      if (newServerSig && newServerSig !== oldServerSig) {
        handleRefreshCatalog();
      }
    } catch (e: any) {
      showToast('Ошибка сохранения: ' + (e?.message || e));
    }
  }

  async function handleUpdateDownloadPath(newPath: string) {
    if (!newPath) return;
    try {
      const normalized = await settingsStore.updateDownloadPath(newPath);
      showToast(`Папка загрузок: ${normalized}`);
    } catch (e: any) {
      console.error('Failed to update download path:', e);
      showToast('Ошибка сохранения папки: ' + (e?.message || e));
    }
  }

  async function handleFinishWizard(newDownloadPath: string) {
    isWelcomeWizardOpen = false;
    showToast('Настройки применены, обновляем каталог...');
    try {
      await settingsStore.refresh();
      if (newDownloadPath) {
        await handleUpdateDownloadPath(newDownloadPath);
      }
      await handleRefreshCatalog();
      activeTab = hasTorrentSources ? 'torrents' : (hasFtpServers ? 'catalog' : 'storefront');
    } catch (e: any) {
      console.warn('Error completing wizard:', e);
    }
  }

  async function handleImportXML(xml: string) {
    try {
      const servers = await ImportFileZillaXML(xml);
      await settingsStore.refresh();
      showToast(`Импортировано серверов: ${servers ? servers.length : 0}`);
      handleRefreshCatalog();
    } catch (e: any) {
      showToast('Ошибка импорта: ' + (e?.message || e));
    }
  }

  async function handleImportXMLFile() {
    try {
      const servers = await ImportFileZillaFile();
      if (servers && servers.length > 0) {
        await settingsStore.refresh();
        showToast(`Импортировано серверов: ${servers.length}`);
        handleRefreshCatalog();
      }
    } catch (e: any) {
      if (e) showToast('Ошибка импорта: ' + (e?.message || e));
    }
  }

  async function handleOpenConfigFolder() {
    try {
      await OpenConfigFolder();
    } catch (e: any) {
      showToast('Не удалось открыть папку: ' + (e?.message || e));
    }
  }

  async function handleClearMetadataCache(): Promise<number> {
    try {
      const count = await ClearMetadataCache();
      showToast(`Кэш очищен (${count} записей)`);
      handleRefreshCatalog();
      return count;
    } catch (e: any) {
      showToast('Ошибка очистки кэша: ' + (e?.message || e));
      return 0;
    }
  }

  function handleOpenSettingsSubTab(subTab: string) {
    activeSettingsSubTab = subTab;
    activeTab = 'settings';
  }

  function handleOpenFavoritesFilter(filter: string) {
    activeFavoritesTab = filter;
    activeTab = 'favorites';
  }

  function openUpdateModal(info: any, force = false) {
    if (!info || !info.hasUpdate || !info.downloadUrl) return;
    const cleanVer = String(info.latestVersion || '').replace(/^v/i, '');
    if (!force && dismissedUpdateVersion && dismissedUpdateVersion === cleanVer) {
      return;
    }
    updateModalInfo = info;
    if (updateModalStatus !== 'downloading' && updateModalStatus !== 'applying') {
      updateModalStatus = 'available';
      updateModalError = '';
      updateModalProgress = null;
    }
    isUpdateModalOpen = true;
  }

  function handleStartAutoUpdate() {
    updateModalStatus = 'downloading';
    updateModalError = '';
    updateModalProgress = {
      downloadedBytes: 0,
      totalBytes: updateModalInfo?.assetSize || 0,
      percent: 0,
      speedBytesPerSec: 0,
      done: false
    };
    StartAutoUpdate().catch((e: any) => {
      updateModalStatus = 'error';
      updateModalError = e?.message || String(e) || 'Не удалось запустить обновление';
    });
  }

  function handleDismissUpdateModal() {
    if (updateModalStatus === 'downloading' || updateModalStatus === 'applying') return;
    if (updateModalInfo?.latestVersion) {
      dismissedUpdateVersion = String(updateModalInfo.latestVersion).replace(/^v/i, '');
    }
    isUpdateModalOpen = false;
  }

  async function handleCheckForUpdates() {
    showToast('Проверка обновлений...');
    try {
      const res = await CheckForUpdates();
      if (res && res.hasUpdate && res.downloadUrl) {
        const cleanVer = String(res.latestVersion || '').replace(/^v/i, '');
        availableUpdateVersion = cleanVer;
        openUpdateModal(res, true);
      } else if (res && (res as any).assetMissing) {
        const latestVer = String(res.latestVersion || '').replace(/^v/i, '');
        showToast(`Релиз v${latestVer} найден, но сборка для этой ОС ещё не загружена`);
      } else {
        const curVer = String(res?.currentVersion || appVersion).replace(/^v/i, '');
        showToast(`Установлена последняя версия (v${curVer})`);
      }
    } catch (e: any) {
      showToast('Ошибка проверки обновлений: ' + (e?.message || e));
    }
  }

  async function handleExportLogs() {
    try {
      const path = await ExportLogs('');
      if (path) {
        showToast(`Логи сохранены: ${path}`);
      }
    } catch (e: any) {
      showToast('Ошибка экспорта логов: ' + (e?.message || e));
    }
  }

  async function handleTestConnectionQuick() {
    if (!settings?.activeServer?.host) {
      showToast('Активный FTP-сервер не настроен');
      handleOpenSettingsSubTab('server');
      return;
    }
    showToast('Проверка соединения с сервером...');
    try {
      const res = await TestConnection(settings.activeServer);
      if (res && res.success) {
        showToast(`Соединение успешно (${(res.protocolUsed || settings.activeServer.protocol || 'ftp').toUpperCase()})`);
      } else {
        showToast(`Ошибка: ${res?.errorMessage || 'Не удалось подключиться'}`);
      }
    } catch (e: any) {
      showToast('Ошибка тестирования: ' + (e?.message || e));
    }
  }

  function handleFocusSearch() {
    if (displayMode === 'bigpicture') {
      window.dispatchEvent(new CustomEvent('app:toggle-search'));
      return;
    }
    if (activeTab !== 'catalog' && activeTab !== 'torrents' && activeTab !== 'favorites') {
      activeTab = hasTorrentSources ? 'torrents' : (hasFtpServers ? 'catalog' : activeTab);
    }
    setTimeout(() => {
      const searchEl = document.querySelector('[data-nav-search]') as HTMLInputElement | null;
      if (searchEl) {
        searchEl.focus();
        searchEl.select();
      }
    }, 40);
  }

  let handleGlobalShortcuts: ((e: KeyboardEvent) => void) | null = null;
  let handleAppNavigate: (() => void) | null = null;
  let handleFullscreenChange: (() => void) | null = null;
  let enteredWindowFullscreenForMedia = false;
  let mediaFullscreenSeq = 0;
  let torrentsUpdatedDebounce: any = null;
  const eventUnsubscribers: Array<() => void> = [];

  onMount(() => {
    handleFullscreenChange = () => {
      const fsEl = document.fullscreenElement || (document as any).webkitFullscreenElement;
      if (fsEl) {
        const seq = ++mediaFullscreenSeq;
        WindowIsFullscreen()
          .then((alreadyWindowFs) => {
            if (seq !== mediaFullscreenSeq) return;
            const currentFsEl = document.fullscreenElement || (document as any).webkitFullscreenElement;
            if (!currentFsEl) return;
            if (!alreadyWindowFs && displayMode !== 'bigpicture') {
              enteredWindowFullscreenForMedia = true;
              WindowFullscreen();
            }
          })
          .catch(() => {
            if (seq !== mediaFullscreenSeq) return;
            const currentFsEl = document.fullscreenElement || (document as any).webkitFullscreenElement;
            if (currentFsEl && displayMode !== 'bigpicture') {
              enteredWindowFullscreenForMedia = true;
              WindowFullscreen();
            }
          });
      } else {
        mediaFullscreenSeq++;
        if (enteredWindowFullscreenForMedia) {
          enteredWindowFullscreenForMedia = false;
          if (displayMode !== 'bigpicture') {
            WindowUnfullscreen();
          }
        }
      }
    };
    document.addEventListener('fullscreenchange', handleFullscreenChange);
    document.addEventListener('webkitfullscreenchange', handleFullscreenChange);

    const unsubNavigate = onUIEvent('app:navigate', (detail) => {
      if (detail?.tab) {
        activeTab = detail.tab as typeof activeTab;
      }
    });
    handleAppNavigate = () => unsubNavigate();

    handleGlobalShortcuts = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const isInput = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA');

      // F1: Shortcuts help
      if (e.key === 'F1') {
        e.preventDefault();
        isShortcutsHelpOpen = !isShortcutsHelpOpen;
        return;
      }

      // F11: Toggle Big Picture
      if (e.key === 'F11') {
        e.preventDefault();
        if (displayMode === 'bigpicture') {
          switchToDesktop();
        } else {
          switchToBigPicture();
        }
        return;
      }

      // Ctrl + , : Settings
      if (e.ctrlKey && e.key === ',') {
        e.preventDefault();
        handleOpenSettingsSubTab('storage');
        return;
      }

      // Ctrl + F : Focus catalog search
      if ((e.ctrlKey || e.metaKey) && (e.key === 'f' || e.key === 'F' || e.key === 'а' || e.key === 'А')) {
        e.preventDefault();
        handleFocusSearch();
        return;
      }

      if (isInput) return;

      // F5: Refresh catalogs
      if (e.key === 'F5') {
        e.preventDefault();
        handleRefreshCatalog();
        return;
      }
    };
    window.addEventListener('keydown', handleGlobalShortcuts);

    // Listen to real-time settings updates
    settingsStore.init();
    eventUnsubscribers.push(EventsOn('settings:updated', (updated: any) => {
      if (updated?.notifications) {
        communityStore.applyGlobalNotificationSettings(updated.notifications);
      }
    }));

    // Handle native OS notification click navigation
    eventUnsubscribers.push(EventsOn('notification:clicked', (data: any) => {
      if (!data) return;
      if (data.kind === 'download') {
        activeTab = 'downloads';
      } else if (data.kind === 'dm' && data.peerId) {
        activeTab = 'community';
        void communityStore.selectDM(String(data.peerId));
      } else if (data.kind === 'room' && data.roomId) {
        activeTab = 'community';
        communityStore.activeRoomTab = 'chat';
        void communityStore.selectRoom(String(data.roomId));
      }
    }));

    // Handle system tray quick actions
    eventUnsubscribers.push(EventsOn('tray:action', (data: any) => {
      if (!data?.action) return;
      if (data.action === 'bigpicture') {
        if (displayMode !== 'bigpicture') {
          switchToBigPicture();
        }
      } else if (data.action === 'check-updates') {
        handleCheckForUpdates();
      } else if (data.action === 'navigate') {
        isWelcomeWizardOpen = false;
        const target = String(data.tab || '');
        if (displayMode === 'bigpicture') {
          if (target === 'storefront') activeTab = 'home';
          else if (target === 'library') activeTab = 'library';
          else if (target === 'community') activeTab = 'community';
          else if (target === 'downloads') activeTab = 'downloads';
          else if (target === 'settings') activeTab = 'settings';
        } else {
          if (target === 'storefront') activeTab = 'storefront';
          else if (target === 'library') activeTab = hasFtpServers ? 'catalog' : (hasTorrentSources ? 'torrents' : 'storefront');
          else if (target === 'community') activeTab = 'community';
          else if (target === 'downloads') activeTab = 'downloads';
          else if (target === 'settings') activeTab = 'settings';
        }
      }
    }));

    // Listen to background update notifications
    eventUnsubscribers.push(EventsOn('update:available', (info: any) => {
      if (info && info.hasUpdate && info.downloadUrl) {
        const cleanVer = String(info.latestVersion || '').replace(/^v/i, '');
        availableUpdateVersion = cleanVer;
        openUpdateModal(info, false);
      }
    }));
    eventUnsubscribers.push(EventsOn('update:progress', (prog: any) => {
      if (prog) {
        updateModalProgress = prog;
        if (updateModalStatus !== 'applying') {
          updateModalStatus = 'downloading';
        }
      }
    }));
    eventUnsubscribers.push(EventsOn('update:applying', () => {
      updateModalStatus = 'applying';
    }));
    eventUnsubscribers.push(EventsOn('update:error', (err: any) => {
      updateModalStatus = 'error';
      updateModalError = typeof err === 'string' ? err : (err?.message || 'Ошибка обновления');
    }));

    // Listen to real-time torrent catalog updates with debouncing
    eventUnsubscribers.push(EventsOn('torrents:updated', () => {
      if (torrentsUpdatedDebounce) clearTimeout(torrentsUpdatedDebounce);
      torrentsUpdatedDebounce = setTimeout(async () => {
        try {
          await settingsStore.refresh();
        } catch (e) {
          console.error('Failed to reload settings on torrents:updated:', e);
        }
        await catalogStore.loadTorrentCatalog(true);
      }, 250);
    }));

    loadInitialData();
    refreshHasFavorites();
    downloadsStore.init();
    communityStore.init();
    eventUnsubscribers.push(EventsOn('favorites:updated', () => {
      refreshHasFavorites();
    }));
    const unlockAudioOnce = () => {
      unlockNotificationAudio();
      window.removeEventListener('pointerdown', unlockAudioOnce);
      window.removeEventListener('keydown', unlockAudioOnce);
    };
    window.addEventListener('pointerdown', unlockAudioOnce, { passive: true });
    window.addEventListener('keydown', unlockAudioOnce, { passive: true });
    GetUpdateStatus()
      .then((status: any) => {
        if (status?.state === 'available' && status.updateInfo?.hasUpdate && status.updateInfo?.downloadUrl) {
          const cleanVer = String(status.updateInfo.latestVersion || '').replace(/^v/i, '');
          availableUpdateVersion = cleanVer;
          openUpdateModal(status.updateInfo, false);
        }
      })
      .catch(() => {});
    GetMetadataProgress()
      .then((p: any) => {
        if (p) {
          metadataProgress = {
            isSyncing: !!p.isSyncing,
            isPaused: !!p.isPaused,
            current: p.current || 0,
            total: p.total || 0,
            currentGame: p.currentGame || '',
            speedPerMin: p.speedPerMin || 0,
            etaSeconds: p.etaSeconds || 0
          };
        }
      })
      .catch(() => {});

    // Listen to progressive Steam enrichment events
    eventUnsubscribers.push(EventsOn('game:enriched', (enrichedGame: any) => {
      if (!enrichedGame) return;
      pendingEnrichments.set(enrichedGame.id, enrichedGame);
      if (enrichedGame.steamAppId) {
        pendingEnrichments.set(`steam:${enrichedGame.steamAppId}`, enrichedGame);
      }
      scheduleBatchFlush();
    }));

    // Listen to background Steam metadata enrichment progress
    eventUnsubscribers.push(EventsOn('metadata:progress', (progress: any) => {
      if (!progress) return;
      metadataProgress = {
        isSyncing: !!progress.isSyncing,
        isPaused: !!progress.isPaused,
        current: progress.current || 0,
        total: progress.total || 0,
        currentGame: progress.currentGame || '',
        speedPerMin: progress.speedPerMin || 0,
        etaSeconds: progress.etaSeconds || 0
      };
    }));

    // Listen to real-time Steam review summary updates
    eventUnsubscribers.push(EventsOn('game:reviews-updated', (event: any) => {
      if (!event) return;
      if (event.gameId) pendingReviews.set(event.gameId, event);
      if (event.steamAppId) pendingReviews.set(`steam:${event.steamAppId}`, event);
      scheduleBatchFlush();
    }));

    // Listen to remote catalog scan status
    eventUnsubscribers.push(EventsOn('catalog:status', (data: any) => {
      if (!data) return;
      if (data.status === 'connecting' || data.status === 'scanning') {
        catalogStore.setStatusText(data.message || '');
      } else if (data.status === 'ready' && data.message) {
        catalogStore.setStatusText(data.message);
        setTimeout(() => {
          if (catalogStore.catalogStatusText === data.message) catalogStore.setStatusText('');
        }, 3500);
      } else {
        catalogStore.setStatusText('');
      }
    }));

    // Listen to real-time catalog list updates
    eventUnsubscribers.push(EventsOn('catalog:updated', (updatedGames: any) => {
      if (Array.isArray(updatedGames)) {
        catalogStore.setFtpGames(updatedGames);
        logApp('INFO', `Catalog updated via event: ${updatedGames.length} games`);
      }
    }));

    // Listen to fast real-time icon updates
    eventUnsubscribers.push(EventsOn('game:icon-updated', (event: any) => {
      if (!event || (!event.appId && !event.gameId) || !event.iconUrl) return;
      if (event.gameId) pendingIcons.set(event.gameId, event.iconUrl);
      if (event.appId) pendingIcons.set(`steam:${event.appId}`, event.iconUrl);
      scheduleBatchFlush();
    }));

    // Setup Gamepad Navigation
    gamepad.onTabChange = (dir) => {
      // In Big Picture (SteamOS 3 parity), LB/RB strictly switch sub-tabs,
      // never top-level screens (those are switched via the Main Menu).
      if (displayMode === 'bigpicture') return;

      const tabs: ('storefront' | 'catalog' | 'torrents' | 'collections' | 'favorites' | 'community' | 'downloads' | 'settings')[] = (() => {
        const list: ('storefront' | 'catalog' | 'torrents' | 'collections' | 'favorites' | 'community' | 'downloads' | 'settings')[] = ['storefront'];
        if (hasFtpServers) list.push('catalog');
        if (hasTorrentSources) list.push('torrents');
        if (hasFavorites) list.push('favorites');
        list.push('community', 'downloads', 'settings');
        return list;
      })();

      const curIdx = tabs.indexOf(activeTab as (typeof tabs)[number]);
      if (curIdx === -1) {
        activeTab = tabs[0] || 'settings';
      } else if (dir === 'NEXT') {
        activeTab = tabs[(curIdx + 1) % tabs.length];
      } else {
        activeTab = tabs[(curIdx - 1 + tabs.length) % tabs.length];
      }
      setTimeout(() => {
        gamepad.focusFirstInZone('grid') || gamepad.focusFirstInZone('list') || gamepad.focusFirstInZone('detail');
      }, 100);
    };

    gamepad.onSearch = () => {
      if (displayMode === 'bigpicture') {
        window.dispatchEvent(new CustomEvent('app:toggle-search'));
        return;
      }
      if (hasFtpServers) {
        activeTab = 'catalog';
      } else if (hasTorrentSources) {
        activeTab = 'torrents';
      }
      TriggerSteamOSKeyboard();
    };

    gamepad.onBack = () => {
      const defaultTab = displayMode === 'bigpicture' ? 'home' : (hasFtpServers ? 'catalog' : (hasTorrentSources ? 'torrents' : 'settings'));
      if (activeTab !== defaultTab) {
        activeTab = defaultTab;
        setTimeout(() => {
          gamepad.focusFirstInZone('grid') || gamepad.focusFirstInZone('list');
        }, 100);
      }
    };

    gamepad.onControllerStateChange = (connected) => {
      isGamepadConnected = connected;
    };

    gamepad.start();
  });

  onDestroy(() => {
    if (handleFullscreenChange) {
      document.removeEventListener('fullscreenchange', handleFullscreenChange);
      document.removeEventListener('webkitfullscreenchange', handleFullscreenChange);
    }
    if (enteredWindowFullscreenForMedia) {
      enteredWindowFullscreenForMedia = false;
      try {
        WindowUnfullscreen();
      } catch {
        // ignore
      }
    }
    if (handleAppNavigate) {
      handleAppNavigate();
    }
    if (handleGlobalShortcuts) {
      window.removeEventListener('keydown', handleGlobalShortcuts);
    }
    if (batchFlushTimer) {
      clearTimeout(batchFlushTimer);
      batchFlushTimer = null;
    }
    if (torrentsUpdatedDebounce) {
      clearTimeout(torrentsUpdatedDebounce);
      torrentsUpdatedDebounce = null;
    }
    gamepad.stop();
    downloadsStore.destroy();
    communityStore.destroy();
    settingsStore.destroy();
    for (const unsub of eventUnsubscribers) {
      if (typeof unsub === 'function') unsub();
    }
    eventUnsubscribers.length = 0;
  });
</script>

<ErrorBoundary>
{#if displayMode === 'bigpicture'}
  {#if lazyBigPicture.component}
  {@const BigPictureShell = lazyBigPicture.component}
  <BigPictureShell
    bind:activeTab
    {games}
    {torrentGames}
    {hasFtpServers}
    {hasTorrentSources}
    {activeDownloads}
    {downloadHistory}
    {settings}
    {isGamepadConnected}
    {isCatalogLoading}
    {isTorrentsLoading}
    onStartDownload={handleStartDownload}
    onPauseDownload={handlePauseDownload}
    onResumeDownload={handleResumeDownload}
    onCancelDownload={handleCancelDownload}
    onPauseAll={handlePauseAll}
    onResumeAll={handleResumeAll}
    onClearCompleted={handleClearCompleted}
    onDeleteRecord={handleDeleteRecord}
    onSaveSettings={handleSaveSettings}
    onImportXML={handleImportXML}
    onImportFile={handleImportXMLFile}
    onTestConnection={TestConnection}
    onSelectFolder={SelectDirectory}
    onUpdateDownloadPath={handleUpdateDownloadPath}
    onUpdateSpeedLimit={async (kbps: number) => {
      try {
        await settingsStore.updateSpeedLimit(kbps);
      } catch (e: any) {
        showToast('Не удалось изменить лимит: ' + (e?.message || e));
      }
    }}
    onOpenFolder={handleOpenFolder}
    onOpenConfigFolder={handleOpenConfigFolder}
    onClearMetadataCache={handleClearMetadataCache}
    onSwitchToDesktop={switchToDesktop}
    onCloseApp={() => QuitApp().catch(() => Quit())}
  />
  {:else}
    <div class="h-screen w-screen bg-canvas"></div>
  {/if}
{:else}
  <!-- Full-viewport Master-Detail Application Shell (Desktop View) -->
  <div class="h-screen w-screen flex flex-col overflow-hidden bg-canvas text-white selection:bg-accent selection:text-accent-fg font-sans-ui">
    <!-- Custom Window Control Bar with Steam Top Menu Bar -->
    <TitleBar
      onToggleBigPicture={switchToBigPicture}
      onFocusSearch={handleFocusSearch}
      {activeTab}
      currentTheme={themeStore.resolvedTheme}
      onToggleTheme={handleQuickToggleTheme}
      downloadPath={settings?.downloadPath || 'C:\\Ducke'}
      hasActiveDownloads={(activeDownloads || []).some((d) => d && (d.status === 'downloading' || d.status === 'extracting' || d.status === 'queued'))}
      hasPausedDownloads={(activeDownloads || []).some((d) => d && d.status === 'paused')}
      onOpenSettingsSubTab={handleOpenSettingsSubTab}
      onOpenFavoritesFilter={handleOpenFavoritesFilter}
      onOpenFolder={handleOpenFolder}
      onOpenConfigFolder={handleOpenConfigFolder}
      onRefreshCatalog={handleRefreshCatalog}
      onClearMetadataCache={handleClearMetadataCache}
      onPauseAllDownloads={handlePauseAll}
      onResumeAllDownloads={handleResumeAll}
      onClearCompletedDownloads={handleClearCompleted}
      onImportFileZilla={handleImportXMLFile}
      onTestConnection={handleTestConnectionQuick}
      onCheckForUpdates={handleCheckForUpdates}
      onExportLogs={handleExportLogs}
      onOpenShortcutsHelp={() => (isShortcutsHelpOpen = true)}
      onOpenWizard={() => {
        hasDismissedWizard = false;
        isWelcomeWizardOpen = true;
        activeTab = 'storefront';
      }}
    />

    <!-- Main Application Body: Left NavRail + Content Stage -->
    <div class="flex-1 flex overflow-hidden min-h-0">
      <!-- Left Thin Navigation Rail (56px) -->
      <NavRail
        bind:activeTab
        {hasFtpServers}
        {hasTorrentSources}
        {hasFavorites}
        activeDownloadsCount={(activeDownloads || []).filter((d) => d && (d.status === 'downloading' || d.status === 'extracting' || d.status === 'queued')).length}
        communityUnreadCount={communityStore.totalUnread}
        isCatalogLoading={isCatalogLoading || isTorrentsLoading}
        showAccentEdge={isWelcomeWizardOpen || (!hasFtpServers && !hasTorrentSources && activeTab === 'storefront' && !hasDismissedWizard) || (activeTab !== 'catalog' && activeTab !== 'torrents' && activeTab !== 'favorites' && activeTab !== 'community' && activeTab !== 'settings')}
      />

      <!-- Main Content Stage -->
      <div class="flex-1 flex overflow-hidden pr-2">
      {#if isWelcomeWizardOpen || (!hasFtpServers && !hasTorrentSources && activeTab === 'storefront' && !hasDismissedWizard)}
        {#if lazyWelcomeWizard.component}
        {@const WelcomeWizardView = lazyWelcomeWizard.component}
        <WelcomeWizardView
          initialDownloadPath={settings?.downloadPath || 'C:\\Ducke'}
          initialServer={settings?.activeServer || null}
          onComplete={handleFinishWizard}
          onDismiss={() => {
            hasDismissedWizard = true;
            isWelcomeWizardOpen = false;
          }}
          onOpenHelp={() => {
            isWelcomeWizardOpen = false;
            handleOpenSettingsSubTab('help');
          }}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {:else}
      {#key activeTab}
      {#if activeTab === 'storefront'}
        <StorefrontView
          {games}
          {torrentGames}
          {downloadHistory}
          isLoading={isCatalogLoading || isTorrentsLoading}
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
          onSearchInCatalog={(query: string) => {
            searchQuery = query;
            activeTab = hasTorrentSources ? 'torrents' : (hasFtpServers ? 'catalog' : 'settings');
          }}
          onOpenWizard={() => {
            hasDismissedWizard = false;
            isWelcomeWizardOpen = true;
          }}
        />
      {:else if activeTab === 'catalog'}
        <MasterDetailCatalog
          {games}
          catalogScope="ftp"
          isLoading={isCatalogLoading}
          loadingStatusText={catalogStatusText}
          bind:searchQuery
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
        />
      {:else if activeTab === 'torrents'}
        <MasterDetailCatalog
          games={torrentGames}
          catalogScope="torrent"
          isLoading={isTorrentsLoading}
          loadingStatusText="Загрузка каталога торрентов..."
          bind:searchQuery
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
        />
      {:else if activeTab === 'collections'}
        {#if lazyCollections.component}
        {@const CollectionsView = lazyCollections.component}
        <CollectionsView
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
          onSearchInCatalog={(query: string) => {
            searchQuery = query;
            activeTab = hasTorrentSources ? 'torrents' : (hasFtpServers ? 'catalog' : 'settings');
          }}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {:else if activeTab === 'favorites'}
        {#if lazyFavorites.component}
        {@const FavoritesView = lazyFavorites.component}
        <FavoritesView
          bind:selectedTab={activeFavoritesTab}
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
          onOpenCatalog={() => (activeTab = hasFtpServers ? 'catalog' : (hasTorrentSources ? 'torrents' : 'settings'))}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {:else if activeTab === 'community'}
        {#if lazyCommunity.component}
        {@const CommunityView = lazyCommunity.component}
        <CommunityView
          onOpenDownloads={() => (activeTab = 'downloads')}
          onOpenSettings={() => {
            activeSettingsSubTab = 'community';
            activeTab = 'settings';
          }}
          onToast={(msg: string) => {
            toastMessage = msg;
            setTimeout(() => {
              if (toastMessage === msg) toastMessage = '';
            }, 3000);
          }}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {:else if activeTab === 'downloads'}
        {#if lazyDownloads.component}
        {@const DownloadsView = lazyDownloads.component}
        <DownloadsView
          {games}
          {torrentGames}
          {activeDownloads}
          {downloadHistory}
          {settings}
          downloadPath={settings?.downloadPath || 'C:\\Ducke'}
          onStartDownload={handleStartDownload}
          onSelectFolder={SelectDirectory}
          onUpdateDownloadPath={handleUpdateDownloadPath}
          onPause={handlePauseDownload}
          onResume={handleResumeDownload}
          onCancel={handleCancelDownload}
          onPauseAll={handlePauseAll}
          onResumeAll={handleResumeAll}
          onClearCompleted={handleClearCompleted}
          onDeleteRecord={handleDeleteRecord}
          onOpenFolder={handleOpenFolder}
          onGoToCatalog={() => (activeTab = hasFtpServers ? 'catalog' : (hasTorrentSources ? 'torrents' : 'settings'))}
          onGoToSettings={() => (activeTab = 'settings')}
          onUpdateSpeedLimit={async (kbps: number) => {
            try {
              await UpdateSpeedLimit(kbps);
            } catch (e: any) {
              console.error('Failed to update speed limit:', e);
            }
          }}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {:else if activeTab === 'settings'}
        {#if lazySettings.component}
        {@const SettingsView = lazySettings.component}
        <SettingsView
          settings={settings as any}
          {metadataProgress}
          bind:activeSubTab={activeSettingsSubTab as any}
          onSaveSettings={handleSaveSettings}
          onImportFile={handleImportXMLFile}
          onTestConnection={TestConnection}
          onSelectFolder={SelectDirectory}
          onOpenFolder={handleOpenFolder}
          onOpenConfigFolder={handleOpenConfigFolder}
          onClearMetadataCache={handleClearMetadataCache}
        />
        {:else}
          <div class="flex-1 bg-canvas"></div>
        {/if}
      {/if}
      {/key}
      {/if}
      </div>
    </div>

    <!-- Bottom Desktop Status Bar -->
    <StatusBar
      gamesCount={statusGamesCount}
      hasSources={hasFtpServers || hasTorrentSources}
      activeServerName={settings?.activeServer?.name || ''}
      isCatalogLoading={isCatalogLoading || isTorrentsLoading}
      {isRefreshing}
      {catalogStatusText}
      {metadataProgress}
      downloadPath={settings?.downloadPath || 'C:\\Ducke'}
      maxSpeedKBps={settings?.maxSpeedKBps || 0}
      {isGamepadConnected}
      {appVersion}
      {availableUpdateVersion}
      onNavigateDownloads={() => (activeTab = 'downloads')}
      onOpenSources={() => handleOpenSettingsSubTab('torrents')}
      onOpenStorageSettings={() => handleOpenSettingsSubTab('storage')}
      onOpenCacheSettings={() => handleOpenSettingsSubTab('metadata')}
      onOpenAbout={() => handleOpenSettingsSubTab('about')}
      onRefreshCatalog={handleRefreshCatalog}
      onPauseAll={handlePauseAll}
      onResumeAll={handleResumeAll}
      onUpdateSpeedLimit={async (kbps: number) => {
        try {
          await UpdateSpeedLimit(kbps);
          showToast(kbps > 0 ? `Лимит скорости: ${kbps >= 1024 ? `${(kbps / 1024).toFixed(kbps % 1024 === 0 ? 0 : 1)} МБ/с` : `${kbps} КБ/с`}` : 'Лимит скорости снят');
        } catch (e: any) {
          showToast('Ошибка изменения лимита: ' + (e?.message || e));
        }
      }}
      onUpdateDownloadPath={handleUpdateDownloadPath}
      onOpenFolder={handleOpenFolder}
      onCheckForUpdates={handleCheckForUpdates}
      onOpenShortcutsHelp={() => (isShortcutsHelpOpen = true)}
      onToggleBigPicture={switchToBigPicture}
    />

    <!-- Toast Notification (Lightweight Flat Surface) -->
    {#if toastMessage}
      <div class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-[8px] bg-elevated text-white/90 text-xs font-medium animate-fade-in flex items-center gap-2">
        <span class="w-1.5 h-1.5 rounded-full bg-accent"></span>
        <span>{toastMessage}</span>
      </div>
    {/if}

    <!-- Shortcuts and Help Modal -->
    {#if lazyShortcutsHelp.component}
    {@const ShortcutsHelpModal = lazyShortcutsHelp.component}
    <ShortcutsHelpModal
      isOpen={isShortcutsHelpOpen}
      onClose={() => (isShortcutsHelpOpen = false)}
    />
    {/if}

    <!-- Gamepad HUD bar -->
    <GamepadHUD isVisible={isGamepadConnected} />
  </div>
{/if}

{#if lazyUpdateModal.component}
{@const UpdateModal = lazyUpdateModal.component}
<UpdateModal
  isOpen={isUpdateModalOpen}
  updateInfo={updateModalInfo}
  status={updateModalStatus}
  progress={updateModalProgress}
  errorMessage={updateModalError}
  onUpdate={handleStartAutoUpdate}
  onDismiss={handleDismissUpdateModal}
/>
{/if}
</ErrorBoundary>
