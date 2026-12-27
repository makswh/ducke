package community

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/metadata"
)

func TestQuorumCollector(t *testing.T) {
	q := newQuorumCollector()
	if ok, _ := q.Vote("meta:10", "fpA", "peer1", "valA", 2); ok {
		t.Fatal("expected quorum not reached after 1 vote")
	}
	// Same peer voting again must NOT reach quorum
	if ok, _ := q.Vote("meta:10", "fpA", "peer1", "valA", 2); ok {
		t.Fatal("expected duplicate peer vote ignored")
	}
	// Conflicting fingerprint does not reach quorum
	if ok, _ := q.Vote("meta:10", "fpB", "peer2", "valB", 2); ok {
		t.Fatal("expected conflicting vote not to reach quorum")
	}
	// Second peer matching fpA reaches quorum
	if ok, payload := q.Vote("meta:10", "fpA", "peer3", "valA", 2); !ok || payload != "valA" {
		t.Fatalf("expected quorum reached with valA, got ok=%v payload=%v", ok, payload)
	}

	// PurgePeer removes pending vote
	q.Vote("meta:20", "fpX", "peer-ban", "X", 2)
	q.PurgePeer("peer-ban")
	if ok, _ := q.Vote("meta:20", "fpX", "peer-honest", "X", 2); ok {
		t.Fatal("expected purged peer vote not to contribute to quorum")
	}
}

