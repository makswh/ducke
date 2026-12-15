<script module lang="ts">
  export interface StorageDrive {
    path: string;
    label: string;
    type: 'internal' | 'sdcard' | 'removable' | 'network';
    totalBytes: number;
    freeBytes: number;
    usedBytes: number;
    duckeBytes: number;
    totalGB: string;
    freeGB: string;
    duckeGB: string;
    isDefault: boolean;
  }
</script>

<script lang="ts">
  import { HardDrive, ArrowsClockwise as RefreshCw, FolderOpen } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { formatBytesRu } from '../../../utils/downloadFormatters';

  let {
    storageDrives = [] as StorageDrive[],
    isLoadingDrives = false,
    downloadPath = '',
    onSetDefaultDrive = (() => {}) as (drive: StorageDrive) => void,
    onBrowseFolder = (() => {}) as () => void,
    onOpenFolder = (() => {}) as (path: string) => void
  }: {
    storageDrives?: StorageDrive[];
    isLoadingDrives?: boolean;
    downloadPath?: string;
    onSetDefaultDrive?: (drive: StorageDrive) => void;
    onBrowseFolder?: () => void;
    onOpenFolder?: (path: string) => void;
  } = $props();
</script>

<div class="space-y-8">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono">Управление хранилищем</h1>
    <p class="text-xs text-[#8e95a2] mt-1 font-mono">Выберите накопитель и каталог для сохранения игр</p>
  </div>

  {#if isLoadingDrives}
    <div class="p-8 rounded-[18px] bg-[#0d1017] border border-white/[0.06] flex items-center justify-center gap-3 text-xs font-mono text-[#8e95a2]">
      <RefreshCw class="w-5 h-5 animate-spin text-sky-400" />
      <span>Определение накопителей и свободного места...</span>
    </div>
  {:else if storageDrives.length === 0}
    <div class="p-6 rounded-[18px] bg-[#0d1017] border border-white/[0.06] space-y-4">
      <div class="flex items-center justify-between gap-4">
        <div class="flex items-center gap-3">
          <HardDrive class="w-6 h-6 text-sky-400" />
          <span class="text-base font-bold text-white font-mono">Каталог загрузки</span>
        </div>
        <span class="text-xs font-mono text-[#8e95a2] truncate">{downloadPath}</span>
      </div>
      <button
        data-nav-item
        type="button"
        class="px-5 py-2.5 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors"
        onclick={onBrowseFolder}
      >
        Выбрать другую папку
      </button>
    </div>
  {:else}
    <div class="space-y-6">
      {#each storageDrives as drive (drive.path)}
        {@const total = drive.totalBytes || 1}
        {@const duckePct = Math.min(100, Math.max(0, (drive.duckeBytes / total) * 100))}
        {@const otherBytes = Math.max(0, drive.usedBytes - drive.duckeBytes)}
        {@const otherPct = Math.min(100 - duckePct, Math.max(0, (otherBytes / total) * 100))}

        <div class="p-6 rounded-[18px] bg-[#0d1017] border border-white/[0.08] space-y-5">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-3 min-w-0">
              <HardDrive class="w-6 h-6 text-sky-400 flex-shrink-0" />
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span class="text-base font-bold text-white font-mono truncate">{drive.label}</span>
                  {#if drive.isDefault}
                    <span class="px-2 py-0.5 rounded-[6px] text-[10px] font-mono font-bold bg-sky-500/15 text-sky-400">
                      Основной
                    </span>
                  {/if}
                </div>
                <span class="text-xs font-mono text-[#64748b] truncate block">
                  {drive.isDefault ? downloadPath : drive.path}
                </span>
              </div>
            </div>

            <div class="text-xs font-mono font-bold uppercase tracking-wider text-white flex-shrink-0">
              {drive.freeGB} свободно из {drive.totalGB}
            </div>
          </div>

          <div class="w-full h-3 rounded-full bg-[#1e293b] overflow-hidden flex">
            {#if duckePct > 0}
              <div class="h-full bg-sky-400 transition-all duration-300" style="width: {duckePct}%;"></div>
            {/if}
            {#if otherPct > 0}
              <div class="h-full bg-amber-400 transition-all duration-300" style="width: {otherPct}%;"></div>
            {/if}
          </div>

          <div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-xs font-mono uppercase tracking-wider">
            <div class="flex items-center gap-2 text-sky-400">
              <span class="text-sm leading-none">●</span>
              <span class="text-white font-bold">DUCKE</span>
              <span class="text-[#94a3b8] font-normal lowercase">{drive.duckeGB}</span>
            </div>
            <div class="flex items-center gap-2 text-amber-400">
              <span class="text-sm leading-none">●</span>
              <span class="text-white font-bold">ДРУГИЕ ДАННЫЕ</span>
              <span class="text-[#94a3b8] font-normal lowercase">{formatBytesRu(otherBytes)}</span>
            </div>
            <div class="flex items-center gap-2 text-[#64748b]">
              <span class="text-sm leading-none">●</span>
              <span class="text-white font-bold">СВОБОДНО</span>
              <span class="text-[#94a3b8] font-normal lowercase">{drive.freeGB}</span>
            </div>
          </div>

          <div class="pt-2 flex flex-wrap items-center gap-3 border-t border-white/[0.04]">
            {#if !drive.isDefault}
              <button
                data-nav-item
                type="button"
                class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors"
                onclick={() => onSetDefaultDrive(drive)}
              >
                Сделать основным
              </button>
            {/if}

            <button
              data-nav-item
              type="button"
              class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors"
              onclick={onBrowseFolder}
            >
              Выбрать другую папку
            </button>

            <button
              data-nav-item
              type="button"
              class="px-4 py-2 rounded-[10px] bg-white/5 hover:bg-white/10 focus:ring-1 focus:ring-white focus:outline-none text-[#8e95a2] hover:text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-1.5"
              onclick={() => {
                sound.playSelect();
                onOpenFolder(drive.isDefault ? downloadPath : drive.path);
              }}
            >
              <FolderOpen class="w-3.5 h-3.5" />
              <span>Открыть в проводнике</span>
            </button>
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>
