package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
)

func setupTwoPeerRoomForWatcher(t *testing.T) (context.Context, context.CancelFunc, *CommunityService, *CommunityService, *RoomSummaryDTO) {
	t.Helper()
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Watcher Room"})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		cancel()
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})
	return ctx, cancel, alice, bob, room
}

func TestShareWatcher_OwnerDeletesFolderNoOtherSeedersRemovesFromRoomAndBlocksZombie(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "game.bin"), bytes.Repeat([]byte("A"), 64*1024), 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Ephemeral Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Capture Alice's original compact announcement to replay later as a zombie announce from an offline peer.
	aliceShareRec, err := alice.db.GetCommunityShare(shareDTO.ShareID)
	if err != nil || aliceShareRec == nil {
		t.Fatal("missing alice share record")
	}
	var origManifest SharedFolderManifest
	if err := json.Unmarshal([]byte(aliceShareRec.ManifestJSON), &origManifest); err != nil {
		t.Fatal(err)
	}
	zombieJSON, _ := json.Marshal(origManifest.CompactCopy())

	// Delete the folder on disk. 1st check must debounce; 2nd check must remove locally & broadcast tombstone.
	if err := os.RemoveAll(srcDir); err != nil {
		t.Fatal(err)
	}
	alice.CheckLocalSharesHealth(false)
	if s, _ := alice.db.GetCommunityShare(shareDTO.ShareID); s == nil {
		t.Fatal("expected first missing check to be debounced")
	}
	alice.CheckLocalSharesHealth(false)

	if s, _ := alice.db.GetCommunityShare(shareDTO.ShareID); s != nil {
		t.Fatal("expected alice share to be deleted after 2nd missing check")
	}
	if tb, _ := alice.db.GetShareTombstone(shareDTO.ShareID); tb == nil {
		t.Fatal("expected signed tombstone stored on alice")
	}

	waitUntil(t, 10*time.Second, "bob removes share after tombstone", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		tb, _ := bob.db.GetShareTombstone(shareDTO.ShareID)
		return s == nil && tb != nil
	})

	// Replay stale share_announce from a third-party/offline peer; Bob must reject it and keep share deleted.
	bob.handleShareAnnounce(alice.id.PeerID, CtrlMessage{
		Type:         "share_announce",
		RoomID:       room.RoomID,
		ShareID:      shareDTO.ShareID,
		ManifestHash: shareDTO.ManifestHash,
		ShareJSON:    zombieJSON,
		IsSeeding:    true,
	})
	if s, _ := bob.db.GetCommunityShare(shareDTO.ShareID); s != nil {
		t.Fatal("zombie share_announce resurrected a tombstoned share")
	}
}

func TestShareWatcher_OwnerDeletesFolderWhileOtherSeederAliveKeepsInRoom(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "pack.dat"), bytes.Repeat([]byte("B"), 128*1024), 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Replicated Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Bob downloads and auto-seeds.
	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob download failed: %v", err)
	}
	waitUntil(t, 10*time.Second, "alice sees bob seeding", func() bool {
		return alice.TransferEngine().HasOtherOnlineSeeders(shareDTO.ManifestHash)
	})

	// Alice deletes her local folder: since Bob is still seeding, share stays in catalog, Alice stops seeding.
	if err := os.RemoveAll(srcDir); err != nil {
		t.Fatal(err)
	}
	alice.CheckLocalSharesHealth(true)

	aRec, err := alice.db.GetCommunityShare(shareDTO.ShareID)
	if err != nil || aRec == nil {
		t.Fatal("expected share to stay in room catalog while another seeder is online")
	}
	if aRec.LocalPath != "" || aRec.IsSeeding {
		t.Fatalf("expected alice localPath cleared and isSeeding=false, got path=%q seeding=%v", aRec.LocalPath, aRec.IsSeeding)
	}
	if tb, _ := alice.db.GetShareTombstone(shareDTO.ShareID); tb != nil {
		t.Fatal("unexpected tombstone while other seeder is still online")
	}
	waitUntil(t, 10*time.Second, "bob sees alice stopped seeding", func() bool {
		seeders := bob.TransferEngine().OnlineSeedersFor(shareDTO.ManifestHash)
		return !slices.Contains(seeders, alice.id.PeerID) && slices.Contains(seeders, bob.id.PeerID)
	})

	// Explicit manual delete by owner must remove it from both peers via tombstone.
	if err := alice.DeleteSharedFolder(room.RoomID, shareDTO.ShareID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob deletes share after explicit owner DeleteSharedFolder", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s == nil
	})
}

