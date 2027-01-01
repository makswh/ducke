<script lang="ts">
  import {
    X,
    Check,
    Folder,
    Play,
    ArrowsClockwise as RefreshCw,
    Gear as Settings
  } from 'phosphor-svelte';

  let {
    gameTitle,
    candidates,
    isScanning,
    exePath = $bindable(''),
    launchArgs = $bindable(''),
    isSaving,
    saveSuccess,
    onBrowseExe,
    onSave,
    onClose
  }: {
    gameTitle: string;
    candidates: string[];
    isScanning: boolean;
    exePath: string;
    launchArgs: string;
    isSaving: boolean;
    saveSuccess: boolean;
    onBrowseExe: () => void;
    onSave: (andLaunch: boolean) => void;
    onClose: () => void;
  } = $props();
</script>

<button
  type="button"
  aria-label="Закрыть настройки запуска"
  class="fixed inset-0 z-50 bg-black/70 cursor-default p-0 m-0 w-full h-full"
  onclick={onClose}
></button>

<div class="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 pointer-events-none">
  <div class="pointer-events-auto w-full max-w-lg bg-panel border border-white/[0.12] rounded-none flex flex-col overflow-hidden divide-y divide-white/[0.08] animate-fade-in">
    <div class="flex items-center justify-between px-6 py-4">
      <div class="flex items-center gap-2.5 min-w-0">
        <Settings class="w-4 h-4 text-accent flex-shrink-0" />
        <span class="text-sm font-medium text-white truncate">
          Запуск — {gameTitle}
        </span>
      </div>
      <button
        type="button"
        class="w-8 h-8 flex-shrink-0 flex items-center justify-center rounded-none text-white/45 hover:text-white hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
        onclick={onClose}
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <div class="px-6 py-5 space-y-4">
      {#if isScanning}
        <div class="flex items-center gap-2 text-xs text-white/50 py-1">
          <RefreshCw class="w-3.5 h-3.5 animate-spin text-white/50" />
          <span>Поиск .exe...</span>
        </div>
      {:else if candidates && candidates.length > 0}
        <div class="space-y-2">
          <div class="text-[11px] font-medium uppercase tracking-wider text-white/40">
            Найдено ({candidates.length})
          </div>
          <div class="flex flex-col bg-canvas/50 max-h-32 overflow-y-auto">
            {#each candidates as cand}
              {@const fileName = cand.split(/[/\\]/).pop()}
              {@const isSelected = exePath === cand}
              <button
                type="button"
                class="text-left flex items-center justify-between px-3 py-2 rounded-none text-xs font-mono transition-colors duration-150 cursor-pointer {isSelected ? 'bg-white/[0.09] text-white font-medium' : 'bg-transparent hover:bg-white/[0.05] text-white/75'}"
                onclick={() => { exePath = cand; }}
              >
                <span class="truncate">{fileName}</span>
                {#if isSelected}
                  <Check class="w-3.5 h-3.5 text-accent flex-shrink-0 ml-2" />
                {/if}
              </button>
            {/each}
          </div>
        </div>
      {/if}

      <div class="space-y-1.5">
        <label for="launch-config-exe-input" class="text-[11px] font-medium uppercase tracking-wider text-white/40">
          Исполняемый файл
        </label>
        <div class="flex items-stretch gap-0 border border-white/[0.10]">
          <input
            id="launch-config-exe-input"
            type="text"
            bind:value={exePath}
            placeholder="C:\Games\game.exe"
            spellcheck="false"
            class="flex-1 min-w-0 bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-xs font-mono rounded-none px-3 py-2.5 focus:outline-none transition-colors duration-150"
          />
          <button
            type="button"
            title="Выбрать файл"
            class="flex-shrink-0 w-10 flex items-center justify-center rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={onBrowseExe}
          >
            <Folder class="w-4 h-4" />
          </button>
        </div>
        {#if exePath}
          <p class="text-[10.5px] text-white/35 font-mono truncate">{exePath}</p>
        {/if}
      </div>

      <div class="space-y-1.5">
        <label for="launch-config-args-input" class="text-[11px] font-medium uppercase tracking-wider text-white/40">
          Аргументы
        </label>
        <input
          id="launch-config-args-input"
          type="text"
          bind:value={launchArgs}
          placeholder="-dx12 -fullscreen"
          spellcheck="false"
          class="w-full border border-white/[0.10] bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-xs font-mono rounded-none px-3 py-2.5 focus:outline-none transition-colors duration-150"
        />
      </div>
    </div>

    <div class="flex items-stretch">
      {#if exePath.trim()}
        <button
          type="button"
          disabled={isSaving}
          class="h-11 px-5 flex items-center justify-center gap-2 rounded-none bg-transparent hover:bg-white/[0.07] text-white text-xs font-medium transition-colors duration-150 cursor-pointer"
          onclick={() => onSave(true)}
        >
          <Play class="w-3.5 h-3.5 fill-current text-accent" />
          <span>Запустить</span>
        </button>
      {/if}

      <button
        type="button"
        disabled={isSaving}
        class="flex-1 h-11 flex items-center justify-center gap-2 rounded-none text-xs font-semibold uppercase tracking-wider transition-colors duration-150 cursor-pointer {saveSuccess ? 'bg-white/[0.12] text-accent' : 'bg-white text-canvas hover:bg-white/90'}"
        onclick={() => onSave(false)}
      >
        {#if saveSuccess}
          <Check class="w-4 h-4" />
          <span>Сохранено</span>
        {:else}
          <span>{isSaving ? 'Сохранение...' : 'Сохранить'}</span>
        {/if}
      </button>

      <button
        type="button"
        class="h-11 px-5 rounded-none text-xs font-medium text-white/60 hover:text-white bg-transparent hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
        onclick={onClose}
      >
        Отмена
      </button>
    </div>
  </div>
</div>
