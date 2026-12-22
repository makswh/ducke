<script lang="ts">
  import { onMount } from 'svelte';
  import { UsersThree, DownloadSimple, Users, HardDrive, X } from 'phosphor-svelte';
  import * as AppAPI from '../../../../wailsjs/go/main/App';
  import { communityStore } from '../../stores/community.svelte';
  import type { ShareDTO } from '../../types/community';

  let {
    onNotify = (_msg: string) => {}
  }: {
    onNotify?: (msg: string) => void;
  } = $props();

  let selectedShare = $state<ShareDTO | null>(null);
  let isDownloading = $state(false);

  onMount(async () => {
    await communityStore.init();
    if (communityStore.rooms.length > 0 && !communityStore.activeRoomId) {
      await communityStore.selectRoom(communityStore.rooms[0].roomId);
    }
  });

  function formatBytes(bytes: number): string {
    if (!bytes) return '0 Б';
    const units = ['Б', 'КБ', 'МБ', 'ГБ'];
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

  async function download(share: ShareDTO) {
    isDownloading = true;
    try {
      await AppAPI.StartCommunityShareDownload(share.roomId, share.shareId, '');
      onNotify(`Загрузка «${share.title}» добавлена в очередь`);
      selectedShare = null;
    } catch (e: any) {
      onNotify(e?.message || 'Ошибка запуска загрузки');
    } finally {
      isDownloading = false;
    }
  }
</script>

<div class="h-full w-full flex flex-col p-6 space-y-5 overflow-y-auto bg-canvas">
  <div class="flex items-center justify-between gap-4">
    <div class="flex items-center gap-3">
      <UsersThree size={22} class="text-accent" />
      <h1 class="text-xl font-bold text-white">Сообщество</h1>
    </div>
    <span class="text-xs text-muted">
      Создание комнат и чат доступны в режиме Desktop
    </span>
  </div>

  {#if communityStore.rooms.length === 0}
    <div class="flex-1 flex flex-col items-center justify-center text-center text-muted gap-2">
      <UsersThree size={42} class="text-white/20" />
      <div class="text-sm text-white/80">Вы ещё не состоите ни в одной комнате</div>
      <div class="text-xs">Перейдите в Desktop-режим, чтобы создать комнату или войти по инвайту.</div>
    </div>
  {:else}
    <!-- Room selector chips -->
    <div data-nav-zone="community-rooms" class="flex items-center gap-2 overflow-x-auto pb-1">
      {#each communityStore.rooms as room (room.roomId)}
        <button
          data-nav-item
          type="button"
          onclick={() => communityStore.selectRoom(room.roomId)}
          class="px-4 py-2 rounded-[10px] text-sm font-semibold whitespace-nowrap transition-colors cursor-pointer {communityStore.activeRoomId === room.roomId
            ? 'bg-white/[0.12] text-white border border-white/20'
            : 'bg-card text-muted border border-white/[0.06] hover:text-white'}"
        >
          {room.title}
        </button>
      {/each}
    </div>

    <!-- Shared game folders grid -->
    <div data-nav-zone="community-grid" class="grid grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4">
      {#each communityStore.roomShares as share (share.shareId)}
        {@const img = coverFor(share)}
        <button
          data-nav-item
          type="button"
          onclick={() => (selectedShare = share)}
          class="text-left rounded-[12px] bg-card border border-white/[0.08] hover:border-accent overflow-hidden cursor-pointer flex flex-col transition-colors"
        >
          <div class="w-full aspect-[16/9] bg-panel flex items-center justify-center overflow-hidden">
            {#if img}
              <img src={img} alt={share.title} class="w-full h-full object-cover" />
            {:else}
              <HardDrive size={36} class="text-white/15" />
            {/if}
          </div>
          <div class="p-3.5 space-y-1.5">
            <div class="text-sm font-semibold text-white truncate">{share.title}</div>
            <div class="flex items-center justify-between text-xs text-muted">
              <span class="font-mono">{formatBytes(share.totalBytes)}</span>
              <span class="flex items-center gap-1"><Users size={13} class="text-accent" /> {share.onlineSeeders}</span>
            </div>
          </div>
        </button>
      {/each}
    </div>
  {/if}
</div>

{#if selectedShare}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="fixed inset-0 z-50 bg-black/80 flex items-center justify-center p-6" onclick={() => (selectedShare = null)}>
    <div
      class="w-full max-w-lg rounded-[12px] bg-panel border border-white/10 p-6 space-y-4"
      onclick={(e) => e.stopPropagation()}
    >
      <div class="flex items-start justify-between gap-4">
        <div>
          <h2 class="text-lg font-bold text-white">{selectedShare.title}</h2>
          <div class="text-xs text-muted font-mono mt-0.5">
            {selectedShare.version ? `${selectedShare.version} · ` : ''}{formatBytes(selectedShare.totalBytes)} · сидеры: {selectedShare.onlineSeeders}
          </div>
        </div>
        <button
          data-nav-item
          type="button"
          onclick={() => (selectedShare = null)}
          class="p-2 rounded-[8px] text-muted hover:text-white hover:bg-white/[0.06] cursor-pointer"
        >
          <X size={18} />
        </button>
      </div>

      {#if selectedShare.description}
        <p class="text-sm text-subtle whitespace-pre-wrap">{selectedShare.description}</p>
      {/if}

      <button
        data-nav-item
        type="button"
        disabled={isDownloading || !!selectedShare.localPath}
        onclick={() => download(selectedShare!)}
        class="w-full h-11 rounded-[10px] bg-accent text-accent-fg text-sm font-bold hover:bg-accent-hover flex items-center justify-center gap-2 disabled:opacity-50 cursor-pointer"
      >
        <DownloadSimple size={18} weight="bold" />
        {selectedShare.localPath ? 'Уже скачано' : isDownloading ? 'Запуск...' : 'Скачать'}
      </button>
    </div>
  </div>
{/if}
