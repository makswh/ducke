export interface SteamMovie {
  id: number;
  name: string;
  thumbnail: string;
  mp4?: string;
  webm?: string;
  hls?: string;
}

export interface GameEntity {
  id: number;
  rawName: string;
  cleanTitle: string;
  searchTitle: string;
  canonicalKey?: string;
  remotePath: string;
  sizeBytes: number;
  sizeDisplay: string;
  isDirectory: boolean;
  isCollection: boolean;
  parentPath: string;
  steamAppId: number;
  steamSynced: boolean;
  steamTitle?: string;
  shortDescription?: string;
  detailedDescription?: string;
  headerImage?: string;
  capsuleImage?: string;
  backgroundImage?: string;
  iconUrl?: string;
  screenshots?: string[];
  movies?: SteamMovie[];
  genres?: string[];
  tags?: string[];
  developers?: string[];
  publishers?: string[];
  releaseDate?: string;
  controllerSupport?: string;
  pcRequirements?: string;
  metacriticScore?: number;
  reviewScoreDesc?: string;
  reviewPercent?: number;
  totalReviews?: number;
  sourceType?: string; // "ftp", "torrent", or "ddl"
  torrentSource?: string;
  magnetUri?: string;
  uris?: string[];
  hosters?: string[];
  uploadDate?: string;
  createdAt?: string;
  updatedAt?: string;
  favoriteStatus?: string;
  variants?: GameVariant[];
}

export interface GameVariant {
  id: number;
  rawName: string;
  cleanTitle: string;
  sizeBytes: number;
  sizeDisplay: string;
  sourceType: string;
  version?: string;
  torrentSource?: string;
  remotePath?: string;
  magnetUri?: string;
  uris?: string[];
  hosters?: string[];
  uploadDate?: string;
  createdAt?: string;
  updatedAt?: string;
  isDirectory: boolean;
  steamAppId?: number;
}

export interface TorrentSourceConfig {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  itemCount: number;
  lastSynced: number;
}

export type MediaItem =
  | { type: 'video'; id: number; name: string; thumbnail: string; mp4?: string; webm?: string; hls?: string; url?: string }
  | { type: 'image'; id: number; name: string; url: string };

export interface SteamCandidateItem {
  appId: number;
  name: string;
  tinyImage: string;
  score: number;
}

export interface DownloadProgressEvent {
  downloadId: string;
  gameId: number;
  gameTitle: string;
  coverImage?: string;
  downloadedBytes: number;
  totalBytes: number;
  progressPercent: number;
  speedBytesPerSec: number;
  speedDisplay: string;
  etaSeconds: number;
  etaDisplay: string;
  status: string;
  currentFile: string;
  fileIndex: number;
  totalFiles: number;
  localPath: string;
  errorMessage?: string;
  isTorrent?: boolean;
  magnetUri?: string;
  torrentSeeds?: number;
  torrentPeers?: number;
  isDdl?: boolean;
  ddlHost?: string;
  currentPart?: number;
  totalParts?: number;
}

export interface GamePageDetails {
  game: GameEntity;
  downloadStatus: string;
  downloadProgress?: DownloadProgressEvent;
  localPath?: string;
  isInstalled: boolean;
  logoUrl?: string;
  bannerUrl?: string;
  coverUrl?: string;
  backgroundUrl?: string;
}

export interface SteamAnonymizedReview {
  id: string;
  votedUp: boolean;
  review: string;
  playtimeHours: string;
  playtimeAtReview?: string;
  votesUp: number;
  votesFunny: number;
  timestampCreated: number;
  language: string;
}

export interface SteamReviewsResponse {
  reviews: SteamAnonymizedReview[];
  cursor: string;
  totalReviews: number;
  hasMore: boolean;
}

