<script lang="ts">
  import { onMount } from 'svelte';
  import {
    UsersThree,
    ChatCircleText,
    FolderSimple,
    Users,
    ArrowsLeftRight,
    Copy,
    SidebarSimple,
    GearSix,
    Shield,
    Crown,
    MagnifyingGlass,
    Bell,
    BellRinging,
    BellSlash,
    Prohibit,
    Trash
  } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { peerColorForTheme, peerInitials } from '../../utils/communityFormat';
  import CommunitySidebar from './CommunitySidebar.svelte';
  import CommunityRightSidebar from './CommunityRightSidebar.svelte';
  import CommunityChat from './CommunityChat.svelte';
  import CommunitySharesView from './CommunitySharesView.svelte';
  import CommunityMembersPanel from './CommunityMembersPanel.svelte';
  import CommunityActivityView from './CommunityActivityView.svelte';
  import CommunityRoomManagePanel from './CommunityRoomManagePanel.svelte';
  import RoomModals from './RoomModals.svelte';
  import RoomLeaveOrDeleteModal from './RoomLeaveOrDeleteModal.svelte';
  import ShareFolderModal from './ShareFolderModal.svelte';
  import ShareDetailDrawer from './ShareDetailDrawer.svelte';
  import CommunityVideoPlayer from './CommunityVideoPlayer.svelte';
  import type { ShareCategory, ShareDTO } from '../../types/community';

  const RIGHT_SIDEBAR_KEY = 'ducke_community_right_sidebar';

  function readRightSidebarPref(): boolean {
    if (typeof window === 'undefined') return true;
    try {
      const raw = window.localStorage.getItem(RIGHT_SIDEBAR_KEY);
      return raw === null ? true : raw === 'true';
    } catch {
      return true;
    }
  }

  let {
    onOpenSettings = () => {},
    onOpenDownloads = () => {},
    onToast = (_msg: string) => {}
  }: {
    onOpenSettings?: () => void;
    onOpenDownloads?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  let roomDownloadsCount = $derived(
    communityStore.activeRoomId
      ? downloadsStore.getP2PDownloadsForRoom(communityStore.activeRoomId).length
      : 0
  );

  let roomActionView = $state<'create' | 'join' | 'public' | null>(null);
  let isShareFormOpen = $state(false);
  let newSharePreset = $state<{ category?: ShareCategory; subcategory?: string } | null>(null);
  let editingShare = $state<ShareDTO | null>(null);
  let selectedShareId = $state<string | null>(null);
  let selectedShareFallback = $state<ShareDTO | null>(null);
  let watchingStream = $state<{ roomId: string; share: ShareDTO; relPath?: string } | null>(null);
  let isRightSidebarOpen = $state<boolean>(readRightSidebarPref());
  let chatSearchOpen = $state(false);
  let notifyMenuOpen = $state(false);
  let confirmDeleteDmPeerId = $state<string | null>(null);
  let confirmDeleteDmTimer: ReturnType<typeof setTimeout> | null = null;

  let activeDmBlocked = $derived(
    communityStore.dmConversations.find((c) => c.peerId === communityStore.activeDmPeerId)?.isBlocked ?? false
  );

  async function setRoomNotifyMode(mode: 'default' | 'all' | 'mentions' | 'muted') {
    const rid = communityStore.activeRoomId;
    notifyMenuOpen = false;
    if (!rid) return;
    try {
      await CommunityAPI.SetRoomNotifyMode(rid, mode);
      await communityStore.refreshRooms();
      const labels: Record<string, string> = {
        default: 'Уведомления: по умолчанию',
        all: 'Уведомления: все сообщения',
        mentions: 'Уведомления: только @упоминания',
        muted: 'Уведомления комнаты отключены'
      };
      onToast(labels[mode] || 'Сохранено');
    } catch (e: any) {
      onToast(e?.message || String(e));
    }
  }

  async function toggleBlockDmPeer(peerId: string) {
    try {
      const next = !activeDmBlocked;
      await CommunityAPI.SetCommunityPeerBlocked(peerId, next);
      await communityStore.refreshDMConversations();
      onToast(next ? 'Пользователь заблокирован' : 'Пользователь разблокирован');
    } catch (e: any) {
      onToast(e?.message || String(e));
    }
  }

  async function deleteDmThread(peerId: string) {
    if (confirmDeleteDmPeerId !== peerId) {
      confirmDeleteDmPeerId = peerId;
      if (confirmDeleteDmTimer) clearTimeout(confirmDeleteDmTimer);
      confirmDeleteDmTimer = setTimeout(() => {
        if (confirmDeleteDmPeerId === peerId) confirmDeleteDmPeerId = null;
      }, 3500);
      return;
    }
    confirmDeleteDmPeerId = null;
    try {
      await CommunityAPI.DeleteDMConversation(peerId);
      communityStore.dmMessages = [];
      await communityStore.refreshDMConversations();
      if (communityStore.rooms.length > 0) {
        await communityStore.selectRoom(communityStore.rooms[0].roomId);
      } else {
        communityStore.activeDmPeerId = '';
      }
      onToast('Диалог удалён');
    } catch (e: any) {
      onToast(e?.message || String(e));
    }
  }

  let selectedShare = $derived.by<ShareDTO | null>(() => {
    if (!selectedShareId) return null;
    return (
      communityStore.roomShares.find((s) => s.shareId === selectedShareId) ??
      communityStore.publications.find((s) => s.shareId === selectedShareId) ??
      communityStore.allShares.find((s) => s.shareId === selectedShareId) ??
      selectedShareFallback
    );
  });

  function toggleRightSidebar() {
    isRightSidebarOpen = !isRightSidebarOpen;
    try {
      window.localStorage.setItem(RIGHT_SIDEBAR_KEY, String(isRightSidebarOpen));
    } catch {}
  }

  onMount(() => {
    communityStore.init();
    void communityStore.refreshAll();
  });

  function clearSubViews() {
    isShareFormOpen = false;
    newSharePreset = null;
    editingShare = null;
    selectedShareId = null;
    selectedShareFallback = null;
  }

  function openRoomAction(mode: 'create' | 'join' | 'public') {
    roomActionView = roomActionView === mode ? null : mode;
    clearSubViews();
  }

  function selectRoomItem(roomId: string) {
    roomActionView = null;
    chatSearchOpen = false;
    notifyMenuOpen = false;
    clearSubViews();
    communityStore.selectRoom(roomId);
  }

  function selectDmItem(peerId: string) {
    roomActionView = null;
    chatSearchOpen = false;
    notifyMenuOpen = false;
    confirmDeleteDmPeerId = null;
    clearSubViews();
    communityStore.selectDM(peerId);
  }

  function selectRoomTab(tab: 'chat' | 'shares' | 'members' | 'activity' | 'manage') {
    clearSubViews();
    communityStore.activeRoomTab = tab;
  }

  $effect(() => {
    const r = communityStore.activeRoom;
    if (r && communityStore.activeRoomTab === 'manage' && !r.isOwner && !r.isModerator) {
      communityStore.activeRoomTab = 'chat';
    }
  });

  async function copyInvite() {
    if (!communityStore.activeRoomId) return;
    try {
      const link = await CommunityAPI.GetRoomInviteLink(communityStore.activeRoomId);
      await navigator.clipboard.writeText(link);
      onToast('Инвайт-ссылка скопирована');
    } catch (e: any) {
      onToast(e?.message || 'Ошибка создания ссылки');
    }
  }

  let roomActionModal = $state<{ mode: 'leave' | 'transfer' | 'delete'; peerId?: string } | null>(null);
  let busyOwnership = $state(false);

  async function handleAcceptOwnership() {
    if (!communityStore.activeRoomId) return;
    busyOwnership = true;
    try {
      await CommunityAPI.AcceptRoomOwnership(communityStore.activeRoomId);
      await communityStore.refreshRooms();
      await communityStore.refreshMembers(communityStore.activeRoomId);
      onToast('Вы стали владельцем комнаты');
    } catch (e: any) {
      onToast(e?.message || String(e));
    } finally {
      busyOwnership = false;
    }
  }

  async function handleDeclineOwnership() {
    if (!communityStore.activeRoomId) return;
    busyOwnership = true;
    try {
      await CommunityAPI.DeclineRoomOwnership(communityStore.activeRoomId);
      await communityStore.refreshRooms();
      onToast('Предложение отклонено');
    } catch (e: any) {
      onToast(e?.message || String(e));
    } finally {
      busyOwnership = false;
    }
  }

  async function handleRoomModalCompleted(action: 'left' | 'deleted' | 'transferred' | 'cancelled') {
    roomActionModal = null;
    if (action === 'left' || action === 'deleted') {
      communityStore.activeRoomId = '';
      clearSubViews();
      await communityStore.refreshRooms();
      if (communityStore.rooms.length > 0) {
        await communityStore.selectRoom(communityStore.rooms[0].roomId);
      }
    } else {
      await communityStore.refreshRooms();
      if (communityStore.activeRoomId) {
        await communityStore.refreshMembers(communityStore.activeRoomId);
      }
    }
  }

  function openShareById(shareId: string) {
    const found =
      communityStore.roomShares.find((s) => s.shareId === shareId) ??
      communityStore.allShares.find((s) => s.shareId === shareId) ??
      null;
    if (found) {
      isShareFormOpen = false;
      editingShare = null;
      selectedShareId = found.shareId;
      selectedShareFallback = found;
    }
  }

  function openShare(share: ShareDTO) {
    if (communityStore.activeMode === 'dm' && selectedShareId === share.shareId && !isShareFormOpen) {
      selectedShareId = null;
      selectedShareFallback = null;
      return;
    }
    isShareFormOpen = false;
    editingShare = null;
    selectedShareId = share.shareId;
    void communityStore.refreshCrossRoomData();
    selectedShareFallback = share;
  }
</script>

<div class="h-full w-full flex bg-canvas text-white overflow-hidden select-text">
  <!-- Left Sidebar: Search, Filters, Pinned Rooms & DMs -->
  <CommunitySidebar
    {roomActionView}
    onOpenAction={openRoomAction}
    onSelectRoom={selectRoomItem}
    onSelectDM={selectDmItem}
    {onOpenSettings}
    {onToast}
  />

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
      {@const dmPeerId = communityStore.activeDmPeerId}
      {@const dmNick = communityStore.peerNickname(dmPeerId)}
      {@const dmColor = peerColorForTheme(dmPeerId, themeStore.resolvedTheme === 'light')}
      {@const dmAvatarHash = communityStore.peerAvatarHash(dmPeerId)}
      {@const dmAvatarUrl = dmAvatarHash ? communityStore.mediaCache[dmAvatarHash] : ''}
      {@const dmMembersSource = communityStore.allMembers.length > 0 ? communityStore.allMembers : communityStore.roomMembers}
      {@const dmSharesSource = communityStore.allShares.length > 0 ? communityStore.allShares : communityStore.roomShares}
      {@const dmOnline = dmMembersSource.some((m) => m.peerId === dmPeerId && m.online !== false)}
      <header class="h-[48px] px-4 border-b border-white/[0.06] flex items-center justify-between gap-3 flex-shrink-0">
        <div class="flex items-center gap-2.5 min-w-0">
          <div
            class="w-7 h-7 squircle flex-shrink-0 relative flex items-center justify-center"
            style={dmAvatarUrl ? '' : `background-color: ${dmColor}20; color: ${dmColor}`}
          >
            {#if dmAvatarUrl}
              <img src={dmAvatarUrl} alt={dmNick} class="w-full h-full squircle object-cover" />
            {:else}
              <span class="text-[10px] font-semibold">{peerInitials(dmNick)}</span>
            {/if}
            {#if dmOnline}
              <span class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-accent ring-2 ring-canvas"></span>
            {/if}
          </div>
          <span class="text-[13.5px] font-semibold text-white tracking-tight truncate">
            {dmNick}
          </span>
        </div>
        <div class="flex items-stretch flex-shrink-0">
          <button
            type="button"
            onclick={() => (chatSearchOpen = !chatSearchOpen)}
            title="Поиск по сообщениям (Ctrl+F)"
            aria-label="Поиск по сообщениям"
            class="w-10 h-full rounded-none flex items-center justify-center transition-colors cursor-pointer {chatSearchOpen
              ? 'bg-white/[0.08] text-accent'
              : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
          >
            <MagnifyingGlass size={15} />
          </button>
          <button
            type="button"
            onclick={() => void toggleBlockDmPeer(dmPeerId)}
            title={activeDmBlocked ? 'Разблокировать пользователя' : 'Заблокировать пользователя'}
            aria-label={activeDmBlocked ? 'Разблокировать пользователя' : 'Заблокировать пользователя'}
            class="w-10 h-full rounded-none flex items-center justify-center transition-colors cursor-pointer {activeDmBlocked
              ? 'text-rose-400 bg-rose-500/10 hover:bg-rose-500/20'
              : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
          >
            <Prohibit size={15} />
          </button>
          <button
            type="button"
            onclick={() => void deleteDmThread(dmPeerId)}
            title={confirmDeleteDmPeerId === dmPeerId ? 'Нажмите ещё раз для удаления диалога' : 'Удалить диалог'}
            aria-label="Удалить диалог"
            class="h-full px-3 rounded-none flex items-center gap-1 transition-colors cursor-pointer text-xs {confirmDeleteDmPeerId === dmPeerId
              ? 'bg-rose-500/20 text-rose-300 font-medium'
              : 'text-white/45 hover:text-rose-300 hover:bg-rose-500/10'}"
          >
            <Trash size={14} />
            {#if confirmDeleteDmPeerId === dmPeerId}
              <span>Удалить?</span>
            {/if}
          </button>
          <button
            type="button"
            onclick={toggleRightSidebar}
            title={isRightSidebarOpen ? 'Скрыть панель' : 'Показать панель'}
            aria-label="Переключить правую панель"
            aria-pressed={isRightSidebarOpen}
            class="hidden md:flex w-12 h-full rounded-none items-center justify-center transition-colors duration-150 cursor-pointer flex-shrink-0 {isRightSidebarOpen
              ? 'bg-white/[0.08] text-accent'
              : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
          >
            <SidebarSimple size={15} weight={isRightSidebarOpen ? 'fill' : 'regular'} />
          </button>
        </div>
      </header>
      <div class="flex-1 min-h-0 flex">
        <div class="flex-1 min-w-0 h-full">
          {#if isShareFormOpen && editingShare}
            <ShareFolderModal
              roomId={editingShare.roomId}
              {editingShare}
              onClose={() => {
                isShareFormOpen = false;
                editingShare = null;
              }}
              onSaved={() => {
                if (editingShare) communityStore.refreshShares(editingShare.roomId);
                void communityStore.refreshCrossRoomData();
              }}
              onIndexStarted={() => {
                if (editingShare) communityStore.refreshIndexTasks(editingShare.roomId);
              }}
            />
          {:else if selectedShare}
            <ShareDetailDrawer
              share={selectedShare}
              onSource={openShare}
              onClose={() => {
                selectedShareId = null;
                selectedShareFallback = null;
              }}
              onEdit={(s) => {
                editingShare = s;
                selectedShareId = null;
                selectedShareFallback = null;
                isShareFormOpen = true;
              }}
              onRefresh={() => {
                if (selectedShare) communityStore.refreshShares(selectedShare.roomId);
                void communityStore.refreshCrossRoomData();
              }}
              onWatch={(s, relPath) => (watchingStream = { roomId: s.roomId, share: s, relPath })}
              {onOpenDownloads}
              {onToast}
            />
          {:else}
            <CommunityChat
              mode="dm"
              targetId={dmPeerId}
              isBlocked={activeDmBlocked}
              bind:searchOpen={chatSearchOpen}
              onUnblock={() => void toggleBlockDmPeer(dmPeerId)}
              onOpenShareById={openShareById}
            />
          {/if}
        </div>
        {#if isRightSidebarOpen}
          <CommunityRightSidebar
            mode="dm"
            room={communityStore.activeRoom}
            dmPeerId={communityStore.activeDmPeerId}
            members={dmMembersSource}
            shares={dmSharesSource}
            uploads={communityStore.roomUploads}
            indexTasks={communityStore.indexTasks}
            {selectedShareId}
            onOpenDM={(peerId) => selectDmItem(peerId)}
            onOpenShareById={openShareById}
            onSelectShare={openShare}
            onOpenRoomTab={(tab) => selectRoomTab(tab)}
            onRefreshMembers={() => {
              if (communityStore.activeRoomId) communityStore.refreshMembers(communityStore.activeRoomId);
              void communityStore.refreshCrossRoomData();
            }}
            {onToast}
          />
        {/if}
      </div>
    {:else if communityStore.activeRoom}
      {@const room = communityStore.activeRoom}
      <header class="h-[48px] px-0 border-b border-white/[0.06] flex items-stretch justify-between gap-0 flex-shrink-0">
        <div class="flex items-stretch min-w-0">
          <h2 class="px-5 flex items-center text-[13.5px] font-semibold text-white tracking-tight truncate min-w-[72px]">{room.title}</h2>

          <nav class="flex items-stretch min-w-0 overflow-x-auto no-scrollbar">
            <button
              type="button"
              onclick={() => selectRoomTab('chat')}
              class="relative h-full px-4 rounded-none text-xs inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat'
                ? 'bg-white/[0.04] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
            >
              <ChatCircleText size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat' ? 'text-accent' : ''} />
              <span>Чат</span>
              {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat'}
                <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
              {/if}
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('shares')}
              class="relative h-full px-4 rounded-none text-xs inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {(isShareFormOpen || selectedShare || communityStore.activeRoomTab === 'shares')
                ? 'bg-white/[0.04] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
            >
              <FolderSimple size={13} class={(isShareFormOpen || selectedShare || communityStore.activeRoomTab === 'shares') ? 'text-accent' : ''} />
              <span>Каталог</span>
              {#if communityStore.roomShares.length > 0}
                <span class="text-[10.5px] font-mono tabular-nums text-white/35">{communityStore.roomShares.length}</span>
              {/if}
              {#if isShareFormOpen || selectedShare || communityStore.activeRoomTab === 'shares'}
                <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
              {/if}
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('members')}
              class="relative h-full px-4 rounded-none text-xs inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'members'
                ? 'bg-white/[0.04] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
            >
              <Users size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'members' ? 'text-accent' : ''} />
              <span>Участники</span>
              {#if room.onlineCount > 0}
                <span class="text-[10.5px] font-mono tabular-nums text-white/35">{room.onlineCount}</span>
              {/if}
              {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'members'}
                <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
              {/if}
            </button>
            <button
              type="button"
              onclick={() => selectRoomTab('activity')}
              class="relative h-full px-4 rounded-none text-xs inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'activity'
                ? 'bg-white/[0.04] text-white font-medium'
                : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
            >
              <ArrowsLeftRight size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'activity' ? 'text-accent' : ''} />
              <span>Передачи</span>
              {#if communityStore.activeActivityCount + roomDownloadsCount > 0}
                <span class="px-1.5 py-0.5 rounded-none bg-accent text-accent-fg font-mono text-[10px] font-semibold tabular-nums leading-none">
                  {communityStore.activeActivityCount + roomDownloadsCount}
                </span>
              {/if}
              {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'activity'}
                <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
              {/if}
            </button>
            {#if room.isOwner || room.isModerator}
              <button
                type="button"
                onclick={() => selectRoomTab('manage')}
                class="relative h-full px-4 rounded-none text-xs inline-flex items-center gap-1.5 flex-shrink-0 whitespace-nowrap transition-colors duration-150 cursor-pointer {!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'manage'
                  ? 'bg-white/[0.04] text-white font-medium'
                  : 'text-white/45 hover:text-white/85 hover:bg-white/[0.03]'}"
              >
                {#if room.isOwner}
                  <GearSix size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'manage' ? 'text-accent' : ''} />
                  <span>Настройки</span>
                {:else}
                  <Shield size={13} class={!isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'manage' ? 'text-accent' : ''} />
                  <span>Модерация</span>
                {/if}
                {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'manage'}
                  <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white pointer-events-none"></span>
                {/if}
              </button>
            {/if}
          </nav>
        </div>

        <div class="flex items-stretch flex-shrink-0">
          {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat'}
            <button
              type="button"
              onclick={() => (chatSearchOpen = !chatSearchOpen)}
              title="Поиск по сообщениям (Ctrl+F)"
              aria-label="Поиск по сообщениям"
              class="w-10 h-full rounded-none flex items-center justify-center transition-colors cursor-pointer {chatSearchOpen
                ? 'bg-white/[0.08] text-accent'
                : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
            >
              <MagnifyingGlass size={15} />
            </button>
          {/if}
          <div class="relative flex items-stretch">
            <button
              type="button"
              onclick={() => (notifyMenuOpen = !notifyMenuOpen)}
              title="Уведомления комнаты"
              aria-label="Уведомления комнаты"
              class="w-10 h-full rounded-none flex items-center justify-center transition-colors cursor-pointer {room.notifyMode === 'muted'
                ? 'text-white/30 hover:text-white hover:bg-white/[0.06]'
                : room.notifyMode === 'all'
                  ? 'text-accent hover:bg-white/[0.06]'
                  : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
            >
              {#if room.notifyMode === 'muted'}
                <BellSlash size={15} />
              {:else if room.notifyMode === 'all'}
                <BellRinging size={15} />
              {:else}
                <Bell size={15} />
              {/if}
            </button>
            {#if notifyMenuOpen}
              <div class="absolute right-0 top-full w-52 rounded-none bg-[#14171f] border border-white/10 p-1 z-30">
                {#each [
                  { id: 'default', label: 'По умолчанию' },
                  { id: 'all', label: 'Все сообщения' },
                  { id: 'mentions', label: 'Только @упоминания' },
                  { id: 'muted', label: 'Отключить уведомления' }
                ] as opt (opt.id)}
                  {@const cur = (room.notifyMode || 'default') === opt.id}
                  <button
                    type="button"
                    onclick={() => void setRoomNotifyMode(opt.id as 'default' | 'all' | 'mentions' | 'muted')}
                    class="w-full px-2.5 py-1.5 rounded-none text-left text-xs transition-colors cursor-pointer {cur
                      ? 'bg-white/[0.12] text-white font-medium'
                      : 'text-white/70 hover:text-white hover:bg-white/[0.06]'}"
                  >
                    {opt.label}
                  </button>
                {/each}
              </div>
            {/if}
          </div>
          <button
            type="button"
            onclick={copyInvite}
            class="h-full px-4 rounded-none bg-transparent hover:bg-white/[0.06] text-xs text-white/80 hover:text-white flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
          >
            <Copy size={13} />
            <span>Инвайт</span>
          </button>
          {#if !isShareFormOpen && !selectedShare && communityStore.activeRoomTab === 'chat'}
            <button
              type="button"
              onclick={toggleRightSidebar}
              title={isRightSidebarOpen ? 'Скрыть панель участников' : 'Показать панель участников'}
              aria-label="Переключить панель участников"
              aria-pressed={isRightSidebarOpen}
              class="hidden md:flex w-12 h-full rounded-none items-center justify-center transition-colors duration-150 cursor-pointer {isRightSidebarOpen
                ? 'bg-white/[0.08] text-accent'
                : 'text-white/45 hover:text-white hover:bg-white/[0.06]'}"
            >
              <SidebarSimple size={15} weight={isRightSidebarOpen ? 'fill' : 'regular'} />
            </button>
          {/if}
        </div>
      </header>

      {#if room.pendingTransfer?.isForMe}
        <div class="px-5 py-2.5 bg-accent/10 border-b border-accent/25 flex flex-wrap items-center justify-between gap-3 flex-shrink-0">
          <div class="flex items-center gap-2 text-xs text-white/90 min-w-0">
            <Crown size={14} class="text-accent flex-shrink-0" />
            <span class="truncate">
              Владелец <span class="font-medium text-white">{room.pendingTransfer.fromNickname}</span> предлагает передать вам права владельца этой комнаты
            </span>
          </div>
          <div class="flex items-center gap-2 flex-shrink-0">
            <button
              type="button"
              disabled={busyOwnership}
              onclick={handleDeclineOwnership}
              class="h-7 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer disabled:opacity-40"
            >
              Отклонить
            </button>
            <button
              type="button"
              disabled={busyOwnership}
              onclick={handleAcceptOwnership}
              class="h-7 px-3 rounded-none bg-accent text-accent-fg hover:opacity-90 text-xs font-medium transition-opacity cursor-pointer disabled:opacity-40"
            >
              Принять права
            </button>
          </div>
        </div>
      {/if}

      <div class="flex-1 min-h-0">
        {#if isShareFormOpen}
          <ShareFolderModal
            roomId={editingShare?.roomId ?? room.roomId}
            {editingShare}
            initialCategory={newSharePreset?.category}
            initialSubcategory={newSharePreset?.subcategory}
            onClose={() => {
              isShareFormOpen = false;
              newSharePreset = null;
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
            onSource={openShare}
            canModerate={communityStore.rooms.find((r) => r.roomId === selectedShare?.roomId)?.isModerator}
            onClose={() => {
              selectedShareId = null;
              selectedShareFallback = null;
            }}
            onEdit={(s) => {
              editingShare = s;
              selectedShareId = null;
              selectedShareFallback = null;
              isShareFormOpen = true;
            }}
            onRefresh={() => communityStore.refreshShares(room.roomId)}
            onWatch={(s, relPath) => (watchingStream = { roomId: s.roomId, share: s, relPath })}
            {onOpenDownloads}
            {onToast}
          />
        {:else if communityStore.activeRoomTab === 'chat'}
          <div class="h-full flex min-h-0">
            <div class="flex-1 min-w-0 h-full">
              <CommunityChat
                mode="room"
                targetId={room.roomId}
                roomTitle={room.title}
                isRoomOwner={room.isOwner}
                canModerate={room.isModerator}
                bind:searchOpen={chatSearchOpen}
                onOpenShareById={openShareById}
                onOpenDM={(peerId) => selectDmItem(peerId)}
              />
            </div>

            {#if isRightSidebarOpen}
              <CommunityRightSidebar
                mode="room"
                {room}
                members={communityStore.roomMembers}
                shares={communityStore.roomShares}
                uploads={communityStore.roomUploads}
                indexTasks={communityStore.indexTasks}
                {selectedShareId}
                onOpenDM={(peerId) => selectDmItem(peerId)}
                onOpenShareById={openShareById}
                onSelectShare={openShare}
                onOpenRoomTab={(tab) => selectRoomTab(tab)}
                onRefreshMembers={() => communityStore.refreshMembers(room.roomId)}
                {onToast}
              />
            {/if}
          </div>
        {:else if communityStore.activeRoomTab === 'shares'}
          <CommunitySharesView
            shares={communityStore.roomShares}
            onAddShare={(preset) => {
              editingShare = null;
              selectedShareId = null;
              selectedShareFallback = null;
              newSharePreset = preset ?? null;
              isShareFormOpen = true;
            }}
            onSelectShare={openShare}
          />
        {:else if communityStore.activeRoomTab === 'activity'}
          <CommunityActivityView
            roomId={room.roomId}
            onOpenShareById={openShareById}
            {onOpenDownloads}
            {onToast}
          />
        {:else if communityStore.activeRoomTab === 'manage' && (room.isOwner || room.isModerator)}
          <CommunityRoomManagePanel
            {room}
            members={communityStore.roomMembers}
            shares={communityStore.roomShares}
            onRefreshRoom={() => void communityStore.refreshRooms()}
            onRefreshMembers={() => void communityStore.refreshMembers(room.roomId)}
            onRefreshShares={() => {
              void communityStore.refreshShares(room.roomId);
              void communityStore.refreshCrossRoomData();
            }}
            onOpenTransferModal={() => (roomActionModal = { mode: 'transfer' })}
            onOpenLeaveModal={() => (roomActionModal = { mode: 'leave' })}
            onOpenDeleteModal={() => (roomActionModal = { mode: 'delete' })}
            {onToast}
          />
        {:else}
          <CommunityMembersPanel
            {room}
            members={communityStore.roomMembers}
            onOpenDM={(peerId) => selectDmItem(peerId)}
            onRefresh={() => communityStore.refreshMembers(room.roomId)}
            onOpenTransferModal={(peerId) => (roomActionModal = { mode: 'transfer', peerId })}
            onOpenLeaveModal={() => (roomActionModal = { mode: 'leave' })}
            {onToast}
          />
        {/if}
      </div>
      {#if roomActionModal}
        <RoomLeaveOrDeleteModal
          {room}
          mode={roomActionModal.mode}
          preselectedPeerId={roomActionModal.peerId || ''}
          onClose={() => (roomActionModal = null)}
          onCompleted={handleRoomModalCompleted}
          {onToast}
        />
      {/if}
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
            class="h-9 px-4 rounded-none bg-white text-canvas text-xs font-semibold uppercase tracking-[0.06em] hover:bg-white/90 transition-colors duration-150 cursor-pointer"
          >
            Создать комнату
          </button>
          <button
            type="button"
            onclick={() => openRoomAction('join')}
            class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
          >
            Войти по инвайту
          </button>
          <button
            type="button"
            onclick={() => openRoomAction('public')}
            class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
          >
            Публичные комнаты
          </button>
          {#if !communityStore.status.signalUrl}
            <button
              type="button"
              onclick={onOpenSettings}
              class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/55 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Настроить сервер
            </button>
          {/if}
        </div>
      </div>
    {/if}
  </main>

  {#if watchingStream}
    <CommunityVideoPlayer
      roomId={watchingStream.roomId}
      share={watchingStream.share}
      initialRelPath={watchingStream.relPath || ''}
      onClose={() => (watchingStream = null)}
      {onToast}
    />
  {/if}
</div>
