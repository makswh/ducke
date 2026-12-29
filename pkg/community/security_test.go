package community

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

func newTestSecurityService(t *testing.T) *CommunityService {
	t.Helper()
	dir := t.TempDir()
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
	t.Cleanup(func() { svc.Stop() })
	return svc
}

func makeTestRoom(t *testing.T, svc *CommunityService, owner *crypto.Identity, members ...*crypto.Identity) database.CommunityRoomRecord {
	t.Helper()
	roomID := "room-sec-test"
	rdv := signalproto.DeriveRendezvousID(roomID)
	key, err := crypto.GenerateRoomKey()
	if err != nil {
		t.Fatal(err)
	}
	ownerPub := base64.StdEncoding.EncodeToString(owner.SignPub)
	m := &crypto.RoomManifest{
		RoomID:             roomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        ownerPub,
		InitialOwnerPubKey: ownerPub,
		Title:              "Security Test Room",
		Tags:               []string{},
		Moderators:         []string{},
		BannedPeers:        []string{},
		UpdatedAt:          time.Now().Unix(),
	}
	m.Sign(owner)
	mJSON, _ := json.Marshal(m)
	rec := database.CommunityRoomRecord{
		RoomID:          roomID,
		RendezvousID:    rdv,
		SignalURL:       "wss://example.com",
		RoomKey:         key,
		KeyEpoch:        1,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 1,
		JoinedAt:        time.Now().Unix(),
		UpdatedAt:       time.Now().Unix(),
	}
	if err := svc.db.UpsertCommunityRoom(rec); err != nil {
		t.Fatal(err)
	}
	for _, peer := range append([]*crypto.Identity{owner}, members...) {
		_ = svc.db.UpsertCommunityPeer(database.CommunityPeerRecord{
			PeerID:     peer.PeerID,
			SignPubKey: peer.SignPub,
			BoxPubKey:  peer.BoxPub[:],
			Nickname:   peer.PeerID[:6],
			LastSeenAt: time.Now().Unix(),
		})
	}
	return rec
}

func TestValidateLoopbackStreamURL_BlocksInjectionAndNonLoopback(t *testing.T) {
	valid := "http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/video.mp4"
	got, err := validateLoopbackStreamURL(valid)
	if err != nil || got != valid {
		t.Fatalf("expected valid URL accepted, got %q err=%v", got, err)
	}

	bad := []string{
		"",
		"https://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/video.mp4",
		"http://192.168.1.10:45123/stream/0123456789abcdef0123456789abcdef/video.mp4",
		"http://user@127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/video.mp4",
		"http://127.0.0.1:0/stream/0123456789abcdef0123456789abcdef/video.mp4",
		"http://127.0.0.1:99999/stream/0123456789abcdef0123456789abcdef/video.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/movie&calc.exe.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/movie|id.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/movie;ls.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/%TEMP%.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/movie^x.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/$env.mp4",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/video.mp4?x=1",
		"http://127.0.0.1:45123/stream/0123456789abcdef0123456789abcdef/video.mp4#frag",
		"http://127.0.0.1:45123/stream/nothex/video.mp4",
		"http://127.0.0.1:45123/other/0123456789abcdef0123456789abcdef/video.mp4",
	}
	for _, u := range bad {
		if _, err := validateLoopbackStreamURL(u); err == nil {
			t.Errorf("expected URL %q to be rejected", u)
		}
	}
}

