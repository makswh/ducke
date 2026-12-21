<script lang="ts">
  import {
    ArrowRight,
    Copy,
    Check
  } from 'phosphor-svelte';

  let {
    isBigPicture = false,
    onNavigateToTorrents = () => {}
  }: {
    isBigPicture?: boolean;
    onNavigateToTorrents?: () => void;
  } = $props();

  let isCopied = $state<boolean>(false);
  let copyTimeout: any = null;

  const sampleJson = `{
  "name": "Мой репозиторий игр",
  "downloads": [
    {
      "title": "Cyberpunk 2077 [v 2.13]",
      "fileSize": "68.4 GB",
      "uploadDate": "2024-03-15T12:00:00.000Z",
      "uris": [
        "magnet:?xt=urn:btih:6a7f8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a&dn=Cyberpunk+2077",
        "https://example.com/torrents/cyberpunk2077.torrent"
      ]
    },
    {
      "title": "Hollow Knight",
      "fileSize": "1.4 GB",
      "uploadDate": "2024-01-20T10:30:00.000Z",
      "uris": [
        "https://example.com/downloads/hollow_knight.zip"
      ]
    }
  ]
}`;

  function handleCopyJson() {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(sampleJson);
        isCopied = true;
        if (copyTimeout) clearTimeout(copyTimeout);
        copyTimeout = setTimeout(() => {
          isCopied = false;
        }, 2000);
      }
    } catch (e) {
      console.warn('Failed to copy to clipboard:', e);
    }
  }
</script>

<!-- SteamOS Flat Borderless Help View -->
<div class="space-y-6 pb-6 select-none font-sans">

  <!-- Header -->
  <div class="flex items-center justify-between gap-4">
    <div>
      <h2 class="{isBigPicture ? 'text-xl' : 'text-lg'} font-semibold text-white tracking-tight">
        Справка
      </h2>
      <p class="text-[12px] text-white/40 mt-0.5">
        Поддерживаемые форматы JSON (Hydra / BitTorrent / DDL)
      </p>
    </div>

    <button
      data-nav-item
      type="button"
      class="h-8 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/85 hover:text-white text-xs font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5 shrink-0"
      onclick={() => onNavigateToTorrents()}
    >
      <span>К источникам</span>
      <ArrowRight size={13} weight="bold" />
    </button>
  </div>

  <!-- 3-Step Setup -->
  <div class="grid grid-cols-1 md:grid-cols-3 gap-6 text-xs">
    <div class="space-y-1.5">
      <span class="text-[#66c0f4] font-medium block">1. Ссылка или файл</span>
      <span class="text-white/55 leading-relaxed block">
        Скопируйте URL на .json каталог или выберите локальный файл.
      </span>
    </div>

    <div class="space-y-1.5">
      <span class="text-[#66c0f4] font-medium block">2. Добавление</span>
      <span class="text-white/55 leading-relaxed block">
        Добавьте источник в разделе «Настройки → Торренты».
      </span>
    </div>

    <div class="space-y-1.5">
      <span class="text-[#66c0f4] font-medium block">3. Синхронизация</span>
      <span class="text-white/55 leading-relaxed block">
        Ducke подтянет постеры, отзывы и требования из Steam.
      </span>
    </div>
  </div>

  <!-- JSON Code Template -->
  <div class="space-y-2.5">
    <div class="flex items-center justify-between">
      <span class="text-[12px] font-medium uppercase tracking-wider text-white/50">
        Шаблон source.json
      </span>

      <button
        data-nav-item
        type="button"
        class="h-7 px-3 rounded-[6px] text-[11.5px] font-medium transition-colors duration-150 cursor-pointer flex items-center gap-1.5 {isCopied ? 'bg-emerald-500/20 text-emerald-300' : 'bg-white/[0.05] hover:bg-white/[0.10] text-white/80 hover:text-white'}"
        onclick={handleCopyJson}
      >
        {#if isCopied}
          <Check size={12} weight="bold" />
          <span>Скопировано</span>
        {:else}
          <Copy size={12} />
          <span>Копировать</span>
        {/if}
      </button>
    </div>

    <pre class="py-1 text-[11.5px] font-mono text-white/75 overflow-x-auto leading-relaxed select-text"><code>{sampleJson}</code></pre>
  </div>

  <!-- Field Descriptions -->
  <div class="space-y-2.5">
    <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
      Поля JSON
    </div>

    <div class="-mx-3 space-y-1 text-xs">
      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">name</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-white/75 text-xs flex-1">Название источника</span>
      </div>

      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">downloads</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">array</span>
        <span class="text-white/75 text-xs flex-1">Список релизов</span>
      </div>

      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">title</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-white/75 text-xs flex-1">Название игры</span>
      </div>

      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">fileSize</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-white/75 text-xs flex-1">Размер (напр. "45.2 GB")</span>
      </div>

      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">uploadDate</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">ISO 8601</span>
        <span class="text-white/75 text-xs flex-1">Дата публикации</span>
      </div>

      <div class="flex items-start justify-between px-3 py-2 rounded-[6px] hover:bg-white/[0.03] transition-colors gap-4">
        <span class="text-[#66c0f4] font-mono font-medium w-28 shrink-0">uris</span>
        <span class="text-white/35 font-mono text-[11px] w-20 shrink-0">string[]</span>
        <span class="text-white/75 text-xs flex-1">Magnet, .torrent или прямые ссылки</span>
      </div>
    </div>
  </div>

</div>