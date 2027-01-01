import { EventsOn } from './runtime';
import type {
  CommunityDM,
  CommunityMessage,
  CommunityStatus,
  IndexProgressEvent,
  ChatFileIndexProgressEvent
} from '../types/community';

/**
 * Strongly-typed event contract mirroring `pkg/appevents/events.go`.
 * Keep keys in sync when adding or renaming backend Wails events.
 */
export interface AppEventMap {
  // Catalog, torrents, and favorites
  'catalog:status': string;
  'catalog:updated': void;
  'torrents:sync-progress': any;
  'torrents:updated': void;
  'favorites:updated': void;

  // Game details and metadata enrichment
  'game:enriched': any;
  'game:icon-updated': any;
  'game:reviews-updated': any;
  'metadata:progress': any;
  'metadata:p2p:updated': void;
  'metadata:enriched-batch': void;

  // Downloads
  'download:progress': any;
  'downloads:updated': void;

  // Scrapers
  'scrapers:log': any;
  'scrapers:progress': any;
  'scrapers:updated': void;

  // Settings, system, and auto-updater
  'settings:updated': any;
  'log:entry': any;
  'notification:clicked': Record<string, any>;
  'tray:action': { action: 'navigate' | 'bigpicture' | 'check-updates'; tab?: string };
  'wails:file-drop': string[];
  'update:available': any;
  'update:progress': any;
  'update:applying': any;
  'update:error': any;

  // Community P2P
  'community:state': CommunityStatus;
  'community:ready': any;
  'community:banned': { roomId: string };
  'community:notify': any;
  'community:peers:updated': any;
  'community:room:updated': string;
  'community:message': CommunityMessage;
  'community:message:edited': { roomId: string; msgId: string; body: string; editedAt: number };
  'community:message:deleted': { roomId: string; msgId: string };
  'community:dm': CommunityDM;
  'community:dm:edited': { peerId: string; msgId: string; body: string; editedAt: number };
  'community:dm:deleted': string;
  'community:dm:status': { msgId: string; status: any };
  'community:pins:updated': string;
  'community:shares:updated': string;
  'community:uploads:updated': string;
  'community:index:progress': IndexProgressEvent;
  'community:index:tasks': string;
  'community:chatfile:indexing': ChatFileIndexProgressEvent;
  'community:chatfile:updated': string;
  'community:quality:updated': any;
}

export type AppEventName = keyof AppEventMap;

/**
 * Typed wrapper around `EventsOn` that enforces event names and payload types.
 */
export function onAppEvent<K extends AppEventName>(
  eventName: K,
  callback: (payload: AppEventMap[K]) => void
): () => void {
  return EventsOn(eventName, callback as (...data: any[]) => void);
}
