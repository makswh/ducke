<script lang="ts">
  import { onMount } from 'svelte';
  import {
    DownloadSimple,
    Sliders,
    SpeakerHigh,
    SpeakerSlash,
    FilmStrip,
    Pause,
    Play,
    MagnifyingGlass,
    Monitor,
    Power
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { bpPreferences } from '../../stores/bpPreferences.svelte';
  import { formatSpeedRu, formatBytesRu } from '../../utils/downloadFormatters';

  type QamTab = 'downloads' | 'network' | 'interface' | 'power';

  let {
    isOpen = false,
    settings = null as any,
    onPauseDownload = (_id: string) => {},
    onResumeDownload = (_id: string) => {},
    onUpdateSpeedLimit = (_kbps: number) => {},
    onGoToDownloads = () => {},
    onToggleSearch = () => {},
    onSwitchToDesktop = () => {},
    onCloseApp = () => {},
    onClose = () => {}
  }: {
    isOpen?: boolean;
    settings?: any;
    onPauseDownload?: (id: string) => void;
    onResumeDownload?: (id: string) => void;
    onUpdateSpeedLimit?: (kbps: number) => void;
    onGoToDownloads?: () => void;
    onToggleSearch?: () => void;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
    onClose?: () => void;
  } = $props();

  let activeQamTab = $state<QamTab>('downloads');

  const speedPresets = [
    { label: 'Без лимита', value: 0 },
    { label: '10 МБ/с', value: 10240 },
    { label: '25 МБ/с', value: 25600 },
    { label: '50 МБ/с', value: 51200 },
    { label: '100 МБ/с', value: 102400 }
  ];

  const qamTabs: { id: QamTab; label: string; icon: any }[] = [
    { id: 'downloads', label: 'Загрузки', icon: DownloadSimple },
    { id: 'network', label: 'Скорость', icon: Sliders },
    { id: 'interface', label: 'Интерфейс', icon: SpeakerHigh },
    { id: 'power', label: 'Система', icon: Power }
  ];

  let currentDownload = $derived(downloadsStore.currentDownload);
  let speedLimitKB = $derived(Number(settings?.maxSpeedKBps || 0));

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

  function cycleQamTab(delta: number) {
    const idx = qamTabs.findIndex((t) => t.id === activeQamTab);
    const next = qamTabs[(Math.max(0, idx) + delta + qamTabs.length) % qamTabs.length];
    if (next) {
      sound.playTab();
      activeQamTab = next.id;
    }
  }

  onMount(() => {
    const onSubtabPrev = (e: Event) => {
      if (!isOpen) return;
      cycleQamTab(-1);
      e.preventDefault();
    };
    const onSubtabNext = (e: Event) => {
      if (!isOpen) return;
      cycleQamTab(1);
      e.preventDefault();
    };
    window.addEventListener('app:subtab-prev', onSubtabPrev);
    window.addEventListener('app:subtab-next', onSubtabNext);
    return () => {
      window.removeEventListener('app:subtab-prev', onSubtabPrev);
      window.removeEventListener('app:subtab-next', onSubtabNext);
    };
  });

  function closeThen(fn: () => void) {
    onClose();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
    fn();
  }
</script>

{#if isOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-nav-zone="modal"
    class="fixed inset-x-0 top-0 bottom-10 z-50 flex justify-end bg-black/70 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) close();
    }}
  >
    <aside class="bp-drawer-right w-[348px] max-w-[92vw] h-full bg-[#0d1117] border-l border-white/[0.08] flex">
      <!-- Left SteamOS QAM Icon Rail -->
      <div
        data-nav-orientation="vertical"
        class="w-[52px] shrink-0 bg-[#07080a] border-r border-white/[0.06] flex flex-col items-stretch pt-4 gap-1"
      >
        {#each qamTabs as tab (tab.id)}
          {@const Icon = tab.icon}
          {@const active = activeQamTab === tab.id}
          <button
            data-nav-item
            data-nav-row
            data-nav-default={active ? '' : undefined}
            type="button"
            title={tab.label}
            onfocus={() => (activeQamTab = tab.id)}
            onclick={() => {
              sound.playTab();
              activeQamTab = tab.id;
            }}
            class="relative w-full h-11 flex items-center justify-center cursor-pointer transition-colors {active
              ? 'bg-white/[0.10] text-white'
              : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.05]'}"
          >
            {#if active}
              <span data-keep-color class="absolute left-0 top-2.5 bottom-2.5 w-[3px] rounded-r-sm bg-accent"></span>
            {/if}
            <Icon size={18} />
          </button>
        {/each}
      </div>

      <!-- Right QAM Content Pane -->
      <div data-nav-orientation="vertical" class="flex-1 min-w-0 flex flex-col pt-4 pb-6 overflow-y-auto">
        <div class="px-4 pb-3 mb-2 border-b border-white/[0.06] text-xs font-semibold uppercase tracking-wider text-[#94a3b8]">
          {qamTabs.find((t) => t.id === activeQamTab)?.label}
        </div>

        {#if activeQamTab === 'downloads'}
          <div class="px-4 space-y-3">
            {#if currentDownload}
              {@const pct = Math.max(0, Math.min(100, currentDownload.progressPercent || 0))}
              {@const isActive = currentDownload.status === 'downloading' || currentDownload.status === 'scanning'}
              <div class="p-3 rounded-[4px] bg-[#11141c] border border-white/[0.06] space-y-2">
                <div class="text-xs font-semibold text-white truncate">{currentDownload.gameTitle}</div>
                <div class="h-1.5 w-full rounded-full bg-white/[0.08] overflow-hidden">
                  <div class="h-full bg-accent transition-all duration-200" style="width: {pct}%"></div>
                </div>
                <div class="flex items-center justify-between text-[11px] font-mono tabular-nums text-[#94a3b8]">
                  <span>{pct.toFixed(1)}% · {formatBytesRu(currentDownload.downloadedBytes)}</span>
                  <span>{isActive ? formatSpeedRu(downloadsStore.totalSpeedBytes) : 'Пауза'}</span>
                </div>
              </div>
              <button
                data-nav-item
                data-nav-row
                type="button"
                onclick={() => {
                  sound.playSelect();
                  if (isActive) onPauseDownload(currentDownload.downloadId);
                  else onResumeDownload(currentDownload.downloadId);
                }}
                class="w-full h-10 px-4 flex items-center gap-2.5 text-sm font-medium text-white bg-[#11141c] hover:bg-white/[0.06] border border-white/[0.06] cursor-pointer transition-colors"
              >
                {#if isActive}
                  <Pause size={15} weight="fill" />
                  <span>Пауза</span>
                {:else}
                  <Play size={15} weight="fill" />
                  <span>Продолжить</span>
                {/if}
              </button>
            {:else}
              <p class="text-xs text-[#8e95a2] py-2">Нет активных загрузок.</p>
            {/if}

            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => {
                sound.playSelect();
                closeThen(onGoToDownloads);
              }}
              class="w-full h-10 px-4 flex items-center justify-between text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <span>Открыть загрузки</span>
              <DownloadSimple size={15} />
            </button>
          </div>
        {:else if activeQamTab === 'network'}
          <div class="space-y-0.5">
            {#each speedPresets as preset (preset.value)}
              {@const selected = speedLimitKB === preset.value}
              <button
                data-nav-item
                data-nav-row
                type="button"
                onclick={() => {
                  sound.playSelect();
                  onUpdateSpeedLimit(preset.value);
                }}
                class="w-full h-11 px-4 flex items-center justify-between text-sm font-medium cursor-pointer transition-colors {selected
                  ? 'bg-white/[0.08] text-white'
                  : 'text-[#cbd5e1] hover:bg-white/[0.05]'}"
              >
                <span>{preset.label}</span>
                {#if selected}
                  <span data-row-muted class="text-[11px] font-mono text-accent">АКТИВНО</span>
                {/if}
              </button>
            {/each}
          </div>
        {:else if activeQamTab === 'interface'}
          <div class="space-y-0.5">
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => bpPreferences.setSoundEnabled(!bpPreferences.soundEnabled)}
              class="w-full h-12 px-4 flex items-center justify-between text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <span class="flex items-center gap-2.5">
                {#if bpPreferences.soundEnabled}
                  <SpeakerHigh size={16} />
                {:else}
                  <SpeakerSlash size={16} />
                {/if}
                <span>Звуки интерфейса</span>
              </span>
              <span
                data-keep-color
                class="w-9 h-5 rounded-full relative transition-colors shrink-0 {bpPreferences.soundEnabled ? 'bg-accent' : 'bg-white/15'}"
              >
                <span
                  class="w-3.5 h-3.5 rounded-full bg-white absolute top-[3px] transition-transform {bpPreferences.soundEnabled ? 'left-[19px]' : 'left-[3px]'}"
                ></span>
              </span>
            </button>
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => {
                sound.playSelect();
                bpPreferences.setAmbientTrailersEnabled(!bpPreferences.ambientTrailersEnabled);
              }}
              class="w-full h-12 px-4 flex items-center justify-between text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <span class="flex items-center gap-2.5">
                <FilmStrip size={16} />
                <span>Трейлеры на фоне</span>
              </span>
              <span
                data-keep-color
                class="w-9 h-5 rounded-full relative transition-colors shrink-0 {bpPreferences.ambientTrailersEnabled ? 'bg-accent' : 'bg-white/15'}"
              >
                <span
                  class="w-3.5 h-3.5 rounded-full bg-white absolute top-[3px] transition-transform {bpPreferences.ambientTrailersEnabled ? 'left-[19px]' : 'left-[3px]'}"
                ></span>
              </span>
            </button>
          </div>
        {:else}
          <div class="space-y-0.5">
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => {
                sound.playSelect();
                closeThen(onToggleSearch);
              }}
              class="w-full h-11 px-4 flex items-center gap-3 text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <MagnifyingGlass size={16} />
              <span>Поиск</span>
            </button>
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => {
                sound.playSelect();
                closeThen(onSwitchToDesktop);
              }}
              class="w-full h-11 px-4 flex items-center gap-3 text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <Monitor size={16} />
              <span>Режим рабочего стола</span>
            </button>
            <button
              data-nav-item
              data-nav-row
              type="button"
              onclick={() => {
                sound.playBack();
                closeThen(onCloseApp);
              }}
              class="w-full h-11 px-4 flex items-center gap-3 text-sm font-medium text-[#cbd5e1] hover:bg-white/[0.05] cursor-pointer transition-colors"
            >
              <Power size={16} />
              <span>Выход</span>
            </button>
          </div>
        {/if}
      </div>
    </aside>
  </div>
{/if}
