<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ArrowLeft,
    DownloadSimple,
    FolderOpen,
    Users,
    Trash,
    PencilSimple,
    Pause,
    Play,
    X,
    ArrowSquareOut,
    PaperPlaneRight,
    ArrowsClockwise,
    CheckSquare
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { formatSpeedRu, formatEta } from '../../utils/downloadFormatters';
  import { pluralizeRu } from '../../utils/communityFormat';
  import { getCategoryDef, getShareMetaEntries } from '../../utils/communityCatalog';
  import { buildShareFileTree, collectAllDirIds, defaultExpandedDirs } from '../../utils/shareFileTree';
  import { formatPlayerTime, getLastWatchedForShare, isVideoFilePath } from '../../utils/videoStream';
  import CategoryIcon from './CategoryIcon.svelte';
  import ShareFileTree from './ShareFileTree.svelte';
  import ShareQuality from './ShareQuality.svelte';
  import type { ShareDTO, ShareFileEntry, ShareFolderDiffDTO } from '../../types/community';

  let {
    share,
    onSource,
    canModerate = false,
    onClose = () => {},
    onEdit = (_s: ShareDTO) => {},
    onRefresh = () => {},
    onOpenDownloads = () => {},
    onWatch = undefined as ((s: ShareDTO, relPath?: string) => void) | undefined,
    onToast = (_msg: string) => {}
  }: {
    share: ShareDTO;
    canModerate?: boolean;
    onSource?: (s:ShareDTO)=>void;
    onClose: () => void;
    onEdit: (s: ShareDTO) => void;
    onRefresh: () => void;
    onOpenDownloads?: () => void;
    onWatch?: (s: ShareDTO, relPath?: string) => void;
    onToast: (msg: string) => void;
  } = $props();

  let files = $state<ShareFileEntry[]>([]);
  let expanded = $state<Set<string>>(new Set());
  let lastShareId = '';
  let isLoadingFiles = $state(false);
  let destPath = $state('');
  let coverUrl = $state('');
  let isDownloading = $state(false);
  let errorMsg = $state('');
  let selectMode = $state(false);
  let selectedFiles = $state<Set<string>>(new Set());
  let localDiff = $state<ShareFolderDiffDTO | null>(null);
  let isCheckingDiff = $state(false);
  let isReindexing = $state(false);
  let isReconnecting = $state(false);

  let fileTree = $derived(buildShareFileTree(files));
  let allDirIds = $derived(collectAllDirIds(fileTree));
  let allExpanded = $derived(allDirIds.length > 0 && expanded.size >= allDirIds.length);
  let needsFullList = $derived(files.length < share.fileCount || (!share.localPath && files.length === 0));
  let activeDownload = $derived(downloadsStore.getDownloadForShare(share.shareId, share.manifestHash));
  let activeIndexTask = $derived(
    communityStore.indexTasks.find((t) => t.status === 'indexing' && t.roomId === share.roomId && t.localPath === share.localPath) ?? null
  );
  let selectedBytes = $derived.by(() => {
    if (!selectMode || selectedFiles.size === 0) return 0;
    let total = 0;
    for (const f of files) {
      if (selectedFiles.has(f.relPath)) total += f.size || 0;
    }
    return total;
  });
  let isPartialSelection = $derived(
    selectMode && selectedFiles.size > 0 && selectedFiles.size < files.length
  );
  let showReconnectHint = $derived(
    /turn|релей|relay/i.test(errorMsg || activeDownload?.errorMessage || '')
  );
  let hasPlayableVideo = $derived(
    Boolean(onWatch && (share.category === 'video' || files.some((f) => isVideoFilePath(f.relPath))))
  );
  let lastWatched = $derived(hasPlayableVideo ? getLastWatchedForShare(share.shareId) : null);
  let categoryDef = $derived(getCategoryDef(share.category, share.steamAppId));
  let metaEntries = $derived(getShareMetaEntries(share));
  let coverContainerClass = $derived(
    categoryDef.aspect === 'poster'
      ? 'w-full max-w-[240px] aspect-[2/3]'
      : categoryDef.aspect === 'square'
        ? 'w-full max-w-[280px] aspect-square'
        : 'w-full max-w-2xl aspect-[16/9]'
  );

  async function postToChat() {
    try {
      await CommunityAPI.PostShareToChat(share.roomId, share.shareId);
      onToast('Карточка отправлена в чат');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  $effect(() => {
    const s = share;
    const nextFiles = s.files || [];
    const switchedShare = s.shareId !== lastShareId;
    files = nextFiles;
    if (switchedShare) {
      lastShareId = s.shareId;
      selectMode = false;
      selectedFiles = new Set();
      localDiff = null;
      untrack(() => {
        expanded = defaultExpandedDirs(buildShareFileTree(nextFiles));
        if (s.isOwner && s.localPath && !s.driveOffline) {
          void checkLocalChanges(s.shareId);
        }
      });
    }
    if (s.customCoverHash) {
      const hash = s.customCoverHash;
      untrack(() => {
        communityStore.loadMedia(hash).then((u) => {
          coverUrl = u;
        });
      });
    } else if (s.steamHeaderUrl) {
      coverUrl = s.steamHeaderUrl;
    } else if (s.steamAppId > 0) {
      coverUrl = `https://cdn.akamai.steamstatic.com/steam/apps/${s.steamAppId}/header.jpg`;
    } else {
      coverUrl = '';
    }
  });

  function formatBytes(bytes: number): string {
    if (!bytes) return '0 Б';
    const units = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'];
    let i = 0;
    let v = bytes;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
  }

  function toggleDir(id: string) {
    const next = new Set(expanded);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    expanded = next;
  }

  function toggleExpandAll() {
    if (allExpanded) {
      expanded = new Set();
    } else {
      expanded = new Set(allDirIds);
    }
  }

  async function loadFullFiles() {
    isLoadingFiles = true;
    errorMsg = '';
    try {
      const m = await CommunityAPI.FetchShareManifestDetails(share.roomId, share.shareId);
      if (m?.files) files = m.files;
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isLoadingFiles = false;
    }
  }

  async function pickDest() {
    try {
      const d = await AppAPI.SelectDirectory();
      if (d) destPath = d;
    } catch {}
  }

  async function checkLocalChanges(shareId: string) {
    isCheckingDiff = true;
    try {
      const diff = (await CommunityAPI.CheckCommunityShareChanges(shareId)) as ShareFolderDiffDTO | null;
      if (lastShareId === shareId && diff) {
        localDiff = diff;
      }
    } catch {
      // ignore non-owner or offline errors
    } finally {
      isCheckingDiff = false;
    }
  }

  async function reindexShare() {
    isReindexing = true;
    errorMsg = '';
    try {
      await CommunityAPI.ReindexSharedFolder(share.roomId, share.shareId, false);
      onToast('Запущена переиндексация файлов');
      localDiff = null;
      void communityStore.refreshIndexTasks(share.roomId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isReindexing = false;
    }
  }

  async function reconnectRelayed() {
    isReconnecting = true;
    try {
      const n = await CommunityAPI.ReconnectRelayedRoomPeers(share.roomId);
      onToast(n > 0 ? `Переподключение запущено (${n})` : 'Релей-пиры не найдены');
    } catch (e: any) {
      onToast(e?.message || String(e));
    } finally {
      isReconnecting = false;
    }
  }

  async function toggleSelectMode() {
    if (!selectMode) {
      if (needsFullList) {
        await loadFullFiles();
      }
      selectMode = true;
      selectedFiles = new Set(files.map((f) => f.relPath));
    } else {
      selectMode = false;
      selectedFiles = new Set();
    }
  }

  function toggleFileSelection(relPath: string) {
    const next = new Set(selectedFiles);
    if (next.has(relPath)) next.delete(relPath);
    else next.add(relPath);
    selectedFiles = next;
  }

  function toggleDirSelection(dirPath: string) {
    const prefix = dirPath + '/';
    const dirFiles = files.filter((f) => f.relPath.startsWith(prefix)).map((f) => f.relPath);
    if (dirFiles.length === 0) return;
    const allSelected = dirFiles.every((p) => selectedFiles.has(p));
    const next = new Set(selectedFiles);
    if (allSelected) {
      for (const p of dirFiles) next.delete(p);
    } else {
      for (const p of dirFiles) next.add(p);
    }
    selectedFiles = next;
  }

  function selectAllFiles() {
    selectedFiles = new Set(files.map((f) => f.relPath));
  }

  function clearSelectedFiles() {
    selectedFiles = new Set();
  }

  async function startDownload() {
    if (selectMode && selectedFiles.size === 0) {
      errorMsg = 'Выберите хотя бы один файл для скачивания';
      return;
    }
    isDownloading = true;
    errorMsg = '';
    try {
      const sel = isPartialSelection ? Array.from(selectedFiles) : undefined;
      await downloadsStore.startP2P(share.roomId, share.shareId, destPath, sel);
      onToast(
        sel
          ? `Выборочная загрузка «${share.title}» (${sel.length} ф.) добавлена в очередь`
          : `Загрузка «${share.title}» добавлена в очередь`
      );
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isDownloading = false;
    }
  }

  async function toggleSeeding() {
    try {
      await CommunityAPI.ToggleShareSeeding(share.shareId, !share.isSeeding);
      onRefresh();
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  async function deleteShare() {
    try {
      await CommunityAPI.DeleteSharedFolder(share.roomId, share.shareId);
      onRefresh();
      onClose();
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }
</script>

<div class="h-full w-full overflow-y-auto custom-scrollbar">
  <div class="w-full max-w-5xl px-6 py-5 lg:px-8 pb-16 space-y-6">
    <!-- Top Bar -->
    <div class="flex items-center justify-between gap-3">
      <button
        type="button"
        onclick={onClose}
        class="inline-flex items-center gap-1.5 text-xs text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        <ArrowLeft size={14} />
        <span>Назад</span>
      </button>

      <div class="flex items-center gap-1.5">
        <button
          type="button"
          onclick={postToChat}
          title="Отправить карточку в чат комнаты"
          aria-label="Отправить в чат"
          class="h-8 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
        >
          <PaperPlaneRight size={13} />
          <span>В чат</span>
        </button>
        {#if share.isOwner}
          <button
            type="button"
            onclick={() => onEdit(share)}
            class="h-8 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
          >
            <PencilSimple size={14} />
            <span>Редактировать</span>
          </button>
        {/if}
        <button
          type="button"
          onclick={deleteShare}
          title={share.isOwner || canModerate ? 'Удалить из комнаты (для всех)' : 'Скрыть локально'}
          aria-label={share.isOwner || canModerate ? 'Удалить из комнаты' : 'Скрыть локально'}
          class="h-8 px-3 rounded-none bg-white/[0.04] text-xs text-white/45 hover:text-rose-300 hover:bg-rose-500/15 flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
        >
          <Trash size={14} />
          <span>{share.isOwner || canModerate ? 'Удалить' : 'Скрыть'}</span>
        </button>
      </div>
    </div>

    <!-- Main 2-Column Content -->
    <div class="grid grid-cols-1 lg:grid-cols-[minmax(0,1fr)_300px] gap-8 items-start">
      <!-- Left Column: Title, Cover, Description, Files -->
      <div class="space-y-5 min-w-0">
        <div class="space-y-2.5">
          <h3 class="text-xl font-semibold text-white tracking-tight">{share.title}</h3>

          <div class="flex flex-wrap items-center gap-1.5 text-[11.5px] text-white/70">
            <span class="px-2 py-0.5 rounded-none bg-white/[0.06] inline-flex items-center gap-1 text-white/80">
              <CategoryIcon category={share.category} steamAppId={share.steamAppId} size={12} />
              <span>{categoryDef.shortLabel}{#if share.meta?.subcategory} / {share.meta.subcategory}{/if}</span>
            </span>
            {#if share.version}
              <span class="px-2 py-0.5 rounded-none bg-white/[0.05] font-mono">{share.version}</span>
            {/if}
            <span class="px-2 py-0.5 rounded-none bg-white/[0.05] font-mono tabular-nums">{formatBytes(share.totalBytes)}</span>
            <span class="px-2 py-0.5 rounded-none bg-white/[0.05] tabular-nums">{share.fileCount} {pluralizeRu(share.fileCount, 'файл', 'файла', 'файлов')}</span>
            <span class="px-2 py-0.5 rounded-none bg-white/[0.05] flex items-center gap-1 tabular-nums">
              <Users size={12} class="text-accent" />
              <span>Сидеры: {share.onlineSeeders}</span>
            </span>
          </div>

          {#if share.tags?.length}
            <div class="flex flex-wrap gap-1.5">
              {#each share.tags as tag}
                <span class="px-2 py-0.5 rounded-none bg-white/[0.04] text-[11px] text-white/50">
                  {tag}
                </span>
              {/each}
            </div>
          {/if}
        </div>

        {#if coverUrl}
          <div class="{coverContainerClass} rounded-none overflow-hidden bg-white/[0.03]">
            <img src={coverUrl} alt={share.title} class="w-full h-full object-cover" />
          </div>
        {/if}

        {#if metaEntries.length > 0}
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-2 py-2.5 border-y border-white/[0.06]">
            {#each metaEntries as entry (entry.key)}
              <div class="min-w-0">
                <div class="text-[10.5px] text-white/40 uppercase tracking-wider">{entry.label}</div>
                <div class="text-[12.5px] text-white/85 truncate mt-0.5" title={entry.value}>{entry.value}</div>
              </div>
            {/each}
          </div>
        {/if}

        {#if share.description}
          <p class="text-[13px] text-white/75 leading-relaxed whitespace-pre-wrap">{share.description}</p>
        {/if}

        {#key share.shareId + share.manifestHash}
          <ShareQuality {share} {onSource} />
        {/key}

        <div class="space-y-2 pt-1">
          <div class="flex items-center justify-between gap-3">
            <span class="text-[11px] font-medium uppercase tracking-wider text-white/45 tabular-nums">
              Содержимое ({files.length > 0 && files.length < share.fileCount
                ? `${files.length} из ${share.fileCount}`
                : files.length || share.fileCount})
            </span>
            <div class="flex items-center gap-3">
              {#if !share.localPath && share.fileCount > 1}
                <button
                  type="button"
                  onclick={toggleSelectMode}
                  class="text-xs inline-flex items-center gap-1 transition-colors duration-150 cursor-pointer {selectMode
                    ? 'text-accent font-medium'
                    : 'text-white/45 hover:text-white'}"
                >
                  <CheckSquare size={12} />
                  <span>{selectMode ? 'Готово' : 'Выбрать файлы'}</span>
                </button>
              {/if}
              {#if allDirIds.length > 0}
                <button
                  type="button"
                  onclick={toggleExpandAll}
                  class="text-xs text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
                >
                  {allExpanded ? 'Свернуть всё' : 'Развернуть всё'}
                </button>
              {/if}
              {#if needsFullList}
                <button
                  type="button"
                  onclick={loadFullFiles}
                  disabled={isLoadingFiles}
                  class="text-xs text-accent hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-50"
                >
                  {isLoadingFiles ? 'Загрузка...' : 'Запросить список'}
                </button>
              {/if}
            </div>
          </div>

          {#if selectMode && files.length > 0}
            <div class="flex items-center justify-between gap-2 px-3 py-1.5 rounded-none bg-white/[0.04] text-[11px]">
              <span class="font-mono tabular-nums text-white/75">
                Выбрано: {selectedFiles.size} / {files.length} · {formatBytes(selectedBytes)}
              </span>
              <div class="flex items-center gap-2.5">
                <button
                  type="button"
                  onclick={selectAllFiles}
                  class="text-white/55 hover:text-white cursor-pointer"
                >
                  Выбрать все
                </button>
                <button
                  type="button"
                  onclick={clearSelectedFiles}
                  class="text-white/55 hover:text-white cursor-pointer"
                >
                  Сбросить
                </button>
              </div>
            </div>
          {/if}

          {#if files.length > 0}
            <ShareFileTree
              tree={fileTree}
              {expanded}
              selectable={selectMode}
              {selectedFiles}
              onToggleDir={toggleDir}
              onToggleFile={toggleFileSelection}
              onToggleDirSelect={toggleDirSelection}
              onPlayFile={onWatch ? (relPath) => onWatch(share, relPath) : undefined}
              {formatBytes}
            />
          {:else}
            <div class="text-xs text-white/35">
              {share.localPath ? 'Список файлов недоступен.' : 'Нажмите «Запросить список», чтобы увидеть файлы раздачи.'}
            </div>
          {/if}
        </div>
      </div>

      <!-- Right Column: Actions, Destination/Seeding, Metadata -->
      <div class="space-y-5">
        {#if hasPlayableVideo && onWatch}
          <button
            type="button"
            onclick={() => onWatch(share, lastWatched?.relPath)}
            class="w-full h-10 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 flex items-center justify-center gap-2 transition-colors duration-150 cursor-pointer"
          >
            <Play size={15} weight="fill" />
            <span>
              {lastWatched ? `Продолжить · ${formatPlayerTime(lastWatched.time)}` : 'Смотреть'}
            </span>
          </button>
        {/if}

        {#if activeDownload && !share.localPath}
          {@const isActiveDl = activeDownload.status === 'downloading' || activeDownload.status === 'scanning'}
          {@const isPausedDl = activeDownload.status === 'paused'}
          {@const isFailedDl = activeDownload.status === 'failed'}
          {@const dlPct = Math.min(100, Math.max(0, activeDownload.progressPercent || 0))}
          {@const dlStatusLabel = isFailedDl
            ? 'Ошибка'
            : isPausedDl
              ? 'На паузе'
              : activeDownload.status === 'queued'
                ? 'В очереди'
                : 'Скачивание'}
          {@const dlBarClass = isFailedDl ? 'bg-rose-500' : isPausedDl ? 'bg-amber-400/80' : 'bg-accent'}
          <div class="rounded-none border border-white/[0.08] bg-white/[0.03] p-4 space-y-2.5">
            <div class="flex items-center justify-between gap-2 text-xs">
              <span class="font-medium {isFailedDl ? 'text-rose-300' : isPausedDl ? 'text-amber-300/90' : isActiveDl ? 'text-accent' : 'text-white/75'}">
                {dlStatusLabel}
              </span>
              <span class="font-mono tabular-nums text-white/85">{dlPct.toFixed(1)}%</span>
            </div>

            <div class="h-1.5 rounded-none bg-white/[0.08] overflow-hidden">
              <div class="h-full transition-all duration-200 {dlBarClass}" style="width: {dlPct}%"></div>
            </div>

            <div class="flex items-center justify-between gap-2 text-[11px] font-mono tabular-nums text-white/50">
              <span>{formatBytes(activeDownload.downloadedBytes)} / {formatBytes(activeDownload.totalBytes || share.totalBytes)}</span>
              {#if isActiveDl && activeDownload.speedBytesPerSec > 0}
                <span class="text-white/75">
                  {formatSpeedRu(activeDownload.speedBytesPerSec)}{#if activeDownload.etaSeconds > 0} · {formatEta(activeDownload.etaSeconds)}{/if}
                </span>
              {/if}
            </div>

            {#if isFailedDl && activeDownload.errorMessage}
              <div class="text-[11px] text-rose-300 break-words">{activeDownload.errorMessage}</div>
            {:else if activeDownload.currentFile}
              <div class="text-[11px] text-white/45 truncate" title={activeDownload.currentFile}>
                {activeDownload.currentFile}
              </div>
            {/if}

            <div class="flex items-center gap-1.5 pt-0.5">
              {#if isActiveDl}
                <button
                  type="button"
                  onclick={() => downloadsStore.pause(activeDownload!.downloadId)}
                  class="flex-1 h-8 px-2.5 rounded-none bg-white/[0.07] hover:bg-white/[0.12] text-xs text-white flex items-center justify-center gap-1.5 transition-colors duration-150 cursor-pointer"
                >
                  <Pause size={13} weight="fill" />
                  <span>Пауза</span>
                </button>
              {:else}
                <button
                  type="button"
                  onclick={() => downloadsStore.resume(activeDownload!.downloadId)}
                  class="flex-1 h-8 px-2.5 rounded-none bg-white text-canvas hover:bg-white/90 text-xs font-medium flex items-center justify-center gap-1.5 transition-colors duration-150 cursor-pointer"
                >
                  <Play size={13} weight="fill" />
                  <span>Продолжить</span>
                </button>
              {/if}
              <button
                type="button"
                onclick={() => downloadsStore.cancel(activeDownload!.downloadId)}
                title="Отменить загрузку"
                aria-label="Отменить загрузку"
                class="h-8 w-8 rounded-none bg-white/[0.05] hover:bg-rose-500/20 text-white/55 hover:text-rose-300 flex items-center justify-center transition-colors duration-150 cursor-pointer flex-shrink-0"
              >
                <X size={13} />
              </button>
              <button
                type="button"
                onclick={onOpenDownloads}
                title="Открыть в Загрузках"
                class="h-8 px-2.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white flex items-center gap-1 transition-colors duration-150 cursor-pointer flex-shrink-0"
              >
                <ArrowSquareOut size={13} />
                <span>Загрузки</span>
              </button>
            </div>
          </div>
        {:else if !share.localPath}
          <button
            type="button"
            disabled={isDownloading || (selectMode && selectedFiles.size === 0)}
            onclick={startDownload}
            class="w-full h-10 rounded-none {hasPlayableVideo ? 'bg-white/[0.08] hover:bg-white/[0.12] text-white' : 'bg-white text-canvas hover:bg-white/90'} text-xs font-medium flex items-center justify-center gap-2 disabled:opacity-50 transition-colors duration-150 cursor-pointer"
          >
            <DownloadSimple size={15} weight="bold" />
            <span>
              {#if isDownloading}
                Запуск...
              {:else if isPartialSelection}
                Скачать выбранное ({selectedFiles.size} · {formatBytes(selectedBytes)})
              {:else}
                Скачать
              {/if}
            </span>
          </button>
        {:else}
          <button
            type="button"
            onclick={() => AppAPI.OpenLocalFolder(share.localPath!)}
            class="w-full h-10 rounded-none bg-white/[0.08] hover:bg-white/[0.12] text-white text-xs font-medium flex items-center justify-center gap-2 transition-colors duration-150 cursor-pointer"
          >
            <FolderOpen size={15} />
            <span>Открыть папку</span>
          </button>
        {/if}

        {#if errorMsg}
          <div class="px-3.5 py-2.5 rounded-none bg-rose-500/10 text-xs text-rose-300 space-y-2">
            <div>{errorMsg}</div>
            {#if showReconnectHint}
              <button
                type="button"
                disabled={isReconnecting}
                onclick={reconnectRelayed}
                class="h-7 px-2.5 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-[11px] font-medium inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <ArrowsClockwise size={12} class={isReconnecting ? 'animate-spin' : ''} />
                <span>Переподключить P2P</span>
              </button>
            {/if}
          </div>
        {:else if showReconnectHint}
          <button
            type="button"
            disabled={isReconnecting}
            onclick={reconnectRelayed}
            class="w-full h-8 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white/85 text-xs font-medium inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
          >
            <ArrowsClockwise size={13} class={isReconnecting ? 'animate-spin' : ''} />
            <span>Переподключить P2P</span>
          </button>
        {/if}

        {#if share.localPath}
          <div class="space-y-2.5">
            <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">Локальная копия</div>
            <div class="text-xs font-mono text-white/75 break-all">{share.localPath}</div>
            {#if share.driveOffline}
              <div class="text-xs text-amber-300/85">
                Диск отключён — раздача на паузе до подключения накопителя
              </div>
            {/if}
            {#if share.isOwner && !share.driveOffline}
              {#if activeIndexTask}
                <div class="px-3 py-2 rounded-none bg-white/[0.04] space-y-1.5 text-[11px]">
                  <div class="flex items-center justify-between text-white/75">
                    <span>Индексация…</span>
                    <span class="font-mono tabular-nums">{Math.round(activeIndexTask.progressPercent || 0)}%</span>
                  </div>
                  <div class="h-1 bg-white/[0.08] overflow-hidden">
                    <div class="h-full bg-accent transition-all" style="width: {Math.min(100, activeIndexTask.progressPercent || 0)}%"></div>
                  </div>
                </div>
              {:else if localDiff?.hasChanges}
                <div class="px-3 py-2.5 rounded-none bg-white/[0.05] space-y-2 text-[11.5px]">
                  <div class="text-white/85">
                    Папка изменена:
                    <span class="font-mono tabular-nums text-white/65 ml-1">
                      {#if localDiff.addedFiles > 0}+{localDiff.addedFiles} {/if}
                      {#if localDiff.removedFiles > 0}-{localDiff.removedFiles} {/if}
                      {#if localDiff.modifiedFiles > 0}~{localDiff.modifiedFiles}{/if}
                    </span>
                  </div>
                  <button
                    type="button"
                    disabled={isReindexing}
                    onclick={reindexShare}
                    class="w-full h-8 rounded-none bg-white text-canvas hover:bg-white/90 text-xs font-medium inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
                  >
                    <ArrowsClockwise size={13} class={isReindexing ? 'animate-spin' : ''} />
                    <span>Переиндексировать</span>
                  </button>
                </div>
              {:else}
                <button
                  type="button"
                  disabled={isReindexing || isCheckingDiff}
                  onclick={reindexShare}
                  class="w-full h-8 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white inline-flex items-center justify-center gap-1.5 transition-colors cursor-pointer disabled:opacity-50"
                >
                  <ArrowsClockwise size={13} class={isReindexing || isCheckingDiff ? 'animate-spin' : ''} />
                  <span>Обновить файлы</span>
                </button>
              {/if}
            {/if}
            <div class="flex items-center justify-between pt-1">
              <span class="text-xs text-white/70">Раздавать комнате</span>
              <button
                type="button"
                onclick={toggleSeeding}
                aria-label="Переключить раздачу"
                aria-pressed={share.isSeeding}
                class="w-10 h-5 rounded-none transition-colors duration-150 relative cursor-pointer flex-shrink-0 {share.isSeeding
                  ? 'bg-accent'
                  : 'bg-white/[0.12]'}"
              >
                <span
                  class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {share.isSeeding
                    ? 'left-[23px]'
                    : 'left-[3px]'}"
                ></span>
              </button>
            </div>
          </div>
        {:else}
          <div class="space-y-1.5">
            <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Папка сохранения</span>
            <div class="flex gap-2">
              <input
                type="text"
                readonly
                value={destPath}
                placeholder="По умолчанию из настроек"
                class="flex-1 min-w-0 h-9 px-3 rounded-none bg-white/[0.04] text-xs text-white placeholder:text-white/30 focus:outline-none"
              />
              <button
                type="button"
                onclick={pickDest}
                aria-label="Выбрать папку"
                class="h-9 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer flex-shrink-0"
              >
                <FolderOpen size={15} />
              </button>
            </div>
          </div>
        {/if}

        <div class="space-y-2.5 text-xs">
          <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">Информация</div>
          <div class="flex items-center justify-between gap-3">
            <span class="text-white/40">Автор</span>
            <span class="text-white/85 truncate">{share.ownerNickname || (share.ownerPeerId || '').slice(0, 10)}</span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="text-white/40">Сидеры</span>
            <span class="font-mono tabular-nums text-accent">{share.onlineSeeders}</span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="text-white/40">Размер</span>
            <span class="font-mono tabular-nums text-white/80">{formatBytes(share.totalBytes)}</span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="text-white/40">Файлы</span>
            <span class="font-mono tabular-nums text-white/80">{share.fileCount}</span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="text-white/40">BLAKE3</span>
            <span class="font-mono text-white/65">{(share.manifestHash || '').slice(0, 12)}…</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</div>
