package database

import (
	"testing"
	"time"
)

func TestMetadataTrustHierarchyAndPurge(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Seed a local game
	if _, err := db.db.Exec(`INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced) VALUES
		('Test Game', 'Test Game', 'Test Game', 'test game', 'magnet:?xt=urn:btih:t1', 0, 0)`); err != nil {
		t.Fatal(err)
	}

	// 1. Member writes metadata + mapping + reviews + image
	applied, err := db.UpsertSteamMetadataWithTrust(SteamMetadata{
		AppID:            42,
		Title:            "Test Game",
		ShortDescription: "From member",
		CachedAt:         time.Now().Unix(),
	}, MetadataProvenance{Source: "p2p_member", PeerID: "peer-bad", RoomID: "r1", TrustRank: TrustRankP2PMember})
	if err != nil || !applied {
		t.Fatalf("expected member insert applied=%v err=%v", applied, err)
	}
	_, _ = db.UpsertTitleMappingWithTrust(MetadataTitleMapping{
		CanonicalKey: "test game",
		SearchTitle:  "Test Game",
		CleanTitle:   "Test Game",
		AppID:        42,
	}, MetadataProvenance{Source: "p2p_member", PeerID: "peer-bad", RoomID: "r1", TrustRank: TrustRankP2PMember})
	_, _ = db.LinkUnsyncedGamesByMapping(MetadataTitleMapping{CanonicalKey: "test game", AppID: 42})
	_, _ = db.SaveSteamReviewsCache("42:russian:*", 42, "russian", "*", `{"reviews":[]}`, MetadataProvenance{
		Source: "p2p_member", PeerID: "peer-bad", TrustRank: TrustRankP2PMember,
	})
	_, _ = db.UpsertImageCacheWithTrust(ImageCacheRecord{
		URLKey:       "https://shared.steamstatic.com/42/cover.jpg",
		ContentHash:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		MimeType:     "image/jpeg",
		SizeBytes:    1024,
		AppID:        42,
		AssetKind:    "cover",
		Source:       "p2p_member",
		SourcePeerID: "peer-bad",
		TrustRank:    TrustRankP2PMember,
	})

	// 2. Direct Steam record (rank 100) for another app cannot be overwritten by member (rank 30)
	_ = db.SaveSteamMetadata(SteamMetadata{
		AppID:            100,
		Title:            "Official Steam Game",
		ShortDescription: "Official",
		CachedAt:         time.Now().Unix(),
	})
	applied, err = db.UpsertSteamMetadataWithTrust(SteamMetadata{
		AppID:            100,
		Title:            "Poisoned Title",
		ShortDescription: "Poisoned",
		CachedAt:         time.Now().Unix() + 100,
	}, MetadataProvenance{Source: "p2p_member", PeerID: "peer-bad", TrustRank: TrustRankP2PMember})
	if err != nil || applied {
		t.Fatalf("expected lower trust rejected against Steam, applied=%v err=%v", applied, err)
	}
	official, _ := db.GetSteamMetadataFromCache(100)
	if official.Title != "Official Steam Game" {
		t.Fatalf("official Steam record corrupted: %q", official.Title)
	}

	// 3. Moderator (rank 60) can override member (rank 30)
	applied, err = db.UpsertSteamMetadataWithTrust(SteamMetadata{
		AppID:            42,
		Title:            "Test Game Mod",
		ShortDescription: "From mod",
		CachedAt:         time.Now().Unix(),
	}, MetadataProvenance{Source: "p2p_mod", PeerID: "peer-mod", RoomID: "r1", TrustRank: TrustRankP2PMod})
	if err != nil || !applied {
		t.Fatalf("expected mod override member, applied=%v err=%v", applied, err)
	}

	// 4. Purge banned peer-bad removes mapping, review, image (and returns orphaned hash), keeps peer-mod & steam
	report, err := db.PurgeMetadataByPeer("peer-bad")
	if err != nil {
		t.Fatalf("PurgeMetadataByPeer failed: %v", err)
	}
	if report.MappingsDeleted != 1 || report.ReviewsDeleted != 1 || report.ImagesDeleted != 1 {
		t.Fatalf("unexpected purge report: %+v", report)
	}
	if len(report.OrphanedHashes) != 1 {
		t.Fatalf("expected 1 orphaned image hash, got %+v", report.OrphanedHashes)
	}
	if report.GamesReset != 1 {
		t.Fatalf("expected affected game reset, got %+v", report)
	}
	if _, err := db.GetSteamMetadataFromCache(42); err != nil {
		t.Fatalf("expected mod record 42 to survive purge: %v", err)
	}
	if _, err := db.GetSteamMetadataFromCache(100); err != nil {
		t.Fatalf("expected steam record 100 to survive purge: %v", err)
	}
}

func TestEvictImageCacheLRU(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	h1 := "1111111111111111111111111111111111111111111111111111111111111111"
	h2 := "2222222222222222222222222222222222222222222222222222222222222222"
	_, _ = db.UpsertImageCacheWithTrust(ImageCacheRecord{
		URLKey: "https://shared.steamstatic.com/1.jpg", ContentHash: h1, MimeType: "image/jpeg",
		SizeBytes: 600, Source: "steam", TrustRank: TrustRankSteam, CreatedAt: 10, LastAccessedAt: 10,
	})
	_, _ = db.UpsertImageCacheWithTrust(ImageCacheRecord{
		URLKey: "https://shared.steamstatic.com/2.jpg", ContentHash: h2, MimeType: "image/jpeg",
		SizeBytes: 600, Source: "steam", TrustRank: TrustRankSteam, CreatedAt: 20, LastAccessedAt: 20,
	})

	orphans, err := db.EvictImageCacheLRU(800)
	if err != nil {
		t.Fatalf("EvictImageCacheLRU failed: %v", err)
	}
	if len(orphans) != 1 || orphans[0] != h1 {
		t.Fatalf("expected oldest hash %s evicted, got %v", h1, orphans)
	}
}
