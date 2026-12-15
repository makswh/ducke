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
  <div
    class="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4 sm:p-6 select-none animate-fade-in"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
    role="presentation"
  >
    <div
      class="w-full max-w-xl bg-[#07080a]/85 backdrop-blur-2xl rounded-[12px] overflow-hidden flex flex-col text-white/85"
      role="dialog"
      aria-modal="true"
    >
      <!-- Modal Header -->
      <div class="px-6 pt-5 pb-4 flex items-center justify-between">
        <div class="flex items-center gap-2">
          <Command size={15} weight="regular" class="text-[#66c0f4]" />
          <h2 class="text-xs font-medium uppercase tracking-wider text-white/90">Управление и клавиши</h2>
        </div>
        <button
          type="button"
          class="w-7 h-7 rounded-[6px] flex items-center justify-center text-white/45 hover:text-white hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
          onclick={onClose}
          aria-label="Закрыть"
        >
          <X size={15} />
        </button>
      </div>

      <!-- Modal Body -->
      <div class="px-6 py-2 space-y-6 max-h-[75vh] overflow-y-auto font-sans text-xs">
        <!-- Section 1: Keyboard -->
        <div class="space-y-2">
          <div class="text-[11px] font-medium uppercase tracking-wider text-white/40">
            Клавиатура
          </div>

          <div class="space-y-1">
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Режим Big Picture</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">F11</kbd>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Обновить каталог</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">F5</kbd>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Настройки</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">Ctrl + ,</kbd>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Поиск</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">Ctrl + F</kbd>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Назад / Закрыть</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">Esc</kbd>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Выход</span>
              <kbd class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">Alt + F4</kbd>
            </div>
          </div>
        </div>

        <!-- Section 2: Gamepad -->
        <div class="space-y-2">
          <div class="flex items-center gap-2 text-[11px] font-medium uppercase tracking-wider text-white/40">
            <GameController size={14} class="text-[#66c0f4]" />
            <span>Геймпад</span>
          </div>

          <div class="space-y-1">
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Выбрать / Открыть</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white text-[#07080a] font-semibold text-[11px]">A</span>
                <span class="text-white/35 text-[11px]">(✕)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Назад / Отмена</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.09] text-white/90 font-semibold text-[11px]">B</span>
                <span class="text-white/35 text-[11px]">(○)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Опции / Поиск</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.09] text-white/90 font-semibold text-[11px]">X</span>
                <span class="text-white/35 text-[11px]">(□)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Избранное / Фильтры</span>
              <div class="flex items-center gap-1.5 font-mono">
                <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.09] text-white/90 font-semibold text-[11px]">Y</span>
                <span class="text-white/35 text-[11px]">(△)</span>
              </div>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Вкладки</span>
              <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">LB / RB</span>
            </div>
            <div class="flex items-center justify-between py-1.5">
              <span class="text-white/75">Секции</span>
              <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.07] font-mono text-white/90 text-[11px]">LT / RT</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Modal Footer -->
      <div class="px-6 py-4 flex items-center justify-end">
        <button
          type="button"
          class="px-4 py-1.5 rounded-[6px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-medium cursor-pointer transition-colors duration-150"
          onclick={onClose}
        >
          Закрыть
        </button>
      </div>
    </div>
  </div>
{/if}