func TestShareWatcher_DownloaderDeletesFolderStopsSeedingAndNotifiesRoom(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "rom.bin"), bytes.Repeat([]byte("C"), 128*1024), 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Shared Copy",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob download failed: %v", err)
	}
	waitUntil(t, 10*time.Second, "alice sees bob seeding", func() bool {
		return alice.TransferEngine().HasOtherOnlineSeeders(shareDTO.ManifestHash)
	})

	// Non-owner Bob deletes his downloaded copy on disk.
	if err := os.RemoveAll(bobDest); err != nil {
		t.Fatal(err)
	}
	bob.CheckLocalSharesHealth(true)

	bRec, err := bob.db.GetCommunityShare(shareDTO.ShareID)
	if err != nil || bRec == nil {
		t.Fatal("expected share record to remain in room catalog when downloader deletes local copy")
	}
	if bRec.LocalPath != "" || bRec.IsSeeding {
		t.Fatalf("expected bob localPath cleared and isSeeding=false, got path=%q seeding=%v", bRec.LocalPath, bRec.IsSeeding)
	}
	waitUntil(t, 10*time.Second, "alice sees bob no longer seeding", func() bool {
		return !alice.TransferEngine().HasOtherOnlineSeeders(shareDTO.ManifestHash)
	})
	if aRec, _ := alice.db.GetCommunityShare(shareDTO.ShareID); aRec == nil || !aRec.IsSeeding {
		t.Fatal("expected owner alice share and seeding to remain intact")
	}
}

func TestShareWatcher_DriveOfflinePausesAndAutoResumes(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	backupDir := filepath.Join(t.TempDir(), "moved_aside")
	_ = os.WriteFile(filepath.Join(srcDir, "iso.bin"), bytes.Repeat([]byte("D"), 96*1024), 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "External Drive Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees alice seeding", func() bool {
		return slices.Contains(bob.TransferEngine().OnlineSeedersFor(shareDTO.ManifestHash), alice.id.PeerID)
	})

	// Simulate external drive unplug: move folder aside and report volume offline.
	var volOnline atomic.Bool
	volOnline.Store(false)
	alice.volumeCheckFn = func(string) bool { return volOnline.Load() }
	if err := os.Rename(srcDir, backupDir); err != nil {
		t.Fatal(err)
	}

	alice.CheckLocalSharesHealth(true)

	aShares, err := alice.GetRoomShares(room.RoomID)
	if err != nil || len(aShares) != 1 {
		t.Fatalf("expected share NOT deleted when drive is offline, got %d shares (err=%v)", len(aShares), err)
	}
	if !aShares[0].DriveOffline || aShares[0].IsSeeding {
		t.Fatalf("expected DriveOffline=true and IsSeeding=false, got DriveOffline=%v IsSeeding=%v", aShares[0].DriveOffline, aShares[0].IsSeeding)
	}
	if aShares[0].LocalPath != srcDir {
		t.Fatalf("expected LocalPath preserved while drive offline, got %q", aShares[0].LocalPath)
	}
	waitUntil(t, 10*time.Second, "bob sees alice paused while drive offline", func() bool {
		return !slices.Contains(bob.TransferEngine().OnlineSeedersFor(shareDTO.ManifestHash), alice.id.PeerID)
	})

	// Reconnect drive: folder returns and volume reports online -> must auto-resume seeding.
	if err := os.Rename(backupDir, srcDir); err != nil {
		t.Fatal(err)
	}
	volOnline.Store(true)
	alice.CheckLocalSharesHealth(false)

	aShares, _ = alice.GetRoomShares(room.RoomID)
	if len(aShares) != 1 || aShares[0].DriveOffline || !aShares[0].IsSeeding {
		t.Fatalf("expected auto-resume DriveOffline=false IsSeeding=true, got %+v", aShares)
	}
	waitUntil(t, 10*time.Second, "bob sees alice auto-resumed seeding", func() bool {
		return slices.Contains(bob.TransferEngine().OnlineSeedersFor(shareDTO.ManifestHash), alice.id.PeerID)
	})
}

