<script lang="ts">
  import {
    Monitor,
    Power,
    ArrowsClockwise as RefreshCw,
    DownloadSimple as Download,
    Check,
    X,
    FolderOpen
  } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';

  let {
    appInfo = { name: 'Ducke', version: '1.2.6' },
    enableLogs = $bindable(false),
    autoCheckUpdates = $bindable(true),
    isClearingCache = false,
    cacheClearMessage = null as string | null,
    isCheckingUpdate = false,
    updateCheckResult = null as any,
    updateCheckMessage = $bindable<string | null>(null),
    updateProgress = null as any,
    isDownloadingUpdate = false,
    isUpdateReadyToInstall = false,
    isApplyingUpdate = false,
    updateErrorMessage = $bindable<string | null>(null),
    onCheckUpdates = (() => {}) as () => void,
    onStartDownloadUpdate = (() => {}) as () => void,
    onApplyUpdate = (() => {}) as () => void,
    onOpenReleaseUrl = ((_url: string) => {}) as (url: string) => void,
    onToggleAutoCheckUpdates = (() => {}) as () => void,
    onOpenConfigFolder = (() => {}) as () => void,
    onClearCache = (() => {}) as () => void,
    onToggleLogs = (() => {}) as () => void,
    onSwitchToDesktop = (() => {}) as () => void,
    onCloseApp = (() => {}) as () => void
  }: {
    appInfo?: { name: string; version: string };
    enableLogs?: boolean;
    autoCheckUpdates?: boolean;
    isClearingCache?: boolean;
    cacheClearMessage?: string | null;
    isCheckingUpdate?: boolean;
    updateCheckResult?: any;
    updateCheckMessage?: string | null;
    updateProgress?: any;
    isDownloadingUpdate?: boolean;
    isUpdateReadyToInstall?: boolean;
    isApplyingUpdate?: boolean;
    updateErrorMessage?: string | null;
    onCheckUpdates?: () => void;
    onStartDownloadUpdate?: () => void;
    onApplyUpdate?: () => void;
    onOpenReleaseUrl?: (url: string) => void;
    onToggleAutoCheckUpdates?: () => void;
    onOpenConfigFolder?: () => void;
    onClearCache?: () => void;
    onToggleLogs?: () => void;
    onSwitchToDesktop?: () => void;
    onCloseApp?: () => void;
  } = $props();
</script>

