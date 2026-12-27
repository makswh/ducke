<script lang="ts">
  import { ArrowLeft, FolderOpen, Image as ImageIcon, MagnifyingGlass } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import type { ShareDTO } from '../../types/community';

  let replaceFiles = $state(false);
  let {
    roomId,
    editingShare = null as ShareDTO | null,
    onClose = () => {},
    onSaved = () => {},
    onIndexStarted = (_taskId: string) => {}
  }: {
    roomId: string;
    editingShare?: ShareDTO | null;
    onClose: () => void;
    onSaved: () => void;
    onIndexStarted?: (taskId: string) => void;
  } = $props();

  let localPath = $state('');
  let title = $state('');
  let version = $state('');
  let description = $state('');
  let tagsInput = $state('');
  let steamAppId = $state(0);
  let steamQuery = $state('');
  let steamResults = $state<any[]>([]);
  let customCoverPath = $state('');
  let postInChat = $state(true);
  let isBusy = $state(false);
  let errorMsg = $state('');

  $effect(() => {
    if (editingShare) {
      title = editingShare.title;
      version = editingShare.version;
      description = editingShare.description;
      tagsInput = (editingShare.tags || []).join(', ');
      steamAppId = editingShare.steamAppId || 0;
      localPath = editingShare.localPath || '';
    }
  });

  async function pickFolder() {
    try {
      const dir = await AppAPI.SelectDirectory();
      if (dir) {
        localPath = dir;
        if (!title) {
          const parts = dir.split(/[\\/]/).filter(Boolean);
          title = parts[parts.length - 1] || '';
        }
      }
    } catch {}
  }

  async function pickCover() {
    try {
      const p = await AppAPI.SelectImageFile();
      if (p) customCoverPath = p;
    } catch {}
  }

  async function searchSteam() {
    if (!steamQuery.trim()) return;
    try {
      const list = await AppAPI.SearchSteamForShare(steamQuery.trim());
      steamResults = Array.isArray(list) ? list : [];
    } catch {}
  }

  async function handleSave() {
    if ((!editingShare || replaceFiles) && !localPath) {
      errorMsg = 'Выберите локальную папку';
      return;
    }
    if (!title.trim()) {
      errorMsg = 'Укажите название раздачи';
      return;
    }
    isBusy = true;
    errorMsg = '';
    const tags = tagsInput
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    try {
      if (editingShare && !replaceFiles) {
        await AppAPI.UpdateSharedFolder({
          shareId: editingShare.shareId,
          roomId,
          title: title.trim(),
          description: description.trim(),
          version: version.trim(),
          tags,
          steamAppId,
          customCoverPath
        });
        onSaved();
        onClose();
      } else {
        const task = await AppAPI.StartSharedFolderIndex({
          replaceShareId: editingShare?.shareId,
          roomId,
          localPath,
          title: title.trim(),
          description: description.trim(),
          version: version.trim(),
          tags,
          steamAppId,
          customCoverPath,
          postInChat
        });
        onIndexStarted(task.taskId);
        onClose();
      }
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isBusy = false;
    }
  }
</script>

