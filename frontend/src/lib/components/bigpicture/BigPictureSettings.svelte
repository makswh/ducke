<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import {
    HardDrive,
    HardDrives as Server,
    DownloadSimple as DownloadCloud,
    Info,
    Check,
    Terminal,
    BookOpen,
    Magnet,
    Palette
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import { EventsOn } from '../../wails/runtime';
  import TorrentSourcesManager from '../TorrentSourcesManager.svelte';
  import HelpView from '../HelpView.svelte';
  import BigPictureSettingsStorage, { type StorageDrive } from './settings/BigPictureSettingsStorage.svelte';
  import BigPictureSettingsServers, { type ServerConfig } from './settings/BigPictureSettingsServers.svelte';
  import BigPictureSettingsDownloads from './settings/BigPictureSettingsDownloads.svelte';
  import BigPictureSettingsLogs, { type LogEntry } from './settings/BigPictureSettingsLogs.svelte';
  import BigPictureSettingsAbout from './settings/BigPictureSettingsAbout.svelte';
  import BigPictureSettingsAppearance from './settings/BigPictureSettingsAppearance.svelte';

  interface AppSettings {
    downloadPath: string;
    maxConcurrentFiles: number;
    maxSpeedKBps: number;
    maxUploadSpeedKBps?: number;
    theme: string;
    accentColor?: string;
    steamDeckMode: boolean;
    steamApiKey: string;
    enableLogs?: boolean;
    autoExtractArchives?: boolean;
    autoCheckUpdates?: boolean;
    activeServer?: ServerConfig;
    savedServers: ServerConfig[];
    torrentSources?: any[];
    torrentAllowedCountries?: string[];
    countryAllowLan?: boolean;
    countryStrictMode?: boolean;
    countryPolicyConfigured?: boolean;
    notifications?: any;
  }

  interface Props {
    settings?: AppSettings | null;
    onSaveSettings?: (s: AppSettings) => void;
    onImportFile?: () => Promise<void> | void;
    onTestConnection?: (srv: ServerConfig) => Promise<{
      success: boolean;
      protocolUsed?: string;
      errorMessage?: string;
      cleanedHost?: string;
      cleanedDir?: string;
      cleanedPort?: number;
    }>;
    onSelectFolder?: () => Promise<string>;
    onOpenFolder?: (path: string) => void;
    onOpenConfigFolder?: () => Promise<void> | void;
    onClearMetadataCache?: () => Promise<number>;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
  }

  let {
    settings = null,
    onSaveSettings = () => {},
    onImportFile = async () => {},
    onTestConnection = async () => ({ success: false }),
    onSelectFolder = async () => '',
    onOpenFolder = () => {},
    onOpenConfigFolder = async () => {},
    onClearMetadataCache = async () => 0,
    onSwitchToDesktop = () => {},
    onCloseApp = () => {}
  }: Props = $props();

  type SettingsCategory = 'storage' | 'server' | 'torrents' | 'downloads' | 'appearance' | 'logs' | 'help' | 'about';
  let activeCategory = $state<SettingsCategory>('storage');

  let localSettings = $state<AppSettings>({
    downloadPath: 'C:\\Ducke',
    maxConcurrentFiles: 4,
    maxSpeedKBps: 0,
    theme: 'dark',
    accentColor: 'steam',
    steamDeckMode: true,
    steamApiKey: '',
    enableLogs: false,
    autoExtractArchives: true,
    autoCheckUpdates: true,
    savedServers: [],
    torrentSources: [],
    torrentAllowedCountries: [],
    activeServer: {
      id: 'srv_1',
      name: 'Основной сервер',
      host: '',
      port: 2022,
      protocol: 'sftp',
      user: '',
      password: '',
      remoteDir: '/public',
      isActive: true
    }
  });

  let selectedServerId = $state<string>('');
  let appInfo = $state<{ name: string; version: string }>({ name: 'Ducke', version: typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '' });
  let storageDrives = $state<StorageDrive[]>([]);
  let isLoadingDrives = $state<boolean>(true);
  let isTestingConnection = $state<boolean>(false);
  let testResult = $state<{ success: boolean; message: string } | null>(null);
  let saveFeedbackVisible = $state<boolean>(false);
  let isClearingCache = $state<boolean>(false);
  let cacheClearMessage = $state<string | null>(null);

  let isCheckingUpdate = $state<boolean>(false);
  let updateCheckResult = $state<any>(null);
  let updateCheckMessage = $state<string | null>(null);
  let updateProgress = $state<any>(null);
  let isDownloadingUpdate = $state<boolean>(false);
  let isUpdateReadyToInstall = $state<boolean>(false);
  let isApplyingUpdate = $state<boolean>(false);
  let updateErrorMessage = $state<string | null>(null);

  let logEntries = $state<LogEntry[]>([]);
  let autoScrollLogs = $state<boolean>(true);
  let logContainerEl = $state<HTMLDivElement | null>(null);
  let exportMessage = $state<string | null>(null);

  function getAppAPI(): any {
    return AppAPI;
  }

  $effect(() => {
    if (settings) {
      const current = settings;
      untrack(() => {
        const savedServers =
          Array.isArray(current.savedServers) && current.savedServers.length > 0
            ? current.savedServers.map((s) => ({ ...s }))
            : current.activeServer
              ? [{ ...current.activeServer, isActive: true }]
              : [];

        const activeServer = current.activeServer
          ? { ...current.activeServer }
          : savedServers.length > 0
            ? { ...savedServers[0] }
            : { ...localSettings.activeServer! };

        localSettings = {
          downloadPath: current.downloadPath || 'C:\\Ducke',
          maxConcurrentFiles: current.maxConcurrentFiles || 4,
          maxSpeedKBps: current.maxSpeedKBps || 0,
          maxUploadSpeedKBps: current.maxUploadSpeedKBps || 0,
          theme: current.theme || 'dark',
          accentColor: current.accentColor || 'steam',
          steamDeckMode: current.steamDeckMode ?? true,
          steamApiKey: current.steamApiKey || '',
          enableLogs: !!current.enableLogs,
          autoExtractArchives: current.autoExtractArchives !== undefined ? !!current.autoExtractArchives : true,
          autoCheckUpdates: current.autoCheckUpdates !== undefined ? !!current.autoCheckUpdates : true,
          savedServers,
          activeServer,
          torrentSources: Array.isArray(current.torrentSources) ? current.torrentSources.map((s: any) => ({ ...s })) : [],
          torrentAllowedCountries: Array.isArray(current.torrentAllowedCountries) ? [...current.torrentAllowedCountries] : [],
          countryAllowLan: current.countryAllowLan !== undefined ? !!current.countryAllowLan : true,
          countryStrictMode: !!current.countryStrictMode,
          countryPolicyConfigured: true,
          notifications: current.notifications ? { ...current.notifications } : undefined
        };

        if (!selectedServerId && activeServer) {
          selectedServerId = activeServer.id;
        }
      });
    }
  });

  let selectedServer = $derived.by<ServerConfig | null>(() => {
    const servers = localSettings.savedServers;
    if (servers.length === 0) return localSettings.activeServer || null;
    return servers.find((s) => s.id === selectedServerId) || servers[0] || localSettings.activeServer || null;
  });

  function sanitizeServerInput(srv: ServerConfig | null) {
    if (!srv || !srv.host) return;
    let raw = srv.host.trim();
    if (!raw) return;

    const lower = raw.toLowerCase();
    if (lower.startsWith('ftp://')) {
      srv.protocol = 'ftp';
      if (!srv.port || srv.port === 2022) srv.port = 21;
      raw = raw.slice(6);
    } else if (lower.startsWith('ftps://')) {
      srv.protocol = 'ftps';
      if (!srv.port || srv.port === 2022) srv.port = 990;
      raw = raw.slice(7);
    } else if (lower.startsWith('sftp://')) {
      srv.protocol = 'sftp';
      if (!srv.port || srv.port === 21) srv.port = 2022;
      raw = raw.slice(7);
    } else if (lower.startsWith('http://')) {
      raw = raw.slice(7);
    } else if (lower.startsWith('https://')) {
      raw = raw.slice(8);
    }

    const slashIdx = raw.indexOf('/');
    const backslashIdx = raw.indexOf('\\');
    const splitIdx = slashIdx !== -1 ? slashIdx : backslashIdx;
    if (splitIdx !== -1) {
      const extractedPath = raw.slice(splitIdx).replace(/\\/g, '/');
      raw = raw.slice(0, splitIdx);
      if (!srv.remoteDir || srv.remoteDir === '/' || srv.remoteDir === '.' || srv.remoteDir === '0') {
        srv.remoteDir = extractedPath.replace(/\/+$/, '') || '/';
      }
    }

    const atIdx = raw.lastIndexOf('@');
    if (atIdx !== -1) {
      const creds = raw.slice(0, atIdx);
      raw = raw.slice(atIdx + 1);
      if (!srv.user) {
        const colIdx = creds.indexOf(':');
        if (colIdx !== -1) {
          srv.user = creds.slice(0, colIdx);
          if (!srv.password) srv.password = creds.slice(colIdx + 1);
        } else {
          srv.user = creds;
        }
      }
    }

    const portMatch = raw.match(/:(\d+)$/);
    if (portMatch) {
      srv.port = parseInt(portMatch[1], 10);
      raw = raw.slice(0, -portMatch[0].length);
    }

    srv.host = raw.replace(/^[/\\:]+|[/\\:]+$/g, '').trim();
  }

  function handleServerFieldChange() {
    if (!selectedServer) return;
    sanitizeServerInput(selectedServer);
    const idx = localSettings.savedServers.findIndex((s) => s.id === selectedServer.id);
    if (idx !== -1) localSettings.savedServers[idx] = { ...selectedServer };
    if (localSettings.activeServer?.id === selectedServer.id) {
      localSettings.activeServer = { ...selectedServer, isActive: true };
    }
  }

  function triggerSave() {
    handleServerFieldChange();
    onSaveSettings(localSettings);
    saveFeedbackVisible = true;
    setTimeout(() => {
      saveFeedbackVisible = false;
    }, 1800);
  }

  async function loadStorageDrives() {
    isLoadingDrives = true;
    try {
      const drives = await getAppAPI()?.GetStorageDrives?.();
      if (Array.isArray(drives) && drives.length > 0) {
        storageDrives = drives;
      }
    } catch (e) {
      console.warn('[BigPictureSettings] Failed to load drives:', e);
    } finally {
      isLoadingDrives = false;
    }
  }

  async function handleBrowseFolder() {
    sound.playSelect();
    try {
      const folder = await onSelectFolder();
      if (folder) {
        localSettings.downloadPath = folder;
        triggerSave();
        loadStorageDrives();
      }
    } catch (e) {
      console.error(e);
    }
  }

  function handleSetDriveAsDefault(drive: StorageDrive) {
    sound.playSelect();
    let target = drive.path;
    if (/^[a-zA-Z]:\\?$/.test(target)) {
      target = `${target[0].toUpperCase()}:\\Ducke`;
    } else if (drive.type === 'internal' && (target === '/home' || target === '/' || target.startsWith('/home/'))) {
      target = '/home/deck/Games/Ducke';
    } else if (drive.type === 'sdcard' || drive.type === 'removable') {
      target = `${drive.path.replace(/\/+$/, '')}/Games/Ducke`;
    } else {
      target = `${drive.path.replace(/[\\/]+$/, '')}/Ducke`;
    }
    localSettings.downloadPath = target;
    triggerSave();
    loadStorageDrives();
  }

  function handleAddServer() {
    sound.playSelect();
    const newId = `srv_${Date.now()}`;
    const newServer: ServerConfig = {
      id: newId,
      name: `Сервер ${localSettings.savedServers.length + 1}`,
      host: '',
      port: 2022,
      protocol: 'sftp',
      user: '',
      password: '',
      remoteDir: '/public',
      isActive: localSettings.savedServers.length === 0
    };
    localSettings.savedServers = [...localSettings.savedServers, newServer];
    selectedServerId = newId;
    if (newServer.isActive) localSettings.activeServer = { ...newServer };
    triggerSave();
  }

  function handleMakeActive(srv: ServerConfig) {
    sound.playSelect();
    localSettings.savedServers = localSettings.savedServers.map((s) => ({ ...s, isActive: s.id === srv.id }));
    localSettings.activeServer = { ...srv, isActive: true };
    triggerSave();
  }

  function handleDeleteServer(srv: ServerConfig) {
    if (localSettings.savedServers.length <= 1) return;
    sound.playBack();
    const remaining = localSettings.savedServers.filter((s) => s.id !== srv.id);
    localSettings.savedServers = remaining;
    if (localSettings.activeServer?.id === srv.id && remaining.length > 0) {
      remaining[0].isActive = true;
      localSettings.activeServer = { ...remaining[0] };
    }
    selectedServerId = remaining[0]?.id || '';
    triggerSave();
  }

  function handleToggleAnonymous() {
    if (!selectedServer) return;
    sound.playSelect();
    const u = (selectedServer.user || '').trim().toLowerCase();
    if (u === 'anonymous' || u === 'guest') {
      selectedServer.user = '';
      selectedServer.password = '';
    } else {
      selectedServer.user = 'anonymous';
      selectedServer.password = 'anonymous@';
    }
    triggerSave();
  }

  async function handleTestConn() {
    if (!selectedServer) return;
    sanitizeServerInput(selectedServer);
    sound.playSelect();
    isTestingConnection = true;
    testResult = null;
    try {
      const res = await onTestConnection(selectedServer);
      if (res.cleanedHost) selectedServer.host = res.cleanedHost;
      if (res.cleanedDir && (!selectedServer.remoteDir || selectedServer.remoteDir === '/')) {
        selectedServer.remoteDir = res.cleanedDir;
      }
      if (res.cleanedPort) selectedServer.port = res.cleanedPort;
      triggerSave();
      testResult = {
        success: !!res.success,
        message: res.success
          ? `Соединение успешно (${(res.protocolUsed || selectedServer.protocol).toUpperCase()})`
          : res.errorMessage || 'Не удалось подключиться к серверу'
      };
    } catch (e: any) {
      testResult = { success: false, message: e?.message || 'Ошибка соединения' };
    } finally {
      isTestingConnection = false;
    }
  }

  async function handleCheckUpdates() {
    sound.playSelect();
    isCheckingUpdate = true;
    updateCheckMessage = null;
    updateErrorMessage = null;
    try {
      const res = await getAppAPI()?.CheckForUpdates?.();
      if (res) {
        updateCheckResult = res;
        if (res.hasUpdate && res.downloadUrl) updateCheckMessage = null;
        else if (res.assetMissing) updateCheckMessage = null;
        else updateCheckMessage = `Установлена последняя версия (v${res.currentVersion || appInfo.version})`;
      } else {
        updateCheckMessage = 'Нет доступных обновлений';
      }
    } catch (e: any) {
      updateErrorMessage = e?.message || 'Не удалось связаться с сервером обновлений';
    } finally {
      isCheckingUpdate = false;
    }
  }

  async function handleStartDownloadUpdate() {
    sound.playSelect();
    isDownloadingUpdate = true;
    isApplyingUpdate = false;
    updateErrorMessage = null;
    updateProgress = { downloadedBytes: 0, totalBytes: updateCheckResult?.assetSize || 0, percent: 0, speedBytesPerSec: 0, done: false };
    try {
      const api = getAppAPI();
      if (typeof api?.StartAutoUpdate === 'function') {
        await api.StartAutoUpdate();
      } else {
        await api?.StartUpdateDownload?.();
      }
    } catch (e: any) {
      isDownloadingUpdate = false;
      isApplyingUpdate = false;
      updateErrorMessage = e?.message || 'Ошибка запуска обновления';
    }
  }

  async function handleApplyUpdate() {
    sound.playSelect();
    try {
      await getAppAPI()?.ApplyUpdateAndRestart?.();
    } catch (e: any) {
      updateErrorMessage = e?.message || 'Ошибка применения обновления';
    }
  }

  async function loadLogs() {
    try {
      const entries = await AppAPI.GetLogs();
      logEntries = Array.isArray(entries) ? entries : [];
      if (autoScrollLogs && logContainerEl) {
        setTimeout(() => logContainerEl?.scrollTo({ top: logContainerEl.scrollHeight }), 50);
      }
    } catch {
      logEntries = [];
    }
  }

  async function handleClearLogs() {
    sound.playSelect();
    try {
      await AppAPI.ClearLogs();
      logEntries = [];
    } catch {}
  }

  async function handleExportLogs() {
    sound.playSelect();
    try {
      const exportedPath = await AppAPI.ExportLogs('');
      if (exportedPath) {
        exportMessage = `Сохранено в: ${exportedPath}`;
        setTimeout(() => (exportMessage = null), 5000);
      }
    } catch {
      try {
        const text = await AppAPI.GetLogsText();
        const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `ducke_logs_${new Date().toISOString().slice(0, 10)}.txt`;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);
        exportMessage = 'Логи успешно скачаны';
        setTimeout(() => (exportMessage = null), 4000);
      } catch (e: any) {
        exportMessage = 'Ошибка экспорта: ' + (e?.message || e);
      }
    }
  }

  async function handleClearCache() {
    sound.playSelect();
    isClearingCache = true;
    cacheClearMessage = null;
    try {
      const count = await onClearMetadataCache();
      cacheClearMessage = `Кэш очищен (${count} записей перепроверено)`;
      setTimeout(() => (cacheClearMessage = null), 4000);
    } catch (e: any) {
      cacheClearMessage = `Ошибка: ${e?.message || e}`;
    } finally {
      isClearingCache = false;
    }
  }

  onMount(() => {
    (async () => {
      try {
        const info = await getAppAPI()?.GetAppInfo?.();
        if (info) appInfo = info;
        const status = await getAppAPI()?.GetUpdateStatus?.();
        if (status) {
          if (status.updateInfo) updateCheckResult = status.updateInfo;
          if (status.state === 'downloading') isDownloadingUpdate = true;
          else if (status.state === 'ready_to_install') {
            isDownloadingUpdate = false;
            isUpdateReadyToInstall = true;
          } else if (status.state === 'error' && status.errorMessage) {
            updateErrorMessage = status.errorMessage;
          }
        }
      } catch {}
    })();

    loadStorageDrives();
    if (localSettings.enableLogs) loadLogs();

    const unsubLog = EventsOn('log:entry', (entry: any) => {
      if (entry?.id) {
        logEntries = [...logEntries.slice(-1999), entry];
        if (autoScrollLogs && logContainerEl) {
          requestAnimationFrame(() => logContainerEl?.scrollTo({ top: logContainerEl.scrollHeight }));
        }
      }
    });
    const unsubAvail = EventsOn('update:available', (info: any) => {
      if (info) updateCheckResult = info;
    });
    const unsubProg = EventsOn('update:progress', (prog: any) => {
      if (prog) {
        updateProgress = prog;
        if (prog.done && !isApplyingUpdate) {
          isDownloadingUpdate = false;
          isUpdateReadyToInstall = true;
          sound.playTab();
        }
      }
    });
    const unsubApplying = EventsOn('update:applying', () => {
      isDownloadingUpdate = false;
      isUpdateReadyToInstall = false;
      isApplyingUpdate = true;
    });
    const unsubErr = EventsOn('update:error', (err: any) => {
      isDownloadingUpdate = false;
      isApplyingUpdate = false;
      updateErrorMessage = typeof err === 'string' ? err : 'Ошибка загрузки обновления';
    });

    // Smooth zone switching: D-pad -> moves from sidebar to detail, B returns detail -> list
    const handleGoBack = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      const focusedEl = document.querySelector('.gamepad-focused');
      if (focusedEl?.closest('[data-nav-zone="detail"]')) {
        sound.playBack();
        e.preventDefault();
        e.stopImmediatePropagation();
        gamepad.focusFirstInZone('list');
      }
    };

    const handleDir = (e: CustomEvent) => {
      if (gamepad.isModalActive()) return;
      const dir = e.detail?.dir;
      const focusedEl = document.querySelector('.gamepad-focused');
      if (dir === 'RIGHT' && focusedEl?.closest('[data-nav-zone="list"]')) {
        if (gamepad.focusFirstInZone('detail')) {
          e.preventDefault();
        }
      } else if (dir === 'LEFT' && focusedEl?.closest('[data-nav-zone="detail"]')) {
        if (gamepad.focusFirstInZone('list')) {
          e.preventDefault();
        }
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (gamepad.isModalActive()) return;
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;
      const focusedEl = document.querySelector('.gamepad-focused') || document.activeElement;
      if (e.key === 'ArrowRight' && focusedEl?.closest('[data-nav-zone="list"]')) {
        if (gamepad.focusFirstInZone('detail')) e.preventDefault();
      } else if (e.key === 'ArrowLeft' && focusedEl?.closest('[data-nav-zone="detail"]')) {
        if (gamepad.focusFirstInZone('list')) e.preventDefault();
      }
    };

    window.addEventListener('app:go-back', handleGoBack as EventListener, true);
    window.addEventListener('app:gamepad-dir', handleDir as EventListener);
    window.addEventListener('keydown', handleKeyDown);
    setTimeout(() => gamepad.retryFocusZone('list'), 80);

    return () => {
      if (typeof unsubLog === 'function') unsubLog();
      if (typeof unsubAvail === 'function') unsubAvail();
      if (typeof unsubProg === 'function') unsubProg();
      if (typeof unsubApplying === 'function') unsubApplying();
      if (typeof unsubErr === 'function') unsubErr();
      window.removeEventListener('app:go-back', handleGoBack as EventListener, true);
      window.removeEventListener('app:gamepad-dir', handleDir as EventListener);
      window.removeEventListener('keydown', handleKeyDown);
    };
  });

  function selectCategory(cat: SettingsCategory) {
    sound.playFocus();
    activeCategory = cat;
    if (cat === 'logs') loadLogs();
  }
