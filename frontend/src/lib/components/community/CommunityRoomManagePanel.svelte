<script lang="ts">
  import { untrack } from 'svelte';
  import {
    SlidersHorizontal,
    Shield,
    ShieldCheck,
    Key,
    Globe,
    Lock,
    Prohibit,
    Trash,
    Copy,
    Check,
    ArrowCounterClockwise,
    FolderSimple,
    SignOut,
    MagnifyingGlass,
    X,
    Warning,
    Crown
  } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { peerColorForTheme, peerInitials, formatBytes } from '../../utils/communityFormat';
  import type { RoomSummary, RoomMember, ShareDTO, BannedPeerDTO } from '../../types/community';

  let {
    room,
    members = [] as RoomMember[],
    shares = [] as ShareDTO[],
    onRefreshRoom = () => {},
    onRefreshMembers = () => {},
    onRefreshShares = () => {},
    onOpenTransferModal = () => {},
    onOpenLeaveModal = () => {},
    onOpenDeleteModal = () => {},
    onToast = (_msg: string) => {}
  }: {
    room: RoomSummary;
    members: RoomMember[];
    shares: ShareDTO[];
    onRefreshRoom: () => void;
    onRefreshMembers: () => void;
    onRefreshShares: () => void;
    onOpenTransferModal: () => void;
    onOpenLeaveModal: () => void;
    onOpenDeleteModal: () => void;
    onToast: (msg: string) => void;
  } = $props();

  type ManageTab = 'general' | 'moderation' | 'security';

  let activeTab = $state<ManageTab>('general');
  let lastRoomId = '';
  let isLight = $derived(themeStore.resolvedTheme === 'light');

  // General settings form (owner only)
  let editTitle = $state('');
  let editDescription = $state('');
  let editTags = $state('');
  let editIsPublic = $state(false);
  let isSavingInfo = $state(false);

  // Moderation state (owner & moderator)
  let bannedPeers = $state<BannedPeerDTO[]>([]);
  let isLoadingBanned = $state(false);
  let manualBanPeerId = $state('');
  let shareQuery = $state('');
  let confirmDeleteShareId = $state<string | null>(null);
  let confirmBanPeerId = $state<string | null>(null);
  let busyKey = $state<string | null>(null);

  // Security state (owner only)
  let inviteLink = $state('');
  let isLoadingInvite = $state(false);
  let copiedKey = $state<string | null>(null);
  let confirmRotate = $state(false);
  let confirmLeave = $state(false);

  let errorMsg = $state('');
  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  let confirmTimer: ReturnType<typeof setTimeout> | null = null;

  function syncFormFromRoom(r: RoomSummary) {
    editTitle = r.title || '';
    editDescription = r.description || '';
    editTags = (r.tags || []).join(', ');
    editIsPublic = Boolean(r.isPublic);
  }

  $effect(() => {
    const r = room;
    if (r.roomId !== lastRoomId) {
      lastRoomId = r.roomId;
      activeTab = r.isOwner ? 'general' : 'moderation';
      inviteLink = '';
      errorMsg = '';
      confirmRotate = false;
      confirmLeave = false;
      confirmDeleteShareId = null;
      confirmBanPeerId = null;
      manualBanPeerId = '';
      shareQuery = '';
      untrack(() => {
        syncFormFromRoom(r);
        void loadBanned();
      });
    } else if (!r.isOwner && activeTab !== 'moderation') {
      activeTab = 'moderation';
    }
  });

  $effect(() => {
    const _rid = room.roomId;
    const _bannedLen = (room.bannedPeers || []).length;
    void _rid;
    void _bannedLen;
    untrack(() => {
      void loadBanned();
    });
  });

  let normalizedEditTags = $derived(
    editTags
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
  );

  let isDirty = $derived(
    editTitle.trim() !== (room.title || '').trim() ||
      editDescription.trim() !== (room.description || '').trim() ||
      normalizedEditTags.join(',') !== (room.tags || []).join(',') ||
      editIsPublic !== Boolean(room.isPublic)
  );

  let ownerMember = $derived(members.find((m) => m.role === 'owner') ?? null);
  let moderatorMembers = $derived(members.filter((m) => m.role === 'moderator'));
  let promotableMembers = $derived(
    members.filter((m) => m.role === 'member' && !m.isSelf)
  );

  let filteredShares = $derived.by(() => {
    const q = shareQuery.trim().toLowerCase();
    if (!q) return shares;
    return shares.filter(
      (s) =>
        (s.title || '').toLowerCase().includes(q) ||
        (s.ownerNickname || '').toLowerCase().includes(q) ||
        (s.tags || []).some((t) => (t || '').toLowerCase().includes(q))
    );
  });

  function scheduleConfirmClear(kind: 'share' | 'ban' | 'rotate' | 'leave') {
    if (confirmTimer) clearTimeout(confirmTimer);
    confirmTimer = setTimeout(() => {
      if (kind === 'share') confirmDeleteShareId = null;
      if (kind === 'ban') confirmBanPeerId = null;
      if (kind === 'rotate') confirmRotate = false;
      if (kind === 'leave') confirmLeave = false;
    }, 4000);
  }

  function copyText(key: string, text: string, label: string) {
    if (!text) return;
    navigator.clipboard?.writeText(text).catch(() => {});
    copiedKey = key;
    onToast(label);
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      if (copiedKey === key) copiedKey = null;
    }, 1500);
  }

  async function loadBanned() {
    isLoadingBanned = true;
    try {
      const list = await CommunityAPI.GetRoomBannedPeers(room.roomId);
      bannedPeers = Array.isArray(list) ? list : [];
    } catch {
      bannedPeers = [];
    } finally {
      isLoadingBanned = false;
    }
  }

  async function saveGeneralSettings() {
    if (!editTitle.trim()) {
      errorMsg = 'Укажите название комнаты';
      return;
    }
    isSavingInfo = true;
    errorMsg = '';
    try {
      await CommunityAPI.UpdateCommunityRoom(
        room.roomId,
        editTitle.trim(),
        editDescription.trim(),
        normalizedEditTags,
        editIsPublic
      );
      await communityStore.refreshRooms();
      onRefreshRoom();
      onToast('Настройки комнаты сохранены');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isSavingInfo = false;
    }
  }

  async function setModerator(peerId: string, isMod: boolean) {
    busyKey = `mod:${peerId}`;
    errorMsg = '';
    try {
      await CommunityAPI.SetRoomModerator(room.roomId, peerId, isMod);
      onRefreshMembers();
      onRefreshRoom();
      onToast(isMod ? 'Модератор назначен' : 'Права модератора сняты');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }

  async function banByPeerId(peerId: string) {
    const id = peerId.trim();
    if (!id) return;
    if (confirmBanPeerId !== id) {
      confirmBanPeerId = id;
      scheduleConfirmClear('ban');
      return;
    }
    confirmBanPeerId = null;
    busyKey = `ban:${id}`;
    errorMsg = '';
    try {
      await CommunityAPI.BanRoomPeer(room.roomId, id);
      if (manualBanPeerId.trim() === id) manualBanPeerId = '';
      await loadBanned();
      onRefreshMembers();
      onRefreshRoom();
      onToast('Участник забанен, ключ комнаты обновлён');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }

  async function unbanPeer(peerId: string) {
    busyKey = `unban:${peerId}`;
    errorMsg = '';
    try {
      await CommunityAPI.UnbanRoomPeer(room.roomId, peerId);
      await loadBanned();
      onRefreshRoom();
      onToast('Участник разбанен');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }

  async function deleteShare(share: ShareDTO) {
    if (confirmDeleteShareId !== share.shareId) {
      confirmDeleteShareId = share.shareId;
      scheduleConfirmClear('share');
      return;
    }
    confirmDeleteShareId = null;
    busyKey = `share:${share.shareId}`;
    errorMsg = '';
    try {
      await CommunityAPI.DeleteSharedFolder(room.roomId, share.shareId);
      onRefreshShares();
      onToast(`Раздача «${share.title}» удалена из комнаты`);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }

  async function loadInviteLink() {
    isLoadingInvite = true;
    errorMsg = '';
    try {
      inviteLink = await CommunityAPI.GetRoomInviteLink(room.roomId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isLoadingInvite = false;
    }
  }

  async function rotateKey() {
    if (!confirmRotate) {
      confirmRotate = true;
      scheduleConfirmClear('rotate');
      return;
    }
    confirmRotate = false;
    busyKey = 'rotate';
    errorMsg = '';
    try {
      await CommunityAPI.RotateCommunityRoomKey(room.roomId);
      inviteLink = '';
      await communityStore.refreshRooms();
      onRefreshRoom();
      onToast('Ключ шифрования комнаты обновлён');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }

  async function cancelPendingTransfer() {
    busyKey = 'cancel-transfer';
    errorMsg = '';
    try {
      await CommunityAPI.CancelRoomOwnershipOffer(room.roomId);
      await communityStore.refreshRooms();
      onRefreshRoom();
      onToast('Предложение о передаче прав отозвано');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busyKey = null;
    }
  }
</script>

<div class="h-full w-full overflow-y-auto custom-scrollbar">
  <div class="w-full max-w-3xl px-6 py-5 lg:px-8 pb-16 space-y-6">
    <!-- Section Title & Sub-tabs -->
    <div class="space-y-4">
      <div class="flex items-center justify-between gap-3">
        <div class="min-w-0">
          <h3 class="text-base font-semibold text-white tracking-tight truncate">
            {room.isOwner ? 'Настройки и управление' : 'Модерация комнаты'}
          </h3>
          <p class="text-xs text-white/40 mt-0.5">
            {room.isOwner
              ? 'Параметры комнаты, роли, чёрный список, раздачи и шифрование'
              : 'Управление чёрным списком и удаление раздач в комнате'}
          </p>
        </div>
        <span class="text-[10.5px] font-mono tabular-nums text-white/35 flex-shrink-0">
          Эпоха #{room.keyEpoch}
        </span>
      </div>

      {#if room.isOwner}
        <div class="flex items-center gap-5 border-b border-white/[0.06] text-xs">
          <button
            type="button"
            onclick={() => {
              activeTab = 'general';
              errorMsg = '';
            }}
            class="pb-2.5 border-b-[1.5px] flex items-center gap-1.5 transition-colors cursor-pointer {activeTab === 'general'
              ? 'text-white font-medium border-accent'
              : 'text-white/45 hover:text-white/85 border-transparent'}"
          >
            <SlidersHorizontal size={13} class={activeTab === 'general' ? 'text-accent' : ''} />
            <span>Основные</span>
          </button>
          <button
            type="button"
            onclick={() => {
              activeTab = 'moderation';
              errorMsg = '';
              void loadBanned();
            }}
            class="pb-2.5 border-b-[1.5px] flex items-center gap-1.5 transition-colors cursor-pointer {activeTab === 'moderation'
              ? 'text-white font-medium border-accent'
              : 'text-white/45 hover:text-white/85 border-transparent'}"
          >
            <ShieldCheck size={13} class={activeTab === 'moderation' ? 'text-accent' : ''} />
            <span>Модерация</span>
            {#if bannedPeers.length > 0}
              <span class="text-[10.5px] font-mono tabular-nums text-white/35">{bannedPeers.length}</span>
            {/if}
          </button>
          <button
            type="button"
            onclick={() => {
              activeTab = 'security';
              errorMsg = '';
            }}
            class="pb-2.5 border-b-[1.5px] flex items-center gap-1.5 transition-colors cursor-pointer {activeTab === 'security'
              ? 'text-white font-medium border-accent'
              : 'text-white/45 hover:text-white/85 border-transparent'}"
          >
            <Key size={13} class={activeTab === 'security' ? 'text-accent' : ''} />
            <span>Безопасность</span>
          </button>
        </div>
      {/if}
    </div>

    {#if errorMsg}
      <div class="px-3.5 py-2.5 rounded-none bg-rose-500/10 text-xs text-rose-300 flex items-center justify-between gap-2">
        <span>{errorMsg}</span>
        <button type="button" onclick={() => (errorMsg = '')} class="text-rose-300/70 hover:text-rose-300 cursor-pointer">
          <X size={13} />
        </button>
      </div>
    {/if}

    {#if activeTab === 'general' && room.isOwner}
      <div class="max-w-xl space-y-5">
        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Название</span>
          <input
            type="text"
            bind:value={editTitle}
            maxlength="80"
            class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors"
          />
        </label>

        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Описание</span>
          <textarea
            bind:value={editDescription}
            rows="3"
            maxlength="400"
            placeholder="Правила, тематика, заметки…"
            class="w-full px-3 py-2 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors resize-none"
          ></textarea>
        </label>

        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Теги (через запятую)</span>
          <input
            type="text"
            bind:value={editTags}
            placeholder="coop, indie, mods"
            class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors"
          />
        </label>

        <div class="space-y-1.5">
          <span class="block text-[11px] font-medium uppercase tracking-wider text-white/45">Видимость</span>
          <div class="grid grid-cols-2 gap-2">
            <button
              type="button"
              onclick={() => (editIsPublic = false)}
              aria-pressed={!editIsPublic}
              class="px-3.5 py-2.5 rounded-none border text-left transition-colors duration-150 cursor-pointer flex items-start gap-2.5 {!editIsPublic
                ? 'bg-white/[0.08] border-accent/60 text-white'
                : 'bg-white/[0.03] border-white/[0.06] text-white/55 hover:bg-white/[0.05] hover:text-white/85'}"
            >
              <Lock size={15} class="flex-shrink-0 mt-0.5 {!editIsPublic ? 'text-accent' : 'text-white/40'}" />
              <div class="min-w-0">
                <div class="text-[12.5px] font-medium leading-tight">Приватная</div>
                <div class="text-[11px] text-white/40 mt-0.5 leading-snug">Только по инвайт-ссылке</div>
              </div>
            </button>

            <button
              type="button"
              onclick={() => (editIsPublic = true)}
              aria-pressed={editIsPublic}
              class="px-3.5 py-2.5 rounded-none border text-left transition-colors duration-150 cursor-pointer flex items-start gap-2.5 {editIsPublic
                ? 'bg-white/[0.08] border-accent/60 text-white'
                : 'bg-white/[0.03] border-white/[0.06] text-white/55 hover:bg-white/[0.05] hover:text-white/85'}"
            >
              <Globe size={15} class="flex-shrink-0 mt-0.5 {editIsPublic ? 'text-accent' : 'text-white/40'}" />
              <div class="min-w-0">
                <div class="text-[12.5px] font-medium leading-tight">Публичная</div>
                <div class="text-[11px] text-white/40 mt-0.5 leading-snug">Видна в каталоге сервера</div>
              </div>
            </button>
          </div>
          {#if editIsPublic && communityStore.status.state === 'connected' && !communityStore.status.publicDir}
            <div class="text-[11px] text-amber-300/85 pt-0.5">
              Текущий сигнальный сервер отключил каталог публичных комнат.
            </div>
          {/if}
        </div>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            disabled={isSavingInfo || !isDirty || !editTitle.trim()}
            onclick={saveGeneralSettings}
            class="h-9 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-40 transition-colors cursor-pointer"
          >
            {isSavingInfo ? 'Сохранение…' : 'Сохранить'}
          </button>
          {#if isDirty}
            <button
              type="button"
              onclick={() => syncFormFromRoom(room)}
              class="h-9 px-3 rounded-none text-xs text-white/45 hover:text-white hover:bg-white/[0.05] transition-colors cursor-pointer"
            >
              Сбросить
            </button>
          {/if}
        </div>
      </div>
    {:else if activeTab === 'moderation'}
      <div class="space-y-8">
        <!-- Moderators Section -->
        <section class="space-y-3">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-[11px] font-medium uppercase tracking-wider text-white/45">
              Роли · {1 + moderatorMembers.length}
            </h4>
          </div>

          <div class="space-y-0.5 -mx-2">
            {#if ownerMember}
              {@const color = peerColorForTheme(ownerMember.peerId, isLight)}
              <div class="px-2 py-2 rounded-none flex items-center justify-between gap-3">
                <div class="flex items-center gap-2.5 min-w-0">
                  <div
                    class="w-7 h-7 squircle flex-shrink-0 flex items-center justify-center text-[10px] font-semibold"
                    style="background-color: {color}20; color: {color}"
                  >
                    {peerInitials(ownerMember.nickname)}
                  </div>
                  <div class="min-w-0">
                    <div class="text-[13px] font-medium text-white truncate">{ownerMember.nickname}</div>
                    <div class="text-[10.5px] font-mono text-white/35 truncate">{ownerMember.peerId.slice(0, 14)}…</div>
                  </div>
                </div>
                <span class="text-[11px] text-accent flex items-center gap-1 flex-shrink-0">
                  <Shield size={12} weight="fill" />
                  <span>Владелец</span>
                </span>
              </div>
            {/if}

            {#each moderatorMembers as mod (mod.peerId)}
              {@const color = peerColorForTheme(mod.peerId, isLight)}
              <div class="px-2 py-2 rounded-none hover:bg-white/[0.04] flex items-center justify-between gap-3 transition-colors">
                <div class="flex items-center gap-2.5 min-w-0">
                  <div
                    class="w-7 h-7 squircle flex-shrink-0 flex items-center justify-center text-[10px] font-semibold"
                    style="background-color: {color}20; color: {color}"
                  >
                    {peerInitials(mod.nickname)}
                  </div>
                  <div class="min-w-0">
                    <div class="text-[13px] font-medium text-white/90 truncate">{mod.nickname}</div>
                    <div class="text-[10.5px] font-mono text-white/35 truncate">{mod.peerId.slice(0, 14)}…</div>
                  </div>
                </div>
                <div class="flex items-center gap-2 flex-shrink-0">
                  <span class="text-[11px] text-white/45 flex items-center gap-1">
                    <Shield size={12} />
                    <span>Модератор</span>
                  </span>
                  {#if room.isOwner}
                    <button
                      type="button"
                      disabled={busyKey === `mod:${mod.peerId}`}
                      onclick={() => setModerator(mod.peerId, false)}
                      class="h-6 px-2 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[11px] text-white/75 hover:text-white disabled:opacity-40 transition-colors cursor-pointer"
                    >
                      Снять
                    </button>
                  {/if}
                </div>
              </div>
            {/each}
          </div>

          {#if room.isOwner && promotableMembers.length > 0}
            <div class="pt-1 space-y-1.5">
              <div class="text-[11px] text-white/35">Назначить модератора</div>
              <div class="space-y-0.5 -mx-2 max-h-48 overflow-y-auto custom-scrollbar">
                {#each promotableMembers as m (m.peerId)}
                  {@const color = peerColorForTheme(m.peerId, isLight)}
                  <div class="px-2 py-1.5 rounded-none hover:bg-white/[0.04] flex items-center justify-between gap-3 transition-colors">
                    <div class="flex items-center gap-2.5 min-w-0">
                      <div
                        class="w-6 h-6 rounded-none flex-shrink-0 flex items-center justify-center text-[9.5px] font-semibold"
                        style="background-color: {color}20; color: {color}"
                      >
                        {peerInitials(m.nickname)}
                      </div>
                      <span class="text-[12.5px] text-white/80 truncate">{m.nickname}</span>
                      <span class="text-[10.5px] font-mono text-white/30 truncate">{m.peerId.slice(0, 8)}…</span>
                    </div>
                    <button
                      type="button"
                      disabled={busyKey === `mod:${m.peerId}`}
                      onclick={() => setModerator(m.peerId, true)}
                      class="h-6 px-2.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[11px] text-white/80 hover:text-white disabled:opacity-40 transition-colors cursor-pointer flex-shrink-0"
                    >
                      Назначить
                    </button>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        </section>

        <!-- Blacklist Section -->
        <section class="space-y-3 pt-4 border-t border-white/[0.06]">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-[11px] font-medium uppercase tracking-wider text-white/45">
              Чёрный список · {bannedPeers.length}
            </h4>
          </div>

          <div class="flex gap-2 max-w-lg">
            <input
              type="text"
              bind:value={manualBanPeerId}
              onkeydown={(e) => {
                if (e.key === 'Enter' && manualBanPeerId.trim()) {
                  void banByPeerId(manualBanPeerId);
                }
              }}
              placeholder="PeerID для блокировки…"
              class="flex-1 min-w-0 h-8 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors"
            />
            <button
              type="button"
              disabled={!manualBanPeerId.trim() || busyKey === `ban:${manualBanPeerId.trim()}`}
              onclick={() => banByPeerId(manualBanPeerId)}
              class="h-8 px-3 rounded-none text-xs flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-40 flex-shrink-0 {confirmBanPeerId && confirmBanPeerId === manualBanPeerId.trim()
                ? 'bg-rose-500/20 text-rose-300 font-medium'
                : 'bg-white/[0.06] hover:bg-rose-500/15 text-white/80 hover:text-rose-300'}"
            >
              <Prohibit size={13} />
              <span>{confirmBanPeerId && confirmBanPeerId === manualBanPeerId.trim() ? 'Точно забанить?' : 'Забанить'}</span>
            </button>
          </div>

          {#if isLoadingBanned}
            <div class="text-xs text-white/35 py-2">Загрузка…</div>
          {:else if bannedPeers.length === 0}
            <div class="text-xs text-white/35 py-1">Список пуст</div>
          {:else}
            <div class="space-y-0.5 -mx-2">
              {#each bannedPeers as bp (bp.peerId)}
                {@const label = bp.nickname || bp.peerId.slice(0, 12)}
                <div class="px-2 py-2 rounded-none hover:bg-white/[0.04] flex items-center justify-between gap-3 transition-colors">
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div class="w-7 h-7 squircle bg-white/[0.06] text-white/45 flex-shrink-0 flex items-center justify-center text-[10px] font-semibold">
                      {peerInitials(label)}
                    </div>
                    <div class="min-w-0">
                      <div class="text-[12.5px] font-medium text-white/85 truncate">{label}</div>
                      <button
                        type="button"
                        onclick={() => copyText(bp.peerId, bp.peerId, 'PeerID скопирован')}
                        class="inline-flex items-center gap-1 text-[10.5px] font-mono text-white/35 hover:text-white transition-colors cursor-pointer"
                      >
                        <span class="truncate">{bp.peerId.slice(0, 16)}…</span>
                        {#if copiedKey === bp.peerId}
                          <Check size={10} weight="bold" class="text-accent" />
                        {:else}
                          <Copy size={10} />
                        {/if}
                      </button>
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={busyKey === `unban:${bp.peerId}`}
                    onclick={() => unbanPeer(bp.peerId)}
                    class="h-7 px-2.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-[11px] text-white/80 hover:text-white flex items-center gap-1 disabled:opacity-40 transition-colors cursor-pointer flex-shrink-0"
                  >
                    <ArrowCounterClockwise size={12} />
                    <span>Разбанить</span>
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </section>

        <!-- Room Shares Moderation Section -->
        <section class="space-y-3 pt-4 border-t border-white/[0.06]">
          <div class="flex items-center justify-between gap-3">
            <h4 class="text-[11px] font-medium uppercase tracking-wider text-white/45">
              Раздачи · {shares.length}
            </h4>
            {#if shares.length > 5}
              <div class="h-7 w-52 rounded-none bg-white/[0.04] px-2 flex items-center gap-1.5">
                <MagnifyingGlass size={12} class="text-white/35 flex-shrink-0" />
                <input
                  type="text"
                  bind:value={shareQuery}
                  placeholder="Фильтр…"
                  class="flex-1 min-w-0 bg-transparent text-[11.5px] text-white placeholder:text-white/30 focus:outline-none"
                />
              </div>
            {/if}
          </div>

          {#if shares.length === 0}
            <div class="text-xs text-white/35 py-1">В комнате нет раздач</div>
          {:else if filteredShares.length === 0}
            <div class="text-xs text-white/35 py-1">Нет совпадений</div>
          {:else}
            <div class="space-y-0.5 -mx-2">
              {#each filteredShares as sh (sh.shareId)}
                {@const confirming = confirmDeleteShareId === sh.shareId}
                <div class="px-2 py-2 rounded-none hover:bg-white/[0.04] flex items-center justify-between gap-3 transition-colors">
                  <div class="flex items-center gap-2.5 min-w-0">
                    <FolderSimple size={14} class="text-accent/80 flex-shrink-0" />
                    <div class="min-w-0">
                      <div class="text-[12.5px] font-medium text-white/85 truncate">{sh.title}</div>
                      <div class="text-[10.5px] font-mono text-white/35 tabular-nums truncate">
                        {sh.ownerNickname || sh.ownerPeerId.slice(0, 8)} · {formatBytes(sh.totalBytes)}
                      </div>
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={busyKey === `share:${sh.shareId}`}
                    onclick={() => deleteShare(sh)}
                    class="h-7 px-2.5 rounded-none text-[11px] flex items-center gap-1 disabled:opacity-40 transition-colors cursor-pointer flex-shrink-0 {confirming
                      ? 'bg-rose-500/20 text-rose-300 font-medium'
                      : 'bg-white/[0.05] text-white/55 hover:text-rose-300 hover:bg-rose-500/15'}"
                  >
                    <Trash size={12} />
                    <span>{confirming ? 'Удалить?' : 'Удалить'}</span>
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </section>
      </div>
    {:else if activeTab === 'security' && room.isOwner}
      <div class="max-w-xl space-y-7">
        <!-- Invite Link -->
        <section class="space-y-2.5">
          <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">Инвайт-ссылка</div>
          {#if inviteLink}
            <div class="flex gap-2">
              <input
                type="text"
                readonly
                value={inviteLink}
                class="flex-1 min-w-0 h-9 px-3 rounded-none bg-white/[0.04] text-xs font-mono text-white/80 focus:outline-none"
              />
              <button
                type="button"
                onclick={() => copyText('invite', inviteLink, 'Инвайт-ссылка скопирована')}
                class="h-9 px-3 rounded-none bg-white/[0.07] hover:bg-white/[0.12] text-xs text-white flex items-center gap-1.5 transition-colors cursor-pointer flex-shrink-0"
              >
                {#if copiedKey === 'invite'}
                  <Check size={13} weight="bold" class="text-accent" />
                {:else}
                  <Copy size={13} />
                {/if}
                <span>Копировать</span>
              </button>
            </div>
          {:else}
            <button
              type="button"
              disabled={isLoadingInvite}
              onclick={loadInviteLink}
              class="h-8 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/85 hover:text-white disabled:opacity-40 transition-colors cursor-pointer"
            >
              {isLoadingInvite ? 'Генерация…' : 'Показать инвайт-ссылку'}
            </button>
          {/if}
        </section>

        <!-- Key Rotation -->
        <section class="space-y-2.5 pt-5 border-t border-white/[0.06]">
          <div class="flex items-center justify-between gap-2">
            <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Ключ шифрования</span>
            <span class="text-[11px] font-mono tabular-nums text-white/45">Эпоха #{room.keyEpoch}</span>
          </div>
          <p class="text-xs text-white/45 leading-relaxed">
            Создаёт новый ключ комнаты и передаёт его онлайн-участникам. Старые инвайт-ссылки перестанут работать.
          </p>
          <button
            type="button"
            disabled={busyKey === 'rotate'}
            onclick={rotateKey}
            class="h-8 px-3.5 rounded-none text-xs font-medium flex items-center gap-1.5 disabled:opacity-40 transition-colors cursor-pointer {confirmRotate
              ? 'bg-accent text-accent-fg'
              : 'bg-white/[0.06] hover:bg-white/[0.11] text-white/85 hover:text-white'}"
          >
            <Key size={13} />
            <span>{confirmRotate ? 'Подтвердить обновление ключа' : 'Обновить ключ'}</span>
          </button>
        </section>

        <!-- Ownership Transfer (owner only) -->
        {#if room.isOwner}
          <section class="space-y-2.5 pt-5 border-t border-white/[0.06]">
            <div class="flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-white/45">
              <Crown size={13} class="text-accent" />
              <span>Передача прав владельца</span>
            </div>
            {#if room.pendingTransfer}
              <p class="text-xs text-white/65 leading-relaxed">
                Ожидается подтверждение от <span class="text-white font-medium">{room.pendingTransfer.toNickname}</span>. После принятия вы останетесь модератором и сможете выйти без потери комнаты.
              </p>
              <button
                type="button"
                disabled={busyKey === 'cancel-transfer'}
                onclick={cancelPendingTransfer}
                class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-rose-500/15 text-xs font-medium text-white/75 hover:text-rose-300 flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-40"
              >
                <ArrowCounterClockwise size={13} />
                <span>Отозвать предложение</span>
              </button>
            {:else}
              <p class="text-xs text-white/45 leading-relaxed">
                Владелец не может покинуть комнату с участниками. Выберите преемника — права перейдут после его подтверждения.
              </p>
              <button
                type="button"
                onclick={onOpenTransferModal}
                class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white/85 hover:text-white text-xs font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
              >
                <Crown size={13} />
                <span>Выбрать нового владельца…</span>
              </button>
            {/if}
          </section>
        {/if}

        <!-- Danger Zone -->
        <section class="space-y-2.5 pt-5 border-t border-white/[0.06]">
          <div class="flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-rose-300/80">
            <Warning size={13} />
            <span>{room.isOwner ? 'Удаление комнаты' : 'Выход из комнаты'}</span>
          </div>
          {#if room.isOwner}
            {#if members.length > 1 || room.onlineCount > 1}
              <p class="text-xs text-white/45 leading-relaxed">
                В комнате есть другие участники — удаление и выход заблокированы, чтобы не потерять общий контент. Сначала передайте права владельца.
              </p>
              <button
                type="button"
                onclick={onOpenTransferModal}
                class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white/80 hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer"
              >
                <Crown size={13} />
                <span>Передать права и выйти…</span>
              </button>
            {:else}
              <p class="text-xs text-white/45 leading-relaxed">
                Если в комнате больше нет других участников, её можно удалить безвозвратно с подтверждением по названию и таймером безопасности.
              </p>
              <button
                type="button"
                onclick={onOpenDeleteModal}
                class="h-8 px-3.5 rounded-none bg-white/[0.05] text-white/60 hover:bg-rose-500/15 hover:text-rose-300 text-xs font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
              >
                <Trash size={13} />
                <span>Удалить комнату…</span>
              </button>
            {/if}
          {:else}
            <p class="text-xs text-white/45 leading-relaxed">
              Удаляет локальную историю и ключи этой комнаты только на вашем устройстве. Сама комната останется у остальных участников.
            </p>
            <button
              type="button"
              onclick={onOpenLeaveModal}
              class="h-8 px-3.5 rounded-none bg-white/[0.05] text-white/60 hover:bg-rose-500/15 hover:text-rose-300 text-xs font-medium flex items-center gap-1.5 transition-colors cursor-pointer"
            >
              <SignOut size={13} />
              <span>Покинуть комнату…</span>
            </button>
          {/if}
        </section>
      </div>
    {/if}
  </div>
</div>
