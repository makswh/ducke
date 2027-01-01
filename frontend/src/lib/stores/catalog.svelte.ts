import { GetCatalog, GetFtpCatalogCount, GetTorrentCatalogCount, LogMessage } from '../../../bindings/gamevault/app';
import type { GameEntity } from '../types/game';

function logApp(level: 'INFO' | 'WARN' | 'ERROR' | 'DEBUG', message: string) {
  const prefix = `[CatalogStore] ${message}`;
  if (level === 'ERROR') {
    console.error(prefix);
  } else if (level === 'WARN') {
    console.warn(prefix);
  } else {
    console.log(prefix);
  }
  try {
    if (typeof LogMessage === 'function') {
      LogMessage(level, 'CatalogStore', message);
    }
  } catch {}
}

function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number,
  fallbackValue: T,
  operationName: string
): Promise<{ value: T; timedOut: boolean; failed: boolean }> {
  return new Promise((resolve) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        logApp('WARN', `${operationName} timed out after ${timeoutMs}ms, using fallback`);
        resolve({ value: fallbackValue, timedOut: true, failed: false });
      }
    }, timeoutMs);

    promise
      .then((val) => {
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          resolve({ value: val, timedOut: false, failed: false });
        }
      })
      .catch((err) => {
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          logApp('ERROR', `${operationName} failed: ${err?.message || err}`);
          resolve({ value: fallbackValue, timedOut: false, failed: true });
        }
      });
  });
}

class CatalogStore {
  // Svelte 5 Reactive State
  ftpGames = $state.raw<GameEntity[]>([]);
  torrentGames = $state.raw<GameEntity[]>([]);
  isFtpLoading = $state<boolean>(false);
  isTorrentsLoading = $state<boolean>(false);
  ftpTotalCount = $state<number>(0);
  torrentTotalCount = $state<number>(0);
  catalogStatusText = $state<string>('');
  catalogVersion = $state<number>(0);

  // Generation tokens to eliminate race conditions
  private torrentLoadGen = 0;
  private activeTorrentPromise: Promise<void> | null = null;
  private ftpLoadGen = 0;
  private activeFtpPromise: Promise<void> | null = null;

  bumpVersion() {
    this.catalogVersion++;
  }

  /**
   * Loads or refreshes the torrent catalog safely with generation token protection.
   * If a newer request starts, any older or timed-out request is invalidated.
   */
  async loadTorrentCatalog(forceRefresh: boolean = false): Promise<void> {
    if (this.activeTorrentPromise && !forceRefresh) {
      return this.activeTorrentPromise;
    }

    const loadGen = ++this.torrentLoadGen;
    const tStart = Date.now();
    this.isTorrentsLoading = true;
    logApp('INFO', `Starting loadTorrentCatalog (gen=${loadGen}, forceRefresh=${forceRefresh})`);

    this.activeTorrentPromise = (async () => {
      try {
        let total = 0;
        let countTimedOut = false;
        let countFailed = false;

        try {
          if (typeof GetTorrentCatalogCount === 'function') {
            const countRes = await withTimeout(
              GetTorrentCatalogCount(),
              25000,
              0,
              'GetTorrentCatalogCount'
            );
            total = countRes.value;
            countTimedOut = countRes.timedOut;
            countFailed = countRes.failed;
          }
        } catch (e: any) {
          countFailed = true;
          logApp('WARN', `GetTorrentCatalogCount exception: ${e?.message || e}`);
        }

        if (loadGen !== this.torrentLoadGen) {
          return;
        }

        logApp('INFO', `Torrent catalog count returned: ${total} (took ${Date.now() - tStart}ms, timedOut=${countTimedOut}, failed=${countFailed})`);

        if (!countTimedOut && !countFailed) {
          this.torrentTotalCount = total;
          // Server-side query APIs serve all views on demand; never hold 17k+ full rows in WebView2 heap.
          this.torrentGames = [];
          this.catalogVersion++;
        } else {
          logApp('WARN', `GetTorrentCatalogCount timed out or failed; retaining count=${this.torrentTotalCount}`);
        }
      } catch (e: any) {
        logApp('ERROR', `loadTorrentCatalog uncaught exception: ${e?.message || e}`);
      } finally {
        if (loadGen === this.torrentLoadGen) {
          this.isTorrentsLoading = false;
          this.activeTorrentPromise = null;
          logApp('INFO', `loadTorrentCatalog finished for gen ${loadGen} (count=${this.torrentTotalCount})`);
        }
      }
    })();

    return this.activeTorrentPromise;
  }

