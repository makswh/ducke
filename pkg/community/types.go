package community

import (
	"gamevault/pkg/community/crypto"
)

// ConnectionState represents the signaling server connection state.
type ConnectionState string

const (
	StateDisconnected ConnectionState = "disconnected"
	StateConnecting   ConnectionState = "connecting"
	StateConnected    ConnectionState = "connected"
)

// DataChannel names multiplexed over each WebRTC PeerConnection.
const (
	ChannelCtrl  = "ctrl"
	ChannelChat  = "chat"
	ChannelMedia = "media"
	ChannelSwarm = "swarm"
)

// MaxMediaImageBytes limits inline chat/DM image attachments and P2P cached Steam media (10 MiB).
const MaxMediaImageBytes = 10 * 1024 * 1024

// MaxMediaCacheBytes caps the on-disk community_media image cache (256 MiB).
const MaxMediaCacheBytes = 256 * 1024 * 1024

// MaxCoverImageBytes limits custom shared-folder covers (512 KiB).
const MaxCoverImageBytes = 512 * 1024

// MaxAvatarBytes limits profile avatars (64 KiB).
const MaxAvatarBytes = 64 * 1024

// MediaChunkBytes is the raw chunk size sent over the "media" DataChannel (16 KiB -> ~22 KiB base64 JSON, safely below Pion SCTP's 64 KiB limit).
const MediaChunkBytes = 16 * 1024

// CommunityStatus is returned to the UI for the header/settings status indicator.
type CommunityStatus struct {
	Enabled        bool   `json:"enabled"`
	State          string `json:"state"`
	SignalURL      string `json:"signalUrl"`
	PeerID         string `json:"peerId"`
	Nickname       string `json:"nickname"`
	AvatarHash     string `json:"avatarHash"`
	TurnEnabled    bool   `json:"turnEnabled"`
	PublicDir      bool   `json:"publicDir"`
	ConnectedPeers int    `json:"connectedPeers"`
	TotalUnread    int    `json:"totalUnread"`
	LastError      string `json:"lastError,omitempty"`
}

// PendingTransferDTO describes an active two-step ownership transfer offer for a room.
type PendingTransferDTO struct {
	FromPeerID   string `json:"fromPeerId"`
	FromNickname string `json:"fromNickname"`
	ToPeerID     string `json:"toPeerId"`
	ToNickname   string `json:"toNickname"`
	CreatedAt    int64  `json:"createdAt"`
	ExpiresAt    int64  `json:"expiresAt"`
	IsForMe      bool   `json:"isForMe"`
	IsByMe       bool   `json:"isByMe"`
}

// RoomLeaveCheckDTO reports whether the current user can leave, delete, or must transfer ownership first.
type RoomLeaveCheckDTO struct {
	RoomID            string              `json:"roomId"`
	RoomTitle         string              `json:"roomTitle"`
	IsOwner           bool                `json:"isOwner"`
	CanLeave          bool                `json:"canLeave"`
	CanDelete         bool                `json:"canDelete"`
	OtherMembersCount int                 `json:"otherMembersCount"`
	OnlineOtherPeers  int                 `json:"onlineOtherPeers"`
	Reason            string              `json:"reason,omitempty"`
	PendingTransfer   *PendingTransferDTO `json:"pendingTransfer,omitempty"`
	Candidates        []RoomMemberDTO     `json:"candidates"`
}

// OwnershipDeclineNotice is a signed Ed25519 refusal sent by a recipient declining an ownership offer.
type OwnershipDeclineNotice struct {
	RoomID       string `json:"roomId"`
	OfferVersion uint64 `json:"offerVersion"`
	ToPeerID     string `json:"toPeerId"`
	ToPubKey     string `json:"toPubKey"`
	Signature    string `json:"signature"`
}

