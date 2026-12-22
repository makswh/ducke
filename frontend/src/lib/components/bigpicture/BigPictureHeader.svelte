<script module lang="ts">
  export type BpTabType = 'home' | 'library' | 'community' | 'downloads' | 'settings';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import {
    House,
    SquaresFour,
    UsersThree,
    DownloadSimple,
    Gear,
    MagnifyingGlass,
    Monitor,
    Clock,
    GameController,
    X
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { EventsOn } from '../../../../wailsjs/runtime/runtime';

  let {
    activeTab = 'home',
    onTabChange = (() => {}) as (t: BpTabType) => void,
    activeDownloadsCount = 0,
    isGamepadConnected = false,
    onToggleSearch = (() => {}) as () => void,
    onSwitchToDesktop = (() => {}) as () => void,
    onCloseApp = (() => {}) as () => void
  }: {
    activeTab?: BpTabType;
    onTabChange?: (t: BpTabType) => void;
    activeDownloadsCount?: number;
    isGamepadConnected?: boolean;
    onToggleSearch?: () => void;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
  } = $props();

  let currentTime = $state<string>('');
  let hasUpdateAvailable = $state<boolean>(false);

  function updateTime() {
    const now = new Date();
    currentTime = now.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
  }

  onMount(() => {
    updateTime();
    const timer = setInterval(updateTime, 15000);
    const unsubUpdate = EventsOn('update:available', () => {
      hasUpdateAvailable = true;
    });
    return () => {
      clearInterval(timer);
      if (typeof unsubUpdate === 'function') unsubUpdate();
    };
  });
</script>

<header data-nav-zone="header" class="h-14 sm:h-16 w-full bg-canvas border-b border-white/[0.06] flex items-center justify-between px-4 sm:px-6 select-none flex-shrink-0 z-40">
  <!-- Left: Logo, Clock & Controller Status -->
  <div class="flex items-center gap-3 sm:gap-4 min-w-0">
    <button
      data-nav-item
      type="button"
      class="flex items-center gap-2 cursor-pointer focus:outline-none"
      onclick={() => {
        sound.playTab();
        onTabChange('home');
      }}
      title="На главную"
    >
      <div class="w-7 h-7 rounded-[10px] bg-white/[0.04] flex items-center justify-center overflow-hidden border border-white/10">
        <img src="/appicon.png" alt="Ducke" class="w-5 h-5 object-contain" />
      </div>
      <span class="text-xs font-black tracking-widest text-white uppercase hidden md:inline">DUCKE</span>
    </button>

    <div class="flex items-center gap-1.5 text-xs font-mono font-bold text-muted pl-2 border-l border-white/[0.08]">
      <Clock size={14} class="text-[#64748b]" />
      <span>{currentTime}</span>
    </div>

    {#if isGamepadConnected}
      <div class="hidden sm:flex items-center gap-1.5 text-xs text-emerald-400 pl-2 border-l border-white/[0.08]" title="Геймпад подключен">
        <GameController size={14} />
        <span class="text-[11px] font-medium hidden lg:inline">Геймпад</span>
      </div>
    {/if}
  </div>

  <!-- Center: 4-Tab Console Navigation -->
  <nav class="flex items-center gap-1 sm:gap-1.5">
    <span class="px-1.5 py-0.5 rounded-[6px] bg-white/[0.04] text-[9px] font-mono font-bold text-muted hidden xl:inline">LB</span>

    <button
      data-nav-item
      type="button"
      class="px-3.5 sm:px-4 py-2 rounded-[12px] text-xs font-semibold transition-all cursor-pointer flex items-center gap-1.5 {activeTab === 'home' ? 'bg-white/[0.10] text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
      onclick={() => {
        sound.playTab();
        onTabChange('home');
      }}
    >
      <House size={15} class={activeTab === 'home' ? 'text-sky-400' : 'text-[#64748b]'} />
      <span class="hidden sm:inline">Главная</span>
    </button>

    <button
      data-nav-item
      type="button"
      class="px-3.5 sm:px-4 py-2 rounded-[12px] text-xs font-semibold transition-all cursor-pointer flex items-center gap-1.5 {activeTab === 'library' ? 'bg-white/[0.10] text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
      onclick={() => {
        sound.playTab();
        onTabChange('library');
      }}
    >
      <SquaresFour size={15} class={activeTab === 'library' ? 'text-sky-400' : 'text-[#64748b]'} />
      <span class="hidden sm:inline">Библиотека</span>
    </button>

    <button
      data-nav-item
      type="button"
      class="px-3.5 sm:px-4 py-2 rounded-[12px] text-xs font-semibold transition-all cursor-pointer flex items-center gap-1.5 {activeTab === 'community' ? 'bg-white/[0.10] text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
      onclick={() => {
        sound.playTab();
        onTabChange('community');
      }}
    >
      <UsersThree size={15} class={activeTab === 'community' ? 'text-sky-400' : 'text-[#64748b]'} />
      <span class="hidden sm:inline">Сообщество</span>
    </button>

    <button
      data-nav-item
      type="button"
      class="px-3.5 sm:px-4 py-2 rounded-[12px] text-xs font-semibold transition-all cursor-pointer flex items-center gap-1.5 {activeTab === 'downloads' ? 'bg-white/[0.10] text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
      onclick={() => {
        sound.playTab();
        onTabChange('downloads');
      }}
    >
      <DownloadSimple size={15} class={activeTab === 'downloads' ? 'text-sky-400' : 'text-[#64748b]'} />
      <span class="hidden sm:inline">Загрузки</span>
      {#if activeDownloadsCount > 0}
        <span class="text-[11px] font-mono text-sky-400 font-bold tabular-nums">
          {activeDownloadsCount}
        </span>
      {/if}
    </button>

    <button
      data-nav-item
      type="button"
      class="px-3.5 sm:px-4 py-2 rounded-[12px] text-xs font-semibold transition-all cursor-pointer flex items-center gap-1.5 {activeTab === 'settings' ? 'bg-white/[0.10] text-white' : 'text-muted hover:text-white hover:bg-white/[0.04]'}"
      onclick={() => {
        sound.playTab();
        onTabChange('settings');
      }}
    >
      <Gear size={15} class={activeTab === 'settings' ? 'text-sky-400' : 'text-[#64748b]'} />
      <span class="hidden sm:inline">Настройки</span>
      {#if hasUpdateAvailable}
        <span class="w-2 h-2 rounded-full bg-sky-400 animate-pulse" title="Доступно обновление"></span>
      {/if}
    </button>

    <span class="px-1.5 py-0.5 rounded-[6px] bg-white/[0.04] text-[9px] font-mono font-bold text-muted hidden xl:inline">RB</span>
  </nav>

  <!-- Right: Global Search, Switch to Desktop, Close -->
  <div class="flex items-center gap-1.5 sm:gap-2">
    <button
      data-nav-item
      type="button"
      class="px-3 sm:px-3.5 py-2 rounded-[12px] bg-white/[0.04] hover:bg-white/[0.08] text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer transition-colors"
      onclick={onToggleSearch}
      title="Глобальный поиск [Ctrl+F / X]"
    >
      <MagnifyingGlass size={15} class="text-sky-400" />
      <span class="hidden sm:inline">Поиск</span>
      <span class="w-4 h-4 rounded-full bg-sky-400 text-accent-fg text-[10px] font-black flex items-center justify-center leading-none">X</span>
    </button>

    <button
      data-nav-item
      type="button"
      class="px-3 sm:px-3.5 py-2 rounded-[12px] bg-white/[0.04] hover:bg-white/[0.08] text-muted hover:text-white text-xs font-medium flex items-center gap-1.5 cursor-pointer transition-colors"
      onclick={onSwitchToDesktop}
      title="Переключить в режим рабочего стола [F11]"
    >
      <Monitor size={15} />
      <span class="hidden lg:inline">Рабочий стол</span>
    </button>

    <button
      data-nav-item
      type="button"
      class="p-2 rounded-[8px] text-muted hover:text-white hover:bg-[#e81123] transition-colors cursor-pointer"
      onclick={onCloseApp}
      title="Закрыть приложение"
    >
      <X size={15} weight="bold" />
    </button>
  </div>
</header>
