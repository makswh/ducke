package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestLegacyDatabaseMigration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "gamevault.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open raw sqlite: %v", err)
	}

	legacySchema := `
	CREATE TABLE games (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		raw_name TEXT NOT NULL,
		clean_title TEXT NOT NULL,
		search_title TEXT NOT NULL,
		remote_path TEXT NOT NULL UNIQUE,
		size_bytes INTEGER DEFAULT 0,
		size_display TEXT DEFAULT '',
		is_directory INTEGER DEFAULT 1,
		is_collection INTEGER DEFAULT 0,
		parent_path TEXT DEFAULT '',
		steam_appid INTEGER DEFAULT 0,
		steam_synced INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX idx_games_clean_title ON games(clean_title);
	CREATE INDEX idx_games_steam_appid ON games(steam_appid);
	CREATE INDEX idx_games_steam_synced ON games(steam_synced);

	INSERT INTO games (raw_name, clean_title, search_title, remote_path) 
	VALUES ('Test.Game.v1.0-Repack', 'Test Game', 'Test Game', 'magnet:?xt=urn:btih:123');
	`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		rawDB.Close()
		t.Fatalf("failed to create legacy db: %v", err)
	}
	rawDB.Close()

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed on legacy database: %v", err)
	}
	defer db.Close()

	db.BackfillCanonicalKeys()

	var canonicalKey string
	err = db.db.QueryRow(`SELECT canonical_key FROM games WHERE id = 1`).Scan(&canonicalKey)
	if err != nil {
		t.Fatalf("failed to query canonical_key: %v", err)
	}
	if canonicalKey == "" {
		t.Errorf("expected canonical_key to be populated, got empty string")
	}

	_, err = db.GetAllGames()
	if err != nil {
		t.Fatalf("GetAllGames failed: %v", err)
	}

	_, err = db.GetTorrentGames()
	if err != nil {
		t.Fatalf("GetTorrentGames failed: %v", err)
	}
}

func TestUpsertTorrentGames(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_upsert_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	items := []HydraDownloadItem{
		{
			Title:      "Half-Life 2: Episode Two (2007) PC [RePack]",
			URIs:       []string{"magnet:?xt=urn:btih:456abc&dn=HL2"},
			FileSize:   "4.5 GB",
			UploadDate: "2024-01-01",
		},
		{
			Title:      "Portal 2 Complete Edition",
			URIs:       []string{"magnet:?xt=urn:btih:789def&dn=Portal2"},
			FileSize:   "6.8 GB",
			UploadDate: "2024-02-01",
		},
	}

	err = db.UpsertTorrentGames("src_test", "Test Source", items)
	if err != nil {
		t.Fatalf("UpsertTorrentGames failed: %v", err)
	}

	torrents, err := db.GetTorrentGames()
	if err != nil {
		t.Fatalf("GetTorrentGames failed: %v", err)
	}

	if len(torrents) != 2 {
		t.Fatalf("expected 2 torrents, got %d", len(torrents))
	}

	// Verify canonical key and size display
	for _, game := range torrents {
		if game.CanonicalKey == "" {
			t.Errorf("expected non-empty canonical key for game %s", game.CleanTitle)
		}
		if game.SizeDisplay == "" {
			t.Errorf("expected non-empty size display for game %s", game.CleanTitle)
		}
	}
}

func TestDeleteAndPruneTorrentGames(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_delete_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// 1. Insert games from source 1 (magnet) and source 2 (DDL)
	src1Items := []HydraDownloadItem{
		{
			Title:      "Game One",
			URIs:       []string{"magnet:?xt=urn:btih:111aaa&dn=Game1"},
			FileSize:   "1.0 GB",
			UploadDate: "2024-01-01",
		},
	}
	src2Items := []HydraDownloadItem{
		{
			Title:      "Game Two (DDL)",
			URIs:       []string{"https://example.com/game2.zip"},
			FileSize:   "2.0 GB",
			UploadDate: "2024-01-02",
		},
	}

	if err := db.UpsertTorrentGames("src_1", "Source One", src1Items); err != nil {
		t.Fatalf("Upsert src1 failed: %v", err)
	}
	if err := db.UpsertTorrentGames("src_2", "Source Two", src2Items); err != nil {
		t.Fatalf("Upsert src2 failed: %v", err)
	}

	all, err := db.GetTorrentGames()
	if err != nil {
		t.Fatalf("GetTorrentGames failed: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 games, got %d", len(all))
	}

	// Test GetTorrentGamesBySources
	src1Only, err := db.GetTorrentGamesBySources([]string{"src_1"})
	if err != nil || len(src1Only) != 1 {
		t.Fatalf("GetTorrentGamesBySources(src_1) expected 1, got %d (err: %v)", len(src1Only), err)
	}

	// 2. Delete source 2 (which is DDL)
	if err := db.DeleteTorrentGamesBySource("src_2", "Source Two"); err != nil {
		t.Fatalf("DeleteTorrentGamesBySource failed: %v", err)
	}

	remaining, err := db.GetTorrentGames()
	if err != nil {
		t.Fatalf("GetTorrentGames after delete failed: %v", err)
	}
	if len(remaining) != 1 || remaining[0].CleanTitle != "Game One" {
		t.Fatalf("expected 1 remaining game (Game One), got %d (%+v)", len(remaining), remaining)
	}

	// 3. Prune orphan torrent games with empty list (simulates deleting all sources)
	if err := db.PruneOrphanTorrentGames([]string{}); err != nil {
		t.Fatalf("PruneOrphanTorrentGames failed: %v", err)
	}

	afterPrune, err := db.GetTorrentGames()
	if err != nil {
		t.Fatalf("GetTorrentGames after prune failed: %v", err)
	}
	if len(afterPrune) != 0 {
		t.Fatalf("expected 0 games after full prune, got %d", len(afterPrune))
	}
}

