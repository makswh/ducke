package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"gamevault/pkg/signalproto"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
	"lukechampine.com/blake3"
)

const InvitePrefix = "ducke://room/"

// InvitePayload is encoded inside ducke://room/<base64url> invite links.
type InvitePayload struct {
	Version   int    `json:"v"`
	RoomID    string `json:"roomId"`
	RoomKey   string `json:"roomKey"`   // base64 32-byte key
	KeyEpoch  uint32 `json:"keyEpoch"`
	OwnerPub  string `json:"ownerPub"`  // base64 Ed25519 pubkey
	SignalURL string `json:"signalUrl"`
	Title     string `json:"title,omitempty"`
}

// EncodeInvite produces a ducke://room/<base64url> invite link.
func EncodeInvite(p InvitePayload) (string, error) {
	p.Version = 1
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return InvitePrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeInvite parses a ducke://room/<base64url> invite link.
func DecodeInvite(raw string) (InvitePayload, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, InvitePrefix) {
		return InvitePayload{}, errors.New("неверный формат инвайт-ссылки (ожидается ducke://room/...)")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, InvitePrefix))
	if err != nil {
		return InvitePayload{}, errors.New("ошибка декодирования инвайт-ссылки")
	}
	var p InvitePayload
	if err := json.Unmarshal(b, &p); err != nil {
		return InvitePayload{}, errors.New("повреждённые данные инвайт-ссылки")
	}
	if p.RoomID == "" || p.RoomKey == "" || p.OwnerPub == "" {
		return InvitePayload{}, errors.New("в инвайт-ссылке отсутствуют обязательные поля")
	}
	rk, err := base64.StdEncoding.DecodeString(p.RoomKey)
	if err != nil || len(rk) != 32 {
		return InvitePayload{}, errors.New("некорректный ключ комнаты в инвайте")
	}
	op, err := base64.StdEncoding.DecodeString(p.OwnerPub)
	if err != nil || len(op) != ed25519.PublicKeySize {
		return InvitePayload{}, errors.New("некорректный ключ владельца в инвайте")
	}
	if p.KeyEpoch == 0 {
		p.KeyEpoch = 1
	}
	return p, nil
}

// GenerateRoomKey generates a random 32-byte symmetric key for a room epoch.
func GenerateRoomKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// DerivePublicRoomKey deterministically derives the initial epoch key for a public room.
// When password is empty, any user discovering the signed card can join in one click.
func DerivePublicRoomKey(roomID, ownerPubKey, password string) []byte {
	if password == "" {
		h := blake3.New(32, nil)
		_, _ = h.Write([]byte("ducke-public-room-key-v1:" + roomID + ":" + ownerPubKey))
		return h.Sum(nil)
	}
	saltH := blake3.New(32, nil)
	_, _ = saltH.Write([]byte("ducke-pub-salt:" + roomID + ":" + ownerPubKey))
	salt := saltH.Sum(nil)[:16]
	return argon2.IDKey([]byte(password), salt, 2, 32*1024, 2, 32)
}

// RoomManifest is the signed authoritative state of a community room.
type RoomManifest struct {
	RoomID       string   `json:"roomId"`
	Version      uint64   `json:"version"`
	KeyEpoch     uint32   `json:"keyEpoch"`
	OwnerPubKey  string   `json:"ownerPubKey"`  // base64 Ed25519 pubkey
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Tags         []string `json:"tags"`
	IsPublic     bool     `json:"isPublic"`
	Moderators   []string `json:"moderators"`   // PeerIDs
	BannedPeers  []string `json:"bannedPeers"`  // PeerIDs
	UpdatedAt    int64    `json:"updatedAt"`
	SignerPeerID string   `json:"signerPeerId"` // PeerID of owner or moderator who signed this version
	Signature    string   `json:"signature"`    // base64 Ed25519 signature

	// SignerPubKey lets any peer (or the signaling server) verify the manifest standalone.
	// It is bound to the signature through SignerPeerID = DerivePeerID(SignerPubKey).
	SignerPubKey string `json:"signerPubKey,omitempty"`

	// Ownership delegation (all optional; empty values keep the legacy v1 canonical format).
	InitialOwnerPubKey string                  `json:"initialOwnerPubKey,omitempty"`
	OwnerHistory       []OwnerTransferRecord   `json:"ownerHistory,omitempty"`
	PendingTransfer    *OwnershipTransferOffer `json:"pendingTransfer,omitempty"`
}