func TestStreamServer_CORSAndHostGuard(t *testing.T) {
	dir := t.TempDir()
	videoData := bytes.Repeat([]byte("A"), 1024)
	if err := os.WriteFile(filepath.Join(dir, "video.mp4"), videoData, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := &SharedFolderManifest{
		ShareID:   "s1",
		RoomID:    "r1",
		PieceSize: 512,
		Files:     []ShareFileEntry{{RelPath: "video.mp4", Size: int64(len(videoData))}},
	}
	ss := newStreamServer(&CommunityService{})
	defer ss.Close()
	if err := ss.ensureStarted(); err != nil {
		t.Fatal(err)
	}
	ss.sessions["tok123"] = &streamSession{
		token:            "tok123",
		shareID:          "s1",
		roomID:           "r1",
		manifest:         manifest,
		offsets:          computeFileOffsets(manifest.Files),
		videoIdx:         0,
		videoEntry:       manifest.Files[0],
		fallbackLocalDir: dir,
		lastAccess:       time.Now(),
	}

	client := &http.Client{Timeout: 5 * time.Second}
	// Evil Origin -> 403
	req1, _ := http.NewRequest(http.MethodGet, ss.baseURL+"/stream/tok123/video.mp4", nil)
	req1.Header.Set("Origin", "https://evil.example")
	resp1, err := client.Do(req1)
	if err != nil {
		t.Fatal(err)
	}
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusForbidden {
		t.Fatalf("evil origin status = %d, want 403", resp1.StatusCode)
	}
	if resp1.Header.Get("Access-Control-Allow-Origin") == "*" {
		t.Fatal("must never emit Access-Control-Allow-Origin: *")
	}

	// Allowed Wails Origin -> reflected origin, never '*'
	req2, _ := http.NewRequest(http.MethodGet, ss.baseURL+"/stream/tok123/video.mp4", nil)
	req2.Header.Set("Origin", "http://wails.localhost")
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("wails origin status = %d, want 200", resp2.StatusCode)
	}
	if got := resp2.Header.Get("Access-Control-Allow-Origin"); got != "http://wails.localhost" {
		t.Fatalf("ACAO = %q, want http://wails.localhost", got)
	}
	if resp2.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("expected X-Content-Type-Options: nosniff")
	}

	// DNS rebinding Host header -> 403
	req3, _ := http.NewRequest(http.MethodGet, ss.baseURL+"/stream/tok123/video.mp4", nil)
	req3.Host = "evil.example:12345"
	resp3, err := client.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusForbidden {
		t.Fatalf("rebinding host status = %d, want 403", resp3.StatusCode)
	}
}

func TestDownloadCoverFromURL_BlocksSSRFRedirect(t *testing.T) {
	if isAllowedCoverHost("mzstatic.com") {
		t.Fatal("bare mzstatic.com should not match subdomain allowlist")
	}
	if !isAllowedCoverHost("is1-ssl.mzstatic.com") {
		t.Fatal("valid mzstatic subdomain should be allowed")
	}

	client := newSafeExternalHTTPClient(5*time.Second, isAllowedCoverHost)
	makeReq := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}

	if err := client.CheckRedirect(makeReq("http://127.0.0.1/secret"), []*http.Request{makeReq("https://static.tvmaze.com/a.jpg")}); err == nil {
		t.Fatal("expected redirect to loopback to be blocked")
	}
	if err := client.CheckRedirect(makeReq("https://169.254.169.254/latest/meta-data"), []*http.Request{makeReq("https://static.tvmaze.com/a.jpg")}); err == nil {
		t.Fatal("expected redirect to metadata IP to be blocked")
	}
	if err := client.CheckRedirect(makeReq("https://static.tvmaze.com:8443/a.jpg"), []*http.Request{makeReq("https://static.tvmaze.com/a.jpg")}); err == nil {
		t.Fatal("expected redirect to non-standard port to be blocked")
	}
	via3 := []*http.Request{makeReq("https://static.tvmaze.com/1"), makeReq("https://static.tvmaze.com/2"), makeReq("https://static.tvmaze.com/3")}
	if err := client.CheckRedirect(makeReq("https://static.tvmaze.com/4"), via3); err == nil {
		t.Fatal("expected >3 redirects to be blocked")
	}
	if err := client.CheckRedirect(makeReq("https://covers.openlibrary.org/b/id/1-L.jpg"), []*http.Request{makeReq("https://static.tvmaze.com/a.jpg")}); err != nil {
		t.Fatalf("expected allowlisted https redirect to succeed, got %v", err)
	}
}

