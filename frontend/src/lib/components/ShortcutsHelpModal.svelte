<script lang="ts">
  import { onMount } from 'svelte';
  import { X, GameController, Command } from 'phosphor-svelte';

  let { isOpen = false, onClose = () => {} }: { isOpen?: boolean; onClose?: () => void } = $props();

  function handleKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape' && isOpen) {
      onClose();
      e.stopPropagation();
    }
  }

  onMount(() => {
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
    };
  });
</script>

{#if isOpen}
  <!-- Backdrop -->
  <div
    class="fixed inset-0 z-50 bg-black/80 backdrop-blur-sm flex items-center justify-center p-4 select-none animate-fade-in"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
    role="presentation"
  >
    <div
      class="w-full max-w-lg bg-[#0d1117] border border-white/10 rounded-[10px] shadow-2xl overflow-hidden flex flex-col text-slate-200"
      role="dialog"
      aria-modal="true"
    >
      <!-- Modal Header -->
      <div class="px-6 py-4 border-b border-white/[0.06] flex items-center justify-between">
        <div class="flex items-center gap-2">
          <Command size={16} weight="bold" class="text-sky-400" />
          <h2 class="text-xs font-semibold uppercase tracking-wider text-white">Управление и клавиши</h2>
        </div>
        <button
          type="button"
          class="w-7 h-7 rounded-[6px] flex items-center justify-center text-[#8e95a2] hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
          onclick={onClose}
          aria-label="Закрыть"
        >
          <X size={15} />
        </button>
      </div>

      <!-- Modal Body -->
      <div class="px-6 py-5 space-y-6 max-h-[75vh] overflow-y-auto font-sans text-xs">
        <!-- Section 1: Keyboard -->
        <div class="space-y-1">
          <div class="text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2] pb-1.5 border-b border-white/[0.06]">
            Клавиатура
          </div>

          <div class="divide-y divide-white/[0.06]">
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Режим Big Picture</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">F11</kbd>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Обновить каталог</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">F5</kbd>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Настройки</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">Ctrl + ,</kbd>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Поиск</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">Ctrl + F</kbd>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Назад / Закрыть</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">Esc</kbd>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Выход</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">Alt + F4</kbd>
            </div>
          </div>
        </div>

        <!-- Section 2: Gamepad -->
        <div class="space-y-1">
          <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2] pb-1.5 border-b border-white/[0.06]">
            <GameController size={14} class="text-sky-400" />
            <span>Геймпад</span>
          </div>

          <div class="divide-y divide-white/[0.06]">
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Выбрать / Открыть</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white text-black font-bold text-[11px]">A</span>
                <span class="text-[#64748b] text-[11px]">(✕)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Назад / Отмена</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.12] text-white font-bold text-[11px]">B</span>
                <span class="text-[#64748b] text-[11px]">(○)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Опции / Поиск</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.12] text-white font-bold text-[11px]">X</span>
                <span class="text-[#64748b] text-[11px]">(□)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Избранное / Фильтры</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.12] text-white font-bold text-[11px]">Y</span>
                <span class="text-[#64748b] text-[11px]">(△)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Вкладки</span>
              <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">LB / RB</span>
            </div>
            <div class="flex items-center justify-between py-2">
              <span class="text-[#cbd5e1]">Секции</span>
              <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.08] font-mono text-white text-[11px] font-semibold">LT / RT</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Modal Footer -->
      <div class="px-6 py-3.5 border-t border-white/[0.06] flex items-center justify-end">
        <button
          type="button"
          class="px-4 py-1.5 rounded-[6px] bg-white/10 hover:bg-white/15 text-white text-xs font-medium border border-white/10 cursor-pointer transition-colors"
          onclick={onClose}
        >
          Закрыть
        </button>
      </div>
    </div>
  </div>
{/if}
