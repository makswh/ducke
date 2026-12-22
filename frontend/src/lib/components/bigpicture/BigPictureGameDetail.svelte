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
  import BigPictureOptionWheel, { type WheelOption } from './BigPictureOptionWheel.svelte';
  import BigPictureMediaPlayer from './shared/BigPictureMediaPlayer.svelte';
  import BigPictureLightbox from './shared/BigPictureLightbox.svelte';
  import BigPictureDetailModal from './detail/BigPictureDetailModal.svelte';
  import BigPictureDownloadWizard from './detail/BigPictureDownloadWizard.svelte';
  import BigPictureSteamLinkModal from './detail/BigPictureSteamLinkModal.svelte';
  import * as AppAPI from '../../../../wailsjs/go/main/App';
  import { BrowserOpenURL } from '../../../../wailsjs/runtime/runtime';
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

  // Child modal states
  let isDescriptionModalOpen = $state<boolean>(false);
  let isDownloadWizardOpen = $state<boolean>(false);
  let isSteamModalOpen = $state<boolean>(false);
  let isActionMenuOpen = $state<boolean>(false);
  let isTheaterMode = $state<boolean>(false);
  let hasMedia = $state<boolean>(false);
  let lightboxIndex = $state<number>(-1);

  let mediaPlayerRef: any = $state(null);

  // Steam Reviews state
  let steamReviews = $state<SteamAnonymizedReview[]>([]);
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

  function getAppAPI(): any {
    if (typeof window !== 'undefined' && (window as any)?.go?.main?.App) {
      return (window as any).go.main.App;
    }
    return AppAPI;
  }

  $effect(() => {
    if (downloadPath) customDownloadPath = downloadPath;
  });

  let activeDownload = $derived.by(() => {
    const curGame = pageDetails?.game || game;
    return curGame ? downloadsStore.getDownloadForGame(curGame) : null;
  });

  let isDownloading = $derived(
    (activeDownload && ['downloading', 'queued', 'scanning', 'paused'].includes(activeDownload.status)) ||
      (pageDetails && ['downloading', 'queued', 'scanning', 'paused'].includes(pageDetails.downloadStatus))
  );

  let isCompleted = $derived(
    (activeDownload && activeDownload.status === 'completed') ||
      downloadsStore.isGameInstalled(pageDetails?.game || game) ||
      (!!pageDetails?.isInstalled && !['cancelled', 'failed', 'downloading', 'queued', 'scanning', 'paused'].includes(pageDetails?.downloadStatus || '')) ||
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
    const allVariants = g.variants && g.variants.length > 0 ? g.variants : [g];
    const queries: { id: number; magnetUri: string }[] = [];

    for (const v of allVariants) {
      const magnet = v.magnetUri || (v.id === gid ? g.magnetUri : '') || '';
      if ((v.sourceType === 'torrent' || !!magnet) && magnet) {
        queries.push({ id: v.id, magnetUri: magnet });
        if (!variantSeeds[v.id]) {
          variantSeeds[v.id] = { seeders: 0, leechers: 0, loading: true };
        }
      }
    }
    if (queries.length === 0) return;
    lastSeedsFetchedGameId = gid;

    try {
      const results = await AppAPI.GetTorrentSeedsBatch(queries as any);
      if (lastSeedsFetchedGameId === gid && results) {
        for (const [idStr, res] of Object.entries(results)) {
          variantSeeds[Number(idStr)] = {
            seeders: res.seeders || 0,
            leechers: res.leechers || 0,
            loading: false
          };
        }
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
      const app = getAppAPI();
      if (!app) return;
      let res: GamePageDetails | null = null;
      if (typeof app.GetGamePageDetails === 'function') {
        res = await app.GetGamePageDetails(gameId);
      } else if (typeof app.GetGameDetails === 'function') {
        const details = await app.GetGameDetails(gameId);
        if (details) {
          res = { game: details, downloadStatus: 'none', localPath: '', isInstalled: false };
        }
      }
      if (!isMounted || seq !== switchSequence) return;
      if (res) {
        pageDetailsCache.set(gameId, res);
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
    const app = getAppAPI();
    if (app && typeof app.GetGameMovies === 'function') {
      app
        .GetGameMovies(g.steamAppId)
        .then((fresh: any) => {
          if (isMounted && seq === switchSequence && fresh && fresh.length > 0) {
            movieOverrides[g.id] = fresh;
          }
        })
        .catch(() => {});
    }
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
    const app = getAppAPI();
    if (app && typeof app.EnrichGameNow === 'function') {
      app
        .EnrichGameNow(curId)
        .then((enriched: any) => {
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
    } else {
      isEnrichingCurrentGame = false;
    }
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
        pageDetails = pageDetailsCache.get(curId)!;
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
      const res: SteamReviewsResponse = await AppAPI.GetSteamReviews(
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
      const app = getAppAPI();
      if (app?.LaunchGameByGameID) await app.LaunchGameByGameID(activeGame.id);
      else if (app?.LaunchGame) await app.LaunchGame(activeGame.folderName || '');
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
    const app = getAppAPI();
    if (app?.OpenGameFolder) await app.OpenGameFolder(activeGame.id);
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
      const app = getAppAPI();
      steamCandidates = (await app?.SearchSteamCandidates?.(q)) || [];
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
      const app = getAppAPI();
      await app?.UpdateSteamAppID?.(game.id, appId);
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
      const app = getAppAPI();
      if (app?.ResetGameMetadata) await app.ResetGameMetadata(game.id);
      else await app?.UpdateSteamAppID?.(game.id, 0);
      game.steamAppId = 0;
      if (activeGame) activeGame.steamAppId = 0;
      closeSteamModal();
      fetchGamePageDetails(game.id, ++switchSequence);
    } finally {
      isSavingSteam = false;
    }
  }

  function toggleActionMenu() {
    isActionMenuOpen = !isActionMenuOpen;
  }

  function closeActionMenu() {
    if (!isActionMenuOpen) return;
    isActionMenuOpen = false;
    setTimeout(() => gamepad.retryFocusZone('detail'), 45);
  }

  let wheelItems = $derived.by<WheelOption[]>(() => {
    if (!activeGame) return [];
    const list: WheelOption[] = [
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
      if (lightboxIndex >= 0) {
        if (e.key === 'Escape' || e.key === 'Backspace') {
          lightboxIndex = -1;
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }
      if (isSteamModalOpen) {
        if (e.key === 'Escape' || e.key === 'Backspace') {
          closeSteamModal();
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }
      if (isDescriptionModalOpen) {
        if (e.key === 'Escape' || e.key === 'Backspace' || e.key === 'x' || e.key === 'X') {
          closeDescriptionModal();
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }
      if (isDownloadWizardOpen) {
        if (e.key === 'Escape' || e.key === 'Backspace') {
          closeDownloadWizard();
          e.preventDefault();
          e.stopPropagation();
        } else if (e.key === 'ArrowUp') {
          cycleWizard(-1);
          e.preventDefault();
        } else if (e.key === 'ArrowDown') {
          cycleWizard(1);
          e.preventDefault();
        } else if (e.key === 'Enter') {
          onStartDownload(selectedVariantId || activeGame?.id, customDownloadPath);
          closeDownloadWizard();
          e.preventDefault();
        } else if (e.key === 'x' || e.key === 'X') {
          handleBrowseFolder();
          e.preventDefault();
        }
        return;
      }
      if (isTheaterMode) {
        if (e.key === 'ArrowDown' || e.key === 'Escape' || e.key === 'Backspace') {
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
      if (isActionMenuOpen) {
        if (e.key === 'Escape' || e.key === 'Backspace' || e.code === 'KeyB') {
          closeActionMenu();
          e.preventDefault();
        }
        return;
      }

      if (e.key === 'Escape' || e.key === 'Backspace') {
        sound.playBack();
        onBack();
        e.preventDefault();
        e.stopPropagation();
      } else if (e.key === 'x' || e.key === 'X' || e.key === 'o' || e.key === 'O') {
        toggleActionMenu();
        e.preventDefault();
      } else if (e.key === 'y' || e.key === 'Y') {
        handleQuickToggleFavorite();
        e.preventDefault();
      } else if (e.key === 'ArrowUp' && hasMedia) {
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
      if (isDownloadWizardOpen) {
        if (dir === 'UP') cycleWizard(-1);
        else if (dir === 'DOWN') cycleWizard(1);
        e.preventDefault();
        return;
      }
      if (!isDescriptionModalOpen && !isSteamModalOpen && dir === 'UP' && hasMedia) {
        mediaPlayerRef?.enterTheater(0);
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

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
    window.addEventListener('app:btn-x', handleBtnX as EventListener);
    window.addEventListener('app:btn-y', handleBtnY as EventListener);
    window.addEventListener('app:go-back', handleGoBack as EventListener, true);
    setTimeout(() => gamepad.retryFocusZone('detail'), 80);

    return () => {
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('app:gamepad-dir', handleGamepadDir as EventListener);
      window.removeEventListener('app:btn-x', handleBtnX as EventListener);
      window.removeEventListener('app:btn-y', handleBtnY as EventListener);
      window.removeEventListener('app:go-back', handleGoBack as EventListener, true);
    };
  });

  onDestroy(() => {
    isMounted = false;
  });
</script>

<div class="w-full h-full relative overflow-hidden bg-canvas select-none text-white">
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

  <!-- Main Detail Layout -->
  <div
    data-surface="dark"
    data-nav-zone="detail"
    class="relative z-10 w-full h-full flex flex-col justify-between p-6 sm:p-8 lg:p-10 overflow-hidden select-none {isTheaterMode ? 'hidden pointer-events-none' : ''}"
  >
    <div class="flex items-center justify-between w-full flex-shrink-0 z-20">
      <button
        data-nav-item
        type="button"
        class="px-4 py-2 rounded-[12px] bg-white/[0.08] hover:bg-white/[0.15] text-xs font-bold text-white flex items-center gap-2.5 cursor-pointer transition-all active:scale-95 focus:ring-1 focus:ring-white focus:outline-none"
        onclick={() => {
          sound.playBack();
          onBack();
        }}
      >
        <ArrowLeft class="w-4 h-4" />
        <span>Назад</span>
        <span class="w-4 h-4 rounded-[6px] bg-white/20 text-[10px] flex items-center justify-center font-bold">B</span>
      </button>

      {#if isEnrichingCurrentGame}
        <div class="flex items-center gap-2 text-sky-400 text-xs font-mono">
          <RefreshCw class="w-3.5 h-3.5 animate-spin" />
          <span>Поиск данных...</span>
        </div>
      {/if}
    </div>

    {#if activeGame}
      <div class="mt-auto pb-6 sm:pb-8 w-full flex items-end justify-between gap-8 z-20">
        <div class="max-w-2xl space-y-4">
          <div class="min-h-[90px] sm:min-h-[120px] flex items-end">
            {#if activeGame.steamAppId && !logoFailedMap[activeGame.steamAppId]}
              <img
                src={getSteamLogoUrl(activeGame.steamAppId)}
                alt={displayTitle}
                class="max-h-24 sm:max-h-32 md:max-h-36 max-w-[320px] sm:max-w-lg object-contain object-left-bottom filter drop-shadow-[0_12px_24px_rgba(0,0,0,0.8)]"
                onerror={() => {
                  if (activeGame?.steamAppId) logoFailedMap[activeGame.steamAppId] = true;
                }}
              />
            {:else}
              <h1 class="text-3xl sm:text-4xl md:text-5xl font-black text-white tracking-tight leading-none line-clamp-2">
                {displayTitle}
              </h1>
            {/if}
          </div>

          <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs sm:text-sm font-medium text-muted">
            {#if activeGame.genres?.length}
              <span class="text-white/90">{activeGame.genres.slice(0, 3).join(', ')}</span>
            {/if}

            {#if formatSteamRatingText(activeGame)}
              {#if activeGame.genres?.length}
                <span class="text-white/20 select-none">•</span>
              {/if}
              <span class="font-semibold {getRatingColor(activeGame.reviewPercent ?? activeGame.ratingPercent)}">
                {formatSteamRatingText(activeGame)}
              </span>
            {/if}

            {#if formatReleaseYear(activeGame.releaseDate || activeGame.steamReleaseDate)}
              <span class="text-white/20 select-none">•</span>
              <span>{formatReleaseYear(activeGame.releaseDate || activeGame.steamReleaseDate)}</span>
            {/if}

            {#if activeVariant?.sizeDisplay || activeGame?.sizeDisplay || activeGame?.sizeStr}
              <span class="text-white/20 select-none">•</span>
              <span class="font-mono text-subtle">{activeVariant?.sizeDisplay || activeGame?.sizeDisplay || activeGame?.sizeStr}</span>
            {/if}

            {#if currentFavoriteStatus}
              <span class="text-white/20 select-none">•</span>
              <span class="inline-flex items-center gap-1 text-amber-400">
                <Star class="w-3.5 h-3.5 fill-amber-400" />
                <span>{getFavoriteStatusLabel(currentFavoriteStatus)}</span>
              </span>
            {/if}
          </div>

          <div class="flex items-center gap-3 pt-2">
            <button
              data-nav-item
              type="button"
              class="px-7 py-3 rounded-[14px] bg-white text-black font-bold text-sm flex items-center gap-3 hover:bg-slate-100 transition-all cursor-pointer shadow-xl active:scale-95 focus:ring-2 focus:ring-white focus:outline-none"
              onclick={handlePrimaryAction}
            >
              {#if isCompleted}
                <Play class="w-4 h-4 fill-black text-black" />
                <span>Играть</span>
              {:else if isDownloading}
                <Download class="w-4 h-4 stroke-[2.5]" />
                <span>{activeDownload?.status === 'paused' ? 'Приостановлено' : 'Скачивается...'}</span>
              {:else}
                <Download class="w-4 h-4 stroke-[2.5]" />
                <span>Скачать</span>
                {#if activeVariant?.sizeDisplay || activeGame?.sizeDisplay}
                  <span class="text-xs font-mono opacity-60 font-bold">• {activeVariant?.sizeDisplay || activeGame?.sizeDisplay}</span>
                {/if}
              {/if}
              <span class="w-5 h-5 rounded-full bg-black/15 text-black text-[10px] font-black flex items-center justify-center">A</span>
            </button>

            <button
              data-nav-item
              type="button"
              class="h-11 px-3.5 rounded-[14px] bg-white/[0.08] hover:bg-white/[0.15] text-subtle hover:text-white transition-all cursor-pointer active:scale-95 focus:ring-2 focus:ring-white focus:outline-none flex items-center gap-2.5"
              onclick={toggleActionMenu}
              title="Дополнительные действия [X]"
            >
              <MoreHorizontal class="w-5 h-5" />
              <span class="w-5 h-5 rounded-full bg-white/15 text-white text-[10px] font-black flex items-center justify-center">X</span>
            </button>
          </div>
        </div>

        {#if currentCoverUrl}
          <div class="hidden sm:flex flex-col items-center flex-shrink-0 self-end mr-2 sm:mr-4 lg:mr-8 mb-1">
            <div class="w-52 md:w-60 lg:w-72 xl:w-80 aspect-[2/3] rounded-[20px] overflow-hidden border border-white/15 shadow-[0_24px_60px_rgba(0,0,0,0.9)] bg-panel">
              <img
                src={currentCoverUrl}
                alt={displayTitle}
                class="w-full h-full object-cover select-none"
                onerror={(e) =>
                  handlePortraitCoverError(e, activeGame || game, (k) => {
                    brokenCovers[k] = true;
                  })}
                loading="eager"
                decoding="async"
              />
            </div>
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
    <BigPictureOptionWheel
      items={wheelItems}
      title={displayTitle}
      subtitle="Опции игры"
      onClose={closeActionMenu}
    />
  {/if}
</div>