func TestShareWatcher_UnauthorizedTombstoneRejected(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "safe.bin"), bytes.Repeat([]byte("E"), 64*1024), 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Protected Share",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Non-owner, non-moderator Bob signs a tombstone pretending to delete Alice's share.
	forged := &ShareTombstone{
		ShareID:         shareDTO.ShareID,
		RoomID:          room.RoomID,
		OwnerPeerID:     alice.id.PeerID,
		DeletedByPeerID: bob.id.PeerID,
		DeletedByPubKey: base64.StdEncoding.EncodeToString(bob.id.SignPub),
		DeletedAt:       time.Now().Unix(),
	}
	forged.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(bob.id.SignPriv, shareTombstoneSignBytes(forged)))

	roomRec, _ := alice.db.GetCommunityRoom(room.RoomID)
	var rm crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &rm)
	existing, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	if err := VerifyShareTombstone(forged, &rm, existing); err == nil {
		t.Fatal("expected VerifyShareTombstone to reject unauthorized non-owner non-moderator tombstone")
	}

	alice.handleShareDelete(bob.id.PeerID, CtrlMessage{
		Type:      "share_delete",
		RoomID:    room.RoomID,
		ShareID:   shareDTO.ShareID,
		Tombstone: forged,
	})
	if s, _ := alice.db.GetCommunityShare(shareDTO.ShareID); s == nil {
		t.Fatal("unauthorized share_delete deleted alice's share")
	}
	if tb, _ := alice.db.GetShareTombstone(shareDTO.ShareID); tb != nil {
		t.Fatal("unauthorized share_delete persisted tombstone")
	}
}

