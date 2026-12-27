package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gamevault/pkg/signalproto"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
)

const (
	identityFileName = "community_identity.json"
	boxBindDomain    = "ducke-box-bind-v1:"
	backupFormatV1   = 1
)

// Identity holds the local user's long-term Ed25519 signing and X25519 key-agreement keys.
type Identity struct {
	PeerID        string             `json:"peerId"`
	SignPriv      ed25519.PrivateKey `json:"-"`
	SignPub       ed25519.PublicKey  `json:"-"`
	BoxPriv       [32]byte           `json:"-"`
	BoxPub        [32]byte           `json:"-"`
	BoxBindingSig []byte             `json:"-"`
}

type storedIdentity struct {
	Version       int    `json:"version"`
	PeerID        string `json:"peerId"`
	SignPriv      string `json:"signPriv"`
	SignPub       string `json:"signPub"`
	BoxPriv       string `json:"boxPriv"`
	BoxPub        string `json:"boxPub"`
	BoxBindingSig string `json:"boxBindingSig"`
}

// PublicBundle is exchanged over WebRTC ctrl channels and verified cryptographically.
type PublicBundle struct {
	PeerID        string `json:"peerId"`
	SignPub       string `json:"signPub"`       // base64 Ed25519 pubkey
	BoxPub        string `json:"boxPub"`        // base64 X25519 pubkey
	BoxBindingSig string `json:"boxBindingSig"` // base64 Ed25519 signature over boxBindDomain || BoxPub
	Nickname      string `json:"nickname"`
	AvatarHash    string `json:"avatarHash,omitempty"`
}

// GenerateIdentity creates a fresh Ed25519 + bound X25519 identity.
func GenerateIdentity() (*Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519: %w", err)
	}
	var boxPriv, boxPub [32]byte
	if _, err := rand.Read(boxPriv[:]); err != nil {
		return nil, fmt.Errorf("generate x25519: %w", err)
	}
	// Clamp X25519 scalar per RFC 7748
	boxPriv[0] &= 248
	boxPriv[31] &= 127
	boxPriv[31] |= 64
	curve25519.ScalarBaseMult(&boxPub, &boxPriv)

	bindMsg := append([]byte(boxBindDomain), boxPub[:]...)
	bindSig := ed25519.Sign(priv, bindMsg)

	return &Identity{
		PeerID:        signalproto.DerivePeerID(pub),
		SignPriv:      priv,
		SignPub:       pub,
		BoxPriv:       boxPriv,
		BoxPub:        boxPub,
		BoxBindingSig: bindSig,
	}, nil
}

// ToPublicBundle returns the shareable public bundle for handshakes.
func (id *Identity) ToPublicBundle(nickname, avatarHash string) PublicBundle {
	return PublicBundle{
		PeerID:        id.PeerID,
		SignPub:       base64.StdEncoding.EncodeToString(id.SignPub),
		BoxPub:        base64.StdEncoding.EncodeToString(id.BoxPub[:]),
		BoxBindingSig: base64.StdEncoding.EncodeToString(id.BoxBindingSig),
		Nickname:      nickname,
		AvatarHash:    avatarHash,
	}
}

// Verify validates a PublicBundle's PeerID derivation and X25519 binding signature.
func (b PublicBundle) Verify() (signPub ed25519.PublicKey, boxPub [32]byte, err error) {
	signBytes, err := base64.StdEncoding.DecodeString(b.SignPub)
	if err != nil || len(signBytes) != ed25519.PublicKeySize {
		return nil, boxPub, errors.New("invalid signPub in bundle")
	}
	boxBytes, err := base64.StdEncoding.DecodeString(b.BoxPub)
	if err != nil || len(boxBytes) != 32 {
		return nil, boxPub, errors.New("invalid boxPub in bundle")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(b.BoxBindingSig)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return nil, boxPub, errors.New("invalid boxBindingSig in bundle")
	}
	derived := signalproto.DerivePeerID(ed25519.PublicKey(signBytes))
	if b.PeerID != derived {
		return nil, boxPub, errors.New("bundle peerId does not match signPub")
	}
	bindMsg := append([]byte(boxBindDomain), boxBytes...)
	if !ed25519.Verify(ed25519.PublicKey(signBytes), bindMsg, sigBytes) {
		return nil, boxPub, errors.New("bundle boxBindingSig verification failed")
	}
	copy(boxPub[:], boxBytes)
	return ed25519.PublicKey(signBytes), boxPub, nil
}

