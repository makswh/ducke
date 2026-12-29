<script lang="ts">
  import { onMount } from 'svelte';
  import BigPictureHeader, { type BpTabType } from './BigPictureHeader.svelte';
  import BigPictureMainMenu from './BigPictureMainMenu.svelte';
  import BigPictureQuickAccess from './BigPictureQuickAccess.svelte';
  import BigPictureFooter, { type HudHint } from './BigPictureFooter.svelte';
  import BigPictureHomeShelves from './BigPictureHomeShelves.svelte';
  import BigPictureLibrary from './BigPictureLibrary.svelte';
  import BigPictureCommunity from './BigPictureCommunity.svelte';
  import BigPictureGameDetail from './BigPictureGameDetail.svelte';
  import BigPictureDownloads from './BigPictureDownloads.svelte';
  import BigPictureSettings from './BigPictureSettings.svelte';
  import BigPictureSearchModal from './BigPictureSearchModal.svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { bpPreferences } from '../../stores/bpPreferences.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { getDisplayTitle } from '../../utils/titleUtils';

  interface Props {
    activeTab?: any;
    games?: any[];
    torrentGames?: any[];
    hasFtpServers?: boolean;
    hasTorrentSources?: boolean;
    activeDownloads?: any[];
    downloadHistory?: any[];
    settings?: any;
    isGamepadConnected?: boolean;
    isCatalogLoading?: boolean;
    isTorrentsLoading?: boolean;
    onStartDownload?: (gameId: number, targetPath: string) => void;
    onPauseDownload?: (id: string) => void;
    onResumeDownload?: (id: string) => void;
    onCancelDownload?: (id: string) => void;
    onPauseAll?: () => void;
    onResumeAll?: () => void;
    onClearCompleted?: () => void;
    onDeleteRecord?: (id: string, removeFiles: boolean) => void;
    onSaveSettings?: (s: any) => void;
    onImportXML?: (xml: string) => void;
    onImportFile?: () => Promise<void> | void;
    onTestConnection?: (srv: any) => Promise<any>;
    onSelectFolder?: () => Promise<string>;
    onUpdateDownloadPath?: (path: string) => void;
    onUpdateSpeedLimit?: (kbps: number) => void;
    onOpenFolder?: (path: string) => void;
    onOpenConfigFolder?: () => Promise<void> | void;
    onClearMetadataCache?: () => Promise<number>;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
  }

  let {
    activeTab = $bindable<any>('home'),
    games = [],
    torrentGames = [],
    hasFtpServers = false,
    hasTorrentSources = false,
    activeDownloads = [],
    downloadHistory = [],
    settings = null,
    isGamepadConnected = false,
    isCatalogLoading = false,
    isTorrentsLoading = false,
    onStartDownload = () => {},
    onPauseDownload = () => {},
    onResumeDownload = () => {},
    onCancelDownload = () => {},
    onPauseAll = () => {},
    onResumeAll = () => {},
    onClearCompleted = () => {},
    onDeleteRecord = () => {},
    onSaveSettings = () => {},
    onImportXML = () => {},
    onImportFile = async () => {},
    onTestConnection = async () => ({ success: false }),
    onSelectFolder = async () => '',
    onUpdateDownloadPath = () => {},
    onUpdateSpeedLimit = () => {},
    onOpenFolder = () => {},
    onOpenConfigFolder = async () => {},
    onClearMetadataCache = async () => 0,
    onSwitchToDesktop = () => {},
    onCloseApp = () => {}
  }: Props = $props();

  void bpPreferences;

  const BP_TABS: BpTabType[] = ['home', 'library', 'community', 'downloads', 'settings'];

  let currentBpTab = $derived<BpTabType>(
    BP_TABS.includes(activeTab as BpTabType) ? (activeTab as BpTabType) : 'home'
  );

  let selectedGame = $state<any | null>(null);
  let previousTabBeforeDetail = $state<BpTabType>('home');
  let isMainMenuOpen = $state<boolean>(false);
  let isQamOpen = $state<boolean>(false);
  let isSearchOpen = $state<boolean>(false);
  let searchQuery = $state<string>('');
  let isTheaterActive = $state<boolean>(false);
  let isVideoPlayerOpen = $state<boolean>(false);
  let libraryInitialFilter = $state<'catalog' | 'favorites' | 'all'>('catalog');

  let activeDownloadsCount = $derived(
    (activeDownloads || []).filter(
      (d) => d && (d.status === 'downloading' || d.status === 'extracting' || d.status === 'queued')
    ).length
  );

  let activeDownloadPercent = $derived.by(() => {
    const running = (activeDownloads || []).find(
      (d) => d && (d.status === 'downloading' || d.status === 'extracting')
    );
    return running ? Math.max(0, Math.min(100, Number(running.progressPercent || 0))) : 0;
  });

  $effect(() => {
    if (!selectedGame && isTheaterActive) {
      isTheaterActive = false;
    }
  });

  let previousTab = $state<string>(activeTab);
  $effect(() => {
    if (activeTab !== previousTab) {
      previousTab = activeTab;
      if (selectedGame) {
        selectedGame = null;
        isTheaterActive = false;
      }
    }
  });

  function switchTab(next: BpTabType) {
    activeTab = next;
    selectedGame = null;
    isTheaterActive = false;
    isMainMenuOpen = false;
    isQamOpen = false;
    sound.playTab();
  }

  function handleSelectGame(game: any) {
    previousTabBeforeDetail = currentBpTab;
    selectedGame = game;
  }

  function handleBackFromDetail() {
    selectedGame = null;
    isTheaterActive = false;
    activeTab = previousTabBeforeDetail;
    gamepad.retryFocusZone('grid');
  }

  function openLibraryWithFilter(filter: 'catalog' | 'favorites' | 'all') {
    libraryInitialFilter = filter;
    activeTab = 'library';
    selectedGame = null;
  }

  let footerHints = $derived.by<HudHint[]>(() => {
    if (isMainMenuOpen) {
      return [
        { action: 'confirm', label: 'Выбрать', primary: true },
        { action: 'back', label: 'Закрыть' },
        { action: 'move_ud', label: 'Навигация' }
      ];
    }
    if (isQamOpen) {
      return [
        { action: 'confirm', label: 'Переключить', primary: true },
        { action: 'back', label: 'Закрыть' },
        { action: 'move_ud', label: 'Навигация' }
      ];
    }
    if (isSearchOpen) {
      return [
        { action: 'confirm', label: 'Открыть', primary: true },
        { action: 'back', label: 'Закрыть' },
        { action: 'move_ud', label: 'Результаты' }
      ];
    }
    if (isVideoPlayerOpen) {
      return [
        { action: 'confirm', label: 'Пауза / Плей', primary: true },
        { action: 'back', label: 'Закрыть' },
        { action: 'move_lr', label: '±10 сек' },
        { action: 'bumper_lr', label: '±1 мин' },
        { action: 'action_x', label: 'Звук' },
        { action: 'action_y', label: 'Субтитры' }
      ];
    }
    if (isTheaterActive) {
      return [
        { action: 'confirm', label: 'Пауза', primary: true },
        { action: 'back', label: 'Выход' },
        { action: 'action_x', label: 'Звук' },
        { action: 'bumper_lr', label: 'Медиа' }
      ];
    }
    if (selectedGame) {
      return [
        { action: 'confirm', label: 'Выбрать', primary: true },
        { action: 'back', label: 'Назад' },
        { action: 'action_x', label: 'Ещё' },
        { action: 'action_y', label: 'Избранное' },
        { action: 'bumper_lr', label: 'Вкладка' }
      ];
    }
    switch (currentBpTab) {
      case 'home':
        return [
          { action: 'confirm', label: 'Открыть', primary: true },
          { action: 'action_x', label: 'Опции' },
          { action: 'action_y', label: 'Избранное' },
          { action: 'bumper_lr', label: 'Раздел' }
        ];
      case 'library':
        return [
          { action: 'confirm', label: 'Открыть', primary: true },
          { action: 'back', label: 'Главная' },
          { action: 'action_x', label: 'Опции' },
          { action: 'action_y', label: 'Сортировка' },
          { action: 'bumper_lr', label: 'Категория' },
          { action: 'trigger_lr', label: 'Страница' }
        ];
      case 'community':
        return [
          { action: 'confirm', label: 'Открыть', primary: true },
          { action: 'back', label: 'Главная' },
          { action: 'bumper_lr', label: 'Комната' }
        ];
      case 'downloads':
        return [
          { action: 'confirm', label: 'Действие', primary: true },
          { action: 'back', label: 'Главная' },
          { action: 'action_y', label: 'Сортировка' }
        ];
      case 'settings':
        return [
          { action: 'confirm', label: 'Выбрать', primary: true },
          { action: 'back', label: 'Назад' },
          { action: 'move_lr', label: 'Панели' }
        ];
    }
  });

  onMount(() => {
    themeStore.setForceDark(true);
    gamepad.enableKeyboardNav(true);

    const handleGoBack = (e: CustomEvent) => {
      if (e.defaultPrevented) return;
      if (isQamOpen) {
        isQamOpen = false;
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
        e.preventDefault();
        return;
      }
      if (isMainMenuOpen) {
        isMainMenuOpen = false;
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
        e.preventDefault();
        return;
      }
      if (isSearchOpen) {
        isSearchOpen = false;
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
        e.preventDefault();
        return;
      }
      if (selectedGame) {
        handleBackFromDetail();
        e.preventDefault();
        return;
      }
      if (currentBpTab !== 'home') {
        activeTab = 'home';
        e.preventDefault();
        gamepad.retryFocusZone('grid');
      }
    };

    const handleModalClose = (e: Event) => {
      if (e.defaultPrevented) return;
      if (isQamOpen) {
        isQamOpen = false;
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
        e.preventDefault();
        return;
      }
      if (isMainMenuOpen) {
        isMainMenuOpen = false;
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
        e.preventDefault();
      }
    };

    const handleToggleMenu = () => {
      isQamOpen = false;
      isSearchOpen = false;
      const next = !isMainMenuOpen;
      isMainMenuOpen = next;
      if (!next) {
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
      }
    };

    const handleToggleQam = () => {
      isMainMenuOpen = false;
      isSearchOpen = false;
      const next = !isQamOpen;
      isQamOpen = next;
      if (!next) {
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
      }
    };

    const handleToggleSearch = () => {
      isMainMenuOpen = false;
      isQamOpen = false;
      const next = !isSearchOpen;
      isSearchOpen = next;
      if (!next) {
        window.dispatchEvent(new CustomEvent('app:modal-closed'));
      }
    };

    const handleTheaterMode = (e: CustomEvent) => {
      isTheaterActive = Boolean(e.detail?.active);
    };

    const handleVideoPlayerMode = (e: CustomEvent) => {
      isVideoPlayerOpen = Boolean(e.detail?.active);
    };

    const handleAppNavigate = (e: any) => {
      const next = e?.detail?.tab;
      if (next === 'catalog' || next === 'torrents' || next === 'favorites') {
        libraryInitialFilter = next === 'favorites' ? 'favorites' : 'catalog';
        activeTab = 'library';
      } else if (next) {
        activeTab = next;
      }
    };

    window.addEventListener('app:go-back', handleGoBack as EventListener);
    window.addEventListener('app:modal-close', handleModalClose);
    window.addEventListener('app:toggle-menu', handleToggleMenu);
    window.addEventListener('app:toggle-qam', handleToggleQam);
    window.addEventListener('app:toggle-search', handleToggleSearch);
    window.addEventListener('app:theater-mode', handleTheaterMode as EventListener);
    window.addEventListener('app:bp-video-player', handleVideoPlayerMode as EventListener);
    window.addEventListener('app:navigate', handleAppNavigate as EventListener);

    return () => {
      themeStore.setForceDark(false);
      gamepad.enableKeyboardNav(false);
      window.removeEventListener('app:go-back', handleGoBack as EventListener);
      window.removeEventListener('app:modal-close', handleModalClose);
      window.removeEventListener('app:toggle-menu', handleToggleMenu);
      window.removeEventListener('app:toggle-qam', handleToggleQam);
      window.removeEventListener('app:toggle-search', handleToggleSearch);
      window.removeEventListener('app:theater-mode', handleTheaterMode as EventListener);
      window.removeEventListener('app:bp-video-player', handleVideoPlayerMode as EventListener);
      window.removeEventListener('app:navigate', handleAppNavigate as EventListener);
    };
  });
