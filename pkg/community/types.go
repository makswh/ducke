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

// MaxMediaImageBytes limits inline chat/DM image attachments (4 MiB).
const MaxMediaImageBytes = 4 * 1024 * 1024

// MaxCoverImageBytes limits custom shared-folder covers (512 KiB).
const MaxCoverImageBytes = 512 * 1024

// MaxAvatarBytes limits profile avatars (64 KiB).
const MaxAvatarBytes = 64 * 1024

// MediaChunkBytes is the raw chunk size sent over the "media" DataChannel (16 KiB -> ~22 KiB base64 JSON, safely below Pion SCTP's 64 KiB limit).
const MediaChunkBytes = 16 * 1024

// CommunityStatus is returned to the UI for the header/settings status indicator.
type CommunityStatus struct {
	Enabled         bool   `json:"enabled"`
	State           string `json:"state"`
	SignalURL       string `json:"signalUrl"`
	PeerID          string `json:"peerId"`
	Nickname        string `json:"nickname"`
	AvatarHash      string `json:"avatarHash"`
	TurnEnabled     bool   `json:"turnEnabled"`
	PublicDir       bool   `json:"publicDir"`
	ConnectedPeers  int    `json:"connectedPeers"`
	TotalUnread     int    `json:"totalUnread"`
	LastError       string `json:"lastError,omitempty"`
}

// RoomSummaryDTO is sent to the frontend for the rooms sidebar.
type RoomSummaryDTO struct {
	RoomID       string   `json:"roomId"`
	RendezvousID string   `json:"rendezvousId"`
	SignalURL    string   `json:"signalUrl"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Tags         []string `json:"tags"`
	IsPublic     bool     `json:"isPublic"`
	KeyEpoch     uint32   `json:"keyEpoch"`
	OwnerPeerID  string   `json:"ownerPeerId"`
	Moderators   []string `json:"moderators"`
	BannedPeers  []string `json:"bannedPeers"`
	OnlineCount  int      `json:"onlineCount"`
	UnreadCount  int      `json:"unreadCount"`
	IsOwner      bool     `json:"isOwner"`
	IsModerator  bool     `json:"isModerator"`
	IsMeshLarge  bool     `json:"isMeshLarge"`
	UpdatedAt    int64    `json:"updatedAt"`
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
	Kind           string `json:"kind"` // "text" | "image" | "share_card" | "system"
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
	// shared folders
	ShareID      string          `json:"shareId,omitempty"`
	ManifestHash string          `json:"manifestHash,omitempty"`
	ShareJSON    []byte          `json:"shareJson,omitempty"`
	IsSeeding    bool              `json:"isSeeding,omitempty"`
	Tombstone    *ShareTombstone   `json:"tombstone,omitempty"`
	MsgTombstone *MessageTombstone `json:"msgTombstone,omitempty"`
	ChunkIndex   int               `json:"chunkIndex,omitempty"`
	TotalChunks  int             `json:"totalChunks,omitempty"`
	Compressed   bool            `json:"compressed,omitempty"`
	// media requests
	MediaHash string `json:"mediaHash,omitempty"`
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
	Type       string `json:"type"` // "media_req" | "media_chunk" | "media_err"
	Hash       string `json:"hash"`
	MimeType   string `json:"mimeType,omitempty"`
	TotalSize  int    `json:"totalSize,omitempty"`
	ChunkIndex int    `json:"chunkIndex,omitempty"`
	TotalChunk int    `json:"totalChunks,omitempty"`
	Data       []byte `json:"data,omitempty"`
	Error      string `json:"error,omitempty"`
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

// ShareFileEntry represents one file inside a shared game folder.
type ShareFileEntry struct {
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	BLAKE3  string `json:"blake3"`
}

// SharedFolderManifest describes a community-shared game folder with BLAKE3 integrity hashes.
type SharedFolderManifest struct {
	ShareID         string           `json:"shareId"`
	RoomID          string           `json:"roomId"`
	OwnerPeerID     string           `json:"ownerPeerId"`
	OwnerPubKey     string           `json:"ownerPubKey"` // base64 Ed25519 pubkey
	ManifestHash    string           `json:"manifestHash"`
	Title           string           `json:"title"`
	Description     string           `json:"description"`
	Version         string           `json:"version"`
	Tags            []string         `json:"tags"`
	SteamAppID      int              `json:"steamAppId"`
	CustomCoverHash string           `json:"customCoverHash,omitempty"`
	TotalBytes      int64            `json:"totalBytes"`
	FileCount       int              `json:"fileCount"`
	PieceSize       int64            `json:"pieceSize"`
	PieceCount      int              `json:"pieceCount"`
	PieceHashes     []string         `json:"pieceHashes,omitempty"` // omitted in compact room broadcast
	Files           []ShareFileEntry `json:"files,omitempty"`
	CreatedAt       int64            `json:"createdAt"`
	UpdatedAt       int64            `json:"updatedAt"`
	OwnerSignature  string           `json:"ownerSignature"`
}

// ShareDTO enriches a stored share record with live online seeder info for UI.
type ShareDTO struct {
	ShareID         string           `json:"shareId"`
	RoomID          string           `json:"roomId"`
	OwnerPeerID     string           `json:"ownerPeerId"`
	OwnerNickname   string           `json:"ownerNickname"`
	ManifestHash    string           `json:"manifestHash"`
	Title           string           `json:"title"`
	Description     string           `json:"description"`
	Version         string           `json:"version"`
	Tags            []string         `json:"tags"`
	SteamAppID      int              `json:"steamAppId"`
	CustomCoverHash string           `json:"customCoverHash,omitempty"`
	SteamCapsuleURL string           `json:"steamCapsuleUrl,omitempty"`
	SteamHeaderURL  string           `json:"steamHeaderUrl,omitempty"`
	TotalBytes      int64            `json:"totalBytes"`
	FileCount       int              `json:"fileCount"`
	LocalPath       string           `json:"localPath,omitempty"`
	IsSeeding       bool             `json:"isSeeding"`
	DriveOffline    bool             `json:"driveOffline,omitempty"`
	IsOwner         bool             `json:"isOwner"`
	OnlineSeeders   int              `json:"onlineSeeders"`
	SeederPeerIDs   []string         `json:"seederPeerIds"`
	Files           []ShareFileEntry `json:"files,omitempty"`
	CreatedAt       int64            `json:"createdAt"`
	UpdatedAt       int64            `json:"updatedAt"`
}

// CreateShareRequest defines parameters to index and publish a local game folder.
type CreateShareRequest struct {
	RoomID          string   `json:"roomId"`
	LocalPath       string   `json:"localPath"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Version         string   `json:"version"`
	Tags            []string `json:"tags"`
	SteamAppID      int      `json:"steamAppId"`
	CustomCoverPath string   `json:"customCoverPath,omitempty"`
	PostInChat      bool     `json:"postInChat"`
}

// UpdateShareRequest edits metadata of an existing owned shared folder.
type UpdateShareRequest struct {
	ShareID         string   `json:"shareId"`
	RoomID          string   `json:"roomId"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Version         string   `json:"version"`
	Tags            []string `json:"tags"`
	SteamAppID      int      `json:"steamAppId"`
	CustomCoverPath string   `json:"customCoverPath,omitempty"`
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
	RoomID    string `json:"roomId,omitempty"`
	RoomTitle string `json:"roomTitle,omitempty"`
	PeerID    string `json:"peerId"`
	Sender    string `json:"sender"`
	MsgKind   string `json:"msgKind"` // "text" | "image" | "share_card" | "system"
	Body      string `json:"body"`
}
