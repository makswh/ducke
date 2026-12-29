<script lang="ts">
  import { Check, Plus } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import {
    themeStore,
    ACCENT_PRESETS,
    getAccentLabel,
    getPresetSwatchColor
  } from '../../../stores/theme.svelte';

  let {
    theme = $bindable<string>('dark'),
    accentColor = $bindable<string>('steam'),
    onTriggerSave = (() => {}) as () => void
  }: {
    theme?: string;
    accentColor?: string;
    onTriggerSave?: () => void;
  } = $props();

  void theme;

  function selectAccent(next: string) {
    sound.playSelect();
    accentColor = next;
    themeStore.apply(undefined, next);
    onTriggerSave();
  }
</script>

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-2xl font-bold text-white tracking-tight">Оформление</h1>
    <p class="text-xs text-[#8e95a2] mt-1">Цветовой акцент интерфейса Big Picture</p>
  </div>

  <!-- Accent Color -->
  <div class="space-y-3">
    <div class="flex items-center justify-between gap-4">
      <div>
        <div class="text-sm font-semibold text-white">Цветовой акцент</div>
        <div class="text-xs text-[#8e95a2] mt-0.5">Выделение вкладок, прогресс-баров и активных элементов</div>
      </div>
      <span class="text-xs font-mono font-semibold text-accent">{getAccentLabel(accentColor || 'steam')}</span>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
      {#each ACCENT_PRESETS as preset (preset.id)}
        {@const swatch = getPresetSwatchColor(preset, 'dark')}
        {@const isSelected = (accentColor || 'steam') === preset.id}
        {@const fg = preset.darkFg}
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="flex items-center gap-3 p-3 rounded-[4px] text-left cursor-pointer border transition-colors {isSelected ? 'bg-white/[0.10] border-accent text-white' : 'bg-[#11141c] hover:bg-white/[0.06] border-white/[0.08] text-[#cbd5e1] hover:text-white'}"
          onclick={() => selectAccent(preset.id)}
        >
          <span
            data-keep-color
            class="w-5 h-5 rounded-[3px] flex items-center justify-center flex-shrink-0"
            style="background-color: {swatch};"
          >
            {#if isSelected}
              <Check size={12} weight="bold" style="color: {fg};" />
            {/if}
          </span>
          <span class="text-xs font-semibold truncate">{preset.label}</span>
        </button>
      {/each}

      <!-- Custom Color Card -->
      <label
        data-nav-item
        data-nav-row
        class="relative flex items-center gap-3 p-3 rounded-[4px] text-left cursor-pointer border transition-colors {themeStore.isCustomHex(accentColor) ? 'bg-white/[0.10] border-accent text-white' : 'bg-[#11141c] hover:bg-white/[0.06] border-white/[0.08] text-[#cbd5e1] hover:text-white'}"
      >
        <input
          type="color"
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
          value={themeStore.isCustomHex(accentColor) ? accentColor : themeStore.accentDarkHex}
          onchange={(e) => selectAccent((e.currentTarget as HTMLInputElement).value)}
        />
        <span
          data-keep-color
          class="w-5 h-5 rounded-[3px] flex items-center justify-center flex-shrink-0 {themeStore.isCustomHex(accentColor) ? '' : 'bg-white/[0.10]'}"
          style={themeStore.isCustomHex(accentColor) ? `background-color: ${themeStore.accentDarkHex};` : ''}
        >
          {#if themeStore.isCustomHex(accentColor)}
            <Check size={12} weight="bold" class="text-accent-fg" />
          {:else}
            <Plus size={12} weight="bold" />
          {/if}
        </span>
        <span class="text-xs font-semibold truncate">
          {themeStore.isCustomHex(accentColor) ? accentColor.toUpperCase() : 'Свой цвет'}
        </span>
      </label>
    </div>
  </div>
</div>
