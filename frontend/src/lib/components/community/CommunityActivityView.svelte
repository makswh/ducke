<script lang="ts">
  import {
    ArrowsLeftRight,
    FolderSimple,
    X,
    Trash,
    ArrowSquareOut,
    Stop,
    Pause,
    Play,
    DownloadSimple
  } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { peerColorForTheme, peerInitials, formatBytes } from '../../utils/communityFormat';
  import { formatSpeedRu, formatEta } from '../../utils/downloadFormatters';
  import type { IndexTaskDTO, UploadSessionDTO } from '../../types/community';

  let {
    roomId,
    onOpenShareById = (_shareId: string) => {},
    onOpenDownloads = () => {},
    onToast = (_msg: string) => {}
  }: {
    roomId: string;
    onOpenShareById: (shareId: string) => void;
    onOpenDownloads?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  let hasFinishedTasks = $derived(communityStore.indexTasks.some((t) => t.status !== 'indexing'));
  let isLight = $derived(themeStore.resolvedTheme === 'light');
  let hasInactiveUploads = $derived(communityStore.roomUploads.some((u) => !u.active));
  let roomDownloads = $derived(downloadsStore.getP2PDownloadsForRoom(roomId));
  let totalDownloadSpeed = $derived(
    roomDownloads.reduce(
      (sum, d) => sum + (d.status === 'downloading' ? d.speedBytesPerSec || 0 : 0),
      0
    )
  );
  let totalUploadSpeed = $derived(
    communityStore.roomUploads.reduce((sum, u) => sum + (u.active ? u.speedBps || 0 : 0), 0)
  );

  $effect(() => {
    const rid = roomId;
    if (!rid) return;
    const timer = setInterval(() => {
      if (communityStore.activeUploadsCount > 0 || communityStore.activeIndexingCount > 0) {
        communityStore.refreshRoomUploads(rid);
        communityStore.refreshIndexTasks(rid);
      }
    }, 2000);
    return () => clearInterval(timer);
  });

  function taskStatusLabel(status: IndexTaskDTO['status']): string {
    switch (status) {
      case 'indexing':
        return 'Хэширование';
      case 'done':
        return 'Готово';
      case 'cancelled':
        return 'Отменено';
      case 'error':
        return 'Ошибка';
    }
  }

  function taskStatusClass(status: IndexTaskDTO['status']): string {
    switch (status) {
      case 'indexing':
        return 'text-accent';
      case 'done':
        return 'text-white/55';
      case 'cancelled':
        return 'text-white/40';
      case 'error':
        return 'text-rose-300';
    }
  }

  async function cancelTask(taskId: string) {
    try {
      await CommunityAPI.CancelCommunityIndexTask(taskId);
      await communityStore.refreshIndexTasks(roomId);
      onToast('Индексация отменена');
    } catch (e: any) {
      onToast(e?.message || 'Не удалось отменить задачу');
    }
  }

  async function clearTasks() {
    try {
      await CommunityAPI.ClearCommunityIndexTasks(roomId);
      await communityStore.refreshIndexTasks(roomId);
    } catch {}
  }

  async function clearUploads() {
    try {
      await CommunityAPI.ClearRoomUploadActivity(roomId);
      await communityStore.refreshRoomUploads(roomId);
    } catch {}
  }

  async function stopSeeding(u: UploadSessionDTO) {
    try {
      await CommunityAPI.ToggleShareSeeding(u.shareId, false);
      await Promise.all([
        communityStore.refreshRoomUploads(roomId),
        communityStore.refreshShares(roomId)
      ]);
      onToast(`Раздача «${u.title}» остановлена`);
    } catch (e: any) {
      onToast(e?.message || 'Не удалось остановить раздачу');
    }
  }

  function uploadPct(u: UploadSessionDTO): number {
    if (u.totalPieces > 0) {
      return Math.min(100, (u.piecesServed / u.totalPieces) * 100);
    }
    if (u.totalBytes > 0) {
      return Math.min(100, (u.uploadedBytes / u.totalBytes) * 100);
    }
    return 0;
  }
</script>

<div class="h-full overflow-y-auto custom-scrollbar px-6 py-4 space-y-6 max-w-3xl">
  <!-- Hashing / Indexing Tasks -->
  <section class="space-y-3">
    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <h3 class="text-[11px] font-medium uppercase tracking-wider text-white/40">Хэширование</h3>
        {#if communityStore.indexTasks.length > 0}
          <span class="text-[11px] font-mono tabular-nums text-white/30">
            {communityStore.indexTasks.length}
          </span>
        {/if}
      </div>
      {#if hasFinishedTasks}
        <button
          type="button"
          onclick={clearTasks}
          class="inline-flex items-center gap-1 text-[11.5px] text-white/40 hover:text-white/80 transition-colors duration-150 cursor-pointer"
        >
          <Trash size={12} />
          <span>Очистить</span>
        </button>
      {/if}
    </div>

    {#if communityStore.indexTasks.length === 0}
      <div class="py-6 text-[12.5px] text-white/35 flex items-center gap-2.5">
        <FolderSimple size={18} class="text-white/20 flex-shrink-0" />
        <span>Активных и завершённых процессов хэширования нет</span>
      </div>
    {:else}
      <div class="space-y-2">
        {#each communityStore.indexTasks as task (task.taskId)}
          <div class="rounded-none bg-white/[0.04] px-4 py-3 space-y-2">
            <div class="flex items-center justify-between gap-3">
              <div class="min-w-0 flex items-baseline gap-2.5">
                <span class="text-[13.5px] font-medium text-white truncate">{task.title}</span>
                <span class="text-[11.5px] flex-shrink-0 {taskStatusClass(task.status)}">
                  {taskStatusLabel(task.status)}
                </span>
              </div>

              <div class="flex items-center gap-1.5 flex-shrink-0">
                {#if task.status === 'indexing'}
                  <button
                    type="button"
                    onclick={() => cancelTask(task.taskId)}
                    class="h-7 px-2.5 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-[11.5px] text-white/75 hover:text-rose-200 inline-flex items-center gap-1 transition-colors duration-150 cursor-pointer"
                  >
                    <X size={12} />
                    <span>Отменить</span>
                  </button>
                {:else if task.status === 'done' && task.shareId}
                  <button
                    type="button"
                    onclick={() => onOpenShareById(task.shareId!)}
                    class="h-7 px-2.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white/80 hover:text-white inline-flex items-center gap-1 transition-colors duration-150 cursor-pointer"
                  >
                    <ArrowSquareOut size={12} />
                    <span>Открыть</span>
                  </button>
                {/if}
              </div>
            </div>

            {#if task.status === 'indexing'}
              <div class="h-1.5 rounded-none bg-white/[0.08] overflow-hidden">
                <div
                  class="h-full bg-accent transition-all duration-200"
                  style="width: {Math.min(100, Math.max(0, task.progressPercent))}%"
                ></div>
              </div>
              <div class="flex items-center justify-between gap-3 text-[11.5px] font-mono tabular-nums text-white/45">
                <span class="truncate text-white/40 font-sans">{task.currentFile || 'Подготовка файлов…'}</span>
                <span class="flex-shrink-0">
                  {task.progressPercent.toFixed(0)}% · {formatBytes(task.processedBytes)} / {formatBytes(task.totalBytes)}{#if task.speedBps > 0} · {formatBytes(task.speedBps)}/с{/if}
                </span>
              </div>
            {:else if task.status === 'done'}
              <div class="text-[11.5px] font-mono tabular-nums text-white/40 truncate">
                {formatBytes(task.totalBytes)} · {task.localPath}
              </div>
            {:else if task.status === 'error' && task.error}
              <div class="text-xs text-rose-300">{task.error}</div>
            {:else}
              <div class="text-[11.5px] text-white/35 truncate">{task.localPath}</div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <!-- Outgoing Peer Downloads (Incoming Transfers) -->
  <section class="space-y-3">
    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5">
        <h3 class="text-[11px] font-medium uppercase tracking-wider text-white/40">Скачиваете вы</h3>
        {#if totalDownloadSpeed > 0}
          <span class="text-[11px] font-mono tabular-nums text-accent">
            {formatSpeedRu(totalDownloadSpeed)}
          </span>
        {/if}
      </div>
      {#if roomDownloads.length > 0}
        <button
          type="button"
          onclick={onOpenDownloads}
          class="inline-flex items-center gap-1 text-[11.5px] text-white/40 hover:text-white/80 transition-colors duration-150 cursor-pointer"
        >
          <ArrowSquareOut size={12} />
          <span>Загрузки</span>
        </button>
      {/if}
    </div>

    {#if roomDownloads.length === 0}
      <div class="py-6 text-[12.5px] text-white/35 flex items-center gap-2.5">
        <DownloadSimple size={18} class="text-white/20 flex-shrink-0" />
        <span>Активных загрузок из этой комнаты нет</span>
      </div>
    {:else}
      <div class="space-y-2">
        {#each roomDownloads as dl (dl.downloadId)}
          {@const isActive = dl.status === 'downloading' || dl.status === 'scanning'}
          {@const isPaused = dl.status === 'paused'}
          {@const isFailed = dl.status === 'failed'}
          {@const dlPct = Math.min(100, Math.max(0, dl.progressPercent || 0))}
          {@const barClass = isFailed ? 'bg-rose-500' : isPaused ? 'bg-amber-400/80' : 'bg-accent'}
          <div class="rounded-none bg-white/[0.04] px-4 py-3 space-y-2">
            <div class="flex items-center justify-between gap-3">
              <div class="min-w-0 flex items-baseline gap-2.5">
                {#if dl.communityShareId}
                  <button
                    type="button"
                    onclick={() => onOpenShareById(dl.communityShareId!)}
                    class="text-[13.5px] font-medium text-white hover:text-accent transition-colors truncate cursor-pointer"
                  >
                    {dl.gameTitle}
                  </button>
                {:else}
                  <span class="text-[13.5px] font-medium text-white truncate">{dl.gameTitle}</span>
                {/if}
                <span class="text-[11.5px] flex-shrink-0 {isFailed ? 'text-rose-300' : isPaused ? 'text-amber-300/90' : isActive ? 'text-accent' : 'text-white/50'}">
                  {isFailed ? 'Ошибка' : isPaused ? 'Пауза' : dl.status === 'queued' ? 'В очереди' : 'Скачивание'}
                </span>
              </div>

              <div class="flex items-center gap-1.5 flex-shrink-0">
                {#if isActive && dl.speedBytesPerSec > 0}
                  <span class="text-[11.5px] font-mono tabular-nums text-accent mr-1">
                    {formatSpeedRu(dl.speedBytesPerSec)}{#if dl.etaSeconds > 0} · {formatEta(dl.etaSeconds)}{/if}
                  </span>
                {/if}
                {#if isActive}
                  <button
                    type="button"
                    onclick={() => downloadsStore.pause(dl.downloadId)}
                    title="Пауза"
                    aria-label="Пауза"
                    class="h-7 w-7 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white/75 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
                  >
                    <Pause size={12} weight="fill" />
                  </button>
                {:else}
                  <button
                    type="button"
                    onclick={() => downloadsStore.resume(dl.downloadId)}
                    title="Продолжить"
                    aria-label="Продолжить"
                    class="h-7 w-7 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white/75 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
                  >
                    <Play size={12} weight="fill" />
                  </button>
                {/if}
                <button
                  type="button"
                  onclick={() => downloadsStore.cancel(dl.downloadId)}
                  title="Отменить"
                  aria-label="Отменить"
                  class="h-7 w-7 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-white/60 hover:text-rose-200 flex items-center justify-center transition-colors duration-150 cursor-pointer"
                >
                  <X size={12} />
                </button>
              </div>
            </div>

            <div class="h-1.5 rounded-none bg-white/[0.08] overflow-hidden">
              <div class="h-full transition-all duration-200 {barClass}" style="width: {dlPct}%"></div>
            </div>

            <div class="flex items-center justify-between gap-3 text-[11.5px] font-mono tabular-nums text-white/40">
              <span class="truncate font-sans {isFailed ? 'text-rose-300' : 'text-white/45'}">
                {#if isFailed}
                  {dl.errorMessage || 'Сбой загрузки'}
                {:else}
                  {dl.currentFile || 'Подготовка…'}
                {/if}
              </span>
              <span class="flex-shrink-0">
                {dlPct.toFixed(1)}% · {formatBytes(dl.downloadedBytes)} / {formatBytes(dl.totalBytes)} · Сидеры: {dl.p2pSeeds || 0}
              </span>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <!-- Incoming Peer Downloads (Outgoing Uploads) -->
  <section class="space-y-3">
    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5">
        <h3 class="text-[11px] font-medium uppercase tracking-wider text-white/40">Загружают у вас</h3>
        {#if totalUploadSpeed > 0}
          <span class="text-[11px] font-mono tabular-nums text-accent">
            {formatBytes(totalUploadSpeed)}/с
          </span>
        {/if}
      </div>
      {#if hasInactiveUploads}
        <button
          type="button"
          onclick={clearUploads}
          class="inline-flex items-center gap-1 text-[11.5px] text-white/40 hover:text-white/80 transition-colors duration-150 cursor-pointer"
        >
          <Trash size={12} />
          <span>Очистить</span>
        </button>
      {/if}
    </div>

    {#if communityStore.roomUploads.length === 0}
      <div class="py-6 text-[12.5px] text-white/35 flex items-center gap-2.5">
        <ArrowsLeftRight size={18} class="text-white/20 flex-shrink-0" />
        <span>Сейчас никто не скачивает ваши раздачи</span>
      </div>
    {:else}
      <div class="space-y-2">
        {#each communityStore.roomUploads as u (u.sessionKey)}
          {@const color = peerColorForTheme(u.peerId, isLight)}
          {@const avatarHash = communityStore.peerAvatarHash(u.peerId)}
          {@const avatarUrl = avatarHash ? communityStore.mediaCache[avatarHash] : ''}
          {@const pct = uploadPct(u)}
          {@const done = u.totalPieces > 0 && u.piecesServed >= u.totalPieces}
          <div class="rounded-none bg-white/[0.04] px-4 py-3 space-y-2">
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-2.5 min-w-0">
                <div
                  class="w-7 h-7 squircle flex-shrink-0 overflow-hidden flex items-center justify-center select-none"
                  style={avatarUrl ? '' : `background-color: ${color}22; color: ${color}`}
                >
                  {#if avatarUrl}
                    <img src={avatarUrl} alt={u.peerNickname} class="w-full h-full object-cover" />
                  {:else}
                    <span class="text-[10px] font-semibold">{peerInitials(u.peerNickname)}</span>
                  {/if}
                </div>
                <div class="min-w-0 text-[13px] truncate">
                  <span class="font-medium" style="color: {color}">{u.peerNickname}</span>
                  <span class="text-white/40"> {u.active ? 'скачивает' : done ? 'скачал' : 'остановил'} </span>
                  <button
                    type="button"
                    onclick={() => onOpenShareById(u.shareId)}
                    class="text-white/90 hover:text-accent transition-colors cursor-pointer"
                  >
                    {u.title}
                  </button>
                </div>
              </div>

              <div class="flex items-center gap-2 flex-shrink-0">
                {#if u.active}
                  <span class="text-[11.5px] font-mono tabular-nums text-accent">
                    {formatBytes(u.speedBps)}/с
                  </span>
                  <button
                    type="button"
                    onclick={() => stopSeeding(u)}
                    title="Остановить раздачу"
                    class="h-7 px-2.5 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-[11.5px] text-white/75 hover:text-rose-200 inline-flex items-center gap-1 transition-colors duration-150 cursor-pointer"
                  >
                    <Stop size={11} weight="fill" />
                    <span>Стоп</span>
                  </button>
                {:else}
                  <span class="text-[11.5px] text-white/40">
                    {done ? 'Завершено' : 'Неактивно'}
                  </span>
                {/if}
              </div>
            </div>

            <div class="h-1.5 rounded-none bg-white/[0.08] overflow-hidden">
              <div
                class="h-full transition-all duration-200 {u.active ? 'bg-accent' : 'bg-white/35'}"
                style="width: {pct}%"
              ></div>
            </div>

            <div class="flex items-center justify-between gap-3 text-[11.5px] font-mono tabular-nums text-white/40">
              <span>{formatBytes(u.totalBytes > 0 ? Math.min(u.uploadedBytes, u.totalBytes) : u.uploadedBytes)} / {formatBytes(u.totalBytes)}</span>
              <span>{u.piecesServed}/{u.totalPieces} чанков</span>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </section>
</div>