func TestProcessRoomEnvelope_NoMarkSeenPoisoningAndBlocksSpoofedSystem(t *testing.T) {
	svc := newTestSecurityService(t)
	owner, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	member, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	room := makeTestRoom(t, svc, owner, member)

	// 1. Pre-poison attempt with invalid signature for msgID "m1"
	validPayload, _ := json.Marshal(RoomChatPayload{Kind: "text", Body: "legit", SenderNick: "Owner"})
	validEnv, err := crypto.EncryptRoomPayload(owner, room.RoomKey, room.RoomID, room.KeyEpoch, "m1", 1, time.Now().Unix(), validPayload)
	if err != nil {
		t.Fatal(err)
	}
	forgedEnv := *validEnv
	forgedEnv.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if svc.processRoomEnvelope(member.PeerID, &forgedEnv, false) {
		t.Fatal("forged envelope must be rejected")
	}
	if svc.mesh.IsSeen("m1") {
		t.Fatal("forged envelope must NOT poison MarkSeen")
	}
	// Legitimate message with same msgID must still be accepted
	if !svc.processRoomEnvelope(owner.PeerID, validEnv, false) {
		t.Fatal("valid envelope with same msgID should be accepted after forged attempt")
	}

	// 2. Spoofed kind="system" from regular member must be rejected
	sysPayload, _ := json.Marshal(RoomChatPayload{Kind: "system", Body: "Fake ban", SenderNick: "Evil"})
	spoofSysEnv, err := crypto.EncryptRoomPayload(member, room.RoomKey, room.RoomID, room.KeyEpoch, "m-sys-spoof", 2, time.Now().Unix(), sysPayload)
	if err != nil {
		t.Fatal(err)
	}
	if svc.processRoomEnvelope(member.PeerID, spoofSysEnv, false) {
		t.Fatal("spoofed system message from regular member must be rejected")
	}

	// Owner sending kind="system" must be accepted
	ownerSysEnv, err := crypto.EncryptRoomPayload(owner, room.RoomKey, room.RoomID, room.KeyEpoch, "m-sys-owner", 3, time.Now().Unix(), sysPayload)
	if err != nil {
		t.Fatal(err)
	}
	if !svc.processRoomEnvelope(owner.PeerID, ownerSysEnv, false) {
		t.Fatal("system message from room owner should be accepted")
	}

	// 3. Oversized body (> 16 KiB) must be rejected
	bigPayload, _ := json.Marshal(RoomChatPayload{Kind: "text", Body: strings.Repeat("x", maxIncomingChatBodyBytes+10), SenderNick: "Member"})
	bigEnv, err := crypto.EncryptRoomPayload(member, room.RoomKey, room.RoomID, room.KeyEpoch, "m-big", 4, time.Now().Unix(), bigPayload)
	if err != nil {
		t.Fatal(err)
	}
	if svc.processRoomEnvelope(member.PeerID, bigEnv, false) {
		t.Fatal("oversized chat body must be rejected")
	}
}

