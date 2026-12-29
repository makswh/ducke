<script lang="ts">
  import { sound } from '../../../navigation/audio';
  import { bpPreferences } from '../../../stores/bpPreferences.svelte';
  import TorrentCountryFilter from '../../TorrentCountryFilter.svelte';

  let {
    maxConcurrentFiles = $bindable(4),
    maxSpeedKBps = $bindable(0),
    maxUploadSpeedKBps = $bindable(0),
    steamDeckMode = $bindable(true),
    autoExtractArchives = $bindable(true),
    torrentAllowedCountries = $bindable<string[]>([]),
    countryAllowLan = $bindable<boolean>(true),
    countryStrictMode = $bindable<boolean>(false),
    onTriggerSave = (() => {}) as () => void
  }: {
    maxConcurrentFiles?: number;
    maxSpeedKBps?: number;
    maxUploadSpeedKBps?: number;
    steamDeckMode?: boolean;
    autoExtractArchives?: boolean;
    torrentAllowedCountries?: string[];
    countryAllowLan?: boolean;
    countryStrictMode?: boolean;
    onTriggerSave?: () => void;
  } = $props();

  const UPLOAD_PRESETS = [
    { kbps: 0, label: 'Без лимита' },
    { kbps: 512, label: '512 КБ/с' },
    { kbps: 1024, label: '1 МБ/с' },
    { kbps: 2048, label: '2 МБ/с' },
    { kbps: 5120, label: '5 МБ/с' }
  ];

  const SPEED_PRESETS = [
    { kbps: 0, label: 'Без лимита' },
    { kbps: 10240, label: '10 МБ/с' },
    { kbps: 25600, label: '25 МБ/с' },
    { kbps: 51200, label: '50 МБ/с' },
    { kbps: 102400, label: '100 МБ/с' }
  ];

  function adjustConcurrent(delta: number) {
    sound.playSelect();
    maxConcurrentFiles = Math.min(8, Math.max(1, (maxConcurrentFiles || 4) + delta));
    onTriggerSave();
  }

  function setSpeedLimit(kbps: number) {
    sound.playSelect();
    maxSpeedKBps = kbps;
    onTriggerSave();
  }

  function setUploadSpeedLimit(kbps: number) {
    sound.playSelect();
    maxUploadSpeedKBps = kbps;
    onTriggerSave();
  }
