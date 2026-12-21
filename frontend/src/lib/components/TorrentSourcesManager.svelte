<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { Magnet, ArrowClockwise, Plus, Trash, Folder, X } from 'phosphor-svelte';
  import { sound } from '../navigation/audio';
  import * as AppAPI from '../../../wailsjs/go/main/App';
  import { EventsOn } from '../../../wailsjs/runtime/runtime';
  import ScraperAddonsManager from './ScraperAddonsManager.svelte';

  interface TorrentSourceItem {
    id: string;
    name: string;
    url: string;
    enabled: boolean;
    itemCount: number;
    lastSynced: number;
    lastStatus?: string;
    lastError?: string;
    managedByAddon?: string;
    addonSourceId?: string;
  }

  interface SyncProgressEvent {
    sourceId: string;
    sourceName: string;
    stage: 'fetching' | 'parsing' | 'pruning' | 'done' | 'not_modified' | 'error';
    processed: number;
    added: number;
    updated: number;
    removed: number;
    error?: string;
    doneCount: number;
    totalCount: number;
  }

  let {
    torrentSources = [] as TorrentSourceItem[],
    onSourcesChanged = (sources: TorrentSourceItem[]) => {},
    isBigPicture = false
  } = $props();

  let activeSubView = $state<'catalogs' | 'addons'>('catalogs');
  let newTorrentUrl = $state<string>('');
  let isAddingSource = $state<boolean>(false);
  let isSyncingTorrents = $state<boolean>(false);
  let isForceSyncing = $state<boolean>(false);
  let syncingSourceId = $state<string | null>(null);
  let syncProgressById = $state<Record<string, SyncProgressEvent>>({});
  let torrentMessage = $state<{ type: 'success' | 'error'; text: string } | null>(null);
  let unsubProgress: (() => void) | null = null;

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

  function formatSyncStage(p: SyncProgressEvent): string {
    switch (p.stage) {
      case 'fetching':
        return 'Загрузка…';
      case 'parsing':
        return p.processed > 0 ? `Обработка: ${p.processed.toLocaleString()}` : 'Обработка…';
      case 'pruning':
        return 'Очистка устаревших…';
      case 'not_modified':
        return 'Актуально';
      case 'error':
        return p.error || 'Ошибка';
      case 'done':
        return `Готово (+${p.added}/~${p.updated}/−${p.removed})`;
      default:
        return '';
    }
  }

  function isSourceActive(srcId: string): boolean {
    if (syncingSourceId === srcId) return true;
    const p = syncProgressById[srcId];
    return !!p && (p.stage === 'fetching' || p.stage === 'parsing' || p.stage === 'pruning');
  }

  onMount(async () => {
    unsubProgress = EventsOn('torrents:sync-progress', (ev: SyncProgressEvent) => {
      if (!ev || !ev.sourceId) return;
      syncProgressById = { ...syncProgressById, [ev.sourceId]: ev };
    });
    await refreshSettingsList();
  });

  onDestroy(() => {
    if (unsubProgress) {
      unsubProgress();
      unsubProgress = null;
    }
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
      torrentMessage = { type: 'success', text: `Источник "${src.name}" добавлен (${src.itemCount} записей)` };
      setTimeout(() => { torrentMessage = null; }, 5000);
      await refreshSettingsList();
    } catch (e: any) {
      torrentMessage = { type: 'error', text: `Ошибка добавления: ${e?.message || e}` };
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
        torrentMessage = { type: 'success', text: `Источник "${src.name}" добавлен (${src.itemCount} записей)` };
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
      const next = { ...syncProgressById };
      delete next[id];
      syncProgressById = next;
      await refreshSettingsList();
    } catch (e: any) {
      console.error('[TorrentSourcesManager] Failed to remove source:', e);
    }
  }

  async function handleSyncSingleSource(id: string) {
    if (isSyncingTorrents || syncingSourceId) return;
    sound.playSelect();
    syncingSourceId = id;
    torrentMessage = null;
    try {
      const item = await AppAPI.SyncTorrentSource(id, true);
      if (item) {
        const text = item.status === 'not_modified'
          ? `"${item.sourceName}": без изменений`
          : `"${item.sourceName}": +${item.added} / ~${item.updated} / −${item.removed}`;
        torrentMessage = { type: 'success', text };
        setTimeout(() => { torrentMessage = null; }, 5000);
      }
      await refreshSettingsList();
    } catch (e: any) {
      torrentMessage = { type: 'error', text: `Ошибка обновления: ${e?.message || e}` };
      await refreshSettingsList();
    } finally {
      syncingSourceId = null;
    }
  }

  async function handleSyncAllTorrents(force: boolean = false) {
    if (isSyncingTorrents || syncingSourceId) return;
    sound.playSelect();
    isSyncingTorrents = true;
    isForceSyncing = force;
    syncProgressById = {};
    torrentMessage = null;
    try {
      const report = await AppAPI.SyncTorrentSourcesDetailed(force);
      if (report && Array.isArray(report.items)) {
        const added = report.items.reduce((acc, it) => acc + (it.added || 0), 0);
        const updated = report.items.reduce((acc, it) => acc + (it.updated || 0), 0);
        const removed = report.items.reduce((acc, it) => acc + (it.removed || 0), 0);
        const parts: string[] = [];
        if (report.succeeded > 0) parts.push(`обновлено: ${report.succeeded} (+${added} / ~${updated} / −${removed})`);
        if (report.notModified > 0) parts.push(`актуально: ${report.notModified}`);
        if (report.failed > 0) parts.push(`ошибок: ${report.failed}`);
        const summary = parts.length > 0 ? parts.join(' · ') : 'Нет активных источников';
        const isErr = report.totalSources > 0 && report.failed === report.totalSources;
        torrentMessage = { type: isErr ? 'error' : 'success', text: summary };
        if (!isErr && report.failed === 0) {
          setTimeout(() => { torrentMessage = null; }, 5000);
        }
      } else {
        torrentMessage = { type: 'success', text: 'Синхронизация завершена' };
      }
      await refreshSettingsList();
    } catch (e: any) {
      torrentMessage = { type: 'error', text: `Ошибка синхронизации: ${e?.message || e}` };
    } finally {
      isSyncingTorrents = false;
      isForceSyncing = false;
    }
  }
