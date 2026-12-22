<script lang="ts">
  import { onMount } from 'svelte';
  import {
    FolderOpen,
    TelevisionSimple,
    SignOut,
    ArrowClockwise,
    Trash,
    Pause,
    Play,
    Sliders,
    Info,
    CheckCircle,
    DownloadSimple,
    Terminal,
    FileText,
    BookmarkSimple,
    Folder,
    Command,
    HardDrive,
    Database,
    Magnet,
    BookOpen,
    Compass,
    Sun,
    Moon,
    Palette
  } from 'phosphor-svelte';

  let {
    currentTheme = 'dark' as 'dark' | 'light',
    onToggleTheme = () => {},
    downloadPath = 'C:\\Ducke',
    hasActiveDownloads = false,
    hasPausedDownloads = false,
    onOpenSettingsSubTab = (subTab: string) => {},
    onOpenFavoritesFilter = (filter: string) => {},
    onOpenFolder = (path: string) => {},
    onOpenConfigFolder = () => {},
    onToggleBigPicture = () => {},
    onRefreshCatalog = () => {},
    onClearMetadataCache = () => {},
    onPauseAllDownloads = () => {},
    onResumeAllDownloads = () => {},
    onClearCompletedDownloads = () => {},
    onImportFileZilla = () => {},
    onTestConnection = () => {},
    onCheckForUpdates = () => {},
    onExportLogs = () => {},
    onOpenShortcutsHelp = () => {},
    onOpenWizard = () => {},
    onQuit = () => {}
  } = $props();

  type MenuId = 'ducke' | 'view' | 'tools' | 'help' | null;
  let activeMenu = $state<MenuId>(null);
  let menuBarContainer: HTMLElement | null = null;

  function toggleMenu(id: MenuId) {
    activeMenu = activeMenu === id ? null : id;
  }

  function handleMenuHover(id: MenuId) {
    if (activeMenu !== null) {
      activeMenu = id;
    }
  }

  function closeMenu() {
    activeMenu = null;
  }

  function handleAction(action: () => void) {
    closeMenu();
    action();
  }

  function handleWindowClick(e: MouseEvent) {
    if (menuBarContainer && !menuBarContainer.contains(e.target as Node)) {
      closeMenu();
    }
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape' && activeMenu !== null) {
      closeMenu();
      e.stopPropagation();
    }
  }

  onMount(() => {
    window.addEventListener('click', handleWindowClick);
    window.addEventListener('keydown', handleWindowKeyDown);
    return () => {
      window.removeEventListener('click', handleWindowClick);
      window.removeEventListener('keydown', handleWindowKeyDown);
    };
  });
</script>

<nav
  bind:this={menuBarContainer}
  class="flex items-center h-full gap-0.5 relative select-none font-sans"
  style="--wails-draggable: no-drag;"