// OwnershipTransferOffer is an owner-signed proposal to hand room ownership to another peer.
type OwnershipTransferOffer struct {
	RoomID          string `json:"roomId"`
	FromOwnerPubKey string `json:"fromOwnerPubKey"` // base64 Ed25519 pubkey
	ToPeerID        string `json:"toPeerId"`
	ToOwnerPubKey   string `json:"toOwnerPubKey"` // base64 Ed25519 pubkey
	ManifestVersion uint64 `json:"manifestVersion"`
	CreatedAt       int64  `json:"createdAt"`
	ExpiresAt       int64  `json:"expiresAt"`
	FromSignature   string `json:"fromSignature"`
}

// OwnerTransferRecord is a dual-signed (old owner + new owner) ownership delegation link.
type OwnerTransferRecord struct {
	RoomID          string `json:"roomId"`
	FromOwnerPubKey string `json:"fromOwnerPubKey"`
	ToPeerID        string `json:"toPeerId"`
	ToOwnerPubKey   string `json:"toOwnerPubKey"`
	ManifestVersion uint64 `json:"manifestVersion"`
	CreatedAt       int64  `json:"createdAt"`
	ExpiresAt       int64  `json:"expiresAt"`
	AcceptedAt      int64  `json:"acceptedAt"`
	FromSignature   string `json:"fromSignature"`
	ToSignature     string `json:"toSignature"`
}

// OwnershipTransferTTLSeconds is the validity window of a pending ownership offer (7 days).
const OwnershipTransferTTLSeconds int64 = 7 * 24 * 3600

func offerCanonicalFields(roomID, fromPub, toPeerID, toPub string, ver uint64, created, expires int64) string {
	return strings.Join([]string{
		roomID, fromPub, toPeerID, toPub,
		strconv.FormatUint(ver, 10),
		strconv.FormatInt(created, 10),
		strconv.FormatInt(expires, 10),
	}, "\n")
}

func ownershipOfferCanonicalBytes(o *OwnershipTransferOffer) []byte {
	return []byte("ducke-room-owner-offer-v1\n" +
		offerCanonicalFields(o.RoomID, o.FromOwnerPubKey, o.ToPeerID, o.ToOwnerPubKey, o.ManifestVersion, o.CreatedAt, o.ExpiresAt))
}

func ownershipAcceptCanonicalBytes(r *OwnerTransferRecord) []byte {
	return []byte("ducke-room-owner-accept-v1\n" +
		offerCanonicalFields(r.RoomID, r.FromOwnerPubKey, r.ToPeerID, r.ToOwnerPubKey, r.ManifestVersion, r.CreatedAt, r.ExpiresAt) +
		"\n" + r.FromSignature + "\n" + strconv.FormatInt(r.AcceptedAt, 10))
}

func decodeEd25519Pub(b64 string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

// SignOwnershipOffer creates an owner-signed ownership transfer offer.
func SignOwnershipOffer(owner *Identity, roomID, toPeerID, toOwnerPubKey string, manifestVersion uint64, now, ttlSec int64) (*OwnershipTransferOffer, error) {
	if owner == nil {
		return nil, errors.New("owner identity required")
	}
	toPub, err := decodeEd25519Pub(toOwnerPubKey)
	if err != nil {
		return nil, err
	}
	if signalproto.DerivePeerID(toPub) != toPeerID {
		return nil, errors.New("toPeerId does not match toOwnerPubKey")
	}
	if ttlSec <= 0 {
		ttlSec = OwnershipTransferTTLSeconds
	}
	o := &OwnershipTransferOffer{
		RoomID:          roomID,
		FromOwnerPubKey: base64.StdEncoding.EncodeToString(owner.SignPub),
		ToPeerID:        toPeerID,
		ToOwnerPubKey:   toOwnerPubKey,
		ManifestVersion: manifestVersion,
		CreatedAt:       now,
		ExpiresAt:       now + ttlSec,
	}
	if o.FromOwnerPubKey == o.ToOwnerPubKey {
		return nil, errors.New("cannot transfer ownership to self")
	}
	o.FromSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(owner.SignPriv, ownershipOfferCanonicalBytes(o)))
	return o, nil
}