func TestMatchLibraryGame(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_match_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	items := []HydraDownloadItem{
		{
			Title:      "Zuma Deluxe (2003) [P] [RUS / ENG]",
			URIs:       []string{"magnet:?xt=urn:btih:111aaa"},
			FileSize:   "150 MB",
			UploadDate: "2024-01-01",
		},
		{
			Title:      "Cave Story+: Doukutsu Monogatari",
			URIs:       []string{"magnet:?xt=urn:btih:222bbb"},
			FileSize:   "250 MB",
			UploadDate: "2024-01-01",
		},
	}

	if err := db.UpsertTorrentGames("src_test", "Test Source", items); err != nil {
		t.Fatalf("failed to upsert games: %v", err)
	}

	// 1. Exact match
	m1 := db.MatchLibraryGame("Zuma Deluxe")
	if m1 == nil {
		t.Fatalf("expected Zuma Deluxe to match")
	}

	// 2. Subtitle / punctuation variation match
	m2 := db.MatchLibraryGame("Cave Story: Doukutsu Monogatari")
	if m2 == nil {
		t.Fatalf("expected Cave Story: Doukutsu Monogatari to match Cave Story+: Doukutsu Monogatari")
	}

	// 3. Negative match
	m3 := db.MatchLibraryGame("Half-Life 3")
	if m3 != nil {
		t.Fatalf("expected Half-Life 3 to not match")
	}
}

func TestConcurrentReadWhileWriting(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_concurrency_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Seed initial items
	var initialItems []HydraDownloadItem
	for i := 0; i < 50; i++ {
		initialItems = append(initialItems, HydraDownloadItem{
			Title:      "Initial Game " + string(rune('A'+i)),
			URIs:       []string{"magnet:?xt=urn:btih:init_" + string(rune('A'+i))},
			FileSize:   "1 GB",
			UploadDate: "2024-01-01",
		})
	}
	if err := db.UpsertTorrentGames("src_init", "Initial Source", initialItems); err != nil {
		t.Fatalf("failed to seed initial items: %v", err)
	}

	stopCh := make(chan struct{})
	errCh := make(chan error, 10)

	// Writer goroutine: repeatedly inserts large batch of games
	go func() {
		defer close(stopCh)
		var writeItems []HydraDownloadItem
		for i := 0; i < 1500; i++ {
			writeItems = append(writeItems, HydraDownloadItem{
				Title:      "Bulk Torrent Game",
				URIs:       []string{"magnet:?xt=urn:btih:bulk_" + string(rune(i))},
				FileSize:   "2 GB",
				UploadDate: "2024-02-01",
			})
		}
		if err := db.UpsertTorrentGames("src_bulk", "Bulk Source", writeItems); err != nil {
			errCh <- err
		}
	}()

	// Reader goroutines: continuously query catalog while writer is running
	readCount := 0
	for {
		select {
		case <-stopCh:
			goto finished
		default:
			games, err := db.GetTorrentGames()
			if err != nil {
				t.Fatalf("concurrent GetTorrentGames failed: %v", err)
			}
			if len(games) == 0 {
				t.Fatalf("expected non-empty games")
			}
			_, _ = db.GetFavorites()
			_, _ = db.GetGameByID(1)
			readCount++
		}
	}

finished:
	select {
	case err := <-errCh:
		t.Fatalf("writer failed with error: %v", err)
	default:
	}

	if readCount < 5 {
		t.Errorf("expected at least 5 concurrent reads during write, got %d", readCount)
	}
}

