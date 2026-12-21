package database

import (
	"strings"
	"testing"
)

func TestUpsertTorrentGamesBatch_DiffAndSteamReuse(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Seed steam metadata
	if _, err := db.db.Exec(`INSERT INTO steam_metadata (appid, title, cached_at) VALUES (1091500, 'Cyberpunk 2077', 123456)`); err != nil {
		t.Fatalf("seed steam_metadata failed: %v", err)
	}

	steamIdx := db.BuildSteamTitleIndex()
	activeIDs := map[string]struct{}{"src_a": {}, "src_b": {}}

	items := []HydraDownloadItem{
		{
			Title:      "Cyberpunk 2077",
			FileSize:   "70 GB",
			URIs:       []string{"magnet:?xt=urn:btih:cp2077"},
			UploadDate: "2025-01-01",
		},
		{
			Title:      "Game Two",
			FileSize:   "12 GB",
			URIs:       []string{"magnet:?xt=urn:btih:game2"},
			UploadDate: "2025-01-02",
		},
	}

	seen1 := make(map[int64]struct{})
	st1, err := db.UpsertTorrentGamesBatch("src_a", "Source A", items, steamIdx, activeIDs, seen1)
	if err != nil {
		t.Fatalf("first upsert failed: %v", err)
	}
	if st1.Added != 2 || st1.Updated != 0 || st1.Unchanged != 0 {
		t.Fatalf("unexpected first stats: %+v", st1)
	}
	if len(seen1) != 2 {
		t.Fatalf("expected 2 seen IDs, got %d", len(seen1))
	}

	// Verify Steam AppID was linked via SteamTitleIndex
	var appID int
	if err := db.db.QueryRow(`SELECT steam_appid FROM games WHERE remote_path = ?`, "magnet:?xt=urn:btih:cp2077").Scan(&appID); err != nil {
		t.Fatalf("query steam_appid failed: %v", err)
	}
	if appID != 1091500 {
		t.Errorf("expected steam_appid 1091500, got %d", appID)
	}

	// Re-insert identical items: must skip writes (Unchanged=2) and keep updated_at intact
	if _, err := db.db.Exec(`UPDATE games SET updated_at = '2020-01-01 00:00:00'`); err != nil {
		t.Fatal(err)
	}
	seen2 := make(map[int64]struct{})
	st2, err := db.UpsertTorrentGamesBatch("src_a", "Source A", items, steamIdx, activeIDs, seen2)
	if err != nil {
		t.Fatalf("second upsert failed: %v", err)
	}
	if st2.Unchanged != 2 || st2.Added != 0 || st2.Updated != 0 {
		t.Fatalf("expected Unchanged=2, got %+v", st2)
	}
	var updatedAt string
	if err := db.db.QueryRow(`SELECT updated_at FROM games WHERE remote_path = ?`, "magnet:?xt=urn:btih:cp2077").Scan(&updatedAt); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(updatedAt, "2020-01-01") {
		t.Errorf("unchanged row updated_at was unexpectedly modified to %q", updatedAt)
	}

	// Modify one item -> Updated=1, Unchanged=1
	itemsChanged := []HydraDownloadItem{
		items[0],
		{
			Title:      "Game Two v2",
			FileSize:   "14 GB",
			URIs:       []string{"magnet:?xt=urn:btih:game2"},
			UploadDate: "2025-02-01",
		},
	}
	seen3 := make(map[int64]struct{})
	st3, err := db.UpsertTorrentGamesBatch("src_a", "Source A", itemsChanged, steamIdx, activeIDs, seen3)
	if err != nil {
		t.Fatalf("third upsert failed: %v", err)
	}
	if st3.Updated != 1 || st3.Unchanged != 1 || st3.Added != 0 {
		t.Fatalf("expected Updated=1 Unchanged=1, got %+v", st3)
	}
}

