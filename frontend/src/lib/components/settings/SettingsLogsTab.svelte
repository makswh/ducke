<script lang="ts">
  import { X, DownloadSimple as Download, Terminal } from 'phosphor-svelte';

  let {
    logEntries,
    displayedLogs,
    selectedLogLevel = $bindable('ALL'),
    logSearchQuery = $bindable(''),
    autoScrollLogs = $bindable(true),
    exportMessage = $bindable<string | null>(null),
    logContainerEl = $bindable<HTMLDivElement | null>(null),
    onClearLogs,
    onExportLogs
  }: {
    logEntries: any[];
    displayedLogs: any[];
    selectedLogLevel: string;
    logSearchQuery: string;
    autoScrollLogs: boolean;
    exportMessage: string | null;
    logContainerEl: HTMLDivElement | null;
    onClearLogs: () => void;
    onExportLogs: () => void;
  } = $props();
</script>

<div class="h-full flex flex-col space-y-4">
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
    <h2 class="text-lg font-semibold text-white tracking-tight">Журнал логов</h2>

    <div class="flex items-center gap-2 flex-wrap">
      <button
        data-nav-item
        type="button"
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-xs text-white/60 hover:text-rose-300 cursor-pointer flex items-center gap-1.5 transition-colors duration-150 font-medium"
        onclick={onClearLogs}
      >
        <X class="w-3.5 h-3.5" />
        <span>Очистить</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer flex items-center gap-1.5 transition-colors duration-150"
        onclick={onExportLogs}
      >
        <Download class="w-3.5 h-3.5" />
        <span>Экспорт</span>
      </button>
    </div>
  </div>

  {#if exportMessage}
    <div class="px-3.5 py-2.5 rounded-[8px] bg-accent/10 text-xs font-mono text-accent flex items-center justify-between gap-3">
      <span class="truncate">{exportMessage}</span>
      <button type="button" onclick={() => (exportMessage = null)} class="text-accent/70 hover:text-white cursor-pointer p-0.5">
        <X class="w-3.5 h-3.5" />
      </button>
    </div>
  {/if}

  <!-- Filter bar -->
  <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
    <div class="flex items-center gap-1 overflow-x-auto no-scrollbar">
      {#each ['ALL', 'INFO', 'WARN', 'ERROR', 'DEBUG'] as lvl}
        <button
          data-nav-item
          type="button"
          class="h-7 px-3 rounded-[6px] text-[11px] font-mono uppercase transition-colors duration-150 cursor-pointer {selectedLogLevel === lvl ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/50 hover:text-white'}"
          onclick={() => (selectedLogLevel = lvl)}
        >
          {lvl}
        </button>
      {/each}
    </div>

    <div class="flex items-center gap-2 flex-1 sm:max-w-xs">
      <div class="relative flex-1">
        <input
          data-nav-item
          type="text"
          bind:value={logSearchQuery}
          placeholder="Поиск..."
          class="w-full h-7 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 pr-7 text-[11.5px] text-white rounded-[6px] placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
        {#if logSearchQuery}
          <button
            type="button"
            aria-label="Очистить поиск"
            class="absolute right-1.5 top-1/2 -translate-y-1/2 text-white/40 hover:text-white p-0.5 cursor-pointer"
            onclick={() => (logSearchQuery = '')}
          >
            <X class="w-3 h-3" />
          </button>
        {/if}
      </div>

      <button
        data-nav-item
        type="button"
        class="h-7 px-2.5 rounded-[6px] text-[11.5px] font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5 whitespace-nowrap shrink-0 {autoScrollLogs ? 'bg-accent/15 text-accent' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/45 hover:text-white'}"
        onclick={() => (autoScrollLogs = !autoScrollLogs)}
      >
        <span class="w-1.5 h-1.5 rounded-full {autoScrollLogs ? 'bg-accent' : 'bg-white/25'}"></span>
        <span>Автоскролл</span>
      </button>
    </div>
  </div>

  <!-- Terminal Log Viewer -->
  <div
    bind:this={logContainerEl}
    class="flex-1 min-h-[320px] max-h-[calc(100vh-280px)] overflow-y-auto custom-scrollbar font-mono text-xs select-text space-y-1"
  >
    {#if displayedLogs.length === 0}
      <div class="py-8 flex flex-col items-start text-left text-white/35">
        <Terminal class="w-8 h-8 mb-2 opacity-40" />
        <p class="text-xs font-sans">Записей нет</p>
        {#if logSearchQuery || selectedLogLevel !== 'ALL'}
          <button
            type="button"
            class="mt-2 text-[11.5px] font-sans text-accent hover:text-white transition-colors duration-150 cursor-pointer"
            onclick={() => {
              logSearchQuery = '';
              selectedLogLevel = 'ALL';
            }}
          >
            Сбросить фильтры
          </button>
        {/if}
      </div>
    {:else}
      {#each displayedLogs as entry (entry.id)}
        <div class="flex items-start gap-2 py-0.5 px-1.5 rounded-[4px] hover:bg-white/[0.03] transition-colors leading-relaxed break-all">
          <span class="text-white/30 text-[11px] flex-shrink-0 select-none tabular-nums">{entry.timestamp}</span>
          <span class="px-1.5 py-0.5 rounded-[4px] text-[10px] font-semibold flex-shrink-0 select-none {entry.level === 'ERROR' ? 'bg-rose-500/15 text-rose-300' : entry.level === 'WARN' ? 'bg-amber-500/15 text-amber-300' : entry.level === 'DEBUG' ? 'bg-white/[0.06] text-white/55' : 'bg-accent/15 text-accent'}">
            {entry.level}
          </span>
          <span class="text-white/45 text-[11px] font-medium flex-shrink-0 select-none">[{entry.source}]</span>
          <span class="text-white/80 whitespace-pre-wrap">{entry.message}</span>
        </div>
      {/each}
    {/if}
  </div>

  <div class="flex items-center justify-between text-[11px] font-mono text-white/35 tabular-nums">
    <span>Записей: {displayedLogs.length} / {logEntries.length}</span>
    <span>Лимит: 2000</span>
  </div>
</div>