>
  <!-- 1. Menu: Logo + DUCKE -->
  <div class="relative">
    <button
      type="button"
      class="h-7 flex items-center gap-2 px-2 rounded-[6px] transition-colors duration-150 cursor-pointer {activeMenu === 'ducke' ? 'bg-white/[0.08] text-white' : 'hover:bg-white/[0.05] text-white/75 hover:text-white'}"
      onclick={(e) => {
        e.stopPropagation();
        toggleMenu('ducke');
      }}
      onmouseenter={() => handleMenuHover('ducke')}
      aria-label="Меню Ducke"
    >
      <img src="/appicon.png" alt="Ducke" class="w-4 h-4 object-contain" />
      <span class="font-semibold font-mono text-[11px] tracking-wider uppercase text-white/90">DUCKE</span>
    </button>

    {#if activeMenu === 'ducke'}
      <div
        class="absolute left-0 top-full mt-1.5 z-50 w-56 rounded-[8px] bg-elevated p-1.5 text-[12px] text-white/80 font-sans space-y-2 animate-fade-in"
      >
        <div>
          <div class="px-2.5 py-1 text-[10px] uppercase tracking-wider text-white/35 font-medium">
            Настройки
          </div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('storage'))}
          >
            <span class="flex items-center gap-2">
              <HardDrive size={14} class="text-white/45" />
              <span>Хранилище</span>
            </span>
            <kbd class="text-[10px] font-mono text-white/35">Ctrl+,</kbd>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('server'))}
          >
            <Database size={14} class="text-white/45" />
            <span>Серверы</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('torrents'))}
          >
            <Magnet size={14} class="text-white/45" />
            <span>Торренты</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('downloads'))}
          >
            <Sliders size={14} class="text-white/45" />
            <span>Загрузки</span>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenFolder(downloadPath))}
            title={downloadPath}
          >
            <FolderOpen size={14} class="text-white/45" />
            <span>Папка загрузок</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenConfigFolder())}
          >
            <Folder size={14} class="text-white/45" />
            <span>Папка настроек</span>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onToggleBigPicture())}
          >
            <span class="flex items-center gap-2">
              <TelevisionSimple size={14} class="text-accent" />
              <span>Big Picture</span>
            </span>
            <kbd class="text-[10px] font-mono text-white/35">F11</kbd>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between hover:bg-rose-500/15 text-rose-300/85 hover:text-rose-200 transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onQuit())}
          >
            <span class="flex items-center gap-2">
              <SignOut size={14} />
              <span>Выход</span>
            </span>
            <kbd class="text-[10px] font-mono text-rose-300/50">Alt+F4</kbd>
          </button>
        </div>
      </div>
    {/if}
  </div>

  <!-- 2. Menu: Вид -->
  <div class="relative">
    <button
      type="button"
      class="h-7 px-2.5 rounded-[6px] text-[12px] transition-colors duration-150 cursor-pointer {activeMenu === 'view' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.05]'}"
      onclick={(e) => {
        e.stopPropagation();
        toggleMenu('view');
      }}
      onmouseenter={() => handleMenuHover('view')}
    >
      Вид
    </button>

    {#if activeMenu === 'view'}
      <div
        class="absolute left-0 top-full mt-1.5 z-50 w-56 rounded-[8px] bg-elevated p-1.5 text-[12px] text-white/80 font-sans space-y-2 animate-fade-in"
      >
        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onRefreshCatalog())}
          >
            <span class="flex items-center gap-2">
              <ArrowClockwise size={14} class="text-white/45" />
              <span>Обновить каталог</span>
            </span>
            <kbd class="text-[10px] font-mono text-white/35">F5</kbd>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onClearMetadataCache())}
          >
            <Trash size={14} class="text-white/45" />
            <span>Очистить кэш</span>
          </button>
        </div>

        <div>
          <div class="px-2.5 py-1 text-[10px] uppercase tracking-wider text-white/35 font-medium">
            Избранное
          </div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenFavoritesFilter('planned'))}
          >
            <BookmarkSimple size={14} class="text-white/45" />
            <span>В планах</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenFavoritesFilter('playing'))}
          >
            <BookmarkSimple size={14} class="text-accent" />
            <span>Прохожу</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenFavoritesFilter('completed'))}
          >
            <CheckCircle size={14} class="text-white/45" />
            <span>Пройдено</span>
          </button>
        </div>

        <div>
          <div class="px-2.5 py-1 text-[10px] uppercase tracking-wider text-white/35 font-medium">
            Оформление
          </div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onToggleTheme())}
          >
            {#if currentTheme === 'light'}
              <Moon size={14} class="text-white/45" />
              <span>Тёмная тема</span>
            {:else}
              <Sun size={14} class="text-white/45" />
              <span>Светлая тема</span>
            {/if}
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('interface'))}
          >
            <Palette size={14} class="text-white/45" />
            <span>Оформление...</span>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('logs'))}
          >
            <Terminal size={14} class="text-white/45" />
            <span>Журнал логов</span>
          </button>
        </div>
      </div>
    {/if}
  </div>

  <!-- 3. Menu: Инструменты -->
  <div class="relative">
    <button
      type="button"
      class="h-7 px-2.5 rounded-[6px] text-[12px] transition-colors duration-150 cursor-pointer {activeMenu === 'tools' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.05]'}"
      onclick={(e) => {
        e.stopPropagation();
        toggleMenu('tools');
      }}
      onmouseenter={() => handleMenuHover('tools')}
    >
      Инструменты
    </button>

    {#if activeMenu === 'tools'}
      <div
        class="absolute left-0 top-full mt-1.5 z-50 w-56 rounded-[8px] bg-elevated p-1.5 text-[12px] text-white/80 font-sans space-y-2 animate-fade-in"
      >
        <div>
          <div class="px-2.5 py-1 text-[10px] uppercase tracking-wider text-white/35 font-medium">
            Очередь загрузок
          </div>
          <button
            type="button"
            disabled={!hasActiveDownloads}
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-35 disabled:cursor-not-allowed"
            onclick={() => handleAction(() => onPauseAllDownloads())}
          >
            <Pause size={14} class="text-white/45" />
            <span>Приостановить всё</span>
          </button>
          <button
            type="button"
            disabled={!hasPausedDownloads}
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-35 disabled:cursor-not-allowed"
            onclick={() => handleAction(() => onResumeAllDownloads())}
          >
            <Play size={14} class="text-white/45" />
            <span>Возобновить всё</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onClearCompletedDownloads())}
          >
            <Trash size={14} class="text-white/45" />
            <span>Очистить завершённые</span>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenWizard())}
          >
            <Compass size={14} class="text-white/45" />
            <span>Мастер настройки...</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onImportFileZilla())}
          >
            <FileText size={14} class="text-white/45" />
            <span>Импорт FileZilla...</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onTestConnection())}
          >
            <CheckCircle size={14} class="text-white/45" />
            <span>Проверить FTP</span>
          </button>
        </div>
      </div>
    {/if}
  </div>

  <!-- 4. Menu: Справка -->
  <div class="relative">
    <button
      type="button"
      class="h-7 px-2.5 rounded-[6px] text-[12px] transition-colors duration-150 cursor-pointer {activeMenu === 'help' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/50 hover:text-white/90 hover:bg-white/[0.05]'}"
      onclick={(e) => {
        e.stopPropagation();
        toggleMenu('help');
      }}
      onmouseenter={() => handleMenuHover('help')}
    >
      Справка
    </button>

    {#if activeMenu === 'help'}
      <div
        class="absolute left-0 top-full mt-1.5 z-50 w-56 rounded-[8px] bg-elevated p-1.5 text-[12px] text-white/80 font-sans space-y-2 animate-fade-in"
      >
        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('help'))}
          >
            <BookOpen size={14} class="text-white/45" />
            <span>Справка</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center justify-between hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenShortcutsHelp())}
          >
            <span class="flex items-center gap-2">
              <Command size={14} class="text-white/45" />
              <span>Горячие клавиши</span>
            </span>
            <kbd class="text-[10px] font-mono text-white/35">F1</kbd>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onCheckForUpdates())}
          >
            <ArrowClockwise size={14} class="text-white/45" />
            <span>Проверить обновления</span>
          </button>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onExportLogs())}
          >
            <DownloadSimple size={14} class="text-white/45" />
            <span>Экспорт логов...</span>
          </button>
        </div>

        <div>
          <button
            type="button"
            class="w-full text-left px-2.5 py-1.5 rounded-[6px] flex items-center gap-2 hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => handleAction(() => onOpenSettingsSubTab('about'))}
          >
            <Info size={14} class="text-white/45" />
            <span>О программе</span>
          </button>
        </div>
      </div>
    {/if}
  </div>
</nav>
