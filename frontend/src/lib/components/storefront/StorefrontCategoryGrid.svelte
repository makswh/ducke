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
</script>

{#if categories.length > 0}
  <section aria-label="Жанры и категории" class="space-y-3.5">
    <div class="flex items-center justify-between">
      <span class="text-[12px] font-medium text-white/50 uppercase tracking-wider">Жанры и категории</span>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
      {#each categories as cat (cat.id)}
        {@const art = cat.previewImages?.[0] ? sanitizeMediaUrl(cat.previewImages[0]) : ''}
        <button
          data-nav-item
          type="button"
          onclick={() => onSelectCategory(cat.id)}
          class="group relative h-[76px] rounded-[8px] overflow-hidden bg-white/[0.03] hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer flex items-center justify-between px-4 text-left"
        >
          {#if art}
            <img
              src={art}
              alt=""
              loading="lazy"
              decoding="async"
              style="mask-image: linear-gradient(to left, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0) 85%); -webkit-mask-image: linear-gradient(to left, rgba(0,0,0,0.9) 0%, rgba(0,0,0,0) 85%);"
              class="absolute right-0 top-0 bottom-0 w-3/5 h-full object-cover opacity-25 group-hover:opacity-40 transition-opacity duration-150 pointer-events-none"
            />
          {/if}

          <div class="relative z-10 min-w-0">
            <div class="text-[14px] font-medium text-white/90 group-hover:text-white truncate">
              {cat.label}
            </div>
            <div class="text-[11px] text-white/40 tabular-nums mt-0.5">
              {cat.count.toLocaleString('ru-RU')} игр
            </div>
          </div>
        </button>
      {/each}
    </div>
  </section>
{/if}