  /**
   * Loads FTP catalog count (or triggers a full remote scan when forceRefresh=true).
   */
  async loadFtpCatalog(forceRefresh: boolean = false): Promise<void> {
    if (this.activeFtpPromise && !forceRefresh) {
      return this.activeFtpPromise;
    }

    const loadGen = ++this.ftpLoadGen;
    this.isFtpLoading = true;
    logApp('INFO', `Starting loadFtpCatalog (gen=${loadGen}, forceRefresh=${forceRefresh})`);

    this.activeFtpPromise = (async () => {
      try {
        if (!forceRefresh && typeof GetFtpCatalogCount === 'function') {
          const countRes = await withTimeout(GetFtpCatalogCount(), 15000, 0, 'GetFtpCatalogCount');
          if (loadGen !== this.ftpLoadGen) return;
          if (!countRes.timedOut && !countRes.failed) {
            this.ftpTotalCount = countRes.value;
            this.ftpGames = [];
            this.catalogVersion++;
            logApp('INFO', `FTP Catalog count loaded: ${this.ftpTotalCount} games`);
          }
          return;
        }

        const res = await withTimeout(GetCatalog(forceRefresh), 45000, [], 'GetCatalog');
        if (loadGen !== this.ftpLoadGen) return;

        if (!res.timedOut && !res.failed) {
          this.ftpTotalCount = Array.isArray(res.value) ? res.value.length : 0;
          this.ftpGames = [];
          this.catalogVersion++;
          logApp('INFO', `FTP Catalog refreshed: ${this.ftpTotalCount} games`);
        }
      } catch (err: any) {
        logApp('ERROR', `Failed to load FTP catalog: ${err?.message || err}`);
      } finally {
        if (loadGen === this.ftpLoadGen) {
          this.isFtpLoading = false;
          this.activeFtpPromise = null;
        }
      }
    })();

    return this.activeFtpPromise;
  }

  setFtpGames(games: GameEntity[]) {
    this.ftpGames = Array.isArray(games) ? games : [];
  }

  setStatusText(text: string) {
    this.catalogStatusText = text;
  }

