<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Folder,
    FolderOpen,
    LinkSimple,
    Package,
    ArrowClockwise,
    Play,
    Stop,
    Sliders,
    Trash,
    Terminal,
    Eye,
    EyeSlash,
    X,
    Check
  } from 'phosphor-svelte';
  import { sound } from '../navigation/audio';
  import * as ScrapersAPI from '../../../bindings/gamevault/scrapersapi';
  import { EventsOn } from '../wails/runtime';

  interface SelectOption {
    value: string;
    label: string;
  }

  interface SettingField {
    key: string;
    label: string;
    description?: string;
    type: 'string' | 'secret' | 'number' | 'boolean' | 'select';
    default?: any;
    placeholder?: string;
    required?: boolean;
    min?: number;
    max?: number;
    options?: SelectOption[];
  }

  interface SourceView {
    id: string;
    name: string;
    description?: string;
    outputFile: string;
    supportsUpdate: boolean;
    supportsFull: boolean;
    enabled: boolean;
    settingsSchema?: SettingField[];
    settings?: Record<string, any>;
    lastRun: number;
    lastMode?: string;
    lastStatus?: string;
    lastError?: string;
    lastItemCount: number;
    lastDurationMs: number;
  }

  interface AddonView {
    id: string;
    name: string;
    version: string;
    author?: string;
    description?: string;
    homepage?: string;
    dir: string;
    isLinked: boolean;
    runtimeType: string;
    runtimeAvailable: boolean;
    runtimeError?: string;
    enabled: boolean;
    scheduleMode: 'manual' | 'startup' | 'interval' | string;
    scheduleHours: number;
    settingsSchema?: SettingField[];
    settings?: Record<string, any>;
    sources: SourceView[];
  }

  interface RunProgressEvent {
    active: boolean;
    addonId?: string;
    addonName?: string;
    sourceId?: string;
    sourceName?: string;
    mode?: string;
    stage?: string;
    current: number;
    total: number;
    message?: string;
    error?: string;
  }

  interface LogLine {
    timestamp: number;
    addonId: string;
    sourceId: string;
    stream: string;
    level: string;
    message: string;
  }

  let {
    isBigPicture = false,
    onCatalogChanged = () => {}
  }: {
    isBigPicture?: boolean;
    onCatalogChanged?: () => void;
  } = $props();

  let addons = $state<AddonView[]>([]);
  let activeRun = $state<RunProgressEvent>({ active: false, current: 0, total: 0 });
  let logs = $state<LogLine[]>([]);
  let showLogs = $state<boolean>(false);
  let showUrlForm = $state<boolean>(false);
  let installUrl = $state<string>('');
  let isBusy = $state<boolean>(false);
  let banner = $state<{ type: 'info' | 'error'; text: string } | null>(null);

  // Trust confirmation modal state for external code execution
  let pendingInstall = $state<{ kind: 'zip' | 'url'; url?: string } | null>(null);

  // Remove confirmation state
  let pendingRemove = $state<{ addon: AddonView; deleteData: boolean } | null>(null);

  // Expanded settings editor state per addon
  let expandedAddonId = $state<string | null>(null);
  let draftScheduleMode = $state<string>('manual');
  let draftScheduleHours = $state<number>(6);
  let draftAddonSettings = $state<Record<string, any>>({});
  let draftSourceSettings = $state<Record<string, Record<string, any>>>({});
  let draftSourceEnabled = $state<Record<string, boolean>>({});
  let revealedSecrets = $state<Record<string, boolean>>({});
  let isSavingConfig = $state<boolean>(false);

  let logContainer: HTMLDivElement | null = $state(null);
  let unsubs: Array<() => void> = [];

  function showBanner(type: 'info' | 'error', text: string, autoHide = true) {
    banner = { type, text };
    if (autoHide && type === 'info') {
      setTimeout(() => {
        if (banner?.text === text) banner = null;
      }, 5000);
    }
  }

  async function loadAll() {
    try {
      const [list, run, buf] = await Promise.all([
        ScrapersAPI.GetScraperAddons(),
        ScrapersAPI.GetScraperActiveRun(),
        ScrapersAPI.GetScraperLogs()
      ]);
      addons = Array.isArray(list) ? (list as AddonView[]) : [];
      if (run) activeRun = run as RunProgressEvent;
      logs = Array.isArray(buf) ? (buf as LogLine[]) : [];
    } catch (e: any) {
      console.error('[ScraperAddonsManager] Failed to load:', e);
    }
  }

  async function reloadAddonsList() {
    try {
      const list = await ScrapersAPI.GetScraperAddons();
      addons = Array.isArray(list) ? (list as AddonView[]) : [];
    } catch (e: any) {
      console.error('[ScraperAddonsManager] Reload failed:', e);
    }
  }

  onMount(async () => {
    await loadAll();
    unsubs.push(
      EventsOn('scrapers:progress', (ev: RunProgressEvent) => {
        if (!ev) return;
        const wasActive = activeRun.active;
        activeRun = ev;
        if (wasActive && !ev.active) {
          reloadAddonsList();
          onCatalogChanged();
        }
      })
    );
    unsubs.push(
      EventsOn('scrapers:log', (line: LogLine) => {
        if (!line) return;
        const next = logs.length >= 500 ? logs.slice(logs.length - 499) : logs.slice();
        next.push(line);
        logs = next;
        if (
          activeRun.active &&
          line.stream !== 'system' &&
          line.addonId === activeRun.addonId &&
          line.sourceId === activeRun.sourceId &&
          line.message &&
          activeRun.stage !== 'importing'
        ) {
          activeRun = {
            ...activeRun,
            stage: activeRun.stage === 'starting' ? 'running' : activeRun.stage,
            message: line.message
          };
        }
        if (showLogs && logContainer) {
          requestAnimationFrame(() => {
            if (logContainer) logContainer.scrollTop = logContainer.scrollHeight;
          });
        }
      })
    );
    unsubs.push(
      EventsOn('scrapers:updated', () => {
        reloadAddonsList();
      })
    );
  });

  onDestroy(() => {
    for (const u of unsubs) {
      try { u(); } catch {}
    }
    unsubs = [];
  });

  async function handleRefresh() {
    sound.playSelect();
    isBusy = true;
    try {
      const list = await ScrapersAPI.RefreshScraperAddons();
      addons = Array.isArray(list) ? (list as AddonView[]) : [];
      showBanner('info', 'Список модулей обновлён');
    } catch (e: any) {
      showBanner('error', `Ошибка обновления списка: ${e?.message || e}`, false);
    } finally {
      isBusy = false;
    }
  }

  async function handleOpenFolder() {
    sound.playSelect();
    try {
      await ScrapersAPI.OpenScrapersFolder();
    } catch (e: any) {
      showBanner('error', `Не удалось открыть папку: ${e?.message || e}`, false);
    }
  }

  async function handleLinkFolder() {
    sound.playSelect();
    isBusy = true;
    banner = null;
    try {
      const added = await ScrapersAPI.InstallScraperFromFolder();
      if (added && added.name) {
        showBanner('info', `Модуль "${added.name}" подключён`);
        await reloadAddonsList();
      }
    } catch (e: any) {
      const msg = String(e?.message || e || '');
      if (!msg.includes('cancelled') && !msg.includes('closed')) {
        showBanner('error', `Ошибка подключения папки: ${msg}`, false);
      }
    } finally {
      isBusy = false;
    }
  }

  async function confirmExternalInstall() {
    const req = pendingInstall;
    if (!req) return;
    pendingInstall = null;
    isBusy = true;
    banner = null;
    try {
      let added: any = null;
      if (req.kind === 'zip') {
        added = await ScrapersAPI.InstallScraperFromZip();
      } else if (req.kind === 'url' && req.url) {
        added = await ScrapersAPI.InstallScraperFromURL(req.url);
        installUrl = '';
        showUrlForm = false;
      }
      if (added && added.name) {
        showBanner('info', `Модуль "${added.name}" v${added.version} установлен`);
        await reloadAddonsList();
      }
    } catch (e: any) {
      const msg = String(e?.message || e || '');
      if (!msg.includes('cancelled') && !msg.includes('closed')) {
        showBanner('error', `Ошибка установки модуля: ${msg}`, false);
      }
    } finally {
      isBusy = false;
    }
  }

  async function handleToggleAddon(addon: AddonView) {
    sound.playSelect();
    try {
      await ScrapersAPI.SetScraperAddonEnabled(addon.id, !addon.enabled);
      await reloadAddonsList();
    } catch (e: any) {
      showBanner('error', `Ошибка переключения: ${e?.message || e}`, false);
    }
  }

  async function handleRunSource(addonId: string, sourceId: string, mode: 'update' | 'full') {
    sound.playSelect();
    banner = null;
    try {
      await ScrapersAPI.RunScraperSource(addonId, sourceId, mode);
    } catch (e: any) {
      showBanner('error', `Не удалось запустить: ${e?.message || e}`, false);
    }
  }

  async function handleRunAddonAll(addonId: string, mode: 'update' | 'full') {
    sound.playSelect();
    banner = null;
    try {
      await ScrapersAPI.RunScraperAddonAll(addonId, mode);
    } catch (e: any) {
      showBanner('error', `Не удалось запустить: ${e?.message || e}`, false);
    }
  }

  async function handleStopRun() {
    sound.playSelect();
    try {
      await ScrapersAPI.StopScraperRun();
    } catch (e: any) {
      console.error('[ScraperAddonsManager] Stop error:', e);
    }
  }

  async function handleConfirmRemove() {
    const req = pendingRemove;
    if (!req) return;
    pendingRemove = null;
    sound.playSelect();
    try {
      await ScrapersAPI.RemoveScraperAddon(req.addon.id, req.deleteData);
      if (expandedAddonId === req.addon.id) expandedAddonId = null;
      showBanner('info', `Модуль "${req.addon.name}" удалён`);
      await reloadAddonsList();
      if (req.deleteData) onCatalogChanged();
    } catch (e: any) {
      showBanner('error', `Ошибка удаления: ${e?.message || e}`, false);
    }
  }

  function openSettings(addon: AddonView) {
    sound.playSelect();
    if (expandedAddonId === addon.id) {
      expandedAddonId = null;
      return;
    }
    expandedAddonId = addon.id;
    draftScheduleMode = addon.scheduleMode || 'manual';
    draftScheduleHours = addon.scheduleHours > 0 ? addon.scheduleHours : 6;
    draftAddonSettings = { ...(addon.settings || {}) };
    const srcSettings: Record<string, Record<string, any>> = {};
    const srcEnabled: Record<string, boolean> = {};
    for (const s of addon.sources) {
      srcSettings[s.id] = { ...(s.settings || {}) };
      srcEnabled[s.id] = s.enabled;
    }
    draftSourceSettings = srcSettings;
    draftSourceEnabled = srcEnabled;
  }

  async function saveSettings(addon: AddonView) {
    sound.playSelect();
    isSavingConfig = true;
    try {
      await ScrapersAPI.UpdateScraperAddonConfig({
        addonId: addon.id,
        scheduleMode: draftScheduleMode,
        scheduleHours: Math.max(1, Math.min(720, Number(draftScheduleHours) || 6)),
        addonSettings: draftAddonSettings,
        sourceSettings: draftSourceSettings,
        sourceEnabled: draftSourceEnabled
      } as any);
      showBanner('info', `Настройки "${addon.name}" сохранены`);
      expandedAddonId = null;
      await reloadAddonsList();
    } catch (e: any) {
      showBanner('error', `Ошибка сохранения настроек: ${e?.message || e}`, false);
    } finally {
      isSavingConfig = false;
    }
  }

  async function handleClearLogs() {
    sound.playSelect();
    try {
      await ScrapersAPI.ClearScraperLogs();
      logs = [];
    } catch {}
  }

  function toggleSecret(secretKey: string) {
    revealedSecrets = { ...revealedSecrets, [secretKey]: !revealedSecrets[secretKey] };
  }

  function formatTimestamp(unixSec: number): string {
    if (!unixSec) return '—';
    return new Date(unixSec > 1e11 ? unixSec : unixSec * 1000).toLocaleString();
  }

  function statusText(src: SourceView): string {
    if (src.lastStatus === 'ok') return 'успешно';
    if (src.lastStatus === 'error') return 'ошибка';
    if (src.lastStatus === 'stopped') return 'остановлено';
    return '';
  }

  function progressPercent(ev: RunProgressEvent): number {
    if (!ev.total || ev.total <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round((ev.current / ev.total) * 100)));
  }
