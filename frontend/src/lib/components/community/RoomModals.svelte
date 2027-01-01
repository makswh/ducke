<script lang="ts">
  import { untrack } from 'svelte';
  import { ArrowLeft, Users, Lock, Globe, MagnifyingGlass } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import type { PublicRoomCard } from '../../types/community';

  let {
    mode = 'create' as 'create' | 'join' | 'public',
    canGoBack = false,
    onClose = () => {},
    onSwitchMode = (_m: 'create' | 'join' | 'public') => {},
    onRoomJoined = (_roomId: string) => {}
  }: {
    mode: 'create' | 'join' | 'public';
    canGoBack?: boolean;
    onClose: () => void;
    onSwitchMode?: (m: 'create' | 'join' | 'public') => void;
    onRoomJoined: (roomId: string) => void;
  } = $props();

  let title = $state('');
  let description = $state('');
  let tagsInput = $state('');
  let isPublic = $state(false);
  let inviteCode = $state('');
  let searchQuery = $state('');
  let publicRooms = $state<PublicRoomCard[]>([]);
  let isBusy = $state(false);
  let errorMsg = $state('');
  let passwordTarget = $state<PublicRoomCard | null>(null);
  let roomPassword = $state('');

  $effect(() => {
    const currentMode = mode;
    if (currentMode === 'public') {
      untrack(() => {
        loadPublicRooms();
      });
    }
    errorMsg = '';
    passwordTarget = null;
    roomPassword = '';
  });

  async function loadPublicRooms() {
    isBusy = true;
    errorMsg = '';
    try {
      const list = await CommunityAPI.ListPublicCommunityRooms(searchQuery, '');
      publicRooms = Array.isArray(list) ? list : [];
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isBusy = false;
    }
  }

  async function handleCreate() {
    if (!title.trim()) {
      errorMsg = 'Укажите название комнаты';
      return;
    }
    isBusy = true;
    errorMsg = '';
    try {
      const tags = tagsInput
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const room = await CommunityAPI.CreateCommunityRoom({
        title: title.trim(),
        description: description.trim(),
        tags,
        isPublic,
        requiresPassword: false
      });
      title = '';
      description = '';
      tagsInput = '';
      isPublic = false;
      await communityStore.refreshRooms();
      onClose();
      if (room?.roomId) onRoomJoined(room.roomId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isBusy = false;
    }
  }

  async function handleJoin() {
    if (!inviteCode.trim()) {
      errorMsg = 'Вставьте инвайт-ссылку ducke://room/...';
      return;
    }
    isBusy = true;
    errorMsg = '';
    try {
      const room = await CommunityAPI.JoinCommunityRoomByInvite(inviteCode.trim());
      inviteCode = '';
      onClose();
      if (room?.roomId) onRoomJoined(room.roomId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isBusy = false;
    }
  }

  async function handleJoinPublic(card: PublicRoomCard, password = '') {
    if (card.requiresPassword && !password && !passwordTarget) {
      passwordTarget = card;
      roomPassword = '';
      return;
    }
    isBusy = true;
    errorMsg = '';
    try {
      const joined = await CommunityAPI.JoinPublicCommunityRoom(card, password);
      passwordTarget = null;
      roomPassword = '';
      onClose();
      if (joined?.roomId) onRoomJoined(joined.roomId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isBusy = false;
    }
  }
</script>

<div class="h-full w-full overflow-y-auto custom-scrollbar">
  <div class="w-full max-w-3xl px-6 py-7 lg:px-10 pb-16 space-y-6">
    <!-- Top Header & Mode Switcher -->
    <div class="space-y-4">
      {#if canGoBack}
        <button
          type="button"
          onclick={onClose}
          class="inline-flex items-center gap-1.5 text-xs text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
        >
          <ArrowLeft size={14} />
          <span>Назад</span>
        </button>
      {/if}

      <div class="space-y-1">
        <h2 class="text-lg font-semibold text-white tracking-tight">
          {#if mode === 'create'}
            Создать комнату
          {:else if mode === 'join'}
            Войти по инвайт-коду
          {:else}
            Публичные комнаты
          {/if}
        </h2>
        <p class="text-xs text-white/40">
          {#if mode === 'create'}
            Зашифрованная P2P-комната для общения и прямого обмена файлами и папками
          {:else if mode === 'join'}
            Подключение по инвайт-ссылке без регистрации на сервере
          {:else}
            Открытый каталог комнат, опубликованных на сигнальном сервере
          {/if}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          onclick={() => onSwitchMode('create')}
          class="h-8 px-3 rounded-none text-xs transition-colors duration-150 cursor-pointer {mode === 'create'
            ? 'bg-white text-canvas font-medium'
            : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
        >
          Создать
        </button>
        <button
          type="button"
          onclick={() => onSwitchMode('join')}
          class="h-8 px-3 rounded-none text-xs transition-colors duration-150 cursor-pointer {mode === 'join'
            ? 'bg-white text-canvas font-medium'
            : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
        >
          Войти по инвайту
        </button>
        <button
          type="button"
          onclick={() => onSwitchMode('public')}
          class="h-8 px-3 rounded-none text-xs transition-colors duration-150 cursor-pointer {mode === 'public'
            ? 'bg-white text-canvas font-medium'
            : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
        >
          Публичные комнаты
        </button>
      </div>
    </div>

    {#if errorMsg}
      <div class="px-3.5 py-2.5 rounded-none bg-rose-500/10 text-xs text-rose-300">
        {errorMsg}
      </div>
    {/if}

    {#if mode === 'create'}
      <div class="max-w-xl space-y-5">
        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Название</span>
          <input
            type="text"
            bind:value={title}
            maxlength="80"
            placeholder="Например: Вечерний кооператив"
            class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
          />
        </label>

        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Описание</span>
          <textarea
            bind:value={description}
            rows="3"
            maxlength="400"
            placeholder="Тематика комнаты, правила, заметки..."
            class="w-full px-3 py-2 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-none"
          ></textarea>
        </label>

        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Теги (через запятую)</span>
          <input
            type="text"
            bind:value={tagsInput}
            placeholder="coop, indie, mods"
            class="w-full h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-[13px] text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
          />
        </label>

        <div class="space-y-1.5">
          <span class="block text-[11px] font-medium uppercase tracking-wider text-white/45">Видимость</span>
          <div class="grid grid-cols-2 gap-2">
            <button
              type="button"
              onclick={() => (isPublic = false)}
              aria-pressed={!isPublic}
              class="px-3.5 py-2.5 rounded-none border text-left transition-colors duration-150 cursor-pointer flex items-start gap-2.5 {!isPublic
                ? 'bg-white/[0.08] border-accent/60 text-white'
                : 'bg-white/[0.03] border-white/[0.06] text-white/55 hover:bg-white/[0.05] hover:text-white/85'}"
            >
              <Lock size={15} class="flex-shrink-0 mt-0.5 {!isPublic ? 'text-accent' : 'text-white/40'}" />
              <div class="min-w-0">
                <div class="text-[12.5px] font-medium leading-tight">Приватная</div>
                <div class="text-[11px] text-white/40 mt-0.5 leading-snug">Только по инвайт-ссылке</div>
              </div>
            </button>

            <button
              type="button"
              onclick={() => (isPublic = true)}
              aria-pressed={isPublic}
              class="px-3.5 py-2.5 rounded-none border text-left transition-colors duration-150 cursor-pointer flex items-start gap-2.5 {isPublic
                ? 'bg-white/[0.08] border-accent/60 text-white'
                : 'bg-white/[0.03] border-white/[0.06] text-white/55 hover:bg-white/[0.05] hover:text-white/85'}"
            >
              <Globe size={15} class="flex-shrink-0 mt-0.5 {isPublic ? 'text-accent' : 'text-white/40'}" />
              <div class="min-w-0">
                <div class="text-[12.5px] font-medium leading-tight">Публичная</div>
                <div class="text-[11px] text-white/40 mt-0.5 leading-snug">Видна в каталоге сервера</div>
              </div>
            </button>
          </div>
          {#if isPublic && communityStore.status.state === 'connected' && !communityStore.status.publicDir}
            <div class="text-[11px] text-amber-300/85 pt-0.5">
              Текущий сигнальный сервер отключил каталог публичных комнат.
            </div>
          {/if}
        </div>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            disabled={isBusy}
            onclick={handleCreate}
            class="h-9 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-50 transition-colors duration-150 cursor-pointer"
          >
            {isBusy ? 'Создание...' : 'Создать комнату'}
          </button>
          {#if canGoBack}
            <button
              type="button"
              onclick={onClose}
              class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Отмена
            </button>
          {/if}
        </div>
      </div>
    {:else if mode === 'join'}
      <div class="max-w-xl space-y-5">
        <label class="block space-y-1.5">
          <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Инвайт-ссылка</span>
          <textarea
            bind:value={inviteCode}
            rows="4"
            placeholder="ducke://room/..."
            class="w-full px-3 py-2.5 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-none"
          ></textarea>
        </label>

        <p class="text-xs text-white/45 leading-relaxed">
          Ссылка содержит идентификатор и симметричный ключ комнаты. Вход происходит напрямую без регистрации.
        </p>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            disabled={isBusy}
            onclick={handleJoin}
            class="h-9 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-50 transition-colors duration-150 cursor-pointer"
          >
            {isBusy ? 'Вход...' : 'Войти в комнату'}
          </button>
          {#if canGoBack}
            <button
              type="button"
              onclick={onClose}
              class="h-9 px-4 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Отмена
            </button>
          {/if}
        </div>
      </div>
    {:else}
      <div class="space-y-5">
        <div class="flex gap-2">
          <div class="relative flex-1">
            <MagnifyingGlass size={14} class="absolute left-3 top-1/2 -translate-y-1/2 text-white/35" />
            <input
              type="text"
              bind:value={searchQuery}
              onkeydown={(e) => e.key === 'Enter' && loadPublicRooms()}
              placeholder="Поиск по названию..."
              class="w-full h-9 pl-9 pr-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
            />
          </div>
          <button
            type="button"
            onclick={loadPublicRooms}
            class="h-9 px-4 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white transition-colors duration-150 cursor-pointer"
          >
            Найти
          </button>
        </div>

        {#if isBusy}
          <div class="py-10 text-xs text-white/40">Загрузка каталога...</div>
        {:else if publicRooms.length === 0}
          <div class="py-10 text-xs text-white/40">
            Публичных комнат не найдено. Для приватных комнат используйте инвайт-ссылку.
          </div>
        {:else}
          <div class="-mx-3 space-y-1">
            {#each publicRooms as room}
              <div class="px-3 py-3 rounded-none hover:bg-white/[0.04] transition-colors duration-150 flex items-center justify-between gap-4">
                <div class="min-w-0">
                  <div class="text-[13.5px] font-medium text-white truncate">{room.title}</div>
                  {#if room.description}
                    <div class="text-xs text-white/45 truncate mt-0.5">{room.description}</div>
                  {/if}
                  <div class="flex flex-wrap items-center gap-1.5 mt-1.5 text-[11px] text-white/45">
                    <span class="flex items-center gap-1 font-mono tabular-nums">
                      <Users size={12} class="text-accent" />
                      {room.onlineCount || 0}
                    </span>
                    {#if room.requiresPassword}
                      <span class="flex items-center gap-1 px-1.5 py-0.5 rounded-none bg-white/[0.05] text-white/55">
                        <Lock size={11} /> Пароль
                      </span>
                    {/if}
                    {#each room.tags || [] as tag}
                      <span class="px-1.5 py-0.5 rounded-none bg-white/[0.05] text-white/55">{tag}</span>
                    {/each}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={isBusy}
                  onclick={() => handleJoinPublic(room)}
                  class="h-8 px-3.5 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-50 flex-shrink-0 transition-colors duration-150 cursor-pointer"
                >
                  Войти
                </button>
              </div>
            {/each}
          </div>
        {/if}

        {#if passwordTarget}
          <div class="pt-2 flex flex-wrap sm:flex-nowrap items-center gap-2 max-w-xl">
            <input
              type="password"
              bind:value={roomPassword}
              placeholder="Пароль для «{passwordTarget.title}»"
              onkeydown={(e) => e.key === 'Enter' && passwordTarget && handleJoinPublic(passwordTarget, roomPassword)}
              class="flex-1 min-w-[200px] h-9 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
            />
            <button
              type="button"
              disabled={isBusy}
              onclick={() => passwordTarget && handleJoinPublic(passwordTarget, roomPassword)}
              class="h-9 px-4 rounded-none bg-white text-canvas text-xs font-medium hover:bg-white/90 transition-colors duration-150 cursor-pointer"
            >
              Войти
            </button>
            <button
              type="button"
              onclick={() => {
                passwordTarget = null;
                roomPassword = '';
              }}
              class="h-9 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/70 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Отмена
            </button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
</div>
