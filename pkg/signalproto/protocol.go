package signalproto

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mr-tron/base58"
	"github.com/zeebo/blake3"
)

const (
	// ProtocolVersion is the current wire protocol version.
	ProtocolVersion = "1.0"

	// MaxFrameBytes is the hard limit on a single WebSocket JSON frame (64 KiB).
	// Sufficient for WebRTC SDP/ICE, PublicRoomCard, and signed moderator RoomManifest; prevents tunneling files or media.
	MaxFrameBytes = 65536

	// MaxSignalDataBytes is the hard limit on SignalPayload.Data (12 KiB).
	MaxSignalDataBytes = 12288

	// FullMeshThreshold defines the room size at which neighbors switch from full mesh
	// to ring + random expander sampling.
	FullMeshThreshold = 40

	// RingNeighborsEachSide is the number of deterministic sorted-ring neighbors selected on each side.
	RingNeighborsEachSide = 4

	// RandomExpanderNeighbors is the maximum number of random expander neighbors returned in adaptive mode.
	RandomExpanderNeighbors = 16

	// AuthClockSkewSeconds is the maximum allowed clock skew for challenge-response auth.
	AuthClockSkewSeconds = 60

	// MaxRoomsPerPeer limits how many rooms a single peer connection can join simultaneously.
	MaxRoomsPerPeer = 20

	// PublicRoomTTL is how long an unrefreshed public room card stays alive in memory.
	PublicRoomTTL = 60 * time.Second

	// DefaultTURNTTL is the lifetime of ephemeral HMAC-SHA1 TURN credentials.
	DefaultTURNTTL = 6 * time.Hour

	// Domain separators for cryptographic primitives.
	PeerIDDomain         = "ducke-peer-v1:"
	RendezvousIDDomain   = "ducke-rendezvous-v1:"
	AuthSignDomain       = "ducke-signal-auth-v1"
	PublicRoomSignDomain = "ducke-public-room-v1"
)

// Message types (Client <-> Server).
const (
	TypeChallenge           = "challenge"
	TypeAuth                = "auth"
	TypeAuthOK              = "auth_ok"
	TypeError               = "error"
	TypeJoinRoom            = "join_room"
	TypeLeaveRoom           = "leave_room"
	TypeRoomPeers           = "room_peers"
	TypePeerJoined          = "peer_joined"
	TypePeerLeft            = "peer_left"
	TypeSignal              = "signal"
	TypePublishPublicRoom   = "publish_public_room"
	TypeUnpublishPublicRoom = "unpublish_public_room"
	TypeListPublicRooms     = "list_public_rooms"
	TypePublicRoomsList     = "public_rooms_list"
	TypeGetICEServers       = "get_ice_servers"
	TypeICEServers          = "ice_servers"
	TypePing                = "ping"
	TypePong                = "pong"
)

// Standardized error codes.
const (
	ErrUnauthorized      = "UNAUTHORIZED"
	ErrInvalidSignature  = "INVALID_SIGNATURE"
	ErrRateLimited       = "RATE_LIMITED"
	ErrPayloadTooLarge   = "PAYLOAD_TOO_LARGE"
	ErrPeerOffline       = "PEER_OFFLINE"
	ErrNotInRoom         = "NOT_IN_ROOM"
	ErrRoomLimitExceeded = "ROOM_LIMIT_EXCEEDED"
	ErrBadRequest        = "BAD_REQUEST"
	ErrPublicDirDisabled = "PUBLIC_DIR_DISABLED"
)

// Signal kinds and purposes.
const (
	SignalOffer  = "offer"
	SignalAnswer = "answer"
	SignalICE    = "ice"

	PurposeMesh  = "mesh"
	PurposeDM    = "dm"
	PurposeSwarm = "swarm"
)

// Envelope is the uniform JSON frame wrapper for all WSS messages.
type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// EncodeEnvelope serializes an envelope and payload to JSON bytes.
func EncodeEnvelope(msgType, id string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	env := Envelope{
		Type:    msgType,
		ID:      id,
		Payload: raw,
	}
	return json.Marshal(env)
}

