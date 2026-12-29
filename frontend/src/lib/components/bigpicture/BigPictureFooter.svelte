<script module lang="ts">
  import type { ButtonAction } from '../../navigation/controllerGlyphs';

  export interface HudHint {
    action: ButtonAction;
    label: string;
    primary?: boolean;
  }
</script>

<script lang="ts">
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';

  let {
    hints = [] as HudHint[],
    showSystemHints = true,
    onOpenMenu = () => {},
    onOpenQam = () => {}
  }: {
    hints?: HudHint[];
    showSystemHints?: boolean;
    onOpenMenu?: () => void;
    onOpenQam?: () => void;
  } = $props();

  let inputKind = $derived(inputStore.activeInputKind);

  function isFaceButton(action: ButtonAction): boolean {
    return action === 'confirm' || action === 'back' || action === 'action_x' || action === 'action_y';
  }
</script>

<footer class="h-10 px-6 flex items-center justify-between gap-4 bg-[#07080a] border-t border-white/[0.06] text-[#94a3b8] text-xs font-medium z-30 select-none flex-shrink-0">
  <!-- Far-left: SteamOS Main Menu trigger -->
  <div class="flex items-center shrink-0">
    {#if showSystemHints}
      <button
        type="button"
        onclick={onOpenMenu}
        class="flex items-center gap-2 text-white/85 hover:text-white cursor-pointer transition-colors"
      >
        <span class="h-5 min-w-5 px-2 rounded-[4px] bg-white/[0.12] border border-white/10 text-[10px] font-mono font-semibold text-white flex items-center justify-center uppercase">
          {getGlyphLabel('menu', inputKind)}
        </span>
        <span class="text-[#cbd5e1] hidden sm:inline">Меню</span>
      </button>
    {/if}
  </div>

  <!-- Right-aligned: Contextual Prompts + Quick Access -->
  <div class="flex items-center gap-4 min-w-0 overflow-hidden">
    <div class="flex items-center gap-4 overflow-hidden">
      {#each hints as hint (hint.action + ':' + hint.label)}
        {@const face = isFaceButton(hint.action)}
        <div class="flex items-center gap-1.5 shrink-0">
          <span
            class="h-5 flex items-center justify-center text-[10px] font-mono font-semibold whitespace-nowrap {face && inputKind !== 'keyboard'
              ? 'w-5 rounded-full'
              : 'min-w-5 px-1.5 rounded-[4px]'} {hint.primary
              ? 'bg-white text-[#07080a]'
              : 'bg-white/[0.10] border border-white/10 text-white'}"
          >
            {getGlyphLabel(hint.action, inputKind)}
          </span>
          <span class="text-[#cbd5e1] whitespace-nowrap">{hint.label}</span>
        </div>
      {/each}
    </div>

    {#if showSystemHints}
      <span class="w-px h-3.5 bg-white/10 shrink-0 hidden sm:block"></span>
      <button
        type="button"
        onclick={onOpenQam}
        class="flex items-center gap-2 text-white/85 hover:text-white cursor-pointer shrink-0 transition-colors"
      >
        <span class="text-[#cbd5e1] hidden md:inline">Быстрый доступ</span>
        <span class="h-5 min-w-5 px-1.5 rounded-[4px] bg-white/[0.12] border border-white/10 text-[10px] font-mono font-semibold text-white flex items-center justify-center">
          {getGlyphLabel('qam', inputKind)}
        </span>
      </button>
    {/if}
  </div>
</footer>
