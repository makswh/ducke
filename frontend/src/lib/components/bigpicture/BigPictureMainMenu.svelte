<script lang="ts">
  import {
    House,
    SquaresFour,
    UsersThree,
    DownloadSimple,
    Gear,
    Monitor,
    Power
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import type { BpTabType } from './BigPictureHeader.svelte';

  let {
    isOpen = false,
    activeTab = 'home' as BpTabType,
    activeDownloadsCount = 0,
    onSelectTab = (_tab: BpTabType) => {},
    onSwitchToDesktop = () => {},
    onCloseApp = () => {},
    onClose = () => {}
  }: {
    isOpen?: boolean;
    activeTab?: BpTabType;
    activeDownloadsCount?: number;
    onSelectTab?: (tab: BpTabType) => void;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
    onClose?: () => void;
  } = $props();

  $effect(() => {
    if (isOpen) {
      window.dispatchEvent(new CustomEvent('app:modal-opened'));
    }
  });

  function close() {
    sound.playBack();
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  function pickTab(tab: BpTabType) {
    sound.playTab();
    onSelectTab(tab);
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  const navItems: { id: BpTabType; label: string; icon: any }[] = [
    { id: 'home', label: 'Главная', icon: House },
    { id: 'library', label: 'Библиотека', icon: SquaresFour },
    { id: 'community', label: 'Сообщество', icon: UsersThree },
    { id: 'downloads', label: 'Загрузки', icon: DownloadSimple },
    { id: 'settings', label: 'Настройки', icon: Gear }
  ];
</script>

{#if isOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-nav-zone="modal"
    class="fixed inset-x-0 top-0 bottom-10 z-50 flex bg-black/70 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) close();
    }}
  >
    <aside
      data-nav-orientation="vertical"
      class="bp-drawer-left w-[272px] max-w-[85vw] h-full bg-[#0d1117] border-r border-white/[0.08] flex flex-col pt-10 pb-6"
    >
      <div class="px-5 pb-5 mb-2 flex items-center gap-2.5 border-b border-white/[0.06]">
        <img src="/appicon.png" alt="Ducke" class="w-5 h-5 object-contain" />
        <span class="text-xs font-semibold tracking-widest text-white uppercase">Ducke</span>
      </div>

      <nav class="flex-1">
        {#each navItems as item (item.id)}
          {@const Icon = item.icon}
          {@const isActive = activeTab === item.id}
          <button
            data-nav-item
            data-nav-row
            data-nav-default={isActive ? '' : undefined}
            type="button"
            onclick={() => pickTab(item.id)}
            class="w-full h-12 px-5 flex items-center justify-between text-left text-sm font-medium transition-colors cursor-pointer border-l-[3px] {isActive
              ? 'border-accent bg-white/[0.06] text-white'
              : 'border-transparent text-[#cbd5e1] hover:bg-white/[0.05] hover:text-white'}"
          >
            <span class="flex items-center gap-3.5">
              <Icon size={18} class={isActive ? 'text-accent' : 'text-[#94a3b8]'} />
              <span>{item.label}</span>
            </span>
            {#if item.id === 'downloads' && activeDownloadsCount > 0}
              <span data-row-muted class="text-xs font-mono font-semibold text-accent tabular-nums">
                {activeDownloadsCount}
              </span>
            {/if}
          </button>
        {/each}
      </nav>

      <div class="pt-2 mt-2 border-t border-white/[0.06]">
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={() => {
            sound.playSelect();
            onClose();
            window.dispatchEvent(new CustomEvent('app:modal-closed'));
            onSwitchToDesktop();
          }}
          class="w-full h-11 px-5 flex items-center gap-3.5 text-left text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] hover:text-white transition-colors cursor-pointer"
        >
          <Monitor size={17} class="text-[#94a3b8]" />
          <span>Режим рабочего стола</span>
        </button>
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={() => {
            sound.playBack();
            onClose();
            window.dispatchEvent(new CustomEvent('app:modal-closed'));
            onCloseApp();
          }}
          class="w-full h-11 px-5 flex items-center gap-3.5 text-left text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] hover:text-white transition-colors cursor-pointer"
        >
          <Power size={17} class="text-[#94a3b8]" />
          <span>Выход</span>
        </button>
      </div>
    </aside>
  </div>
{/if}