// VerifyOwnershipOffer validates structure and the old owner's signature of an offer.
func VerifyOwnershipOffer(o *OwnershipTransferOffer, expectedRoomID, expectedFromPub string) error {
	if o == nil {
		return errors.New("nil ownership offer")
	}
	if o.RoomID != expectedRoomID {
		return errors.New("ownership offer roomId mismatch")
	}
	if expectedFromPub != "" && o.FromOwnerPubKey != expectedFromPub {
		return errors.New("ownership offer not issued by current owner")
	}
	fromPub, err := decodeEd25519Pub(o.FromOwnerPubKey)
	if err != nil {
		return err
	}
	toPub, err := decodeEd25519Pub(o.ToOwnerPubKey)
	if err != nil {
		return err
	}
	if o.FromOwnerPubKey == o.ToOwnerPubKey {
		return errors.New("ownership offer to self")
	}
	if signalproto.DerivePeerID(toPub) != o.ToPeerID {
		return errors.New("ownership offer toPeerId mismatch")
	}
	if o.ExpiresAt <= o.CreatedAt {
		return errors.New("ownership offer invalid expiry")
	}
	sig, err := base64.StdEncoding.DecodeString(o.FromSignature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("ownership offer invalid signature encoding")
	}
	if !ed25519.Verify(fromPub, ownershipOfferCanonicalBytes(o), sig) {
		return errors.New("ownership offer signature verification failed")
	}
	return nil
}

// SignOwnershipAccept lets the recipient countersign an offer, producing a dual-signed record.
func SignOwnershipAccept(newOwner *Identity, offer *OwnershipTransferOffer, now int64) (*OwnerTransferRecord, error) {
	if newOwner == nil || offer == nil {
		return nil, errors.New("identity and offer required")
	}
	if newOwner.PeerID != offer.ToPeerID || base64.StdEncoding.EncodeToString(newOwner.SignPub) != offer.ToOwnerPubKey {
		return nil, errors.New("offer is not addressed to this identity")
	}
	if now > offer.ExpiresAt {
		return nil, errors.New("ownership offer expired")
	}
	r := &OwnerTransferRecord{
		RoomID:          offer.RoomID,
		FromOwnerPubKey: offer.FromOwnerPubKey,
		ToPeerID:        offer.ToPeerID,
		ToOwnerPubKey:   offer.ToOwnerPubKey,
		ManifestVersion: offer.ManifestVersion,
		CreatedAt:       offer.CreatedAt,
		ExpiresAt:       offer.ExpiresAt,
		AcceptedAt:      now,
		FromSignature:   offer.FromSignature,
	}
	r.ToSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(newOwner.SignPriv, ownershipAcceptCanonicalBytes(r)))
	return r, nil
}

// VerifyOwnerTransferRecord checks both signatures of a delegation link.
func VerifyOwnerTransferRecord(r *OwnerTransferRecord, expectedRoomID string) error {
	if r == nil {
		return errors.New("nil transfer record")
	}
	if err := VerifyOwnershipOffer(&OwnershipTransferOffer{
		RoomID:          r.RoomID,
		FromOwnerPubKey: r.FromOwnerPubKey,
		ToPeerID:        r.ToPeerID,
		ToOwnerPubKey:   r.ToOwnerPubKey,
		ManifestVersion: r.ManifestVersion,
		CreatedAt:       r.CreatedAt,
		ExpiresAt:       r.ExpiresAt,
		FromSignature:   r.FromSignature,
	}, expectedRoomID, ""); err != nil {
		return err
	}
	if r.AcceptedAt < r.CreatedAt || r.AcceptedAt > r.ExpiresAt {
		return errors.New("transfer record accepted outside validity window")
	}
	toPub, err := decodeEd25519Pub(r.ToOwnerPubKey)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(r.ToSignature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("transfer record invalid acceptance signature encoding")
	}
	if !ed25519.Verify(toPub, ownershipAcceptCanonicalBytes(r), sig) {
		return errors.New("transfer record acceptance signature verification failed")
	}
	return nil
}

