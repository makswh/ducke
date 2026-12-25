package crypto

import (
	"encoding/base64"
	"testing"
	"time"
)

func newTestManifestV1(t *testing.T, owner *Identity) *RoomManifest {
	t.Helper()
	m := &RoomManifest{
		RoomID:      "room-own",
		Version:     1,
		KeyEpoch:    1,
		OwnerPubKey: base64.StdEncoding.EncodeToString(owner.SignPub),
		Title:       "Room",
		Tags:        []string{},
		Moderators:  []string{},
		BannedPeers: []string{},
		UpdatedAt:   time.Now().Unix(),
	}
	m.Sign(owner)
	return m
}

// transferOwnership performs the full Offer -> Accept flow and returns the new manifest signed by newOwner.
func transferOwnership(t *testing.T, prev *RoomManifest, oldOwner, newOwner *Identity) *RoomManifest {
	t.Helper()
	now := time.Now().Unix()
	offer, err := SignOwnershipOffer(oldOwner, prev.RoomID, newOwner.PeerID, base64.StdEncoding.EncodeToString(newOwner.SignPub), prev.Version+1, now, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyOwnershipOffer(offer, prev.RoomID, prev.OwnerPubKey); err != nil {
		t.Fatalf("offer verify failed: %v", err)
	}
	rec, err := SignOwnershipAccept(newOwner, offer, now+1)
	if err != nil {
		t.Fatal(err)
	}
	next := *prev
	next.InitialOwnerPubKey = prev.EffectiveInitialOwnerPubKey()
	next.OwnerHistory = append(append([]OwnerTransferRecord{}, prev.OwnerHistory...), *rec)
	next.OwnerPubKey = base64.StdEncoding.EncodeToString(newOwner.SignPub)
	next.Moderators = []string{oldOwner.PeerID}
	next.PendingTransfer = nil
	next.Version = prev.Version + 2
	next.UpdatedAt = now + 1
	next.Sign(newOwner)
	return &next
}

func TestOwnershipTransferChainAToBToC(t *testing.T) {
	a, _ := GenerateIdentity()
	b, _ := GenerateIdentity()
	c, _ := GenerateIdentity()

	m1 := newTestManifestV1(t, a)
	if err := m1.Verify(nil, a.SignPub); err != nil {
		t.Fatalf("legacy v1 manifest must verify: %v", err)
	}
	if m1.InitialOwnerPubKey != "" {
		t.Fatal("legacy manifest must not set InitialOwnerPubKey")
	}

	m2 := transferOwnership(t, m1, a, b)
	if err := m2.Verify(m1, b.SignPub); err != nil {
		t.Fatalf("A->B transfer must verify against A's manifest: %v", err)
	}
	if err := m2.VerifyStandalone(); err != nil {
		t.Fatalf("standalone verify A->B failed: %v", err)
	}

	m3 := transferOwnership(t, m2, b, c)
	if err := m3.Verify(m2, c.SignPub); err != nil {
		t.Fatalf("B->C transfer must verify against B's manifest: %v", err)
	}
	// An offline peer that only knows A's manifest can still verify C's manifest via the chain.
	if err := m3.Verify(m1, c.SignPub); err != nil {
		t.Fatalf("offline peer holding A manifest must verify A->B->C chain: %v", err)
	}
	if m3.EffectiveInitialOwnerPubKey() != m1.OwnerPubKey {
		t.Fatal("initial owner pubkey must stay the room creator")
	}
}

func TestOwnershipTransferRejectsForgery(t *testing.T) {
	a, _ := GenerateIdentity()
	b, _ := GenerateIdentity()
	evil, _ := GenerateIdentity()
	m1 := newTestManifestV1(t, a)

	// Forged takeover without any ownership record
	forged := *m1
	forged.OwnerPubKey = base64.StdEncoding.EncodeToString(evil.SignPub)
	forged.Version = 2
	forged.Sign(evil)
	if err := forged.Verify(m1, evil.SignPub); err == nil {
		t.Fatal("owner change without ownership history must be rejected")
	}

	// Missing acceptance signature (offer only, no countersign)
	now := time.Now().Unix()
	offer, _ := SignOwnershipOffer(a, m1.RoomID, b.PeerID, base64.StdEncoding.EncodeToString(b.SignPub), 2, now, 0)
	rec := OwnerTransferRecord{
		RoomID: offer.RoomID, FromOwnerPubKey: offer.FromOwnerPubKey, ToPeerID: offer.ToPeerID,
		ToOwnerPubKey: offer.ToOwnerPubKey, ManifestVersion: offer.ManifestVersion,
		CreatedAt: offer.CreatedAt, ExpiresAt: offer.ExpiresAt, AcceptedAt: now,
		FromSignature: offer.FromSignature, ToSignature: base64.StdEncoding.EncodeToString(make([]byte, 64)),
	}
	noAccept := *m1
	noAccept.InitialOwnerPubKey = m1.OwnerPubKey
	noAccept.OwnerHistory = []OwnerTransferRecord{rec}
	noAccept.OwnerPubKey = base64.StdEncoding.EncodeToString(b.SignPub)
	noAccept.Version = 3
	noAccept.Sign(b)
	if err := noAccept.Verify(m1, b.SignPub); err == nil {
		t.Fatal("transfer without valid acceptance signature must be rejected")
	}

	// Offer to B but evil tries to accept
	if _, err := SignOwnershipAccept(evil, offer, now); err == nil {
		t.Fatal("only the addressed peer may accept an offer")
	}

	// Expired offer cannot be accepted
	if _, err := SignOwnershipAccept(b, offer, offer.ExpiresAt+1); err == nil {
		t.Fatal("expired offer must not be accepted")
	}
}

func TestModeratorCannotAlterOwnershipFields(t *testing.T) {
	a, _ := GenerateIdentity()
	b, _ := GenerateIdentity()
	mod, _ := GenerateIdentity()
	m1 := newTestManifestV1(t, a)
	m1.Moderators = []string{mod.PeerID}
	m1.Sign(a)

	now := time.Now().Unix()
	offer, _ := SignOwnershipOffer(a, m1.RoomID, b.PeerID, base64.StdEncoding.EncodeToString(b.SignPub), 2, now, 0)
	m2 := *m1
	m2.Version = 2
	m2.InitialOwnerPubKey = m1.OwnerPubKey
	m2.PendingTransfer = offer
	m2.Sign(a)
	if err := m2.Verify(m1, a.SignPub); err != nil {
		t.Fatalf("owner may publish pending transfer: %v", err)
	}

	// Moderator cancels the owner's pending offer -> rejected
	mCancel := m2
	mCancel.Version = 3
	mCancel.PendingTransfer = nil
	mCancel.Sign(mod)
	if err := mCancel.Verify(&m2, mod.SignPub); err == nil {
		t.Fatal("moderator must not clear pending ownership transfer")
	}

	// Moderator ordinary update (ban) still works while a transfer is pending
	mBan := m2
	mBan.Version = 3
	mBan.BannedPeers = []string{"someone"}
	mBan.Sign(mod)
	if err := mBan.Verify(&m2, mod.SignPub); err != nil {
		t.Fatalf("moderator ban should still work: %v", err)
	}
}