  /**
   * Applies batched Steam/metadata enrichments across both catalogs without full array thrashing
   */
  applyMetadataUpdates(
    enrichments: Map<number | string, any>,
    reviews: Map<number | string, any>,
    icons: Map<number | string, string>
  ) {
    if (enrichments.size === 0 && reviews.size === 0 && icons.size === 0) return;

    if (this.ftpGames.length === 0 && this.torrentGames.length === 0) {
      this.catalogVersion++;
      return;
    }

    const findMatch = <T>(map: Map<number | string, T>, item: GameEntity): T | undefined => {
      if (map.size === 0) return undefined;
      const direct = map.get(item.id);
      if (direct !== undefined) return direct;
      if (item.steamAppId) {
        const bySteam = map.get(`steam:${item.steamAppId}`);
        if (bySteam !== undefined) return bySteam;
      }
      if (item.variants && item.variants.length > 0) {
        for (let i = 0; i < item.variants.length; i++) {
          const vMatch = map.get(item.variants[i].id);
          if (vMatch !== undefined) return vMatch;
        }
      }
      return undefined;
    };

    const applyUpdates = (list: GameEntity[]) => {
      if (!list || list.length === 0) return list;

      let hasTarget = false;
      for (let i = 0; i < list.length; i++) {
        const item = list[i];
        if (!item) continue;
        if (
          findMatch(enrichments, item) !== undefined ||
          findMatch(reviews, item) !== undefined ||
          findMatch(icons, item) !== undefined
        ) {
          hasTarget = true;
          break;
        }
      }
      if (!hasTarget) return list;

      let modified = false;
      const next = list.map((g) => {
        if (!g) return g;
        let itemModified = false;
        let updated = g;

        // Check enrichments
        const enr = findMatch(enrichments, g);
        if (enr) {
          itemModified = true;
          const isReset = enr.steamAppId === 0 && !enr.steamSynced;
          if (isReset) {
            updated = {
              ...updated,
              steamAppId: 0,
              steamSynced: false,
              steamTitle: '',
              iconUrl: '',
              shortDescription: '',
              detailedDescription: '',
              headerImage: '',
              capsuleImage: '',
              backgroundImage: '',
              screenshots: [],
              movies: [],
              genres: [],
              tags: [],
              developers: [],
              publishers: [],
              releaseDate: '',
              controllerSupport: '',
              metacriticScore: 0,
              reviewScoreDesc: '',
              reviewPercent: 0,
              totalReviews: 0,
            };
          } else {
            updated = {
              ...updated,
              steamAppId: enr.steamAppId || updated.steamAppId,
              steamSynced: enr.steamSynced ?? updated.steamSynced,
              steamTitle: enr.steamTitle || updated.steamTitle,
              iconUrl: enr.iconUrl || updated.iconUrl,
              shortDescription: enr.shortDescription || updated.shortDescription,
              headerImage: enr.headerImage || updated.headerImage,
              capsuleImage: enr.capsuleImage || updated.capsuleImage,
              backgroundImage: enr.backgroundImage || updated.backgroundImage,
              screenshots: (enr.screenshots && enr.screenshots.length > 0) ? enr.screenshots : updated.screenshots,
              genres: (enr.genres && enr.genres.length > 0) ? enr.genres : updated.genres,
              tags: (enr.tags && enr.tags.length > 0) ? enr.tags : updated.tags,
              developers: (enr.developers && enr.developers.length > 0) ? enr.developers : updated.developers,
              publishers: (enr.publishers && enr.publishers.length > 0) ? enr.publishers : updated.publishers,
              releaseDate: enr.releaseDate || updated.releaseDate,
              controllerSupport: enr.controllerSupport || updated.controllerSupport,
              metacriticScore: enr.metacriticScore || updated.metacriticScore,
              reviewScoreDesc: enr.reviewScoreDesc || updated.reviewScoreDesc,
              reviewPercent: enr.reviewPercent || updated.reviewPercent,
              totalReviews: enr.totalReviews || updated.totalReviews,
            };
          }
        }

        // Check reviews
        const rev = findMatch(reviews, g);
        if (rev) {
          itemModified = true;
          updated = {
            ...updated,
            reviewScoreDesc: rev.reviewScoreDesc,
            reviewPercent: rev.reviewPercent,
            totalReviews: rev.totalReviews,
          };
        }

        // Check icons
        const ic = findMatch(icons, g);
        if (ic && ic !== updated.iconUrl) {
          itemModified = true;
          updated = { ...updated, iconUrl: ic };
        }

        if (itemModified) {
          modified = true;
          return updated;
        }
        return g;
      });

      return modified ? next : list;
    };

    if (this.ftpGames.length > 0) {
      this.ftpGames = applyUpdates(this.ftpGames);
    }
    if (this.torrentGames.length > 0) {
      this.torrentGames = applyUpdates(this.torrentGames);
    }
    this.catalogVersion++;
  }
}

export const catalogStore = new CatalogStore();