// verifyHistoryLinks validates every record and contiguity (prev.To == next.From, increasing versions).
func verifyHistoryLinks(roomID string, history []OwnerTransferRecord) error {
	for i := range history {
		if err := VerifyOwnerTransferRecord(&history[i], roomID); err != nil {
			return err
		}
		if i > 0 {
			if history[i-1].ToOwnerPubKey != history[i].FromOwnerPubKey {
				return errors.New("ownership chain is not contiguous")
			}
			if history[i].ManifestVersion <= history[i-1].ManifestVersion {
				return errors.New("ownership chain versions must increase")
			}
		}
	}
	return nil
}

// VerifyOwnershipChain verifies that history delegates ownership from startOwnerPub to targetOwnerPub.
func VerifyOwnershipChain(startOwnerPub, targetOwnerPub, roomID string, history []OwnerTransferRecord) error {
	if len(history) == 0 {
		if startOwnerPub != targetOwnerPub {
			return errors.New("owner changed without ownership history")
		}
		return nil
	}
	if err := verifyHistoryLinks(roomID, history); err != nil {
		return err
	}
	if startOwnerPub == targetOwnerPub {
		if history[len(history)-1].ToOwnerPubKey != targetOwnerPub {
			return errors.New("ownership chain does not end at current owner")
		}
		return nil
	}
	startIdx := -1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].FromOwnerPubKey == startOwnerPub {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		return errors.New("ownership chain does not start at expected owner")
	}
	if history[len(history)-1].ToOwnerPubKey != targetOwnerPub {
		return errors.New("ownership chain does not end at current owner")
	}
	return nil
}

// EffectiveInitialOwnerPubKey returns the room creator's pubkey (used to derive public room keys).
func (m *RoomManifest) EffectiveInitialOwnerPubKey() string {
	if m.InitialOwnerPubKey != "" {
		return m.InitialOwnerPubKey
	}
	return m.OwnerPubKey
}

