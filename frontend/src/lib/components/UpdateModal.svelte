<script lang="ts">
  import { onMount } from 'svelte';
  import { ArrowClockwise, DownloadSimple, Warning, X } from 'phosphor-svelte';

  interface UpdateInfo {
    currentVersion?: string;
    latestVersion?: string;
    hasUpdate?: boolean;
    releaseNotes?: string;
    releaseName?: string;
    assetSize?: number;
    downloadUrl?: string;
  }

  interface UpdateProgress {
    downloadedBytes: number;
    totalBytes: number;
    percent: number;
    speedBytesPerSec: number;
    done: boolean;
  }

  let {
    isOpen = false,
    updateInfo = null,
    status = 'available',
    progress = null,
    errorMessage = '',
    onUpdate = () => {},
    onDismiss = () => {}
  }: {
    isOpen?: boolean;
    updateInfo?: UpdateInfo | null;
    status?: 'available' | 'downloading' | 'applying' | 'error';
    progress?: UpdateProgress | null;
    errorMessage?: string;
    onUpdate?: () => void;
    onDismiss?: () => void;
  } = $props();

  let currentVer = $derived(String(updateInfo?.currentVersion || '').replace(/^v/i, ''));
  let latestVer = $derived(String(updateInfo?.latestVersion || '').replace(/^v/i, ''));
  let assetSizeMB = $derived(
    updateInfo?.assetSize && updateInfo.assetSize > 0
      ? (updateInfo.assetSize / (1024 * 1024)).toFixed(1)
      : ''
  );
  let canDismiss = $derived(status === 'available' || status === 'error');
  let downloadedMB = $derived(((progress?.downloadedBytes || 0) / (1024 * 1024)).toFixed(1));
  let totalMB = $derived(((progress?.totalBytes || updateInfo?.assetSize || 0) / (1024 * 1024)).toFixed(1));
  let speedMB = $derived(((progress?.speedBytesPerSec || 0) / (1024 * 1024)).toFixed(1));
  let percent = $derived(Math.max(0, Math.min(100, progress?.percent || 0)));

  type InlineSegment = { kind: 'text' | 'bold' | 'code'; text: string };
  type NotesBlock =
    | { type: 'heading'; text: string }
    | { type: 'bullet'; segments: InlineSegment[] }
    | { type: 'paragraph'; segments: InlineSegment[] };

  function parseInlineMarkdown(input: string): InlineSegment[] {
    const out: InlineSegment[] = [];
    const re = /(\*\*[^*]+\*\*|`[^`]+`)/g;
    let last = 0;
    let m: RegExpExecArray | null;
    while ((m = re.exec(input)) !== null) {
      if (m.index > last) {
        out.push({ kind: 'text', text: input.slice(last, m.index) });
      }
      const token = m[0];
      if (token.startsWith('**') && token.endsWith('**')) {
        out.push({ kind: 'bold', text: token.slice(2, -2) });
      } else if (token.startsWith('`') && token.endsWith('`')) {
        out.push({ kind: 'code', text: token.slice(1, -1) });
      } else {
        out.push({ kind: 'text', text: token });
      }
      last = m.index + token.length;
    }
    if (last < input.length) {
      out.push({ kind: 'text', text: input.slice(last) });
    }
    return out;
  }

  let noteBlocks = $derived.by<NotesBlock[]>(() => {
    const raw = (updateInfo?.releaseNotes || '').replace(/\r\n/g, '\n');
    if (!raw.trim()) return [];
    const blocks: NotesBlock[] = [];
    for (const rawLine of raw.split('\n')) {
      const line = rawLine.trim();
      if (!line) continue;
      const low = line.toLowerCase();
      if (low.startsWith('**full changelog**: http') || low.startsWith('full changelog: http')) {
        continue;
      }
      if (/^#{1,3}\s+/.test(line)) {
        blocks.push({ type: 'heading', text: line.replace(/^#{1,3}\s+/, '') });
      } else if (/^[-*]\s+/.test(line)) {
        blocks.push({ type: 'bullet', segments: parseInlineMarkdown(line.replace(/^[-*]\s+/, '')) });
      } else {
        blocks.push({ type: 'paragraph', segments: parseInlineMarkdown(line) });
      }
    }
    return blocks;
  });

  function handleKeyDown(e: KeyboardEvent) {
    if (!isOpen) return;
    if (e.key === 'Escape' && canDismiss) {
      e.preventDefault();
      e.stopPropagation();
      onDismiss();
    }
  }

  onMount(() => {
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
    };
  });
</script>

{#if isOpen && updateInfo}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-[120] bg-black/75 flex items-center justify-center p-4 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget && canDismiss) {
        onDismiss();
      }
    }}
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="update-modal-title"
      class="w-full max-w-lg rounded-[8px] bg-panel text-white p-5 space-y-4"
    >
      <!-- Header -->
      <div class="flex items-start justify-between gap-3">
        <div class="space-y-1">
          <h2 id="update-modal-title" class="text-[15px] font-semibold tracking-tight text-white">
            Доступно обновление
          </h2>
          <div class="flex items-center gap-2 text-xs font-mono tabular-nums text-muted">
            {#if currentVer}
              <span>v{currentVer}</span>
              <span class="text-white/30">→</span>
            {/if}
            <span class="text-accent font-semibold">v{latestVer}</span>
            {#if assetSizeMB}
              <span class="text-muted">({assetSizeMB} МБ)</span>
            {/if}
          </div>
        </div>
        {#if canDismiss}
          <button
            type="button"
            class="w-7 h-7 rounded-[6px] flex items-center justify-center text-white/45 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
            onclick={onDismiss}
            aria-label="Закрыть"
          >
            <X size={14} weight="bold" />
          </button>
        {/if}
      </div>

      <!-- Release Notes -->
      {#if noteBlocks.length > 0 && status !== 'applying'}
        <div class="space-y-1.5">
          <div class="text-[11px] uppercase tracking-wider text-muted">Изменения</div>
          <div class="max-h-64 overflow-y-auto custom-scrollbar rounded-[6px] bg-card p-3.5 space-y-1.5 text-xs leading-relaxed">
            {#each noteBlocks as block}
              {#if block.type === 'heading'}
                <div class="text-[12px] font-semibold text-white pt-1.5 first:pt-0">
                  {block.text}
                </div>
              {:else if block.type === 'bullet'}
                <div class="flex items-start gap-2 text-white/75 pl-0.5">
                  <span class="mt-[7px] w-1 h-1 rounded-full bg-white/35 flex-shrink-0"></span>
                  <span class="min-w-0">
                    {#each block.segments as seg}{#if seg.kind === 'bold'}<strong class="font-semibold text-white/95">{seg.text}</strong>{:else if seg.kind === 'code'}<code class="font-mono text-[11px] text-white/90 bg-white/[0.06] px-1 py-0.5 rounded-[3px]">{seg.text}</code>{:else}{seg.text}{/if}{/each}
                  </span>
                </div>
              {:else}
                <p class="text-white/70">
                  {#each block.segments as seg}{#if seg.kind === 'bold'}<strong class="font-semibold text-white/95">{seg.text}</strong>{:else if seg.kind === 'code'}<code class="font-mono text-[11px] text-white/90 bg-white/[0.06] px-1 py-0.5 rounded-[3px]">{seg.text}</code>{:else}{seg.text}{/if}{/each}
                </p>
              {/if}
            {/each}
          </div>
        </div>
      {/if}

      <!-- Status area -->
      {#if status === 'downloading'}
        <div class="space-y-2 pt-1">
          <div class="flex items-center justify-between text-xs font-mono tabular-nums text-muted">
            <span class="text-white/85">Загрузка обновления...</span>
            <span>{percent.toFixed(0)}%</span>
          </div>
          <div class="h-1.5 w-full bg-white/[0.08] rounded-[2px] overflow-hidden">
            <div class="h-full bg-accent rounded-[2px] transition-all duration-150" style="width: {percent}%"></div>
          </div>
          <div class="flex items-center justify-between text-[11px] font-mono tabular-nums text-muted">
            <span>{downloadedMB}{totalMB !== '0.0' ? ` / ${totalMB}` : ''} МБ</span>
            <span>{speedMB} МБ/с</span>
          </div>
        </div>
      {:else if status === 'applying'}
        <div class="flex items-center gap-2.5 py-2 text-xs text-white/90">
          <ArrowClockwise size={16} class="text-accent animate-spin flex-shrink-0" />
          <span>Установка обновления и перезапуск...</span>
        </div>
      {:else if status === 'error'}
        <div class="rounded-[6px] bg-rose-500/10 border border-rose-500/25 px-3 py-2.5 flex items-start gap-2 text-xs text-rose-300">
          <Warning size={15} class="flex-shrink-0 mt-0.5 text-rose-400" />
          <span class="break-words">{errorMessage || 'Не удалось выполнить обновление'}</span>
        </div>
      {/if}

      <!-- Footer actions -->
      {#if status === 'available' || status === 'error'}
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            data-nav-item
            type="button"
            class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-white/80 hover:text-white text-xs font-medium transition-colors cursor-pointer"
            onclick={onDismiss}
          >
            Не сейчас
          </button>
          <button
            data-nav-item
            type="button"
            class="h-8 px-4 rounded-[6px] bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold transition-colors cursor-pointer flex items-center gap-1.5"
            onclick={onUpdate}
          >
            <DownloadSimple size={14} weight="bold" />
            <span>{status === 'error' ? 'Повторить' : 'Обновить'}</span>
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}
