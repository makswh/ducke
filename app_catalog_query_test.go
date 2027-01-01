package main

import (
	"fmt"
	"sync"
	"testing"

	"gamevault/pkg/database"
)

func newTestQueryApp(games []database.GameEntity) *App {
	app := NewApp()
	app.torrentCache = games
	app.torrentCacheValid = true
	app.rebuildTorrentCacheIndexLocked()
	app.catalogCache = []database.GameEntity{}
	app.catalogCacheValid = true
	return app
}

func TestQueryCatalogPage_SmartSearchFiltersAndSorts(t *testing.T) {
	games := []database.GameEntity{
		{
			ID:                1,
			RawName:           "The Witcher III Wild Hunt",
			CleanTitle:        "The Witcher III: Wild Hunt",
			SteamTitle:        "The Witcher 3: Wild Hunt",
			SourceType:        "torrent",
			Genres:            []string{"RPG", "Action"},
			Tags:              []string{"Open World", "Story Rich"},
			ReleaseDate:       "19 May, 2015",
			ControllerSupport: "full",
			SizeBytes:         40 * 1024 * 1024 * 1024,
			ReviewPercent:     96,
			TotalReviews:      700000,
			UploadDate:        "2026-01-10",
			Variants: []database.GameVariant{
				{ID: 1, SourceType: "torrent"},
				{ID: 101, SourceType: "ddl", Hosters: []string{"PixelDrain"}},
			},
		},
		{
			ID:                2,
			RawName:           "Cyberpunk 2077",
			CleanTitle:        "Cyberpunk 2077",
			SourceType:        "ddl",
			Hosters:           []string{"GoFile"},
			Genres:            []string{"RPG"},
			Tags:              []string{"Cyberpunk", "Open World"},
			ReleaseDate:       "10 Dec, 2020",
			ControllerSupport: "partial",
			SizeBytes:         70 * 1024 * 1024 * 1024,
			ReviewPercent:     83,
			TotalReviews:      650000,
			UploadDate:        "2026-02-01",
		},
		{
			ID:            3,
			RawName:       "Grand Theft Auto V",
			CleanTitle:    "Grand Theft Auto V",
			SourceType:    "torrent",
			Genres:        []string{"Action"},
			Tags:          []string{"Open World"},
			ReleaseDate:   "14 Apr, 2015",
			SizeBytes:     110 * 1024 * 1024 * 1024,
			ReviewPercent: 87,
			TotalReviews:  1500000,
			UploadDate:    "2026-01-05",
		},
		{
			ID:            4,
			RawName:       "Tiny Indie Game",
			CleanTitle:    "Tiny Indie Game",
			SourceType:    "ftp",
			IsCollection:  true,
			Genres:        []string{"Indie"},
			Tags:          []string{"Pixel"},
			ReleaseDate:   "2025-05-01",
			SizeBytes:     2 * 1024 * 1024 * 1024,
			ReviewPercent: 55,
			TotalReviews:  200,
			UploadDate:    "2026-03-01",
		},
		{
			ID:            5,
			RawName:       "Old Classic",
			CleanTitle:    "Old Classic",
			SourceType:    "torrent",
			Genres:        []string{"Strategy"},
			Tags:          []string{"Classic"},
			ReleaseDate:   "2010-01-01",
			SizeBytes:     10 * 1024 * 1024 * 1024,
			ReviewPercent: 30,
			TotalReviews:  50,
			UploadDate:    "2025-01-01",
		},
	}
	app := newTestQueryApp(games)

	// 1. Russian alias ("ведьмак" -> Witcher)
	res, err := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "ведьмак"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 1 {
		t.Fatalf("ru alias failed: total=%d items=%v err=%v", res.Total, res.Items, err)
	}

	// 2. Keyboard layout swap ("сниукзгтл" -> "cyberpunk")
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "сниукзгтл"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 2 {
		t.Fatalf("layout swap failed: total=%d items=%v err=%v", res.Total, res.Items, err)
	}

	// 3. Acronym ("gta" -> Grand Theft Auto V)
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "gta"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 3 {
		t.Fatalf("acronym failed: total=%d err=%v", res.Total, err)
	}

	// 4. Roman numeral normalization ("witcher 3" matches "The Witcher III")
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "witcher 3"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 1 {
		t.Fatalf("roman numeral failed: total=%d err=%v", res.Total, err)
	}

	// 5. 1-edit typo ("cybrepunk")
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "cybrepunk"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 2 {
		t.Fatalf("typo tolerance failed: total=%d err=%v", res.Total, err)
	}

	// 6. Variant-aware source filter: "ddl" matches ID 1 (via variant) and ID 2 (primary)
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Source: "ddl"})
	if err != nil || res.Total != 2 {
		t.Fatalf("ddl variant filter failed: expected 2, got %d", res.Total)
	}

	// 7. Genre + multi-tag AND filter
	res, err = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Genre: "RPG", Tags: []string{"Open World", "Story Rich"}})
	if err != nil || res.Total != 1 || res.Items[0].ID != 1 {
		t.Fatalf("genre+tags filter failed: total=%d err=%v", res.Total, err)
	}

	// 8. Rating, size, year, controller, collections filters
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Rating: "95"}); r.Total != 1 || r.Items[0].ID != 1 {
		t.Fatalf("rating=95 failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Rating: "80"}); r.Total != 3 {
		t.Fatalf("rating=80 expected 3, got %d", r.Total)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Rating: "mixed"}); r.Total != 1 || r.Items[0].ID != 4 {
		t.Fatalf("rating=mixed failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Rating: "negative"}); r.Total != 1 || r.Items[0].ID != 5 {
		t.Fatalf("rating=negative failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Size: "under5gb"}); r.Total != 1 || r.Items[0].ID != 4 {
		t.Fatalf("size=under5gb failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Size: "5to20gb"}); r.Total != 1 || r.Items[0].ID != 5 {
		t.Fatalf("size=5to20gb failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Size: "20to50gb"}); r.Total != 1 || r.Items[0].ID != 1 {
		t.Fatalf("size=20to50gb failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Size: "over50gb"}); r.Total != 2 {
		t.Fatalf("size=over50gb expected 2, got %d", r.Total)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Year: "2024_plus"}); r.Total != 1 || r.Items[0].ID != 4 {
		t.Fatalf("year=2024_plus failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Year: "2020_2023"}); r.Total != 1 || r.Items[0].ID != 2 {
		t.Fatalf("year=2020_2023 failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Year: "before_2015"}); r.Total != 1 || r.Items[0].ID != 5 {
		t.Fatalf("year=before_2015 failed: %+v", r)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", ControllerOnly: true}); r.Total != 2 {
		t.Fatalf("controllerOnly expected 2, got %d", r.Total)
	}
	if r, _ := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", CollectionsOnly: true}); r.Total != 1 || r.Items[0].ID != 4 {
		t.Fatalf("collectionsOnly failed: %+v", r)
	}

	// 9. Pagination + facets
	page, err := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Sort: "size_desc", Offset: 0, Limit: 2})
	if err != nil || page.Total != 5 || len(page.Items) != 2 || !page.HasMore || page.Items[0].ID != 3 || page.Items[1].ID != 2 {
		t.Fatalf("pagination/size_desc failed: %+v err=%v", page, err)
	}
	facets, err := app.GetCatalogFacets("torrent")
	if err != nil || facets.Total != 5 || len(facets.Genres) == 0 || facets.Genres[0].Name != "Action" && facets.Genres[0].Name != "RPG" {
		t.Fatalf("facets failed: %+v err=%v", facets, err)
	}
}

func TestCatalogScopeIndex_IncrementalPatchNoVersionBumpAndRaceFree(t *testing.T) {
	games := []database.GameEntity{
		{
			ID:         1,
			RawName:    "Alpha Game",
			CleanTitle: "Alpha Game",
			SourceType: "torrent",
			SteamAppID: 1000,
			Genres:     []string{"Action"},
			Tags:       []string{"Singleplayer"},
		},
		{
			ID:         2,
			RawName:    "Beta Game",
			CleanTitle: "Beta Game",
			SourceType: "torrent",
			SteamAppID: 2000,
			Genres:     []string{"Indie"},
		},
	}
	app := newTestQueryApp(games)
	if _, err := app.GetCatalogFacets("torrent"); err != nil {
		t.Fatal(err)
	}
	verBefore := app.queryIndexVersion.Load()

	// Enrich game #1 with new genre + review summary
	app.updateTorrentCacheItem(&database.GameEntity{
		ID:              1,
		SteamAppID:      1000,
		Genres:          []string{"RPG"},
		Tags:            []string{"Open World"},
		ReviewScoreDesc: "Very Positive",
		ReviewPercent:   92,
		TotalReviews:    1200,
	})
	app.updateCachedFavoriteStatus(1, "playing")
	app.updateCachedReviewSummary(2000, "Overwhelmingly Positive", 98, 5000)

	if verAfter := app.queryIndexVersion.Load(); verAfter != verBefore {
		t.Fatalf("expected queryIndexVersion to stay %d on incremental patch, got %d", verBefore, verAfter)
	}

	res, err := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Genre: "RPG"})
	if err != nil || res.Total != 1 || res.Items[0].ID != 1 || res.Items[0].FavoriteStatus != "playing" {
		t.Fatalf("expected enriched game #1 with RPG & favorite playing, got total=%d items=%+v err=%v", res.Total, res.Items, err)
	}
	res2, err := app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Query: "Beta"})
	if err != nil || res2.Total != 1 || res2.Items[0].ReviewPercent != 98 {
		t.Fatalf("expected updated review summary on game #2, got %+v err=%v", res2, err)
	}

	// Concurrent reads + mutations must be race-free.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_, _ = app.QueryCatalogPage(CatalogQueryRequest{Scope: "torrent", Sort: "popular_desc"})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			app.updateCachedFavoriteStatus(1, "playing")
			app.updateCachedReviewSummary(2000, "Positive", 80+(i%19), 5000+i)
		}
	}()
	wg.Wait()
}