func hashJSON(v any) string {
	b, _ := json.Marshal(v)
	h := blake3.New(32, nil)
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// OwnerPeerID derives the owner's PeerID from OwnerPubKey.
func (m *RoomManifest) OwnerPeerID() (string, error) {
	b, err := base64.StdEncoding.DecodeString(m.OwnerPubKey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return "", errors.New("invalid ownerPubKey")
	}
	return signalproto.DerivePeerID(ed25519.PublicKey(b)), nil
}

// IsModerator reports whether peerID is the owner or a listed moderator.
func (m *RoomManifest) IsModerator(peerID string) bool {
	ownerID, err := m.OwnerPeerID()
	if err == nil && peerID == ownerID {
		return true
	}
	return slices.Contains(m.Moderators, peerID)
}

// IsBanned reports whether peerID is in BannedPeers.
func (m *RoomManifest) IsBanned(peerID string) bool {
	return slices.Contains(m.BannedPeers, peerID)
}

func (m *RoomManifest) canonicalBytes() []byte {
	fields := []string{
		"ducke-room-manifest-v1",
		m.RoomID,
		strconv.FormatUint(m.Version, 10),
		strconv.FormatUint(uint64(m.KeyEpoch), 10),
		m.OwnerPubKey,
		m.Title,
		m.Description,
		strings.Join(m.Tags, ","),
		strconv.FormatBool(m.IsPublic),
		strings.Join(m.Moderators, ","),
		strings.Join(m.BannedPeers, ","),
		strconv.FormatInt(m.UpdatedAt, 10),
		m.SignerPeerID,
	}
	if m.InitialOwnerPubKey != "" || len(m.OwnerHistory) > 0 || m.PendingTransfer != nil {
		fields[0] = "ducke-room-manifest-v2"
		pending := ""
		if m.PendingTransfer != nil {
			pending = hashJSON(m.PendingTransfer)
		}
		history := ""
		if len(m.OwnerHistory) > 0 {
			history = hashJSON(m.OwnerHistory)
		}
		fields = append(fields, m.InitialOwnerPubKey, history, pending)
	}
	return []byte(strings.Join(fields, "\n"))
}

// Sign signs the manifest with signer's Ed25519 private key.
func (m *RoomManifest) Sign(id *Identity) {
	m.SignerPeerID = id.PeerID
	m.SignerPubKey = base64.StdEncoding.EncodeToString(id.SignPub)
	sig := ed25519.Sign(id.SignPriv, m.canonicalBytes())
	m.Signature = base64.StdEncoding.EncodeToString(sig)
}

// SignerPublicKey returns the embedded signer public key when present and consistent with SignerPeerID.
func (m *RoomManifest) SignerPublicKey() (ed25519.PublicKey, bool) {
	if m.SignerPubKey == "" {
		return nil, false
	}
	pub, err := decodeEd25519Pub(m.SignerPubKey)
	if err != nil || signalproto.DerivePeerID(pub) != m.SignerPeerID {
		return nil, false
	}
	return pub, true
}

// VerifyStandalone verifies signature, offer and ownership chain without a previous manifest.
// It uses the embedded SignerPubKey, so it works for owner- and moderator-signed manifests.
func (m *RoomManifest) VerifyStandalone() error {
	pub, ok := m.SignerPublicKey()
	if !ok {
		return errors.New("manifest lacks a valid signerPubKey")
	}
	if err := m.verifySignatureAndOwnership(pub); err != nil {
		return err
	}
	ownerID, err := m.OwnerPeerID()
	if err != nil {
		return err
	}
	if m.SignerPeerID != ownerID && !slices.Contains(m.Moderators, m.SignerPeerID) {
		return errors.New("manifest signer is neither owner nor moderator")
	}
	return nil
}

func (m *RoomManifest) verifySignatureAndOwnership(signerPub ed25519.PublicKey) error {
	if _, err := m.OwnerPeerID(); err != nil {
		return err
	}
	if m.RoomID == "" || m.Version == 0 || m.KeyEpoch == 0 {
		return errors.New("invalid room manifest fields")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid manifest signature encoding")
	}
	if len(signerPub) != ed25519.PublicKeySize || signalproto.DerivePeerID(signerPub) != m.SignerPeerID {
		return errors.New("signerPub does not match signerPeerId")
	}
	if !ed25519.Verify(signerPub, m.canonicalBytes(), sigBytes) {
		return errors.New("manifest signature verification failed")
	}
	if m.PendingTransfer != nil {
		if err := VerifyOwnershipOffer(m.PendingTransfer, m.RoomID, m.OwnerPubKey); err != nil {
			return err
		}
	}
	if len(m.OwnerHistory) > 0 {
		if m.EffectiveInitialOwnerPubKey() == m.OwnerPubKey {
			if err := VerifyOwnershipChain(m.OwnerPubKey, m.OwnerPubKey, m.RoomID, m.OwnerHistory); err != nil {
				return err
			}
		} else {
			if m.OwnerHistory[0].FromOwnerPubKey != m.EffectiveInitialOwnerPubKey() {
				return errors.New("ownership history does not start at initial owner")
			}
			if err := VerifyOwnershipChain(m.EffectiveInitialOwnerPubKey(), m.OwnerPubKey, m.RoomID, m.OwnerHistory); err != nil {
				return err
			}
		}
	} else if m.EffectiveInitialOwnerPubKey() != m.OwnerPubKey {
		return errors.New("owner differs from initial owner without ownership history")
	}
	return nil
}

// Verify checks the manifest signature and permission invariants against prev (if present).
func (m *RoomManifest) Verify(prev *RoomManifest, signerPub ed25519.PublicKey) error {
	ownerID, err := m.OwnerPeerID()
	if err != nil {
		return err
	}
	if err := m.verifySignatureAndOwnership(signerPub); err != nil {
		return err
	}
	if prev != nil {
		if m.RoomID != prev.RoomID {
			return errors.New("manifest roomId mismatch")
		}
		if m.EffectiveInitialOwnerPubKey() != prev.EffectiveInitialOwnerPubKey() &&
			!(prev.InitialOwnerPubKey == "" && m.OwnerPubKey == prev.OwnerPubKey) {
			return errors.New("manifest initial owner mismatch")
		}
		if m.Version <= prev.Version {
			return errors.New("stale manifest version")
		}
		if m.KeyEpoch < prev.KeyEpoch {
			return errors.New("keyEpoch cannot decrease")
		}
		ownerChanged := m.OwnerPubKey != prev.OwnerPubKey
		if ownerChanged {
			if len(m.OwnerHistory) <= len(prev.OwnerHistory) {
				return errors.New("owner changed without new ownership record")
			}
			if err := VerifyOwnershipChain(prev.OwnerPubKey, m.OwnerPubKey, m.RoomID, m.OwnerHistory); err != nil {
				return err
			}
			if m.SignerPeerID != ownerID {
				return errors.New("ownership transfer must be signed by the new owner")
			}
		} else if m.SignerPeerID != ownerID {
			if !prev.IsModerator(m.SignerPeerID) {
				return errors.New("unauthorized manifest signer")
			}
			// Moderators cannot change title/description/tags/isPublic/moderators/ownership, nor ban owner/moderators.
			if m.Title != prev.Title || m.Description != prev.Description || m.IsPublic != prev.IsPublic ||
				!slices.Equal(m.Tags, prev.Tags) || !slices.Equal(m.Moderators, prev.Moderators) {
				return errors.New("moderator cannot alter room metadata or moderators")
			}
			if len(m.OwnerHistory) != len(prev.OwnerHistory) || m.InitialOwnerPubKey != prev.InitialOwnerPubKey {
				return errors.New("moderator cannot alter ownership history")
			}
			if hashJSON(m.PendingTransfer) != hashJSON(prev.PendingTransfer) {
				return errors.New("moderator cannot alter pending ownership transfer")
			}
			for _, bp := range m.BannedPeers {
				if bp == ownerID || prev.IsModerator(bp) {
					return errors.New("moderator cannot ban owner or another moderator")
				}
			}
		}
	} else if m.SignerPeerID != ownerID {
		return errors.New("initial manifest must be signed by owner")
	}
	return nil
}

// RoomEnvelope is an E2EE + Ed25519-signed message transmitted in a room.
type RoomEnvelope struct {
	RoomID       string `json:"roomId"`
	KeyEpoch     uint32 `json:"keyEpoch"`
	MsgID        string `json:"msgId"`
	LamportClock uint64 `json:"lamport"`
	Timestamp    int64  `json:"ts"`
	SenderPeerID string `json:"senderPeerId"`
	SenderPubKey string `json:"senderPubKey"` // base64 Ed25519 pubkey
	Nonce        string `json:"nonce"`        // base64 24-byte XChaCha20-Poly1305 nonce
	Ciphertext   string `json:"ciphertext"`
	Signature    string `json:"signature"`
	TTLHops      int    `json:"ttlHops,omitempty"`
}

func deriveRoomMsgKey(roomKey []byte, roomID string, epoch uint32) ([]byte, error) {
	info := fmt.Sprintf("ducke-room-msg-v1:%d", epoch)
	r := hkdf.New(sha256.New, roomKey, []byte(roomID), []byte(info))
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

func roomEnvSignDigest(env *RoomEnvelope) []byte {
	h := blake3.New(32, nil)
	_, _ = h.Write([]byte("ducke-room-env-v1|"))
	_, _ = h.Write([]byte(env.RoomID + "|"))
	_, _ = h.Write([]byte(strconv.FormatUint(uint64(env.KeyEpoch), 10) + "|"))
	_, _ = h.Write([]byte(env.MsgID + "|"))
	_, _ = h.Write([]byte(strconv.FormatUint(env.LamportClock, 10) + "|"))
	_, _ = h.Write([]byte(strconv.FormatInt(env.Timestamp, 10) + "|"))
	_, _ = h.Write([]byte(env.SenderPeerID + "|"))
	_, _ = h.Write([]byte(env.Nonce + "|"))
	_, _ = h.Write([]byte(env.Ciphertext))
	return h.Sum(nil)
}

func roomEnvAAD(roomID string, epoch uint32, msgID, senderID string) []byte {
	return []byte(fmt.Sprintf("%s|%d|%s|%s", roomID, epoch, msgID, senderID))
}

// EncryptRoomPayload encrypts and signs plaintext for a room epoch.
func EncryptRoomPayload(id *Identity, roomKey []byte, roomID string, epoch uint32, msgID string, lamport uint64, ts int64, plaintext []byte) (*RoomEnvelope, error) {
	key, err := deriveRoomMsgKey(roomKey, roomID, epoch)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := roomEnvAAD(roomID, epoch, msgID, id.PeerID)
	ct := aead.Seal(nil, nonce, plaintext, aad)
	env := &RoomEnvelope{
		RoomID:       roomID,
		KeyEpoch:     epoch,
		MsgID:        msgID,
		LamportClock: lamport,
		Timestamp:    ts,
		SenderPeerID: id.PeerID,
		SenderPubKey: base64.StdEncoding.EncodeToString(id.SignPub),
		Nonce:        base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:   base64.StdEncoding.EncodeToString(ct),
		TTLHops:      6,
	}
	sig := ed25519.Sign(id.SignPriv, roomEnvSignDigest(env))
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	return env, nil
}

// VerifyAndDecryptRoomPayload verifies sender Ed25519 signature and decrypts ciphertext.
func VerifyAndDecryptRoomPayload(roomKey []byte, env *RoomEnvelope) ([]byte, error) {
	pubBytes, err := base64.StdEncoding.DecodeString(env.SenderPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return nil, errors.New("invalid senderPubKey")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubBytes)) != env.SenderPeerID {
		return nil, errors.New("senderPeerId does not match senderPubKey")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return nil, errors.New("invalid signature")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), roomEnvSignDigest(env), sigBytes) {
		return nil, errors.New("room envelope signature verification failed")
	}
	key, err := deriveRoomMsgKey(roomKey, env.RoomID, env.KeyEpoch)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != aead.NonceSize() {
		return nil, errors.New("invalid nonce")
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, errors.New("invalid ciphertext")
	}
	aad := roomEnvAAD(env.RoomID, env.KeyEpoch, env.MsgID, env.SenderPeerID)
	plain, err := aead.Open(nil, nonce, ct, aad)
	if err != nil {
		return nil, errors.New("room envelope decryption failed")
	}
	return plain, nil
}

