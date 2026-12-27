package community

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/metadata"
	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/zeebo/blake3"
)

func TestShareIndexing_EdgeCasesAndMetadata(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var sawDone bool
	svc, err := newCommunityService(dir, db, cfgMgr, metadata.NewSteamService(db), func(name string, data ...any) {
		if name == "community:index:progress" && len(data) > 0 {
			if ev, ok := data[0].(IndexProgressEvent); ok && ev.Done && ev.ProgressPercent == 100 {
				mu.Lock()
				sawDone = true
				mu.Unlock()
			}
		}
	}, testMeshFactory(t))
	if err != nil {
		t.Fatal(err)
	}

	room, err := svc.CreateRoom(CreateRoomRequest{Title: "Index Edge Cases"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// 1. Empty directory must be rejected.
	emptyDir := t.TempDir()
	if _, err := svc.IndexAndPublishFolder(ctx, CreateShareRequest{RoomID: room.RoomID, LocalPath: emptyDir}); err == nil {
		t.Fatal("expected empty directory to be rejected")
	}

	// 2. Regular file path must be rejected.
	regFile := filepath.Join(t.TempDir(), "file.bin")
	_ = os.WriteFile(regFile, []byte("hello"), 0644)
	if _, err := svc.IndexAndPublishFolder(ctx, CreateShareRequest{RoomID: room.RoomID, LocalPath: regFile}); err == nil {
		t.Fatal("expected regular file path to be rejected")
	}

	// 3. Valid folder with zero-byte file, deeply nested dir, Cyrillic names, and .ducke.p2p.state.
	srcDir := t.TempDir()
	nested := filepath.Join(srcDir, "Р СѓСЃРёС„РёРєР°С‚РѕСЂ", "deep", "nested")
	_ = os.MkdirAll(nested, 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "empty.txt"), []byte{}, 0644)
	_ = os.WriteFile(filepath.Join(nested, "РРЅСЃС‚СЂСѓРєС†РёСЏ.txt"), []byte("Р—Р°РїСѓСЃРє РёРіСЂС‹"), 0644)
	bigData := make([]byte, 600*1024)
	_, _ = rand.Read(bigData)
	_ = os.WriteFile(filepath.Join(srcDir, "data.pak"), bigData, 0644)
	_ = os.WriteFile(filepath.Join(srcDir, stateFileName), []byte(`{"ignored":true}`), 0644)

	// 4. Oversized custom cover (> 512 KiB) must be rejected.
	badCover := filepath.Join(t.TempDir(), "big_cover.png")
	_ = os.WriteFile(badCover, make([]byte, MaxCoverImageBytes+1), 0644)
	if _, err := svc.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "BadCover", CustomCoverPath: badCover,
	}); err == nil {
		t.Fatal("expected oversized cover (> 512 KiB) to be rejected")
	}

	// 5. Valid custom cover (<= 512 KiB) succeeds.
	goodCoverBytes := makeTestPNG(t, 64, 64)
	goodCover := filepath.Join(t.TempDir(), "cover.png")
	_ = os.WriteFile(goodCover, goodCoverBytes, 0644)

	dto, err := svc.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:          room.RoomID,
		LocalPath:       srcDir,
		Title:           "РЎР±РѕСЂРєР° СЃ СЂСѓСЃРёС„РёРєР°С‚РѕСЂРѕРј",
		Description:     "РџРѕР»РЅРѕРµ РѕРїРёСЃР°РЅРёРµ",
		Version:         "v2.1",
		Tags:            []string{"Portable", "portable", "Mods", "   ", "a,b"},
		CustomCoverPath: goodCover,
	})
	if err != nil {
		t.Fatalf("IndexAndPublishFolder failed: %v", err)
	}
	if dto.FileCount != 3 {
		t.Fatalf("expected 3 files (.ducke.p2p.state excluded), got %d", dto.FileCount)
	}
	if len(dto.Tags) != 2 {
		t.Fatalf("expected deduplicated/cleaned tags [Portable Mods], got %+v", dto.Tags)
	}
	if dto.CustomCoverHash == "" {
		t.Fatal("expected custom cover hash to be populated")
	}
	mu.Lock()
	gotDone := sawDone
	mu.Unlock()
	if !gotDone {
		t.Fatal("expected community:index:progress Done=true event")
	}

	// 6. Verify manifest integrity, CompactCopy, and tamper rejection.
	rec, _ := db.GetCommunityShare(dto.ShareID)
	var m SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &m); err != nil {
		t.Fatal(err)
	}
	if err := VerifyShareManifest(&m, true); err != nil {
		t.Fatalf("VerifyShareManifest(full) failed: %v", err)
	}
	compact := m.CompactCopy()
	if len(compact.PieceHashes) != 0 {
		t.Fatal("expected CompactCopy to omit PieceHashes")
	}
	if err := VerifyShareManifest(compact, false); err != nil {
		t.Fatalf("VerifyShareManifest(compact) failed: %v", err)
	}

	tamperedTitle := m
	tamperedTitle.Title = "Hacked"
	if err := VerifyShareManifest(&tamperedTitle, true); err == nil {
		t.Fatal("expected tampered Title to fail verification")
	}
	tamperedPiece := m
	tamperedPiece.PieceHashes = append([]string(nil), m.PieceHashes...)
	tamperedPiece.PieceHashes[0] = "deadbeef"
	if err := VerifyShareManifest(&tamperedPiece, true); err == nil {
		t.Fatal("expected tampered PieceHashes to fail verification")
	}
	tamperedPath := m
	tamperedPath.Files = append([]ShareFileEntry(nil), m.Files...)
	tamperedPath.Files[0].RelPath = "../evil.exe"
	if err := VerifyShareManifest(&tamperedPath, true); err == nil {
		t.Fatal("expected traversal RelPath in manifest to fail verification")
	}
}

