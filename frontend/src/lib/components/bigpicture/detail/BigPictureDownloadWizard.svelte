<script lang="ts">
  import { onMount } from 'svelte';
  import { Disc, FolderOpen, Magnet, Folder, UploadSimple } from 'phosphor-svelte';
  import { getGlyphLabel } from '../../../navigation/controllerGlyphs';
  import { inputStore } from '../../../navigation/inputStore.svelte';
  import { formatTorrentSourceName } from '../../../utils/sourceFormatter';
  import { getDisplayTitle } from '../../../utils/titleUtils';
  import { computeFixedVirtualRange } from '../../../utils/virtualList';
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

  const VARIANT_ROW_HEIGHT = 82;
  let wizardScrollEl = $state<HTMLDivElement | null>(null);
  let wizardScrollTop = $state<number>(0);
  let wizardViewportHeight = $state<number>(400);

  let variantVirtual = $derived.by(() =>
    computeFixedVirtualRange(variants.length, VARIANT_ROW_HEIGHT, wizardScrollTop, wizardViewportHeight, 6)
  );
  let visibleVariants = $derived(variants.slice(variantVirtual.startIndex, variantVirtual.endIndex));

  $effect(() => {
    if (!isOpen || !wizardScrollEl) return;
    wizardViewportHeight = wizardScrollEl.clientHeight || 400;
    const ro = new ResizeObserver(() => {
      if (wizardScrollEl) wizardViewportHeight = wizardScrollEl.clientHeight || 400;
    });
    ro.observe(wizardScrollEl);
    return () => ro.disconnect();
  });

  $effect(() => {
    if (!isOpen || !wizardScrollEl) return;
    const idx = variants.findIndex((v) => v.id === selectedVariantId);
    if (idx < 0) return;
    const rowTop = idx * VARIANT_ROW_HEIGHT;
    const rowBottom = rowTop + VARIANT_ROW_HEIGHT;
    if (rowTop < wizardScrollEl.scrollTop) {
      wizardScrollEl.scrollTop = rowTop;
      wizardScrollTop = rowTop;
    } else if (rowBottom > wizardScrollEl.scrollTop + wizardViewportHeight) {
      wizardScrollEl.scrollTop = Math.max(0, rowBottom - wizardViewportHeight);
      wizardScrollTop = wizardScrollEl.scrollTop;
    }
  });

  onMount(() => {
    return () => {
      wizardScrollEl = null;
    };
  });
</script>

