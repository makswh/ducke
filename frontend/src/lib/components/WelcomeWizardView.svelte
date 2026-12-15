<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { fly } from 'svelte/transition';
  import {
    Magnet,
    HardDrives as Server,
    Folder,
    Plus,
    Trash,
    Check,
    ArrowRight,
    ArrowLeft,
    ArrowClockwise,
    FileText,
    Eye,
    EyeSlash
  } from 'phosphor-svelte';
  import { sound } from '../navigation/audio';
  import * as AppAPI from '../../../wailsjs/go/main/App';

  interface TorrentSourceItem {
    id: string;
    name: string;
    url: string;
    enabled: boolean;
    itemCount: number;
    lastSynced: number;
  }

  interface ServerConfig {
    id: string;
    name: string;
    host: string;
    port: number;
    protocol: string;
    user: string;
    password?: string;
    remoteDir: string;
    isActive: boolean;
  }

  let {
    initialDownloadPath = 'C:\\Ducke',
    initialServer = null as ServerConfig | null,
    onComplete = (downloadPath: string) => {},
    onDismiss = () => {},
    onOpenHelp = () => {}
  }: {
    initialDownloadPath?: string;
    initialServer?: ServerConfig | null;
    onComplete?: (downloadPath: string) => void;
    onDismiss?: () => void;
    onOpenHelp?: () => void;
  } = $props();

  // Wizard Steps: 1: Sources -> 2: Storage Path -> 3: Complete
  let currentStep = $state<1 | 2 | 3>(1);
  let stepDirection = $state<1 | -1>(1);

  // Source Type in Step 1
  type SourceChoice = 'torrents' | 'server';
  let sourceChoice = $state<SourceChoice>('torrents');

  // Torrent State
  let torrentSources = $state<TorrentSourceItem[]>([]);
  let newTorrentUrl = $state<string>('');
  let isAddingSource = $state<boolean>(false);
  let sourceMessage = $state<{ type: 'success' | 'error'; text: string } | null>(null);

  // Server State
  let serverConfig = $state<ServerConfig>({
    id: 'srv_main',
    name: 'Основной сервер',
    host: '',
    port: 2022,
    protocol: 'sftp',
    user: '',
    password: '',
    remoteDir: '/public',
    isActive: true
  });
  let showPassword = $state<boolean>(false);
  let isTestingServer = $state<boolean>(false);
  let serverTestResult = $state<{ success: boolean; message: string } | null>(null);

  // Download Directory
  let downloadPath = $state<string>(untrack(() => initialDownloadPath) || 'C:\\Ducke');

  // Step Validation Rules (Must be configured to proceed)
  const hasConfiguredSource = $derived(
    torrentSources.length > 0 || (serverConfig.host.trim().length > 0 && serverConfig.isActive)
  );
  const canProceedToStep2 = $derived(hasConfiguredSource);
  const canProceedToStep3 = $derived(downloadPath.trim().length > 0);

  async function loadExistingSources() {
    try {
      const list = await AppAPI.GetTorrentSources();
      if (Array.isArray(list)) {
        torrentSources = list;
      }
    } catch (e) {
      console.warn('Failed to load torrent sources:', e);
    }

    if (initialServer && initialServer.host) {
      serverConfig = { ...initialServer };
    }
  }

  onMount(() => {
    loadExistingSources();
  });

  function goToStep(next: 1 | 2 | 3) {
    if (next === 2 && !canProceedToStep2) return;
    if (next === 3 && (!canProceedToStep2 || !canProceedToStep3)) return;
    sound.playSelect();
    stepDirection = next > currentStep ? 1 : -1;
    currentStep = next;
  }

  async function handleAddTorrentUrl() {
    const url = newTorrentUrl.trim();
    if (!url) return;
    sound.playSelect();
    isAddingSource = true;
    sourceMessage = null;
    try {
      const added = await AppAPI.AddTorrentSource(url);
      newTorrentUrl = '';
      sourceMessage = {
        type: 'success',
        text: `«${added.name}» добавлен (${added.itemCount} игр)`
      };
      const updated = await AppAPI.GetTorrentSources();
      if (Array.isArray(updated)) torrentSources = updated;
    } catch (e: any) {
      sourceMessage = {
        type: 'error',
        text: `Ошибка: ${e?.message || e}`
      };
    } finally {
      isAddingSource = false;
    }
  }

  async function handleImportJsonFile() {
    sound.playSelect();
    isAddingSource = true;
    sourceMessage = null;
    try {
      const added = await AppAPI.ImportTorrentSourceFile();
      if (added && added.name) {
        sourceMessage = {
          type: 'success',
          text: `«${added.name}» добавлен (${added.itemCount} игр)`
        };
        const updated = await AppAPI.GetTorrentSources();
        if (Array.isArray(updated)) torrentSources = updated;
      }
    } catch (e: any) {
      if (e && !e.toString().includes('cancelled') && !e.toString().includes('closed')) {
        sourceMessage = {
          type: 'error',
          text: `Ошибка: ${e?.message || e}`
        };
      }
    } finally {
      isAddingSource = false;
    }
  }

  async function handleRemoveSource(id: string) {
    sound.playSelect();
    try {
      await AppAPI.RemoveTorrentSource(id);
      const updated = await AppAPI.GetTorrentSources();
      if (Array.isArray(updated)) torrentSources = updated;
    } catch (e) {
      console.warn('Failed to remove source:', e);
    }
  }

  async function handleTestServer() {
    if (!serverConfig.host.trim()) {
      serverTestResult = { success: false, message: 'Укажите адрес сервера' };
      return;
    }
    sound.playSelect();
    isTestingServer = true;
    serverTestResult = null;
    try {
      const res = await AppAPI.TestConnection(serverConfig);
      if (res && res.success) {
        serverTestResult = {
          success: true,
          message: `Подключено (${(res.protocolUsed || serverConfig.protocol).toUpperCase()})`
        };
      } else {
        serverTestResult = {
          success: false,
          message: res?.errorMessage || 'Не удалось подключиться'
        };
      }
    } catch (e: any) {
      serverTestResult = {
        success: false,
        message: e?.message || 'Ошибка подключения'
      };
    } finally {
      isTestingServer = false;
    }
  }

  async function handleBrowseDownloadFolder() {
    sound.playSelect();
    try {
      const folder = await AppAPI.SelectDirectory();
      if (folder) downloadPath = folder;
    } catch (e) {
      console.warn('Failed to select directory:', e);
    }
  }

  async function handleFinish() {
    sound.playSelect();
    try {
      const curSettings = await AppAPI.GetSettings();
      const updated = {
        ...(curSettings || {}),
        downloadPath: downloadPath || 'C:\\Ducke'
      };

      if (serverConfig.host.trim()) {
        const saved = Array.isArray(updated.savedServers) ? [...updated.savedServers] : [];
        const existingIdx = saved.findIndex((s: any) => s.id === serverConfig.id);
        if (existingIdx >= 0) {
          saved[existingIdx] = { ...serverConfig, isActive: true };
        } else {
          saved.push({ ...serverConfig, isActive: true });
        }
        updated.savedServers = saved;
        updated.activeServer = { ...serverConfig, isActive: true };
      }

      await (AppAPI as any).SaveSettings(updated);
    } catch (e) {
      console.error('Failed to save settings:', e);
    }

    onComplete(downloadPath);
  }