func TestShareUpdateSearchAndSteamMetadata(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	aliceDir := t.TempDir()
	aliceDB, _ := database.InitDB(aliceDir)
	defer aliceDB.Close()
	aliceCfg, _ := config.NewConfigManager(aliceDir)
	s := aliceCfg.GetSettings()
	s.Community.Enabled = true
	s.Community.Nickname = "Alice"
	s.Community.ActiveSignalingURL = wsURL
	s.Community.SignalingServers = []string{wsURL}
	s.Community.AllowTurnFallback = false
	_ = aliceCfg.SaveSettings(s)
	alice, err := newCommunityService(aliceDir, aliceDB, aliceCfg, metadata.NewSteamService(aliceDB), nil, testMeshFactory(t))
	if err != nil {
		t.Fatal(err)
	}
	bob := makeTestService(t, "Bob", wsURL)

	// Seed cached Steam metadata for appID 413150.
	_ = aliceDB.SaveSteamMetadata(database.SteamMetadata{
		AppID:        413150,
		Title:        "Stardew Valley",
		CapsuleImage: "https://cdn.example.com/capsule.jpg",
		HeaderImage:  "https://cdn.example.com/header.jpg",
		CachedAt:     time.Now().Unix(),
	})

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Search Room"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	dir1 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir1, "sv.bin"), []byte("stardew"), 0644)
	sh1, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: dir1, Title: "Stardew Valley Co-op", Description: "РЎР±РѕСЂРєР° СЃ РјРѕРґР°РјРё", Version: "v1.6.15", Tags: []string{"coop", "mods"}, SteamAppID: 413150,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sh1.SteamCapsuleURL != "https://cdn.example.com/capsule.jpg" || sh1.SteamHeaderURL != "https://cdn.example.com/header.jpg" {
		t.Fatalf("expected Steam URLs populated from cache, got capsule=%q header=%q", sh1.SteamCapsuleURL, sh1.SteamHeaderURL)
	}

	dir2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir2, "dk.bin"), []byte("duckgame"), 0644)
	_, err = alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: dir2, Title: "Duck Arena", Description: "Portable archive", Version: "v2.0", Tags: []string{"portable", "arcade"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Search by Cyrillic description, version, and tag.
	if res, _ := alice.SearchRoomShares(room.RoomID, "РјРѕРґР°РјРё", ""); len(res) != 1 || res[0].ShareID != sh1.ShareID {
		t.Fatalf("expected Cyrillic description match for sh1, got %+v", res)
	}
	if res, _ := alice.SearchRoomShares(room.RoomID, "v2.0", ""); len(res) != 1 || res[0].Title != "Duck Arena" {
		t.Fatalf("expected version match for Duck Arena, got %+v", res)
	}
	if res, _ := alice.SearchRoomShares(room.RoomID, "", "PORTABLE"); len(res) != 1 || res[0].Title != "Duck Arena" {
		t.Fatalf("expected tag match for portable, got %+v", res)
	}

	waitUntil(t, 10*time.Second, "bob receives both shares", func() bool {
		l, _ := bob.GetRoomShares(room.RoomID)
		return len(l) == 2
	})

	// Non-owner Bob cannot edit Alice's share.
	if _, err := bob.UpdateSharedFolder(UpdateShareRequest{ShareID: sh1.ShareID, RoomID: room.RoomID, Title: "Hijacked"}); err == nil {
		t.Fatal("expected non-owner UpdateSharedFolder to fail")
	}

	// Owner Alice updates share -> Bob receives updated title/version.
	if _, err := alice.UpdateSharedFolder(UpdateShareRequest{
		ShareID: sh1.ShareID, RoomID: room.RoomID, Title: "Stardew Valley Updated", Description: "New notes", Version: "v1.6.16", Tags: []string{"coop"}, SteamAppID: 413150,
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives updated share metadata", func() bool {
		s, _ := bob.db.GetCommunityShare(sh1.ShareID)
		return s != nil && s.Title == "Stardew Valley Updated" && s.Version == "v1.6.16"
	})
}

func TestDownload_RealDownloadManagerE2EAndCustomCover(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "DM E2E"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// Multi-file folder with zero-byte file, Cyrillic name, 1.2 MiB data, and custom cover.
	srcDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcDir, "РњРѕРґС‹"), 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "placeholder.empty"), []byte{}, 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "РњРѕРґС‹", "РћРїРёСЃР°РЅРёРµ.txt"), []byte("РўРµСЃС‚РѕРІС‹Р№ РјРѕРґ"), 0644)
	bin := make([]byte, 1200*1024)
	_, _ = rand.Read(bin)
	_ = os.WriteFile(filepath.Join(srcDir, "game.dat"), bin, 0644)

	coverBytes := makeTestPNG(t, 64, 64)
	coverPath := filepath.Join(t.TempDir(), "cover.png")
	_ = os.WriteFile(coverPath, coverBytes, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Full DM Game", CustomCoverPath: coverPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob gets share announce", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Fetch custom cover over WebRTC media DataChannel.
	gotCover, err := bob.FetchMedia(shareDTO.CustomCoverHash, 8*time.Second)
	if err != nil || !bytes.Equal(gotCover, coverBytes) {
		t.Fatalf("custom cover P2P fetch mismatch: err=%v len=%d", err, len(gotCover))
	}

	// Download via real DownloadManager.
	destRoot := t.TempDir()
	taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      shareDTO.ShareID,
		ManifestHash: shareDTO.ManifestHash,
		Title:        shareDTO.Title,
		TotalBytes:   shareDTO.TotalBytes,
		FileCount:    shareDTO.FileCount,
		DestDir:      destRoot,
	})
	if err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 20*time.Second, "real DownloadManager completes P2P download", func() bool {
		rec, _ := bob.db.GetDownloadRecord(taskID)
		return rec != nil && rec.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bob.db.GetDownloadRecord(taskID)
	if !rec.IsP2P || rec.DownloadedBytes != shareDTO.TotalBytes {
		t.Fatalf("unexpected completed DownloadRecord: %+v", rec)
	}
	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("downloaded folder BLAKE3 verification failed: %v", err)
	}
}

