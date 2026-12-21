package metadata

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFetchAppDetails_RegionLockedGame(t *testing.T) {
	service := NewSteamService(nil)

	// Helldivers 2 (AppID 553850) is restricted in many countries including RU
	meta, err := service.FetchAppDetails(553850)
	if err != nil {
		t.Fatalf("expected successful metadata fetch for region-locked game 553850, got err: %v", err)
	}

	if meta == nil {
		t.Fatalf("expected non-nil metadata")
	}

	if meta.AppID != 553850 {
		t.Errorf("expected AppID 553850, got %d", meta.AppID)
	}

	if !strings.Contains(strings.ToLower(meta.Title), "helldivers") {
		t.Errorf("expected title to contain 'helldivers', got %q", meta.Title)
	}

	if meta.HeaderImage == "" {
		t.Errorf("expected non-empty HeaderImage")
	}

	if meta.CapsuleImage == "" {
		t.Errorf("expected non-empty CapsuleImage")
	}

	if len(meta.Screenshots) == 0 {
		t.Errorf("expected screenshots to be populated")
	}

	if meta.TotalReviews == 0 {
		t.Errorf("expected TotalReviews > 0, got %d", meta.TotalReviews)
	}

	if meta.ReviewPercent == 0 {
		t.Errorf("expected ReviewPercent > 0, got %d", meta.ReviewPercent)
	}

	if meta.ReviewScoreDesc == "" {
		t.Errorf("expected non-empty ReviewScoreDesc")
	}
}

func TestFetchPackageDetails_BundleAndTrilogy(t *testing.T) {
	service := NewSteamService(nil)

	// S.T.A.L.K.E.R. Legends of the Zone Trilogy (Package ID 1323391)
	meta, err := service.FetchAppDetails(1323391)
	if err != nil {
		t.Fatalf("expected successful metadata fetch for package 1323391, got err: %v", err)
	}
	if meta == nil || !strings.Contains(strings.ToLower(meta.Title), "s.t.a.l.k.e.r") {
		t.Errorf("expected S.T.A.L.K.E.R. package metadata, got %+v", meta)
	}
	if meta.HeaderImage == "" {
		t.Errorf("expected non-empty HeaderImage for package 1323391")
	}

	// Gas Guzzlers Extreme Gold Pack (Package ID 66683)
	meta2, err := service.FetchAppDetails(66683)
	if err != nil {
		t.Fatalf("expected successful metadata fetch for package 66683, got err: %v", err)
	}
	if meta2 == nil || !strings.Contains(strings.ToLower(meta2.Title), "gas guzzlers") {
		t.Errorf("expected Gas Guzzlers package metadata, got %+v", meta2)
	}
}

func TestFetchAppDetails_StoreUnlistedGame(t *testing.T) {
	service := NewSteamService(nil)

	// Spec Ops: The Line (AppID 50300) is unlisted from normal store browsing,
	// but fully accessible via cc=US query
	meta, err := service.FetchAppDetails(50300)
	if err != nil {
		t.Fatalf("expected metadata for unlisted game 50300, got err: %v", err)
	}

	if meta == nil {
		t.Fatalf("expected non-nil metadata")
	}

	if meta.AppID != 50300 {
		t.Errorf("expected AppID 50300, got %d", meta.AppID)
	}

	if !strings.Contains(strings.ToLower(meta.Title), "spec ops") {
		t.Errorf("expected title to contain 'spec ops', got %q", meta.Title)
	}

	if meta.HeaderImage == "" {
		t.Errorf("expected valid header image")
	}

	if meta.CapsuleImage == "" {
		t.Errorf("expected valid capsule image")
	}
}

func TestFetchAppDetails_DelistedGameFallback(t *testing.T) {
	service := NewSteamService(nil)

	// Deadpool (AppID 224060) is completely delisted from Steam Store API in all regions,
	// but public community hub and CDN assets exist
	meta, err := service.FetchAppDetails(224060)
	if err != nil {
		t.Fatalf("expected fallback metadata for delisted game 224060, got err: %v", err)
	}

	if meta == nil {
		t.Fatalf("expected non-nil metadata")
	}

	if meta.AppID != 224060 {
		t.Errorf("expected AppID 224060, got %d", meta.AppID)
	}

	if meta.Title != "" && !strings.Contains(strings.ToLower(meta.Title), "deadpool") {
		t.Errorf("expected title to contain 'deadpool', got %q", meta.Title)
	}

	if meta.HeaderImage == "" || !strings.Contains(meta.HeaderImage, "224060/header.jpg") {
		t.Errorf("expected valid CDN header image, got %q", meta.HeaderImage)
	}

	if meta.CapsuleImage == "" || !strings.Contains(meta.CapsuleImage, "224060/capsule_616x353.jpg") {
		t.Errorf("expected valid CDN capsule image, got %q", meta.CapsuleImage)
	}
}

