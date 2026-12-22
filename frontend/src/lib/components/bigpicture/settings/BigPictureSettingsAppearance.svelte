<script lang="ts">
  import { Sun, Moon, Desktop, Check, Plus } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import {
    themeStore,
    ACCENT_PRESETS,
    getAccentLabel,
    getPresetSwatchColor,
    type ThemeMode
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

  const THEME_OPTIONS: Array<{ id: ThemeMode; label: string; desc: string; icon: any }> = [
    { id: 'dark', label: 'Тёмная', desc: 'Классический контрастный интерфейс SteamOS', icon: Moon },
    { id: 'light', label: 'Светлая', desc: 'Высококонтрастная дневная тема', icon: Sun },
    { id: 'system', label: 'Система', desc: 'Следовать системной теме ОС', icon: Desktop }
  ];

  function selectTheme(next: ThemeMode) {
    sound.playSelect();
    theme = next;
    themeStore.apply(next, accentColor);
    onTriggerSave();
  }

  function selectAccent(next: string) {
    sound.playSelect();
    accentColor = next;
    themeStore.apply(theme as ThemeMode, next);
    onTriggerSave();
  }
</script>

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono">Оформление</h1>
    <p class="text-xs text-muted mt-1 font-mono">Тема интерфейса и цветовой акцент</p>
  </div>

  <!-- Theme Mode -->
  <div class="p-6 rounded-[18px] bg-panel border border-white/[0.08] space-y-4">
    <div>
      <span class="text-sm font-bold text-white font-mono">Тема оформления</span>
      <p class="text-xs text-muted font-mono mt-0.5">Применяется сразу для Desktop и Big Picture</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      {#each THEME_OPTIONS as opt (opt.id)}
        {@const IconComp = opt.icon}
        {@const isActive = (theme || 'dark') === opt.id}
        <button
          data-nav-item
          type="button"
          class="p-4 rounded-[12px] text-left transition-colors cursor-pointer border focus:ring-1 focus:ring-white focus:outline-none {isActive ? 'bg-accent text-accent-fg border-accent' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white border-white/[0.06]'}"
          onclick={() => selectTheme(opt.id)}
        >
          <div class="flex items-center justify-between mb-2">
            <IconComp size={20} weight={isActive ? 'fill' : 'regular'} />
            {#if isActive}
              <Check size={16} weight="bold" />
            {/if}
          </div>
          <div class="text-sm font-bold font-mono">{opt.label}</div>
          <div class="text-[11px] mt-1 leading-snug {isActive ? 'opacity-80' : 'text-muted'}">{opt.desc}</div>
        </button>
      {/each}
    </div>
  </div>

  <!-- Accent Color -->
  <div class="p-6 rounded-[18px] bg-panel border border-white/[0.08] space-y-4">
    <div class="flex items-center justify-between gap-4">
      <div>
        <span class="text-sm font-bold text-white font-mono">Цветовой акцент</span>
        <p class="text-xs text-muted font-mono mt-0.5">Выделение вкладок, прогресс-баров и активных элементов</p>
      </div>
      <span class="text-xs font-mono font-bold text-accent">{getAccentLabel(accentColor || 'steam')}</span>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
      {#each ACCENT_PRESETS as preset (preset.id)}
        {@const swatch = getPresetSwatchColor(preset, themeStore.resolvedTheme)}
        {@const isSelected = (accentColor || 'steam') === preset.id}
        {@const fg = themeStore.resolvedTheme === 'light' ? preset.lightFg : preset.darkFg}
        <button
          data-nav-item
          type="button"
          class="flex items-center gap-3 p-3 rounded-[12px] text-left cursor-pointer border transition-colors focus:ring-1 focus:ring-white focus:outline-none {isSelected ? 'bg-white/[0.10] border-accent text-white' : 'bg-white/[0.03] hover:bg-white/[0.07] border-white/[0.06] text-muted hover:text-white'}"
          onclick={() => selectAccent(preset.id)}
        >
          <span
            class="w-6 h-6 rounded-[6px] flex items-center justify-center flex-shrink-0"
            style="background-color: {swatch};"
          >
            {#if isSelected}
              <Check size={13} weight="bold" style="color: {fg};" />
            {/if}
          </span>
          <span class="text-xs font-mono font-bold truncate">{preset.label}</span>
        </button>
      {/each}

      <!-- Custom Color Card -->
      <label
        data-nav-item
        class="relative flex items-center gap-3 p-3 rounded-[12px] text-left cursor-pointer border transition-colors {themeStore.isCustomHex(accentColor) ? 'bg-white/[0.10] border-accent text-white' : 'bg-white/[0.03] hover:bg-white/[0.07] border-white/[0.06] text-muted hover:text-white'}"
      >
        <input
          type="color"
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
          value={themeStore.isCustomHex(accentColor) ? accentColor : themeStore.accentHex}
          onchange={(e) => selectAccent((e.currentTarget as HTMLInputElement).value)}
        />
        <span
          class="w-6 h-6 rounded-[6px] flex items-center justify-center flex-shrink-0 {themeStore.isCustomHex(accentColor) ? '' : 'bg-white/[0.08]'}"
          style={themeStore.isCustomHex(accentColor) ? `background-color: ${themeStore.accentHex};` : ''}
        >
          {#if themeStore.isCustomHex(accentColor)}
            <Check size={13} weight="bold" class="text-accent-fg" />
          {:else}
            <Plus size={13} weight="bold" />
          {/if}
        </span>
        <span class="text-xs font-mono font-bold truncate">
          {themeStore.isCustomHex(accentColor) ? accentColor.toUpperCase() : 'Свой цвет'}
        </span>
      </label>
    </div>
  </div>
</div>
