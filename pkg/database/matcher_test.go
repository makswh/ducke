package database

import "testing"

func TestLibraryMatcherExtended(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	_, err = db.db.Exec(`
		INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced)
		VALUES
			('The Witcher 3 Wild Hunt', 'The Witcher 3 Wild Hunt', 'The Witcher 3 Wild Hunt', 'the witcher 3 wild hunt', '/g/witcher3', 292030, 1),
			('Grand Theft Auto V [Repack]', 'Grand Theft Auto V', 'Grand Theft Auto V', 'grand theft auto v', '/g/gtav', 271590, 1),
			('Hogwarts Legacy_75GB', 'Hogwarts Legacy', 'Hogwarts Legacy', 'hogwarts legacy', '/g/hl', 990080, 1),
			('Resident Evil 2 Remake', 'Resident Evil 2 Remake', 'Resident Evil 2 Remake', 'resident evil 2 remake', '/g/re2r', 883710, 1)
	`)
	if err != nil {
		t.Fatalf("insert test games failed: %v", err)
	}
	db.InvalidateLibraryMatcher()

	cases := []struct {
		query string
		want  int
	}{
		{"Grand Theft Auto 5", 271590},
		{"Hogwarts Legacy", 990080},
		{"Resident Evil 2", 883710},
		{"The Witcher III Wild Hunt", 292030},
		{"The Witcher 3: Wlid Hunt", 292030}, // 1-char typo fuzzy fallback
	}

	for _, tc := range cases {
		m := db.MatchLibraryGame(tc.query)
		if m == nil {
			t.Errorf("MatchLibraryGame(%q) returned nil, want AppID %d", tc.query, tc.want)
			continue
		}
		if m.SteamAppID != tc.want {
			t.Errorf("MatchLibraryGame(%q) AppID = %d, want %d", tc.query, m.SteamAppID, tc.want)
		}
	}
}
