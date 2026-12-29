<script module lang="ts">
  export interface LogEntry {
    id: number;
    timestamp: string;
    level: string;
    source: string;
    message: string;
  }
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import { Terminal, X, DownloadSimple as Download } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { computeFixedVirtualRange } from '../../../utils/virtualList';

  let {
    logEntries = [] as LogEntry[],
    exportMessage = $bindable<string | null>(null),
    autoScrollLogs = $bindable(true),
    logContainerEl = $bindable<HTMLDivElement | null>(null),
    onClearLogs = (() => {}) as () => void,
    onExportLogs = (() => {}) as () => void
  }: {
    logEntries?: LogEntry[];
    exportMessage?: string | null;
    autoScrollLogs?: boolean;
    logContainerEl?: HTMLDivElement | null;
    onClearLogs?: () => void;
    onExportLogs?: () => void;
  } = $props();

  let selectedLogLevel = $state<string>('ALL');
  let logSearchQuery = $state<string>('');
  let logScrollTop = $state<number>(0);
  let logViewportHeight = $state<number>(400);

  const LOG_ROW_HEIGHT = 28;

  let displayedLogs = $derived.by(() => {
    let list = logEntries;
    if (selectedLogLevel !== 'ALL') {
      list = list.filter((e) => e.level === selectedLogLevel);
    }
    if (logSearchQuery.trim()) {
      const q = logSearchQuery.toLowerCase().trim();
      list = list.filter(
        (e) =>
          e.message.toLowerCase().includes(q) ||
          e.source.toLowerCase().includes(q) ||
          e.timestamp.toLowerCase().includes(q)
      );
    }
    return list;
  });

  let logVirtual = $derived.by(() =>
    computeFixedVirtualRange(displayedLogs.length, LOG_ROW_HEIGHT, logScrollTop, logViewportHeight, 14)
  );
  let visibleLogs = $derived(displayedLogs.slice(logVirtual.startIndex, logVirtual.endIndex));

  onMount(() => {
    if (!logContainerEl) return;
    logViewportHeight = logContainerEl.clientHeight || 400;
    const ro = new ResizeObserver(() => {
      if (logContainerEl) logViewportHeight = logContainerEl.clientHeight || 400;
    });
    ro.observe(logContainerEl);
    return () => ro.disconnect();
  });

  $effect(() => {
    const _len = displayedLogs.length;
    if (autoScrollLogs && logContainerEl && _len > 0) {
      requestAnimationFrame(() => {
        if (logContainerEl) {
          logContainerEl.scrollTop = logContainerEl.scrollHeight;
          logScrollTop = logContainerEl.scrollTop;
        }
      });
    }
  });
</script>

<div class="space-y-5 flex flex-col h-full min-h-[480px]">
  <div class="flex flex-wrap items-center justify-between border-b border-white/[0.06] pb-4 gap-4">
    <div>
      <h1 class="text-2xl font-bold text-white tracking-tight">Журнал работы</h1>
      <p class="text-xs text-[#8e95a2] mt-1">Диагностические сообщения SFTP, загрузок и метаданных</p>
    </div>

    <div data-nav-orientation="horizontal" class="flex items-center gap-2">
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2"
        onclick={onClearLogs}
      >
        <X class="w-4 h-4 text-rose-400" />
        <span>Очистить</span>
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2"
        onclick={onExportLogs}
      >
        <Download class="w-4 h-4" />
        <span>Экспорт</span>
      </button>
    </div>
  </div>

  {#if exportMessage}
    <div class="p-3 rounded-[4px] bg-accent/10 border border-accent/25 text-xs text-white flex items-center justify-between">
      <span>{exportMessage}</span>
      <button type="button" onclick={() => (exportMessage = null)} class="text-[#94a3b8] hover:text-white p-1 cursor-pointer">
        <X class="w-4 h-4" />
      </button>
    </div>
  {/if}

  <div class="flex flex-wrap items-center justify-between gap-3">
    <div data-nav-orientation="horizontal" class="flex items-center gap-1.5">
      {#each ['ALL', 'INFO', 'WARN', 'ERROR', 'DEBUG'] as lvl}
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="px-3 h-8 rounded-[4px] text-xs font-semibold uppercase transition-colors cursor-pointer {selectedLogLevel === lvl ? 'bg-white/[0.14] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.06]'}"
          onclick={() => {
            sound.playFocus();
            selectedLogLevel = lvl;
          }}
        >
          {lvl}
        </button>
      {/each}
    </div>

    <div class="flex items-center gap-2.5">
      <div class="relative w-48 sm:w-60">
        <input
          data-nav-item
          type="text"
          bind:value={logSearchQuery}
          placeholder="Фильтр..."
          class="w-full bg-[#11141c] border border-white/10 px-3 h-8 text-xs font-mono text-white rounded-[4px] placeholder:text-[#8e95a2] focus:outline-none focus:border-accent"
        />
        {#if logSearchQuery}
          <button
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 text-[#8e95a2] hover:text-white cursor-pointer"
            onclick={() => (logSearchQuery = '')}
          >
            <X class="w-3.5 h-3.5" />
          </button>
        {/if}
      </div>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-3 h-8 rounded-[4px] text-xs font-medium transition-colors cursor-pointer {autoScrollLogs ? 'bg-white/[0.12] text-white' : 'bg-white/[0.05] text-[#8e95a2]'}"
        onclick={() => {
          sound.playSelect();
          autoScrollLogs = !autoScrollLogs;
        }}
      >
        Автоскролл: {autoScrollLogs ? 'Вкл' : 'Выкл'}
      </button>
    </div>
  </div>

  <div
    bind:this={logContainerEl}
    onscroll={() => {
      if (logContainerEl) logScrollTop = logContainerEl.scrollTop;
    }}
    class="flex-1 min-h-[360px] max-h-[calc(100vh-340px)] overflow-y-auto bg-[#07080a] border border-white/[0.08] rounded-[4px] p-3 font-mono text-xs select-text"
  >
    {#if displayedLogs.length === 0}
      <div class="h-full min-h-[240px] flex flex-col items-center justify-center text-center text-[#8e95a2]">
        <Terminal class="w-8 h-8 mb-2 opacity-30" />
        <p class="text-xs font-sans">Журнал пуст</p>
      </div>
    {:else}
      <div class="relative w-full" style="height: {logVirtual.totalHeight}px;">
        <div style="transform: translateY({logVirtual.offsetY}px); will-change: transform;">
          {#each visibleLogs as entry (entry.id)}
            <div
              title={entry.message}
              class="h-[28px] overflow-hidden flex items-center gap-2.5 px-1.5 hover:bg-white/[0.04] transition-colors whitespace-nowrap"
            >
              <span class="text-[#64748b] text-[11px] flex-shrink-0 select-none tabular-nums">{entry.timestamp}</span>
              <span class="px-1.5 py-0.5 rounded-[3px] text-[10px] font-semibold flex-shrink-0 select-none {entry.level === 'ERROR' ? 'bg-rose-500/15 text-rose-300' : entry.level === 'WARN' ? 'bg-amber-500/15 text-amber-300' : 'bg-white/[0.06] text-[#cbd5e1]'}">
                {entry.level}
              </span>
              <span class="text-[#94a3b8] text-[11px] flex-shrink-0 select-none">[{entry.source}]</span>
              <span class="text-[#cbd5e1] truncate">{entry.message}</span>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <div class="flex items-center justify-between text-xs text-[#8e95a2]">
    <span>Записей: {logEntries.length} (показано: {displayedLogs.length})</span>
  </div>
</div>
