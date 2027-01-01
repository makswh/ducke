<script lang="ts">
  import {
    Plus,
    Trash as Trash2,
    CheckCircle as CheckCircle2,
    Eye,
    EyeSlash as EyeOff,
    ArrowsClockwise as RefreshCw
  } from 'phosphor-svelte';

  let {
    localSettings = $bindable<any>(),
    selectedServer = $bindable<any>(),
    isAnonymous = false,
    showPassword = $bindable(false),
    isTestingConnection = false,
    testResult = null as { success: boolean; message: string } | null,
    onImportFile = () => {},
    onAddServer = () => {},
    onSelectServer = (_id: string) => {},
    onMakeServerActive = (_srv: any) => {},
    onDeleteServer = (_srv: any) => {},
    onToggleAnonymous = () => {},
    onTestConnection = () => {},
    onSave = () => {}
  }: {
    localSettings: any;
    selectedServer: any;
    isAnonymous?: boolean;
    showPassword?: boolean;
    isTestingConnection?: boolean;
    testResult?: { success: boolean; message: string } | null;
    onImportFile?: () => void;
    onAddServer?: () => void;
    onSelectServer?: (id: string) => void;
    onMakeServerActive?: (srv: any) => void;
    onDeleteServer?: (srv: any) => void;
    onToggleAnonymous?: () => void;
    onTestConnection?: () => void;
    onSave?: () => void;
  } = $props();
</script>

