package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"github.com/zeebo/blake3"
	_ "modernc.org/sqlite"
)

func TestHandleIncomingMediaDoSProtections(t *testing.T) {
	dir := t.TempDir()
	svc := &CommunityService{
		appDataDir: dir,
		mediaState: mediaState{
			mediaInflight:  make(map[string]*mediaAssembly),
			mediaWaiters:   make(map[string][]chan struct{}),
			mediaRemaining: make(map[string]int),
			mediaScopes:    make(map[string]*mediaScope),
			mediaReqTimes:  make(map[string][]time.Time),
		},
	}

	fakeHash := hex.EncodeToString(blake3.New().Sum(make([]byte, 32)))
	// 1. Unsolicited chunk must be ignored completely (not added to mediaInflight).
	unsolicited, _ := json.Marshal(MediaFrame{
		Type:       "media_chunk",
		Hash:       fakeHash,
		TotalSize:  16,
		ChunkIndex: 0,
		TotalChunk: 1,
		Data:       []byte("hello world 1234"),
	})
	svc.handleIncomingMedia("stranger", unsolicited)
	svc.mediaMu.Lock()
	inflightLen := len(svc.mediaInflight)
	svc.mediaMu.Unlock()
	if inflightLen != 0 {
		t.Fatalf("expected unsolicited media_chunk to be dropped, got %d inflight", inflightLen)
	}

	// 2. Malicious huge TotalSize (2 GiB OOM bomb) must be dropped safely without panic.
	svc.mediaWaitMu.Lock()
	svc.mediaWaiters[fakeHash] = []chan struct{}{make(chan struct{})}
	svc.mediaWaitMu.Unlock()
	bombFrame, _ := json.Marshal(MediaFrame{
		Type:       "media_chunk",
		Hash:       fakeHash,
		TotalSize:  2147483647,
		ChunkIndex: 0,
		TotalChunk: 1,
		Data:       []byte("x"),
	})
	svc.handleIncomingMedia("attacker", bombFrame)
	svc.mediaMu.Lock()
	inflightLen = len(svc.mediaInflight)
	svc.mediaMu.Unlock()
	if inflightLen != 0 {
		t.Fatalf("expected oversized TotalSize frame to be dropped, got %d inflight", inflightLen)
	}
}

func TestMediaScopeDMAuthorization(t *testing.T) {
	id, err := crypto.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &CommunityService{
		id:         id,
		appDataDir: t.TempDir(),
		mediaState: mediaState{
			mediaScopes: make(map[string]*mediaScope),
		},
	}
	dmHash := hex.EncodeToString(blake3.New().Sum(make([]byte, 32)))
	svc.recordMediaScope(dmHash, false, "", "partner-peer")

	if !svc.isPeerAuthorizedForMedia("partner-peer", dmHash) {
		t.Error("expected DM partner to be authorized for DM media hash")
	}
	if svc.isPeerAuthorizedForMedia("intruder-peer", dmHash) {
		t.Error("expected stranger NOT to be authorized for private DM media hash")
	}
}

