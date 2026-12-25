<script lang="ts">
  import { untrack } from 'svelte';
  import {
    Plus,
    SignIn,
    Globe,
    LockSimple,
    MagnifyingGlass,
    X,
    PushPinSimple,
    EnvelopeSimple,
    CaretDown,
    CaretRight,
    Copy,
    Check,
    Gear
  } from 'phosphor-svelte';
  import { communityStore } from '../../stores/community.svelte';
  import { peerColor, peerInitials } from '../../utils/communityFormat';
  import type { RoomSummary, DMConversation } from '../../types/community';

  let {
    roomActionView = null as 'create' | 'join' | 'public' | null,
    onOpenAction = (_mode: 'create' | 'join' | 'public') => {},
    onSelectRoom = (_roomId: string) => {},
    onSelectDM = (_peerId: string) => {},
    onOpenSettings = () => {},
    onToast = (_msg: string) => {}
  }: {
    roomActionView?: 'create' | 'join' | 'public' | null;
    onOpenAction?: (mode: 'create' | 'join' | 'public') => void;
    onSelectRoom?: (roomId: string) => void;
    onSelectDM?: (peerId: string) => void;
    onOpenSettings?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  const PIN_ROOMS_KEY = 'ducke_community_pinned_rooms';
  const PIN_DMS_KEY = 'ducke_community_pinned_dms';
  const ALL_ROOMS_LIMIT = 8;
  const ALL_DMS_LIMIT = 10;

  type SidebarTab = 'all' | 'rooms' | 'dms';

  function readStringSet(key: string): string[] {
    if (typeof window === 'undefined') return [];
    try {
      const raw = window.localStorage.getItem(key);
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed.filter((v) => typeof v === 'string') : [];
    } catch {
      return [];
    }
  }

  function writeStringSet(key: string, items: string[]) {
    if (typeof window === 'undefined') return;
    try {
      window.localStorage.setItem(key, JSON.stringify(items));
    } catch {}
  }

  let searchQuery = $state('');
  let activeTab = $state<SidebarTab>('all');
  let unreadOnly = $state(false);
  let pinnedRoomIds = $state<string[]>(readStringSet(PIN_ROOMS_KEY));
  let pinnedDmIds = $state<string[]>(readStringSet(PIN_DMS_KEY));

  let collapsedPinned = $state(false);
  let collapsedRooms = $state(false);
  let collapsedDms = $state(false);
  let copiedPeerId = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | null = null;

  let pinnedRoomSet = $derived(new Set(pinnedRoomIds));
  let pinnedDmSet = $derived(new Set(pinnedDmIds));

  let totalRoomUnread = $derived(
    communityStore.rooms.reduce((sum, r) => sum + (r.unreadCount || 0), 0)
  );
  let totalDmUnread = $derived(
    communityStore.dmConversations.reduce((sum, c) => sum + (c.unreadCount || 0), 0)
  );
  let hasAnyUnread = $derived(totalRoomUnread > 0 || totalDmUnread > 0);

  let onlinePeerIds = $derived(
    new Set(
      communityStore.roomMembers
        .filter((m) => m.online !== false && !m.isSelf)
        .map((m) => m.peerId)
    )
  );

  let normalizedQuery = $derived(searchQuery.trim().toLowerCase());
  let isFiltering = $derived(normalizedQuery.length > 0 || unreadOnly);

  let filteredRooms = $derived.by<RoomSummary[]>(() => {
    const q = normalizedQuery;
    return communityStore.rooms
      .filter((r) => {
        if (unreadOnly && !(r.unreadCount > 0)) return false;
        if (!q) return true;
        return (
          (r.title || '').toLowerCase().includes(q) ||
          (r.description || '').toLowerCase().includes(q) ||
          (Array.isArray(r.tags) && r.tags.some((t) => (t || '').toLowerCase().includes(q)))
        );
      })
      .sort(
        (a, b) =>
          (b.unreadCount > 0 ? 1 : 0) - (a.unreadCount > 0 ? 1 : 0) ||
          (b.updatedAt || 0) - (a.updatedAt || 0) ||
          (b.onlineCount || 0) - (a.onlineCount || 0) ||
          (a.title || '').localeCompare(b.title || '', 'ru')
      );
  });

  let filteredDms = $derived.by<DMConversation[]>(() => {
    const q = normalizedQuery;
    return communityStore.dmConversations
      .filter((c) => {
        if (unreadOnly && !(c.unreadCount > 0)) return false;
        if (!q) return true;
        return (
          (c.nickname || '').toLowerCase().includes(q) ||
          (c.peerId || '').toLowerCase().includes(q) ||
          (c.lastMessage || '').toLowerCase().includes(q)
        );
      })
      .sort(
        (a, b) =>
          (b.unreadCount > 0 ? 1 : 0) - (a.unreadCount > 0 ? 1 : 0) ||
          (b.lastTimestamp || 0) - (a.lastTimestamp || 0)
      );
  });

  let pinnedRooms = $derived(filteredRooms.filter((r) => pinnedRoomSet.has(r.roomId)));
  let unpinnedRooms = $derived(filteredRooms.filter((r) => !pinnedRoomSet.has(r.roomId)));
  let pinnedDms = $derived(filteredDms.filter((c) => pinnedDmSet.has(c.peerId)));
  let unpinnedDms = $derived(filteredDms.filter((c) => !pinnedDmSet.has(c.peerId)));

  let orderedAllRooms = $derived([...pinnedRooms, ...unpinnedRooms]);
  let orderedAllDms = $derived([...pinnedDms, ...unpinnedDms]);

  let visibleRoomsInAllTab = $derived(
    isFiltering ? unpinnedRooms : unpinnedRooms.slice(0, ALL_ROOMS_LIMIT)
  );
  let visibleDmsInAllTab = $derived(
    isFiltering ? unpinnedDms : unpinnedDms.slice(0, ALL_DMS_LIMIT)
  );

  let hiddenRoomsCount = $derived(
    !isFiltering && activeTab === 'all' ? Math.max(0, unpinnedRooms.length - ALL_ROOMS_LIMIT) : 0
  );
  let hiddenDmsCount = $derived(
    !isFiltering && activeTab === 'all' ? Math.max(0, unpinnedDms.length - ALL_DMS_LIMIT) : 0
  );

  let hasPinnedSection = $derived(
    activeTab === 'all' && !isFiltering && (pinnedRooms.length > 0 || pinnedDms.length > 0)
  );

  let statusLabel = $derived(
    !communityStore.status.signalUrl
      ? 'Нет сервера'
      : communityStore.status.state === 'connected'
        ? 'В сети'
        : communityStore.status.state === 'connecting'
          ? 'Подключение…'
          : 'Офлайн'
  );

  let statusTooltip = $derived(
    !communityStore.status.signalUrl
      ? 'Сигнальный сервер не задан'
      : communityStore.status.state === 'connected'
        ? `В сети · пиров: ${communityStore.status.connectedPeers}`
        : statusLabel
  );

  $effect(() => {
    const selfHash = communityStore.status.avatarHash;
    const dmList =
      activeTab === 'dms'
        ? orderedAllDms
        : activeTab === 'all'
          ? [...pinnedDms, ...visibleDmsInAllTab]
          : [];

    untrack(() => {
      if (selfHash && !communityStore.mediaCache[selfHash]) {
        communityStore.loadMedia(selfHash);
      }
      for (const conv of dmList) {
        if (conv.avatarHash && !communityStore.mediaCache[conv.avatarHash]) {
          communityStore.loadMedia(conv.avatarHash);
        }
      }
    });
  });

  function togglePinRoom(roomId: string, e: MouseEvent) {
    e.stopPropagation();
    const next = pinnedRoomSet.has(roomId)
      ? pinnedRoomIds.filter((id) => id !== roomId)
      : [...pinnedRoomIds, roomId];
    pinnedRoomIds = next;
    writeStringSet(PIN_ROOMS_KEY, next);
  }

  function togglePinDm(peerId: string, e: MouseEvent) {
    e.stopPropagation();
    const next = pinnedDmSet.has(peerId)
      ? pinnedDmIds.filter((id) => id !== peerId)
      : [...pinnedDmIds, peerId];
    pinnedDmIds = next;
    writeStringSet(PIN_DMS_KEY, next);
  }

  function resetFilters() {
    searchQuery = '';
    unreadOnly = false;
  }

  function formatCompactTime(ts: number): string {
    if (!ts) return '';
    const d = new Date(ts * 1000);
    const now = new Date();
    if (
      d.getFullYear() === now.getFullYear() &&
      d.getMonth() === now.getMonth() &&
      d.getDate() === now.getDate()
    ) {
      return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
    }
    const yesterday = new Date(now);
    yesterday.setDate(now.getDate() - 1);
    if (
      d.getFullYear() === yesterday.getFullYear() &&
      d.getMonth() === yesterday.getMonth() &&
      d.getDate() === yesterday.getDate()
    ) {
      return 'Вчера';
    }
    return d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit' });
  }

  function copySelfPeerId() {
    if (!communityStore.status.peerId) return;
    navigator.clipboard?.writeText(communityStore.status.peerId).catch(() => {});
    copiedPeerId = true;
    onToast('PeerID скопирован');
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      copiedPeerId = false;
    }, 1500);
  }
