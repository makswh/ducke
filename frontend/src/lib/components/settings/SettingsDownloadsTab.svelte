<script lang="ts">
  import TorrentCountryFilter from '../TorrentCountryFilter.svelte';

  let {
    localSettings = $bindable<any>(),
    speedPresets = [] as { label: string; value: number }[],
    onBrowseFolder = () => {},
    onSave = () => {}
  }: {
    localSettings: any;
    speedPresets?: { label: string; value: number }[];
    onBrowseFolder?: () => void;
    onSave?: () => void;
  } = $props();
</script>

<div class="space-y-6">
  <h2 class="text-lg font-semibold text-white tracking-tight">Загрузки</h2>

  <div class="space-y-8">
    <div class="space-y-6">
      <!-- Download Folder -->
      <div class="space-y-2">
        <span class="text-[13px] text-white/85 font-medium block">Папка по умолчанию</span>
        <div class="flex items-center gap-2">
          <input
            type="text"
            readonly
            value={localSettings.downloadPath}
            class="flex-1 bg-white/[0.04] px-3 py-2 rounded-[6px] text-xs font-mono text-white/90 select-all focus:outline-none"
          />
          <button
            data-nav-item
            type="button"
            class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white transition-colors duration-150 cursor-pointer shrink-0"
            onclick={onBrowseFolder}
          >
            Обзор
          </button>
        </div>
      </div>

      <!-- Concurrent Files -->
      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Параллельные потоки</span>
          <span class="text-[11.5px] text-white/40">Одновременных файлов на раздачу</span>
        </div>
        <div class="flex items-center gap-3">
          <input
            data-nav-item
            type="range"
            min="1"
            max="8"
            bind:value={localSettings.maxConcurrentFiles}
            onchange={onSave}
            class="w-36 accent-accent cursor-pointer"
          />
          <span class="font-mono font-semibold text-white w-5 text-right text-sm tabular-nums">{localSettings.maxConcurrentFiles}</span>
        </div>
      </div>

      <!-- Speed Limit (Download) -->
      <div class="space-y-3">
        <div class="flex items-center justify-between gap-4 text-xs">
          <div>
            <span class="text-[13px] text-white/85 font-medium block">Лимит скорости загрузки</span>
            <span class="text-[11.5px] text-white/40">Общий лимит на все загрузки (торренты, DDL, FTP/SFTP и P2P). Применяется сразу</span>
          </div>
          <div class="flex items-center gap-2">
            <input
              data-nav-item
              type="number"
              min="0"
              max="1000000"
              step="512"
              bind:value={localSettings.maxSpeedKBps}
              onchange={onSave}
              class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-1.5 rounded-[6px] text-right text-white font-mono text-xs focus:outline-none tabular-nums transition-colors duration-150"
            />
            <span class="text-xs font-mono text-white/45">КБ/с</span>
          </div>
        </div>

        <div class="flex items-center gap-1.5 flex-wrap">
          {#each speedPresets as preset}
            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer {localSettings.maxSpeedKBps === preset.value ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
              onclick={() => {
                localSettings.maxSpeedKBps = preset.value;
                onSave();
              }}
            >
              {preset.label}
            </button>
          {/each}
        </div>
      </div>

      <!-- Upload Speed Limit (Shared: Torrents + P2P) -->
      <div class="space-y-3">
        <div class="flex items-center justify-between gap-4 text-xs">
          <div>
            <span class="text-[13px] text-white/85 font-medium block">Лимит скорости отдачи</span>
            <span class="text-[11.5px] text-white/40">Общий лимит отдачи для сидирования торрентов и P2P-раздач сообщества</span>
          </div>
          <div class="flex items-center gap-2">
            <input
              data-nav-item
              type="number"
              min="0"
              max="1000000"
              step="256"
              bind:value={localSettings.maxUploadSpeedKBps}
              onchange={onSave}
              class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-1.5 rounded-[6px] text-right text-white font-mono text-xs focus:outline-none tabular-nums transition-colors duration-150"
            />
            <span class="text-xs font-mono text-white/45">КБ/с</span>
          </div>
        </div>

        <div class="flex items-center gap-1.5 flex-wrap">
          {#each [
            { label: 'Без ограничений', value: 0 },
            { label: '5 МБ/с', value: 5120 },
            { label: '2 МБ/с', value: 2048 },
            { label: '1 МБ/с', value: 1024 },
            { label: '512 КБ/с', value: 512 }
          ] as preset}
            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer {(localSettings.maxUploadSpeedKBps || 0) === preset.value ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
              onclick={() => {
                localSettings.maxUploadSpeedKBps = preset.value;
                onSave();
              }}
            >
              {preset.label}
            </button>
          {/each}
        </div>
      </div>
    </div>

    <!-- App-wide Allowed Countries Filter -->
    <TorrentCountryFilter
      bind:allowedCountries={localSettings.torrentAllowedCountries}
      bind:allowLan={localSettings.countryAllowLan}
      bind:strictMode={localSettings.countryStrictMode}
      onChanged={onSave}
    />
  </div>
</div>
