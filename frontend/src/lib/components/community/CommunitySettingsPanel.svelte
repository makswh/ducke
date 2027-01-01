<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { Plus, Trash, Copy, Key, CheckCircle, WarningCircle, Check, X, FolderOpen } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { communityStore } from '../../stores/community.svelte';
  import { playMessageSound } from '../../utils/notifySound';
  import type { BannedPeerDTO, ExternalPlayerDTO, SignalTestResult } from '../../types/community';

  let {
    settings,
    onSaveSettings = (_s: any) => {}
  }: {
    settings: any;
    onSaveSettings: (s: any) => void;
  } = $props();

  let nickname = $state('');
  let newServerUrl = $state('');
  let activeUrl = $state('');
  let servers = $state<string[]>([]);
  let allowTurnFallback = $state(true);
  let autoSeedDownloads = $state(true);
  let metaP2PEnabled = $state(true);
  let metaCommunityOnly = $state(false);
  let notifySound = $state(true);
  let notifyDesktop = $state(true);
  let maxUploadKBps = $state(0);
  let customVideoPlayerPath = $state('');
  let preferredVideoPlayerId = $state('');
  let alwaysExternalForMkv = $state(false);
  let externalPlayers = $state<ExternalPlayerDTO[]>([]);
  let blockedPeers = $state<BannedPeerDTO[]>([]);
  let testResult = $state<SignalTestResult | null>(null);
  let isTesting = $state(false);
  let backupPass = $state('');
  let backupNotice = $state('');
  let noticeType = $state<'info' | 'success' | 'error'>('info');
  let isSaved = $state(false);
  let copiedPeerId = $state(false);

  onMount(() => {
    communityStore.init();
    syncFromSettings();
    void loadExternalPlayers();
    void loadBlockedPeers();
  });

  async function loadExternalPlayers() {
    try {
      const list = await CommunityAPI.GetExternalVideoPlayers();
      if (Array.isArray(list)) externalPlayers = list as ExternalPlayerDTO[];
    } catch {}
  }

  async function loadBlockedPeers() {
    try {
      const list = await CommunityAPI.GetBlockedCommunityPeers();
      if (Array.isArray(list)) blockedPeers = list as BannedPeerDTO[];
    } catch {}
  }

  async function pickCustomVideoPlayer() {
    try {
      const path = await CommunityAPI.SelectExternalVideoPlayer();
      if (path) {
        customVideoPlayerPath = path;
        preferredVideoPlayerId = 'custom';
        save(true);
        setTimeout(() => void loadExternalPlayers(), 150);
      }
    } catch {}
  }

  function clearCustomVideoPlayer() {
    customVideoPlayerPath = '';
    if (preferredVideoPlayerId === 'custom') preferredVideoPlayerId = '';
    save(true);
    setTimeout(() => void loadExternalPlayers(), 150);
  }

  async function unblockPeer(peerId: string) {
    try {
      await CommunityAPI.SetCommunityPeerBlocked(peerId, false);
      blockedPeers = blockedPeers.filter((p) => p.peerId !== peerId);
    } catch (e: any) {
      showNotice(e?.message || String(e), 'error');
    }
  }

  function syncFromSettings(c: any = settings?.community || {}) {
    const nextServers = Array.isArray(c.signalingServers) ? [...c.signalingServers] : [];
    nickname = c.nickname || communityStore.status.nickname || '';
    servers = nextServers;
    activeUrl = c.activeSignalingUrl || nextServers[0] || '';
    allowTurnFallback = c.allowTurnFallback ?? true;
    autoSeedDownloads = c.autoSeedDownloads ?? true;
    metaP2PEnabled = settings?.metadataP2p?.enabled ?? true;
    metaCommunityOnly = settings?.metadataP2p?.communityOnly ?? false;
    notifySound = !c.muteNotifySound;
    notifyDesktop = !c.muteDesktopNotify;
    maxUploadKBps = c.maxUploadKBps || 0;
    customVideoPlayerPath = c.customVideoPlayerPath || '';
    preferredVideoPlayerId = c.preferredVideoPlayerId || '';
    alwaysExternalForMkv = Boolean(c.alwaysExternalForMkv);
  }

  $effect(() => {
    const c = settings?.community;
    if (c) {
      untrack(() => syncFromSettings(c));
    }
  });

  function showNotice(text: string, type: 'info' | 'success' | 'error' = 'info') {
    backupNotice = text;
    noticeType = type;
  }

  async function save(silent = false) {
    const next = {
      ...settings,
      metadataP2p: {
        ...(settings?.metadataP2p || {}),
        enabled: metaP2PEnabled,
        communityOnly: metaCommunityOnly,
        configured: true
      },
      community: {
        ...(settings?.community || {}),
        enabled: true,
        nickname: nickname.trim(),
        signalingServers: servers,
        activeSignalingUrl: activeUrl,
        allowTurnFallback,
        autoSeedDownloads,
        muteNotifySound: !notifySound,
        muteDesktopNotify: !notifyDesktop,
        maxUploadKBps: Number(maxUploadKBps) || 0,
        maxActiveSeeding: settings?.community?.maxActiveSeeding || 5,
        catchupHistoryDays: settings?.community?.catchupHistoryDays || 7,
        customVideoPlayerPath: customVideoPlayerPath.trim(),
        preferredVideoPlayerId: preferredVideoPlayerId.trim(),
        alwaysExternalForMkv
      }
    };
    onSaveSettings(next);
    if (nickname.trim()) {
      await CommunityAPI.UpdateCommunityProfile(nickname.trim(), '').catch(() => {});
    }
    if (!silent) {
      isSaved = true;
      setTimeout(() => {
        isSaved = false;
      }, 2000);
    }
  }

  function copyPeerId() {
    const id = communityStore.status.peerId;
    if (!id) return;
    navigator.clipboard?.writeText(id).catch(() => {});
    copiedPeerId = true;
    setTimeout(() => {
      copiedPeerId = false;
    }, 1500);
  }

  function addServer() {
    const u = newServerUrl.trim();
    if (!u || (!u.startsWith('ws://') && !u.startsWith('wss://'))) {
      showNotice('URL должен начинаться с ws:// или wss://', 'error');
      return;
    }
    if (!servers.includes(u)) {
      servers = [...servers, u];
    }
    if (!activeUrl) activeUrl = u;
    newServerUrl = '';
    backupNotice = '';
    save(true);
  }

  function removeServer(url: string) {
    servers = servers.filter((s) => s !== url);
    if (activeUrl === url) activeUrl = servers[0] || '';
    save(true);
  }

  function selectServer(url: string) {
    activeUrl = url;
    save(true);
  }

  async function testServer(url: string) {
    if (!url) return;
    isTesting = true;
    testResult = null;
    try {
      testResult = await CommunityAPI.TestSignalingServer(url);
    } catch (e: any) {
      testResult = { ok: false, url, latencyMs: 0, turnEnabled: false, publicDir: false, error: String(e) };
    } finally {
      isTesting = false;
    }
  }

  async function exportKey() {
    if (backupPass.length < 6) {
      showNotice('Пароль резервной копии должен быть не короче 6 символов', 'error');
      return;
    }
    try {
      const path = await CommunityAPI.ExportCommunityKey(backupPass);
      if (path) {
        showNotice(`Ключ сохранён: ${path}`, 'success');
        backupPass = '';
      }
    } catch (e: any) {
      showNotice(e?.message || String(e), 'error');
    }
  }

  async function importKey() {
    if (backupPass.length < 6) {
      showNotice('Введите пароль резервной копии перед импортом', 'error');
      return;
    }
    try {
      const peerId = await CommunityAPI.ImportCommunityKey(backupPass);
      if (peerId) {
        const message = peerId.startsWith('restart:')
          ? `Перезапустите Ducke. Предыдущий профиль сохранён в ${peerId.slice(8)}`
          : 'Профиль восстановлен';
        showNotice(message, 'success');
        backupPass = '';
        await communityStore.refreshAll();
      }
    } catch (e: any) {
      showNotice(e?.message || String(e), 'error');
    }
  }