</script>

<div class="space-y-5">
  <!-- Action Bar -->
  <div class="flex flex-wrap items-center justify-between gap-2">
    <div class="flex flex-wrap items-center gap-2">
      <button
        data-nav-item
        type="button"
        disabled={isBusy}
        class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-40 transition-colors duration-150"
        onclick={() => {
          sound.playSelect();
          pendingInstall = { kind: 'zip' };
        }}
      >
        <Package size={14} weight="regular" />
        <span>Установить .zip</span>
      </button>

      <button
        data-nav-item
        type="button"
        disabled={isBusy}
        class="h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/75 hover:text-white text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-40 transition-colors duration-150"
        onclick={handleLinkFolder}
      >
        <Folder size={14} weight="regular" />
        <span>Подключить папку</span>
      </button>

      <button
        data-nav-item
        type="button"
        disabled={isBusy}
        class="h-8 px-3 rounded-[6px] text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-40 transition-colors duration-150 {showUrlForm ? 'bg-white text-canvas' : 'bg-white/[0.04] hover:bg-white/[0.09] text-white/75 hover:text-white'}"
        onclick={() => {
          sound.playSelect();
          showUrlForm = !showUrlForm;
        }}
      >
        <LinkSimple size={14} weight="regular" />
        <span>По ссылке</span>
      </button>
    </div>

    <div class="flex items-center gap-1.5">
      <button
        data-nav-item
        type="button"
        class="h-8 px-3 rounded-[6px] text-xs font-medium cursor-pointer flex items-center gap-1.5 transition-colors duration-150 {showLogs ? 'bg-white text-canvas' : 'bg-white/[0.04] hover:bg-white/[0.09] text-white/75 hover:text-white'}"
        onclick={() => {
          sound.playSelect();
          showLogs = !showLogs;
        }}
      >
        <Terminal size={14} weight="regular" />
        <span>Логи ({logs.length})</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="w-8 h-8 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/55 hover:text-white flex items-center justify-center cursor-pointer transition-colors duration-150"
        onclick={handleOpenFolder}
        title="Открыть папку модулей"
        aria-label="Открыть папку модулей"
      >
        <FolderOpen size={15} weight="regular" />
      </button>

      <button
        data-nav-item
        type="button"
        disabled={isBusy}
        class="w-8 h-8 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/55 hover:text-white flex items-center justify-center cursor-pointer disabled:opacity-40 transition-colors duration-150"
        onclick={handleRefresh}
        title="Пересканировать модули"
        aria-label="Пересканировать модули"
      >
        <ArrowClockwise size={15} weight="regular" class={isBusy ? 'animate-spin text-accent' : ''} />
      </button>
    </div>
  </div>

  <!-- URL Install Input -->
  {#if showUrlForm}
    <div class="flex items-center gap-2">
      <input
        data-nav-item
        type="text"
        bind:value={installUrl}
        placeholder="https://.../addon.zip"
        class="flex-1 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-3 py-2 text-xs font-mono text-white rounded-[6px] placeholder:text-white/30 focus:outline-none transition-colors duration-150"
        onkeydown={(e) => {
          if (e.key === 'Enter' && installUrl.trim()) {
            pendingInstall = { kind: 'url', url: installUrl.trim() };
          }
        }}
      />
      <button
        data-nav-item
        type="button"
        disabled={isBusy || !installUrl.trim()}
        class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 disabled:opacity-40 text-accent text-xs font-medium cursor-pointer transition-colors duration-150 shrink-0"
        onclick={() => {
          sound.playSelect();
          pendingInstall = { kind: 'url', url: installUrl.trim() };
        }}
      >
        Скачать
      </button>
    </div>
  {/if}

  <!-- Trust Confirmation -->
  {#if pendingInstall}
    <div class="py-1 space-y-3">
      <div class="space-y-1">
        <p class="text-[13px] font-medium text-white">Подтвердите установку внешнего модуля</p>
        <p class="text-[11.5px] text-white/50 leading-relaxed">
          Модули-скраперы запускают внешний исполняемый код на вашем устройстве. Устанавливайте только проверенные архивы из доверенных источников.
        </p>
      </div>
      <div class="flex items-center gap-2">
        <button
          data-nav-item
          type="button"
          class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer transition-colors duration-150"
          onclick={confirmExternalInstall}
        >
          Доверяю, продолжить
        </button>
        <button
          data-nav-item
          type="button"
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white text-xs font-medium cursor-pointer transition-colors duration-150"
          onclick={() => (pendingInstall = null)}
        >
          Отмена
        </button>
      </div>
    </div>
  {/if}

  <!-- Remove Confirmation -->
  {#if pendingRemove}
    <div class="py-1 space-y-3">
      <p class="text-[13px] font-medium text-white">
        Удалить модуль «{pendingRemove.addon.name}»?
      </p>
      {#if pendingRemove.addon.isLinked}
        <p class="text-[11.5px] text-white/50">
          Исходная папка на диске останется нетронутой (будет удалена только привязка).
        </p>
      {/if}
      <label class="flex items-center gap-2 text-xs text-white/75 cursor-pointer">
        <input
          data-nav-item
          type="checkbox"
          bind:checked={pendingRemove.deleteData}
          class="accent-accent"
        />
        <span>Также удалить импортированные игры из каталога</span>
      </label>
      <div class="flex items-center gap-2">
        <button
          data-nav-item
          type="button"
          class="h-8 px-3.5 rounded-[6px] bg-rose-500/15 hover:bg-rose-500/25 text-rose-300 text-xs font-medium cursor-pointer transition-colors duration-150"
          onclick={handleConfirmRemove}
        >
          Удалить
        </button>
        <button
          data-nav-item
          type="button"
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white text-xs font-medium cursor-pointer transition-colors duration-150"
          onclick={() => (pendingRemove = null)}
        >
          Отмена
        </button>
      </div>
    </div>
  {/if}

  <!-- Status Banner -->
  {#if banner}
    <div class="py-2.5 px-3.5 rounded-[8px] text-xs flex items-center justify-between gap-3 {banner.type === 'info' ? 'bg-white/[0.04] text-white/80' : 'bg-rose-500/10 text-rose-300'}">
      <span>{banner.text}</span>
      <button type="button" onclick={() => (banner = null)} class="opacity-60 hover:opacity-100 p-0.5 cursor-pointer">
        <X size={14} weight="regular" />
      </button>
    </div>
  {/if}

  <!-- Active Run Status -->
  {#if activeRun.active}
    <div class="py-1 space-y-2.5">
      <div class="flex items-center justify-between gap-3">
        <div class="min-w-0">
          <div class="text-xs font-medium text-white truncate">
            {activeRun.addonName} · {activeRun.sourceName}
            <span class="text-white/45 font-normal ml-1">({activeRun.mode === 'full' ? 'полный сбор' : 'обновление'})</span>
          </div>
          <div class="text-[11px] font-mono text-white/50 truncate mt-0.5" title={activeRun.message || ''}>
            {activeRun.message || activeRun.stage || 'Выполняется...'}
            {#if activeRun.total > 0}
              · {activeRun.current}/{activeRun.total} ({progressPercent(activeRun)}%)
            {/if}
          </div>
        </div>
        <button
          data-nav-item
          type="button"
          class="h-7 px-3 rounded-[6px] bg-white/[0.05] hover:bg-rose-500/15 text-white/75 hover:text-rose-300 text-xs font-medium cursor-pointer flex items-center gap-1.5 shrink-0 transition-colors duration-150"
          onclick={handleStopRun}
        >
          <Stop size={13} weight="fill" />
          <span>Остановить</span>
        </button>
      </div>
      {#if activeRun.total > 0}
        <div class="h-1.5 w-full bg-white/[0.06] rounded-full overflow-hidden">
          <div class="h-full bg-accent rounded-full transition-all duration-150" style="width: {progressPercent(activeRun)}%"></div>
        </div>
      {/if}
    </div>
  {/if}

  <!-- Addons List -->
  {#if addons.length === 0}
    <div class="py-3 text-left space-y-1">
      <p class="text-xs text-white/70">Модули скрапинга не подключены</p>
      <p class="text-[11.5px] text-white/35">
        Установите архив .zip, укажите ссылку или подключите локальную папку с manifest.json.
      </p>
    </div>
  {:else}
    <div class="space-y-7">
      {#each addons as addon (addon.id)}
        <div class="space-y-3">
          <!-- Addon Header -->
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="min-w-0 space-y-0.5">
              <div class="flex items-center gap-2 flex-wrap">
                <span class="w-2 h-2 rounded-full shrink-0 {!addon.enabled ? 'bg-white/20' : !addon.runtimeAvailable ? 'bg-rose-400' : 'bg-emerald-400'}"></span>
                <span class="{isBigPicture ? 'text-sm' : 'text-[13.5px]'} font-medium text-white">{addon.name}</span>
                <span class="text-[11px] font-mono text-white/45">v{addon.version}</span>
                <span class="text-[11px] font-mono text-white/30">· {addon.runtimeType}</span>
                {#if addon.isLinked}
                  <span class="text-[11px] font-mono text-white/30">· linked</span>
                {/if}
              </div>
              {#if addon.description || addon.author}
                <div class="text-[11.5px] text-white/45 pl-4 truncate max-w-2xl">
                  {#if addon.author}<span class="text-white/70">{addon.author}</span> · {/if}{addon.description || ''}
                </div>
              {/if}
              {#if !addon.runtimeAvailable && addon.runtimeError}
                <div class="text-[11px] text-rose-300/90 pl-4">{addon.runtimeError}</div>
              {/if}
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <button
                data-nav-item
                type="button"
                disabled={activeRun.active || !addon.runtimeAvailable}
                class="h-7 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white text-[11.5px] font-medium cursor-pointer disabled:opacity-40 transition-colors duration-150"
                onclick={() => handleRunAddonAll(addon.id, 'update')}
              >
                Обновить все
              </button>

              <button
                data-nav-item
                type="button"
                class="w-7 h-7 rounded-[6px] flex items-center justify-center transition-colors duration-150 cursor-pointer {expandedAddonId === addon.id ? 'bg-white/[0.12] text-white' : 'text-white/45 hover:text-white hover:bg-white/[0.08]'}"
                onclick={() => openSettings(addon)}
                title="Настройки и расписание"
                aria-label="Настройки и расписание"
              >
                <Sliders size={15} weight="regular" />
              </button>

              <button
                data-nav-item
                type="button"
                aria-label={addon.enabled ? 'Отключить модуль' : 'Включить модуль'}
                class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {addon.enabled ? 'bg-accent' : 'bg-white/[0.10]'}"
                onclick={() => handleToggleAddon(addon)}
              >
                <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {addon.enabled ? 'left-[22px]' : 'left-[3px]'}"></span>
              </button>

              <button
                data-nav-item
                type="button"
                class="w-7 h-7 rounded-[6px] text-white/35 hover:text-rose-400 hover:bg-rose-500/15 flex items-center justify-center transition-colors duration-150 cursor-pointer"
                onclick={() => (pendingRemove = { addon, deleteData: false })}
                title="Удалить модуль"
                aria-label="Удалить модуль"
              >
                <Trash size={15} weight="regular" />
              </button>
            </div>
          </div>

          <!-- Dynamic Settings Panel -->
          {#if expandedAddonId === addon.id}
            <div class="py-2 pl-4 space-y-4">
              <!-- Schedule -->
              <div class="flex flex-wrap items-center gap-2.5">
                <span class="text-[11px] font-medium uppercase tracking-wider text-white/45 mr-1">
                  Автообновление
                </span>
                <div class="flex items-center gap-1 flex-wrap">
                  {#each [
                    { id: 'manual', label: 'Вручную' },
                    { id: 'startup', label: 'При запуске Ducke' },
                    { id: 'interval', label: 'По интервалу' }
                  ] as sched (sched.id)}
                    <button
                      data-nav-item
                      type="button"
                      class="h-7 px-3 rounded-[6px] text-[11.5px] transition-colors duration-150 cursor-pointer {draftScheduleMode === sched.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/55 hover:text-white'}"
                      onclick={() => (draftScheduleMode = sched.id)}
                    >
                      {sched.label}
                    </button>
                  {/each}
                </div>
                {#if draftScheduleMode === 'interval'}
                  <div class="flex items-center gap-1.5 text-xs text-white/70">
                    <span>каждые</span>
                    <input
                      data-nav-item
                      type="number"
                      min="1"
                      max="720"
                      bind:value={draftScheduleHours}
                      class="w-16 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2 py-1 rounded-[6px] text-xs text-white tabular-nums focus:outline-none transition-colors duration-150"
                    />
                    <span>ч.</span>
                  </div>
                {/if}
              </div>

              <!-- Addon-level Settings -->
              {#if addon.settingsSchema && addon.settingsSchema.length > 0}
                <div class="grid grid-cols-1 md:grid-cols-2 gap-3 pt-1">
                  {#each addon.settingsSchema as field (field.key)}
                    {@const secId = `${addon.id}:${field.key}`}
                    <div class="space-y-1">
                      <span class="text-[11.5px] text-white/75 block font-medium">{field.label}</span>
                      {#if field.type === 'boolean'}
                        <label class="flex items-center gap-2 text-xs text-white/55 cursor-pointer">
                          <input
                            data-nav-item
                            type="checkbox"
                            bind:checked={draftAddonSettings[field.key]}
                            class="accent-accent"
                          />
                          <span>{field.description || 'Включить'}</span>
                        </label>
                      {:else if field.type === 'select'}
                        <select
                          data-nav-item
                          bind:value={draftAddonSettings[field.key]}
                          class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs text-white focus:outline-none transition-colors duration-150"
                        >
                          {#each field.options || [] as opt (opt.value)}
                            <option value={opt.value} class="bg-panel text-white">{opt.label}</option>
                          {/each}
                        </select>
                      {:else if field.type === 'number'}
                        <input
                          data-nav-item
                          type="number"
                          min={field.min}
                          max={field.max}
                          bind:value={draftAddonSettings[field.key]}
                          placeholder={field.placeholder || ''}
                          class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 tabular-nums focus:outline-none transition-colors duration-150"
                        />
                      {:else if field.type === 'secret'}
                        <div class="flex items-center gap-1.5">
                          <input
                            data-nav-item
                            type={revealedSecrets[secId] ? 'text' : 'password'}
                            bind:value={draftAddonSettings[field.key]}
                            placeholder={field.placeholder || ''}
                            class="flex-1 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
                          />
                          <button
                            data-nav-item
                            type="button"
                            class="w-7 h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/50 hover:text-white flex items-center justify-center cursor-pointer transition-colors duration-150 shrink-0"
                            onclick={() => toggleSecret(secId)}
                          >
                            {#if revealedSecrets[secId]}<EyeSlash size={13} />{:else}<Eye size={13} />{/if}
                          </button>
                        </div>
                      {:else}
                        <input
                          data-nav-item
                          type="text"
                          bind:value={draftAddonSettings[field.key]}
                          placeholder={field.placeholder || ''}
                          class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
                        />
                      {/if}
                      {#if field.description && field.type !== 'boolean'}
                        <p class="text-[10.5px] text-white/35">{field.description}</p>
                      {/if}
                    </div>
                  {/each}
                </div>
              {/if}

              <!-- Per-source Settings -->
              {#each addon.sources.filter((s) => s.settingsSchema && s.settingsSchema.length > 0) as src (src.id)}
                <div class="space-y-2 pt-1">
                  <span class="text-[11.5px] font-medium text-white/80">{src.name}</span>
                  <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
                    {#each src.settingsSchema || [] as field (field.key)}
                      {@const secId = `${addon.id}:${src.id}:${field.key}`}
                      <div class="space-y-1">
                        <span class="text-[11px] text-white/50 block">{field.label}</span>
                        {#if field.type === 'boolean'}
                          <label class="flex items-center gap-2 text-xs text-white/55 cursor-pointer">
                            <input
                              data-nav-item
                              type="checkbox"
                              bind:checked={draftSourceSettings[src.id][field.key]}
                              class="accent-accent"
                            />
                            <span>{field.description || 'Включить'}</span>
                          </label>
                        {:else if field.type === 'select'}
                          <select
                            data-nav-item
                            bind:value={draftSourceSettings[src.id][field.key]}
                            class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs text-white focus:outline-none transition-colors duration-150"
                          >
                            {#each field.options || [] as opt (opt.value)}
                              <option value={opt.value} class="bg-panel text-white">{opt.label}</option>
                            {/each}
                          </select>
                        {:else if field.type === 'number'}
                          <input
                            data-nav-item
                            type="number"
                            min={field.min}
                            max={field.max}
                            bind:value={draftSourceSettings[src.id][field.key]}
                            placeholder={field.placeholder || ''}
                            class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 tabular-nums focus:outline-none transition-colors duration-150"
                          />
                        {:else if field.type === 'secret'}
                          <div class="flex items-center gap-1.5">
                            <input
                              data-nav-item
                              type={revealedSecrets[secId] ? 'text' : 'password'}
                              bind:value={draftSourceSettings[src.id][field.key]}
                              placeholder={field.placeholder || ''}
                              class="flex-1 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
                            />
                            <button
                              data-nav-item
                              type="button"
                              class="w-7 h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/50 hover:text-white flex items-center justify-center cursor-pointer transition-colors duration-150 shrink-0"
                              onclick={() => toggleSecret(secId)}
                            >
                              {#if revealedSecrets[secId]}<EyeSlash size={13} />{:else}<Eye size={13} />{/if}
                            </button>
                          </div>
                        {:else}
                          <input
                            data-nav-item
                            type="text"
                            bind:value={draftSourceSettings[src.id][field.key]}
                            placeholder={field.placeholder || ''}
                            class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] px-2.5 py-1.5 rounded-[6px] text-xs font-mono text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
                          />
                        {/if}
                        {#if field.description && field.type !== 'boolean'}
                          <p class="text-[10.5px] text-white/35">{field.description}</p>
                        {/if}
                      </div>
                    {/each}
                  </div>
                </div>
              {/each}

              <div class="flex items-center gap-2 pt-1">
                <button
                  data-nav-item
                  type="button"
                  disabled={isSavingConfig}
                  class="h-8 px-3.5 rounded-[6px] bg-white hover:bg-white/90 text-canvas text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-40 transition-colors duration-150"
                  onclick={() => saveSettings(addon)}
                >
                  <Check size={14} weight="bold" />
                  <span>{isSavingConfig ? 'Сохранение...' : 'Сохранить'}</span>
                </button>
                <button
                  data-nav-item
                  type="button"
                  class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/70 hover:text-white text-xs font-medium cursor-pointer transition-colors duration-150"
                  onclick={() => (expandedAddonId = null)}
                >
                  Закрыть
                </button>
              </div>
            </div>
          {/if}

          <!-- Sources Table -->
          <div class="-mx-2.5 space-y-0.5">
            {#each addon.sources as src (src.id)}
              <div class="flex items-center justify-between gap-3 px-2.5 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors duration-150">
                <div class="min-w-0 space-y-0.5">
                  <div class="flex items-center gap-2 flex-wrap">
                    <span class="text-xs font-medium {src.enabled ? 'text-white/90' : 'text-white/35'}">{src.name}</span>
                    <span class="text-[11px] font-mono text-white/30">{src.id}</span>
                    {#if src.lastItemCount > 0}
                      <span class="text-[11px] font-mono text-white/45 tabular-nums">· {src.lastItemCount}</span>
                    {/if}
                  </div>
                  <div class="text-[11px] font-mono text-white/35 flex items-center gap-2 flex-wrap">
                    <span class="tabular-nums">{formatTimestamp(src.lastRun)}</span>
                    {#if statusText(src)}
                      <span>·</span>
                      <span class={src.lastStatus === 'error' ? 'text-rose-300' : 'text-white/45'}>{statusText(src)}</span>
                    {/if}
                  </div>
                  {#if src.lastStatus === 'error' && src.lastError}
                    <div class="text-[11px] text-rose-300/90 truncate max-w-xl" title={src.lastError}>
                      {src.lastError}
                    </div>
                  {/if}
                </div>

                <div class="flex items-center gap-1.5 shrink-0">
                  {#if src.supportsUpdate}
                    <button
                      data-nav-item
                      type="button"
                      disabled={activeRun.active || !addon.runtimeAvailable}
                      class="h-7 px-2.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white text-[11px] font-medium cursor-pointer disabled:opacity-40 flex items-center gap-1 transition-colors duration-150"
                      onclick={() => handleRunSource(addon.id, src.id, 'update')}
                    >
                      <Play size={11} weight="fill" />
                      <span>Обновить</span>
                    </button>
                  {/if}
                  {#if src.supportsFull}
                    <button
                      data-nav-item
                      type="button"
                      disabled={activeRun.active || !addon.runtimeAvailable}
                      class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/55 hover:text-white text-[11px] font-medium cursor-pointer disabled:opacity-40 transition-colors duration-150"
                      onclick={() => handleRunSource(addon.id, src.id, 'full')}
                    >
                      Полный сбор
                    </button>
                  {/if}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {/if}

  <!-- Live Console Logs -->
  {#if showLogs}
    <div class="space-y-2">
      <div class="flex items-center justify-between">
        <span class="text-[11px] font-medium uppercase tracking-wider text-white/45">Логи выполнения</span>
        <button
          data-nav-item
          type="button"
          class="text-[11px] text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
          onclick={handleClearLogs}
        >
          Очистить
        </button>
      </div>
      <div
        bind:this={logContainer}
        class="max-h-56 overflow-y-auto custom-scrollbar font-mono text-[11px] space-y-0.5 text-white/60"
      >
        {#if logs.length === 0}
          <div class="text-white/30">Нет записей</div>
        {:else}
          {#each logs as line, idx (idx)}
            <div class="whitespace-pre-wrap break-all {line.level === 'error' ? 'text-rose-300' : line.level === 'warn' ? 'text-white/80' : 'text-white/50'}">
              <span class="text-white/30">[{line.addonId}/{line.sourceId}]</span> {line.message}
            </div>
          {/each}
        {/if}
      </div>
    </div>
  {/if}
</div>
