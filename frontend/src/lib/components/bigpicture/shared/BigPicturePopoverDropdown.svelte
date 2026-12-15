<script module lang="ts">
  export interface PopoverOption {
    id: string;
    label: string;
  }
</script>

<script lang="ts">
  import { Check, CaretDown as ChevronDown } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { gamepad } from '../../../navigation/gamepad';
  import type { Snippet } from 'svelte';

  let {
    label = '',
    options = [] as PopoverOption[],
    selectedId = $bindable(''),
    isOpen = $bindable(false),
    highlighted = false,
    title = '',
    ariaLabel = 'Закрыть меню',
    icon = undefined as Snippet | undefined,
    onOpen = (() => {}) as () => void,
    onSelect = (() => {}) as (id: string) => void
  }: {
    label?: string;
    options?: PopoverOption[];
    selectedId?: string;
    isOpen?: boolean;
    highlighted?: boolean;
    title?: string;
    ariaLabel?: string;
    icon?: Snippet;
    onOpen?: () => void;
    onSelect?: (id: string) => void;
  } = $props();

  export function close() {
    if (!isOpen) return;
    isOpen = false;
    sound.playBack();
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
    setTimeout(() => gamepad.retryFocusZone('grid'), 40);
  }

  export function toggle() {
    if (isOpen) {
      close();
    } else {
      onOpen();
      isOpen = true;
      sound.playFocus();
      window.dispatchEvent(new CustomEvent('app:modal-opened'));
      setTimeout(() => gamepad.retryFocusZone('modal'), 40);
    }
  }
</script>

<div class="relative">
  <button
    data-nav-item
    type="button"
    class="h-9 px-3.5 rounded-[10px] flex items-center gap-2 text-xs font-semibold cursor-pointer transition-colors {highlighted
      ? 'bg-white/[0.12] text-white'
      : 'bg-white/[0.05] hover:bg-white/[0.09] text-[#cbd5e1] hover:text-white'}"
    onclick={toggle}
    {title}
  >
    {#if icon}
      {@render icon()}
    {/if}
    <span>{label}</span>
    <ChevronDown class="w-3.5 h-3.5 transition-transform duration-200 {isOpen ? 'rotate-180' : ''}" />
  </button>

  {#if isOpen}
    <button
      type="button"
      aria-label={ariaLabel}
      class="fixed inset-0 z-40 bg-black/40 cursor-default border-none p-0 m-0 w-full h-full"
      onclick={close}
    ></button>

    <div
      data-nav-zone="modal"
      class="absolute right-0 top-full mt-2 z-50 w-56 rounded-[14px] bg-[#0d1117] border border-white/10 shadow-2xl p-1.5 space-y-0.5 bp-popover-3d"
    >
      {#each options as opt (opt.id)}
        <button
          data-nav-item
          type="button"
          class="w-full text-left flex items-center justify-between px-3 py-2 rounded-[10px] text-xs transition-colors cursor-pointer {selectedId === opt.id
            ? 'bg-white/15 text-white font-bold'
            : 'text-[#8e95a2] hover:bg-white/[0.06] hover:text-white'}"
          onclick={() => {
            sound.playSelect();
            selectedId = opt.id;
            onSelect(opt.id);
            close();
          }}
        >
          <span>{opt.label}</span>
          {#if selectedId === opt.id}
            <Check class="w-3.5 h-3.5 text-sky-400" />
          {/if}
        </button>
      {/each}
    </div>
  {/if}
</div>
