<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Play,
    Pause,
    Stop,
    ArrowClockwise,
    Trash,
    Warning,
    DownloadSimple,
    UploadSimple,
    X
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../bindings/gamevault/app';
  import type * as metadata from '../../../bindings/gamevault/pkg/metadata/models';
  import { formatEta, formatBytesRu } from '../utils/downloadFormatters';

  type ActivityFilter = 'all' | 'steam' | 'sgdb' | 'p2p' | 'not_found' | 'backoff';

  let {
    metadataProgress = {
      isSyncing: false,
      isPaused: false,
      current: 0,
      total: 0,
      currentGame: '',
      speedPerMin: 0,
      etaSeconds: 0
    },
    onClearMetadataCache = async (): Promise<number> => 0
  }: {
    metadataProgress?: {
      isSyncing: boolean;
      isPaused?: boolean;
      current: number;
      total: number;
      currentGame?: string;
      speedPerMin?: number;
      etaSeconds?: number;
    };
    onClearMetadataCache?: () => Promise<number>;
  } = $props();

  let status = $state<metadata.MetadataDetailedStatus | null>(null);
  let isBusy = $state(false);
  let isClearing = $state(false);
  let isRetrying = $state(false);
  let isExporting = $state(false);
  let isImporting = $state(false);
  let feedback = $state<{ type: 'success' | 'error'; text: string } | null>(null);
  let activityFilter = $state<ActivityFilter>('all');

  let p2pStatus = $state<any>(null);
  let isClearingImgCache = $state(false);
  let isSavingP2P = $state(false);
  let isTriggeringP2PSync = $state(false);
  const CACHE_PRESETS_MB = [256, 512, 1024, 2048, 5120];

  async function loadP2PStatus() {
    try {
      const api = getAppAPI();
      if (typeof api?.GetMetadataP2PStatus === 'function') {
        const res = await api.GetMetadataP2PStatus();
        if (isMounted && res) {
          p2pStatus = res;
        }
      }
    } catch (e) {
      console.warn('[MetadataSettingsView] Failed to load P2P status:', e);
    }
  }

  async function updateP2PSettings(patch: Record<string, any>) {
    if (!p2pStatus?.settings) return;
    isSavingP2P = true;
    const next = {
      ...p2pStatus.settings,
      ...patch,
      configured: true
    };
    p2pStatus = { ...p2pStatus, settings: next };
    try {
      const api = getAppAPI();
      if (typeof api?.UpdateMetadataP2PSettings === 'function') {
        await api.UpdateMetadataP2PSettings(next);
      }
      await loadP2PStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Не удалось сохранить настройки обмена: ${e?.message || e}` };
    } finally {
      isSavingP2P = false;
    }
  }

  function toggleTrustedRoom(roomId: string) {
    const cur: string[] = Array.isArray(p2pStatus?.settings?.trustedRoomIds)
      ? [...p2pStatus.settings.trustedRoomIds]
      : [];
    const idx = cur.indexOf(roomId);
    if (idx >= 0) cur.splice(idx, 1);
    else cur.push(roomId);
    updateP2PSettings({ trustedRoomIds: cur });
  }

  async function handleClearImageCache() {
    isClearingImgCache = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.ClearSteamImageCache === 'function') {
        await api.ClearSteamImageCache();
      }
      feedback = { type: 'success', text: 'Дисковый кеш изображений Steam очищен' };
      await loadP2PStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка очистки кеша изображений: ${e?.message || e}` };
    } finally {
      isClearingImgCache = false;
    }
  }

  async function handleTriggerP2PSync() {
    isTriggeringP2PSync = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.TriggerCommunityMetadataSync === 'function') {
        await api.TriggerCommunityMetadataSync();
      }
      feedback = { type: 'success', text: 'Сверка метаданных с участниками сообщества запущена' };
      setTimeout(() => { if (isMounted) loadP2PStatus(); }, 800);
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка сверки: ${e?.message || e}` };
    } finally {
      isTriggeringP2PSync = false;
    }
  }

  function formatCachePreset(mb: number): string {
    return mb >= 1024 ? `${mb / 1024} ГБ` : `${mb} МБ`;
  }

  let cacheUsedBytes = $derived(p2pStatus?.cacheStats?.totalBytes || 0);
  let cacheMaxBytes = $derived(p2pStatus?.cacheStats?.maxBytes || 1024 * 1024 * 1024);
  let cacheUsedPct = $derived(
    cacheMaxBytes > 0 ? Math.min(100, Math.round((cacheUsedBytes / cacheMaxBytes) * 100)) : 0
  );

  let pollTimer: any = null;
  let refreshTimer: any = null;
  let isMounted = true;

  function getAppAPI(): any {
    return AppAPI;
  }

  async function loadStatus() {
    try {
      const api = getAppAPI();
      if (typeof api?.GetMetadataStatus === 'function') {
        const res = await api.GetMetadataStatus();
        if (isMounted && res) {
          status = res;
        }
      }
    } catch (e) {
      console.warn('[MetadataSettingsView] Failed to load metadata status:', e);
    }
  }

  function scheduleRefresh() {
    if (refreshTimer) return;
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      if (isMounted) loadStatus();
    }, 450);
  }

  let isRunning = $derived(!!(status?.isRunning || metadataProgress.isSyncing));
  let isSyncing = $derived(!!(metadataProgress.isSyncing || status?.progress?.isSyncing));
  let isPaused = $derived(!!(metadataProgress.isPaused ?? status?.isPaused));
  let currentCount = $derived(
    metadataProgress.isSyncing || metadataProgress.isPaused
      ? metadataProgress.current || 0
      : status?.progress?.current || 0
  );
  let totalCount = $derived(
    metadataProgress.isSyncing || metadataProgress.isPaused
      ? metadataProgress.total || 0
      : status?.progress?.total || 0
  );
  let currentGame = $derived(
    metadataProgress.isSyncing || metadataProgress.isPaused
      ? metadataProgress.currentGame || status?.progress?.currentGame || ''
      : status?.progress?.currentGame || ''
  );
  let speedPerMin = $derived(
    metadataProgress.speedPerMin || status?.progress?.speedPerMin || 0
  );
  let etaSeconds = $derived(
    metadataProgress.etaSeconds || status?.progress?.etaSeconds || 0
  );
  let progressPercent = $derived.by(() => {
    if (!totalCount || totalCount <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round((currentCount / totalCount) * 100)));
  });

  let stats = $derived(
    status?.stats || {
      totalGames: 0,
      syncedGames: 0,
      matchedSteam: 0,
      matchedSgdb: 0,
      unmatchedGames: 0,
      pendingGames: 0,
      cachedMetadata: 0,
      missingIcons: 0
    }
  );
  let cooldownSeconds = $derived(status?.cooldownSeconds || 0);
  let backoffCount = $derived(status?.backoffCount || 0);

  let steamPct = $derived(
    stats.totalGames > 0 ? Math.min(100, (stats.matchedSteam / stats.totalGames) * 100) : 0
  );
  let sgdbPct = $derived(
    stats.totalGames > 0 ? Math.min(100 - steamPct, (stats.matchedSgdb / stats.totalGames) * 100) : 0
  );
  let unmatchedPct = $derived(
    stats.totalGames > 0 ? Math.min(100 - steamPct - sgdbPct, (stats.unmatchedGames / stats.totalGames) * 100) : 0
  );

  let recentItems = $derived(status?.recentItems || []);
  let filteredItems = $derived.by(() => {
    if (activityFilter === 'all') return recentItems;
    return recentItems.filter((it) => it.status === activityFilter);
  });

  let statusLabel = $derived.by(() => {
    if (isPaused) return 'На паузе';
    if (cooldownSeconds > 0 && isSyncing) return `Ожидание лимита Steam API (${cooldownSeconds} сек)`;
    if (isSyncing) return 'Синхронизация метаданных';
    if (isRunning && stats.pendingGames > 0) return 'Ожидание следующего пакета';
    if (stats.totalGames > 0 && stats.pendingGames === 0) return 'Все игры синхронизированы';
    return 'Ожидание запуска';
  });

  let statusDotClass = $derived.by(() => {
    if (isPaused || (cooldownSeconds > 0 && isSyncing)) return 'bg-amber-400';
    if (isSyncing) return 'bg-accent';
    if (stats.totalGames > 0 && stats.pendingGames === 0) return 'bg-emerald-400';
    return 'bg-white/25';
  });

  $effect(() => {
    const _sync = metadataProgress.isSyncing;
    const _paused = metadataProgress.isPaused;
    const _cur = metadataProgress.current;
    scheduleRefresh();
  });

  $effect(() => {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
    const intervalMs = isRunning || isSyncing || cooldownSeconds > 0 ? 2000 : 5000;
    pollTimer = setInterval(() => {
      if (isMounted && !document.hidden) {
        loadStatus();
        loadP2PStatus();
      }
    }, intervalMs);
    return () => {
      if (pollTimer) {
        clearInterval(pollTimer);
        pollTimer = null;
      }
    };
  });

  async function handlePause() {
    isBusy = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.PauseMetadataSync === 'function') {
        await api.PauseMetadataSync();
      }
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Не удалось поставить на паузу: ${e?.message || e}` };
    } finally {
      isBusy = false;
    }
  }

  async function handleResume() {
    isBusy = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.ResumeMetadataSync === 'function') {
        await api.ResumeMetadataSync();
      }
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Не удалось продолжить: ${e?.message || e}` };
    } finally {
      isBusy = false;
    }
  }

  async function handleStart() {
    isBusy = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.StartMetadataSync === 'function') {
        await api.StartMetadataSync();
      }
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Не удалось запустить: ${e?.message || e}` };
    } finally {
      isBusy = false;
    }
  }

  async function handleStop() {
    isBusy = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.StopMetadataSync === 'function') {
        await api.StopMetadataSync();
      }
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Не удалось остановить: ${e?.message || e}` };
    } finally {
      isBusy = false;
    }
  }

  async function handleRetryFailed() {
    isRetrying = true;
    feedback = null;
    try {
      const api = getAppAPI();
      let count = 0;
      if (typeof api?.RetryFailedMetadata === 'function') {
        count = await api.RetryFailedMetadata();
      }
      feedback = {
        type: 'success',
        text: count > 0
          ? `Сброшено ${count.toLocaleString('ru-RU')} игр без совпадений — повторная проверка запущена`
          : 'Очередь ошибок очищена — проверка запущена'
      };
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка повтора: ${e?.message || e}` };
    } finally {
      isRetrying = false;
    }
  }

  async function handleClearCache() {
    isClearing = true;
    feedback = null;
    try {
      const count = await onClearMetadataCache();
      feedback = {
        type: 'success',
        text: `Кэш очищен (${(count || 0).toLocaleString('ru-RU')} записей перепроверено)`
      };
      await loadStatus();
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка очистки кэша: ${e?.message || e}` };
    } finally {
      isClearing = false;
    }
  }

  async function handleExportDatabase() {
    isExporting = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.ExportMetadataDatabase !== 'function') {
        throw new Error('Функция экспорта недоступна');
      }
      const res = await api.ExportMetadataDatabase('');
      if (res && !res.cancelled) {
        feedback = {
          type: 'success',
          text: `Экспортировано ${(res.metadataCount || 0).toLocaleString('ru-RU')} записей и ${(res.mappingCount || 0).toLocaleString('ru-RU')} привязок (${formatBytesRu(res.fileSizeBytes || 0)})`
        };
      }
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка экспорта: ${e?.message || e}` };
    } finally {
      isExporting = false;
    }
  }

  async function handleImportDatabase() {
    isImporting = true;
    feedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.ImportMetadataDatabase !== 'function') {
        throw new Error('Функция импорта недоступна');
      }
      const res = await api.ImportMetadataDatabase('');
      if (res && !res.cancelled) {
        feedback = {
          type: 'success',
          text: `Импортировано ${(res.metadataCount || 0).toLocaleString('ru-RU')} записей, привязано ${(res.linkedGames || 0).toLocaleString('ru-RU')} игр`
        };
        await loadStatus();
      }
    } catch (e: any) {
      feedback = { type: 'error', text: `Ошибка импорта: ${e?.message || e}` };
    } finally {
      isImporting = false;
    }
  }

  function formatTime(unixSec: number): string {
    if (!unixSec) return '';
    try {
      return new Date(unixSec > 1e11 ? unixSec : unixSec * 1000).toLocaleTimeString('ru-RU', {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit'
      });
    } catch {
      return '';
    }
  }

  function getItemDotClass(st: string): string {
    if (st === 'steam') return 'bg-accent';
    if (st === 'p2p') return 'bg-emerald-400';
    if (st === 'sgdb') return 'bg-white/55';
    if (st === 'backoff') return 'bg-amber-400';
    return 'bg-white/20';
  }

  function getItemLabel(st: string): string {
    if (st === 'steam') return 'Steam';
    if (st === 'p2p') return 'Сообщество';
    if (st === 'sgdb') return 'SGDB';
    if (st === 'backoff') return 'Повтор позже';
    return 'Не найдено';
  }

  function getItemLabelClass(st: string): string {
    if (st === 'steam') return 'text-accent';
    if (st === 'p2p') return 'text-emerald-300';
    if (st === 'sgdb') return 'text-white/65';
    if (st === 'backoff') return 'text-amber-300';
    return 'text-white/35';
  }

  onMount(() => {
    isMounted = true;
    loadStatus();
    loadP2PStatus();
  });

  onDestroy(() => {
    isMounted = false;
    if (pollTimer) clearInterval(pollTimer);
    if (refreshTimer) clearTimeout(refreshTimer);
  });
