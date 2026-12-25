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

  function setUploadSpeedLimit(kbps: number) {
    sound.playSelect();
    maxUploadSpeedKBps = kbps;
    onTriggerSave();
  }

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
</script>

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono">Загрузки и Консоль</h1>
    <p class="text-xs text-muted mt-1 font-mono">Скорость, многопоточность и поведение режима Big Picture</p>
  </div>

  <!-- Concurrent & Speed Controls -->
  <div class="p-6 rounded-[18px] bg-panel border border-white/[0.08] space-y-6">
    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Одновременных файлов</span>
        <p class="text-xs text-[#64748b] font-mono">Количество файлов, загружаемых параллельно</p>
      </div>
      <div class="flex items-center gap-3">
        <button
          data-nav-item
          type="button"
          class="w-10 h-10 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white flex items-center justify-center font-bold text-lg cursor-pointer transition-colors"
          onclick={() => adjustConcurrent(-1)}
        >
          −
        </button>
        <span class="w-8 text-center text-lg font-mono font-bold text-sky-400 tabular-nums">{maxConcurrentFiles || 4}</span>
        <button
          data-nav-item
          type="button"
          class="w-10 h-10 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white flex items-center justify-center font-bold text-lg cursor-pointer transition-colors"
          onclick={() => adjustConcurrent(1)}
        >
          +
        </button>
      </div>
    </div>

    <div class="space-y-3 py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Лимит скорости загрузки</span>
        <p class="text-xs text-[#64748b] font-mono">Общий лимит входящего трафика (торренты, DDL, FTP/SFTP и P2P)</p>
      </div>
      <div class="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
        {#each SPEED_PRESETS as preset (preset.kbps)}
          <button
            data-nav-item
            type="button"
            class="py-3 px-3 rounded-[10px] text-xs font-mono font-bold cursor-pointer transition-all focus:ring-1 focus:ring-white focus:outline-none {maxSpeedKBps === preset.kbps ? 'bg-sky-500 text-accent-fg' : 'bg-white/10 text-muted hover:text-white'}"
            onclick={() => setSpeedLimit(preset.kbps)}
          >
            {preset.label}
          </button>
        {/each}
      </div>
    </div>

    <div class="space-y-3 py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Лимит скорости отдачи</span>
        <p class="text-xs text-[#64748b] font-mono">Общий лимит отдачи для торрентов и P2P-раздач</p>
      </div>
      <div class="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
        {#each UPLOAD_PRESETS as preset (preset.kbps)}
          <button
            data-nav-item
            type="button"
            class="py-3 px-3 rounded-[10px] text-xs font-mono font-bold cursor-pointer transition-all focus:ring-1 focus:ring-white focus:outline-none {(maxUploadSpeedKBps || 0) === preset.kbps ? 'bg-sky-500 text-accent-fg' : 'bg-white/10 text-muted hover:text-white'}"
            onclick={() => setUploadSpeedLimit(preset.kbps)}
          >
            {preset.label}
          </button>
        {/each}
      </div>
    </div>

    <!-- Auto extract -->
    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Автораспаковка архивов</span>
        <p class="text-xs text-[#64748b] font-mono">Автоматически извлекать .rar, .zip и .7z после скачивания</p>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Автораспаковка архивов"
        class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {autoExtractArchives ? 'bg-sky-500' : 'bg-white/10'}"
        onclick={() => {
          sound.playSelect();
          autoExtractArchives = !autoExtractArchives;
          onTriggerSave();
        }}
      >
        <span class="w-4 h-4 rounded-full bg-pure-white transition-transform absolute top-1 {autoExtractArchives ? 'left-7' : 'left-1'}"></span>
      </button>
    </div>

    <!-- Console Preferences -->
    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Звуки навигации</span>
        <p class="text-xs text-[#64748b] font-mono">Системные отклики при движении и выборе элементов</p>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Звуки навигации"
        class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {bpPreferences.soundEnabled ? 'bg-sky-500' : 'bg-white/10'}"
        onclick={() => bpPreferences.setSoundEnabled(!bpPreferences.soundEnabled)}
      >
        <span class="w-4 h-4 rounded-full bg-pure-white transition-transform absolute top-1 {bpPreferences.soundEnabled ? 'left-7' : 'left-1'}"></span>
      </button>
    </div>

    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Фоновые авто-трейлеры</span>
        <p class="text-xs text-[#64748b] font-mono">Автоматически запускать превью-видео на фоне при задержке</p>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Фоновые авто-трейлеры"
        class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {bpPreferences.ambientTrailersEnabled ? 'bg-sky-500' : 'bg-white/10'}"
        onclick={() => {
          sound.playSelect();
          bpPreferences.setAmbientTrailersEnabled(!bpPreferences.ambientTrailersEnabled);
        }}
      >
        <span class="w-4 h-4 rounded-full bg-pure-white transition-transform absolute top-1 {bpPreferences.ambientTrailersEnabled ? 'left-7' : 'left-1'}"></span>
      </button>
    </div>

    <div class="flex items-center justify-between py-2">
      <div>
        <span class="text-sm font-bold text-white font-mono">Запуск сразу в Big Picture</span>
        <p class="text-xs text-[#64748b] font-mono">Открывать консольный интерфейс по умолчанию при старте Ducke</p>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Запуск сразу в Big Picture"
        class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {steamDeckMode ? 'bg-sky-500' : 'bg-white/10'}"
        onclick={() => {
          sound.playSelect();
          steamDeckMode = !steamDeckMode;
          onTriggerSave();
        }}
      >
        <span class="w-4 h-4 rounded-full bg-pure-white transition-transform absolute top-1 {steamDeckMode ? 'left-7' : 'left-1'}"></span>
      </button>
    </div>

    <TorrentCountryFilter
      isBigPicture={true}
      bind:allowedCountries={torrentAllowedCountries}
      bind:allowLan={countryAllowLan}
      bind:strictMode={countryStrictMode}
      onChanged={onTriggerSave}
    />
  </div>
</div>
