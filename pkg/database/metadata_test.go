package database

import (
	"strings"
	"testing"
)

func TestIsGameSyncedAndPurgeMismatchedMetadata(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	if _, err := db.db.Exec(`INSERT INTO steam_metadata (appid, title, cached_at) VALUES (10, 'Counter-Strike', 1), (20, 'Completely Wrong Game', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced) VALUES
		('CS', 'Counter-Strike', 'Counter-Strike', 'counter strike', 'magnet:?xt=urn:btih:m1', 10, 1),
		('Portal', 'Portal', 'Portal', 'portal', 'magnet:?xt=urn:btih:m2', 20, 1)`); err != nil {
		t.Fatal(err)
	}

	var csID, portalID int64
	_ = db.db.QueryRow(`SELECT id FROM games WHERE remote_path = 'magnet:?xt=urn:btih:m1'`).Scan(&csID)
	_ = db.db.QueryRow(`SELECT id FROM games WHERE remote_path = 'magnet:?xt=urn:btih:m2'`).Scan(&portalID)

	if synced, err := db.IsGameSynced(csID); err != nil || !synced {
		t.Fatalf("expected CS synced=true, got (%v, %v)", synced, err)
	}

	purged, err := db.PurgeMismatchedMetadata(func(q, c string) float64 {
		nq := strings.ToLower(strings.ReplaceAll(q, "-", " "))
		nc := strings.ToLower(strings.ReplaceAll(c, "-", " "))
		if nq == nc {
			return 1.0
		}
		return 0.1
	}, 0.7)
	if err != nil {
		t.Fatalf("PurgeMismatchedMetadata failed: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected 1 purged mismatch, got %d", purged)
	}

	if synced, _ := db.IsGameSynced(csID); !synced {
		t.Errorf("expected CS to stay synced")
	}
	if synced, _ := db.IsGameSynced(portalID); synced {
		t.Errorf("expected Portal to be reset to unsynced")
	}

	unsynced, err := db.GetUnsyncedGames()
	if err != nil || len(unsynced) != 1 || unsynced[0].ID != portalID {
		t.Fatalf("unexpected GetUnsyncedGames result: %+v err=%v", unsynced, err)
	}
}

func TestGetMetadataStats(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Empty DB should return zero counts without NULL scan errors
	emptyStats, err := db.GetMetadataStats()
	if err != nil {
		t.Fatalf("GetMetadataStats on empty DB failed: %v", err)
	}
	if emptyStats.TotalGames != 0 || emptyStats.PendingGames != 0 || emptyStats.CachedMetadata != 0 {
		t.Fatalf("expected all zero stats on empty DB, got %+v", emptyStats)
	}

	if _, err := db.db.Exec(`INSERT INTO steam_metadata (appid, title, icon_url, cached_at) VALUES
		(100, 'Matched With Icon', 'https://example.com/icon.png', 1),
		(200, 'Matched Missing Icon', '', 1),
		(-50, 'SGDB Game', 'https://example.com/sgdb.png', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced) VALUES
		('G1', 'G1', 'G1', 'g1', 'magnet:?xt=urn:btih:s1', 100, 1),
		('G2', 'G2', 'G2', 'g2', 'magnet:?xt=urn:btih:s2', 200, 1),
		('G3', 'G3', 'G3', 'g3', 'magnet:?xt=urn:btih:s3', -50, 1),
		('G4', 'G4', 'G4', 'g4', 'magnet:?xt=urn:btih:s4', 0, 1),
		('G5', 'G5', 'G5', 'g5', 'magnet:?xt=urn:btih:s5', 0, 0),
		('G6', 'G6', 'G6', 'g6', 'magnet:?xt=urn:btih:s6', 999, 1)`); err != nil {
		t.Fatal(err)
	}

	st, err := db.GetMetadataStats()
	if err != nil {
		t.Fatalf("GetMetadataStats failed: %v", err)
	}
	if st.TotalGames != 6 {
		t.Errorf("expected TotalGames=6, got %d", st.TotalGames)
	}
	if st.MatchedSteam != 2 {
		t.Errorf("expected MatchedSteam=2, got %d", st.MatchedSteam)
	}
	if st.MatchedSGDB != 1 {
		t.Errorf("expected MatchedSGDB=1, got %d", st.MatchedSGDB)
	}
	if st.UnmatchedGames != 1 {
		t.Errorf("expected UnmatchedGames=1, got %d", st.UnmatchedGames)
	}
	if st.PendingGames != 2 {
		t.Errorf("expected PendingGames=2 (G5 unsynced + G6 missing metadata), got %d", st.PendingGames)
	}
	if st.SyncedGames != 4 {
		t.Errorf("expected SyncedGames=4, got %d", st.SyncedGames)
	}
	if st.CachedMetadata != 3 {
		t.Errorf("expected CachedMetadata=3, got %d", st.CachedMetadata)
	}
	if st.MissingIcons != 1 {
		t.Errorf("expected MissingIcons=1, got %d", st.MissingIcons)
	}
}
