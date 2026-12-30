export interface CommunityStatus {
  enabled: boolean;
  state: 'disconnected' | 'connecting' | 'connected';
  signalUrl: string;
  peerId: string;
  nickname: string;
  avatarHash: string;
  turnEnabled: boolean;
  publicDir: boolean;
  connectedPeers: number;
  totalUnread: number;
  lastError?: string;
}

export interface PendingTransferDTO {
  fromPeerId: string;
  fromNickname: string;
  toPeerId: string;
  toNickname: string;
  createdAt: number;
  expiresAt: number;
  isForMe: boolean;
  isByMe: boolean;
}

export interface RoomLeaveCheckDTO {
  roomId: string;
  roomTitle: string;
  isOwner: boolean;
  canLeave: boolean;
  canDelete: boolean;
  otherMembersCount: number;
  onlineOtherPeers: number;
  reason?: string;
  pendingTransfer?: PendingTransferDTO;
  candidates: RoomMember[];
}

export interface RoomSummary {
  roomId: string;
  rendezvousId: string;
  signalUrl: string;
  title: string;
  description: string;
  tags: string[];
  isPublic: boolean;
  keyEpoch: number;
  ownerPeerId: string;
  moderators: string[];
  bannedPeers: string[];
  onlineCount: number;
  unreadCount: number;
  isOwner: boolean;
  isModerator: boolean;
  isMeshLarge: boolean;
  notifyMode?: 'default' | 'all' | 'mentions' | 'muted';
  updatedAt: number;
  pendingTransfer?: PendingTransferDTO;
}

export interface RoomMember {
  peerId: string;
  nickname: string;
  avatarHash: string;
  role: 'owner' | 'moderator' | 'member';
  online: boolean;
  connType: 'direct-lan' | 'direct-stun' | 'relay-turn' | 'offline' | 'connecting' | 'self';
  isSelf: boolean;
}

export interface BannedPeerDTO {
  peerId: string;
  nickname: string;
  avatarHash: string;
}

export interface CommunityMessage {
  msgId: string;
  roomId: string;
  senderPeerId: string;
  keyEpoch: number;
  lamportClock: number;
  timestamp: number;
  kind: 'text' | 'image' | 'file' | 'share_card' | 'system';
  body: string;
  replyToMsgId?: string;
  attachmentJson?: string;
  createdAt: number;
  editedAt?: number;
}

export interface CommunityDM {
  msgId: string;
  peerId: string;
  direction: 'in' | 'out';
  timestamp: number;
  kind: 'text' | 'image' | 'file';
  body: string;
  replyToMsgId?: string;
  attachmentJson?: string;
  deliveryStatus: 'pending' | 'sent' | 'delivered' | 'read';
  editedAt?: number;
}

export interface DMConversation {
  peerId: string;
  nickname: string;
  avatarHash: string;
  lastMessage: string;
  lastTimestamp: number;
  lastKind: string;
  unreadCount: number;
  isBlocked?: boolean;
}

export interface PinnedMessageDTO {
  roomId: string;
  msgId: string;
  pinnedBy: string;
  pinnedAt: number;
  senderPeerId: string;
  senderNick: string;
  kind: string;
  body: string;
  timestamp: number;
}

export interface ShareFolderDiffDTO {
  hasChanges: boolean;
  missingFolder: boolean;
  addedFiles: number;
  removedFiles: number;
  modifiedFiles: number;
  currentFiles: number;
  currentBytes: number;
  prevFiles: number;
  prevBytes: number;
}

export interface NetworkDiagnosticsDTO {
  hasVpnAdapter: boolean;
  vpnAdapters: string[];
  relayedPeers: number;
  directPeers: number;
  hint: string;
}

export interface ShareFileEntry {
  relPath: string;
  size: number;
  blake3: string;
}

export type ShareCategory =
  | 'game'
  | 'software'
  | 'video'
  | 'music'
  | 'books'
  | 'mods'
  | 'other';

export interface FolderInspectionDTO {
  title: string;
  suggestedCategory: ShareCategory;
  suggestedCoverPath?: string;
  suggestedMeta?: Record<string, string>;
  fileCount: number;
  totalBytes: number;
}

