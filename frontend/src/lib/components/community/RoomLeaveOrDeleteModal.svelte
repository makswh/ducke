<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { X, Warning, Crown, MagnifyingGlass, SignOut, Trash, ArrowCounterClockwise } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { themeStore } from '../../stores/theme.svelte';
  import { peerColorForTheme, peerInitials } from '../../utils/communityFormat';
  import type { RoomSummary, RoomLeaveCheckDTO } from '../../types/community';

  let {
    room,
    mode = 'leave',
    preselectedPeerId = '',
    onClose = () => {},
    onCompleted = (_action: 'left' | 'deleted' | 'transferred' | 'cancelled') => {},
    onToast = (_msg: string) => {}
  }: {
    room: RoomSummary;
    mode: 'leave' | 'transfer' | 'delete';
    preselectedPeerId?: string;
    onClose: () => void;
    onCompleted: (action: 'left' | 'deleted' | 'transferred' | 'cancelled') => void;
    onToast: (msg: string) => void;
  } = $props();

  let currentMode = $state<'leave' | 'transfer' | 'delete'>('leave');
  let status = $state<RoomLeaveCheckDTO | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let errorMsg = $state('');

  // Transfer state
  let search = $state('');
  let selectedPeerId = $state('');

  // Delete state
  let understood = $state(false);
  let typedTitle = $state('');
  let countdown = $state(0);
  let countdownTimer: ReturnType<typeof setInterval> | null = null;

  let isLight = $derived(themeStore.resolvedTheme === 'light');
  let filteredCandidates = $derived.by(() => {
    const list = status?.candidates || [];
    const q = search.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (c) =>
        (c.nickname || '').toLowerCase().includes(q) ||
        (c.peerId || '').toLowerCase().includes(q)
    );
  });

  let titleMatches = $derived(
    typedTitle.trim() !== '' && typedTitle.trim() === (status?.roomTitle || room.title).trim()
  );
  let deleteArmed = $derived(understood && titleMatches);

  $effect(() => {
    if (currentMode === 'delete' && deleteArmed && status?.canDelete) {
      if (!countdownTimer && countdown === 0) {
        countdown = 3;
        countdownTimer = setInterval(() => {
          if (countdown <= 1) {
            countdown = 0;
            if (countdownTimer) {
              clearInterval(countdownTimer);
              countdownTimer = null;
            }
          } else {
            countdown -= 1;
          }
        }, 1000);
      }
    } else if (!deleteArmed && countdownTimer) {
      clearInterval(countdownTimer);
      countdownTimer = null;
      countdown = 0;
    }
  });

  function stopCountdown() {
    if (countdownTimer) {
      clearInterval(countdownTimer);
      countdownTimer = null;
    }
    countdown = 0;
  }

  async function refreshStatus() {
    loading = true;
    errorMsg = '';
    try {
      const res = await CommunityAPI.CheckRoomLeaveStatus(room.roomId);
      status = res as unknown as RoomLeaveCheckDTO;
      if (preselectedPeerId && !selectedPeerId) {
        selectedPeerId = preselectedPeerId;
      }
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    currentMode = mode;
    if (preselectedPeerId) {
      selectedPeerId = preselectedPeerId;
    }
    void refreshStatus();
  });

  onDestroy(() => {
    stopCountdown();
  });

  async function confirmLeave() {
    busy = true;
    errorMsg = '';
    try {
      await CommunityAPI.LeaveCommunityRoom(room.roomId);
      onToast('Вы вышли из комнаты');
      onCompleted('left');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busy = false;
    }
  }

  async function sendOffer() {
    if (!selectedPeerId) {
      errorMsg = 'Выберите участника из списка';
      return;
    }
    busy = true;
    errorMsg = '';
    try {
      await CommunityAPI.OfferRoomOwnership(room.roomId, selectedPeerId);
      onToast('Предложение о передаче прав отправлено');
      onCompleted('transferred');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busy = false;
    }
  }

  async function cancelOffer() {
    busy = true;
    errorMsg = '';
    try {
      await CommunityAPI.CancelRoomOwnershipOffer(room.roomId);
      onToast('Предложение о передаче прав отозвано');
      onCompleted('cancelled');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busy = false;
    }
  }

  async function confirmDelete() {
    if (!deleteArmed || countdown > 0) return;
    busy = true;
    errorMsg = '';
    try {
      await CommunityAPI.DeleteEmptyCommunityRoom(room.roomId, typedTitle);
      onToast('Комната удалена');
      onCompleted('deleted');
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      busy = false;
    }
  }

  function formatExpiry(ts: number): string {
    if (!ts) return '';
    try {
      return new Date(ts * 1000).toLocaleDateString('ru-RU', {
        day: '2-digit',
        month: '2-digit',
        year: 'numeric'
      });
    } catch {
      return '';
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  class="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4"
  onclick={onClose}
>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    class="w-full max-w-[460px] rounded-none bg-elevated border border-white/[0.10] overflow-hidden"
    onclick={(e) => e.stopPropagation()}
  >
    <!-- Header -->
    <div class="px-5 py-4 border-b border-white/[0.06] flex items-center justify-between gap-3">
      <div class="flex items-center gap-2 min-w-0">
        {#if currentMode === 'transfer'}
          <Crown size={16} class="text-accent flex-shrink-0" />
          <h3 class="text-sm font-semibold text-white truncate">Передача прав владельца</h3>
        {:else if currentMode === 'delete'}
          <Warning size={16} class="text-rose-400 flex-shrink-0" />
          <h3 class="text-sm font-semibold text-white truncate">Удаление комнаты</h3>
        {:else}
          <SignOut size={16} class="text-rose-400 flex-shrink-0" />
          <h3 class="text-sm font-semibold text-white truncate">Выход из комнаты</h3>
        {/if}
      </div>
      <button
        type="button"
        onclick={onClose}
        aria-label="Закрыть"
        class="p-1 rounded-none text-white/40 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
      >
        <X size={16} />
      </button>
    </div>

    <div class="p-5 space-y-4">
      {#if loading}
        <p class="text-xs text-white/45 py-4 text-center">Проверка состояния комнаты…</p>
      {:else if currentMode === 'leave'}
        <p class="text-xs text-white/75 leading-relaxed">
          Вы собираетесь покинуть комнату <span class="text-white font-medium">«{room.title}»</span>.
          Локальная история чата и ключи этой комнаты будут удалены на вашем компьютере. Сама комната и раздачи остальных участников продолжат работать.
        </p>
        {#if errorMsg}
          <div class="px-3 py-2 rounded-none bg-rose-500/10 text-xs text-rose-300">{errorMsg}</div>
        {/if}
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            onclick={onClose}
            class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer"
          >
            Отмена
          </button>
          <button
            type="button"
            disabled={busy || !status?.canLeave}
            onclick={confirmLeave}
            class="h-8 px-3.5 rounded-none bg-rose-500/20 hover:bg-rose-500/30 text-xs font-medium text-rose-300 transition-colors cursor-pointer disabled:opacity-40"
          >
            {busy ? 'Выход…' : 'Покинуть комнату'}
          </button>
        </div>

      {:else if currentMode === 'transfer'}
        {#if status?.pendingTransfer}
          <div class="px-3.5 py-3 rounded-none bg-white/[0.04] border border-white/[0.08] space-y-1.5 text-xs">
            <div class="text-white/90 font-medium">
              Активное предложение для <span class="text-accent">{status.pendingTransfer.toNickname}</span>
            </div>
            <p class="text-white/45 leading-relaxed">
              Права перейдут сразу после того, как участник нажмёт «Принять права». Действует до {formatExpiry(status.pendingTransfer.expiresAt)}.
            </p>
          </div>
          {#if errorMsg}
            <div class="px-3 py-2 rounded-none bg-rose-500/10 text-xs text-rose-300">{errorMsg}</div>
          {/if}
          <div class="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onclick={onClose}
              class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer"
            >
              Закрыть
            </button>
            <button
              type="button"
              disabled={busy}
              onclick={cancelOffer}
              class="h-8 px-3.5 rounded-none bg-rose-500/15 hover:bg-rose-500/25 text-xs font-medium text-rose-300 flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-40"
            >
              <ArrowCounterClockwise size={13} />
              <span>{busy ? 'Отзыв…' : 'Отозвать предложение'}</span>
            </button>
          </div>
        {:else}
          <p class="text-xs text-white/55 leading-relaxed">
            Двухшаговая передача: выбранный участник получит предложение и должен нажать «Принять права». После этого вы станете модератором и сможете выйти без потери комнаты и контента.
          </p>

          <div class="relative">
            <MagnifyingGlass size={14} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/35 pointer-events-none" />
            <input
              type="text"
              bind:value={search}
              placeholder="Поиск участника…"
              class="w-full h-8 pl-8 pr-3 rounded-none bg-white/[0.04] border border-white/[0.08] text-xs text-white placeholder:text-white/35 focus:outline-none focus:border-accent/50"
            />
          </div>

          <div class="max-h-56 overflow-y-auto custom-scrollbar space-y-1">
            {#if filteredCandidates.length === 0}
              <p class="text-xs text-white/40 py-4 text-center">
                Нет подходящих участников с известным ключом.
              </p>
            {:else}
              {#each filteredCandidates as cand (cand.peerId)}
                {@const color = peerColorForTheme(cand.peerId, isLight)}
                {@const active = selectedPeerId === cand.peerId}
                <button
                  type="button"
                  onclick={() => (selectedPeerId = cand.peerId)}
                  class="w-full flex items-center justify-between gap-2.5 px-3 py-2 rounded-none text-left transition-colors cursor-pointer border {active
                    ? 'bg-accent/15 border-accent/40'
                    : 'bg-white/[0.02] border-transparent hover:bg-white/[0.05]'}"
                >
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div
                      class="w-7 h-7 squircle flex items-center justify-center text-[10.5px] font-semibold flex-shrink-0"
                      style="background-color: {color}20; color: {color}"
                    >
                      {peerInitials(cand.nickname)}
                    </div>
                    <div class="min-w-0">
                      <div class="text-xs font-medium text-white/90 truncate">{cand.nickname}</div>
                      <div class="text-[10.5px] text-white/40 font-mono">
                        {cand.role === 'moderator' ? 'Модератор' : 'Участник'} · {cand.online ? 'В сети' : 'Оффлайн'}
                      </div>
                    </div>
                  </div>
                  {#if active}
                    <span class="text-[10.5px] text-accent font-medium flex-shrink-0">Выбран</span>
                  {/if}
                </button>
              {/each}
            {/if}
          </div>

          {#if errorMsg}
            <div class="px-3 py-2 rounded-none bg-rose-500/10 text-xs text-rose-300">{errorMsg}</div>
          {/if}

          <div class="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onclick={onClose}
              class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer"
            >
              Отмена
            </button>
            <button
              type="button"
              disabled={busy || !selectedPeerId}
              onclick={sendOffer}
              class="h-8 px-3.5 rounded-none bg-accent text-accent-fg hover:opacity-90 text-xs font-medium transition-opacity cursor-pointer disabled:opacity-40"
            >
              {busy ? 'Отправка…' : 'Отправить предложение'}
            </button>
          </div>
        {/if}

      {:else if currentMode === 'delete'}
        {#if !status?.canDelete}
          <div class="px-3.5 py-3 rounded-none bg-amber-500/10 text-xs text-amber-300 leading-relaxed">
            Нельзя удалить комнату, пока в ней есть другие участники ({status?.otherMembersCount || 0}). Сначала передайте права владельца другому участнику.
          </div>
          <div class="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onclick={onClose}
              class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer"
            >
              Закрыть
            </button>
            <button
              type="button"
              onclick={() => {
                errorMsg = '';
                currentMode = 'transfer';
              }}
              class="h-8 px-3.5 rounded-none bg-accent text-accent-fg hover:opacity-90 text-xs font-medium flex items-center gap-1.5 transition-opacity cursor-pointer"
            >
              <Crown size={13} />
              <span>Передать права владельца</span>
            </button>
          </div>
        {:else}
          <p class="text-xs text-white/60 leading-relaxed">
            В комнате нет других участников. Удаление сотрёт локальную историю, ключи шифрования и снимет публичную карточку с каталога без возможности восстановления.
          </p>

          <label class="flex items-start gap-2.5 text-xs text-white/80 cursor-pointer select-none">
            <input
              type="checkbox"
              bind:checked={understood}
              class="mt-0.5 accent-rose-500 cursor-pointer"
            />
            <span>Я понимаю, что комната и её локальные данные будут удалены безвозвратно.</span>
          </label>

          <div class="space-y-1.5">
            <label for="confirm-room-title" class="text-[11.5px] text-white/50 block">
              Введите точное название комнаты: <span class="text-white/90 font-medium">{status?.roomTitle || room.title}</span>
            </label>
            <input
              id="confirm-room-title"
              type="text"
              bind:value={typedTitle}
              placeholder={status?.roomTitle || room.title}
              autocomplete="off"
              class="w-full h-8 px-3 rounded-none bg-white/[0.04] border border-white/[0.08] text-xs text-white placeholder:text-white/25 focus:outline-none focus:border-rose-400/60"
            />
          </div>

          {#if errorMsg}
            <div class="px-3 py-2 rounded-none bg-rose-500/10 text-xs text-rose-300">{errorMsg}</div>
          {/if}

          <div class="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onclick={onClose}
              class="h-8 px-3.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/75 hover:text-white transition-colors cursor-pointer"
            >
              Отмена
            </button>
            <button
              type="button"
              disabled={busy || !deleteArmed || countdown > 0}
              onclick={confirmDelete}
              class="h-8 px-3.5 rounded-none bg-rose-500/25 hover:bg-rose-500/35 text-xs font-medium text-rose-300 flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-40"
            >
              <Trash size={13} />
              <span>
                {#if busy}
                  Удаление…
                {:else if deleteArmed && countdown > 0}
                  Удалить комнату ({countdown}с)
                {:else}
                  Удалить комнату
                {/if}
              </span>
            </button>
          </div>
        {/if}
      {/if}
    </div>
  </div>
</div>
