<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { slide } from 'svelte/transition';
  import { sanitizeSteamHtml } from '../utils/sanitizeHtml';
  import { toSteamImageProxyUrl, getSteamLogoUrl } from '../utils/mediaUtils';
  import {
    GameController as Gamepad2,
    HardDrive,
    MagnifyingGlass as Search,
    X,
    Folder,
    DownloadSimple as Download,
    Star,
    Calendar,
    User,
    SquaresFour as Layers,
    Buildings as Building2,
    Tag,
    Tag as Tags,
    Monitor,
    Play,
    Pause,
    HardDrives as Server,
    Disc,
    Cpu,
    CheckCircle as CheckCircle2,
    FolderOpen,
    FileText,
    ShieldCheck,
    PencilSimple as Edit3,
    ArrowsClockwise as RefreshCw,
    Link as Link2,
    LinkBreak as Unlink,
    ArrowSquareOut as ExternalLink,
    Check,
    CaretLeft as ChevronLeft,
    CaretRight as ChevronRight,
    FilmStrip as Film,
    Image as ImageIcon,
    ArrowsOut as Maximize2,
    ArrowsIn as Minimize2,
    CaretDown as ChevronDown,
    BookmarkSimple as Bookmark,
    BookmarkSimple as BookmarkCheck,
    Clock,
    Trash as Trash2,
    Copy,
    Gear as Settings,
    SteamLogo,
    UploadSimple,
    ThumbsUp,
    ThumbsDown,
    Smiley,
    ChatText
  } from 'phosphor-svelte';
  import VideoPlayer from './VideoPlayer.svelte';
  import type {
    GameEntity,
    GameVariant,
    SteamMovie,
    MediaItem,
    SteamCandidateItem,
    GamePageDetails,
    SteamAnonymizedReview,
    SteamReviewsResponse
  } from '../types/game';
  import { EventsOn, BrowserOpenURL } from '../wails/runtime';
  import * as AppAPI from '../../../bindings/gamevault/app';
  import { SetFavoriteStatus, RemoveFromFavorites, SetFavoriteLaunchConfig, SelectGameExeFile, LaunchGameWithCustomConfig, AddGameToSteam, CheckGameInSteam, RemoveGameFromSteam, GetTorrentSeedsBatch, GetSteamReviews, OpenURL } from '../../../bindings/gamevault/app';
  import { isPlaceholderTitle, cleanTorrentTitle, getDisplayTitle } from '../utils/titleUtils';
  import { parseDateToMs, getGameUpdatedTime } from '../utils/dateUtils';
  import { downloadsStore } from '../stores/downloads.svelte';
  import { themeStore } from '../stores/theme.svelte';
  import { setBoundedMap, setBoundedRecord } from '../utils/lruCache';
  import { formatSteamReviewBBCode, formatReviewDate } from '../utils/steamReviewFormatter';


  let {
    game = $bindable(null as GameEntity | null),
    downloadPath = '',
    isLoading = false,
    loadingStatusText = '',
    onStartDownload = (gameId: number, targetPath: string) => {},
    onSelectFolder = async (): Promise<string> => '',
    onSelectGenre = (genre: string) => {},
    onSelectTag = (tag: string) => {},
    onUpdateDownloadPath = (path: string) => {},
    favoriteItem = null as any
  } = $props();

  // Launch config modal state
  let isLaunchConfigOpen = $state<boolean>(false);
  let lcExePath = $state<string>('');
  let lcLaunchArgs = $state<string>('');
  let lcSaving = $state<boolean>(false);
  let lcSaveSuccess = $state<boolean>(false);
  let lcCandidates = $state<string[]>([]);
  let isScanningCandidates = $state<boolean>(false);

  // Synced local custom launch config (reacts even if favoriteItem is not passed as prop)
  let currentCustomExePath = $state<string>('');
  let currentLaunchArgs = $state<string>('');

  // Sync modal fields when favoriteItem or game changes
  $effect(() => {
    if (favoriteItem) {
      lcExePath = favoriteItem.customExePath || '';
      lcLaunchArgs = favoriteItem.launchArguments || '';
      currentCustomExePath = favoriteItem.customExePath || '';
      currentLaunchArgs = favoriteItem.launchArguments || '';
    } else if (game?.id) {
      const targetGame = pageDetails?.game || game;
      if (targetGame?.favoriteStatus) {
        const app = AppAPI as any;
        if (app && app.GetFavoriteLaunchConfig) {
          app.GetFavoriteLaunchConfig(targetGame.id).then((cfg: any) => {
            if (cfg && cfg.exePath) {
              lcExePath = cfg.exePath || '';
              lcLaunchArgs = cfg.launchArgs || '';
              currentCustomExePath = cfg.exePath || '';
              currentLaunchArgs = cfg.launchArgs || '';
            } else {
              currentCustomExePath = '';
              currentLaunchArgs = '';
            }
          }).catch(() => {});
        }
      } else {
        lcExePath = '';
        lcLaunchArgs = '';
        currentCustomExePath = '';
        currentLaunchArgs = '';
      }
    }
  });

  let hasCustomExe = $derived(!!(currentCustomExePath?.trim() || favoriteItem?.customExePath?.trim()));

  async function loadExeCandidates() {
    const curId = game?.id;
    if (!curId) return;
    isScanningCandidates = true;
    try {
      const app = AppAPI as any;
      if (app && app.FindGameExecutables) {
        const found = await app.FindGameExecutables(curId);
        if (Array.isArray(found)) {
          lcCandidates = found;
          if (!lcExePath && found.length === 1) {
            lcExePath = found[0];
          }
        }
      }
    } catch (e) {
      console.error('[GameDetailView] Failed to find executables:', e);
    } finally {
      isScanningCandidates = false;
    }
  }

  function openLaunchConfigModal() {
    isLaunchConfigOpen = true;
    loadExeCandidates();
  }

  async function handleBrowseExe() {
    const defaultDir = pageDetails?.localPath || '';
    const app = AppAPI as any;
    let path = '';
    if (app && app.SelectGameExeFile) {
      path = await app.SelectGameExeFile(defaultDir);
    } else {
      path = await SelectGameExeFile(defaultDir);
    }
    if (path) lcExePath = path;
  }

  async function handleSaveLaunchConfig(andLaunch = false) {
    if (!game) return;
    lcSaving = true;
    lcSaveSuccess = false;
    try {
      await SetFavoriteLaunchConfig(game.id, lcExePath.trim(), lcLaunchArgs.trim());
      currentCustomExePath = lcExePath.trim();
      currentLaunchArgs = lcLaunchArgs.trim();
      if (favoriteItem) {
        favoriteItem.customExePath = lcExePath.trim();
        favoriteItem.launchArguments = lcLaunchArgs.trim();
      }
      lcSaveSuccess = true;
      if (andLaunch) {
        isLaunchConfigOpen = false;
        await handleLaunchWithCustom();
      } else {
        setTimeout(() => {
          lcSaveSuccess = false;
          if (lcExePath.trim()) isLaunchConfigOpen = false;
        }, 800);
      }
    } catch (e) {
      console.error('[GameDetailView] Failed to save launch config:', e);
    } finally {
      lcSaving = false;
    }
  }

  let launchErrorFeedback = $state<string | null>(null);
  let launchErrorTimeout: any = null;

  function showLaunchError(msg: string) {
    launchErrorFeedback = msg;
    if (launchErrorTimeout) clearTimeout(launchErrorTimeout);
    launchErrorTimeout = setTimeout(() => {
      launchErrorFeedback = null;
    }, 4500);
  }

  async function handleLaunchWithCustom() {
    if (!game) return;
    try {
      try { localStorage.setItem('ducke_last_launched_game_id', String(game.id)); } catch {}
      await LaunchGameWithCustomConfig(game.id);
    } catch (err: any) {
      console.error('[GameDetailView] Failed to launch with custom config:', err);
      const errMsg = err?.message || String(err);
      showLaunchError(`Ошибка запуска: ${errMsg}`);
    }
  }

  async function handlePlayButtonClick() {
    if (isGameInFavorites) {
      if (!hasCustomExe) {
        openLaunchConfigModal();
        return;
      }
      await handleLaunchWithCustom();
      return;
    }

    if (hasCustomExe) {
      await handleLaunchWithCustom();
      return;
    }

    await handleLaunchGame();
  }

  // Steam integration state
  let isGameInSteam = $state<boolean>(false);
  let isAddingToSteam = $state<boolean>(false);

  async function checkSteamStatus() {
    const curGame = pageDetails?.game || game;
    if (!curGame?.id) {
      isGameInSteam = false;
      return;
    }
    try {
      isGameInSteam = await CheckGameInSteam(curGame.id);
    } catch {
      isGameInSteam = false;
    }
  }

  $effect(() => {
    const _id = game?.id;
    const _exe = currentCustomExePath;
    checkSteamStatus();
  });

  async function handleAddToSteam() {
    const curGame = pageDetails?.game || game;
    if (!curGame?.id) return;

    if (!hasCustomExe && !pageDetails?.localPath && !pageDetails?.isInstalled) {
      openLaunchConfigModal();
      showLaunchError('Сначала укажите исполняемый файл (.exe) игры в настройках');
      return;
    }

    isAddingToSteam = true;
    try {
      const res = await AddGameToSteam(curGame.id);
      isGameInSteam = true;
      if (res && res.message) {
        copiedTextFeedback = res.message;
        if (copiedTimeout) clearTimeout(copiedTimeout);
        copiedTimeout = setTimeout(() => {
          copiedTextFeedback = null;
        }, 5500);
      }
    } catch (err: any) {
      console.error('[GameDetailView] Failed to add game to Steam:', err);
      const errMsg = err?.message || String(err);
      if (errMsg.includes('.exe')) {
        openLaunchConfigModal();
      }
      showLaunchError(errMsg);
    } finally {
      isAddingToSteam = false;
    }
  }

  async function handleRemoveFromSteam() {
    const curGame = pageDetails?.game || game;
    if (!curGame?.id) return;
    try {
      await RemoveGameFromSteam(curGame.id);
      isGameInSteam = false;
      copiedTextFeedback = 'Ярлык удален из библиотеки Steam';
      if (copiedTimeout) clearTimeout(copiedTimeout);
      copiedTimeout = setTimeout(() => {
        copiedTextFeedback = null;
      }, 4000);
    } catch (err: any) {
      console.error('[GameDetailView] Failed to remove game from Steam:', err);
      showLaunchError(`Ошибка: ${err?.message || String(err)}`);
    }
  }



  let customDownloadPath = $state<string>('');
  let pageDetails = $state<GamePageDetails | null>(null);
  let isLoadingDetails = $state<boolean>(false);
  let activeTab = $state<'description' | 'info' | 'requirements' | 'specs' | 'reviews'>('description');
  let activeMediaIndex = $state<number>(0);
  let isHeroScrolledOut = $state<boolean>(false);
  let isLightboxOpen = $state<boolean>(false);
  let communityOnlyMode = $state<boolean>(false);
  let countryFilterActive = $state<boolean>(false);
  let allowExternalTrailer = $state<boolean>(false);

  // Steam Reviews state
  let steamReviews = $state<SteamAnonymizedReview[]>([]);
  let steamReviewsCursor = $state<string>('*');
  let steamReviewsHasMore = $state<boolean>(false);
  let steamReviewsTotal = $state<number>(0);
  let isLoadingReviews = $state<boolean>(false);
  let isLoadingMoreReviews = $state<boolean>(false);
  let reviewsError = $state<string>('');
  let reviewLanguage = $state<'russian' | 'all'>('russian');
  let expandedReviewIds = $state<Record<string, boolean>>({});
  let lastLoadedReviewsAppId = 0;

  function toggleReviewExpand(id: string) {
    expandedReviewIds[id] = !expandedReviewIds[id];
  }

  function handleOpenSteamStore() {
    const curGame = pageDetails?.game || game;
    const appId = curGame?.steamAppId;
    if (!appId || appId <= 0) return;
    const storeUrl = `https://store.steampowered.com/app/${appId}`;
    try {
      BrowserOpenURL(storeUrl);
    } catch {
      OpenURL(storeUrl);
    }
  }

  async function loadSteamReviews(reset = false, autoFallbackAll = false) {
    const curGame = pageDetails?.game || game;
    const appId = curGame?.steamAppId;
    if (!appId || appId <= 0) {
      steamReviews = [];
      steamReviewsHasMore = false;
      steamReviewsTotal = 0;
      isLoadingReviews = false;
      isLoadingMoreReviews = false;
      return;
    }

    if (reset) {
      steamReviewsCursor = '*';
      reviewsError = '';
      isLoadingReviews = true;
    } else {
      isLoadingMoreReviews = true;
    }

    try {
      let res: SteamReviewsResponse | null = await GetSteamReviews(appId, reset ? '*' : steamReviewsCursor, reviewLanguage);
      if (reset && autoFallbackAll && reviewLanguage === 'russian' && (!res?.reviews || res.reviews.length === 0)) {
        const allRes: SteamReviewsResponse | null = await GetSteamReviews(appId, '*', 'all');
        if (allRes?.reviews && allRes.reviews.length > 0) {
          reviewLanguage = 'all';
          res = allRes;
        }
      }
      if (res) {
        if (reset) {
          steamReviews = res.reviews || [];
        } else {
          const existingIds = new Set(steamReviews.map(r => r.id));
          const newOnes = (res.reviews || []).filter(r => !existingIds.has(r.id));
          steamReviews = [...steamReviews, ...newOnes];
        }
        steamReviewsCursor = res.cursor || '';
        steamReviewsHasMore = !!res.hasMore;
        steamReviewsTotal = res.totalReviews || steamReviews.length;
        lastLoadedReviewsAppId = appId;
      }
    } catch (e: any) {
      console.error('Failed to load Steam reviews:', e);
      if (reset) {
        lastLoadedReviewsAppId = 0;
        reviewsError = e?.message ? String(e.message) : 'Не удалось загрузить отзывы Steam';
      }
    } finally {
      isLoadingReviews = false;
      isLoadingMoreReviews = false;
    }
  }

  function handleLanguageChange(lang: 'russian' | 'all') {
    if (reviewLanguage === lang) return;
    reviewLanguage = lang;
    loadSteamReviews(true, false);
  }

  let reviewsDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    const curGame = pageDetails?.game || game;
    const currentAppId = curGame?.steamAppId || 0;
    if (reviewsDebounceTimer) {
      clearTimeout(reviewsDebounceTimer);
      reviewsDebounceTimer = null;
    }
    if (currentAppId > 0 && currentAppId !== lastLoadedReviewsAppId) {
      steamReviews = [];
      steamReviewsHasMore = false;
      steamReviewsTotal = 0;
      isLoadingReviews = true;
      reviewsDebounceTimer = setTimeout(() => {
        reviewsDebounceTimer = null;
        lastLoadedReviewsAppId = currentAppId;
        loadSteamReviews(true, true);
      }, 150);
      return () => {
        if (reviewsDebounceTimer) {
          clearTimeout(reviewsDebounceTimer);
          reviewsDebounceTimer = null;
        }
      };
    } else if (currentAppId <= 0 && lastLoadedReviewsAppId !== 0) {
      lastLoadedReviewsAppId = 0;
      steamReviews = [];
      steamReviewsHasMore = false;
      steamReviewsTotal = 0;
      isLoadingReviews = false;
    }
  });

  let imageLoadFailed = $state<Record<string, boolean>>({});
  let dynamicAccentColor = $state<string>(themeStore.accentHex);
  let coverColorCache = new Map<string, string>();
  let enrichingGameIds = new Set<number>();
  let isEnrichingCurrentGame = $state<boolean>(false);
  let movieOverrides = $state<Record<number, SteamMovie[]>>({});
  let screenshotViewport = $state<HTMLDivElement | null>(null);
  let isScreenshotFullscreen = $state<boolean>(false);
  let coverAspectRatio = $state<string | null>(null);
  let selectedVariantId = $state<number | null>(null);
  let isVariantDropdownOpen = $state<boolean>(false);
  let variantDropdownTriggerEl = $state<HTMLButtonElement | null>(null);
  let secondaryVariantDropdownTriggerEl = $state<HTMLButtonElement | null>(null);
  let variantDropdownContainerEl = $state<HTMLDivElement | null>(null);
  let variantSearchQuery = $state<string>('');
  let variantSortBy = $state<'default' | 'date' | 'seeds' | 'size'>('default');

  let currentGame = $derived(pageDetails?.game || game);

  let displayedVariants = $derived.by(() => {
    const list = currentGame?.variants ? [...currentGame.variants] : [];
    if (list.length === 0) return [];

    let filtered = list;
    if (variantSearchQuery.trim()) {
      const q = variantSearchQuery.toLowerCase().trim();
      filtered = filtered.filter((v: GameVariant) =>
        (v.rawName && v.rawName.toLowerCase().includes(q)) ||
        (v.torrentSource && v.torrentSource.toLowerCase().includes(q)) ||
        (v.version && v.version.toLowerCase().includes(q))
      );
    }

    if (variantSortBy === 'date') {
      filtered.sort((a: GameVariant, b: GameVariant) => {
        const da = getGameUpdatedTime(a);
        const db = getGameUpdatedTime(b);
        if (da !== db) return db - da;
        return (b.id || 0) - (a.id || 0);
      });
    } else if (variantSortBy === 'seeds') {
      filtered.sort((a: GameVariant, b: GameVariant) => {
        const sa = variantSeeds[a.id]?.seeders ?? -1;
        const sb = variantSeeds[b.id]?.seeders ?? -1;
        return sb - sa;
      });
    } else if (variantSortBy === 'size') {
      filtered.sort((a: GameVariant, b: GameVariant) => (b.sizeBytes || 0) - (a.sizeBytes || 0));
    }
    return filtered;
  });

  // Favorites backlog state
  let isFavoriteDropdownOpen = $state<boolean>(false);
  let favoriteDropdownContainerEl = $state<HTMLDivElement | null>(null);
  let favoriteDropdownTriggerEl = $state<HTMLButtonElement | null>(null);

  let torrentSourcesMap = $state<Record<string, string>>({});
  let copiedTextFeedback = $state<string | null>(null);
  let copiedTimeout: any = null;

  async function loadTorrentSourcesMap() {
    try {
      const app = AppAPI as any;
      if (app && app.GetTorrentSources) {
        const sources = await app.GetTorrentSources();
        if (Array.isArray(sources)) {
          const m: Record<string, string> = {};
          for (const s of sources) {
            if (s && s.id && s.name) {
              m[s.id] = s.name;
            }
          }
          torrentSourcesMap = m;
        }
      }
    } catch {}
  }

  function cleanSourceDisplayName(name: string): string {
    if (!name) return '';
    const firstPart = name.split('|')[0].trim();
    return firstPart || name;
  }

  function formatSourceName(rawSource: string | undefined): string {
    if (!rawSource) return '';
    const s = rawSource.trim();
    if (torrentSourcesMap[s]) {
      return cleanSourceDisplayName(torrentSourcesMap[s]);
    }
    if (s.startsWith('tsrc_')) {
      return 'Каталог торрентов';
    }
    return cleanSourceDisplayName(s);
  }

  function extractBtih(uriOrPath: string | undefined): string {
    if (!uriOrPath) return '';
    const m = uriOrPath.match(/urn:btih:([a-zA-Z0-9]{32,40})/i);
    if (m && m[1]) return m[1].toUpperCase();
    return '';
  }

  async function copyText(text: string, label: string) {
    if (!text) return;
    try {
      if (navigator?.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      copiedTextFeedback = label;
      clearTimeout(copiedTimeout);
      copiedTimeout = setTimeout(() => {
        copiedTextFeedback = null;
      }, 2000);
    } catch (err) {
      console.error('Failed to copy text:', err);
    }
  }

  let localFavoriteStatus = $state<string | null>(null);

  $effect(() => {
    const _ = game?.id;
    localFavoriteStatus = null;
  });

  let effectiveFavoriteStatus = $derived(
    localFavoriteStatus !== null
      ? localFavoriteStatus
      : (pageDetails?.game?.favoriteStatus || game?.favoriteStatus || '')
  );

  async function handleToggleFavoriteStatus(status: string) {
    const targetGame = pageDetails?.game || game;
    if (!targetGame?.id) return;
    try {
      isFavoriteDropdownOpen = false;
      await SetFavoriteStatus(targetGame.id, status);
      localFavoriteStatus = status;
      if (pageDetails?.game) {
        pageDetails.game.favoriteStatus = status;
      }
    } catch (e) {
      console.error('Failed to set favorite status:', e);
    }
  }

  async function handleRemoveFavorite() {
    const targetGame = pageDetails?.game || game;
    if (!targetGame?.id) return;
    try {
      isFavoriteDropdownOpen = false;
      await RemoveFromFavorites(targetGame.id);
      localFavoriteStatus = '';
      if (pageDetails?.game) {
        pageDetails.game.favoriteStatus = '';
      }
    } catch (e) {
      console.error('Failed to remove from favorites:', e);
    }
  }

  let activeVariant = $derived.by(() => {
    const vg = pageDetails?.game || game;
    if (!vg?.variants || vg.variants.length === 0) return null;
    return vg.variants.find((v) => v.id === selectedVariantId) || vg.variants[0];
  });

  let downloadSourceInfo = $derived.by(() => {
    const vg = pageDetails?.game || game;
    const v = activeVariant || vg;
    if (!v) return null;
    const hasTorrent = v.sourceType === 'torrent' || !!v.magnetUri || (v.uris && v.uris.some((u: string) => u.startsWith('magnet:')));
    const hasDDL = v.sourceType === 'ddl' || (v.hosters && v.hosters.length > 0) || (v.uris && v.uris.some((u: string) => u.startsWith('http://') || u.startsWith('https://')));
    const rawSrc = (v.torrentSource || '').trim();
    const resolvedName = formatSourceName(rawSrc);
    if (hasTorrent) {
      let displayName = 'Торрент';
      if (resolvedName) {
        if (resolvedName.toLowerCase().startsWith('торрент')) {
          displayName = resolvedName;
        } else if (resolvedName.includes('(') && resolvedName.endsWith(')')) {
          displayName = `Торрент: ${resolvedName}`;
        } else {
          displayName = `Торрент (${resolvedName})`;
        }
      }
      return {
        type: 'torrent',
        name: displayName,
        shortName: resolvedName || 'Торрент',
        hosters: v.hosters || [],
        badgeClass: 'bg-white/[0.04] border-white/10 text-subtle'
      };
    }
    if (hasDDL) {
      const hostersList = v.hosters && v.hosters.length > 0 ? v.hosters.join(', ') : 'Direct';
      return {
        type: 'ddl',
        name: resolvedName ? `${resolvedName} (${hostersList})` : `Файлообменники (${hostersList})`,
        shortName: 'DDL',
        hosters: v.hosters || [],
        badgeClass: 'bg-white/[0.04] border-white/10 text-subtle'
      };
    }
    return {
      type: 'ftp',
      name: 'FTP-сервер',
      shortName: 'FTP',
      hosters: [],
      badgeClass: 'bg-white/[0.04] border-white/10 text-subtle'
    };
  });

  let variantSeeds = $state<Record<number, { seeders: number; leechers: number; loading: boolean }>>({});
  let lastSeedsFetchedGameId = 0;

  function formatSeedsCount(seeds: number): string {
    return `${seeds}`;
  }

  async function loadTorrentSeedsForGame(g: GameEntity | null | undefined) {
    if (!g) return;
    const gid = g.id;

    const allVariants = (g.variants && g.variants.length > 0) ? g.variants : [g];
    const queries: { id: number; magnetUri: string }[] = [];

    for (const v of allVariants) {
      const magnet = v.magnetUri || (v.id === gid ? g.magnetUri : '') || '';
      const isTorrent = v.sourceType === 'torrent' || !!magnet;
      if (isTorrent && magnet) {
        queries.push({ id: v.id, magnetUri: magnet });
        if (!variantSeeds[v.id]) {
          variantSeeds[v.id] = { seeders: 0, leechers: 0, loading: true };
        }
      }
    }

    if (queries.length === 0) return;
    lastSeedsFetchedGameId = gid;

    try {
      const results = await GetTorrentSeedsBatch(queries as any);
      if (lastSeedsFetchedGameId === gid && results) {
        for (const [idStr, res] of Object.entries(results)) {
          if (!res) continue;
          const id = Number(idStr);
          variantSeeds[id] = {
            seeders: res.seeders || 0,
            leechers: res.leechers || 0,
            loading: false
          };
        }
      }
    } catch (err) {
      console.warn('[Seeds] Failed to fetch torrent seeds:', err);
      if (lastSeedsFetchedGameId === gid) {
        for (const q of queries) {
          if (variantSeeds[q.id]?.loading) {
            variantSeeds[q.id].loading = false;
          }
        }
      }
    }
  }

  $effect(() => {
    const vg = pageDetails?.game || game;
    if (vg?.id && vg.id !== lastSeedsFetchedGameId) {
      loadTorrentSeedsForGame(vg);
    }
  });

  let currentVariantSeedInfo = $derived.by(() => {
    const vg = pageDetails?.game || game;
    const v = activeVariant || vg;
    if (!v) return null;
    const isTorrent = v.sourceType === 'torrent' || !!v.magnetUri;
    if (!isTorrent) return null;
    return variantSeeds[v.id] || null;
  });

  $effect(() => {
    const vg = pageDetails?.game || game;
    if (vg?.variants && vg.variants.length > 0) {
      if (!selectedVariantId || !vg.variants.some((v) => v.id === selectedVariantId)) {
        selectedVariantId = vg.variants[0].id;
      }
    }
  });

  function handleWindowPointerDown(e: PointerEvent) {
    const target = e.target as Node | null;
    if (!target) return;
    if (isVariantDropdownOpen) {
      if (
        !variantDropdownContainerEl?.contains(target) &&
        !variantDropdownTriggerEl?.contains(target) &&
        !secondaryVariantDropdownTriggerEl?.contains(target)
      ) {
        isVariantDropdownOpen = false;
      }
    }
    if (isFavoriteDropdownOpen) {
      if (!favoriteDropdownContainerEl?.contains(target) && !favoriteDropdownTriggerEl?.contains(target)) {
        isFavoriteDropdownOpen = false;
      }
    }
  }

  // Steam metadata search modal state
  let isSteamModalOpen = $state<boolean>(false);
  let steamSearchTerm = $state<string>('');
  let steamCandidates = $state<SteamCandidateItem[]>([]);
  let isSearchingSteam = $state<boolean>(false);
  let directAppIdInput = $state<string>('');
  let isSavingSteam = $state<boolean>(false);

  $effect(() => {
    if (downloadPath) {
      customDownloadPath = downloadPath;
    }
  });

  // Calculate contrast text color for accent
  function getContrastTextColor(colorStr: string): string {
    let r = 102, g = 192, b = 244;
    if (!colorStr) return '#000000';
    if (colorStr.startsWith('#')) {
      const hex = colorStr.replace('#', '');
      if (hex.length === 3) {
        r = parseInt(hex[0] + hex[0], 16);
        g = parseInt(hex[1] + hex[1], 16);
        b = parseInt(hex[2] + hex[2], 16);
      } else if (hex.length >= 6) {
        r = parseInt(hex.slice(0, 2), 16);
        g = parseInt(hex.slice(2, 4), 16);
        b = parseInt(hex.slice(4, 6), 16);
      }
    } else if (colorStr.startsWith('rgb')) {
      const matches = colorStr.match(/\d+/g);
      if (matches && matches.length >= 3) {
        r = parseInt(matches[0], 10);
        g = parseInt(matches[1], 10);
        b = parseInt(matches[2], 10);
      }
    }
    const yiq = (r * 299 + g * 587 + b * 114) / 1000;
    return yiq >= 135 ? '#000000' : '#ffffff';
  }

  let dynamicAccentTextColor = $derived.by(() => getContrastTextColor(dynamicAccentColor));

  // Determine if cover is landscape
  let isCoverLandscape = $derived.by(() => {
    if (coverAspectRatio) {
      const parts = coverAspectRatio.split('/');
      if (parts.length === 2) {
        const w = parseFloat(parts[0]);
        const h = parseFloat(parts[1]);
        if (w && h && (w / h) > 1.15) return true;
      }
    }
    return false;
  });

  // --------------------------------------------------------------------------
  // Game Switch & Data Loading Architecture
  // --------------------------------------------------------------------------
  let lastGameId: number | null = null;
  let isSwitching = $state<boolean>(false);
  let switchSequence = 0;
  let switchTimeout: any = null;
  let scrollContainer = $state<HTMLDivElement | null>(null);
  let isMounted = true;

  // In-memory cache for fast back-and-forth switching between recently viewed games
  const pageDetailsCache = new Map<number, GamePageDetails>();

  onDestroy(() => {
    isMounted = false;
    clearTimeout(switchTimeout);
  });

  function createInitialPageDetails(g: GameEntity): GamePageDetails {
    return {
      game: g,
      downloadStatus: 'none',
      downloadProgress: undefined,
      localPath: '',
      isInstalled: false,
      logoUrl: '',
      bannerUrl: g.backgroundImage || g.headerImage || '',
      coverUrl: g.capsuleImage || '',
      backgroundUrl: g.backgroundImage || ''
    };
  }

  // Orchestrated game data switch whenever the selected game changes
  $effect(() => {
    const curId = game?.id;
    if (!curId || !game) {
      pageDetails = null;
      isSwitching = false;
      lastGameId = null;
      return;
    }

    if (curId !== lastGameId) {
      const prevId = lastGameId;
      lastGameId = curId;
      lastSeedsFetchedGameId = 0;
      const seq = ++switchSequence;

      // 1. Reset all interactive view state for the new game immediately
      activeMediaIndex = 0;
      isHeroScrolledOut = false;
      isLightboxOpen = false;
      allowExternalTrailer = false;
      activeTab = 'description';
      coverAspectRatio = null;
      isDescriptionExpanded = false;
      isDescriptionOverflowing = false;

      // Retain previously selected variant if present in the new variants list (e.g. after release merge)
      if (game.variants && game.variants.length > 0) {
        if (selectedVariantId && game.variants.some((v) => v.id === selectedVariantId)) {
          // Keep current selectedVariantId
        } else if (prevId && game.variants.some((v) => v.id === prevId)) {
          selectedVariantId = prevId;
        } else {
          selectedVariantId = game.variants[0].id;
        }
      } else {
        selectedVariantId = curId;
      }
      isVariantDropdownOpen = false;
      isFavoriteDropdownOpen = false;

      // 2. Reset scroll position to top
      if (scrollContainer) {
        scrollContainer.scrollTop = 0;
      }

      // 3. Populate immediate baseline data (from cache or game entity) to avoid showing stale data
      if (pageDetailsCache.has(curId)) {
        const cached = pageDetailsCache.get(curId)!;
        setBoundedMap(pageDetailsCache, curId, cached, 25);
        pageDetails = cached;
        isSwitching = false;
        isLoadingDetails = false;
      } else {
        pageDetails = createInitialPageDetails(game);
        // Show lightweight transition skeleton only if the game has no rich metadata yet
        const hasRichData = !!(game.shortDescription || game.detailedDescription || (game.screenshots && game.screenshots.length > 0));
        if (!hasRichData) {
          isSwitching = true;
          clearTimeout(switchTimeout);
          switchTimeout = setTimeout(() => {
            if (isMounted && seq === switchSequence) {
              isSwitching = false;
            }
          }, 150);
        } else {
          isSwitching = false;
        }
      }

      // 4. Launch coordinated background loaders for this game
      fetchGamePageDetails(curId, seq);
      resolveAccentColor(game, seq);
      resolveMoviesIfNeeded(game, seq);
      triggerPriorityEnrichmentIfNeeded(game, curId, seq);
    }
  });

  async function fetchGamePageDetails(gameId: number, seq: number) {
    if (!isMounted) return;
    isLoadingDetails = true;

    try {
      const app = AppAPI as any;
      if (!app) return;

      let res: GamePageDetails | null = null;
      if (typeof app.GetGamePageDetails === 'function') {
        res = await app.GetGamePageDetails(gameId);
      } else if (typeof app.GetGameDetails === 'function') {
        const details = await app.GetGameDetails(gameId);
        if (details) {
          res = {
            game: details,
            downloadStatus: 'none',
            downloadProgress: undefined,
            localPath: '',
            isInstalled: false,
            logoUrl: '',
            bannerUrl: '',
            coverUrl: '',
            backgroundUrl: ''
          };
        }
      }

      // Verify sequence token and mount state before applying
      if (!isMounted || seq !== switchSequence) return;

      if (res) {
        setBoundedMap(pageDetailsCache, gameId, res, 25);
        pageDetails = res;
        if (res.game) {
          loadTorrentSeedsForGame(res.game);
          resolveMoviesIfNeeded(res.game, seq);
        }
      }
    } catch (err) {
      console.error('[GameDetailView] Failed to get game page details:', err);
    } finally {
      if (isMounted && seq === switchSequence) {
        isLoadingDetails = false;
        isSwitching = false;
      }
    }
  }

  function resolveAccentColor(g: GameEntity, seq: number) {
    const coverUrl = getPrimaryCoverUrl(g);
    if (!coverUrl) {
      dynamicAccentColor = themeStore.accentHex;
      return;
    }

    if (coverColorCache.has(coverUrl)) {
      dynamicAccentColor = coverColorCache.get(coverUrl)!;
      return;
    }

    const app = AppAPI as any;
    if (app && app.ExtractDominantColor) {
      app.ExtractDominantColor(coverUrl).then((color: string) => {
        if (isMounted && seq === switchSequence && color) {
          dynamicAccentColor = color;
          coverColorCache.set(coverUrl, color);
        }
      }).catch(() => {});
    }
  }

  function resolveMoviesIfNeeded(g: GameEntity, seq: number) {
    if (!g.steamAppId || g.steamAppId <= 0) return;

    const currentMovies = movieOverrides[g.id] || pageDetails?.game?.movies || g.movies || [];
    const hasValidHls = currentMovies.some((m) => m.hls && m.hls.trim() !== '');
    if (hasValidHls) return;

    const app = AppAPI as any;
    if (app && app.GetGameMovies) {
      app.GetGameMovies(g.steamAppId).then((freshMovies: SteamMovie[]) => {
        if (isMounted && seq === switchSequence && freshMovies && freshMovies.length > 0) {
          movieOverrides = setBoundedRecord(movieOverrides, g.id, freshMovies, 20);
        }
      }).catch(() => {});
    }
  }

  function triggerPriorityEnrichmentIfNeeded(g: GameEntity, curId: number, seq: number) {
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

    const app = AppAPI as any;
    if (app && app.EnrichGameNow) {
      app.EnrichGameNow(curId).then((enriched: any) => {
        enrichingGameIds.delete(curId);
        if (isMounted && seq === switchSequence) {
          isEnrichingCurrentGame = false;
          if (enriched) {
            fetchGamePageDetails(curId, seq);
          }
        }
      }).catch(() => {
        enrichingGameIds.delete(curId);
        if (isMounted && seq === switchSequence) {
          isEnrichingCurrentGame = false;
        }
      });
    } else {
      isEnrichingCurrentGame = false;
    }
  }



  function formatSizeDisplay(g: GameEntity | null): string {
    if (!g) return '';
    if (g.sizeDisplay && g.sizeDisplay.trim() !== '' && g.sizeDisplay.toLowerCase() !== 'unknown') {
      return g.sizeDisplay;
    }
    if (g.sizeBytes && g.sizeBytes > 0) {
      const gb = g.sizeBytes / (1024 * 1024 * 1024);
      if (gb >= 1) return `${gb.toFixed(1)} GB`;
      const mb = g.sizeBytes / (1024 * 1024);
      return `${mb.toFixed(0)} MB`;
    }
    return '';
  }

  function isHorizontalAsset(url: string): boolean {
    if (!url) return false;
    return /capsule_231x87|capsule_616x353|capsule_467x181|header\.jpg|header_alt/i.test(url);
  }

  function getHeaderBannerUrl(g: GameEntity | null): string {
    if (!g) return '';
    if (g.steamAppId && g.steamAppId > 0) {
      const header = toSteamImageProxyUrl(
        `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg`,
        g.steamAppId,
        'header'
      );
      if (header && !imageLoadFailed[header]) return header;
    }
    if (g.headerImage && !imageLoadFailed[g.headerImage]) return g.headerImage;
    if (pageDetails?.bannerUrl && !imageLoadFailed[pageDetails.bannerUrl]) return pageDetails.bannerUrl;
    if (g.capsuleImage && !imageLoadFailed[g.capsuleImage]) return g.capsuleImage;
    return getPrimaryCoverUrl(g);
  }

  function getPrimaryCoverUrl(g: GameEntity | null): string {
    if (!g) return '';
    if (pageDetails?.coverUrl && !imageLoadFailed[pageDetails.coverUrl]) {
      return pageDetails.coverUrl;
    }
    if (g.capsuleImage && !isHorizontalAsset(g.capsuleImage) && !imageLoadFailed[g.capsuleImage]) {
      return g.capsuleImage;
    }
    if (g.steamAppId && g.steamAppId > 0) {
      const libUrl = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_600x900.jpg`;
      if (!imageLoadFailed[libUrl]) return libUrl;
      const akamaiUrl = `https://steamcdn-a.akamaihd.net/steam/apps/${g.steamAppId}/library_600x900.jpg`;
      if (!imageLoadFailed[akamaiUrl]) return akamaiUrl;
    }
    if (g.capsuleImage && !imageLoadFailed[g.capsuleImage]) return g.capsuleImage;
    if (g.headerImage && !imageLoadFailed[g.headerImage]) return g.headerImage;
    return '';
  }

  function getHeroBackgroundUrl(g: GameEntity | null): string {
    if (!g) return '';
    if (g.steamAppId && g.steamAppId > 0) {
      const heroUrl = toSteamImageProxyUrl(
        `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/library_hero.jpg`,
        g.steamAppId,
        'background'
      );
      if (heroUrl && !imageLoadFailed[heroUrl]) return heroUrl;
    }
    if (pageDetails?.backgroundUrl && !imageLoadFailed[pageDetails.backgroundUrl]) {
      return pageDetails.backgroundUrl;
    }
    if (g.backgroundImage && !imageLoadFailed[g.backgroundImage]) {
      return g.backgroundImage;
    }
    if (g.steamAppId && g.steamAppId > 0) {
      const v6b = toSteamImageProxyUrl(
        `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg`,
        g.steamAppId,
        'background'
      );
      if (v6b && !imageLoadFailed[v6b]) return v6b;
      const pageBg = toSteamImageProxyUrl(
        `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page.bg.jpg`,
        g.steamAppId,
        'background'
      );
      if (pageBg && !imageLoadFailed[pageBg]) return pageBg;
    }
    if (g.headerImage && !imageLoadFailed[g.headerImage]) {
      return g.headerImage;
    }
    if (g.screenshots && g.screenshots.length > 0 && !imageLoadFailed[g.screenshots[0]]) {
      return g.screenshots[0];
    }
    return '';
  }

  // Unified Media List
  let mediaList = $derived.by<MediaItem[]>(() => {
    if (!game) return [];
    const items: MediaItem[] = [];

    const effectiveMovies =
      (game.id && movieOverrides[game.id]) ||
      (pageDetails?.game?.movies && pageDetails.game.movies.length > 0 ? pageDetails.game.movies : game.movies);
    if (effectiveMovies && effectiveMovies.length > 0) {
      for (const m of effectiveMovies) {
        let hls = m.hls || '';
        let mp4 = m.mp4 || '';
        let webm = m.webm || '';
        let thumb = m.thumbnail || '';

        if (hls) {
          hls = hls.replace(/^http:\/\//i, 'https://')
                   .replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
        }
        if (mp4) {
          mp4 = mp4.replace(/^http:\/\//i, 'https://')
                   .replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
          if (mp4.includes('/apps/') && mp4.includes('movie_max.mp4') && hls) mp4 = '';
        }
        if (webm) {
          webm = webm.replace(/^http:\/\//i, 'https://')
                     .replace(/video\.fastly\.steamstatic\.com/gi, 'video.akamai.steamstatic.com');
        }
        if (thumb) {
          thumb = thumb.trim().replace(/^http:\/\//i, 'https://');
          if (thumb.startsWith('//')) {
            thumb = 'https:' + thumb;
          } else if (!thumb.startsWith('https://')) {
            thumb = `https://shared.steamstatic.com/store_item_assets/steam/apps/${game.steamAppId || ''}/${thumb.replace(/^\//, '')}`;
          }
          thumb = thumb.replace(/shared\.fastly\.steamstatic\.com/gi, 'shared.steamstatic.com')
                       .replace(/shared\.akamai\.steamstatic\.com/gi, 'shared.steamstatic.com');
          thumb = toSteamImageProxyUrl(thumb, game.steamAppId, 'screenshot') || thumb;
        }

        if (hls || mp4 || webm || thumb) {
          items.push({
            type: 'video',
            id: m.id || items.length,
            name: m.name || 'Трейлер',
            thumbnail: thumb,
            mp4,
            webm,
            hls
          });
        }
      }
    }

    const currentScreenshots = (pageDetails?.game?.screenshots && pageDetails.game.screenshots.length > 0)
      ? pageDetails.game.screenshots
      : (game.screenshots || []);

    if (currentScreenshots && currentScreenshots.length > 0) {
      for (let i = 0; i < currentScreenshots.length; i++) {
        const rawUrl = typeof currentScreenshots[i] === 'string' ? currentScreenshots[i] : (currentScreenshots[i] as any)?.url;
        if (rawUrl) {
          const normalizedShot = rawUrl.replace(/^http:\/\//i, 'https://');
          items.push({
            type: 'image',
            id: i,
            name: `Скриншот ${i + 1}`,
            url: toSteamImageProxyUrl(normalizedShot, game.steamAppId, 'screenshot') || normalizedShot
          });
        }
      }
    }

    return items;
  });

  let activeMedia = $derived.by<MediaItem | null>(() => {
    if (!mediaList || mediaList.length === 0) return null;
    const idx = Math.min(Math.max(0, activeMediaIndex), mediaList.length - 1);
    return mediaList[idx];
  });

  function nextMedia() {
    if (mediaList.length === 0) return;
    activeMediaIndex = (activeMediaIndex + 1) % mediaList.length;
  }

  function prevMedia() {
    if (mediaList.length === 0) return;
    activeMediaIndex = (activeMediaIndex - 1 + mediaList.length) % mediaList.length;
  }

  function toggleScreenshotFullscreen() {
    if (!screenshotViewport) return;
    if (!document.fullscreenElement) {
      screenshotViewport.requestFullscreen?.().catch(console.error);
    } else {
      document.exitFullscreen?.().catch(console.error);
    }
  }

  function onCoverLoaded(img: HTMLImageElement) {
    if (img && img.naturalWidth > 0 && img.naturalHeight > 0) {
      coverAspectRatio = `${img.naturalWidth} / ${img.naturalHeight}`;
    }
    extractColorFromImgElement(img);
  }

  async function extractColorFromImgElement(img: HTMLImageElement) {
    if (!img) return;
    const src = img.src;
    if (!src) return;

    if (coverColorCache.has(src)) {
      dynamicAccentColor = coverColorCache.get(src)!;
      return;
    }

    try {
      const canvas = document.createElement('canvas');
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new Error('no canvas ctx');
      canvas.width = 48;
      canvas.height = 48;
      ctx.drawImage(img, 0, 0, 48, 48);
      const data = ctx.getImageData(0, 0, 48, 48).data;

      let bestColor = themeStore.accentHex;
      let maxScore = -1;
      let rSum = 0, gSum = 0, bSum = 0, count = 0;

      for (let i = 0; i < data.length; i += 16) {
        const r = data[i];
        const g = data[i + 1];
        const b = data[i + 2];
        const a = data[i + 3];

        if (a < 180) continue;
        const brightness = (r * 299 + g * 587 + b * 114) / 1000;
        if (brightness < 35 || brightness > 235) continue;

        const max = Math.max(r, g, b);
        const min = Math.min(r, g, b);
        const delta = max - min;
        const saturation = max === 0 ? 0 : delta / max;

        const score = saturation * 2.5 + (1 - Math.abs(brightness - 140) / 140);
        if (score > maxScore && saturation > 0.22) {
          maxScore = score;
          bestColor = `rgb(${r}, ${g}, ${b})`;
        }
        rSum += r;
        gSum += g;
        bSum += b;
        count++;
      }

      let chosen = themeStore.accentHex;
      if (maxScore > 0.5) {
        chosen = bestColor;
      } else if (count > 0) {
        chosen = `rgb(${Math.round(rSum / count)}, ${Math.round(gSum / count)}, ${Math.round(bSum / count)})`;
      }

      dynamicAccentColor = chosen;
      coverColorCache.set(src, chosen);
    } catch {
      try {
        const app = AppAPI as any;
        if (app && app.ExtractDominantColor) {
          const color = await app.ExtractDominantColor(src);
          if (color) {
            dynamicAccentColor = color;
            coverColorCache.set(src, color);
          }
        }
      } catch {
        dynamicAccentColor = themeStore.accentHex;
      }
    }
  }

  function formatReviewsCount(count: number): string {
    if (!count || count <= 0) return '0 обзоров';
    const n = Math.abs(count) % 100;
    const n1 = n % 10;
    let word = 'обзоров';
    if (n > 10 && n < 20) {
      word = 'обзоров';
    } else if (n1 > 1 && n1 < 5) {
      word = 'обзора';
    } else if (n1 === 1) {
      word = 'обзор';
    }
    return `${count.toLocaleString('ru-RU')} ${word}`;
  }

  async function handleBrowseFolder() {
    let selected = await onSelectFolder();
    if (selected) {
      if (/^[a-zA-Z]:\\?$/.test(selected)) {
        selected = `${selected[0].toUpperCase()}:\\Ducke`;
      }
      customDownloadPath = selected;
      onUpdateDownloadPath(selected);
    }
  }

  async function handleLaunchGame() {
    if (!game) return;
    try {
      try { localStorage.setItem('ducke_last_launched_game_id', String(game.id)); } catch {}
      const app = AppAPI as any;
      if (app && app.LaunchGameByGameID) {
        await app.LaunchGameByGameID(game.id);
      } else if (app && app.OpenGameFolder) {
        await app.OpenGameFolder(game.id);
      }
    } catch (err: any) {
      console.error('[GameDetailView] Failed to launch game:', err);
      const errMsg = err?.message || String(err);
      showLaunchError(`Ошибка запуска: ${errMsg}`);
    }
  }

  async function handleOpenFolder() {
    if (!game) return;
    try {
      const app = AppAPI as any;
      if (app && app.OpenGameFolder) {
        await app.OpenGameFolder(game.id);
      }
    } catch (err) {
      console.error('[GameDetailView] Failed to open game folder:', err);
    }
  }

  // Steam candidate search modal helpers
  function closeSteamModal() {
    if (isSteamModalOpen) {
      isSteamModalOpen = false;
      window.dispatchEvent(new CustomEvent('app:modal-closed'));
    }
  }

  async function openSteamModal(g: GameEntity) {
    const raw = g.steamTitle || (g as any).searchTitle || (g as any).cleanTitle || getDisplayTitle(g) || '';
    const cleaned = raw
      .replace(/\[.*?\]|\(.*?\)|[\{\}]/g, ' ')
      .replace(/\b(v\s*\d+([._\s]\d+)*|build\s*\d+|patch\s*\d+|update\s*\d+)\b/gi, ' ')
      .replace(/\b(19[7-9]\d|20[0-3]\d)\b/g, ' ')
      .replace(/\s+/g, ' ')
      .trim();
    steamSearchTerm = cleaned || raw;
    directAppIdInput = (g.steamAppId && g.steamAppId > 0) ? String(g.steamAppId) : '';
    steamCandidates = [];
    isSteamModalOpen = true;
    window.dispatchEvent(new CustomEvent('app:modal-opened'));
    await performSteamSearch(true);
  }

  async function performSteamSearch(autoLinkExact = false) {
    const cleanQuery = (steamSearchTerm || '')
      .replace(/^[\{\[\(]\s*(linux|win|windows|mac|macos|pc|gog|steam|portable|repack|native|unpack|unpacked)\s*[\}\]\)]\s*/gi, '')
      .replace(/\s*[\{\[\(]\s*(linux|win|windows|mac|macos|pc|gog|steam|portable|repack|native|unpack|unpacked)\s*[\}\]\)]$/gi, '')
      .replace(/[\{\}]/g, '')
      .trim();

    if (!cleanQuery) return;
    isSearchingSteam = true;
    try {
      const app = AppAPI as any;
      if (app && app.SearchSteamCandidates) {
        const results = await app.SearchSteamCandidates(cleanQuery);
        steamCandidates = (results as SteamCandidateItem[]) || [];

        // Automatically link if exact 100% (or score >= 0.95) match found on initial auto-search
        if (autoLinkExact && steamCandidates.length > 0 && steamCandidates[0].score >= 0.95 && (!game?.steamAppId || game.steamAppId <= 0)) {
          await handleLinkAppId(steamCandidates[0].appId);
          return;
        }
      } else {
        steamCandidates = [];
      }
    } catch (err) {
      console.error('Failed to search Steam:', err);
      steamCandidates = [];
    } finally {
      isSearchingSteam = false;
    }
  }

  async function handleLinkAppId(appId: number) {
    if (!game) return;
    isSavingSteam = true;
    try {
      const app = AppAPI as any;
      if (app && app.UpdateSteamAppID) {
        await app.UpdateSteamAppID(game.id, appId);
      }
      closeSteamModal();
      switchSequence++;
      fetchGamePageDetails(game.id, switchSequence);
    } catch (err) {
      console.error('Failed to link steam AppID:', err);
    } finally {
      isSavingSteam = false;
    }
  }

  async function handleApplyDirectAppId() {
    if (!game) return;
    const cleanId = directAppIdInput.trim().replace(/\D/g, '');
    const num = parseInt(cleanId, 10);
    if (!isNaN(num) && num > 0) {
      await handleLinkAppId(num);
    }
  }

  async function handleUnlinkMetadata() {
    if (!game) return;
    isSavingSteam = true;
    try {
      const app = AppAPI as any;
      if (app && app.ResetGameMetadata) {
        await app.ResetGameMetadata(game.id);
      } else if (app && app.UpdateSteamAppID) {
        await app.UpdateSteamAppID(game.id, 0);
      }
      isSteamModalOpen = false;
      switchSequence++;
      fetchGamePageDetails(game.id, switchSequence);
    } catch (err) {
      console.error('Failed to unlink metadata:', err);
    } finally {
      isSavingSteam = false;
    }
  }

  function openMediaLightbox() {
    if (activeMedia?.type === 'image') {
      isLightboxOpen = true;
      window.dispatchEvent(new CustomEvent('app:modal-opened'));
    }
  }

  function closeMediaLightbox() {
    if (isLightboxOpen) {
      isLightboxOpen = false;
      window.dispatchEvent(new CustomEvent('app:modal-closed'));
    }
  }

  function scrollToTop() {
    scrollContainer?.scrollTo({ top: 0, behavior: 'smooth' });
  }

  function formatReleaseYearShort(raw: string | undefined): string {
    if (!raw) return '';
    const m = raw.match(/\b(19|20)\d{2}\b/);
    return m ? m[0] : raw.trim();
  }

  function padIndex(n: number): string {
    return n < 10 ? `0${n}` : `${n}`;
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      if (isLightboxOpen) {
        e.preventDefault();
        e.stopPropagation();
        closeMediaLightbox();
        return;
      }
      if (isLaunchConfigOpen) {
        e.preventDefault();
        e.stopPropagation();
        isLaunchConfigOpen = false;
        return;
      }
      if (isSteamModalOpen) {
        e.preventDefault();
        e.stopPropagation();
        closeSteamModal();
        return;
      }
      if (isVariantDropdownOpen) {
        e.preventDefault();
        e.stopPropagation();
        isVariantDropdownOpen = false;
        return;
      }
      if (isFavoriteDropdownOpen) {
        e.preventDefault();
        e.stopPropagation();
        isFavoriteDropdownOpen = false;
        return;
      }
    }
    if (e.target && (e.target as HTMLElement).tagName === 'INPUT') return;
    if (e.key === 'ArrowRight' || e.key === 'KeyD') {
      nextMedia();
    } else if (e.key === 'ArrowLeft' || e.key === 'KeyA') {
      prevMedia();
    }
  }

  let availableSubTabs = $derived.by<('description' | 'info' | 'requirements' | 'specs' | 'reviews')[]>(() => {
    const g = pageDetails?.game || game;
    const tabs: ('description' | 'info' | 'requirements' | 'specs' | 'reviews')[] = ['description'];
    if (g?.steamAppId && g.steamAppId > 0) {
      tabs.push('reviews');
    }
    if (g?.pcRequirements) {
      tabs.push('requirements');
    }
    tabs.push('specs');
    return tabs;
  });

  function cycleSubTab(direction: 'PREV' | 'NEXT') {
    const tabs = availableSubTabs;
    const idx = tabs.indexOf(activeTab);
    if (idx === -1) {
      activeTab = tabs[0];
      return;
    }
    if (direction === 'NEXT') {
      activeTab = tabs[(idx + 1) % tabs.length];
    } else {
      activeTab = tabs[(idx - 1 + tabs.length) % tabs.length];
    }
  }

  onMount(() => {
    window.addEventListener('keydown', handleWindowKeyDown);
    window.addEventListener('pointerdown', handleWindowPointerDown, true);

    const app = AppAPI as any;
    if (app && typeof app.GetSettings === 'function') {
      app.GetSettings().then((st: any) => {
        if (!isMounted || !st) return;
        communityOnlyMode = !!st?.metadataP2p?.communityOnly;
        countryFilterActive = Array.isArray(st?.torrentAllowedCountries) && st.torrentAllowedCountries.length > 0;
      }).catch(() => {});
    }

    const onFsChange = () => {
      isScreenshotFullscreen = document.fullscreenElement === screenshotViewport;
    };
    document.addEventListener('fullscreenchange', onFsChange);

    const onGalleryPrev = () => prevMedia();
    const onGalleryNext = () => nextMedia();
    const onSubTabPrev = (e: Event) => {
      e.preventDefault();
      cycleSubTab('PREV');
    };
    const onSubTabNext = (e: Event) => {
      e.preventDefault();
      cycleSubTab('NEXT');
    };
    const onModalClose = () => {
      if (document.fullscreenElement) {
        document.exitFullscreen?.().catch(console.error);
      } else if (isLightboxOpen) {
        closeMediaLightbox();
      } else if (isLaunchConfigOpen) {
        isLaunchConfigOpen = false;
      } else if (isSteamModalOpen) {
        closeSteamModal();
      } else if (isVariantDropdownOpen) {
        isVariantDropdownOpen = false;
      }
    };

    window.addEventListener('app:gallery-prev', onGalleryPrev);
    window.addEventListener('app:gallery-next', onGalleryNext);
    window.addEventListener('app:subtab-prev', onSubTabPrev);
    window.addEventListener('app:subtab-next', onSubTabNext);
    window.addEventListener('app:modal-close', onModalClose);

    // Runtime events
    const unsubProgress = EventsOn('download:progress', (event: any) => {
      if (!isMounted || !event) return;
      const cur = pageDetails?.game || game;
      if (cur) {
        const matches = event.gameId === cur.id || (cur.variants && cur.variants.some((v: any) => v.id === event.gameId));
        if (matches && pageDetails) {
          pageDetails.downloadStatus = event.status;
          pageDetails.downloadProgress = event;
          if (event.status === 'completed') {
            pageDetails.isInstalled = true;
          } else if (event.status === 'cancelled' || event.status === 'failed') {
            pageDetails.isInstalled = false;
          }
        }
      }
    });

    const unsubDownloadsUpdated = EventsOn('downloads:updated', () => {
      if (!isMounted) return;
      const curId = game?.id;
      if (curId) {
        pageDetailsCache.delete(curId);
        fetchGamePageDetails(curId, switchSequence);
      }
    });

    const unsubReviews = EventsOn('game:reviews-updated', (event: any) => {
      if (!isMounted) return;
      if (!event || !game) return;
      if (event.gameId === game.id || (event.steamAppId > 0 && event.steamAppId === game.steamAppId)) {
        if (pageDetails?.game) {
          pageDetails.game.reviewScoreDesc = event.reviewScoreDesc;
          pageDetails.game.reviewPercent = event.reviewPercent;
          pageDetails.game.totalReviews = event.totalReviews;
        }
      }
    });

    const unsubEnriched = EventsOn('game:enriched', (enrichedGame: any) => {
      if (!isMounted || !enrichedGame) return;
      const targetId = game?.id;
      if (
        targetId &&
        (enrichedGame.id === targetId ||
         (enrichedGame.steamAppId > 0 && enrichedGame.steamAppId === game?.steamAppId) ||
         (game?.variants && game.variants.some((v: any) => v.id === enrichedGame.id)))
      ) {
        enrichingGameIds.delete(targetId);
        enrichingGameIds.delete(enrichedGame.id);
        isEnrichingCurrentGame = false;
        if (pageDetails) {
          pageDetails.game = { ...pageDetails.game, ...enrichedGame };
          setBoundedMap(pageDetailsCache, targetId, pageDetails, 25);
        }
        if (game) {
          game = { ...game, ...enrichedGame };
        }
        resolveAccentColor(enrichedGame, switchSequence);
        resolveMoviesIfNeeded(enrichedGame, switchSequence);
      }
    });

    loadTorrentSourcesMap();
    const unsubTorrents = EventsOn('torrents:updated', () => {
      loadTorrentSourcesMap();
    });

    return () => {
      isMounted = false;
      clearTimeout(switchTimeout);
      clearTimeout(copiedTimeout);
      window.removeEventListener('keydown', handleWindowKeyDown);
      window.removeEventListener('pointerdown', handleWindowPointerDown, true);
      document.removeEventListener('fullscreenchange', onFsChange);
      window.removeEventListener('app:gallery-prev', onGalleryPrev);
      window.removeEventListener('app:gallery-next', onGalleryNext);
      window.removeEventListener('app:subtab-prev', onSubTabPrev);
      window.removeEventListener('app:subtab-next', onSubTabNext);
      window.removeEventListener('app:modal-close', onModalClose);
      if (typeof unsubProgress === 'function') unsubProgress();
      if (typeof unsubDownloadsUpdated === 'function') unsubDownloadsUpdated();
      if (typeof unsubReviews === 'function') unsubReviews();
      if (typeof unsubEnriched === 'function') unsubEnriched();
      if (typeof unsubTorrents === 'function') unsubTorrents();
    };
  });

  let hasSteamMetadata = $derived.by(() => {
    const g = pageDetails?.game || game;
    if (!g) return false;
    return !!(
      (g.screenshots && g.screenshots.length > 0) ||
      (g.movies && g.movies.length > 0) ||
      g.shortDescription ||
      g.detailedDescription ||
      g.pcRequirements ||
      (g.genres && g.genres.length > 0) ||
      (g.developers && g.developers.length > 0)
    );
  });

  let activeGameDownload = $derived.by(() => {
    const targetGame = pageDetails?.game || game;
    if (!targetGame) return null;
    return downloadsStore.getDownloadForGame(targetGame);
  });

  let isDownloading = $derived(
    (activeGameDownload && (activeGameDownload.status === 'downloading' || activeGameDownload.status === 'extracting' || activeGameDownload.status === 'queued' || activeGameDownload.status === 'scanning' || activeGameDownload.status === 'paused')) ||
    pageDetails?.downloadStatus === 'downloading' ||
    pageDetails?.downloadStatus === 'extracting' ||
    pageDetails?.downloadStatus === 'queued' ||
    pageDetails?.downloadStatus === 'scanning' ||
    pageDetails?.downloadStatus === 'paused'
  );

  let isDownloadCompleted = $derived(
    (activeGameDownload && activeGameDownload.status === 'completed') ||
    downloadsStore.isGameInstalled(pageDetails?.game || game) ||
    (!!pageDetails?.isInstalled && pageDetails?.downloadStatus !== 'cancelled' && pageDetails?.downloadStatus !== 'failed' && pageDetails?.downloadStatus !== 'downloading' && pageDetails?.downloadStatus !== 'extracting' && pageDetails?.downloadStatus !== 'queued' && pageDetails?.downloadStatus !== 'scanning' && pageDetails?.downloadStatus !== 'paused') ||
    pageDetails?.downloadStatus === 'completed'
  );

  let isGameInFavorites = $derived(
    !!(favoriteItem || effectiveFavoriteStatus)
  );

  function getActiveDownloadId(): string {
    if (activeGameDownload?.downloadId) return activeGameDownload.downloadId;
    if (pageDetails?.game?.id) return String(pageDetails.game.id);
    if (game?.id) return String(game.id);
    return '';
  }

  async function handlePauseActiveDownload() {
    const id = getActiveDownloadId();
    if (id) {
      await downloadsStore.pause(id);
    }
  }

  async function handleResumeActiveDownload() {
    const id = getActiveDownloadId();
    if (id) {
      await downloadsStore.resume(id);
    }
  }

  async function handleCancelActiveDownload() {
    const id = getActiveDownloadId();
    if (id) {
      await downloadsStore.cancel(id);
    }
  }

  let isDescriptionExpanded = $state<boolean>(false);
  let descriptionEl = $state<HTMLDivElement | null>(null);
  let isDescriptionOverflowing = $state<boolean>(false);

  $effect(() => {
    const el = descriptionEl;
    const _tab = activeTab;
    const _desc = pageDetails?.game?.detailedDescription || game?.detailedDescription || '';
    if (!el || !_desc || _tab !== 'description') {
      isDescriptionOverflowing = false;
      return;
    }
    const raf = requestAnimationFrame(() => {
      if (descriptionEl) {
        isDescriptionOverflowing = descriptionEl.scrollHeight > 440;
      }
    });
    return () => cancelAnimationFrame(raf);
  });

  function handleGoToDownloadsPage() {
    window.dispatchEvent(new CustomEvent('app:navigate', { detail: { tab: 'downloads' } }));
  }
</script>

<div
  bind:this={scrollContainer}
  onscroll={() => {
    if (scrollContainer) isHeroScrolledOut = scrollContainer.scrollTop > 220;
  }}
  class="flex-1 flex flex-col h-full overflow-y-auto relative select-none bg-canvas panel-detail font-sans"
  style="--game-accent: {dynamicAccentColor}; --game-accent-text: {dynamicAccentTextColor};"
>
  {#if game}
    {#if isSwitching}
      <!-- Flush Edge-to-Edge SteamOS 3 Skeleton -->
      <div class="w-full flex flex-col flex-1 select-none" aria-hidden="true">
        <div class="w-full h-[250px] sm:h-[290px] xl:h-[330px] bg-white/[0.03] flex flex-col justify-between">
          <div class="px-6 pt-4 flex items-center justify-between">
            <div class="sk-line h-3 w-36 rounded-none"></div>
            <div class="sk-line h-6 w-24 rounded-none"></div>
          </div>
          <div class="px-6 pb-6">
            <div class="sk-line h-10 w-80 rounded-none"></div>
          </div>
        </div>

        <div class="w-full h-14 bg-panel border-y border-white/[0.06] flex items-stretch justify-between">
          <div class="flex items-stretch">
            <div class="sk-block w-48 h-full rounded-none"></div>
            <div class="hidden lg:flex items-center gap-7 px-6">
              <div class="sk-line h-6 w-16 rounded-none"></div>
              <div class="sk-line h-6 w-20 rounded-none"></div>
              <div class="sk-line h-6 w-14 rounded-none"></div>
            </div>
          </div>
          <div class="flex items-stretch">
            <div class="sk-block w-32 h-full rounded-none"></div>
            <div class="sk-block w-14 h-full rounded-none"></div>
          </div>
        </div>

        <div class="grid grid-cols-12 gap-0 border-b border-white/[0.06] w-full">
          <div class="col-span-12 xl:col-span-8 xl:border-r border-white/[0.06] flex flex-col">
            <div class="sk-block w-full aspect-video max-h-[540px] rounded-none"></div>
            <div class="flex items-stretch gap-[2px] h-[76px] border-t border-white/[0.06]">
              {#each [1, 2, 3, 4] as _}
                <div class="sk-block flex-shrink-0 h-full aspect-video rounded-none"></div>
              {/each}
            </div>
          </div>

          <div class="col-span-12 xl:col-span-4 flex flex-col">
            <div class="sk-block w-full aspect-[460/215] rounded-none"></div>
            <div class="p-6 space-y-2.5">
              <div class="sk-line h-3.5 w-full rounded-none"></div>
              <div class="sk-line h-3.5 w-11/12 rounded-none"></div>
              <div class="sk-line h-3.5 w-4/5 rounded-none"></div>
              <div class="sk-line h-3.5 w-3/5 rounded-none"></div>
            </div>
            <div class="p-6 space-y-3">
              <div class="sk-line h-3 w-full rounded-none"></div>
              <div class="sk-line h-3 w-3/4 rounded-none"></div>
              <div class="sk-line h-3 w-5/6 rounded-none"></div>
            </div>
          </div>
        </div>
      </div>

    {:else}
      {@const g = pageDetails?.game || game}
      {@const bgUrl = getHeroBackgroundUrl(g)}
      {@const coverUrl = getPrimaryCoverUrl(g)}
      {@const hasCover = !!(coverUrl && !imageLoadFailed[coverUrl])}
      {@const heroLogoUrl = getSteamLogoUrl(g.steamAppId)}
      {@const headerBannerUrl = getHeaderBannerUrl(g)}
      {@const heroArtUrl = bgUrl || headerBannerUrl || coverUrl}
      {@const releaseYear = formatReleaseYearShort(g.releaseDate)}
      {@const uniqueTags = (g.tags || []).filter((t) => !(g.genres || []).some((gn) => gn.toLowerCase() === t.toLowerCase())).slice(0, 8)}
      {@const btih = extractBtih(activeVariant?.magnetUri || g.magnetUri || g.remotePath)}
      {@const isTorrent = (activeVariant?.sourceType || g.sourceType) === 'torrent' || !!(activeVariant?.magnetUri || g.magnetUri || btih)}

      <!-- Full-Width Edge-to-Edge Container -->
      <div class="w-full flex flex-col flex-1 min-w-0">

        <!-- ZONE 1: Uninterrupted Full-Bleed SteamOS 3 Hero -->
        <div
          data-surface="dark"
          class="relative w-full h-[250px] sm:h-[290px] xl:h-[330px] overflow-hidden bg-[#07080a] flex flex-col justify-between select-none"
        >
          {#if heroArtUrl}
            <img
              src={heroArtUrl}
              alt=""
              referrerpolicy="no-referrer"
              class="absolute inset-0 w-full h-full object-cover object-center brightness-[0.82] contrast-[1.04]"
              onerror={() => {
                imageLoadFailed[heroArtUrl] = true;
              }}
            />
          {/if}
          <!-- Multi-stop optical scrims melting seamlessly into #07080a -->
          <div
            class="absolute inset-0 pointer-events-none"
            style="background: linear-gradient(to bottom, rgba(7,8,10,0.65) 0%, rgba(7,8,10,0.12) 28%, transparent 50%);"
          ></div>
          <div
            class="absolute inset-0 pointer-events-none"
            style="background: linear-gradient(to top, #07080a 0%, rgba(7,8,10,0.86) 24%, rgba(7,8,10,0.34) 58%, transparent 100%);"
          ></div>
          <div class="absolute inset-0 bg-gradient-to-r from-[#07080a]/70 via-transparent to-[#07080a]/25 pointer-events-none"></div>

          <!-- Weightless Top Overlay Row -->
          <div class="relative z-10 px-6 pt-4 flex items-center justify-between gap-4">
            <div class="flex items-center gap-2 text-[11px] uppercase tracking-[0.08em] font-medium text-white/65 truncate min-w-0">
              <button
                type="button"
                class="hover:text-white cursor-pointer transition-colors duration-150 whitespace-nowrap"
                onclick={() => onSelectGenre('')}
              >
                Все игры
              </button>
              {#if g.genres && g.genres[0]}
                <span class="text-white/30 select-none">/</span>
                <button
                  type="button"
                  class="hover:text-white cursor-pointer transition-colors duration-150 truncate"
                  onclick={() => g.genres && onSelectGenre(g.genres[0])}
                >
                  {g.genres[0]}
                </button>
              {/if}
            </div>

            {#if g.steamAppId && g.steamAppId > 0}
              <button
                data-nav-item
                type="button"
                class="px-3 py-1.5 rounded-none bg-black/55 hover:bg-white hover:text-[#07080a] text-[11px] uppercase tracking-wider font-medium text-white/85 transition-colors duration-150 cursor-pointer inline-flex items-center gap-1.5 flex-shrink-0 group/steam"
                onclick={handleOpenSteamStore}
                title="Открыть в Steam"
              >
                <SteamLogo size={13} weight="bold" class="text-accent group-hover/steam:text-[#07080a] transition-colors" />
                <span>В Steam</span>
                <ExternalLink class="w-3 h-3 opacity-65" />
              </button>
            {/if}
          </div>

          <!-- Bottom Title / Logo Anchor -->
          <div class="relative z-10 px-6 pb-6 pt-4 flex items-end justify-between gap-6">
            <div class="max-w-3xl min-w-0">
              {#if heroLogoUrl && !imageLoadFailed[heroLogoUrl]}
                <img
                  src={heroLogoUrl}
                  alt={getDisplayTitle(g)}
                  class="max-h-20 sm:max-h-24 max-w-[380px] object-contain object-left-bottom"
                  onerror={() => {
                    imageLoadFailed[heroLogoUrl] = true;
                  }}
                />
                <h1 class="sr-only">{getDisplayTitle(g)}</h1>
              {:else}
                <h1 class="text-3xl sm:text-4xl xl:text-[42px] font-bold text-white tracking-[-0.03em] leading-[1.04] line-clamp-2">
                  {getDisplayTitle(g)}
                </h1>
              {/if}
            </div>

            <div class="hidden sm:flex flex-col items-end shrink-0 gap-1">
              {#if isEnrichingCurrentGame}
                <span class="inline-flex items-center gap-1.5 text-[11px] uppercase tracking-wider text-accent font-mono">
                  <RefreshCw class="w-3.5 h-3.5 animate-spin" />
                  <span>Обновление...</span>
                </span>
              {:else if (g.developers && g.developers[0]) || releaseYear}
                <span class="text-xs text-white/60 text-right">
                  {#if g.developers && g.developers[0]}{g.developers[0]}{/if}{#if g.developers && g.developers[0] && releaseYear} <span class="text-white/30 mx-1">·</span> {/if}{#if releaseYear}<span class="font-mono tabular-nums">{releaseYear}</span>{/if}
                </span>
              {/if}
            </div>
          </div>
        </div>

        <!-- ZONE 2: Sticky Flush SteamOS 3 Command Spine -->
        <div class="sticky top-0 z-30 w-full bg-panel/95 backdrop-blur-md border-y border-white/[0.06]">
          {#snippet favoriteButton()}
            <div class="relative inline-flex items-stretch">
              <button
                bind:this={favoriteDropdownTriggerEl}
                data-nav-item
                type="button"
                class="h-14 inline-flex items-center gap-2 text-xs px-4 rounded-none transition-colors duration-150 cursor-pointer bg-transparent hover:bg-white/[0.07] text-white/75 hover:text-white whitespace-nowrap"
                onclick={(e) => {
                  e.stopPropagation();
                  isFavoriteDropdownOpen = !isFavoriteDropdownOpen;
                }}
                title="Избранное"
              >
                {#if effectiveFavoriteStatus === 'playing'}
                  <Gamepad2 class="w-4 h-4 text-accent" />
                  <span class="font-medium text-white/90">Прохожу</span>
                {:else if effectiveFavoriteStatus === 'completed'}
                  <CheckCircle2 class="w-4 h-4 text-accent" />
                  <span class="font-medium text-white/90">Прошел</span>
                {:else if effectiveFavoriteStatus === 'planned'}
                  <BookmarkCheck class="w-4 h-4 text-accent" />
                  <span class="font-medium text-white/90">В планах</span>
                {:else}
                  <Bookmark class="w-4 h-4 text-white/55" />
                  <span class="text-white/75 hidden sm:inline">В избранное</span>
                {/if}
                <ChevronDown class="w-3.5 h-3.5 text-white/45 transition-transform duration-200 {isFavoriteDropdownOpen ? 'rotate-180' : ''}" />
              </button>

              {#if isFavoriteDropdownOpen}
                <div
                  bind:this={favoriteDropdownContainerEl}
                  class="absolute right-0 top-full mt-0 z-50 min-w-[200px] rounded-none border border-white/[0.12] bg-panel p-0 divide-y divide-white/[0.06] text-xs animate-fade-in"
                >
                  <button
                    type="button"
                    class="w-full text-left flex items-center gap-2.5 px-4 py-2.5 rounded-none transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'planned' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                    onclick={() => handleToggleFavoriteStatus('planned')}
                  >
                    <Clock class="w-3.5 h-3.5 text-accent" />
                    <span>В планах</span>
                    {#if effectiveFavoriteStatus === 'planned'}
                      <Check class="w-3.5 h-3.5 ml-auto text-accent" />
                    {/if}
                  </button>
                  <button
                    type="button"
                    class="w-full text-left flex items-center gap-2.5 px-4 py-2.5 rounded-none transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'playing' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                    onclick={() => handleToggleFavoriteStatus('playing')}
                  >
                    <Gamepad2 class="w-3.5 h-3.5 text-accent" />
                    <span>Прохожу</span>
                    {#if effectiveFavoriteStatus === 'playing'}
                      <Check class="w-3.5 h-3.5 ml-auto text-accent" />
                    {/if}
                  </button>
                  <button
                    type="button"
                    class="w-full text-left flex items-center gap-2.5 px-4 py-2.5 rounded-none transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'completed' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                    onclick={() => handleToggleFavoriteStatus('completed')}
                  >
                    <CheckCircle2 class="w-3.5 h-3.5 text-accent" />
                    <span>Прошел</span>
                    {#if effectiveFavoriteStatus === 'completed'}
                      <Check class="w-3.5 h-3.5 ml-auto text-accent" />
                    {/if}
                  </button>

                  {#if effectiveFavoriteStatus}
                    <button
                      type="button"
                      class="w-full text-left flex items-center gap-2.5 px-4 py-2.5 rounded-none text-rose-400 hover:bg-rose-500/15 transition-colors duration-150 cursor-pointer"
                      onclick={handleRemoveFavorite}
                    >
                      <Trash2 class="w-3.5 h-3.5" />
                      <span>Удалить</span>
                    </button>
                  {/if}
                </div>
              {/if}
            </div>
          {/snippet}

          {#snippet gearButton()}
            {#if isGameInFavorites}
              <button
                data-nav-item
                type="button"
                title={hasCustomExe ? "Параметры запуска" : "Указать .exe"}
                class="h-14 w-14 flex-shrink-0 flex items-center justify-center rounded-none transition-colors duration-150 cursor-pointer bg-transparent hover:bg-white/[0.07] text-white/65 hover:text-white"
                onclick={openLaunchConfigModal}
              >
                <Settings class="w-4 h-4" />
              </button>
            {/if}
          {/snippet}

          {#snippet folderButton()}
            {#if pageDetails?.localPath || pageDetails?.isInstalled}
              <button
                data-nav-item
                type="button"
                title="Открыть папку"
                class="h-14 w-14 flex-shrink-0 flex items-center justify-center rounded-none transition-colors duration-150 cursor-pointer bg-transparent hover:bg-white/[0.07] text-white/65 hover:text-white"
                onclick={handleOpenFolder}
              >
                <FolderOpen class="w-4 h-4" />
              </button>
            {/if}
          {/snippet}

          {#snippet steamButton()}
            {#if isGameInFavorites}
              <button
                data-nav-item
                type="button"
                title={isGameInSteam ? "Синхронизировать в Steam" : "Добавить в Steam"}
                class="h-14 px-4 flex items-center justify-center gap-2 rounded-none transition-colors duration-150 cursor-pointer text-xs font-medium whitespace-nowrap {isGameInSteam ? 'bg-white/[0.06] text-accent hover:bg-white/[0.10]' : 'bg-transparent hover:bg-white/[0.07] text-white/75 hover:text-white'}"
                onclick={handleAddToSteam}
                disabled={isAddingToSteam}
              >
                {#if isAddingToSteam}
                  <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent flex-shrink-0" />
                  <span class="hidden sm:inline">В Steam...</span>
                {:else if isGameInSteam}
                  <Check class="w-3.5 h-3.5 text-accent flex-shrink-0" />
                  <span class="hidden sm:inline">В Steam</span>
                {:else}
                  <SteamLogo size={15} weight="bold" class="flex-shrink-0" />
                  <span class="hidden sm:inline">В Steam</span>
                {/if}
              </button>
            {/if}
          {/snippet}

          <!-- Scrolled Compact Context Strip -->
          {#if isHeroScrolledOut}
            <div class="h-8 px-6 border-b border-white/[0.06] bg-canvas/90 flex items-center justify-between gap-4 text-[11px]">
              <span class="font-semibold text-white/90 truncate">{getDisplayTitle(g)}</span>
              <button
                type="button"
                class="text-white/50 hover:text-white uppercase tracking-wider font-medium cursor-pointer transition-colors whitespace-nowrap"
                onclick={scrollToTop}
              >
                Наверх ↑
              </button>
            </div>
          {/if}

          <!-- Main Command Row -->
          <div class="flex flex-wrap items-stretch justify-between min-h-[56px]">
            <!-- Primary Action Cluster (Left) -->
            <div class="flex flex-wrap items-stretch min-w-0">
              {#if isDownloadCompleted || pageDetails?.isInstalled}
                <button
                  data-nav-item
                  type="button"
                  class="h-14 px-8 rounded-none bg-emerald-500 hover:bg-emerald-400 text-[#07080a] text-xs font-bold uppercase tracking-[0.08em] flex items-center justify-center gap-2.5 cursor-pointer transition-colors duration-150"
                  onclick={handlePlayButtonClick}
                >
                  <Play class="w-4 h-4 fill-current" />
                  <span>Играть</span>
                </button>

              {:else if isDownloading}
                {@const prog = activeGameDownload || pageDetails?.downloadProgress}
                {@const dlStatus = activeGameDownload?.status || pageDetails?.downloadStatus}
                {@const isPaused = dlStatus === 'paused'}

                <div class="h-14 px-6 flex items-center gap-3 min-w-0">
                  <div class="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-white">
                    {#if isPaused}
                      <Pause class="w-4 h-4 text-amber-400 fill-current" />
                      <span>Пауза</span>
                    {:else if dlStatus === 'queued'}
                      <Clock class="w-4 h-4 text-white/55" />
                      <span>В очереди</span>
                    {:else if dlStatus === 'extracting'}
                      <RefreshCw class="w-4 h-4 text-emerald-400 animate-spin" />
                      <span>Распаковка</span>
                    {:else if dlStatus === 'scanning'}
                      <RefreshCw class="w-4 h-4 text-accent animate-spin" />
                      <span>Метаданные</span>
                    {:else}
                      <Download class="w-4 h-4 text-accent" />
                      <span>Загрузка</span>
                    {/if}
                    <span class="font-mono text-base font-bold {isPaused ? 'text-amber-400' : 'text-accent'} ml-1 tabular-nums">{Math.round(prog?.progressPercent || 0)}%</span>
                  </div>

                  {#if prog?.speedDisplay}
                    <div class="text-xs font-mono text-white/55 flex items-center gap-1.5 tabular-nums whitespace-nowrap">
                      <span class="text-white/25">·</span>
                      <span class="text-white/90 font-medium">{prog.speedDisplay}</span>
                      {#if prog.etaDisplay}
                        <span class="text-white/40">({prog.etaDisplay})</span>
                      {/if}
                    </div>
                  {/if}
                </div>

                {#if isPaused}
                  <button
                    data-nav-item
                    type="button"
                    class="h-14 px-5 rounded-none bg-transparent hover:bg-white/[0.07] text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                    onclick={handleResumeActiveDownload}
                  >
                    <Play class="w-3.5 h-3.5 fill-current text-accent" />
                    <span>Продолжить</span>
                  </button>
                {:else}
                  <button
                    data-nav-item
                    type="button"
                    class="h-14 px-5 rounded-none bg-transparent hover:bg-white/[0.07] text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                    onclick={handlePauseActiveDownload}
                  >
                    <Pause class="w-3.5 h-3.5 fill-current text-amber-400" />
                    <span>Пауза</span>
                  </button>
                {/if}

                <button
                  data-nav-item
                  type="button"
                  class="h-14 w-14 flex-shrink-0 rounded-none bg-transparent hover:bg-rose-500/20 text-white/60 hover:text-rose-300 flex items-center justify-center transition-colors duration-150 cursor-pointer"
                  onclick={handleCancelActiveDownload}
                  title="Отменить"
                >
                  <X class="w-4 h-4" />
                </button>

                <button
                  data-nav-item
                  type="button"
                  class="h-14 px-4 rounded-none bg-transparent hover:bg-white/[0.07] text-white/75 hover:text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                  onclick={handleGoToDownloadsPage}
                >
                  <Download class="w-3.5 h-3.5 text-white/55" />
                  <span class="hidden sm:inline">Загрузки</span>
                  <ExternalLink class="w-3 h-3 text-white/40" />
                </button>

              {:else if hasCustomExe}
                <button
                  data-nav-item
                  type="button"
                  class="h-14 px-8 rounded-none bg-emerald-500 hover:bg-emerald-400 text-[#07080a] text-xs font-bold uppercase tracking-[0.08em] flex items-center justify-center gap-2.5 cursor-pointer transition-colors duration-150"
                  onclick={handleLaunchWithCustom}
                >
                  <Play class="w-4 h-4 fill-current" />
                  <span>Играть</span>
                </button>

              {:else}
                <!-- High-Contrast Split Download Button -->
                <div class="relative inline-flex items-stretch h-14 rounded-none bg-white text-canvas {isVariantDropdownOpen ? 'z-30' : ''}">
                  <button
                    data-nav-item
                    type="button"
                    class="px-7 text-xs font-bold uppercase tracking-[0.08em] rounded-none flex items-center gap-2.5 cursor-pointer transition-colors duration-150 hover:bg-black/[0.08]"
                    onclick={() => onStartDownload(selectedVariantId || g.id, customDownloadPath)}
                  >
                    <Download class="w-4 h-4 stroke-[2]" />
                    <span>Скачать</span>
                    {#if activeVariant?.sizeDisplay || formatSizeDisplay(g)}
                      <span class="opacity-35 font-normal">·</span>
                      <span class="font-mono text-xs font-semibold tabular-nums normal-case">{activeVariant?.sizeDisplay || formatSizeDisplay(g)}</span>
                    {/if}
                  </button>

                  {#if g.variants && g.variants.length > 1}
                    <button
                      bind:this={variantDropdownTriggerEl}
                      data-nav-item
                      type="button"
                      class="px-3.5 border-l border-black/15 rounded-none flex items-center gap-1.5 hover:bg-black/[0.08] cursor-pointer transition-colors duration-150"
                      onclick={(e) => {
                        e.stopPropagation();
                        isVariantDropdownOpen = !isVariantDropdownOpen;
                        if (isVariantDropdownOpen) {
                          variantSearchQuery = '';
                        }
                      }}
                      title="Версии ({g.variants.length})"
                    >
                      <span class="font-mono text-[11px] font-semibold tabular-nums">{g.variants.length}</span>
                      <ChevronDown class="w-3.5 h-3.5 stroke-[2] transition-transform duration-200 {isVariantDropdownOpen ? 'rotate-180' : ''}" />
                    </button>
                  {/if}
                </div>
              {/if}

              <!-- Pure Typographic Inline SteamOS 3 Telemetry (no cage borders) -->
              <div class="hidden lg:flex items-center gap-7 px-6">
                {#if isDownloadCompleted || pageDetails?.isInstalled}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Статус</span>
                    <span class="text-[12.5px] font-medium text-emerald-400 mt-0.5 whitespace-nowrap">
                      Установлено{#if formatSizeDisplay(g)} <span class="font-mono text-white/50 tabular-nums ml-1">{formatSizeDisplay(g)}</span>{/if}
                    </span>
                  </div>
                {/if}

                {#if (g.totalReviews && g.totalReviews > 0) || (g.reviewPercent && g.reviewPercent > 0)}
                  {@const isPositive = (g.reviewPercent || 0) >= 70}
                  {@const isMixed = (g.reviewPercent || 0) >= 40 && (g.reviewPercent || 0) < 70}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Обзоры</span>
                    <span class="text-[12.5px] font-mono tabular-nums mt-0.5 whitespace-nowrap">
                      <span class="font-semibold {isPositive ? 'text-accent' : isMixed ? 'text-amber-400' : 'text-rose-400'}">
                        {g.reviewPercent ? `${g.reviewPercent}%` : '—'}
                      </span>
                      {#if g.totalReviews}
                        <span class="text-white/40 ml-1">({formatReviewsCount(g.totalReviews)})</span>
                      {/if}
                    </span>
                  </div>
                {:else if g.metacriticScore && g.metacriticScore > 0}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Metacritic</span>
                    <span class="text-[12.5px] font-mono font-semibold tabular-nums text-amber-400 mt-0.5">{g.metacriticScore}</span>
                  </div>
                {/if}

                {#if downloadSourceInfo}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Источник</span>
                    <span class="text-[12.5px] text-white/85 mt-0.5 truncate max-w-[140px]">
                      {#if downloadSourceInfo.type === 'ddl' && downloadSourceInfo.hosters && downloadSourceInfo.hosters.length > 0}
                        {downloadSourceInfo.hosters.join(', ')}
                      {:else}
                        {downloadSourceInfo.shortName}
                      {/if}
                    </span>
                  </div>
                {/if}

                {#if currentVariantSeedInfo}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Сиды</span>
                    {#if currentVariantSeedInfo.loading}
                      <span class="inline-flex items-center gap-1 text-[12.5px] font-mono text-white/35 animate-pulse mt-0.5">
                        <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                        <span>...</span>
                      </span>
                    {:else}
                      <span class="inline-flex items-center gap-1 text-[12.5px] font-mono tabular-nums mt-0.5 {currentVariantSeedInfo.seeders > 0 ? 'text-accent font-medium' : 'text-white/40'}">
                        <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                        <span>{formatSeedsCount(currentVariantSeedInfo.seeders)}</span>
                      </span>
                    {/if}
                  </div>
                {/if}

                {#if releaseYear}
                  <div class="flex flex-col">
                    <span class="text-[10px] font-semibold uppercase tracking-[0.08em] text-white/40">Релиз</span>
                    <span class="text-[12.5px] font-mono text-white/85 tabular-nums mt-0.5">{releaseYear}</span>
                  </div>
                {/if}
              </div>
            </div>

            <!-- Right-Edge Square Utility Cluster -->
            <div class="flex items-stretch ml-auto">
              {@render favoriteButton()}
              {@render steamButton()}
              {#if isDownloadCompleted || pageDetails?.isInstalled}
                {@render folderButton()}
                <button
                  data-nav-item
                  type="button"
                  class="h-14 w-14 flex-shrink-0 rounded-none bg-transparent hover:bg-white/[0.07] text-white/65 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
                  onclick={() => onStartDownload(selectedVariantId || g.id, customDownloadPath)}
                  title="Переустановить"
                >
                  <RefreshCw class="w-4 h-4" />
                </button>
              {:else if hasCustomExe}
                {@render folderButton()}
              {/if}
              {@render gearButton()}
            </div>
          </div>

          <!-- Integrated Razor-Thin Progress Track -->
          {#if isDownloading}
            {@const prog = activeGameDownload || pageDetails?.downloadProgress}
            {@const isPaused = (activeGameDownload?.status || pageDetails?.downloadStatus) === 'paused'}
            <div
              class="w-full h-[2px] bg-white/[0.08] overflow-hidden cursor-pointer"
              onclick={handleGoToDownloadsPage}
              title="Перейти в Загрузки"
              role="button"
              tabindex="0"
              onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') handleGoToDownloadsPage(); }}
            >
              <div
                class="h-full rounded-none transition-all duration-300 {isPaused ? 'bg-amber-400' : 'bg-accent'}"
                style="width: {Math.max(2, prog?.progressPercent || 0)}%;"
              ></div>
            </div>
          {/if}
        </div>

        <!-- ZONE 2b: Quiet Path & Release Sub-Bar (non-sticky) -->
        <div class="border-b border-white/[0.06] bg-canvas flex flex-wrap items-stretch justify-between text-[11.5px] font-mono">
          {#if isDownloadCompleted || pageDetails?.isInstalled}
            {#if pageDetails?.localPath}
              <button
                type="button"
                class="px-6 py-2 rounded-none inline-flex items-center gap-2 text-white/50 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer truncate max-w-full sm:max-w-[50%] group"
                onclick={handleOpenFolder}
                title={pageDetails.localPath}
              >
                <Folder class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors" />
                <span class="truncate">{pageDetails.localPath}</span>
                <span class="font-sans text-[10.5px] uppercase tracking-wider text-accent opacity-0 group-hover:opacity-100 transition-opacity ml-1 flex-shrink-0">Открыть</span>
              </button>
            {/if}
          {:else if isDownloading}
            <button
              type="button"
              class="px-6 py-2 rounded-none inline-flex items-center gap-2 text-white/50 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer truncate max-w-full sm:max-w-[50%] group"
              onclick={handleOpenFolder}
              title={customDownloadPath}
            >
              <Folder class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors" />
              <span class="truncate">{customDownloadPath}</span>
              <span class="font-sans text-[10.5px] uppercase tracking-wider text-accent opacity-0 group-hover:opacity-100 transition-opacity ml-1 flex-shrink-0">Открыть</span>
            </button>
          {:else}
            <button
              type="button"
              class="px-6 py-2 rounded-none inline-flex items-center gap-2 text-white/50 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer truncate max-w-full sm:max-w-[50%] group"
              onclick={handleBrowseFolder}
              title="Сменить папку"
            >
              <Folder class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors" />
              <span class="truncate">{customDownloadPath}</span>
              <span class="font-sans text-[10.5px] uppercase tracking-wider text-accent opacity-0 group-hover:opacity-100 transition-opacity ml-1 flex-shrink-0">Изменить</span>
            </button>
          {/if}

          <div class="flex items-stretch ml-auto min-w-0 max-w-full sm:max-w-[50%]">
            <!-- Compact Source & Seeds on < lg screens -->
            <div class="flex lg:hidden items-center gap-2.5 px-4 py-2 text-[11px] text-white/55 shrink-0">
              {#if downloadSourceInfo}
                <span class="truncate max-w-[100px]">{downloadSourceInfo.shortName}</span>
              {/if}
              {#if currentVariantSeedInfo && !currentVariantSeedInfo.loading}
                <span class="inline-flex items-center gap-1 tabular-nums {currentVariantSeedInfo.seeders > 0 ? 'text-accent font-medium' : 'text-white/35'}">
                  <UploadSimple class="w-3 h-3 stroke-[2]" />
                  <span>{formatSeedsCount(currentVariantSeedInfo.seeders)}</span>
                </span>
              {/if}
            </div>

            {#if (activeVariant?.rawName || g.rawName)}
              {#if !isDownloadCompleted && !pageDetails?.isInstalled && !isDownloading && g.variants && g.variants.length > 1}
                <button
                  bind:this={secondaryVariantDropdownTriggerEl}
                  type="button"
                  class="px-6 py-2 rounded-none inline-flex items-center gap-2 text-white/50 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer truncate max-w-full group"
                  onclick={(e) => {
                    e.stopPropagation();
                    isVariantDropdownOpen = !isVariantDropdownOpen;
                    if (isVariantDropdownOpen) {
                      variantSearchQuery = '';
                    }
                  }}
                  title="Сменить версию"
                >
                  <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors" />
                  <span class="truncate">{activeVariant?.rawName || g.rawName}</span>
                  <span class="text-accent tabular-nums flex-shrink-0">({g.variants.length})</span>
                  <ChevronDown class="w-3 h-3 text-white/35 flex-shrink-0 transition-transform duration-200 {isVariantDropdownOpen ? 'rotate-180' : ''}" />
                </button>
              {:else}
                <div
                  class="px-6 py-2 inline-flex items-center gap-2 text-white/45 truncate max-w-full"
                  title={activeVariant?.rawName || g.rawName}
                >
                  <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0" />
                  <span class="truncate">{activeVariant?.rawName || g.rawName}</span>
                </div>
              {/if}
            {/if}
          </div>
        </div>

        <!-- ZONE 3: Flush Repack & Version Selector Drawer -->
        {#if isVariantDropdownOpen && g.variants && g.variants.length > 1}
          <div
            bind:this={variantDropdownContainerEl}
            transition:slide={{ duration: 200 }}
            class="w-full border-b border-white/[0.06] bg-panel rounded-none"
          >
            <div class="px-6 py-3 flex items-center justify-between gap-3">
              <div class="flex items-center gap-2">
                <Disc class="w-4 h-4 text-white/50" />
                <span class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/80">Версии и репаки</span>
                <span class="text-[11px] font-mono text-white/45 tabular-nums">
                  {displayedVariants.length}{#if variantSearchQuery} / {g.variants.length}{/if}
                </span>
              </div>

              <button
                type="button"
                class="text-xs text-white/55 hover:text-white flex items-center gap-1.5 cursor-pointer transition-colors duration-150 py-1 px-3 rounded-none hover:bg-white/[0.06]"
                onclick={() => (isVariantDropdownOpen = false)}
              >
                <span>Свернуть</span>
                <ChevronDown class="w-3.5 h-3.5 rotate-180" />
              </button>
            </div>

            <div class="flex flex-wrap items-stretch border-b border-white/[0.06]">
              <div class="relative flex-1 min-w-[200px]">
                <Search class="w-3.5 h-3.5 absolute left-4 top-1/2 -translate-y-1/2 text-white/35 pointer-events-none" />
                <input
                  type="text"
                  bind:value={variantSearchQuery}
                  placeholder="Поиск релиза или источника..."
                  class="w-full bg-transparent focus:bg-white/[0.04] text-white/90 placeholder-white/35 text-xs rounded-none pl-10 pr-8 py-2.5 focus:outline-none transition-colors duration-150"
                />
                {#if variantSearchQuery}
                  <button
                    type="button"
                    class="absolute right-3 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
                    onclick={() => (variantSearchQuery = '')}
                  >
                    <X class="w-3.5 h-3.5" />
                  </button>
                {/if}
              </div>

              <div class="flex items-stretch text-xs flex-shrink-0">
                {#each [
                  { id: 'default', label: 'По умолчанию' },
                  { id: 'date', label: 'Дата' },
                  { id: 'seeds', label: 'Сиды' },
                  { id: 'size', label: 'Размер' }
                ] as opt (opt.id)}
                  <button
                    type="button"
                    class="px-4 py-2.5 rounded-none text-xs transition-colors duration-150 cursor-pointer {variantSortBy === opt.id ? 'bg-white text-canvas font-medium' : 'bg-transparent text-white/55 hover:text-white hover:bg-white/[0.06]'}"
                    onclick={() => (variantSortBy = opt.id as any)}
                  >
                    {opt.label}
                  </button>
                {/each}
              </div>
            </div>

            <div class="max-h-80 overflow-y-auto no-scrollbar">
              {#if displayedVariants.length === 0}
                <div class="py-8 text-center text-xs text-white/40 flex flex-col items-center gap-1.5">
                  <span>Ничего не найдено</span>
                  <button
                    type="button"
                    class="text-accent hover:text-white cursor-pointer"
                    onclick={() => (variantSearchQuery = '')}
                  >
                    Сбросить
                  </button>
                </div>
              {:else}
                {#each displayedVariants as variant (variant.id)}
                  {@const isSelected = (activeVariant?.id === variant.id)}
                  {@const seedInfo = variantSeeds[variant.id]}
                  {@const seedCount = seedInfo?.seeders ?? 0}
                  {@const rawSrc = formatSourceName(variant.torrentSource)}

                  <div
                    role="button"
                    tabindex="0"
                    class="group relative px-6 py-3 rounded-none cursor-pointer transition-colors duration-150 {isSelected ? 'bg-white/[0.06]' : 'hover:bg-white/[0.03]'}"
                    onclick={() => {
                      selectedVariantId = variant.id;
                    }}
                    onkeydown={(e) => {
                      if (e.key === 'Enter') {
                        selectedVariantId = variant.id;
                      }
                    }}
                    title={variant.rawName}
                  >
                    <div class="flex items-center justify-between gap-4">
                      <div class="flex items-center gap-2.5 min-w-0 flex-1">
                        <Disc class="w-4 h-4 flex-shrink-0 {isSelected ? 'text-accent' : 'text-white/40 group-hover:text-white/75'} transition-colors duration-150" />

                        <div class="min-w-0 flex-1">
                          <h4 class="text-xs sm:text-[13px] font-medium leading-snug truncate {isSelected ? 'text-white' : 'text-white/85 group-hover:text-white'} transition-colors duration-150">
                            {variant.rawName}
                          </h4>
                          <div class="flex items-center gap-2 mt-0.5 text-[11px] text-white/45">
                            <span class="truncate">{variant.sourceType === 'torrent' || variant.magnetUri ? (rawSrc || 'Торрент') : 'Прямая загрузка'}</span>
                          </div>
                        </div>
                      </div>

                      <div class="flex items-center gap-4 flex-shrink-0">
                        {#if variant.sourceType === 'torrent' || variant.magnetUri}
                          {#if seedInfo?.loading}
                            <span class="inline-flex items-center gap-1 text-[11px] font-mono text-white/35 animate-pulse">
                              <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                              <span>...</span>
                            </span>
                          {:else if seedInfo}
                            <span class="inline-flex items-center gap-1 font-mono text-xs tabular-nums {seedCount >= 10 ? 'text-accent' : (seedCount > 0 ? 'text-amber-400' : 'text-white/35')}">
                              <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                              <span>{formatSeedsCount(seedCount)}</span>
                            </span>
                          {/if}
                        {/if}

                        <span class="font-mono text-xs tabular-nums {isSelected ? 'text-white font-medium' : 'text-white/65'} text-right">
                          {variant.sizeDisplay}
                        </span>

                        {#if isSelected}
                          <span class="text-xs font-medium text-accent flex items-center gap-1">
                            <Check class="w-3.5 h-3.5" />
                            <span>Выбрано</span>
                          </span>
                        {:else}
                          <span class="text-xs text-white/45 group-hover:text-white transition-colors duration-150">
                            Выбрать
                          </span>
                        {/if}
                      </div>
                    </div>
                  </div>
                {/each}
              {/if}
            </div>
          </div>
        {/if}

        <!-- ZONE 4: Edge-to-Edge Media Cinema + Ascetic Swiss Dossier -->
        <div class="grid grid-cols-12 gap-0 border-b border-white/[0.06] w-full">
          <!-- Left 8 Columns: Media Cinema -->
          <div class="col-span-12 xl:col-span-8 xl:border-r border-white/[0.06] flex flex-col min-w-0 bg-black">
            <div
              data-surface="dark"
              bind:this={screenshotViewport}
              class="relative w-full aspect-video overflow-hidden group/viewer flex items-center justify-center select-none rounded-none bg-black {isScreenshotFullscreen ? 'w-screen h-screen max-w-none max-h-none' : 'max-h-[540px]'}"
            >
              {#if activeMedia?.type === 'video'}
                {#if communityOnlyMode}
                  <div class="relative w-full h-full flex items-center justify-center bg-black">
                    {#if activeMedia.thumbnail}
                      <img src={activeMedia.thumbnail} alt={activeMedia.name} class="w-full h-full object-cover opacity-35" />
                    {/if}
                    <div class="absolute inset-0 flex flex-col items-center justify-center gap-2.5 px-6 text-center bg-black/55">
                      <Film class="w-7 h-7 text-white/60" />
                      <div class="text-sm font-medium text-white">Видеотрейлеры недоступны</div>
                      <p class="text-xs text-white/65 max-w-md">
                        Включён режим «Только из сообщества» — внешние видеопотоки Steam отключены. Скриншоты и превью доступны из локального и P2P-кеша.
                      </p>
                    </div>
                  </div>
                {:else if countryFilterActive && !allowExternalTrailer}
                  <div class="relative w-full h-full flex items-center justify-center bg-black">
                    {#if activeMedia.thumbnail}
                      <img src={activeMedia.thumbnail} alt={activeMedia.name} class="w-full h-full object-cover opacity-45" />
                    {/if}
                    <div class="absolute inset-0 flex flex-col items-center justify-center gap-3 px-6 text-center bg-black/55">
                      <Film class="w-7 h-7 text-white/75" />
                      <div class="space-y-1">
                        <div class="text-sm font-medium text-white">{activeMedia.name}</div>
                        <p class="text-xs text-white/70 max-w-md">
                          Включён фильтр стран. Видеопоток загружается напрямую с серверов Steam (внешний трафик).
                        </p>
                      </div>
                      <button
                        type="button"
                        data-nav-item
                        onclick={() => (allowExternalTrailer = true)}
                        class="h-9 px-5 rounded-none bg-white text-[#07080a] hover:bg-white/90 text-xs font-semibold uppercase tracking-wider inline-flex items-center gap-1.5 cursor-pointer transition-colors"
                      >
                        <Play class="w-3.5 h-3.5 fill-current" />
                        <span>Загрузить трейлер</span>
                      </button>
                    </div>
                  </div>
                {:else}
                  <VideoPlayer
                    hls={activeMedia.hls}
                    mp4={activeMedia.mp4}
                    webm={activeMedia.webm}
                    poster={activeMedia.thumbnail}
                    title={activeMedia.name}
                    autoplay={false}
                    controls={true}
                  />
                {/if}
              {:else if activeMedia?.type === 'image'}
                <button
                  type="button"
                  class="w-full h-full p-0 m-0 bg-black flex items-center justify-center cursor-zoom-in"
                  onclick={openMediaLightbox}
                  ondblclick={toggleScreenshotFullscreen}
                  aria-label="Открыть скриншот в просмотрщике"
                >
                  <img
                    src={activeMedia.url}
                    alt={activeMedia.name}
                    class="w-full h-full object-contain select-none"
                  />
                </button>

                {#if mediaList.length > 1}
                  <button
                    type="button"
                    data-nav-item
                    class="absolute left-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
                    onclick={prevMedia}
                    title="Предыдущее [←]"
                    aria-label="Предыдущее медиа"
                  >
                    <ChevronLeft class="w-5 h-5 stroke-[2.5]" />
                  </button>

                  <button
                    type="button"
                    data-nav-item
                    class="absolute right-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
                    onclick={nextMedia}
                    title="Следующее [→]"
                    aria-label="Следующее медиа"
                  >
                    <ChevronRight class="w-5 h-5 stroke-[2.5]" />
                  </button>
                {/if}

                <div class="absolute top-0 right-0 flex items-center opacity-0 group-hover/viewer:opacity-100 focus-within:opacity-100 transition-opacity duration-150 z-20">
                  <button
                    type="button"
                    data-nav-item
                    class="p-2.5 rounded-none bg-black/75 hover:bg-white hover:text-black text-white cursor-pointer transition-colors duration-150"
                    onclick={openMediaLightbox}
                    title="Открыть просмотрщик"
                  >
                    <Maximize2 class="w-4 h-4" />
                  </button>
                </div>

                <div class="absolute bottom-0 left-0 px-3 py-1.5 rounded-none bg-black/80 text-[11px] font-medium text-white/85 pointer-events-none flex items-center gap-2">
                  <ImageIcon class="w-3.5 h-3.5 text-white/55" />
                  <span class="font-mono text-white/90 tabular-nums">{padIndex(activeMediaIndex + 1)} / {padIndex(mediaList.length)}</span>
                </div>
              {:else if headerBannerUrl}
                <img
                  src={headerBannerUrl}
                  alt={getDisplayTitle(g)}
                  class="w-full h-full object-cover"
                />
              {:else if hasCover}
                <img
                  src={coverUrl}
                  alt={getDisplayTitle(g)}
                  class="w-full h-full object-cover"
                />
              {:else}
                <div class="w-full h-full flex flex-col items-center justify-center p-6 text-center space-y-3">
                  <div class="w-12 h-12 rounded-none bg-white/[0.04] flex items-center justify-center text-white/40">
                    <Disc class="w-6 h-6 stroke-[1.5]" />
                  </div>
                  <div class="text-xs text-white/45">
                    Нет медиаматериалов
                  </div>
                </div>
              {/if}
            </div>

            <!-- Flush Edge-to-Edge Filmstrip -->
            {#if mediaList.length > 1}
              <div
                data-surface="dark"
                class="flex items-stretch gap-[2px] h-[76px] overflow-x-auto border-t border-white/[0.06] bg-[#07080a] flex-shrink-0"
                onwheel={(e) => {
                  const el = e.currentTarget as HTMLDivElement;
                  if (el.scrollWidth > el.clientWidth && Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
                    e.preventDefault();
                    el.scrollLeft += e.deltaY;
                  }
                }}
              >
                {#each mediaList as item, idx}
                  <button
                    data-nav-item
                    data-surface="dark"
                    type="button"
                    class="relative flex-shrink-0 h-full aspect-video rounded-none overflow-hidden bg-black transition-opacity duration-150 cursor-pointer group/thumb text-left {activeMediaIndex === idx ? 'opacity-100' : 'opacity-45 hover:opacity-85'}"
                    onclick={() => (activeMediaIndex = idx)}
                    title={item.name}
                  >
                    <img
                      src={item.type === 'video' ? item.thumbnail : item.url}
                      alt={item.name}
                      class="w-full h-full object-cover"
                    />

                    {#if item.type === 'video'}
                      <div class="absolute inset-0 pb-4 bg-black/30 flex items-center justify-center group-hover/thumb:bg-black/15 transition-colors duration-150">
                        <div class="w-6 h-6 rounded-none bg-black/80 flex items-center justify-center text-white">
                          <Play size={11} weight="fill" />
                        </div>
                      </div>
                      <span class="absolute bottom-0 inset-x-0 text-[9px] leading-tight font-medium text-white truncate px-1.5 py-0.5 bg-black/85 rounded-none flex items-center gap-1 z-10">
                        <Film class="w-2.5 h-2.5 text-white/80 shrink-0" />
                        <span class="truncate">{item.name}</span>
                      </span>
                    {:else}
                      <span class="absolute bottom-0 right-0 text-[9px] leading-tight font-mono font-medium text-white/90 px-1.5 py-0.5 bg-black/85 rounded-none z-10 tabular-nums">
                        {padIndex(idx + 1)}
                      </span>
                    {/if}

                    {#if activeMediaIndex === idx}
                      <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent z-20"></span>
                    {/if}
                  </button>
                {/each}
              </div>
            {/if}
          </div>

          <!-- Right 4 Columns: Ascetic Swiss Dossier -->
          <div class="col-span-12 xl:col-span-4 flex flex-col justify-between min-w-0 bg-canvas border-t xl:border-t-0 border-white/[0.06]">
            <!-- Flush Game Cover (Steam Header 460x215) -->
            {#if headerBannerUrl && mediaList.length > 0}
              <div class="w-full aspect-[460/215] rounded-none overflow-hidden bg-black flex-shrink-0">
                <img
                  src={headerBannerUrl}
                  alt={getDisplayTitle(g)}
                  class="w-full h-full object-cover"
                  onerror={() => {
                    imageLoadFailed[headerBannerUrl] = true;
                  }}
                />
              </div>
            {/if}

            <!-- Block A: Editorial Synopsis -->
            <div class="px-6 py-5">
              {#if g.shortDescription}
                <div class="text-[13.5px] text-white/80 leading-[1.65] font-normal line-clamp-4">
                  {@html sanitizeSteamHtml(g.shortDescription)}
                </div>
              {:else if !hasSteamMetadata}
                <div class="space-y-3">
                  <p class="text-[13px] text-white/50 leading-relaxed">
                    Метаданные Steam не привязаны к этому релизу. Привяжите вручную, чтобы загрузить описание, обложки, скриншоты и отзывы.
                  </p>
                  {#if isEnrichingCurrentGame}
                    <span class="inline-flex items-center gap-1.5 text-white/50 text-xs font-mono">
                      <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
                      <span>Поиск в Steam...</span>
                    </span>
                  {:else}
                    <button
                      data-nav-item
                      type="button"
                      class="px-4 py-2 rounded-none bg-white/[0.05] hover:bg-white hover:text-canvas text-xs font-medium text-white/85 transition-colors duration-150 inline-flex items-center gap-2 cursor-pointer"
                      onclick={() => openSteamModal(g)}
                    >
                      <Search class="w-3.5 h-3.5" />
                      <span>Привязать в Steam</span>
                    </button>
                  {/if}
                </div>
              {:else}
                <p class="text-xs text-white/40">Краткое описание отсутствует.</p>
              {/if}
            </div>

            <!-- Block B: Sentiment Meter & Borderless Fact Grid -->
            <div class="px-6 py-4 space-y-5">
              {#if (g.totalReviews && g.totalReviews > 0) || (g.reviewPercent && g.reviewPercent > 0)}
                {@const isPositive = (g.reviewPercent || 0) >= 70}
                {@const isMixed = (g.reviewPercent || 0) >= 40 && (g.reviewPercent || 0) < 70}
                <div class="space-y-2">
                  <div class="flex items-baseline justify-between gap-3 text-xs">
                    <span class="font-medium {isPositive ? 'text-accent' : isMixed ? 'text-amber-400' : 'text-rose-400'}">
                      {g.reviewScoreDesc || (isPositive ? 'Положительные' : isMixed ? 'Смешанные' : 'Отрицательные')}
                    </span>
                    <span class="font-mono text-[11px] text-white/55 tabular-nums whitespace-nowrap">
                      {#if g.reviewPercent}{g.reviewPercent}%{/if}{#if g.reviewPercent && g.totalReviews} · {/if}{#if g.totalReviews}{formatReviewsCount(g.totalReviews)}{/if}
                    </span>
                  </div>
                  <div class="w-full h-[2px] bg-white/[0.08] overflow-hidden">
                    <div
                      class="h-full rounded-none {isPositive ? 'bg-accent' : isMixed ? 'bg-amber-400' : 'bg-rose-400'}"
                      style="width: {Math.min(100, Math.max(0, g.reviewPercent || 0))}%;"
                    ></div>
                  </div>
                </div>
              {:else if g.metacriticScore && g.metacriticScore > 0}
                <div class="space-y-2">
                  <div class="flex items-baseline justify-between gap-3 text-xs">
                    <span class="text-white/50">Metacritic</span>
                    <span class="font-mono font-semibold text-amber-400 tabular-nums">{g.metacriticScore} / 100</span>
                  </div>
                  <div class="w-full h-[2px] bg-white/[0.08] overflow-hidden">
                    <div
                      class="h-full rounded-none bg-amber-400"
                      style="width: {Math.min(100, Math.max(0, g.metacriticScore))}%;"
                    ></div>
                  </div>
                </div>
              {/if}

              <!-- Borderless Two-Column Facts -->
              <dl class="space-y-2.5 text-xs">
                {#if g.releaseDate}
                  <div class="flex items-baseline justify-between gap-4">
                    <dt class="text-white/45 flex-shrink-0">Релиз</dt>
                    <dd class="text-right text-white/90 font-medium">{g.releaseDate}</dd>
                  </div>
                {/if}

                {#if g.developers && g.developers.length > 0}
                  <div class="flex items-baseline justify-between gap-4">
                    <dt class="text-white/45 flex-shrink-0">Разработчик</dt>
                    <dd class="text-right text-accent font-medium truncate max-w-[220px]" title={g.developers.join(', ')}>
                      {g.developers.join(', ')}
                    </dd>
                  </div>
                {/if}

                {#if g.publishers && g.publishers.length > 0}
                  <div class="flex items-baseline justify-between gap-4">
                    <dt class="text-white/45 flex-shrink-0">Издатель</dt>
                    <dd class="text-right text-white/85 truncate max-w-[220px]" title={g.publishers.join(', ')}>
                      {g.publishers.join(', ')}
                    </dd>
                  </div>
                {/if}

                <div class="flex items-baseline justify-between gap-4">
                  <dt class="text-white/45 flex-shrink-0">Управление</dt>
                  <dd class="text-right text-white/85 flex items-center gap-1.5 whitespace-nowrap">
                    {#if g.controllerSupport === 'full'}
                      <Gamepad2 class="w-3.5 h-3.5 text-accent" />
                      <span>Геймпад</span>
                    {:else}
                      <Monitor class="w-3.5 h-3.5 text-white/45" />
                      <span>Клавиатура и мышь</span>
                    {/if}
                  </dd>
                </div>

                <div class="flex items-baseline justify-between gap-4">
                  <dt class="text-white/45 flex-shrink-0">Формат</dt>
                  <dd class="text-right text-white/85">{g.isDirectory ? 'Папка' : 'Архив'}</dd>
                </div>

                <div class="flex items-center justify-between gap-4 pt-0.5">
                  <dt class="text-white/45 flex-shrink-0 whitespace-nowrap">Steam AppID</dt>
                  <dd>
                    <button
                      data-nav-item
                      type="button"
                      class="px-2 py-0.5 rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer text-[11.5px] whitespace-nowrap inline-flex items-center gap-1.5"
                      onclick={() => openSteamModal(g)}
                      title="Изменить Steam AppID"
                    >
                      <span class="font-mono">{g.steamAppId > 0 ? g.steamAppId : (g.steamAppId < 0 ? `SGDB: ${-g.steamAppId}` : 'Привязать')}</span>
                      <Edit3 class="w-3 h-3 text-white/45 flex-shrink-0" />
                    </button>
                  </dd>
                </div>
              </dl>
            </div>

            <!-- Block C: Unified Genres & Tags (Borderless Flat Chips) -->
            {#if (g.genres && g.genres.length > 0) || uniqueTags.length > 0}
              <div class="px-6 py-5 mt-auto space-y-3">
                <div class="text-[10.5px] font-semibold uppercase tracking-[0.12em] text-white/40">
                  Жанры и метки
                </div>
                <div class="flex flex-wrap gap-1">
                  {#if g.genres}
                    {#each g.genres as genre}
                      <button
                        data-nav-item
                        type="button"
                        class="px-2.5 py-1.5 rounded-none bg-white/[0.06] hover:bg-white hover:text-canvas text-[11.5px] font-medium text-white/90 transition-colors duration-150 cursor-pointer"
                        onclick={() => onSelectGenre(genre)}
                        title="Фильтр по жанру: {genre}"
                      >
                        {genre}
                      </button>
                    {/each}
                  {/if}
                  {#each uniqueTags as tag}
                    <button
                      data-nav-item
                      type="button"
                      class="px-2.5 py-1.5 rounded-none bg-white/[0.03] hover:bg-white hover:text-canvas text-[11.5px] font-normal text-white/70 transition-colors duration-150 cursor-pointer"
                      onclick={() => onSelectTag(tag)}
                      title="Искать по метке: {tag}"
                    >
                      {tag}
                    </button>
                  {/each}
                </div>
              </div>
            {/if}
          </div>
        </div>

        <!-- Shared Technical Release Ledger Snippet -->
        {#snippet technicalLedger()}
          <div class="grid grid-cols-1 lg:grid-cols-2 gap-0 divide-y lg:divide-y-0 lg:divide-x divide-white/[0.06] border-b border-white/[0.06]">
            <!-- Column 1: Release & Source -->
            <div class="text-xs pb-3">
              <div class="px-6 sm:px-8 pt-5 pb-2">
                <h4 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
                  Релиз и источник
                </h4>
              </div>

              <div class="text-white/60">
                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Источник</span>
                  <span class="font-medium text-white/90 flex items-center gap-1.5">
                    <HardDrive class="w-3.5 h-3.5 text-white/45" />
                    <span>{downloadSourceInfo?.name || (isTorrent ? 'Торрент' : 'FTP')}</span>
                  </span>
                </div>

                <div class="px-6 sm:px-8 py-3 space-y-1.5">
                  <div class="flex items-center justify-between">
                    <span class="text-white/45">Оригинальное имя</span>
                    <button
                      type="button"
                      class="text-[11px] text-white/50 hover:text-white transition-colors duration-150 cursor-pointer flex items-center gap-1"
                      onclick={() => copyText(activeVariant?.rawName || g.rawName || '', 'Имя релиза скопировано')}
                    >
                      <Copy class="w-3 h-3" />
                      <span>Копировать</span>
                    </button>
                  </div>
                  <div class="font-mono text-white/85 text-[11px] break-words select-all leading-relaxed">
                    {activeVariant?.rawName || g.rawName || getDisplayTitle(g)}
                  </div>
                </div>

                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Размер</span>
                  <span class="font-medium text-white font-mono tabular-nums">{activeVariant?.sizeDisplay || formatSizeDisplay(g) || '—'}</span>
                </div>

                {#if isTorrent}
                  <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                    <span class="text-white/45">Протокол</span>
                    <span class="text-white/85 font-mono">BitTorrent</span>
                  </div>

                  {#if btih}
                    <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                      <span class="text-white/45 flex-shrink-0">BTIH</span>
                      <div class="flex items-center gap-2 min-w-0">
                        <span class="font-mono text-white/85 text-[11px] truncate select-all" title={btih}>
                          {btih}
                        </span>
                        <button
                          type="button"
                          class="p-1.5 rounded-none hover:bg-white/[0.08] text-white/45 hover:text-white transition-colors duration-150 flex-shrink-0 cursor-pointer"
                          onclick={() => copyText(activeVariant?.magnetUri || g.magnetUri || `magnet:?xt=urn:btih:${btih}`, 'Magnet скопирован')}
                          title="Копировать magnet"
                        >
                          <Copy class="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  {/if}
                {:else}
                  <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                    <span class="text-white/45 flex-shrink-0">Путь</span>
                    <div class="flex items-center gap-1.5 min-w-0 justify-end">
                      <span class="font-mono text-white/85 truncate max-w-[240px] select-all text-right" title={g.remotePath}>{g.remotePath || '—'}</span>
                      {#if g.remotePath}
                        <button
                          type="button"
                          class="p-1 rounded-none hover:bg-white/[0.08] text-white/45 hover:text-white transition-colors duration-150 flex-shrink-0 cursor-pointer"
                          onclick={() => copyText(g.remotePath, 'Путь скопирован')}
                          title="Копировать"
                        >
                          <Copy class="w-3.5 h-3.5" />
                        </button>
                      {/if}
                    </div>
                  </div>
                {/if}

                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Формат</span>
                  <span class="text-white/90">{g.isDirectory ? 'Папка' : 'Архив'}</span>
                </div>
              </div>
            </div>

            <!-- Column 2: Storage & Binding -->
            <div class="text-xs pb-3">
              <div class="px-6 sm:px-8 pt-5 pb-2">
                <h4 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
                  Сохранение и привязка
                </h4>
              </div>

              <div class="text-white/60">
                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45 flex-shrink-0">Папка загрузки</span>
                  <div class="flex items-center gap-2 min-w-0 justify-end">
                    <span class="font-mono text-white/85 truncate max-w-[220px]" title={pageDetails?.localPath || customDownloadPath}>
                      {pageDetails?.localPath || customDownloadPath}
                    </span>
                    {#if pageDetails?.localPath || pageDetails?.isInstalled}
                      <button
                        type="button"
                        class="text-accent hover:text-white text-[11px] flex-shrink-0 cursor-pointer transition-colors duration-150"
                        onclick={handleOpenFolder}
                      >
                        Открыть
                      </button>
                    {:else}
                      <button
                        type="button"
                        class="text-accent hover:text-white text-[11px] flex-shrink-0 cursor-pointer transition-colors duration-150"
                        onclick={handleBrowseFolder}
                      >
                        Изменить
                      </button>
                    {/if}
                  </div>
                </div>

                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Статус установки</span>
                  <span class="font-medium {pageDetails?.isInstalled || isDownloadCompleted ? 'text-emerald-400' : 'text-white/90'}">
                    {pageDetails?.isInstalled || isDownloadCompleted ? 'Установлено' : (isDownloading ? 'Скачивается' : 'Готово к загрузке')}
                  </span>
                </div>

                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Управление</span>
                  <span class="text-white/90 flex items-center gap-1.5">
                    {#if g.controllerSupport === 'full'}
                      <Gamepad2 class="w-3.5 h-3.5 text-accent" />
                      <span>Геймпад</span>
                    {:else}
                      <Monitor class="w-3.5 h-3.5 text-white/45" />
                      <span>Клавиатура и мышь</span>
                    {/if}
                  </span>
                </div>

                <div class="px-6 sm:px-8 py-3 flex items-center justify-between gap-3">
                  <span class="text-white/45">Steam AppID</span>
                  {#if isEnrichingCurrentGame}
                    <span class="inline-flex items-center gap-1.5 text-white/45 text-xs font-mono">
                      <RefreshCw class="w-3 h-3 animate-spin" />
                      <span>Поиск...</span>
                    </span>
                  {:else}
                    <button
                      data-nav-item
                      type="button"
                      class="px-3 py-1 rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-xs font-medium text-white/85 hover:text-white transition-colors duration-150 inline-flex items-center gap-1.5 cursor-pointer"
                      onclick={() => openSteamModal(g)}
                    >
                      <span class="font-mono">{g.steamAppId > 0 ? g.steamAppId : (g.steamAppId < 0 ? `SGDB: ${-g.steamAppId}` : 'Привязать')}</span>
                      <Edit3 class="w-3 h-3 text-white/50" />
                    </button>
                  {/if}
                </div>
              </div>
            </div>
          </div>
        {/snippet}

        <!-- ZONE 5: SteamOS 3 Tabbed Deep Content Plane -->
        <div class="w-full">
          {#if hasSteamMetadata}
            <!-- Flush SteamOS 3 Sub-Tab Bar (synced with availableSubTabs / LB / RB) -->
            <div class="w-full border-b border-white/[0.06] bg-panel/60 flex items-stretch overflow-x-auto no-scrollbar">
              {#each availableSubTabs as tabId}
                {@const isActive = activeTab === tabId}
                <button
                  data-nav-item
                  type="button"
                  class="h-11 px-6 rounded-none text-[11.5px] font-semibold uppercase tracking-[0.1em] relative inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer whitespace-nowrap {isActive ? 'text-white bg-white/[0.03]' : 'text-white/45 hover:text-white/85 hover:bg-white/[0.02]'}"
                  onclick={() => (activeTab = tabId)}
                >
                  {#if tabId === 'description'}
                    <span>Обзор</span>
                  {:else if tabId === 'reviews'}
                    <span>Отзывы</span>
                    {#if (g.totalReviews || steamReviewsTotal) > 0}
                      <span class="font-mono text-[10.5px] text-white/40 tabular-nums font-normal">
                        ({(g.totalReviews || steamReviewsTotal).toLocaleString('ru-RU')})
                      </span>
                    {/if}
                  {:else if tabId === 'requirements'}
                    <span>Требования</span>
                  {:else if tabId === 'specs'}
                    <span>Сведения</span>
                  {/if}
                  {#if isActive}
                    <span class="absolute bottom-0 inset-x-0 h-[2px] bg-white"></span>
                  {/if}
                </button>
              {/each}
            </div>

            {#if activeTab === 'reviews' && g.steamAppId && g.steamAppId > 0}
              <!-- Reviews Tab -->
              <div>
                <!-- Sentiment Telemetry Header -->
                <div class="px-6 sm:px-8 py-5 border-b border-white/[0.06] bg-panel/30 flex flex-wrap items-center justify-between gap-6">
                  <div class="flex items-center gap-4">
                    {#if g.reviewPercent && g.reviewPercent > 0}
                      {@const isPositive = g.reviewPercent >= 70}
                      {@const isMixed = g.reviewPercent >= 40 && g.reviewPercent < 70}
                      <span class="text-3xl font-bold font-mono tabular-nums {isPositive ? 'text-accent' : isMixed ? 'text-amber-400' : 'text-rose-400'}">
                        {g.reviewPercent}%
                      </span>
                    {/if}
                    <div class="space-y-0.5">
                      <div class="text-sm font-medium text-white">
                        {g.reviewScoreDesc || 'Отзывы игроков Steam'}
                      </div>
                      {#if (g.totalReviews || steamReviewsTotal) > 0}
                        <div class="text-xs font-mono text-white/45 tabular-nums">
                          {formatReviewsCount(g.totalReviews || steamReviewsTotal)}
                        </div>
                      {/if}
                    </div>
                  </div>

                  <div class="flex items-center gap-2">
                    <div class="inline-flex gap-1 text-xs">
                      <button
                        type="button"
                        class="px-3.5 py-1.5 rounded-none transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'russian' ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
                        onclick={() => handleLanguageChange('russian')}
                      >
                        Русские
                      </button>
                      <button
                        type="button"
                        class="px-3.5 py-1.5 rounded-none transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'all' ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
                        onclick={() => handleLanguageChange('all')}
                      >
                        Все
                      </button>
                    </div>

                    <button
                      data-nav-item
                      type="button"
                      class="hidden sm:inline-flex items-center gap-1.5 text-xs text-white/65 hover:text-white px-3.5 py-1.5 rounded-none bg-white/[0.05] hover:bg-white/[0.11] transition-colors duration-150 cursor-pointer"
                      onclick={handleOpenSteamStore}
                      title="Открыть в Steam"
                    >
                      <SteamLogo size={13} weight="bold" />
                      <span>Открыть в Steam</span>
                      <ExternalLink class="w-3 h-3 text-white/40" />
                    </button>
                  </div>
                </div>

                <!-- Review Ledger Rows -->
                {#if isLoadingReviews}
                  <div class="divide-y divide-white/[0.05]">
                    {#each [1, 2, 3] as _}
                      <div class="px-6 sm:px-8 py-6 flex flex-col md:flex-row gap-4 md:gap-8 animate-pulse">
                        <div class="md:w-48 flex-shrink-0 space-y-2">
                          <div class="h-4 w-28 bg-white/[0.07] rounded-none"></div>
                          <div class="h-3 w-20 bg-white/[0.05] rounded-none"></div>
                        </div>
                        <div class="flex-1 space-y-2">
                          <div class="h-3 w-full bg-white/[0.04] rounded-none"></div>
                          <div class="h-3 w-5/6 bg-white/[0.04] rounded-none"></div>
                          <div class="h-3 w-2/3 bg-white/[0.04] rounded-none"></div>
                        </div>
                      </div>
                    {/each}
                  </div>
                {:else if reviewsError && steamReviews.length === 0}
                  <div class="px-6 py-12 text-center text-xs text-white/45 space-y-2.5">
                    <p>Не удалось загрузить отзывы Steam.</p>
                    <p class="text-[11px] text-white/35 break-words">{reviewsError}</p>
                    <button
                      type="button"
                      class="px-4 py-1.5 rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-accent hover:text-white cursor-pointer transition-colors duration-150"
                      onclick={() => loadSteamReviews(true, true)}
                    >
                      Повторить
                    </button>
                  </div>
                {:else if steamReviews.length === 0}
                  <div class="px-6 py-12 text-center text-xs text-white/45 space-y-2">
                    <p>Отзывов нет{reviewLanguage === 'russian' ? ' на русском' : ''}.</p>
                    {#if reviewLanguage === 'russian'}
                      <button
                        type="button"
                        class="text-accent hover:text-white cursor-pointer transition-colors duration-150"
                        onclick={() => handleLanguageChange('all')}
                      >
                        Показать на всех языках
                      </button>
                    {/if}
                  </div>
                {:else}
                  <div class="divide-y divide-white/[0.05]">
                    {#each steamReviews as rev (rev.id)}
                      {@const isExpanded = !!expandedReviewIds[rev.id]}
                      {@const isLong = rev.review.length > 340 || rev.review.split('\n').length > 5}

                      <div class="px-6 sm:px-8 py-6 hover:bg-white/[0.02] transition-colors duration-150 flex flex-col md:flex-row gap-4 md:gap-8">
                        <!-- Left Meta Rail -->
                        <div class="md:w-48 flex-shrink-0 space-y-1.5 text-xs">
                          {#if rev.votedUp}
                            <div class="inline-flex items-center gap-1.5 text-accent font-medium">
                              <ThumbsUp class="w-3.5 h-3.5" weight="fill" />
                              <span>Рекомендую</span>
                            </div>
                          {:else}
                            <div class="inline-flex items-center gap-1.5 text-rose-400 font-medium">
                              <ThumbsDown class="w-3.5 h-3.5" weight="fill" />
                              <span>Не рекомендую</span>
                            </div>
                          {/if}

                          <div class="font-mono text-white/60 tabular-nums">
                            {rev.playtimeHours?.includes('ч') ? rev.playtimeHours : `${rev.playtimeHours} ч.`}
                          </div>
                          <div class="font-mono text-[11px] text-white/40 tabular-nums">
                            {formatReviewDate(rev.timestampCreated)}
                          </div>

                          {#if rev.votesUp > 0 || rev.votesFunny > 0}
                            <div class="flex flex-wrap items-center gap-3 pt-1 text-[11px] text-white/40 tabular-nums">
                              {#if rev.votesUp > 0}
                                <span class="inline-flex items-center gap-1">
                                  <ThumbsUp class="w-3 h-3" />
                                  <span>{rev.votesUp.toLocaleString('ru-RU')}</span>
                                </span>
                              {/if}
                              {#if rev.votesFunny > 0}
                                <span class="inline-flex items-center gap-1">
                                  <Smiley class="w-3.5 h-3.5" />
                                  <span>{rev.votesFunny.toLocaleString('ru-RU')}</span>
                                </span>
                              {/if}
                            </div>
                          {/if}
                        </div>

                        <!-- Right Prose Column -->
                        <div class="flex-1 min-w-0 max-w-[72ch] space-y-2.5">
                          <div class="relative">
                            <div
                              class="text-[13.5px] text-white/80 leading-relaxed break-words font-normal {isLong && !isExpanded ? 'max-h-36 sm:max-h-40 overflow-hidden' : ''}"
                              style={isLong && !isExpanded ? '-webkit-mask-image: linear-gradient(to bottom, #000 60%, transparent 100%); mask-image: linear-gradient(to bottom, #000 60%, transparent 100%);' : ''}
                            >
                              {@html formatSteamReviewBBCode(rev.review)}
                            </div>
                          </div>

                          {#if isLong}
                            <button
                              type="button"
                              class="inline-flex items-center gap-1 text-xs text-accent hover:text-white font-medium transition-colors duration-150 cursor-pointer"
                              onclick={() => toggleReviewExpand(rev.id)}
                            >
                              <span>{isExpanded ? 'Свернуть' : 'Читать'}</span>
                              <ChevronDown class="w-3.5 h-3.5 transition-transform duration-200 {isExpanded ? 'rotate-180' : ''}" />
                            </button>
                          {/if}
                        </div>
                      </div>
                    {/each}
                  </div>

                  {#if steamReviewsHasMore}
                    <button
                      data-nav-item
                      type="button"
                      disabled={isLoadingMoreReviews}
                      class="w-full py-4 rounded-none bg-white/[0.025] hover:bg-white/[0.06] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer flex items-center justify-center gap-2 disabled:opacity-50"
                      onclick={() => loadSteamReviews(false)}
                    >
                      {#if isLoadingMoreReviews}
                        <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
                        <span>Загрузка...</span>
                      {:else}
                        <ChevronDown class="w-3.5 h-3.5" />
                        <span>Показать ещё</span>
                      {/if}
                    </button>
                  {/if}
                {/if}
              </div>

            {:else if activeTab === 'requirements' && g.pcRequirements}
              <!-- Requirements Tab -->
              <div class="px-6 sm:px-8 py-7 max-w-[82ch] space-y-4">
                <h3 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
                  Системные требования
                </h3>
                <div class="steam-html-content text-sm text-white/70 leading-relaxed [&_ul]:my-2.5 [&_ul]:pl-5 [&_li]:mb-1.5 [&_strong]:text-white/95 [&_h2]:text-xs [&_h2]:uppercase [&_h2]:tracking-wider [&_h2]:text-white/85">
                  {@html sanitizeSteamHtml(g.pcRequirements)}
                </div>
              </div>

            {:else if activeTab === 'specs'}
              <!-- Specs / Technical Release Ledger Tab -->
              {@render technicalLedger()}

            {:else}
              <!-- Overview / Description Tab -->
              <div class="grid grid-cols-12 gap-0 items-stretch border-b border-white/[0.06]">
                <div class="col-span-12 xl:col-span-8 xl:border-r border-white/[0.06] min-w-0">
                  {#if g.detailedDescription}
                    <div class="relative px-6 sm:px-8 py-7">
                      <div
                        bind:this={descriptionEl}
                        class="steam-html-content max-w-[74ch] space-y-3 text-sm text-white/75 leading-relaxed [&_img]:w-full [&_img]:max-w-full [&_img]:h-auto [&_img]:rounded-none [&_img]:my-3 [&_img]:block {isDescriptionOverflowing && !isDescriptionExpanded ? 'max-h-[420px] overflow-hidden' : ''}"
                      >
                        {@html sanitizeSteamHtml(g.detailedDescription)}
                      </div>

                      {#if isDescriptionOverflowing && !isDescriptionExpanded}
                        <div class="absolute bottom-0 left-0 right-0 h-24 bg-gradient-to-t from-canvas via-canvas/85 to-transparent pointer-events-none"></div>
                      {/if}
                    </div>

                    {#if isDescriptionOverflowing}
                      <button
                        type="button"
                        class="w-full py-3.5 rounded-none bg-white/[0.025] text-xs font-medium text-accent hover:bg-white/[0.06] hover:text-white transition-colors duration-150 cursor-pointer flex items-center justify-center gap-1.5"
                        onclick={() => (isDescriptionExpanded = !isDescriptionExpanded)}
                      >
                        <span>{isDescriptionExpanded ? 'Свернуть описание' : 'Развернуть описание'}</span>
                        <ChevronDown class="w-3.5 h-3.5 transition-transform duration-200 {isDescriptionExpanded ? 'rotate-180' : ''}" />
                      </button>
                    {/if}
                  {:else}
                    <p class="px-6 sm:px-8 py-7 text-xs text-white/40">
                      Описание отсутствует.
                    </p>
                  {/if}
                </div>

                <!-- Right Preview Rail -->
                <div class="col-span-12 xl:col-span-4 border-t xl:border-t-0 border-white/[0.06] bg-panel/25 min-w-0">
                  {#if g.pcRequirements}
                    <div class="px-6 py-6 space-y-3">
                      <div class="flex items-center justify-between gap-2">
                        <h4 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
                          Системные требования
                        </h4>
                        <button
                          type="button"
                          class="text-[11px] text-accent hover:text-white transition-colors cursor-pointer"
                          onclick={() => (activeTab = 'requirements')}
                        >
                          Подробнее
                        </button>
                      </div>
                      <div class="steam-html-content text-xs text-white/65 leading-relaxed [&_ul]:my-2 [&_ul]:pl-4 [&_li]:mb-1 [&_strong]:text-white/90 [&_h2]:text-xs [&_h2]:font-medium [&_h2]:text-white/85">
                        {@html sanitizeSteamHtml(g.pcRequirements)}
                      </div>
                    </div>
                  {:else}
                    <div class="px-6 py-6 space-y-4 text-xs">
                      <h4 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
                        Сведения о релизе
                      </h4>
                      <dl class="space-y-2.5">
                        <div class="flex items-baseline justify-between gap-3">
                          <dt class="text-white/45">Источник</dt>
                          <dd class="text-white/85 text-right">{downloadSourceInfo?.shortName || (isTorrent ? 'Торрент' : 'FTP')}</dd>
                        </div>
                        {#if activeVariant?.sizeDisplay || formatSizeDisplay(g)}
                          <div class="flex items-baseline justify-between gap-3">
                            <dt class="text-white/45">Размер</dt>
                            <dd class="font-mono text-white/90 tabular-nums">{activeVariant?.sizeDisplay || formatSizeDisplay(g)}</dd>
                          </div>
                        {/if}
                        {#if activeVariant?.rawName || g.rawName}
                          <div class="space-y-1 pt-1">
                            <dt class="text-white/45">Релиз</dt>
                            <dd class="font-mono text-[11px] text-white/80 break-words leading-relaxed">{activeVariant?.rawName || g.rawName}</dd>
                          </div>
                        {/if}
                      </dl>
                    </div>
                  {/if}
                </div>
              </div>
            {/if}
          {:else}
            <!-- Raw / Unenriched Releases: Direct Flush 2-Column Technical Ledger -->
            {@render technicalLedger()}
          {/if}
        </div>

        <!-- Sharp Full-Viewport Media Lightbox -->
        {#if isLightboxOpen && activeMedia?.type === 'image'}
          <div
            data-surface="dark"
            data-nav-zone="modal"
            class="fixed inset-0 z-[70] bg-black/95 flex flex-col select-none animate-fade-in"
            role="dialog"
            aria-modal="true"
            aria-label="Просмотрщик скриншотов"
          >
            <!-- Top Flush Bar -->
            <div class="h-12 border-b border-white/[0.06] flex items-stretch justify-between flex-shrink-0">
              <div class="px-5 flex items-center gap-3 min-w-0">
                <span class="text-xs font-medium text-white/90 truncate">{getDisplayTitle(g)}</span>
                <span class="text-white/25">/</span>
                <span class="font-mono text-[11.5px] text-white/60 tabular-nums flex-shrink-0">
                  {padIndex(activeMediaIndex + 1)} / {padIndex(mediaList.length)}
                </span>
              </div>

              <div class="flex items-stretch flex-shrink-0">
                <button
                  type="button"
                  class="w-12 hover:bg-white hover:text-black text-white/80 flex items-center justify-center cursor-pointer transition-colors"
                  onclick={toggleScreenshotFullscreen}
                  title="На весь экран"
                >
                  {#if isScreenshotFullscreen}
                    <Minimize2 class="w-4 h-4" />
                  {:else}
                    <Maximize2 class="w-4 h-4" />
                  {/if}
                </button>
                <button
                  type="button"
                  class="w-12 hover:bg-white hover:text-black text-white/80 flex items-center justify-center cursor-pointer transition-colors"
                  onclick={closeMediaLightbox}
                  title="Закрыть [Esc]"
                  aria-label="Закрыть просмотрщик"
                >
                  <X class="w-4 h-4" />
                </button>
              </div>
            </div>

            <!-- Center Stage -->
            <div
              class="flex-1 relative flex items-center justify-center overflow-hidden p-4 sm:p-8"
              onclick={(e) => {
                if (e.target === e.currentTarget) closeMediaLightbox();
              }}
              role="presentation"
            >
              <img
                src={activeMedia.url}
                alt={activeMedia.name}
                class="max-w-full max-h-full object-contain select-none"
              />

              {#if mediaList.length > 1}
                <button
                  type="button"
                  class="absolute left-0 top-1/2 -translate-y-1/2 w-12 h-20 rounded-none bg-black/75 hover:bg-white hover:text-black text-white flex items-center justify-center cursor-pointer transition-colors"
                  onclick={prevMedia}
                  title="Предыдущее [←]"
                  aria-label="Предыдущее"
                >
                  <ChevronLeft class="w-6 h-6 stroke-[2]" />
                </button>
                <button
                  type="button"
                  class="absolute right-0 top-1/2 -translate-y-1/2 w-12 h-20 rounded-none bg-black/75 hover:bg-white hover:text-black text-white flex items-center justify-center cursor-pointer transition-colors"
                  onclick={nextMedia}
                  title="Следующее [→]"
                  aria-label="Следующее"
                >
                  <ChevronRight class="w-6 h-6 stroke-[2]" />
                </button>
              {/if}
            </div>

            <!-- Bottom Flush Filmstrip -->
            {#if mediaList.length > 1}
              <div class="h-[68px] border-t border-white/[0.06] bg-black flex items-stretch gap-[2px] overflow-x-auto flex-shrink-0">
                {#each mediaList as item, idx}
                  <button
                    type="button"
                    class="relative flex-shrink-0 h-full aspect-video rounded-none overflow-hidden bg-black cursor-pointer transition-opacity duration-150 {activeMediaIndex === idx ? 'opacity-100' : 'opacity-40 hover:opacity-85'}"
                    onclick={() => {
                      activeMediaIndex = idx;
                      if (item.type === 'video') closeMediaLightbox();
                    }}
                    title={item.name}
                  >
                    <img
                      src={item.type === 'video' ? item.thumbnail : item.url}
                      alt={item.name}
                      class="w-full h-full object-cover"
                    />
                    {#if item.type === 'video'}
                      <div class="absolute inset-0 bg-black/40 flex items-center justify-center text-white">
                        <Play size={14} weight="fill" />
                      </div>
                    {/if}
                    {#if activeMediaIndex === idx}
                      <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent"></span>
                    {/if}
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        {/if}

        <!-- Launch Config Modal (Sharp 90° SteamOS 3) -->
        {#if isLaunchConfigOpen && (favoriteItem || isGameInFavorites)}
          <button
            type="button"
            aria-label="Закрыть настройки запуска"
            class="fixed inset-0 z-50 bg-black/70 cursor-default p-0 m-0 w-full h-full"
            onclick={() => (isLaunchConfigOpen = false)}
          ></button>

          <div class="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 pointer-events-none">
            <div class="pointer-events-auto w-full max-w-lg bg-panel border border-white/[0.12] rounded-none flex flex-col overflow-hidden divide-y divide-white/[0.08] animate-fade-in">
              <div class="flex items-center justify-between px-6 py-4">
                <div class="flex items-center gap-2.5 min-w-0">
                  <Settings class="w-4 h-4 text-accent flex-shrink-0" />
                  <span class="text-sm font-medium text-white truncate">
                    Запуск — {getDisplayTitle(g)}
                  </span>
                </div>
                <button
                  type="button"
                  class="w-8 h-8 flex-shrink-0 flex items-center justify-center rounded-none text-white/45 hover:text-white hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
                  onclick={() => (isLaunchConfigOpen = false)}
                >
                  <X class="w-4 h-4" />
                </button>
              </div>

              <div class="px-6 py-5 space-y-4">
                {#if isScanningCandidates}
                  <div class="flex items-center gap-2 text-xs text-white/50 py-1">
                    <RefreshCw class="w-3.5 h-3.5 animate-spin text-white/50" />
                    <span>Поиск .exe...</span>
                  </div>
                {:else if lcCandidates && lcCandidates.length > 0}
                  <div class="space-y-2">
                    <div class="text-[11px] font-medium uppercase tracking-wider text-white/40">
                      Найдено ({lcCandidates.length})
                    </div>
                    <div class="flex flex-col bg-canvas/50 max-h-32 overflow-y-auto">
                      {#each lcCandidates as cand}
                        {@const fileName = cand.split(/[/\\]/).pop()}
                        {@const isSelected = lcExePath === cand}
                        <button
                          type="button"
                          class="text-left flex items-center justify-between px-3 py-2 rounded-none text-xs font-mono transition-colors duration-150 cursor-pointer {isSelected ? 'bg-white/[0.09] text-white font-medium' : 'bg-transparent hover:bg-white/[0.05] text-white/75'}"
                          onclick={() => { lcExePath = cand; }}
                        >
                          <span class="truncate">{fileName}</span>
                          {#if isSelected}
                            <Check class="w-3.5 h-3.5 text-accent flex-shrink-0 ml-2" />
                          {/if}
                        </button>
                      {/each}
                    </div>
                  </div>
                {/if}

                <div class="space-y-1.5">
                  <label for="launch-config-exe-input" class="text-[11px] font-medium uppercase tracking-wider text-white/40">
                    Исполняемый файл
                  </label>
                  <div class="flex items-stretch gap-0 border border-white/[0.10]">
                    <input
                      id="launch-config-exe-input"
                      type="text"
                      bind:value={lcExePath}
                      placeholder="C:\Games\game.exe"
                      spellcheck="false"
                      class="flex-1 min-w-0 bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-xs font-mono rounded-none px-3 py-2.5 focus:outline-none transition-colors duration-150"
                    />
                    <button
                      type="button"
                      title="Выбрать файл"
                      class="flex-shrink-0 w-10 flex items-center justify-center rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
                      onclick={handleBrowseExe}
                    >
                      <Folder class="w-4 h-4" />
                    </button>
                  </div>
                  {#if lcExePath}
                    <p class="text-[10.5px] text-white/35 font-mono truncate">{lcExePath}</p>
                  {/if}
                </div>

                <div class="space-y-1.5">
                  <label for="launch-config-args-input" class="text-[11px] font-medium uppercase tracking-wider text-white/40">
                    Аргументы
                  </label>
                  <input
                    id="launch-config-args-input"
                    type="text"
                    bind:value={lcLaunchArgs}
                    placeholder="-dx12 -fullscreen"
                    spellcheck="false"
                    class="w-full border border-white/[0.10] bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-xs font-mono rounded-none px-3 py-2.5 focus:outline-none transition-colors duration-150"
                  />
                </div>
              </div>

              <div class="flex items-stretch">
                {#if lcExePath.trim()}
                  <button
                    type="button"
                    disabled={lcSaving}
                    class="h-11 px-5 flex items-center justify-center gap-2 rounded-none bg-transparent hover:bg-white/[0.07] text-white text-xs font-medium transition-colors duration-150 cursor-pointer"
                    onclick={() => handleSaveLaunchConfig(true)}
                  >
                    <Play class="w-3.5 h-3.5 fill-current text-accent" />
                    <span>Запустить</span>
                  </button>
                {/if}

                <button
                  type="button"
                  disabled={lcSaving}
                  class="flex-1 h-11 flex items-center justify-center gap-2 rounded-none text-xs font-semibold uppercase tracking-wider transition-colors duration-150 cursor-pointer {lcSaveSuccess ? 'bg-white/[0.12] text-accent' : 'bg-white text-canvas hover:bg-white/90'}"
                  onclick={() => handleSaveLaunchConfig(false)}
                >
                  {#if lcSaveSuccess}
                    <Check class="w-4 h-4" />
                    <span>Сохранено</span>
                  {:else}
                    <span>{lcSaving ? 'Сохранение...' : 'Сохранить'}</span>
                  {/if}
                </button>

                <button
                  type="button"
                  class="h-11 px-5 rounded-none text-xs font-medium text-white/60 hover:text-white bg-transparent hover:bg-white/[0.07] transition-colors duration-150 cursor-pointer"
                  onclick={() => (isLaunchConfigOpen = false)}
                >
                  Отмена
                </button>
              </div>
            </div>
          </div>
        {/if}

        <!-- Toast Copy Feedback -->
        {#if copiedTextFeedback}
          <div class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 px-4 py-2.5 rounded-none border border-white/[0.14] bg-elevated text-white/90 text-xs font-medium flex items-center gap-2 animate-fade-in">
            <Check class="w-3.5 h-3.5 text-accent" />
            <span>{copiedTextFeedback}</span>
          </div>
        {/if}

        <!-- Toast Launch Error Feedback -->
        {#if launchErrorFeedback}
          <div class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 px-4 py-2.5 rounded-none border border-rose-500/40 bg-[#211316] text-rose-200 text-xs font-medium flex items-center gap-2 animate-fade-in">
            <X class="w-3.5 h-3.5 text-rose-400 flex-shrink-0" />
            <span>{launchErrorFeedback}</span>
          </div>
        {/if}
      </div>

      <!-- STEAM METADATA MATCHER & APPID EDITOR MODAL (Sharp 90° SteamOS 3) -->
      {#if isSteamModalOpen}
        <div
          data-nav-zone="modal"
          class="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4 sm:p-8"
          onclick={(e) => {
            if (e.target === e.currentTarget) isSteamModalOpen = false;
          }}
          role="presentation"
        >
          <div
            class="bg-panel border border-white/[0.12] rounded-none w-full max-w-[840px] sm:min-h-[600px] max-h-[88vh] overflow-hidden flex flex-col divide-y divide-white/[0.08] animate-fade-in"
            role="dialog"
            aria-modal="true"
          >
            <div class="px-6 py-4 flex items-center justify-between gap-4">
              <div class="space-y-0.5 min-w-0">
                <div class="flex items-center gap-2">
                  <Link2 class="w-4 h-4 text-accent" />
                  <h3 class="text-sm font-medium text-white">Привязка Steam</h3>
                </div>
                <p class="text-xs text-white/45 truncate max-w-xl">{getDisplayTitle(g)}</p>
              </div>

              <button
                data-nav-item
                class="text-white/45 hover:text-white w-8 h-8 flex items-center justify-center rounded-none hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
                onclick={() => (isSteamModalOpen = false)}
                aria-label="Закрыть"
              >
                <X class="w-5 h-5" />
              </button>
            </div>

            <div class="px-6 py-5 space-y-5 overflow-y-auto flex-1 flex flex-col">
              <div class="space-y-2">
                <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Поиск в Steam</span>
                <form
                  onsubmit={(e) => {
                    e.preventDefault();
                    performSteamSearch();
                  }}
                  class="flex items-stretch border border-white/[0.10]"
                >
                  <div class="relative flex-1">
                    <Search class="w-4 h-4 text-white/35 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                    <input
                      data-nav-item
                      type="text"
                      bind:value={steamSearchTerm}
                      placeholder="Название игры..."
                      class="w-full bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-[13px] rounded-none pl-10 pr-4 py-2.5 focus:outline-none transition-colors duration-150"
                    />
                  </div>

                  <button
                    data-nav-item
                    type="submit"
                    disabled={isSearchingSteam}
                    class="px-5 py-2.5 text-xs font-semibold uppercase tracking-wider bg-white text-canvas hover:bg-white/90 rounded-none cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
                  >
                    {#if isSearchingSteam}
                      <RefreshCw class="w-3.5 h-3.5 animate-spin" />
                      <span>Поиск...</span>
                    {:else}
                      <Search class="w-3.5 h-3.5" />
                      <span>Искать</span>
                    {/if}
                  </button>
                </form>
              </div>

              <div class="space-y-2 flex-1 flex flex-col min-h-0">
                <div class="flex items-center justify-between text-[11px] font-medium uppercase tracking-wider text-white/40">
                  <span>Совпадения</span>
                  {#if steamCandidates.length > 0}
                    <span class="font-mono tabular-nums">{steamCandidates.length}</span>
                  {/if}
                </div>

                {#if isSearchingSteam}
                  <div class="flex-1 min-h-[240px] flex items-center justify-center gap-2 text-xs text-white/45 border border-white/[0.08]">
                    <RefreshCw class="w-4 h-4 animate-spin text-accent" />
                    <span>Поиск...</span>
                  </div>
                {:else if steamCandidates.length === 0}
                  <div class="flex-1 min-h-[240px] flex items-center justify-center text-xs text-white/40 border border-white/[0.08]">
                    Ничего не найдено
                  </div>
                {:else}
                  <div class="flex-1 min-h-[240px] max-h-[380px] overflow-y-auto bg-canvas/50">
                    {#each steamCandidates as candidate}
                      {@const isCurrent = g.steamAppId === candidate.appId}
                      {@const matchPercent = Math.round(candidate.score * 100)}

                      <div class="px-4 py-3 rounded-none {isCurrent ? 'bg-white/[0.07]' : 'hover:bg-white/[0.04]'} flex items-center justify-between gap-4 transition-colors duration-150">
                        <div class="flex items-center gap-3.5 min-w-0">
                          {#if candidate.tinyImage}
                            <img src={candidate.tinyImage} alt="" class="w-[76px] h-[36px] object-cover rounded-none flex-shrink-0 bg-black" />
                          {:else}
                            <div class="w-[76px] h-[36px] rounded-none bg-white/[0.05] flex items-center justify-center flex-shrink-0">
                              <Disc class="w-4 h-4 text-white/35" />
                            </div>
                          {/if}

                          <div class="min-w-0 space-y-0.5">
                            <div class="flex items-center gap-2.5">
                              <span class="text-[13.5px] font-medium text-white truncate">{candidate.name}</span>
                              <span class="text-[11px] font-mono text-accent tabular-nums shrink-0">
                                {matchPercent}%
                              </span>
                            </div>
                            <span class="text-[11px] font-mono text-white/40 tabular-nums block">AppID: {candidate.appId}</span>
                          </div>
                        </div>

                        <button
                          data-nav-item
                          disabled={isSavingSteam || isCurrent}
                          class="px-4 py-2 text-xs font-medium rounded-none cursor-pointer flex items-center gap-1.5 flex-shrink-0 transition-colors duration-150 disabled:opacity-50 {isCurrent ? 'bg-white/[0.08] text-white/55' : 'bg-white text-canvas hover:bg-white/90'}"
                          onclick={() => handleLinkAppId(candidate.appId)}
                        >
                          {#if isCurrent}
                            <Check class="w-3.5 h-3.5 text-accent" />
                            <span>Привязано</span>
                          {:else}
                            <Link2 class="w-3.5 h-3.5" />
                            <span>Выбрать</span>
                          {/if}
                        </button>
                      </div>
                    {/each}
                  </div>
                {/if}
              </div>

              <div class="space-y-2">
                <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Steam AppID вручную</span>
                <div class="flex items-stretch border border-white/[0.10]">
                  <input
                    data-nav-item
                    type="text"
                    bind:value={directAppIdInput}
                    placeholder="Например: 33230"
                    class="flex-1 bg-white/[0.03] focus:bg-white/[0.06] text-white/90 placeholder-white/30 text-[13px] font-mono rounded-none px-3.5 py-2.5 focus:outline-none transition-colors duration-150"
                  />
                  <button
                    data-nav-item
                    disabled={isSavingSteam || !directAppIdInput.trim()}
                    class="px-5 py-2.5 text-xs font-medium rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-white cursor-pointer disabled:opacity-40 transition-colors duration-150"
                    onclick={handleApplyDirectAppId}
                  >
                    Применить
                  </button>
                </div>
              </div>
            </div>

            <div class="flex items-stretch justify-between text-xs">
              <div>
                {#if g.steamAppId && g.steamAppId !== 0}
                  <button
                    data-nav-item
                    disabled={isSavingSteam}
                    class="h-11 px-6 rounded-none text-rose-400 hover:bg-rose-500/15 hover:text-rose-300 font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-50 transition-colors duration-150"
                    onclick={handleUnlinkMetadata}
                  >
                    <Unlink class="w-3.5 h-3.5" />
                    <span>Отвязать</span>
                  </button>
                {/if}
              </div>

              <button
                data-nav-item
                class="h-11 px-6 rounded-none bg-transparent hover:bg-white/[0.08] text-white text-xs font-medium cursor-pointer transition-colors duration-150"
                onclick={() => (isSteamModalOpen = false)}
              >
                Закрыть
              </button>
            </div>
          </div>
        </div>
      {/if}
    {/if}
  {:else}
    <!-- Empty Placeholder / Loading State -->
    <div class="flex-1 flex flex-col items-center justify-center text-[#5a6170] space-y-3">
      {#if isLoading}
        <div class="flex-1 flex flex-col items-center justify-center gap-6 select-none">
          <div class="flex flex-col items-center gap-5">
            <div class="w-32 h-px bg-white/[0.06] overflow-hidden relative">
              <div class="absolute inset-y-0 left-0 w-1/3 bg-white/30 animate-[loading-sweep_1.4s_ease-in-out_infinite]"></div>
            </div>
            <p class="text-[11px] text-[#525a6c] font-mono tracking-wider uppercase">
              {loadingStatusText || 'Загрузка...'}
            </p>
          </div>
        </div>
      {:else}
        <Layers class="w-9 h-9 stroke-[1.5] text-white/25" />
        <p class="text-xs font-medium text-muted">Выберите игру из списка</p>
        <p class="text-[11px] font-mono text-white/30">↑ / ↓ навигация · Ctrl + F поиск</p>
      {/if}
    </div>
  {/if}
</div>

<style>
  @property --game-accent {
    syntax: '<color>';
    inherits: true;
    initial-value: #66c0f4;
  }

  .panel-detail {
    transition: --game-accent 0.5s cubic-bezier(0.4, 0, 0.2, 1);
  }
</style>
