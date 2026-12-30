package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"github.com/zeebo/blake3"
)

func TestSelectiveWriteAndVerify_CrossFileBoundaryPiece(t *testing.T) {
	// Build 3 files whose combined bytes span across piece boundaries.
	partA := bytes.Repeat([]byte("A"), 70)
	partB := bytes.Repeat([]byte("B"), 120)
	partC := bytes.Repeat([]byte("C"), 60)

	hashHex := func(b []byte) string {
		sum := blake3.Sum256(b)
		return hex.EncodeToString(sum[:])
	}

	m := &SharedFolderManifest{
		TotalBytes: int64(len(partA) + len(partB) + len(partC)),
		PieceSize:  100,
		PieceCount: 3,
		Files: []ShareFileEntry{
			{RelPath: "a_unselected.bin", Size: int64(len(partA)), BLAKE3: hashHex(partA)},
			{RelPath: "dir/b_selected.bin", Size: int64(len(partB)), BLAKE3: hashHex(partB)},
			{RelPath: "c_unselected.bin", Size: int64(len(partC)), BLAKE3: hashHex(partC)},
		},
	}

	logical := append(append(append([]byte(nil), partA...), partB...), partC...)
	destDir := t.TempDir()
	offsets := computeFileOffsets(m.Files)
	selected := map[string]bool{"dir/b_selected.bin": true}

	for p := 0; p < m.PieceCount; p++ {
		start := int64(p) * m.PieceSize
		end := start + m.PieceSize
		if end > m.TotalBytes {
			end = m.TotalBytes
		}
		if err := writeLogicalPieceWithCacheSelected(destDir, m, offsets, nil, p, logical[start:end], selected); err != nil {
			t.Fatalf("piece %d write failed: %v", p, err)
		}
	}

	// Only dir/b_selected.bin must exist on disk and match BLAKE3.
	if err := VerifySelectedFilesMatchManifest(destDir, m, selected); err != nil {
		t.Fatalf("VerifySelectedFilesMatchManifest failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "a_unselected.bin")); !os.IsNotExist(err) {
		t.Fatalf("expected unselected file a_unselected.bin to be absent, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "c_unselected.bin")); !os.IsNotExist(err) {
		t.Fatalf("expected unselected file c_unselected.bin to be absent, err=%v", err)
	}
}

func TestCustomVideoPlayerDetectionAndValidation(t *testing.T) {
	dir := t.TempDir()
	fakePlayer := filepath.Join(dir, "my-mpv.exe")
	if err := os.WriteFile(fakePlayer, []byte("stub"), 0755); err != nil {
		t.Fatal(err)
	}

	players := DetectExternalVideoPlayersWithCustom(fakePlayer)
	if len(players) == 0 || players[0].ID != "custom" || players[0].Path != filepath.Clean(fakePlayer) {
		t.Fatalf("expected custom player first, got %+v", players)
	}

	// Missing custom path must not appear.
	missing := DetectExternalVideoPlayersWithCustom(filepath.Join(dir, "missing.exe"))
	for _, p := range missing {
		if p.ID == "custom" {
			t.Fatalf("expected missing custom player to be omitted")
		}
	}

	// Invalid loopback URL must be rejected before launching any executable.
	if err := OpenInExternalPlayerWithCustom("custom", "http://evil.example/stream", "title", fakePlayer); err == nil {
		t.Fatalf("expected non-loopback stream URL to be rejected")
	}
}

func TestCommunityWave_ShareDiffEditPinBlockDeleteDM(t *testing.T) {
	svc := newTestSecurityService(t)
	room := makeTestRoom(t, svc, svc.id)

	// Publish a local folder so we can test CheckShareLocalChanges & Reindex.
	shareDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(shareDir, "ep1.txt"), []byte("episode-1"), 0644); err != nil {
		t.Fatal(err)
	}
	sh, err := svc.IndexAndPublishFolder(context.Background(), CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: shareDir,
		Title:     "Test Series",
	})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := svc.CheckShareLocalChanges(sh.ShareID)
	if err != nil || diff.HasChanges {
		t.Fatalf("expected no changes initially, got %+v err=%v", diff, err)
	}

	// Add a new file and modify existing size.
	_ = os.WriteFile(filepath.Join(shareDir, "ep2.txt"), []byte("episode-2"), 0644)
	_ = os.WriteFile(filepath.Join(shareDir, "ep1.txt"), []byte("episode-1-extended"), 0644)
	diff, err = svc.CheckShareLocalChanges(sh.ShareID)
	if err != nil || !diff.HasChanges || diff.AddedFiles != 1 || diff.ModifiedFiles != 1 {
		t.Fatalf("unexpected diff: %+v err=%v", diff, err)
	}

	// Reindex with ReplaceShareID preserves ShareID and updates FileCount.
	reindexed, err := svc.IndexAndPublishFolder(context.Background(), CreateShareRequest{
		ReplaceShareID: sh.ShareID,
		RoomID:         room.RoomID,
		LocalPath:      shareDir,
		Title:          sh.Title,
	})
	if err != nil || reindexed.ShareID != sh.ShareID || reindexed.FileCount != 2 {
		t.Fatalf("expected reindexed share %s with 2 files, got %+v err=%v", sh.ShareID, reindexed, err)
	}

	// Send, edit, and pin room message.
	msg, err := svc.SendRoomMessage(room.RoomID, "text", "original body", "", "")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := svc.EditRoomMessage(room.RoomID, msg.MsgID, "edited body")
	if err != nil || edited.Body != "edited body" || edited.EditedAt == 0 {
		t.Fatalf("expected edited message, got %+v err=%v", edited, err)
	}
	if err := svc.SetRoomMessagePinned(room.RoomID, msg.MsgID, true); err != nil {
		t.Fatalf("SetRoomMessagePinned failed: %v", err)
	}
	pins, err := svc.GetRoomPinnedMessages(room.RoomID)
	if err != nil || len(pins) != 1 || pins[0].Body != "edited body" {
		t.Fatalf("unexpected pinned messages: %+v err=%v", pins, err)
	}
	if err := svc.SetRoomMessagePinned(room.RoomID, msg.MsgID, false); err != nil {
		t.Fatal(err)
	}
	pins, _ = svc.GetRoomPinnedMessages(room.RoomID)
	if len(pins) != 0 {
		t.Fatalf("expected 0 pins after unpin, got %d", len(pins))
	}

	// Non-author cannot edit message.
	_, _ = svc.db.SaveCommunityMessage(database.CommunityMessageRecord{
		MsgID: "other-msg-1", RoomID: room.RoomID, SenderPeerID: "someone-else",
		Timestamp: 100, Kind: "text", Body: "not mine",
	})
	if _, err := svc.EditRoomMessage(room.RoomID, "other-msg-1", "hacked"); err == nil {
		t.Fatalf("expected non-author edit to fail")
	}
	if err := svc.SetRoomNotifyMode(room.RoomID, "mentions"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetRoomNotifyMode(room.RoomID, "invalid"); err == nil {
		t.Fatalf("expected invalid notify mode error")
	}

	// Peer blocking prevents outgoing DMs & DM deletion cleans up.
	otherID, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.db.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     otherID.PeerID,
		SignPubKey: otherID.SignPub,
		BoxPubKey:  otherID.BoxPub[:],
		Nickname:   "BlockedUser",
		LastSeenAt: time.Now().Unix(),
	})
	// Non-moderator pin notice must be rejected.
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(room.ManifestJSON), &manifest)
	badPin := &MessagePinNotice{
		MsgID:       msg.MsgID,
		RoomID:      room.RoomID,
		Pinned:      true,
		ActorPeerID: otherID.PeerID,
		ActorPubKey: base64.StdEncoding.EncodeToString(otherID.SignPub),
		Timestamp:   time.Now().Unix(),
	}
	badPin.Signature = base64.StdEncoding.EncodeToString(
		signWithIdentity(otherID, messagePinSignBytes(badPin)),
	)
	if err := verifyMessagePinNotice(badPin, &manifest); err == nil {
		t.Fatalf("expected non-moderator pin notice to be rejected")
	}

	if err := svc.SetPeerBlocked(otherID.PeerID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendDirectMessage(otherID.PeerID, "text", "hello blocked", "", ""); err == nil {
		t.Fatalf("expected SendDirectMessage to blocked peer to fail")
	}
	blocked, err := svc.GetBlockedPeers()
	if err != nil || len(blocked) != 1 || blocked[0].PeerID != otherID.PeerID {
		t.Fatalf("expected blocked peer %s, got %+v err=%v", otherID.PeerID, blocked, err)
	}
	if err := svc.DeleteDMConversation(otherID.PeerID); err != nil {
		t.Fatal(err)
	}
}

func signWithIdentity(id *crypto.Identity, payload []byte) []byte {
	return ed25519.Sign(id.SignPriv, payload)
}