{#if isOpen}
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/80 flex items-center justify-center p-4 sm:p-8 select-none"
  >
    <div class="bp-modal-panel w-[86vw] max-w-5xl h-[80vh] min-h-[520px] bg-[#0d1117] border border-white/10 rounded-[6px] flex flex-col overflow-hidden relative">
      <div class="relative z-10 flex flex-col h-full">
        <!-- Top Header -->
        <div class="px-6 sm:px-8 pt-6 pb-4 flex items-start justify-between flex-shrink-0 border-b border-white/[0.06]">
          <div class="min-w-0 flex-1 pr-6">
            <div class="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-[#8e95a2] mb-1">
              <Disc class="w-4 h-4 text-accent flex-shrink-0" />
              <span>Выбор издания</span>
              <span class="text-white/20">•</span>
              <span>{variants.length}</span>
            </div>
            <h2 class="text-2xl font-bold text-white tracking-tight leading-tight truncate">
              {getDisplayTitle(activeGame) || 'Выбор издания'}
            </h2>
          </div>

          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-3.5 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
            onclick={onClose}
          >
            <span>Закрыть</span>
            <span data-row-muted class="px-1.5 h-5 min-w-5 rounded-[4px] bg-white/[0.12] text-[10px] font-mono flex items-center justify-center">{getGlyphLabel('back', inputStore.activeInputKind)}</span>
          </button>
        </div>

        <!-- Destination Strip -->
        <div class="px-6 sm:px-8 py-3.5 bg-[#07080a] border-b border-white/[0.06] flex items-center justify-between gap-4 flex-shrink-0">
          <div class="flex items-center gap-3 min-w-0">
            <FolderOpen class="w-5 h-5 text-accent flex-shrink-0" />
            <div class="min-w-0">
              <div class="text-[10px] font-semibold uppercase tracking-wider text-[#8e95a2]">Папка назначения</div>
              <div class="text-sm font-mono text-white truncate">{destinationPath}</div>
            </div>
          </div>

          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-3.5 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white font-semibold text-xs flex items-center gap-2 flex-shrink-0 cursor-pointer transition-colors"
            onclick={onBrowseFolder}
          >
            <span>Изменить путь</span>
            <span data-row-muted class="px-1.5 h-5 min-w-5 rounded-[4px] bg-white/[0.12] text-[10px] font-mono flex items-center justify-center">{getGlyphLabel('action_x', inputStore.activeInputKind)}</span>
          </button>
        </div>

        <!-- Variants List (Virtualized) -->
        <div
          bind:this={wizardScrollEl}
          onscroll={() => {
            if (wizardScrollEl) wizardScrollTop = wizardScrollEl.scrollTop;
          }}
          class="flex-1 overflow-y-auto px-6 sm:px-8 py-5 space-y-2"
        >
          <div class="flex items-center justify-between pb-1">
            <span class="text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2]">Доступные релизы</span>
            <span class="text-[11px] text-[#8e95a2]">{getGlyphLabel('move_ud', inputStore.activeInputKind)} для выбора</span>
          </div>

          <div data-nav-orientation="vertical" class="relative w-full" style="height: {variantVirtual.totalHeight}px;">
            <div style="transform: translateY({variantVirtual.offsetY}px); will-change: transform;">
            {#each visibleVariants as variant, idx (variant.id)}
              {@const absIdx = variantVirtual.startIndex + idx}
              {@const isSel = selectedVariantId === variant.id}
              {@const isTorrent = variant.sourceType === 'torrent' || !!variant.magnetUri}
              {@const srcName = isTorrent ? (formatTorrentSourceName(variant.torrentSource) || 'Торрент') : 'FTP-сервер'}
              <button
                data-nav-item
                data-nav-row
                type="button"
                class="w-full h-[82px] border-b border-white/[0.06] text-left px-4 transition-colors cursor-pointer flex flex-col md:flex-row md:items-center justify-between gap-4 focus:outline-none {isSel ? 'bg-white/[0.07]' : 'hover:bg-white/[0.04]'}"
                onclick={() => {
                  selectedVariantId = variant.id;
                  onConfirmVariant(variant.id);
                }}
              >
                <div class="min-w-0 flex-1 space-y-1">
                  <div class="flex items-center gap-2.5">
                    <span data-row-muted class="font-mono text-xs font-semibold text-[#8e95a2] tabular-nums">#{absIdx + 1}</span>
                    <div class="text-sm sm:text-base font-semibold text-white truncate">
                      {variant.rawName || getDisplayTitle(activeGame)}
                    </div>
                  </div>

                  <div class="flex items-center gap-3 flex-wrap text-xs text-[#94a3b8]">
                    <span class="font-medium flex items-center gap-1.5">
                      {#if isTorrent}
                        <Magnet class="w-3.5 h-3.5 text-[#94a3b8] flex-shrink-0" />
                      {:else}
                        <Folder class="w-3.5 h-3.5 text-[#94a3b8] flex-shrink-0" />
                      {/if}
                      <span>{srcName}</span>
                    </span>

                    {#if isTorrent && variantSeeds[variant.id]}
                      {@const info = variantSeeds[variant.id]}
                      {#if info.loading}
                        <span data-row-muted class="animate-pulse text-xs font-mono">сиды...</span>
                      {:else}
                        <span data-row-muted class="font-medium flex items-center gap-1 {info.seeders > 0 ? 'text-emerald-400' : 'text-[#8e95a2]'}">
                          <UploadSimple class="w-3.5 h-3.5" />
                          <span>{info.seeders} сид.</span>
                          {#if info.leechers > 0}
                            <span>· {info.leechers} пир.</span>
                          {/if}
                        </span>
                      {/if}
                    {/if}
                  </div>
                </div>

                <div class="flex items-center justify-between md:justify-end gap-5 flex-shrink-0">
                  <div class="text-right">
                    <div data-row-muted class="text-[10px] uppercase text-[#8e95a2]">Размер</div>
                    <div class="text-base font-mono font-bold text-white tabular-nums">{variant.sizeDisplay || '—'}</div>
                  </div>
                  <div class="px-4 h-9 rounded-[4px] font-semibold text-xs flex items-center gap-2 {isSel ? 'bg-accent text-accent-fg' : 'bg-white/[0.10] text-white'}">
                    <span>{isSel ? 'Скачать' : 'Выбрать'}</span>
                  </div>
                </div>
              </button>
            {/each}
            </div>
          </div>
        </div>

        <!-- Footer Hints -->
        <div class="px-6 sm:px-8 py-3 bg-[#07080a] border-t border-white/[0.06] flex items-center justify-between flex-shrink-0 text-xs text-[#94a3b8]">
          <div class="flex items-center gap-5 flex-wrap">
            <span><strong class="text-white font-mono">{getGlyphLabel('confirm', inputStore.activeInputKind)}</strong> Скачать</span>
            <span><strong class="text-white font-mono">{getGlyphLabel('action_x', inputStore.activeInputKind)}</strong> Папка</span>
            <span><strong class="text-white font-mono">{getGlyphLabel('back', inputStore.activeInputKind)}</strong> Назад</span>
          </div>
        </div>
      </div>
    </div>
  </div>
{/if}