// PairwiseEnvelope is used for E2EE direct messages and room key-rotation packets.
type PairwiseEnvelope struct {
	MsgID        string `json:"msgId"`
	SenderPeerID string `json:"senderPeerId"`
	TargetPeerID string `json:"targetPeerId"`
	SenderSign   string `json:"senderSign"` // base64 Ed25519 pubkey
	SenderBox    string `json:"senderBox"`  // base64 X25519 pubkey
	Salt         string `json:"salt"`       // base64 32-byte per-message salt
	Nonce        string `json:"nonce"`      // base64 24-byte nonce
	Timestamp    int64  `json:"ts"`
	Ciphertext   string `json:"ciphertext"`
	Signature    string `json:"signature"`
}

func pairwiseDigest(env *PairwiseEnvelope) []byte {
	h := blake3.New(32, nil)
	_, _ = h.Write([]byte("ducke-dm-v1|"))
	_, _ = h.Write([]byte(env.MsgID + "|"))
	_, _ = h.Write([]byte(env.SenderPeerID + "|"))
	_, _ = h.Write([]byte(env.TargetPeerID + "|"))
	_, _ = h.Write([]byte(env.Salt + "|"))
	_, _ = h.Write([]byte(env.Nonce + "|"))
	_, _ = h.Write([]byte(strconv.FormatInt(env.Timestamp, 10) + "|"))
	_, _ = h.Write([]byte(env.Ciphertext))
	return h.Sum(nil)
}

