<script lang="ts">
  import type { Snippet } from 'svelte';
  import { WarningOctagon, ArrowClockwise, Copy, Power } from 'phosphor-svelte';
  import { LogMessage } from '../../../wailsjs/go/main/App';

  let { children }: { children: Snippet } = $props();

  let copied = $state(false);

  function logCrash(error: any) {
    const msg = error?.stack || error?.message || String(error);
    console.error('[ErrorBoundary Crash]', msg);
    try {
      if (typeof LogMessage === 'function') {
        LogMessage('ERROR', 'ErrorBoundary', `UI Crash: ${msg}`);
      }
    } catch {}
  }

  async function copyError(error: any) {
    const text = `Ducke UI Crash Report:\n${error?.stack || error?.message || String(error)}`;
    try {
      await navigator.clipboard.writeText(text);
      copied = true;
      setTimeout(() => { copied = false; }, 2500);
    } catch (e) {
      console.warn('Clipboard write failed:', e);
    }
  }

  function reloadApp() {
    window.location.reload();
  }
</script>

<svelte:boundary onerror={(error) => logCrash(error)}>
  {@render children()}
  {#snippet failed(error, reset)}
    <div class="fixed inset-0 z-50 flex items-center justify-center p-6 bg-[#07080a]/95 text-white font-sans select-none">
      <div class="w-full max-w-xl bg-[#0d1117] border border-white/10 rounded-[10px] p-6 sm:p-8 flex flex-col gap-6 shadow-2xl">
        <!-- Header -->
        <div class="flex items-start gap-4">
          <div class="w-11 h-11 rounded-[8px] bg-rose-500/10 border border-rose-500/20 text-rose-400 flex items-center justify-center flex-shrink-0">
            <WarningOctagon size={24} weight="fill" />
          </div>
          <div class="flex flex-col gap-1 min-w-0">
            <h2 class="text-base font-bold text-white">Ошибка интерфейса</h2>
            <p class="text-xs text-[#8e95a2] leading-relaxed">
              Настройки и история загрузок сохранены.
            </p>
          </div>
        </div>

        <!-- Error Detail Box -->
        <div class="flex flex-col gap-2">
          <span class="text-[11px] font-semibold uppercase tracking-wider text-[#94a3b8]">Детали</span>
          <div class="bg-[#07080a] border border-white/[0.06] rounded-[8px] p-3.5 max-h-48 overflow-y-auto font-mono text-xs text-rose-300 select-text scrollbar-thin">
            <div class="font-semibold text-rose-200 mb-1">{(error as any)?.message || 'Неизвестная ошибка'}</div>
            {#if (error as any)?.stack}
              <pre class="text-[11px] text-[#8e95a2] whitespace-pre-wrap leading-tight">{(error as any).stack}</pre>
            {/if}
          </div>
        </div>

        <!-- Action Controls -->
        <div class="flex items-center justify-between gap-3 pt-2 border-t border-white/[0.06] flex-wrap">
          <button
            type="button"
            class="px-4 py-2 rounded-[6px] bg-white/5 hover:bg-white/10 active:bg-white/15 border border-white/10 text-xs font-medium text-[#cbd5e1] hover:text-white transition flex items-center gap-2 cursor-pointer"
            onclick={() => copyError(error)}
          >
            <Copy size={15} />
            <span>{copied ? 'Скопировано' : 'Копировать'}</span>
          </button>

          <div class="flex items-center gap-2">
            <button
              type="button"
              class="px-4 py-2 rounded-[6px] bg-white/5 hover:bg-white/10 active:bg-white/15 border border-white/10 text-xs font-medium text-[#cbd5e1] hover:text-white transition flex items-center gap-2 cursor-pointer"
              onclick={reloadApp}
            >
              <Power size={15} />
              <span>Перезагрузить</span>
            </button>
            <button
              type="button"
              class="px-4 py-2 rounded-[6px] bg-white text-slate-950 hover:bg-white/90 text-xs font-semibold transition flex items-center gap-2 cursor-pointer"
              onclick={() => reset()}
            >
              <ArrowClockwise size={15} />
              <span>Повторить</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  {/snippet}
</svelte:boundary>
