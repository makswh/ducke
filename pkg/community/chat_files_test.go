package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zeebo/blake3"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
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