</script>

<!-- SteamOS Flat Minimalist Wizard Shell (Zero Scrollbar Flash) -->
<div class="flex-1 flex flex-col h-full w-full bg-[#07080a] text-white font-sans select-none overflow-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">

  <!-- Top Slim Step Progress Bar -->
  <header class="w-full max-w-2xl mx-auto px-6 pt-8 pb-4 flex items-center justify-between text-xs shrink-0">
    <div class="flex items-center gap-2">
      <!-- Step 1 Button -->
      <button
        type="button"
        class="flex items-center gap-1.5 transition-colors cursor-pointer"
        onclick={() => goToStep(1)}
      >
        <span class="w-2 h-2 rounded-full {currentStep === 1 ? 'bg-sky-400' : (canProceedToStep2 ? 'bg-emerald-400' : 'bg-white/20')}"></span>
        <span class="text-xs uppercase tracking-wider {currentStep === 1 ? 'text-white font-bold' : 'text-[#64748b]'}">1. Источники</span>
      </button>

      <span class="text-white/20 mx-1">/</span>

      <!-- Step 2 Button -->
      <button
        type="button"
        disabled={!canProceedToStep2}
        class="flex items-center gap-1.5 transition-colors {canProceedToStep2 ? 'cursor-pointer' : 'cursor-not-allowed opacity-40'}"
        onclick={() => { if (canProceedToStep2) goToStep(2); }}
      >
        <span class="w-2 h-2 rounded-full {currentStep === 2 ? 'bg-sky-400' : (canProceedToStep3 ? 'bg-emerald-400' : 'bg-white/20')}"></span>
        <span class="text-xs uppercase tracking-wider {currentStep === 2 ? 'text-white font-bold' : 'text-[#64748b]'}">2. Папка</span>
      </button>

      <span class="text-white/20 mx-1">/</span>

      <!-- Step 3 Button -->
      <button
        type="button"
        disabled={!canProceedToStep2 || !canProceedToStep3}
        class="flex items-center gap-1.5 transition-colors {canProceedToStep2 && canProceedToStep3 ? 'cursor-pointer' : 'cursor-not-allowed opacity-40'}"
        onclick={() => { if (canProceedToStep2 && canProceedToStep3) goToStep(3); }}
      >
        <span class="w-2 h-2 rounded-full {currentStep === 3 ? 'bg-sky-400' : 'bg-white/20'}"></span>
        <span class="text-xs uppercase tracking-wider {currentStep === 3 ? 'text-white font-bold' : 'text-[#64748b]'}">3. Готово</span>
      </button>
    </div>

    <button
      data-nav-item
      type="button"
      class="text-[#64748b] hover:text-white transition-colors cursor-pointer text-xs"
      onclick={onDismiss}
    >
      Пропустить
    </button>
  </header>

  <!-- Step Content Container -->
  <main class="flex-1 flex flex-col justify-center max-w-2xl w-full mx-auto px-6 py-4 relative overflow-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
    <div class="grid grid-cols-1 [grid-template-areas:'stack'] w-full overflow-hidden">

      {#key currentStep}
        <div
          in:fly={{ x: stepDirection * 30, duration: 200, delay: 40 }}
          out:fly={{ x: -stepDirection * 30, duration: 160 }}
          class="[grid-area:stack] w-full space-y-6 overflow-hidden"
        >

          <!-- STEP 1: SOURCES CONFIGURATION -->
          {#if currentStep === 1}
            <div class="space-y-1">
              <h1 class="text-2xl font-bold tracking-tight text-white">Источники игр</h1>
              <p class="text-xs text-[#8e95a2]">
                JSON-каталоги (Hydra / BitTorrent / DDL) или FTP/SFTP-сервер
              </p>
            </div>

            <!-- Flat Segmented Switch -->
            <div class="flex border-b border-white/10 gap-6 text-xs {isAddingSource ? 'pointer-events-none opacity-50' : ''}">
              <button
                data-nav-item
                type="button"
                disabled={isAddingSource}
                class="pb-2.5 transition-colors cursor-pointer border-b-2 -mb-px flex items-center gap-2 {sourceChoice === 'torrents' ? 'border-sky-400 text-white font-semibold' : 'border-transparent text-[#8e95a2] hover:text-white'}"
                onclick={() => {
                  sound.playFocus();
                  sourceChoice = 'torrents';
                }}
              >
                <Magnet size={15} class={sourceChoice === 'torrents' ? 'text-sky-400' : ''} />
                <span>JSON / Торренты</span>
                {#if torrentSources.length > 0}
                  <span class="text-[10px] font-mono bg-white/10 px-1.5 py-0.5 rounded-[4px] text-white tabular-nums">{torrentSources.length}</span>
                {/if}
              </button>

              <button
                data-nav-item
                type="button"
                disabled={isAddingSource}
                class="pb-2.5 transition-colors cursor-pointer border-b-2 -mb-px flex items-center gap-2 {sourceChoice === 'server' ? 'border-sky-400 text-white font-semibold' : 'border-transparent text-[#8e95a2] hover:text-white'}"
                onclick={() => {
                  sound.playFocus();
                  sourceChoice = 'server';
                }}
              >
                <Server size={15} class={sourceChoice === 'server' ? 'text-sky-400' : ''} />
                <span>FTP / SFTP</span>
              </button>
            </div>

            <!-- Tab Content: Repositories -->
            {#if sourceChoice === 'torrents'}
              <div class="space-y-4 pt-1">
                <div class="space-y-2">
                  <div class="flex gap-2">
                    <input
                      data-nav-item
                      type="text"
                      disabled={isAddingSource}
                      bind:value={newTorrentUrl}
                      placeholder="https://.../source.json"
                      class="flex-1 bg-[#0d1117] border border-white/10 focus:border-white/25 rounded-[6px] px-3.5 py-2 text-xs font-mono text-white placeholder:text-[#64748b] focus:outline-none transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
                      onkeydown={(e) => {
                        if (e.key === 'Enter' && newTorrentUrl.trim() && !isAddingSource) handleAddTorrentUrl();
                      }}
                    />
                    <button
                      data-nav-item
                      type="button"
                      disabled={isAddingSource || !newTorrentUrl.trim()}
                      class="px-4 py-2 rounded-[6px] text-xs font-semibold transition-all flex items-center gap-1.5 shrink-0 {newTorrentUrl.trim() && !isAddingSource ? 'bg-white text-slate-950 hover:bg-white/90 cursor-pointer active:scale-[0.98]' : 'bg-white/10 text-white/30 cursor-not-allowed opacity-40'}"
                      onclick={() => handleAddTorrentUrl()}
                    >
                      {#if isAddingSource}
                        <ArrowClockwise size={14} class="animate-spin text-slate-950" />
                        <span>Загрузка...</span>
                      {:else}
                        <Plus size={14} weight="bold" />
                        <span>Добавить</span>
                      {/if}
                    </button>
                  </div>

                  {#if isAddingSource}
                    <div class="space-y-1.5 pt-1">
                      <div class="h-0.5 w-full bg-white/10 overflow-hidden relative rounded-full">
                        <div class="h-full bg-sky-400 w-1/3 animate-[loading-sweep_1.4s_infinite_linear]"></div>
                      </div>
                      <div class="flex items-center gap-2 text-xs text-sky-400">
                        <ArrowClockwise size={13} class="animate-spin text-sky-400 shrink-0" />
                        <span>Загрузка каталога...</span>
                      </div>
                    </div>
                  {/if}
                </div>

                <div class="flex items-center justify-between text-xs">
                  <button
                    data-nav-item
                    type="button"
                    disabled={isAddingSource}
                    class="text-[#8e95a2] hover:text-white transition-colors cursor-pointer flex items-center gap-1.5 disabled:opacity-40 disabled:cursor-not-allowed"
                    onclick={handleImportJsonFile}
                  >
                    <FileText size={14} />
                    <span>Выбрать файл (.json)</span>
                  </button>

                  <button
                    data-nav-item
                    type="button"
                    disabled={isAddingSource}
                    class="text-sky-400 hover:underline cursor-pointer disabled:opacity-40 disabled:pointer-events-none"
                    onclick={onOpenHelp}
                  >
                    Формат JSON
                  </button>
                </div>

                {#if sourceMessage}
                  <div class="text-xs py-1 {sourceMessage.type === 'success' ? 'text-emerald-400' : 'text-rose-400'}">
                    {sourceMessage.text}
                  </div>
                {/if}

                {#if torrentSources.length > 0}
                  <div class="pt-2 divide-y divide-white/[0.06] border-t border-white/[0.06] max-h-44 overflow-y-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                    {#each torrentSources as src (src.id)}
                      <div class="flex items-center justify-between py-2 text-xs">
                        <div class="flex items-center gap-2 truncate">
                          <Check size={14} class="text-emerald-400 shrink-0" />
                          <span class="text-white truncate font-medium">{src.name}</span>
                          <span class="text-[#64748b] font-mono text-[11px] tabular-nums">({src.itemCount})</span>
                        </div>
                        <button
                          type="button"
                          class="text-[#64748b] hover:text-rose-400 p-1 rounded-[5px] cursor-pointer"
                          onclick={() => handleRemoveSource(src.id)}
                          title="Удалить"
                        >
                          <Trash size={14} />
                        </button>
                      </div>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            <!-- Tab Content: FTP Server -->
            {#if sourceChoice === 'server'}
              <div class="space-y-3 pt-1 text-xs">
                <div class="grid grid-cols-1 sm:grid-cols-12 gap-3">
                  <div class="sm:col-span-3 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Протокол</span>
                    <select
                      data-nav-item
                      bind:value={serverConfig.protocol}
                      class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 text-xs font-mono text-white focus:outline-none focus:border-white/25"
                    >
                      <option value="sftp">SFTP</option>
                      <option value="ftp">FTP</option>
                    </select>
                  </div>

                  <div class="sm:col-span-6 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Хост / IP</span>
                    <input
                      data-nav-item
                      type="text"
                      bind:value={serverConfig.host}
                      placeholder="192.168.1.100"
                      class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 text-xs font-mono text-white placeholder:text-[#64748b] focus:outline-none focus:border-white/25"
                    />
                  </div>

                  <div class="sm:col-span-3 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Порт</span>
                    <input
                      data-nav-item
                      type="number"
                      bind:value={serverConfig.port}
                      class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 text-xs font-mono text-white focus:outline-none focus:border-white/25"
                    />
                  </div>

                  <div class="sm:col-span-6 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Пользователь</span>
                    <input
                      data-nav-item
                      type="text"
                      bind:value={serverConfig.user}
                      placeholder="anonymous"
                      class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 text-xs font-mono text-white placeholder:text-[#64748b] focus:outline-none focus:border-white/25"
                    />
                  </div>

                  <div class="sm:col-span-6 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Пароль</span>
                    <div class="relative">
                      <input
                        data-nav-item
                        type={showPassword ? 'text' : 'password'}
                        bind:value={serverConfig.password}
                        placeholder="••••••••"
                        class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 pr-8 text-xs font-mono text-white placeholder:text-[#64748b] focus:outline-none focus:border-white/25"
                      />
                      <button
                        type="button"
                        class="absolute right-2 top-1/2 -translate-y-1/2 text-white/40 hover:text-white"
                        onclick={() => (showPassword = !showPassword)}
                      >
                        {#if showPassword}
                          <EyeSlash size={14} />
                        {:else}
                          <Eye size={14} />
                        {/if}
                      </button>
                    </div>
                  </div>

                  <div class="sm:col-span-12 space-y-1">
                    <span class="text-[#8e95a2] text-[11px]">Каталог</span>
                    <input
                      data-nav-item
                      type="text"
                      bind:value={serverConfig.remoteDir}
                      placeholder="/games"
                      class="w-full bg-[#0d1117] border border-white/10 rounded-[6px] px-3 py-2 text-xs font-mono text-white placeholder:text-[#64748b] focus:outline-none focus:border-white/25"
                    />
                  </div>
                </div>

                <div class="flex items-center justify-between pt-1">
                  <button
                    data-nav-item
                    type="button"
                    disabled={isTestingServer || !serverConfig.host.trim()}
                    class="px-3.5 py-1.5 rounded-[6px] bg-white/10 hover:bg-white/15 text-white text-xs border border-white/10 transition-colors cursor-pointer flex items-center gap-2 disabled:opacity-40"
                    onclick={handleTestServer}
                  >
                    {#if isTestingServer}
                      <ArrowClockwise size={13} class="animate-spin text-sky-400" />
                      <span>Проверка...</span>
                    {:else}
                      <span>Проверить</span>
                    {/if}
                  </button>

                  {#if serverTestResult}
                    <span class="text-xs {serverTestResult.success ? 'text-emerald-400' : 'text-rose-400'}">
                      {serverTestResult.message}
                    </span>
                  {/if}
                </div>
              </div>
            {/if}

          <!-- STEP 2: STORAGE PATH CONFIGURATION -->
          {:else if currentStep === 2}
            <div class="space-y-1">
              <h1 class="text-2xl font-bold tracking-tight text-white">Папка загрузок</h1>
              <p class="text-xs text-[#8e95a2]">
                Путь можно изменить позже в Настройках
              </p>
            </div>

            <div class="space-y-3 pt-4">
              <div class="flex flex-col sm:flex-row gap-2">
                <div class="flex-1 bg-[#0d1117] border border-white/10 rounded-[6px] px-4 py-2.5 text-sm font-mono font-semibold text-white truncate">
                  {downloadPath}
                </div>
                <button
                  data-nav-item
                  type="button"
                  class="px-4 py-2.5 rounded-[6px] bg-white/10 hover:bg-white/15 text-white text-xs font-semibold border border-white/10 transition-colors cursor-pointer flex items-center justify-center gap-2 shrink-0"
                  onclick={handleBrowseDownloadFolder}
                >
                  <Folder size={15} />
                  <span>Обзор</span>
                </button>
              </div>
            </div>

          <!-- STEP 3: SUMMARY & LAUNCH -->
          {:else if currentStep === 3}
            <div class="space-y-1">
              <h1 class="text-2xl font-bold tracking-tight text-white">Всё готово</h1>
              <p class="text-xs text-[#8e95a2]">
                Параметры будут сохранены при запуске
              </p>
            </div>

            <div class="space-y-3 pt-4 border-t border-b border-white/10 py-4 text-xs">
              <div class="flex items-center justify-between">
                <span class="text-[#8e95a2]">Источники JSON</span>
                <span class="text-white font-mono font-bold tabular-nums">{torrentSources.length}</span>
              </div>

              <div class="flex items-center justify-between">
                <span class="text-[#8e95a2]">Сервер</span>
                <span class="text-white font-mono font-semibold">{serverConfig.host ? `${serverConfig.protocol.toUpperCase()}://${serverConfig.host}` : '—'}</span>
              </div>

              <div class="flex items-center justify-between">
                <span class="text-[#8e95a2]">Папка</span>
                <span class="text-white font-mono font-semibold truncate max-w-xs">{downloadPath}</span>
              </div>
            </div>

          {/if}

        </div>
      {/key}
    </div>
  </main>

  <!-- Bottom Navigation Buttons -->
  <footer class="w-full max-w-2xl mx-auto px-6 py-6 flex items-center justify-between border-t border-white/[0.06] text-xs shrink-0">
    <div>
      {#if currentStep > 1}
        <button
          data-nav-item
          type="button"
          disabled={isAddingSource}
          class="px-4 py-2 rounded-[6px] text-[#8e95a2] hover:text-white transition-colors cursor-pointer flex items-center gap-2 disabled:opacity-40 disabled:cursor-not-allowed"
          onclick={() => goToStep((currentStep - 1) as 1 | 2)}
        >
          <ArrowLeft size={14} />
          <span>Назад</span>
        </button>
      {/if}
    </div>

    <div class="flex items-center gap-3">
      {#if currentStep === 1}
        <button
          data-nav-item
          type="button"
          disabled={!canProceedToStep2 || isAddingSource}
          class="px-5 py-2 rounded-[6px] text-xs font-semibold transition-all flex items-center gap-2 {canProceedToStep2 && !isAddingSource ? 'bg-white text-slate-950 hover:bg-white/90 cursor-pointer active:scale-[0.98]' : 'bg-white/10 text-white/30 cursor-not-allowed'}"
          onclick={() => goToStep(2)}
        >
          <span>Далее</span>
          <ArrowRight size={14} weight="bold" />
        </button>
      {:else if currentStep === 2}
        <button
          data-nav-item
          type="button"
          disabled={!canProceedToStep3 || isAddingSource}
          class="px-5 py-2 rounded-[6px] text-xs font-semibold transition-all flex items-center gap-2 {canProceedToStep3 && !isAddingSource ? 'bg-white text-slate-950 hover:bg-white/90 cursor-pointer active:scale-[0.98]' : 'bg-white/10 text-white/30 cursor-not-allowed'}"
          onclick={() => goToStep(3)}
        >
          <span>Далее</span>
          <ArrowRight size={14} weight="bold" />
        </button>
      {:else}
        <button
          data-nav-item
          type="button"
          class="px-5 py-2 rounded-[6px] bg-white text-slate-950 hover:bg-white/90 text-xs font-semibold transition-all cursor-pointer flex items-center gap-2 active:scale-[0.98]"
          onclick={handleFinish}
        >
          <span>Открыть</span>
          <ArrowRight size={14} weight="bold" />
        </button>
      {/if}
    </div>
  </footer>

</div>