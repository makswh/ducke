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

<!-- SteamOS Pure Flat Minimalist Help View -->
<div class="space-y-6 pb-6 select-none font-sans">

  <!-- Header -->
  <div class="flex items-center justify-between border-b border-white/[0.06] pb-3.5">
    <div>
      <h2 class="{isBigPicture ? 'text-lg' : 'text-xs'} font-bold uppercase tracking-wider text-[#cbd5e1]">
        Справка
      </h2>
      <p class="text-[11px] text-[#64748b] mt-0.5">
        Поддерживаемые форматы JSON (Hydra / BitTorrent / DDL)
      </p>
    </div>

    <button
      data-nav-item
      type="button"
      class="px-3.5 py-1.5 rounded-[6px] bg-white/10 hover:bg-white/15 text-white text-xs font-medium border border-white/10 transition-colors cursor-pointer flex items-center gap-1.5"
      onclick={() => onNavigateToTorrents()}
    >
      <span>К источникам</span>
      <ArrowRight size={13} weight="bold" />
    </button>
  </div>

  <!-- 3-Step Setup -->
  <div class="grid grid-cols-1 md:grid-cols-3 gap-4 py-3 border-b border-white/[0.06] text-xs">
    <div>
      <span class="text-sky-400 font-semibold block mb-1">1. Ссылка или файл</span>
      <span class="text-[#9ca3af] leading-relaxed">
        Скопируйте URL на .json каталог или выберите локальный файл.
      </span>
    </div>

    <div>
      <span class="text-sky-400 font-semibold block mb-1">2. Добавление</span>
      <span class="text-[#9ca3af] leading-relaxed">
        Добавьте источник в разделе «Настройки → Торренты».
      </span>
    </div>

    <div>
      <span class="text-sky-400 font-semibold block mb-1">3. Синхронизация</span>
      <span class="text-[#9ca3af] leading-relaxed">
        Ducke подтянет постеры, отзывы и требования из Steam.
      </span>
    </div>
  </div>

  <!-- JSON Code Template -->
  <div class="space-y-2 py-2 border-b border-white/[0.06]">
    <div class="flex items-center justify-between">
      <span class="text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2]">
        Шаблон source.json
      </span>

      <button
        data-nav-item
        type="button"
        class="px-2.5 py-1 rounded-[5px] text-[11px] font-medium transition-colors cursor-pointer flex items-center gap-1.5 {isCopied ? 'bg-emerald-500/20 text-emerald-300' : 'bg-white/10 hover:bg-white/15 text-white'}"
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

    <pre class="p-3.5 rounded-[8px] bg-[#0d1117] border border-white/10 text-[11px] font-mono text-[#cbd5e1] overflow-x-auto leading-relaxed select-text"><code>{sampleJson}</code></pre>
  </div>

  <!-- Field Descriptions -->
  <div class="space-y-2 pt-1">
    <div class="text-[11px] font-semibold uppercase tracking-wider text-[#8e95a2] pb-1">
      Поля JSON
    </div>

    <div class="divide-y divide-white/[0.06] text-xs">
      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">name</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Название источника</span>
      </div>

      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">downloads</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">array</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Список релизов</span>
      </div>

      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">title</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Название игры</span>
      </div>

      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">fileSize</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">string</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Размер (напр. "45.2 GB")</span>
      </div>

      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">uploadDate</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">ISO 8601</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Дата публикации</span>
      </div>

      <div class="flex items-start justify-between py-2 gap-4">
        <span class="text-sky-400 font-mono font-bold w-28 shrink-0">uris</span>
        <span class="text-[#64748b] font-mono text-[11px] w-20 shrink-0">string[]</span>
        <span class="text-[#cbd5e1] text-xs flex-1">Magnet, .torrent или прямые ссылки</span>
      </div>
    </div>
  </div>

</div>