func TestDownload_MidTransferPauseAndResumeRealWebRTC(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Pause Resume"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// 3 MiB file (6 pieces of 512 KiB).
	srcDir := t.TempDir()
	data := make([]byte, 3*1024*1024)
	_, _ = rand.Read(data)
	_ = os.WriteFile(filepath.Join(srcDir, "archive.bin"), data, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Big Archive",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob gets share announce", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Throttle Alice so we reliably pause mid-transfer after >= 1 piece.
	alice.TransferEngine().UpdateUploadLimit(400)

	bobDest := t.TempDir()
	pauseCtx, pauseCancel := context.WithCancel(ctx)
	var pausedOnce sync.Once
	err = bob.TransferEngine().DownloadShare(pauseCtx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, func(upd downloader.P2PProgressUpdate) {
		if upd.DownloadedBytes >= 512*1024 && upd.DownloadedBytes < upd.TotalBytes {
			pausedOnce.Do(pauseCancel)
		}
	})
	if err == nil {
		t.Log("transfer finished before pause triggered; verifying manifest anyway")
	} else {
		// Verify resume state exists with partial progress.
		stBytes, rerr := os.ReadFile(filepath.Join(bobDest, stateFileName))
		if rerr != nil {
			t.Fatalf("expected .ducke.p2p.state saved on pause: %v", rerr)
		}
		var st p2pDownloadState
		if err := json.Unmarshal(stBytes, &st); err != nil {
			t.Fatal(err)
		}
		doneCount := 0
		for _, v := range st.Completed {
			if v == 1 {
				doneCount++
			}
		}
		if doneCount == 0 || doneCount == st.PieceCount {
			t.Fatalf("expected partial completed pieces in state, got %d/%d", doneCount, st.PieceCount)
		}
	}

	// Lift throttle and resume to 100%.
	alice.TransferEngine().UpdateUploadLimit(0)
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("resumed download failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bobDest, stateFileName)); !os.IsNotExist(err) {
		t.Fatal("expected .ducke.p2p.state deleted after resumed completion")
	}
	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("resumed folder verification failed: %v", err)
	}
}

func TestDownload_SeederHandoffWhenAuthorStopsSeeding(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	waitUntil(t, 10*time.Second, "alice & bob connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Handoff"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "alice & bob mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	srcDir := t.TempDir()
	bin := make([]byte, 1100*1024)
	_, _ = rand.Read(bin)
	_ = os.WriteFile(filepath.Join(srcDir, "payload.bin"), bin, 0644)
	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Handoff Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Bob downloads 100% and auto-seeds.
	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob download failed: %v", err)
	}

	// Author Alice stops seeding completely.
	alice.TransferEngine().UnregisterLocalSeeder(shareDTO.ManifestHash)
	_ = alice.db.SetShareSeeding(shareDTO.ShareID, false, "")

	// Carol joins later and downloads solely from Bob!
	carol.Start(ctx)
	defer carol.Stop()
	waitUntil(t, 10*time.Second, "carol connected to signal", func() bool {
		sc, _, _, _ := carol.signal.State()
		return sc == StateConnected
	})
	_, _ = carol.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "carol connects to bob and sees share", func() bool {
		s, _ := carol.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil && carol.mesh.IsPeerConnected(bob.id.PeerID)
	})

	carolDest := t.TempDir()
	if err := carol.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, carolDest, nil, nil); err != nil {
		t.Fatalf("carol handoff download from Bob failed: %v", err)
	}
	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(carolDest, &m); err != nil {
		t.Fatalf("carol handoff verification failed: %v", err)
	}
}