func TestChatFileManifestSignVerifyAndACL(t *testing.T) {
	dir := t.TempDir()
	id, err := crypto.LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}

	fp := filepath.Join(dir, "notes.txt")
	content := []byte("safe chat file payload for BLAKE3 verification")
	if err := os.WriteFile(fp, content, 0644); err != nil {
		t.Fatal(err)
	}

	insp, err := InspectLocalFile(fp)
	if err != nil || !insp.CanSend || insp.RiskLevel != FileRiskSafe {
		t.Fatalf("unexpected inspection: %+v err=%v", insp, err)
	}

	totalBytes, pieceSize, pieceHashes, fileSum, err := indexSingleFile(context.Background(), fp, nil)
	if err != nil {
		t.Fatalf("indexSingleFile failed: %v", err)
	}
	mHash := computeChatFileManifestHash(insp.SafeName, totalBytes, pieceSize, pieceHashes)
	m := &ChatFileManifest{
		FileID:       "file-1",
		Scope:        "dm",
		OwnerPeerID:  id.PeerID,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(id.SignPub),
		ManifestHash: mHash,
		FileName:     insp.SafeName,
		TotalBytes:   totalBytes,
		PieceSize:    pieceSize,
		PieceCount:   len(pieceHashes),
		PieceHashes:  pieceHashes,
		FileBLAKE3:   fileSum,
		CreatedAt:    time.Now().Unix(),
	}
	m.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(id.SignPriv, chatFileManifestSignBytes(m)))
	if err := verifyChatFileManifest(m, mHash); err != nil {
		t.Fatalf("verifyChatFileManifest failed: %v", err)
	}

	// Tampered file name must fail verification.
	tampered := *m
	tampered.FileName = "evil.exe"
	if err := verifyChatFileManifest(&tampered, mHash); err == nil {
		t.Error("expected tampered manifest to fail verification")
	}

	// Verify TransferEngine DM ACL denies unauthorized third-party peer.
	te := &TransferEngine{
		svc:          &CommunityService{id: id},
		localSeeders: make(map[string]*localSeedEntry),
	}
	rec := database.CommunityChatFileRecord{
		FileID:       "file-1",
		Scope:        "dm",
		PeerID:       "allowed-partner",
		SenderPeerID: id.PeerID,
		ManifestHash: mHash,
		FileName:     insp.SafeName,
		TotalBytes:   totalBytes,
		PieceSize:    pieceSize,
		PieceCount:   len(pieceHashes),
		FileKey:      make([]byte, 32),
		LocalPath:    fp,
		IsSeeding:    true,
	}
	te.RegisterChatFileSeeder(rec, m)

	te.mu.RLock()
	entry := te.localSeeders[mHash]
	te.mu.RUnlock()
	if entry == nil || !entry.isSingleFile || entry.allowedPeerID != "allowed-partner" {
		t.Fatalf("unexpected seed entry ACL: %+v", entry)
	}
}

