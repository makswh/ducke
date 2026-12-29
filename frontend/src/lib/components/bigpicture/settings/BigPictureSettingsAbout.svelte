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
    <h1 class="text-2xl font-bold text-white tracking-tight">О системе</h1>
    <p class="text-xs text-[#8e95a2] mt-1">Информация о версии, обновления и обслуживание</p>
  </div>

  <div class="divide-y divide-white/[0.06]">
    <div class="py-4 flex items-center justify-between">
      <span class="text-sm font-semibold text-white">Приложение</span>
      <span class="text-sm font-mono font-semibold text-accent">{appInfo.name}</span>
    </div>

    <div class="py-4 space-y-3">
      <div class="flex items-center justify-between gap-4">
        <div>
          <div class="text-sm font-semibold text-white">Версия</div>
          <div class="text-xs font-mono text-[#8e95a2]">v{appInfo.version}</div>
        </div>
        <button
          data-nav-item
          data-nav-row
          type="button"
          disabled={isCheckingUpdate || isDownloadingUpdate || isApplyingUpdate}
          class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2 disabled:opacity-50"
          onclick={onCheckUpdates}
        >
          <RefreshCw class="w-3.5 h-3.5 {isCheckingUpdate ? 'animate-spin' : ''}" />
          <span>{isCheckingUpdate ? 'Проверка...' : 'Проверить обновления'}</span>
        </button>
      </div>

      {#if updateCheckMessage}
        <div class="p-3 rounded-[4px] bg-white/[0.04] text-xs text-[#cbd5e1] flex items-center justify-between">
          <span>{updateCheckMessage}</span>
          <button type="button" onclick={() => (updateCheckMessage = null)} class="text-[#8e95a2] hover:text-white p-1 cursor-pointer">
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      {/if}

      {#if updateErrorMessage}
        <div class="p-3 rounded-[4px] bg-rose-500/10 text-xs text-rose-300 flex items-center justify-between">
          <span>{updateErrorMessage}</span>
          <button type="button" onclick={() => (updateErrorMessage = null)} class="text-rose-400 hover:text-white p-1 cursor-pointer">
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      {/if}

      {#if updateCheckResult?.assetMissing}
        <div class="p-3 rounded-[4px] bg-white/[0.04] border border-white/10 text-xs text-[#cbd5e1] flex items-center justify-between gap-3">
          <span>
            Релиз v{String(updateCheckResult.latestVersion || '').replace(/^v/i, '')} опубликован, но сборка для этой ОС ещё не загружена.
          </span>
          {#if updateCheckResult.releaseUrl}
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="px-3 h-8 rounded-[4px] bg-white/[0.10] hover:bg-white/[0.16] text-white text-xs font-semibold cursor-pointer transition-colors shrink-0"
              onclick={() => onOpenReleaseUrl(updateCheckResult.releaseUrl)}
            >
              Открыть релиз
            </button>
          {/if}
        </div>
      {/if}

      {#if updateCheckResult?.hasUpdate && updateCheckResult?.downloadUrl}
        <div class="p-4 rounded-[4px] bg-[#11141c] border border-accent/30 space-y-3">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-2">
              <span class="text-accent text-xs font-semibold">
                Доступна версия {updateCheckResult.latestVersion}
              </span>
              {#if updateCheckResult.assetSize}
                <span class="text-xs font-mono text-[#8e95a2]">
                  ({(updateCheckResult.assetSize / (1024 * 1024)).toFixed(1)} МБ)
                </span>
              {/if}
            </div>

            {#if isApplyingUpdate}
              <div class="flex items-center gap-2 text-xs text-white">
                <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
                <span>Установка и перезапуск...</span>
              </div>
            {:else if !isDownloadingUpdate && !isUpdateReadyToInstall}
              <button
                data-nav-item
                data-nav-row
                type="button"
                class="px-4 h-9 rounded-[4px] bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2"
                onclick={onStartDownloadUpdate}
              >
                <Download class="w-4 h-4" />
                <span>Обновить</span>
              </button>
            {:else if isUpdateReadyToInstall}
              <button
                data-nav-item
                data-nav-row
                type="button"
                class="px-4 h-9 rounded-[4px] bg-emerald-500 hover:bg-emerald-400 text-[#07080a] text-xs font-semibold cursor-pointer transition-colors flex items-center gap-2"
                onclick={onApplyUpdate}
              >
                <Check class="w-4 h-4" />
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
              <div class="h-1.5 w-full bg-white/10 rounded-full overflow-hidden">
                <div class="h-full bg-accent transition-all duration-200" style="width: {updateProgress.percent}%"></div>
              </div>
            </div>
          {/if}

          {#if updateCheckResult.releaseNotes}
            <div class="pt-2 border-t border-white/[0.06]">
              <div class="text-[11px] font-semibold text-[#8e95a2] uppercase tracking-wider mb-1">Что нового</div>
              <div class="max-h-36 overflow-y-auto text-xs text-[#cbd5e1] whitespace-pre-wrap leading-relaxed">
                {updateCheckResult.releaseNotes}
              </div>
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Проверять обновления при запуске"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={onToggleAutoCheckUpdates}
    >
      <div>
        <div class="text-sm font-semibold text-white">Проверять обновления при запуске</div>
        <div data-row-muted class="text-xs text-[#8e95a2]">Автоматически искать новые версии при открытии Ducke</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {autoCheckUpdates ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {autoCheckUpdates ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <div class="py-4 flex items-center justify-between gap-4">
      <div>
        <div class="text-sm font-semibold text-white">Папка конфигурации и БД</div>
        <div class="text-xs text-[#8e95a2]">Файлы config.json и база данных ducke.db</div>
      </div>
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-1.5"
        onclick={() => {
          sound.playSelect();
          onOpenConfigFolder();
        }}
      >
        <FolderOpen class="w-3.5 h-3.5" />
        <span>Открыть</span>
      </button>
    </div>

    <div class="py-4 flex items-center justify-between gap-4">
      <div>
        <div class="text-sm font-semibold text-white">Очистить кэш постеров</div>
        <div class="text-xs text-[#8e95a2]">Сбросить неверные сопоставления и перезапустить поиск</div>
      </div>
      <div class="flex items-center gap-3">
        {#if cacheClearMessage}
          <span class="text-xs text-emerald-400">{cacheClearMessage}</span>
        {/if}
        <button
          data-nav-item
          data-nav-row
          type="button"
          disabled={isClearingCache}
          class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-1.5 disabled:opacity-50"
          onclick={onClearCache}
        >
          <RefreshCw class="w-3.5 h-3.5 {isClearingCache ? 'animate-spin' : ''}" />
          <span>Очистить</span>
        </button>
      </div>
    </div>

    <button
      data-nav-item
      data-nav-row
      type="button"
      aria-label="Включить ведение логов"
      class="w-full py-4 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
      onclick={onToggleLogs}
    >
      <div>
        <div class="text-sm font-semibold text-white">Ведение журнала</div>
        <div data-row-muted class="text-xs text-[#8e95a2]">Записывать диагностические сообщения и показать вкладку «Логи»</div>
      </div>
      <span
        data-keep-color
        class="w-11 h-6 rounded-full relative transition-colors shrink-0 {enableLogs ? 'bg-accent' : 'bg-white/15'}"
      >
        <span class="w-4 h-4 rounded-full bg-white absolute top-1 transition-transform {enableLogs ? 'left-6' : 'left-1'}"></span>
      </span>
    </button>

    <div data-nav-orientation="horizontal" class="pt-5 flex flex-wrap items-center gap-3">
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-5 h-10 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
        onclick={() => {
          sound.playSelect();
          onSwitchToDesktop();
        }}
      >
        <Monitor class="w-4 h-4 text-accent" />
        <span>Режим рабочего стола</span>
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-5 h-10 rounded-[4px] bg-rose-500/15 hover:bg-rose-500/25 text-rose-300 text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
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
