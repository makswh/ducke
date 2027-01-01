<script lang="ts">
  import { onMount } from 'svelte';
  import {
    X,
    Check,
    Disc,
    MagnifyingGlass as Search,
    ArrowsClockwise as RefreshCw,
    Link as Link2,
    LinkBreak as Unlink
  } from 'phosphor-svelte';
  import type { SteamCandidateItem } from '../../types/game';

  let {
    gameTitle,
    currentAppId,
    searchTerm = $bindable(''),
    directAppIdInput = $bindable(''),
    candidates,
    isSearching,
    isSaving,
    onSearch,
    onLinkAppId,
    onApplyDirectAppId,
    onUnlink,
    onClose
  }: {
    gameTitle: string;
    currentAppId: number;
    searchTerm: string;
    directAppIdInput: string;
    candidates: SteamCandidateItem[];
    isSearching: boolean;
    isSaving: boolean;
    onSearch: () => void;
    onLinkAppId: (appId: number) => void;
    onApplyDirectAppId: () => void;
    onUnlink: () => void;
    onClose: () => void;
  } = $props();

  let searchInputEl = $state<HTMLInputElement | null>(null);
  onMount(() => {
    searchInputEl?.focus();
  });
</script>

<div
  data-nav-zone="modal"
  class="fixed inset-0 z-[110] bg-black/75 flex items-center justify-center p-4 sm:p-8"
  onclick={(e) => {
    if (e.target === e.currentTarget) onClose();
  }}
  role="presentation"
