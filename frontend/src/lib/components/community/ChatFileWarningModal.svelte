<script lang="ts">
  import { Warning } from 'phosphor-svelte';
  import { formatBytes } from '../../utils/communityFormat';
  import type { ChatFileAttachment } from '../../types/community';

  let {
    att,
    reason = '',
    onCancel,
    onConfirm
  }: {
    att: ChatFileAttachment;
    reason?: string;
    onCancel: () => void;
    onConfirm: (fileId: string) => void;
  } = $props();
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4 animate-fade-in"
  onclick={(event) => {
    if (event.target === event.currentTarget) onCancel();
  }}
>
  <div
    class="w-full max-w-[420px] rounded-none bg-elevated p-5 space-y-4"
    role="dialog"
    aria-modal="true"
    aria-label="Проверка файла"
  >
    <div class="space-y-1.5 min-w-0">
      <div class="flex items-center gap-2">
        <Warning size={16} weight="bold" class="text-amber-400 flex-shrink-0" />
        <h3 class="text-[14.5px] font-semibold text-white">Проверьте файл перед скачиванием</h3>
      </div>
      <p class="text-[12px] text-white/55 leading-relaxed">
        {reason || 'Этот тип файла может представлять риск при открытии или запуске.'}
      </p>
    </div>

    <div class="border-y border-white/[0.06] py-2.5 space-y-1.5 text-[11.5px]">
      <div class="flex justify-between gap-3">
        <span class="text-white/45 flex-shrink-0">Файл</span>
        <span class="text-white font-medium truncate" title={att.name}>{att.name}</span>
      </div>
      <div class="flex justify-between gap-3">
        <span class="text-white/45 flex-shrink-0">Размер</span>
        <span class="text-white/85 font-mono tabular-nums">{formatBytes(att.size)}</span>
      </div>
      {#if att.fileBlake3}
        <div class="flex justify-between gap-3">
          <span class="text-white/45 flex-shrink-0">BLAKE3</span>
          <span class="text-white/70 font-mono text-[10.5px] truncate" title={att.fileBlake3}>{att.fileBlake3.slice(0, 20)}…</span>
        </div>
      {/if}
    </div>

    <p class="text-[11px] text-white/45 leading-relaxed">
      Файл сохраняется с меткой безопасности Windows и не запускается автоматически.
    </p>

    <div class="flex items-center justify-end gap-2 pt-1">
      <button
        type="button"
        onclick={onCancel}
        class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white/80 hover:text-white transition-colors cursor-pointer"
      >
        Отмена
      </button>
      <button
        type="button"
        onclick={() => onConfirm(att.fileId)}
        class="h-8 px-3.5 rounded-none bg-white text-canvas hover:bg-white/90 text-xs font-medium transition-colors cursor-pointer"
      >
        Скачать
      </button>
    </div>
  </div>
</div>
