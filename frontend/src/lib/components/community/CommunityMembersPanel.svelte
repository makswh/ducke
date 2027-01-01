<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import { ChatCircleText, Copy, Shield, Prohibit, Crown, SignOut, ArrowsClockwise } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { peerColorForTheme, peerInitials } from '../../utils/communityFormat';
  import type { NetworkDiagnosticsDTO, RoomMember, RoomSummary } from '../../types/community';

  let {
    room,
    members = [],
    onOpenDM = (_peerId: string) => {},
    onRefresh = () => {},
    onOpenTransferModal = (_peerId: string) => {},
    onOpenLeaveModal = () => {},
    onToast = (_msg: string) => {}
  }: {
    room: RoomSummary;
    members: RoomMember[];
    onOpenDM: (peerId: string) => void;
    onRefresh: () => void;
    onOpenTransferModal?: (peerId: string) => void;
    onOpenLeaveModal?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  let actionError = $state('');
  let confirmBanPeerId = $state<string | null>(null);
  let confirmTimer: ReturnType<typeof setTimeout> | null = null;
  let reconnectingPeerId = $state<string | null>(null);
  let isReconnectingAll = $state(false);
  let diagnostics = $state<NetworkDiagnosticsDTO | null>(null);
  let isLight = $derived(themeStore.resolvedTheme === 'light');
  let hasRelayedMember = $derived(members.some((m) => m.online !== false && m.connType === 'relay-turn'));

  $effect(() => {
    const needDiag = hasRelayedMember;
    untrack(() => {
      if (needDiag) {
        void CommunityAPI.GetCommunityNetworkDiagnostics()
          .then((d) => {
            diagnostics = d as NetworkDiagnosticsDTO;
          })
          .catch(() => {});
      } else {
        diagnostics = null;
      }
    });
  });

  async function reconnectPeer(member: RoomMember) {
    reconnectingPeerId = member.peerId;
    try {
      await CommunityAPI.ReconnectCommunityPeer(member.peerId);
      onToast(`Переподключение к ${member.nickname}…`);
      setTimeout(() => onRefresh(), 1200);
    } catch (e: any) {
      actionError = e?.message || String(e);
    } finally {
      reconnectingPeerId = null;
    }
  }

  async function reconnectRelayedPeers() {
    isReconnectingAll = true;
    try {
      const n = await CommunityAPI.ReconnectRelayedRoomPeers(room.roomId);
      onToast(n > 0 ? `Переподключение запущено (${n})` : 'Релей-пиры не найдены');
      setTimeout(() => onRefresh(), 1200);
    } catch (e: any) {
      actionError = e?.message || String(e);
    } finally {
      isReconnectingAll = false;
    }
  }

  $effect(() => {
    const list = members;
    untrack(() => {
      for (const m of list) {
        if (m.avatarHash && !communityStore.mediaCache[m.avatarHash]) {
          communityStore.loadMedia(m.avatarHash);
        }
      }
    });
  });

  onDestroy(() => {
    if (confirmTimer) clearTimeout(confirmTimer);
  });

  function connLabel(ct: string): string {
    switch (ct) {
      case 'direct-lan':
        return 'LAN';
      case 'direct-stun':
        return 'Direct P2P';
      case 'relay-turn':
        return 'TURN Relay';
      case 'self':
        return 'Вы';
      default:
        return 'Подключение';
    }
  }

  function roleLabel(role: string): string {
    if (role === 'owner') return 'Владелец';
    if (role === 'moderator') return 'Модератор';
    return 'Участник';
  }

  async function toggleMod(member: RoomMember) {
    actionError = '';
    try {
      const nextMod = member.role !== 'moderator';
      await CommunityAPI.SetRoomModerator(room.roomId, member.peerId, nextMod);
      onToast(nextMod ? `${member.nickname} назначен модератором` : `С ${member.nickname} сняты права модератора`);
      onRefresh();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }

  async function banPeer(member: RoomMember) {
    if (confirmBanPeerId !== member.peerId) {
      confirmBanPeerId = member.peerId;
      if (confirmTimer) clearTimeout(confirmTimer);
      confirmTimer = setTimeout(() => {
        if (confirmBanPeerId === member.peerId) confirmBanPeerId = null;
      }, 3500);
      return;
    }
    confirmBanPeerId = null;
    actionError = '';
    try {
      await CommunityAPI.BanRoomPeer(room.roomId, member.peerId);
      onToast(`${member.nickname} забанен, ключ комнаты обновлён`);
      onRefresh();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }

  function copyID(id: string) {
    navigator.clipboard?.writeText(id).catch(() => {});
    onToast('PeerID скопирован');
  }
</script>

<div class="px-6 py-4 space-y-4 overflow-y-auto custom-scrollbar h-full max-w-3xl">
  <div class="flex items-center justify-between text-xs text-white/40">
    <span class="font-mono tabular-nums">Онлайн: {room.onlineCount}</span>
    <span class="font-mono tabular-nums">Эпоха ключа: #{room.keyEpoch} · {room.isMeshLarge ? 'Adaptive Gossip' : 'Full Mesh'}</span>
  </div>

  {#if actionError}
    <div class="px-3.5 py-2.5 rounded-none bg-rose-500/10 text-xs text-rose-300">
      {actionError}
    </div>
  {/if}

  {#if hasRelayedMember && diagnostics?.hint}
    <div class="px-3.5 py-2.5 rounded-none bg-white/[0.04] flex flex-wrap items-center justify-between gap-3 text-xs">
      <span class="text-white/70 flex-1 min-w-[200px]">{diagnostics.hint}</span>
      <button
        type="button"
        disabled={isReconnectingAll}
        onclick={reconnectRelayedPeers}
        class="h-7 px-3 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-[11.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50 shrink-0"
      >
        <ArrowsClockwise size={12} class={isReconnectingAll ? 'animate-spin' : ''} />
        <span>Переподключить релей</span>
      </button>
    </div>
  {/if}

  <div class="-mx-3 space-y-0.5">
    {#each members as member (member.peerId)}
      {@const color = peerColorForTheme(member.peerId, isLight)}
      {@const avatarUrl = member.avatarHash ? communityStore.mediaCache[member.avatarHash] : ''}
      {@const isOnline = member.online !== false}
      {@const confirmingBan = confirmBanPeerId === member.peerId}
      <div class="flex items-center justify-between gap-3 px-3 py-2.5 rounded-none hover:bg-white/[0.04] transition-colors duration-150">
        <div class="flex items-center gap-3 min-w-0">
          <div
            class="w-8 h-8 squircle relative flex items-center justify-center text-[11px] font-semibold flex-shrink-0"
            style={avatarUrl ? '' : `background-color: ${color}20; color: ${color}`}
          >
            {#if avatarUrl}
              <img src={avatarUrl} alt={member.nickname} class="w-full h-full squircle object-cover" />
            {:else}
              <span>{peerInitials(member.nickname)}</span>
            {/if}
            <span
              class="absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full ring-2 ring-canvas {isOnline
                ? 'bg-accent'
                : 'bg-white/25'}"
            ></span>
          </div>
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <span class="text-[13px] font-medium text-white/90 truncate">{member.nickname}</span>
              <span class="text-[10.5px] px-1.5 py-0.5 rounded-none bg-white/[0.05] text-white/55 flex-shrink-0">
                {roleLabel(member.role)}
              </span>
            </div>
            <div class="flex items-center gap-2 text-[11px] font-mono text-white/35">
              <span>{member.peerId.slice(0, 12)}…</span>
              <span class="text-white/20">·</span>
              <span class={member.connType === 'relay-turn' ? 'text-white/45' : 'text-accent/85'}>
                {connLabel(member.connType)}
              </span>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-1 flex-shrink-0">
          <button
            type="button"
            onclick={() => copyID(member.peerId)}
            title="Копировать PeerID"
            aria-label="Копировать PeerID"
            class="p-1.5 rounded-none text-white/40 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
          >
            <Copy size={14} />
          </button>
          {#if !member.isSelf}
            <button
              type="button"
              disabled={reconnectingPeerId === member.peerId}
              onclick={() => reconnectPeer(member)}
              title="Переподключить P2P"
              aria-label="Переподключить P2P"
              class="p-1.5 rounded-none text-white/40 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer disabled:opacity-40"
            >
              <ArrowsClockwise size={14} class={reconnectingPeerId === member.peerId ? 'animate-spin' : ''} />
            </button>
            <button
              type="button"
              onclick={() => onOpenDM(member.peerId)}
              title="Личное сообщение"
              aria-label="Личное сообщение"
              class="p-1.5 rounded-none text-white/40 hover:text-accent hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
            >
              <ChatCircleText size={14} />
            </button>
            {#if room.isOwner && member.role !== 'owner'}
              <button
                type="button"
                onclick={() => onOpenTransferModal(member.peerId)}
                title="Передать права владельца"
                aria-label="Передать права владельца"
                class="p-1.5 rounded-none text-white/40 hover:text-accent hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
              >
                <Crown size={14} />
              </button>
              <button
                type="button"
                onclick={() => toggleMod(member)}
                title={member.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                aria-label={member.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                class="p-1.5 rounded-none text-white/40 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
              >
                <Shield size={14} weight={member.role === 'moderator' ? 'fill' : 'regular'} />
              </button>
            {/if}
            {#if room.isModerator && member.role !== 'owner' && (room.isOwner || member.role !== 'moderator')}
              <button
                type="button"
                onclick={() => banPeer(member)}
                title={confirmingBan ? 'Подтвердить бан с ротацией ключа' : 'Забанить с ротацией ключа комнаты'}
                aria-label="Забанить участника"
                class="h-7 px-2 rounded-none flex items-center gap-1 text-[11px] transition-colors duration-150 cursor-pointer {confirmingBan
                  ? 'bg-rose-500/20 text-rose-300 font-medium'
                  : 'text-white/40 hover:text-rose-300 hover:bg-rose-500/15'}"
              >
                <Prohibit size={14} />
                {#if confirmingBan}
                  <span>Забанить?</span>
                {/if}
              </button>
            {/if}
          {/if}
        </div>
      </div>
    {/each}
  </div>

  {#if !room.isOwner && !room.isModerator}
    <div class="pt-5 border-t border-white/[0.06] flex items-center justify-between gap-4">
      <p class="text-xs text-white/40">
        Выход удалит локальную историю и ключи только на вашем устройстве.
      </p>
      <button
        type="button"
        onclick={onOpenLeaveModal}
        class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-rose-500/15 text-xs font-medium text-white/60 hover:text-rose-300 flex items-center gap-1.5 transition-colors cursor-pointer flex-shrink-0"
      >
        <SignOut size={13} />
        <span>Покинуть комнату…</span>
      </button>
    </div>
  {/if}
</div>
