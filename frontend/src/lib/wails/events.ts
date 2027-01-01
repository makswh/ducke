import { EventsOn } from './runtime';
import type { GameEntity } from '../types/game';
import type { AppSettings } from '../../../bindings/gamevault/pkg/config/models';
import type {
  CommunityDM,
  CommunityMessage,
  CommunityStatus,
  IndexProgressEvent,
  ChatFileIndexProgressEvent
} from '../types/community';

export interface CatalogStatusPayload {
  status?: string;
  message?: string;
}

export interface TorrentSyncProgressPayload {
  sourceId?: string;
  sourceName?: string;
  status?: string;
  current?: number;
  total?: number;
  message?: string;
}

export interface GameIconUpdatedPayload {
  gameId?: number;
  steamAppId?: number;
  iconUrl?: string;
}

export interface GameReviewsUpdatedPayload {
  appId?: number;
  reviewScoreDesc?: string;
  reviewPercent?: number;
  totalReviews?: number;
}

export interface MetadataProgressPayload {
  isSyncing: boolean;
  isPaused?: boolean;
  current: number;
  total: number;
  currentGame?: string;
  speedPerMin?: number;
  etaSeconds?: number;
}

export interface DownloadProgressPayload {
  id?: string;
  gameId?: number;
  gameTitle?: string;
  status?: string;
  progressPercent?: number;
  speedDisplay?: string;
  downloadedBytes?: number;
  totalBytes?: number;
  errorMessage?: string;
}

export interface ScraperLogPayload {
  addonId?: string;
  level?: string;
  message?: string;
  timestamp?: number;
}

export interface ScraperProgressPayload {
  addonId?: string;
  current?: number;
  total?: number;
  message?: string;
  running?: boolean;
}

export interface UpdateInfoPayload {
  hasUpdate?: boolean;
  currentVersion?: string;
  latestVersion?: string;
  downloadUrl?: string;
  changelog?: string;
  releaseNotes?: string;
}

export interface UpdateProgressPayload {
  downloadedBytes?: number;
  totalBytes?: number;
  percent?: number;
  speedDisplay?: string;
}

export interface CommunityNotifyPayload {
  kind?: 'room' | 'dm' | 'share' | string;
  roomId?: string;
  peerId?: string;
  title?: string;
  body?: string;
}

export interface CommunityDMStatusPayload {
  msgId: string;
  status: 'pending' | 'sent' | 'delivered' | 'read' | 'failed';
}

export interface CommunityQualityUpdatedPayload {
  roomId?: string;
  shareId?: string;
  kind?: string;
}

export interface LogEntryPayload {
  level?: string;
  source?: string;
  message?: string;
  timestamp?: string | number;
}

/**
 * Strongly-typed event contract mirroring `pkg/appevents/events.go`.
 * Keep keys in sync when adding or renaming backend Wails events.
 */
export interface AppEventMap {
  // Catalog, torrents, and favorites
  'catalog:status': CatalogStatusPayload | string;
  'catalog:updated': GameEntity[] | void;
  'torrents:sync-progress': TorrentSyncProgressPayload;
  'torrents:updated': void;
  'favorites:updated': void;

  // Game details and metadata enrichment
  'game:enriched': Partial<GameEntity> & { id?: number; steamAppId?: number };
  'game:icon-updated': GameIconUpdatedPayload;
  'game:reviews-updated': GameReviewsUpdatedPayload;
  'metadata:progress': MetadataProgressPayload;
  'metadata:p2p:updated': number[] | void;
  'metadata:enriched-batch': void;

  // Downloads
  'download:progress': DownloadProgressPayload;
  'downloads:updated': void;

  // Scrapers
  'scrapers:log': ScraperLogPayload;
  'scrapers:progress': ScraperProgressPayload;
  'scrapers:updated': void;

  // Settings, system, and auto-updater
  'settings:updated': AppSettings;
  'log:entry': LogEntryPayload;
  'notification:clicked': Record<string, string | undefined>;
  'tray:action': { action: 'navigate' | 'bigpicture' | 'check-updates'; tab?: string };
  'wails:file-drop': string[];
  'update:available': UpdateInfoPayload;
  'update:progress': UpdateProgressPayload;
  'update:applying': void;
  'update:error': string | { message?: string };

  // Community P2P
  'community:state': CommunityStatus;
  'community:ready': void;
  'community:banned': { roomId: string };
  'community:notify': CommunityNotifyPayload;
  'community:peers:updated': string | void;
  'community:room:updated': string;
  'community:message': CommunityMessage;
  'community:message:edited': { roomId: string; msgId: string; body: string; editedAt: number };
  'community:message:deleted': { roomId: string; msgId: string };
  'community:dm': CommunityDM;
  'community:dm:edited': { peerId: string; msgId: string; body: string; editedAt: number };
  'community:dm:deleted': string;
  'community:dm:status': CommunityDMStatusPayload;
  'community:pins:updated': string;
  'community:shares:updated': string;
  'community:uploads:updated': string;
  'community:index:progress': IndexProgressEvent;
  'community:index:tasks': string;
  'community:chatfile:indexing': ChatFileIndexProgressEvent;
  'community:chatfile:updated': string;
  'community:quality:updated': CommunityQualityUpdatedPayload;
}

export type AppEventName = keyof AppEventMap;

/**
 * Typed wrapper around `EventsOn` that enforces event names and payload types.
 */
export function onAppEvent<K extends AppEventName>(
  eventName: K,
  callback: (payload: AppEventMap[K]) => void
): () => void {
  return EventsOn(eventName, callback as (...data: unknown[]) => void);
}
