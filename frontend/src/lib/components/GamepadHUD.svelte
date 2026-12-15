<script lang="ts">
  import { onMount } from 'svelte';
  import { gamepad, type NavZone } from '../navigation/gamepad';

  let { isVisible = true } = $props();

  let activeZone = $state<NavZone>('list');

  onMount(() => {
    gamepad.onZoneChange = (zone) => {
      activeZone = zone;
    };
  });
</script>

{#if isVisible}
  <div class="fixed bottom-9 right-5 z-40 pointer-events-none hidden md:flex items-center gap-4 px-3.5 py-1.5 rounded-[8px] bg-[#141821]/95 text-[11px] font-mono text-white/55 transition-opacity duration-150">
    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white text-[#07080a] flex items-center justify-center text-[10px] font-bold">A</span>
      <span class="text-white/85">
        {#if activeZone === 'detail'}
          Действие
        {:else if activeZone === 'modal'}
          Выбрать
        {:else}
          Открыть
        {/if}
      </span>
    </div>

    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/[0.12] text-white flex items-center justify-center text-[10px] font-bold">B</span>
      <span class="text-white/85">
        {#if activeZone === 'modal'}
          Закрыть
        {:else if activeZone === 'detail'}
          К списку
        {:else}
          Назад
        {/if}
      </span>
    </div>

    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/[0.12] text-white flex items-center justify-center text-[10px] font-bold">X</span>
      <span class="text-white/85">Поиск</span>
    </div>

    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/[0.12] text-white flex items-center justify-center text-[10px] font-bold">Y</span>
      <span class="text-white/85">Фильтры</span>
    </div>

    <div class="flex items-center gap-1.5 pl-1">
      <span class="px-1.5 py-0.5 rounded-[4px] bg-white/[0.08] text-white/90 text-[9.5px] font-semibold">LB / RB</span>
      <span class="text-white/65">Вкладки</span>
    </div>

    <div class="flex items-center gap-1.5">
      <span class="px-1.5 py-0.5 rounded-[4px] bg-white/[0.08] text-white/90 text-[9.5px] font-semibold">LT / RT</span>
      <span class="text-white/65">Секции</span>
    </div>
  </div>
{/if}