func TestShareManifestChunkedTransferThousandsOfFiles(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	srcDir := t.TempDir()
	const fileCount = 1200
	for d := 0; d < 12; d++ {
		sub := filepath.Join(srcDir, fmt.Sprintf("pack_%02d", d), "assets")
		if err := os.MkdirAll(sub, 0755); err != nil {
			t.Fatal(err)
		}
		for f := 0; f < 100; f++ {
			name := fmt.Sprintf("file_%03d.dat", f)
			if err := os.WriteFile(filepath.Join(sub, name), []byte("ok"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Thousands Of Files",
	})
	if err != nil {
		t.Fatal(err)
	}
	if shareDTO.FileCount != fileCount {
		t.Fatalf("expected %d files, got %d", fileCount, shareDTO.FileCount)
	}

	// Verify Alice's full manifest JSON is well over the inline limit so chunking+gzip triggers.
	aliceRec, err := alice.db.GetCommunityShare(shareDTO.ShareID)
	if err != nil || aliceRec == nil {
		t.Fatal("missing alice share record")
	}
	if len(aliceRec.ManifestJSON) <= manifestInlineLimit {
		t.Fatalf("expected manifest JSON > %d bytes, got %d", manifestInlineLimit, len(aliceRec.ManifestJSON))
	}

	// Bob initially receives only the 200-file compact preview from share_announce.
	waitUntil(t, 10*time.Second, "bob receives compact share announce", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})
	bobCompact, _ := bob.GetRoomShares(room.RoomID)
	if len(bobCompact) != 1 || len(bobCompact[0].Files) != 200 {
		t.Fatalf("expected initial compact preview with 200 files, got %+v", len(bobCompact))
	}

	// FetchFullManifest must transfer all 1,200 files over gzipped share_manifest_chunk frames and verify BLAKE3.
	full, err := bob.FetchFullManifest(ctx, room.RoomID, shareDTO.ShareID)
	if err != nil {
		t.Fatalf("FetchFullManifest failed for %d files: %v", fileCount, err)
	}
	if len(full.Files) != fileCount {
		t.Fatalf("expected %d files in full manifest, got %d", fileCount, len(full.Files))
	}
	bobFull, _ := bob.GetRoomShares(room.RoomID)
	if len(bobFull) != 1 || len(bobFull[0].Files) != fileCount {
		t.Fatalf("expected Bob DB to persist all %d files after FetchFullManifest, got %d", fileCount, len(bobFull[0].Files))
	}
}

func TestShareManifestChunkedTransferLargeIncompressibleManifest(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	carol.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	defer carol.Stop()

	waitUntil(t, 10*time.Second, "all signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		sc, _, _, _ := carol.signal.State()
		return sa == StateConnected && sb == StateConnected && sc == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Valheim Scale Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := carol.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "3-peer mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) &&
			alice.mesh.IsPeerConnected(carol.id.PeerID) &&
			bob.mesh.IsPeerConnected(carol.id.PeerID)
	})

	// Build a signed synthetic manifest matching Valheim scale: ~4,300 random incompressible BLAKE3 piece hashes (>300 KiB).
	const pieceCount = 4300
	const pieceSize int64 = 1024 * 1024
	pieceHashes := make([]string, pieceCount)
	var rnd [32]byte
	for i := 0; i < pieceCount; i++ {
		_, _ = rand.Read(rnd[:])
		pieceHashes[i] = hex.EncodeToString(rnd[:])
	}
	files := []ShareFileEntry{
		{RelPath: "valheim_Data/sharedassets0.assets", Size: pieceSize * pieceCount, BLAKE3: pieceHashes[0]},
	}
	now := time.Now().Unix()
	manifest := &SharedFolderManifest{
		ShareID:      uuid.NewString(),
		RoomID:       room.RoomID,
		OwnerPeerID:  alice.id.PeerID,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(alice.id.SignPub),
		ManifestHash: computeManifestHash(files, pieceSize, pieceHashes),
		Title:        "Valheim Scale",
		TotalBytes:   pieceSize * pieceCount,
		FileCount:    len(files),
		PieceSize:    pieceSize,
		PieceCount:   pieceCount,
		PieceHashes:  pieceHashes,
		Files:        files,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(alice.id.SignPriv, shareManifestSignBytes(manifest)))
	fullJSON, _ := json.Marshal(manifest)
	compactJSON, _ := json.Marshal(manifest.CompactCopy())
	if len(fullJSON) < 250*1024 {
		t.Fatalf("expected large synthetic manifest >= 250 KiB, got %d bytes", len(fullJSON))
	}

	// Alice stores the full manifest; Bob & Carol only receive the compact preview (no PieceHashes).
	if err := alice.db.UpsertCommunityShare(database.CommunityShareRecord{
		ShareID:      manifest.ShareID,
		RoomID:       room.RoomID,
		OwnerPeerID:  alice.id.PeerID,
		ManifestHash: manifest.ManifestHash,
		Title:        manifest.Title,
		TotalBytes:   manifest.TotalBytes,
		FileCount:    manifest.FileCount,
		ManifestJSON: string(fullJSON),
		LocalPath:    t.TempDir(),
		IsSeeding:    true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}); err != nil {
		t.Fatal(err)
	}
	alice.mesh.BroadcastCtrl(room.RendezvousID, CtrlMessage{
		Type:         "share_announce",
		RoomID:       room.RoomID,
		ShareID:      manifest.ShareID,
		ManifestHash: manifest.ManifestHash,
		ShareJSON:    compactJSON,
		IsSeeding:    true,
	}, "")

	waitUntil(t, 10*time.Second, "bob & carol get compact share", func() bool {
		sb, _ := bob.db.GetCommunityShare(manifest.ShareID)
		sc, _ := carol.db.GetCommunityShare(manifest.ShareID)
		return sb != nil && sc != nil
	})

	// Bob requests full manifest; Carol (compact-only) must ignore it, Alice serves gzipped chunks over ctrl backpressure.
	got, err := bob.FetchFullManifest(ctx, room.RoomID, manifest.ShareID)
	if err != nil {
		t.Fatalf("FetchFullManifest failed on %d-byte incompressible manifest: %v", len(fullJSON), err)
	}
	if len(got.PieceHashes) != pieceCount || got.ManifestHash != manifest.ManifestHash {
		t.Fatalf("manifest mismatch: got %d pieces hash=%s, want %d hash=%s", len(got.PieceHashes), got.ManifestHash, pieceCount, manifest.ManifestHash)
	}
}

