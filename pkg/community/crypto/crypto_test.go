package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"
)

func TestIdentityPersistenceAndBackup(t *testing.T) {
	dir := t.TempDir()
	id1, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id1.PeerID != id2.PeerID {
		t.Fatalf("expected same peerId after reload: %s != %s", id1.PeerID, id2.PeerID)
	}

	bundle := id1.ToPublicBundle("Alice", "abc")
	if _, _, err := bundle.Verify(); err != nil {
		t.Fatalf("bundle verify failed: %v", err)
	}

	backup, err := ExportEncryptedBackup(id1, "strong-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ImportEncryptedBackup(backup, "strong-pass-123")
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}
	if restored.PeerID != id1.PeerID || restored.BoxPub != id1.BoxPub {
		t.Fatal("restored identity mismatch")
	}
	if _, err := ImportEncryptedBackup(backup, "wrong-pass-123"); err == nil {
		t.Fatal("expected wrong passphrase error")
	}
}

func TestRoomEnvelopeAndKeyRotation(t *testing.T) {
	owner, _ := GenerateIdentity()
	mod, _ := GenerateIdentity()
	member, _ := GenerateIdentity()

	roomKey1, _ := GenerateRoomKey()
	roomKey2, _ := GenerateRoomKey()

	// Room envelope encrypt/decrypt
	env, err := EncryptRoomPayload(owner, roomKey1, "room-1", 1, "msg-1", 1, time.Now().Unix(), []byte("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := VerifyAndDecryptRoomPayload(roomKey1, env)
	if err != nil || string(plain) != "hello world" {
		t.Fatalf("decrypt failed: %v %q", err, plain)
	}

	// After key rotation to epoch 2, old key cannot decrypt epoch 2 message
	env2, err := EncryptRoomPayload(owner, roomKey2, "room-1", 2, "msg-2", 2, time.Now().Unix(), []byte("secret after ban"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAndDecryptRoomPayload(roomKey1, env2); err == nil {
		t.Fatal("banned peer with old roomKey1 must not decrypt epoch 2 message")
	}
	plain2, err := VerifyAndDecryptRoomPayload(roomKey2, env2)
	if err != nil || string(plain2) != "secret after ban" {
		t.Fatalf("epoch 2 decrypt failed: %v", err)
	}

	// Manifest verification: owner creates v1 with mod
	m1 := &RoomManifest{
		RoomID:      "room-1",
		Version:     1,
		KeyEpoch:    1,
		OwnerPubKey: base64.StdEncoding.EncodeToString(owner.SignPub),
		Title:       "Room",
		Description: "Desc",
		Tags:        []string{"coop"},
		Moderators:  []string{mod.PeerID},
		BannedPeers: []string{},
		UpdatedAt:   time.Now().Unix(),
	}
	m1.Sign(owner)
	if err := m1.Verify(nil, owner.SignPub); err != nil {
		t.Fatalf("m1 verify failed: %v", err)
	}

	// Moderator can ban regular member
	m2 := *m1
	m2.Version = 2
	m2.KeyEpoch = 2
	m2.BannedPeers = []string{member.PeerID}
	m2.Sign(mod)
	if err := m2.Verify(m1, mod.SignPub); err != nil {
		t.Fatalf("moderator ban should succeed: %v", err)
	}

	// Moderator cannot ban owner
	mBad := *m1
	mBad.Version = 2
	mBad.BannedPeers = []string{owner.PeerID}
	mBad.Sign(mod)
	if err := mBad.Verify(m1, mod.SignPub); err == nil {
		t.Fatal("moderator must not ban owner")
	}

	// Regular member cannot sign manifest updates
	mMember := *m1
	mMember.Version = 2
	mMember.Title = "Hijacked"
	mMember.Sign(member)
	if err := mMember.Verify(m1, member.SignPub); err == nil {
		t.Fatal("member must not modify manifest")
	}
}

func TestPairwiseAndChunkEncryption(t *testing.T) {
	a, _ := GenerateIdentity()
	b, _ := GenerateIdentity()
	c, _ := GenerateIdentity()

	dmEnv, err := EncryptPairwise(a, b.PeerID, b.BoxPub, "dm-1", time.Now().Unix(), []byte("private note"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := DecryptPairwise(b, dmEnv)
	if err != nil || string(plain) != "private note" {
		t.Fatalf("DM decrypt failed: %v", err)
	}
	if _, err := DecryptPairwise(c, dmEnv); err == nil {
		t.Fatal("third party must not decrypt DM")
	}

	roomKey, _ := GenerateRoomKey()
	data := bytes.Repeat([]byte("DUCK"), 1024)
	sealed, err := EncryptFileChunk(roomKey, "manifest-abc", 3, data)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := DecryptFileChunk(roomKey, "manifest-abc", 3, sealed)
	if err != nil || !bytes.Equal(opened, data) {
		t.Fatalf("chunk decrypt mismatch: %v", err)
	}
	if _, err := DecryptFileChunk(roomKey, "manifest-abc", 4, sealed); err == nil {
		t.Fatal("wrong piece index must fail chunk authentication")
	}

	// Verify zero-allocation in-place decryption matches DecryptFileChunk and rejects tampered ciphertext.
	sealedInPlace := append([]byte(nil), sealed...)
	openedInPlace, err := DecryptFileChunkInPlace(roomKey, "manifest-abc", 3, sealedInPlace)
	if err != nil || !bytes.Equal(openedInPlace, data) || !bytes.Equal(openedInPlace, opened) {
		t.Fatalf("in-place chunk decrypt mismatch: err=%v len=%d", err, len(openedInPlace))
	}
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := DecryptFileChunkInPlace(roomKey, "manifest-abc", 3, tampered); err == nil {
		t.Fatal("tampered ciphertext must fail in-place chunk authentication")
	}
}

func TestInviteRoundTrip(t *testing.T) {
	owner, _ := GenerateIdentity()
	rk, _ := GenerateRoomKey()
	raw, err := EncodeInvite(InvitePayload{
		RoomID:    "room-xyz",
		RoomKey:   base64.StdEncoding.EncodeToString(rk),
		KeyEpoch:  1,
		OwnerPub:  base64.StdEncoding.EncodeToString(owner.SignPub),
		SignalURL: "wss://signal.example.com/ws",
		Title:     "Test",
	})
	if err != nil {
		t.Fatal(err)
	}
	dec, err := DecodeInvite(raw)
	if err != nil {
		t.Fatal(err)
	}
	if dec.RoomID != "room-xyz" || dec.SignalURL != "wss://signal.example.com/ws" {
		t.Fatalf("unexpected decoded invite: %+v", dec)
	}
}

func TestPublicRoomKeyDerivation(t *testing.T) {
	k1 := DerivePublicRoomKey("room-pub", "ownerPubA", "")
	k2 := DerivePublicRoomKey("room-pub", "ownerPubA", "")
	kOther := DerivePublicRoomKey("room-pub-2", "ownerPubA", "")
	if len(k1) != 32 || !bytes.Equal(k1, k2) {
		t.Fatal("open public room key must be deterministic 32 bytes")
	}
	if bytes.Equal(k1, kOther) {
		t.Fatal("different room IDs must derive different keys")
	}

	p1 := DerivePublicRoomKey("room-pub", "ownerPubA", "secret123")
	p2 := DerivePublicRoomKey("room-pub", "ownerPubA", "secret123")
	pWrong := DerivePublicRoomKey("room-pub", "ownerPubA", "wrongpass")
	if !bytes.Equal(p1, p2) {
		t.Fatal("matching passwords must derive identical keys")
	}
	if bytes.Equal(p1, pWrong) || bytes.Equal(p1, k1) {
		t.Fatal("wrong password or empty password must derive distinct key")
	}
}

func TestTamperResistance(t *testing.T) {
	a, _ := GenerateIdentity()
	b, _ := GenerateIdentity()
	rk, _ := GenerateRoomKey()

	env, _ := EncryptRoomPayload(a, rk, "r1", 1, "m1", 1, time.Now().Unix(), []byte("payload"))
	tampered := *env
	tampered.RoomID = "r2"
	if _, err := VerifyAndDecryptRoomPayload(rk, &tampered); err == nil {
		t.Fatal("expected tampered RoomID to fail verification")
	}
	tamperedCT := *env
	ctBytes := []byte(tamperedCT.Ciphertext)
	if ctBytes[0] == 'A' {
		ctBytes[0] = 'B'
	} else {
		ctBytes[0] = 'A'
	}
	tamperedCT.Ciphertext = string(ctBytes)
	if _, err := VerifyAndDecryptRoomPayload(rk, &tamperedCT); err == nil {
		t.Fatal("expected tampered Ciphertext to fail verification")
	}

	dm, _ := EncryptPairwise(a, b.PeerID, b.BoxPub, "dm1", time.Now().Unix(), []byte("secret"))
	dmBad := *dm
	dmBad.Timestamp++
	if _, err := DecryptPairwise(b, &dmBad); err == nil {
		t.Fatal("expected tampered DM timestamp to fail signature check")
	}

	sealed, _ := EncryptFileChunk(rk, "mh", 0, []byte("chunk-bytes"))
	sealed[len(sealed)-1] ^= 0xFF
	if _, err := DecryptFileChunk(rk, "mh", 0, sealed); err == nil {
		t.Fatal("expected tampered chunk auth tag to fail decryption")
	}
}