func BenchmarkDeduplicateGames(b *testing.B) {
	games := make([]GameEntity, 10000)
	for i := 0; i < len(games); i++ {
		games[i] = GameEntity{
			ID:           int64(i + 1),
			RawName:      fmt.Sprintf("Cyberpunk 2077 v2.0 Deluxe Edition #%d", i%500),
			CleanTitle:   fmt.Sprintf("Cyberpunk 2077 Deluxe Edition #%d", i%500),
			SearchTitle:  fmt.Sprintf("Cyberpunk 2077 #%d", i%500),
			CanonicalKey: fmt.Sprintf("cyberpunk 2077 %d", i%500),
			RemotePath:   fmt.Sprintf("magnet:?xt=urn:btih:bench_%d", i),
			SteamAppID:   1091500,
			SteamTitle:   "Cyberpunk 2077",
			SizeBytes:    55000000000,
			SourceType:   "torrent",
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = DeduplicateGames(games)
	}
}

func BenchmarkUpsertTorrentGames(b *testing.B) {
	tempDir, err := os.MkdirTemp("", "ducke_bench_*")
	if err != nil {
		b.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(tempDir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	items := make([]HydraDownloadItem, 2000)
	for i := 0; i < len(items); i++ {
		items[i] = HydraDownloadItem{
			Title:      fmt.Sprintf("Cyberpunk 2077 v2.0 Deluxe Edition [FitGirl Repack] #%d", i),
			URIs:       []string{fmt.Sprintf("magnet:?xt=urn:btih:bench_%d", i)},
			FileSize:   "55.4 GB",
			UploadDate: "2024-01-01",
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = db.UpsertTorrentGames("bench_src", "Bench Source", items)
	}
}

func TestMigrations_SetsUserVersionAndRunsOnce(t *testing.T) {
	tempDir := t.TempDir()

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	ver, err := db.schemaVersion()
	if err != nil {
		t.Fatalf("schemaVersion failed: %v", err)
	}
	if ver != latestSchemaVersion {
		t.Fatalf("expected user_version %d, got %d", latestSchemaVersion, ver)
	}

	// Insert a row that v1 legacy cleanup would wipe if re-run.
	if _, err := db.db.Exec(`INSERT INTO steam_metadata (appid, title, cached_at) VALUES (999, 'Steam App 999', 1)`); err != nil {
		t.Fatalf("insert steam_metadata failed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Reopen DB: migration v1 must NOT re-run.
	db2, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("reopen InitDB failed: %v", err)
	}
	defer db2.Close()

	var title string
	if err := db2.db.QueryRow(`SELECT title FROM steam_metadata WHERE appid = 999`).Scan(&title); err != nil {
		t.Fatalf("query steam_metadata failed: %v", err)
	}
	if title != "Steam App 999" {
		t.Fatalf("expected row preserved (migration v1 not re-run), got title=%q", title)
	}
}

func TestDeleteCommunityRoom_Atomic(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	const roomID = "room-atomic-1"
	if err := db.UpsertCommunityRoom(CommunityRoomRecord{
		RoomID:       roomID,
		RendezvousID: "rdv-1",
		SignalURL:    "wss://example.invalid",
		RoomKey:      []byte("12345678901234567890123456789012"),
		KeyEpoch:     1,
		ManifestJSON: "{}",
	}); err != nil {
		t.Fatalf("UpsertCommunityRoom failed: %v", err)
	}
	if _, err := db.SaveCommunityMessage(CommunityMessageRecord{
		MsgID:        "msg-1",
		RoomID:       roomID,
		SenderPeerID: "peer-1",
		KeyEpoch:     1,
		LamportClock: 1,
		Timestamp:    100,
		Kind:         "text",
		Body:         "hello",
	}); err != nil {
		t.Fatalf("SaveCommunityMessage failed: %v", err)
	}
	if err := db.UpsertPinnedMessage(CommunityPinnedMessageRecord{
		RoomID:   roomID,
		MsgID:    "msg-1",
		PinnedBy: "peer-1",
		PinnedAt: 101,
	}); err != nil {
		t.Fatalf("UpsertPinnedMessage failed: %v", err)
	}
	if err := db.UpsertCommunityShare(CommunityShareRecord{
		ShareID:      "share-1",
		RoomID:       roomID,
		OwnerPeerID:  "peer-1",
		ManifestHash: "abc",
		Title:        "Share",
		ManifestJSON: "{}",
	}); err != nil {
		t.Fatalf("UpsertCommunityShare failed: %v", err)
	}
	if err := db.UpsertShareTombstone(CommunityShareTombstoneRecord{
		ShareID:       "share-2",
		RoomID:        roomID,
		DeletedBy:     "peer-1",
		DeletedAt:     102,
		TombstoneJSON: "{}",
	}); err != nil {
		t.Fatalf("UpsertShareTombstone failed: %v", err)
	}

	if err := db.DeleteCommunityRoom(roomID); err != nil {
		t.Fatalf("DeleteCommunityRoom failed: %v", err)
	}

	for _, tbl := range []string{
		"community_rooms",
		"community_messages",
		"community_pinned_messages",
		"community_shares",
		"community_share_tombstones",
	} {
		var count int
		if err := db.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE room_id = ?`, tbl), roomID).Scan(&count); err != nil {
			t.Fatalf("count %s failed: %v", tbl, err)
		}
		if count != 0 {
			t.Fatalf("expected 0 rows in %s after DeleteCommunityRoom, got %d", tbl, count)
		}
	}
}

func TestDatabaseClose_CancelsBackgroundWorkers(t *testing.T) {
	for i := 0; i < 10; i++ {
		db, err := InitDB(t.TempDir())
		if err != nil {
			t.Fatalf("iter %d: InitDB failed: %v", i, err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("iter %d: Close failed: %v", i, err)
		}
	}
}



