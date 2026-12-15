<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Play,
    DownloadSimple as Download,
    Folder,
    GameController as Gamepad2,
    Image as ImageIcon,
    SpeakerHigh as Volume2,
    Info,
    Star,
    DotsThree as MoreHorizontal,
    ArrowsClockwise as RefreshCw
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { bpPreferences } from '../../stores/bpPreferences.svelte';
  import BigPictureOptionWheel, { type WheelOption } from './BigPictureOptionWheel.svelte';
  import BigPictureMediaPlayer from './shared/BigPictureMediaPlayer.svelte';
  import BigPictureLightbox from './shared/BigPictureLightbox.svelte';
  import { cleanCanonicalKey } from '../../utils/gameDeduplication';
  import {
    buildCatalogIndex,
    enrichFavoriteEntity,
    mergeCatalogPools
  } from '../../utils/catalogLookup';
  import {
    getInitials,
    getHeroBackdropUrl,
    getSteamLogoUrl,
    getVerticalCoverUrl,
    formatReleaseYear,
    formatSteamRatingText,
    getRatingColor,
    sanitizeMediaUrl
  } from '../../utils/mediaUtils';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import {
    GetFavorites,
    SetFavoriteStatus,
    RemoveFromFavorites,
    GetDownloadHistory,
    LaunchGameByGameID,
    OpenGameFolder,
    GetGameDetails,
    GetGameMovies,
    EnrichGameNow
  } from '../../../../wailsjs/go/main/App';
  import { EventsOn } from '../../../../wailsjs/runtime/runtime';
  import type { SteamMovie } from '../../types/game';

  type HomeFilter = 'all' | 'installed' | 'favorites' | 'catalog' | 'torrents';

  let {
    games = [] as any[],
    torrentGames = [] as any[],
    activeDownloads = [] as any[],
    downloadHistory: propDownloadHistory = [] as any[],
    hasFtpServers = false,
    hasTorrentSources = false,
    downloadPath = 'C:\\Ducke',
    onSelectGame = (() => {}) as (game: any) => void,
    onStartDownload = (() => {}) as (gameId: number, targetPath: string) => void,
    onGoToCatalog = (() => {}) as () => void,
    onGoToTorrents = (() => {}) as () => void,
    onGoToFavorites = (() => {}) as () => void,
    onGoToDownloads = (() => {}) as () => void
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
  } = $props();

  let favorites = $state<any[]>([]);
  let localDownloadHistory = $state<any[]>([]);
  let downloadHistory = $derived(
    propDownloadHistory && propDownloadHistory.length > 0 ? propDownloadHistory : localDownloadHistory
  );

  let selectedFilter = $state<HomeFilter>('all');
  let focusedIndex = $state<number>(0);
  let isMounted = true;

  const WINDOW_BEFORE = 8;
  const WINDOW_AFTER = 20;
  const CARD_STEP_PX = 152;

  let mediaPlayerRef: any = $state(null);
  let isTheaterMode = $state<boolean>(false);
  let hasFocusedMedia = $state<boolean>(false);
  let lightboxIndex = $state<number>(-1);
  let isActionMenuOpen = $state<boolean>(false);

  let logoFailedMap = $state<Record<number, boolean>>({});
  let brokenCovers = $state<Record<string, boolean>>({});
  let stripContainerEl: HTMLDivElement | null = $state(null);
  let cardRefs = $state<Record<number, HTMLButtonElement | null>>({});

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
    } catch (e) {
      console.error('Failed to load home shelves data:', e);
    }
  }

  let catalogIndex = $derived.by(() => buildCatalogIndex(games, torrentGames));

  let normalizedFavorites = $derived.by<any[]>(() => {
    if (!Array.isArray(favorites) || favorites.length === 0) return [];
    return favorites.filter(Boolean).map((item) => ({
      ...enrichFavoriteEntity(item, catalogIndex),
      isFavorite: true
    }));
  });

  let installedData = $derived.by(() => {
    const ids = new Set<number>();
    const titles = new Set<string>();
    for (const h of downloadHistory || []) {
      if (h && (h.status === 'completed' || h.isInstalled)) {
        if (h.gameId) ids.add(Number(h.gameId));
        if (h.steamAppId) ids.add(Number(h.steamAppId));
        if (h.gameTitle) titles.add(h.gameTitle.toLowerCase().trim());
      }
    }
    return { ids, titles };
  });

  let activeDownloadingMap = $derived.by(() => {
    const map = new Map<number, any>();
    for (const d of activeDownloads || []) {
      if (d && (d.status === 'downloading' || d.status === 'queued') && d.gameId) {
        map.set(Number(d.gameId), d);
      }
    }
    return map;
  });

  let favoriteData = $derived.by(() => {
    const ids = new Set<number>();
    const titles = new Set<string>();
    const add = (g: any) => {
      if (!g) return;
      if (g.id) ids.add(Number(g.id));
      if (g.gameId) ids.add(Number(g.gameId));
      if (g.steamAppId) ids.add(Number(g.steamAppId));
      if (g.cleanTitle) titles.add(g.cleanTitle.toLowerCase().trim());
      if (g.steamTitle && !/^Steam App \d+$/i.test(g.steamTitle)) titles.add(g.steamTitle.toLowerCase().trim());
    };
    for (const f of normalizedFavorites) {
      add(f);
      if (Array.isArray(f.variants)) f.variants.forEach(add);
    }
    for (const raw of favorites || []) {
      add(raw);
      add(raw?.game);
    }
    return { ids, titles };
  });

  function checkMatchesSet(g: any, setObj: { ids: Set<number>; titles: Set<string> }, includeDownloading = false): boolean {
    if (!g) return false;
    const gId = Number(g.id);
    if (setObj.ids.has(gId) || (g.steamAppId && setObj.ids.has(Number(g.steamAppId)))) return true;
    if (includeDownloading && activeDownloadingMap.has(gId)) return true;
    if (g.cleanTitle && setObj.titles.has(g.cleanTitle.toLowerCase().trim())) return true;
    if (Array.isArray(g.variants)) {
      for (const v of g.variants) {
        const vId = Number(v.id);
        if (setObj.ids.has(vId) || (v.steamAppId && setObj.ids.has(Number(v.steamAppId)))) return true;
        if (includeDownloading && activeDownloadingMap.has(vId)) return true;
        if (v.cleanTitle && setObj.titles.has(v.cleanTitle.toLowerCase().trim())) return true;
      }
    }
    return false;
  }

  let checkGameInstalled = (g: any) => checkMatchesSet(g, installedData, true);
  let checkGameFavorite = (g: any) => checkMatchesSet(g, favoriteData, false);

  function getCanonicalKey(g: any): string {
    if (!g) return '';
    if (g.steamAppId && Number(g.steamAppId) > 0) return `appid:${g.steamAppId}`;
    const key = g.canonicalKey || cleanCanonicalKey(g.cleanTitle || g.rawName || g.steamTitle || '');
    return key ? `title:${key}` : `id:${g.id}`;
  }

  let catalogPool = $derived.by(() => mergeCatalogPools(games, torrentGames));

  let baseAllGames = $derived.by(() => {
    if (normalizedFavorites.length === 0) return catalogPool;
    const existingKeys = new Set<string>();
    for (const g of catalogPool) {
      const k = getCanonicalKey(g);
      if (k) existingKeys.add(k);
    }
    const extraFavs = normalizedFavorites.filter((f) => {
      const k = getCanonicalKey(f);
      if (!k || existingKeys.has(k)) return false;
      existingKeys.add(k);
      return true;
    });
    return extraFavs.length > 0 ? [...extraFavs, ...catalogPool] : catalogPool;
  });

  function dedupeByKey(list: any[]): any[] {
    const out: any[] = [];
    const seen = new Set<string>();
    for (const g of list) {
      const k = getCanonicalKey(g);
      if (k && !seen.has(k)) {
        seen.add(k);
        out.push(g);
      }
    }
    return out;
  }

  let filteredGames = $derived.by(() => {
    const all = baseAllGames;

    if (selectedFilter === 'installed') {
      const direct = dedupeByKey(all.filter(checkGameInstalled));
      if (direct.length > 0) return direct;
      const seenKeys = new Set<string>();
      const histList: any[] = [];
      for (const h of downloadHistory || []) {
        if (h && (h.status === 'completed' || h.isInstalled)) {
          const gId = Number(h.gameId || 0);
          const sId = Number(h.steamAppId || 0);
          const titleKey = cleanCanonicalKey(h.gameTitle || '');
          const key = sId ? `appid:${sId}` : titleKey ? `title:${titleKey}` : `id:${gId}`;
          if (key && !seenKeys.has(key)) {
            seenKeys.add(key);
            const found = all.find(
              (g) => (gId && Number(g.id) === gId) || (sId && Number(g.steamAppId) === sId) || (titleKey && cleanCanonicalKey(g.cleanTitle) === titleKey)
            );
            histList.push(
              found || {
                id: gId || Date.now(),
                cleanTitle: h.gameTitle || 'Установленная игра',
                rawName: h.gameTitle || '',
                isInstalled: true,
                sourceType: 'installed'
              }
            );
          }
        }
      }
      return histList;
    }

    if (selectedFilter === 'favorites') {
      const inPool = dedupeByKey(all.filter(checkGameFavorite));
      return inPool.length > 0 ? inPool : dedupeByKey(normalizedFavorites);
    }

    if (selectedFilter === 'catalog') {
      return dedupeByKey((games || []).filter((g) => g && g.sourceType !== 'torrent'));
    }

    if (selectedFilter === 'torrents') {
      const raw = (torrentGames || []).length > 0 ? torrentGames : all.filter((g) => g && g.sourceType === 'torrent');
      return dedupeByKey(raw);
    }

    // Default 'all': installed first, then favorites, then rest
    const seenKeys = new Set<string>();
    const installedList: any[] = [];
    const favoritesList: any[] = [];
    const othersList: any[] = [];

    for (const g of all) {
      const k = getCanonicalKey(g);
      if (k && !seenKeys.has(k) && checkGameInstalled(g)) {
        seenKeys.add(k);
        installedList.push(g);
      }
    }
    for (const g of all) {
      const k = getCanonicalKey(g);
      if (k && !seenKeys.has(k) && checkGameFavorite(g)) {
        seenKeys.add(k);
        favoritesList.push(g);
      }
    }
    for (const g of all) {
      const k = getCanonicalKey(g);
      if (k && !seenKeys.has(k)) {
        seenKeys.add(k);
        othersList.push(g);
      }
    }
    return [...installedList, ...favoritesList, ...othersList];
  });

  let installedCount = $derived(dedupeByKey(baseAllGames.filter(checkGameInstalled)).length);
  let favoriteCount = $derived(dedupeByKey(baseAllGames.filter(checkGameFavorite)).length);

  let windowStart = $derived(Math.max(0, focusedIndex - WINDOW_BEFORE));
  let windowEnd = $derived(Math.min(filteredGames.length, focusedIndex + WINDOW_AFTER + 1));
  let visibleWindow = $derived(filteredGames.slice(windowStart, windowEnd));
  let spacerLeftWidth = $derived(windowStart * CARD_STEP_PX);
  let spacerRightWidth = $derived((filteredGames.length - windowEnd) * CARD_STEP_PX);

  $effect(() => {
    if (focusedIndex >= filteredGames.length) {
      focusedIndex = Math.max(0, filteredGames.length - 1);
    }
  });

  // Details & priority enrichment
  let focusedGame = $derived(filteredGames[focusedIndex] || null);
  let enrichedOverrides = $state<Record<number, any>>({});
  let effectiveFocusedGame = $derived.by(() => {
    if (!focusedGame) return null;
    const ov = enrichedOverrides[focusedGame.id];
    return ov ? { ...focusedGame, ...ov } : focusedGame;
  });

  let displayTitle = $derived(getDisplayTitle(effectiveFocusedGame) || effectiveFocusedGame?.rawName || '');
  let enrichingGameIds = new Set<number>();
  let isEnrichingCurrentGame = $state<boolean>(false);

  const detailsCache = new Map<number, { movies: SteamMovie[]; screenshots: string[] }>();
  let currentDetails = $state<{ movies: SteamMovie[]; screenshots: string[] } | null>(null);
  let detailsSeq = 0;
  let detailsTimer: ReturnType<typeof setTimeout> | null = null;

  function triggerEnrichmentIfNeeded(g: any, curId: number, seq: number) {
    const hasRich = !!(
      (g.screenshots && g.screenshots.length > 0) ||
      (g.movies && g.movies.length > 0) ||
      g.shortDescription ||
      g.detailedDescription ||
      (g.genres && g.genres.length > 0)
    );
    if (hasRich) {
      isEnrichingCurrentGame = false;
      return;
    }
    if (enrichingGameIds.has(curId)) {
      isEnrichingCurrentGame = true;
      return;
    }
    enrichingGameIds.add(curId);
    isEnrichingCurrentGame = true;

    EnrichGameNow(curId)
      .then((enriched: any) => {
        enrichingGameIds.delete(curId);
        if (!isMounted || seq !== detailsSeq) return;
        isEnrichingCurrentGame = false;
        if (enriched) {
          enrichedOverrides[curId] = enriched;
          const entry = {
            movies: enriched.movies?.length ? enriched.movies : currentDetails?.movies || [],
            screenshots: enriched.screenshots?.length ? enriched.screenshots : currentDetails?.screenshots || []
          };
          detailsCache.set(curId, entry);
          currentDetails = entry;
        }
      })
      .catch(() => {
        enrichingGameIds.delete(curId);
        if (!isMounted || seq !== detailsSeq) isEnrichingCurrentGame = false;
      });
  }

  $effect(() => {
    const curGame = focusedGame;
    if (detailsTimer) clearTimeout(detailsTimer);

    if (!curGame) {
      currentDetails = null;
      isEnrichingCurrentGame = false;
      return;
    }

    const curId = curGame.id;
    if (detailsCache.has(curId)) {
      const cached = detailsCache.get(curId)!;
      currentDetails = cached;
      triggerEnrichmentIfNeeded({ ...curGame, ...(enrichedOverrides[curId] || {}), ...cached }, curId, detailsSeq);
      return;
    }

    detailsTimer = setTimeout(() => {
      const seq = ++detailsSeq;
      GetGameDetails(curId)
        .then(async (details: any) => {
          if (!isMounted || seq !== detailsSeq) return;
          let movies: SteamMovie[] = (details && details.movies) || [];
          const screenshots: string[] = (details && details.screenshots) || [];
          if (details) enrichedOverrides[curId] = { ...curGame, ...details };

          if ((!movies || movies.length === 0) && curGame.steamAppId > 0) {
            try {
              const fresh = await GetGameMovies(curGame.steamAppId);
              if (fresh && fresh.length > 0) movies = fresh;
            } catch {}
          }
          if (!isMounted || seq !== detailsSeq) return;

          const entry = { movies: movies || [], screenshots: screenshots || [] };
          detailsCache.set(curId, entry);
          currentDetails = entry;
          triggerEnrichmentIfNeeded({ ...curGame, ...(details || {}), ...entry }, curId, seq);
        })
        .catch(() => {
          if (isMounted && seq === detailsSeq) triggerEnrichmentIfNeeded(curGame, curId, seq);
        });
    }, 140);

    return () => {
      if (detailsTimer) clearTimeout(detailsTimer);
    };
  });

  let movieList = $derived.by<SteamMovie[]>(() => {
    const movies = currentDetails?.movies?.length ? currentDetails.movies : effectiveFocusedGame?.movies || [];
    return Array.isArray(movies) ? movies.filter((m: any) => m && (m.mp4 || m.webm || m.hls)) : [];
  });

  let gameScreenshots = $derived.by<string[]>(() => {
    const sc = currentDetails?.screenshots?.length ? currentDetails.screenshots : effectiveFocusedGame?.screenshots || [];
    return Array.isArray(sc) ? sc.filter((s: any) => typeof s === 'string' && s.trim() !== '').slice(0, 8) : [];
  });

  let currentBackdropUrl = $derived(
    getHeroBackdropUrl(effectiveFocusedGame, { brokenMap: brokenCovers })
  );

  let isFocusedInstalled = $derived(effectiveFocusedGame ? checkGameInstalled(effectiveFocusedGame) : false);
  let focusedDownload = $derived(effectiveFocusedGame ? activeDownloadingMap.get(Number(effectiveFocusedGame.id)) : null);
  let isFocusedFavorite = $derived(effectiveFocusedGame ? checkGameFavorite(effectiveFocusedGame) : false);

  function scrollToCard(index: number) {
    requestAnimationFrame(() => {
      cardRefs[index]?.scrollIntoView({ behavior: 'auto', block: 'nearest', inline: 'center' });
    });
  }

  function moveFocus(delta: number) {
    if (filteredGames.length === 0) return;
    if (isActionMenuOpen) isActionMenuOpen = false;
    sound.playMove();
    const next = Math.max(0, Math.min(filteredGames.length - 1, focusedIndex + delta));
    if (next !== focusedIndex) {
      focusedIndex = next;
      scrollToCard(next);
    }
  }

  function setFocus(index: number) {
    if (index >= 0 && index < filteredGames.length) {
      if (focusedIndex !== index) {
        sound.playMove();
        focusedIndex = index;
      }
      scrollToCard(index);
    }
  }

  function switchFilter(filter: HomeFilter) {
    if (selectedFilter === filter) return;
    if (isActionMenuOpen) isActionMenuOpen = false;
    sound.playTab();
    selectedFilter = filter;
    focusedIndex = 0;
    if (stripContainerEl) stripContainerEl.scrollLeft = 0;
    scrollToCard(0);
  }

  async function handlePrimaryAction() {
    if (!effectiveFocusedGame) return;
    sound.playSelect();
    if (isFocusedInstalled) {
      await LaunchGameByGameID(effectiveFocusedGame.id);
    } else if (focusedDownload) {
      onGoToDownloads();
    } else {
      onSelectGame(effectiveFocusedGame);
    }
  }

  async function handleSecondaryAction() {
    if (!effectiveFocusedGame) return;
    sound.playSelect();
    if (isFocusedInstalled) {
      await OpenGameFolder(effectiveFocusedGame.id);
    } else {
      onStartDownload(effectiveFocusedGame.id, downloadPath);
    }
  }

  async function handleToggleFavorite() {
    if (!effectiveFocusedGame) return;
    sound.playFocus();
    const isFav = checkGameFavorite(effectiveFocusedGame);
    const targetId = Number(effectiveFocusedGame.id);
    if (isFav) {
      await RemoveFromFavorites(targetId);
      favorites = (favorites || []).filter((f: any) => {
        const fId = Number(f.gameId || f.id || f.game?.id);
        const fTitle = (f.cleanTitle || f.game?.cleanTitle || '').toLowerCase().trim();
        const curTitle = (displayTitle || '').toLowerCase().trim();
        return fId !== targetId && (fTitle === '' || curTitle === '' || fTitle !== curTitle);
      });
    } else {
      await SetFavoriteStatus(targetId, 'planned');
      favorites = [...(favorites || []), { gameId: targetId, status: 'planned', game: effectiveFocusedGame }];
    }
  }

  function toggleActionMenu() {
    isActionMenuOpen = !isActionMenuOpen;
  }

  function closeActionMenu() {
    if (!isActionMenuOpen) return;
    isActionMenuOpen = false;
    setTimeout(() => {
      const targetBtn = (document.querySelector('button[title*="Дополнительные действия"]') || cardRefs[focusedIndex]) as HTMLElement | null;
      if (targetBtn) gamepad.setFocus(targetBtn);
    }, 40);
  }

  let wheelItems = $derived.by<WheelOption[]>(() => {
    if (!effectiveFocusedGame) return [];
    const list: WheelOption[] = [
      {
        id: 'game-page',
        label: 'Страница игры',
        icon: Info,
        onSelect: () => {
          closeActionMenu();
          onSelectGame(effectiveFocusedGame);
        }
      },
      isFocusedInstalled
        ? {
            id: 'open-folder',
            label: 'Открыть папку с игрой',
            icon: Folder,
            onSelect: () => {
              closeActionMenu();
              handleSecondaryAction();
            }
          }
        : {
            id: 'download',
            label: 'Скачать игру',
            icon: Download,
            onSelect: () => {
              closeActionMenu();
              handleSecondaryAction();
            }
          },
      {
        id: 'favorite',
        label: isFocusedFavorite ? 'Удалить из избранного' : 'Добавить в избранное',
        icon: Star,
        danger: isFocusedFavorite,
        onSelect: () => {
          closeActionMenu();
          handleToggleFavorite();
        }
      }
    ];

    if (movieList.length > 0) {
      list.push({
        id: 'trailer',
        label: 'Смотреть трейлер',
        icon: Volume2,
        onSelect: () => {
          closeActionMenu();
          mediaPlayerRef?.enterTheater(0);
        }
      });
    }

    if (gameScreenshots.length > 0) {
      list.push({
        id: 'screenshots',
        label: 'Скриншоты игры',
        icon: ImageIcon,
        onSelect: () => {
          closeActionMenu();
          lightboxIndex = 0;
        }
      });
    }

    return list;
  });

  onMount(() => {
    loadData();

    const unsubFav = EventsOn('favorites:updated', () => {
      if (isMounted) loadData();
    });

    const unsubEnriched = EventsOn('game:enriched', (enrichedGame: any) => {
      if (!enrichedGame || !isMounted || !enrichedGame.id) return;
      enrichedOverrides[enrichedGame.id] = enrichedGame;
      const cur = focusedGame;
      if (cur && (cur.id === enrichedGame.id || (cur.steamAppId && cur.steamAppId === enrichedGame.steamAppId))) {
        if (enrichedGame.movies || enrichedGame.screenshots) {
          const entry = {
            movies: enrichedGame.movies?.length ? enrichedGame.movies : currentDetails?.movies || [],
            screenshots: enrichedGame.screenshots?.length ? enrichedGame.screenshots : currentDetails?.screenshots || []
          };
          detailsCache.set(cur.id, entry);
          currentDetails = entry;
        }
      }
    });

    const handleKeyDown = (e: KeyboardEvent) => {
      if (gamepad.isModalActive() && !isTheaterMode && lightboxIndex < 0 && !isActionMenuOpen) return;

      if (lightboxIndex >= 0) {
        if (e.key === 'Escape' || e.key === 'Backspace') {
          lightboxIndex = -1;
          e.preventDefault();
        }
        return;
      }

      if (isActionMenuOpen) {
        if (e.key === 'Escape' || e.key === 'Backspace' || e.code === 'KeyB') {
          closeActionMenu();
          e.preventDefault();
        }
        return;
      }

      if (isTheaterMode) {
        if (e.key === 'ArrowDown' || e.key === 'Escape' || e.key === 'Backspace') {
          mediaPlayerRef?.exitTheater();
          e.preventDefault();
        } else if (e.key === ' ' || e.key === 'Enter') {
          mediaPlayerRef?.togglePlayPause();
          e.preventDefault();
        } else if (e.key === 'm' || e.key === 'M') {
          mediaPlayerRef?.toggleMute();
          e.preventDefault();
        } else if (e.key === 'ArrowRight') {
          mediaPlayerRef?.nextMedia();
          e.preventDefault();
        } else if (e.key === 'ArrowLeft') {
          mediaPlayerRef?.prevMedia();
          e.preventDefault();
        }
        return;
      }

      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;

      if (e.key === 'x' || e.key === 'X' || e.key === 'ContextMenu' || e.key === 'o' || e.key === 'O') {
        toggleActionMenu();
        e.preventDefault();
      } else if (e.key === 'ArrowLeft') {
        moveFocus(-1);
        e.preventDefault();
      } else if (e.key === 'ArrowRight') {
        moveFocus(1);
        e.preventDefault();
      } else if (e.key === 'ArrowUp' && hasFocusedMedia) {
        mediaPlayerRef?.enterTheater(0);
        e.preventDefault();
      }
    };

    const handleGamepadDir = (e: CustomEvent) => {
      const dir = e.detail?.dir;
      if (!dir) return;

      if (isActionMenuOpen) {
        e.preventDefault();
        return;
      }

      if (isTheaterMode) {
        if (dir === 'DOWN') mediaPlayerRef?.exitTheater();
        else if (dir === 'RIGHT') mediaPlayerRef?.nextMedia();
        else if (dir === 'LEFT') mediaPlayerRef?.prevMedia();
        e.preventDefault();
        return;
      }

      if (lightboxIndex >= 0 || gamepad.isModalActive()) return;

      const focusedEl = document.querySelector('.gamepad-focused') as HTMLElement | null;
      if (focusedEl && stripContainerEl && stripContainerEl.contains(focusedEl)) {
        if (dir === 'LEFT') {
          moveFocus(-1);
          setTimeout(() => cardRefs[focusedIndex] && gamepad.setFocus(cardRefs[focusedIndex]), 15);
          e.preventDefault();
        } else if (dir === 'RIGHT') {
          moveFocus(1);
          setTimeout(() => cardRefs[focusedIndex] && gamepad.setFocus(cardRefs[focusedIndex]), 15);
          e.preventDefault();
        } else if (dir === 'UP' && hasFocusedMedia) {
          mediaPlayerRef?.enterTheater(0);
          e.preventDefault();
        }
      }
    };

    const handleBtnX = (e: CustomEvent) => {
      if (gamepad.isModalActive() && !isTheaterMode && !isActionMenuOpen) return;
      if (isTheaterMode) {
        mediaPlayerRef?.toggleMute();
        e.preventDefault();
      } else if (isActionMenuOpen) {
        closeActionMenu();
        e.preventDefault();
      } else {
        toggleActionMenu();
        e.preventDefault();
      }
    };

    const handleBtnY = (e: CustomEvent) => {
      if (isTheaterMode || isActionMenuOpen || lightboxIndex >= 0 || gamepad.isModalActive()) return;
      handleToggleFavorite();
      e.preventDefault();
    };

    const handleGoBack = (e: CustomEvent) => {
      if (isActionMenuOpen) {
        closeActionMenu();
        e.preventDefault();
        e.stopImmediatePropagation();
      } else if (lightboxIndex >= 0) {
        lightboxIndex = -1;
        e.preventDefault();
        e.stopImmediatePropagation();
      } else if (isTheaterMode) {
        mediaPlayerRef?.exitTheater();
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:btn-x', handleBtnX as EventListener);
    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:go-back', handleGoBack as EventListener, true);

    return () => {
      isMounted = false;
      if (detailsTimer) clearTimeout(detailsTimer);
      if (typeof unsubFav === 'function') unsubFav();
      if (typeof unsubEnriched === 'function') unsubEnriched();
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:btn-x', handleBtnX as EventListener);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:go-back', handleGoBack as EventListener, true);
    };
  });
</script>

<div class="w-full h-full flex flex-col relative overflow-hidden bg-[#07080a] select-none text-white">
  <!-- Shared Ambient & Theater Media Engine -->
  <BigPictureMediaPlayer
    bind:this={mediaPlayerRef}
    gameKey={focusedGame?.id || 0}
    backdropUrl={currentBackdropUrl}
    movies={movieList}
    screenshots={gameScreenshots}
    ambientEnabled={bpPreferences.ambientTrailersEnabled}
    pauseBackground={isActionMenuOpen || lightboxIndex >= 0}
    bind:isTheaterMode
    onHasMediaChange={(has) => (hasFocusedMedia = has)}
  />

  <!-- Upper Hero Stage -->
  <div
    data-nav-zone="detail"
    class="relative z-10 flex-1 min-h-0 flex flex-col justify-end px-8 sm:px-12 lg:px-16 pt-6 pb-6 overflow-hidden transition-all duration-500 ease-out {isTheaterMode ? 'opacity-0 pointer-events-none -translate-y-4' : 'opacity-100 translate-y-0'}"
  >
    {#if effectiveFocusedGame}
      <div class="w-full flex flex-col justify-end space-y-4 max-w-2xl">
        {#if isEnrichingCurrentGame}
          <div class="inline-flex items-center gap-2 text-sky-400 text-xs font-medium w-fit">
            <RefreshCw class="w-3.5 h-3.5 animate-spin flex-shrink-0" />
            <span>Поиск метаданных...</span>
          </div>
        {/if}

        <div class="min-h-[90px] sm:min-h-[120px] flex items-end">
          {#if effectiveFocusedGame.steamAppId && !logoFailedMap[effectiveFocusedGame.steamAppId]}
            <img
              src={getSteamLogoUrl(effectiveFocusedGame.steamAppId)}
              alt={displayTitle}
              class="max-h-24 sm:max-h-32 md:max-h-36 max-w-[320px] sm:max-w-lg object-contain object-left-bottom filter drop-shadow-[0_12px_24px_rgba(0,0,0,0.8)]"
              onerror={() => {
                logoFailedMap[effectiveFocusedGame.steamAppId] = true;
              }}
            />
          {:else}
            <h1 class="text-3xl sm:text-4xl md:text-5xl font-black text-white tracking-tight leading-none line-clamp-2">
              {displayTitle}
            </h1>
          {/if}
        </div>

        <!-- Clean Flat Meta Line -->
        <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs sm:text-sm font-medium text-[#8e95a2]">
          {#if effectiveFocusedGame.genres && Array.isArray(effectiveFocusedGame.genres) && effectiveFocusedGame.genres.length > 0}
            <span class="text-white/90">{effectiveFocusedGame.genres.slice(0, 3).join(', ')}</span>
          {/if}

          {#if formatSteamRatingText(effectiveFocusedGame)}
            {#if effectiveFocusedGame.genres?.length}
              <span class="text-white/20 select-none">•</span>
            {/if}
            <span class="font-semibold {getRatingColor(effectiveFocusedGame)}">{formatSteamRatingText(effectiveFocusedGame)}</span>
          {/if}

          {#if formatReleaseYear(effectiveFocusedGame.releaseDate)}
            <span class="text-white/20 select-none">•</span>
            <span>{formatReleaseYear(effectiveFocusedGame.releaseDate)}</span>
          {/if}

          {#if effectiveFocusedGame.sizeDisplay}
            <span class="text-white/20 select-none">•</span>
            <span class="font-mono text-[#cbd5e1]">{effectiveFocusedGame.sizeDisplay}</span>
          {/if}

          {#if isFocusedFavorite}
            <span class="text-white/20 select-none">•</span>
            <span class="inline-flex items-center gap-1 text-amber-400">
              <Star class="w-3.5 h-3.5 fill-amber-400" />
              <span>В избранном</span>
            </span>
          {/if}
        </div>

        <!-- Actions -->
        <div class="flex items-center gap-3 pt-2">
          <button
            data-nav-item
            type="button"
            class="px-7 py-3 rounded-[14px] bg-white text-black font-bold text-sm flex items-center gap-3 hover:bg-slate-100 transition-all cursor-pointer shadow-xl active:scale-95 focus:ring-2 focus:ring-white focus:outline-none"
            onclick={handlePrimaryAction}
          >
            {#if isFocusedInstalled}
              <Play class="w-4 h-4 fill-black text-black" />
              <span>Играть</span>
            {:else if focusedDownload}
              <Download class="w-4 h-4 stroke-[2.5]" />
              <span>В загрузки</span>
            {:else}
              <Info class="w-4 h-4 fill-black text-black" />
              <span>Страница игры</span>
            {/if}
            <span class="w-5 h-5 rounded-full bg-black/15 text-black text-[10px] font-black flex items-center justify-center">A</span>
          </button>

          <button
            data-nav-item
            type="button"
            class="h-11 px-3.5 rounded-[14px] bg-white/[0.08] hover:bg-white/[0.15] text-[#cbd5e1] hover:text-white transition-all cursor-pointer active:scale-95 focus:ring-2 focus:ring-white focus:outline-none flex items-center gap-2.5"
            onclick={toggleActionMenu}
            title="Дополнительные действия [X]"
          >
            <MoreHorizontal class="w-5 h-5" />
            <span class="w-5 h-5 rounded-full bg-white/15 text-white text-[10px] font-black flex items-center justify-center">X</span>
          </button>
        </div>
      </div>
    {:else}
      <div class="w-full h-full flex items-center justify-center text-[#64748b] text-sm">
        <span>Нет доступных игр</span>
      </div>
    {/if}
  </div>

  <!-- Quick Category Ribbon + Bottom Horizontal Carousel Strip -->
  <div
    data-nav-zone="grid"
    class="relative z-20 w-full flex-shrink-0 bg-[#07080a] border-t border-white/[0.08] transition-opacity duration-300 ease-out {isTheaterMode ? 'opacity-0 pointer-events-none translate-y-6' : 'opacity-100 translate-y-0'}"
  >
    <!-- Flat Quick Shelf Filter Pills -->
    <div class="px-8 sm:px-12 lg:px-16 pt-3 flex items-center justify-between gap-4">
      <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar">
        <button
          data-nav-item
          type="button"
          class="px-3 py-1.5 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap {selectedFilter === 'all' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => switchFilter('all')}
        >
          Все игры
        </button>
        <button
          data-nav-item
          type="button"
          class="px-3 py-1.5 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap {selectedFilter === 'installed' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => switchFilter('installed')}
        >
          Установлено ({installedCount})
        </button>
        <button
          data-nav-item
          type="button"
          class="px-3 py-1.5 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap {selectedFilter === 'favorites' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
          onclick={() => switchFilter('favorites')}
        >
          Избранное ({favoriteCount})
        </button>
        {#if hasFtpServers}
          <button
            data-nav-item
            type="button"
            class="px-3 py-1.5 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap {selectedFilter === 'catalog' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
            onclick={() => switchFilter('catalog')}
          >
            Каталог FTP
          </button>
        {/if}
        {#if hasTorrentSources}
          <button
            data-nav-item
            type="button"
            class="px-3 py-1.5 rounded-[8px] text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap {selectedFilter === 'torrents' ? 'bg-white/[0.12] text-white' : 'text-[#8e95a2] hover:text-white hover:bg-white/[0.04]'}"
            onclick={() => switchFilter('torrents')}
          >
            Торренты
          </button>
        {/if}
      </div>

      <div class="hidden sm:flex items-center gap-3 text-xs text-[#64748b] flex-shrink-0">
        {#if selectedFilter === 'favorites'}
          <button type="button" class="hover:text-white cursor-pointer transition-colors" onclick={onGoToFavorites}>Вся коллекция →</button>
        {:else if selectedFilter === 'catalog'}
          <button type="button" class="hover:text-white cursor-pointer transition-colors" onclick={onGoToCatalog}>Открыть каталог →</button>
        {:else if selectedFilter === 'torrents'}
          <button type="button" class="hover:text-white cursor-pointer transition-colors" onclick={onGoToTorrents}>Все торренты →</button>
        {/if}
      </div>
    </div>

    <!-- Carousel Strip -->
    <div
      bind:this={stripContainerEl}
      class="flex items-center gap-4 overflow-x-auto px-8 sm:px-12 lg:px-16 pt-3 pb-5 scrollbar-none"
    >
      {#if filteredGames.length === 0}
        <div class="w-full py-8 text-center text-sm text-[#8e95a2]">Нет доступных игр в этом разделе</div>
      {:else}
        {#if spacerLeftWidth > 0}
          <div style="width: {spacerLeftWidth}px; flex-shrink: 0;" aria-hidden="true"></div>
        {/if}

        {#each visibleWindow as rawG, vIdx (rawG?.id ? `${rawG.sourceType || 'g'}_${rawG.id}` : windowStart + vIdx)}
          {@const g = rawG?.id && enrichedOverrides[rawG.id] ? { ...rawG, ...enrichedOverrides[rawG.id] } : rawG}
          {@const idx = windowStart + vIdx}
          {@const dl = activeDownloadingMap.get(Number(g.id))}
          {@const isCardFocused = idx === focusedIndex}
          {@const coverUrl = getVerticalCoverUrl(g, brokenCovers) || sanitizeMediaUrl(g.headerImage)}

          <button
            bind:this={cardRefs[idx]}
            data-nav-item
            type="button"
            class="my-2 w-28 sm:w-32 md:w-36 aspect-[3/4] rounded-[16px] overflow-hidden relative flex-shrink-0 cursor-pointer transition-all duration-150 text-left focus:outline-none bg-[#0d1117] {isCardFocused
              ? 'ring-2 ring-white shadow-2xl scale-105 opacity-100 z-20'
              : 'opacity-80 hover:opacity-100 hover:scale-[1.02]'}"
            onclick={() => {
              sound.playSelect();
              if (focusedIndex !== idx) {
                setFocus(idx);
              } else {
                onSelectGame(g);
              }
            }}
            onfocus={() => setFocus(idx)}
            onmouseenter={() => {
              if (focusedIndex !== idx) setFocus(idx);
            }}
          >
            {#if coverUrl}
              <img
                src={coverUrl}
                alt={g.cleanTitle}
                class="w-full h-full object-cover"
                loading="lazy"
                decoding="async"
                onerror={() => {
                  brokenCovers[coverUrl] = true;
                }}
              />
            {:else}
              <div class="w-full h-full flex flex-col items-center justify-between p-3 bg-gradient-to-b from-[#181d28] via-[#10141d] to-[#07080a] text-center">
                <div class="w-full flex justify-end">
                  <Gamepad2 class="w-3.5 h-3.5 text-white/20" />
                </div>
                <div class="my-auto flex flex-col items-center gap-1.5 px-1">
                  <div class="text-base font-black text-white/75 tracking-tight select-none">
                    {getInitials(g.cleanTitle)}
                  </div>
                  <span class="text-[11px] font-bold text-white line-clamp-2 leading-snug">{getDisplayTitle(g) || g.cleanTitle}</span>
                </div>
                <div class="h-2"></div>
              </div>
            {/if}

            {#if dl && dl.progressPercent !== undefined}
              <div class="absolute bottom-0 inset-x-0 h-1 bg-black/60 pointer-events-none">
                <div class="h-full bg-[#2563eb]" style="width: {dl.progressPercent}%"></div>
              </div>
            {/if}
          </button>
        {/each}

        {#if spacerRightWidth > 0}
          <div style="width: {spacerRightWidth}px; flex-shrink: 0;" aria-hidden="true"></div>
        {/if}
      {/if}
    </div>
  </div>

  <!-- Shared Fullscreen Screenshot Lightbox -->
  <BigPictureLightbox
    images={gameScreenshots}
    bind:activeIndex={lightboxIndex}
  />

  {#if isActionMenuOpen}
    <BigPictureOptionWheel
      items={wheelItems}
      title={displayTitle}
      subtitle="Опции игры"
      onClose={closeActionMenu}
    />
  {/if}
</div>