func TestDownload_CorruptedPieceRejectedAndRetried(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Corrupt Piece"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	srcDir := t.TempDir()
	bin := make([]byte, 700*1024)
	_, _ = rand.Read(bin)
	_ = os.WriteFile(filepath.Join(srcDir, "safe.bin"), bin, 0644)
	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Integrity Test",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob gets share announce", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Inject a bogus corrupted piece delivery as soon as DownloadShare registers the active job.
	go func() {
		for i := 0; i < 50; i++ {
			bob.TransferEngine().mu.RLock()
			job := bob.TransferEngine().activeJobs[shareDTO.ManifestHash]
			bob.TransferEngine().mu.RUnlock()
			if job != nil {
				select {
				case job.pieceCh <- pieceDelivery{pieceIdx: 0, parts: [][]byte{bytes.Repeat([]byte{0xDE}, 64)}, totalSize: 64}:
				default:
				}
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	}()

	bobDest := t.TempDir()
	dlCtx, dlCancel := context.WithTimeout(ctx, 8*time.Second)
	defer dlCancel()
	if err := bob.TransferEngine().DownloadShare(dlCtx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, func(upd downloader.P2PProgressUpdate) {
		t.Logf("progress: %d/%d seeds=%d note=%q", upd.DownloadedBytes, upd.TotalBytes, upd.Seeds, upd.StatusNote)
	}); err != nil {
		t.Fatalf("expected download to survive corrupted piece and complete: %v", err)
	}
	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("integrity verification failed after corrupt injection: %v", err)
	}
}

func refHashRawFiles(rawFiles []rawShareFile, pieceSize int64) ([]ShareFileEntry, []string) {
	var files []ShareFileEntry
	var pieceHashes []string
	var stream []byte
	for _, rf := range rawFiles {
		b, err := os.ReadFile(rf.absPath)
		if err != nil {
			panic(err)
		}
		sum := blake3.Sum256(b)
		files = append(files, ShareFileEntry{
			RelPath: rf.relPath,
			Size:    int64(len(b)),
			BLAKE3:  hex.EncodeToString(sum[:]),
		})
		stream = append(stream, b...)
	}
	for off := int64(0); off < int64(len(stream)); off += pieceSize {
		end := off + pieceSize
		if end > int64(len(stream)) {
			end = int64(len(stream))
		}
		sum := blake3.Sum256(stream[off:end])
		pieceHashes = append(pieceHashes, hex.EncodeToString(sum[:]))
	}
	if len(stream) == 0 {
		pieceHashes = []string{}
	}
	return files, pieceHashes
}

func TestHashRawFiles_MatchesSequentialReference(t *testing.T) {
	const pieceSize = 512 * 1024

	writeTestFile := func(dir, rel string, size int) rawShareFile {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0755)
		b := make([]byte, size)
		if size > 0 {
			_, _ = rand.Read(b)
		}
		if err := os.WriteFile(p, b, 0644); err != nil {
			t.Fatal(err)
		}
		return rawShareFile{absPath: p, relPath: rel, size: int64(size)}
	}

	t.Run("mixed_and_exact_multiple_mid", func(t *testing.T) {
		dir := t.TempDir()
		raw := []rawShareFile{
			writeTestFile(dir, "00_empty.bin", 0),
			writeTestFile(dir, "01_tiny.txt", 17),
			writeTestFile(dir, "02_exact_two_pieces.bin", 2*pieceSize),
			writeTestFile(dir, "03_cross_boundary.bin", 700*1024),
			writeTestFile(dir, "04_empty_mid.bin", 0),
			writeTestFile(dir, "05_tail.bin", 12345),
		}
		sort.Slice(raw, func(i, j int) bool { return raw[i].relPath < raw[j].relPath })
		var total int64
		for _, rf := range raw {
			total += rf.size
		}
		gotFiles, gotPieces, err := hashRawFiles(context.Background(), raw, total, pieceSize, nil)
		if err != nil {
			t.Fatal(err)
		}
		wantFiles, wantPieces := refHashRawFiles(raw, pieceSize)
		if len(gotFiles) != len(wantFiles) {
			t.Fatalf("file count mismatch: got %d want %d", len(gotFiles), len(wantFiles))
		}
		for i := range wantFiles {
			if gotFiles[i] != wantFiles[i] {
				t.Fatalf("file[%d] mismatch:\n got=%+v\nwant=%+v", i, gotFiles[i], wantFiles[i])
			}
		}
		if len(gotPieces) != len(wantPieces) {
			t.Fatalf("piece count mismatch: got %d want %d", len(gotPieces), len(wantPieces))
		}
		for i := range wantPieces {
			if gotPieces[i] != wantPieces[i] {
				t.Fatalf("piece[%d] mismatch: got=%s want=%s", i, gotPieces[i], wantPieces[i])
			}
		}
	})

	t.Run("trailing_exact_piece_boundary", func(t *testing.T) {
		dir := t.TempDir()
		raw := []rawShareFile{
			writeTestFile(dir, "a_half.bin", pieceSize/2),
			writeTestFile(dir, "b_exact_end.bin", pieceSize/2),
		}
		sort.Slice(raw, func(i, j int) bool { return raw[i].relPath < raw[j].relPath })
		var total int64
		for _, rf := range raw {
			total += rf.size
		}
		gotFiles, gotPieces, err := hashRawFiles(context.Background(), raw, total, pieceSize, nil)
		if err != nil {
			t.Fatal(err)
		}
		wantFiles, wantPieces := refHashRawFiles(raw, pieceSize)
		for i := range wantFiles {
			if gotFiles[i] != wantFiles[i] {
				t.Fatalf("file[%d] mismatch:\n got=%+v\nwant=%+v", i, gotFiles[i], wantFiles[i])
			}
		}
		if len(gotPieces) != len(wantPieces) || gotPieces[0] != wantPieces[0] {
			t.Fatalf("piece mismatch: got=%v want=%v", gotPieces, wantPieces)
		}
	})
}

