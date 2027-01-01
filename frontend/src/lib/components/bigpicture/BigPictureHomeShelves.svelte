<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Play,
    DownloadSimple,
    Star,
    FolderOpen,
    SquaresFour,
    GameController,
    HardDrive,
    Users,
    X
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { communityStore } from '../../stores/community.svelte';
  import {
    buildCatalogIndex,
    enrichFavoriteEntity,
    mergeCatalogPools
  } from '../../utils/catalogLookup';
  import { getGameAddedTime } from '../../utils/dateUtils';
  import {
    getInitials,
    getHeroBackdropUrl,
    getVerticalCoverUrl,
    handlePortraitCoverError,
    formatReleaseYear,
    formatSteamRatingText,
    sanitizeMediaUrl
  } from '../../utils/mediaUtils';
  import { emitUIEvent } from '../../utils/uiBus';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { formatBytesRu } from '../../utils/downloadFormatters';
  import { GetFavorites, SetFavoriteStatus, RemoveFromFavorites, LaunchGameByGameID, OpenGameFolder, QueryCatalogPage, LookupCatalogGames } from '../../../../bindings/gamevault/app';
  import { catalogStore } from '../../stores/catalog.svelte';
  import { GetDownloadHistory } from '../../../../bindings/gamevault/downloadsapi';
  import { EventsOn } from '../../wails/runtime';

  type LowerTab = 'new' | 'favorites' | 'community' | 'downloads';

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    activeDownloads = [] as any[],
    downloadHistory: propDownloadHistory = [] as any[],
    hasFtpServers = false,
    hasTorrentSources = false,
    downloadPath = 'C:\\Ducke',
    onSelectGame = (_game: any) => {},
    onStartDownload = (_gameId: number, _targetPath: string) => {},
    onGoToCatalog = () => {},
    onGoToTorrents = () => {},
    onGoToFavorites = () => {},
    onGoToDownloads = () => {},
    onGoToCommunity = () => {}
  }: {
    games?: any[];
    torrentGames?: any[];
    activeDownloads?: any[];
    downloadHistory?: any[];
    hasFtpServers?: boolean;
    hasTorrentSources?: boolean;
    downloadPath?: string;
    onSelectGame?: (game: any) => void;
    onStartDownload?: (gameId: number, targetPath: string) => void;
    onGoToCatalog?: () => void;
    onGoToTorrents?: () => void;
    onGoToFavorites?: () => void;
    onGoToDownloads?: () => void;
    onGoToCommunity?: () => void;
  } = $props();

  let favorites = $state<any[]>([]);
  let localDownloadHistory = $state<any[]>([]);
  let downloadHistory = $derived(
    propDownloadHistory && propDownloadHistory.length > 0 ? propDownloadHistory : localDownloadHistory
  );

  let focusedGame = $state<any | null>(null);
  let activeLowerTab = $state<LowerTab>('new');
  let brokenCovers = $state<Record<string, boolean>>({});
  let isActionSheetOpen = $state<boolean>(false);
  let isMounted = true;

  let serverNewest = $state.raw<any[]>([]);
  let serverLookups = $state.raw<any[]>([]);
  let newestSeq = 0;
  let lookupSeq = 0;
  let lastLookupSig = '';
  const useServerHome = typeof QueryCatalogPage === 'function' && typeof LookupCatalogGames === 'function';

  let catalogIndex = $derived.by(() => {
    if (useServerHome) return buildCatalogIndex(serverLookups, serverNewest);
    return buildCatalogIndex(games, torrentGames);
  });
  let unifiedPool = $derived.by(() => {
    if (useServerHome) return serverNewest;
    return mergeCatalogPools(games, torrentGames);
  });

  $effect(() => {
    if (!useServerHome) return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const seq = ++newestSeq;
    QueryCatalogPage({
      scope: 'all',
      query: '',
      source: 'all',
      genre: 'all',
      tags: [],
      rating: 'all',
      size: 'all',
      year: 'all',
      controllerOnly: false,
      collectionsOnly: false,
      sort: 'added_desc',
      offset: 0,
      limit: 24
    })
      .then((res) => {
        if (seq !== newestSeq || !isMounted) return;
        serverNewest = Array.isArray(res?.items) ? res.items : [];
      })
      .catch(() => {});
  });

  $effect(() => {
    if (!useServerHome) return;
    const _ver = catalogStore.catalogVersion;
    void _ver;
    const ids = new Set<number>();
    for (const f of favorites || []) {
      const id = Number(f?.gameId || f?.game?.id || f?.id || 0);
      if (id > 0) ids.add(id);
    }
    for (const r of downloadHistory || []) {
      if (r && r.status === 'completed' && Number(r.gameId) > 0) {
        ids.add(Number(r.gameId));
      }
    }
    const idList = Array.from(ids).slice(0, 60);
    const sig = `${_ver}|${idList.join(',')}`;
    if (sig === lastLookupSig) return;
    lastLookupSig = sig;
    if (idList.length === 0) {
      serverLookups = [];
      return;
    }
    const seq = ++lookupSeq;
    LookupCatalogGames({ gameIds: idList, steamAppIds: [], titles: [] })
      .then((res) => {
        if (seq !== lookupSeq || !isMounted) return;
        serverLookups = Array.isArray(res) ? res : [];
      })
      .catch(() => {});
  });

  let installedGameIds = $derived.by(() => {
    const map = new Map<number, string>();
    for (const r of downloadHistory || []) {
      if (r && r.status === 'completed' && r.gameId > 0 && r.localPath) {
        map.set(r.gameId, r.localPath);
      }
    }
    return map;
  });

  let favoriteIds = $derived.by(() => {
    const set = new Set<number>();
    for (const f of favorites || []) {
      const id = Number(f?.gameId || f?.game?.id || f?.id || 0);
      if (id > 0) set.add(id);
    }
    return set;
  });

  let enrichedFavorites = $derived.by(() =>
    (favorites || []).map((f) => enrichFavoriteEntity(f, catalogIndex)).slice(0, 20)
  );

  let recentGames = $derived.by(() => {
    const out: any[] = [];
    const seen = new Set<number>();
    const push = (g: any) => {
      if (!g) return;
      const id = Number(g.id || 0);
      if (id > 0 && seen.has(id)) return;
      if (id > 0) seen.add(id);
      out.push(g);
    };

    const completed = [...(downloadHistory || [])]
      .filter((r) => r && r.status === 'completed' && r.gameId > 0)
      .sort((a, b) => (b.updatedAt || b.createdAt || 0) - (a.updatedAt || a.createdAt || 0));
    for (const rec of completed) {
      const g = catalogIndex.byId.get(rec.gameId);
      if (g) push(g);
    }
    for (const f of enrichedFavorites) {
      push(f);
    }
    if (out.length < 10) {
      const newest = [...unifiedPool].sort((a, b) => getGameAddedTime(b) - getGameAddedTime(a));
      for (const g of newest) {
        push(g);
        if (out.length >= 12) break;
      }
    }
    return out.slice(0, 12);
  });

  let newestCatalog = $derived.by(() =>
    [...unifiedPool].sort((a, b) => getGameAddedTime(b) - getGameAddedTime(a)).slice(0, 18)
  );

  let communityShares = $derived.by(() => {
    const list = communityStore.allShares.length > 0 ? communityStore.allShares : communityStore.roomShares;
    return list.slice(0, 12);
  });

  let activeGameDownloads = $derived(
    (activeDownloads || []).filter(
      (d) => d && d.status !== 'completed' && d.status !== 'cancelled'
    )
  );

  let heroGame = $derived(focusedGame || recentGames[0] || newestCatalog[0] || null);
  let heroTitle = $derived(heroGame ? getDisplayTitle(heroGame) || heroGame.rawName || 'Игра' : '');
  let heroBackdrop = $derived(heroGame ? getHeroBackdropUrl(heroGame) : '');
  let heroYear = $derived(heroGame ? formatReleaseYear(heroGame.releaseDate) : '');
  let heroRating = $derived(
    heroGame && heroGame.reviewPercent > 0 ? formatSteamRatingText(heroGame.reviewPercent) : ''
  );
  let heroInstalledPath = $derived(heroGame ? installedGameIds.get(Number(heroGame.id || 0)) || '' : '');
  let heroIsFavorite = $derived(heroGame ? favoriteIds.has(Number(heroGame.id || 0)) : false);

  let lowerTabs = $derived.by<{ id: LowerTab; label: string }[]>(() => {
    const tabs: { id: LowerTab; label: string }[] = [{ id: 'new', label: 'Новинки' }];
    if (enrichedFavorites.length > 0) tabs.push({ id: 'favorites', label: 'Избранное' });
    if (communityShares.length > 0) tabs.push({ id: 'community', label: 'Сообщество' });
    if (activeGameDownloads.length > 0) tabs.push({ id: 'downloads', label: `Загрузки (${activeGameDownloads.length})` });
    return tabs;
  });

  async function loadData() {
    try {
      const [favRes, histRes] = await Promise.all([
        GetFavorites().catch(() => []),
        GetDownloadHistory().catch(() => [])
      ]);
      if (isMounted) {
        favorites = Array.isArray(favRes) ? favRes : [];
        localDownloadHistory = Array.isArray(histRes) ? histRes : [];
      }
    } catch {
      // ignore
    }
  }

  function coverForWide(g: any): string {
    return sanitizeMediaUrl(g?.headerImage || g?.backgroundImage || getVerticalCoverUrl(g));
  }

  function coverForPortrait(g: any): string {
    return sanitizeMediaUrl(getVerticalCoverUrl(g) || g?.headerImage);
  }

  function shareCover(s: any): string {
    if (s?.customCoverHash && communityStore.mediaCache[s.customCoverHash]) {
      return communityStore.mediaCache[s.customCoverHash];
    }
    if (s?.steamHeaderUrl) return s.steamHeaderUrl;
    if (s?.steamAppId > 0) return `https://cdn.akamai.steamstatic.com/steam/apps/${s.steamAppId}/header.jpg`;
    return '';
  }

  function goToLibrary() {
    if (hasFtpServers) onGoToCatalog();
    else if (hasTorrentSources) onGoToTorrents();
    else onGoToFavorites();
  }

  async function toggleFavorite(game: any) {
    const id = Number(game?.id || 0);
    if (!id) return;
    sound.playSelect();
    try {
      if (favoriteIds.has(id)) await RemoveFromFavorites(id);
      else await SetFavoriteStatus(id, 'planned');
      await loadData();
    } catch {
      // ignore
    }
  }

  function openActionSheet() {
    if (!heroGame) return;
    isActionSheetOpen = true;
    emitUIEvent('app:modal-opened');
  }

  function closeActionSheet() {
    isActionSheetOpen = false;
    emitUIEvent('app:modal-closed');
  }

  async function handlePrimaryAction(game: any) {
    const id = Number(game?.id || 0);
    if (!id) {
      onSelectGame(game);
      return;
    }
    const localPath = installedGameIds.get(id);
    if (localPath) {
      try {
        await LaunchGameByGameID(id);
      } catch {
        onSelectGame(game);
      }
    } else {
      onStartDownload(id, downloadPath);
    }
  }

  onMount(() => {
    isMounted = true;
    void loadData();
    void communityStore.init().then(() => {
      if (communityStore.rooms.length > 0 && !communityStore.activeRoomId) {
        void communityStore.selectRoom(communityStore.rooms[0].roomId);
      }
    });

    const unsubFav = EventsOn('favorites:updated', () => {
      if (isMounted) void loadData();
    });

    const onBtnX = (e: CustomEvent) => {
      if (gamepad.isModalActive() || !heroGame) return;
      openActionSheet();
      e.preventDefault();
    };
    const onBtnY = (e: CustomEvent) => {
      if (gamepad.isModalActive() || !heroGame) return;
      void toggleFavorite(heroGame);
      e.preventDefault();
    };
    const onModalClose = (e: Event) => {
      if (!isActionSheetOpen) return;
      closeActionSheet();
      e.preventDefault();
    };
    const onSubtabPrev = (e: Event) => {
      if (gamepad.isModalActive() || lowerTabs.length <= 1) return;
      const idx = lowerTabs.findIndex((t) => t.id === activeLowerTab);
      const next = lowerTabs[(Math.max(0, idx) - 1 + lowerTabs.length) % lowerTabs.length];
      if (next) {
        sound.playTab();
        activeLowerTab = next.id;
      }
      e.preventDefault();
    };
    const onSubtabNext = (e: Event) => {
      if (gamepad.isModalActive() || lowerTabs.length <= 1) return;
      const idx = lowerTabs.findIndex((t) => t.id === activeLowerTab);
      const next = lowerTabs[(Math.max(0, idx) + 1) % lowerTabs.length];
      if (next) {
        sound.playTab();
        activeLowerTab = next.id;
      }
      e.preventDefault();
    };

    window.addEventListener('app:btn-x', onBtnX as EventListener);
    window.addEventListener('app:btn-y', onBtnY as EventListener);
    window.addEventListener('app:modal-close', onModalClose);
    window.addEventListener('app:subtab-prev', onSubtabPrev);
    window.addEventListener('app:subtab-next', onSubtabNext);
    setTimeout(() => gamepad.retryFocusZone('grid'), 80);

    return () => {
      isMounted = false;
      if (typeof unsubFav === 'function') unsubFav();
      window.removeEventListener('app:btn-x', onBtnX as EventListener);
      window.removeEventListener('app:btn-y', onBtnY as EventListener);
      window.removeEventListener('app:modal-close', onModalClose);
      window.removeEventListener('app:subtab-prev', onSubtabPrev);
      window.removeEventListener('app:subtab-next', onSubtabNext);
    };
  });

  onDestroy(() => {
    isMounted = false;
  });