// ChallengePayload is sent by the server immediately upon WebSocket upgrade.
type ChallengePayload struct {
	Nonce         string `json:"nonce"`         // base64 standard encoding of 32 random bytes
	ServerVersion string `json:"serverVersion"` // e.g. "1.0"
	Timestamp     int64  `json:"timestamp"`
}

// AuthPayload is sent by the client in response to challenge.
type AuthPayload struct {
	PubKey    string `json:"pubKey"`    // base64 standard encoding of 32-byte Ed25519 public key
	Signature string `json:"signature"` // base64 standard encoding of 64-byte Ed25519 signature
	Timestamp int64  `json:"timestamp"` // unix seconds
}

// AuthOKPayload confirms successful authentication.
type AuthOKPayload struct {
	PeerID        string `json:"peerId"`
	ServerVersion string `json:"serverVersion"`
	TurnEnabled   bool   `json:"turnEnabled"`
	PublicDir     bool   `json:"publicDir"`
}

// ErrorPayload reports a structured error to the client.
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// JoinRoomPayload subscribes the authenticated peer to a room rendezvous ID.
type JoinRoomPayload struct {
	RendezvousID string `json:"rendezvousId"` // 64 lowercase hex chars (BLAKE3)
}

// LeaveRoomPayload unsubscribes the peer from a room rendezvous ID.
type LeaveRoomPayload struct {
	RendezvousID string `json:"rendezvousId"`
}

// RoomPeersPayload delivers the room's neighbor list (full or adaptive sample).
type RoomPeersPayload struct {
	RendezvousID string   `json:"rendezvousId"`
	TotalCount   int      `json:"totalCount"`
	Peers        []string `json:"peers"`
	IsFullList   bool     `json:"isFullList"`
}

// PeerPresencePayload notifies room members of peer joins/leaves.
type PeerPresencePayload struct {
	RendezvousID string `json:"rendezvousId"`
	PeerID       string `json:"peerId"`
	TotalCount   int    `json:"totalCount"`
}

// SignalPayload relays WebRTC SDP/ICE messages between two peers.
type SignalPayload struct {
	FromPeerID   string `json:"fromPeerId,omitempty"`   // populated by server
	TargetPeerID string `json:"targetPeerId,omitempty"` // populated by client
	RendezvousID string `json:"rendezvousId,omitempty"` // required for mesh/swarm
	Purpose      string `json:"purpose"`                // "mesh" | "dm" | "swarm"
	Kind         string `json:"kind"`                   // "offer" | "answer" | "ice"
	Data         string `json:"data"`                   // JSON-encoded SDP or ICECandidateInit
}

// PublicRoomCard represents a signed public room listing stored transiently in memory.
type PublicRoomCard struct {
	RoomID           string   `json:"roomId"`
	RendezvousID     string   `json:"rendezvousId"`
	OwnerPubKey      string   `json:"ownerPubKey"` // base64 Ed25519 pubkey
	KeySeedPubKey    string   `json:"keySeedPubKey,omitempty"`   // original creator pubkey used by DerivePublicRoomKey
	PublisherPubKey  string   `json:"publisherPubKey,omitempty"` // moderator pubkey when refreshing for an offline owner
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Tags             []string `json:"tags"`
	RequiresPassword bool     `json:"requiresPassword"`
	OnlineCount      int      `json:"onlineCount,omitempty"` // computed live by server
	UpdatedAt        int64    `json:"updatedAt"`             // unix seconds
	Signature        string   `json:"signature"`             // base64 Ed25519 signature by OwnerPubKey
}

// PublishPublicRoomPayload publishes or refreshes a public room card (heartbeat).
type PublishPublicRoomPayload struct {
	Card         PublicRoomCard `json:"card"`
	ManifestJSON string         `json:"manifestJson,omitempty"` // required for moderator heartbeats
}

// UnpublishPublicRoomPayload removes a public room card owned by the caller.
type UnpublishPublicRoomPayload struct {
	RendezvousID string `json:"rendezvousId"`
}