func TestVerifyCDNAsset(t *testing.T) {
	service := NewSteamService(nil)

	// Existing asset on CDN
	validURL := "https://shared.steamstatic.com/store_item_assets/steam/apps/50300/header.jpg"
	if !service.verifyCDNAsset(validURL) {
		t.Errorf("expected CDN asset %s to exist", validURL)
	}

	// Non-existent asset on CDN
	invalidURL := "https://shared.steamstatic.com/store_item_assets/steam/apps/999999999999/header.jpg"
	if service.verifyCDNAsset(invalidURL) {
		t.Errorf("expected non-existent CDN asset %s to return false", invalidURL)
	}
}

func TestCommunityGameTitleScraping(t *testing.T) {
	service := NewSteamService(nil)

	title := service.fetchCommunityGameTitle(224060)
	if title == "" {
		t.Skip("steamcommunity.com is inaccessible or blocked by Akamai (HTTP 403), skipping title assertion")
	}
	if !strings.Contains(strings.ToLower(title), "deadpool") {
		t.Errorf("expected community title to contain 'deadpool', got %q", title)
	}
}

func TestIsHorizontalAsset(t *testing.T) {
	horizontalURLs := []string{
		"https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/3596700/capsule_231x87.jpg",
		"https://shared.steamstatic.com/store_item_assets/steam/apps/3596700/capsule_616x353.jpg",
		"https://shared.steamstatic.com/store_item_assets/steam/apps/3596700/capsule_467x181.jpg",
		"https://shared.steamstatic.com/store_item_assets/steam/apps/3596700/header.jpg",
		"https://shared.steamstatic.com/store_item_assets/steam/apps/3596700/header_alt_assets_3_russian.jpg",
	}
	for _, u := range horizontalURLs {
		if !IsHorizontalAsset(u) {
			t.Errorf("expected %s to be recognized as horizontal asset", u)
		}
	}

	verticalURLs := []string{
		"https://shared.steamstatic.com/store_item_assets/steam/apps/50300/library_600x900.jpg",
		"https://cdn2.steamgriddb.com/grid/f1c6016367172d511769a8651cbde007.png",
	}
	for _, u := range verticalURLs {
		if IsHorizontalAsset(u) {
			t.Errorf("expected %s NOT to be recognized as horizontal asset", u)
		}
	}
}

func TestSteamGridDB_ResolveMissingSteamCovers(t *testing.T) {
	service := NewSteamService(nil)

	// Games from user screenshot where Steam lacks 600x900 portrait covers
	games := []string{
		"TerraTech Legion",
		"Lootbound",
		"How to Fish",
	}

	for _, g := range games {
		cover, err := service.GetSteamGridCover(g)
		if err != nil {
			t.Fatalf("failed to resolve SteamGridDB cover for %q: %v", g, err)
		}
		if cover == "" {
			t.Fatalf("empty SteamGridDB cover for %q", g)
		}
		if IsHorizontalAsset(cover) {
			t.Fatalf("cover for %q must be vertical, got horizontal URL: %s", g, cover)
		}
		t.Logf("Game %q -> SGDB Cover: %s", g, cover)
	}
}

func TestSteamGridDB_Banner(t *testing.T) {
	service := NewSteamService(nil)
	banner, err := service.GetSteamGridBanner("TerraTech Legion")
	if err != nil {
		t.Skipf("steamgriddb live network error: %v", err)
	}
	if banner == "" {
		t.Logf("empty banner for TerraTech Legion")
		return
	}
	t.Logf("TerraTech Legion -> SGDB Banner: %s", banner)
}