func BenchmarkHashRawFiles_64MiB(b *testing.B) {
	dir := b.TempDir()
	const fileSize = 16 << 20 // 4 x 16 MiB = 64 MiB
	const numFiles = 4
	raw := make([]rawShareFile, numFiles)
	var total int64
	buf := make([]byte, fileSize)
	for i := 0; i < numFiles; i++ {
		_, _ = rand.Read(buf)
		rel := fmt.Sprintf("pak_%02d.bin", i)
		p := filepath.Join(dir, rel)
		if err := os.WriteFile(p, buf, 0644); err != nil {
			b.Fatal(err)
		}
		raw[i] = rawShareFile{absPath: p, relPath: rel, size: fileSize}
		total += fileSize
	}
	pieceSize := choosePieceSize(total)
	b.SetBytes(total)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := hashRawFiles(context.Background(), raw, total, pieceSize, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func TestBackgroundIndexTaskAndUploadTracking(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Activity Tab Test"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// 1. Background indexing completes and clears cleanly.
	srcDir := t.TempDir()
	data := make([]byte, 1200*1024)
	_, _ = rand.Read(data)
	_ = os.WriteFile(filepath.Join(srcDir, "payload.bin"), data, 0644)

	task, err := alice.StartIndexAndPublishFolder(CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "BgIndexed",
	})
	if err != nil {
		t.Fatalf("StartIndexAndPublishFolder failed: %v", err)
	}
	var doneTask IndexTaskDTO
	waitUntil(t, 10*time.Second, "background index task done", func() bool {
		for _, it := range alice.GetIndexTasks(room.RoomID) {
			if it.TaskID == task.TaskID && it.Status == "done" && it.ShareID != "" {
				doneTask = it
				return true
			}
		}
		return false
	})

	// 2. Live outgoing upload tracking when Bob downloads Alice's share.
	waitUntil(t, 10*time.Second, "bob sees announced share", func() bool {
		s, _ := bob.db.GetCommunityShare(doneTask.ShareID)
		return s != nil
	})
	bobShare, _ := bob.db.GetCommunityShare(doneTask.ShareID)
	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, bobShare.ShareID, bobShare.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob download failed: %v", err)
	}
	waitUntil(t, 5*time.Second, "alice records upload session for bob", func() bool {
		for _, u := range alice.GetRoomUploads(room.RoomID) {
			if u.PeerID == bob.id.PeerID && u.ShareID == doneTask.ShareID && u.UploadedBytes > 0 && u.PiecesServed == u.TotalPieces {
				return true
			}
		}
		return false
	})

	// 3. Cancel an in-flight background indexing task cleanly.
	cancelDir := t.TempDir()
	big := make([]byte, 32*1024*1024)
	_ = os.WriteFile(filepath.Join(cancelDir, "big.bin"), big, 0644)
	cTask, err := alice.StartIndexAndPublishFolder(CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: cancelDir,
		Title:     "ToCancel",
	})
	if err != nil {
		t.Fatalf("StartIndexAndPublishFolder (cancel) failed: %v", err)
	}
	if err := alice.CancelIndexTask(cTask.TaskID); err != nil {
		t.Fatalf("CancelIndexTask failed: %v", err)
	}
	foundCancelled := false
	for _, it := range alice.GetIndexTasks(room.RoomID) {
		if it.TaskID == cTask.TaskID && it.Status == "cancelled" {
			foundCancelled = true
		}
	}
	if !foundCancelled {
		t.Fatal("expected cancelled task status")
	}

	// 4. Clear finished tasks removes both done and cancelled entries.
	alice.ClearFinishedIndexTasks(room.RoomID)
	if rem := alice.GetIndexTasks(room.RoomID); len(rem) != 0 {
		t.Fatalf("expected 0 tasks after ClearFinishedIndexTasks, got %d", len(rem))
	}
}

func TestNonSeederNotCountedAsSeederAfterShareListSync(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Seeder Count Fix"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	srcDir := t.TempDir()
	buf := make([]byte, 1024*1024)
	_, _ = rand.Read(buf)
	_ = os.WriteFile(filepath.Join(srcDir, "game.pak"), buf, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "AliceOnly",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Bob receives the share metadata without downloading or seeding it.
	waitUntil(t, 10*time.Second, "bob receives share metadata", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Simulate share_list_req from Alice to Bob: Bob echoes back share_announce with IsSeeding=false.
	if err := alice.mesh.SendCtrl(bob.id.PeerID, CtrlMessage{Type: "share_list_req", RoomID: room.RoomID}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	aliceShares, err := alice.GetRoomShares(room.RoomID)
	if err != nil || len(aliceShares) != 1 {
		t.Fatalf("expected 1 share on Alice, got %d (err=%v)", len(aliceShares), err)
	}
	if aliceShares[0].OnlineSeeders != 1 || len(aliceShares[0].SeederPeerIDs) != 1 || aliceShares[0].SeederPeerIDs[0] != alice.id.PeerID {
		t.Fatalf("Alice must only see herself as seeder, got %+v", aliceShares[0].SeederPeerIDs)
	}

	bobShares, err := bob.GetRoomShares(room.RoomID)
	if err != nil || len(bobShares) != 1 {
		t.Fatalf("expected 1 share on Bob, got %d (err=%v)", len(bobShares), err)
	}
	if bobShares[0].OnlineSeeders != 1 || len(bobShares[0].SeederPeerIDs) != 1 || bobShares[0].SeederPeerIDs[0] != alice.id.PeerID {
		t.Fatalf("Bob must only see Alice as seeder, got %+v", bobShares[0].SeederPeerIDs)
	}

	// Alice stops seeding -> Bob must immediately see 0 seeders.
	if err := alice.SetShareSeeding(shareDTO.ShareID, false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, "bob sees 0 seeders after alice stops seeding", func() bool {
		list, _ := bob.GetRoomShares(room.RoomID)
		return len(list) == 1 && list[0].OnlineSeeders == 0
	})
}

func TestDownload_PipelinedThroughputMultiMB(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Throughput Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	srcDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcDir, "pak"), 0755)
	f1 := make([]byte, 5*1024*1024)
	f2 := make([]byte, 3*1024*1024)
	_, _ = rand.Read(f1)
	_, _ = rand.Read(f2)
	_ = os.WriteFile(filepath.Join(srcDir, "main.bin"), f1, 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "pak", "extra.dat"), f2, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Throughput 8MB",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	bobDest := t.TempDir()
	start := time.Now()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob download failed: %v", err)
	}
	elapsed := time.Since(start)
	mbps := float64(shareDTO.TotalBytes) / (1024 * 1024) / elapsed.Seconds()
	t.Logf("Downloaded %.1f MiB in %v (%.2f MiB/s)", float64(shareDTO.TotalBytes)/(1024*1024), elapsed, mbps)

	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("integrity verification failed: %v", err)
	}
}

