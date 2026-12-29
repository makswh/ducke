import type { CatalogIndex } from './catalogLookup';

export type DownloadContentCategory =
  | 'game'
  | 'video'
  | 'software'
  | 'music'
  | 'books'
  | 'mods'
  | 'file'
  | 'other';

export interface DownloadKindLike {
  id?: string;
  downloadId?: string;
  gameId?: number;
  gameTitle?: string;
  remotePath?: string;
  isP2p?: boolean;
  contentCategory?: string;
}

const KNOWN_CONTENT_CATEGORIES = new Set<DownloadContentCategory>([
  'game',
  'video',
  'software',
  'music',
  'books',
  'mods',
  'file',
  'other'
]);

function isChatFileDownload(item: DownloadKindLike): boolean {
  const id = item.downloadId || item.id || '';
  const remote = item.remotePath || '';
  return (
    item.contentCategory === 'file' ||
    id.startsWith('p2pfile-') ||
    remote.startsWith('p2pfile://')
  );
}

/**
 * Classifies a download task/record into a content category for icons and click behavior.
 */
export function getDownloadCategory(item: DownloadKindLike | null | undefined): DownloadContentCategory {
  if (!item) return 'other';
  if (isChatFileDownload(item)) return 'file';
  const raw = (item.contentCategory || '').trim().toLowerCase() as DownloadContentCategory;
  if (raw && KNOWN_CONTENT_CATEGORIES.has(raw)) {
    return raw;
  }
  if ((item.gameId ?? 0) > 0 || !item.isP2p) {
    return 'game';
  }
  return 'other';
}

function hasCatalogMatch(index: CatalogIndex, item: DownloadKindLike): boolean {
  if (item.gameId && index.byId.has(item.gameId)) return true;
  if (!item.gameTitle) return false;
  const exact = item.gameTitle.trim().toLowerCase();
  if (exact && index.byTitle.has(exact)) return true;
  const stripped = item.gameTitle.replace(/\[.*?\]|\(.*?\)/g, '').trim().toLowerCase();
  return Boolean(stripped && index.byTitle.has(stripped));
}

/**
 * Reports whether clicking a download row should navigate to a Game Detail page.
 */
export function isGameDownload(
  item: DownloadKindLike | null | undefined,
  catalogIndex: CatalogIndex
): boolean {
  if (!item) return false;
  if (isChatFileDownload(item)) return false;
  const cat = (item.contentCategory || '').trim().toLowerCase();
  if (cat && cat !== 'game') return false;
  if ((item.gameId ?? 0) > 0) return true;
  if (item.isP2p) {
    return cat === 'game' && hasCatalogMatch(catalogIndex, item);
  }
  return hasCatalogMatch(catalogIndex, item);
}
