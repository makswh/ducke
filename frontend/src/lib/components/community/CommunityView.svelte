<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import {
    Plus,
    SignIn,
    Globe,
    UsersThree,
    ChatCircleText,
    FolderSimple,
    Users,
    ArrowsLeftRight,
    Copy,
    SignOut,
    Gear
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../wailsjs/go/main/App';
  import { communityStore } from '../../stores/community.svelte';
  import { peerColor, peerInitials, formatBytes } from '../../utils/communityFormat';
  import CommunityChat from './CommunityChat.svelte';
  import CommunitySharesView from './CommunitySharesView.svelte';
  import CommunityMembersPanel from './CommunityMembersPanel.svelte';
  import CommunityActivityView from './CommunityActivityView.svelte';
  import RoomModals from './RoomModals.svelte';
  import ShareFolderModal from './ShareFolderModal.svelte';
  import ShareDetailDrawer from './ShareDetailDrawer.svelte';
  import type { ShareDTO } from '../../types/community';

  let {
    onOpenSettings = () => {},
    onToast = (_msg: string) => {}
  }: {
    onOpenSettings?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  let roomActionView = $state<'create' | 'join' | 'public' | null>(null);
  let isShareFormOpen = $state(false);
  let editingShare = $state<ShareDTO | null>(null);
  let selectedShareId = $state<string | null>(null);

  let selectedShare = $derived(
    selectedShareId ? communityStore.roomShares.find((s) => s.shareId === selectedShareId) ?? null : null
  );

  const ROLE_ORDER: Record<string, number> = { owner: 0, moderator: 1, member: 2 };

  let onlineMembersRanked = $derived.by(() => {
    const shares = communityStore.roomShares;
    return communityStore.roomMembers
      .filter((m) => m.online !== false)
      .map((member) => {
        const seen = new Set<string>();
        let sharedBytes = 0;
        for (const share of shares) {
          const key = share.manifestHash || share.shareId;
          if (seen.has(key)) continue;
          const isMemberSeeding =
            (share.seederPeerIds || []).includes(member.peerId) ||
            (member.isSelf && share.isSeeding);
          if (isMemberSeeding) {
            seen.add(key);
            sharedBytes += share.totalBytes || 0;
          }
        }
        return { member, sharedBytes };
      })
      .sort((a, b) => {
        if (b.sharedBytes !== a.sharedBytes) return b.sharedBytes - a.sharedBytes;
        const ra = ROLE_ORDER[a.member.role] ?? 2;
        const rb = ROLE_ORDER[b.member.role] ?? 2;
        if (ra !== rb) return ra - rb;
        return (a.member.nickname || '').localeCompare(b.member.nickname || '', 'ru');
      });
  });

  $effect(() => {
    const members = communityStore.roomMembers;
    untrack(() => {
      for (const m of members) {
        if (m.avatarHash && !communityStore.mediaCache[m.avatarHash]) {
          communityStore.loadMedia(m.avatarHash);
        }
      }
    });
  });

  onMount(() => {
    communityStore.init();
  });

  function clearSubViews() {
    isShareFormOpen = false;
    editingShare = null;
    selectedShareId = null;
  }

  function openRoomAction(mode: 'create' | 'join' | 'public') {
    roomActionView = roomActionView === mode ? null : mode;
    clearSubViews();
  }

  function selectRoomItem(roomId: string) {
    roomActionView = null;
    clearSubViews();
    communityStore.selectRoom(roomId);
  }

  function selectDmItem(peerId: string) {
    roomActionView = null;
    clearSubViews();
    communityStore.selectDM(peerId);
  }

  function selectRoomTab(tab: 'chat' | 'shares' | 'members' | 'activity') {
    clearSubViews();
    communityStore.activeRoomTab = tab;
  }

  async function copyInvite() {
    if (!communityStore.activeRoomId) return;
    try {
      const link = await AppAPI.GetRoomInviteLink(communityStore.activeRoomId);
      await navigator.clipboard.writeText(link);
      onToast('Инвайт-ссылка скопирована');
    } catch (e: any) {
      onToast(e?.message || 'Ошибка создания ссылки');
    }
  }

  async function leaveActiveRoom() {
    if (!communityStore.activeRoomId) return;
    const id = communityStore.activeRoomId;
    try {
      await AppAPI.LeaveCommunityRoom(id);
      communityStore.activeRoomId = '';
      clearSubViews();
      await communityStore.refreshRooms();
      if (communityStore.rooms.length > 0) {
        await communityStore.selectRoom(communityStore.rooms[0].roomId);
      }
      onToast('Вы вышли из комнаты');
    } catch {}
  }

  function openShareById(shareId: string) {
    if (communityStore.roomShares.some((s) => s.shareId === shareId)) {
      isShareFormOpen = false;
      editingShare = null;
      selectedShareId = shareId;
    }
  }

  function copyPeerID() {
    if (communityStore.status.peerId) {
      navigator.clipboard?.writeText(communityStore.status.peerId).catch(() => {});
      onToast('PeerID скопирован');
    }
  }
</script>

<div class="h-full w-full flex bg-canvas text-white overflow-hidden select-text">
  <!-- Left Sidebar: Profile, Rooms, DMs -->
  <aside class="w-[248px] lg:w-[260px] flex-shrink-0 bg-canvas flex flex-col select-none">
    <!-- Profile & Signal Status -->
    <div class="px-4 pt-4 pb-3 space-y-2 flex-shrink-0">
      <div class="flex items-center justify-between gap-2">
        <div class="min-w-0">
          <div class="text-[13.5px] font-semibold text-white truncate">
            {communityStore.status.nickname || 'Ducke User'}
          </div>
          <button
            type="button"
            onclick={copyPeerID}
            class="text-[11px] font-mono text-white/40 hover:text-white/80 flex items-center gap-1 transition-colors duration-150 cursor-pointer"
          >
            <span>{communityStore.status.peerId ? communityStore.status.peerId.slice(0, 12) + '…' : '—'}</span>
            <Copy size={11} />
          </button>
        </div>
        <button
          type="button"
          onclick={onOpenSettings}
          title="Настройки сообщества"
          aria-label="Настройки сообщества"
          class="p-1.5 rounded-[6px] text-white/40 hover:text-white hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer"
        >
          <Gear size={15} />
        </button>
      </div>

      <div class="flex items-center gap-1.5 text-[11px] text-white/40">
        <span
          class="w-1.5 h-1.5 rounded-full flex-shrink-0 {communityStore.status.state === 'connected'
            ? 'bg-accent'
            : communityStore.status.state === 'connecting'
              ? 'bg-white/40'
              : 'bg-white/20'}"
        ></span>
        <span class="truncate">
          {#if !communityStore.status.signalUrl}
            Сигнальный сервер не задан
          {:else if communityStore.status.state === 'connected'}
            В сети · пиров: {communityStore.status.connectedPeers}
          {:else if communityStore.status.state === 'connecting'}
            Подключение…
          {:else}
            Нет связи с сервером
          {/if}
        </span>
      </div>
    </div>

    <!-- Room Actions -->
    <div class="px-3 pb-3 grid grid-cols-3 gap-1 flex-shrink-0">
      <button
        type="button"
        onclick={() => openRoomAction('create')}
        title="Создать комнату"
        class="h-8 rounded-[6px] text-[11.5px] flex items-center justify-center gap-1 transition-colors duration-150 cursor-pointer {roomActionView === 'create'
          ? 'bg-white/[0.10] text-white font-medium'
          : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/70 hover:text-white'}"
      >
        <Plus size={13} class={roomActionView === 'create' ? 'text-accent' : ''} />
        <span>Создать</span>
      </button>
      <button
        type="button"
        onclick={() => openRoomAction('join')}
        title="Войти по инвайт-ссылке"
        class="h-8 rounded-[6px] text-[11.5px] flex items-center justify-center gap-1 transition-colors duration-150 cursor-pointer {roomActionView === 'join'
          ? 'bg-white/[0.10] text-white font-medium'
          : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/70 hover:text-white'}"
      >
        <SignIn size={13} class={roomActionView === 'join' ? 'text-accent' : ''} />
        <span>Войти</span>
      </button>
      <button
        type="button"
        onclick={() => openRoomAction('public')}
        title="Публичные комнаты"
        class="h-8 rounded-[6px] text-[11.5px] flex items-center justify-center gap-1 transition-colors duration-150 cursor-pointer {roomActionView === 'public'
          ? 'bg-white/[0.10] text-white font-medium'
          : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/70 hover:text-white'}"
      >
        <Globe size={13} class={roomActionView === 'public' ? 'text-accent' : ''} />
        <span>Каталог</span>
      </button>
    </div>

    <!-- Rooms & DMs List -->
    <div class="flex-1 overflow-y-auto custom-scrollbar px-2.5 pb-4 space-y-5">
      <div class="space-y-0.5">
        <div class="px-2.5 pb-1 text-[10.5px] font-medium uppercase tracking-wider text-white/35">
          Комнаты ({communityStore.rooms.length})
        </div>
        {#each communityStore.rooms as room (room.roomId)}
          {@const active =
            roomActionView === null &&
            communityStore.activeMode === 'room' &&
            communityStore.activeRoomId === room.roomId}
          <button
            type="button"
            onclick={() => selectRoomItem(room.roomId)}
            class="relative w-full px-3 py-2 rounded-[7px] text-left flex items-center justify-between gap-2 transition-colors duration-150 cursor-pointer {active
              ? 'bg-white/[0.08] text-white'
              : 'text-white/55 hover:bg-white/[0.04] hover:text-white/90'}"
          >
            {#if active}
              <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
            {/if}
            <div class="min-w-0">
              <div class="text-[12.5px] font-medium truncate">{room.title}</div>
              <div class="text-[10.5px] text-white/35 font-mono tabular-nums">
                онлайн: {room.onlineCount}
              </div>
            </div>
            {#if room.unreadCount > 0}
              <span class="min-w-[18px] text-center px-1.5 py-0.5 rounded-full bg-accent text-accent-fg text-[10px] font-semibold tabular-nums flex-shrink-0">
                {room.unreadCount}
              </span>
            {/if}
          </button>
        {/each}
      </div>

      <div class="space-y-0.5">
        <div class="px-2.5 pb-1 text-[10.5px] font-medium uppercase tracking-wider text-white/35">
          Личные сообщения
        </div>
        {#if communityStore.dmConversations.length === 0}
          <div class="px-2.5 py-1 text-[11.5px] text-white/25">Нет диалогов</div>
        {:else}
          {#each communityStore.dmConversations as conv (conv.peerId)}
            {@const active =
              roomActionView === null &&
              communityStore.activeMode === 'dm' &&
              communityStore.activeDmPeerId === conv.peerId}
            <button
              type="button"
              onclick={() => selectDmItem(conv.peerId)}
              class="relative w-full px-3 py-2 rounded-[7px] text-left flex items-center justify-between gap-2 transition-colors duration-150 cursor-pointer {active
                ? 'bg-white/[0.08] text-white'
                : 'text-white/55 hover:bg-white/[0.04] hover:text-white/90'}"
            >
              {#if active}
                <span class="absolute left-0 top-1/2 -translate-y-1/2 w-[2px] h-[16px] bg-accent rounded-r-full"></span>
              {/if}
              <div class="min-w-0">
                <div class="text-[12.5px] font-medium truncate">{conv.nickname || conv.peerId.slice(0, 8)}</div>
                <div class="text-[10.5px] text-white/35 truncate">{conv.lastMessage || '[вложение]'}</div>
              </div>
              {#if conv.unreadCount > 0}
                <span class="min-w-[18px] text-center px-1.5 py-0.5 rounded-full bg-accent text-accent-fg text-[10px] font-semibold tabular-nums flex-shrink-0">
                  {conv.unreadCount}
                </span>
              {/if}
            </button>
          {/each}
        {/if}
      </div>
    </div>
  </aside>

  <!-- Main Workspace -->
  <main class="flex-1 flex flex-col min-w-0 bg-canvas">
    {#if roomActionView}
      <RoomModals
        mode={roomActionView}
        canGoBack={Boolean(communityStore.activeRoom || communityStore.activeDmPeerId)}
        onClose={() => (roomActionView = null)}
        onSwitchMode={(m) => (roomActionView = m)}
        onRoomJoined={(roomId) => selectRoomItem(roomId)}
      />
    {:else if communityStore.activeMode === 'dm' && communityStore.activeDmPeerId}
      <header class="h-[52px] px-6 flex items-center justify-between flex-shrink-0">
        <div class="flex items-center gap-2.5 min-w-0">
          <ChatCircleText size={16} weight="fill" class="text-accent flex-shrink-0" />
          <span class="text-[15px] font-semibold text-white tracking-tight truncate">
            {communityStore.peerNickname(communityStore.activeDmPeerId)}
          </span>
          <span class="text-[11px] font-mono text-white/35 flex-shrink-0">
            {communityStore.activeDmPeerId.slice(0, 10)}…
          </span>
        </div>
      </header>
      <div class="flex-1 min-h-0">
        <CommunityChat mode="dm" targetId={communityStore.activeDmPeerId} />
      </div>
    {:else if communityStore.activeRoom}
      {@const room = communityStore.activeRoom}
      <header class="h-[52px] px-6 flex items-center justify-between gap-4 flex-shrink-0">
        <div class="flex items-center gap-4 min-w-0">
          <h2 class="text-[15px] font-semibold text-white tracking-tight truncate">{room.title}</h2>

          <nav class="flex items-center gap-1 flex-shrink-0">
            <button
              type="button"
              onclick={() => selectRoomTab('chat')}
              class="h-7 px-2.5 rounded-[6px] text-xs flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat'
                ? 'bg-white/[0.09] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.04]'}"
            >
              <ChatCircleText size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat' ? 'text-accent' : ''} />
              <span>Чат</span>
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('shares')}
              class="h-7 px-2.5 rounded-[6px] text-xs flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {(isShareFormOpen || selectedShare || communityStore.activeRoomTab === 'shares')
                ? 'bg-white/[0.09] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.04]'}"
            >
              <FolderSimple size={13} class={(isShareFormOpen || selectedShare || communityStore.activeRoomTab === 'shares') ? 'text-accent' : ''} />
              <span>Каталог ({communityStore.roomShares.length})</span>
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('members')}
              class="h-7 px-2.5 rounded-[6px] text-xs flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'members'
                ? 'bg-white/[0.09] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.04]'}"
            >
              <Users size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'members' ? 'text-accent' : ''} />
              <span>Участники ({room.onlineCount})</span>
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('activity')}
              class="h-7 px-2.5 rounded-[6px] text-xs flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'activity'
                ? 'bg-white/[0.09] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.04]'}"
            >
              <ArrowsLeftRight size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'activity' ? 'text-accent' : ''} />
              <span>Передачи</span>
              {#if communityStore.activeActivityCount > 0}
                <span class="min-w-[16px] text-center px-1 rounded-full bg-accent text-accent-fg text-[10px] font-semibold tabular-nums leading-[16px]">
                  {communityStore.activeActivityCount}
                </span>
              {/if}
            </button>
          </nav>
        </div>

        <div class="flex items-center gap-1.5 flex-shrink-0">
          <button
            type="button"
            onclick={copyInvite}
            class="h-7 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
          >
            <Copy size={13} />
            <span>Инвайт</span>
          </button>
          <button
            type="button"
            onclick={leaveActiveRoom}
            title="Покинуть комнату"
            aria-label="Покинуть комнату"
            class="h-7 w-7 rounded-[6px] text-white/40 hover:text-rose-300 hover:bg-rose-500/15 flex items-center justify-center transition-colors duration-150 cursor-pointer"
          >
            <SignOut size={14} />
          </button>
        </div>
      </header>

      <div class="flex-1 min-h-0">
        {#if isShareFormOpen}
          <ShareFolderModal
            roomId={room.roomId}
            {editingShare}
            onClose={() => {
              isShareFormOpen = false;
              editingShare = null;
            }}
            onSaved={() => communityStore.refreshShares(room.roomId)}
            onIndexStarted={() => {
              communityStore.refreshIndexTasks(room.roomId);
              communityStore.activeRoomTab = 'activity';
            }}
          />
        {:else if selectedShare}
          <ShareDetailDrawer
            share={selectedShare}
            onClose={() => (selectedShareId = null)}
            onEdit={(s) => {
              editingShare = s;
              selectedShareId = null;
              isShareFormOpen = true;
            }}
            onRefresh={() => communityStore.refreshShares(room.roomId)}
            {onToast}
          />
        {:else if communityStore.activeRoomTab === 'chat'}
          <div class="h-full flex min-h-0">
            <div class="flex-1 min-w-0 h-full">
              <CommunityChat mode="room" targetId={room.roomId} roomTitle={room.title} onOpenShareById={openShareById} />
            </div>

            <aside class="w-[228px] lg:w-[244px] flex-shrink-0 bg-panel hidden md:flex flex-col select-none">
              <div class="px-4 pt-3 pb-2 flex items-center justify-between text-[10.5px] font-medium uppercase tracking-wider text-white/35">
                <span>В сети · {onlineMembersRanked.length}</span>
                <span>Раздаёт</span>
              </div>
              <div class="flex-1 overflow-y-auto custom-scrollbar px-2.5 pb-4 space-y-0.5">
                {#each onlineMembersRanked as { member, sharedBytes } (member.peerId)}
                  {@const color = peerColor(member.peerId)}
                  {@const avatarUrl = member.avatarHash ? communityStore.mediaCache[member.avatarHash] : ''}
                  {#if member.isSelf}
                    <div class="w-full px-2.5 py-1.5 rounded-[7px] flex items-center gap-2.5 text-left">
                      <div
                        class="w-7 h-7 rounded-full flex-shrink-0 relative flex items-center justify-center"
                        style={avatarUrl ? '' : `background-color: ${color}22; color: ${color}`}
                      >
                        {#if avatarUrl}
                          <img src={avatarUrl} alt={member.nickname} class="w-full h-full rounded-full object-cover" />
                        {:else}
                          <span class="text-[10.5px] font-semibold">{peerInitials(member.nickname)}</span>
                        {/if}
                        <span class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-accent ring-2 ring-panel"></span>
                      </div>
                      <div class="min-w-0 flex-1">
                        <div class="text-[12.5px] font-medium truncate" style="color: {color}">
                          {member.nickname} <span class="text-white/35 font-normal">(вы)</span>
                        </div>
                        {#if member.role === 'owner'}
                          <div class="text-[10.5px] text-white/35 leading-tight">владелец</div>
                        {:else if member.role === 'moderator'}
                          <div class="text-[10.5px] text-white/35 leading-tight">модератор</div>
                        {/if}
                      </div>
                      <span class="flex-shrink-0 text-[11px] font-mono tabular-nums {sharedBytes > 0 ? 'text-white/65' : 'text-white/25'}">
                        {sharedBytes > 0 ? formatBytes(sharedBytes) : '—'}
                      </span>
                    </div>
                  {:else}
                    <button
                      type="button"
                      onclick={() => selectDmItem(member.peerId)}
                      title="Написать {member.nickname}"
                      class="w-full px-2.5 py-1.5 rounded-[7px] flex items-center gap-2.5 text-left hover:bg-white/[0.04] transition-colors duration-150 cursor-pointer"
                    >
                      <div
                        class="w-7 h-7 rounded-full flex-shrink-0 relative flex items-center justify-center"
                        style={avatarUrl ? '' : `background-color: ${color}22; color: ${color}`}
                      >
                        {#if avatarUrl}
                          <img src={avatarUrl} alt={member.nickname} class="w-full h-full rounded-full object-cover" />
                        {:else}
                          <span class="text-[10.5px] font-semibold">{peerInitials(member.nickname)}</span>
                        {/if}
                        <span class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-accent ring-2 ring-panel"></span>
                      </div>
                      <div class="min-w-0 flex-1">
                        <div class="text-[12.5px] font-medium truncate" style="color: {color}">
                          {member.nickname}
                        </div>
                        {#if member.role === 'owner'}
                          <div class="text-[10.5px] text-white/35 leading-tight">владелец</div>
                        {:else if member.role === 'moderator'}
                          <div class="text-[10.5px] text-white/35 leading-tight">модератор</div>
                        {/if}
                      </div>
                      <span class="flex-shrink-0 text-[11px] font-mono tabular-nums {sharedBytes > 0 ? 'text-white/65' : 'text-white/25'}">
                        {sharedBytes > 0 ? formatBytes(sharedBytes) : '—'}
                      </span>
                    </button>
                  {/if}
                {/each}
              </div>
            </aside>
          </div>
        {:else if communityStore.activeRoomTab === 'shares'}
          <CommunitySharesView
            shares={communityStore.roomShares}
            onAddShare={() => {
              editingShare = null;
              selectedShareId = null;
              isShareFormOpen = true;
            }}
            onSelectShare={(s) => {
              isShareFormOpen = false;
              editingShare = null;
              selectedShareId = s.shareId;
            }}
          />
        {:else if communityStore.activeRoomTab === 'activity'}
          <CommunityActivityView
            roomId={room.roomId}
            onOpenShareById={openShareById}
            {onToast}
          />
        {:else}
          <CommunityMembersPanel
            {room}
            members={communityStore.roomMembers}
            onOpenDM={(peerId) => selectDmItem(peerId)}
            onRefresh={() => communityStore.refreshMembers(room.roomId)}
          />
        {/if}
      </div>
    {:else}
      <div class="flex-1 flex flex-col items-center justify-center text-center p-8 space-y-5">
        <UsersThree size={40} class="text-white/15" />
        <div class="space-y-1.5 max-w-md">
          <h2 class="text-lg font-semibold text-white tracking-tight">Сообщество Ducke</h2>
          <p class="text-[13px] text-white/45 leading-relaxed">
            Зашифрованные P2P-комнаты с общим чатом, личными сообщениями и обменом папками и файлами напрямую между пользователями.
          </p>
        </div>
        <div class="flex flex-wrap items-center justify-center gap-2">
          <button
            type="button"
            onclick={() => openRoomAction('create')}
            class="h-9 px-4 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 transition-colors duration-150 cursor-pointer"
          >
            Создать комнату
          </button>
          <button
            type="button"
            onclick={() => openRoomAction('join')}
            class="h-9 px-4 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
          >
            Войти по инвайту
          </button>
          <button
            type="button"
            onclick={() => openRoomAction('public')}
            class="h-9 px-4 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
          >
            Публичные комнаты
          </button>
          {#if !communityStore.status.signalUrl}
            <button
              type="button"
              onclick={onOpenSettings}
              class="h-9 px-4 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-xs text-white/55 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Настроить сервер
            </button>
          {/if}
        </div>
      </div>
    {/if}
  </main>
</div>
