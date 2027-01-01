<script module lang="ts">
  export type BpTabType = 'home' | 'library' | 'community' | 'downloads' | 'settings';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import {
    MagnifyingGlass,
    DownloadSimple,
    GameController,
    DotsThree,
    ArrowLeft
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { communityStore } from '../../stores/community.svelte';

  let {
    activeTab = 'home',
    detailTitle = '',
    overlay = false,
    activeDownloadsCount = 0,
    activeDownloadPercent = 0,
    isGamepadConnected = false,
    onOpenQam = () => {},
    onToggleSearch = () => {},
    onOpenDownloads = () => {},
    onBack = () => {}
  }: {
    activeTab?: BpTabType;
    detailTitle?: string;
    overlay?: boolean;
    activeDownloadsCount?: number;
    activeDownloadPercent?: number;
    isGamepadConnected?: boolean;
    onOpenQam?: () => void;
    onToggleSearch?: () => void;
    onOpenDownloads?: () => void;
    onBack?: () => void;
  } = $props();

  let currentTime = $state<string>('');
  let userLabel = $derived(communityStore.status?.nickname?.trim() || 'Ducke');
  let userInitial = $derived(userLabel.slice(0, 1).toUpperCase() || 'D');

  function updateTime() {
    currentTime = new Date().toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
  }

  onMount(() => {
    updateTime();
    const timer = setInterval(updateTime, 15000);
    return () => clearInterval(timer);
  });
</script>

<header
  data-nav-zone="header"
  data-nav-orientation="horizontal"
  class="h-14 w-full flex items-center justify-between gap-4 px-6 select-none flex-shrink-0 z-40 {overlay
    ? 'absolute top-0 inset-x-0 bg-gradient-to-b from-[#07080a]/80 via-[#07080a]/40 to-transparent'
    : 'relative bg-[#07080a] border-b border-white/[0.06]'}"
>
  <!-- Left: Search Trigger or Back on Detail -->
  <div class="flex items-center gap-3 min-w-0 shrink-0">
    {#if detailTitle}
      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          sound.playBack();
          onBack();
        }}
        class="h-9 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] border border-white/[0.08] text-white text-xs font-medium flex items-center gap-2 cursor-pointer transition-colors"
      >
        <ArrowLeft size={15} />
        <span class="max-w-[260px] truncate">{detailTitle}</span>
      </button>
    {:else}
      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          sound.playSelect();
          onToggleSearch();
        }}
        class="w-[220px] sm:w-[300px] h-9 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] border border-white/[0.08] text-[#94a3b8] hover:text-white text-xs font-medium flex items-center justify-between gap-2 cursor-pointer transition-colors"
        title="Поиск"
      >
        <span class="flex items-center gap-2.5 min-w-0">
          <MagnifyingGlass size={15} class="shrink-0" />
          <span class="truncate">Поиск игр и раздач...</span>
        </span>
        {#if inputStore.activeInputKind === 'keyboard'}
          <span data-row-muted class="px-1.5 py-0.5 rounded-none bg-white/[0.08] text-[10px] font-mono text-[#94a3b8] shrink-0">
            /
          </span>
        {/if}
      </button>
    {/if}
  </div>

  <!-- Right: Active Download, Clock, Controller, User Badge, QAM -->
  <div class="flex items-center gap-3 shrink-0">
    {#if activeDownloadsCount > 0}
      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          sound.playTab();
          onOpenDownloads();
        }}
        class="h-8 px-2.5 rounded-none bg-white/[0.06] hover:bg-white/[0.12] border border-white/[0.08] text-accent text-xs font-mono font-semibold flex items-center gap-1.5 cursor-pointer transition-colors tabular-nums"
        title="Загрузки"
      >
        <DownloadSimple size={14} />
        <span>{activeDownloadPercent > 0 ? `${Math.round(activeDownloadPercent)}%` : activeDownloadsCount}</span>
      </button>
    {/if}

    {#if isGamepadConnected}
      <span class="text-[#94a3b8] flex items-center" title="Геймпад подключён">
        <GameController size={16} />
      </span>
    {/if}

    <span class="text-xs font-mono font-medium text-white/90 tabular-nums">
      {currentTime}
    </span>

    <div
      class="flex items-center gap-2 pl-2 border-l border-white/10"
      title={userLabel}
    >
      <span class="w-7 h-7 squircle bg-[#11141c] border border-white/10 text-[11px] font-semibold text-white flex items-center justify-center">
        {userInitial}
      </span>
      <span class="text-xs font-medium text-white/85 hidden md:inline max-w-[120px] truncate">
        {userLabel}
      </span>
    </div>

    <button
      data-nav-item
      data-nav-row
      type="button"
      onclick={() => {
        sound.playTab();
        onOpenQam();
      }}
      class="w-8 h-8 rounded-none bg-white/[0.06] hover:bg-white/[0.12] border border-white/[0.08] text-white/85 hover:text-white flex items-center justify-center cursor-pointer transition-colors"
      title="Быстрый доступ"
    >
      <DotsThree size={18} weight="bold" />
    </button>
  </div>
</header>
