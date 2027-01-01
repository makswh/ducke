<script lang="ts">
  import type { GenreTileStat } from '../../utils/storefrontHelpers';
  import { sanitizeMediaUrl } from '../../utils/mediaUtils';

  let {
    categories = [] as GenreTileStat[],
    onSelectCategory = (id: string) => {}
  }: {
    categories?: GenreTileStat[];
    onSelectCategory?: (id: string) => void;
  } = $props();

  let visibleCategories = $derived(categories.filter((c) => c.count > 0));

  function formatGamesCount(n: number): string {
    const abs = Math.abs(n) % 100;
    const last = abs % 10;
    let word = 'игр';
    if (abs < 11 || abs > 19) {
      if (last === 1) word = 'игра';
      else if (last >= 2 && last <= 4) word = 'игры';
    }
    return `${n.toLocaleString('ru-RU')} ${word}`;
  }
</script>

{#if visibleCategories.length > 0}
  <section aria-label="Жанры и категории" class="w-full border-y border-white/[0.06]">
    <div class="px-6 h-10 border-b border-white/[0.06] bg-panel/40 flex items-center justify-between">
      <span class="text-[11px] font-semibold uppercase tracking-[0.14em] text-white/55">Жанры и категории</span>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-[1px] bg-white/[0.06]">
      {#each visibleCategories as cat (cat.id)}
        {@const art = cat.previewImages?.[0] ? sanitizeMediaUrl(cat.previewImages[0]) : ''}
        <button
          data-nav-item
          type="button"
          onclick={() => onSelectCategory(cat.id)}
          class="group relative h-[78px] rounded-none overflow-hidden bg-canvas hover:bg-panel transition-colors duration-150 cursor-pointer flex items-center justify-between px-6 text-left"
        >
          {#if art}
            <img
              src={art}
              alt=""
              loading="lazy"
              decoding="async"
              style="mask-image: linear-gradient(to left, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0) 85%); -webkit-mask-image: linear-gradient(to left, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0) 85%);"
              class="absolute right-0 top-0 bottom-0 w-3/5 h-full object-cover opacity-35 group-hover:opacity-55 transition-opacity duration-150 pointer-events-none"
            />
          {/if}

          <div class="relative z-10 min-w-0">
            <div class="text-[14px] font-medium text-white/90 group-hover:text-white truncate">
              {cat.label}
            </div>
            <div class="text-[11px] font-mono text-white/40 tabular-nums mt-0.5">
              {formatGamesCount(cat.count)}
            </div>
          </div>
        </button>
      {/each}
    </div>
  </section>
{/if}