func TestCommunityE2E_ChatFileTransferRoomAndDM(t *testing.T) {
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

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Chat Files Room"})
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

	// 1. Room file (> 512 KiB so it spans multiple Swarm pieces).
	roomData := make([]byte, 700*1024)
	if _, err := rand.Read(roomData); err != nil {
		t.Fatal(err)
	}
	roomData[0] = 'P'
	roomData[1] = 'K'
	srcRoomFile := filepath.Join(t.TempDir(), "save_bundle.sav")
	if err := os.WriteFile(srcRoomFile, roomData, 0644); err != nil {
		t.Fatal(err)
	}

	roomMsg, err := alice.SendRoomFile(ctx, room.RoomID, srcRoomFile, "Сейв для теста", "")
	if err != nil {
		t.Fatalf("SendRoomFile failed: %v", err)
	}
	var roomAtt ChatFileAttachment
	if err := json.Unmarshal([]byte(roomMsg.AttachmentJSON), &roomAtt); err != nil {
		t.Fatalf("unmarshal room file attachment: %v", err)
	}

	waitUntil(t, 10*time.Second, "bob receives room file message", func() bool {
		rec, _ := bob.db.GetCommunityChatFile(roomAtt.FileID)
		return rec != nil
	})

	destRoomFile := filepath.Join(t.TempDir(), "downloaded_save.sav")
	if err := bob.transfer.DownloadChatFile(ctx, roomAtt.FileID, destRoomFile, nil, nil); err != nil {
		t.Fatalf("bob DownloadChatFile (room) failed: %v", err)
	}
	gotRoom, err := os.ReadFile(destRoomFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotRoom, roomData) {
		t.Fatal("downloaded room file content mismatch")
	}
	if runtime.GOOS == "windows" {
		if ads, err := os.ReadFile(destRoomFile + ":Zone.Identifier"); err == nil {
			if !strings.Contains(string(ads), "ZoneId=3") {
				t.Errorf("unexpected Zone.Identifier on room file: %q", string(ads))
			}
		} else {
			t.Errorf("expected Zone.Identifier ADS on downloaded room file: %v", err)
		}
	}

	// 2. DM file: Bob downloads it, content matches, and Bob must NOT re-seed DM files.
	dmData := bytes.Repeat([]byte("DM-SECRET-CONFIG=1\n"), 2000)
	srcDMFile := filepath.Join(t.TempDir(), "config.cfg")
	if err := os.WriteFile(srcDMFile, dmData, 0644); err != nil {
		t.Fatal(err)
	}
	dmMsg, err := alice.SendDirectFile(ctx, bob.id.PeerID, srcDMFile, "Личный конфиг", "")
	if err != nil {
		t.Fatalf("SendDirectFile failed: %v", err)
	}
	var dmAtt ChatFileAttachment
	if err := json.Unmarshal([]byte(dmMsg.AttachmentJSON), &dmAtt); err != nil {
		t.Fatalf("unmarshal dm file attachment: %v", err)
	}

	waitUntil(t, 10*time.Second, "bob receives dm file message", func() bool {
		rec, _ := bob.db.GetCommunityChatFile(dmAtt.FileID)
		return rec != nil
	})

	destDMFile := filepath.Join(t.TempDir(), "downloaded_config.cfg")
	if err := bob.transfer.DownloadChatFile(ctx, dmAtt.FileID, destDMFile, nil, nil); err != nil {
		t.Fatalf("bob DownloadChatFile (dm) failed: %v", err)
	}
	gotDM, err := os.ReadFile(destDMFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotDM, dmData) {
		t.Fatal("downloaded DM file content mismatch")
	}
	bobDMRec, err := bob.db.GetCommunityChatFile(dmAtt.FileID)
	if err != nil || bobDMRec == nil {
		t.Fatalf("expected bob DM file record, err=%v", err)
	}
	if bobDMRec.IsSeeding {
		t.Fatal("recipient must NOT re-seed private DM files")
	}

	// 3. Deleting the room message stops seeding on Alice.
	if err := alice.DeleteRoomMessage(room.RoomID, roomMsg.MsgID); err != nil {
		t.Fatalf("DeleteRoomMessage failed: %v", err)
	}
	alice.transfer.mu.RLock()
	_, stillSeeding := alice.transfer.localSeeders[roomAtt.ManifestHash]
	alice.transfer.mu.RUnlock()
	if stillSeeding {
		t.Fatal("expected room file to be removed from localSeeders after message deletion")
	}
	aliceRec, err := alice.db.GetCommunityChatFile(roomAtt.FileID)
	if err != nil || aliceRec == nil {
		t.Fatalf("expected alice chat file record, err=%v", err)
	}
	if aliceRec.IsSeeding {
		t.Fatal("expected alice chat file record IsSeeding == false after message deletion")
	}
}

func openRestartableService(t *testing.T, dir, name, signalURL string) (*CommunityService, *database.Database, *config.ConfigManager) {
	t.Helper()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	s := cfgMgr.GetSettings()
	s.Community.Enabled = true
	s.Community.Nickname = name
	s.Community.ActiveSignalingURL = signalURL
	s.Community.SignalingServers = []string{signalURL}
	s.Community.AutoSeedDownloads = true
	s.Community.AllowTurnFallback = false
	s.Community.CustomSTUNServers = []string{}
	_ = cfgMgr.SaveSettings(s)

	svc, err := newCommunityService(dir, db, cfgMgr, nil, nil, testMeshFactory(t))
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return svc, db, cfgMgr
}

