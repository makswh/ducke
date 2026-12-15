package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gamevault/pkg/database"
)

func TestCleanSteamTitle(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "S T A L K E R 2 Heart of Chornobyl [RePack] [v1.0] (2024) PC",
			expected: "S.T.A.L.K.E.R. 2 Heart of Chornobyl",
		},
		{
			input:    "Cyberpunk 2077 / Киберпанк 2077 [GOG] (2020)",
			expected: "Cyberpunk 2077",
		},
		{
			input:    "Grand Theft Auto V | GTA 5 [xatab]",
			expected: "Grand Theft Auto V",
		},
		{
			input:    "Half-Life 2 (v1.0.1) {Portable}",
			expected: "Half-Life 2",
		},
		{
			input:    "Hades II [Early Access] (2024) [DL] 5.2 GB",
			expected: "Hades II",
		},
		{
			input:    "The Witcher 3 Wild Hunt - Complete Edition [DODI RePack]",
			expected: "The Witcher 3 Wild Hunt - Complete Edition",
		},
	}

	for _, tc := range tests {
		actual := cleanSteamTitle(tc.input)
		if actual != tc.expected {
			t.Errorf("cleanSteamTitle(%q) = %q; expected %q", tc.input, actual, tc.expected)
		}
	}
}

func TestDominantColorCache(t *testing.T) {
	app := NewApp()
	testURL := "https://example.com/cover.jpg"
	expectedColor := "rgb(255, 100, 50)"

	app.dominantColorCache.Store(testURL, expectedColor)

	color := app.ExtractDominantColor(testURL)
	if color != expectedColor {
		t.Errorf("expected cached color %q, got %q", expectedColor, color)
	}
}

func TestAssetHandler_NotFound(t *testing.T) {
	app := NewApp()
	handler := NewAssetHandler(app)

	req := httptest.NewRequest("GET", "/invalid-path", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rr.Code)
	}
}

func TestGetTorrentCatalogChunk_EmptyOrOutOfBounds(t *testing.T) {
	app := NewApp()
	app.torrentCache = []database.GameEntity{
		{ID: 1, CleanTitle: "Game 1"},
		{ID: 2, CleanTitle: "Game 2"},
	}
	app.torrentCacheValid = true

	// Out of bounds offset
	chunk := app.GetTorrentCatalogChunk(10, 5)
	if len(chunk) != 0 {
		t.Errorf("expected empty chunk for out-of-bounds offset, got %d items", len(chunk))
	}

	// Negative offset
	chunkNeg := app.GetTorrentCatalogChunk(-1, 5)
	if len(chunkNeg) != 0 {
		t.Errorf("expected empty chunk for negative offset, got %d items", len(chunkNeg))
	}

	// Valid chunk
	validChunk := app.GetTorrentCatalogChunk(0, 1)
	if len(validChunk) != 1 || validChunk[0].CleanTitle != "Game 1" {
		t.Errorf("expected 1 item 'Game 1', got %+v", validChunk)
	}
}

func TestUpdateAllCachedGameItems(t *testing.T) {
	app := NewApp()
	app.catalogCache = []database.GameEntity{
		{ID: 10, CleanTitle: "FTP Game", SteamAppID: 0},
	}
	app.catalogCacheValid = true

	app.torrentCache = []database.GameEntity{
		{ID: 20, CleanTitle: "Torrent Game", SteamAppID: 0},
	}
	app.torrentCacheValid = true
	app.rebuildTorrentCacheIndexLocked()

	// Update FTP item
	app.updateAllCachedGameItems(&database.GameEntity{
		ID:         10,
		SteamAppID: 100,
		SteamTitle: "Enriched FTP",
		IconURL:    "https://icon.ftp.png",
	})

	if app.catalogCache[0].SteamAppID != 100 || app.catalogCache[0].IconURL != "https://icon.ftp.png" {
		t.Errorf("expected catalogCache to update, got %+v", app.catalogCache[0])
	}

	// Update Torrent item
	app.updateAllCachedGameItems(&database.GameEntity{
		ID:         20,
		SteamAppID: 200,
		SteamTitle: "Enriched Torrent",
		IconURL:    "https://icon.torrent.png",
	})

	if app.torrentCache[0].SteamAppID != 200 || app.torrentCache[0].IconURL != "https://icon.torrent.png" {
		t.Errorf("expected torrentCache to update, got %+v", app.torrentCache[0])
	}
}
