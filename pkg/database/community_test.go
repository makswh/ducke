package database

import (
	"testing"
	"time"
)

func TestCommunityDB_RoomsPeersAndCascadeDelete(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	room := CommunityRoomRecord{
		RoomID:          "room-1",
		RendezvousID:    "aabbcc",
		SignalURL:       "wss://sig.test/ws",
		RoomKey:         []byte("01234567890123456789012345678901"),
		KeyEpoch:        1,
		ManifestJSON:    `{"title":"Test"}`,
		ManifestVersion: 1,
		IsPublic:        true,
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := db.UpsertCommunityRoom(room); err != nil {
		t.Fatal(err)
	}
	if err := db.IncrementCommunityRoomUnread("room-1"); err != nil {
		t.Fatal(err)
	}
	gotRoom, err := db.GetCommunityRoom("room-1")
	if err != nil || gotRoom == nil || gotRoom.UnreadCount != 1 || !gotRoom.IsPublic {
		t.Fatalf("unexpected room: %+v err=%v", gotRoom, err)
	}
	_ = db.UpdateCommunityRoomUnread("room-1", 0, now)
	gotRoom, _ = db.GetCommunityRoom("room-1")
	if gotRoom.UnreadCount != 0 {
		t.Fatalf("expected unread reset to 0, got %d", gotRoom.UnreadCount)
	}

	// Peer upsert preserves existing non-empty nickname when new nickname is empty.
	_ = db.UpsertCommunityPeer(CommunityPeerRecord{
		PeerID:     "p1",
		SignPubKey: []byte("sign"),
		BoxPubKey:  []byte("box"),
		Nickname:   "Alice",
		AvatarHash: "av1",
		LastSeenAt: now,
	})
	_ = db.UpsertCommunityPeer(CommunityPeerRecord{
		PeerID:     "p1",
		SignPubKey: []byte("sign"),
		BoxPubKey:  []byte("box"),
		Nickname:   "",
		LastSeenAt: now + 5,
	})
	p, err := db.GetCommunityPeer("p1")
	if err != nil || p == nil || p.Nickname != "Alice" || p.AvatarHash != "av1" {
		t.Fatalf("expected nickname/avatar preserved, got %+v err=%v", p, err)
	}

	// Add message & share, then verify cascade delete.
	_, _ = db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID: "m1", RoomID: "room-1", SenderPeerID: "p1", KeyEpoch: 1, LamportClock: 1, Timestamp: now, Kind: "text", Body: "hi",
	})
	_ = db.UpsertCommunityShare(CommunityShareRecord{
		ShareID: "s1", RoomID: "room-1", OwnerPeerID: "p1", ManifestHash: "mh1", Title: "Game", ManifestJSON: "{}",
	})
	if err := db.DeleteCommunityRoom("room-1"); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := db.GetCommunityMessages("room-1", 0, 10); len(msgs) != 0 {
		t.Fatalf("expected cascade delete of messages, got %d", len(msgs))
	}
	if shares, _ := db.GetRoomShares("room-1"); len(shares) != 0 {
		t.Fatalf("expected cascade delete of shares, got %d", len(shares))
	}
}

func TestCommunityDB_MessagesPaginationAndCatchup(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ins1, err := db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID: "m1", RoomID: "r1", SenderPeerID: "p1", KeyEpoch: 1, LamportClock: 1, Timestamp: 100, Kind: "text", Body: "first", RawEnvelope: []byte("env1"),
	})
	if err != nil || !ins1 {
		t.Fatalf("expected first insert true, got %v err=%v", ins1, err)
	}
	// Duplicate msg_id must be ignored idempotently.
	insDup, err := db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID: "m1", RoomID: "r1", SenderPeerID: "p1", KeyEpoch: 1, LamportClock: 1, Timestamp: 100, Kind: "text", Body: "dup",
	})
	if err != nil || insDup {
		t.Fatalf("expected duplicate insert false, got %v err=%v", insDup, err)
	}
	_, _ = db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID: "m2", RoomID: "r1", SenderPeerID: "p2", KeyEpoch: 1, LamportClock: 2, Timestamp: 200, Kind: "text", Body: "second", RawEnvelope: []byte("env2"),
	})
	_, _ = db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID: "m3", RoomID: "r1", SenderPeerID: "p1", KeyEpoch: 1, LamportClock: 3, Timestamp: 300, Kind: "text", Body: "third", RawEnvelope: []byte("env3"),
	})

	msgs, err := db.GetCommunityMessages("r1", 0, 10)
	if err != nil || len(msgs) != 3 || msgs[0].MsgID != "m1" || msgs[2].MsgID != "m3" {
		t.Fatalf("expected chronological order m1..m3, got %+v err=%v", msgs, err)
	}
	older, err := db.GetCommunityMessages("r1", 250, 10)
	if err != nil || len(older) != 2 || older[1].MsgID != "m2" {
		t.Fatalf("expected pagination before 250 to return m1,m2, got %+v err=%v", older, err)
	}
	envs, err := db.GetRecentRoomEnvelopes("r1", 150, 10)
	if err != nil || len(envs) != 2 {
		t.Fatalf("expected 2 envelopes since 150, got %d err=%v", len(envs), err)
	}
	known, err := db.GetKnownRoomMsgIDs("r1", 200)
	if err != nil || len(known) != 2 {
		t.Fatalf("expected 2 known IDs since 200, got %d err=%v", len(known), err)
	}
}