func derivePairwiseKey(myBoxPriv, peerBoxPub [32]byte, salt []byte) ([]byte, error) {
	shared, err := curve25519.X25519(myBoxPriv[:], peerBoxPub[:])
	if err != nil {
		return nil, err
	}
	r := hkdf.New(sha256.New, shared, salt, []byte("ducke-dm-v1"))
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

// EncryptPairwise encrypts and signs a message strictly for targetPeerID.
func EncryptPairwise(id *Identity, targetPeerID string, targetBoxPub [32]byte, msgID string, ts int64, plaintext []byte) (*PairwiseEnvelope, error) {
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := derivePairwiseKey(id.BoxPriv, targetBoxPub, salt)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := []byte(msgID + "|" + id.PeerID + "|" + targetPeerID)
	ct := aead.Seal(nil, nonce, plaintext, aad)
	env := &PairwiseEnvelope{
		MsgID:        msgID,
		SenderPeerID: id.PeerID,
		TargetPeerID: targetPeerID,
		SenderSign:   base64.StdEncoding.EncodeToString(id.SignPub),
		SenderBox:    base64.StdEncoding.EncodeToString(id.BoxPub[:]),
		Salt:         base64.StdEncoding.EncodeToString(salt),
		Nonce:        base64.StdEncoding.EncodeToString(nonce),
		Timestamp:    ts,
		Ciphertext:   base64.StdEncoding.EncodeToString(ct),
	}
	sig := ed25519.Sign(id.SignPriv, pairwiseDigest(env))
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	return env, nil
}

// DecryptPairwise verifies the sender signature and decrypts a pairwise envelope.
func DecryptPairwise(id *Identity, env *PairwiseEnvelope) ([]byte, error) {
	if env.TargetPeerID != id.PeerID {
		return nil, errors.New("pairwise envelope not addressed to us")
	}
	signBytes, err := base64.StdEncoding.DecodeString(env.SenderSign)
	if err != nil || len(signBytes) != ed25519.PublicKeySize {
		return nil, errors.New("invalid senderSign")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(signBytes)) != env.SenderPeerID {
		return nil, errors.New("senderPeerId mismatch")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return nil, errors.New("invalid signature")
	}
	if !ed25519.Verify(ed25519.PublicKey(signBytes), pairwiseDigest(env), sigBytes) {
		return nil, errors.New("pairwise signature verification failed")
	}
	boxBytes, err := base64.StdEncoding.DecodeString(env.SenderBox)
	if err != nil || len(boxBytes) != 32 {
		return nil, errors.New("invalid senderBox")
	}
	var senderBox [32]byte
	copy(senderBox[:], boxBytes)
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) != 32 {
		return nil, errors.New("invalid salt")
	}
	key, err := derivePairwiseKey(id.BoxPriv, senderBox, salt)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != aead.NonceSize() {
		return nil, errors.New("invalid nonce")
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, errors.New("invalid ciphertext")
	}
	aad := []byte(env.MsgID + "|" + env.SenderPeerID + "|" + env.TargetPeerID)
	plain, err := aead.Open(nil, nonce, ct, aad)
	if err != nil {
		return nil, errors.New("pairwise decryption failed")
	}
	return plain, nil
}