// ListPublicRoomsPayload requests active public rooms from the directory.
type ListPublicRoomsPayload struct {
	Query  string `json:"query,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// PublicRoomsListPayload returns matching public room cards.
type PublicRoomsListPayload struct {
	Total int              `json:"total"`
	Rooms []PublicRoomCard `json:"rooms"`
}

// ICEServerConfig matches WebRTC ICEServer configuration.
type ICEServerConfig struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// ICEServersPayload delivers STUN/TURN servers and ephemeral credentials.
type ICEServersPayload struct {
	Servers []ICEServerConfig `json:"servers"`
	TTLSec  int               `json:"ttlSec"`
}

// HealthResponse is returned by GET /healthz.
type HealthResponse struct {
	Status      string `json:"status"`
	Version     string `json:"version"`
	OnlinePeers int    `json:"onlinePeers"`
	ActiveRooms int    `json:"activeRooms"`
	PublicRooms int    `json:"publicRooms"`
	TurnEnabled bool   `json:"turnEnabled"`
}

// GenerateNonce returns 32 cryptographically random bytes encoded as base64.
func GenerateNonce() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf[:]), nil
}

// DerivePeerID calculates base58(BLAKE3("ducke-peer-v1:" || raw32ByteEd25519PubKey)[:20]).
func DerivePeerID(pubKey ed25519.PublicKey) string {
	h := blake3.New()
	_, _ = h.Write([]byte(PeerIDDomain))
	_, _ = h.Write(pubKey)
	sum := h.Sum(nil)
	return base58.Encode(sum[:20])
}

// DeriveRendezvousID calculates lowercaseHex(BLAKE3("ducke-rendezvous-v1:" || roomIdUTF8)).
func DeriveRendezvousID(roomID string) string {
	h := blake3.New()
	_, _ = h.Write([]byte(RendezvousIDDomain))
	_, _ = h.Write([]byte(roomID))
	return hex.EncodeToString(h.Sum(nil))
}

// IsValidRendezvousID checks that an ID is exactly 64 lowercase hexadecimal chars.
func IsValidRendezvousID(id string) bool {
	if len(id) != 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// AuthSignPayload returns the canonical bytes signed during WSS challenge-response auth.
func AuthSignPayload(nonceBase64 string, timestampUnix int64) []byte {
	return []byte(AuthSignDomain + "\n" + nonceBase64 + "\n" + strconv.FormatInt(timestampUnix, 10))
}

// VerifyAuthSignature verifies an AuthPayload against the server-issued nonce and current time.
// Returns the derived PeerID on success.
func VerifyAuthSignature(nonceBase64 string, payload AuthPayload, now time.Time) (string, error) {
	pubBytes, err := base64.StdEncoding.DecodeString(payload.PubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return "", errors.New("invalid Ed25519 public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(payload.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return "", errors.New("invalid Ed25519 signature encoding")
	}
	diff := now.Unix() - payload.Timestamp
	if diff < 0 {
		diff = -diff
	}
	if diff > AuthClockSkewSeconds {
		return "", fmt.Errorf("timestamp skew %ds exceeds limit %ds", diff, AuthClockSkewSeconds)
	}
	msg := AuthSignPayload(nonceBase64, payload.Timestamp)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return "", errors.New("Ed25519 signature verification failed")
	}
	return DerivePeerID(ed25519.PublicKey(pubBytes)), nil
}

// PublicRoomCardSignPayload returns the canonical bytes signed by the room owner (or the publishing moderator).
func PublicRoomCardSignPayload(card PublicRoomCard) []byte {
	fields := []string{
		PublicRoomSignDomain,
		card.RoomID,
		card.RendezvousID,
		card.Title,
		card.Description,
		strings.Join(card.Tags, ","),
		strconv.FormatBool(card.RequiresPassword),
		strconv.FormatInt(card.UpdatedAt, 10),
	}
	if card.KeySeedPubKey != "" || card.PublisherPubKey != "" {
		fields = append(fields, card.OwnerPubKey, card.KeySeedPubKey, card.PublisherPubKey)
	}
	return []byte(strings.Join(fields, "\n"))
}

// VerifyPublicRoomCard validates a PublicRoomCard and returns the derived owner PeerID.
// The signature may come from the owner or, when PublisherPubKey is set, from a publishing moderator;
// use VerifyPublicRoomCardWithSigner when the signer identity matters (e.g. on the signaling server).
func VerifyPublicRoomCard(card PublicRoomCard, now time.Time) (string, error) {
	owner, _, err := VerifyPublicRoomCardWithSigner(card, now)
	return owner, err
}

// VerifyPublicRoomCardWithSigner validates structure, rendezvousId derivation and signature.
// Returns the owner PeerID (derived from OwnerPubKey) and the signer PeerID.
func VerifyPublicRoomCardWithSigner(card PublicRoomCard, now time.Time) (string, string, error) {
	if strings.TrimSpace(card.RoomID) == "" || len(card.RoomID) > 128 {
		return "", "", errors.New("invalid roomId")
	}
	if strings.TrimSpace(card.Title) == "" || len([]rune(card.Title)) > 80 {
		return "", "", errors.New("invalid title")
	}
	if len([]rune(card.Description)) > 400 {
		return "", "", errors.New("description too long")
	}
	if len(card.Tags) > 8 {
		return "", "", errors.New("too many tags")
	}
	for _, t := range card.Tags {
		if len([]rune(t)) > 24 || strings.Contains(t, ",") || strings.Contains(t, "\n") {
			return "", "", errors.New("invalid tag")
		}
	}
	expectedRendezvous := DeriveRendezvousID(card.RoomID)
	if card.RendezvousID != expectedRendezvous {
		return "", "", errors.New("rendezvousId does not match roomId")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(card.OwnerPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return "", "", errors.New("invalid ownerPubKey")
	}
	signerBytes := pubBytes
	if card.PublisherPubKey != "" {
		signerBytes, err = base64.StdEncoding.DecodeString(card.PublisherPubKey)
		if err != nil || len(signerBytes) != ed25519.PublicKeySize {
			return "", "", errors.New("invalid publisherPubKey")
		}
	}
	if card.KeySeedPubKey != "" {
		if seed, serr := base64.StdEncoding.DecodeString(card.KeySeedPubKey); serr != nil || len(seed) != ed25519.PublicKeySize {
			return "", "", errors.New("invalid keySeedPubKey")
		}
	}
	sigBytes, err := base64.StdEncoding.DecodeString(card.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return "", "", errors.New("invalid signature")
	}
	diff := now.Unix() - card.UpdatedAt
	if diff < 0 {
		diff = -diff
	}
	if diff > 300 {
		return "", "", errors.New("public room card timestamp too old or in future")
	}
	msg := PublicRoomCardSignPayload(card)
	if !ed25519.Verify(ed25519.PublicKey(signerBytes), msg, sigBytes) {
		return "", "", errors.New("public room card signature verification failed")
	}
	return DerivePeerID(ed25519.PublicKey(pubBytes)), DerivePeerID(ed25519.PublicKey(signerBytes)), nil
}

// GenerateTURNCredentials generates RFC 8489 / coturn / pion-turn compatible ephemeral HMAC-SHA1 credentials.
func GenerateTURNCredentials(secret, peerID string, expiryUnix int64) (username, credential string) {
	username = fmt.Sprintf("%d:%s", expiryUnix, peerID)
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(username))
	credential = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return username, credential
}

// VerifyTURNCredential validates username expiry and HMAC-SHA1 credential.
func VerifyTURNCredential(secret, username, credential string, now time.Time) bool {
	if secret == "" || username == "" || credential == "" {
		return false
	}
	colon := strings.IndexByte(username, ':')
	if colon <= 0 {
		return false
	}
	exp, err := strconv.ParseInt(username[:colon], 10, 64)
	if err != nil || now.Unix() > exp {
		return false
	}
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(username))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(credential))
}
