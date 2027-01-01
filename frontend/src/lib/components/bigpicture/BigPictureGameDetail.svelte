<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    ArrowLeft,
    Play,
    DownloadSimple as Download,
    Star,
    Folder,
    SpeakerHigh as Volume2,
    PencilSimple as Edit3,
    Disc,
    Image as ImageIcon,
    Info,
    SteamLogo,
    ArrowsClockwise as RefreshCw,
    DotsThree as MoreHorizontal
  } from 'phosphor-svelte';
  import { sound } from '../../navigation/audio';
  import { gamepad } from '../../navigation/gamepad';
  import { bpPreferences } from '../../stores/bpPreferences.svelte';
  import BigPictureMediaPlayer from './shared/BigPictureMediaPlayer.svelte';
  import BigPictureLightbox from './shared/BigPictureLightbox.svelte';
  import BigPictureDetailModal from './detail/BigPictureDetailModal.svelte';
  import BigPictureDownloadWizard from './detail/BigPictureDownloadWizard.svelte';
  import BigPictureSteamLinkModal from './detail/BigPictureSteamLinkModal.svelte';
  import { getGlyphLabel } from '../../navigation/controllerGlyphs';
  import { inputStore } from '../../navigation/inputStore.svelte';
  import { computeVariableVirtualRange } from '../../utils/virtualList';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import * as DownloadsAPI from '../../../../bindings/gamevault/downloadsapi';
  import * as SteamAPI from '../../../../bindings/gamevault/steamapi';
  import { BrowserOpenURL } from '../../wails/runtime';
  import type {
    GameEntity,
    SteamMovie,
    SteamCandidateItem,
    GamePageDetails,
    SteamAnonymizedReview,
    SteamReviewsResponse
  } from '../../types/game';
  import { formatTorrentSourceName } from '../../utils/sourceFormatter';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { setBoundedMap, setBoundedRecord } from '../../utils/lruCache';
  import {
    buildTorrentSeedQueries,
    fetchGameMovies,
    fetchGamePageDetailsData,
    fetchSteamReviewsPage,
    fetchTorrentSeedsMap
  } from '../../utils/gameDetailData';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import {
    getVerticalCoverUrl,
    getHeroBackdropUrl,
    getSteamLogoUrl,
    handlePortraitCoverError,
    formatReleaseYear,
    formatSteamRatingText,
    getRatingColor,
    getFavoriteStatusLabel,
    sanitizeMediaUrl
  } from '../../utils/mediaUtils';

  let {
    game = null as any,
    downloadPath = 'C:\\Ducke',
    onBack = () => {},
    onStartDownload = (_gameId: number, _targetPath: string) => {},
    onSelectFolder = async (): Promise<string> => '',
    onUpdateDownloadPath = (_path: string) => {},
    activeDownloads: _propActiveDownloads = [] as any[]
  } = $props();

  let customDownloadPath = $state<string>('');
  let pageDetails = $state<GamePageDetails | null>(null);
  let isMounted = true;

  let activeGame = $derived(pageDetails?.game || game);
  let displayTitle = $derived(getDisplayTitle(activeGame) || activeGame?.rawName || 'Игра');

  let logoFailedMap = $state<Record<number, boolean>>({});
  let brokenCovers = $state<Record<string, boolean>>({});
  let reviewsSentinelEl = $state<HTMLDivElement | null>(null);
  let detailScrollEl = $state<HTMLDivElement | null>(null);
  let reviewsListEl = $state<HTMLDivElement | null>(null);
  let detailScrollTop = $state<number>(0);
  let detailViewportHeight = $state<number>(720);
  let reviewHeightCache: Record<number, number> = {};
  let reviewHeightsVersion = $state<number>(0);

  function measureDetailReview(node: HTMLElement, idx: number) {
    const update = () => {
      const h = node.offsetHeight;
      if (h > 0 && reviewHeightCache[idx] !== h) {
        reviewHeightCache[idx] = h;
        requestAnimationFrame(() => (reviewHeightsVersion += 1));
      }
    };
    const ro = new ResizeObserver(update);
    ro.observe(node);
    update();
    return {
      update(nextIdx: number) {
        idx = nextIdx;
        update();
      },
      destroy: () => ro.disconnect()
    };
  }

  $effect(() => {
    if (!detailScrollEl) return;
    detailViewportHeight = detailScrollEl.clientHeight || 720;
    const ro = new ResizeObserver(() => {
      if (detailScrollEl) detailViewportHeight = detailScrollEl.clientHeight || 720;
    });
    ro.observe(detailScrollEl);
    return () => ro.disconnect();
  });

  $effect(() => {
    if (activeSubTab !== 'reviews' || !steamReviewsHasMore || !reviewsSentinelEl) return;
    if (typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting) && !isLoadingMoreReviews && !isLoadingReviews) {
          void loadSteamReviews(false);
        }
      },
      { rootMargin: '300px' }
    );
    observer.observe(reviewsSentinelEl);
    return () => observer.disconnect();
  });

  // Child modal & sub-tab states
  type DetailSubTab = 'overview' | 'media' | 'reviews';
  let activeSubTab = $state<DetailSubTab>('overview');
  let isDescriptionModalOpen = $state<boolean>(false);
  let isDownloadWizardOpen = $state<boolean>(false);
  let isSteamModalOpen = $state<boolean>(false);
  let isActionMenuOpen = $state<boolean>(false);
  let isTheaterMode = $state<boolean>(false);
  let hasMedia = $state<boolean>(false);
  let lightboxIndex = $state<number>(-1);
  let inputKind = $derived(inputStore.activeInputKind);

  let mediaPlayerRef: any = $state(null);

  // Steam Reviews state
  let steamReviews = $state<SteamAnonymizedReview[]>([]);
  let detailReviewsOffsetTop = $derived.by(() => {
    if (activeSubTab !== 'reviews' || !detailScrollEl || !reviewsListEl) return 0;
    return Math.max(0, reviewsListEl.getBoundingClientRect().top - detailScrollEl.getBoundingClientRect().top + detailScrollEl.scrollTop);
  });
  let detailReviewsVirtual = $derived.by(() => {
    const _v = reviewHeightsVersion;
    void _v;
    return computeVariableVirtualRange(
      steamReviews.length,
      (i) => (reviewHeightCache[i] ?? 116) + 10,
      Math.max(0, detailScrollTop - detailReviewsOffsetTop),
      detailViewportHeight,
      6
    );
  });
  let visibleDetailReviews = $derived(steamReviews.slice(detailReviewsVirtual.startIndex, detailReviewsVirtual.endIndex));
  let steamReviewsCursor = $state<string>('*');
  let steamReviewsHasMore = $state<boolean>(false);
  let steamReviewsTotal = $state<number>(0);
  let isLoadingReviews = $state<boolean>(false);
  let isLoadingMoreReviews = $state<boolean>(false);
  let reviewLanguage = $state<'russian' | 'all'>('russian');
  let lastReviewsAppId = $state<number>(0);

  // Steam Link modal state
  let steamSearchTerm = $state<string>('');
  let steamCandidates = $state<SteamCandidateItem[]>([]);
  let isSearchingSteam = $state<boolean>(false);
  let directAppIdInput = $state<string>('');
  let isSavingSteam = $state<boolean>(false);

  // Variants & Seeds
  let selectedVariantId = $state<number>(0);
  let activeVariantsList = $derived(activeGame?.variants || []);
  let activeVariant = $derived.by(() => {
    if (!activeVariantsList || activeVariantsList.length === 0) return null;
    return activeVariantsList.find((v: any) => v.id === selectedVariantId) || activeVariantsList[0];
  });

  let downloadSourceName = $derived.by(() => {
    const v = activeVariant || activeGame || game;
    if (!v) return '—';
    const isTorrent = v.sourceType === 'torrent' || !!v.magnetUri;
    if (!isTorrent) return 'FTP-сервер';
    return formatTorrentSourceName(v.torrentSource) || 'Торрент';
  });

  let variantSeeds = $state<Record<number, { seeders: number; leechers: number; loading: boolean }>>({});
  let lastSeedsFetchedGameId = 0;

  let movieOverrides = $state<Record<number, SteamMovie[]>>({});
  let enrichingGameIds = new Set<number>();
  let isEnrichingCurrentGame = $state<boolean>(false);

  const pageDetailsCache = new Map<number, GamePageDetails>();
  let lastGameId: number | null = null;
  let switchSequence = 0;

  $effect(() => {
    if (downloadPath) customDownloadPath = downloadPath;
  });

  let activeDownload = $derived.by(() => {
    const curGame = pageDetails?.game || game;
    return curGame ? downloadsStore.getDownloadForGame(curGame) : null;
  });

  let isDownloading = $derived(
    (activeDownload && ['downloading', 'extracting', 'queued', 'scanning', 'paused'].includes(activeDownload.status)) ||
      (pageDetails && ['downloading', 'extracting', 'queued', 'scanning', 'paused'].includes(pageDetails.downloadStatus))
  );

  let isCompleted = $derived(
    (activeDownload && activeDownload.status === 'completed') ||
      downloadsStore.isGameInstalled(pageDetails?.game || game) ||
      (!!pageDetails?.isInstalled && !['cancelled', 'failed', 'downloading', 'extracting', 'queued', 'scanning', 'paused'].includes(pageDetails?.downloadStatus || '')) ||
      pageDetails?.downloadStatus === 'completed'
  );

  let currentFavoriteStatus = $derived(activeGame?.favoriteStatus || '');

  let movieList = $derived.by<SteamMovie[]>(() => {
    if (!game) return [];
    const ov = game.id ? movieOverrides[game.id] : null;
    if (ov && ov.length > 0) return ov;
    const pdm = pageDetails?.game?.movies;
    if (pdm && pdm.length > 0) return pdm;
    return game.movies && game.movies.length > 0 ? game.movies : [];
  });

  let gameScreenshots = $derived.by<string[]>(() => {
    const sc = pageDetails?.game?.screenshots?.length ? pageDetails.game.screenshots : game?.screenshots || [];
    if (!Array.isArray(sc)) return [];
    return sc
      .map((s: any) => (typeof s === 'string' ? s : s?.url))
      .filter((s: string) => typeof s === 'string' && s.trim() !== '')
      .map((s: string) => sanitizeMediaUrl(s));
  });

  let currentCoverUrl = $derived(getVerticalCoverUrl(activeGame || game, brokenCovers, pageDetails?.coverUrl));
  let currentBackdropUrl = $derived(
    getHeroBackdropUrl(activeGame || game, { pageBackgroundUrl: pageDetails?.backgroundUrl, brokenMap: brokenCovers })
  );

  async function loadTorrentSeedsForGame(g: GameEntity | null | undefined) {
    if (!g) return;
    const gid = g.id;
    const queries = buildTorrentSeedQueries(g);
    if (queries.length === 0) return;
    for (const q of queries) {
      if (!variantSeeds[q.id]) {
        variantSeeds[q.id] = { seeders: 0, leechers: 0, loading: true };
      }
    }
    lastSeedsFetchedGameId = gid;

    try {
      const results = await fetchTorrentSeedsMap(queries);
      if (lastSeedsFetchedGameId === gid) {
        Object.assign(variantSeeds, results);
      }
    } catch {
      if (lastSeedsFetchedGameId === gid) {
        for (const q of queries) {
          if (variantSeeds[q.id]?.loading) variantSeeds[q.id].loading = false;
        }
      }
    }
  }

  $effect(() => {
    const g = activeGame || game;
    if (g?.id && g.id !== lastSeedsFetchedGameId) {
      loadTorrentSeedsForGame(g);
    }
  });

  async function fetchGamePageDetails(gameId: number, seq: number) {
    if (!isMounted) return;
    try {
      const res = await fetchGamePageDetailsData(gameId);
      if (!isMounted || seq !== switchSequence) return;
      if (res) {
        setBoundedMap(pageDetailsCache, gameId, res, 25);
        pageDetails = res;
        if (res.game) loadTorrentSeedsForGame(res.game);
      }
    } catch (err) {
      console.warn('[BigPictureGameDetail] Failed to fetch details:', err);
    }
  }

  function resolveMoviesIfNeeded(g: GameEntity, seq: number) {
    if (!g.steamAppId || g.steamAppId <= 0) return;
    const cur = movieOverrides[g.id] || g.movies || [];
    if (Array.isArray(cur) && cur.length > 0) return;
    fetchGameMovies(g.steamAppId)
      .then((fresh) => {
        if (isMounted && seq === switchSequence && fresh && fresh.length > 0) {
          movieOverrides = setBoundedRecord(movieOverrides, g.id, fresh, 20);
        }
      })
      .catch(() => {});
  }

  function triggerEnrichmentIfNeeded(g: GameEntity, curId: number, seq: number) {
    const hasRich = !!(
      g.screenshots?.length ||
      g.movies?.length ||
      g.shortDescription ||
      g.detailedDescription ||
      g.genres?.length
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
    SteamAPI.EnrichGameNow(curId)
      .then((enriched) => {
        enrichingGameIds.delete(curId);
        if (isMounted && seq === switchSequence) {
          isEnrichingCurrentGame = false;
          if (enriched) fetchGamePageDetails(curId, seq);
        }
      })
      .catch(() => {
        enrichingGameIds.delete(curId);
        if (isMounted && seq === switchSequence) isEnrichingCurrentGame = false;
      });
  }

  $effect(() => {
    const curId = game?.id;
    if (!curId || !game) {
      pageDetails = null;
      lastGameId = null;
      return;
    }
    if (curId !== lastGameId) {
      lastGameId = curId;
      lastSeedsFetchedGameId = 0;
      const seq = ++switchSequence;
      selectedVariantId = game?.variants?.length ? game.variants[0].id : curId;

      if (pageDetailsCache.has(curId)) {
        const cached = pageDetailsCache.get(curId)!;
        setBoundedMap(pageDetailsCache, curId, cached, 25);
        pageDetails = cached;
      } else {
        pageDetails = {
          game,
          downloadStatus: 'none',
          localPath: '',
          isInstalled: false,
          logoUrl: game.iconUrl || '',
          bannerUrl: game.backgroundImage || game.headerImage || '',
          coverUrl: game.capsuleImage || '',
          backgroundUrl: game.backgroundImage || ''
        };
      }
      fetchGamePageDetails(curId, seq);
      resolveMoviesIfNeeded(game, seq);
      triggerEnrichmentIfNeeded(game, curId, seq);
    }
  });

  // Steam Reviews loading
  async function loadSteamReviews(reset = false) {
    const appId = activeGame?.steamAppId;
    if (!appId || appId <= 0) {
      steamReviews = [];
      steamReviewsHasMore = false;
      steamReviewsTotal = 0;
      return;
    }
    if (reset) {
      steamReviewsCursor = '*';
      isLoadingReviews = true;
    } else {
      isLoadingMoreReviews = true;
    }
    try {
      const res = await fetchSteamReviewsPage(
        appId,
        reset ? '*' : steamReviewsCursor,
        reviewLanguage
      );
      if (res) {
        if (reset) {
          steamReviews = res.reviews || [];
        } else {
          const ids = new Set(steamReviews.map((r) => r.id));
          steamReviews = [...steamReviews, ...(res.reviews || []).filter((r) => !ids.has(r.id))];
        }
        steamReviewsCursor = res.cursor || '';
        steamReviewsHasMore = !!res.hasMore;
        steamReviewsTotal = res.totalReviews || steamReviews.length;
      }
    } catch (e) {
      console.error('Failed to load Steam reviews:', e);
    } finally {
      isLoadingReviews = false;
      isLoadingMoreReviews = false;
    }
  }

  $effect(() => {
    const appId = activeGame?.steamAppId || 0;
    if (appId > 0 && appId !== lastReviewsAppId) {
      const t = setTimeout(() => {
        lastReviewsAppId = appId;
        loadSteamReviews(true);
      }, 220);
      return () => clearTimeout(t);
    } else if (appId <= 0 && lastReviewsAppId !== 0) {
      lastReviewsAppId = 0;
      steamReviews = [];
      steamReviewsHasMore = false;
      steamReviewsTotal = 0;
    }
  });

  // Actions
  async function handlePrimaryAction() {
    if (!activeGame) return;
    sound.playSelect();
    if (isCompleted) {
      await AppAPI.LaunchGameByGameID(activeGame.id);
    } else if (!isDownloading) {
      if (activeVariantsList && activeVariantsList.length > 1) {
        openDownloadWizard();
      } else {
        onStartDownload(selectedVariantId || activeGame.id, customDownloadPath);
      }
    }
  }

  async function handleOpenGameFolder() {
    if (!activeGame) return;
    sound.playSelect();
    await AppAPI.OpenGameFolder(activeGame.id);
  }

  async function handleBrowseFolder() {
    sound.playSelect();
    try {
      let selected = await onSelectFolder();
      if (selected) {
        if (/^[a-zA-Z]:\\?$/.test(selected)) selected = `${selected[0].toUpperCase()}:\\Ducke`;
        customDownloadPath = selected;
        onUpdateDownloadPath(selected);
      }
    } catch (e) {
      console.error(e);
    }
  }

  async function setFavoriteStatus(status: string) {
    if (!activeGame?.id) return;
    sound.playSelect();
    await AppAPI.SetFavoriteStatus(activeGame.id, status);
    activeGame.favoriteStatus = status;
    if (game) game.favoriteStatus = status;
  }

  async function removeFavorite() {
    if (!activeGame?.id) return;
    sound.playFocus();
    await AppAPI.RemoveFromFavorites(activeGame.id);
    activeGame.favoriteStatus = '';
    if (game) game.favoriteStatus = '';
  }

  async function handleQuickToggleFavorite() {
    if (!activeGame?.id) return;
    if (currentFavoriteStatus) {
      await removeFavorite();
    } else {
      await setFavoriteStatus('planned');
    }
  }

  function handleOpenSteamStore() {
    sound.playSelect();
    const appId = activeGame?.steamAppId;
    if (!appId || appId <= 0) return;
    const url = `https://store.steampowered.com/app/${appId}`;
    try {
      BrowserOpenURL(url);
    } catch {
      AppAPI.OpenURL(url);
    }
  }

  // Modal helpers with unified focus restoration
  function openModalFlag(setter: (v: boolean) => void) {
    sound.playSelect();
    setter(true);
    window.dispatchEvent(new CustomEvent('app:modal-opened'));
    setTimeout(() => gamepad.retryFocusZone('modal'), 45);
  }

  function closeModalFlag(setter: (v: boolean) => void) {
    sound.playBack();
    setter(false);
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
    setTimeout(() => gamepad.retryFocusZone('detail'), 45);
  }

  function openDescriptionModal() {
    openModalFlag((v) => (isDescriptionModalOpen = v));
  }
  function closeDescriptionModal() {
    closeModalFlag((v) => (isDescriptionModalOpen = v));
  }

  function openDownloadWizard() {
    openModalFlag((v) => (isDownloadWizardOpen = v));
  }
  function closeDownloadWizard() {
    closeModalFlag((v) => (isDownloadWizardOpen = v));
  }

  async function openSteamModal() {
    const raw = activeGame?.steamTitle || activeGame?.cleanTitle || activeGame?.rawName || activeGame?.folderName || '';
    const cleaned = raw
      .replace(/\[.*?\]|\(.*?\)|[\{\}]/g, ' ')
      .replace(/\b(v\s*\d+([._\s]\d+)*|build\s*\d+|patch\s*\d+|update\s*\d+)\b/gi, ' ')
      .replace(/\b(19[7-9]\d|20[0-3]\d)\b/g, ' ')
      .replace(/\s+/g, ' ')
      .trim();
    steamSearchTerm = cleaned || raw;
    directAppIdInput = activeGame?.steamAppId && activeGame.steamAppId > 0 ? String(activeGame.steamAppId) : '';
    steamCandidates = [];
    openModalFlag((v) => (isSteamModalOpen = v));
    await performSteamSearch();
  }
  function closeSteamModal() {
    closeModalFlag((v) => (isSteamModalOpen = v));
  }

  async function performSteamSearch() {
    const q = (steamSearchTerm || '').replace(/[\{\}]/g, '').trim();
    if (!q) return;
    isSearchingSteam = true;
    try {
      steamCandidates = (await SteamAPI.SearchSteamCandidates(q)) || [];
    } catch {
      steamCandidates = [];
    } finally {
      isSearchingSteam = false;
    }
  }

  async function handleLinkAppId(appId: number) {
    if (!game) return;
    isSavingSteam = true;
    try {
      await SteamAPI.UpdateSteamAppID(game.id, appId);
      game.steamAppId = appId;
      if (activeGame) activeGame.steamAppId = appId;
      closeSteamModal();
      fetchGamePageDetails(game.id, ++switchSequence);
    } finally {
      isSavingSteam = false;
    }
  }

  async function handleUnlinkMetadata() {
    if (!game) return;
    isSavingSteam = true;
    try {
      await SteamAPI.ResetGameMetadata(game.id);
      game.steamAppId = 0;
      if (activeGame) activeGame.steamAppId = 0;
      closeSteamModal();
      fetchGamePageDetails(game.id, ++switchSequence);
    } finally {
      isSavingSteam = false;
    }
  }

  function toggleActionMenu() {
    if (isActionMenuOpen) {
      closeActionMenu();
    } else {
      isActionMenuOpen = true;
      window.dispatchEvent(new CustomEvent('app:modal-opened'));
    }
  }

  function closeActionMenu() {
    if (!isActionMenuOpen) return;
    isActionMenuOpen = false;
    window.dispatchEvent(new CustomEvent('app:modal-closed'));
  }

  interface DetailActionOption {
    id: string;
    label: string;
    icon: any;
    danger?: boolean;
    onSelect: () => void;
  }

  let wheelItems = $derived.by<DetailActionOption[]>(() => {
    if (!activeGame) return [];
    const list: DetailActionOption[] = [
      {
        id: 'description',
        label: 'Описание и отзывы',
        icon: Info,
        onSelect: () => {
          closeActionMenu();
          openDescriptionModal();
        }
      }
    ];

    if (isCompleted) {
      list.push({
        id: 'open-folder',
        label: 'Открыть папку с игрой',
        icon: Folder,
        onSelect: () => {
          closeActionMenu();
          handleOpenGameFolder();
        }
      });
    } else if (activeVariantsList && activeVariantsList.length > 1) {
      list.push({
        id: 'versions',
        label: `Выбрать версию (${activeVariantsList.length})`,
        icon: Disc,
        onSelect: () => {
          closeActionMenu();
          openDownloadWizard();
        }
      });
    }

    if (currentFavoriteStatus) {
      const nextMap: Record<string, { next: string; label: string }> = {
        planned: { next: 'playing', label: 'Статус: Прохожу' },
        playing: { next: 'completed', label: 'Статус: Прошел' },
        completed: { next: 'planned', label: 'Статус: В планах' }
      };
      const cycle = nextMap[currentFavoriteStatus] || nextMap.planned;
      list.push({
        id: 'cycle-fav-status',
        label: cycle.label,
        icon: Star,
        onSelect: () => {
          closeActionMenu();
          setFavoriteStatus(cycle.next);
        }
      });
      list.push({
        id: 'remove-fav',
        label: 'Удалить из избранного',
        icon: Star,
        danger: true,
        onSelect: () => {
          closeActionMenu();
          removeFavorite();
        }
      });
    } else {
      list.push({
        id: 'add-fav',
        label: 'Добавить в избранное',
        icon: Star,
        onSelect: () => {
          closeActionMenu();
          setFavoriteStatus('planned');
        }
      });
    }

    if (hasMedia) {
      list.push({
        id: 'media',
        label: movieList.length > 0 ? 'Смотреть трейлер' : 'Смотреть медиа',
        icon: movieList.length > 0 ? Volume2 : ImageIcon,
        onSelect: () => {
          closeActionMenu();
          mediaPlayerRef?.enterTheater(0);
        }
      });
    }

    if (activeGame?.steamAppId && activeGame.steamAppId > 0) {
      list.push({
        id: 'steam-store',
        label: 'Страница в Steam',
        icon: SteamLogo,
        onSelect: () => {
          closeActionMenu();
          handleOpenSteamStore();
        }
      });
    }

    list.push({
      id: 'steam-meta',
      label: activeGame?.steamAppId > 0 ? `Steam AppID: ${activeGame.steamAppId}` : 'Привязать Steam',
      icon: Edit3,
      onSelect: () => {
        closeActionMenu();
        openSteamModal();
      }
    });

    return list;
  });

  onMount(() => {
    const cycleWizard = (delta: number) => {
      if (!activeVariantsList || activeVariantsList.length === 0) return;
      sound.playMove();
      const idx = activeVariantsList.findIndex((v: any) => v.id === selectedVariantId);
      const nextIdx = (Math.max(0, idx) + delta + activeVariantsList.length) % activeVariantsList.length;
      selectedVariantId = activeVariantsList[nextIdx].id;
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (isDownloadWizardOpen) {
        if (e.key === 'ArrowUp') {
          cycleWizard(-1);
          e.preventDefault();
        } else if (e.key === 'ArrowDown') {
          cycleWizard(1);
          e.preventDefault();
        } else if (e.key === 'Enter') {
          onStartDownload(selectedVariantId || activeGame?.id, customDownloadPath);
          closeDownloadWizard();
          e.preventDefault();
        }
        return;
      }
      if (isTheaterMode) {
        if (e.key === 'ArrowDown') {
          mediaPlayerRef?.exitTheater();
          e.preventDefault();
          e.stopPropagation();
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
      if (e.key === 'o' || e.key === 'O') {
        if (!isSteamModalOpen && !isDescriptionModalOpen && !isDownloadWizardOpen && lightboxIndex < 0) {
          toggleActionMenu();
          e.preventDefault();
        }
      }
    };

    const handleGamepadDir = (e: CustomEvent) => {
      const dir = e.detail?.dir;
      if (!dir) return;
      if (isTheaterMode) {
        if (dir === 'DOWN') mediaPlayerRef?.exitTheater();
        else if (dir === 'RIGHT') mediaPlayerRef?.nextMedia();
        else if (dir === 'LEFT') mediaPlayerRef?.prevMedia();
        e.preventDefault();
        return;
      }
      if (isDownloadWizardOpen) {
        if (dir === 'UP') cycleWizard(-1);
        else if (dir === 'DOWN') cycleWizard(1);
        e.preventDefault();
      }
    };

    const handleModalClose = (e: Event) => {
      if (e.defaultPrevented) return;
      if (isActionMenuOpen) {
        closeActionMenu();
        e.preventDefault();
      } else if (lightboxIndex >= 0) {
        lightboxIndex = -1;
        e.preventDefault();
      } else if (isSteamModalOpen) {
        closeSteamModal();
        e.preventDefault();
      } else if (isDescriptionModalOpen) {
        closeDescriptionModal();
        e.preventDefault();
      } else if (isDownloadWizardOpen) {
        closeDownloadWizard();
        e.preventDefault();
      }
    };

    const handleBtnX = (e: CustomEvent) => {
      if (isSteamModalOpen) return;
      if (isDescriptionModalOpen) {
        closeDescriptionModal();
        e.preventDefault();
      } else if (isDownloadWizardOpen) {
        handleBrowseFolder();
        e.preventDefault();
      } else if (isTheaterMode) {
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
      if (isTheaterMode || isDescriptionModalOpen || isDownloadWizardOpen || isSteamModalOpen || isActionMenuOpen) return;
      handleQuickToggleFavorite();
      e.preventDefault();
    };

    const handleGoBack = (e: CustomEvent) => {
      if (isActionMenuOpen) {
        closeActionMenu();
      } else if (isSteamModalOpen) {
        closeSteamModal();
      } else if (isDescriptionModalOpen) {
        closeDescriptionModal();
      } else if (isDownloadWizardOpen) {
        closeDownloadWizard();
      } else if (isTheaterMode) {
        mediaPlayerRef?.exitTheater();
      } else if (lightboxIndex >= 0) {
        lightboxIndex = -1;
      } else {
        sound.playBack();
        onBack();
      }
      e.preventDefault();
      e.stopImmediatePropagation();
    };

    const handleSubtabPrev = (e: Event) => {
      if (gamepad.isModalActive() || isTheaterMode) return;
      const order: DetailSubTab[] = ['overview', 'media', 'reviews'];
      const idx = order.indexOf(activeSubTab);
      activeSubTab = order[(idx - 1 + order.length) % order.length];
      if (activeSubTab === 'reviews' && steamReviews.length === 0) loadSteamReviews(true);
      sound.playTab();
      e.preventDefault();
    };

    const handleSubtabNext = (e: Event) => {
      if (gamepad.isModalActive() || isTheaterMode) return;
      const order: DetailSubTab[] = ['overview', 'media', 'reviews'];
      const idx = order.indexOf(activeSubTab);
      activeSubTab = order[(idx + 1) % order.length];
      if (activeSubTab === 'reviews' && steamReviews.length === 0) loadSteamReviews(true);
      sound.playTab();
      e.preventDefault();
    };

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:modal-close', handleModalClose);
    window.addEventListener('app:btn-x', handleBtnX as EventListener);
    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:subtab-prev', handleSubtabPrev);
    window.addEventListener('app:subtab-next', handleSubtabNext);
    window.addEventListener('app:go-back', handleGoBack as EventListener, true);
    setTimeout(() => gamepad.retryFocusZone('detail'), 80);

    return () => {
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:modal-close', handleModalClose);
      window.removeEventListener('app:btn-x', handleBtnX as EventListener);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:subtab-prev', handleSubtabPrev);
      window.removeEventListener('app:subtab-next', handleSubtabNext);
      window.removeEventListener('app:go-back', handleGoBack as EventListener, true);
    };
  });

  onDestroy(() => {
    isMounted = false;
  });
</script>

<div class="w-full h-full relative overflow-hidden bg-[#07080a] select-none text-white">
  <BigPictureMediaPlayer
    bind:this={mediaPlayerRef}
    gameKey={game?.id || 0}
    backdropUrl={currentBackdropUrl}
    movies={movieList}
    screenshots={gameScreenshots}
    ambientEnabled={bpPreferences.ambientTrailersEnabled}
    ambientDelayMs={2000}
    pauseBackground={isDescriptionModalOpen || isDownloadWizardOpen || isSteamModalOpen || isActionMenuOpen || lightboxIndex >= 0}
    bind:isTheaterMode
    onHasMediaChange={(has) => (hasMedia = has)}
  />

  <!-- Main SteamOS 3 Detail Layout -->
  <div
    bind:this={detailScrollEl}
    onscroll={() => {
      if (detailScrollEl) detailScrollTop = detailScrollEl.scrollTop;
    }}
    data-surface="dark"
    data-nav-zone="detail"
    class="relative z-10 w-full h-full overflow-y-auto select-none {isTheaterMode ? 'hidden pointer-events-none' : ''}"
  >
    {#if activeGame}
      <!-- Full-bleed SteamOS 3 Hero Banner (bleeds behind floating header) -->
      <div class="h-[44vh] min-h-[290px] max-h-[420px] px-6 sm:px-10 pt-16 pb-6 flex flex-col justify-end bg-gradient-to-b from-[#07080a]/15 via-[#07080a]/55 to-[#07080a]">
        <div class="flex items-end justify-between gap-6">
          <div class="max-w-3xl min-w-0">
            {#if activeGame.steamAppId && !logoFailedMap[activeGame.steamAppId]}
              <img
                src={getSteamLogoUrl(activeGame.steamAppId)}
                alt={displayTitle}
                class="max-h-24 sm:max-h-28 max-w-[380px] object-contain object-left-bottom"
                onerror={() => {
                  if (activeGame?.steamAppId) logoFailedMap[activeGame.steamAppId] = true;
                }}
              />
            {:else}
              <h1 class="text-3xl sm:text-5xl font-bold text-white tracking-tight leading-tight line-clamp-2">
                {displayTitle}
              </h1>
            {/if}
          </div>
          {#if isEnrichingCurrentGame}
            <span class="inline-flex items-center gap-1.5 text-xs text-accent font-mono shrink-0">
              <RefreshCw class="w-3.5 h-3.5 animate-spin" />
              Обновление...
            </span>
          {/if}
        </div>
      </div>

      <!-- Exact SteamOS 3 Action Row: Primary CTA + Flat Inline Stats + 3 Square Icon Buttons -->
      <div class="bg-[#07080a] px-6 sm:px-10 pb-16 space-y-6">
        <div data-nav-orientation="horizontal" class="flex flex-wrap items-center justify-between gap-6 pt-3 pb-4 border-b border-white/[0.06]">
          <div class="flex flex-wrap items-center gap-6">
            <button
              data-nav-item
              type="button"
              class="h-12 px-8 rounded-none font-semibold text-xs uppercase tracking-[0.1em] flex items-center gap-2.5 cursor-pointer transition-colors {isCompleted
                ? 'bg-emerald-400 hover:bg-emerald-300 text-[#07080a]'
                : isDownloading
                  ? 'bg-accent hover:bg-accent-hover text-accent-fg'
                  : 'bg-white hover:bg-white/90 text-[#07080a]'}"
              onclick={handlePrimaryAction}
            >
              {#if isCompleted}
                <Play class="w-4 h-4 fill-current" />
                <span>Играть</span>
              {:else if isDownloading}
                <Download class="w-4 h-4" />
                <span>
                  {activeDownload?.status === 'paused'
                    ? 'Пауза'
                    : `Загрузка ${Math.round(activeDownload?.progressPercent || 0)}%`}
                </span>
              {:else}
                <Download class="w-4 h-4" />
                <span>Установить</span>
              {/if}
            </button>

            <!-- Inline flat SteamOS stat columns -->
            <div class="hidden sm:flex items-center gap-7">
              <div class="flex flex-col">
                <span class="text-[10px] font-semibold uppercase tracking-wider text-[#8e95a2]">Размер</span>
                <span class="text-[13px] font-mono text-white tabular-nums mt-0.5">
                  {activeVariant?.sizeDisplay || activeGame?.sizeDisplay || activeGame?.sizeStr || '—'}
                </span>
              </div>
              <div class="flex flex-col">
                <span class="text-[10px] font-semibold uppercase tracking-wider text-[#8e95a2]">Рейтинг</span>
                <span class="text-[13px] mt-0.5 {getRatingColor(activeGame.reviewPercent ?? activeGame.ratingPercent) || 'text-white'}">
                  {formatSteamRatingText(activeGame) || '—'}
                </span>
              </div>
              <div class="flex flex-col">
                <span class="text-[10px] font-semibold uppercase tracking-wider text-[#8e95a2]">Источник</span>
                <span class="text-[13px] text-white mt-0.5">{downloadSourceName}</span>
              </div>
              {#if formatReleaseYear(activeGame.releaseDate || activeGame.steamReleaseDate)}
                <div class="flex flex-col">
                  <span class="text-[10px] font-semibold uppercase tracking-wider text-[#8e95a2]">Релиз</span>
                  <span class="text-[13px] font-mono text-white tabular-nums mt-0.5">
                    {formatReleaseYear(activeGame.releaseDate || activeGame.steamReleaseDate)}
                  </span>
                </div>
              {/if}
            </div>
          </div>

          <!-- 3 Flat SteamOS Square Icon Buttons -->
          <div class="flex items-center gap-[1px] bg-white/[0.08] border border-white/[0.08] shrink-0">
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="w-11 h-11 rounded-none bg-[#11141c] hover:bg-white/[0.10] flex items-center justify-center cursor-pointer transition-colors"
              onclick={handleQuickToggleFavorite}
              title={currentFavoriteStatus ? 'В избранном' : 'В избранное'}
            >
              <Star size={18} weight={currentFavoriteStatus ? 'fill' : 'regular'} class={currentFavoriteStatus ? 'text-accent' : 'text-white/85'} />
            </button>
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="w-11 h-11 rounded-none bg-[#11141c] hover:bg-white/[0.10] text-white/85 hover:text-white flex items-center justify-center cursor-pointer transition-colors"
              onclick={toggleActionMenu}
              title="Свойства и опции"
            >
              <MoreHorizontal size={20} />
            </button>
            <button
              data-nav-item
              data-nav-row
              type="button"
              class="w-11 h-11 rounded-none bg-[#11141c] hover:bg-white/[0.10] text-white/85 hover:text-white flex items-center justify-center cursor-pointer transition-colors"
              onclick={openDescriptionModal}
              title="Подробная информация"
            >
              <Info size={18} />
            </button>
          </div>
        </div>

        <!-- SteamOS 3 LB/RB Sub-Tabs with flanking glyph badges -->
        <div data-nav-orientation="horizontal" class="h-11 flex items-stretch gap-5 border-b border-white/[0.06]">
          <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
            {getGlyphLabel('lb', inputKind)}
          </span>
          <button
            data-nav-item
            type="button"
            onclick={() => {
              sound.playTab();
              activeSubTab = 'overview';
            }}
            class="relative h-full text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer {activeSubTab === 'overview' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
          >
            <span>Обзор</span>
            {#if activeSubTab === 'overview'}
              <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
            {/if}
          </button>
          <button
            data-nav-item
            type="button"
            onclick={() => {
              sound.playTab();
              activeSubTab = 'media';
            }}
            class="relative h-full text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer {activeSubTab === 'media' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
          >
            <span>Медиа ({movieList.length + gameScreenshots.length})</span>
            {#if activeSubTab === 'media'}
              <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
            {/if}
          </button>
          <button
            data-nav-item
            type="button"
            onclick={() => {
              sound.playTab();
              activeSubTab = 'reviews';
              if (steamReviews.length === 0) loadSteamReviews(true);
            }}
            class="relative h-full text-[11.5px] font-semibold uppercase tracking-[0.1em] transition-colors cursor-pointer {activeSubTab === 'reviews' ? 'text-white' : 'text-[#8e95a2] hover:text-white'}"
          >
            <span>Отзывы</span>
            {#if activeSubTab === 'reviews'}
              <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
            {/if}
          </button>
          <span class="self-center h-5 min-w-5 px-1.5 rounded-none bg-white/[0.10] border border-white/10 text-[10px] font-mono font-semibold text-white/85 flex items-center justify-center shrink-0">
            {getGlyphLabel('rb', inputKind)}
          </span>
        </div>

        <!-- Sub-tab Content -->
        {#if activeSubTab === 'overview'}
          <div class="grid grid-cols-1 lg:grid-cols-12 gap-0 border border-white/[0.06]">
            <div class="lg:col-span-8 p-6 lg:border-r border-white/[0.06] space-y-3">
              <p class="text-sm text-[#cbd5e1] leading-relaxed whitespace-pre-line">
                {activeGame.shortDescription || 'Описание пока не загружено.'}
              </p>
              <button
                data-nav-item
                type="button"
                onclick={openDescriptionModal}
                class="text-xs font-medium text-accent hover:text-white cursor-pointer transition-colors"
              >
                Полное описание и детали →
              </button>
            </div>
            <div class="lg:col-span-4 p-6 bg-[#0d1117]/60 border-t lg:border-t-0 border-white/[0.06] space-y-2.5 text-xs">
              <div class="flex justify-between gap-3">
                <span class="text-[#8e95a2]">Источник</span>
                <span class="text-white text-right">{downloadSourceName}</span>
              </div>
              {#if activeGame.developers?.length}
                <div class="flex justify-between gap-3">
                  <span class="text-[#8e95a2]">Разработчик</span>
                  <span class="text-white text-right truncate">{activeGame.developers.slice(0, 2).join(', ')}</span>
                </div>
              {/if}
              {#if activeGame.publishers?.length}
                <div class="flex justify-between gap-3">
                  <span class="text-[#8e95a2]">Издатель</span>
                  <span class="text-white text-right truncate">{activeGame.publishers.slice(0, 2).join(', ')}</span>
                </div>
              {/if}
              {#if activeGame.releaseDate}
                <div class="flex justify-between gap-3">
                  <span class="text-[#8e95a2]">Дата выхода</span>
                  <span class="text-white font-mono text-right">{activeGame.releaseDate}</span>
                </div>
              {/if}
              {#if activeVariant?.sizeDisplay || activeGame?.sizeDisplay}
                <div class="flex justify-between gap-3">
                  <span class="text-[#8e95a2]">Размер</span>
                  <span class="text-white font-mono text-right">{activeVariant?.sizeDisplay || activeGame?.sizeDisplay}</span>
                </div>
              {/if}
            </div>
          </div>
        {:else if activeSubTab === 'media'}
          <div class="space-y-4">
            {#if movieList.length > 0}
              <button
                data-nav-item
                type="button"
                onclick={() => mediaPlayerRef?.enterTheater(0)}
                class="h-10 px-4 rounded-none bg-[#11141c] border border-white/10 hover:bg-white/[0.08] text-white text-xs font-semibold uppercase tracking-[0.06em] inline-flex items-center gap-2 cursor-pointer transition-colors"
              >
                <Volume2 size={16} class="text-accent" />
                <span>Смотреть трейлер ({movieList.length})</span>
              </button>
            {/if}
            {#if gameScreenshots.length > 0}
              <div class="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3">
                {#each gameScreenshots as sc, idx (sc + idx)}
                  <button
                    data-nav-item
                    data-nav-card
                    type="button"
                    onclick={() => (lightboxIndex = idx)}
                    class="aspect-[16/9] rounded-none overflow-hidden bg-[#11141c] border border-white/[0.06] cursor-pointer transition-transform duration-150 focus:outline-none"
                  >
                    <img src={sc} alt="" loading="lazy" class="w-full h-full object-cover" />
                  </button>
                {/each}
              </div>
            {:else if movieList.length === 0}
              <p class="text-xs text-[#8e95a2]">Медиаматериалы отсутствуют.</p>
            {/if}
          </div>
        {:else}
          <div class="space-y-4">
            <div data-nav-orientation="horizontal" class="flex items-center gap-2">
              <button
                data-nav-item
                type="button"
                onclick={() => {
                  reviewLanguage = 'russian';
                  loadSteamReviews(true);
                }}
                class="h-8 px-3.5 rounded-none text-xs font-medium cursor-pointer {reviewLanguage === 'russian' ? 'bg-white text-[#07080a]' : 'bg-[#11141c] text-[#94a3b8] border border-white/[0.06] hover:text-white'}"
              >
                Русские
              </button>
              <button
                data-nav-item
                type="button"
                onclick={() => {
                  reviewLanguage = 'all';
                  loadSteamReviews(true);
                }}
                class="h-8 px-3.5 rounded-none text-xs font-medium cursor-pointer {reviewLanguage === 'all' ? 'bg-white text-[#07080a]' : 'bg-[#11141c] text-[#94a3b8] border border-white/[0.06] hover:text-white'}"
              >
                Все языки
              </button>
            </div>
            {#if isLoadingReviews}
              <p class="text-xs text-[#8e95a2]">Загрузка отзывов...</p>
            {:else if steamReviews.length === 0}
              <p class="text-xs text-[#8e95a2]">Отзывы не найдены.</p>
            {:else}
              <div bind:this={reviewsListEl} class="relative w-full" style="height: {detailReviewsVirtual.totalHeight}px;">
                <div class="divide-y divide-white/[0.06]" style="transform: translateY({detailReviewsVirtual.offsetY}px); will-change: transform;">
                  {#each visibleDetailReviews as rev, revIdx (`${detailReviewsVirtual.startIndex + revIdx}-${rev.review?.slice(0, 24) || ''}`)}
                    {@const absIdx = detailReviewsVirtual.startIndex + revIdx}
                    <div use:measureDetailReview={absIdx} class="py-4 px-1 space-y-1.5">
                      <div class="text-xs font-semibold {rev.votedUp ? 'text-accent' : 'text-rose-400'}">
                        {rev.votedUp ? 'Рекомендую' : 'Не рекомендую'}
                      </div>
                      <p class="text-xs text-[#cbd5e1] leading-relaxed whitespace-pre-line">{rev.review}</p>
                    </div>
                  {/each}
                </div>
              </div>
              {#if steamReviewsHasMore}
                <div bind:this={reviewsSentinelEl} class="h-8 flex items-center justify-center text-xs text-[#8e95a2]">
                  {#if isLoadingMoreReviews}
                    <span>Загрузка отзывов...</span>
                  {/if}
                </div>
              {/if}
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </div>

  <!-- Sub-Modals -->
  <BigPictureDetailModal
    isOpen={isDescriptionModalOpen}
    {activeGame}
    {pageDetails}
    {activeVariant}
    {activeVariantsList}
    {variantSeeds}
    {downloadSourceName}
    targetDownloadPath={customDownloadPath}
    {steamReviews}
    {steamReviewsHasMore}
    {steamReviewsTotal}
    {isLoadingReviews}
    {isLoadingMoreReviews}
    {reviewLanguage}
    onClose={closeDescriptionModal}
    onDownloadVariant={(vId) => onStartDownload(vId, customDownloadPath)}
    onLanguageChange={(lang) => {
      if (reviewLanguage !== lang) {
        sound.playSelect();
        reviewLanguage = lang;
        loadSteamReviews(true);
      }
    }}
    onLoadMoreReviews={() => loadSteamReviews(false)}
    onOpenSteamStore={handleOpenSteamStore}
  />

  <BigPictureDownloadWizard
    isOpen={isDownloadWizardOpen}
    {activeGame}
    variants={activeVariantsList}
    bind:selectedVariantId
    {variantSeeds}
    backdropUrl={currentBackdropUrl}
    destinationPath={customDownloadPath || downloadPath}
    onClose={closeDownloadWizard}
    onBrowseFolder={handleBrowseFolder}
    onConfirmVariant={(vId) => {
      sound.playSelect();
      onStartDownload(vId, customDownloadPath);
      closeDownloadWizard();
    }}
  />

  <BigPictureSteamLinkModal
    isOpen={isSteamModalOpen}
    steamAppId={activeGame?.steamAppId || 0}
    bind:searchTerm={steamSearchTerm}
    bind:directAppIdInput
    candidates={steamCandidates}
    isSearching={isSearchingSteam}
    isSaving={isSavingSteam}
    onClose={closeSteamModal}
    onSearch={performSteamSearch}
    onLinkAppId={handleLinkAppId}
    onApplyDirectAppId={() => {
      const num = parseInt(directAppIdInput.trim().replace(/\D/g, ''), 10);
      if (!isNaN(num) && num > 0) handleLinkAppId(num);
    }}
    onUnlink={handleUnlinkMetadata}
  />

  <BigPictureLightbox images={gameScreenshots} bind:activeIndex={lightboxIndex} />

  {#if isActionMenuOpen}
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      data-nav-zone="modal"
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-6 select-none"
      onclick={(e) => {
        if (e.target === e.currentTarget) closeActionMenu();
      }}
    >
      <div
        data-nav-orientation="vertical"
        class="w-full max-w-sm rounded-none bg-[#0d1117] border border-white/10 py-0 bp-modal-panel"
      >
        <div class="px-5 py-3.5 border-b border-white/[0.06]">
          <div class="text-sm font-semibold text-white truncate">{displayTitle}</div>
          <div class="text-[11px] text-[#8e95a2]">Действия</div>
        </div>
        {#each wheelItems as item (item.id)}
          {@const ItemIcon = item.icon}
          <button
            data-nav-item
            data-nav-row
            type="button"
            onclick={() => item.onSelect()}
            class="w-full h-11 px-5 text-sm font-medium flex items-center gap-3 cursor-pointer transition-colors {item.danger ? 'text-rose-400 hover:bg-rose-500/10' : 'text-white hover:bg-white/[0.06]'}"
          >
            <ItemIcon size={17} class={item.danger ? 'text-rose-400' : 'text-[#94a3b8]'} />
            <span>{item.label}</span>
          </button>
        {/each}
      </div>
    </div>
  {/if}
</div>
