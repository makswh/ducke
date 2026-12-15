<script lang="ts">
  import { onMount } from 'svelte';
  import { Magnet, ArrowClockwise, Plus, Trash, Folder, X } from 'phosphor-svelte';
  import { sound } from '../navigation/audio';
  import * as AppAPI from '../../../wailsjs/go/main/App';

  interface TorrentSourceItem {
    id: string;
    name: string;
    url: string;
    enabled: boolean;
    itemCount: number;
    lastSynced: number;
  }

  let {
    torrentSources = [] as TorrentSourceItem[],
    onSourcesChanged = (sources: TorrentSourceItem[]) => {},
    isBigPicture = false
  } = $props();

  let newTorrentUrl = $state<string>('');
  let isAddingSource = $state<boolean>(false);
  let isSyncingTorrents = $state<boolean>(false);
  let torrentMessage = $state<{ type: 'success' | 'error'; text: string } | null>(null);

  async function refreshSettingsList() {
    try {
      const sources = await AppAPI.GetTorrentSources();
      if (Array.isArray(sources)) {
        onSourcesChanged(sources);
        return;
      }
      const updated = await AppAPI.GetSettings();
      if (updated && Array.isArray(updated.torrentSources)) {
        onSourcesChanged(updated.torrentSources);
      }
    } catch (e) {
      console.error('[TorrentSourcesManager] Failed to fetch settings:', e);
    }
  }

  onMount(async () => {
    await refreshSettingsList();
  });

  async function handleAddTorrentSource(urlToAdd?: string) {
    const targetUrl = (urlToAdd || newTorrentUrl).trim();
    if (!targetUrl) return;
    sound.playSelect();
    isAddingSource = true;
    torrentMessage = null;
    try {
      const src = await AppAPI.AddTorrentSource(targetUrl);
      newTorrentUrl = '';
      torrentMessage = { type: 'success', text: `Источник "${src.name}" успешно добавлен (${src.itemCount} игр)` };
      setTimeout(() => { torrentMessage = null; }, 5000);
      await refreshSettingsList();
    } catch (e: any) {
      torrentMessage = { type: 'error', text: `Ошибка добавления источника: ${e?.message || e}` };
    } finally {
      isAddingSource = false;
    }
  }

  async function handleImportFromFile() {
    sound.playSelect();
    isAddingSource = true;
    torrentMessage = null;
    try {
      const src = await AppAPI.ImportTorrentSourceFile();
      if (src && src.name) {
        torrentMessage = { type: 'success', text: `Источник "${src.name}" успешно добавлен (${src.itemCount} игр)` };
        setTimeout(() => { torrentMessage = null; }, 5000);
        await refreshSettingsList();
      }
    } catch (e: any) {
      if (e && !e.toString().includes('cancelled') && !e.toString().includes('closed')) {
        torrentMessage = { type: 'error', text: `Ошибка импорта: ${e?.message || e}` };
      }
    } finally {
      isAddingSource = false;
    }
  }

  async function handleToggleTorrentSource(id: string, currentEnabled: boolean) {
    sound.playSelect();
    try {
      await AppAPI.ToggleTorrentSource(id, !currentEnabled);
      await refreshSettingsList();
    } catch (e: any) {
      console.error('[TorrentSourcesManager] Failed to toggle source:', e);
    }
  }

  async function handleRemoveTorrentSource(id: string) {
    sound.playSelect();
    try {
      await AppAPI.RemoveTorrentSource(id);
      await refreshSettingsList();
    } catch (e: any) {
      console.error('[TorrentSourcesManager] Failed to remove source:', e);
    }
  }

  async function handleSyncAllTorrents() {
    if (isSyncingTorrents) return;
    sound.playSelect();
    isSyncingTorrents = true;
    torrentMessage = null;
    try {
      await AppAPI.SyncTorrentSources();
      torrentMessage = { type: 'success', text: 'Все активные источники торрентов синхронизированы' };
      setTimeout(() => { torrentMessage = null; }, 4000);
      await refreshSettingsList();
    } catch (e: any) {
      torrentMessage = { type: 'error', text: `Ошибка синхронизации: ${e?.message || e}` };
    } finally {
      isSyncingTorrents = false;
    }
  }
</script>

