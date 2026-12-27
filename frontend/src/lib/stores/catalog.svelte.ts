import {
  GetCatalog,
  GetTorrentCatalogCount,
  GetTorrentCatalogChunk,
  LogMessage
} from '../../../bindings/gamevault/app';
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
  torrentTotalCount = $state<number>(0);
  catalogStatusText = $state<string>('');

  // Generation tokens to eliminate race conditions
  private torrentLoadGen = 0;
  private activeTorrentPromise: Promise<void> | null = null;
  private ftpLoadGen = 0;
  private activeFtpPromise: Promise<void> | null = null;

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

        // If a newer load was triggered while awaiting count, abort this generation immediately
        if (loadGen !== this.torrentLoadGen) {
          logApp('INFO', `Discarding stale loadTorrentCatalog gen ${loadGen} (latest is ${this.torrentLoadGen})`);
          return;
        }

        logApp('INFO', `Torrent catalog count returned: ${total} (took ${Date.now() - tStart}ms, timedOut=${countTimedOut}, failed=${countFailed})`);

        if (total > 0) {
          this.torrentTotalCount = total;
          const CHUNK_SIZE = 2000;
          const chunkStart = Date.now();

          // Step 1: Fetch and display first chunk immediately (< 200ms)
          const firstChunkRes = await withTimeout(
            GetTorrentCatalogChunk(0, CHUNK_SIZE),
            15000,
            [],
            'GetTorrentCatalogChunk(0)'
          );

          if (loadGen !== this.torrentLoadGen) return;

          const firstChunk = firstChunkRes.value;
          if (Array.isArray(firstChunk) && firstChunk.length > 0) {
            this.torrentGames = firstChunk as GameEntity[];
            // Instantly clear loading flag so UI renders games without freeze
            this.isTorrentsLoading = false;
            logApp('INFO', `First chunk displayed immediately: ${firstChunk.length} games (took ${Date.now() - chunkStart}ms)`);
          } else if (this.torrentGames.length === 0) {
            logApp('WARN', `First chunk was empty/failed (total was ${total})`);
          }

          // Step 2: Stream remaining chunks in background without blocking the UI
          if (total > CHUNK_SIZE) {
            const allGames: GameEntity[] = Array.isArray(firstChunk) && firstChunk.length > 0 ? ([...firstChunk] as GameEntity[]) : [...this.torrentGames];
            const remainingOffsets: number[] = [];
            for (let offset = CHUNK_SIZE; offset < total; offset += CHUNK_SIZE) {
              remainingOffsets.push(offset);
            }

            (async () => {
              const bgStart = Date.now();
              const BATCH_SIZE = 4;
              const seenIds = new Set<number>(allGames.map((g) => g.id));

              for (let i = 0; i < remainingOffsets.length; i += BATCH_SIZE) {
                if (loadGen !== this.torrentLoadGen) {
                  logApp('INFO', `Aborting background chunk streaming for gen ${loadGen} (superseded by gen ${this.torrentLoadGen})`);
                  return;
                }

                const batchOffsets = remainingOffsets.slice(i, i + BATCH_SIZE);
                const chunkResults = await Promise.all(
                  batchOffsets.map((off) =>
                    withTimeout(GetTorrentCatalogChunk(off, CHUNK_SIZE), 15000, [], `GetTorrentCatalogChunk(${off})`)
                  )
                );

                if (loadGen !== this.torrentLoadGen) return;

                let batchNewCount = 0;
                for (const res of chunkResults) {
                  const ch = res.value;
                  if (Array.isArray(ch) && ch.length > 0) {
                    for (const g of ch) {
                      if (g && !seenIds.has(g.id)) {
                        seenIds.add(g.id);
                        allGames.push(g as GameEntity);
                        batchNewCount++;
                      }
                    }
                  }
                }

                if (batchNewCount > 0 && loadGen === this.torrentLoadGen) {
                  // Must assign a new array reference because torrentGames uses $state.raw
                  this.torrentGames = allGames.slice();
                }

                // Yield to browser event loop so 60fps animations stay fluid
                await new Promise((r) => setTimeout(r, 40));
              }

              if (loadGen === this.torrentLoadGen) {
                this.torrentGames = allGames;
                seenIds.clear();
                logApp('INFO', `Background chunk streaming completed: total ${allGames.length} games (took ${Date.now() - bgStart}ms)`);
              }
            })();
          }
        } else {
          // Count was 0
          if (!countTimedOut && !countFailed) {
            // Truly 0 games in configured sources
            this.torrentTotalCount = 0;
            this.torrentGames = [];
            logApp('INFO', 'Torrent catalog is legitimately empty (0 games in sources)');
          } else {
            // Timed out or failed: NEVER wipe out existing games!
            logApp('WARN', `GetTorrentCatalogCount timed out or failed; safely retaining ${this.torrentGames.length} existing games`);
          }
        }
      } catch (e: any) {
        logApp('ERROR', `loadTorrentCatalog uncaught exception: ${e?.message || e}`);
      } finally {
        if (loadGen === this.torrentLoadGen) {
          this.isTorrentsLoading = false;
          this.activeTorrentPromise = null;
          logApp('INFO', `loadTorrentCatalog finished for gen ${loadGen} (games=${this.torrentGames.length})`);
        }
      }
    })();

    return this.activeTorrentPromise;
  }

  /**
   * Loads FTP game catalog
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
        const res = await withTimeout(GetCatalog(forceRefresh), 45000, [], 'GetCatalog');
        if (loadGen !== this.ftpLoadGen) return;

        if (!res.timedOut && !res.failed) {
          this.ftpGames = Array.isArray(res.value) ? (res.value as GameEntity[]) : [];
          logApp('INFO', `FTP Catalog loaded: ${this.ftpGames.length} games`);
        } else if (this.ftpGames.length === 0) {
          this.ftpGames = [];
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
  }
}

export const catalogStore = new CatalogStore();
