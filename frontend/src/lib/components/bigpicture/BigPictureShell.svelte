<script lang="ts">
  import { onMount } from 'svelte';
  import BigPictureHeader, { type BpTabType } from './BigPictureHeader.svelte';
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
    onOpenFolder = () => {},
    onOpenConfigFolder = async () => {},
    onClearMetadataCache = async () => 0,
    onSwitchToDesktop = () => {},
    onCloseApp = () => {}
  }: Props = $props();

  // Keep reference to bpPreferences initialized early so sound mute syncs cleanly
  void bpPreferences;

  const BP_TABS: BpTabType[] = ['home', 'library', 'community', 'downloads', 'settings'];

  let currentBpTab = $derived<BpTabType>(
    BP_TABS.includes(activeTab as BpTabType) ? (activeTab as BpTabType) : 'home'
  );

  let selectedGame = $state<any | null>(null);
  let isSearchOpen = $state<boolean>(false);
  let searchQuery = $state<string>('');
  let isTheaterActive = $state<boolean>(false);
  let libraryInitialFilter = $state<'all' | 'favorites' | 'ftp' | 'torrent' | 'downloading' | 'has_steam'>('all');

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
    sound.playTab();
  }

  function handleSelectGame(game: any) {
    selectedGame = game;
  }

  function handleBackToLibrary() {
    selectedGame = null;
    isTheaterActive = false;
    gamepad.retryFocusZone('grid');
  }

  function openLibraryWithFilter(filter: 'all' | 'favorites' | 'ftp' | 'torrent') {
    libraryInitialFilter = filter;
    activeTab = 'library';
    selectedGame = null;
  }

  onMount(() => {
    const handleGoBack = (e: CustomEvent) => {
      if (e.defaultPrevented) return;

      if (isSearchOpen) {
        isSearchOpen = false;
        e.preventDefault();
        return;
      }
      if (selectedGame) {
        handleBackToLibrary();
        e.preventDefault();
        return;
      }
      if (currentBpTab !== 'home') {
        activeTab = 'home';
        e.preventDefault();
        gamepad.retryFocusZone('grid');
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      const target = e.target as HTMLElement | null;
      const isInput = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT');
      if (isInput) return;

      if (e.key === 'Escape' || e.key === 'Backspace') {
        const ev = new CustomEvent('app:go-back', { cancelable: true });
        window.dispatchEvent(ev);
        e.preventDefault();
        return;
      }

      if (e.key === '/' && !isSearchOpen) {
        isSearchOpen = true;
        e.preventDefault();
        return;
      }

      if (selectedGame || isSearchOpen || gamepad.isModalActive()) return;

      // Keyboard quick tab switching: Q / E or 1-4
      if (e.key === 'q' || e.key === 'Q' || e.key === 'й' || e.key === 'Й') {
        const idx = BP_TABS.indexOf(currentBpTab);
        switchTab(BP_TABS[(idx - 1 + BP_TABS.length) % BP_TABS.length]);
        e.preventDefault();
      } else if (e.key === 'e' || e.key === 'E' || e.key === 'у' || e.key === 'У') {
        const idx = BP_TABS.indexOf(currentBpTab);
        switchTab(BP_TABS[(idx + 1) % BP_TABS.length]);
        e.preventDefault();
      } else if (e.key >= '1' && e.key <= '4' && !e.ctrlKey && !e.altKey) {
        switchTab(BP_TABS[Number(e.key) - 1]);
        e.preventDefault();
      }
    };

    const handleToggleMenu = () => {
      if (currentBpTab === 'settings') {
        activeTab = 'home';
      } else {
        selectedGame = null;
        isSearchOpen = false;
        activeTab = 'settings';
      }
      gamepad.retryFocusZone('list');
    };

    const handleToggleSearch = () => {
      isSearchOpen = !isSearchOpen;
    };

    const handleTheaterMode = (e: CustomEvent) => {
      isTheaterActive = !!e.detail?.active;
    };

    const handleAppNavigate = (e: any) => {
      const next = e?.detail?.tab;
      if (next === 'catalog' || next === 'torrents' || next === 'favorites') {
        libraryInitialFilter = next === 'favorites' ? 'favorites' : next === 'torrents' ? 'torrent' : 'ftp';
        activeTab = 'library';
      } else if (next) {
        activeTab = next;
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('app:go-back', handleGoBack as EventListener);
    window.addEventListener('app:toggle-menu', handleToggleMenu);
    window.addEventListener('app:toggle-search', handleToggleSearch);
    window.addEventListener('app:theater-mode', handleTheaterMode as EventListener);
    window.addEventListener('app:navigate', handleAppNavigate as EventListener);

    return () => {
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('app:go-back', handleGoBack as EventListener);
      window.removeEventListener('app:toggle-menu', handleToggleMenu);
      window.removeEventListener('app:toggle-search', handleToggleSearch);
      window.removeEventListener('app:theater-mode', handleTheaterMode as EventListener);
      window.removeEventListener('app:navigate', handleAppNavigate as EventListener);
    };
  });
</script>

<div class="h-screen w-screen flex flex-col overflow-hidden bg-canvas text-white selection:bg-accent selection:text-accent-fg font-sans-ui select-none">
  {#if !isTheaterActive}
    <BigPictureHeader
      activeTab={currentBpTab}
      onTabChange={switchTab}
      activeDownloadsCount={(activeDownloads || []).filter((d) => d && (d.status === 'downloading' || d.status === 'extracting' || d.status === 'queued')).length}
      {isGamepadConnected}
      onToggleSearch={() => (isSearchOpen = !isSearchOpen)}
      {onSwitchToDesktop}
      {onCloseApp}
    />
  {/if}

  <!-- Main Stage -->
  <div class="flex-1 flex overflow-hidden min-h-0 relative">
    {#if selectedGame}
      <BigPictureGameDetail
        game={selectedGame}
        downloadPath={settings?.downloadPath || 'C:\\Ducke'}
        onBack={handleBackToLibrary}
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
        onGoToCatalog={() => openLibraryWithFilter('ftp')}
        onGoToTorrents={() => openLibraryWithFilter('torrent')}
        onGoToFavorites={() => openLibraryWithFilter('favorites')}
        onGoToDownloads={() => switchTab('downloads')}
      />
    {:else if currentBpTab === 'library'}
      <BigPictureLibrary
        {games}
        {torrentGames}
        {hasFtpServers}
        {hasTorrentSources}
        isLoading={isCatalogLoading || isTorrentsLoading}
        {activeDownloads}
        bind:searchQuery
        initialFilter={libraryInitialFilter}
        onSelectGame={handleSelectGame}
        onOpenSearch={() => (isSearchOpen = true)}
      />
    {:else if currentBpTab === 'community'}
      <BigPictureCommunity />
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
        onGoToCatalog={() => openLibraryWithFilter('all')}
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

  <!-- Global Quick Search Modal -->
  <BigPictureSearchModal
    isOpen={isSearchOpen}
    {games}
    {torrentGames}
    bind:searchQuery
    onSelectGame={handleSelectGame}
    onViewAllInLibrary={(q) => {
      searchQuery = q;
      activeTab = 'library';
      selectedGame = null;
    }}
    onClose={() => (isSearchOpen = false)}
  />

  {#snippet hudAction(key: string, label: string, primary = false)}
    <div class="flex items-center gap-1.5">
      <span
        class="h-4 min-w-4 px-1.5 rounded-[5px] text-[10px] font-mono font-bold flex items-center justify-center {primary
          ? 'bg-white text-canvas'
          : 'bg-white/[0.1] border border-white/10 text-white'}"
      >{key}</span>
      <span class="text-subtle">{label}</span>
    </div>
  {/snippet}

  <!-- SteamOS Gamepad Footer HUD -->
  <footer class="h-10 px-6 sm:px-8 flex items-center justify-between bg-canvas border-t border-white/[0.06] text-muted text-xs font-medium z-30 select-none flex-shrink-0">
    <div class="flex items-center gap-5 sm:gap-6 flex-wrap">
      {#if isTheaterActive}
        {@render hudAction('A', 'Пауза', true)}
        {@render hudAction('B', 'Выход')}
        {@render hudAction('X', 'Звук')}
        {@render hudAction('LB / RB', 'Медиа')}
      {:else if selectedGame}
        {@render hudAction('A', 'Скачать / Играть', true)}
        {@render hudAction('B', 'Назад')}
        {@render hudAction('X', 'Опции')}
        {@render hudAction('Y', 'Избранное')}
        {@render hudAction('↑', 'Медиа')}
      {:else if currentBpTab === 'home'}
        {@render hudAction('A', 'Подробнее', true)}
        {@render hudAction('X', 'Опции')}
        {@render hudAction('Y', 'Избранное')}
        {@render hudAction('LB / RB', 'Вкладки')}
      {:else if currentBpTab === 'library'}
        {@render hudAction('A', 'Открыть', true)}
        {@render hudAction('B', 'Главная')}
        {@render hudAction('X', 'Поиск')}
        {@render hudAction('Y', 'Сортировка')}
        {@render hudAction('LB / RB', 'Вкладки')}
        {@render hudAction('LT / RT', 'Страница')}
      {:else if currentBpTab === 'community'}
        {@render hudAction('A', 'Открыть', true)}
        {@render hudAction('B', 'Назад')}
        {@render hudAction('LB / RB', 'Вкладки')}
      {:else if currentBpTab === 'downloads'}
        {@render hudAction('A', 'Действие', true)}
        {@render hudAction('B', 'Главная')}
        {@render hudAction('X', 'Поиск')}
        {@render hudAction('Y', 'Сортировка')}
        {@render hudAction('LB / RB', 'Вкладки')}
      {:else if currentBpTab === 'settings'}
        {@render hudAction('A', 'Выбрать', true)}
        {@render hudAction('B', 'Назад')}
        {@render hudAction('→ / ←', 'Панели')}
        {@render hudAction('LB / RB', 'Вкладки')}
      {/if}
    </div>

    <div class="flex items-center gap-4 text-[11px] text-[#64748b]">
      <span>Ducke Console</span>
      {#if isGamepadConnected}
        <span class="inline-flex items-center gap-1.5 text-emerald-400 font-semibold">
          <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
          Геймпад подключен
        </span>
      {/if}
    </div>
  </footer>
</div>