export interface MediaSearchResult {
  source: string;
  title: string;
  subtitle?: string;
  year?: string;
  coverUrl?: string;
  description?: string;
  appId?: number;
  meta?: Record<string, string>;
}

export interface StreamFileDTO {
  relPath: string;
  name: string;
  size: number;
}

export interface StreamSubtitleDTO {
  label: string;
  relPath: string;
  url: string;
}

export interface StreamSessionDTO {
  token: string;
  shareId: string;
  roomId: string;
  title: string;
  relPath: string;
  fileName: string;
  streamUrl: string;
  mimeType: string;
  fileSize: number;
  isLocal: boolean;
  streamOnly?: boolean;
  downloadId?: string;
  videos: StreamFileDTO[];
  subtitles: StreamSubtitleDTO[];
}

export interface ExternalPlayerDTO {
  id: string;
  name: string;
  path?: string;
}

export interface ShareDTO {
  shareId: string;
  roomId: string;
  ownerPeerId: string;
  ownerNickname: string;
  manifestHash: string;
  title: string;
  description: string;
  version: string;
  tags: string[];
  category?: ShareCategory;
  meta?: Record<string, string>;
  steamAppId: number;
  customCoverHash?: string;
  steamCapsuleUrl?: string;
  steamHeaderUrl?: string;
  totalBytes: number;
  fileCount: number;
  localPath?: string;
  isSeeding: boolean;
  driveOffline?: boolean;
  isOwner: boolean;
  onlineSeeders: number;
  seederPeerIds: string[];
  files?: ShareFileEntry[];
  createdAt: number;
  updatedAt: number;
}

export interface PublicRoomCard {
  roomId: string;
  rendezvousId: string;
  ownerPubKey: string;
  title: string;
  description: string;
  tags: string[];
  requiresPassword: boolean;
  onlineCount?: number;
  updatedAt: number;
  signature: string;
}

export interface IndexProgressEvent {
  roomId: string;
  localPath: string;
  title: string;
  currentFile: string;
  processedBytes: number;
  totalBytes: number;
  progressPercent: number;
  done: boolean;
  error?: string;
}

export interface IndexTaskDTO {
  taskId: string;
  roomId: string;
  title: string;
  localPath: string;
  status: 'indexing' | 'done' | 'cancelled' | 'error';
  currentFile: string;
  processedBytes: number;
  totalBytes: number;
  progressPercent: number;
  speedBps: number;
  shareId?: string;
  error?: string;
  startedAt: number;
  updatedAt: number;
}

export interface UploadSessionDTO {
  sessionKey: string;
  roomId: string;
  shareId: string;
  manifestHash: string;
  title: string;
  peerId: string;
  peerNickname: string;
  uploadedBytes: number;
  totalBytes: number;
  speedBps: number;
  piecesServed: number;
  totalPieces: number;
  active: boolean;
  lastActiveAt: number;
}

export interface SignalTestResult {
  ok: boolean;
  url: string;
  latencyMs: number;
  turnEnabled: boolean;
  publicDir: boolean;
  version?: string;
  error?: string;
}

export type FileRiskLevel = 'safe' | 'warning' | 'blocked';

export interface FileInspection {
  originalName: string;
  safeName: string;
  extension: string;
  size: number;
  detectedMime: string;
  riskLevel: FileRiskLevel;
  riskReason?: string;
  warnings?: string[];
  canSend: boolean;
}

export interface ChatFileAttachment {
  fileId: string;
  manifestHash: string;
  name: string;
  size: number;
  pieceSize: number;
  pieceCount: number;
  mime?: string;
  riskLevel?: FileRiskLevel;
  fileKey?: string;
  fileBlake3?: string;
}

export interface ChatFileStatusDTO {
  fileId: string;
  manifestHash: string;
  fileName: string;
  localPath?: string;
  localExists: boolean;
  isSeeding: boolean;
  onlineSeeders: number;
  riskLevel: FileRiskLevel;
  riskReason?: string;
}

export interface ChatFileIndexProgressEvent {
  scope: 'room' | 'dm';
  targetId: string;
  fileName: string;
  processed: number;
  total: number;
  percent: number;
  done: boolean;
}