func deriveChunkKey(roomKey []byte, manifestHash string, pieceIndex uint32) ([]byte, error) {
	info := fmt.Sprintf("ducke-chunk-v1:%d", pieceIndex)
	r := hkdf.New(sha256.New, roomKey, []byte(manifestHash), []byte(info))
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

// EncryptFileChunk encrypts a shared-folder piece using the room key, manifest hash, and piece index.
// Output format: 24-byte random nonce || ciphertext+tag.
func EncryptFileChunk(roomKey []byte, manifestHash string, pieceIndex uint32, plaintext []byte) ([]byte, error) {
	key, err := deriveChunkKey(roomKey, manifestHash, pieceIndex)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := []byte(fmt.Sprintf("%s|%d", manifestHash, pieceIndex))
	out := make([]byte, 0, len(nonce)+len(plaintext)+aead.Overhead())
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, aad)
	return out, nil
}

// DecryptFileChunk decrypts a shared-folder piece produced by EncryptFileChunk.
func DecryptFileChunk(roomKey []byte, manifestHash string, pieceIndex uint32, sealed []byte) ([]byte, error) {
	key, err := deriveChunkKey(roomKey, manifestHash, pieceIndex)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(sealed) < ns+aead.Overhead() {
		return nil, errors.New("chunk ciphertext too short")
	}
	aad := []byte(fmt.Sprintf("%s|%d", manifestHash, pieceIndex))
	return aead.Open(nil, sealed[:ns], sealed[ns:], aad)
}

// DecryptFileChunkInPlace decrypts a shared-folder piece directly into sealed's backing buffer
// to avoid allocating a second multi-megabyte slice per piece.
func DecryptFileChunkInPlace(roomKey []byte, manifestHash string, pieceIndex uint32, sealed []byte) ([]byte, error) {
	key, err := deriveChunkKey(roomKey, manifestHash, pieceIndex)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(sealed) < ns+aead.Overhead() {
		return nil, errors.New("chunk ciphertext too short")
	}
	aad := []byte(fmt.Sprintf("%s|%d", manifestHash, pieceIndex))
	return aead.Open(sealed[ns:ns], sealed[:ns], sealed[ns:], aad)
}
