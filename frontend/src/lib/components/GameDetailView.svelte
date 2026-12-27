<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { slide } from 'svelte/transition';
  import { sanitizeSteamHtml } from '../utils/sanitizeHtml';
  import { toSteamImageProxyUrl } from '../utils/mediaUtils';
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
      const header = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/header.jpg`;
      if (!imageLoadFailed[header]) return header;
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
    if (pageDetails?.backgroundUrl && !imageLoadFailed[pageDetails.backgroundUrl]) {
      return pageDetails.backgroundUrl;
    }
    if (g.backgroundImage && !imageLoadFailed[g.backgroundImage]) {
      return g.backgroundImage;
    }
    if (g.steamAppId && g.steamAppId > 0) {
      const v6b = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page_bg_generated_v6b.jpg`;
      if (!imageLoadFailed[v6b]) return v6b;
      const pageBg = `https://shared.steamstatic.com/store_item_assets/steam/apps/${g.steamAppId}/page.bg.jpg`;
      if (!imageLoadFailed[pageBg]) return pageBg;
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

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key === 'Escape' && isVariantDropdownOpen) {
      e.preventDefault();
      e.stopPropagation();
      isVariantDropdownOpen = false;
      return;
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
    const tabs: ('description' | 'info' | 'requirements' | 'specs' | 'reviews')[] = ['description', 'info'];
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
    const _desc = pageDetails?.game?.detailedDescription || game?.detailedDescription || '';
    if (!el || !_desc) {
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
  class="flex-1 flex flex-col h-full overflow-y-auto relative select-none bg-canvas panel-detail font-sans"
  style="--game-accent: {dynamicAccentColor}; --game-accent-text: {dynamicAccentTextColor};"
>
  {#if game}
    {#if isSwitching}
      <!-- Minimal Skeleton -->
      <div class="relative z-10 w-full max-w-[1280px] mx-auto flex flex-col flex-1 p-4 sm:p-6 lg:p-8 space-y-6 pb-20 select-none" aria-hidden="true">

        <!-- Showcase skeleton -->
        <div class="w-full space-y-4 mb-6">
          <div class="sk-line h-3.5 w-48"></div>
          <div class="sk-line h-8 w-80"></div>

          <div class="grid grid-cols-12 gap-4 lg:gap-6 items-stretch">
            <div class="col-span-12 xl:col-span-8 space-y-3 flex flex-col justify-between">
              <div class="sk-block w-full flex-1 min-h-[260px] rounded-[10px]"></div>
              <div class="flex gap-2 flex-shrink-0">
                {#each [1,2,3,4] as _}
                  <div class="sk-block flex-shrink-0 w-28 aspect-video rounded-[6px]"></div>
                {/each}
              </div>
            </div>

            <div class="col-span-12 xl:col-span-4 space-y-4 py-1">
              <div class="sk-block w-full aspect-[460/215] rounded-[8px]"></div>
              <div class="space-y-2">
                <div class="sk-line h-3.5 w-full"></div>
                <div class="sk-line h-3.5 w-5/6"></div>
                <div class="sk-line h-3.5 w-3/4"></div>
              </div>
              <div class="space-y-2.5 pt-2">
                <div class="sk-line h-3 w-1/2"></div>
                <div class="sk-line h-3 w-2/3"></div>
                <div class="sk-line h-3 w-1/3"></div>
              </div>
            </div>
          </div>

          <div class="sk-block h-20 w-full rounded-[10px]"></div>
        </div>

      </div>

    {:else}
      {@const g = pageDetails?.game || game}
      {@const bgUrl = getHeroBackgroundUrl(g)}
      {@const coverUrl = getPrimaryCoverUrl(g)}
      {@const hasCover = !!(coverUrl && !imageLoadFailed[coverUrl])}
      {@const logoUrl = pageDetails?.logoUrl}
      {@const hasLogo = !!(logoUrl && !imageLoadFailed[logoUrl] && !isHorizontalAsset(logoUrl))}
      {@const headerBannerUrl = getHeaderBannerUrl(g)}

      <!-- Atmospheric Steam Backdrop with Dark Scrim for High-Contrast Readability -->
      {#if bgUrl}
      <div
        class="theme-ambient-backdrop absolute top-0 left-0 right-0 h-[650px] overflow-hidden pointer-events-none z-0 select-none"
        style="mask-image: linear-gradient(to bottom, rgba(0,0,0,1) 0%, rgba(0,0,0,0.85) 30%, rgba(0,0,0,0.2) 70%, rgba(0,0,0,0) 95%); -webkit-mask-image: linear-gradient(to bottom, rgba(0,0,0,1) 0%, rgba(0,0,0,0.85) 30%, rgba(0,0,0,0.2) 70%, rgba(0,0,0,0) 95%);"
      >
        <img
          src={bgUrl}
          alt=""
          referrerpolicy="no-referrer"
          class="w-full h-full object-cover object-top brightness-75 contrast-105 opacity-85"
          onerror={() => {
            imageLoadFailed[bgUrl] = true;
          }}
        />
        <div class="absolute inset-0 bg-gradient-to-b from-canvas/30 via-canvas/65 to-canvas"></div>
        <div class="absolute inset-0 bg-gradient-to-r from-canvas/75 via-transparent to-canvas/75"></div>
      </div>
    {/if}

    <!-- Main Stage Container -->
    <div class="relative z-10 w-full max-w-[1280px] mx-auto flex flex-col flex-1 p-5 sm:p-6 lg:p-8 space-y-8 pb-20">
      
      <!-- TOP SHOWCASE BLOCK -->
      <div class="w-full space-y-5">
        
        <!-- Breadcrumbs & Quick Steam Link -->
        <div class="flex items-center justify-between gap-4 text-xs">
          <div class="flex items-center gap-1.5 text-white/45 truncate">
            <button
              type="button"
              class="hover:text-white cursor-pointer transition-colors duration-150"
              onclick={() => onSelectGenre('')}
            >
              Все игры
            </button>
            {#if g.genres && g.genres[0]}
              <span class="text-white/20 select-none">›</span>
              <button
                type="button"
                class="hover:text-white cursor-pointer transition-colors duration-150"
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
              class="px-3 py-1.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer inline-flex items-center gap-1.5 flex-shrink-0"
              onclick={handleOpenSteamStore}
              title="Открыть в Steam"
            >
              <SteamLogo size={14} weight="bold" class="text-accent" />
              <span>В Steam</span>
              <ExternalLink class="w-3 h-3 text-white/45" />
            </button>
          {/if}
        </div>

        <!-- Clean Normalized Game Title -->
        <div>
          <h1 class="text-2xl sm:text-3xl lg:text-[34px] font-semibold text-white tracking-tight leading-tight">
            {getDisplayTitle(g)}
          </h1>
        </div>

        <!-- 2-Column Showcase Grid: Left Media Player & Right Metadata Sidebar -->
        <div class="grid grid-cols-12 gap-4 lg:gap-6 items-stretch">
          
          <!-- LEFT COLUMN: Media Player & Thumbnails (~67%) -->
          <div class="col-span-12 xl:col-span-8 flex flex-col justify-between min-w-0 space-y-3">
            <!-- Viewport -->
            <div
              data-surface="dark"
              bind:this={screenshotViewport}
              class="relative w-full aspect-video overflow-hidden group/viewer flex items-center justify-center select-none {isScreenshotFullscreen ? 'w-screen h-screen max-w-none max-h-none rounded-none bg-black' : 'max-h-[480px] rounded-[10px] bg-black/50'}"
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
                        class="h-8 px-4 rounded-[6px] bg-white text-[#0b0d12] hover:bg-white/90 text-xs font-medium inline-flex items-center gap-1.5 cursor-pointer transition-colors"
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
                <img
                  src={activeMedia.url}
                  alt={activeMedia.name}
                  class="w-full h-full object-contain cursor-pointer select-none"
                  ondblclick={toggleScreenshotFullscreen}
                />

                <!-- Prev / Next Navigation Arrows -->
                {#if mediaList.length > 1}
                  <button
                    type="button"
                    data-nav-item
                    class="absolute left-3 top-1/2 -translate-y-1/2 w-9 h-9 rounded-full bg-black/55 hover:bg-black/80 text-white/80 hover:text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
                    onclick={prevMedia}
                    title="Предыдущее [←]"
                    aria-label="Предыдущее медиа"
                  >
                    <ChevronLeft class="w-5 h-5 stroke-[2.5]" />
                  </button>

                  <button
                    type="button"
                    data-nav-item
                    class="absolute right-3 top-1/2 -translate-y-1/2 w-9 h-9 rounded-full bg-black/55 hover:bg-black/80 text-white/80 hover:text-white opacity-0 group-hover/viewer:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
                    onclick={nextMedia}
                    title="Следующее [→]"
                    aria-label="Следующее медиа"
                  >
                    <ChevronRight class="w-5 h-5 stroke-[2.5]" />
                  </button>
                {/if}

                <!-- Fullscreen Button -->
                <div class="absolute top-3 right-3 flex items-center gap-2 opacity-0 group-hover/viewer:opacity-100 focus-within:opacity-100 transition-opacity duration-150 z-20">
                  <button
                    type="button"
                    data-nav-item
                    class="p-2 rounded-[6px] bg-black/60 hover:bg-black/85 text-white cursor-pointer transition-colors duration-150"
                    onclick={toggleScreenshotFullscreen}
                    title={isScreenshotFullscreen ? "Выйти из полноэкранного режима" : "На весь экран"}
                  >
                    {#if isScreenshotFullscreen}
                      <Minimize2 class="w-4 h-4" />
                    {:else}
                      <Maximize2 class="w-4 h-4" />
                    {/if}
                  </button>
                </div>

                <!-- Bottom-Left Label -->
                <div class="absolute bottom-3 left-3 px-2.5 py-1 rounded-[6px] bg-black/75 text-[11px] font-medium text-white/85 pointer-events-none flex items-center gap-2">
                  <ImageIcon class="w-3.5 h-3.5 text-white/55" />
                  <span class="font-mono text-white/80 tabular-nums">{activeMediaIndex + 1} / {mediaList.length}</span>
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
                  <div class="w-12 h-12 rounded-[8px] bg-white/[0.03] flex items-center justify-center text-white/40">
                    <Disc class="w-6 h-6 stroke-[1.5]" />
                  </div>
                  <div class="text-xs text-white/45">
                    Нет медиаматериалов
                  </div>
                </div>
              {/if}
            </div>

            <!-- Horizontal Thumbnail Strip (isolated dark media islands so overlays stay crisp in light theme) -->
            {#if mediaList.length > 1}
              <div
                class="flex items-center gap-2 overflow-x-auto pb-2 flex-shrink-0"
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
                    class="relative flex-shrink-0 w-28 sm:w-32 aspect-video rounded-[6px] overflow-hidden bg-[#0b0d12] transition-opacity duration-150 cursor-pointer group/thumb text-left {activeMediaIndex === idx ? 'opacity-100 ring-1 ring-inset ring-accent' : 'opacity-65 hover:opacity-95'}"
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
                        <div class="w-6 h-6 rounded-[5px] bg-black/75 flex items-center justify-center text-white">
                          <Play size={12} weight="fill" />
                        </div>
                      </div>
                      <span class="absolute bottom-1 inset-x-1 text-[9px] leading-tight font-medium text-white truncate px-1.5 py-0.5 bg-black/75 rounded-[4px] flex items-center gap-1 z-10">
                        <Film class="w-2.5 h-2.5 text-white/80 shrink-0" />
                        <span class="truncate">{item.name}</span>
                      </span>
                    {:else}
                      <span class="absolute bottom-1 right-1 text-[9px] leading-tight font-mono font-medium text-white px-1.5 py-0.5 bg-black/75 rounded-[4px] z-10 tabular-nums">
                        {idx + 1}
                      </span>
                    {/if}
                  </button>
                {/each}
              </div>
            {/if}

          </div>

          <!-- RIGHT COLUMN: Header Capsule + Open Synopsis + Specs + Tags (no borders) -->
          <div class="col-span-12 xl:col-span-4 flex flex-col justify-between gap-4 text-xs min-w-0">
            
            <div class="space-y-4">
              <!-- Capsule / Header Banner (Steam Landscape 460x215) -->
              {#if headerBannerUrl && mediaList.length > 0}
                <div class="w-full aspect-[460/215] rounded-[8px] overflow-hidden bg-black/40 flex-shrink-0">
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

              <!-- Short Synopsis -->
              {#if g.shortDescription}
                <div class="text-[13px] text-white/75 leading-relaxed font-normal line-clamp-3 sm:line-clamp-4">
                  {@html sanitizeSteamHtml(g.shortDescription)}
                </div>
              {/if}

              <!-- Metadata Specs Table -->
              <div class="space-y-2">
                <!-- Steam Community Reviews -->
                {#if (g.totalReviews && g.totalReviews > 0) || (g.reviewPercent && g.reviewPercent > 0)}
                  {@const isPositive = (g.reviewPercent || 0) >= 70}
                  {@const isMixed = (g.reviewPercent || 0) >= 40 && (g.reviewPercent || 0) < 70}
                  <div class="flex items-baseline justify-between gap-2 py-0.5">
                    <span class="text-[11.5px] text-white/45 flex-shrink-0">Обзоры</span>
                    <span class="text-right font-medium min-w-0 {isPositive ? 'text-accent' : isMixed ? 'text-amber-400' : 'text-rose-400'}">
                      {g.reviewScoreDesc || (isPositive ? 'Положительные' : isMixed ? 'Смешанные' : 'Отрицательные')}
                      {#if g.totalReviews}
                        <span class="text-[11px] font-mono text-white/40 ml-1 tabular-nums">({formatReviewsCount(g.totalReviews)})</span>
                      {/if}
                    </span>
                  </div>
                {:else if g.metacriticScore && g.metacriticScore > 0}
                  <div class="flex items-baseline justify-between gap-2 py-0.5">
                    <span class="text-[11.5px] text-white/45 flex-shrink-0">Metacritic</span>
                    <span class="text-right font-mono font-semibold text-amber-400 tabular-nums">{g.metacriticScore} / 100</span>
                  </div>
                {/if}

                <!-- Release Date -->
                {#if g.releaseDate}
                  <div class="flex items-baseline justify-between gap-2 py-0.5">
                    <span class="text-[11.5px] text-white/45 flex-shrink-0">Релиз</span>
                    <span class="text-right text-white/90 font-medium">{g.releaseDate}</span>
                  </div>
                {/if}

                <!-- Developer -->
                {#if g.developers && g.developers.length > 0}
                  <div class="flex items-baseline justify-between gap-2 py-0.5">
                    <span class="text-[11.5px] text-white/45 flex-shrink-0">Разработчик</span>
                    <span class="text-right text-accent font-medium truncate max-w-[190px]" title={g.developers.join(', ')}>
                      {g.developers.join(', ')}
                    </span>
                  </div>
                {/if}

                <!-- Publisher -->
                {#if g.publishers && g.publishers.length > 0}
                  <div class="flex items-baseline justify-between gap-2 py-0.5">
                    <span class="text-[11.5px] text-white/45 flex-shrink-0">Издатель</span>
                    <span class="text-right text-accent font-medium truncate max-w-[190px]" title={g.publishers.join(', ')}>
                      {g.publishers.join(', ')}
                    </span>
                  </div>
                {/if}
              </div>
            </div>

            <!-- Popular User Tags -->
            {#if g.tags && g.tags.length > 0}
              <div class="space-y-2">
                <div class="text-[11px] uppercase tracking-wider text-white/40">
                  Метки
                </div>
                <div class="flex items-center gap-1.5 flex-wrap">
                  {#each g.tags.slice(0, 6) as tag}
                    <button
                      data-nav-item
                      type="button"
                      class="px-2.5 py-1 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-[11.5px] font-normal text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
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

        <!-- ACTION DECK: Smart Download / Play / Folder Controls (SINGLE FLAT TONAL SURFACE) -->
        <div class="w-full p-4 sm:p-5 rounded-[10px] bg-white/[0.025] space-y-4">
              
              {#snippet favoriteButton()}
                <div class="relative inline-flex items-center">
                  <button
                    bind:this={favoriteDropdownTriggerEl}
                    data-nav-item
                    type="button"
                    class="h-10 inline-flex items-center gap-2 text-xs px-3.5 rounded-[6px] transition-colors duration-150 cursor-pointer bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white"
                    onclick={(e) => {
                      e.stopPropagation();
                      isFavoriteDropdownOpen = !isFavoriteDropdownOpen;
                    }}
                    title="Избранное"
                  >
                    {#if effectiveFavoriteStatus === 'playing'}
                      <Gamepad2 class="w-3.5 h-3.5 text-accent" />
                      <span class="font-medium text-white/90">Прохожу</span>
                    {:else if effectiveFavoriteStatus === 'completed'}
                      <CheckCircle2 class="w-3.5 h-3.5 text-accent" />
                      <span class="font-medium text-white/90">Прошел</span>
                    {:else if effectiveFavoriteStatus === 'planned'}
                      <BookmarkCheck class="w-3.5 h-3.5 text-accent" />
                      <span class="font-medium text-white/90">В планах</span>
                    {:else}
                      <Bookmark class="w-3.5 h-3.5 text-white/55" />
                      <span class="text-white/70">В избранное</span>
                    {/if}
                    <ChevronDown class="w-3.5 h-3.5 text-white/45 transition-transform duration-200 {isFavoriteDropdownOpen ? 'rotate-180' : ''}" />
                  </button>

                  {#if isFavoriteDropdownOpen}
                    <div
                      bind:this={favoriteDropdownContainerEl}
                      class="absolute left-0 top-full mt-2 z-50 min-w-[190px] rounded-[8px] bg-elevated p-1.5 space-y-0.5 text-xs animate-fade-in"
                    >
                      <button
                        type="button"
                        class="w-full text-left flex items-center gap-2 px-3 py-2 rounded-[6px] transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'planned' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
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
                        class="w-full text-left flex items-center gap-2 px-3 py-2 rounded-[6px] transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'playing' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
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
                        class="w-full text-left flex items-center gap-2 px-3 py-2 rounded-[6px] transition-colors duration-150 cursor-pointer {effectiveFavoriteStatus === 'completed' ? 'bg-white/[0.08] text-white font-medium' : 'text-white/65 hover:bg-white/[0.06] hover:text-white'}"
                        onclick={() => handleToggleFavoriteStatus('completed')}
                      >
                        <CheckCircle2 class="w-3.5 h-3.5 text-accent" />
                        <span>Прошел</span>
                        {#if effectiveFavoriteStatus === 'completed'}
                          <Check class="w-3.5 h-3.5 ml-auto text-accent" />
                        {/if}
                      </button>

                      {#if effectiveFavoriteStatus}
                        <div class="pt-1.5 mt-1">
                          <button
                            type="button"
                            class="w-full text-left flex items-center gap-2 px-3 py-2 rounded-[6px] text-rose-400 hover:bg-rose-500/15 transition-colors duration-150 cursor-pointer"
                            onclick={handleRemoveFavorite}
                          >
                            <Trash2 class="w-3.5 h-3.5" />
                            <span>Удалить</span>
                          </button>
                        </div>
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
                    class="h-10 w-10 flex-shrink-0 flex items-center justify-center rounded-[6px] transition-colors duration-150 cursor-pointer bg-white/[0.05] hover:bg-white/[0.10] text-white/65 hover:text-white"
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
                    class="h-10 w-10 flex-shrink-0 flex items-center justify-center rounded-[6px] transition-colors duration-150 cursor-pointer bg-white/[0.05] hover:bg-white/[0.10] text-white/65 hover:text-white"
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
                    class="h-10 px-3.5 flex items-center justify-center gap-2 rounded-[6px] transition-colors duration-150 cursor-pointer text-xs font-medium {isGameInSteam ? 'bg-white/[0.08] text-accent hover:bg-white/[0.12]' : 'bg-white/[0.05] hover:bg-white/[0.10] text-white/70 hover:text-white'}"
                    onclick={handleAddToSteam}
                    disabled={isAddingToSteam}
                  >
                    {#if isAddingToSteam}
                      <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent flex-shrink-0" />
                      <span>В Steam...</span>
                    {:else if isGameInSteam}
                      <Check class="w-3.5 h-3.5 text-accent flex-shrink-0" />
                      <span>В Steam</span>
                    {:else}
                      <SteamLogo size={15} weight="bold" class="flex-shrink-0" />
                      <span>В Steam</span>
                    {/if}
                  </button>
                {/if}
              {/snippet}

              {#if isDownloadCompleted || pageDetails?.isInstalled}

                <!-- ALREADY INSTALLED / DOWNLOAD COMPLETED STATE -->
                <div class="space-y-3.5">
                  <div class="flex flex-wrap items-center justify-between gap-3">
                    <div class="flex flex-wrap items-center gap-2">
                      <button
                        data-nav-item
                        class="h-10 px-6 text-[13px] font-medium rounded-[6px] bg-white text-canvas hover:bg-white/90 flex items-center justify-center gap-2 cursor-pointer transition-colors duration-150"
                        onclick={handlePlayButtonClick}
                      >
                        <Play class="w-4 h-4 fill-current" />
                        <span>Играть</span>
                      </button>

                      {@render gearButton()}
                      {@render folderButton()}
                      <button
                        data-nav-item
                        type="button"
                        class="h-10 w-10 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/65 hover:text-white flex items-center justify-center transition-colors duration-150 cursor-pointer"
                        onclick={() => onStartDownload(selectedVariantId || g.id, customDownloadPath)}
                        title="Переустановить"
                      >
                        <RefreshCw class="w-4 h-4" />
                      </button>
                      {@render steamButton()}
                      {@render favoriteButton()}
                    </div>

                    <div class="flex items-center gap-2 text-xs font-mono">
                      <span class="text-accent font-medium">Установлено</span>
                      {#if formatSizeDisplay(g)}
                        <span class="text-white/25">·</span>
                        <span class="text-white/50 tabular-nums">{formatSizeDisplay(g)}</span>
                      {/if}
                    </div>
                  </div>

                  <!-- Metadata & Folder Path Row (no border-t, no inner boxes) -->
                  <div class="flex flex-wrap items-center justify-between gap-3 text-xs text-white/45 pt-0.5">
                    {#if pageDetails?.localPath}
                      <button
                        type="button"
                        class="inline-flex items-center gap-1.5 font-mono text-xs text-white/55 hover:text-white transition-colors duration-150 cursor-pointer truncate max-w-xs sm:max-w-md group"
                        onclick={handleOpenFolder}
                        title={pageDetails.localPath}
                      >
                        <Folder class="w-3.5 h-3.5 text-white/40 flex-shrink-0 group-hover:text-white transition-colors duration-150" />
                        <span class="truncate">{pageDetails.localPath}</span>
                      </button>
                    {/if}

                    {#if (activeVariant?.rawName || g.rawName)}
                      <div class="inline-flex items-center gap-1.5 font-mono text-xs text-white/40 ml-auto">
                        <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0" />
                        <span class="truncate max-w-[240px] sm:max-w-md" title={activeVariant?.rawName || g.rawName}>
                          {activeVariant?.rawName || g.rawName}
                        </span>
                      </div>
                    {/if}
                  </div>
                </div>

              {:else if isDownloading}
                <!-- ACTIVE DOWNLOADING / QUEUED STATE -->
                {@const prog = activeGameDownload || pageDetails?.downloadProgress}
                {@const dlStatus = activeGameDownload?.status || pageDetails?.downloadStatus}
                {@const isPaused = dlStatus === 'paused'}
                <div class="space-y-3.5">
                  <div class="flex flex-wrap items-center justify-between gap-3">
                    <!-- Left: Status & Speed -->
                    <div class="flex items-center gap-3 min-w-0">
                      <div class="flex items-center gap-2 text-sm font-medium text-white">
                        {#if isPaused}
                          <Pause class="w-4 h-4 text-amber-400 fill-current" />
                          <span>Пауза</span>
                        {:else if dlStatus === 'queued'}
                          <Clock class="w-4 h-4 text-white/55" />
                          <span>В очереди</span>
                        {:else if dlStatus === 'extracting'}
                          <RefreshCw class="w-4 h-4 text-emerald-400 animate-spin" />
                          <span>Распаковка...</span>
                        {:else if dlStatus === 'scanning'}
                          <RefreshCw class="w-4 h-4 text-accent animate-spin" />
                          <span>Метаданные...</span>
                        {:else}
                          <Download class="w-4 h-4 text-accent" />
                          <span>Загрузка</span>
                        {/if}
                        <span class="font-mono text-base {isPaused ? 'text-amber-400' : 'text-accent'} ml-1 tabular-nums">{Math.round(prog?.progressPercent || 0)}%</span>
                      </div>

                      {#if prog?.speedDisplay}
                        <div class="text-xs font-mono text-white/50 flex items-center gap-1.5 tabular-nums">
                          <span class="text-white/25">·</span>
                          <span class="text-white/90 font-medium">{prog.speedDisplay}</span>
                          {#if prog.etaDisplay}
                            <span class="text-white/40">({prog.etaDisplay})</span>
                          {/if}
                        </div>
                      {/if}
                    </div>

                    <!-- Right: Action Controls + Navigation + Favorite Button -->
                    <div class="flex flex-wrap items-center gap-2">
                      {#if isPaused}
                        <button
                          data-nav-item
                          type="button"
                          class="h-10 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                          onclick={handleResumeActiveDownload}
                        >
                          <Play class="w-3.5 h-3.5 fill-current text-accent" />
                          <span>Продолжить</span>
                        </button>
                      {:else}
                        <button
                          data-nav-item
                          type="button"
                          class="h-10 px-4 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                          onclick={handlePauseActiveDownload}
                        >
                          <Pause class="w-3.5 h-3.5 fill-current text-amber-400" />
                          <span>Пауза</span>
                        </button>
                      {/if}

                      <button
                        data-nav-item
                        type="button"
                        class="h-10 w-10 rounded-[6px] bg-white/[0.05] hover:bg-rose-500/20 text-white/60 hover:text-rose-300 flex items-center justify-center transition-colors duration-150 cursor-pointer"
                        onclick={handleCancelActiveDownload}
                        title="Отменить"
                      >
                        <X class="w-4 h-4" />
                      </button>

                      <button
                        data-nav-item
                        type="button"
                        class="h-10 px-3.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-white/75 hover:text-white flex items-center gap-2 text-xs font-medium transition-colors duration-150 cursor-pointer"
                        onclick={handleGoToDownloadsPage}
                      >
                        <Download class="w-3.5 h-3.5 text-white/55" />
                        <span>Загрузки</span>
                        <ExternalLink class="w-3 h-3 text-white/40" />
                      </button>

                      {@render favoriteButton()}
                    </div>
                  </div>

                  <!-- Progress Bar -->
                  <div
                    class="w-full h-1.5 rounded-full bg-white/[0.08] overflow-hidden cursor-pointer"
                    onclick={handleGoToDownloadsPage}
                    title="Перейти в Загрузки"
                    role="button"
                    tabindex="0"
                    onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') handleGoToDownloadsPage(); }}
                  >
                    <div
                      class="h-full rounded-full transition-all duration-300 {isPaused ? 'bg-amber-400' : 'bg-accent'}"
                      style="width: {Math.max(2, prog?.progressPercent || 0)}%;"
                    ></div>
                  </div>

                  <!-- Bottom Row: Path & Release Name -->
                  <div class="flex flex-wrap items-center justify-between gap-3 text-xs text-white/45 pt-0.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1.5 font-mono text-xs text-white/55 hover:text-white truncate max-w-xs sm:max-w-md text-left cursor-pointer transition-colors duration-150"
                      onclick={handleOpenFolder}
                      title={customDownloadPath}
                    >
                      <Folder class="w-3.5 h-3.5 text-white/40 flex-shrink-0" />
                      <span class="truncate">{customDownloadPath}</span>
                    </button>

                    {#if (activeVariant?.rawName || g.rawName)}
                      <div class="inline-flex items-center gap-1.5 font-mono text-xs text-white/40 ml-auto">
                        <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0" />
                        <span class="truncate max-w-[240px] sm:max-w-md" title={activeVariant?.rawName || g.rawName}>
                          {activeVariant?.rawName || g.rawName}
                        </span>
                      </div>
                    {/if}
                  </div>
                </div>

              {:else}
                <!-- NOT INSTALLED / READY TO DOWNLOAD STATE -->
                <div class="space-y-3.5">
                  <!-- Top Row: Actions on Left, Source & Seeds on Right -->
                  <div class="flex flex-wrap items-center justify-between gap-3">
                    <div class="flex flex-wrap items-center gap-2">
                      {#if hasCustomExe}
                        <!-- ИГРАТЬ via custom exe -->
                        <button
                          data-nav-item
                          class="h-10 px-6 text-[13px] font-medium rounded-[6px] bg-white text-canvas hover:bg-white/90 flex items-center gap-2 cursor-pointer transition-colors duration-150"
                          onclick={handleLaunchWithCustom}
                        >
                          <Play class="w-4 h-4 fill-current" />
                          <span>Играть</span>
                        </button>
                        {@render gearButton()}
                        {@render folderButton()}
                        {@render steamButton()}
                        {@render favoriteButton()}
                      {:else}
                        <!-- Unified Split Download Button (flat white, no border) -->
                        <div class="relative inline-flex items-stretch rounded-[6px] overflow-hidden bg-white text-canvas {isVariantDropdownOpen ? 'z-30' : ''}">
                          <button
                            data-nav-item
                            class="h-10 px-5 sm:px-6 text-[13px] font-medium flex items-center gap-2 cursor-pointer transition-colors duration-150 hover:bg-black/[0.06]"
                            onclick={() => onStartDownload(selectedVariantId || g.id, customDownloadPath)}
                          >
                            <Download class="w-4 h-4 stroke-[2]" />
                            <span>Скачать</span>
                            {#if activeVariant?.sizeDisplay || formatSizeDisplay(g)}
                              <span class="opacity-35 font-normal">·</span>
                              <span class="font-mono text-xs font-medium tabular-nums">{activeVariant?.sizeDisplay || formatSizeDisplay(g)}</span>
                            {/if}
                          </button>

                          {#if g.variants && g.variants.length > 1}
                            <span class="w-px my-2 bg-black/15"></span>
                            <button
                              bind:this={variantDropdownTriggerEl}
                              data-nav-item
                              type="button"
                              class="h-10 px-2.5 flex items-center justify-center hover:bg-black/[0.06] cursor-pointer transition-colors duration-150"
                              onclick={(e) => {
                                e.stopPropagation();
                                isVariantDropdownOpen = !isVariantDropdownOpen;
                                if (isVariantDropdownOpen) {
                                  variantSearchQuery = '';
                                }
                              }}
                              title="Версии ({g.variants.length})"
                            >
                              <ChevronDown class="w-4 h-4 stroke-[2] transition-transform duration-200 {isVariantDropdownOpen ? 'rotate-180' : ''}" />
                            </button>
                          {/if}
                        </div>

                        {@render steamButton()}
                        {@render favoriteButton()}
                        {@render gearButton()}
                      {/if}
                    </div>

                    <!-- Right Side: Source & Seeds -->
                    <div class="flex items-center gap-2.5 text-xs font-mono text-white/50">
                      {#if downloadSourceInfo}
                        {#if downloadSourceInfo.type === 'torrent'}
                          <span class="px-2 py-0.5 rounded-[5px] bg-white/[0.05] text-[11px] text-white/75">
                            {downloadSourceInfo.shortName}
                          </span>
                        {:else if downloadSourceInfo.type === 'ddl' && downloadSourceInfo.hosters && downloadSourceInfo.hosters.length > 0}
                          <div class="inline-flex items-center gap-1.5 flex-wrap">
                            {#each downloadSourceInfo.hosters as hoster}
                              <span class="px-1.5 py-0.5 rounded-[5px] bg-white/[0.05] text-[11px] text-white/75">
                                {hoster}
                              </span>
                            {/each}
                          </div>
                        {:else}
                          <span class="text-white/55">{downloadSourceInfo.shortName}</span>
                        {/if}
                      {/if}
                      {#if currentVariantSeedInfo}
                        {#if currentVariantSeedInfo.loading}
                          <span class="inline-flex items-center gap-1 text-[11px] text-white/35 animate-pulse">
                            <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                            <span>...</span>
                          </span>
                        {:else}
                          <span class="inline-flex items-center gap-1 text-[11px] tabular-nums {currentVariantSeedInfo.seeders > 0 ? 'text-accent font-medium' : 'text-white/35'}">
                            <UploadSimple class="w-3.5 h-3.5 stroke-[2]" />
                            <span>{formatSeedsCount(currentVariantSeedInfo.seeders)}</span>
                          </span>
                        {/if}
                      {/if}
                    </div>
                  </div>

                  <!-- Bottom Row: Save Path & Release Version (clean inline links, no inner boxes) -->
                  <div class="flex flex-wrap items-center justify-between gap-3 text-xs text-white/45 pt-0.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1.5 font-mono text-xs text-white/50 hover:text-white transition-colors duration-150 cursor-pointer truncate max-w-xs sm:max-w-md group"
                      onclick={handleBrowseFolder}
                      title="Сменить папку"
                    >
                      <Folder class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors duration-150" />
                      <span class="truncate">{customDownloadPath}</span>
                    </button>

                    <!-- Release Variant Switcher -->
                    {#if (activeVariant?.rawName || g.rawName)}
                      <div class="flex items-center gap-2 min-w-0 flex-shrink-0">
                        {#if g.variants && g.variants.length > 1}
                          <button
                            bind:this={secondaryVariantDropdownTriggerEl}
                            type="button"
                            class="inline-flex items-center gap-1.5 font-mono text-xs text-white/50 hover:text-white transition-colors duration-150 cursor-pointer truncate max-w-[220px] sm:max-w-xs group"
                            onclick={(e) => {
                              e.stopPropagation();
                              isVariantDropdownOpen = !isVariantDropdownOpen;
                              if (isVariantDropdownOpen) {
                                variantSearchQuery = '';
                              }
                            }}
                            title="Сменить версию"
                          >
                            <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0 group-hover:text-white transition-colors duration-150" />
                            <span class="truncate">{activeVariant?.rawName || g.rawName}</span>
                            <ChevronDown class="w-3 h-3 text-white/35 flex-shrink-0 transition-transform duration-200 {isVariantDropdownOpen ? 'rotate-180' : ''}" />
                          </button>
                        {:else}
                          <div class="inline-flex items-center gap-1.5 font-mono text-xs text-white/40" title={activeVariant?.rawName || g.rawName}>
                            <Disc class="w-3.5 h-3.5 text-white/35 flex-shrink-0" />
                            <span class="truncate max-w-[220px] sm:max-w-xs">{activeVariant?.rawName || g.rawName}</span>
                          </div>
                        {/if}
                      </div>
                    {/if}
                  </div>
                </div>
              {/if}

            </div>
      </div>

      <!-- FULL-WIDTH REPACK & VERSION SELECTOR (NO BORDER, NO INNER BOXES) -->
      {#if isVariantDropdownOpen && g.variants && g.variants.length > 1}
        <div
          bind:this={variantDropdownContainerEl}
          transition:slide={{ duration: 220 }}
          class="w-full p-5 rounded-[10px] bg-white/[0.025] space-y-4"
        >
          <!-- Header -->
          <div class="flex items-center justify-between gap-3">
            <div class="flex items-center gap-2">
              <Disc class="w-4 h-4 text-white/50" />
              <span class="text-xs font-medium uppercase tracking-wider text-white/85">Версии и репаки</span>
              <span class="text-[11px] font-mono text-white/45 tabular-nums">
                {displayedVariants.length}{#if variantSearchQuery} / {g.variants.length}{/if}
              </span>
            </div>

            <button
              type="button"
              class="text-xs text-white/50 hover:text-white flex items-center gap-1.5 cursor-pointer transition-colors duration-150 py-1 px-2.5 rounded-[6px] hover:bg-white/[0.06]"
              onclick={() => (isVariantDropdownOpen = false)}
            >
              <span>Свернуть</span>
              <ChevronDown class="w-3.5 h-3.5 rotate-180" />
            </button>
          </div>

          <!-- Toolbar: Search & Sort Buttons -->
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="relative flex-1 min-w-[200px] max-w-sm">
              <Search class="w-3.5 h-3.5 absolute left-3 top-1/2 -translate-y-1/2 text-white/35 pointer-events-none" />
              <input
                type="text"
                bind:value={variantSearchQuery}
                placeholder="Поиск релиза или источника..."
                class="w-full bg-white/[0.04] focus:bg-white/[0.07] text-white/90 placeholder-white/35 text-xs rounded-[6px] pl-9 pr-7 py-2 focus:outline-none transition-colors duration-150"
              />
              {#if variantSearchQuery}
                <button
                  type="button"
                  class="absolute right-2.5 top-1/2 -translate-y-1/2 text-white/40 hover:text-white cursor-pointer"
                  onclick={() => (variantSearchQuery = '')}
                >
                  <X class="w-3.5 h-3.5" />
                </button>
              {/if}
            </div>

            <!-- Flat Sort Pills -->
            <div class="flex items-center gap-1.5 text-xs flex-shrink-0">
              {#each [
                { id: 'default', label: 'По умолчанию' },
                { id: 'date', label: 'Дата' },
                { id: 'seeds', label: 'Сиды' },
                { id: 'size', label: 'Размер' }
              ] as opt (opt.id)}
                <button
                  type="button"
                  class="px-3 py-1.5 rounded-[6px] text-xs transition-colors duration-150 cursor-pointer {variantSortBy === opt.id ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
                  onclick={() => (variantSortBy = opt.id as any)}
                >
                  {opt.label}
                </button>
              {/each}
            </div>
          </div>

          <!-- List -->
          <div class="max-h-80 overflow-y-auto space-y-1 pr-1 no-scrollbar">
            {#if displayedVariants.length === 0}
              <div class="py-8 text-center text-xs text-white/40 flex flex-col items-center gap-1.5">
                <span>Ничего не найдено</span>
                <button
                  type="button"
                  class="text-white/60 hover:text-white cursor-pointer"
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
                  class="group relative px-3 py-2.5 rounded-[6px] cursor-pointer transition-colors duration-150 {isSelected ? 'bg-white/[0.08]' : 'hover:bg-white/[0.04]'}"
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

                    <div class="flex items-center gap-3 sm:gap-4 flex-shrink-0">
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

      <!-- Launch Config Modal (Translucent Black + Blur, no borders, no shadows) -->
      {#if isLaunchConfigOpen && (favoriteItem || isGameInFavorites)}
        <button
          type="button"
          aria-label="Закрыть настройки запуска"
          class="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm cursor-default p-0 m-0 w-full h-full"
          onclick={() => (isLaunchConfigOpen = false)}
        ></button>

        <div class="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 pointer-events-none">
          <div class="pointer-events-auto w-full max-w-lg bg-canvas/85 backdrop-blur-2xl rounded-[12px] flex flex-col overflow-hidden animate-fade-in">
            <div class="flex items-center justify-between px-6 pt-5 pb-4">
              <div class="flex items-center gap-2.5 min-w-0">
                <Settings class="w-4 h-4 text-accent flex-shrink-0" />
                <span class="text-sm font-medium text-white truncate">
                  Запуск — {getDisplayTitle(g)}
                </span>
              </div>
              <button
                type="button"
                class="w-7 h-7 flex-shrink-0 flex items-center justify-center rounded-[6px] text-white/45 hover:text-white hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
                onclick={() => (isLaunchConfigOpen = false)}
              >
                <X class="w-4 h-4" />
              </button>
            </div>

            <div class="px-6 py-2 space-y-4">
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
                  <div class="flex flex-col gap-1 max-h-32 overflow-y-auto pr-1">
                    {#each lcCandidates as cand}
                      {@const fileName = cand.split(/[/\\]/).pop()}
                      {@const isSelected = lcExePath === cand}
                      <button
                        type="button"
                        class="text-left flex items-center justify-between px-3 py-2 rounded-[6px] text-xs font-mono transition-colors duration-150 cursor-pointer {isSelected ? 'bg-white/[0.09] text-white font-medium' : 'bg-white/[0.04] hover:bg-white/[0.07] text-white/75'}"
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
                <div class="flex items-center gap-2">
                  <input
                    id="launch-config-exe-input"
                    type="text"
                    bind:value={lcExePath}
                    placeholder="C:\Games\game.exe"
                    spellcheck="false"
                    class="flex-1 min-w-0 bg-white/[0.05] focus:bg-white/[0.08] text-white/90 placeholder-white/30 text-xs font-mono rounded-[6px] px-3 py-2 focus:outline-none transition-colors duration-150"
                  />
                  <button
                    type="button"
                    title="Выбрать файл"
                    class="flex-shrink-0 w-9 h-9 flex items-center justify-center rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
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
                  class="w-full bg-white/[0.05] focus:bg-white/[0.08] text-white/90 placeholder-white/30 text-xs font-mono rounded-[6px] px-3 py-2 focus:outline-none transition-colors duration-150"
                />
              </div>
            </div>

            <div class="flex items-center gap-2 px-6 py-5">
              {#if lcExePath.trim()}
                <button
                  type="button"
                  disabled={lcSaving}
                  class="h-9 px-4 flex items-center justify-center gap-2 rounded-[6px] bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-medium transition-colors duration-150 cursor-pointer"
                  onclick={() => handleSaveLaunchConfig(true)}
                >
                  <Play class="w-3.5 h-3.5 fill-current text-accent" />
                  <span>Запустить</span>
                </button>
              {/if}

              <button
                type="button"
                disabled={lcSaving}
                class="flex-1 h-9 flex items-center justify-center gap-2 rounded-[6px] text-xs font-medium transition-colors duration-150 cursor-pointer
                  {lcSaveSuccess
                    ? 'bg-white/[0.12] text-accent'
                    : 'bg-white text-canvas hover:bg-white/90'}"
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
                class="h-9 px-3.5 rounded-[6px] text-xs font-medium text-white/60 hover:text-white bg-white/[0.05] hover:bg-white/[0.10] transition-colors duration-150 cursor-pointer"
                onclick={() => (isLaunchConfigOpen = false)}
              >
                Отмена
              </button>
            </div>
          </div>
        </div>
      {/if}

      <!-- SNIPPETS FOR CONTENT SECTIONS -->
      {#snippet mediaAndDescription()}
        <div class="space-y-3.5">
          <h3 class="text-[12px] font-medium uppercase tracking-wider text-white/50">
            Об игре
          </h3>

          {#if g.detailedDescription}
            <div class="relative">
              <div
                bind:this={descriptionEl}
                class="steam-html-content space-y-3 text-sm text-white/75 leading-relaxed [&_img]:w-full [&_img]:max-w-full [&_img]:h-auto [&_img]:rounded-[6px] [&_img]:my-3 [&_img]:block {isDescriptionOverflowing && !isDescriptionExpanded ? 'max-h-[420px] overflow-hidden' : ''}"
              >
                {@html sanitizeSteamHtml(g.detailedDescription)}
              </div>

              {#if isDescriptionOverflowing && !isDescriptionExpanded}
                <div class="absolute bottom-0 left-0 right-0 h-20 bg-gradient-to-t from-canvas via-canvas/75 to-transparent pointer-events-none"></div>
              {/if}
            </div>

            {#if isDescriptionOverflowing}
              <button
                type="button"
                class="inline-flex items-center gap-1.5 text-xs text-accent hover:text-white transition-colors duration-150 cursor-pointer pt-1"
                onclick={() => (isDescriptionExpanded = !isDescriptionExpanded)}
              >
                <span>{isDescriptionExpanded ? 'Свернуть описание' : 'Развернуть описание'}</span>
                <ChevronDown class="w-3.5 h-3.5 transition-transform duration-200 {isDescriptionExpanded ? 'rotate-180' : ''}" />
              </button>
            {/if}
          {:else}
            <p class="text-xs text-white/40">
              Описание отсутствует.
            </p>
          {/if}
        </div>
      {/snippet}

      {#snippet genresCard()}
        {#if g.genres && g.genres.length > 0}
          <div class="space-y-2.5 text-xs">
            <div class="text-[12px] font-medium uppercase tracking-wider text-white/50">
              Жанры
            </div>
            <div class="flex items-center gap-1.5 flex-wrap">
              {#each g.genres as genre}
                <button
                  data-nav-item
                  type="button"
                  class="inline-flex items-center px-3 py-1 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-xs font-normal text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
                  onclick={() => onSelectGenre(genre)}
                  title="Фильтр: {genre}"
                >
                  <span>{genre}</span>
                </button>
              {/each}
            </div>
          </div>
        {/if}
      {/snippet}

      {#snippet gameSpecsCard()}
        <div class="space-y-3 text-xs">
          <h4 class="font-medium uppercase text-white/50 text-[12px] tracking-wider">
            Сведения
          </h4>
          <div class="space-y-2.5 text-white/60">
            <div class="flex items-center justify-between gap-3">
              <span class="text-white/45 flex-shrink-0">Управление</span>
              <span class="text-white/90 font-medium flex items-center gap-1.5 whitespace-nowrap">
                {#if g.controllerSupport === 'full'}
                  <Gamepad2 class="w-3.5 h-3.5 text-accent" />
                  <span>Геймпад</span>
                {:else}
                  <Monitor class="w-3.5 h-3.5 text-white/45" />
                  <span>Клавиатура и мышь</span>
                {/if}
              </span>
            </div>

            <div class="flex items-center justify-between gap-3">
              <span class="text-white/45">Формат</span>
              <span class="text-white/90">{g.isDirectory ? 'Папка' : 'Архив'}</span>
            </div>

            {#if g.remotePath}
              <div class="flex items-center justify-between gap-3">
                <span class="text-white/45 flex-shrink-0">Путь</span>
                <div class="flex items-center gap-1.5 min-w-0 justify-end">
                  <span class="font-mono text-white/85 text-xs truncate max-w-[200px] select-all text-right" title={g.remotePath}>{g.remotePath}</span>
                  <button
                    type="button"
                    class="p-1 rounded-[5px] hover:bg-white/[0.08] text-white/45 hover:text-white transition-colors duration-150 flex-shrink-0 cursor-pointer"
                    onclick={() => copyText(g.remotePath, 'Путь скопирован')}
                    title="Копировать"
                  >
                    <Copy class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            {/if}

            <div class="flex items-center justify-between gap-2">
              <span class="text-white/45 flex-shrink-0 whitespace-nowrap">Steam AppID</span>
              <button
                data-nav-item
                type="button"
                class="h-7 px-2.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-white/75 hover:text-white transition-colors duration-150 cursor-pointer text-xs whitespace-nowrap inline-flex items-center gap-1.5"
                onclick={() => openSteamModal(g)}
                title="Изменить Steam AppID"
              >
                <span class="font-mono">{g.steamAppId > 0 ? g.steamAppId : (g.steamAppId < 0 ? `SGDB: ${-g.steamAppId}` : 'Привязать')}</span>
                <Edit3 class="w-3 h-3 text-white/45 flex-shrink-0" />
              </button>
            </div>
          </div>
        </div>
      {/snippet}

      {#snippet requirementsCard()}
        <div class="space-y-3 text-xs">
          <h4 class="font-medium uppercase text-white/50 text-[12px] tracking-wider">
            Системные требования
          </h4>
          <div class="steam-html-content text-xs text-white/65 leading-relaxed [&_ul]:my-2 [&_ul]:pl-4 [&_li]:mb-1 [&_strong]:text-white/90 [&_h2]:text-xs [&_h2]:font-medium [&_h2]:text-white/85">
            {@html sanitizeSteamHtml(g.pcRequirements)}
          </div>
        </div>
      {/snippet}

      {#snippet steamReviewsSection()}
        {#if g.steamAppId && g.steamAppId > 0}
          <div class="space-y-4">
            <!-- Section Header -->
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="flex items-baseline gap-2">
                <h3 class="text-[12px] font-medium text-white/50 uppercase tracking-wider">Отзывы Steam</h3>
                {#if steamReviewsTotal > 0}
                  <span class="text-xs font-mono text-white/35 tabular-nums">({steamReviewsTotal.toLocaleString('ru-RU')})</span>
                {/if}
              </div>

              <div class="flex items-center gap-2">
                <!-- Language Selector -->
                <div class="inline-flex items-center gap-1.5 text-xs">
                  <button
                    type="button"
                    class="px-3 py-1 rounded-[6px] transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'russian' ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
                    onclick={() => handleLanguageChange('russian')}
                  >
                    Русские
                  </button>
                  <button
                    type="button"
                    class="px-3 py-1 rounded-[6px] transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'all' ? 'bg-white text-canvas font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
                    onclick={() => handleLanguageChange('all')}
                  >
                    Все
                  </button>
                </div>

                <!-- Open in Steam button -->
                <button
                  data-nav-item
                  type="button"
                  class="hidden sm:inline-flex items-center gap-1.5 text-xs text-white/55 hover:text-white px-3 py-1 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
                  onclick={handleOpenSteamStore}
                  title="Открыть в Steam"
                >
                  <SteamLogo size={13} weight="bold" />
                  <span>Steam</span>
                  <ExternalLink class="w-3 h-3 text-white/40" />
                </button>
              </div>
            </div>

            <!-- Reviews Content -->
            {#if isLoadingReviews}
              <div class="space-y-3">
                {#each [1, 2, 3] as _}
                  <div class="p-4 sm:p-5 rounded-[10px] bg-white/[0.025] space-y-3 animate-pulse">
                    <div class="flex items-center justify-between">
                      <div class="flex items-center gap-2.5">
                        <div class="h-4 w-24 bg-white/[0.07] rounded-[4px]"></div>
                        <div class="h-4 w-16 bg-white/[0.05] rounded-[4px]"></div>
                      </div>
                      <div class="h-3.5 w-20 bg-white/[0.05] rounded-[4px]"></div>
                    </div>
                    <div class="space-y-2 pt-1">
                      <div class="h-3 w-full bg-white/[0.04] rounded-[4px]"></div>
                      <div class="h-3 w-5/6 bg-white/[0.04] rounded-[4px]"></div>
                      <div class="h-3 w-2/3 bg-white/[0.04] rounded-[4px]"></div>
                    </div>
                  </div>
                {/each}
              </div>
            {:else if reviewsError && steamReviews.length === 0}
              <div class="p-8 rounded-[10px] bg-white/[0.025] text-center text-xs text-white/45 space-y-2.5">
                <p>Не удалось загрузить отзывы Steam.</p>
                <p class="text-[11px] text-white/35 break-words">{reviewsError}</p>
                <button
                  type="button"
                  class="px-3.5 py-1.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-accent hover:text-white cursor-pointer transition-colors duration-150"
                  onclick={() => loadSteamReviews(true, true)}
                >
                  Повторить
                </button>
              </div>
            {:else if steamReviews.length === 0}
              <div class="p-8 rounded-[10px] bg-white/[0.025] text-center text-xs text-white/45 space-y-2">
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
              <div class="space-y-3">
                {#each steamReviews as rev (rev.id)}
                  {@const isExpanded = !!expandedReviewIds[rev.id]}
                  {@const isLong = rev.review.length > 340 || rev.review.split('\n').length > 5}
                  
                  <div class="p-4 sm:p-5 rounded-[10px] bg-white/[0.025] space-y-3">
                    <!-- Top Row: Recommendation + Playtime + Date -->
                    <div class="flex flex-wrap items-center justify-between gap-2.5">
                      <div class="flex flex-wrap items-center gap-2.5">
                        {#if rev.votedUp}
                          <div class="inline-flex items-center gap-1.5 text-accent text-xs font-medium">
                            <ThumbsUp class="w-3.5 h-3.5" weight="fill" />
                            <span>Рекомендую</span>
                          </div>
                        {:else}
                          <div class="inline-flex items-center gap-1.5 text-rose-400 text-xs font-medium">
                            <ThumbsDown class="w-3.5 h-3.5" weight="fill" />
                            <span>Не рекомендую</span>
                          </div>
                        {/if}

                        <span class="text-white/20">·</span>
                        <span class="text-xs font-mono text-white/60 tabular-nums">
                          {rev.playtimeHours?.includes('ч') ? rev.playtimeHours : `${rev.playtimeHours} ч.`}
                        </span>
                      </div>

                      <div class="text-[11px] text-white/40">
                        {formatReviewDate(rev.timestampCreated)}
                      </div>
                    </div>

                    <!-- Review Text -->
                    <div class="relative">
                      <div
                        class="text-xs sm:text-[13px] text-white/75 leading-relaxed break-words font-normal {isLong && !isExpanded ? 'max-h-36 sm:max-h-40 overflow-hidden' : ''}"
                        style={isLong && !isExpanded ? '-webkit-mask-image: linear-gradient(to bottom, #000 60%, transparent 100%); mask-image: linear-gradient(to bottom, #000 60%, transparent 100%);' : ''}
                      >
                        {@html formatSteamReviewBBCode(rev.review)}
                      </div>
                    </div>

                    <!-- Bottom Row -->
                    <div class="flex items-center justify-between gap-3 pt-1 text-[11px] text-white/40">
                      <div class="flex items-center gap-4 tabular-nums">
                        {#if rev.votesUp > 0}
                          <span class="inline-flex items-center gap-1.5">
                            <ThumbsUp class="w-3 h-3" />
                            <span>Полезно: {rev.votesUp.toLocaleString('ru-RU')}</span>
                          </span>
                        {/if}
                        {#if rev.votesFunny > 0}
                          <span class="inline-flex items-center gap-1.5">
                            <Smiley class="w-3.5 h-3.5" />
                            <span>{rev.votesFunny.toLocaleString('ru-RU')}</span>
                          </span>
                        {/if}
                      </div>

                      {#if isLong}
                        <button
                          type="button"
                          class="inline-flex items-center gap-1 text-xs text-accent hover:text-white font-medium transition-colors duration-150 cursor-pointer ml-auto"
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

              <!-- Load More Button -->
              {#if steamReviewsHasMore}
                <div class="pt-2 text-center">
                  <button
                    data-nav-item
                    type="button"
                    disabled={isLoadingMoreReviews}
                    class="px-5 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer inline-flex items-center gap-2 disabled:opacity-50"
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
                </div>
              {/if}
            {/if}
          </div>
        {/if}
      {/snippet}

      <!-- BOTTOM SECTION: Open 2-Column Content Area (no outer box on sidebar, no dividers) -->
      <div class="pt-2">
        
        {#if hasSteamMetadata}
          <div class="grid grid-cols-12 gap-6 lg:gap-8 items-start">
            <div class="col-span-12 xl:col-span-8 space-y-10 min-w-0">
              {@render mediaAndDescription()}
              {@render steamReviewsSection()}
            </div>
            <div class="col-span-12 xl:col-span-4 space-y-8 min-w-0">
              {#if g.genres && g.genres.length > 0}
                {@render genresCard()}
              {/if}
              {@render gameSpecsCard()}
              {#if g.pcRequirements}
                {@render requirementsCard()}
              {/if}
            </div>
          </div>

        {:else}
          <!-- RAW / UNENRICHED RELEASES COMPACT VIEW -->
          {@const btih = extractBtih(activeVariant?.magnetUri || g.magnetUri || g.remotePath)}
          {@const isTorrent = (activeVariant?.sourceType || g.sourceType) === 'torrent' || !!(activeVariant?.magnetUri || g.magnetUri || btih)}

          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4 sm:gap-5">
            
            <!-- CARD 1: Release Specifications -->
            <div class="p-5 rounded-[10px] bg-white/[0.025] space-y-3.5 text-xs">
              <h4 class="font-medium uppercase text-white/50 text-[12px] tracking-wider">
                Релиз
              </h4>

              <div class="space-y-2.5 text-white/60">
                <div class="flex items-center justify-between gap-3">
                  <span class="text-white/45">Источник</span>
                  <span class="font-medium text-white/90 flex items-center gap-1.5">
                    <HardDrive class="w-3.5 h-3.5 text-white/45" />
                    <span>{downloadSourceInfo?.name || (isTorrent ? 'Торрент' : 'FTP')}</span>
                  </span>
                </div>

                <div class="space-y-1.5 pt-1">
                  <div class="flex items-center justify-between">
                    <span class="text-white/45">Оригинал</span>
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

                <div class="flex items-center justify-between gap-3">
                  <span class="text-white/45">Размер</span>
                  <span class="font-medium text-white font-mono tabular-nums">{activeVariant?.sizeDisplay || formatSizeDisplay(g) || '—'}</span>
                </div>

                {#if isTorrent}
                  <div class="flex items-center justify-between gap-3">
                    <span class="text-white/45">Протокол</span>
                    <span class="text-white/80 font-mono">BitTorrent</span>
                  </div>

                  {#if btih}
                    <div class="flex items-center justify-between gap-3">
                      <span class="text-white/45 flex-shrink-0">BTIH</span>
                      <div class="flex items-center gap-2 min-w-0">
                        <span class="font-mono text-white/85 text-[11px] truncate select-all" title={btih}>
                          {btih}
                        </span>
                        <button
                          type="button"
                          class="p-1.5 rounded-[5px] hover:bg-white/[0.08] text-white/45 hover:text-white transition-colors duration-150 flex-shrink-0 cursor-pointer"
                          onclick={() => copyText(activeVariant?.magnetUri || g.magnetUri || `magnet:?xt=urn:btih:${btih}`, 'Magnet скопирован')}
                          title="Копировать magnet"
                        >
                          <Copy class="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  {/if}
                {:else}
                  <div class="flex items-center justify-between gap-3">
                    <span class="text-white/45 flex-shrink-0">Путь</span>
                    <span class="font-mono text-white/85 truncate max-w-[240px] select-all text-right" title={g.remotePath}>{g.remotePath || '—'}</span>
                  </div>
                  <div class="flex items-center justify-between gap-3">
                    <span class="text-white/45">Формат</span>
                    <span class="text-white/90">{g.isDirectory ? 'Папка' : 'Архив'}</span>
                  </div>
                {/if}
              </div>
            </div>

            <!-- CARD 2: Save Settings & Steam Binding -->
            <div class="p-5 rounded-[10px] bg-white/[0.025] space-y-3.5 text-xs flex flex-col justify-between">
              <div class="space-y-3.5">
                <h4 class="font-medium uppercase text-white/50 text-[12px] tracking-wider">
                  Сохранение и Steam
                </h4>

                <div class="space-y-2.5 text-white/60">
                  <div class="flex items-center justify-between gap-3">
                    <span class="text-white/45 flex-shrink-0">Папка</span>
                    <div class="flex items-center gap-2 min-w-0 justify-end">
                      <span class="font-mono text-white/85 truncate max-w-[200px]" title={customDownloadPath}>{customDownloadPath}</span>
                      <button
                        type="button"
                        class="text-accent hover:text-white text-[11px] flex-shrink-0 cursor-pointer transition-colors duration-150"
                        onclick={handleBrowseFolder}
                      >
                        Изменить
                      </button>
                    </div>
                  </div>

                  <div class="flex items-center justify-between gap-3">
                    <span class="text-white/45">Статус</span>
                    <span class="font-medium {pageDetails?.isInstalled ? 'text-accent' : 'text-white/90'}">
                      {pageDetails?.isInstalled ? 'Установлено' : (isDownloading ? 'Скачивается' : 'Готово')}
                    </span>
                  </div>

                  <div class="flex items-center justify-between gap-3 pt-1">
                    <span class="text-white/45">Steam</span>
                    {#if isEnrichingCurrentGame}
                      <span class="inline-flex items-center gap-1.5 text-white/45 text-xs font-mono">
                        <RefreshCw class="w-3 h-3 animate-spin" />
                        <span>Поиск...</span>
                      </span>
                    {:else}
                      <button
                        data-nav-item
                        type="button"
                        class="px-3 py-1.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/85 hover:text-white transition-colors duration-150 flex items-center gap-1.5 cursor-pointer"
                        onclick={() => openSteamModal(g)}
                      >
                        <Search class="w-3.5 h-3.5 text-white/55" />
                        <span>Привязать вручную</span>
                      </button>
                    {/if}
                  </div>
                </div>
              </div>
            </div>

          </div>
        {/if}

      </div>

      <!-- Toast Copy Feedback -->
      {#if copiedTextFeedback}
        <div class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-[8px] bg-elevated text-white/90 text-xs font-medium flex items-center gap-2 animate-fade-in">
          <Check class="w-3.5 h-3.5 text-accent" />
          <span>{copiedTextFeedback}</span>
        </div>
      {/if}

      <!-- Toast Launch Error Feedback -->
      {#if launchErrorFeedback}
        <div class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-[8px] bg-[#211316] text-rose-200 text-xs font-medium flex items-center gap-2 animate-fade-in">
          <X class="w-3.5 h-3.5 text-rose-400 flex-shrink-0" />
          <span>{launchErrorFeedback}</span>
        </div>
      {/if}

    </div>

    <!-- STEAM METADATA MATCHER & APPID EDITOR MODAL (Translucent Black + Blur, Large, no borders, no shadows) -->
    {#if isSteamModalOpen}
      <div
        data-nav-zone="modal"
        class="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4 sm:p-8"
        onclick={(e) => {
          if (e.target === e.currentTarget) isSteamModalOpen = false;
        }}
        role="presentation"
      >
        <div
          class="bg-canvas/85 backdrop-blur-2xl rounded-[12px] w-full max-w-[840px] sm:min-h-[600px] max-h-[88vh] overflow-hidden flex flex-col animate-fade-in"
          role="dialog"
          aria-modal="true"
        >
          <!-- Modal Header -->
          <div class="px-7 pt-6 pb-4 flex items-center justify-between">
            <div class="space-y-1 min-w-0">
              <div class="flex items-center gap-2.5">
                <Link2 class="w-4 h-4 text-accent" />
                <h3 class="text-[15px] font-medium text-white">Привязка Steam</h3>
              </div>
              <p class="text-xs text-white/45 truncate max-w-xl">{getDisplayTitle(g)}</p>
            </div>

            <button
              data-nav-item
              class="text-white/45 hover:text-white p-2 rounded-[6px] hover:bg-white/[0.08] transition-colors duration-150 cursor-pointer"
              onclick={() => (isSteamModalOpen = false)}
              aria-label="Закрыть"
            >
              <X class="w-5 h-5" />
            </button>
          </div>

          <!-- Modal Body -->
          <div class="px-7 py-3 space-y-6 overflow-y-auto flex-1 flex flex-col">
            <!-- Search Bar -->
            <div class="space-y-2">
              <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Поиск в Steam</span>
              <form
                onsubmit={(e) => {
                  e.preventDefault();
                  performSteamSearch();
                }}
                class="flex items-center gap-2.5"
              >
                <div class="relative flex-1">
                  <Search class="w-4 h-4 text-white/35 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    data-nav-item
                    type="text"
                    bind:value={steamSearchTerm}
                    placeholder="Название игры..."
                    class="w-full bg-white/[0.05] focus:bg-white/[0.08] text-white/90 placeholder-white/30 text-[13px] rounded-[8px] pl-10 pr-4 py-2.5 focus:outline-none transition-colors duration-150"
                  />
                </div>

                <button
                  data-nav-item
                  type="submit"
                  disabled={isSearchingSteam}
                  class="px-5 py-2.5 text-[13px] font-medium bg-white text-canvas hover:bg-white/90 rounded-[8px] cursor-pointer flex items-center gap-2 disabled:opacity-50 transition-colors duration-150"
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

            <!-- Candidates List -->
            <div class="space-y-2.5 flex-1 flex flex-col min-h-0">
              <div class="flex items-center justify-between text-[11px] font-medium uppercase tracking-wider text-white/40">
                <span>Совпадения</span>
                {#if steamCandidates.length > 0}
                  <span class="font-mono tabular-nums">{steamCandidates.length}</span>
                {/if}
              </div>

              {#if isSearchingSteam}
                <div class="flex-1 min-h-[240px] flex items-center justify-center gap-2 text-xs text-white/45">
                  <RefreshCw class="w-4 h-4 animate-spin text-accent" />
                  <span>Поиск...</span>
                </div>
              {:else if steamCandidates.length === 0}
                <div class="flex-1 min-h-[240px] flex items-center justify-center text-xs text-white/40">
                  Ничего не найдено
                </div>
              {:else}
                <div class="space-y-1.5 flex-1 min-h-[240px] max-h-[380px] overflow-y-auto pr-1">
                  {#each steamCandidates as candidate}
                    {@const isCurrent = g.steamAppId === candidate.appId}
                    {@const matchPercent = Math.round(candidate.score * 100)}
                    
                    <div class="px-3.5 py-3 rounded-[8px] {isCurrent ? 'bg-white/[0.07]' : 'hover:bg-white/[0.05]'} flex items-center justify-between gap-4 transition-colors duration-150">
                      <div class="flex items-center gap-3.5 min-w-0">
                        {#if candidate.tinyImage}
                          <img src={candidate.tinyImage} alt="" class="w-[76px] h-[36px] object-cover rounded-[5px] flex-shrink-0 bg-black/50" />
                        {:else}
                          <div class="w-[76px] h-[36px] rounded-[5px] bg-white/[0.05] flex items-center justify-center flex-shrink-0">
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
                        class="px-4 py-2 text-xs font-medium rounded-[7px] cursor-pointer flex items-center gap-1.5 flex-shrink-0 transition-colors duration-150 disabled:opacity-50 {isCurrent ? 'bg-white/[0.08] text-white/55' : 'bg-white text-canvas hover:bg-white/90'}"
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

            <!-- Direct AppID Manual Input -->
            <div class="pt-1 space-y-2">
              <span class="block text-[11px] font-medium uppercase tracking-wider text-white/40">Steam AppID вручную</span>
              <div class="flex items-center gap-2.5">
                <input
                  data-nav-item
                  type="text"
                  bind:value={directAppIdInput}
                  placeholder="Например: 33230"
                  class="flex-1 bg-white/[0.05] focus:bg-white/[0.08] text-white/90 placeholder-white/30 text-[13px] font-mono rounded-[8px] px-3.5 py-2.5 focus:outline-none transition-colors duration-150"
                />
                <button
                  data-nav-item
                  disabled={isSavingSteam || !directAppIdInput.trim()}
                  class="px-5 py-2.5 text-xs font-medium rounded-[8px] bg-white/[0.07] hover:bg-white/[0.12] text-white cursor-pointer disabled:opacity-40 transition-colors duration-150"
                  onclick={handleApplyDirectAppId}
                >
                  Применить
                </button>
              </div>
            </div>

          </div>

          <!-- Modal Footer -->
          <div class="px-7 py-5 flex items-center justify-between text-xs">
            <div>
              {#if g.steamAppId && g.steamAppId !== 0}
                <button
                  data-nav-item
                  disabled={isSavingSteam}
                  class="text-rose-400 hover:text-rose-300 font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-50 transition-colors duration-150"
                  onclick={handleUnlinkMetadata}
                >
                  <Unlink class="w-3.5 h-3.5" />
                  <span>Отвязать</span>
                </button>
              {/if}
            </div>

            <button
              data-nav-item
              class="px-5 py-2 rounded-[7px] bg-white/[0.07] hover:bg-white/[0.12] text-white text-xs font-medium cursor-pointer transition-colors duration-150"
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
