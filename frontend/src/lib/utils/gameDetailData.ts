import * as AppAPI from '../../../bindings/gamevault/app';
import * as DownloadsAPI from '../../../bindings/gamevault/downloadsapi';
import * as SteamAPI from '../../../bindings/gamevault/steamapi';
import type {
  GameEntity,
  GamePageDetails,
  SteamMovie,
  SteamReviewsResponse
} from '../types/game';

export interface TorrentSeedInfo {
  seeders: number;
  leechers: number;
  loading: boolean;
}

export function extractBtih(uriOrPath: string | undefined): string {
  if (!uriOrPath) return '';
  const match = uriOrPath.match(/xt=urn:btih:([a-fA-F0-9]{40}|[a-zA-Z2-7]{32})/i);
  return match ? match[1].toUpperCase() : '';
}

export function formatSeedsCount(seeds: number): string {
  return `${seeds}`;
}

export function createInitialGamePageDetails(g: GameEntity): GamePageDetails {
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

export function buildTorrentSeedQueries(g: GameEntity): { id: number; magnetUri: string }[] {
  const gid = g.id;
  const allVariants = g.variants && g.variants.length > 0 ? g.variants : [g];
  const queries: { id: number; magnetUri: string }[] = [];
  for (const v of allVariants) {
    const magnet = v.magnetUri || (v.id === gid ? g.magnetUri : '') || '';
    if ((v.sourceType === 'torrent' || Boolean(magnet)) && magnet) {
      queries.push({ id: v.id, magnetUri: magnet });
    }
  }
  return queries;
}

export async function fetchTorrentSeedsMap(
  queries: { id: number; magnetUri: string }[]
): Promise<Record<number, TorrentSeedInfo>> {
  const out: Record<number, TorrentSeedInfo> = {};
  if (queries.length === 0) return out;
  const results = await DownloadsAPI.GetTorrentSeedsBatch(queries as any);
  if (results) {
    for (const [idStr, res] of Object.entries(results)) {
      if (!res) continue;
      out[Number(idStr)] = {
        seeders: res.seeders || 0,
        leechers: res.leechers || 0,
        loading: false
      };
    }
  }
  return out;
}

export async function fetchGamePageDetailsData(gameId: number): Promise<GamePageDetails | null> {
  if (typeof (AppAPI as any).GetGamePageDetails === 'function') {
    return (await (AppAPI as any).GetGamePageDetails(gameId)) as GamePageDetails | null;
  }
  if (typeof (AppAPI as any).GetGameDetails === 'function') {
    const details = await (AppAPI as any).GetGameDetails(gameId);
    if (details) {
      return {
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
  return null;
}

export async function fetchGameMovies(appId: number): Promise<SteamMovie[]> {
  if (!appId || appId <= 0) return [];
  const res = await SteamAPI.GetGameMovies(appId);
  return Array.isArray(res) ? (res as SteamMovie[]) : [];
}

export async function fetchSteamReviewsPage(
  appId: number,
  cursor: string,
  language: string
): Promise<SteamReviewsResponse | null> {
  if (!appId || appId <= 0) return null;
  return (await SteamAPI.GetSteamReviews(appId, cursor, language)) as SteamReviewsResponse | null;
}