</script>

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-2xl font-bold text-white tracking-tight">Загрузки и консоль</h1>
    <p class="text-xs text-[#8e95a2] mt-1">Лимиты скорости, многопоточность и поведение Big Picture</p>
  </div>

  <div class="divide-y divide-white/[0.06]">
    <!-- Concurrent files -->
    <div class="py-4 flex items-center justify-between gap-6">
      <div>
        <div class="text-sm font-semibold text-white">Одновременных файлов</div>
        <div class="text-xs text-[#8e95a2] mt-0.5">Количество файлов, загружаемых параллельно</div>
      </div>
      <div data-nav-orientation="horizontal" class="flex items-center gap-2.5 shrink-0">
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="w-9 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white flex items-center justify-center font-semibold text-base cursor-pointer transition-colors"
          onclick={() => adjustConcurrent(-1)}
        >
          −
        </button>
        <span class="w-8 text-center text-base font-mono font-bold text-white tabular-nums">{maxConcurrentFiles || 4}</span>
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="w-9 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white flex items-center justify-center font-semibold text-base cursor-pointer transition-colors"
          onclick={() => adjustConcurrent(1)}
        >
          +
        </button>
      </div>
    </div>

    <!-- Download speed limit -->
    <div class="py-4 space-y-3">
      <div>
        <div class="text-sm font-semibold text-white">Лимит скорости загрузки</div>
        <div class="text-xs text-[#8e95a2] mt-0.5">Общий лимит входящего трафика (торренты, DDL, FTP/SFTP и P2P)</div>
      </div>
      <div data-nav-orientation="horizontal" class="flex flex-wrap gap-2">
        {#each SPEED_PRESETS as preset (preset.kbps)}
          {@const active = maxSpeedKBps === preset.kbps}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="h-9 px-4 rounded-[4px] text-xs font-semibold cursor-pointer transition-colors {active ? 'bg-accent text-accent-fg' : 'bg-white/[0.06] text-[#cbd5e1] hover:bg-white/[0.12] hover:text-white'}"
            onclick={() => setSpeedLimit(preset.kbps)}
          >
            {preset.label}
          </button>
        {/each}
      </div>
    </div>

    <!-- Upload speed limit -->
    <div class="py-4 space-y-3">
      <div>
        <div class="text-sm font-semibold text-white">Лимит скорости отдачи</div>
        <div class="text-xs text-[#8e95a2] mt-0.5">Общий лимит отдачи для торрентов и P2P-раздач</div>
      </div>
      <div data-nav-orientation="horizontal" class="flex flex-wrap gap-2">
        {#each UPLOAD_PRESETS as preset (preset.kbps)}
          {@const active = (maxUploadSpeedKBps || 0) === preset.kbps}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="h-9 px-4 rounded-[4px] text-xs font-semibold cursor-pointer transition-colors {active ? 'bg-accent text-accent-fg' : 'bg-white/[0.06] text-[#cbd5e1] hover:bg-white/[0.12] hover:text-white'}"
            onclick={() => setUploadSpeedLimit(preset.kbps)}
          >
            {preset.label}
          </button>
        {/each}
      </div>
    </div>

    <!-- Auto extract -->
    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Автораспаковка архивов"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={() => {
        sound.playSelect();
        autoExtractArchives = !autoExtractArchives;
        onTriggerSave();
      }}
    >
      <div>
        <div class="text-sm font-semibold text-white">Автораспаковка архивов</div>
        <div data-row-muted class="text-xs text-[#8e95a2] mt-0.5">Автоматически извлекать .rar, .zip и .7z после скачивания</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {autoExtractArchives ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {autoExtractArchives ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <!-- UI Sounds -->
    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Звуки навигации"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={() => bpPreferences.setSoundEnabled(!bpPreferences.soundEnabled)}
    >
      <div>
        <div class="text-sm font-semibold text-white">Звуки навигации</div>
        <div data-row-muted class="text-xs text-[#8e95a2] mt-0.5">Системные отклики при движении и выборе элементов</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {bpPreferences.soundEnabled ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {bpPreferences.soundEnabled ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <!-- Ambient trailers -->
    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Фоновые авто-трейлеры"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={() => {
        sound.playSelect();
        bpPreferences.setAmbientTrailersEnabled(!bpPreferences.ambientTrailersEnabled);
      }}
    >
      <div>
        <div class="text-sm font-semibold text-white">Фоновые авто-трейлеры</div>
        <div data-row-muted class="text-xs text-[#8e95a2] mt-0.5">Автоматически запускать превью-видео на странице игры</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {bpPreferences.ambientTrailersEnabled ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {bpPreferences.ambientTrailersEnabled ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <!-- Start in Big Picture -->
    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Запуск сразу в Big Picture"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={() => {
        sound.playSelect();
        steamDeckMode = !steamDeckMode;
        onTriggerSave();
      }}
    >
      <div>
        <div class="text-sm font-semibold text-white">Запуск сразу в Big Picture</div>
        <div data-row-muted class="text-xs text-[#8e95a2] mt-0.5">Открывать консольный интерфейс при старте Ducke</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {steamDeckMode ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {steamDeckMode ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <div class="pt-4">
      <TorrentCountryFilter
        isBigPicture={true}
        bind:allowedCountries={torrentAllowedCountries}
        bind:allowLan={countryAllowLan}
        bind:strictMode={countryStrictMode}
        onChanged={onTriggerSave}
      />
    </div>
  </div>
</div>
