<script lang="ts">
  import { Disc, FolderOpen, Magnet, Folder, UploadSimple } from 'phosphor-svelte';
  import { formatTorrentSourceName } from '../../../utils/sourceFormatter';
  import { getDisplayTitle } from '../../../utils/titleUtils';
  import type { GameEntity, GameVariant } from '../../../types/game';

  let {
    isOpen = false,
    activeGame = null as GameEntity | null,
    variants = [] as GameVariant[],
    selectedVariantId = $bindable<number>(0),
    variantSeeds = {} as Record<number, { seeders: number; leechers: number; loading: boolean }>,
    backdropUrl = '',
    destinationPath = '',
    onClose = (() => {}) as () => void,
    onBrowseFolder = (() => {}) as () => void,
    onConfirmVariant = (() => {}) as (variantId: number) => void
  }: {
    isOpen?: boolean;
    activeGame?: GameEntity | null;
    variants?: GameVariant[];
    selectedVariantId?: number;
    variantSeeds?: Record<number, { seeders: number; leechers: number; loading: boolean }>;
    backdropUrl?: string;
    destinationPath?: string;
    onClose?: () => void;
    onBrowseFolder?: () => void;
    onConfirmVariant?: (variantId: number) => void;
  } = $props();
</script>

{#if isOpen}
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/90 backdrop-blur-md bp-modal-backdrop-3d flex items-center justify-center p-4 sm:p-8 select-none"
  >
    <div class="bp-modal-content-3d w-[82vw] max-w-6xl h-[80vh] min-h-[560px] bg-[#0d1117] border border-white/10 rounded-[20px] flex flex-col overflow-hidden shadow-2xl relative">
      {#if backdropUrl}
        <div class="absolute inset-0 z-0 pointer-events-none overflow-hidden opacity-10">
          <img src={backdropUrl} alt="" class="w-full h-full object-cover filter blur-sm scale-105" />
          <div class="absolute inset-0 bg-gradient-to-b from-[#07080a]/60 via-[#07080a]/90 to-[#07080a]"></div>
        </div>
      {/if}

      <div class="relative z-10 flex flex-col h-full">
        <!-- Top Header -->
        <div class="px-8 sm:px-10 pt-7 pb-5 flex items-start justify-between flex-shrink-0 border-b border-white/10 bg-[#0c0f16]/95">
          <div class="min-w-0 flex-1 pr-6">
            <div class="flex items-center gap-2.5 text-xs font-black uppercase font-mono tracking-widest text-[#8e95a2] mb-1.5">
              <Disc class="w-4 h-4 text-sky-400 flex-shrink-0" />
              <span>Выбор издания и установки</span>
              <span class="text-white/20">•</span>
              <span>{variants.length} релиз(ов)</span>
            </div>
            <h2 class="text-2xl sm:text-3xl font-black text-white tracking-tight leading-tight truncate">
              {getDisplayTitle(activeGame) || 'Выбор издания'}
            </h2>
          </div>

          <button
            data-nav-item
            type="button"
            class="px-4 py-2 rounded-sm bg-white/10 hover:bg-white/20 text-white text-xs sm:text-sm font-bold flex items-center gap-2.5 cursor-pointer transition-colors"
            onclick={onClose}
          >
            <span>Закрыть</span>
            <span class="w-4 h-4 rounded-sm bg-white/20 text-[10px] flex items-center justify-center font-bold">B</span>
          </button>
        </div>

        <!-- Destination Strip -->
        <div class="px-8 sm:px-10 py-4 bg-[#090c12]/95 border-b border-white/10 flex items-center justify-between gap-4 flex-shrink-0">
          <div class="flex items-center gap-3.5 min-w-0">
            <FolderOpen class="w-5 h-5 text-sky-400 flex-shrink-0" />
            <div class="min-w-0">
              <div class="text-[11px] font-mono font-bold uppercase tracking-wider text-[#8e95a2]">Папка назначения</div>
              <div class="text-sm sm:text-base font-mono font-semibold text-white truncate">{destinationPath}</div>
            </div>
          </div>

          <button
            data-nav-item
            type="button"
            class="px-4 py-2 rounded-sm bg-white/10 hover:bg-white/20 text-white font-bold text-xs sm:text-sm flex items-center gap-2 flex-shrink-0 cursor-pointer transition-colors"
            onclick={onBrowseFolder}
          >
            <span>Изменить путь</span>
            <span class="w-4 h-4 rounded-sm bg-white/20 text-[10px] flex items-center justify-center font-bold">X</span>
          </button>
        </div>

        <!-- Variants List -->
        <div class="flex-1 overflow-y-auto px-8 sm:px-10 py-6 space-y-3 scrollbar-none">
          <div class="flex items-center justify-between pb-1">
            <span class="text-xs font-black uppercase tracking-widest text-[#8e95a2] font-mono">Доступные варианты</span>
            <span class="text-xs font-mono text-[#64748b]">D-pad ↑ / ↓ для выбора</span>
          </div>

          <div class="divide-y divide-white/[0.06]">
            {#each variants as variant, idx (variant.id)}
              {@const isSel = selectedVariantId === variant.id}
              {@const isTorrent = variant.sourceType === 'torrent' || !!variant.magnetUri}
              {@const srcName = isTorrent ? (formatTorrentSourceName(variant.torrentSource) || 'Торрент') : 'FTP-сервер'}
              <button
                data-nav-item
                type="button"
                class="w-full text-left px-4 py-4 rounded-[8px] transition-colors cursor-pointer flex flex-col md:flex-row md:items-center justify-between gap-4 focus:outline-none {isSel ? 'bg-white/[0.08] ring-1 ring-white/80' : 'hover:bg-white/[0.04] text-[#cbd5e1]'}"
                onclick={() => {
                  selectedVariantId = variant.id;
                  onConfirmVariant(variant.id);
                }}
              >
                <div class="min-w-0 flex-1 space-y-1.5">
                  <div class="flex items-center gap-2.5">
                    <span class="font-mono text-xs font-bold text-[#64748b] tabular-nums">#{idx + 1}</span>
                    <div class="text-base sm:text-lg font-bold text-white tracking-tight truncate">
                      {variant.rawName || getDisplayTitle(activeGame)}
                    </div>
                  </div>

                  <div class="flex items-center gap-3 flex-wrap text-xs sm:text-sm text-[#94a3b8]">
                    <span class="font-medium text-white/85 flex items-center gap-1.5">
                      {#if isTorrent}
                        <Magnet class="w-3.5 h-3.5 text-sky-400 flex-shrink-0" />
                      {:else}
                        <Folder class="w-3.5 h-3.5 text-amber-400 flex-shrink-0" />
                      {/if}
                      <span>{srcName}</span>
                    </span>

                    {#if isTorrent && variantSeeds[variant.id]}
                      {@const info = variantSeeds[variant.id]}
                      {#if info.loading}
                        <span class="text-[#8e95a2] animate-pulse text-xs font-mono">сиды: проверка...</span>
                      {:else}
                        <span class="font-semibold flex items-center gap-1.5 {info.seeders > 0 ? 'text-emerald-400' : 'text-[#8e95a2]'}">
                          <UploadSimple class="w-3.5 h-3.5 stroke-[2.5]" />
                          <span>{info.seeders} сидов</span>
                          {#if info.leechers > 0}
                            <span class="text-white/30">•</span>
                            <span class="text-[#8e95a2] text-xs font-normal">{info.leechers} пиров</span>
                          {/if}
                        </span>
                      {/if}
                    {/if}

                    {#if isSel}
                      <span class="text-sky-400 font-bold text-xs uppercase tracking-wider">• Выбрано</span>
                    {/if}
                  </div>
                </div>

                <div class="flex items-center justify-between md:justify-end gap-5 flex-shrink-0">
                  <div class="text-right">
                    <div class="text-[11px] font-mono uppercase text-[#8e95a2]">Размер</div>
                    <div class="text-lg sm:text-xl font-mono font-black text-white tabular-nums">{variant.sizeDisplay || '—'}</div>
                  </div>
                  <div class="px-5 py-2.5 rounded-sm font-bold text-xs sm:text-sm flex items-center gap-2.5 {isSel ? 'bg-white text-black font-black' : 'bg-white/[0.08] text-white'}">
                    <span>{isSel ? 'Скачать сейчас' : 'Выбрать'}</span>
                    <span class="w-5 h-5 rounded-sm {isSel ? 'bg-black/20 text-black' : 'bg-white/20 text-white'} text-xs flex items-center justify-center font-black font-mono">A</span>
                  </div>
                </div>
              </button>
            {/each}
          </div>
        </div>

        <!-- Footer Hints -->
        <div class="px-8 sm:px-10 py-4 bg-[#080a0f]/95 border-t border-white/10 flex items-center justify-between flex-shrink-0 text-xs text-[#8e95a2]">
          <div class="flex items-center gap-6 flex-wrap">
            <span><strong class="text-white">A</strong> Скачать релиз</span>
            <span><strong class="text-white">X</strong> Сменить папку</span>
            <span><strong class="text-white">B</strong> Назад</span>
          </div>
        </div>
      </div>
    </div>
  </div>
{/if}
