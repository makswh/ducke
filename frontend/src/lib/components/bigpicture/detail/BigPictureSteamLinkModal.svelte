<script lang="ts">
  import { X, MagnifyingGlass as Search, ArrowsClockwise as RefreshCw } from 'phosphor-svelte';
  import type { SteamCandidateItem } from '../../../types/game';

  let {
    isOpen = false,
    steamAppId = 0,
    searchTerm = $bindable(''),
    directAppIdInput = $bindable(''),
    candidates = [] as SteamCandidateItem[],
    isSearching = false,
    isSaving = false,
    onClose = (() => {}) as () => void,
    onSearch = (() => {}) as () => void,
    onLinkAppId = (() => {}) as (appId: number) => void,
    onApplyDirectAppId = (() => {}) as () => void,
    onUnlink = (() => {}) as () => void
  }: {
    isOpen?: boolean;
    steamAppId?: number;
    searchTerm?: string;
    directAppIdInput?: string;
    candidates?: SteamCandidateItem[];
    isSearching?: boolean;
    isSaving?: boolean;
    onClose?: () => void;
    onSearch?: () => void;
    onLinkAppId?: (appId: number) => void;
    onApplyDirectAppId?: () => void;
    onUnlink?: () => void;
  } = $props();
</script>

{#if isOpen}
  <div data-nav-zone="modal" class="fixed inset-0 z-50 bg-black/85 backdrop-blur-md bp-modal-backdrop-3d flex items-center justify-center p-6">
    <div class="bp-modal-content-3d w-full max-w-2xl bg-[#0d1117] border border-white/10 rounded-[20px] p-6 space-y-5 shadow-2xl max-h-[85vh] flex flex-col">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="text-base font-bold text-white">Привязка данных Steam</h2>
          <p class="text-xs text-[#8e95a2] mt-0.5">Выберите игру из Steam или введите AppID вручную</p>
        </div>
        <button
          data-nav-item
          type="button"
          class="p-2 rounded-[8px] text-[#8e95a2] hover:text-white hover:bg-white/10 cursor-pointer"
          onclick={onClose}
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <div class="flex items-center gap-2">
        <input
          data-nav-item
          type="text"
          bind:value={searchTerm}
          placeholder="Поиск в базе Steam..."
          class="flex-1 bg-[#11141c] text-white text-xs rounded px-4 py-3 border border-white/[0.08] focus:border-sky-400 focus:outline-none"
          onkeydown={(e) => {
            if (e.key === 'Enter') onSearch();
          }}
        />
        <button
          data-nav-item
          type="button"
          disabled={isSearching}
          class="px-5 py-3 rounded bg-white/10 hover:bg-white/20 text-xs font-bold text-white flex items-center gap-2 cursor-pointer disabled:opacity-50"
          onclick={onSearch}
        >
          {#if isSearching}
            <RefreshCw class="w-3.5 h-3.5 animate-spin" />
          {:else}
            <Search class="w-3.5 h-3.5" />
          {/if}
          <span>Поиск</span>
        </button>
      </div>

      <div class="flex-1 overflow-y-auto divide-y divide-white/[0.06] max-h-64 pr-1">
        {#if isSearching}
          <div class="py-8 text-center text-xs text-[#8e95a2]">Поиск вариантов в Steam...</div>
        {:else if candidates.length === 0}
          <div class="py-8 text-center text-xs text-[#8e95a2]">Совпадений не найдено</div>
        {:else}
          {#each candidates as cand (cand.appId)}
            <button
              data-nav-item
              type="button"
              disabled={isSaving}
              class="w-full flex items-center justify-between px-3 py-3 rounded-[8px] hover:bg-white/[0.06] text-left cursor-pointer transition-colors"
              onclick={() => onLinkAppId(cand.appId)}
            >
              <div class="flex items-center gap-3 min-w-0">
                {#if cand.tinyImage}
                  <img src={cand.tinyImage} alt="" class="w-16 h-8 object-cover rounded-sm flex-shrink-0" />
                {/if}
                <div class="min-w-0">
                  <div class="text-xs font-bold text-white truncate">{cand.name}</div>
                  <div class="text-[10px] text-[#8e95a2] font-mono">AppID: {cand.appId}</div>
                </div>
              </div>
              <span class="text-xs font-bold text-sky-400 flex-shrink-0">Выбрать [A]</span>
            </button>
          {/each}
        {/if}
      </div>

      <div class="pt-4 border-t border-white/[0.06] flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-2">
          <input
            data-nav-item
            type="text"
            bind:value={directAppIdInput}
            placeholder="Точный AppID"
            class="w-32 bg-[#11141c] text-white text-xs font-mono rounded px-3 py-2 border border-white/[0.08] focus:border-sky-400 focus:outline-none"
          />
          <button
            data-nav-item
            type="button"
            disabled={isSaving}
            class="px-4 py-2 rounded bg-white/10 hover:bg-white/20 text-xs font-semibold text-white cursor-pointer"
            onclick={onApplyDirectAppId}
          >
            Применить
          </button>
        </div>

        <div class="flex items-center gap-4">
          {#if steamAppId > 0}
            <button
              data-nav-item
              type="button"
              disabled={isSaving}
              class="text-xs text-rose-400 hover:underline cursor-pointer"
              onclick={onUnlink}
            >
              Отвязать метаданные
            </button>
          {/if}
          <span class="text-xs text-[#8e95a2]"><strong>B</strong> Назад</span>
        </div>
      </div>
    </div>
  </div>
{/if}
