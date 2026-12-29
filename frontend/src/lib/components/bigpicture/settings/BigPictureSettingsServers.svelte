<script module lang="ts">
  export interface ServerConfig {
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
</script>

<script lang="ts">
  import {
    HardDrives as Server,
    Plus,
    Trash as Trash2,
    FileCode,
    ArrowsClockwise as RefreshCw,
    CheckCircle as CheckCircle2,
    Eye,
    EyeSlash as EyeOff
  } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';

  let {
    savedServers = [] as ServerConfig[],
    activeServerId = '',
    selectedServer = null as ServerConfig | null,
    isTestingConnection = false,
    testResult = null as { success: boolean; message: string } | null,
    onImportFile = (() => {}) as () => void,
    onAddServer = (() => {}) as () => void,
    onSelectServer = (() => {}) as (id: string) => void,
    onMakeActive = (() => {}) as (srv: ServerConfig) => void,
    onDeleteServer = (() => {}) as (srv: ServerConfig) => void,
    onToggleAnonymous = (() => {}) as () => void,
    onTestConnection = (() => {}) as () => void,
    onTriggerSave = (() => {}) as () => void
  }: {
    savedServers?: ServerConfig[];
    activeServerId?: string;
    selectedServer?: ServerConfig | null;
    isTestingConnection?: boolean;
    testResult?: { success: boolean; message: string } | null;
    onImportFile?: () => void;
    onAddServer?: () => void;
    onSelectServer?: (id: string) => void;
    onMakeActive?: (srv: ServerConfig) => void;
    onDeleteServer?: (srv: ServerConfig) => void;
    onToggleAnonymous?: () => void;
    onTestConnection?: () => void;
    onTriggerSave?: () => void;
  } = $props();

  let showPassword = $state<boolean>(false);

  let isAnonymous = $derived.by(() => {
    if (!selectedServer) return false;
    const u = (selectedServer.user || '').trim().toLowerCase();
    return u === 'anonymous' || u === 'guest';
  });
</script>

<div class="space-y-6">
  <div class="flex flex-wrap items-center justify-between border-b border-white/[0.06] pb-4 gap-4">
    <div>
      <h1 class="text-2xl font-bold text-white tracking-tight">FTP / SFTP серверы</h1>
      <p class="text-xs text-[#8e95a2] mt-1">Управление удалёнными хранилищами</p>
    </div>

    <div data-nav-orientation="horizontal" class="flex items-center gap-2">
      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
        onclick={() => {
          sound.playSelect();
          onImportFile();
        }}
      >
        <FileCode class="w-3.5 h-3.5" />
        <span>Импорт XML</span>
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="px-4 h-9 rounded-[4px] bg-accent hover:bg-accent-hover text-accent-fg text-xs font-semibold flex items-center gap-1.5 cursor-pointer transition-colors"
        onclick={onAddServer}
      >
        <Plus class="w-3.5 h-3.5" />
        <span>Добавить</span>
      </button>
    </div>
  </div>

  {#if savedServers.length > 0}
    <div data-nav-orientation="horizontal" class="flex items-center gap-2 overflow-x-auto no-scrollbar pb-1">
      {#each savedServers as srv (srv.id)}
        {@const isSelected = selectedServer?.id === srv.id}
        {@const isActive = activeServerId === srv.id}
        <button
          data-nav-item
          data-nav-row
          type="button"
          class="px-4 h-9 rounded-[4px] text-xs font-semibold transition-colors cursor-pointer flex items-center gap-2 flex-shrink-0 {isSelected
            ? 'bg-white/[0.14] text-white'
            : 'bg-white/[0.05] text-[#94a3b8] hover:bg-white/[0.10] hover:text-white'}"
          onclick={() => onSelectServer(srv.id)}
        >
          <span>{srv.name || srv.host || 'Сервер'}</span>
          {#if isActive}
            <span data-keep-color class="w-2 h-2 rounded-full bg-emerald-400"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  {#if selectedServer}
    <div class="divide-y divide-white/[0.06]">
      <div class="py-3 flex items-center justify-between gap-4">
        <div>
          {#if activeServerId === selectedServer.id}
            <div class="flex items-center gap-1.5 text-emerald-400 text-xs font-semibold">
              <CheckCircle2 class="w-4 h-4" />
              <span>Активный сервер</span>
            </div>
          {:else}
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="px-3.5 h-8 rounded-[4px] bg-accent/15 text-accent hover:bg-accent/25 text-xs font-semibold cursor-pointer transition-colors"
              onclick={() => onMakeActive(selectedServer!)}
            >
              Сделать активным
            </button>
          {/if}
        </div>

        {#if savedServers.length > 1}
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-3 h-8 rounded-[4px] text-xs text-[#94a3b8] hover:text-rose-400 hover:bg-rose-500/10 transition-colors cursor-pointer flex items-center gap-1.5"
            onclick={() => onDeleteServer(selectedServer!)}
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>Удалить</span>
          </button>
        {/if}
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Название</span>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.name}
          onchange={onTriggerSave}
          placeholder="Основной SFTP"
          class="w-72 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
        />
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Протокол</span>
        <div data-nav-orientation="horizontal" class="flex items-center gap-2">
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-4 h-9 rounded-[4px] text-xs font-semibold cursor-pointer transition-colors {selectedServer.protocol === 'sftp' ? 'bg-accent text-accent-fg' : 'bg-white/[0.06] text-[#cbd5e1] hover:text-white'}"
            onclick={() => {
              sound.playSelect();
              if (selectedServer) {
                selectedServer.protocol = 'sftp';
                if (selectedServer.port === 21) selectedServer.port = 2022;
                onTriggerSave();
              }
            }}
          >
            SFTP (2022)
          </button>
          <button
            data-nav-item
            data-nav-row
            type="button"
            class="px-4 h-9 rounded-[4px] text-xs font-semibold cursor-pointer transition-colors {selectedServer.protocol === 'ftp' ? 'bg-accent text-accent-fg' : 'bg-white/[0.06] text-[#cbd5e1] hover:text-white'}"
            onclick={() => {
              sound.playSelect();
              if (selectedServer) {
                selectedServer.protocol = 'ftp';
                if (selectedServer.port === 2022) selectedServer.port = 21;
                onTriggerSave();
              }
            }}
          >
            FTP (21)
          </button>
        </div>
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <div>
          <div class="text-sm font-semibold text-white">Хост / IP-адрес</div>
          <div class="text-xs text-[#8e95a2]">Поддерживает URL (ftp://host/path)</div>
        </div>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.host}
          onchange={onTriggerSave}
          onblur={onTriggerSave}
          placeholder="192.168.1.100 или ftp.example.com"
          class="w-72 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
        />
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Порт</span>
        <input
          data-nav-item
          type="number"
          bind:value={selectedServer.port}
          onchange={onTriggerSave}
          class="w-32 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
        />
      </div>

      <button
        data-nav-item
        data-nav-row
        type="button"
        class="w-full py-3.5 flex items-center justify-between gap-6 text-left cursor-pointer transition-colors"
        onclick={onToggleAnonymous}
        aria-label="Переключить анонимный вход"
      >
        <div>
          <div class="text-sm font-semibold text-white">Анонимный вход</div>
          <div data-row-muted class="text-xs text-[#8e95a2]">Вход без пароля (для открытых FTP)</div>
        </div>
        <span
          data-keep-color
          class="relative inline-flex h-6 w-11 shrink-0 rounded-full transition-colors {isAnonymous ? 'bg-accent' : 'bg-white/15'}"
        >
          <span class="pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white transition-transform mt-1 {isAnonymous ? 'translate-x-6' : 'translate-x-1'}"></span>
        </span>
      </button>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Пользователь</span>
        {#if isAnonymous}
          <span class="text-xs font-mono text-[#94a3b8]">anonymous</span>
        {:else}
          <input
            data-nav-item
            type="text"
            bind:value={selectedServer.user}
            onchange={onTriggerSave}
            placeholder="Логин"
            class="w-72 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
          />
        {/if}
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Пароль</span>
        {#if isAnonymous}
          <span class="text-xs font-mono text-[#8e95a2]">Не требуется</span>
        {:else}
          <div class="flex items-center gap-2">
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="w-9 h-9 rounded-[4px] text-[#94a3b8] hover:text-white cursor-pointer flex items-center justify-center"
              onclick={() => (showPassword = !showPassword)}
              title={showPassword ? 'Скрыть пароль' : 'Показать пароль'}
            >
              {#if showPassword}
                <EyeOff class="w-4 h-4" />
              {:else}
                <Eye class="w-4 h-4" />
              {/if}
            </button>
            <input
              data-nav-item
              type={showPassword ? 'text' : 'password'}
              bind:value={selectedServer.password}
              onchange={onTriggerSave}
              placeholder="••••••••"
              class="w-60 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
            />
          </div>
        {/if}
      </div>

      <div class="py-3.5 flex items-center justify-between gap-4">
        <span class="text-sm font-semibold text-white">Удалённый каталог</span>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.remoteDir}
          onchange={onTriggerSave}
          placeholder="/public"
          class="w-72 bg-[#11141c] border border-white/10 text-right text-white font-mono text-xs px-3 h-9 rounded-[4px] focus:border-accent focus:outline-none"
        />
      </div>

      <div class="pt-4 flex flex-wrap items-center justify-between gap-4">
        <button
          data-nav-item
          data-nav-row
          type="button"
          disabled={isTestingConnection}
          class="px-5 h-9 rounded-[4px] bg-white/[0.10] hover:bg-white/[0.16] text-white text-xs font-semibold cursor-pointer flex items-center gap-2 transition-colors disabled:opacity-50"
          onclick={onTestConnection}
        >
          {#if isTestingConnection}
            <RefreshCw class="w-4 h-4 animate-spin text-accent" />
            <span>Проверка подключения...</span>
          {:else}
            <Server class="w-4 h-4 text-accent" />
            <span>Проверить соединение</span>
          {/if}
        </button>

        {#if testResult}
          <div class="text-xs font-medium flex items-center gap-2 {testResult.success ? 'text-emerald-400' : 'text-rose-400'}">
            <span class="w-2 h-2 rounded-full {testResult.success ? 'bg-emerald-400' : 'bg-rose-400'}"></span>
            <span>{testResult.message}</span>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</div>