<div class="space-y-6">
  <!-- Top Bar -->
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-white/[0.06] pb-3.5">
    <div>
      <h2 class="{isBigPicture ? 'text-lg' : 'text-xs'} font-bold uppercase tracking-wider text-[#cbd5e1] flex items-center gap-2">
        <Magnet size={isBigPicture ? 18 : 15} weight="regular" class="text-sky-400" />
        <span>Источники торрентов</span>
      </h2>
      <p class="{isBigPicture ? 'text-xs' : 'text-[11px]'} text-[#64748b] mt-0.5">
        JSON-каталоги (Hydra / BitTorrent / DDL)
      </p>
    </div>

    <button
      data-nav-item
      disabled={isSyncingTorrents || (torrentSources || []).length === 0}
      class="px-3.5 py-1.5 rounded-[6px] bg-white/10 hover:bg-white/15 active:bg-white/20 text-xs font-medium text-white border border-white/10 cursor-pointer flex items-center gap-2 disabled:opacity-40 transition-colors self-start sm:self-auto"
      onclick={handleSyncAllTorrents}
    >
      <ArrowClockwise size={14} weight="regular" class={isSyncingTorrents ? 'animate-spin text-sky-400' : ''} />
      <span>{isSyncingTorrents ? 'Синхронизация...' : 'Обновить всё'}</span>
    </button>
  </div>

  <!-- Message Banner -->
  {#if torrentMessage}
    <div class="py-2 px-3 rounded-[6px] border text-xs flex items-center justify-between {torrentMessage.type === 'success' ? 'bg-emerald-500/[0.08] border-emerald-500/25 text-emerald-300' : 'bg-rose-500/[0.08] border-rose-500/25 text-rose-300'}">
      <span>{torrentMessage.text}</span>
      <button onclick={() => (torrentMessage = null)} class="opacity-60 hover:opacity-100 p-0.5 cursor-pointer">
        <X size={14} weight="regular" />
      </button>
    </div>
  {/if}

  <!-- Add Source Section -->
  <div class="space-y-3 pb-5 border-b border-white/[0.06]">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <div>
        <span class="text-xs text-[#cbd5e1] block font-semibold">Добавить источник</span>
        <span class="text-[11px] text-[#64748b]">
          Ссылка на JSON или локальный файл
        </span>
      </div>

      <button
        data-nav-item
        type="button"
        disabled={isAddingSource}
        class="px-3.5 py-1.5 rounded-[6px] bg-white/5 hover:bg-white/10 text-xs text-[#cbd5e1] hover:text-white border border-white/10 transition-colors cursor-pointer flex items-center gap-1.5 font-medium self-start sm:self-auto disabled:opacity-50"
        onclick={handleImportFromFile}
      >
        <Folder size={14} weight="regular" />
        <span>Выбрать файл</span>
      </button>
    </div>

    <div class="flex items-center gap-2">
      <input
        data-nav-item
        type="text"
        disabled={isAddingSource}
        bind:value={newTorrentUrl}
        placeholder="https://.../source.json"
        class="flex-1 bg-[#0d1117] border border-white/10 px-3.5 py-2 text-xs font-mono text-white rounded-[6px] placeholder:text-[#64748b] focus:outline-none focus:border-white/25 disabled:opacity-50"
        onkeydown={(e) => {
          if (e.key === 'Enter' && newTorrentUrl.trim() && !isAddingSource) handleAddTorrentSource();
        }}
      />
      <button
        data-nav-item
        disabled={isAddingSource || !newTorrentUrl.trim()}
        class="px-4 py-2 rounded-[6px] bg-sky-500/20 hover:bg-sky-500/30 active:bg-sky-500/40 disabled:opacity-40 text-sky-300 border border-sky-500/30 text-xs font-medium cursor-pointer flex items-center gap-1.5 transition-colors"
        onclick={() => handleAddTorrentSource()}
      >
        {#if isAddingSource}
          <ArrowClockwise size={14} weight="regular" class="animate-spin text-sky-300" />
          <span>Загрузка...</span>
        {:else}
          <Plus size={14} weight="regular" />
          <span>Добавить</span>
        {/if}
      </button>
    </div>
  </div>

  <!-- Connected Sources List -->
  <div class="space-y-2">
    <div class="flex items-center justify-between pb-1">
      <span class="text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2]">
        Подключено ({(torrentSources || []).length})
      </span>
    </div>

    {#if (torrentSources || []).length === 0}
      <div class="py-8 border-t border-b border-white/[0.06] text-center text-[#64748b] space-y-1">
        <p class="text-xs text-[#cbd5e1]">Источники не подключены</p>
        <p class="text-[11px] text-[#64748b] max-w-md mx-auto">
          Укажите URL или импортируйте JSON-каталог.
        </p>
      </div>
    {:else}
      <div class="divide-y divide-white/[0.06] border-t border-b border-white/[0.06]">
        {#each (torrentSources || []) as src (src.id)}
          <div class="flex items-center justify-between py-3 transition-colors">
            <div class="space-y-1 min-w-0 pr-4">
              <div class="flex items-center gap-2.5 flex-wrap">
                <span class="w-2 h-2 rounded-full shrink-0 {src.enabled ? 'bg-emerald-400' : 'bg-white/20'}"></span>
                <span class="{isBigPicture ? 'text-sm' : 'text-xs'} font-semibold text-white truncate">{src.name}</span>
                <span class="text-[11px] font-mono text-[#8e95a2] tabular-nums">
                  {src.itemCount || 0}
                </span>
              </div>
              <div class="flex items-center gap-2 text-[11px] font-mono text-[#64748b] pl-4">
                <span class="truncate max-w-md">{src.url}</span>
                <span>·</span>
                <span class="tabular-nums">{src.lastSynced ? new Date(src.lastSynced > 1e11 ? src.lastSynced : src.lastSynced * 1000).toLocaleString() : '—'}</span>
              </div>
            </div>

            <div class="flex items-center gap-3 flex-shrink-0">
              <button
                data-nav-item
                type="button"
                aria-label={src.enabled ? "Отключить" : "Включить"}
                class="w-11 h-6 rounded-full transition-colors cursor-pointer relative {src.enabled ? 'bg-sky-500' : 'bg-white/10'}"
                onclick={() => handleToggleTorrentSource(src.id, src.enabled)}
              >
                <span class="w-4 h-4 rounded-full bg-white transition-transform absolute top-1 {src.enabled ? 'left-6' : 'left-1'}"></span>
              </button>

              <button
                data-nav-item
                type="button"
                class="p-1.5 rounded-[6px] text-[#8e95a2] hover:text-rose-400 hover:bg-white/5 transition-colors cursor-pointer"
                onclick={() => handleRemoveTorrentSource(src.id)}
                title="Удалить"
              >
                <Trash size={15} weight="regular" />
              </button>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>
