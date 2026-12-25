<script lang="ts">
  import { onMount } from 'svelte';
  import { Minus, Square, Copy, X, TelevisionSimple, MagnifyingGlass } from 'phosphor-svelte';
  import TopMenuBar from './TopMenuBar.svelte';
  import {
    WindowMinimise,
    WindowToggleMaximise,
    WindowIsMaximised,
    WindowClose,
    Quit
  } from '../wails/runtime';
  import { QuitApp } from '../../../bindings/gamevault/app';

  let {
    onToggleBigPicture = () => {},
    onFocusSearch = () => {},
    activeTab = 'catalog',
    currentTheme = 'dark' as 'dark' | 'light',
    onToggleTheme = () => {},
    downloadPath = 'C:\\Ducke',
    hasActiveDownloads = false,
    hasPausedDownloads = false,
    onOpenSettingsSubTab = (subTab: string) => {},
    onOpenFavoritesFilter = (filter: string) => {},
    onOpenFolder = (path: string) => {},
    onOpenConfigFolder = () => {},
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
    onOpenWizard = () => {}
  } = $props();

  let isMaximised = $state<boolean>(false);

  async function checkMaximised() {
    try {
      isMaximised = await WindowIsMaximised();
    } catch {
      // ignore
    }
  }

  function handleMinimise() {
    try {
      WindowMinimise();
    } catch (e) {
      console.error(e);
    }
  }

  function handleToggleMaximise() {
    try {
      WindowToggleMaximise();
      setTimeout(checkMaximised, 100);
    } catch (e) {
      console.error(e);
    }
  }

  function handleClose() {
    try {
      WindowClose();
    } catch (e) {
      console.error(e);
    }
  }

  function handleQuitApp() {
    try {
      QuitApp().catch(() => Quit());
    } catch (e) {
      console.error(e);
      try {
        Quit();
      } catch {
        // ignore
      }
    }
  }

  onMount(() => {
    checkMaximised();
    window.addEventListener('resize', checkMaximised);
    return () => {
      window.removeEventListener('resize', checkMaximised);
    };
  });
</script>

<!-- Lightweight Seamless Window Titlebar (40px, no bottom border) -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<header
  class="h-10 w-full bg-canvas theme-chrome-top flex items-center justify-between select-none z-50 flex-shrink-0 px-3"
  style="--wails-draggable: drag;"
  ondblclick={handleToggleMaximise}
>
  <!-- Left: Menu Bar -->
  <div class="flex items-center">
    <TopMenuBar
      {currentTheme}
      {onToggleTheme}
      {downloadPath}
      {hasActiveDownloads}
      {hasPausedDownloads}
      {onOpenSettingsSubTab}
      {onOpenFavoritesFilter}
      {onOpenFolder}
      {onOpenConfigFolder}
      {onToggleBigPicture}
      {onRefreshCatalog}
      {onClearMetadataCache}
      {onPauseAllDownloads}
      {onResumeAllDownloads}
      {onClearCompletedDownloads}
      {onImportFileZilla}
      {onTestConnection}
      {onCheckForUpdates}
      {onExportLogs}
      {onOpenShortcutsHelp}
      {onOpenWizard}
      onQuit={handleQuitApp}
    />
  </div>

  <!-- Center: Draggable Area -->
  <div class="flex-1 h-full" style="--wails-draggable: drag;"></div>

  <!-- Right: Search, Big Picture & Window Controls -->
  <div class="flex items-center h-full gap-1" style="--wails-draggable: no-drag;">
    <!-- Quiet Search Trigger -->
    <button
      type="button"
      class="h-7 px-2.5 rounded-[6px] flex items-center gap-2 text-[11.5px] text-white/45 hover:text-white hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
      onclick={() => onFocusSearch()}
      title="Поиск по каталогу (Ctrl+F)"
      aria-label="Поиск"
    >
      <MagnifyingGlass size={13} weight="regular" />
      <span class="hidden md:inline">Поиск</span>
      <kbd class="hidden lg:inline text-[10px] font-mono text-white/30">Ctrl+F</kbd>
    </button>

    <!-- Big Picture Switcher (no border, no idle box) -->
    <button
      type="button"
      class="h-7 px-2.5 rounded-[6px] flex items-center gap-1.5 text-[11.5px] font-medium text-white/55 hover:text-white hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer mr-1"
      onclick={() => onToggleBigPicture()}
      title="Big Picture (F11)"
      aria-label="Big Picture"
    >
      <TelevisionSimple size={14} weight="regular" class="text-accent/85" />
      <span class="hidden sm:inline">Big Picture</span>
    </button>

    <!-- Minimize -->
    <button
      type="button"
      class="h-7 w-7 rounded-[6px] flex items-center justify-center text-white/45 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
      onclick={handleMinimise}
      title="Свернуть"
      aria-label="Свернуть"
    >
      <Minus size={13} weight="bold" />
    </button>

    <!-- Maximize / Restore -->
    <button
      type="button"
      class="h-7 w-7 rounded-[6px] flex items-center justify-center text-white/45 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
      onclick={handleToggleMaximise}
      title={isMaximised ? 'Восстановить' : 'Развернуть'}
      aria-label={isMaximised ? 'Восстановить' : 'Развернуть'}
    >
      {#if isMaximised}
        <Copy size={12} weight="regular" class="rotate-180" />
      {:else}
        <Square size={12} weight="regular" />
      {/if}
    </button>

    <!-- Close -->
    <button
      type="button"
      class="h-7 w-7 rounded-[6px] flex items-center justify-center text-white/45 hover:text-pure-white hover:bg-rose-500/80 transition-colors duration-150 cursor-pointer"
      onclick={handleClose}
      title="Закрыть"
      aria-label="Закрыть"
    >
      <X size={13} weight="bold" />
    </button>
  </div>
</header>