func TestSeederPipeDeduplicationAndCleanup(t *testing.T) {
	te := &TransferEngine{
		peerSenders: make(map[string]*peerUploadPipe),
	}
	pCtx, pCancel := context.WithCancel(context.Background())
	pipe := &peerUploadPipe{
		peerID: "peer-dedup",
		reqCh:  make(chan pieceServeReq, 64),
		prepCh: make(chan preparedPiece, 4),
		queued: make(map[string]uint32),
		ctx:    pCtx,
		cancel: pCancel,
		stopCh: make(chan struct{}),
	}
	te.peerSenders[pipe.peerID] = pipe

	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	te.enqueuePieceServe(pipe.peerID, hash, 7, 1)
	te.enqueuePieceServe(pipe.peerID, hash, 7, 2)
	te.enqueuePieceServe(pipe.peerID, hash, 7, 3)
	te.enqueuePieceServe(pipe.peerID, hash, 8, 4)

	if got := len(pipe.reqCh); got != 2 {
		t.Fatalf("expected 2 deduplicated entries in reqCh, got %d", got)
	}
	key7 := pieceDedupKey(hash, 7)
	pipe.dedupMu.Lock()
	latestReqID := pipe.queued[key7]
	pipe.dedupMu.Unlock()
	if latestReqID != 3 {
		t.Fatalf("expected latest reqID=3 for piece 7, got %d", latestReqID)
	}

	te.removeUploadPipe(pipe)
	te.sendMu.Lock()
	_, exists := te.peerSenders[pipe.peerID]
	te.sendMu.Unlock()
	if exists {
		t.Fatal("expected pipe to be removed from peerSenders")
	}
	select {
	case <-pipe.stopCh:
	default:
		t.Fatal("expected stopCh to be closed after removeUploadPipe")
	}
}

func TestDownloadShareContinuousWireBytesAndNoTimeoutStorm(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Slow WAN Telemetry"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// Throttle Alice upload to 250 KB/s so each 512 KiB piece takes ~2s (simulating slow WAN).
	alice.TransferEngine().UpdateUploadLimit(250)

	srcDir := t.TempDir()
	payload := make([]byte, 1536*1024) // 1.5 MiB = 3 x 512 KiB pieces
	_, _ = rand.Read(payload)
	if err := os.WriteFile(filepath.Join(srcDir, "slow.bin"), payload, 0644); err != nil {
		t.Fatal(err)
	}

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "SlowShare",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	var mu sync.Mutex
	sawMidPieceWire := false
	var lastWire int64
	wireMonotonic := true

	bobDest := t.TempDir()
	err = bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, func(upd downloader.P2PProgressUpdate) {
		mu.Lock()
		defer mu.Unlock()
		if upd.WireBytes < lastWire {
			wireMonotonic = false
		}
		lastWire = upd.WireBytes
		if upd.WireBytes > upd.DownloadedBytes {
			sawMidPieceWire = true
		}
	})
	if err != nil {
		t.Fatalf("slow WAN download failed: %v", err)
	}

	mu.Lock()
	gotMid := sawMidPieceWire
	gotMono := wireMonotonic
	gotWire := lastWire
	mu.Unlock()

	if !gotMono {
		t.Fatal("expected WireBytes to be monotonically non-decreasing")
	}
	if !gotMid {
		t.Fatal("expected intermediate WireBytes > DownloadedBytes while pieces were in flight")
	}
	if gotWire < int64(len(payload)) {
		t.Fatalf("expected final WireBytes >= %d, got %d", len(payload), gotWire)
	}

	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("integrity verification failed: %v", err)
	}
}

func TestDownload_HighRTTAndLossThroughput(t *testing.T) {
	router, err := vnet.NewRouter(&vnet.RouterConfig{
		CIDR:          "10.42.0.0/24",
		QueueSize:     16384,
		MinDelay:      80 * time.Millisecond, // 160 ms RTT
		LoggerFactory: logging.NewDefaultLoggerFactory(),
	})
	if err != nil {
		t.Fatal(err)
	}
	netA, err := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{"10.42.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	netB, err := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{"10.42.0.2"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := router.AddNet(netA); err != nil {
		t.Fatal(err)
	}
	if err := router.AddNet(netB); err != nil {
		t.Fatal(err)
	}
	rng := mrand.New(mrand.NewSource(42))
	var filterMu sync.Mutex
	var dropped, total int
	router.AddChunkFilter(func(c vnet.Chunk) bool {
		filterMu.Lock()
		total++
		keep := rng.Float64() >= 0.003 // 0.3% packet loss
		if !keep {
			dropped++
		}
		filterMu.Unlock()
		return keep
	})
	if err := router.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = router.Stop() }()

	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "AliceWAN", wsURL)
	bob := makeTestService(t, "BobWAN", wsURL)
	cbA := alice.mesh.cb
	cbA.customNet = netA
	alice.mesh.Close()
	alice.mesh = NewMeshManager(alice.id.PeerID, cbA)
	cbB := bob.mesh.cb
	cbB.customNet = netB
	bob.mesh.Close()
	bob.mesh = NewMeshManager(bob.id.PeerID, cbB)

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 15*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "HighRTT Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 20*time.Second, "vnet mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	const payloadSize = 8 * 1024 * 1024
	srcDir := t.TempDir()
	data := make([]byte, payloadSize)
	_, _ = rand.Read(data)
	if err := os.WriteFile(filepath.Join(srcDir, "wan_payload.bin"), data, 0644); err != nil {
		t.Fatal(err)
	}
	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "HighRTT 8MB",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	bobDest := t.TempDir()
	dlCtx, dlCancel := context.WithTimeout(ctx, 30*time.Second)
	defer dlCancel()
	start := time.Now()
	var sawFile string
	if err := bob.TransferEngine().DownloadShare(dlCtx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, func(upd downloader.P2PProgressUpdate) {
		if upd.CurrentFile != "" {
			sawFile = upd.CurrentFile
		}
	}); err != nil {
		t.Fatalf("high-RTT download failed: %v", err)
	}
	elapsed := time.Since(start)
	mbps := float64(payloadSize) / (1024 * 1024) / elapsed.Seconds()
	t.Logf("160ms RTT 0.3%% loss: 8.0 MiB in %v (%.2f MiB/s), dropped=%d/%d, file=%q",
		elapsed.Round(time.Millisecond), mbps, dropped, total, sawFile)
	if mbps < 2.0 {
		t.Fatalf("expected >= 2.0 MiB/s on 160ms RTT / 0.3%% loss, got %.2f MiB/s", mbps)
	}
	if sawFile != "wan_payload.bin" {
		t.Fatalf("expected CurrentFile=wan_payload.bin, got %q", sawFile)
	}

	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("integrity verification failed: %v", err)
	}
}