func BenchmarkQueryCatalogPage_15k(b *testing.B) {
	games := make([]database.GameEntity, 15000)
	genres := []string{"Action", "RPG", "Indie", "Strategy", "Adventure"}
	for i := range games {
		games[i] = database.GameEntity{
			ID:            int64(i + 1),
			RawName:       fmt.Sprintf("Game Title %d Edition", i),
			CleanTitle:    fmt.Sprintf("Game Title %d", i),
			SourceType:    "torrent",
			Genres:        []string{genres[i%len(genres)]},
			Tags:          []string{"Singleplayer", "Atmospheric"},
			ReleaseDate:   "2023-06-01",
			SizeBytes:     int64(i+1) * 1024 * 1024 * 100,
			ReviewPercent: 50 + (i % 50),
			TotalReviews:  i * 10,
			UploadDate:    "2026-01-01",
		}
	}
	app := newTestQueryApp(games)
	// Warm index once
	if _, err := app.GetCatalogFacets("torrent"); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := app.QueryCatalogPage(CatalogQueryRequest{
			Scope: "torrent",
			Query: "title 123",
			Sort:  "popular_desc",
			Limit: 60,
		})
		if err != nil || res.Total == 0 {
			b.Fatalf("unexpected bench result: total=%d err=%v", res.Total, err)
		}
	}
}