func TestUpsertTorrentGamesBatch_OwnerPreservationAndReclaim(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	steamIdx := db.BuildSteamTitleIndex()
	item := []HydraDownloadItem{
		{Title: "Shared Game", FileSize: "10 GB", URIs: []string{"magnet:?xt=urn:btih:shared1"}},
	}

	activeBoth := map[string]struct{}{"src_a": {}, "src_b": {}}
	if _, err := db.UpsertTorrentGamesBatch("src_a", "Source A", item, steamIdx, activeBoth, nil); err != nil {
		t.Fatal(err)
	}

	// src_b tries to import same magnet while src_a is active -> must preserve src_a
	stConflict, err := db.UpsertTorrentGamesBatch("src_b", "Source B", item, steamIdx, activeBoth, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stConflict.SkippedConflict != 1 || stConflict.Added != 0 || stConflict.Updated != 0 {
		t.Fatalf("expected SkippedConflict=1, got %+v", stConflict)
	}
	var owner string
	if err := db.db.QueryRow(`SELECT torrent_source FROM games WHERE remote_path = ?`, "magnet:?xt=urn:btih:shared1").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != "src_a" {
		t.Fatalf("expected owner to remain src_a, got %q", owner)
	}

	// Once src_a is no longer active, src_b may reclaim ownership
	onlyB := map[string]struct{}{"src_b": {}}
	stReclaim, err := db.UpsertTorrentGamesBatch("src_b", "Source B", item, steamIdx, onlyB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stReclaim.Updated != 1 {
		t.Fatalf("expected reclaim Updated=1, got %+v", stReclaim)
	}
	if err := db.db.QueryRow(`SELECT torrent_source FROM games WHERE remote_path = ?`, "magnet:?xt=urn:btih:shared1").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != "src_b" {
		t.Fatalf("expected owner reclaimed by src_b, got %q", owner)
	}
}

func TestFinalizeSourceSync_PruneProtectsFavoritesAndActiveDownloads(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	steamIdx := db.BuildSteamTitleIndex()
	items := []HydraDownloadItem{
		{Title: "Keep Me", URIs: []string{"magnet:?xt=urn:btih:keep"}},
		{Title: "Fav Stale", URIs: []string{"magnet:?xt=urn:btih:favstale"}},
		{Title: "DL Stale", URIs: []string{"magnet:?xt=urn:btih:dlstale"}},
		{Title: "Drop Me", URIs: []string{"magnet:?xt=urn:btih:drop"}},
	}
	if _, err := db.UpsertTorrentGamesBatch("src_1", "Old Name", items, steamIdx, map[string]struct{}{"src_1": {}}, nil); err != nil {
		t.Fatal(err)
	}

	var keepID, favID, dlID int64
	_ = db.db.QueryRow(`SELECT id FROM games WHERE remote_path = 'magnet:?xt=urn:btih:keep'`).Scan(&keepID)
	_ = db.db.QueryRow(`SELECT id FROM games WHERE remote_path = 'magnet:?xt=urn:btih:favstale'`).Scan(&favID)
	_ = db.db.QueryRow(`SELECT id FROM games WHERE remote_path = 'magnet:?xt=urn:btih:dlstale'`).Scan(&dlID)

	if _, err := db.db.Exec(`INSERT INTO favorites (game_id, status) VALUES (?, 'planned')`, favID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO downloads (id, game_id, game_title, remote_path, local_path, status, created_at, updated_at) VALUES ('d1', ?, 'DL Stale', 'magnet:?xt=urn:btih:dlstale', 'C:/x', 'downloading', 1, 1)`, dlID); err != nil {
		t.Fatal(err)
	}

	seen := map[int64]struct{}{keepID: {}}
	removed, nameUpdated, err := db.FinalizeSourceSync("src_1", "New Name", seen, true)
	if err != nil {
		t.Fatalf("FinalizeSourceSync failed: %v", err)
	}
	if removed != 1 {
		t.Errorf("expected exactly 1 row removed, got %d", removed)
	}
	if !nameUpdated {
		t.Errorf("expected nameUpdated=true")
	}

	counts, err := db.GetTorrentGamesCountsBySource()
	if err != nil {
		t.Fatal(err)
	}
	if counts["src_1"] != 3 {
		t.Errorf("expected 3 remaining rows (keep+fav+dl), got %d", counts["src_1"])
	}

	var parentPath string
	if err := db.db.QueryRow(`SELECT parent_path FROM games WHERE id = ?`, keepID).Scan(&parentPath); err != nil {
		t.Fatal(err)
	}
	if parentPath != "New Name" {
		t.Errorf("expected parent_path 'New Name', got %q", parentPath)
	}
}