// RoomSummaryDTO is sent to the frontend for the rooms sidebar.
type RoomSummaryDTO struct {
	RoomID          string              `json:"roomId"`
	RendezvousID    string              `json:"rendezvousId"`
	SignalURL       string              `json:"signalUrl"`
	Title           string              `json:"title"`
	Description     string              `json:"description"`
	Tags            []string            `json:"tags"`
	IsPublic        bool                `json:"isPublic"`
	KeyEpoch        uint32              `json:"keyEpoch"`
	OwnerPeerID     string              `json:"ownerPeerId"`
	Moderators      []string            `json:"moderators"`
	BannedPeers     []string            `json:"bannedPeers"`
	OnlineCount     int                 `json:"onlineCount"`
	UnreadCount     int                 `json:"unreadCount"`
	IsOwner         bool                `json:"isOwner"`
	IsModerator     bool                `json:"isModerator"`
	IsMeshLarge     bool                `json:"isMeshLarge"`
	NotifyMode      string              `json:"notifyMode"` // "default" | "all" | "mentions" | "muted"
	UpdatedAt       int64               `json:"updatedAt"`
	PendingTransfer *PendingTransferDTO `json:"pendingTransfer,omitempty"`
}

// RoomMemberDTO represents a peer inside a room for the members panel.
type RoomMemberDTO struct {
	PeerID     string `json:"peerId"`
	Nickname   string `json:"nickname"`
	AvatarHash string `json:"avatarHash"`
	Role       string `json:"role"` // "owner" | "moderator" | "member"
	Online     bool   `json:"online"`
	ConnType   string `json:"connType"` // "direct-lan" | "direct-stun" | "relay-turn" | "offline" | "connecting"
	IsSelf     bool   `json:"isSelf"`
}

// BannedPeerDTO represents a peer listed in a room's banned list.
type BannedPeerDTO struct {
	PeerID     string `json:"peerId"`
	Nickname   string `json:"nickname"`
	AvatarHash string `json:"avatarHash"`
}

// MessageTombstone is a signed Ed25519 deletion record for a room chat message.
type MessageTombstone struct {
	MsgID           string `json:"msgId"`
	RoomID          string `json:"roomId"`
	DeletedByPeerID string `json:"deletedByPeerId"`
	DeletedByPubKey string `json:"deletedByPubKey"`
	DeletedAt       int64  `json:"deletedAt"`
	Signature       string `json:"signature"`
}

// MessagePinNotice is a signed Ed25519 pin/unpin record for a room chat message.
type MessagePinNotice struct {
	MsgID       string `json:"msgId"`
	RoomID      string `json:"roomId"`
	Pinned      bool   `json:"pinned"`
	ActorPeerID string `json:"actorPeerId"`
	ActorPubKey string `json:"actorPubKey"`
	Timestamp   int64  `json:"timestamp"`
	Signature   string `json:"signature"`
}

// PinnedMessageDTO enriches a pinned message reference with message preview metadata for the UI.
type PinnedMessageDTO struct {
	RoomID       string `json:"roomId"`
	MsgID        string `json:"msgId"`
	PinnedBy     string `json:"pinnedBy"`
	PinnedAt     int64  `json:"pinnedAt"`
	SenderPeerID string `json:"senderPeerId"`
	SenderNick   string `json:"senderNick"`
	Kind         string `json:"kind"`
	Body         string `json:"body"`
	Timestamp    int64  `json:"timestamp"`
}

// ShareFolderDiffDTO summarizes size/path differences between an owned share manifest and its local folder.
type ShareFolderDiffDTO struct {
	HasChanges    bool  `json:"hasChanges"`
	MissingFolder bool  `json:"missingFolder"`
	AddedFiles    int   `json:"addedFiles"`
	RemovedFiles  int   `json:"removedFiles"`
	ModifiedFiles int   `json:"modifiedFiles"`
	CurrentFiles  int   `json:"currentFiles"`
	CurrentBytes  int64 `json:"currentBytes"`
	PrevFiles     int   `json:"prevFiles"`
	PrevBytes     int64 `json:"prevBytes"`
}

// NetworkDiagnosticsDTO reports VPN/NAT hints and direct vs TURN-relayed peer counts.
type NetworkDiagnosticsDTO struct {
	HasVPNAdapter bool     `json:"hasVpnAdapter"`
	VPNAdapters   []string `json:"vpnAdapters"`
	RelayedPeers  int      `json:"relayedPeers"`
	DirectPeers   int      `json:"directPeers"`
	Hint          string   `json:"hint"`
}

