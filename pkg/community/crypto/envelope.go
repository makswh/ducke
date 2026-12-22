package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	return []byte(strings.Join([]string{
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
	}, "\n"))
}

// Sign signs the manifest with signer's Ed25519 private key.
func (m *RoomManifest) Sign(id *Identity) {
	m.SignerPeerID = id.PeerID
	sig := ed25519.Sign(id.SignPriv, m.canonicalBytes())
	m.Signature = base64.StdEncoding.EncodeToString(sig)
}

// Verify checks the manifest signature and permission invariants against prev (if present).
func (m *RoomManifest) Verify(prev *RoomManifest, signerPub ed25519.PublicKey) error {
	ownerID, err := m.OwnerPeerID()
	if err != nil {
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
	if prev != nil {
		if m.RoomID != prev.RoomID || m.OwnerPubKey != prev.OwnerPubKey {
			return errors.New("manifest roomId or owner mismatch")
		}
		if m.Version <= prev.Version {
			return errors.New("stale manifest version")
		}
		if m.KeyEpoch < prev.KeyEpoch {
			return errors.New("keyEpoch cannot decrease")
		}
		if m.SignerPeerID != ownerID {
			if !prev.IsModerator(m.SignerPeerID) {
				return errors.New("unauthorized manifest signer")
			}
			// Moderators cannot change title/description/tags/isPublic/moderators, nor ban owner/moderators.
			if m.Title != prev.Title || m.Description != prev.Description || m.IsPublic != prev.IsPublic ||
				!slices.Equal(m.Tags, prev.Tags) || !slices.Equal(m.Moderators, prev.Moderators) {
				return errors.New("moderator cannot alter room metadata or moderators")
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
