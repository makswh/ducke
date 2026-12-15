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
  import { Terminal, X, DownloadSimple as Download } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';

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
</script>

<div class="space-y-6 flex flex-col h-full min-h-[500px]">
  <div class="flex items-center justify-between border-b border-white/[0.06] pb-4 gap-4">
    <div>
      <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono flex items-center gap-3">
        <Terminal class="w-6 h-6 text-sky-400" />
        <span>Журнал работы Ducke</span>
      </h1>
      <p class="text-xs text-[#8e95a2] mt-1 font-mono">Диагностические логи SFTP, загрузок и метаданных</p>
    </div>

    <div class="flex items-center gap-3">
      <button
        data-nav-item
        type="button"
        class="px-4 py-2.5 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-2"
        onclick={onClearLogs}
      >
        <X class="w-4 h-4 text-rose-400" />
        <span>Очистить</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="px-5 py-2.5 rounded-[10px] bg-sky-600 hover:bg-sky-500 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-2"
        onclick={onExportLogs}
      >
        <Download class="w-4 h-4" />
        <span>Экспорт в файл</span>
      </button>
    </div>
  </div>

  {#if exportMessage}
    <div class="p-3 rounded-[10px] bg-sky-500/10 border border-sky-500/30 text-xs font-mono text-sky-300 flex items-center justify-between">
      <span>{exportMessage}</span>
      <button type="button" onclick={() => (exportMessage = null)} class="text-white/40 hover:text-white p-1">
        <X class="w-4 h-4" />
      </button>
    </div>
  {/if}

  <div class="flex flex-wrap items-center justify-between gap-3 pb-1">
    <div class="flex items-center gap-2">
      {#each ['ALL', 'INFO', 'WARN', 'ERROR', 'DEBUG'] as lvl}
        <button
          data-nav-item
          type="button"
          class="px-3.5 py-1.5 rounded-[8px] text-xs font-mono font-bold uppercase transition-colors cursor-pointer focus:ring-1 focus:ring-white focus:outline-none {selectedLogLevel === lvl ? 'bg-white/20 text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/5'}"
          onclick={() => {
            sound.playFocus();
            selectedLogLevel = lvl;
          }}
        >
          {lvl}
        </button>
      {/each}
    </div>

    <div class="flex items-center gap-3">
      <div class="relative w-48 sm:w-64">
        <input
          data-nav-item
          type="text"
          bind:value={logSearchQuery}
          placeholder="Поиск..."
          class="w-full bg-[#111622] border border-white/[0.08] px-3 py-1.5 text-xs font-mono text-white rounded-[10px] placeholder:text-white/30 focus:outline-none focus:ring-1 focus:ring-sky-400"
        />
        {#if logSearchQuery}
          <button
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 text-white/40 hover:text-white"
            onclick={() => (logSearchQuery = '')}
          >
            <X class="w-3.5 h-3.5" />
          </button>
        {/if}
      </div>

      <button
        data-nav-item
        type="button"
        class="px-3 py-1.5 rounded-[10px] text-xs font-mono transition-colors cursor-pointer focus:ring-1 focus:ring-white focus:outline-none {autoScrollLogs ? 'bg-sky-500/20 text-sky-300' : 'bg-white/5 text-[#8e95a2]'}"
        onclick={() => {
          sound.playSelect();
          autoScrollLogs = !autoScrollLogs;
        }}
      >
        Автоскролл: {autoScrollLogs ? 'ВКЛ' : 'ВЫКЛ'}
      </button>
    </div>
  </div>

  <div
    bind:this={logContainerEl}
    class="flex-1 min-h-[380px] max-h-[calc(100vh-340px)] overflow-y-auto bg-[#06080c] border border-white/[0.08] rounded-[14px] p-4 font-mono text-xs select-text space-y-1"
  >
    {#if displayedLogs.length === 0}
      <div class="h-full min-h-[260px] flex flex-col items-center justify-center text-center text-[#64748b]">
        <Terminal class="w-10 h-10 stroke-1 mb-2 opacity-30" />
        <p class="text-sm">Журнал работы пуст</p>
      </div>
    {:else}
      {#each displayedLogs as entry (entry.id)}
        <div class="flex items-start gap-2.5 py-1 px-1.5 rounded-[6px] hover:bg-white/[0.04] transition-colors leading-relaxed break-all">
          <span class="text-[#64748b] text-xs flex-shrink-0 select-none">{entry.timestamp}</span>
          <span class="px-2 py-0.5 rounded-[6px] text-[10px] font-bold flex-shrink-0 select-none {entry.level === 'ERROR' ? 'bg-rose-500/20 text-rose-300' : entry.level === 'WARN' ? 'bg-amber-500/20 text-amber-300' : entry.level === 'DEBUG' ? 'bg-purple-500/20 text-purple-300' : 'bg-sky-500/20 text-sky-300'}">
            {entry.level}
          </span>
          <span class="text-slate-400 text-xs font-bold flex-shrink-0 select-none">[{entry.source}]</span>
          <span class="text-[#cbd5e1] whitespace-pre-wrap">{entry.message}</span>
        </div>
      {/each}
    {/if}
  </div>

  <div class="flex items-center justify-between text-xs font-mono text-[#64748b]">
    <span>Всего записей: {logEntries.length} (показано: {displayedLogs.length})</span>
  </div>
</div>
