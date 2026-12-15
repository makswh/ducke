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
  <div class="fixed bottom-10 right-6 z-40 pointer-events-none hidden md:flex items-center gap-3.5 px-4 py-2 rounded-[8px] bg-[#0d1117]/95 border border-white/10 text-[11px] font-mono text-[#8e95a2] shadow-2xl transition-all duration-300">
    
    <!-- Button A -->
    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white text-black flex items-center justify-center text-[10px] font-bold">A</span>
      <span class="text-[#e2e8f0]">
        {#if activeZone === 'detail'}
          Действие
        {:else if activeZone === 'modal'}
          Выбрать
        {:else}
          Открыть
        {/if}
      </span>
    </div>

    <!-- Button B -->
    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/15 text-white flex items-center justify-center text-[10px] font-bold">B</span>
      <span class="text-[#e2e8f0]">
        {#if activeZone === 'modal'}
          Закрыть
        {:else if activeZone === 'detail'}
          К списку
        {:else}
          Назад
        {/if}
      </span>
    </div>

    <!-- Button X -->
    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/15 text-white flex items-center justify-center text-[10px] font-bold">X</span>
      <span class="text-[#e2e8f0]">Поиск</span>
    </div>

    <!-- Button Y -->
    <div class="flex items-center gap-1.5">
      <span class="w-4 h-4 rounded-full bg-white/15 text-white flex items-center justify-center text-[10px] font-bold">Y</span>
      <span class="text-[#e2e8f0]">Фильтры</span>
    </div>

    <!-- Bumpers LB/RB -->
    <div class="flex items-center gap-1.5 border-l border-white/[0.08] pl-2.5">
      <span class="px-1.5 py-0.5 rounded-[4px] bg-white/[0.10] text-white text-[9px] font-bold">LB / RB</span>
      <span class="text-[#cbd5e1]">Вкладки</span>
    </div>

    <!-- Triggers LT/RT -->
    <div class="flex items-center gap-1.5 border-l border-white/[0.08] pl-2.5">
      <span class="px-1.5 py-0.5 rounded-[4px] bg-white/[0.10] text-white text-[9px] font-bold">LT / RT</span>
      <span class="text-[#cbd5e1]">Секции</span>
    </div>

  </div>
{/if}