<div class="space-y-6">
  <div class="border-b border-white/[0.06] pb-4">
    <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono">О системе</h1>
    <p class="text-xs text-[#8e95a2] mt-1 font-mono">Информация о Ducke и управление приложением</p>
  </div>

  <div class="p-6 rounded-[18px] bg-[#0d1017] border border-white/[0.08] space-y-4">
    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <span class="text-sm font-bold text-white font-mono">Приложение</span>
      <span class="text-sm font-mono font-bold text-sky-400">{appInfo.name}</span>
    </div>

    <div class="py-2 border-b border-white/[0.06] space-y-3">
      <div class="flex items-center justify-between">
        <div>
          <span class="text-sm font-bold text-white font-mono block">Версия</span>
          <span class="text-xs font-mono text-[#8e95a2]">v{appInfo.version}</span>
        </div>
        <button
          data-nav-item
          type="button"
          disabled={isCheckingUpdate || isDownloadingUpdate || isApplyingUpdate}
          class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-2 disabled:opacity-50"
          onclick={onCheckUpdates}
        >
          <RefreshCw class="w-3.5 h-3.5 {isCheckingUpdate ? 'animate-spin' : ''}" />
          <span>{isCheckingUpdate ? 'Проверка...' : 'Проверить обновления'}</span>
        </button>
      </div>

      <div class="flex items-center justify-between pt-2">
        <div>
          <span class="text-sm font-bold text-white font-mono">Проверять обновления при запуске</span>
          <p class="text-xs text-[#64748b] font-mono">Автоматически искать новые версии при открытии Ducke</p>
        </div>
        <button
          data-nav-item
          type="button"
          aria-label="Проверять обновления при запуске"
          class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {autoCheckUpdates ? 'bg-sky-500' : 'bg-white/10'}"
          onclick={onToggleAutoCheckUpdates}
        >
          <span class="w-4 h-4 rounded-full bg-white transition-transform absolute top-1 {autoCheckUpdates ? 'left-7' : 'left-1'}"></span>
        </button>
      </div>

      {#if updateCheckMessage}
        <div class="p-3 rounded-[10px] bg-white/[0.04] text-xs font-mono text-[#cbd5e1] flex items-center justify-between">
          <span>{updateCheckMessage}</span>
          <button type="button" onclick={() => (updateCheckMessage = null)} class="text-white/40 hover:text-white p-1">
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      {/if}

      {#if updateErrorMessage}
        <div class="p-3 rounded-[10px] bg-rose-500/10 text-xs font-mono text-rose-300 flex items-center justify-between">
          <span>{updateErrorMessage}</span>
          <button type="button" onclick={() => (updateErrorMessage = null)} class="text-rose-400 hover:text-white p-1">
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      {/if}

      {#if updateCheckResult?.assetMissing}
        <div class="p-3 rounded-[10px] bg-white/[0.04] border border-white/10 text-xs font-mono text-[#cbd5e1] flex items-center justify-between gap-3">
          <span>
            Релиз v{String(updateCheckResult.latestVersion || '').replace(/^v/i, '')} опубликован на GitHub, но сборка для этой ОС ещё не загружена.
          </span>
          {#if updateCheckResult.releaseUrl}
            <button
              data-nav-item
              type="button"
              class="px-3 py-1.5 rounded-[8px] bg-white/10 hover:bg-white/20 text-white text-xs font-mono font-bold cursor-pointer transition-colors shrink-0"
              onclick={() => onOpenReleaseUrl(updateCheckResult.releaseUrl)}
            >
              Открыть релиз
            </button>
          {/if}
        </div>
      {/if}

      {#if updateCheckResult?.hasUpdate && updateCheckResult?.downloadUrl}
        <div class="p-4 rounded-[14px] bg-[#0c1017] border border-sky-500/30 space-y-3">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-2">
              <span class="text-sky-400 text-xs font-mono font-bold">
                Доступна новая версия: {updateCheckResult.latestVersion}
              </span>
              {#if updateCheckResult.assetSize}
                <span class="text-xs font-mono text-[#8e95a2]">
                  ({(updateCheckResult.assetSize / (1024 * 1024)).toFixed(1)} МБ)
                </span>
              {/if}
            </div>

            {#if isApplyingUpdate}
              <div class="flex items-center gap-2 text-xs font-mono text-white">
                <RefreshCw class="w-3.5 h-3.5 animate-spin text-sky-400" />
                <span>Установка и перезапуск...</span>
              </div>
            {:else if !isDownloadingUpdate && !isUpdateReadyToInstall}
              <button
                data-nav-item
                type="button"
                class="px-4 py-2 rounded-[10px] bg-sky-500 hover:bg-sky-400 text-black text-xs font-mono font-black cursor-pointer transition-colors flex items-center gap-2"
                onclick={onStartDownloadUpdate}
              >
                <Download class="w-4 h-4 stroke-[2.5]" />
                <span>Обновить</span>
              </button>
            {:else if isUpdateReadyToInstall}
              <button
                data-nav-item
                type="button"
                class="px-5 py-2.5 rounded-[10px] bg-emerald-500 hover:bg-emerald-400 text-black text-xs font-mono font-black cursor-pointer transition-colors flex items-center gap-2"
                onclick={onApplyUpdate}
              >
                <Check class="w-4 h-4 stroke-[3]" />
                <span>Перезапустить</span>
              </button>
            {/if}
          </div>

          {#if isDownloadingUpdate && updateProgress}
            <div class="space-y-1.5 pt-1">
              <div class="flex items-center justify-between text-xs font-mono text-[#cbd5e1]">
                <span>Загрузка обновления...</span>
                <span>{updateProgress.percent.toFixed(0)}% ({((updateProgress.speedBytesPerSec || 0) / (1024 * 1024)).toFixed(1)} МБ/с)</span>
              </div>
              <div class="h-2 w-full bg-white/10 rounded-full overflow-hidden">
                <div class="h-full bg-sky-400 transition-all duration-200" style="width: {updateProgress.percent}%"></div>
              </div>
            </div>
          {/if}

          {#if updateCheckResult.releaseNotes}
            <div class="pt-2 border-t border-white/[0.06]">
              <div class="text-[11px] font-mono text-[#8e95a2] uppercase tracking-wider mb-1">Что нового:</div>
              <div class="max-h-36 overflow-y-auto text-xs font-mono text-[#94a3b8] whitespace-pre-wrap leading-relaxed">
                {updateCheckResult.releaseNotes}
              </div>
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Папка конфигурации и БД</span>
        <p class="text-xs text-[#64748b] font-mono">Файлы config.json и база данных ducke.db</p>
      </div>
      <button
        data-nav-item
        type="button"
        class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-1.5"
        onclick={() => {
          sound.playSelect();
          onOpenConfigFolder();
        }}
      >
        <FolderOpen class="w-3.5 h-3.5" />
        <span>Открыть</span>
      </button>
    </div>

    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Очистить кэш постеров</span>
        <p class="text-xs text-[#64748b] font-mono">Сбросить неверные сопоставления и перезапустить поиск</p>
      </div>
      <div class="flex items-center gap-3">
        {#if cacheClearMessage}
          <span class="text-xs font-mono text-emerald-400">{cacheClearMessage}</span>
        {/if}
        <button
          data-nav-item
          type="button"
          disabled={isClearingCache}
          class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold cursor-pointer transition-colors flex items-center gap-1.5 disabled:opacity-50"
          onclick={onClearCache}
        >
          <RefreshCw class="w-3.5 h-3.5 {isClearingCache ? 'animate-spin' : ''}" />
          <span>Очистить кэш</span>
        </button>
      </div>
    </div>

    <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
      <div>
        <span class="text-sm font-bold text-white font-mono">Ведение журнала и логов</span>
        <p class="text-xs text-[#64748b] font-mono">Записывать диагностические сообщения и активировать вкладку «Логи»</p>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Включить ведение логов"
        class="w-12 h-6 rounded-full transition-colors cursor-pointer relative focus:ring-1 focus:ring-white focus:outline-none {enableLogs ? 'bg-sky-500' : 'bg-white/10'}"
        onclick={onToggleLogs}
      >
        <span class="w-4 h-4 rounded-full bg-white transition-transform absolute top-1 {enableLogs ? 'left-7' : 'left-1'}"></span>
      </button>
    </div>

    <div class="pt-4 flex items-center gap-4">
      <button
        data-nav-item
        type="button"
        class="px-5 py-3 rounded-[12px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
        onclick={() => {
          sound.playSelect();
          onSwitchToDesktop();
        }}
      >
        <Monitor class="w-4 h-4 text-sky-400" />
        <span>Режим рабочего стола</span>
      </button>

      <button
        data-nav-item
        type="button"
        class="px-5 py-3 rounded-[12px] bg-rose-500/20 hover:bg-rose-500/30 focus:ring-1 focus:ring-rose-400 focus:outline-none text-rose-300 text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
        onclick={() => {
          sound.playBack();
          onCloseApp();
        }}
      >
        <Power class="w-4 h-4" />
        <span>Закрыть Ducke</span>
      </button>
    </div>
  </div>
</div>
