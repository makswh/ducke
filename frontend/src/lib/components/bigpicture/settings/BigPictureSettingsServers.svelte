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
  <div class="flex items-center justify-between border-b border-white/[0.06] pb-4 gap-4">
    <div>
      <h1 class="text-xl font-bold uppercase tracking-wider text-white font-mono">FTP / SFTP Серверы</h1>
      <p class="text-xs text-[#8e95a2] mt-1 font-mono">Управление удалёнными хранилищами с играми</p>
    </div>

    <div class="flex items-center gap-3">
      <button
        data-nav-item
        type="button"
        class="px-4 py-2 rounded-[10px] bg-white/10 hover:bg-white/20 focus:ring-1 focus:ring-white focus:outline-none text-white text-xs font-mono font-bold flex items-center gap-2 cursor-pointer transition-colors"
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
        type="button"
        class="px-4 py-2 rounded-[10px] bg-sky-500 hover:bg-sky-400 focus:ring-1 focus:ring-white focus:outline-none text-slate-950 text-xs font-mono font-bold flex items-center gap-1.5 cursor-pointer transition-colors"
        onclick={onAddServer}
      >
        <Plus class="w-3.5 h-3.5" />
        <span>Добавить</span>
      </button>
    </div>
  </div>

  {#if savedServers.length > 0}
    <div class="flex items-center gap-2.5 overflow-x-auto pb-2">
      {#each savedServers as srv (srv.id)}
        {@const isSelected = selectedServer?.id === srv.id}
        {@const isActive = activeServerId === srv.id}
        <button
          data-nav-item
          type="button"
          class="px-4 py-2.5 rounded-[12px] text-xs font-mono transition-all cursor-pointer flex items-center gap-2.5 flex-shrink-0 focus:ring-1 focus:ring-white focus:outline-none {isSelected
            ? 'bg-white/15 text-white font-bold'
            : 'bg-white/[0.04] text-[#8e95a2] hover:bg-white/[0.08] hover:text-white'}"
          onclick={() => onSelectServer(srv.id)}
        >
          <span>{srv.name || srv.host || 'Сервер'}</span>
          {#if isActive}
            <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  {#if selectedServer}
    <div class="p-6 rounded-[18px] bg-[#0d1017] border border-white/[0.08] space-y-5">
      <div class="flex items-center justify-between pb-3 border-b border-white/[0.06]">
        <div>
          {#if activeServerId === selectedServer.id}
            <div class="flex items-center gap-1.5 text-emerald-400 text-xs font-mono font-bold">
              <CheckCircle2 class="w-3.5 h-3.5" />
              <span>АКТИВНЫЙ СЕРВЕР</span>
            </div>
          {:else}
            <button
              data-nav-item
              type="button"
              class="px-4 py-1.5 rounded-[10px] bg-sky-500/15 text-sky-400 hover:bg-sky-500/25 focus:ring-1 focus:ring-white focus:outline-none text-xs font-mono font-bold cursor-pointer transition-colors"
              onclick={() => onMakeActive(selectedServer!)}
            >
              Сделать активным
            </button>
          {/if}
        </div>

        {#if savedServers.length > 1}
          <button
            data-nav-item
            type="button"
            class="px-3 py-1.5 rounded-[10px] text-xs font-mono text-[#8e95a2] hover:text-rose-400 hover:bg-rose-500/10 focus:ring-1 focus:ring-rose-400 focus:outline-none transition-colors cursor-pointer flex items-center gap-1.5"
            onclick={() => onDeleteServer(selectedServer!)}
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>Удалить</span>
          </button>
        {/if}
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Название</span>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.name}
          onchange={onTriggerSave}
          placeholder="Основной SFTP"
          class="w-72 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
        />
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Протокол</span>
        <div class="flex items-center gap-2">
          <button
            data-nav-item
            type="button"
            class="px-5 py-2 rounded-[10px] text-xs font-mono font-bold cursor-pointer transition-all focus:ring-1 focus:ring-white focus:outline-none {selectedServer.protocol === 'sftp' ? 'bg-sky-500 text-slate-950' : 'bg-white/10 text-[#8e95a2] hover:text-white'}"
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
            type="button"
            class="px-5 py-2 rounded-[10px] text-xs font-mono font-bold cursor-pointer transition-all focus:ring-1 focus:ring-white focus:outline-none {selectedServer.protocol === 'ftp' ? 'bg-sky-500 text-slate-950' : 'bg-white/10 text-[#8e95a2] hover:text-white'}"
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

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <div class="flex flex-col">
          <span class="text-sm font-bold text-white font-mono">Хост / IP-адрес</span>
          <span class="text-[11px] text-[#8e95a2] font-mono">Поддерживает URL (ftp://host/path)</span>
        </div>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.host}
          onchange={onTriggerSave}
          onblur={onTriggerSave}
          placeholder="192.168.1.100 или ftp.example.com"
          class="w-72 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
        />
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Порт</span>
        <input
          data-nav-item
          type="number"
          bind:value={selectedServer.port}
          onchange={onTriggerSave}
          class="w-32 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
        />
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <div class="flex flex-col">
          <span class="text-sm font-bold text-white font-mono">Анонимный вход</span>
          <span class="text-[11px] text-[#8e95a2] font-mono">Вход без пароля (для открытых FTP)</span>
        </div>
        <button
          data-nav-item
          type="button"
          class="relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors focus:ring-1 focus:ring-white focus:outline-none {isAnonymous ? 'bg-sky-500' : 'bg-white/10'}"
          onclick={onToggleAnonymous}
          aria-label="Переключить анонимный вход"
        >
          <span class="pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white transition {isAnonymous ? 'translate-x-5' : 'translate-x-0'}"></span>
        </button>
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Пользователь</span>
        {#if isAnonymous}
          <div class="flex items-center gap-2 text-xs font-mono text-[#8e95a2]">
            <span class="text-white font-bold">anonymous</span>
            <span>(гостевой доступ)</span>
          </div>
        {:else}
          <input
            data-nav-item
            type="text"
            bind:value={selectedServer.user}
            onchange={onTriggerSave}
            placeholder="Логин"
            class="w-72 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
          />
        {/if}
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Пароль</span>
        {#if isAnonymous}
          <div class="text-xs font-mono text-[#8e95a2] py-1.5">Пароль не требуется (anonymous@)</div>
        {:else}
          <div class="flex items-center gap-2">
            <button
              data-nav-item
              type="button"
              class="p-2 rounded-[8px] text-[#8e95a2] hover:text-white cursor-pointer"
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
              class="w-64 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
            />
          </div>
        {/if}
      </div>

      <div class="flex items-center justify-between py-2 border-b border-white/[0.06]">
        <span class="text-sm font-bold text-white font-mono">Удалённый каталог</span>
        <input
          data-nav-item
          type="text"
          bind:value={selectedServer.remoteDir}
          onchange={onTriggerSave}
          placeholder="/public"
          class="w-72 bg-[#07080a] border border-white/10 text-right text-white font-mono text-xs px-3.5 py-2 rounded-[10px] focus:border-sky-400 focus:outline-none"
        />
      </div>

      <div class="pt-3 flex items-center justify-between gap-4">
        <button
          data-nav-item
          type="button"
          disabled={isTestingConnection}
          class="px-5 py-2.5 rounded-[10px] bg-white/10 hover:bg-white/20 text-white text-xs font-mono font-bold cursor-pointer flex items-center gap-2.5 transition-colors disabled:opacity-50"
          onclick={onTestConnection}
        >
          {#if isTestingConnection}
            <RefreshCw class="w-4 h-4 animate-spin text-sky-400" />
            <span>Проверка подключения...</span>
          {:else}
            <Server class="w-4 h-4 text-sky-400" />
            <span>Проверить соединение</span>
          {/if}
        </button>

        {#if testResult}
          <div class="text-xs font-mono font-bold flex items-center gap-2 {testResult.success ? 'text-emerald-400' : 'text-rose-400'}">
            <span class="w-2 h-2 rounded-full {testResult.success ? 'bg-emerald-400' : 'bg-rose-400'}"></span>
            <span>{testResult.message}</span>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</div>