// IdentityFilePath returns the identity storage path within appDataDir.
func IdentityFilePath(appDataDir string) string {
	return filepath.Join(appDataDir, identityFileName)
}

// LoadOrCreateIdentity loads an existing identity from disk or creates and saves a new one.
func LoadOrCreateIdentity(appDataDir string) (*Identity, error) {
	path := IdentityFilePath(appDataDir)
	data, err := os.ReadFile(path)
	if err == nil {
		id, decErr := decodeStoredIdentity(data)
		if decErr == nil {
			return id, nil
		}
		return nil, fmt.Errorf("corrupted community identity file: %w", decErr)
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read identity file: %w", err)
	}
	id, err := GenerateIdentity()
	if err != nil {
		return nil, err
	}
	if err := SaveIdentity(appDataDir, id); err != nil {
		return nil, err
	}
	return id, nil
}

// SaveIdentity persists an identity atomically with 0600 permissions.
func SaveIdentity(appDataDir string, id *Identity) error {
	if err := os.MkdirAll(appDataDir, 0755); err != nil {
		return err
	}
	b, err := encodeStoredIdentity(id)
	if err != nil {
		return err
	}
	path := IdentityFilePath(appDataDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func encodeStoredIdentity(id *Identity) ([]byte, error) {
	s := storedIdentity{
		Version:       1,
		PeerID:        id.PeerID,
		SignPriv:      base64.StdEncoding.EncodeToString(id.SignPriv),
		SignPub:       base64.StdEncoding.EncodeToString(id.SignPub),
		BoxPriv:       base64.StdEncoding.EncodeToString(id.BoxPriv[:]),
		BoxPub:        base64.StdEncoding.EncodeToString(id.BoxPub[:]),
		BoxBindingSig: base64.StdEncoding.EncodeToString(id.BoxBindingSig),
	}
	return json.MarshalIndent(s, "", "  ")
}

func decodeStoredIdentity(data []byte) (*Identity, error) {
	var s storedIdentity
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	signPriv, err := base64.StdEncoding.DecodeString(s.SignPriv)
	if err != nil || len(signPriv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid signPriv")
	}
	signPub, err := base64.StdEncoding.DecodeString(s.SignPub)
	if err != nil || len(signPub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid signPub")
	}
	boxPrivB, err := base64.StdEncoding.DecodeString(s.BoxPriv)
	if err != nil || len(boxPrivB) != 32 {
		return nil, errors.New("invalid boxPriv")
	}
	boxPubB, err := base64.StdEncoding.DecodeString(s.BoxPub)
	if err != nil || len(boxPubB) != 32 {
		return nil, errors.New("invalid boxPub")
	}
	bindSig, err := base64.StdEncoding.DecodeString(s.BoxBindingSig)
	if err != nil || len(bindSig) != ed25519.SignatureSize {
		return nil, errors.New("invalid boxBindingSig")
	}
	var boxPriv, boxPub [32]byte
	copy(boxPriv[:], boxPrivB)
	copy(boxPub[:], boxPubB)
	derived := signalproto.DerivePeerID(ed25519.PublicKey(signPub))
	if s.PeerID != derived {
		return nil, errors.New("peerId mismatch in stored identity")
	}
	return &Identity{
		PeerID:        derived,
		SignPriv:      ed25519.PrivateKey(signPriv),
		SignPub:       ed25519.PublicKey(signPub),
		BoxPriv:       boxPriv,
		BoxPub:        boxPub,
		BoxBindingSig: bindSig,
	}, nil
}

type encryptedBackupEnvelope struct {
	Version    int    `json:"v"`
	KDF        string `json:"kdf"`
	Time       uint32 `json:"t"`
	MemoryKiB  uint32 `json:"m"`
	Threads    uint8  `json:"p"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

const backupFormatV2 = 2

type profileBackupPayload struct {
	Identity json.RawMessage
	Profile  json.RawMessage
}

// ExportEncryptedBackup encrypts an Identity into a portable .ducke-key envelope using Argon2id + XChaCha20-Poly1305.
func ExportEncryptedBackup(id *Identity, passphrase string) ([]byte, error) {
	return ExportProfile(id, passphrase, nil)
}

func ExportProfile(id *Identity, passphrase string, extra json.RawMessage) ([]byte, error) {
	if len(passphrase) < 6 {
		return nil, errors.New("пароль должен быть не короче 6 символов")
	}
	plain, err := encodeStoredIdentity(id)
	version := backupFormatV1
	if len(extra) > 0 && err == nil {
		version = backupFormatV2
		plain, err = json.Marshal(profileBackupPayload{Identity: plain, Profile: extra})
	}
	if err != nil {
		return nil, err
	}
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return nil, err
	}
	const (
		argonTime    uint32 = 3
		argonMemKiB  uint32 = 64 * 1024
		argonThreads uint8  = 4
	)
	key := argon2.IDKey([]byte(passphrase), salt[:], argonTime, argonMemKiB, argonThreads, chacha20poly1305.KeySize)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := aead.Seal(nil, nonce, plain, []byte(fmt.Sprintf("ducke-key-backup-v%d", version)))
	env := encryptedBackupEnvelope{
		Version:    version,
		KDF:        "argon2id",
		Time:       argonTime,
		MemoryKiB:  argonMemKiB,
		Threads:    argonThreads,
		Salt:       base64.StdEncoding.EncodeToString(salt[:]),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
	}
	return json.MarshalIndent(env, "", "  ")
}

// ImportEncryptedBackup decrypts a .ducke-key envelope back into an Identity.
func ImportEncryptedBackup(data []byte, passphrase string) (*Identity, error) {
	return ImportProfile(data, passphrase, nil)
}
func ImportProfile(data []byte, passphrase string, extra *json.RawMessage) (*Identity, error) {
	var env encryptedBackupEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, errors.New("некорректный формат файла ключа")
	}
	if (env.Version != backupFormatV1 && env.Version != backupFormatV2) || env.KDF != "argon2id" {
		return nil, errors.New("неподдерживаемая версия файла ключа")
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) != 16 {
		return nil, errors.New("некорректная соль в файле ключа")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != chacha20poly1305.NonceSizeX {
		return nil, errors.New("некорректный nonce в файле ключа")
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, errors.New("некорректный шифротекст")
	}
	if env.Time == 0 || env.Time > 10 || env.MemoryKiB < 8*1024 || env.MemoryKiB > 512*1024 || env.Threads == 0 || env.Threads > 16 {
		return nil, errors.New("недопустимые параметры KDF в файле ключа")
	}
	key := argon2.IDKey([]byte(passphrase), salt, env.Time, env.MemoryKiB, env.Threads, chacha20poly1305.KeySize)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce, ct, []byte(fmt.Sprintf("ducke-key-backup-v%d", env.Version)))
	if err != nil {
		return nil, errors.New("неверный пароль или повреждённый файл ключа")
	}
	if env.Version == backupFormatV2 {
		var payload profileBackupPayload
		if err = json.Unmarshal(plain, &payload); err != nil {
			return nil, err
		}
		plain = payload.Identity
		if extra != nil {
			*extra = payload.Profile
		}
	}
	id, err := decodeStoredIdentity(plain)
	if err != nil {
		return nil, err
	}
	if _, _, err = id.ToPublicBundle("", "").Verify(); err != nil {
		return nil, err
	}
	return id, nil
}