</script>

<div
  data-nav-zone="grid"
  class="flex-1 h-full overflow-y-auto overflow-x-hidden relative bg-[#07080a] text-white select-none"
>
  <!-- Full-Bleed Ambient Hero Backdrop (starts behind floating header) -->
  {#if heroBackdrop && !brokenCovers[heroBackdrop]}
    <div class="absolute top-0 inset-x-0 h-[56vh] min-h-[380px] overflow-hidden pointer-events-none z-0">
      <img
        src={heroBackdrop}
        alt=""
        referrerpolicy="no-referrer"
        class="w-full h-full object-cover object-top opacity-50 transition-opacity duration-300"
        onerror={() => (brokenCovers[heroBackdrop] = true)}
      />
      <div class="absolute inset-0 bg-gradient-to-b from-[#07080a]/25 via-[#07080a]/60 to-[#07080a]"></div>
    </div>
  {/if}

  <div class="relative z-10 pt-24 sm:pt-28 pb-16 px-6 sm:px-10 space-y-10">
    <!-- Iconic SteamOS 3 Recent Games Carousel -->
    <section class="space-y-3">
      <h2 class="text-[11px] font-semibold uppercase tracking-[0.14em] text-[#cbd5e1]">
        Недавние игры
      </h2>

      <div
        data-nav-orientation="horizontal"
        class="flex items-end gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar"
      >
        {#each recentGames as g, i (`recent-${g.id || i}`)}
          {@const isWide = i === 0}
          {@const img = isWide ? coverForWide(g) : coverForPortrait(g)}
          {@const key = String(g?.id || g?.rawName || i)}
          {@const title = getDisplayTitle(g) || g.rawName || 'Игра'}
          <button
            data-nav-item
            data-nav-card
            type="button"
            onfocus={() => (focusedGame = g)}
            onmouseenter={() => (focusedGame = g)}
            onclick={() => {
              sound.playSelect();
              onSelectGame(g);
            }}
            class="shrink-0 rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] cursor-pointer transition-transform duration-150 focus:outline-none {isWide
              ? 'w-[416px] sm:w-[464px] h-[216px] sm:h-[228px]'
              : 'w-[144px] sm:w-[152px] h-[216px] sm:h-[228px]'}"
          >
            {#if img && !brokenCovers[key] && !brokenCovers[img]}
              <img
                src={img}
                alt={title}
                loading={i < 6 ? 'eager' : 'lazy'}
                decoding="async"
                referrerpolicy="no-referrer"
                class="w-full h-full object-cover"
                onerror={(e) => {
                  if (isWide) {
                    brokenCovers[key] = true;
                    brokenCovers[img] = true;
                  } else {
                    handlePortraitCoverError(e, g, (k) => {
                      brokenCovers[k] = true;
                      brokenCovers[key] = true;
                      brokenCovers[img] = true;
                    });
                  }
                }}
              />
            {:else}
              <div class="w-full h-full flex flex-col items-center justify-center p-3 text-center gap-2 bg-[#11141c]">
                <GameController size={22} class="text-white/20" />
                <span class="text-xl font-bold text-white/75 tracking-tight select-none">{getInitials(title)}</span>
                <span class="text-xs font-semibold text-white/85 line-clamp-2">{title}</span>
              </div>
            {/if}
          </button>
        {/each}

        <!-- Final SteamOS "Go to Library" Tile -->
        <button
          data-nav-item
          data-nav-card
          type="button"
          onclick={() => {
            sound.playSelect();
            goToLibrary();
          }}
          class="shrink-0 w-[144px] sm:w-[152px] h-[216px] sm:h-[228px] rounded-none bg-[#11141c] border border-white/[0.08] flex flex-col items-center justify-center gap-2.5 text-center px-3 cursor-pointer transition-transform duration-150 focus:outline-none"
        >
          <SquaresFour size={26} class="text-white/80" />
          <span class="text-xs font-semibold text-white leading-tight">Перейти в библиотеку</span>
          <span class="text-[11px] font-mono text-[#8e95a2] tabular-nums">{unifiedPool.length}</span>
        </button>
      </div>

      <!-- Focused Game Caption Bar BELOW Carousel (exact SteamOS 3 placement) -->
      {#if heroGame}
        <div class="pt-1 flex flex-wrap items-baseline gap-x-4 gap-y-1 min-h-[28px]">
          <h1 class="text-lg font-bold text-white tracking-tight truncate max-w-xl">
            {heroTitle}
          </h1>
          <div class="flex items-center gap-2 text-xs text-[#94a3b8]">
            {#if heroInstalledPath}
              <span class="text-white font-medium">Установлено</span>
            {/if}
            {#if heroInstalledPath && (heroYear || heroRating || heroGame.sizeDisplay)}
              <span class="text-white/25">·</span>
            {/if}
            {#if heroYear}
              <span class="font-mono tabular-nums">{heroYear}</span>
            {/if}
            {#if heroYear && (heroRating || heroGame.sizeDisplay)}
              <span class="text-white/25">·</span>
            {/if}
            {#if heroRating}
              <span>{heroRating}</span>
            {/if}
            {#if heroRating && heroGame.sizeDisplay}
              <span class="text-white/25">·</span>
            {/if}
            {#if heroGame.sizeDisplay}
              <span class="font-mono tabular-nums">{heroGame.sizeDisplay}</span>
            {/if}
          </div>
        </div>
      {/if}
    </section>

    <!-- Lower SteamOS 3 Tabbed Section -->
    <section class="space-y-4">
      <div
        data-nav-orientation="horizontal"
        class="h-11 flex items-stretch gap-5 border-b border-white/[0.06]"
      >
        <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
          {getGlyphLabel('lb', inputStore.activeInputKind)}
        </span>
        {#each lowerTabs as tab (tab.id)}
          <button
            data-nav-item
            type="button"
            onclick={() => {
              sound.playTab();
              activeLowerTab = tab.id;
            }}
            class="relative h-full text-[11px] font-semibold uppercase tracking-[0.12em] transition-colors cursor-pointer whitespace-nowrap {activeLowerTab === tab.id
              ? 'text-white'
              : 'text-[#8e95a2] hover:text-white'}"
          >
            <span>{tab.label}</span>
            {#if activeLowerTab === tab.id}
              <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
            {/if}
          </button>
        {/each}
        <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
          {getGlyphLabel('rb', inputStore.activeInputKind)}
        </span>
      </div>

      {#if activeLowerTab === 'new'}
        <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
          {#each newestCatalog as g, i (`new-${g.id || i}`)}
            {@const img = coverForPortrait(g)}
            {@const key = String(g?.id || g?.rawName || i)}
            {@const title = getDisplayTitle(g) || g.rawName || 'Игра'}
            <button
              data-nav-item
              data-nav-card
              type="button"
              onfocus={() => (focusedGame = g)}
              onmouseenter={() => (focusedGame = g)}
              onclick={() => {
                sound.playSelect();
                onSelectGame(g);
              }}
              class="group shrink-0 w-[144px] sm:w-[152px] h-[216px] sm:h-[228px] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] relative cursor-pointer transition-transform duration-150 focus:outline-none"
            >
              {#if img && !brokenCovers[key] && !brokenCovers[img]}
                <img
                  src={img}
                  alt={title}
                  loading="lazy"
                  decoding="async"
                  referrerpolicy="no-referrer"
                  class="w-full h-full object-cover"
                  onerror={(e) =>
                    handlePortraitCoverError(e, g, (k) => {
                      brokenCovers[k] = true;
                      brokenCovers[key] = true;
                      brokenCovers[img] = true;
                    })}
                />
              {:else}
                <div class="w-full h-full flex flex-col items-center justify-center p-3 text-center gap-1.5 bg-[#11141c]">
                  <span class="text-xl font-bold text-white/75 tracking-tight select-none">{getInitials(title)}</span>
                  <span class="text-xs font-semibold text-white/85 line-clamp-3">{title}</span>
                </div>
              {/if}
            </button>
          {/each}
        </div>
      {:else if activeLowerTab === 'favorites'}
        {#if enrichedFavorites.length === 0}
          <div class="py-10 text-sm text-[#8e95a2]">В избранном пока нет игр. Нажмите «{getGlyphLabel('action_y', inputStore.activeInputKind)}» на любой карточке, чтобы добавить.</div>
        {:else}
        <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
          {#each enrichedFavorites as g, i (`fav-${g.id || i}`)}
            {@const img = coverForPortrait(g)}
            {@const key = String(g?.id || g?.rawName || i)}
            {@const title = getDisplayTitle(g) || g.rawName || 'Игра'}
            <button
              data-nav-item
              data-nav-card
              type="button"
              onfocus={() => (focusedGame = g)}
              onmouseenter={() => (focusedGame = g)}
              onclick={() => {
                sound.playSelect();
                onSelectGame(g);
              }}
              class="shrink-0 w-[144px] sm:w-[152px] h-[216px] sm:h-[228px] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] cursor-pointer transition-transform duration-150 focus:outline-none"
            >
              {#if img && !brokenCovers[key] && !brokenCovers[img]}
                <img
                  src={img}
                  alt={title}
                  loading="lazy"
                  decoding="async"
                  referrerpolicy="no-referrer"
                  class="w-full h-full object-cover"
                  onerror={(e) =>
                    handlePortraitCoverError(e, g, (k) => {
                      brokenCovers[k] = true;
                      brokenCovers[key] = true;
                      brokenCovers[img] = true;
                    })}
                />
              {:else}
                <div class="w-full h-full flex flex-col items-center justify-center p-3 text-center gap-1.5 bg-[#11141c]">
                  <span class="text-xl font-bold text-white/75 tracking-tight select-none">{getInitials(title)}</span>
                  <span class="text-xs font-semibold text-white/85 line-clamp-3">{title}</span>
                </div>
              {/if}
            </button>
          {/each}
        </div>
        {/if}
      {:else if activeLowerTab === 'community'}
        {#if communityShares.length === 0}
          <div class="py-10 text-sm text-[#8e95a2]">В активной комнате сообщества пока нет раздач.</div>
        {:else}
        <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
          {#each communityShares as share (share.shareId)}
            {@const img = shareCover(share)}
            <button
              data-nav-item
              data-nav-card
              type="button"
              onclick={() => {
                sound.playSelect();
                onGoToCommunity();
              }}
              class="shrink-0 w-[260px] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] text-left cursor-pointer transition-transform duration-150 focus:outline-none"
            >
              <div class="aspect-[16/9] w-full bg-[#0d1117] flex items-center justify-center overflow-hidden">
                {#if img && !brokenCovers[img]}
                  <img src={img} alt={share.title} loading="lazy" class="w-full h-full object-cover" onerror={() => (brokenCovers[img] = true)} />
                {:else}
                  <HardDrive size={26} class="text-white/20" />
                {/if}
              </div>
              <div class="p-2.5 space-y-0.5">
                <div class="text-xs font-semibold text-white truncate">{share.title}</div>
                <div class="flex items-center justify-between text-[11px] font-mono text-[#8e95a2] tabular-nums">
                  <span>{formatBytesRu(share.totalBytes)}</span>
                  <span class="flex items-center gap-1"><Users size={12} /> {share.onlineSeeders}</span>
                </div>
              </div>
            </button>
          {/each}
        </div>
        {/if}
      {:else}
        {#if activeGameDownloads.length === 0}
          <div class="py-10 text-sm text-[#8e95a2]">Активных загрузок сейчас нет.</div>
        {:else}
        <div data-nav-orientation="horizontal" class="flex gap-4 overflow-x-auto py-4 px-3 -mx-3 no-scrollbar">
          {#each activeGameDownloads as dl (dl.downloadId)}
            {@const pct = Math.max(0, Math.min(100, dl.progressPercent || 0))}
            <button
              data-nav-item
              data-nav-card
              type="button"
              onclick={() => {
                sound.playSelect();
                onGoToDownloads();
              }}
              class="shrink-0 w-[280px] p-3.5 rounded-none bg-[#11141c] border border-white/[0.06] text-left cursor-pointer space-y-2 focus:outline-none"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-semibold text-white truncate">{dl.gameTitle}</span>
                <span class="text-[11px] font-mono text-accent tabular-nums shrink-0">{pct.toFixed(0)}%</span>
              </div>
              <div class="h-[3px] w-full rounded-none bg-white/[0.08] overflow-hidden">
                <div class="h-full bg-accent transition-all duration-200" style="width: {pct}%"></div>
              </div>
              <div class="text-[11px] font-mono text-[#8e95a2] truncate tabular-nums">
                {formatBytesRu(dl.downloadedBytes)} / {formatBytesRu(dl.totalBytes)}
              </div>
            </button>
          {/each}
        </div>
        {/if}
      {/if}
    </section>
  </div>
</div>

<!-- Flat SteamOS Quick Action Sheet -->
{#if isActionSheetOpen && heroGame}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-6 select-none"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeActionSheet();
    }}
  >
    <div
      data-nav-orientation="vertical"
      class="w-full max-w-sm rounded-none bg-[#0d1117] border border-white/10 py-0 bp-modal-panel"
    >
      <div class="flex items-center justify-between px-5 py-3.5 border-b border-white/[0.06]">
        <span class="text-sm font-semibold text-white truncate">{heroTitle}</span>
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={closeActionSheet}
          class="w-8 h-8 rounded-none text-[#8e95a2] hover:text-white flex items-center justify-center cursor-pointer"
        >
          <X size={16} />
        </button>
      </div>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          closeActionSheet();
          onSelectGame(heroGame);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        <GameController size={17} class="text-[#94a3b8]" />
        <span>Открыть страницу</span>
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          const g = heroGame;
          closeActionSheet();
          void handlePrimaryAction(g);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        {#if heroInstalledPath}
          <Play size={17} weight="fill" class="text-accent" />
          <span>Играть</span>
        {:else}
          <DownloadSimple size={17} class="text-accent" />
          <span>Установить</span>
        {/if}
      </button>

      <button
        data-nav-item
        data-nav-row
        type="button"
        onclick={() => {
          const g = heroGame;
          closeActionSheet();
          void toggleFavorite(g);
        }}
        class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
      >
        <Star size={17} weight={heroIsFavorite ? 'fill' : 'regular'} class={heroIsFavorite ? 'text-accent' : 'text-[#94a3b8]'} />
        <span>{heroIsFavorite ? 'Убрать из избранного' : 'В избранное'}</span>
      </button>

      {#if heroInstalledPath}
        <button
          data-nav-item
          data-nav-row
          type="button"
          onclick={() => {
            const id = Number(heroGame?.id || 0);
            closeActionSheet();
            if (id > 0) void OpenGameFolder(id);
          }}
          class="w-full h-11 px-5 text-white text-sm font-medium flex items-center gap-3 cursor-pointer"
        >
          <FolderOpen size={17} class="text-[#94a3b8]" />
          <span>Открыть папку</span>
        </button>
      {/if}
    </div>
  </div>
{/if}
