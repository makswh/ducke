<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ArrowsDownUp,
    CaretDown,
    CaretRight,
    FolderSimple,
    FunnelSimple,
    MagnifyingGlass,
    Plus,
    Star,
    Users
  } from 'phosphor-svelte';
  import RoomQuality from './RoomQuality.svelte';
  import {
    formatRating,
    formatTraitLabel,
    formatVotesCount,
    pickSources,
    quality,
    type Score,
    type Snapshot
  } from '../../utils/quality';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import type { ShareDTO } from '../../types/community';

  let {
    shares = [],
    onAddShare = () => {},
    onSelectShare = (_s: ShareDTO) => {}
  }: {
    shares: ShareDTO[];
    onAddShare: () => void;
    onSelectShare: (s: ShareDTO) => void;
  } = $props();

  let search = $state('');
  let combined = $state(false);
  let sort = $state('');
  let threshold = $state(0);
  let trait = $state('');
  let showRoomQuality = $state(false);
  let scores = $state<Record<string, Score>>({});
  let loadedRoom = $state('');
  let current = $state<Snapshot>();
  let room = $derived(communityStore.activeRoomId);
  let roomTitleById = $derived(new Map(communityStore.rooms.map((r) => [r.roomId, r.title])));
  let casesCount = $derived(
    current?.Items?.filter(
      (i) => i.Kind === 'report' || i.Kind === 'appeal' || i.Kind === 'audit'
    ).length ?? 0
  );
  let list = $derived(
    combined && communityStore.publications.length ? communityStore.publications : shares
  );

  const SORT_LABELS: Record<string, string> = {
    '': 'По умолчанию',
    quality: 'По качеству',
    count: 'По числу оценок'
  };

  $effect(() => {
    const active = room;
    const ids = [...new Set([active, ...list.map((s) => s.roomId)])].filter(Boolean);
    communityStore.qualityRevision;
    let live = true;
    Promise.all(ids.map((id) => quality(id).catch(() => undefined))).then((results) => {
      if (!live) return;
      current = results[ids.indexOf(active)];
      loadedRoom = active;
      scores = Object.assign({}, ...results.map((v) => v?.Scores));
    });
    return () => {
      live = false;
    };
  });

  let selectedTag = $state('');
  let failedCovers = $state<Record<string, boolean>>({});

  let allTags = $derived.by(() => {
    const set = new Set<string>();
    for (const s of list) {
      for (const t of s.tags || []) set.add(t);
    }
    return Array.from(set).sort();
  });

  let filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    const matches = list.filter((s) => {
      if (selectedTag && !(s.tags || []).includes(selectedTag)) return false;
      if (q) {
        const hay = `${s.title} ${s.description} ${s.version} ${(s.tags || []).join(' ')}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    return pickSources(matches, scores, sort, threshold, trait);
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

  function coverFor(s: ShareDTO): string {
    if (s.customCoverHash && communityStore.mediaCache[s.customCoverHash]) {
      return communityStore.mediaCache[s.customCoverHash];
    }
    if (s.steamHeaderUrl) return s.steamHeaderUrl;
    if (s.steamAppId > 0) return `https://cdn.akamai.steamstatic.com/steam/apps/${s.steamAppId}/header.jpg`;
    return '';
  }

  function subtitleFor(s: ShareDTO): string {
    return [s.version, s.tags?.[0]].filter(Boolean).join(' · ') || s.description || s.ownerNickname || '';
  }

  $effect(() => {
    const visible = list;
    untrack(() => {
      for (const s of visible) {
        if (s.customCoverHash && !communityStore.mediaCache[s.customCoverHash]) {
          communityStore.loadMedia(s.customCoverHash);
        }
      }
    });
  });
</script>

<div class="h-full flex flex-col">
  <div class="px-6 pt-2 pb-2.5 flex flex-wrap items-center justify-between gap-3">
    <div class="relative flex-1 min-w-[200px] max-w-sm">
      <MagnifyingGlass size={14} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/35" />
      <input
        type="text"
        data-nav-item
        bind:value={search}
        placeholder="Поиск в каталоге..."
        class="w-full h-9 pl-9 pr-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] border border-white/[0.06] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
      />
    </div>

    <button
      type="button"
      data-nav-item
      onclick={onAddShare}
      class="h-9 px-3.5 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
    >
      <Plus size={14} weight="bold" />
      <span>Поделиться папкой</span>
    </button>
  </div>

  <!-- Compact Filter & Room Quality Controls Row -->
  <div class="px-6 pb-3 flex flex-wrap items-center justify-between gap-2">
    <div class="flex flex-wrap items-center gap-1.5 min-w-0">
      <!-- Sort dropdown -->
      <div class="relative h-8 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] flex items-center gap-1.5 transition-colors duration-150 cursor-pointer">
        <ArrowsDownUp size={12} class="text-white/45 shrink-0 pointer-events-none" />
        <span class="text-[11.5px] text-white/80 whitespace-nowrap">{SORT_LABELS[sort] ?? 'По умолчанию'}</span>
        <CaretDown size={10} class="text-white/40 shrink-0 pointer-events-none" />
        <select
          data-nav-item
          aria-label="Сортировка"
          bind:value={sort}
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
        >
          <option value="" class="bg-panel text-white">По умолчанию</option>
          <option value="quality" class="bg-panel text-white">По качеству</option>
          <option value="count" class="bg-panel text-white">По числу оценок</option>
        </select>
      </div>

      <!-- Rating threshold dropdown -->
      <div class="relative h-8 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] flex items-center gap-1.5 transition-colors duration-150 cursor-pointer">
        <Star size={12} weight={threshold > 0 ? 'fill' : 'regular'} class="{threshold > 0 ? 'text-amber-400' : 'text-white/45'} shrink-0 pointer-events-none" />
        <span class="text-[11.5px] text-white/80 whitespace-nowrap tabular-nums">
          {threshold > 0 ? `от ${threshold}` : 'Любая оценка'}
        </span>
        <CaretDown size={10} class="text-white/40 shrink-0 pointer-events-none" />
        <select
          data-nav-item
          aria-label="Рейтинг"
          bind:value={threshold}
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
        >
          <option value={0} class="bg-panel text-white">Любая оценка</option>
          {#each [3, 4, 4.5, 5] as n}
            <option value={n} class="bg-panel text-white">от {n}</option>
          {/each}
        </select>
      </div>

      <!-- Trait dropdown -->
      <div class="relative h-8 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] flex items-center gap-1.5 transition-colors duration-150 cursor-pointer max-w-[200px]">
        <FunnelSimple size={12} class="text-white/45 shrink-0 pointer-events-none" />
        <span class="text-[11.5px] text-white/80 truncate">
          {trait ? formatTraitLabel(trait) : 'Характеристики'}
        </span>
        <CaretDown size={10} class="text-white/40 shrink-0 pointer-events-none" />
        <select
          data-nav-item
          aria-label="Характеристика"
          bind:value={trait}
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
        >
          <option value="" class="bg-panel text-white">Все характеристики</option>
          {#each current?.Traits ?? [] as t}
            <option value={t} class="bg-panel text-white">{formatTraitLabel(t)}</option>
          {/each}
        </select>
      </div>

      <!-- Cross-room toggle -->
      <button
        type="button"
        data-nav-item
        aria-pressed={combined}
        onclick={() => {
          combined = !combined;
          void communityStore.refreshCrossRoomData();
        }}
        class="h-8 px-2.5 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer whitespace-nowrap {combined
          ? 'bg-white text-canvas font-medium'
          : 'bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-white/60 hover:text-white'}"
      >
        Все комнаты
      </button>
    </div>

    {#if current && loadedRoom === room}
      <button
        type="button"
        data-nav-item
        aria-expanded={showRoomQuality}
        onclick={() => (showRoomQuality = !showRoomQuality)}
        class="h-8 px-2.5 rounded-[6px] text-[11.5px] inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer whitespace-nowrap {showRoomQuality
          ? 'bg-white/[0.10] border border-white/15 text-white'
          : 'bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-white/60 hover:text-white'}"
      >
        {#if showRoomQuality}
          <CaretDown size={11} class="text-white/55 shrink-0" />
        {:else}
          <CaretRight size={11} class="text-white/45 shrink-0" />
        {/if}
        <span>Обращения и настройки</span>
        {#if casesCount > 0}
          <span class="px-1.5 py-0.2 rounded-[4px] bg-white/[0.08] text-[10.5px] font-mono tabular-nums text-white/75">
            {casesCount}
          </span>
        {/if}
      </button>
    {/if}
  </div>

  {#if allTags.length > 0}
    <div class="px-6 pb-3 flex items-center gap-1.5 overflow-x-auto no-scrollbar">
      <button
        type="button"
        data-nav-item
        onclick={() => (selectedTag = '')}
        class="px-2.5 py-1 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer whitespace-nowrap {selectedTag === ''
          ? 'bg-white text-canvas font-medium'
          : 'bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-white/55 hover:text-white'}"
      >
        Все
      </button>
      {#each allTags as tag}
        <button
          type="button"
          data-nav-item
          onclick={() => (selectedTag = selectedTag === tag ? '' : tag)}
          class="px-2.5 py-1 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer whitespace-nowrap {selectedTag === tag
            ? 'bg-white text-canvas font-medium'
            : 'bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-white/55 hover:text-white'}"
        >
          {tag}
        </button>
      {/each}
    </div>
  {/if}

  <div class="flex-1 overflow-y-auto custom-scrollbar px-6 pb-6">
    {#if showRoomQuality && current && loadedRoom === room}
      <div class="mb-4">
        {#key room}
          <RoomQuality data={current} {room} />
        {/key}
      </div>
    {/if}

    {#if filtered.length === 0}
      <div class="h-full flex flex-col items-center justify-center text-center py-12 text-white/40 gap-2">
        <FolderSimple size={34} class="text-white/15" />
        <div class="text-[13.5px] text-white/75 font-medium">В каталоге этой комнаты пока пусто</div>
        <div class="text-xs">Нажмите «Поделиться папкой», чтобы добавить раздачу для участников.</div>
      </div>
    {:else}
      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4 gap-x-4 gap-y-6">
        {#each filtered as share (share.shareId)}
          {@const img = coverFor(share)}
          {@const sc = scores[share.shareId]}
          {@const showImg = img && !failedCovers[share.shareId]}
          {@const dl = downloadsStore.getDownloadForShare(share.shareId, share.manifestHash)}
          {@const dlPct = dl ? Math.min(100, Math.max(0, dl.progressPercent || 0)) : 0}
          {@const showMetaLine = Boolean((sc && (sc.Count > 0 || sc.Reviews > 0)) || (combined && roomTitleById.get(share.roomId)))}
          <button
            type="button"
            data-nav-item
            onclick={() => onSelectShare(share)}
            class="group w-full cursor-pointer select-none text-left"
          >
            <!-- 16:9 Art (matches StorefrontWideCard) -->
            <div
              data-surface={showImg ? 'dark' : undefined}
              class="relative aspect-[16/9] w-full rounded-[8px] overflow-hidden {showImg ? 'bg-panel' : 'bg-card border border-white/[0.08] group-hover:border-white/20'} transition-colors duration-150"
            >
              {#if showImg}
                <img
                  src={img}
                  alt={share.title}
                  loading="lazy"
                  decoding="async"
                  onerror={() => (failedCovers[share.shareId] = true)}
                  class="w-full h-full object-cover"
                />
                <div class="absolute inset-0 bg-black/10 group-hover:bg-transparent transition-colors duration-150 pointer-events-none"></div>
              {:else}
                <div class="w-full h-full flex items-center justify-center bg-card text-white/30">
                  <FolderSimple size={32} weight="regular" />
                </div>
              {/if}
              {#if dl}
                {@const isFailed = dl.status === 'failed'}
                {@const isPaused = dl.status === 'paused'}
                {@const isQueued = dl.status === 'queued'}
                <span
                  class="absolute top-2.5 right-2.5 px-2 py-0.5 rounded-[5px] {showImg ? 'bg-black/75' : 'bg-panel border border-white/10'} text-[10.5px] font-mono tabular-nums font-medium pointer-events-none {isFailed
                    ? 'text-rose-300'
                    : isPaused
                      ? 'text-amber-300'
                      : isQueued
                        ? 'text-white/80'
                        : 'text-accent'}"
                >
                  {#if isFailed}
                    Ошибка
                  {:else if isPaused}
                    Пауза · {Math.round(dlPct)}%
                  {:else if isQueued}
                    В очереди
                  {:else}
                    {Math.round(dlPct)}%
                  {/if}
                </span>
                <div class="absolute inset-x-0 bottom-0 h-[3px] {showImg ? 'bg-black/50' : 'bg-white/15'} pointer-events-none">
                  <div
                    class="h-full transition-all duration-200 {isFailed
                      ? 'bg-rose-500'
                      : isPaused
                        ? 'bg-amber-400'
                        : 'bg-accent'}"
                    style="width: {dlPct}%"
                  ></div>
                </div>
              {:else if share.isSeeding}
                <span class="absolute top-2.5 right-2.5 px-2 py-0.5 rounded-[5px] {showImg ? 'bg-black/70 text-accent' : 'bg-panel border border-white/10 text-accent'} text-[10.5px] font-medium pointer-events-none">
                  Раздаётся
                </span>
              {:else if share.localPath}
                <span class="absolute top-2.5 right-2.5 px-2 py-0.5 rounded-[5px] {showImg ? 'bg-black/70 text-white/90' : 'bg-panel border border-white/10 text-white/85'} text-[10.5px] font-medium pointer-events-none">
                  Скачано
                </span>
              {/if}
            </div>

            <!-- Clean Open Caption Below -->
            <div class="pt-2.5 px-0.5 space-y-0.5">
              <h4 class="text-[13.5px] font-medium text-white/90 group-hover:text-white truncate transition-colors">
                {share.title}
              </h4>
              {#if showMetaLine}
                <div class="flex items-center gap-1.5 text-[11.5px] text-white/55 truncate tabular-nums">
                  {#if sc?.Count}
                    <span class="inline-flex items-center gap-1 shrink-0 text-white/80">
                      <Star size={11} weight="fill" class="text-amber-400" />
                      <span>{formatRating(sc.Stars, 1)}</span>
                    </span>
                    <span class="shrink-0">· {formatVotesCount(sc.Count)}</span>
                  {/if}
                  {#if sc?.Reviews}
                    <span class="shrink-0">{sc?.Count ? '· ' : ''}Отзывы {sc.Reviews}</span>
                  {/if}
                  {#if combined && roomTitleById.get(share.roomId)}
                    <span class="truncate">{sc?.Count || sc?.Reviews ? '· ' : ''}{roomTitleById.get(share.roomId)}</span>
                  {/if}
                </div>
              {/if}
              <div class="flex items-center justify-between gap-2 text-[11.5px]">
                <span class="text-white/45 truncate">{subtitleFor(share)}</span>
                <span class="flex items-center gap-2 text-white/35 font-mono text-[11px] shrink-0 tabular-nums">
                  <span>{formatBytes(share.totalBytes)}</span>
                  <span class="flex items-center gap-0.5 text-white/45" title="Сидеры онлайн">
                    <Users size={11} class="text-accent" />
                    <span>{share.onlineSeeders}</span>
                  </span>
                </span>
              </div>
            </div>
          </button>
        {/each}
      </div>
    {/if}
  </div>
</div>