func TestCommunityDB_DMOutboxAndConversations(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_ = db.UpsertCommunityPeer(CommunityPeerRecord{PeerID: "bob", SignPubKey: []byte("s"), BoxPubKey: []byte("b"), Nickname: "Bob"})
	_, _ = db.SaveCommunityDM(CommunityDMRecord{
		MsgID: "d1", PeerID: "bob", Direction: "out", Timestamp: 100, Kind: "text", Body: "hello", DeliveryStatus: "pending", RawEnvelope: []byte("raw1"),
	})
	_, _ = db.SaveCommunityDM(CommunityDMRecord{
		MsgID: "d2", PeerID: "bob", Direction: "in", Timestamp: 200, Kind: "text", Body: "hey back", DeliveryStatus: "delivered",
	})

	pending, err := db.GetPendingOutboxDMs("bob")
	if err != nil || len(pending) != 1 || pending[0].MsgID != "d1" {
		t.Fatalf("expected 1 pending outbox DM, got %+v err=%v", pending, err)
	}
	_ = db.UpdateDMDeliveryStatus("d1", "delivered")
	pending, _ = db.GetPendingOutboxDMs("bob")
	if len(pending) != 0 {
		t.Fatalf("expected empty outbox after delivered, got %d", len(pending))
	}

	convs, err := db.GetCommunityDMConversations()
	if err != nil || len(convs) != 1 || convs[0].UnreadCount != 1 || convs[0].LastMessage != "hey back" {
		t.Fatalf("unexpected conversations: %+v err=%v", convs, err)
	}
	_ = db.MarkDMRead("bob")
	convs, _ = db.GetCommunityDMConversations()
	if convs[0].UnreadCount != 0 {
		t.Fatalf("expected unread 0 after MarkDMRead, got %d", convs[0].UnreadCount)
	}
}

func TestCommunityDB_SharesAndP2PDownloadRecord(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	share := CommunityShareRecord{
		ShareID:      "sh-1",
		RoomID:       "r1",
		OwnerPeerID:  "p1",
		ManifestHash: "hash123",
		Title:        "Cool Game",
		Tags:         []string{"coop", "portable"},
		TotalBytes:   1024,
		FileCount:    2,
		ManifestJSON: `{"shareId":"sh-1"}`,
		LocalPath:    `C:\Games\Cool`,
		IsSeeding:    true,
	}
	if err := db.UpsertCommunityShare(share); err != nil {
		t.Fatal(err)
	}
	byHash, err := db.GetSharesByManifestHash("hash123")
	if err != nil || len(byHash) != 1 || !byHash[0].IsSeeding {
		t.Fatalf("unexpected share by hash: %+v err=%v", byHash, err)
	}
	_ = db.SetShareSeeding("sh-1", false, "")
	got, _ := db.GetCommunityShare("sh-1")
	if got.IsSeeding {
		t.Fatal("expected IsSeeding=false")
	}

	dl := DownloadRecord{
		ID:                    "p2p-1",
		GameTitle:             "Cool Game",
		RemotePath:            "p2p://r1/sh-1",
		LocalPath:             `C:\Games\Cool`,
		TotalBytes:            1024,
		DownloadedBytes:       512,
		Status:                "paused",
		IsP2P:                 true,
		CommunityRoomID:       "r1",
		CommunityShareID:      "sh-1",
		CommunityManifestHash: "hash123",
	}
	if err := db.SaveDownloadRecord(dl); err != nil {
		t.Fatal(err)
	}
	gotDL, err := db.GetDownloadRecord("p2p-1")
	if err != nil || gotDL == nil || !gotDL.IsP2P || gotDL.CommunityRoomID != "r1" ||
		gotDL.CommunityShareID != "sh-1" || gotDL.CommunityManifestHash != "hash123" {
		t.Fatalf("P2P download record round-trip mismatch: %+v err=%v", gotDL, err)
	}
}