>
  <div
    class="bg-panel border border-white/[0.12] rounded-none w-full max-w-[840px] sm:min-h-[600px] max-h-[88vh] overflow-hidden flex flex-col divide-y divide-white/[0.08] animate-fade-in"
    role="dialog"
    aria-modal="true"
  >
    <div class="px-6 py-4 flex items-center justify-between gap-4">
      <div class="space-y-0.5 min-w-0">
        <div class="flex items-center gap-2">
          <Link2 class="w-4 h-4 text-accent" />
          <h3 class="text-sm font-medium text-white">Привязка Steam</h3>
        </div>
        <p class="text-xs text-white/45 truncate max-w-xl">{gameTitle}</p>
      </div>

      <button
        data-nav-item
        class="text-white/45 hover:text-white w-8 h-8 flex items-center justify-center rounded-none hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
        onclick={onClose}
        aria-label="Закрыть"
      >
        <X class="w-5 h-5" />
      </button>
    </div>

    <div class="px-6 py-5 space-y-5 overflow-y-auto flex-1 flex flex-col">
      <div class="space-y-2">
        <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Поиск в Steam</span>
        <form
          onsubmit={(e) => {
            e.preventDefault();
            onSearch();
          }}
          class="flex items-stretch border border-white/[0.10]"
        >
          <div class="relative flex-1">
            <Search class="w-4 h-4 text-white/35 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              bind:this={searchInputEl}
              data-nav-item
              type="text"
              bind:value={searchTerm}
              placeholder="Название игры..."
              class="w-full bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-[13px] rounded-none pl-10 pr-4 py-2.5 focus:outline-none transition-colors duration-150"
            />
          </div>

          <button
            data-nav-item
            type="submit"
            disabled={isSearching}
            class="px-5 py-2.5 text-xs font-semibold uppercase tracking-wider bg-white text-canvas hover:bg-white/90 rounded-none cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
          >
            {#if isSearching}
              <RefreshCw class="w-3.5 h-3.5 animate-spin" />
              <span>Поиск...</span>
            {:else}
              <Search class="w-3.5 h-3.5" />
              <span>Искать</span>
            {/if}
          </button>
        </form>
      </div>

      <div class="space-y-2 flex-1 flex flex-col min-h-0">
        <div class="flex items-center justify-between text-[11px] font-medium uppercase tracking-wider text-white/40">
          <span>Совпадения</span>
          {#if candidates.length > 0}
            <span class="font-mono tabular-nums">{candidates.length}</span>
          {/if}
        </div>

        {#if isSearching}
          <div class="flex-1 min-h-[120px] flex items-center justify-center gap-2 text-xs text-white/45 border border-white/[0.08]">
            <RefreshCw class="w-4 h-4 animate-spin text-accent" />
            <span>Поиск...</span>
          </div>
        {:else if candidates.length === 0}
          <div class="flex-1 min-h-[120px] flex items-center justify-center text-xs text-white/40 border border-white/[0.08]">
            Ничего не найдено
          </div>
        {:else}
          <div class="flex-1 min-h-[240px] max-h-[380px] overflow-y-auto bg-canvas/50">
            {#each candidates as candidate}
              {@const isCurrent = currentAppId === candidate.appId}
              {@const matchPercent = Math.round(candidate.score * 100)}

              <div class="px-4 py-3 rounded-none {isCurrent ? 'bg-white/[0.07]' : 'hover:bg-white/[0.04]'} flex items-center justify-between gap-4 transition-colors duration-150">
                <div class="flex items-center gap-3.5 min-w-0">
                  {#if candidate.tinyImage}
                    <img src={candidate.tinyImage} alt="" class="w-[76px] h-[36px] object-cover rounded-none flex-shrink-0 bg-black" />
                  {:else}
                    <div class="w-[76px] h-[36px] rounded-none bg-white/[0.05] flex items-center justify-center flex-shrink-0">
                      <Disc class="w-4 h-4 text-white/35" />
                    </div>
                  {/if}

                  <div class="min-w-0 space-y-0.5">
                    <div class="flex items-center gap-2.5">
                      <span class="text-[13.5px] font-medium text-white truncate">{candidate.name}</span>
                      <span class="text-[11px] font-mono text-accent tabular-nums shrink-0">
                        {matchPercent}%
                      </span>
                    </div>
                    <span class="text-[11px] font-mono text-white/40 tabular-nums block">AppID: {candidate.appId}</span>
                  </div>
                </div>

                <button
                  data-nav-item
                  disabled={isSaving || isCurrent}
                  class="px-4 py-2 text-xs font-medium rounded-none cursor-pointer flex items-center gap-1.5 flex-shrink-0 transition-colors duration-150 disabled:opacity-50 {isCurrent ? 'bg-white/[0.08] text-white/55' : 'bg-white text-canvas hover:bg-white/90'}"
                  onclick={() => onLinkAppId(candidate.appId)}
                >
                  {#if isCurrent}
                    <Check class="w-3.5 h-3.5 text-accent" />
                    <span>Привязано</span>
                  {:else}
                    <Link2 class="w-3.5 h-3.5" />
                    <span>Выбрать</span>
                  {/if}
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </div>

      <div class="space-y-2">
        <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Steam AppID вручную</span>
        <div class="flex items-stretch border border-white/[0.10]">
          <input
            data-nav-item
            type="text"
            bind:value={directAppIdInput}
            placeholder="Например: 33230"
            class="flex-1 bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-[13px] font-mono rounded-none px-3.5 py-2.5 focus:outline-none transition-colors duration-150"
          />
          <button
            data-nav-item
            disabled={isSaving || !directAppIdInput.trim()}
            class="px-5 py-2.5 text-xs font-medium rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-white cursor-pointer disabled:opacity-40 transition-colors duration-150"
            onclick={onApplyDirectAppId}
          >
            Применить
          </button>
        </div>
      </div>
    </div>

    <div class="flex items-stretch justify-between text-xs">
      <div>
        {#if currentAppId && currentAppId !== 0}
          <button
            data-nav-item
            disabled={isSaving}
            class="h-11 px-6 rounded-none text-rose-400 hover:bg-rose-500/15 hover:text-rose-300 font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-50 transition-colors duration-150"
            onclick={onUnlink}
          >
            <Unlink class="w-3.5 h-3.5" />
            <span>Отвязать</span>
          </button>
        {/if}
      </div>

      <button
        data-nav-item
        class="h-11 px-6 rounded-none bg-transparent hover:bg-white/[0.08] text-white text-xs font-medium cursor-pointer transition-colors duration-150"
        onclick={onClose}
      >
        Закрыть
      </button>
    </div>
  </div>
</div>
