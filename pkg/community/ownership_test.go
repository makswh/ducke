package community

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

func setupTestCommunityPeer(t *testing.T, dir string) (*CommunityService, *database.Database) {
	t.Helper()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newCommunityService(dir, db, cfgMgr, nil, nil, testMeshFactory(t))
	if err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func TestOwnershipOfferAcceptCancelDeclineAndLeaveGuards(t *testing.T) {
	alice, aliceDB := setupTestCommunityPeer(t, t.TempDir())
	bob, bobDB := setupTestCommunityPeer(t, t.TempDir())

	// Alice creates a public room
	roomDTO, err := alice.CreateRoom(CreateRoomRequest{
		Title:       "Community Hub",
		Description: "Shared games",
		Tags:        []string{"coop"},
		IsPublic:    true,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}
	roomID := roomDTO.RoomID

	// Alice is alone -> CheckRoomLeaveStatus allows Delete (not Leave)
	stAlone, err := alice.CheckRoomLeaveStatus(roomID)
	if err != nil {
		t.Fatal(err)
	}
	if !stAlone.IsOwner || stAlone.CanLeave || !stAlone.CanDelete || stAlone.OtherMembersCount != 0 {
		t.Fatalf("expected alone owner canDelete=true, canLeave=false, got %+v", stAlone)
	}

	// Owner cannot leave even when alone via LeaveRoom
	if err := alice.LeaveRoom(roomID); err == nil {
		t.Fatal("expected owner LeaveRoom to be blocked")
	}

	// Register Bob in Alice's peer DB and simulate Bob online in the room
	_ = aliceDB.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     bob.id.PeerID,
		SignPubKey: bob.id.SignPub,
		BoxPubKey:  bob.id.BoxPub[:],
		Nickname:   "Bob",
		LastSeenAt: time.Now().Unix(),
	})
	_ = bobDB.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     alice.id.PeerID,
		SignPubKey: alice.id.SignPub,
		BoxPubKey:  alice.id.BoxPub[:],
		Nickname:   "Alice",
		LastSeenAt: time.Now().Unix(),
	})
	alice.mesh.mu.Lock()
	pl := &peerLink{peerID: bob.id.PeerID, rooms: map[string]struct{}{roomDTO.RendezvousID: {}}}
	pl.ready.Store(true)
	alice.mesh.peers[bob.id.PeerID] = pl
	alice.mesh.mu.Unlock()

	// Alice cannot delete room while Bob is present
	stWithBob, err := alice.CheckRoomLeaveStatus(roomID)
	if err != nil {
		t.Fatal(err)
	}
	if stWithBob.CanDelete || stWithBob.CanLeave || stWithBob.OtherMembersCount != 1 {
		t.Fatalf("expected owner blocked while Bob present, got %+v", stWithBob)
	}
	if err := alice.DeleteEmptyRoom(roomID, "Community Hub"); err == nil {
		t.Fatal("expected DeleteEmptyRoom rejected when members exist")
	}

	// 1. Offer -> Cancel
	if err := alice.OfferRoomOwnership(roomID, bob.id.PeerID); err != nil {
		t.Fatalf("OfferRoomOwnership failed: %v", err)
	}
	if err := alice.CancelRoomOwnershipOffer(roomID); err != nil {
		t.Fatalf("CancelRoomOwnershipOffer failed: %v", err)
	}
	aRec, _ := aliceDB.GetCommunityRoom(roomID)
	var mAfterCancel crypto.RoomManifest
	_ = json.Unmarshal([]byte(aRec.ManifestJSON), &mAfterCancel)
	if mAfterCancel.PendingTransfer != nil {
		t.Fatal("expected PendingTransfer cleared after cancel")
	}

	// 2. Offer -> sync to Bob -> Accept -> Alice becomes mod and can Leave
	if err := alice.OfferRoomOwnership(roomID, bob.id.PeerID); err != nil {
		t.Fatalf("second OfferRoomOwnership failed: %v", err)
	}
	aRec, _ = aliceDB.GetCommunityRoom(roomID)
	// Bob joins the room from a copy of Alice's manifest (simulating prior join)
	_ = bobDB.UpsertCommunityRoom(*aRec)

	var offerManifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(aRec.ManifestJSON), &offerManifest)
	if offerManifest.PendingTransfer == nil || offerManifest.PendingTransfer.ToPeerID != bob.id.PeerID {
		t.Fatalf("expected pending transfer to Bob, got %+v", offerManifest.PendingTransfer)
	}

	// Verify Decline flow hides banner locally and clears on owner when received
	if err := bob.DeclineRoomOwnership(roomID); err != nil {
		t.Fatalf("DeclineRoomOwnership failed: %v", err)
	}
	if bob.buildPendingTransferDTO(&offerManifest, time.Now().Unix()) != nil {
		t.Fatal("expected declined offer hidden locally on Bob")
	}

	// Accept offer directly on Bob (fresh Bob peer without local decline)
	bob2, bob2DB := setupTestCommunityPeer(t, t.TempDir())
	_ = aliceDB.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     bob2.id.PeerID,
		SignPubKey: bob2.id.SignPub,
		BoxPubKey:  bob2.id.BoxPub[:],
		Nickname:   "Bob2",
		LastSeenAt: time.Now().Unix(),
	})
	_ = bob2DB.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     alice.id.PeerID,
		SignPubKey: alice.id.SignPub,
		BoxPubKey:  alice.id.BoxPub[:],
		Nickname:   "Alice",
		LastSeenAt: time.Now().Unix(),
	})
	_ = alice.CancelRoomOwnershipOffer(roomID)
	if err := alice.OfferRoomOwnership(roomID, bob2.id.PeerID); err != nil {
		t.Fatalf("OfferRoomOwnership to Bob2 failed: %v", err)
	}
	aRec, _ = aliceDB.GetCommunityRoom(roomID)
	_ = bob2DB.UpsertCommunityRoom(*aRec)

	if err := bob2.AcceptRoomOwnership(roomID); err != nil {
		t.Fatalf("AcceptRoomOwnership failed: %v", err)
	}
	b2Rec, _ := bob2DB.GetCommunityRoom(roomID)
	var acceptedManifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(b2Rec.ManifestJSON), &acceptedManifest)

	// Sync accepted manifest back to Alice
	alice.handleManifestSync(bob2.id.PeerID, &acceptedManifest)
	aRec, _ = aliceDB.GetCommunityRoom(roomID)
	var aliceView crypto.RoomManifest
	_ = json.Unmarshal([]byte(aRec.ManifestJSON), &aliceView)
	ownerID, _ := aliceView.OwnerPeerID()
	if ownerID != bob2.id.PeerID {
		t.Fatalf("expected Bob2 to be new owner on Alice, got %s", ownerID)
	}
	if !aliceView.IsModerator(alice.id.PeerID) {
		t.Fatal("expected previous owner Alice retained as moderator")
	}

	// Now Alice (as moderator) can safely leave without deleting Bob2's room
	if err := alice.LeaveRoom(roomID); err != nil {
		t.Fatalf("expected former owner Alice (now moderator) can leave: %v", err)
	}
	if _, err := bob2DB.GetCommunityRoom(roomID); err != nil {
		t.Fatalf("expected room preserved on Bob2: %v", err)
	}

	// Public room KeySeedPubKey preserves DerivePublicRoomKey for new joiners
	carol, _ := setupTestCommunityPeer(t, t.TempDir())
	card := signalproto.PublicRoomCard{
		RoomID:        roomID,
		RendezvousID:  roomDTO.RendezvousID,
		OwnerPubKey:   base64.StdEncoding.EncodeToString(bob2.id.SignPub),
		KeySeedPubKey: acceptedManifest.EffectiveInitialOwnerPubKey(),
		Title:         acceptedManifest.Title,
		UpdatedAt:     time.Now().Unix(),
	}
	card.Signature = base64.StdEncoding.EncodeToString(signEd25519(bob2.id.SignPriv, signalproto.PublicRoomCardSignPayload(card)))
	if _, err := carol.JoinPublicRoom(card, ""); err != nil {
		t.Fatalf("Carol JoinPublicRoom after transfer failed: %v", err)
	}
	cRec, _ := carol.db.GetCommunityRoom(roomID)
	if string(cRec.RoomKey) != string(b2Rec.RoomKey) {
		t.Fatal("expected Carol to derive identical RoomKey using KeySeedPubKey after ownership transfer")
	}
}

func TestDeleteEmptyRoomRequiresExactTitle(t *testing.T) {
	alice, aliceDB := setupTestCommunityPeer(t, t.TempDir())
	roomDTO, err := alice.CreateRoom(CreateRoomRequest{Title: "Solo Room", IsPublic: false})
	if err != nil {
		t.Fatal(err)
	}
	if err := alice.DeleteEmptyRoom(roomDTO.RoomID, "solo room"); err == nil {
		t.Fatal("expected case-sensitive exact title check to reject wrong case")
	}
	if err := alice.DeleteEmptyRoom(roomDTO.RoomID, "Solo Room"); err != nil {
		t.Fatalf("expected empty room deleted with exact title: %v", err)
	}
	if rec, _ := aliceDB.GetCommunityRoom(roomDTO.RoomID); rec != nil {
		t.Fatal("expected room removed from DB")
	}
}

func signEd25519(priv []byte, msg []byte) []byte {
	return ed25519.Sign(ed25519.PrivateKey(priv), msg)
}