// CreateRoomRequest defines parameters for creating a new room.
type CreateRoomRequest struct {
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Tags             []string `json:"tags"`
	IsPublic         bool     `json:"isPublic"`
	RequiresPassword bool     `json:"requiresPassword"`
	Password         string   `json:"password,omitempty"`
}

// RoomChatPayload is the decrypted plaintext inside a RoomEnvelope.
type RoomChatPayload struct {
	Kind           string `json:"kind"` // "text" | "image" | "file" | "share_card" | "system"
	Body           string `json:"body"`
	ReplyToMsgID   string `json:"replyToMsgId,omitempty"`
	AttachmentJSON string `json:"attachmentJson,omitempty"`
	SenderNick     string `json:"senderNick,omitempty"`
	SenderAvatar   string `json:"senderAvatar,omitempty"`
}

// DMPayload is the decrypted plaintext inside a PairwiseEnvelope for DMs & key rotation.
type DMPayload struct {
	Type           string `json:"type"` // "dm" | "dm_ack" | "dm_read" | "key_rotation"
	Kind           string `json:"kind,omitempty"`
	Body           string `json:"body,omitempty"`
	ReplyToMsgID   string `json:"replyToMsgId,omitempty"`
	AttachmentJSON string `json:"attachmentJson,omitempty"`
	AckMsgID       string `json:"ackMsgId,omitempty"`
	// For key_rotation:
	RoomID   string               `json:"roomId,omitempty"`
	NewEpoch uint32               `json:"newEpoch,omitempty"`
	NewKey   string               `json:"newKey,omitempty"` // base64 32-byte key
	Manifest *crypto.RoomManifest `json:"manifest,omitempty"`
}

// CtrlMessage is sent over the "ctrl" DataChannel.
type CtrlMessage struct {
	Type string `json:"type"`
	// handshake
	Bundle *crypto.PublicBundle `json:"bundle,omitempty"`
	Rooms  []string             `json:"rooms,omitempty"` // rendezvousIds
	// manifest sync
	RoomID   string               `json:"roomId,omitempty"`
	Manifest *crypto.RoomManifest `json:"manifest,omitempty"`
	// chat catch-up sync
	SinceTs   int64    `json:"sinceTs,omitempty"`
	KnownIDs  []string `json:"knownIds,omitempty"`
	Envelopes [][]byte `json:"envelopes,omitempty"`
	// shared folders & chat files
	ShareID      string              `json:"shareId,omitempty"`
	FileID       string              `json:"fileId,omitempty"`
	ManifestHash string              `json:"manifestHash,omitempty"`
	ShareJSON    []byte              `json:"shareJson,omitempty"`
	IsSeeding    bool                `json:"isSeeding,omitempty"`
	Tombstone    *ShareTombstone     `json:"tombstone,omitempty"`
	MsgTombstone *MessageTombstone   `json:"msgTombstone,omitempty"`
	MsgPin       *MessagePinNotice   `json:"msgPin,omitempty"`
	PinNotices   []*MessagePinNotice `json:"pinNotices,omitempty"`
	ChunkIndex   int                 `json:"chunkIndex,omitempty"`
	TotalChunks  int                 `json:"totalChunks,omitempty"`
	Compressed   bool                `json:"compressed,omitempty"`
	// media requests
	MediaHash string `json:"mediaHash,omitempty"`
	// metadata & reviews P2P sync
	MetaReqID       string `json:"metaReqId,omitempty"`
	MetaPayload     []byte `json:"metaPayload,omitempty"`
	MetaChunkIndex  int    `json:"metaChunkIndex,omitempty"`
	MetaTotalChunks int    `json:"metaTotalChunks,omitempty"`
	// room ownership transfer decline
	OwnershipDecline *OwnershipDeclineNotice `json:"ownershipDecline,omitempty"`
}