</script>

<div class="space-y-8">
  <!-- Header & Primary Controls -->
  <div class="flex flex-wrap items-start justify-between gap-4">
    <div class="space-y-1">
      <h2 class="text-lg font-semibold text-white tracking-tight">Метаданные Steam</h2>
      <p class="text-[12px] text-white/40">
        Фоновая загрузка обложек, описаний, тегов и оценок из Steam и SteamGridDB
      </p>
    </div>

    <div class="flex items-center gap-2 shrink-0">
      {#if isPaused}
        <button
          data-nav-item
          type="button"
          disabled={isBusy}
          onclick={handleResume}
          class="h-8 px-3.5 rounded-[6px] bg-white text-canvas hover:bg-white/90 text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
        >
          <Play size={13} weight="fill" />
          <span>Продолжить</span>
        </button>
        <button
          data-nav-item
          type="button"
          disabled={isBusy}
          onclick={handleStop}
          class="h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-white/60 hover:text-rose-300 text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
        >
          <Stop size={13} weight="fill" />
          <span>Остановить</span>
        </button>
      {:else if isRunning || isSyncing}
        <button
          data-nav-item
          type="button"
          disabled={isBusy}
          onclick={handlePause}
          class="h-8 px-3.5 rounded-[6px] bg-white text-canvas hover:bg-white/90 text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
        >
          <Pause size={13} weight="fill" />
          <span>Пауза</span>
        </button>
        <button
          data-nav-item
          type="button"
          disabled={isBusy}
          onclick={handleStop}
          class="h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-rose-500/15 text-white/60 hover:text-rose-300 text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
        >
          <Stop size={13} weight="fill" />
          <span>Остановить</span>
        </button>
      {:else}
        <button
          data-nav-item
          type="button"
          disabled={isBusy}
          onclick={handleStart}
          class="h-8 px-3.5 rounded-[6px] bg-white text-canvas hover:bg-white/90 text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
        >
          <Play size={13} weight="fill" />
          <span>Запустить</span>
        </button>
      {/if}
    </div>
  </div>

  <!-- Live Status & Progress -->
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-3 text-xs">
      <div class="flex items-center gap-2 min-w-0">
        <span class="w-2 h-2 rounded-full flex-shrink-0 {statusDotClass}"></span>
        <span class="text-white/90 font-medium">{statusLabel}</span>
      </div>

      {#if (isSyncing || isPaused) && totalCount > 0}
        <div class="flex items-center gap-3 font-mono tabular-nums text-[11.5px] text-white/50">
          <span class="text-white font-medium">{progressPercent}%</span>
          <span>{currentCount.toLocaleString('ru-RU')} / {totalCount.toLocaleString('ru-RU')}</span>
          {#if !isPaused && speedPerMin > 0}
            <span>{speedPerMin.toFixed(1)} игр/мин</span>
          {/if}
          {#if !isPaused && etaSeconds > 0}
            <span class="text-white/40">Осталось {formatEta(etaSeconds)}</span>
          {/if}
        </div>
      {/if}
    </div>

    {#if (isSyncing || isPaused) && totalCount > 0}
      <div class="h-1.5 w-full rounded-full bg-white/[0.06] overflow-hidden">
        <div
          class="h-full rounded-full transition-all duration-300 {isPaused ? 'bg-amber-400' : 'bg-accent'}"
          style="width: {progressPercent}%"
        ></div>
      </div>

      {#if currentGame}
        <div class="text-[11.5px] text-white/45 truncate">
          Текущая игра: <span class="text-white/75">{currentGame}</span>
        </div>
      {/if}
    {/if}

    {#if cooldownSeconds > 0}
      <div class="flex items-center gap-2 px-3 py-2 rounded-[6px] bg-amber-500/10 text-amber-300 text-xs">
        <Warning size={14} weight="bold" class="flex-shrink-0" />
        <span>
          {#if isSyncing || stats.pendingGames > 0}
            Ожидание лимита Steam API: ещё {cooldownSeconds} сек
          {:else}
            Steam API временно ограничил запросы (пауза ещё {cooldownSeconds} сек) — новые запросы и догрузка иконок возобновятся автоматически
          {/if}
        </span>
      </div>
    {/if}
  </div>

  <!-- Catalog Coverage & Stats -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Покрытие каталога
    </div>

    <div class="h-1.5 w-full rounded-full bg-white/[0.06] overflow-hidden flex">
      {#if steamPct > 0}
        <div class="h-full bg-accent" style="width: {steamPct}%"></div>
      {/if}
      {#if sgdbPct > 0}
        <div class="h-full bg-white/40" style="width: {sgdbPct}%"></div>
      {/if}
      {#if unmatchedPct > 0}
        <div class="h-full bg-white/15" style="width: {unmatchedPct}%"></div>
      {/if}
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-4 gap-x-6 gap-y-4">
      <div class="space-y-0.5">
        <div class="text-[11.5px] text-white/45">Всего игр</div>
        <div class="text-base font-semibold font-mono text-white tabular-nums">
          {stats.totalGames.toLocaleString('ru-RU')}
        </div>
        <div class="text-[11px] text-white/35 font-mono tabular-nums">
          В кэше: {stats.cachedMetadata.toLocaleString('ru-RU')}
        </div>
      </div>

      <div class="space-y-0.5">
        <div class="text-[11.5px] text-white/45">Найдено</div>
        <div class="text-base font-semibold font-mono text-accent tabular-nums">
          {(stats.matchedSteam + stats.matchedSgdb).toLocaleString('ru-RU')}
        </div>
        <div class="text-[11px] text-white/35 font-mono tabular-nums">
          Steam: {stats.matchedSteam.toLocaleString('ru-RU')} · SGDB: {stats.matchedSgdb.toLocaleString('ru-RU')}
        </div>
      </div>

      <div class="space-y-0.5">
        <div class="text-[11.5px] text-white/45">В очереди</div>
        <div class="text-base font-semibold font-mono text-white tabular-nums">
          {stats.pendingGames.toLocaleString('ru-RU')}
        </div>
        <div class="text-[11px] text-white/35 font-mono tabular-nums">
          {#if backoffCount > 0}
            Отложено: {backoffCount.toLocaleString('ru-RU')}
          {:else}
            Синхронизировано: {stats.syncedGames.toLocaleString('ru-RU')}
          {/if}
        </div>
      </div>

      <div class="space-y-0.5">
        <div class="text-[11.5px] text-white/45">Без совпадений</div>
        <div class="text-base font-semibold font-mono text-white/80 tabular-nums">
          {stats.unmatchedGames.toLocaleString('ru-RU')}
        </div>
        <div class="text-[11px] text-white/35 font-mono tabular-nums">
          Без иконки: {stats.missingIcons.toLocaleString('ru-RU')}
        </div>
      </div>
    </div>
  </div>

  <!-- Backup & Restore -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Резервная копия
    </div>

    <div class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Экспорт базы метаданных</span>
          <span class="text-[11.5px] text-white/40">Сохранить кэш Steam/SGDB и привязки игр в файл (.json.gz или .json)</span>
        </div>
        <button
          data-nav-item
          type="button"
          disabled={isExporting || isImporting || isClearing || isRetrying}
          onclick={handleExportDatabase}
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50 shrink-0"
        >
          <DownloadSimple size={14} class="text-white/60" />
          <span>{isExporting ? 'Экспорт...' : 'Экспорт'}</span>
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Импорт базы метаданных</span>
          <span class="text-[11.5px] text-white/40">Загрузить сохранённую базу (.json.gz или .json) и применить к каталогу</span>
        </div>
        <button
          data-nav-item
          type="button"
          disabled={isImporting || isExporting || isClearing || isRetrying}
          onclick={handleImportDatabase}
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50 shrink-0"
        >
          <UploadSimple size={14} class="text-white/60" />
          <span>{isImporting ? 'Импорт...' : 'Импорт'}</span>
        </button>
      </div>
    </div>
  </div>

  <!-- Cache Maintenance Actions -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Управление кэшем
    </div>

    <div class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Повторить ненайденные и ошибки</span>
          <span class="text-[11.5px] text-white/40">Сбросить временные ошибки и повторно проверить игры без совпадений</span>
        </div>
        <button
          data-nav-item
          type="button"
          disabled={isRetrying || isClearing || isExporting || isImporting}
          onclick={handleRetryFailed}
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50 shrink-0"
        >
          <ArrowClockwise size={14} class={isRetrying ? 'animate-spin text-accent' : 'text-white/60'} />
          <span>Повторить</span>
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Очистить кэш и перепроверить</span>
          <span class="text-[11.5px] text-white/40">Удалить неверные совпадения метаданных и запустить повторный поиск</span>
        </div>
        <button
          data-nav-item
          type="button"
          disabled={isClearing || isRetrying || isExporting || isImporting}
          onclick={handleClearCache}
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50 shrink-0"
        >
          <Trash size={14} class="text-white/60" />
          <span>{isClearing ? 'Очистка...' : 'Очистить кэш'}</span>
        </button>
      </div>
    </div>

    {#if feedback}
      <div class="px-3.5 py-2.5 rounded-[8px] text-xs flex items-center justify-between gap-3 {feedback.type === 'success' ? 'bg-emerald-500/10 text-emerald-300' : 'bg-rose-500/10 text-rose-300'}">
        <span>{feedback.text}</span>
        <button
          type="button"
          onclick={() => (feedback = null)}
          class="opacity-60 hover:opacity-100 p-0.5 cursor-pointer"
        >
          <X size={14} />
        </button>
      </div>
    {/if}
  </div>

  <!-- Community P2P Metadata & Image Cache Section -->
  {#if p2pStatus?.settings}
    {@const p2pCfg = p2pStatus.settings}
    {@const p2pStats = p2pStatus.stats || {}}
    {@const rooms = p2pStatus.rooms || []}
    <div class="space-y-4 pt-2 border-t border-white/[0.06]">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="space-y-0.5">
          <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
            Обмен метаданными и кешем в сообществе
          </div>
          <p class="text-[12px] text-white/40">
            Сначала запрашивается кеш участников комнат (P2P), затем Steam и SteamGridDB как запасной источник
          </p>
        </div>

        <button
          data-nav-item
          type="button"
          disabled={isTriggeringP2PSync || !p2pCfg.enabled}
          onclick={handleTriggerP2PSync}
          class="h-8 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-40 shrink-0"
        >
          <ArrowClockwise size={13} class={isTriggeringP2PSync ? 'animate-spin' : ''} />
          <span>Сверить сейчас</span>
        </button>
      </div>

      <div class="space-y-3.5">
        <div class="flex items-center justify-between gap-4">
          <div>
            <span class="text-[13px] text-white/85 font-medium block">Автоматический P2P-обмен</span>
            <span class="text-[11.5px] text-white/40">
              Передача описаний, привязок, отзывов и кеша изображений (обложки, фоны, скриншоты)
            </span>
          </div>
          <button
            data-nav-item
            type="button"
            aria-label="Автоматический P2P-обмен"
            aria-pressed={p2pCfg.enabled}
            disabled={isSavingP2P}
            onclick={() => updateP2PSettings({ enabled: !p2pCfg.enabled })}
            class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {p2pCfg.enabled ? 'bg-accent' : 'bg-white/[0.10]'}"
          >
            <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {p2pCfg.enabled ? 'left-[22px]' : 'left-[3px]'}"></span>
          </button>
        </div>

        <div class="flex items-center justify-between gap-4">
          <div>
            <span class="text-[13px] text-white/85 font-medium block">Только из сообщества</span>
            <span class="text-[11.5px] text-white/40">
              Полностью запрещает прямые запросы к Steam и SteamGridDB (включая загрузку изображений в интерфейсе)
            </span>
          </div>
          <button
            data-nav-item
            type="button"
            aria-label="Только из сообщества"
            aria-pressed={p2pCfg.communityOnly}
            disabled={isSavingP2P}
            onclick={() => updateP2PSettings({ communityOnly: !p2pCfg.communityOnly })}
            class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {p2pCfg.communityOnly ? 'bg-accent' : 'bg-white/[0.10]'}"
          >
            <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {p2pCfg.communityOnly ? 'left-[22px]' : 'left-[3px]'}"></span>
          </button>
        </div>

        {#if p2pCfg.communityOnly && (p2pStatus.onlineEligiblePeers || 0) === 0}
          <div class="px-3 py-2 rounded-[6px] bg-amber-500/10 text-amber-300 text-[11.5px] flex items-center gap-2">
            <Warning size={14} class="shrink-0" />
            <span>Нет подключённых пиров сообщества — новые обложки и описания не будут загружаться до подключения участников.</span>
          </div>
        {/if}

        <div class="space-y-2 pt-1">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-[12.5px] text-white/80 font-medium">Модель доверия</span>
            <div class="flex items-center gap-1 flex-wrap">
              {#each [
                { id: 'all_rooms', label: 'Все комнаты' },
                { id: 'moderators_only', label: 'Только модераторы' },
                { id: 'selected_rooms', label: 'Выбранные комнаты' }
              ] as mode (mode.id)}
                <button
                  data-nav-item
                  type="button"
                  disabled={isSavingP2P}
                  onclick={() => updateP2PSettings({ trustMode: mode.id })}
                  class="h-7 px-2.5 rounded-[6px] text-[11px] transition-colors duration-150 cursor-pointer {p2pCfg.trustMode === mode.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/60 hover:text-white'}"
                >
                  {mode.label}
                </button>
              {/each}
            </div>
          </div>
          <p class="text-[11px] text-white/35">
            В публичных комнатах данные от обычных участников принимаются по кворуму {p2pCfg.publicQuorum || 2} пиров. При бане пира его данные и картинки автоматически удаляются.
          </p>

          {#if p2pCfg.trustMode === 'selected_rooms'}
            {#if rooms.length === 0}
              <p class="text-[11.5px] text-white/35">Вы ещё не состоите ни в одной комнате сообщества.</p>
            {:else}
              <div class="flex flex-wrap gap-2 pt-1">
                {#each rooms as room (room.roomId)}
                  {@const selected = (p2pCfg.trustedRoomIds || []).includes(room.roomId)}
                  <button
                    data-nav-item
                    type="button"
                    onclick={() => toggleTrustedRoom(room.roomId)}
                    class="h-7 px-2.5 rounded-[6px] text-[11.5px] border transition-colors cursor-pointer {selected ? 'bg-accent/15 border-accent/40 text-white' : 'bg-white/[0.03] border-white/10 text-white/55 hover:text-white'}"
                  >
                    {room.title}{room.isPublic ? ' · публ.' : ''}
                  </button>
                {/each}
              </div>
            {/if}
          {/if}
        </div>

        <!-- Compact Exchange Counters -->
        <div class="grid grid-cols-2 sm:grid-cols-4 gap-2 pt-1">
          <div class="px-3 py-2 rounded-[6px] bg-white/[0.03] border border-white/[0.06]">
            <div class="text-[10.5px] text-white/40 uppercase tracking-wide">Метаданные</div>
            <div class="text-[14px] font-mono text-white tabular-nums mt-0.5">{(p2pStats.metaReceived || 0).toLocaleString('ru-RU')}</div>
          </div>
          <div class="px-3 py-2 rounded-[6px] bg-white/[0.03] border border-white/[0.06]">
            <div class="text-[10.5px] text-white/40 uppercase tracking-wide">Изображения</div>
            <div class="text-[14px] font-mono text-white tabular-nums mt-0.5">{(p2pStats.imagesReceived || 0).toLocaleString('ru-RU')}</div>
          </div>
          <div class="px-3 py-2 rounded-[6px] bg-white/[0.03] border border-white/[0.06]">
            <div class="text-[10.5px] text-white/40 uppercase tracking-wide">Отзывы</div>
            <div class="text-[14px] font-mono text-white tabular-nums mt-0.5">{(p2pStats.reviewsReceived || 0).toLocaleString('ru-RU')}</div>
          </div>
          <div class="px-3 py-2 rounded-[6px] bg-white/[0.03] border border-white/[0.06]">
            <div class="text-[10.5px] text-white/40 uppercase tracking-wide">Отдано пирам</div>
            <div class="text-[14px] font-mono text-white tabular-nums mt-0.5">{(p2pStats.itemsServed || 0).toLocaleString('ru-RU')}</div>
          </div>
        </div>

        <!-- Disk Image Cache Quota -->
        <div class="space-y-2.5 pt-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="space-y-0.5">
              <span class="text-[12.5px] text-white/85 font-medium block">Дисковый кеш изображений</span>
              <span class="text-[11px] text-white/40 font-mono tabular-nums">
                {formatBytesRu(cacheUsedBytes)} / {formatBytesRu(cacheMaxBytes)} · {(p2pStatus.cacheStats?.fileCount || 0).toLocaleString('ru-RU')} файлов
              </span>
            </div>
            <button
              data-nav-item
              type="button"
              disabled={isClearingImgCache}
              onclick={handleClearImageCache}
              class="h-7 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white text-[11.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-50"
            >
              <Trash size={13} class="text-white/60" />
              <span>{isClearingImgCache ? 'Очистка...' : 'Очистить кеш изображений'}</span>
            </button>
          </div>

          <div class="h-1.5 w-full rounded-full bg-white/[0.08] overflow-hidden">
            <div class="h-full bg-accent transition-all duration-200" style="width: {cacheUsedPct}%"></div>
          </div>

          <div class="flex items-center gap-1.5 flex-wrap">
            {#each CACHE_PRESETS_MB as mb (mb)}
              <button
                data-nav-item
                type="button"
                disabled={isSavingP2P}
                onclick={() => updateP2PSettings({ imageCacheMaxMb: mb })}
                class="h-6 px-2.5 rounded-[5px] text-[11px] transition-colors cursor-pointer {(p2pCfg.imageCacheMaxMb || 1024) === mb ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
              >
                {formatCachePreset(mb)}
              </button>
            {/each}
          </div>
        </div>
      </div>
    </div>
  {/if}

  <!-- Recent Processed Items -->
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-baseline gap-2.5">
        <span class="text-[12px] font-medium uppercase tracking-wider text-white/50">
          Последние обработанные
        </span>
        {#if status && status.sessionProcessed > 0}
          <span class="text-[11.5px] font-mono text-white/35 tabular-nums">
            сессия: {status.sessionProcessed}
          </span>
        {/if}
      </div>

      <div class="flex items-center gap-1 flex-wrap">
        {#each [
          { id: 'all', label: 'Все' },
          { id: 'steam', label: 'Steam' },
          { id: 'sgdb', label: 'SGDB' },
          { id: 'p2p', label: 'Сообщество' },
          { id: 'not_found', label: 'Не найдено' },
          { id: 'backoff', label: 'Ошибки' }
        ] as pill (pill.id)}
          <button
            data-nav-item
            type="button"
            onclick={() => (activityFilter = pill.id as ActivityFilter)}
            class="h-7 px-2.5 rounded-[6px] text-[11px] transition-colors duration-150 cursor-pointer {activityFilter === pill.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
          >
            {pill.label}
          </button>
        {/each}
      </div>
    </div>

    {#if filteredItems.length === 0}
      <p class="text-[12.5px] text-white/35 py-2">
        {recentItems.length === 0
          ? 'В текущей сессии ещё не обработано ни одной игры'
          : 'Нет записей для выбранного фильтра'}
      </p>
    {:else}
      <div class="-mx-3 max-h-[300px] overflow-y-auto custom-scrollbar space-y-0.5">
        {#each filteredItems as item, idx (`${item.gameId}-${item.timestamp}-${idx}`)}
          <div class="px-3 py-2 rounded-[6px] hover:bg-white/[0.04] transition-colors duration-150 flex items-center justify-between gap-3 text-xs">
            <div class="flex items-center gap-2.5 min-w-0">
              <span class="w-1.5 h-1.5 rounded-full flex-shrink-0 {getItemDotClass(item.status)}"></span>
              <span class="text-white/85 truncate">{item.title || `ID ${item.gameId}`}</span>
              {#if item.appId !== 0}
                <span class="text-[11px] font-mono text-white/30 flex-shrink-0 tabular-nums">
                  {Math.abs(item.appId)}
                </span>
              {/if}
              {#if item.message}
                <span class="text-[11px] text-white/35 truncate hidden sm:inline" title={item.message}>
                  · {item.message}
                </span>
              {/if}
            </div>

            <div class="flex items-center gap-3 flex-shrink-0">
              <span class="text-[11px] font-medium {getItemLabelClass(item.status)}">
                {getItemLabel(item.status)}
              </span>
              {#if item.timestamp}
                <span class="text-[11px] font-mono text-white/30 tabular-nums">
                  {formatTime(item.timestamp)}
                </span>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>