func TestMetadataSyncTrustQuorumAndBanRollback(t *testing.T) {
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
	steamSvc := metadata.NewSteamService(db)
	imgCache := metadata.NewSteamImageCache(dir, db, 128)

	svc, err := newCommunityService(dir, db, cfgMgr, steamSvc, nil, testMeshFactory(t))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetSteamImageCache(imgCache)

	// Create owner/mod/member identities
	ownerID, _ := crypto.GenerateIdentity()
	modID, _ := crypto.GenerateIdentity()
	trollID, _ := crypto.GenerateIdentity()
	peerA, _ := crypto.GenerateIdentity()
	peerB, _ := crypto.GenerateIdentity()

	manifest := crypto.RoomManifest{
		RoomID:      "pub-room-1",
		Title:       "Public Test",
		IsPublic:    true,
		OwnerPubKey: string(encodePubB64(ownerID)),
		Moderators:  []string{modID.PeerID},
		Version:     1,
		KeyEpoch:    1,
		UpdatedAt:   time.Now().Unix(),
	}
	manifest.Sign(ownerID)
	mb, _ := json.Marshal(manifest)
	_ = db.UpsertCommunityRoom(database.CommunityRoomRecord{
		RoomID:          "pub-room-1",
		RendezvousID:    "rdv-pub-1",
		SignalURL:       "wss://example.com",
		RoomKey:         make([]byte, 32),
		KeyEpoch:        1,
		ManifestJSON:    string(mb),
		ManifestVersion: 1,
		IsPublic:        true,
		JoinedAt:        time.Now().Unix(),
		UpdatedAt:       time.Now().Unix(),
	})

	// Register ready peerLinks in mesh so IsPeerInRendezvous returns true for room members
	svc.mesh.mu.Lock()
	for _, pid := range []string{modID.PeerID, trollID.PeerID, peerA.PeerID, peerB.PeerID} {
		pl := &peerLink{
			peerID: pid,
			rooms:  map[string]struct{}{"rdv-pub-1": {}},
		}
		pl.ready.Store(true)
		svc.mesh.peers[pid] = pl
	}
	svc.mesh.mu.Unlock()

	// Unknown peer not in mesh must not be eligible
	if svc.evaluatePeerTrust("stranger-peer-id").Eligible {
		t.Fatal("expected stranger peer not in mesh to be ineligible")
	}

	// Evaluate trust roles
	modTrust := svc.evaluatePeerTrust(modID.PeerID)
	if !modTrust.Eligible || modTrust.NeedsQuorum || modTrust.TrustRank != database.TrustRankP2PMod {
		t.Fatalf("expected public room moderator immediate rank 60, got %+v", modTrust)
	}
	memTrust := svc.evaluatePeerTrust(peerA.PeerID)
	if !memTrust.Eligible || !memTrust.NeedsQuorum || memTrust.TrustRank != database.TrustRankP2PMember {
		t.Fatalf("expected public room regular member quorum-required rank 30, got %+v", memTrust)
	}

	// Simulate active batch request awaiting responses from troll, peerA, peerB
	reqID := "req-quorum-1"
	ch := make(chan metaResult, 2)
	svc.metaSync.mu.Lock()
	svc.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs: map[string]struct{}{
			trollID.PeerID: {},
			peerA.PeerID:   {},
			peerB.PeerID:   {},
			modID.PeerID:   {},
		},
		kind:   "batch",
		appID:  730,
		metaCh: ch,
	}
	svc.metaSync.mu.Unlock()

	sendBatch := func(sender string, m database.SteamMetadata) {
		gz, _ := gzipCompressJSON(metaBatchPayload{Metadata: []database.SteamMetadata{m}})
		svc.handleMetaBatchChunk(sender, CtrlMessage{
			Type:            "meta_batch_chunk",
			MetaReqID:       reqID,
			MetaChunkIndex:  0,
			MetaTotalChunks: 1,
			MetaPayload:     gz,
			Compressed:      true,
		})
	}

	// 1. Single troll peer is NOT persisted in DB
	sendBatch(trollID.PeerID, database.SteamMetadata{
		AppID:            730,
		Title:            "FAKE SCAM GAME",
		ShortDescription: `<script>alert(1)</script>scam`,
		CachedAt:         time.Now().Unix(),
	})
	if _, err := db.GetSteamMetadataFromCache(730); err == nil {
		t.Fatal("expected single public-room peer payload NOT persisted without quorum")
	}

	// 2. Two honest peers with matching fingerprint pass quorum and persist cleanly
	honest := database.SteamMetadata{
		AppID:            730,
		Title:            "Counter-Strike 2",
		ShortDescription: "Tactical FPS",
		Genres:           []string{"Action"},
		CachedAt:         time.Now().Unix(),
	}
	sendBatch(peerA.PeerID, honest)
	if _, err := db.GetSteamMetadataFromCache(730); err == nil {
		t.Fatal("expected 1 honest vote NOT yet persisted")
	}
	sendBatch(peerB.PeerID, honest)
	got, err := db.GetSteamMetadataFromCache(730)
	if err != nil || got.Title != "Counter-Strike 2" {
		t.Fatalf("expected quorum-accepted CS2 metadata, got err=%v meta=%+v", err, got)
	}

	// 3. Moderator in public room is accepted immediately without quorum (and overrides member)
	sendBatch(modID.PeerID, database.SteamMetadata{
		AppID:            730,
		Title:            "Counter-Strike 2 (Verified)",
		ShortDescription: "Tactical FPS verified",
		Genres:           []string{"Action"},
		CachedAt:         time.Now().Unix(),
	})
	gotMod, err := db.GetSteamMetadataFromCache(730)
	if err != nil || gotMod.Title != "Counter-Strike 2 (Verified)" {
		t.Fatalf("expected moderator update accepted immediately, got err=%v meta=%+v", err, gotMod)
	}

	// 4. Store image attributed to peerA and verify purgePeerMetadata removes row and disk file
	fakeImg := makeTinyPNG(t)
	hash, _, err := imgCache.StoreLocalImage(
		"https://shared.steamstatic.com/steam/apps/730/header.png",
		730, "header", fakeImg,
		database.MetadataProvenance{Source: "p2p_member", PeerID: peerA.PeerID, TrustRank: database.TrustRankP2PMember},
	)
	if err != nil {
		t.Fatal(err)
	}
	diskPath := imgCache.BaseDir() + string(os.PathSeparator) + hash[:2] + string(os.PathSeparator) + hash + ".png"
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected cached image file on disk at %s: %v", diskPath, err)
	}
	svc.purgePeerMetadata(peerA.PeerID)
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Fatalf("expected banned peer image removed from disk: %v", err)
	}
	// Mod record for 730 must survive peerA ban
	if _, err := db.GetSteamMetadataFromCache(730); err != nil {
		t.Fatalf("expected moderator metadata for 730 to survive peerA purge: %v", err)
	}

	// 5. Trust mode "moderators_only" blocks regular members
	_ = cfgMgr.UpdateMetadataP2PSettings(config.MetadataP2PSettings{
		Enabled:   true,
		TrustMode: "moderators_only",
	})
	if svc.evaluatePeerTrust(peerA.PeerID).Eligible {
		t.Fatal("expected regular member blocked under moderators_only")
	}
	if !svc.evaluatePeerTrust(modID.PeerID).Eligible {
		t.Fatal("expected moderator still eligible under moderators_only")
	}

	// 6. TURN-relayed peer must not be served cached Steam images (direct P2P only)
	svc.mesh.mu.Lock()
	svc.mesh.peers[modID.PeerID].relayed.Store(true)
	svc.mesh.mu.Unlock()
	servedBefore := svc.GetMetadataP2PStats().ItemsServed
	svc.handleIncomingSteamImage(modID.PeerID, MediaFrame{
		Type:      "steam_img_req",
		ReqID:     "req-turn-blocked",
		URLKey:    "https://shared.steamstatic.com/steam/apps/730/header.png",
		AppID:     730,
		AssetKind: "header",
	})
	if svc.GetMetadataP2PStats().ItemsServed != servedBefore {
		t.Fatal("expected TURN-relayed peer image request to be rejected")
	}
}

func encodePubB64(id *crypto.Identity) string {
	return base64.StdEncoding.EncodeToString(id.SignPub)
}

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	// 1x1 valid PNG
	return []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
		0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
		0x44, 0xae, 0x42, 0x60, 0x82,
	}
}