<div class="space-y-6">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h2 class="text-lg font-semibold text-white tracking-tight">Серверы FTP / SFTP</h2>

    <div class="flex items-center gap-2">
      <button
        data-nav-item
        type="button"
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
        onclick={onImportFile}
      >
        Импорт FileZilla
      </button>

      <button
        data-nav-item
        type="button"
        class="h-8 px-3.5 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
        onclick={onAddServer}
      >
        <Plus class="w-3.5 h-3.5" />
        <span>Добавить</span>
      </button>
    </div>
  </div>

  <!-- Server Selector Pills -->
  {#if localSettings.savedServers.length > 0}
    <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar pb-0.5">
      {#each localSettings.savedServers as srv (srv.id)}
        {@const isSelected = selectedServer?.id === srv.id}
        {@const isActive = localSettings.activeServer?.id === srv.id}
        <button
          data-nav-item
          type="button"
          class="h-8 px-3.5 rounded-[6px] text-xs transition-colors duration-150 cursor-pointer flex items-center gap-2 flex-shrink-0 {isSelected ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/60 hover:text-white'}"
          onclick={() => onSelectServer(srv.id)}
        >
          <span>{srv.name || srv.host || 'Сервер'}</span>
          {#if isActive}
            <span class="w-1.5 h-1.5 rounded-full bg-emerald-400" title="Активный"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  <!-- Selected Server Editor -->
  {#if selectedServer}
    <div class="space-y-5">
      <div class="flex items-center justify-between gap-3">
        <div class="flex items-center gap-2">
          {#if localSettings.activeServer?.id === selectedServer.id}
            <div class="flex items-center gap-1.5 px-2.5 py-1 rounded-[6px] bg-emerald-500/15 text-emerald-300 text-[11.5px] font-medium">
              <CheckCircle2 class="w-3.5 h-3.5" />
              <span>Активный</span>
            </div>
          {:else}
            <button
              data-nav-item
              type="button"
              class="h-7 px-3 rounded-[6px] bg-accent/15 hover:bg-accent/25 text-accent text-xs font-medium cursor-pointer transition-colors duration-150"
              onclick={() => onMakeServerActive(selectedServer)}
            >
              Сделать активным
            </button>
          {/if}
        </div>

        {#if localSettings.savedServers.length > 1}
          <button
            data-nav-item
            type="button"
            class="h-7 px-2.5 rounded-[6px] text-xs text-white/45 hover:text-rose-300 hover:bg-rose-500/15 transition-colors duration-150 cursor-pointer flex items-center gap-1.5"
            onclick={() => onDeleteServer(selectedServer)}
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>Удалить</span>
          </button>
        {/if}
      </div>

      <div class="space-y-3">
        <!-- Server Name -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Название</span>
          <input
            data-nav-item
            type="text"
            bind:value={selectedServer.name}
            onchange={onSave}
            placeholder="Основной SFTP"
            class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 text-xs focus:outline-none transition-colors duration-150"
          />
        </div>

        <!-- Protocol -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Протокол</span>
          <div class="flex items-center gap-1.5">
            <button
              data-nav-item
              type="button"
              class="h-7 px-3.5 text-xs rounded-[6px] cursor-pointer transition-colors duration-150 font-mono {selectedServer.protocol === 'sftp' ? 'bg-white text-canvas font-medium' : 'text-white/55 hover:text-white bg-white/[0.04] hover:bg-white/[0.08]'}"
              onclick={() => {
                if (selectedServer) {
                  selectedServer.protocol = 'sftp';
                  if (selectedServer.port === 21) selectedServer.port = 2022;
                  onSave();
                }
              }}
            >
              SFTP
            </button>
            <button
              data-nav-item
              type="button"
              class="h-7 px-3.5 text-xs rounded-[6px] cursor-pointer transition-colors duration-150 font-mono {selectedServer.protocol === 'ftp' ? 'bg-white text-canvas font-medium' : 'text-white/55 hover:text-white bg-white/[0.04] hover:bg-white/[0.08]'}"
              onclick={() => {
                if (selectedServer) {
                  selectedServer.protocol = 'ftp';
                  if (selectedServer.port === 2022) selectedServer.port = 21;
                  onSave();
                }
              }}
            >
              FTP
            </button>
          </div>
        </div>

        <!-- Host -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Хост / IP</span>
          <input
            data-nav-item
            type="text"
            bind:value={selectedServer.host}
            onchange={onSave}
            onblur={onSave}
            placeholder="192.168.1.100"
            class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
          />
        </div>

        <!-- Port -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Порт</span>
          <input
            data-nav-item
            type="number"
            bind:value={selectedServer.port}
            onchange={onSave}
            class="w-24 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white font-mono text-xs focus:outline-none transition-colors duration-150 tabular-nums"
          />
        </div>

        <!-- Anonymous Login Toggle -->
        <div class="flex items-center justify-between gap-4 py-1 text-xs">
          <span class="text-white/75">Анонимный вход</span>
          <button
            data-nav-item
            type="button"
            aria-label="Анонимный вход"
            class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {isAnonymous ? 'bg-accent' : 'bg-white/[0.10]'}"
            onclick={() => {
              onToggleAnonymous();
              onSave();
            }}
          >
            <span
              class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {isAnonymous ? 'left-[22px]' : 'left-[3px]'}"
            ></span>
          </button>
        </div>

        <!-- User -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Пользователь</span>
          {#if isAnonymous}
            <span class="px-2.5 py-1 rounded-[6px] bg-white/[0.04] text-white/75 font-mono text-xs">
              anonymous
            </span>
          {:else}
            <input
              data-nav-item
              type="text"
              bind:value={selectedServer.user}
              onchange={onSave}
              placeholder="Логин"
              class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
            />
          {/if}
        </div>

        <!-- Password -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Пароль</span>
          {#if isAnonymous}
            <span class="text-xs font-mono text-white/40 py-1">anonymous@</span>
          {:else}
            <div class="flex items-center gap-1.5 max-w-[60%]">
              {#if showPassword}
                <input
                  data-nav-item
                  type="text"
                  bind:value={selectedServer.password}
                  onchange={onSave}
                  placeholder="••••••••"
                  class="w-60 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                />
              {:else}
                <input
                  data-nav-item
                  type="password"
                  bind:value={selectedServer.password}
                  onchange={onSave}
                  placeholder="••••••••"
                  class="w-60 bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
                />
              {/if}
              <button
                type="button"
                class="w-7 h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-white/50 hover:text-white flex items-center justify-center cursor-pointer transition-colors duration-150 shrink-0"
                onclick={() => (showPassword = !showPassword)}
                title={showPassword ? 'Скрыть' : 'Показать'}
              >
                {#if showPassword}
                  <EyeOff class="w-3.5 h-3.5" />
                {:else}
                  <Eye class="w-3.5 h-3.5" />
                {/if}
              </button>
            </div>
          {/if}
        </div>

        <!-- Remote Dir -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <span class="text-white/75">Каталог</span>
          <input
            data-nav-item
            type="text"
            bind:value={selectedServer.remoteDir}
            onchange={onSave}
            placeholder="/public"
            class="w-72 max-w-[60%] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] px-3 py-1.5 text-right text-white placeholder:text-white/30 font-mono text-xs focus:outline-none transition-colors duration-150"
          />
        </div>
      </div>

      <!-- Connection Test -->
      <div class="pt-1 flex flex-wrap items-center justify-between gap-3">
        <button
          data-nav-item
          type="button"
          disabled={isTestingConnection}
          class="h-8 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
          onclick={onTestConnection}
        >
          {#if isTestingConnection}
            <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
            <span>Проверка...</span>
          {:else}
            <span>Проверить соединение</span>
          {/if}
        </button>

        {#if testResult}
          <span class="text-xs {testResult.success ? 'text-emerald-300' : 'text-rose-300'}">
            {testResult.message}
          </span>
        {/if}
      </div>
    </div>
  {/if}
</div>