</script>

{#snippet roomRow(room: RoomSummary)}
  {@const active =
    roomActionView === null &&
    communityStore.activeMode === 'room' &&
    communityStore.activeRoomId === room.roomId}
  {@const pinned = pinnedRoomSet.has(room.roomId)}
  {@const hasUnread = room.unreadCount > 0}
  <div class="group relative">
    {#if active}
      <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-4 bg-accent rounded-r-full z-10"></span>
    {/if}
    <button
      type="button"
      onclick={() => onSelectRoom(room.roomId)}
      title={room.title}
      class="w-full h-9 pl-2 pr-2 rounded-[6px] text-left flex items-center gap-2 transition-colors duration-150 cursor-pointer {active
        ? 'bg-white/[0.08] text-white'
        : 'text-white/65 hover:bg-white/[0.04] hover:text-white/95'}"
    >
      <div
        class="w-[26px] h-[26px] rounded-[5px] flex-shrink-0 flex items-center justify-center transition-colors {active
          ? 'bg-white/[0.09] text-accent'
          : 'bg-white/[0.04] text-white/40 group-hover:text-white/70'}"
      >
        {#if room.isPublic}
          <Globe size={13} weight={active ? 'fill' : 'regular'} />
        {:else}
          <LockSimple size={13} weight={active ? 'fill' : 'regular'} />
        {/if}
      </div>

      <span
        class="flex-1 min-w-0 text-[12.5px] truncate {active || hasUnread
          ? 'font-semibold text-white'
          : 'font-medium'}"
      >
        {room.title}
      </span>

      {#if hasUnread}
        <span class="min-w-[17px] text-center px-1 rounded-full bg-accent text-accent-fg text-[10px] font-semibold tabular-nums leading-[16px] flex-shrink-0 group-hover:opacity-0 transition-opacity">
          {room.unreadCount > 99 ? '99+' : room.unreadCount}
        </span>
      {:else if room.onlineCount > 0}
        <span class="text-[10.5px] font-mono tabular-nums text-white/30 flex-shrink-0 group-hover:opacity-0 transition-opacity">
          {room.onlineCount}
        </span>
      {/if}
    </button>

    <button
      type="button"
      onclick={(e) => togglePinRoom(room.roomId, e)}
      title={pinned ? 'Открепить' : 'Закрепить'}
      aria-label={pinned ? 'Открепить комнату' : 'Закрепить комнату'}
      class="absolute right-1.5 top-1/2 -translate-y-1/2 w-5 h-5 rounded-[4px] flex items-center justify-center transition-opacity cursor-pointer {pinned
        ? 'text-accent opacity-65 hover:opacity-100 hover:bg-white/[0.08]'
        : 'text-white/35 opacity-0 group-hover:opacity-100 focus-visible:opacity-100 hover:text-white hover:bg-white/[0.08]'}"
    >
      <PushPinSimple size={11} weight={pinned ? 'fill' : 'regular'} />
    </button>
  </div>
{/snippet}