func TestDownload_PauseResumeAtomicStateFile(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "AtomicState Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// Throttle Alice so we reliably cancel mid-transfer after >=1 piece completes.
	alice.TransferEngine().UpdateUploadLimit(400)

	srcDir := t.TempDir()
	payload := make([]byte, 3*1024*1024) // 6 x 512 KiB pieces
	_, _ = rand.Read(payload)
	if err := os.WriteFile(filepath.Join(srcDir, "resume.bin"), payload, 0644); err != nil {
		t.Fatal(err)
	}
	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "AtomicResume",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	bobDest := t.TempDir()
	dlCtx, dlCancel := context.WithCancel(ctx)
	err = bob.TransferEngine().DownloadShare(dlCtx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, func(upd downloader.P2PProgressUpdate) {
		if upd.DownloadedBytes >= 512*1024 {
			dlCancel()
		}
	})
	if err == nil {
		t.Fatal("expected first download attempt to be cancelled mid-transfer")
	}

	statePath := filepath.Join(bobDest, stateFileName)
	tmpPath := statePath + ".tmp"
	if _, statErr := os.Stat(statePath); statErr != nil {
		t.Fatalf("expected atomic state file %s to exist after pause: %v", statePath, statErr)
	}
	if _, statErr := os.Stat(tmpPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected no lingering temp state file %s, err=%v", tmpPath, statErr)
	}

	// Unthrottle and resume to completion.
	alice.TransferEngine().UpdateUploadLimit(0)
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("resume download failed: %v", err)
	}
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected state file removed after completion, err=%v", statErr)
	}

	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(bobDest, &m); err != nil {
		t.Fatalf("integrity verification failed after resume: %v", err)
	}
}

func TestRecordUploadChunk_DeduplicatesRetriesAndResetsOnRedownload(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	te := &TransferEngine{
		svc:     &CommunityService{db: db},
		uploads: make(map[string]*uploadTracker),
	}
	manifestHash := "1111111111111111111111111111111111111111111111111111111111111111"
	const pieceSize int64 = 512 * 1024
	const totalBytes int64 = pieceSize*2 + 128*1024 // 3 pieces: 512 KiB, 512 KiB, 128 KiB
	entry := &localSeedEntry{
		roomID: "room-up",
		manifest: &SharedFolderManifest{
			ShareID:      "share-up",
			ManifestHash: manifestHash,
			Title:        "Photocraft",
			PieceSize:    pieceSize,
			TotalBytes:   totalBytes,
			PieceCount:   3,
		},
	}
	peerID := "peer-dl"

	// Send first sub-chunk of piece 0 (mid-piece progress).
	te.recordUploadChunk(entry, peerID, 0, 16384, false)
	ups := te.GetRoomUploads("room-up")
	if len(ups) != 1 || !ups[0].Active {
		t.Fatalf("expected 1 active upload session, got %+v", ups)
	}
	if ups[0].UploadedBytes != 16384 || ups[0].PiecesServed != 0 {
		t.Fatalf("unexpected mid-piece stats: uploaded=%d pieces=%d", ups[0].UploadedBytes, ups[0].PiecesServed)
	}
	if ups[0].SpeedBps <= 0 {
		t.Fatalf("expected positive speedBps, got %d", ups[0].SpeedBps)
	}

	// Simulate piece 0 finishing with +40B AEAD overhead, then being retried 3 times.
	te.recordUploadChunk(entry, peerID, 0, 512*1024-16384+40, true)
	for i := 0; i < 3; i++ {
		te.recordUploadChunk(entry, peerID, 0, 256*1024, false)
		te.recordUploadChunk(entry, peerID, 0, 256*1024+40, true)
	}
	ups = te.GetRoomUploads("room-up")
	if ups[0].UploadedBytes != pieceSize || ups[0].PiecesServed != 1 {
		t.Fatalf("expected deduped piece 0 progress=%d (1 piece), got uploaded=%d pieces=%d",
			pieceSize, ups[0].UploadedBytes, ups[0].PiecesServed)
	}
	if ups[0].SpeedBps <= 0 {
		t.Fatalf("expected live speedBps to stay positive during retries, got %d", ups[0].SpeedBps)
	}

	// Start partial piece 1, then simulate inactivity -> in-flight partial bytes must be cleared.
	te.recordUploadChunk(entry, peerID, 1, 65536, false)
	key := manifestHash + ":" + peerID
	te.uploadMu.Lock()
	te.uploads[key].lastActive = time.Now().Add(-10 * time.Second)
	te.uploadMu.Unlock()

	ups = te.GetRoomUploads("room-up")
	if ups[0].Active {
		t.Fatal("expected inactive upload session")
	}
	if ups[0].UploadedBytes != pieceSize {
		t.Fatalf("expected inactive partial bytes cleared to %d, got %d", pieceSize, ups[0].UploadedBytes)
	}

	// Finish pieces 1 and 2, plus retry piece 2 with overhead. Total must stay exactly totalBytes.
	te.recordUploadChunk(entry, peerID, 1, pieceSize+40, true)
	te.recordUploadChunk(entry, peerID, 2, 128*1024+40, true)
	te.recordUploadChunk(entry, peerID, 2, 128*1024+40, true)
	ups = te.GetRoomUploads("room-up")
	if ups[0].UploadedBytes != totalBytes || ups[0].PiecesServed != 3 {
		t.Fatalf("expected completed upload=%d (3/3), got uploaded=%d pieces=%d",
			totalBytes, ups[0].UploadedBytes, ups[0].PiecesServed)
	}

	// Simulate peer re-downloading the finished share after >4s inactivity -> tracker resets cleanly.
	te.uploadMu.Lock()
	te.uploads[key].lastActive = time.Now().Add(-10 * time.Second)
	te.uploadMu.Unlock()
	te.recordUploadChunk(entry, peerID, 0, 16384, false)
	ups = te.GetRoomUploads("room-up")
	if !ups[0].Active || ups[0].PiecesServed != 0 || ups[0].UploadedBytes != 16384 {
		t.Fatalf("expected reset session on re-download, got %+v", ups[0])
	}
}