// ShareTombstone is a signed Ed25519 deletion record preventing offline peers from resurrecting deleted shares.
type ShareTombstone struct {
	ShareID         string `json:"shareId"`
	RoomID          string `json:"roomId"`
	OwnerPeerID     string `json:"ownerPeerId"`
	DeletedByPeerID string `json:"deletedByPeerId"`
	DeletedByPubKey string `json:"deletedByPubKey"`
	DeletedAt       int64  `json:"deletedAt"`
	Signature       string `json:"signature"`
}

// MediaFrame is sent over the "media" DataChannel.
type MediaFrame struct {
	Type        string `json:"type"` // "media_req" | "media_chunk" | "media_err" | "steam_img_req" | "steam_img_chunk" | "steam_img_err"
	Hash        string `json:"hash"`
	ReqID       string `json:"reqId,omitempty"`
	URLKey      string `json:"urlKey,omitempty"`
	AppID       int    `json:"appId,omitempty"`
	AssetKind   string `json:"assetKind,omitempty"`
	ContentHash string `json:"contentHash,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	TotalSize   int    `json:"totalSize,omitempty"`
	ChunkIndex  int    `json:"chunkIndex,omitempty"`
	TotalChunk  int    `json:"totalChunks,omitempty"`
	Data        []byte `json:"data,omitempty"`
	Error       string `json:"error,omitempty"`
}

// SignalTestResult reports latency and capabilities of a signaling server URL.
type SignalTestResult struct {
	OK          bool   `json:"ok"`
	URL         string `json:"url"`
	LatencyMs   int64  `json:"latencyMs"`
	TurnEnabled bool   `json:"turnEnabled"`
	PublicDir   bool   `json:"publicDir"`
	Version     string `json:"version,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ChatImagePreviewDTO carries validated image preview data for staging before send.
type ChatImagePreviewDTO struct {
	DataURL  string `json:"dataUrl"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType"`
}

// ShareFileEntry represents one file inside a shared game folder.
type ShareFileEntry struct {
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	BLAKE3  string `json:"blake3"`
}

// SharedFolderManifest describes a community-shared folder with BLAKE3 integrity hashes.
type SharedFolderManifest struct {
	ShareID            string            `json:"shareId"`
	RoomID             string            `json:"roomId"`
	OwnerPeerID        string            `json:"ownerPeerId"`
	OwnerPubKey        string            `json:"ownerPubKey"` // base64 Ed25519 pubkey
	ManifestHash       string            `json:"manifestHash"`
	Title              string            `json:"title"`
	Description        string            `json:"description"`
	Version            string            `json:"version"`
	Tags               []string          `json:"tags"`
	Category           string            `json:"category,omitempty"`
	Meta               map[string]string `json:"meta,omitempty"`
	SteamAppID         int               `json:"steamAppId"`
	CustomCoverHash    string            `json:"customCoverHash,omitempty"`
	TotalBytes         int64             `json:"totalBytes"`
	FileCount          int               `json:"fileCount"`
	PieceSize          int64             `json:"pieceSize"`
	PieceCount         int               `json:"pieceCount"`
	PieceHashes        []string          `json:"pieceHashes,omitempty"` // omitted in compact room broadcast
	Files              []ShareFileEntry  `json:"files,omitempty"`
	CreatedAt          int64             `json:"createdAt"`
	UpdatedAt          int64             `json:"updatedAt"`
	OwnerSignature     string            `json:"ownerSignature"`
	OwnerMetaSignature string            `json:"ownerMetaSignature,omitempty"`
}

// ShareDTO enriches a stored share record with live online seeder info for UI.
type ShareDTO struct {
	ShareID         string            `json:"shareId"`
	RoomID          string            `json:"roomId"`
	OwnerPeerID     string            `json:"ownerPeerId"`
	OwnerNickname   string            `json:"ownerNickname"`
	ManifestHash    string            `json:"manifestHash"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	Version         string            `json:"version"`
	Tags            []string          `json:"tags"`
	Category        string            `json:"category"`
	Meta            map[string]string `json:"meta,omitempty"`
	SteamAppID      int               `json:"steamAppId"`
	CustomCoverHash string            `json:"customCoverHash,omitempty"`
	SteamCapsuleURL string            `json:"steamCapsuleUrl,omitempty"`
	SteamHeaderURL  string            `json:"steamHeaderUrl,omitempty"`
	TotalBytes      int64             `json:"totalBytes"`
	FileCount       int               `json:"fileCount"`
	LocalPath       string            `json:"localPath,omitempty"`
	IsSeeding       bool              `json:"isSeeding"`
	DriveOffline    bool              `json:"driveOffline,omitempty"`
	IsOwner         bool              `json:"isOwner"`
	OnlineSeeders   int               `json:"onlineSeeders"`
	SeederPeerIDs   []string          `json:"seederPeerIds"`
	Files           []ShareFileEntry  `json:"files,omitempty"`
	CreatedAt       int64             `json:"createdAt"`
	UpdatedAt       int64             `json:"updatedAt"`
}

// CreateShareRequest defines parameters to index and publish a local folder.
type CreateShareRequest struct {
	ReplaceShareID     string            `json:"replaceShareId,omitempty"`
	RoomID             string            `json:"roomId"`
	LocalPath          string            `json:"localPath"`
	Title              string            `json:"title"`
	Description        string            `json:"description"`
	Version            string            `json:"version"`
	Tags               []string          `json:"tags"`
	Category           string            `json:"category,omitempty"`
	Meta               map[string]string `json:"meta,omitempty"`
	SteamAppID         int               `json:"steamAppId"`
	CustomCoverPath    string            `json:"customCoverPath,omitempty"`
	CustomCoverDataURL string            `json:"customCoverDataUrl,omitempty"`
	CustomCoverURL     string            `json:"customCoverUrl,omitempty"`
	PostInChat         bool              `json:"postInChat"`
}

// UpdateShareRequest edits metadata of an existing owned shared folder.
type UpdateShareRequest struct {
	ShareID            string            `json:"shareId"`
	RoomID             string            `json:"roomId"`
	Title              string            `json:"title"`
	Description        string            `json:"description"`
	Version            string            `json:"version"`
	Tags               []string          `json:"tags"`
	Category           string            `json:"category,omitempty"`
	Meta               map[string]string `json:"meta,omitempty"`
	SteamAppID         int               `json:"steamAppId"`
	CustomCoverPath    string            `json:"customCoverPath,omitempty"`
	CustomCoverDataURL string            `json:"customCoverDataUrl,omitempty"`
	CustomCoverURL     string            `json:"customCoverUrl,omitempty"`
	ClearCover         bool              `json:"clearCover,omitempty"`
}

// IndexProgressEvent reports local folder BLAKE3 hashing progress.
type IndexProgressEvent struct {
	RoomID          string  `json:"roomId"`
	LocalPath       string  `json:"localPath"`
	Title           string  `json:"title"`
	CurrentFile     string  `json:"currentFile"`
	ProcessedBytes  int64   `json:"processedBytes"`
	TotalBytes      int64   `json:"totalBytes"`
	ProgressPercent float64 `json:"progressPercent"`
	Done            bool    `json:"done"`
	Error           string  `json:"error,omitempty"`
}

// IndexTaskDTO describes a persistent background folder-hashing job inside a room.
type IndexTaskDTO struct {
	TaskID          string  `json:"taskId"`
	RoomID          string  `json:"roomId"`
	Title           string  `json:"title"`
	LocalPath       string  `json:"localPath"`
	Status          string  `json:"status"` // "indexing" | "done" | "cancelled" | "error"
	CurrentFile     string  `json:"currentFile"`
	ProcessedBytes  int64   `json:"processedBytes"`
	TotalBytes      int64   `json:"totalBytes"`
	ProgressPercent float64 `json:"progressPercent"`
	SpeedBps        int64   `json:"speedBps"`
	ShareID         string  `json:"shareId,omitempty"`
	Error           string  `json:"error,omitempty"`
	StartedAt       int64   `json:"startedAt"`
	UpdatedAt       int64   `json:"updatedAt"`
}

// UploadSessionDTO describes a peer currently downloading (or recently downloaded) a locally seeded folder.
type UploadSessionDTO struct {
	SessionKey    string `json:"sessionKey"`
	RoomID        string `json:"roomId"`
	ShareID       string `json:"shareId"`
	ManifestHash  string `json:"manifestHash"`
	Title         string `json:"title"`
	PeerID        string `json:"peerId"`
	PeerNickname  string `json:"peerNickname"`
	UploadedBytes int64  `json:"uploadedBytes"`
	TotalBytes    int64  `json:"totalBytes"`
	SpeedBps      int64  `json:"speedBps"`
	PiecesServed  int    `json:"piecesServed"`
	TotalPieces   int    `json:"totalPieces"`
	Active        bool   `json:"active"`
	LastActiveAt  int64  `json:"lastActiveAt"`
}

// CommunityNotifyEvent describes a live incoming room message or DM eligible for sound/OS alerts.
type CommunityNotifyEvent struct {
	Kind      string `json:"kind"` // "room" | "dm"
	MsgID     string `json:"msgId,omitempty"`
	RoomID    string `json:"roomId,omitempty"`
	RoomTitle string `json:"roomTitle,omitempty"`
	PeerID    string `json:"peerId"`
	Sender    string `json:"sender"`
	MsgKind   string `json:"msgKind"` // "text" | "image" | "file" | "share_card" | "system"
	Body      string `json:"body"`
	Mentioned bool   `json:"mentioned,omitempty"`
}

// ChatFileManifest is the Ed25519-signed piece-hash manifest for a single chat/DM file.
type ChatFileManifest struct {
	FileID         string   `json:"fileId"`
	Scope          string   `json:"scope"` // "room" | "dm"
	RoomID         string   `json:"roomId,omitempty"`
	OwnerPeerID    string   `json:"ownerPeerId"`
	OwnerPubKey    string   `json:"ownerPubKey"` // base64 Ed25519 pubkey
	ManifestHash   string   `json:"manifestHash"`
	FileName       string   `json:"fileName"`
	TotalBytes     int64    `json:"totalBytes"`
	PieceSize      int64    `json:"pieceSize"`
	PieceCount     int      `json:"pieceCount"`
	PieceHashes    []string `json:"pieceHashes"`
	FileBLAKE3     string   `json:"fileBlake3"`
	CreatedAt      int64    `json:"createdAt"`
	OwnerSignature string   `json:"ownerSignature"`
}

// ChatFileAttachment is the compact JSON payload carried inside RoomChatPayload/DMPayload.AttachmentJSON.
type ChatFileAttachment struct {
	FileID            string        `json:"fileId"`
	ManifestHash      string        `json:"manifestHash"`
	Name              string        `json:"name"`
	Size              int64         `json:"size"`
	PieceSize         int64         `json:"pieceSize"`
	PieceCount        int           `json:"pieceCount"`
	Mime              string        `json:"mime,omitempty"`
	RiskLevel         FileRiskLevel `json:"riskLevel,omitempty"`
	FileKey           string        `json:"fileKey"` // base64 32-byte per-file encryption key
	InlinePieceHashes []string      `json:"inlinePieceHashes,omitempty"`
	FileBLAKE3        string        `json:"fileBlake3,omitempty"`
}

// ChatFileStatusDTO reports local file state, independent risk assessment, and online seeders for UI.
type ChatFileStatusDTO struct {
	FileID        string        `json:"fileId"`
	ManifestHash  string        `json:"manifestHash"`
	FileName      string        `json:"fileName"`
	LocalPath     string        `json:"localPath,omitempty"`
	LocalExists   bool          `json:"localExists"`
	IsSeeding     bool          `json:"isSeeding"`
	OnlineSeeders int           `json:"onlineSeeders"`
	RiskLevel     FileRiskLevel `json:"riskLevel"`
	RiskReason    string        `json:"riskReason,omitempty"`
}

// ChatFileIndexProgressEvent reports streaming BLAKE3 hashing progress for large chat files.
type ChatFileIndexProgressEvent struct {
	Scope     string  `json:"scope"` // "room" | "dm"
	TargetID  string  `json:"targetId"`
	FileName  string  `json:"fileName"`
	Processed int64   `json:"processed"`
	Total     int64   `json:"total"`
	Percent   float64 `json:"percent"`
	Done      bool    `json:"done"`
}
