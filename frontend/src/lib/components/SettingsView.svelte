<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import {
    Gear,
    HardDrive,
    Database,
    CloudArrowDown as DownloadCloud,
    Sliders,
    Info,
    Check,
    FloppyDisk as Save,
    Plus,
    Trash as Trash2,
    ArrowClockwise as RefreshCw,
    FolderOpen,
    Folder,
    Eye,
    EyeSlash as EyeOff,
    ArrowSquareOut as ExternalLink,
    CheckCircle as CheckCircle2,
    Terminal,
    DownloadSimple as Download,
    Magnet,
    BookOpen,
    Image as ImageIcon,
    UsersThree,
    X,
    Sun,
    Moon,
    Desktop,
    Bell
  } from 'phosphor-svelte';
  import {
    themeStore,
    ACCENT_PRESETS,
    getAccentLabel,
    getPresetSwatchColor,
    type ThemeMode
  } from '../stores/theme.svelte';
  import * as AppAPI from '../../../bindings/gamevault/app';
  import { EventsOn } from '../wails/runtime';
  import TorrentSourcesManager from './TorrentSourcesManager.svelte';
  import TorrentCountryFilter from './TorrentCountryFilter.svelte';
  import MetadataSettingsView from './MetadataSettingsView.svelte';
  import CommunitySettingsPanel from './community/CommunitySettingsPanel.svelte';
  import HelpView from './HelpView.svelte';

  interface StorageDrive {
    id: string;
    label: string;
    path: string;
    type: string;
    freeBytes: number;
    totalBytes: number;
    usedBytes: number;
    duckeBytes: number;
    freeGB: string;
    totalGB: string;
    usedGB: string;
    duckeGB: string;
    isDefault: boolean;
  }

  interface ServerConfig {
    id: string;
    name: string;
    host: string;
    port: number;
    protocol: string;
    user: string;
    password?: string;
    remoteDir: string;
    isActive: boolean;
  }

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
    enableTorrentUtp?: boolean;
    torrentUtpConfigured?: boolean;
    autoCheckUpdates?: boolean;
    activeServer?: ServerConfig;
    savedServers: ServerConfig[];
    torrentSources?: any[];
    torrentAllowedCountries?: string[];
    countryAllowLan?: boolean;
    countryStrictMode?: boolean;
    countryPolicyConfigured?: boolean;
    community?: any;
    notifications?: NotificationSettings;
  }

  interface NotificationSettings {
    enabled: boolean;
    downloadComplete: boolean;
    directMessages: boolean;
    roomMentions: boolean;
    roomAllMessages: boolean;
    sound: boolean;
    onlyWhenInactive: boolean;
    configured?: boolean;
  }

  type SettingsTab = 'storage' | 'server' | 'torrents' | 'community' | 'downloads' | 'metadata' | 'interface' | 'notifications' | 'logs' | 'help' | 'about';

  interface MetadataProgressProp {
    isSyncing: boolean;
    isPaused?: boolean;
    current: number;
    total: number;
    currentGame?: string;
    speedPerMin?: number;
    etaSeconds?: number;
  }

  let {
    settings = null,
    metadataProgress = { isSyncing: false, isPaused: false, current: 0, total: 0, currentGame: '', speedPerMin: 0, etaSeconds: 0 },
    activeSubTab = $bindable('storage' as SettingsTab),
    onSaveSettings = (s: AppSettings) => {},
    onImportFile = async () => {},
    onTestConnection = async (srv: ServerConfig): Promise<{ success: boolean; protocolUsed?: string; errorMessage?: string }> => ({ success: false }),
    onSelectFolder = async (): Promise<string> => '',
    onOpenFolder = (path: string) => {},
    onOpenConfigFolder = async () => {},
    onClearMetadataCache = async (): Promise<number> => 0
  }: {
    settings?: AppSettings | null;
    metadataProgress?: MetadataProgressProp;
    activeSubTab?: SettingsTab;
    onSaveSettings?: (s: AppSettings) => void;
    onImportFile?: () => Promise<void>;
    onTestConnection?: (srv: ServerConfig) => Promise<{ success: boolean; protocolUsed?: string; errorMessage?: string; cleanedHost?: string; cleanedDir?: string; cleanedPort?: number }>;
    onSelectFolder?: () => Promise<string>;
    onOpenFolder?: (path: string) => void;
    onOpenConfigFolder?: () => Promise<void>;
    onClearMetadataCache?: () => Promise<number>;
  } = $props();

  $effect(() => {
    if ((activeSubTab as string) === 'cache') {
      activeSubTab = 'metadata';
    }
    if (activeSubTab === 'logs') {
      loadLogs();
    }
  });

  let localSettings = $state<AppSettings>({
    downloadPath: 'C:\\Ducke',
    maxConcurrentFiles: 4,
    maxSpeedKBps: 0,
    maxUploadSpeedKBps: 0,
    theme: 'dark',
    accentColor: 'steam',
    steamDeckMode: false,
    steamApiKey: '',
    enableLogs: false,
    autoExtractArchives: true,
    enableTorrentUtp: false,
    torrentUtpConfigured: true,
    autoCheckUpdates: true,
    savedServers: [],
    torrentSources: [],
    torrentAllowedCountries: [],
    countryAllowLan: true,
    countryStrictMode: false,
    countryPolicyConfigured: true,
    notifications: {
      enabled: true,
      downloadComplete: true,
      directMessages: true,
      roomMentions: true,
      roomAllMessages: false,
      sound: true,
      onlyWhenInactive: false,
      configured: true
    },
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
  let isSaved = $state<boolean>(false);
  let showPassword = $state<boolean>(false);
  let isClearingCache = $state<boolean>(false);
  let cacheClearMessage = $state<string | null>(null);
  let notifyTestFeedback = $state<string | null>(null);
  let isTestingNotify = $state<boolean>(false);

  async function handleTestNotification() {
    if (isTestingNotify) return;
    isTestingNotify = true;
    notifyTestFeedback = null;
    try {
      await AppAPI.TestNotification();
      notifyTestFeedback = 'Тестовое уведомление отправлено';
    } catch (e: any) {
      notifyTestFeedback = e?.message || 'Не удалось отправить уведомление';
    } finally {
      isTestingNotify = false;
      setTimeout(() => {
        notifyTestFeedback = null;
      }, 3000);
    }
  }

  function updateNotificationFlag(key: keyof NotificationSettings) {
    if (!localSettings.notifications) {
      localSettings.notifications = {
        enabled: true,
        downloadComplete: true,
        directMessages: true,
        roomMentions: true,
        roomAllMessages: false,
        sound: true,
        onlyWhenInactive: false,
        configured: true
      };
    }
    localSettings.notifications = {
      ...localSettings.notifications,
      [key]: !localSettings.notifications[key],
      configured: true
    };
    handleSave();
  }

  // Updater state
  interface UpdateInfo {
    currentVersion: string;
    latestVersion: string;
    hasUpdate: boolean;
    releaseNotes: string;
    releaseName: string;
    releaseDate?: string;
    releaseUrl?: string;
    downloadUrl?: string;
    assetName?: string;
    assetSize?: number;
    assetMissing?: boolean;
  }

  interface UpdateProgress {
    downloadedBytes: number;
    totalBytes: number;
    percent: number;
    speedBytesPerSec: number;
    done: boolean;
    error?: string;
  }

  let isCheckingUpdate = $state<boolean>(false);
  let updateCheckResult = $state<UpdateInfo | null>(null);
  let updateCheckMessage = $state<string | null>(null);
  let updateProgress = $state<UpdateProgress | null>(null);
  let isDownloadingUpdate = $state<boolean>(false);
  let isUpdateReadyToInstall = $state<boolean>(false);
  let isApplyingUpdate = $state<boolean>(false);
  let updateErrorMessage = $state<string | null>(null);

  async function handleCheckUpdates() {
    isCheckingUpdate = true;
    updateCheckMessage = null;
    updateErrorMessage = null;
    try {
      const res = await AppAPI.CheckForUpdates();

      if (res) {
        updateCheckResult = res;
        if (res.hasUpdate && res.downloadUrl) {
          updateCheckMessage = null;
        } else if (res.assetMissing) {
          updateCheckMessage = null;
        } else {
          updateCheckMessage = `Установлена актуальная версия (v${res.currentVersion || appInfo.version})`;
        }
      } else {
        updateCheckMessage = 'Нет доступных обновлений';
      }
    } catch (e: any) {
      console.warn('Check updates error:', e);
      updateErrorMessage = e?.message || 'Не удалось связаться с сервером обновлений';
    } finally {
      isCheckingUpdate = false;
    }
  }

  async function handleStartDownloadUpdate() {
    isDownloadingUpdate = true;
    isApplyingUpdate = false;
    updateErrorMessage = null;
    updateProgress = {
      downloadedBytes: 0,
      totalBytes: updateCheckResult?.assetSize || 0,
      percent: 0,
      speedBytesPerSec: 0,
      done: false
    };

    try {
      await AppAPI.StartAutoUpdate();
    } catch (e: any) {
      isDownloadingUpdate = false;
      isApplyingUpdate = false;
      updateErrorMessage = e?.message || 'Ошибка запуска обновления';
    }
  }

  async function handleApplyUpdate() {
    try {
      await AppAPI.ApplyUpdateAndRestart();
    } catch (e: any) {
      updateErrorMessage = e?.message || 'Ошибка применения обновления';
    }
  }

  // Logging state
  interface LogEntry {
    id: number;
    timestamp: string;
    level: string;
    source: string;
    message: string;
  }

  let logEntries = $state<LogEntry[]>([]);
  let selectedLogLevel = $state<string>('ALL');
  let logSearchQuery = $state<string>('');
  let autoScrollLogs = $state<boolean>(true);
  let logContainerEl = $state<HTMLDivElement | null>(null);
  let exportMessage = $state<string | null>(null);

  async function loadLogs() {
    try {
      const entries = await AppAPI.GetLogs();
      logEntries = Array.isArray(entries) ? entries : [];
      if (autoScrollLogs && logContainerEl) {
        setTimeout(() => {
          logContainerEl?.scrollTo({ top: logContainerEl.scrollHeight });
        }, 50);
      }
    } catch {
      logEntries = [];
    }
  }

  async function handleClearLogs() {
    try {
      await AppAPI.ClearLogs();
      logEntries = [];
    } catch (e) {
      console.error(e);
    }
  }

  async function handleExportLogs() {
    try {
      const exportedPath = await AppAPI.ExportLogs('');
      if (exportedPath) {
        exportMessage = `Сохранено в: ${exportedPath}`;
        setTimeout(() => (exportMessage = null), 5000);
        return;
      }
    } catch (err) {
      // Fallback: download via browser blob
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

  let displayedLogs = $derived.by(() => {
    let list = logEntries;
    if (selectedLogLevel !== 'ALL') {
      list = list.filter((e) => e.level === selectedLogLevel);
    }
    if (logSearchQuery.trim()) {
      const q = logSearchQuery.toLowerCase().trim();
      list = list.filter((e) =>
        e.message.toLowerCase().includes(q) ||
        e.source.toLowerCase().includes(q) ||
        e.timestamp.toLowerCase().includes(q)
      );
    }
    return list;
  });

  // Speed limit presets in KB/s (0 = unlimited)
  const speedPresets = [
    { label: 'Без лимита', value: 0 },
    { label: '10 МБ/с', value: 10240 },
    { label: '25 МБ/с', value: 25600 },
    { label: '50 МБ/с', value: 51200 },
    { label: '100 МБ/с', value: 102400 }
  ];

  $effect(() => {
    if (settings) {
      const current = settings;
      untrack(() => {
        const savedServers = Array.isArray(current.savedServers) && current.savedServers.length > 0
          ? current.savedServers.map(s => ({ ...s }))
          : current.activeServer
            ? [{ ...current.activeServer, isActive: true }]
            : [];

        const activeServer = current.activeServer
          ? { ...current.activeServer }
          : savedServers.length > 0
            ? { ...savedServers[0] }
            : {
                id: 'srv_1',
                name: 'Основной сервер',
                host: '',
                port: 2022,
                protocol: 'sftp',
                user: '',
                password: '',
                remoteDir: '/public',
                isActive: true
              };

        localSettings = {
          downloadPath: current.downloadPath || 'C:\\Ducke',
          maxConcurrentFiles: current.maxConcurrentFiles || 4,
          maxSpeedKBps: current.maxSpeedKBps || 0,
          maxUploadSpeedKBps: current.maxUploadSpeedKBps || 0,
          theme: current.theme || 'dark',
          accentColor: current.accentColor || 'steam',
          steamDeckMode: !!current.steamDeckMode,
          steamApiKey: current.steamApiKey || '',
          enableLogs: !!current.enableLogs,
          autoExtractArchives: current.autoExtractArchives !== undefined ? !!current.autoExtractArchives : true,
          enableTorrentUtp: current.enableTorrentUtp !== undefined ? !!current.enableTorrentUtp : false,
          torrentUtpConfigured: current.torrentUtpConfigured !== undefined ? !!current.torrentUtpConfigured : true,
          autoCheckUpdates: current.autoCheckUpdates !== undefined ? !!current.autoCheckUpdates : true,
          savedServers,
          activeServer,
          torrentSources: Array.isArray(current.torrentSources) ? current.torrentSources.map((s: any) => ({ ...s })) : [],
          torrentAllowedCountries: Array.isArray(current.torrentAllowedCountries) ? [...current.torrentAllowedCountries] : [],
          countryAllowLan: current.countryAllowLan !== undefined ? !!current.countryAllowLan : true,
          countryStrictMode: !!current.countryStrictMode,
          countryPolicyConfigured: true,
          community: current.community
            ? {
                ...current.community,
                signalingServers: Array.isArray(current.community.signalingServers)
                  ? [...current.community.signalingServers]
                  : []
              }
            : undefined,
          notifications: current.notifications
            ? {
                enabled: current.notifications.enabled !== undefined ? !!current.notifications.enabled : true,
                downloadComplete: current.notifications.downloadComplete !== undefined ? !!current.notifications.downloadComplete : true,
                directMessages: current.notifications.directMessages !== undefined ? !!current.notifications.directMessages : true,
                roomMentions: current.notifications.roomMentions !== undefined ? !!current.notifications.roomMentions : true,
                roomAllMessages: !!current.notifications.roomAllMessages,
                sound: current.notifications.sound !== undefined ? !!current.notifications.sound : true,
                onlyWhenInactive: !!current.notifications.onlyWhenInactive,
                configured: true
              }
            : {
                enabled: true,
                downloadComplete: true,
                directMessages: true,
                roomMentions: true,
                roomAllMessages: false,
                sound: true,
                onlyWhenInactive: false,
                configured: true
              }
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
    const found = servers.find(s => s.id === selectedServerId);
    return found || servers[0] || localSettings.activeServer || null;
  });

  async function loadStorageDrives() {
    isLoadingDrives = true;
    try {
      const drives = await AppAPI.GetStorageDrives();
      if (Array.isArray(drives) && drives.length > 0) {
        storageDrives = drives;
      }
    } catch (e) {
      console.warn('Failed to load storage drives:', e);
    } finally {
      isLoadingDrives = false;
    }
  }

  onMount(() => {
    (async () => {
      try {
        const info = await AppAPI.GetAppInfo();
        if (info) appInfo = info;
      } catch (e) {
        console.warn('Failed to get app info:', e);
      }

      try {
        const status = await AppAPI.GetUpdateStatus();
        if (status) {
          if (status.updateInfo) {
            updateCheckResult = status.updateInfo;
          }
          if (status.state === 'downloading') {
            isDownloadingUpdate = true;
          } else if (status.state === 'ready_to_install') {
            isDownloadingUpdate = false;
            isUpdateReadyToInstall = true;
          } else if (status.state === 'error' && status.errorMessage) {
            updateErrorMessage = status.errorMessage;
          }
        }
      } catch (e) {
        console.warn('Failed to get update status:', e);
      }
    })();

    loadStorageDrives();

    if (localSettings.enableLogs) {
      loadLogs();
    }

    const unsubLogEntry = EventsOn('log:entry', (entry: any) => {
      if (entry && entry.id) {
        logEntries = [...logEntries.slice(-499), entry];
        if (autoScrollLogs && logContainerEl) {
          requestAnimationFrame(() => {
            logContainerEl?.scrollTo({ top: logContainerEl.scrollHeight });
          });
        }
      }
    });

    const unsubUpdateAvail = EventsOn('update:available', (info: any) => {
      if (info) {
        updateCheckResult = info;
      }
    });

    const unsubUpdateProg = EventsOn('update:progress', (prog: any) => {
      if (prog) {
        updateProgress = prog;
        if (prog.done && !isApplyingUpdate) {
          isDownloadingUpdate = false;
          isUpdateReadyToInstall = true;
        }
      }
    });

    const unsubUpdateApplying = EventsOn('update:applying', () => {
      isDownloadingUpdate = false;
      isUpdateReadyToInstall = false;
      isApplyingUpdate = true;
    });

    const unsubUpdateErr = EventsOn('update:error', (err: any) => {
      isDownloadingUpdate = false;
      isApplyingUpdate = false;
      updateErrorMessage = typeof err === 'string' ? err : 'Ошибка загрузки обновления';
    });

    return () => {
      if (typeof unsubLogEntry === 'function') unsubLogEntry();
      if (typeof unsubUpdateAvail === 'function') unsubUpdateAvail();
      if (typeof unsubUpdateProg === 'function') unsubUpdateProg();
      if (typeof unsubUpdateApplying === 'function') unsubUpdateApplying();
      if (typeof unsubUpdateErr === 'function') unsubUpdateErr();
    };
  });

  async function handleBrowseFolder() {
    let selected = await onSelectFolder();
    if (selected) {
      // Normalize drive roots (e.g. "F:\" -> "F:\Ducke")
      if (/^[a-zA-Z]:\\?$/.test(selected)) {
        selected = `${selected[0].toUpperCase()}:\\Ducke`;
      }
      localSettings.downloadPath = selected;
      handleSave();
      loadStorageDrives();
    }
  }

  function handleSetDriveAsDefault(drive: StorageDrive) {
    let target = drive.path;
    // Normalize Windows drive roots (e.g. "C:\", "D:\", "F:\", "C:")
    if (/^[a-zA-Z]:\\?$/.test(target)) {
      const letter = target[0].toUpperCase();
      target = `${letter}:\\Ducke`;
    } else if (drive.type === 'internal' && (target === '/home' || target === '/' || target.startsWith('/home/'))) {
      target = '/home/deck/Games/Ducke';
    } else if (drive.type === 'sdcard' || drive.type === 'removable') {
      target = `${drive.path.replace(/\/+$/, '')}/Games/Ducke`;
    } else {
      target = `${drive.path.replace(/[\\/]+$/, '')}/Ducke`;
    }
    localSettings.downloadPath = target;
    handleSave();
    loadStorageDrives();
  }

  function handleAddServer() {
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
    if (newServer.isActive) {
      localSettings.activeServer = { ...newServer };
    }
    handleSave();
  }

  function handleSelectServer(id: string) {
    selectedServerId = id;
    testResult = null;
  }

  function handleMakeServerActive(srv: ServerConfig) {
    localSettings.savedServers = localSettings.savedServers.map(s => ({
      ...s,
      isActive: s.id === srv.id
    }));
    localSettings.activeServer = { ...srv, isActive: true };
    handleSave();
  }

  function handleDeleteServer(srv: ServerConfig) {
    if (localSettings.savedServers.length <= 1) return;
    const remaining = localSettings.savedServers.filter(s => s.id !== srv.id);
    localSettings.savedServers = remaining;

    if (localSettings.activeServer?.id === srv.id && remaining.length > 0) {
      remaining[0].isActive = true;
      localSettings.activeServer = { ...remaining[0] };
    }

    selectedServerId = remaining[0]?.id || '';
    handleSave();
  }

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

    // Extract path if present (e.g. ftp.matrixgames.com/pub/ or server/dir)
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

    // Extract credentials user:pass@host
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

    // Extract port :21
    const portMatch = raw.match(/:(\d+)$/);
    if (portMatch) {
      srv.port = parseInt(portMatch[1], 10);
      raw = raw.slice(0, -portMatch[0].length);
    }

    srv.host = raw.replace(/^[/\\:]+|[/\\:]+$/g, '').trim();
  }

  let isAnonymous = $derived.by(() => {
    if (!selectedServer) return false;
    const u = (selectedServer.user || '').trim().toLowerCase();
    return u === 'anonymous' || u === 'guest';
  });

  function toggleAnonymous() {
    if (!selectedServer) return;
    if (isAnonymous) {
      selectedServer.user = '';
      selectedServer.password = '';
    } else {
      selectedServer.user = 'anonymous';
      selectedServer.password = 'anonymous@';
    }
    handleServerFieldChange();
  }

  function handleServerFieldChange() {
    if (!selectedServer) return;
    sanitizeServerInput(selectedServer);
    // Keep savedServers and activeServer in sync
    const idx = localSettings.savedServers.findIndex(s => s.id === selectedServer.id);
    if (idx !== -1) {
      localSettings.savedServers[idx] = { ...selectedServer };
    }
    if (localSettings.activeServer?.id === selectedServer.id) {
      localSettings.activeServer = { ...selectedServer, isActive: true };
    }
  }

  async function handleTestConn() {
    if (!selectedServer) return;
    sanitizeServerInput(selectedServer);
    isTestingConnection = true;
    testResult = null;
    try {
      const res = await onTestConnection(selectedServer);
      if (res.cleanedHost && selectedServer) {
        selectedServer.host = res.cleanedHost;
      }
      if (res.cleanedDir && selectedServer && (!selectedServer.remoteDir || selectedServer.remoteDir === '/')) {
        selectedServer.remoteDir = res.cleanedDir;
      }
      if (res.cleanedPort && selectedServer) {
        selectedServer.port = res.cleanedPort;
      }
      handleServerFieldChange();

      if (res.success) {
        testResult = {
          success: true,
          message: `Соединение успешно (${(res.protocolUsed || selectedServer.protocol).toUpperCase()})`
        };
      } else {
        testResult = {
          success: false,
          message: res.errorMessage || 'Не удалось подключиться'
        };
      }
    } catch (e: any) {
      testResult = {
        success: false,
        message: e?.message || 'Ошибка соединения'
      };
    } finally {
      isTestingConnection = false;
    }
  }

  async function handleClearCache() {
    isClearingCache = true;
    cacheClearMessage = null;
    try {
      const count = await onClearMetadataCache();
      cacheClearMessage = `Кэш успешно очищен (${count} записей перепроверено)`;
      setTimeout(() => {
        cacheClearMessage = null;
      }, 4000);
    } catch (e: any) {
      cacheClearMessage = `Ошибка очистки: ${e?.message || e}`;
    } finally {
      isClearingCache = false;
    }
  }

  function handleSetTheme(mode: ThemeMode) {
    localSettings.theme = mode;
    themeStore.apply(mode, localSettings.accentColor);
    handleSave();
  }

  function handleSetAccent(accent: string) {
    localSettings.accentColor = accent;
    themeStore.apply(localSettings.theme as ThemeMode, accent);
    handleSave();
  }

  function handleSave() {
    handleServerFieldChange();
    onSaveSettings(localSettings);
    isSaved = true;
    setTimeout(() => {
      isSaved = false;
    }, 2000);
  }

  function formatBytesReadable(bytes: number): string {
    if (!bytes || bytes <= 0) return '0 МБ';
    const gb = bytes / (1024 * 1024 * 1024);
    if (gb >= 1) return `${gb.toFixed(2)} ГБ`;
    const mb = bytes / (1024 * 1024);
    return `${mb.toFixed(2)} МБ`;
  }
</script>

<!-- SteamOS Flat Borderless Settings Shell -->
<div class="flex-1 flex h-full overflow-hidden bg-canvas text-white font-sans select-none">
  
  <!-- Left Navigation Column -->
  <aside data-nav-zone="list" class="relative z-20 w-[228px] lg:w-[244px] flex flex-col flex-shrink-0 h-full select-none bg-canvas">
    <div class="sidebar-accent-edge" aria-hidden="true"></div>
    <!-- Top Header -->
    <div class="px-4 pt-5 pb-3 flex-shrink-0">
      <div class="flex items-center gap-2">
        <Gear size={15} weight="regular" class="text-white/40" />
        <h1 class="text-[12px] font-medium uppercase tracking-wider text-white/45">Настройки</h1>
      </div>
    </div>

    <!-- Category Nav Items -->
    <nav class="flex-1 px-2.5 space-y-0.5 overflow-y-auto custom-scrollbar">
      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'storage' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'storage')}
      >
        {#if activeSubTab === 'storage'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <HardDrive size={16} weight={activeSubTab === 'storage' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'storage' ? 'text-accent' : 'text-white/40'}" />
        <span>Хранилище</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'server' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'server')}
      >
        {#if activeSubTab === 'server'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <Database size={16} weight={activeSubTab === 'server' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'server' ? 'text-accent' : 'text-white/40'}" />
        <span>Серверы</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'torrents' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'torrents')}
      >
        {#if activeSubTab === 'torrents'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <Magnet size={16} weight={activeSubTab === 'torrents' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'torrents' ? 'text-accent' : 'text-white/40'}" />
        <span>Торренты</span>
        {#if (localSettings.torrentSources || []).length > 0}
          <span class="ml-auto text-[10.5px] font-mono text-white/45 bg-white/[0.05] px-1.5 py-0.5 rounded-[4px] tabular-nums">
            {(localSettings.torrentSources || []).length}
          </span>
        {/if}
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'community' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'community')}
      >
        {#if activeSubTab === 'community'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <UsersThree size={16} weight={activeSubTab === 'community' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'community' ? 'text-accent' : 'text-white/40'}" />
        <span>Сообщество</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'downloads' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'downloads')}
      >
        {#if activeSubTab === 'downloads'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <DownloadCloud size={16} weight={activeSubTab === 'downloads' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'downloads' ? 'text-accent' : 'text-white/40'}" />
        <span>Загрузки</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'metadata' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'metadata')}
      >
        {#if activeSubTab === 'metadata'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <ImageIcon size={16} weight={activeSubTab === 'metadata' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'metadata' ? 'text-accent' : 'text-white/40'}" />
        <span>Метаданные</span>
        {#if metadataProgress.isPaused}
          <span class="ml-auto w-1.5 h-1.5 rounded-full bg-amber-400 flex-shrink-0" title="На паузе"></span>
        {:else if metadataProgress.isSyncing}
          <span class="ml-auto w-1.5 h-1.5 rounded-full bg-accent flex-shrink-0" title="Синхронизация"></span>
        {/if}
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'interface' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'interface')}
      >
        {#if activeSubTab === 'interface'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <Sliders size={16} weight={activeSubTab === 'interface' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'interface' ? 'text-accent' : 'text-white/40'}" />
        <span>Интерфейс</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'notifications' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'notifications')}
      >
        {#if activeSubTab === 'notifications'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <Bell size={16} weight={activeSubTab === 'notifications' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'notifications' ? 'text-accent' : 'text-white/40'}" />
        <span>Уведомления</span>
      </button>

      {#if localSettings.enableLogs}
        <button
          data-nav-item
          type="button"
          class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'logs' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
          onclick={() => {
            activeSubTab = 'logs';
            loadLogs();
          }}
        >
          {#if activeSubTab === 'logs'}
            <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
          {/if}
          <Terminal size={16} weight={activeSubTab === 'logs' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'logs' ? 'text-accent' : 'text-white/40'}" />
          <span>Логи</span>
          {#if logEntries.length > 0}
            <span class="ml-auto text-[10.5px] font-mono text-white/45 bg-white/[0.05] px-1.5 py-0.5 rounded-[4px] tabular-nums">
              {logEntries.length}
            </span>
          {/if}
        </button>
      {/if}

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'help' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'help')}
      >
        {#if activeSubTab === 'help'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <BookOpen size={16} weight={activeSubTab === 'help' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'help' ? 'text-accent' : 'text-white/40'}" />
        <span>Справка</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="relative w-full flex items-center gap-2.5 px-3 py-2 rounded-[7px] text-[13px] transition-colors duration-150 cursor-pointer text-left {activeSubTab === 'about' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.04]'}"
        onclick={() => (activeSubTab = 'about')}
      >
        {#if activeSubTab === 'about'}
          <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
        {/if}
        <Info size={16} weight={activeSubTab === 'about' ? 'fill' : 'regular'} class="flex-shrink-0 {activeSubTab === 'about' ? 'text-accent' : 'text-white/40'}" />
        <span>О программе</span>
      </button>
    </nav>

    <!-- Save Action -->
    <div class="p-3 flex-shrink-0">
      <button
        data-nav-item
        type="button"
        class="w-full h-9 px-3 rounded-[6px] text-xs font-medium flex items-center justify-center gap-2 cursor-pointer transition-colors duration-150 {isSaved ? 'bg-emerald-500/20 text-emerald-300' : 'bg-white text-canvas hover:bg-white/90'}"
        onclick={handleSave}
      >
        {#if isSaved}
          <Check size={14} weight="bold" />
          <span>Сохранено</span>
        {:else}
          <Save size={14} weight="bold" />
          <span>Сохранить настройки</span>
        {/if}
      </button>
    </div>
  </aside>

  <!-- Right Settings Content (Pure Flat Layout) -->
  <main data-nav-zone="detail" class="flex-1 h-full overflow-y-auto custom-scrollbar bg-transparent">
    <div class="w-full max-w-3xl px-6 py-7 lg:px-10 pb-20">
    
    <!-- 1. STORAGE -->
    {#if activeSubTab === 'storage'}
      <div class="space-y-6">
        <div class="flex items-center justify-between gap-4">
          <h2 class="text-lg font-semibold text-white tracking-tight">Хранилище</h2>
          <button
            data-nav-item
            type="button"
            class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/85 hover:text-white font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
            onclick={handleBrowseFolder}
          >
            <Folder class="w-3.5 h-3.5 text-white/60" />
            <span>Выбрать папку</span>
          </button>
        </div>

        <div class="space-y-7">
          {#if isLoadingDrives}
            <div class="py-6 flex items-center gap-3 text-xs text-white/50">
              <RefreshCw class="w-4 h-4 animate-spin text-accent" />
              <span>Поиск дисков...</span>
            </div>
          {:else if storageDrives.length === 0}
            <div class="space-y-3">
              <div class="flex items-center gap-2.5">
                <HardDrive class="w-4 h-4 text-accent" />
                <span class="text-[13.5px] font-medium text-white">Основное хранилище</span>
                <span class="px-2 py-0.5 rounded-[4px] bg-accent/15 text-accent text-[10.5px] font-medium">
                  Основной
                </span>
              </div>

              <div class="text-xs text-white/60">
                Папка загрузок: <span class="text-white/90 font-mono">{localSettings.downloadPath}</span>
              </div>

              <div class="pt-1 flex items-center gap-2">
                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
                  onclick={handleBrowseFolder}
                >
                  <Folder class="w-3.5 h-3.5 text-white/60" />
                  <span>Выбрать папку</span>
                </button>

                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-[11.5px] text-white/70 hover:text-white font-medium transition-colors duration-150 cursor-pointer"
                  onclick={() => onOpenFolder(localSettings.downloadPath)}
                >
                  Открыть папку
                </button>
              </div>
            </div>
          {:else}
            {#each storageDrives as drive}
              {@const total = drive.totalBytes || 1}
              {@const duckePct = Math.min(100, Math.max(0, (drive.duckeBytes / total) * 100))}
              {@const otherBytes = Math.max(0, (drive.usedBytes - drive.duckeBytes))}
              {@const otherPct = Math.min(100 - duckePct, Math.max(0, (otherBytes / total) * 100))}

              <div class="space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex items-center gap-2.5">
                    <HardDrive class="w-4 h-4 text-accent" />
                    <span class="text-[13.5px] font-medium text-white">{drive.label}</span>
                    {#if drive.isDefault}
                      <span class="px-2 py-0.5 rounded-[4px] bg-accent/15 text-accent text-[10.5px] font-medium">
                        Основной
                      </span>
                    {/if}
                  </div>

                  <div class="text-xs text-white/45">
                    <span class="text-white font-mono font-medium tabular-nums">{drive.freeGB}</span> свободно из <span class="font-mono tabular-nums text-white/65">{drive.totalGB}</span>
                  </div>
                </div>

                <div class="text-[11.5px] font-mono text-white/35 truncate">
                  {drive.isDefault ? localSettings.downloadPath : drive.path}
                </div>

                <div class="w-full h-1.5 rounded-full bg-white/[0.06] overflow-hidden flex">
                  {#if duckePct > 0}
                    <div class="h-full bg-accent" style="width: {duckePct}%;"></div>
                  {/if}
                  {#if otherPct > 0}
                    <div class="h-full bg-white/25" style="width: {otherPct}%;"></div>
                  {/if}
                </div>

                <div class="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs">
                  {#if drive.duckeBytes > 0}
                    <div class="flex items-center gap-1.5">
                      <span class="w-2 h-2 rounded-full bg-accent"></span>
                      <span class="text-white/80">Ducke</span>
                      <span class="text-white/45 font-mono tabular-nums">({drive.duckeGB})</span>
                    </div>
                  {/if}

                  <div class="flex items-center gap-1.5">
                    <span class="w-2 h-2 rounded-full bg-white/25"></span>
                    <span class="text-white/80">Другое</span>
                    <span class="text-white/45 font-mono tabular-nums">({formatBytesReadable(otherBytes)})</span>
                  </div>

                  <div class="flex items-center gap-1.5">
                    <span class="w-2 h-2 rounded-full bg-white/10"></span>
                    <span class="text-white/80">Свободно</span>
                    <span class="text-white/45 font-mono tabular-nums">({drive.freeGB})</span>
                  </div>
                </div>

                <div class="pt-1 flex flex-wrap items-center gap-2">
                  {#if !drive.isDefault}
                    <button
                      data-nav-item
                      type="button"
                      class="h-7 px-3 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
                      onclick={() => handleSetDriveAsDefault(drive)}
                    >
                      Сделать основным
                    </button>
                  {/if}

                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
                    onclick={handleBrowseFolder}
                  >
                    Выбрать папку
                  </button>

                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
                    onclick={() => onOpenFolder(drive.isDefault ? localSettings.downloadPath : drive.path)}
                  >
                    Открыть
                  </button>
                </div>
              </div>
            {/each}
          {/if}
        </div>
      </div>

    <!-- 2. SERVERS -->
    {:else if activeSubTab === 'server'}
      <div class="space-y-6">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2 class="text-lg font-semibold text-white tracking-tight">Серверы FTP / SFTP</h2>

          <div class="flex items-center gap-2">
            <button
              data-nav-item
              type="button"
              class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
              onclick={() => onImportFile()}
            >
              Импорт FileZilla
            </button>

            <button
              data-nav-item
              type="button"
              class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
              onclick={handleAddServer}
            >
              <Plus class="w-3.5 h-3.5" />
              <span>Добавить</span>
            </button>
          </div>
        </div>

        <!-- Server Selector Pills -->
        {#if localSettings.savedServers.length > 0}
          <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar pb-0.5">
            {#each localSettings.savedServers as srv (srv.id)}
              {@const isSelected = selectedServer?.id === srv.id}
              {@const isActive = localSettings.activeServer?.id === srv.id}
              <button
                data-nav-item
                type="button"
                class="h-8 px-3.5 rounded-[6px] text-xs transition-colors duration-150 cursor-pointer flex items-center gap-2 flex-shrink-0 {isSelected ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/60 hover:text-white'}"
                onclick={() => handleSelectServer(srv.id)}
              >
                <span>{srv.name || srv.host || 'Сервер'}</span>
                {#if isActive}
                  <span class="w-1.5 h-1.5 rounded-full bg-emerald-400" title="Активный"></span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}

        <!-- Selected Server Editor -->
        {#if selectedServer}
          <div class="space-y-5">
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-2">
                {#if localSettings.activeServer?.id === selectedServer.id}
                  <div class="flex items-center gap-1.5 px-2.5 py-1 rounded-[6px] bg-emerald-500/15 text-emerald-300 text-[11.5px] font-medium">
                    <CheckCircle2 class="w-3.5 h-3.5" />
                    <span>Активный</span>
                  </div>
                {:else}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer transition-colors duration-150"
                    onclick={() => handleMakeServerActive(selectedServer)}
                  >
                    Сделать активным
                  </button>
                {/if}
              </div>

              {#if localSettings.savedServers.length > 1}
                <button
                  data-nav-item
                  type="button"
                  class="h-7 px-2.5 rounded-[6px] text-xs text-white/45 hover:text-rose-300 hover:bg-rose-500/15 transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
                  onclick={() => handleDeleteServer(selectedServer)}
                >
                  <Trash2 class="w-3.5 h-3.5" />
                  <span>Удалить</span>
                </button>
              {/if}
            </div>

            <div class="space-y-3">
              <!-- Server Name -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Название</span>
                <input
                  data-nav-item
                  type="text"
                  bind:value={selectedServer.name}
                  onchange={handleSave}
                  placeholder="Основной SFTP"
                  class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 text-xs focus:outline-none transition-colors duration-150"
                />
              </div>

              <!-- Protocol -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Протокол</span>
                <div class="flex items-center gap-1.5">
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3.5 text-xs rounded-[6px] cursor-pointer transition-colors duration-150 font-mono {selectedServer.protocol === 'sftp' ? 'bg-white text-canvas font-medium' : 'text-white/55 hover:text-white bg-white/[0.04] hover:bg-white/[0.08]'}"
                    onclick={() => {
                      if (selectedServer) {
                        selectedServer.protocol = 'sftp';
                        if (selectedServer.port === 21) selectedServer.port = 2022;
                        handleSave();
                      }
                    }}
                  >
                    SFTP
                  </button>
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3.5 text-xs rounded-[6px] cursor-pointer transition-colors duration-150 font-mono {selectedServer.protocol === 'ftp' ? 'bg-white text-canvas font-medium' : 'text-white/55 hover:text-white bg-white/[0.04] hover:bg-white/[0.08]'}"
                    onclick={() => {
                      if (selectedServer) {
                        selectedServer.protocol = 'ftp';
                        if (selectedServer.port === 2022) selectedServer.port = 21;
                        handleSave();
                      }
                    }}
                  >
                    FTP
                  </button>
                </div>
              </div>

              <!-- Host -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Хост / IP</span>
                <input
                  data-nav-item
                  type="text"
                  bind:value={selectedServer.host}
                  onchange={handleSave}
                  onblur={handleSave}
                  placeholder="192.168.1.100"
                  class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                />
              </div>

              <!-- Port -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Порт</span>
                <input
                  data-nav-item
                  type="number"
                  bind:value={selectedServer.port}
                  onchange={handleSave}
                  class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white font-mono text-xs focus:outline-none transition-colors duration-150 tabular-nums"
                />
              </div>

              <!-- Anonymous Login Toggle -->
              <div class="flex items-center justify-between gap-4 py-1 text-xs">
                <span class="text-white/75">Анонимный вход</span>
                <button
                  data-nav-item
                  type="button"
                  aria-label="Анонимный вход"
                  class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {isAnonymous ? 'bg-accent' : 'bg-white/[0.10]'}"
                  onclick={() => {
                    toggleAnonymous();
                    handleSave();
                  }}
                >
                  <span
                    class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {isAnonymous ? 'left-[22px]' : 'left-[3px]'}"
                  ></span>
                </button>
              </div>

              <!-- User -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Пользователь</span>
                {#if isAnonymous}
                  <span class="px-2.5 py-1 rounded-[6px] bg-white/[0.04] text-white/75 font-mono text-xs">
                    anonymous
                  </span>
                {:else}
                  <input
                    data-nav-item
                    type="text"
                    bind:value={selectedServer.user}
                    onchange={handleSave}
                    placeholder="Логин"
                    class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                  />
                {/if}
              </div>

              <!-- Password -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Пароль</span>
                {#if isAnonymous}
                  <span class="text-xs font-mono text-white/40 py-1">anonymous@</span>
                {:else}
                  <div class="flex items-center gap-1.5 max-w-[60%]">
                    {#if showPassword}
                      <input
                        data-nav-item
                        type="text"
                        bind:value={selectedServer.password}
                        onchange={handleSave}
                        placeholder="••••••••"
                        class="w-60 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                      />
                    {:else}
                      <input
                        data-nav-item
                        type="password"
                        bind:value={selectedServer.password}
                        onchange={handleSave}
                        placeholder="••••••••"
                        class="w-60 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                      />
                    {/if}
                    <button
                      type="button"
                      class="w-7 h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/50 hover:text-white flex items-center justify-center cursor-pointer transition-colors duration-150 shrink-0"
                      onclick={() => (showPassword = !showPassword)}
                      title={showPassword ? 'Скрыть' : 'Показать'}
                    >
                      {#if showPassword}
                        <EyeOff class="w-3.5 h-3.5" />
                      {:else}
                        <Eye class="w-3.5 h-3.5" />
                      {/if}
                    </button>
                  </div>
                {/if}
              </div>

              <!-- Remote Dir -->
              <div class="flex items-center justify-between gap-4 text-xs">
                <span class="text-white/75">Каталог</span>
                <input
                  data-nav-item
                  type="text"
                  bind:value={selectedServer.remoteDir}
                  onchange={handleSave}
                  placeholder="/public"
                  class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                />
              </div>
            </div>

            <!-- Connection Test -->
            <div class="pt-1 flex flex-wrap items-center justify-between gap-3">
              <button
                data-nav-item
                type="button"
                disabled={isTestingConnection}
                class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
                onclick={handleTestConn}
              >
                {#if isTestingConnection}
                  <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
                  <span>Проверка...</span>
                {:else}
                  <span>Проверить соединение</span>
                {/if}
              </button>

              {#if testResult}
                <span class="text-xs {testResult.success ? 'text-emerald-300' : 'text-rose-300'}">
                  {testResult.message}
                </span>
              {/if}
            </div>
          </div>
        {/if}
      </div>

    <!-- TORRENTS -->
    {:else if activeSubTab === 'torrents'}
      <TorrentSourcesManager
        torrentSources={localSettings.torrentSources || []}
        onSourcesChanged={(sources: any[]) => {
          localSettings.torrentSources = sources;
        }}
      />

    <!-- 3. DOWNLOADS -->
    {:else if activeSubTab === 'downloads'}
      <div class="space-y-6">
        <h2 class="text-lg font-semibold text-white tracking-tight">Загрузки</h2>

        <div class="space-y-8">
          <div class="space-y-6">
            <!-- Download Folder -->
            <div class="space-y-2">
              <span class="text-[13px] text-white/85 font-medium block">Папка по умолчанию</span>
              <div class="flex items-center gap-2">
                <input
                  type="text"
                  readonly
                  value={localSettings.downloadPath}
                  class="flex-1 bg-white/[0.04] px-3 py-2 rounded-[6px] text-xs font-mono text-white/90 select-all focus:outline-none"
                />
                <button
                  data-nav-item
                  type="button"
                  class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white transition-colors duration-150 cursor-pointer shrink-0"
                  onclick={handleBrowseFolder}
                >
                  Обзор
                </button>
              </div>
            </div>

            <!-- Concurrent Files -->
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Параллельные потоки</span>
                <span class="text-[11.5px] text-white/40">Одновременных файлов на раздачу</span>
              </div>
              <div class="flex items-center gap-3">
                <input
                  data-nav-item
                  type="range"
                  min="1"
                  max="8"
                  bind:value={localSettings.maxConcurrentFiles}
                  onchange={handleSave}
                  class="w-36 accent-accent cursor-pointer"
                />
                <span class="font-mono font-semibold text-white w-5 text-right text-sm tabular-nums">{localSettings.maxConcurrentFiles}</span>
              </div>
            </div>

            <!-- Speed Limit (Download) -->
            <div class="space-y-3">
              <div class="flex items-center justify-between gap-4 text-xs">
                <div>
                  <span class="text-[13px] text-white/85 font-medium block">Лимит скорости загрузки</span>
                  <span class="text-[11.5px] text-white/40">Общий лимит на все загрузки (торренты, DDL, FTP/SFTP и P2P). Применяется сразу</span>
                </div>
                <div class="flex items-center gap-2">
                  <input
                    data-nav-item
                    type="number"
                    min="0"
                    max="1000000"
                    step="512"
                    bind:value={localSettings.maxSpeedKBps}
                    onchange={handleSave}
                    class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-1.5 rounded-[6px] text-right text-white font-mono text-xs focus:outline-none tabular-nums transition-colors duration-150"
                  />
                  <span class="text-xs font-mono text-white/45">КБ/с</span>
                </div>
              </div>

              <div class="flex items-center gap-1.5 flex-wrap">
                {#each speedPresets as preset}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer {localSettings.maxSpeedKBps === preset.value ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
                    onclick={() => {
                      localSettings.maxSpeedKBps = preset.value;
                      handleSave();
                    }}
                  >
                    {preset.label}
                  </button>
                {/each}
              </div>
            </div>

            <!-- Upload Speed Limit (Shared: Torrents + P2P) -->
            <div class="space-y-3">
              <div class="flex items-center justify-between gap-4 text-xs">
                <div>
                  <span class="text-[13px] text-white/85 font-medium block">Лимит скорости отдачи</span>
                  <span class="text-[11.5px] text-white/40">Общий лимит отдачи для сидирования торрентов и P2P-раздач сообщества</span>
                </div>
                <div class="flex items-center gap-2">
                  <input
                    data-nav-item
                    type="number"
                    min="0"
                    max="1000000"
                    step="256"
                    bind:value={localSettings.maxUploadSpeedKBps}
                    onchange={handleSave}
                    class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-1.5 rounded-[6px] text-right text-white font-mono text-xs focus:outline-none tabular-nums transition-colors duration-150"
                  />
                  <span class="text-xs font-mono text-white/45">КБ/с</span>
                </div>
              </div>

              <div class="flex items-center gap-1.5 flex-wrap">
                {#each [
                  { label: 'Без ограничений', value: 0 },
                  { label: '5 МБ/с', value: 5120 },
                  { label: '2 МБ/с', value: 2048 },
                  { label: '1 МБ/с', value: 1024 },
                  { label: '512 КБ/с', value: 512 }
                ] as preset}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer {(localSettings.maxUploadSpeedKBps || 0) === preset.value ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
                    onclick={() => {
                      localSettings.maxUploadSpeedKBps = preset.value;
                      handleSave();
                    }}
                  >
                    {preset.label}
                  </button>
                {/each}
              </div>
            </div>
          </div>

          <!-- App-wide Allowed Countries Filter -->
          <TorrentCountryFilter
            bind:allowedCountries={localSettings.torrentAllowedCountries}
            bind:allowLan={localSettings.countryAllowLan}
            bind:strictMode={localSettings.countryStrictMode}
            onChanged={handleSave}
          />
        </div>
      </div>

    <!-- COMMUNITY P2P -->
    {:else if activeSubTab === 'community'}
      <CommunitySettingsPanel settings={localSettings} onSaveSettings={(s: any) => { localSettings = s; onSaveSettings(s); }} />

    <!-- METADATA -->
    {:else if activeSubTab === 'metadata'}
      <MetadataSettingsView {metadataProgress} {onClearMetadataCache} />

    <!-- 4. INTERFACE & BEHAVIOR -->
    {:else if activeSubTab === 'interface'}
      <div class="space-y-6">
        <h2 class="text-lg font-semibold text-white tracking-tight">Интерфейс</h2>

        <div class="space-y-8">
          <!-- Appearance: Theme & Accent Color -->
          <div class="space-y-5">
            <!-- Theme Segmented Control -->
            <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Тема оформления</span>
                <span class="text-[11.5px] text-white/40">Переключение светлой, тёмной или системной темы</span>
              </div>
              <div class="flex items-center gap-1 p-1 rounded-[8px] bg-white/[0.04]">
                {#each [
                  { id: 'dark', label: 'Тёмная', icon: Moon },
                  { id: 'light', label: 'Светлая', icon: Sun },
                  { id: 'system', label: 'Система', icon: Desktop }
                ] as opt (opt.id)}
                  {@const OptIcon = opt.icon}
                  {@const isActive = (localSettings.theme || 'dark') === opt.id}
                  <button
                    data-nav-item
                    type="button"
                    class="h-7 px-3 rounded-[6px] text-xs transition-colors duration-150 cursor-pointer flex items-center gap-1.5 {isActive ? 'bg-accent text-accent-fg font-medium' : 'text-white/60 hover:text-white hover:bg-white/[0.06]'}"
                    onclick={() => handleSetTheme(opt.id as ThemeMode)}
                  >
                    <OptIcon size={13} weight={isActive ? 'fill' : 'regular'} />
                    <span>{opt.label}</span>
                  </button>
                {/each}
              </div>
            </div>

            <!-- Accent Color Picker -->
            <div class="space-y-3 text-xs">
              <div class="flex items-center justify-between gap-4">
                <div>
                  <span class="text-[13px] text-white/85 font-medium block">Цветовой акцент</span>
                  <span class="text-[11.5px] text-white/40">Цвет выделения, индикаторов и активных элементов</span>
                </div>
                <span class="font-mono text-[11.5px] text-muted">{getAccentLabel(localSettings.accentColor || 'steam')}</span>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                {#each ACCENT_PRESETS as preset (preset.id)}
                  {@const swatch = getPresetSwatchColor(preset, themeStore.resolvedTheme)}
                  {@const isSelected = (localSettings.accentColor || 'steam') === preset.id}
                  {@const checkColor = themeStore.resolvedTheme === 'light' ? preset.lightFg : preset.darkFg}
                  <button
                    data-nav-item
                    type="button"
                    title={preset.label}
                    aria-label={preset.label}
                    aria-pressed={isSelected}
                    class="w-7 h-7 rounded-[6px] flex items-center justify-center cursor-pointer transition-transform duration-150 active:scale-95 {isSelected ? 'ring-2 ring-offset-2 ring-offset-canvas ring-white/80' : 'hover:scale-105'}"
                    style="background-color: {swatch};"
                    onclick={() => handleSetAccent(preset.id)}
                  >
                    {#if isSelected}
                      <Check size={13} weight="bold" style="color: {checkColor};" />
                    {/if}
                  </button>
                {/each}

                <!-- Custom Color Picker Swatch -->
                <label
                  data-nav-item
                  title="Свой цвет"
                  aria-label="Выбрать свой цвет акцента"
                  class="relative w-7 h-7 rounded-[6px] flex items-center justify-center cursor-pointer bg-white/[0.06] hover:bg-white/[0.12] transition-colors {themeStore.isCustomHex(localSettings.accentColor) ? 'ring-2 ring-offset-2 ring-offset-canvas ring-white/80' : ''}"
                  style={themeStore.isCustomHex(localSettings.accentColor) ? `background-color: ${themeStore.accentHex};` : ''}
                >
                  <input
                    type="color"
                    class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
                    value={themeStore.isCustomHex(localSettings.accentColor) ? localSettings.accentColor : themeStore.accentHex}
                    onchange={(e) => handleSetAccent((e.currentTarget as HTMLInputElement).value)}
                  />
                  {#if themeStore.isCustomHex(localSettings.accentColor)}
                    <Check size={13} weight="bold" class="text-accent-fg pointer-events-none" />
                  {:else}
                    <Plus size={13} weight="bold" class="text-white/70 pointer-events-none" />
                  {/if}
                </label>
              </div>
            </div>
          </div>

          <div class="space-y-5">
            <!-- Steam Deck / Big Picture Mode -->
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Режим Steam Deck</span>
                <span class="text-[11.5px] text-white/40">Запускать в Big Picture</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Режим Steam Deck"
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {localSettings.steamDeckMode ? 'bg-accent' : 'bg-white/[0.10]'}"
                onclick={() => {
                  localSettings.steamDeckMode = !localSettings.steamDeckMode;
                  handleSave();
                }}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {localSettings.steamDeckMode ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <!-- Auto Extract Archives -->
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Распаковка архивов</span>
                <span class="text-[11.5px] text-white/40">Автораспаковка .rar, .zip, .7z после загрузки</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Распаковка архивов"
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {localSettings.autoExtractArchives ? 'bg-accent' : 'bg-white/[0.10]'}"
                onclick={() => {
                  localSettings.autoExtractArchives = !localSettings.autoExtractArchives;
                  handleSave();
                }}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {localSettings.autoExtractArchives ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <!-- Torrent uTP Transport toggle -->
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Протокол uTP для торрентов</span>
                <span class="text-[11.5px] text-white/40">Отключён по умолчанию на Windows ради стабильной скорости (TCP). Если идёт загрузка, применится после её завершения или перезапуска.</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Протокол uTP для торрентов"
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {localSettings.enableTorrentUtp ? 'bg-accent' : 'bg-white/[0.10]'}"
                onclick={() => {
                  localSettings.enableTorrentUtp = !localSettings.enableTorrentUtp;
                  localSettings.torrentUtpConfigured = true;
                  handleSave();
                }}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {localSettings.enableTorrentUtp ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <!-- Logging toggle -->
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Журнал событий</span>
                <span class="text-[11.5px] text-white/40">Запись диагностических логов</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Журнал событий"
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {localSettings.enableLogs ? 'bg-accent' : 'bg-white/[0.10]'}"
                onclick={() => {
                  localSettings.enableLogs = !localSettings.enableLogs;
                  handleSave();
                  if (localSettings.enableLogs) {
                    loadLogs();
                  }
                }}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {localSettings.enableLogs ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>
          </div>

          <div class="space-y-5">
            <!-- Steam Web API Key -->
            <div class="space-y-2.5 text-xs">
              <div class="flex items-center justify-between gap-4">
                <div>
                  <span class="text-[13px] text-white/85 font-medium block">Steam Web API Key</span>
                  <span class="text-[11.5px] text-white/40">Необязательно, для доп. обложек</span>
                </div>
                <a
                  href="https://steamcommunity.com/dev/apikey"
                  target="_blank"
                  class="text-xs text-accent hover:text-white transition-colors duration-150 flex items-center gap-1 shrink-0"
                >
                  <span>Получить ключ</span>
                  <ExternalLink class="w-3 h-3" />
                </a>
              </div>
              <input
                data-nav-item
                type="text"
                bind:value={localSettings.steamApiKey}
                onchange={handleSave}
                placeholder="32-значный ключ..."
                class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-2 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
              />
            </div>

            <!-- Clear Metadata Cache -->
            <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/85 font-medium block">Кэш метаданных</span>
                <span class="text-[11.5px] text-white/40">Сбросить кэш обложек и описаний Steam</span>
              </div>
              <div class="flex items-center gap-3">
                {#if cacheClearMessage}
                  <span class="text-xs text-emerald-300">{cacheClearMessage}</span>
                {/if}
                <button
                  data-nav-item
                  type="button"
                  disabled={isClearingCache}
                  class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
                  onclick={handleClearCache}
                >
                  <RefreshCw class="w-3.5 h-3.5 {isClearingCache ? 'animate-spin text-accent' : 'text-white/60'}" />
                  <span>Очистить кэш</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

    <!-- NOTIFICATIONS -->
    {:else if activeSubTab === 'notifications'}
      {@const n = localSettings.notifications || {
        enabled: true,
        downloadComplete: true,
        directMessages: true,
        roomMentions: true,
        roomAllMessages: false,
        sound: true,
        onlyWhenInactive: false
      }}
      <div class="space-y-6">
        <div class="flex items-center justify-between gap-4">
          <h2 class="text-lg font-semibold text-white tracking-tight">Уведомления</h2>
          <div class="flex items-center gap-3">
            {#if notifyTestFeedback}
              <span class="text-[11.5px] text-white/55">{notifyTestFeedback}</span>
            {/if}
            <button
              data-nav-item
              type="button"
              disabled={isTestingNotify}
              onclick={handleTestNotification}
              class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white/85 hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-50"
            >
              {isTestingNotify ? 'Отправка...' : 'Проверить'}
            </button>
          </div>
        </div>

        <div class="rounded-[10px] border border-white/[0.07] bg-white/[0.02] p-5 space-y-5">
          <div class="flex items-center justify-between gap-4 text-xs">
            <div>
              <span class="text-[13.5px] text-white font-medium block">Системные уведомления</span>
              <span class="text-[11.5px] text-white/45">Показывать нативные уведомления Windows и Linux</span>
            </div>
            <button
              data-nav-item
              type="button"
              aria-label="Системные уведомления"
              aria-pressed={n.enabled}
              onclick={() => updateNotificationFlag('enabled')}
              class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.enabled ? 'bg-accent' : 'bg-white/[0.10]'}"
            >
              <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.enabled ? 'left-[22px]' : 'left-[3px]'}"></span>
            </button>
          </div>

          <div class="h-px bg-white/[0.06]"></div>

          <div class="space-y-5 transition-opacity duration-150 {n.enabled ? 'opacity-100' : 'opacity-50'}">
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Завершение загрузки</span>
                <span class="text-[11.5px] text-white/45">Уведомление с обложкой игры после успешной загрузки</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Завершение загрузки"
                aria-pressed={n.downloadComplete}
                onclick={() => updateNotificationFlag('downloadComplete')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.downloadComplete ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.downloadComplete ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Личные сообщения</span>
                <span class="text-[11.5px] text-white/45">Уведомлять о новых сообщениях в личных чатах сообщества</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Личные сообщения"
                aria-pressed={n.directMessages}
                onclick={() => updateNotificationFlag('directMessages')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.directMessages ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.directMessages ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Упоминания в общем чате</span>
                <span class="text-[11.5px] text-white/45">Отметка @ник, @все или ответ на ваше сообщение</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Упоминания в общем чате"
                aria-pressed={n.roomMentions}
                onclick={() => updateNotificationFlag('roomMentions')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.roomMentions ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.roomMentions ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Все сообщения в комнатах</span>
                <span class="text-[11.5px] text-white/45">Показывать уведомление на каждое сообщение, даже без упоминания</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Все сообщения в комнатах"
                aria-pressed={n.roomAllMessages}
                onclick={() => updateNotificationFlag('roomAllMessages')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.roomAllMessages ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.roomAllMessages ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>
          </div>

          <div class="h-px bg-white/[0.06]"></div>

          <div class="space-y-5">
            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Звук уведомлений</span>
                <span class="text-[11.5px] text-white/45">Воспроизводить звуковой сигнал при получении уведомлений</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Звук уведомлений"
                aria-pressed={n.sound}
                onclick={() => updateNotificationFlag('sound')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.sound ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.sound ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>

            <div class="flex items-center justify-between gap-4 text-xs">
              <div>
                <span class="text-[13px] text-white/90 font-medium block">Только когда окно неактивно</span>
                <span class="text-[11.5px] text-white/45">Не показывать уведомления, пока окно Ducke открыто и в фокусе</span>
              </div>
              <button
                data-nav-item
                type="button"
                aria-label="Только когда окно неактивно"
                aria-pressed={n.onlyWhenInactive}
                onclick={() => updateNotificationFlag('onlyWhenInactive')}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {n.onlyWhenInactive ? 'bg-accent' : 'bg-white/[0.10]'}"
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {n.onlyWhenInactive ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>
            </div>
          </div>
        </div>
      </div>

    <!-- LOGS -->
    {:else if activeSubTab === 'logs'}
      <div class="h-full flex flex-col space-y-4">
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <h2 class="text-lg font-semibold text-white tracking-tight">Журнал логов</h2>

          <div class="flex items-center gap-2 flex-wrap">
            <button
              data-nav-item
              type="button"
              class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-xs text-white/60 hover:text-rose-300 cursor-pointer flex items-center gap-1.5 transition-colors duration-150 font-medium"
              onclick={handleClearLogs}
            >
              <X class="w-3.5 h-3.5" />
              <span>Очистить</span>
            </button>

            <button
              data-nav-item
              type="button"
              class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer flex items-center gap-1.5 transition-colors duration-150"
              onclick={handleExportLogs}
            >
              <Download class="w-3.5 h-3.5" />
              <span>Экспорт</span>
            </button>
          </div>
        </div>

        {#if exportMessage}
          <div class="px-3.5 py-2.5 rounded-[8px] bg-accent/10 text-xs font-mono text-accent flex items-center justify-between gap-3">
            <span class="truncate">{exportMessage}</span>
            <button type="button" onclick={() => (exportMessage = null)} class="text-accent/70 hover:text-white cursor-pointer p-0.5">
              <X class="w-3.5 h-3.5" />
            </button>
          </div>
        {/if}

        <!-- Filter bar -->
        <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
          <div class="flex items-center gap-1 overflow-x-auto no-scrollbar">
            {#each ['ALL', 'INFO', 'WARN', 'ERROR', 'DEBUG'] as lvl}
              <button
                data-nav-item
                type="button"
                class="h-7 px-3 rounded-[6px] text-[11px] font-mono uppercase transition-colors duration-150 cursor-pointer {selectedLogLevel === lvl ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/50 hover:text-white'}"
                onclick={() => (selectedLogLevel = lvl)}
              >
                {lvl}
              </button>
            {/each}
          </div>

          <div class="flex items-center gap-2 flex-1 sm:max-w-xs">
            <div class="relative flex-1">
              <input
                data-nav-item
                type="text"
                bind:value={logSearchQuery}
                placeholder="Поиск..."
                class="w-full h-7 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 pr-7 text-[11.5px] text-white rounded-[6px] placeholder:text-white/30 focus:outline-none transition-colors duration-150"
              />
              {#if logSearchQuery}
                <button
                  type="button"
                  aria-label="Очистить поиск"
                  class="absolute right-1.5 top-1/2 -translate-y-1/2 text-white/40 hover:text-white p-0.5 cursor-pointer"
                  onclick={() => (logSearchQuery = '')}
                >
                  <X class="w-3 h-3" />
                </button>
              {/if}
            </div>

            <button
              data-nav-item
              type="button"
              class="h-7 px-2.5 rounded-[6px] text-[11.5px] font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5 whitespace-nowrap shrink-0 {autoScrollLogs ? 'bg-accent/15 text-accent' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/45 hover:text-white'}"
              onclick={() => (autoScrollLogs = !autoScrollLogs)}
            >
              <span class="w-1.5 h-1.5 rounded-full {autoScrollLogs ? 'bg-accent' : 'bg-white/25'}"></span>
              <span>Автоскролл</span>
            </button>
          </div>
        </div>

        <!-- Terminal Log Viewer -->
        <div
          bind:this={logContainerEl}
          class="flex-1 min-h-[320px] max-h-[calc(100vh-280px)] overflow-y-auto custom-scrollbar font-mono text-xs select-text space-y-1"
        >
          {#if displayedLogs.length === 0}
            <div class="py-8 flex flex-col items-start text-left text-white/35">
              <Terminal class="w-8 h-8 mb-2 opacity-40" />
              <p class="text-xs font-sans">Записей нет</p>
              {#if logSearchQuery || selectedLogLevel !== 'ALL'}
                <button
                  type="button"
                  class="mt-2 text-[11.5px] font-sans text-accent hover:text-white transition-colors duration-150 cursor-pointer"
                  onclick={() => {
                    logSearchQuery = '';
                    selectedLogLevel = 'ALL';
                  }}
                >
                  Сбросить фильтры
                </button>
              {/if}
            </div>
          {:else}
            {#each displayedLogs as entry (entry.id)}
              <div class="flex items-start gap-2 py-0.5 px-1.5 rounded-[4px] hover:bg-white/[0.03] transition-colors leading-relaxed break-all">
                <span class="text-white/30 text-[11px] flex-shrink-0 select-none tabular-nums">{entry.timestamp}</span>
                <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-semibold flex-shrink-0 select-none {entry.level === 'ERROR' ? 'bg-rose-500/15 text-rose-300' : entry.level === 'WARN' ? 'bg-amber-500/15 text-amber-300' : entry.level === 'DEBUG' ? 'bg-white/[0.06] text-white/55' : 'bg-accent/15 text-accent'}">
                  {entry.level}
                </span>
                <span class="text-white/45 text-[11px] font-medium flex-shrink-0 select-none">[{entry.source}]</span>
                <span class="text-white/80 whitespace-pre-wrap">{entry.message}</span>
              </div>
            {/each}
          {/if}
        </div>

        <div class="flex items-center justify-between text-[11px] font-mono text-white/35 tabular-nums">
          <span>Записей: {displayedLogs.length} / {logEntries.length}</span>
          <span>Лимит: 2000</span>
        </div>
      </div>

    <!-- 6. HELP / СПРАВКА -->
    {:else if activeSubTab === 'help'}
      <HelpView onNavigateToTorrents={() => (activeSubTab = 'torrents')} />

    <!-- 7. ABOUT -->
    {:else if activeSubTab === 'about'}
      <div class="space-y-6">
        <h2 class="text-lg font-semibold text-white tracking-tight">О программе</h2>

        <div class="space-y-5">
          <div class="flex items-center justify-between gap-4 text-xs">
            <span class="text-white/50">Приложение</span>
            <span class="text-[13.5px] font-semibold text-white">{appInfo.name}</span>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
            <div>
              <span class="text-white/50 block">Версия</span>
              <span class="text-white font-mono font-medium text-[13px] tabular-nums">v{appInfo.version}</span>
            </div>
            <button
              data-nav-item
              type="button"
              disabled={isCheckingUpdate || isDownloadingUpdate || isApplyingUpdate}
              class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium transition-colors duration-150 cursor-pointer flex items-center gap-2 disabled:opacity-50"
              onclick={handleCheckUpdates}
            >
              <RefreshCw class="w-3.5 h-3.5 {isCheckingUpdate ? 'animate-spin text-accent' : 'text-white/60'}" />
              <span>{isCheckingUpdate ? 'Проверка...' : 'Проверить обновления'}</span>
            </button>
          </div>

          <div class="flex items-center justify-between gap-4 text-xs">
            <div>
              <span class="text-white block font-medium">Проверять обновления при запуске</span>
              <span class="text-[11.5px] text-white/40">Автоматически искать новые версии при открытии Ducke</span>
            </div>
            <button
              data-nav-item
              type="button"
              aria-label="Проверять обновления при запуске"
              class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {localSettings.autoCheckUpdates ? 'bg-accent' : 'bg-white/[0.10]'}"
              onclick={() => {
                localSettings.autoCheckUpdates = !localSettings.autoCheckUpdates;
                handleSave();
              }}
            >
              <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {localSettings.autoCheckUpdates ? 'left-[22px]' : 'left-[3px]'}"></span>
            </button>
          </div>

          {#if updateCheckMessage}
            <div class="px-3.5 py-2.5 rounded-[8px] bg-white/[0.04] text-xs text-white/80 flex items-center justify-between gap-3">
              <span>{updateCheckMessage}</span>
              <button type="button" onclick={() => (updateCheckMessage = null)} class="text-white/40 hover:text-white p-0.5 cursor-pointer">
                <X class="w-3.5 h-3.5" />
              </button>
            </div>
          {/if}

          {#if updateErrorMessage}
            <div class="px-3.5 py-2.5 rounded-[8px] bg-rose-500/10 text-xs text-rose-300 flex items-center justify-between gap-3">
              <span>{updateErrorMessage}</span>
              <button type="button" onclick={() => (updateErrorMessage = null)} class="text-rose-400/70 hover:text-white p-0.5 cursor-pointer">
                <X class="w-3.5 h-3.5" />
              </button>
            </div>
          {/if}

          {#if updateCheckResult?.assetMissing}
            <div class="px-3.5 py-2.5 rounded-[8px] bg-white/[0.04] border border-white/10 text-xs text-white/80 flex flex-wrap items-center justify-between gap-3">
              <span>
                Релиз v{String(updateCheckResult.latestVersion || '').replace(/^v/i, '')} опубликован на GitHub, но сборка для этой ОС ещё не загружена.
              </span>
              {#if updateCheckResult.releaseUrl}
                <button
                  type="button"
                  class="h-7 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-white text-xs font-medium transition-colors cursor-pointer flex items-center gap-1.5"
                  onclick={() => updateCheckResult?.releaseUrl && void AppAPI.OpenURL(updateCheckResult.releaseUrl)}
                >
                  <ExternalLink class="w-3.5 h-3.5 text-white/60" />
                  <span>Открыть релиз</span>
                </button>
              {/if}
            </div>
          {/if}

          <!-- Update Available Card -->
          {#if updateCheckResult?.hasUpdate && updateCheckResult?.downloadUrl}
            <div class="py-1 space-y-3">
              <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div class="flex items-center gap-2.5">
                  <span class="px-2 py-0.5 rounded-[4px] bg-accent/15 text-accent text-xs font-mono font-semibold">
                    v{String(updateCheckResult.latestVersion).replace(/^v/i, '')}
                  </span>
                  {#if updateCheckResult.assetSize}
                    <span class="text-xs font-mono text-white/45 tabular-nums">
                      ({(updateCheckResult.assetSize / (1024 * 1024)).toFixed(1)} МБ)
                    </span>
                  {/if}
                </div>

                {#if isApplyingUpdate}
                  <div class="flex items-center gap-2 text-xs text-white/85">
                    <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
                    <span>Установка и перезапуск...</span>
                  </div>
                {:else if !isDownloadingUpdate && !isUpdateReadyToInstall}
                  <button
                    data-nav-item
                    type="button"
                    class="h-8 px-4 rounded-[6px] bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold cursor-pointer transition-colors duration-150 flex items-center gap-2"
                    onclick={handleStartDownloadUpdate}
                  >
                    <Download class="w-3.5 h-3.5" />
                    <span>Обновить</span>
                  </button>
                {:else if isUpdateReadyToInstall}
                  <button
                    data-nav-item
                    type="button"
                    class="h-8 px-4 rounded-[6px] bg-emerald-500 hover:bg-emerald-400 text-canvas text-xs font-semibold cursor-pointer transition-colors duration-150 flex items-center gap-2"
                    onclick={handleApplyUpdate}
                  >
                    <Check class="w-3.5 h-3.5" weight="bold" />
                    <span>Перезапустить</span>
                  </button>
                {/if}
              </div>

              {#if isDownloadingUpdate && updateProgress}
                <div class="space-y-1.5 pt-1">
                  <div class="flex items-center justify-between text-xs font-mono text-white/75 tabular-nums">
                    <span>Загрузка...</span>
                    <span>{updateProgress.percent.toFixed(0)}% ({((updateProgress.speedBytesPerSec || 0) / (1024 * 1024)).toFixed(1)} МБ/с)</span>
                  </div>
                  <div class="h-1.5 w-full bg-white/[0.08] rounded-full overflow-hidden">
                    <div class="h-full bg-accent rounded-full transition-all duration-200" style="width: {updateProgress.percent}%"></div>
                  </div>
                </div>
              {/if}

              {#if updateCheckResult.releaseNotes}
                <div class="pt-1 space-y-1">
                  <div class="text-[11px] text-white/40 uppercase tracking-wider">Изменения</div>
                  <div class="max-h-36 overflow-y-auto custom-scrollbar text-xs text-white/65 whitespace-pre-wrap leading-relaxed">
                    {updateCheckResult.releaseNotes}
                  </div>
                </div>
              {/if}
            </div>
          {/if}

          <div class="flex items-center justify-between gap-4 text-xs">
            <div>
              <span class="text-white/50 block">Папка настроек</span>
              <span class="text-[11.5px] font-mono text-white/35">config.json · ducke.db</span>
            </div>
            <button
              data-nav-item
              type="button"
              class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
              onclick={() => onOpenConfigFolder()}
            >
              <FolderOpen class="w-3.5 h-3.5 text-white/60" />
              <span>Открыть</span>
            </button>
          </div>
        </div>
      </div>
    {/if}

    </div>
  </main>
</div>