func TestMesh_SharedUDPMuxAndManifestActivityTimeout(t *testing.T) {
	ctx, cancel, alice, bob, room := setupTwoPeerRoomForWatcher(t)
	defer cancel()
	defer alice.Stop()
	defer bob.Stop()

	if alice.mesh.LocalUDPPort() <= 0 {
		t.Fatalf("expected alice shared UDP mux port > 0, got %d", alice.mesh.LocalUDPPort())
	}
	if bob.mesh.LocalUDPPort() <= 0 {
		t.Fatalf("expected bob shared UDP mux port > 0, got %d", bob.mesh.LocalUDPPort())
	}

	// Build a signed synthetic manifest (> 200 KiB incompressible) to exercise chunked send dedup + progress reset.
	const pieceCount = 2600
	const pieceSize int64 = 1024 * 1024
	pieceHashes := make([]string, pieceCount)
	var rnd [32]byte
	for i := 0; i < pieceCount; i++ {
		_, _ = rand.Read(rnd[:])
		pieceHashes[i] = hex.EncodeToString(rnd[:])
	}
	files := []ShareFileEntry{
		{RelPath: "data/archive.pak", Size: pieceSize * pieceCount, BLAKE3: pieceHashes[0]},
	}
	now := time.Now().Unix()
	manifest := &SharedFolderManifest{
		ShareID:      uuid.NewString(),
		RoomID:       room.RoomID,
		OwnerPeerID:  alice.id.PeerID,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(alice.id.SignPub),
		ManifestHash: computeManifestHash(files, pieceSize, pieceHashes),
		Title:        "Mux Dedup Share",
		TotalBytes:   pieceSize * pieceCount,
		FileCount:    len(files),
		PieceSize:    pieceSize,
		PieceCount:   pieceCount,
		PieceHashes:  pieceHashes,
		Files:        files,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(alice.id.SignPriv, shareManifestSignBytes(manifest)))
	fullJSON, _ := json.Marshal(manifest)
	compactJSON, _ := json.Marshal(manifest.CompactCopy())

	if err := alice.db.UpsertCommunityShare(database.CommunityShareRecord{
		ShareID:      manifest.ShareID,
		RoomID:       room.RoomID,
		OwnerPeerID:  alice.id.PeerID,
		ManifestHash: manifest.ManifestHash,
		Title:        manifest.Title,
		TotalBytes:   manifest.TotalBytes,
		FileCount:    manifest.FileCount,
		ManifestJSON: string(fullJSON),
		LocalPath:    t.TempDir(),
		IsSeeding:    true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}); err != nil {
		t.Fatal(err)
	}
	alice.mesh.BroadcastCtrl(room.RendezvousID, CtrlMessage{
		Type:         "share_announce",
		RoomID:       room.RoomID,
		ShareID:      manifest.ShareID,
		ManifestHash: manifest.ManifestHash,
		ShareJSON:    compactJSON,
		IsSeeding:    true,
	}, "")
	waitUntil(t, 10*time.Second, "bob receives compact share", func() bool {
		s, _ := bob.db.GetCommunityShare(manifest.ShareID)
		return s != nil
	})

	// Fire 5 duplicate manifest requests simultaneously; Alice must deduplicate and Bob must receive cleanly.
	req := CtrlMessage{
		Type:         "share_manifest_req",
		RoomID:       room.RoomID,
		ShareID:      manifest.ShareID,
		ManifestHash: manifest.ManifestHash,
	}
	for i := 0; i < 4; i++ {
		_ = bob.mesh.SendCtrl(alice.id.PeerID, req)
	}
	got, err := bob.FetchFullManifest(ctx, room.RoomID, manifest.ShareID)
	if err != nil {
		t.Fatalf("FetchFullManifest failed with duplicate requests: %v", err)
	}
	if got.ManifestHash != manifest.ManifestHash || len(got.PieceHashes) != pieceCount {
		t.Fatalf("manifest mismatch: got %d pieces hash=%s", len(got.PieceHashes), got.ManifestHash)
	}
}