func TestCommunityE2E_ShareDownloadSurvivesRestart(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	aliceDir := t.TempDir()
	bobDir := t.TempDir()

	// Session 1: Alice publishes a multi-file shared folder (> 1 MiB); Bob starts downloading and pauses/restarts.
	ctx1, cancel1 := context.WithCancel(context.Background())
	alice1, aliceDB1, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	bob1, bobDB1, bobCfg1 := openRestartableService(t, bobDir, "Bob", wsURL)
	dmBob1 := downloader.NewDownloadManager(bobDB1, bobCfg1, func(downloader.DownloadProgressEvent) {})
	dmBob1.SetP2PEngine(bob1.TransferEngine())
	alice1.Start(ctx1)
	bob1.Start(ctx1)

	waitUntil(t, 10*time.Second, "signal connected (session 1)", func() bool {
		sa, _, _, _ := alice1.signal.State()
		sb, _, _, _ := bob1.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice1.CreateRoom(CreateRoomRequest{Title: "Restart Share Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice1.GetRoomInviteLink(room.RoomID)
	if _, err := bob1.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected (session 1)", func() bool {
		return alice1.mesh.IsPeerConnected(bob1.id.PeerID) && bob1.mesh.IsPeerConnected(alice1.id.PeerID)
	})

	shareSrc := filepath.Join(t.TempDir(), "RestartBundle")
	if err := os.MkdirAll(shareSrc, 0755); err != nil {
		t.Fatal(err)
	}
	partA := make([]byte, 700*1024)
	partB := make([]byte, 600*1024)
	if _, err := rand.Read(partA); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(partB); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shareSrc, "partA.bin"), partA, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shareSrc, "partB.bin"), partB, 0644); err != nil {
		t.Fatal(err)
	}

	shareDTO, err := alice1.IndexAndPublishFolder(ctx1, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: shareSrc,
		Title:     "RestartBundle",
	})
	if err != nil {
		t.Fatalf("IndexAndPublishFolder failed: %v", err)
	}
	waitUntil(t, 15*time.Second, "bob receives share manifest metadata", func() bool {
		shares, _ := bob1.GetRoomShares(room.RoomID)
		return len(shares) > 0
	})

	destDir := filepath.Join(t.TempDir(), "bob_dl")
	taskID, err := dmBob1.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      shareDTO.ShareID,
		ManifestHash: shareDTO.ManifestHash,
		Title:        shareDTO.Title,
		TotalBytes:   shareDTO.TotalBytes,
		FileCount:    shareDTO.FileCount,
		DestDir:      destDir,
	})
	if err != nil {
		t.Fatalf("StartP2PDownload failed: %v", err)
	}
	// Pause immediately and shut down both peers completely.
	_ = dmBob1.PauseDownload(taskID)
	dmBob1.Shutdown()
	bob1.Stop()
	alice1.Stop()
	cancel1()
	_ = bobDB1.Close()
	_ = aliceDB1.Close()

	// Simulate a pre-fix legacy DB row where downloads.is_directory defaulted to 0.
	rawBobDB, err := sql.Open("sqlite", filepath.Join(bobDir, "gamevault.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawBobDB.Exec(`UPDATE downloads SET is_directory = 0, status = 'paused' WHERE id = ?`, taskID); err != nil {
		_ = rawBobDB.Close()
		t.Fatal(err)
	}
	_ = rawBobDB.Close()

	// Session 2: Full restart of both Alice and Bob from disk.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	alice2, aliceDB2, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	defer func() { alice2.Stop(); _ = aliceDB2.Close() }()
	bob2, bobDB2, bobCfg2 := openRestartableService(t, bobDir, "Bob", wsURL)
	defer func() { bob2.Stop(); _ = bobDB2.Close() }()
	dmBob2 := downloader.NewDownloadManager(bobDB2, bobCfg2, func(downloader.DownloadProgressEvent) {})
	defer dmBob2.Shutdown()
	dmBob2.SetP2PEngine(bob2.TransferEngine())
	alice2.Start(ctx2)
	bob2.Start(ctx2)

	waitUntil(t, 15*time.Second, "mesh reconnected (session 2)", func() bool {
		return alice2.mesh.IsPeerConnected(bob2.id.PeerID) && bob2.mesh.IsPeerConnected(alice2.id.PeerID)
	})

	if err := dmBob2.ResumeDownload(taskID); err != nil {
		t.Fatalf("ResumeDownload after restart failed: %v", err)
	}

	var finalRec *database.DownloadRecord
	waitUntil(t, 30*time.Second, "share download completes after restart", func() bool {
		r, _ := bobDB2.GetDownloadRecord(taskID)
		if r == nil {
			return false
		}
		if r.Status == string(downloader.StatusFailed) {
			t.Fatalf("share download failed after restart: %s", r.ErrorMessage)
		}
		if r.Status == string(downloader.StatusCompleted) {
			finalRec = r
			return true
		}
		return false
	})

	aliceShareRec, err := aliceDB2.GetCommunityShare(shareDTO.ShareID)
	if err != nil || aliceShareRec == nil {
		t.Fatalf("missing share record on alice after restart: %v", err)
	}
	var m SharedFolderManifest
	if err := json.Unmarshal([]byte(aliceShareRec.ManifestJSON), &m); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFolderMatchesManifest(finalRec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed after restart: %v", err)
	}
}

