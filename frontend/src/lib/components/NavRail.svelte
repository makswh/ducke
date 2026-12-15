<script lang="ts">
  import {
    Storefront,
    SquaresFour,
    Magnet,
    Compass,
    BookmarkSimple,
    DownloadSimple,
    Gear
  } from 'phosphor-svelte';

  let {
    activeTab = $bindable<'storefront' | 'catalog' | 'torrents' | 'collections' | 'favorites' | 'downloads' | 'settings'>('storefront'),
    activeDownloadsCount = 0,
    hasFtpServers = false,
    hasTorrentSources = false,
    isCatalogLoading = false
  } = $props();
</script>

<aside data-nav-zone="sidebar" class="w-[56px] flex flex-col items-center py-3 flex-shrink-0 z-30 select-none bg-[#07080a] border-r border-white/[0.06]">
  <!-- Navigation Tabs (Vertical Icons 44x44, radius 14, gap 6px) -->
  <nav class="flex flex-col items-center gap-[6px] w-full">
    <!-- Storefront Tab (Витрина) -->
    <div class="relative w-full flex items-center justify-center">
      {#if activeTab === 'storefront'}
        <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
      {/if}
      <button
        data-nav-item
        style="width: 44px; height: 44px;"
        class="relative w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'storefront' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => (activeTab = 'storefront')}
        title="Витрина"
        aria-label="Витрина"
      >
        <Storefront size={20} weight={activeTab === 'storefront' ? 'fill' : 'regular'} />
      </button>
    </div>

    <!-- Catalog Tab (only shown if FTP servers are configured) -->
    {#if hasFtpServers}
      <div class="relative w-full flex items-center justify-center">
        {#if activeTab === 'catalog'}
          <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
        {/if}
        <button
          data-nav-item
          style="width: 44px; height: 44px;"
          class="relative w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'catalog' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
          onclick={() => (activeTab = 'catalog')}
          title={isCatalogLoading ? "Каталог (загрузка...)" : "Каталог"}
          aria-label="Каталог"
        >
          <SquaresFour size={20} weight={activeTab === 'catalog' ? 'fill' : 'regular'} class={isCatalogLoading ? 'animate-pulse' : ''} />
          {#if isCatalogLoading}
            <span class="absolute top-2 right-2 w-1.5 h-1.5 rounded-full bg-sky-400"></span>
          {/if}
        </button>
      </div>
    {/if}

    <!-- Torrents Tab (Conditional) -->
    {#if hasTorrentSources}
      <div class="relative w-full flex items-center justify-center">
        {#if activeTab === 'torrents'}
          <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
        {/if}
        <button
          data-nav-item
          style="width: 44px; height: 44px;"
          class="w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'torrents' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
          onclick={() => (activeTab = 'torrents')}
          title="Торренты"
          aria-label="Торренты"
        >
          <Magnet size={20} weight={activeTab === 'torrents' ? 'fill' : 'regular'} />
        </button>
      </div>
    {/if}

    <!-- Collections Tab -->
    <div class="relative w-full flex items-center justify-center">
      {#if activeTab === 'collections'}
        <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
      {/if}
      <button
        data-nav-item
        style="width: 44px; height: 44px;"
        class="w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'collections' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => (activeTab = 'collections')}
        title="Подборки"
        aria-label="Подборки"
      >
        <Compass size={20} weight={activeTab === 'collections' ? 'fill' : 'regular'} />
      </button>
    </div>

    <!-- Favorites Tab -->
    <div class="relative w-full flex items-center justify-center">
      {#if activeTab === 'favorites'}
        <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
      {/if}
      <button
        data-nav-item
        style="width: 44px; height: 44px;"
        class="w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'favorites' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => (activeTab = 'favorites')}
        title="Избранное"
        aria-label="Избранное"
      >
        <BookmarkSimple size={20} weight={activeTab === 'favorites' ? 'fill' : 'regular'} />
      </button>
    </div>

    <!-- Downloads Tab (clean icon; live progress lives in StatusBar) -->
    <div class="relative w-full flex items-center justify-center">
      {#if activeTab === 'downloads'}
        <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
      {/if}
      <button
        data-nav-item
        style="width: 44px; height: 44px;"
        class="relative w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'downloads' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => (activeTab = 'downloads')}
        title={activeDownloadsCount > 0 ? `Загрузки (${activeDownloadsCount})` : 'Загрузки'}
        aria-label="Загрузки"
      >
        <DownloadSimple size={20} weight={activeTab === 'downloads' ? 'fill' : 'regular'} />
        {#if activeDownloadsCount > 0}
          <span class="absolute top-2 right-2 w-1.5 h-1.5 rounded-full bg-sky-400 pointer-events-none"></span>
        {/if}
      </button>
    </div>

    <!-- Settings Tab -->
    <div class="relative w-full flex items-center justify-center">
      {#if activeTab === 'settings'}
        <span class="absolute left-0 w-[2px] h-[18px] bg-sky-400 rounded-r-full"></span>
      {/if}
      <button
        data-nav-item
        style="width: 44px; height: 44px;"
        class="w-[44px] h-[44px] rounded-[14px] flex items-center justify-center transition-all duration-[160ms] cursor-pointer {activeTab === 'settings' ? 'bg-white/[0.10] text-white' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
        onclick={() => (activeTab = 'settings')}
        title="Настройки"
        aria-label="Настройки"
      >
        <Gear size={20} weight={activeTab === 'settings' ? 'fill' : 'regular'} />
      </button>
    </div>
  </nav>
</aside>
