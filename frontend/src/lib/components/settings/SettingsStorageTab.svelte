<script lang="ts">
  import {
    HardDrive,
    Folder,
    ArrowsClockwise as RefreshCw
  } from 'phosphor-svelte';

  let {
    storageDrives = [] as any[],
    isLoadingDrives = false,
    downloadPath = '',
    onBrowseFolder = () => {},
    onOpenFolder = (_path: string) => {},
    onSetDriveAsDefault = (_drive: any) => {},
    formatBytesReadable = (b: number) => `${b} B`
  }: {
    storageDrives?: any[];
    isLoadingDrives?: boolean;
    downloadPath?: string;
    onBrowseFolder?: () => void;
    onOpenFolder?: (path: string) => void;
    onSetDriveAsDefault?: (drive: any) => void;
    formatBytesReadable?: (b: number) => string;
  } = $props();
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between gap-4">
    <h2 class="text-lg font-semibold text-white tracking-tight">Хранилище</h2>
    <button
      data-nav-item
      type="button"
      class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/85 hover:text-white font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
      onclick={onBrowseFolder}
    >
      <Folder class="w-3.5 h-3.5 text-white/60" />
      <span>Выбрать папку</span>
    </button>
  </div>

  <div class="space-y-7">
    {#if isLoadingDrives}
      <div class="py-6 flex items-center gap-3 text-xs text-white/50">
        <RefreshCw class="w-4 h-4 animate-spin text-accent" />
        <span>Поиск дисков...</span>
      </div>
    {:else if storageDrives.length === 0}
      <div class="space-y-3">
        <div class="flex items-center gap-2.5">
          <HardDrive class="w-4 h-4 text-accent" />
          <span class="text-[13.5px] font-medium text-white">Основное хранилище</span>
          <span class="px-2 py-0.5 rounded-[4px] bg-accent/15 text-accent text-[10.5px] font-medium">
            Основной
          </span>
        </div>

        <div class="text-xs text-white/60">
          Папка загрузок: <span class="text-white/90 font-mono">{downloadPath}</span>
        </div>

        <div class="pt-1 flex items-center gap-2">
          <button
            data-nav-item
            type="button"
            class="h-7 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
            onclick={onBrowseFolder}
          >
            <Folder class="w-3.5 h-3.5 text-white/60" />
            <span>Выбрать папку</span>
          </button>

          <button
            data-nav-item
            type="button"
            class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-[11.5px] text-white/70 hover:text-white font-medium transition-colors duration-150 cursor-pointer"
            onclick={() => onOpenFolder(downloadPath)}
          >
            Открыть папку
          </button>
        </div>
      </div>
    {:else}
      {#each storageDrives as drive}
        {@const total = drive.totalBytes || 1}
        {@const duckePct = Math.min(100, Math.max(0, (drive.duckeBytes / total) * 100))}
        {@const otherBytes = Math.max(0, (drive.usedBytes - drive.duckeBytes))}
        {@const otherPct = Math.min(100 - duckePct, Math.max(0, (otherBytes / total) * 100))}

        <div class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2.5">
              <HardDrive class="w-4 h-4 text-accent" />
              <span class="text-[13.5px] font-medium text-white">{drive.label}</span>
              {#if drive.isDefault}
                <span class="px-2 py-0.5 rounded-[4px] bg-accent/15 text-accent text-[10.5px] font-medium">
                  Основной
                </span>
              {/if}
            </div>

            <div class="text-xs text-white/45">
              <span class="text-white font-mono font-medium tabular-nums">{drive.freeGB}</span> свободно из <span class="font-mono tabular-nums text-white/65">{drive.totalGB}</span>
            </div>
          </div>

          <div class="text-[11.5px] font-mono text-white/35 truncate">
            {drive.isDefault ? downloadPath : drive.path}
          </div>

          <div class="w-full h-1.5 rounded-full bg-white/[0.06] overflow-hidden flex">
            {#if duckePct > 0}
              <div class="h-full bg-accent" style="width: {duckePct}%;"></div>
            {/if}
            {#if otherPct > 0}
              <div class="h-full bg-white/25" style="width: {otherPct}%;"></div>
            {/if}
          </div>

          <div class="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs">
            {#if drive.duckeBytes > 0}
              <div class="flex items-center gap-1.5">
                <span class="w-2 h-2 rounded-full bg-accent"></span>
                <span class="text-white/80">Ducke</span>
                <span class="text-white/45 font-mono tabular-nums">({drive.duckeGB})</span>
              </div>
            {/if}

            <div class="flex items-center gap-1.5">
              <span class="w-2 h-2 rounded-full bg-white/25"></span>
              <span class="text-white/80">Другое</span>
              <span class="text-white/45 font-mono tabular-nums">({formatBytesReadable(otherBytes)})</span>
            </div>

            <div class="flex items-center gap-1.5">
              <span class="w-2 h-2 rounded-full bg-white/10"></span>
              <span class="text-white/80">Свободно</span>
              <span class="text-white/45 font-mono tabular-nums">({drive.freeGB})</span>
            </div>
          </div>

          <div class="pt-1 flex flex-wrap items-center gap-2">
            {#if !drive.isDefault}
              <button
                data-nav-item
                type="button"
                class="h-7 px-3 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
                onclick={() => onSetDriveAsDefault(drive)}
              >
                Сделать основным
              </button>
            {/if}

            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
              onclick={onBrowseFolder}
            >
              Выбрать папку
            </button>

            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-[11.5px] font-medium transition-colors duration-150 cursor-pointer"
              onclick={() => onOpenFolder(drive.isDefault ? downloadPath : drive.path)}
            >
              Открыть
            </button>
          </div>
        </div>
      {/each}
    {/if}
  </div>
</div>