func TestSteamGridDB_Logo(t *testing.T) {
	service := NewSteamService(nil)
	logo, err := service.GetSteamGridLogo("TerraTech Legion")
	if err != nil {
		t.Logf("TerraTech Legion SGDB logo note: %v", err)
	} else {
		t.Logf("TerraTech Legion -> SGDB Logo: %s", logo)
	}

	// Also test with a well-known title that definitely has a logo on SteamGridDB
	logoWk, err := service.GetSteamGridLogo("Cyberpunk 2077")
	if err != nil {
		t.Fatalf("Cyberpunk 2077 SGDB logo failed: %v", err)
	}
	if logoWk == "" {
		t.Fatalf("empty logo for Cyberpunk 2077")
	}
	t.Logf("Cyberpunk 2077 -> SGDB Logo: %s", logoWk)
}

func TestFetchAppTags(t *testing.T) {
	service := NewSteamService(nil)
	// Cyberpunk 2077 (AppID 1091500)
	tags := service.FetchAppTags(1091500)
	if len(tags) == 0 {
		t.Fatalf("expected tags for AppID 1091500, got 0")
	}
	t.Logf("AppID 1091500 tags: %v", tags)
	foundKnownTag := false
	for _, tag := range tags {
		lower := strings.ToLower(tag)
		if strings.Contains(lower, "киберпанк") || strings.Contains(lower, "cyberpunk") || strings.Contains(lower, "ролев") || strings.Contains(lower, "rpg") || strings.Contains(lower, "открытый мир") || strings.Contains(lower, "open world") {
			foundKnownTag = true
			break
		}
	}
	if !foundKnownTag {
		t.Errorf("expected to find known tag in %v", tags)
	}
}

func TestEnrichmentPauseResumeAndDetailedStatus(t *testing.T) {
	service := NewSteamService(nil)

	var emitted []MetadataProgress
	service.mu.Lock()
	service.onProgress = func(p MetadataProgress) {
		emitted = append(emitted, p)
	}
	service.progress = MetadataProgress{IsSyncing: true, Current: 5, Total: 10, CurrentGame: "Test Game"}
	service.mu.Unlock()

	p := service.PauseEnrichment()
	if !p.IsPaused || !service.IsPaused() {
		t.Fatalf("expected enrichment to be paused, got %+v", p)
	}

	// waitIfPaused must block while paused and unblock on ResumeEnrichment
	unblocked := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		unblocked <- service.waitIfPaused(ctx)
	}()

	select {
	case err := <-unblocked:
		t.Fatalf("waitIfPaused returned early while paused: %v", err)
	case <-time.After(80 * time.Millisecond):
	}

	p = service.ResumeEnrichment()
	if p.IsPaused || service.IsPaused() {
		t.Fatalf("expected enrichment to be resumed, got %+v", p)
	}

	select {
	case err := <-unblocked:
		if err != nil {
			t.Fatalf("expected nil error after resume, got %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("waitIfPaused did not unblock after ResumeEnrichment")
	}

	// Recent items & backoff counters
	service.recordBackoff(42)
	service.recordRecentItem(MetadataRecentItem{GameID: 1, Title: "Alpha", AppID: 100, Status: "steam"})
	service.recordRecentItem(MetadataRecentItem{GameID: 2, Title: "Beta", AppID: -5, Status: "sgdb"})
	service.recordRecentItem(MetadataRecentItem{GameID: 3, Title: "Gamma", Status: "not_found"})
	service.recordRecentItem(MetadataRecentItem{GameID: 4, Title: "Delta", Status: "backoff", Message: "timeout"})

	status := service.GetDetailedStatus()
	if status.BackoffCount != 1 {
		t.Errorf("expected BackoffCount=1, got %d", status.BackoffCount)
	}
	if status.SessionProcessed != 4 || status.SessionMatched != 1 || status.SessionSgdb != 1 || status.SessionNotFound != 1 || status.SessionErrors != 1 {
		t.Errorf("unexpected session counters: %+v", status)
	}
	if len(status.RecentItems) != 4 || status.RecentItems[0].Title != "Delta" {
		t.Errorf("expected newest item 'Delta' first, got %+v", status.RecentItems)
	}
	if len(emitted) < 2 || !emitted[0].IsPaused || emitted[1].IsPaused {
		t.Errorf("expected pause then resume events, got %+v", emitted)
	}

	service.ClearBackoff()
	if status2 := service.GetDetailedStatus(); status2.BackoffCount != 0 {
		t.Errorf("expected BackoffCount=0 after ClearBackoff, got %d", status2.BackoffCount)
	}
}