</script>

<div class="h-screen w-screen flex flex-col overflow-hidden bg-[#07080a] text-white selection:bg-accent selection:text-accent-fg font-sans-ui select-none">
  <div class="flex-1 flex flex-col overflow-hidden min-h-0 relative">
  {#if !isTheaterActive && !isVideoPlayerOpen}
    <BigPictureHeader
      activeTab={currentBpTab}
      overlay={Boolean(selectedGame) || currentBpTab === 'home'}
      detailTitle={selectedGame ? getDisplayTitle(selectedGame) || selectedGame?.rawName || 'Игра' : ''}
      {activeDownloadsCount}
      {activeDownloadPercent}
      {isGamepadConnected}
      onOpenQam={() => {
        isMainMenuOpen = false;
        isSearchOpen = false;
        isQamOpen = true;
      }}
      onToggleSearch={() => {
        isMainMenuOpen = false;
        isQamOpen = false;
        isSearchOpen = !isSearchOpen;
      }}
      onOpenDownloads={() => switchTab('downloads')}
      onBack={handleBackFromDetail}
    />
  {/if}

  <!-- Main Stage -->
  <div class="flex-1 flex overflow-hidden min-h-0 relative">
    {#if selectedGame}
      <BigPictureGameDetail
        game={selectedGame}
        downloadPath={settings?.downloadPath || 'C:\\Ducke'}
        onBack={handleBackFromDetail}
        {onStartDownload}
        {onSelectFolder}
        {onUpdateDownloadPath}
        {activeDownloads}
      />
    {:else if currentBpTab === 'home'}
      <BigPictureHomeShelves
        {games}
        {torrentGames}
        {activeDownloads}
        {hasFtpServers}
        {hasTorrentSources}
        {downloadHistory}
        downloadPath={settings?.downloadPath || 'C:\\Ducke'}
        onSelectGame={handleSelectGame}
        {onStartDownload}
        onGoToCatalog={() => openLibraryWithFilter('catalog')}
        onGoToTorrents={() => openLibraryWithFilter('catalog')}
        onGoToFavorites={() => openLibraryWithFilter('favorites')}
        onGoToDownloads={() => switchTab('downloads')}
        onGoToCommunity={() => switchTab('community')}
      />
    {:else if currentBpTab === 'library'}
      <BigPictureLibrary
        {games}
        {torrentGames}
        {hasFtpServers}
        {hasTorrentSources}
        isLoading={isCatalogLoading || isTorrentsLoading}
        {activeDownloads}
        {downloadHistory}
        bind:searchQuery
        initialFilter={libraryInitialFilter}
        downloadPath={settings?.downloadPath || 'C:\\Ducke'}
        onSelectGame={handleSelectGame}
        {onStartDownload}
      />
    {:else if currentBpTab === 'community'}
      <BigPictureCommunity onOpenFolder={onOpenFolder} />
    {:else if currentBpTab === 'downloads'}
      <BigPictureDownloads
        {games}
        {torrentGames}
        {activeDownloads}
        {downloadHistory}
        downloadPath={settings?.downloadPath || ''}
        onPause={onPauseDownload}
        onResume={onResumeDownload}
        onCancel={onCancelDownload}
        {onPauseAll}
        {onResumeAll}
        {onClearCompleted}
        {onDeleteRecord}
        {onOpenFolder}
        onSelectGame={handleSelectGame}
        onGoToCatalog={() => openLibraryWithFilter('catalog')}
      />
    {:else if currentBpTab === 'settings'}
      <BigPictureSettings
        {settings}
        {onSaveSettings}
        {onImportFile}
        {onTestConnection}
        {onSelectFolder}
        {onOpenFolder}
        {onOpenConfigFolder}
        {onClearMetadataCache}
        {onSwitchToDesktop}
        {onCloseApp}
      />
    {/if}
  </div>
  </div>

  <!-- SteamOS Left Main Menu -->
  <BigPictureMainMenu
    isOpen={isMainMenuOpen}
    activeTab={currentBpTab}
    {activeDownloadsCount}
    onSelectTab={switchTab}
    {onSwitchToDesktop}
    {onCloseApp}
    onClose={() => (isMainMenuOpen = false)}
  />

  <!-- SteamOS Right Quick Access Menu -->
  <BigPictureQuickAccess
    isOpen={isQamOpen}
    {settings}
    {onPauseDownload}
    {onResumeDownload}
    {onUpdateSpeedLimit}
    onGoToDownloads={() => switchTab('downloads')}
    onToggleSearch={() => (isSearchOpen = true)}
    {onSwitchToDesktop}
    {onCloseApp}
    onClose={() => (isQamOpen = false)}
  />

  <!-- Global Quick Search Modal -->
  <BigPictureSearchModal
    isOpen={isSearchOpen}
    {games}
    {torrentGames}
    bind:searchQuery
    onSelectGame={handleSelectGame}
    onViewAllInLibrary={(q) => {
      searchQuery = q;
      libraryInitialFilter = 'all';
      activeTab = 'library';
      selectedGame = null;
    }}
    onClose={() => (isSearchOpen = false)}
  />

  <BigPictureFooter
    hints={footerHints}
    showSystemHints={!isVideoPlayerOpen && !isTheaterActive}
    onOpenMenu={() => {
      isQamOpen = false;
      isSearchOpen = false;
      isMainMenuOpen = true;
    }}
    onOpenQam={() => {
      isMainMenuOpen = false;
      isSearchOpen = false;
      isQamOpen = true;
    }}
  />
</div>
