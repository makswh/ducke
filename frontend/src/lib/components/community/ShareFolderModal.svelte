<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ArrowLeft,
    FolderOpen,
    Image as ImageIcon,
    MagnifyingGlass,
    X
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import {
    SHARE_CATEGORIES,
    getCategoryDef,
    normalizeShareCategory
  } from '../../utils/communityCatalog';
  import CategoryIcon from './CategoryIcon.svelte';
  import type { MediaSearchResult, ShareCategory, ShareDTO } from '../../types/community';

  let {
    roomId,
    editingShare = null as ShareDTO | null,
    initialCategory = undefined as ShareCategory | undefined,
    initialSubcategory = undefined as string | undefined,
    onClose = () => {},
    onSaved = () => {},
    onIndexStarted = (_taskId: string) => {}
  }: {
    roomId: string;
    editingShare?: ShareDTO | null;
    initialCategory?: ShareCategory;
    initialSubcategory?: string;
    onClose: () => void;
    onSaved: () => void;
    onIndexStarted?: (taskId: string) => void;
  } = $props();

  let replaceFiles = $state(false);
  let localPath = $state('');
  let title = $state('');
  let version = $state('');
  let description = $state('');
  let tagsInput = $state('');
  let category = $state<ShareCategory>('game');
  let categoryTouched = $state(false);
  let meta = $state<Record<string, string>>({});
  let steamAppId = $state(0);
  let lastPresetKey = '';

  $effect(() => {
    if (editingShare) return;
    const key = `${initialCategory || ''}:${initialSubcategory || ''}`;
    if (key === lastPresetKey) return;
    lastPresetKey = key;
    if (initialCategory) {
      untrack(() => {
        category = initialCategory;
        categoryTouched = true;
        if (initialSubcategory) {
          meta = { ...meta, subcategory: initialSubcategory };
        }
      });
    }
  });

  let customCoverPath = $state('');
  let customCoverDataUrl = $state('');
  let customCoverUrl = $state('');
  let coverPreviewUrl = $state('');
  let clearCover = $state(false);
  let isDraggingCover = $state(false);

  let mediaQuery = $state('');
  let mediaResults = $state<MediaSearchResult[]>([]);
  let isSearchingMedia = $state(false);

  let postInChat = $state(true);
  let isBusy = $state(false);
  let errorMsg = $state('');
  let autoHint = $state('');
  let lastInitKey = '';

  let categoryDef = $derived(getCategoryDef(category));

  $effect(() => {
    const key = editingShare ? `${editingShare.shareId}:${editingShare.manifestHash}` : '';
    if (key === lastInitKey) return;
    lastInitKey = key;
    if (!editingShare) return;

    untrack(() => {
      title = editingShare.title;
      version = editingShare.version;
      description = editingShare.description;
      tagsInput = (editingShare.tags || []).join(', ');
      category = normalizeShareCategory(editingShare.category, editingShare.steamAppId);
      categoryTouched = true;
      meta = { ...(editingShare.meta || {}) };
      steamAppId = editingShare.steamAppId || 0;
      localPath = editingShare.localPath || '';
      clearCover = false;
      customCoverPath = '';
      customCoverDataUrl = '';
      customCoverUrl = '';
      if (editingShare.customCoverHash && communityStore.mediaCache[editingShare.customCoverHash]) {
        coverPreviewUrl = communityStore.mediaCache[editingShare.customCoverHash];
      } else if (editingShare.steamHeaderUrl) {
        coverPreviewUrl = editingShare.steamHeaderUrl;
      } else if (editingShare.steamAppId > 0) {
        coverPreviewUrl = `https://cdn.akamai.steamstatic.com/steam/apps/${editingShare.steamAppId}/header.jpg`;
      } else {
        coverPreviewUrl = '';
      }
    });
  });

  function setCategory(next: ShareCategory) {
    const oldPresets = getCategoryDef(category).subcategories;
    if (meta.subcategory && oldPresets.includes(meta.subcategory) && next !== category) {
      const nextMeta = { ...meta };
      delete nextMeta.subcategory;
      meta = nextMeta;
    }
    category = next;
    categoryTouched = true;
    mediaResults = [];
    if (next !== 'game') {
      steamAppId = 0;
    }
  }

  function setMetaField(key: string, value: string) {
    meta = { ...meta, [key]: value };
  }

  function clearSelectedCover() {
    customCoverPath = '';
    customCoverDataUrl = '';
    customCoverUrl = '';
    coverPreviewUrl = '';
    clearCover = Boolean(editingShare);
  }

  async function compressImageBlobToDataUrl(blob: Blob): Promise<string> {
    const bitmap = await createImageBitmap(blob);
    try {
      const maxDim = 1000;
      const scale = Math.min(1, maxDim / Math.max(bitmap.width, bitmap.height));
      const w = Math.max(1, Math.round(bitmap.width * scale));
      const h = Math.max(1, Math.round(bitmap.height * scale));
      const canvas = document.createElement('canvas');
      canvas.width = w;
      canvas.height = h;
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new Error('Canvas unavailable');
      ctx.drawImage(bitmap, 0, 0, w, h);
      return canvas.toDataURL('image/jpeg', 0.86);
    } finally {
      bitmap.close();
    }
  }

  async function acceptImageBlob(blob: Blob) {
    if (!blob.type.startsWith('image/')) return;
    try {
      const dataUrl = await compressImageBlobToDataUrl(blob);
      customCoverDataUrl = dataUrl;
      customCoverPath = '';
      customCoverUrl = '';
      coverPreviewUrl = dataUrl;
      clearCover = false;
      errorMsg = '';
    } catch {
      errorMsg = 'Не удалось обработать изображение обложки';
    }
  }

  function handleWindowPaste(e: ClipboardEvent) {
    const target = e.target as HTMLElement | null;
    const isTextInput =
      target &&
      (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable);
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of items) {
      if (item.type.startsWith('image/')) {
        if (isTextInput && e.clipboardData?.getData('text/plain')) continue;
        const file = item.getAsFile();
        if (file) {
          e.preventDefault();
          void acceptImageBlob(file);
          return;
        }
      }
    }
  }

  function handleCoverDrop(e: DragEvent) {
    e.preventDefault();
    isDraggingCover = false;
    const file = e.dataTransfer?.files?.[0];
    if (file && file.type.startsWith('image/')) {
      void acceptImageBlob(file);
    }
  }

  async function pickFolder() {
    try {
      const dir = await AppAPI.SelectDirectory();
      if (!dir) return;
      localPath = dir;
      autoHint = '';

      const parts = dir.split(/[\\/]/).filter(Boolean);
      if (!title.trim()) {
        title = parts[parts.length - 1] || '';
      }

      try {
        const info = await CommunityAPI.InspectShareFolder(dir);
        if (info) {
          const hints: string[] = [];
          if (!categoryTouched && info.suggestedCategory) {
            category = normalizeShareCategory(info.suggestedCategory);
            hints.push(getCategoryDef(category).shortLabel);
          }
          if (info.suggestedMeta) {
            const nextMeta = { ...meta };
            for (const [k, v] of Object.entries(info.suggestedMeta)) {
              if (!nextMeta[k] && v) nextMeta[k] = v;
            }
            meta = nextMeta;
          }
          if (
            info.suggestedCoverPath &&
            !customCoverPath &&
            !customCoverDataUrl &&
            !customCoverUrl
          ) {
            customCoverPath = info.suggestedCoverPath;
            clearCover = false;
            hints.push('обложка найдена в папке');
          }
          if (hints.length > 0) {
            autoHint = `Автоопределено: ${hints.join(', ')}`;
          }
        }
      } catch {}
    } catch {}
  }

  async function pickCover() {
    try {
      const p = await CommunityAPI.SelectImageFile();
      if (p) {
        customCoverPath = p;
        customCoverDataUrl = '';
        customCoverUrl = '';
        coverPreviewUrl = '';
        clearCover = false;
      }
    } catch {}
  }

  async function searchMedia() {
    const q = mediaQuery.trim() || title.trim();
    if (!q || !categoryDef.supportsOnlineSearch) return;
    mediaQuery = q;
    isSearchingMedia = true;
    try {
      const list = await CommunityAPI.SearchMediaForShare(category, q);
      mediaResults = Array.isArray(list) ? (list as MediaSearchResult[]) : [];
    } catch {
      mediaResults = [];
    } finally {
      isSearchingMedia = false;
    }
  }

  function applyMediaResult(item: MediaSearchResult) {
    if (!title.trim() || mediaResults.length > 0) {
      title = item.title;
    }
    if (item.appId && item.appId > 0) {
      steamAppId = item.appId;
    }
    if (item.meta) {
      const nextMeta = { ...meta };
      for (const [k, v] of Object.entries(item.meta)) {
        if (v) nextMeta[k] = v;
      }
      meta = nextMeta;
    } else if (item.year && !meta.year) {
      setMetaField('year', item.year);
    }
    if (item.description && !description.trim()) {
      description = item.description;
    }
    if (item.coverUrl) {
      customCoverUrl = item.coverUrl;
      customCoverDataUrl = '';
      customCoverPath = '';
      coverPreviewUrl = item.coverUrl;
      clearCover = false;
    }
    mediaResults = [];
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

    const cleanedMeta: Record<string, string> = {};
    for (const [k, v] of Object.entries(meta)) {
      const trimmed = (v || '').trim();
      if (trimmed) cleanedMeta[k] = trimmed;
    }

    try {
      if (editingShare && !replaceFiles) {
        await CommunityAPI.UpdateSharedFolder({
          shareId: editingShare.shareId,
          roomId,
          title: title.trim(),
          description: description.trim(),
          version: version.trim(),
          tags,
          category,
          meta: cleanedMeta,
          steamAppId: category === 'game' ? steamAppId : 0,
          customCoverPath,
          customCoverDataUrl,
          customCoverUrl,
          clearCover
        });
        onSaved();
        onClose();
      } else {
        const task = await CommunityAPI.StartSharedFolderIndex({
          replaceShareId: editingShare?.shareId,
          roomId,
          localPath,
          title: title.trim(),
          description: description.trim(),
          version: version.trim(),
          tags,
          category,
          meta: cleanedMeta,
          steamAppId: category === 'game' ? steamAppId : 0,
          customCoverPath,
          customCoverDataUrl,
          customCoverUrl,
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

<svelte:window onpaste={handleWindowPaste} />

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
            ? 'Обновите категорию, описание, характеристики, теги или обложку'
            : 'Файлы будут проиндексированы локально (BLAKE3) и доступны участникам комнаты напрямую по P2P'}
        </p>
      </div>
    </div>

    {#if errorMsg}
      <div class="px-3.5 py-2.5 rounded-none bg-rose-500/10 text-xs text-rose-300">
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
          class="w-10 h-5 rounded-none transition-colors duration-150 relative flex-shrink-0 {replaceFiles
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {replaceFiles
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </span>
        <span>Опубликовать обновлённые файлы этой раздачи</span>
      </button>
    {/if}

    {#if !editingShare || replaceFiles}
      <div class="space-y-1.5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Локальная папка</span>
          {#if autoHint}
            <span class="text-[11px] text-accent">{autoHint}</span>
          {/if}
        </div>
        <div class="flex gap-2">
          <input
            type="text"
            readonly
            value={localPath}
            placeholder="Выберите папку..."
            class="flex-1 h-9 px-3 rounded-none bg-white/[0.04] text-xs text-white placeholder:text-white/30 focus:outline-none"
          />
          <button
            type="button"
            onclick={pickFolder}
            class="h-9 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
          >
            <FolderOpen size={14} class="text-white/60" />
            <span>Обзор</span>
          </button>
        </div>
      </div>
    {/if}

    <!-- Category selector -->
    <div class="space-y-1.5">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Категория</span>
      <div class="flex flex-wrap gap-1.5">
        {#each SHARE_CATEGORIES as cat (cat.id)}
          {@const active = category === cat.id}
          <button
            type="button"
            data-nav-item
            aria-pressed={active}
            onclick={() => setCategory(cat.id)}
            class="h-8 px-2.5 rounded-none text-xs inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {active
              ? 'bg-white text-canvas font-medium'
              : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/65 hover:text-white'}"
          >
            <CategoryIcon category={cat.id} size={13} weight={active ? 'fill' : 'regular'} />
            <span>{cat.shortLabel}</span>
          </button>
        {/each}
      </div>
    </div>

    <!-- Subcategory selector (optional preset or custom) -->
    <div class="space-y-1.5">
      <span class="block text-[11px] font-medium uppercase tracking-wider text-white/45">Подкатегория (опционально)</span>
      <input
        type="text"
        value={meta.subcategory || ''}
        oninput={(e) => setMetaField('subcategory', (e.currentTarget as HTMLInputElement).value)}
        placeholder="Выберите ниже или введите свою…"
        class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
      />
      {#if categoryDef.subcategories.length > 0}
        <div class="flex flex-wrap gap-1">
          {#each categoryDef.subcategories as preset}
            {@const selected = (meta.subcategory || '').toLowerCase() === preset.toLowerCase()}
            <button
              type="button"
              onclick={() => setMetaField('subcategory', selected ? '' : preset)}
              class="h-5 px-2 rounded-none text-[10.5px] transition-colors cursor-pointer {selected
                ? 'bg-accent/20 text-accent font-medium'
                : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/50 hover:text-white/90'}"
            >
              {preset}
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <label class="sm:col-span-2 space-y-1.5">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Название</span>
        <input
          type="text"
          bind:value={title}
          placeholder="Название игры, программы, фильма или сборки"
          class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
      </label>
      <label class="space-y-1.5">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Версия / релиз</span>
        <input
          type="text"
          bind:value={version}
          placeholder="v1.0"
          class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
      </label>
    </div>

    <!-- Category-specific metadata fields -->
    {#if categoryDef.metaFields.length > 0}
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        {#each categoryDef.metaFields as field (field.key)}
          <div class="space-y-1.5">
            <span class="block text-[11px] font-medium uppercase tracking-wider text-white/45">{field.label}</span>
            <input
              type="text"
              value={meta[field.key] || ''}
              oninput={(e) => setMetaField(field.key, (e.currentTarget as HTMLInputElement).value)}
              placeholder={field.placeholder}
              class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
            />
            {#if field.presets?.length}
              <div class="flex flex-wrap gap-1">
                {#each field.presets as preset}
                  {@const selected = (meta[field.key] || '').toLowerCase() === preset.toLowerCase()}
                  <button
                    type="button"
                    onclick={() => setMetaField(field.key, selected ? '' : preset)}
                    class="h-5 px-1.5 rounded-none text-[10.5px] transition-colors cursor-pointer {selected
                      ? 'bg-accent/20 text-accent font-medium'
                      : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/45 hover:text-white/85'}"
                  >
                    {preset}
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}

    <label class="block space-y-1.5">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Описание и заметки</span>
      <textarea
        bind:value={description}
        rows="4"
        placeholder="Описание, заметки, инструкция по запуску или установке..."
        class="w-full px-3 py-2 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-none"
      ></textarea>
    </label>

    <label class="block space-y-1.5">
      <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Теги (через запятую)</span>
      <input
        type="text"
        bind:value={tagsInput}
        placeholder="Portable, 4K, Без рекламы, Co-op"
        class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
      />
    </label>

    <!-- Keyless online search (Steam / iTunes / TVMaze / OpenLibrary) -->
    {#if categoryDef.supportsOnlineSearch}
      <div class="space-y-2">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">
          Поиск обложки и данных (опционально)
        </span>
        <div class="flex gap-2">
          <div class="relative flex-1">
            <MagnifyingGlass size={14} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/35 pointer-events-none" />
            <input
              type="text"
              bind:value={mediaQuery}
              onkeydown={(e) => e.key === 'Enter' && searchMedia()}
              placeholder={categoryDef.searchPlaceholder}
              class="w-full h-9 pl-9 pr-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
            />
          </div>
          <button
            type="button"
            disabled={isSearchingMedia}
            onclick={searchMedia}
            class="h-9 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white disabled:opacity-50 transition-colors duration-150 cursor-pointer"
          >
            {isSearchingMedia ? 'Поиск…' : 'Поиск'}
          </button>
          {#if category === 'game' && steamAppId > 0}
            <span class="h-9 px-2.5 rounded-none bg-accent/15 text-[11.5px] font-mono text-accent flex items-center tabular-nums">
              #{steamAppId}
            </span>
          {/if}
        </div>
        {#if mediaResults.length > 0}
          <div class="rounded-none bg-white/[0.03] p-1 space-y-0.5 max-h-56 overflow-y-auto custom-scrollbar">
            {#each mediaResults as item (`${item.source}-${item.appId || item.title}-${item.year || ''}`)}
              <button
                type="button"
                onclick={() => applyMediaResult(item)}
                class="w-full px-2.5 py-2 rounded-none flex items-center gap-3 text-left hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
              >
                {#if item.coverUrl}
                  <img
                    src={item.coverUrl}
                    alt={item.title}
                    class="w-9 h-9 squircle object-cover bg-panel flex-shrink-0"
                  />
                {:else}
                  <div class="w-9 h-9 squircle bg-white/[0.05] flex items-center justify-center text-white/40 flex-shrink-0">
                    <CategoryIcon {category} size={14} />
                  </div>
                {/if}
                <div class="min-w-0 flex-1">
                  <div class="text-xs text-white/90 truncate">{item.title}</div>
                  <div class="text-[11px] text-white/40 truncate">
                    {[item.subtitle, item.year, item.source].filter(Boolean).join(' · ')}
                  </div>
                </div>
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    <!-- Cover picker with drag-and-drop and Ctrl+V hint -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      ondragover={(e) => {
        e.preventDefault();
        isDraggingCover = true;
      }}
      ondragleave={() => (isDraggingCover = false)}
      ondrop={handleCoverDrop}
      class="rounded-none p-3 flex flex-wrap items-center justify-between gap-3 transition-colors {isDraggingCover
        ? 'bg-accent/10 border border-dashed border-accent/60'
        : 'bg-white/[0.03] border border-white/[0.06]'}"
    >
      <div class="flex items-center gap-3 min-w-0">
        {#if coverPreviewUrl}
          <img
            src={coverPreviewUrl}
            alt="Обложка"
            class="w-12 h-12 squircle object-cover bg-panel flex-shrink-0"
          />
        {:else}
          <div class="w-12 h-12 squircle bg-white/[0.05] flex items-center justify-center text-white/35 flex-shrink-0">
            <ImageIcon size={18} />
          </div>
        {/if}
        <div class="min-w-0">
          <div class="text-xs font-medium text-white/85 truncate">
            {#if customCoverDataUrl}
              Обложка вставлена (автосжатие)
            {:else if customCoverUrl}
              Обложка выбрана из поиска
            {:else if customCoverPath}
              {customCoverPath.split(/[\\/]/).pop()}
            {:else if coverPreviewUrl}
              Текущая обложка
            {:else}
              Своя обложка
            {/if}
          </div>
          <div class="text-[11px] text-white/40">
            Файл, перетаскивание или Ctrl+V (сжимается автоматически)
          </div>
        </div>
      </div>

      <div class="flex items-center gap-1.5 flex-shrink-0">
        <button
          type="button"
          onclick={pickCover}
          class="h-8 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
        >
          Выбрать
        </button>
        {#if coverPreviewUrl || customCoverPath || customCoverDataUrl || customCoverUrl}
          <button
            type="button"
            onclick={clearSelectedCover}
            aria-label="Убрать обложку"
            class="h-8 w-8 rounded-none bg-white/[0.04] hover:bg-white/[0.10] text-white/45 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
          >
            <X size={13} />
          </button>
        {/if}
      </div>
    </div>

    {#if !editingShare}
      <div class="flex items-center justify-between pt-0.5">
        <button
          type="button"
          onclick={() => (postInChat = !postInChat)}
          aria-pressed={postInChat}
          class="flex items-center gap-2.5 text-xs text-white/70 hover:text-white transition-colors duration-150 cursor-pointer"
        >
          <span
            class="w-10 h-5 rounded-none transition-colors duration-150 relative flex-shrink-0 {postInChat
              ? 'bg-accent'
              : 'bg-white/[0.10]'}"
          >
            <span
              class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {postInChat
                ? 'left-[22px]'
                : 'left-[3px]'}"
            ></span>
          </span>
          <span>Отправить карточку в чат</span>
        </button>
      </div>
    {/if}

    <div class="flex items-center gap-2 pt-2">
      <button
        type="button"
        disabled={isBusy}
        onclick={handleSave}
        class="h-9 px-5 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-50 transition-colors duration-150 cursor-pointer"
      >
        {isBusy ? 'Индексация...' : editingShare ? 'Сохранить' : 'Опубликовать'}
      </button>
      <button
        type="button"
        onclick={onClose}
        class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Отмена
      </button>
    </div>
  </div>
</div>