func TestDownloadShare_AcceptsEarlierReqIDAndUpdatesPeerLastRecv(t *testing.T) {
	manifestHash := "2222222222222222222222222222222222222222222222222222222222222222"
	roomKey := make([]byte, 32)
	_, _ = rand.Read(roomKey)

	te := &TransferEngine{
		activeJobs: make(map[string]*activeSwarmJob),
	}
	job := &activeSwarmJob{
		manifestHash: manifestHash,
		roomKey:      roomKey,
		pieceCh:      make(chan pieceDelivery, 4),
		activeReqs:   map[uint32]uint32{0: 2}, // simulated retry bumped active reqID to 2
		pieceAsm:     make(map[pieceAsmKey]*pieceAssembler),
		peerLastRecv: make(map[string]time.Time),
	}
	te.activeJobs[manifestHash] = job

	plain := bytes.Repeat([]byte("A"), 20000)
	sealed, err := crypto.EncryptFileChunk(roomKey, manifestHash, 0, plain)
	if err != nil {
		t.Fatal(err)
	}
	half := len(sealed) / 2
	sendSub := func(reqID uint32, subIdx, subTotal int, data []byte) {
		buf := make([]byte, 12+len(data))
		binary.BigEndian.PutUint32(buf[0:4], 0)
		binary.BigEndian.PutUint32(buf[4:8], reqID)
		binary.BigEndian.PutUint16(buf[8:10], uint16(subIdx))
		binary.BigEndian.PutUint16(buf[10:12], uint16(subTotal))
		copy(buf[12:], data)
		te.handleSwarmFrame("seeder-1", encodeSwarmFrame(swarmMsgPieceData, manifestHash, buf))
	}

	// Send first half for older reqID=1, then a partial chunk for reqID=2, then finish reqID=1.
	sendSub(1, 0, 2, sealed[:half])
	job.asmMu.Lock()
	ts1 := job.peerLastRecv["seeder-1"]
	job.asmMu.Unlock()
	if ts1.IsZero() {
		t.Fatal("expected peerLastRecv to update even when reqID differs from activeReqs")
	}

	sendSub(2, 0, 2, []byte("different-inflight-part"))
	sendSub(1, 1, 2, sealed[half:])

	select {
	case del := <-job.pieceCh:
		if del.reqID != 1 || del.pieceIdx != 0 {
			t.Fatalf("expected assembled delivery for piece 0 reqID 1, got piece=%d reqID=%d", del.pieceIdx, del.reqID)
		}
		var joined []byte
		for _, p := range del.parts {
			joined = append(joined, p...)
		}
		gotPlain, derr := crypto.DecryptFileChunk(roomKey, manifestHash, 0, joined)
		if derr != nil || !bytes.Equal(gotPlain, plain) {
			t.Fatalf("expected valid decrypted piece from isolated reqID=1 assembly, err=%v", derr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for earlier reqID piece delivery")
	}

	// Completed piece (removed from activeReqs) still updates peerLastRecv without queueing more data.
	job.asmMu.Lock()
	delete(job.activeReqs, 0)
	prevTs := time.Now().Add(-5 * time.Second)
	job.peerLastRecv["seeder-1"] = prevTs
	job.asmMu.Unlock()
	sendSub(2, 1, 2, sealed[half:])
	job.asmMu.Lock()
	afterTs := job.peerLastRecv["seeder-1"]
	job.asmMu.Unlock()
	if !afterTs.After(prevTs) {
		t.Fatal("expected peerLastRecv to update even after piece removed from activeReqs")
	}
	select {
	case del := <-job.pieceCh:
		t.Fatalf("did not expect piece delivery after removal from activeReqs, got %+v", del)
	default:
	}
}