func TestCommunityE2E_ChatFileTransferSurvivesFullRestart(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	aliceDir := t.TempDir()
	bobDir := t.TempDir()

	// Session 1: Alice sends a large room file (> 9 MiB, > 16 pieces => requires real manifest fetch over WebRTC)
	// and a DM file to Bob.
	ctx1, cancel1 := context.WithCancel(context.Background())
	alice1, aliceDB1, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	bob1, bobDB1, _ := openRestartableService(t, bobDir, "Bob", wsURL)
	alice1.Start(ctx1)
	bob1.Start(ctx1)

	waitUntil(t, 10*time.Second, "signal connected (session 1)", func() bool {
		sa, _, _, _ := alice1.signal.State()
		sb, _, _, _ := bob1.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice1.CreateRoom(CreateRoomRequest{Title: "Restart Chat Files Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice1.GetRoomInviteLink(room.RoomID)
	if _, err := bob1.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected (session 1)", func() bool {
		return alice1.mesh.IsPeerConnected(bob1.id.PeerID) && bob1.mesh.IsPeerConnected(alice1.id.PeerID)
	})

	// 9.5 MiB => 19 pieces of 512 KiB (> chatFileInlinePieceLimit=16), forcing chat_file_manifest_req/resp!
	roomData := make([]byte, 9*1024*1024+512*1024)
	if _, err := rand.Read(roomData); err != nil {
		t.Fatal(err)
	}
	roomData[0] = 'P'
	roomData[1] = 'K'
	srcRoomFile := filepath.Join(t.TempDir(), "large_bundle.zip")
	if err := os.WriteFile(srcRoomFile, roomData, 0644); err != nil {
		t.Fatal(err)
	}
	roomMsg, err := alice1.SendRoomFile(ctx1, room.RoomID, srcRoomFile, "Большой файл", "")
	if err != nil {
		t.Fatalf("SendRoomFile failed: %v", err)
	}
	var roomAtt ChatFileAttachment
	if err := json.Unmarshal([]byte(roomMsg.AttachmentJSON), &roomAtt); err != nil {
		t.Fatal(err)
	}
	if len(roomAtt.InlinePieceHashes) != 0 {
		t.Fatalf("expected large room file to omit inline piece hashes, got %d", len(roomAtt.InlinePieceHashes))
	}

	dmData := bytes.Repeat([]byte("DM-RESTART-TEST-LINE=42\n"), 2000)
	srcDMFile := filepath.Join(t.TempDir(), "restart_config.cfg")
	if err := os.WriteFile(srcDMFile, dmData, 0644); err != nil {
		t.Fatal(err)
	}
	dmMsg, err := alice1.SendDirectFile(ctx1, bob1.id.PeerID, srcDMFile, "Конфиг в ЛС", "")
	if err != nil {
		t.Fatalf("SendDirectFile failed: %v", err)
	}
	var dmAtt ChatFileAttachment
	if err := json.Unmarshal([]byte(dmMsg.AttachmentJSON), &dmAtt); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 15*time.Second, "bob receives both file messages", func() bool {
		r1, _ := bob1.db.GetCommunityChatFile(roomAtt.FileID)
		r2, _ := bob1.db.GetCommunityChatFile(dmAtt.FileID)
		return r1 != nil && r2 != nil
	})

	// Full shutdown of both peers.
	bob1.Stop()
	alice1.Stop()
	cancel1()
	_ = bobDB1.Close()
	_ = aliceDB1.Close()

	// Delete Bob's room file index row to verify EnsureChatFileRecord self-heals from community_messages.
	rawBobDB, err := sql.Open("sqlite", filepath.Join(bobDir, "gamevault.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawBobDB.Exec(`DELETE FROM community_chat_files WHERE file_id = ?`, roomAtt.FileID); err != nil {
		_ = rawBobDB.Close()
		t.Fatal(err)
	}
	_ = rawBobDB.Close()

	// Session 2: Restart both peers from disk.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	alice2, aliceDB2, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	defer func() { alice2.Stop(); _ = aliceDB2.Close() }()
	bob2, bobDB2, bobCfg2 := openRestartableService(t, bobDir, "Bob", wsURL)
	defer func() { bob2.Stop(); _ = bobDB2.Close() }()
	dmBob2 := downloader.NewDownloadManager(bobDB2, bobCfg2, func(downloader.DownloadProgressEvent) {})
	defer dmBob2.Shutdown()
	dmBob2.SetP2PEngine(bob2.TransferEngine())
	alice2.Start(ctx2)
	bob2.Start(ctx2)

	waitUntil(t, 15*time.Second, "mesh reconnected (session 2)", func() bool {
		return alice2.mesh.IsPeerConnected(bob2.id.PeerID) && bob2.mesh.IsPeerConnected(alice2.id.PeerID)
	})

	// Confirm self-healing rebuilt Bob's room file index row from community_messages.
	healed, err := bob2.EnsureChatFileRecord(roomAtt.FileID)
	if err != nil || healed == nil {
		t.Fatalf("expected EnsureChatFileRecord to self-heal room file %s, got %+v err=%v", roomAtt.FileID, healed, err)
	}

	destRoomFile := filepath.Join(t.TempDir(), "downloaded_large_bundle.zip")
	roomTaskID, err := dmBob2.StartP2PChatFileDownload(downloader.P2PChatFileDownloadRequest{
		FileID:       roomAtt.FileID,
		RoomID:       room.RoomID,
		ManifestHash: roomAtt.ManifestHash,
		FileName:     roomAtt.Name,
		TotalBytes:   roomAtt.Size,
		DestFilePath: destRoomFile,
	})
	if err != nil {
		t.Fatalf("StartP2PChatFileDownload (room) failed: %v", err)
	}
	waitUntil(t, 30*time.Second, "large room file completes after restart", func() bool {
		r, _ := bobDB2.GetDownloadRecord(roomTaskID)
		if r == nil {
			return false
		}
		if r.Status == string(downloader.StatusFailed) {
			t.Fatalf("large room file download failed after restart: %s", r.ErrorMessage)
		}
		return r.Status == string(downloader.StatusCompleted)
	})
	gotRoom, err := os.ReadFile(destRoomFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotRoom, roomData) {
		t.Fatal("downloaded large room file content mismatch after restart")
	}

	destDMFile := filepath.Join(t.TempDir(), "downloaded_restart_config.cfg")
	dmTaskID, err := dmBob2.StartP2PChatFileDownload(downloader.P2PChatFileDownloadRequest{
		FileID:       dmAtt.FileID,
		RoomID:       "",
		ManifestHash: dmAtt.ManifestHash,
		FileName:     dmAtt.Name,
		TotalBytes:   dmAtt.Size,
		DestFilePath: destDMFile,
	})
	if err != nil {
		t.Fatalf("StartP2PChatFileDownload (dm) failed: %v", err)
	}
	waitUntil(t, 30*time.Second, "dm file completes after restart", func() bool {
		r, _ := bobDB2.GetDownloadRecord(dmTaskID)
		if r == nil {
			return false
		}
		if r.Status == string(downloader.StatusFailed) {
			t.Fatalf("dm file download failed after restart: %s", r.ErrorMessage)
		}
		return r.Status == string(downloader.StatusCompleted)
	})
	gotDM, err := os.ReadFile(destDMFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotDM, dmData) {
		t.Fatal("downloaded DM file content mismatch after restart")
	}
}