</script>

<div class="space-y-8">
  <!-- Header & Save Action -->
  <div class="flex flex-wrap items-start justify-between gap-4">
    <div class="space-y-1">
      <h2 class="text-lg font-semibold text-white tracking-tight">Сообщество</h2>
      <p class="text-[12px] text-white/40">
        Локальный криптоключ, сигнальные серверы и параметры P2P-обмена
      </p>
    </div>

    <button
      data-nav-item
      type="button"
      onclick={() => save(false)}
      class="h-8 px-3.5 rounded-none text-xs font-medium flex items-center gap-1.5 cursor-pointer transition-colors duration-150 shrink-0 {isSaved
        ? 'bg-emerald-500/20 text-emerald-300'
        : 'bg-white text-canvas hover:bg-white/90'}"
    >
      {#if isSaved}
        <Check size={14} weight="bold" />
        <span>Сохранено</span>
      {:else}
        <span>Сохранить</span>
      {/if}
    </button>
  </div>

  {#if backupNotice}
    <div
      class="px-3.5 py-2.5 rounded-none text-xs flex items-center justify-between gap-3 {noticeType === 'success'
        ? 'bg-emerald-500/10 text-emerald-300'
        : noticeType === 'error'
          ? 'bg-rose-500/10 text-rose-300'
          : 'bg-white/[0.05] text-white/75'}"
    >
      <span class="break-all">{backupNotice}</span>
      <button
        type="button"
        onclick={() => (backupNotice = '')}
        aria-label="Скрыть уведомление"
        class="opacity-60 hover:opacity-100 p-0.5 cursor-pointer flex-shrink-0"
      >
        <X size={14} />
      </button>
    </div>
  {/if}

  <!-- Profile & Identity -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Профиль и ключ
    </div>

    <div class="space-y-4">
      <!-- Nickname -->
      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Никнейм</span>
          <span class="text-[11.5px] text-white/40">Отображается в комнатах и личных сообщениях</span>
        </div>
        <input
          data-nav-item
          type="text"
          bind:value={nickname}
          onchange={() => save(true)}
          maxlength="32"
          placeholder="Ducke User"
          class="w-72 max-w-[60%] h-8 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-right text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        />
      </div>

      <!-- PeerID -->
      <div class="flex items-center justify-between gap-4 text-xs">
        <div class="min-w-0">
          <span class="text-[13px] text-white/85 font-medium block">PeerID</span>
          <span class="text-[11.5px] font-mono text-white/40 truncate block">
            {communityStore.status.peerId || '—'}
          </span>
        </div>
        <button
          data-nav-item
          type="button"
          onclick={copyPeerId}
          disabled={!communityStore.status.peerId}
          class="h-8 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-xs text-white/80 hover:text-white font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-40 shrink-0"
        >
          {#if copiedPeerId}
            <Check size={13} weight="bold" class="text-accent" />
            <span>Скопировано</span>
          {:else}
            <Copy size={13} class="text-white/60" />
            <span>Копировать</span>
          {/if}
        </button>
      </div>

      <!-- Key Backup -->
      <div class="space-y-2.5 pt-1">
        <div>
          <span class="text-[13px] text-white/85 font-medium flex items-center gap-1.5">
            <Key size={13} class="text-white/45" />
            Зашифрованная копия профиля, комнат и подтверждений скачивания (.ducke-key)
          </span>
          <span class="text-[11.5px] text-white/40 block mt-0.5">
            При импорте другого профиля текущий сохранится с введённым паролем. Замена произойдёт при перезапуске.
          </span>
        </div>
        <div class="flex flex-wrap sm:flex-nowrap items-center gap-2">
          <input
            data-nav-item
            type="password"
            bind:value={backupPass}
            placeholder="Пароль шифрования (мин. 6 символов)"
            class="flex-1 min-w-[200px] h-8 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
          />
          <button
            data-nav-item
            type="button"
            onclick={exportKey}
            class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium transition-colors duration-150 cursor-pointer shrink-0"
          >
            Экспорт
          </button>
          <button
            data-nav-item
            type="button"
            onclick={importKey}
            class="h-8 px-3.5 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium transition-colors duration-150 cursor-pointer shrink-0"
          >
            Импорт
          </button>
        </div>
      </div>
    </div>
  </div>

  <!-- Signaling Servers -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Сигнальные серверы
    </div>

    <div class="flex gap-2">
      <input
        data-nav-item
        type="text"
        bind:value={newServerUrl}
        onkeydown={(e) => e.key === 'Enter' && addServer()}
        placeholder="wss://signal.example.com/ws"
        class="flex-1 h-8 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
      />
      <button
        data-nav-item
        type="button"
        onclick={addServer}
        class="h-8 px-3.5 rounded-none bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium flex items-center gap-1.5 transition-colors duration-150 cursor-pointer shrink-0"
      >
        <Plus size={14} />
        <span>Добавить</span>
      </button>
    </div>

    {#if servers.length === 0}
      <p class="text-xs text-white/35">
        Сигнальные серверы не добавлены. Укажите адрес wss:// для подключения к комнатам.
      </p>
    {:else}
      <div class="-mx-3 space-y-0.5">
        {#each servers as url (url)}
          {@const isActive = activeUrl === url}
          <div
            class="px-3 py-2 rounded-none flex items-center justify-between gap-3 transition-colors duration-150 {isActive
              ? 'bg-white/[0.06]'
              : 'hover:bg-white/[0.04]'}"
          >
            <button
              data-nav-item
              type="button"
              onclick={() => selectServer(url)}
              class="flex-1 min-w-0 flex items-center gap-2.5 text-left cursor-pointer"
            >
              <span class="w-1.5 h-1.5 rounded-none flex-shrink-0 {isActive ? 'bg-accent' : 'bg-white/20'}"></span>
              <span class="text-xs font-mono truncate {isActive ? 'text-white' : 'text-white/65'}">{url}</span>
            </button>

            <div class="flex items-center gap-1.5 flex-shrink-0">
              <button
                data-nav-item
                type="button"
                disabled={isTesting}
                onclick={() => testServer(url)}
                class="h-7 px-2.5 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[11.5px] text-white/75 hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-40"
              >
                Тест
              </button>
              <button
                data-nav-item
                type="button"
                onclick={() => removeServer(url)}
                aria-label="Удалить сервер"
                class="h-7 w-7 rounded-none text-white/40 hover:text-rose-300 hover:bg-rose-500/15 flex items-center justify-center transition-colors duration-150 cursor-pointer"
              >
                <Trash size={14} />
              </button>
            </div>
          </div>
        {/each}
      </div>
    {/if}

    {#if testResult}
      <div class="flex items-center gap-2 text-xs {testResult.ok ? 'text-accent' : 'text-rose-300'}">
        {#if testResult.ok}
          <CheckCircle size={15} class="flex-shrink-0" />
          <span>Доступен ({testResult.latencyMs} мс) · v{testResult.version} · TURN: {testResult.turnEnabled ? 'да' : 'нет'}</span>
        {:else}
          <WarningCircle size={15} class="flex-shrink-0" />
          <span>{testResult.error}</span>
        {/if}
      </div>
    {/if}
  </div>

  <!-- Network & Seeding Policy -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Сеть и раздача файлов
    </div>

    <div class="space-y-5">
      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Использовать TURN для чата и ЛС</span>
          <span class="text-[11.5px] text-white/40">
            Только для текстовых сообщений при жёстком Symmetric NAT; файлы и медиа передаются напрямую по P2P
          </span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Использовать TURN для чата и ЛС"
          aria-pressed={allowTurnFallback}
          onclick={() => {
            allowTurnFallback = !allowTurnFallback;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {allowTurnFallback
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {allowTurnFallback
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Автоматически раздавать скачанные папки</span>
          <span class="text-[11.5px] text-white/40">
            Ускоряет загрузку для других участников комнаты (можно отключить на любой папке)
          </span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Автоматически раздавать скачанные папки"
          aria-pressed={autoSeedDownloads}
          onclick={() => {
            autoSeedDownloads = !autoSeedDownloads;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {autoSeedDownloads
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {autoSeedDownloads
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Обмен метаданными и кешем Steam</span>
          <span class="text-[11.5px] text-white/40">
            Обмен описаниями, обложками и отзывами с участниками комнат{metaCommunityOnly ? ' · режим «Только из сообщества»' : ''}
          </span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Обмен метаданными и кешем Steam"
          aria-pressed={metaP2PEnabled}
          onclick={() => {
            metaP2PEnabled = !metaP2PEnabled;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {metaP2PEnabled
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {metaP2PEnabled
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Лимит скорости отдачи</span>
          <span class="text-[11.5px] text-white/40">Общий с торрентами лимит (КБ/с, 0 — без ограничений)</span>
        </div>
        <input
          data-nav-item
          type="number"
          min="0"
          bind:value={maxUploadKBps}
          onchange={() => save(true)}
          class="w-28 h-8 px-3 rounded-none bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] text-xs font-mono tabular-nums text-white text-right focus:outline-none transition-colors duration-150"
        />
      </div>
    </div>
  </div>

  <!-- Notifications -->
  <div class="space-y-4">
    <div class="flex items-center justify-between gap-3">
      <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
        Уведомления
      </div>
      <button
        data-nav-item
        type="button"
        onclick={async () => {
          playMessageSound('room');
          await AppAPI.TestNotification?.().catch(() => {});
        }}
        class="h-7 px-3 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[11.5px] text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Проверить
      </button>
    </div>

    <div class="space-y-5">
      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Звук новых сообщений</span>
          <span class="text-[11.5px] text-white/40">Короткий сигнал при новых сообщениях в комнатах и ЛС</span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Звук новых сообщений"
          aria-pressed={notifySound}
          onclick={() => {
            notifySound = !notifySound;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {notifySound
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {notifySound
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Системные уведомления</span>
          <span class="text-[11.5px] text-white/40">ЛС и упоминания в комнатах (подробные настройки — в разделе «Настройки → Уведомления»)</span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Системные уведомления"
          aria-pressed={notifyDesktop}
          onclick={() => {
            notifyDesktop = !notifyDesktop;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {notifyDesktop
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {notifyDesktop
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>
    </div>
  </div>

  <!-- Video Player -->
  <div class="space-y-4">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Видеоплеер
    </div>

    <div class="space-y-5">
      <div class="space-y-2 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Свой внешний плеер</span>
          <span class="text-[11.5px] text-white/40">
            Укажите путь к mpv, VLC, MPC-HC или другому плееру для MKV и дорожек AC3/DTS/E-AC3
          </span>
        </div>
        <div class="flex items-center gap-2">
          <input
            type="text"
            readonly
            value={customVideoPlayerPath}
            placeholder="Не выбран (используются найденные в системе)"
            class="flex-1 min-w-0 h-8 px-3 rounded-none bg-white/[0.04] text-xs font-mono text-white/85 placeholder:text-white/30 focus:outline-none"
          />
          <button
            data-nav-item
            type="button"
            onclick={pickCustomVideoPlayer}
            class="h-8 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.11] text-white text-xs font-medium inline-flex items-center gap-1.5 cursor-pointer shrink-0"
          >
            <FolderOpen size={13} />
            <span>Выбрать</span>
          </button>
          {#if customVideoPlayerPath}
            <button
              type="button"
              onclick={clearCustomVideoPlayer}
              aria-label="Сбросить путь к плееру"
              class="h-8 w-8 rounded-none bg-white/[0.04] hover:bg-rose-500/15 text-white/50 hover:text-rose-300 flex items-center justify-center cursor-pointer shrink-0"
            >
              <X size={13} />
            </button>
          {/if}
        </div>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Предпочитаемый плеер</span>
          <span class="text-[11.5px] text-white/40">Используется при автоматическом открытии внешних файлов</span>
        </div>
        <select
          bind:value={preferredVideoPlayerId}
          onchange={() => save(true)}
          class="w-48 h-8 px-2.5 rounded-none bg-[#12161f] text-xs text-white focus:outline-none cursor-pointer"
        >
          <option value="">Первый найденный</option>
          {#each externalPlayers as pl (pl.id)}
            <option value={pl.id}>{pl.name}</option>
          {/each}
        </select>
      </div>

      <div class="flex items-center justify-between gap-4 text-xs">
        <div>
          <span class="text-[13px] text-white/85 font-medium block">Всегда открывать MKV во внешнем плеере</span>
          <span class="text-[11.5px] text-white/40">Полезно для фильмов с E-AC3/AC3/DTS и встроенными субтитрами</span>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Всегда открывать MKV во внешнем плеере"
          aria-pressed={alwaysExternalForMkv}
          onclick={() => {
            alwaysExternalForMkv = !alwaysExternalForMkv;
            save(true);
          }}
          class="w-10 h-5 rounded-none transition-colors duration-150 cursor-pointer relative flex-shrink-0 {alwaysExternalForMkv
            ? 'bg-accent'
            : 'bg-white/[0.10]'}"
        >
          <span
            class="w-3.5 h-3.5 rounded-none bg-pure-white transition-all duration-150 absolute top-[3px] {alwaysExternalForMkv
              ? 'left-[22px]'
              : 'left-[3px]'}"
          ></span>
        </button>
      </div>
    </div>
  </div>

  <!-- Blocked Users -->
  {#if blockedPeers.length > 0}
    <div class="space-y-4">
      <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
        Заблокированные пользователи ({blockedPeers.length})
      </div>
      <div class="-mx-3 space-y-0.5">
        {#each blockedPeers as bp (bp.peerId)}
          <div class="px-3 py-2 rounded-none flex items-center justify-between gap-3 hover:bg-white/[0.04]">
            <div class="min-w-0">
              <div class="text-xs font-medium text-white/85 truncate">{bp.nickname || bp.peerId.slice(0, 12)}</div>
              <div class="text-[10.5px] font-mono text-white/35 truncate">{bp.peerId}</div>
            </div>
            <button
              type="button"
              onclick={() => unblockPeer(bp.peerId)}
              class="h-7 px-3 rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-[11.5px] text-white/80 hover:text-white cursor-pointer shrink-0"
            >
              Разблокировать
            </button>
          </div>
        {/each}
      </div>
    </div>
  {/if}
</div>
