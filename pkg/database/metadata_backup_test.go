package database

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMetadataExportAndImportRoundTrip(t *testing.T) {
	srcDB, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB(src) failed: %v", err)
	}
	defer srcDB.Close()

	if err := srcDB.SaveSteamMetadata(SteamMetadata{
		AppID:               1091500,
		Title:               "Cyberpunk 2077",
		ShortDescription:    "Open-world action-adventure RPG",
		DetailedDescription: "Detailed description",
		HeaderImage:         "https://example.com/header.jpg",
		CapsuleImage:        "https://example.com/capsule.jpg",
		BackgroundImage:     "https://example.com/bg.jpg",
		IconURL:             "https://example.com/icon.png",
		Screenshots:         []string{"https://example.com/s1.jpg", "https://example.com/s2.jpg"},
		Genres:              []string{"RPG", "Action"},
		Tags:                []string{"Cyberpunk", "Open World"},
		Developers:          []string{"CD PROJEKT RED"},
		Publishers:          []string{"CD PROJEKT RED"},
		ReleaseDate:         "2020",
		ControllerSupport:   "full",
		MetacriticScore:     86,
		ReviewScoreDesc:     "Very Positive",
		ReviewPercent:       85,
		TotalReviews:        600000,
		TotalPositive:       510000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.db.Exec(`INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced) VALUES
		('Cyberpunk 2077 [FitGirl]', 'Cyberpunk 2077', 'Cyberpunk 2077', 'cyberpunk 2077', 'magnet:?xt=urn:btih:cp1', 1091500, 1),
		('Cyberpunk 2077 [GOG]', 'Cyberpunk 2077', 'Cyberpunk 2077', 'cyberpunk 2077', 'magnet:?xt=urn:btih:cp2', 1091500, 1)`); err != nil {
		t.Fatal(err)
	}

	tmpDir := t.TempDir()
	gzPath := filepath.Join(tmpDir, "meta.json.gz")
	expGz, err := srcDB.ExportMetadataToFile(gzPath)
	if err != nil {
		t.Fatalf("ExportMetadataToFile(.json.gz) failed: %v", err)
	}
	if expGz.MetadataCount != 1 || expGz.MappingCount != 1 || expGz.FileSizeBytes <= 0 {
		t.Fatalf("unexpected export gz result: %+v", expGz)
	}

	// Import into fresh DB with an unsynced matching game + existing partial record (must not overwrite non-empty fields)
	dstDB, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB(dst) failed: %v", err)
	}
	defer dstDB.Close()

	if _, err := dstDB.db.Exec(`INSERT INTO games (raw_name, clean_title, search_title, canonical_key, remote_path, steam_appid, steam_synced) VALUES
		('Cyberpunk 2077 RePack', 'Cyberpunk 2077', 'Cyberpunk 2077', 'cyberpunk 2077', 'magnet:?xt=urn:btih:dst1', 0, 0)`); err != nil {
		t.Fatal(err)
	}

	impGz, err := dstDB.ImportMetadataFromFile(gzPath)
	if err != nil {
		t.Fatalf("ImportMetadataFromFile(.json.gz) failed: %v", err)
	}
	if impGz.MetadataCount != 1 || impGz.LinkedGames != 1 {
		t.Fatalf("unexpected import gz result: %+v", impGz)
	}

	got, err := dstDB.GetSteamMetadataFromCache(1091500)
	if err != nil {
		t.Fatalf("GetSteamMetadataFromCache failed: %v", err)
	}
	if got.Title != "Cyberpunk 2077" || got.ReviewPercent != 85 || len(got.Screenshots) != 2 || len(got.Tags) != 2 {
		t.Fatalf("unexpected imported metadata: %+v", got)
	}

	var linkedAppID, synced int
	if err := dstDB.db.QueryRow(`SELECT steam_appid, steam_synced FROM games WHERE remote_path = 'magnet:?xt=urn:btih:dst1'`).Scan(&linkedAppID, &synced); err != nil {
		t.Fatal(err)
	}
	if linkedAppID != 1091500 || synced != 1 {
		t.Fatalf("expected dst game linked to 1091500/1, got %d/%d", linkedAppID, synced)
	}

	// Plain .json round-trip
	jsonPath := filepath.Join(tmpDir, "meta.json")
	expJson, err := srcDB.ExportMetadataToFile(jsonPath)
	if err != nil {
		t.Fatalf("ExportMetadataToFile(.json) failed: %v", err)
	}
	if expJson.MetadataCount != 1 || expJson.FileSizeBytes <= 0 {
		t.Fatalf("unexpected export json result: %+v", expJson)
	}
	if _, err := dstDB.ImportMetadataFromFile(jsonPath); err != nil {
		t.Fatalf("ImportMetadataFromFile(.json) failed: %v", err)
	}

	// Invalid format error
	badFormat := filepath.Join(tmpDir, "bad_format.json")
	if err := os.WriteFile(badFormat, []byte(`{"format":"other","version":1,"metadata":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := dstDB.ImportMetadataFromFile(badFormat); err == nil {
		t.Fatalf("expected error on invalid bundle format")
	}

	// Corrupt JSON error
	corrupt := filepath.Join(tmpDir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte(`{not valid json`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := dstDB.ImportMetadataFromFile(corrupt); err == nil {
		t.Fatalf("expected error on corrupt JSON")
	}
}