</script>

<div class="flex-1 flex h-full overflow-hidden bg-canvas text-white select-none">
  <!-- Categories Sidebar -->
  <aside data-nav-zone="list" class="relative z-20 w-72 lg:w-80 flex flex-col flex-shrink-0 h-full border-r border-white/[0.06] bg-panel">
    <div class="sidebar-accent-edge" aria-hidden="true"></div>
    <div class="px-8 pt-8 pb-6 border-b border-white/[0.04]">
      <h2 class="text-xs font-semibold uppercase tracking-wider text-muted">Настройки</h2>
    </div>

    <nav class="flex-1 px-4 py-4 space-y-1.5 overflow-y-auto">
      {#each [
        { id: 'storage', label: 'Хранилище', icon: HardDrive },
        { id: 'server', label: 'Серверы', icon: Server },
        { id: 'torrents', label: 'Торренты', icon: Magnet, count: (localSettings.torrentSources || []).length },
        { id: 'downloads', label: 'Загрузки и Консоль', icon: DownloadCloud },
        { id: 'appearance', label: 'Оформление', icon: Palette },
        ...(localSettings.enableLogs ? [{ id: 'logs', label: 'Логи', icon: Terminal, count: logEntries.length }] : []),
        { id: 'help', label: 'Справка', icon: BookOpen },
        { id: 'about', label: 'О системе', icon: Info }
      ] as item}
        {@const IconComp = item.icon}
        <button
          data-nav-item
          type="button"
          class="w-full flex items-center gap-3.5 px-4 py-3 rounded-[12px] text-sm font-bold transition-all cursor-pointer text-left {activeCategory === item.id ? 'bg-white/15 text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => selectCategory(item.id as SettingsCategory)}
        >
          <IconComp class="w-5 h-5 flex-shrink-0 {activeCategory === item.id ? 'text-sky-400' : ''}" />
          <span>{item.label}</span>
          {#if item.count && item.count > 0}
            <span class="ml-auto text-xs font-mono text-muted">{item.count}</span>
          {/if}
        </button>
      {/each}
    </nav>

    {#if saveFeedbackVisible}
      <div class="m-4 p-3 rounded-[10px] bg-emerald-500/20 text-emerald-300 text-xs font-mono font-bold flex items-center justify-center gap-2">
        <Check class="w-4 h-4" />
        <span>СОХРАНЕНО</span>
      </div>
    {/if}
  </aside>

  <!-- Right Panel -->
  <main data-nav-zone="detail" class="flex-1 h-full overflow-y-auto">
    <div class="w-full max-w-4xl xl:max-w-5xl mx-auto p-8 lg:p-12 space-y-8">
      {#if activeCategory === 'storage'}
        <BigPictureSettingsStorage
          {storageDrives}
          {isLoadingDrives}
          downloadPath={localSettings.downloadPath}
          onSetDefaultDrive={handleSetDriveAsDefault}
          onBrowseFolder={handleBrowseFolder}
          {onOpenFolder}
        />
      {:else if activeCategory === 'server'}
        <BigPictureSettingsServers
          savedServers={localSettings.savedServers}
          activeServerId={localSettings.activeServer?.id || ''}
          {selectedServer}
          {isTestingConnection}
          {testResult}
          {onImportFile}
          onAddServer={handleAddServer}
          onSelectServer={(id) => {
            sound.playFocus();
            selectedServerId = id;
            testResult = null;
          }}
          onMakeActive={handleMakeActive}
          onDeleteServer={handleDeleteServer}
          onToggleAnonymous={handleToggleAnonymous}
          onTestConnection={handleTestConn}
          onTriggerSave={triggerSave}
        />
      {:else if activeCategory === 'torrents'}
        <TorrentSourcesManager
          isBigPicture={true}
          torrentSources={localSettings.torrentSources || []}
          onSourcesChanged={(sources: any) => {
            localSettings.torrentSources = sources;
          }}
        />
      {:else if activeCategory === 'downloads'}
        <BigPictureSettingsDownloads
          bind:maxConcurrentFiles={localSettings.maxConcurrentFiles}
          bind:maxSpeedKBps={localSettings.maxSpeedKBps}
          bind:maxUploadSpeedKBps={localSettings.maxUploadSpeedKBps}
          bind:steamDeckMode={localSettings.steamDeckMode}
          bind:autoExtractArchives={localSettings.autoExtractArchives}
          bind:torrentAllowedCountries={localSettings.torrentAllowedCountries}
          bind:countryAllowLan={localSettings.countryAllowLan}
          bind:countryStrictMode={localSettings.countryStrictMode}
          onTriggerSave={triggerSave}
        />
      {:else if activeCategory === 'appearance'}
        <BigPictureSettingsAppearance
          bind:theme={localSettings.theme}
          bind:accentColor={localSettings.accentColor}
          onTriggerSave={triggerSave}
        />
      {:else if activeCategory === 'help'}
        <HelpView
          isBigPicture={true}
          onNavigateToTorrents={() => {
            sound.playSelect();
            activeCategory = 'torrents';
          }}
        />
      {:else if activeCategory === 'about'}
        <BigPictureSettingsAbout
          {appInfo}
          bind:enableLogs={localSettings.enableLogs}
          bind:autoCheckUpdates={localSettings.autoCheckUpdates}
          {isClearingCache}
          {cacheClearMessage}
          {isCheckingUpdate}
          {updateCheckResult}
          bind:updateCheckMessage
          {updateProgress}
          {isDownloadingUpdate}
          {isUpdateReadyToInstall}
          {isApplyingUpdate}
          bind:updateErrorMessage
          onCheckUpdates={handleCheckUpdates}
          onStartDownloadUpdate={handleStartDownloadUpdate}
          onApplyUpdate={handleApplyUpdate}
          onOpenReleaseUrl={(url: string) => getAppAPI()?.OpenURL?.(url)}
          onToggleAutoCheckUpdates={() => {
            sound.playSelect();
            localSettings.autoCheckUpdates = !localSettings.autoCheckUpdates;
            triggerSave();
          }}
          {onOpenConfigFolder}
          onClearCache={handleClearCache}
          onToggleLogs={() => {
            sound.playSelect();
            localSettings.enableLogs = !localSettings.enableLogs;
            triggerSave();
            if (localSettings.enableLogs) loadLogs();
          }}
          {onSwitchToDesktop}
          {onCloseApp}
        />
      {:else if activeCategory === 'logs'}
        <BigPictureSettingsLogs
          {logEntries}
          bind:exportMessage
          bind:autoScrollLogs
          bind:logContainerEl
          onClearLogs={handleClearLogs}
          onExportLogs={handleExportLogs}
        />
      {/if}
    </div>
  </main>
</div>
