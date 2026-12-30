<script lang="ts">
  import {
    Storefront,
    SquaresFour,
    Magnet,
    BookmarkSimple,
    UsersThree,
    DownloadSimple,
    Gear
  } from 'phosphor-svelte';

  let {
    activeTab = $bindable<'storefront' | 'catalog' | 'torrents' | 'collections' | 'favorites' | 'community' | 'downloads' | 'settings'>('storefront'),
    activeDownloadsCount = 0,
    communityUnreadCount = 0,
    hasFtpServers = false,
    hasTorrentSources = false,
    hasFavorites = false,
    isCatalogLoading = false,
    showAccentEdge: _showAccentEdge = true
  } = $props();
</script>

<aside
  data-nav-zone="sidebar"
  class="relative w-[48px] flex flex-col items-stretch justify-between py-0 flex-shrink-0 z-30 select-none bg-canvas border-r border-white/[0.06] theme-chrome-left"
>
  <!-- Top Primary Navigation -->
  <nav class="flex flex-col items-center gap-1 py-1.5 w-full">
    <!-- Storefront -->
    <div class="group relative w-full flex items-center justify-center">
      <button
        data-nav-item
        type="button"
        class="w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'storefront' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
        onclick={() => (activeTab = 'storefront')}
        aria-label="Витрина"
      >
        <Storefront size={19} weight={activeTab === 'storefront' ? 'fill' : 'regular'} />
      </button>
      <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
        Витрина
      </span>
    </div>

    <!-- FTP Catalog (conditional) -->
    {#if hasFtpServers}
      <div class="group relative w-full flex items-center justify-center">
        <button
          data-nav-item
          type="button"
          class="relative w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'catalog' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
          onclick={() => (activeTab = 'catalog')}
          aria-label="Каталог"
        >
          <SquaresFour size={19} weight={activeTab === 'catalog' ? 'fill' : 'regular'} class={isCatalogLoading ? 'animate-pulse' : ''} />
          {#if isCatalogLoading}
            <span class="absolute top-1.5 right-1.5 w-1.5 h-1.5 rounded-full bg-accent pointer-events-none"></span>
          {/if}
        </button>
        <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
          {isCatalogLoading ? 'Каталог (загрузка...)' : 'Каталог'}
        </span>
      </div>
    {/if}

    <!-- Torrents (conditional) -->
    {#if hasTorrentSources}
      <div class="group relative w-full flex items-center justify-center">
        <button
          data-nav-item
          type="button"
          class="w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'torrents' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
          onclick={() => (activeTab = 'torrents')}
          aria-label="Торренты"
        >
          <Magnet size={19} weight={activeTab === 'torrents' ? 'fill' : 'regular'} />
        </button>
        <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
          Торренты
        </span>
      </div>
    {/if}

    <!-- Favorites (conditional) -->
    {#if hasFavorites}
      <div class="group relative w-full flex items-center justify-center">
        <button
          data-nav-item
          type="button"
          class="w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'favorites' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
          onclick={() => (activeTab = 'favorites')}
          aria-label="Избранное"
        >
          <BookmarkSimple size={19} weight={activeTab === 'favorites' ? 'fill' : 'regular'} />
        </button>
        <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
          Избранное
        </span>
      </div>
    {/if}

    <!-- Community -->
    <div class="group relative w-full flex items-center justify-center">
      <button
        data-nav-item
        type="button"
        class="relative w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'community' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
        onclick={() => (activeTab = 'community')}
        aria-label="Сообщество"
      >
        <UsersThree size={19} weight={activeTab === 'community' ? 'fill' : 'regular'} />
        {#if communityUnreadCount > 0}
          <span class="absolute top-1.5 right-1.5 w-1.5 h-1.5 rounded-full bg-accent pointer-events-none"></span>
        {/if}
      </button>
      <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
        {communityUnreadCount > 0 ? `Сообщество (${communityUnreadCount})` : 'Сообщество'}
      </span>
    </div>

    <!-- Downloads -->
    <div class="group relative w-full flex items-center justify-center">
      <button
        data-nav-item
        type="button"
        class="relative w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'downloads' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
        onclick={() => (activeTab = 'downloads')}
        aria-label="Загрузки"
      >
        <DownloadSimple size={19} weight={activeTab === 'downloads' ? 'fill' : 'regular'} />
        {#if activeDownloadsCount > 0}
          <span class="absolute top-1.5 right-1.5 w-1.5 h-1.5 rounded-full bg-accent pointer-events-none"></span>
        {/if}
      </button>
      <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
        {activeDownloadsCount > 0 ? `Загрузки (${activeDownloadsCount})` : 'Загрузки'}
      </span>
    </div>
  </nav>

  <!-- Bottom Anchored Settings (aligned with Community 53px bottom bar) -->
  <div class="flex-shrink-0 h-[53px] w-full border-t border-white/[0.06] flex items-center justify-center">
    <div class="group relative w-full h-full flex items-center justify-center">
      <button
        data-nav-item
        type="button"
        class="w-[36px] h-[36px] squircle flex items-center justify-center transition-colors duration-150 cursor-pointer {activeTab === 'settings' ? 'bg-white/[0.12] text-white' : 'text-white/40 hover:text-white/90 hover:bg-white/[0.06]'}"
        onclick={() => (activeTab = 'settings')}
        aria-label="Настройки"
      >
        <Gear size={19} weight={activeTab === 'settings' ? 'fill' : 'regular'} />
      </button>
      <span class="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-[48px] top-1/2 -translate-y-1/2 z-50 px-2.5 py-1.5 rounded-none border border-white/[0.12] bg-panel text-[11px] uppercase tracking-wider font-medium text-white/90 whitespace-nowrap">
        Настройки
      </span>
    </div>
  </div>
</aside>
