package main

import (
	"fmt"
	"testing"

	"gamevault/pkg/database"
)

func TestGetStorefrontPool_FullCatalogGenreCountsAndBoundedCandidates(t *testing.T) {
	games := make([]database.GameEntity, 15000)
	genres := []string{"RPG", "Action", "Indie", "Strategy", "Adventure"}
	for i := range games {
		g := genres[i%len(genres)]
		games[i] = database.GameEntity{
			ID:            int64(i + 1),
			RawName:       fmt.Sprintf("Game %d", i+1),
			CleanTitle:    fmt.Sprintf("Game %d", i+1),
			SourceType:    "torrent",
			SteamAppID:    100000 + i,
			HeaderImage:   fmt.Sprintf("https://shared.steamstatic.com/app/%d/header.jpg", 100000+i),
			Genres:        []string{g},
			ReviewPercent: 60 + (i % 40),
			TotalReviews:  50 + (i%200)*10,
			SizeBytes:     int64((i%30)+1) * 1024 * 1024 * 1024,
			UploadDate:    "2026-01-01",
		}
	}
	app := newTestQueryApp(games)

	res, err := app.GetStorefrontPool(StorefrontPoolRequest{
		FavoriteIDs:       []int64{14999},
		HistoryGameIDs:    []int64{14998},
		RecentlyViewedIDs: []int64{14997},
		Limit:             750,
	})
	if err != nil {
		t.Fatalf("GetStorefrontPool failed: %v", err)
	}
	if res.TotalGames != 15000 {
		t.Fatalf("expected TotalGames=15000, got %d", res.TotalGames)
	}
	if len(res.Candidates) > 750 || len(res.Candidates) == 0 {
		t.Fatalf("expected bounded candidates (1..750), got %d", len(res.Candidates))
	}

	// Verify exact full-catalog count for RPG (15000 / 5 = 3000)
	foundRPG := false
	for _, tile := range res.GenreTiles {
		if tile.ID == "rpg" {
			foundRPG = true
			if tile.Count != 3000 {
				t.Fatalf("expected exact RPG count=3000, got %d", tile.Count)
			}
		}
	}
	if !foundRPG {
		t.Fatal("missing rpg genre tile")
	}

	// Verify anchor IDs were preserved in candidates
	present := make(map[int64]bool, len(res.Candidates))
	for _, c := range res.Candidates {
		present[c.ID] = true
	}
	for _, must := range []int64{14999, 14998, 14997} {
		if !present[must] {
			t.Errorf("expected anchor game ID %d in storefront candidates", must)
		}
	}
}

func TestQueryStorefrontCategory(t *testing.T) {
	games := []database.GameEntity{
		{ID: 1, CleanTitle: "RPG Alpha", SteamAppID: 1, Genres: []string{"RPG"}, ReviewPercent: 90, TotalReviews: 500},
		{ID: 2, CleanTitle: "RPG Alpha", SteamAppID: 1, Genres: []string{"RPG"}, ReviewPercent: 95, TotalReviews: 1000}, // duplicate title
		{ID: 3, CleanTitle: "RPG Beta", SteamAppID: 2, Genres: []string{"Ролевые"}, ReviewPercent: 80, TotalReviews: 100},
		{ID: 4, CleanTitle: "Indie Gamma", SteamAppID: 3, Genres: []string{"Indie"}, ReviewPercent: 92, TotalReviews: 300},
	}
	app := newTestQueryApp(games)

	res, err := app.QueryStorefrontCategory("rpg", 50)
	if err != nil {
		t.Fatalf("QueryStorefrontCategory failed: %v", err)
	}
	if res.Title != "RPG" {
		t.Fatalf("expected Title=RPG, got %q", res.Title)
	}
	if res.Total != 2 || len(res.Games) != 2 {
		t.Fatalf("expected 2 deduplicated RPG games, got total=%d len=%d", res.Total, len(res.Games))
	}
	if res.Games[0].ID != 2 {
		t.Fatalf("expected higher-quality RPG Alpha (ID=2) first, got ID=%d", res.Games[0].ID)
	}
}

func TestLookupCatalogGames(t *testing.T) {
	games := []database.GameEntity{
		{ID: 10, CleanTitle: "Elden Ring", SteamAppID: 1245620},
		{ID: 20, CleanTitle: "Hades II", SteamAppID: 1145350},
		{ID: 30, CleanTitle: "Hollow Knight", SteamAppID: 367520},
	}
	app := newTestQueryApp(games)

	res, err := app.LookupCatalogGames(CatalogLookupRequest{
		GameIDs:     []int64{10},
		SteamAppIDs: []int{1145350},
		Titles:      []string{"hollow knight!"},
	})
	if err != nil {
		t.Fatalf("LookupCatalogGames failed: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("expected 3 matched games, got %d", len(res))
	}
}

func TestGetFtpCatalogCount(t *testing.T) {
	db, err := database.InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	app := NewApp()
	app.db = db
	if got := app.GetFtpCatalogCount(); got != 0 {
		t.Fatalf("expected 0 FTP games initially, got %d", got)
	}
}

func BenchmarkGetStorefrontPool_15k(b *testing.B) {
	games := make([]database.GameEntity, 15000)
	genres := []string{"RPG", "Action", "Indie", "Strategy", "Adventure"}
	for i := range games {
		games[i] = database.GameEntity{
			ID:            int64(i + 1),
			RawName:       fmt.Sprintf("Game %d", i+1),
			CleanTitle:    fmt.Sprintf("Game %d", i+1),
			SourceType:    "torrent",
			SteamAppID:    100000 + i,
			HeaderImage:   fmt.Sprintf("https://shared.steamstatic.com/app/%d/header.jpg", 100000+i),
			Genres:        []string{genres[i%len(genres)]},
			ReviewPercent: 60 + (i % 40),
			TotalReviews:  50 + (i%200)*10,
			SizeBytes:     int64((i%30)+1) * 1024 * 1024 * 1024,
			UploadDate:    "2026-01-01",
		}
	}
	app := newTestQueryApp(games)
	if _, err := app.GetCatalogFacets("all"); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := app.GetStorefrontPool(StorefrontPoolRequest{Limit: 750})
		if err != nil || len(res.Candidates) == 0 {
			b.Fatalf("unexpected bench result: len=%d err=%v", len(res.Candidates), err)
		}
	}
}
