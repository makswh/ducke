<script lang="ts">
  import { ChatCircleText, Copy, Shield, Prohibit, User } from 'phosphor-svelte';
  import * as AppAPI from '../../../../wailsjs/go/main/App';
  import type { RoomMember, RoomSummary } from '../../types/community';

  let {
    room,
    members = [],
    onOpenDM = (_peerId: string) => {},
    onRefresh = () => {}
  }: {
    room: RoomSummary;
    members: RoomMember[];
    onOpenDM: (peerId: string) => void;
    onRefresh: () => void;
  } = $props();

  let actionError = $state('');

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
      await AppAPI.SetRoomModerator(room.roomId, member.peerId, member.role !== 'moderator');
      onRefresh();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }

  async function banPeer(member: RoomMember) {
    actionError = '';
    try {
      await AppAPI.BanRoomPeer(room.roomId, member.peerId);
      onRefresh();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }

  function copyID(id: string) {
    navigator.clipboard?.writeText(id).catch(() => {});
  }
</script>

<div class="px-6 py-4 space-y-4 overflow-y-auto custom-scrollbar h-full max-w-3xl">
  <div class="flex items-center justify-between text-xs text-white/40">
    <span class="font-mono tabular-nums">Онлайн: {room.onlineCount}</span>
    <span class="font-mono tabular-nums">Эпоха ключа: #{room.keyEpoch} · {room.isMeshLarge ? 'Adaptive Gossip' : 'Full Mesh'}</span>
  </div>

  {#if actionError}
    <div class="px-3.5 py-2.5 rounded-[8px] bg-rose-500/10 text-xs text-rose-300">
      {actionError}
    </div>
  {/if}

  <div class="-mx-3 space-y-0.5">
    {#each members as member (member.peerId)}
      <div class="flex items-center justify-between gap-3 px-3 py-2.5 rounded-[7px] hover:bg-white/[0.04] transition-colors duration-150">
        <div class="flex items-center gap-3 min-w-0">
          <div class="w-8 h-8 rounded-[6px] bg-white/[0.05] flex items-center justify-center text-white/45 flex-shrink-0">
            <User size={15} />
          </div>
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <span class="text-[13px] font-medium text-white/90 truncate">{member.nickname}</span>
              <span class="text-[10.5px] px-1.5 py-0.5 rounded-[4px] bg-white/[0.05] text-white/55 flex-shrink-0">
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
            class="p-1.5 rounded-[6px] text-white/40 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
          >
            <Copy size={14} />
          </button>
          {#if !member.isSelf}
            <button
              type="button"
              onclick={() => onOpenDM(member.peerId)}
              title="Личное сообщение"
              aria-label="Личное сообщение"
              class="p-1.5 rounded-[6px] text-white/40 hover:text-accent hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
            >
              <ChatCircleText size={14} />
            </button>
            {#if room.isOwner && member.role !== 'owner'}
              <button
                type="button"
                onclick={() => toggleMod(member)}
                title={member.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                aria-label={member.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                class="p-1.5 rounded-[6px] text-white/40 hover:text-white hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
              >
                <Shield size={14} weight={member.role === 'moderator' ? 'fill' : 'regular'} />
              </button>
            {/if}
            {#if room.isModerator && member.role !== 'owner' && (room.isOwner || member.role !== 'moderator')}
              <button
                type="button"
                onclick={() => banPeer(member)}
                title="Забанить с ротацией ключа комнаты"
                aria-label="Забанить участника"
                class="p-1.5 rounded-[6px] text-white/40 hover:text-rose-300 hover:bg-rose-500/15 transition-colors duration-150 cursor-pointer"
              >
                <Prohibit size={14} />
              </button>
            {/if}
          {/if}
        </div>
      </div>
    {/each}
  </div>
</div>
