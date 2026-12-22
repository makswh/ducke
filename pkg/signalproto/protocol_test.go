package signalproto

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"testing"
	"time"
)

func TestVectors(t *testing.T) {
	// Deterministic 32-byte Ed25519 seed for cross-language test vectors.
	seed, err := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	peerID := DerivePeerID(pub)
	roomID := "ducke-test-room-001"
	rendezvousID := DeriveRendezvousID(roomID)

	nonce := "AQIDBAUGBwgJCgsMDQ4PEBESEpeYmZqbnJ2enwAAAwQ="
	ts := int64(1766390400)
	authMsg := AuthSignPayload(nonce, ts)
	authSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, authMsg))

	card := PublicRoomCard{
		RoomID:           roomID,
		RendezvousID:     rendezvousID,
		OwnerPubKey:      pubB64,
		Title:            "Indie Night",
		Description:      "Co-op builds and testing",
		Tags:             []string{"indie", "coop"},
		RequiresPassword: false,
		UpdatedAt:        ts,
	}
	card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, PublicRoomCardSignPayload(card)))

	turnUser, turnCred := GenerateTURNCredentials("test-turn-secret", peerID, ts+21600)

	t.Logf("TEST_VECTOR pubKey=%s", pubB64)
	t.Logf("TEST_VECTOR peerId=%s", peerID)
	t.Logf("TEST_VECTOR roomId=%s", roomID)
	t.Logf("TEST_VECTOR rendezvousId=%s", rendezvousID)
	t.Logf("TEST_VECTOR nonce=%s", nonce)
	t.Logf("TEST_VECTOR timestamp=%d", ts)
	t.Logf("TEST_VECTOR authSig=%s", authSig)
	t.Logf("TEST_VECTOR cardSig=%s", card.Signature)
	t.Logf("TEST_VECTOR turnUser=%s", turnUser)
	t.Logf("TEST_VECTOR turnCred=%s", turnCred)

	// Verify auth signature round-trip.
	gotPeerID, err := VerifyAuthSignature(nonce, AuthPayload{
		PubKey:    pubB64,
		Signature: authSig,
		Timestamp: ts,
	}, time.Unix(ts+5, 0))
	if err != nil {
		t.Fatalf("VerifyAuthSignature failed: %v", err)
	}
	if gotPeerID != peerID {
		t.Fatalf("peerId mismatch: got %s want %s", gotPeerID, peerID)
	}

	// Reject skewed timestamp.
	if _, err := VerifyAuthSignature(nonce, AuthPayload{
		PubKey:    pubB64,
		Signature: authSig,
		Timestamp: ts,
	}, time.Unix(ts+120, 0)); err == nil {
		t.Fatal("expected timestamp skew error")
	}

	// Reject tampered signature.
	badSig := base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if _, err := VerifyAuthSignature(nonce, AuthPayload{
		PubKey:    pubB64,
		Signature: badSig,
		Timestamp: ts,
	}, time.Unix(ts, 0)); err == nil {
		t.Fatal("expected invalid signature error")
	}

	// Verify public room card round-trip.
	cardOwner, err := VerifyPublicRoomCard(card, time.Unix(ts+10, 0))
	if err != nil {
		t.Fatalf("VerifyPublicRoomCard failed: %v", err)
	}
	if cardOwner != peerID {
		t.Fatalf("cardOwner mismatch: got %s want %s", cardOwner, peerID)
	}

	// Reject mismatched rendezvousId.
	badCard := card
	badCard.RendezvousID = DeriveRendezvousID("other-room")
	if _, err := VerifyPublicRoomCard(badCard, time.Unix(ts, 0)); err == nil {
		t.Fatal("expected rendezvousId mismatch error")
	}

	// Verify TURN HMAC credentials.
	if !VerifyTURNCredential("test-turn-secret", turnUser, turnCred, time.Unix(ts+100, 0)) {
		t.Fatal("expected valid TURN credential")
	}
	if VerifyTURNCredential("test-turn-secret", turnUser, turnCred, time.Unix(ts+30000, 0)) {
		t.Fatal("expected expired TURN credential to be rejected")
	}
	if VerifyTURNCredential("wrong-secret", turnUser, turnCred, time.Unix(ts+100, 0)) {
		t.Fatal("expected wrong secret TURN credential to be rejected")
	}
}

func TestIsValidRendezvousID(t *testing.T) {
	valid := DeriveRendezvousID("abc")
	if !IsValidRendezvousID(valid) {
		t.Fatalf("expected %s to be valid", valid)
	}
	if IsValidRendezvousID("ABCDEF") {
		t.Fatal("expected short uppercase string to be invalid")
	}
}
