<script lang="ts">
  import { onMount } from 'svelte';
  import { X, CaretLeft as ChevronLeft, CaretRight as ChevronRight } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';

  let {
    images = [] as string[],
    activeIndex = $bindable(-1),
    onClose = () => {}
  } = $props();

  let currentUrl = $derived(activeIndex >= 0 && activeIndex < images.length ? images[activeIndex] : '');

  function close() {
    sound.playBack();
    activeIndex = -1;
    onClose();
  }

  function prev() {
    if (images.length <= 1) return;
    sound.playMove();
    activeIndex = (activeIndex - 1 + images.length) % images.length;
  }

  function next() {
    if (images.length <= 1) return;
    sound.playMove();
    activeIndex = (activeIndex + 1) % images.length;
  }

  onMount(() => {
    const onPrev = (e: CustomEvent) => {
      if (!currentUrl) return;
      prev();
      e.preventDefault();
    };
    const onNext = (e: CustomEvent) => {
      if (!currentUrl) return;
      next();
      e.preventDefault();
    };
    const onModalClose = (e: Event) => {
      if (!currentUrl) return;
      close();
      e.preventDefault();
    };
    window.addEventListener('app:gallery-prev', onPrev as EventListener);
    window.addEventListener('app:gallery-next', onNext as EventListener);
    window.addEventListener('app:modal-close', onModalClose);
    return () => {
      window.removeEventListener('app:gallery-prev', onPrev as EventListener);
      window.removeEventListener('app:gallery-next', onNext as EventListener);
      window.removeEventListener('app:modal-close', onModalClose);
    };
  });
</script>

{#if currentUrl}
  <div
    data-surface="dark"
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-[#07080a]/95 flex flex-col items-center justify-center p-4 select-none"
    onclick={close}
    role="button"
    tabindex="-1"
    onkeydown={(e) => {
      if (e.key === 'Escape') close();
      else if (e.key === 'ArrowLeft') prev();
      else if (e.key === 'ArrowRight') next();
    }}
  >
    <button
      data-nav-item
      data-nav-row
      type="button"
      class="absolute top-6 right-6 w-10 h-10 rounded-[4px] bg-white/[0.10] hover:bg-white/[0.18] text-white cursor-pointer transition-colors z-20 flex items-center justify-center"
      onclick={(e) => {
        e.stopPropagation();
        close();
      }}
      title="Закрыть"
    >
      <X class="w-5 h-5" />
    </button>

    {#if images.length > 1}
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="absolute left-6 top-1/2 -translate-y-1/2 w-12 h-12 rounded-[4px] bg-white/[0.10] hover:bg-white/[0.18] text-white cursor-pointer transition-colors z-20 flex items-center justify-center"
        onclick={(e) => {
          e.stopPropagation();
          prev();
        }}
        title="Предыдущий"
      >
        <ChevronLeft class="w-6 h-6" />
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="absolute right-6 top-1/2 -translate-y-1/2 w-12 h-12 rounded-[4px] bg-white/[0.10] hover:bg-white/[0.18] text-white cursor-pointer transition-colors z-20 flex items-center justify-center"
        onclick={(e) => {
          e.stopPropagation();
          next();
        }}
        title="Следующий"
      >
        <ChevronRight class="w-6 h-6" />
      </button>
    {/if}

    <div
      class="bp-modal-panel max-w-6xl max-h-[85vh] rounded-[4px] overflow-hidden border border-white/10 bg-black"
      onclick={(e) => e.stopPropagation()}
      role="presentation"
    >
      <img src={currentUrl} alt="Скриншот" class="w-full h-full object-contain max-h-[85vh]" />
    </div>

    <div class="mt-4 text-xs font-mono text-subtle tabular-nums">
      {activeIndex + 1} / {images.length}
    </div>
  </div>
{/if}