<div class="h-full w-full overflow-y-auto custom-scrollbar">
  <div class="w-full max-w-2xl px-6 py-5 lg:px-8 pb-16 space-y-5">
    <div class="space-y-3">
      <button
        type="button"
        onclick={onClose}
        class="inline-flex items-center gap-1.5 text-xs text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        <ArrowLeft size={14} />
        <span>Назад</span>
      </button>

      <div class="space-y-1">
        <h3 class="text-lg font-semibold text-white tracking-tight">
          {editingShare ? 'Редактировать раздачу' : 'Поделиться папкой'}
        </h3>
        <p class="text-xs text-white/40">
          {editingShare
            ? 'Обновите описание, версию, теги или обложку раздачи'
            : 'Файлы будут проиндексированы локально (BLAKE3) и доступны участникам комнаты напрямую по P2P'}
        </p>
      </div>
    </div>

    {#if errorMsg}
      <div class="px-3.5 py-2.5 rounded-[8px] bg-rose-500/10 text-xs text-rose-300">
        {errorMsg}
      </div>
    {/if}

    {#if editingShare}
      <button
        type="button"
        data-nav-item
        onclick={() => (replaceFiles = !replaceFiles)}
        aria-pressed={replaceFiles}
        class="flex items-center gap-2.5 text-xs text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        <span
          class="w-10 h-5 rounded-full transition-colors duration-150 relative flex-shrink-0 {replaceFiles
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {replaceFiles
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </span>
        <span>Опубликовать обновлённые файлы этой раздачи</span>
      </button>
    {/if}
    {#if !editingShare || replaceFiles}
      <div class="space-y-1.5">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Локальная папка</span>
        <div class="flex gap-2">
          <input
            type="text"
            readonly
            value={localPath}
            placeholder="Выберите папку..."
            class="flex-1 h-9 px-3 rounded-[6px] bg-white/[0.04] text-xs text-white placeholder:text-white/30 focus:outline-none"
          />
          <button
            type="button"
            onclick={pickFolder}
            class="h-9 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
          >
            <FolderOpen size={14} class="text-white/60" />
            <span>Обзор</span>
          </button>
        </div>
      </div>
    {/if}

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <label class="sm:col-span-2 space-y-1.5">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Название</span>
        <input
          type="text"
          bind:value={title}
          placeholder="Название сборки, файлов или игры"
          class="w-full h-9 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
      </label>
      <label class="space-y-1.5">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Версия / билд</span>
        <input
          type="text"
          bind:value={version}
          placeholder="v1.0"
          class="w-full h-9 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
      </label>
    </div>

    <label class="block space-y-1.5">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Описание и заметки</span>
      <textarea
        bind:value={description}
        rows="4"
        placeholder="Описание, заметки, инструкция..."
        class="w-full px-3 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-none"
      ></textarea>
    </label>

    <label class="block space-y-1.5">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Теги (через запятую)</span>
      <input
        type="text"
        bind:value={tagsInput}
        placeholder="Portable, С модами, Co-op"
        class="w-full h-9 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
      />
    </label>

    <div class="space-y-2">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Привязка к Steam AppID (опционально)</span>
      <div class="flex gap-2">
        <div class="relative flex-1">
          <MagnifyingGlass size={14} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/35" />
          <input
            type="text"
            bind:value={steamQuery}
            onkeydown={(e) => e.key === 'Enter' && searchSteam()}
            placeholder="Найти игру в Steam..."
            class="w-full h-9 pl-9 pr-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
          />
        </div>
        <button
          type="button"
          onclick={searchSteam}
          class="h-9 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white transition-colors duration-150 cursor-pointer"
        >
          Поиск
        </button>
        {#if steamAppId > 0}
          <span class="h-9 px-2.5 rounded-[6px] bg-accent/15 text-[11.5px] font-mono text-accent flex items-center tabular-nums">
            #{steamAppId}
          </span>
        {/if}
      </div>
      {#if steamResults.length > 0}
        <div class="rounded-[8px] bg-white/[0.03] p-1 space-y-0.5 max-h-48 overflow-y-auto custom-scrollbar">
          {#each steamResults as item}
            <button
              type="button"
              onclick={() => {
                steamAppId = item.appId;
                if (!title.trim()) title = item.title;
                steamResults = [];
              }}
              class="w-full px-3 py-2 rounded-[6px] flex items-center justify-between text-left hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
            >
              <span class="text-xs text-white/90 truncate">{item.title}</span>
              <span class="text-[11px] font-mono text-white/40 tabular-nums">{item.appId}</span>
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <div class="flex flex-wrap items-center justify-between gap-3 pt-1">
      <button
        type="button"
        onclick={pickCover}
        class="h-8 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
      >
        <ImageIcon size={14} class="text-white/55" />
        <span>{customCoverPath ? 'Обложка выбрана' : 'Своя обложка (≤ 512 КБ)'}</span>
      </button>

      {#if !editingShare}
        <button
          type="button"
          onclick={() => (postInChat = !postInChat)}
          aria-pressed={postInChat}
          class="flex items-center gap-2.5 text-xs text-white/70 hover:text-white transition-colors duration-150 cursor-pointer"
        >
          <span>Отправить карточку в чат</span>
          <span
            class="w-10 h-5 rounded-full transition-colors duration-150 relative flex-shrink-0 {postInChat
              ? 'bg-accent'
              : 'bg-white/[0.10]'}"
          >
            <span
              class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {postInChat
                ? 'left-[22px]'
                : 'left-[3px]'}"
            ></span>
          </span>
        </button>
      {/if}
    </div>

    <div class="flex items-center gap-2 pt-2">
      <button
        type="button"
        disabled={isBusy}
        onclick={handleSave}
        class="h-9 px-5 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-50 transition-colors duration-150 cursor-pointer"
      >
        {isBusy ? 'Индексация...' : editingShare ? 'Сохранить' : 'Опубликовать'}
      </button>
      <button
        type="button"
        onclick={onClose}
        class="h-9 px-4 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Отмена
      </button>
    </div>
  </div>
</div>