</script>

<div class="space-y-6">
  <!-- Top Bar -->
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
    <div>
      <h2 class="{isBigPicture ? 'text-xl' : 'text-lg'} font-semibold text-white tracking-tight flex items-center gap-2">
        <Magnet size={isBigPicture ? 20 : 18} weight="regular" class="text-[#66c0f4]" />
        <span>Источники торрентов</span>
      </h2>
      <p class="text-[12px] text-white/40 mt-0.5">
        JSON-каталоги (Hydra / BitTorrent / DDL)
      </p>
    </div>

    <div class="flex items-center gap-2 self-start sm:self-auto">
      {#if activeSubView === 'catalogs'}
      <button
        data-nav-item
        type="button"
        disabled={isSyncingTorrents || !!syncingSourceId || (torrentSources || []).length === 0}
        title="Принудительно перечитать все источники без учёта ETag и кэша"
        class="h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-xs font-medium text-white/70 hover:text-white cursor-pointer flex items-center gap-1.5 disabled:opacity-40 transition-colors duration-150"
        onclick={() => handleSyncAllTorrents(true)}
      >
        <span>{isSyncingTorrents && isForceSyncing ? 'Перечтение…' : 'Перечитать'}</span>
      </button>

      <button
        data-nav-item
        type="button"
        disabled={isSyncingTorrents || !!syncingSourceId || (torrentSources || []).length === 0}
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.08] hover:bg-white/[0.13] text-xs font-medium text-white cursor-pointer flex items-center gap-2 disabled:opacity-40 transition-colors duration-150"
        onclick={() => handleSyncAllTorrents(false)}
      >
        <ArrowClockwise size={14} weight="regular" class={isSyncingTorrents && !isForceSyncing ? 'animate-spin text-[#66c0f4]' : ''} />
        <span>{isSyncingTorrents && !isForceSyncing ? 'Синхронизация...' : 'Обновить всё'}</span>
      </button>
      {/if}
    </div>
  </div>

  <!-- Subview Switcher -->
  <div class="flex items-center gap-1.5">
    <button
      data-nav-item
      type="button"
      class="h-8 px-3.5 rounded-[6px] text-xs cursor-pointer transition-colors duration-150 {activeSubView === 'catalogs' ? 'bg-white text-[#07080a] font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
      onclick={() => {
        sound.playSelect();
        activeSubView = 'catalogs';
      }}
    >
      Каталоги JSON
    </button>
    <button
      data-nav-item
      type="button"
      class="h-8 px-3.5 rounded-[6px] text-xs cursor-pointer transition-colors duration-150 {activeSubView === 'addons' ? 'bg-white text-[#07080a] font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
      onclick={() => {
        sound.playSelect();
        activeSubView = 'addons';
      }}
    >
      Модули скрапинга
    </button>
  </div>

  {#if activeSubView === 'addons'}
    <ScraperAddonsManager {isBigPicture} onCatalogChanged={refreshSettingsList} />
  {:else}

  <!-- Message Banner -->
  {#if torrentMessage}
    <div class="py-2.5 px-3.5 rounded-[8px] text-xs flex items-center justify-between gap-3 {torrentMessage.type === 'success' ? 'bg-white/[0.04] text-white/80' : 'bg-rose-500/10 text-rose-300'}">
      <span>{torrentMessage.text}</span>
      <button type="button" onclick={() => (torrentMessage = null)} class="opacity-60 hover:opacity-100 p-0.5 cursor-pointer">
        <X size={14} weight="regular" />
      </button>
    </div>
  {/if}

  <!-- Add Source Section -->
  <div class="space-y-3">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <div>
        <span class="text-[13px] text-white/85 block font-medium">Добавить источник</span>
        <span class="text-[11.5px] text-white/40">
          Ссылка на JSON или локальный файл
        </span>
      </div>

      <button
        data-nav-item
        type="button"
        disabled={isAddingSource}
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors duration-150 cursor-pointer flex items-center gap-1.5 font-medium self-start sm:self-auto disabled:opacity-50"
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
        class="flex-1 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-2 text-xs font-mono text-white rounded-[6px] placeholder:text-white/30 focus:outline-none disabled:opacity-50 transition-colors duration-150"
        onkeydown={(e) => {
          if (e.key === 'Enter' && newTorrentUrl.trim() && !isAddingSource) handleAddTorrentSource();
        }}
      />
      <button
        data-nav-item
        type="button"
        disabled={isAddingSource || !newTorrentUrl.trim()}
        class="h-8 px-4 rounded-[6px] bg-[#66c0f4]/15 hover:bg-[#66c0f4]/25 disabled:opacity-40 text-[#66c0f4] text-xs font-medium cursor-pointer flex items-center gap-1.5 transition-colors duration-150 shrink-0"
        onclick={() => handleAddTorrentSource()}
      >
        {#if isAddingSource}
          <ArrowClockwise size={14} weight="regular" class="animate-spin text-[#66c0f4]" />
          <span>Загрузка...</span>
        {:else}
          <Plus size={14} weight="regular" />
          <span>Добавить</span>
        {/if}
      </button>
    </div>
  </div>

  <!-- Connected Sources List -->
  <div class="space-y-3">
    <div class="flex items-baseline gap-2.5">
      <span class="text-[12px] font-medium uppercase tracking-wider text-white/50">
        Подключено
      </span>
      <span class="text-[11.5px] font-mono text-white/35 tabular-nums">
        {(torrentSources || []).length}
      </span>
    </div>

    {#if (torrentSources || []).length === 0}
      <div class="py-3 space-y-1 text-left">
        <p class="text-xs text-white/70">Источники не подключены</p>
        <p class="text-[11.5px] text-white/35">
          Укажите URL или импортируйте JSON-каталог.
        </p>
      </div>
    {:else}
      <div class="-mx-3 space-y-1">
        {#each (torrentSources || []) as src (src.id)}
          {@const prog = syncProgressById[src.id]}
          {@const active = isSourceActive(src.id)}
          <div class="flex items-center justify-between gap-4 px-3 py-3 rounded-[8px] hover:bg-white/[0.04] transition-colors duration-150">
            <div class="space-y-1 min-w-0 pr-2">
              <div class="flex items-center gap-2.5 flex-wrap">
                <span class="w-2 h-2 rounded-full shrink-0 {!src.enabled ? 'bg-white/20' : src.lastStatus === 'error' ? 'bg-rose-400' : 'bg-emerald-400'}"></span>
                <span class="{isBigPicture ? 'text-sm' : 'text-[13.5px]'} font-medium text-white/95 truncate">{src.name}</span>
                <span class="text-[11px] font-mono text-white/45 tabular-nums">
                  {src.itemCount || 0}
                </span>
                {#if src.managedByAddon}
                  <span class="text-[11px] font-mono text-white/35">· модуль</span>
                {/if}
              </div>
              <div class="flex items-center gap-2 text-[11px] font-mono text-white/35 pl-4 flex-wrap">
                <span class="truncate max-w-md">{src.url}</span>
                <span>·</span>
                <span class="tabular-nums">{src.lastSynced ? new Date(src.lastSynced > 1e11 ? src.lastSynced : src.lastSynced * 1000).toLocaleString() : '—'}</span>
                {#if prog && active}
                  <span>·</span>
                  <span class="text-white/75 tabular-nums">{formatSyncStage(prog)}</span>
                {:else if src.lastStatus === 'not_modified'}
                  <span>·</span>
                  <span class="text-white/50">актуально</span>
                {/if}
              </div>
              {#if !active && src.lastStatus === 'error' && src.lastError}
                <div class="text-[11px] text-rose-300/90 pl-4 truncate max-w-xl" title={src.lastError}>
                  {src.lastError}
                </div>
              {/if}
            </div>

            <div class="flex items-center gap-2 flex-shrink-0">
              <button
                data-nav-item
                type="button"
                disabled={isSyncingTorrents || !!syncingSourceId}
                class="w-7 h-7 rounded-[6px] text-white/45 hover:text-white hover:bg-white/[0.08] flex items-center justify-center transition-colors duration-150 cursor-pointer disabled:opacity-40"
                onclick={() => handleSyncSingleSource(src.id)}
                title="Обновить этот источник"
                aria-label="Обновить этот источник"
              >
                <ArrowClockwise size={15} weight="regular" class={active ? 'animate-spin text-[#66c0f4]' : ''} />
              </button>

              <button
                data-nav-item
                type="button"
                aria-label={src.enabled ? "Отключить" : "Включить"}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {src.enabled ? 'bg-[#66c0f4]' : 'bg-white/[0.10]'}"
                onclick={() => handleToggleTorrentSource(src.id, src.enabled)}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-white transition-all duration-150 absolute top-[3px] {src.enabled ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>

              <button
                data-nav-item
                type="button"
                class="w-7 h-7 rounded-[6px] text-white/35 hover:text-rose-400 hover:bg-rose-500/15 flex items-center justify-center transition-colors duration-150 cursor-pointer"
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
  {/if}
</div>