{#snippet dmRow(conv: DMConversation)}
  {@const active =
    roomActionView === null &&
    communityStore.activeMode === 'dm' &&
    communityStore.activeDmPeerId === conv.peerId}
  {@const pinned = pinnedDmSet.has(conv.peerId)}
  {@const hasUnread = conv.unreadCount > 0}
  {@const color = peerColor(conv.peerId)}
  {@const avatarUrl = conv.avatarHash ? communityStore.mediaCache[conv.avatarHash] : ''}
  {@const isOnline = onlinePeerIds.has(conv.peerId)}
  {@const preview = conv.lastKind === 'image' ? '[фото]' : conv.lastKind === 'file' ? '[файл]' : conv.lastMessage || ''}
  {@const timeStr = formatCompactTime(conv.lastTimestamp)}
  <div class="group relative">
    {#if active}
      <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-4 bg-accent rounded-r-full z-10"></span>
    {/if}
    <button
      type="button"
      onclick={() => onSelectDM(conv.peerId)}
      class="w-full pl-2 pr-2 py-1.5 rounded-[6px] text-left flex items-center gap-2 transition-colors duration-150 cursor-pointer {active
        ? 'bg-white/[0.08] text-white'
        : 'text-white/65 hover:bg-white/[0.04] hover:text-white/95'}"
    >
      <div
        class="w-[28px] h-[28px] rounded-full flex-shrink-0 relative flex items-center justify-center"
        style={avatarUrl ? '' : `background-color: ${color}20; color: ${color}`}
      >
        {#if avatarUrl}
          <img
            src={avatarUrl}
            alt={conv.nickname}
            class="w-full h-full rounded-full object-cover"
          />
        {:else}
          <span class="text-[10px] font-semibold">
            {peerInitials(conv.nickname || conv.peerId.slice(0, 8))}
          </span>
        {/if}
        {#if isOnline}
          <span class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-accent ring-2 ring-canvas"></span>
        {/if}
      </div>

      <div class="min-w-0 flex-1">
        <div class="flex items-center justify-between gap-1.5">
          <span
            class="text-[12.5px] truncate leading-tight {active || hasUnread
              ? 'font-semibold text-white'
              : 'font-medium'}"
          >
            {conv.nickname || conv.peerId.slice(0, 8)}
          </span>
          {#if timeStr}
            <span class="text-[10px] font-mono text-white/30 tabular-nums flex-shrink-0 group-hover:opacity-0 transition-opacity">
              {timeStr}
            </span>
          {/if}
        </div>
        {#if preview || hasUnread}
          <div class="flex items-center justify-between gap-1.5 mt-0.5">
            <span class="text-[10.5px] text-white/35 truncate leading-tight">
              {preview}
            </span>
            {#if hasUnread}
              <span class="min-w-[16px] text-center px-1 rounded-full bg-accent text-accent-fg text-[10px] font-semibold tabular-nums leading-[15px] flex-shrink-0 group-hover:opacity-0 transition-opacity">
                {conv.unreadCount > 99 ? '99+' : conv.unreadCount}
              </span>
            {/if}
          </div>
        {/if}
      </div>
    </button>

    <button
      type="button"
      onclick={(e) => togglePinDm(conv.peerId, e)}
      title={pinned ? 'Открепить' : 'Закрепить'}
      aria-label={pinned ? 'Открепить диалог' : 'Закрепить диалог'}
      class="absolute right-1.5 top-1/2 -translate-y-1/2 w-5 h-5 rounded-[4px] flex items-center justify-center transition-opacity cursor-pointer {pinned
        ? 'text-accent opacity-65 hover:opacity-100 hover:bg-white/[0.08]'
        : 'text-white/35 opacity-0 group-hover:opacity-100 focus-visible:opacity-100 hover:text-white hover:bg-white/[0.08]'}"
    >
      <PushPinSimple size={11} weight={pinned ? 'fill' : 'regular'} />
    </button>
  </div>
{/snippet}

<aside class="relative z-20 w-[256px] lg:w-[268px] flex-shrink-0 bg-canvas theme-sidebar-surface flex flex-col select-none">
  <div class="sidebar-accent-edge" aria-hidden="true"></div>

  <!-- Compact Pinned Header: Search + Actions + Filter Tabs -->
  <div class="flex-shrink-0 px-2.5 pt-2.5 pb-2 space-y-2 border-b border-white/[0.06]">
    <div class="flex items-center gap-1">
      <div class="flex-1 min-w-0 h-8 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus-within:bg-white/[0.08] px-2.5 flex items-center gap-1.5 transition-colors duration-150">
        <MagnifyingGlass size={13} class="text-white/35 flex-shrink-0" />
        <input
          type="text"
          bind:value={searchQuery}
          onkeydown={(e) => {
            if (e.key === 'Escape' && searchQuery) {
              e.stopPropagation();
              searchQuery = '';
            }
          }}
          placeholder="Поиск…"
          aria-label="Поиск комнат и диалогов"
          class="flex-1 min-w-0 bg-transparent text-[12px] text-white placeholder:text-white/30 focus:outline-none"
        />
        {#if searchQuery}
          <button
            type="button"
            onclick={() => (searchQuery = '')}
            aria-label="Очистить поиск"
            class="text-white/35 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
          >
            <X size={11} />
          </button>
        {/if}
      </div>

      <button
        type="button"
        onclick={() => onOpenAction('public')}
        title="Публичные комнаты"
        aria-label="Публичные комнаты"
        class="w-7 h-8 rounded-[6px] flex items-center justify-center transition-colors duration-150 cursor-pointer flex-shrink-0 {roomActionView === 'public'
          ? 'bg-white/[0.10] text-accent'
          : 'text-white/40 hover:text-white hover:bg-white/[0.06]'}"
      >
        <Globe size={14} />
      </button>
      <button
        type="button"
        onclick={() => onOpenAction('join')}
        title="Войти по инвайту"
        aria-label="Войти по инвайту"
        class="w-7 h-8 rounded-[6px] flex items-center justify-center transition-colors duration-150 cursor-pointer flex-shrink-0 {roomActionView === 'join'
          ? 'bg-white/[0.10] text-accent'
          : 'text-white/40 hover:text-white hover:bg-white/[0.06]'}"
      >
        <SignIn size={14} />
      </button>
      <button
        type="button"
        onclick={() => onOpenAction('create')}
        title="Создать комнату"
        aria-label="Создать комнату"
        class="w-7 h-8 rounded-[6px] flex items-center justify-center transition-colors duration-150 cursor-pointer flex-shrink-0 {roomActionView === 'create'
          ? 'bg-white/[0.10] text-accent'
          : 'text-white/40 hover:text-white hover:bg-white/[0.06]'}"
      >
        <Plus size={14} weight="bold" />
      </button>
    </div>

    <div class="flex items-center gap-1">
      <div class="flex-1 grid grid-cols-3 gap-0.5 p-0.5 rounded-[6px] bg-white/[0.035]">
        <button
          type="button"
          onclick={() => (activeTab = 'all')}
          class="h-6 px-1.5 rounded-[5px] text-[11px] transition-colors cursor-pointer truncate {activeTab === 'all'
            ? 'bg-white/[0.09] text-white font-medium'
            : 'text-white/45 hover:text-white/85'}"
        >
          Все
        </button>
        <button
          type="button"
          onclick={() => (activeTab = 'rooms')}
          class="h-6 px-1.5 rounded-[5px] text-[11px] transition-colors cursor-pointer flex items-center justify-center gap-1 min-w-0 {activeTab === 'rooms'
            ? 'bg-white/[0.09] text-white font-medium'
            : 'text-white/45 hover:text-white/85'}"
        >
          <span class="truncate">Комнаты</span>
          {#if totalRoomUnread > 0}
            <span class="w-1.5 h-1.5 rounded-full bg-accent flex-shrink-0"></span>
          {/if}
        </button>
        <button
          type="button"
          onclick={() => (activeTab = 'dms')}
          class="h-6 px-1.5 rounded-[5px] text-[11px] transition-colors cursor-pointer flex items-center justify-center gap-1 min-w-0 {activeTab === 'dms'
            ? 'bg-white/[0.09] text-white font-medium'
            : 'text-white/45 hover:text-white/85'}"
        >
          <span class="truncate">Диалоги</span>
          {#if totalDmUnread > 0}
            <span class="w-1.5 h-1.5 rounded-full bg-accent flex-shrink-0"></span>
          {/if}
        </button>
      </div>

      {#if hasAnyUnread || unreadOnly}
        <button
          type="button"
          onclick={() => (unreadOnly = !unreadOnly)}
          title="Непрочитанные"
          aria-label="Только непрочитанные"
          aria-pressed={unreadOnly}
          class="h-7 w-7 rounded-[6px] flex items-center justify-center transition-colors cursor-pointer flex-shrink-0 {unreadOnly
            ? 'bg-accent/15 text-accent'
            : 'bg-white/[0.035] text-white/40 hover:text-white/85 hover:bg-white/[0.07]'}"
        >
          <EnvelopeSimple size={13} weight={unreadOnly ? 'fill' : 'regular'} />
        </button>
      {/if}
    </div>
  </div>

  <!-- Scalable Scrollable List -->
  <div class="flex-1 min-h-0 overflow-y-auto custom-scrollbar px-2 py-2 space-y-2.5">
    {#if activeTab === 'all'}
      {#if hasPinnedSection}
        <section class="space-y-0.5">
          <button
            type="button"
            onclick={() => (collapsedPinned = !collapsedPinned)}
            class="w-full px-1.5 py-0.5 flex items-center gap-1 text-[10px] font-medium uppercase tracking-wider text-white/35 hover:text-white/60 transition-colors cursor-pointer"
          >
            {#if collapsedPinned}
              <CaretRight size={10} weight="bold" />
            {:else}
              <CaretDown size={10} weight="bold" />
            {/if}
            <span>Закреплено</span>
          </button>
          {#if !collapsedPinned}
            {#each pinnedRooms as room (room.roomId)}
              {@render roomRow(room)}
            {/each}
            {#each pinnedDms as conv (conv.peerId)}
              {@render dmRow(conv)}
            {/each}
          {/if}
        </section>
      {/if}

      {#if !isFiltering || orderedAllRooms.length > 0}
        <section class="space-y-0.5">
          <button
            type="button"
            onclick={() => (collapsedRooms = !collapsedRooms)}
            class="w-full px-1.5 py-0.5 flex items-center justify-between text-[10px] font-medium uppercase tracking-wider text-white/35 hover:text-white/60 transition-colors cursor-pointer"
          >
            <span class="flex items-center gap-1">
              {#if collapsedRooms}
                <CaretRight size={10} weight="bold" />
              {:else}
                <CaretDown size={10} weight="bold" />
              {/if}
              <span>Комнаты</span>
            </span>
            {#if orderedAllRooms.length > 0}
              <span class="font-mono tabular-nums">{orderedAllRooms.length}</span>
            {/if}
          </button>
          {#if !collapsedRooms}
            {#if isFiltering}
              {#each orderedAllRooms as room (room.roomId)}
                {@render roomRow(room)}
              {/each}
            {:else if visibleRoomsInAllTab.length === 0 && pinnedRooms.length === 0}
              <div class="px-2 py-1 text-[11px] text-white/25">Пусто</div>
            {:else}
              {#each visibleRoomsInAllTab as room (room.roomId)}
                {@render roomRow(room)}
              {/each}
              {#if hiddenRoomsCount > 0}
                <button
                  type="button"
                  onclick={() => (activeTab = 'rooms')}
                  class="w-full px-2 py-1 rounded-[5px] text-[11px] text-white/40 hover:text-white hover:bg-white/[0.04] text-left transition-colors cursor-pointer"
                >
                  Все комнаты · {orderedAllRooms.length}
                </button>
              {/if}
            {/if}
          {/if}
        </section>
      {/if}

      {#if !isFiltering || orderedAllDms.length > 0}
        <section class="space-y-0.5">
          <button
            type="button"
            onclick={() => (collapsedDms = !collapsedDms)}
            class="w-full px-1.5 py-0.5 flex items-center justify-between text-[10px] font-medium uppercase tracking-wider text-white/35 hover:text-white/60 transition-colors cursor-pointer"
          >
            <span class="flex items-center gap-1">
              {#if collapsedDms}
                <CaretRight size={10} weight="bold" />
              {:else}
                <CaretDown size={10} weight="bold" />
              {/if}
              <span>Диалоги</span>
            </span>
            {#if orderedAllDms.length > 0}
              <span class="font-mono tabular-nums">{orderedAllDms.length}</span>
            {/if}
          </button>
          {#if !collapsedDms}
            {#if isFiltering}
              {#each orderedAllDms as conv (conv.peerId)}
                {@render dmRow(conv)}
              {/each}
            {:else if visibleDmsInAllTab.length === 0 && pinnedDms.length === 0}
              <div class="px-2 py-1 text-[11px] text-white/25">Пусто</div>
            {:else}
              {#each visibleDmsInAllTab as conv (conv.peerId)}
                {@render dmRow(conv)}
              {/each}
              {#if hiddenDmsCount > 0}
                <button
                  type="button"
                  onclick={() => (activeTab = 'dms')}
                  class="w-full px-2 py-1 rounded-[5px] text-[11px] text-white/40 hover:text-white hover:bg-white/[0.04] text-left transition-colors cursor-pointer"
                >
                  Все диалоги · {orderedAllDms.length}
                </button>
              {/if}
            {/if}
          {/if}
        </section>
      {/if}

      {#if isFiltering && orderedAllRooms.length === 0 && orderedAllDms.length === 0}
        <div class="px-2.5 py-8 text-center space-y-2">
          <div class="text-[12px] text-white/35">Нет совпадений</div>
          <button
            type="button"
            onclick={resetFilters}
            class="h-6 px-2.5 rounded-[5px] bg-white/[0.05] hover:bg-white/[0.10] text-[11px] text-white/75 hover:text-white transition-colors cursor-pointer"
          >
            Сбросить
          </button>
        </div>
      {/if}
    {:else if activeTab === 'rooms'}
      <section class="space-y-0.5">
        {#if orderedAllRooms.length === 0}
          <div class="px-2.5 py-8 text-center space-y-2">
            <div class="text-[12px] text-white/35">
              {isFiltering ? 'Нет совпадений' : 'Пусто'}
            </div>
            {#if isFiltering}
              <button
                type="button"
                onclick={resetFilters}
                class="h-6 px-2.5 rounded-[5px] bg-white/[0.05] hover:bg-white/[0.10] text-[11px] text-white/75 hover:text-white transition-colors cursor-pointer"
              >
                Сбросить
              </button>
            {/if}
          </div>
        {:else}
          {#each orderedAllRooms as room (room.roomId)}
            {@render roomRow(room)}
          {/each}
        {/if}
      </section>
    {:else}
      <section class="space-y-0.5">
        {#if orderedAllDms.length === 0}
          <div class="px-2.5 py-8 text-center space-y-2">
            <div class="text-[12px] text-white/35">
              {isFiltering ? 'Нет совпадений' : 'Пусто'}
            </div>
            {#if isFiltering}
              <button
                type="button"
                onclick={resetFilters}
                class="h-6 px-2.5 rounded-[5px] bg-white/[0.05] hover:bg-white/[0.10] text-[11px] text-white/75 hover:text-white transition-colors cursor-pointer"
              >
                Сбросить
              </button>
            {/if}
          </div>
        {:else}
          {#each orderedAllDms as conv (conv.peerId)}
            {@render dmRow(conv)}
          {/each}
        {/if}
      </section>
    {/if}
  </div>

  <!-- Quiet Bottom Profile Bar -->
  <div class="flex-shrink-0 px-2.5 py-2 border-t border-white/[0.06] flex items-center gap-2">
    <div
      class="w-7 h-7 rounded-full flex-shrink-0 relative flex items-center justify-center"
      style={communityStore.status.avatarHash && communityStore.mediaCache[communityStore.status.avatarHash]
        ? ''
        : `background-color: ${peerColor(communityStore.status.peerId)}20; color: ${peerColor(communityStore.status.peerId)}`}
    >
      {#if communityStore.status.avatarHash && communityStore.mediaCache[communityStore.status.avatarHash]}
        <img
          src={communityStore.mediaCache[communityStore.status.avatarHash]}
          alt={communityStore.status.nickname || 'Ducke User'}
          class="w-full h-full rounded-full object-cover"
        />
      {:else}
        <span class="text-[10px] font-semibold">
          {peerInitials(communityStore.status.nickname || 'Ducke User')}
        </span>
      {/if}
      <span
        class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full ring-2 ring-canvas {communityStore.status.state === 'connected'
          ? 'bg-accent'
          : communityStore.status.state === 'connecting'
            ? 'bg-amber-400'
            : 'bg-white/25'}"
      ></span>
    </div>

    <div class="min-w-0 flex-1" title={statusTooltip}>
      <div class="text-[12px] font-semibold text-white truncate leading-tight">
        {communityStore.status.nickname || 'Ducke User'}
      </div>
      <div class="text-[10px] text-white/40 truncate leading-tight mt-0.5">
        {statusLabel}
      </div>
    </div>

    <div class="flex items-center gap-0.5 flex-shrink-0">
      <button
        type="button"
        onclick={copySelfPeerId}
        disabled={!communityStore.status.peerId}
        title={copiedPeerId ? 'Скопировано' : 'Копировать PeerID'}
        aria-label="Копировать PeerID"
        class="w-6 h-6 rounded-[5px] flex items-center justify-center transition-colors duration-150 cursor-pointer disabled:opacity-30 {copiedPeerId
          ? 'text-accent bg-white/[0.06]'
          : 'text-white/40 hover:text-white hover:bg-white/[0.06]'}"
      >
        {#if copiedPeerId}
          <Check size={13} weight="bold" />
        {:else}
          <Copy size={13} />
        {/if}
      </button>
      <button
        type="button"
        onclick={onOpenSettings}
        title="Настройки"
        aria-label="Настройки сообщества"
        class="w-6 h-6 rounded-[5px] flex items-center justify-center text-white/40 hover:text-white hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
      >
        <Gear size={13} />
      </button>
    </div>
  </div>
</aside>
