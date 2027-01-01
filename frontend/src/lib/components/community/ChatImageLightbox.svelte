<script lang="ts">
  import { X } from 'phosphor-svelte';

  let {
    url,
    onClose
  }: {
    url: string;
    onClose: () => void;
  } = $props();
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  data-surface="dark"
  class="fixed inset-0 z-50 bg-black/92 flex items-center justify-center p-6 animate-fade-in"
  onclick={onClose}
>
  <button
    type="button"
    onclick={onClose}
    aria-label="Закрыть просмотр"
    class="absolute top-5 right-5 p-2 rounded-none bg-white/[0.10] text-white/80 hover:text-white hover:bg-white/[0.18] transition-colors cursor-pointer"
  >
    <X size={20} />
  </button>
  <img src={url} alt="Просмотр" class="max-h-full max-w-full object-contain rounded-none" />
</div>
