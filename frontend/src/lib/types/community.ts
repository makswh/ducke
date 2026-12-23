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
  updatedAt: number;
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
  kind: 'text' | 'image' | 'share_card' | 'system';
  body: string;
  replyToMsgId?: string;
  attachmentJson?: string;
  createdAt: number;
}

export interface CommunityDM {
  msgId: string;
  peerId: string;
  direction: 'in' | 'out';
  timestamp: number;
  kind: 'text' | 'image';
  body: string;
  replyToMsgId?: string;
  attachmentJson?: string;
  deliveryStatus: 'pending' | 'sent' | 'delivered' | 'read';
}

export interface DMConversation {
  peerId: string;
  nickname: string;
  avatarHash: string;
  lastMessage: string;
  lastTimestamp: number;
  lastKind: string;
  unreadCount: number;
}

export interface ShareFileEntry {
  relPath: string;
  size: number;
  blake3: string;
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
