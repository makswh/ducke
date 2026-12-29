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

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-2xl font-bold text-white tracking-tight">Хранилище</h1>
    <p class="text-xs text-[#8e95a2] mt-1">Выберите накопитель и каталог для сохранения загрузок</p>
  </div>

  {#if isLoadingDrives}
    <div class="py-10 flex items-center gap-3 text-sm text-[#94a3b8]">
      <RefreshCw class="w-4 h-4 animate-spin text-accent" />
      <span>Определение накопителей и свободного места...</span>
    </div>
  {:else if storageDrives.length === 0}
    <div class="py-4 border-b border-white/[0.06] flex flex-wrap items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <HardDrive class="w-5 h-5 text-accent shrink-0" />
        <div class="min-w-0">
          <div class="text-sm font-semibold text-white">Каталог загрузки</div>
          <div class="text-xs font-mono text-[#8e95a2] truncate">{downloadPath}</div>
        </div>
      </div>
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors"
        onclick={onBrowseFolder}
      >
        Выбрать папку
      </button>
    </div>
  {:else}
    <div class="divide-y divide-white/[0.06]">
      {#each storageDrives as drive (drive.path)}
        {@const total = drive.totalBytes || 1}
        {@const duckePct = Math.min(100, Math.max(0, (drive.duckeBytes / total) * 100))}
        {@const otherBytes = Math.max(0, drive.usedBytes - drive.duckeBytes)}
        {@const otherPct = Math.min(100 - duckePct, Math.max(0, (otherBytes / total) * 100))}

        <div class="py-6 first:pt-2 space-y-4">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-3 min-w-0">
              <HardDrive class="w-5 h-5 text-[#94a3b8] flex-shrink-0" />
              <div class="min-w-0">
                <div class="flex items-center gap-2.5">
                  <span class="text-base font-semibold text-white truncate">{drive.label}</span>
                  {#if drive.isDefault}
                    <span class="px-2 py-0.5 rounded-[4px] text-[10px] font-semibold bg-accent/15 text-accent">
                      По умолчанию
                    </span>
                  {/if}
                </div>
                <span class="text-xs font-mono text-[#8e95a2] truncate block">
                  {drive.isDefault ? downloadPath : drive.path}
                </span>
              </div>
            </div>

            <div class="text-xs font-mono text-white flex-shrink-0 tabular-nums">
              {drive.freeGB} свободно / {drive.totalGB}
            </div>
          </div>

          <div class="w-full h-2.5 rounded-full bg-white/[0.08] overflow-hidden flex">
            {#if duckePct > 0}
              <div class="h-full bg-accent transition-all duration-300" style="width: {duckePct}%;"></div>
            {/if}
            {#if otherPct > 0}
              <div class="h-full bg-white/25 transition-all duration-300" style="width: {otherPct}%;"></div>
            {/if}
          </div>

          <div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-xs">
            <div class="flex items-center gap-2">
              <span class="w-2.5 h-2.5 rounded-[2px] bg-accent"></span>
              <span class="text-[#cbd5e1]">Ducke</span>
              <span class="font-mono text-[#8e95a2] tabular-nums">{drive.duckeGB}</span>
            </div>
            <div class="flex items-center gap-2">
              <span class="w-2.5 h-2.5 rounded-[2px] bg-white/25"></span>
              <span class="text-[#cbd5e1]">Другие данные</span>
              <span class="font-mono text-[#8e95a2] tabular-nums">{formatBytesRu(otherBytes)}</span>
            </div>
            <div class="flex items-center gap-2">
              <span class="w-2.5 h-2.5 rounded-[2px] bg-white/[0.08]"></span>
              <span class="text-[#cbd5e1]">Свободно</span>
              <span class="font-mono text-[#8e95a2] tabular-nums">{drive.freeGB}</span>
            </div>
          </div>

          <div data-nav-orientation="horizontal" class="pt-1 flex flex-wrap items-center gap-2">
            {#if !drive.isDefault}
              <button
                data-nav-item
                data-nav-row
                type="button"
                class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors"
                onclick={() => onSetDefaultDrive(drive)}
              >
                Сделать основным
              </button>
            {/if}

            <button
              data-nav-item
              data-nav-row
              type="button"
              class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors"
              onclick={onBrowseFolder}
            >
              Выбрать папку
            </button>

            <button
              data-nav-item
              data-nav-row
              type="button"
              class="px-4 h-9 rounded-[4px] bg-white/[0.05] hover:bg-white/[0.10] text-[#cbd5e1] text-xs font-medium cursor-pointer transition-colors flex items-center gap-1.5"
              onclick={() => {
                sound.playSelect();
                onOpenFolder(drive.isDefault ? downloadPath : drive.path);
              }}
            >
              <FolderOpen class="w-3.5 h-3.5" />
              <span>Открыть</span>
            </button>
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>