func TestProcessPairwiseEnvelope_BlocksCrossPeerAckSpoofingAndSenderMismatch(t *testing.T) {
	svc := newTestSecurityService(t)
	peerB, _ := crypto.GenerateIdentity()
	peerC, _ := crypto.GenerateIdentity()

	// Seed outgoing DM to peerB with delivery_status="sent"
	_, err := svc.db.SaveCommunityDM(database.CommunityDMRecord{
		MsgID:          "dm-to-b",
		PeerID:         peerB.PeerID,
		Direction:      "out",
		Timestamp:      time.Now().Unix(),
		Kind:           "text",
		Body:           "secret",
		DeliveryStatus: "sent",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Peer C tries to forge dm_read for peerB's message
	ackBytes, _ := json.Marshal(DMPayload{Type: "dm_read", AckMsgID: "dm-to-b"})
	ackEnvC, err := crypto.EncryptPairwise(peerC, svc.id.PeerID, svc.id.BoxPub, "ack-c", time.Now().Unix(), ackBytes)
	if err != nil {
		t.Fatal(err)
	}
	svc.processPairwiseEnvelope(peerC.PeerID, ackEnvC)

	msgs, err := svc.db.GetCommunityDMs(peerB.PeerID, 0, 10)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("unexpected DM rows: %+v err=%v", msgs, err)
	}
	if msgs[0].DeliveryStatus != "sent" {
		t.Fatalf("peer C spoofed peer B delivery status to %q", msgs[0].DeliveryStatus)
	}

	// Sender mismatch (fromPeerID != env.SenderPeerID) must be dropped
	dmBytes, _ := json.Marshal(DMPayload{Type: "dm", Kind: "text", Body: "hello"})
	dmEnvB, _ := crypto.EncryptPairwise(peerB, svc.id.PeerID, svc.id.BoxPub, "dm-mismatch", time.Now().Unix(), dmBytes)
	svc.processPairwiseEnvelope(peerC.PeerID, dmEnvB)
	if got, _ := svc.db.GetCommunityDMs(peerB.PeerID, 0, 10); len(got) != 1 {
		t.Fatal("mismatched fromPeerID pairwise envelope must be dropped")
	}

	// DM with kind="system" must be dropped
	sysDMBytes, _ := json.Marshal(DMPayload{Type: "dm", Kind: "system", Body: "spoof"})
	sysDMEnv, _ := crypto.EncryptPairwise(peerB, svc.id.PeerID, svc.id.BoxPub, "dm-sys-spoof", time.Now().Unix(), sysDMBytes)
	svc.processPairwiseEnvelope(peerB.PeerID, sysDMEnv)
	if got, _ := svc.db.GetCommunityDMs(peerB.PeerID, 0, 10); len(got) != 1 {
		t.Fatal("DM with kind=system must be dropped")
	}

	// Genuine dm_ack from peerB updates status to "delivered"
	ackBBytes, _ := json.Marshal(DMPayload{Type: "dm_ack", AckMsgID: "dm-to-b"})
	ackEnvB, _ := crypto.EncryptPairwise(peerB, svc.id.PeerID, svc.id.BoxPub, "ack-b", time.Now().Unix(), ackBBytes)
	svc.processPairwiseEnvelope(peerB.PeerID, ackEnvB)
	if got, _ := svc.db.GetCommunityDMs(peerB.PeerID, 0, 10); len(got) != 1 || got[0].DeliveryStatus != "delivered" {
		t.Fatalf("expected peer B genuine ack to update status to delivered, got %+v", got)
	}
}

func TestRoomACLs_BannedAndNonMemberBlocked(t *testing.T) {
	svc := newTestSecurityService(t)
	peer, _ := crypto.GenerateIdentity()
	room := makeTestRoom(t, svc, svc.id, peer)

	// Non-member (not in rendezvous) must be rejected by isAuthorizedRoomPeer
	if _, _, ok := svc.isAuthorizedRoomPeer(peer.PeerID, room.RoomID); ok {
		t.Fatal("peer not in rendezvous must not be authorized")
	}

	// Add peer as room member in TransferEngine cache, then verify immediate InvalidateRoomAuth on ban
	mHash := strings.Repeat("a", 64)
	svc.transfer.RegisterLocalSeeder(&SharedFolderManifest{
		ShareID:      "sh-1",
		RoomID:       room.RoomID,
		ManifestHash: mHash,
		PieceCount:   1,
		PieceSize:    512,
		TotalBytes:   16,
		Files:        []ShareFileEntry{{RelPath: "a.bin", Size: 16}},
	}, t.TempDir())

	// Populate auth cache while unbanned
	if _, _, banned, ok := svc.transfer.getRoomAuth(room.RoomID); !ok || banned[peer.PeerID] {
		t.Fatal("expected peer initially unbanned in auth cache")
	}

	// Ban peer -> BanRoomPeer must immediately invalidate roomAuthCache
	if err := svc.BanRoomPeer(room.RoomID, peer.PeerID); err != nil {
		t.Fatal(err)
	}
	if _, _, banned, ok := svc.transfer.getRoomAuth(room.RoomID); !ok || !banned[peer.PeerID] {
		t.Fatal("expected banned peer immediately reflected after BanRoomPeer cache invalidation")
	}

	// preparePiece must reject banned peer with "banned" (or non-member with "unauthorized")
	prep := svc.transfer.preparePiece(peer.PeerID, pieceServeReq{manifestHash: mHash, pieceIdx: 0}, newFileHandleCache(2, false))
	if prep.errMsg != "banned" {
		t.Fatalf("expected preparePiece errMsg=banned, got %q", prep.errMsg)
	}

	// handleSwarmFrame swarmMsgHaveQuery must not panic or serve banned peer
	frame := encodeSwarmFrame(swarmMsgHaveQuery, mHash, nil)
	svc.transfer.handleSwarmFrame(peer.PeerID, frame)

	// Confirm non-member request is rejected even for unbanned peer
	outsider, _ := crypto.GenerateIdentity()
	prepOut := svc.transfer.preparePiece(outsider.PeerID, pieceServeReq{manifestHash: mHash, pieceIdx: 0}, newFileHandleCache(2, false))
	if prepOut.errMsg != "unauthorized" {
		t.Fatalf("expected outsider preparePiece errMsg=unauthorized, got %q", prepOut.errMsg)
	}

	// Also verify handleSyncRequest / handleMessageDelete / handleShareListRequest / handleFullManifestRequest return safely without panicking
	svc.handleSyncRequest(outsider.PeerID, CtrlMessage{Type: "sync_req", RoomID: room.RoomID})
	svc.handleShareListRequest(outsider.PeerID, CtrlMessage{Type: "share_list_req", RoomID: room.RoomID})
	svc.handleFullManifestRequest(outsider.PeerID, CtrlMessage{Type: "share_manifest_req", ShareID: "sh-1"})
	svc.handleMessageDelete(outsider.PeerID, CtrlMessage{Type: "msg_delete", RoomID: room.RoomID, MsgTombstone: &MessageTombstone{RoomID: room.RoomID, MsgID: "m1"}})
}

func TestSanitizeNickname_StripsBiDiAndControl(t *testing.T) {
	got := SanitizeNickname("  Admin\u202E\x00\n\r\tName  ")
	if got != "Admin Name" {
		t.Fatalf("SanitizeNickname = %q, want %q", got, "Admin Name")
	}
	long := strings.Repeat("Я", 50)
	trimmed := SanitizeNickname(long)
	if utf8.RuneCountInString(trimmed) != 32 {
		t.Fatalf("expected 32 runes, got %d", utf8.RuneCountInString(trimmed))
	}
	if sanitizeAvatarHash("../../etc/passwd") != "" {
		t.Fatal("invalid avatar hash must be cleared")
	}
}
