package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/database"
)

type rewriteTransport struct {
	base   http.RoundTripper
	target string
}

func (t *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	targetURL := strings.TrimPrefix(t.target, "http://")
	clone.URL.Scheme = "http"
	clone.URL.Host = targetURL
	clone.Host = targetURL
	return t.base.RoundTrip(clone)
}

func TestAdaptiveLimiter_PriorityFailFastDuringCooldown(t *testing.T) {
	limiter := NewAdaptiveLimiter()
	limiter.TriggerCooldown(5 * time.Second)

	start := time.Now()
	errHeavy := limiter.TakeHeavyCtx(context.Background(), true)
	errFast := limiter.TakeFastCtx(context.Background(), true)
	elapsed := time.Since(start)

	if !errors.Is(errHeavy, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited for priority heavy during cooldown, got %v", errHeavy)
	}
	if !errors.Is(errFast, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited for priority fast during cooldown, got %v", errFast)
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("expected fail-fast return, took %v", elapsed)
	}
	if limiter.CooldownRemaining() <= 0 {
		t.Fatalf("expected positive CooldownRemaining")
	}
}

func TestMemoryCache_NegativeCachingAndPurge(t *testing.T) {
	cache := NewMemoryCache()

	// Negative icon caching
	cache.SetIconResult(101, "", 5*time.Minute)
	if icon, ok := cache.GetIcon(101); !ok || icon != "" {
		t.Fatalf("expected cached empty icon hit, got (%q, %v)", icon, ok)
	}

	// Negative review summary (0 reviews)
	cache.SetReviewSummary(102, "", 0, 0, 0, 5*time.Minute)
	if _, _, tot, _, ok := cache.GetReviewSummary(102); !ok || tot != 0 {
		t.Fatalf("expected cached 0-review hit, got tot=%d ok=%v", tot, ok)
	}

	// Negative tags caching
	cache.SetTags(103, []string{}, 5*time.Minute)
	if tags, ok := cache.GetTags(103); !ok || len(tags) != 0 {
		t.Fatalf("expected cached empty tags hit, got (%v, %v)", tags, ok)
	}

	// CDN & reviews page caches
	cache.SetCDN("https://cdn.example/a.jpg", false, 5*time.Minute)
	if exists, ok := cache.GetCDN("https://cdn.example/a.jpg"); !ok || exists {
		t.Fatalf("expected cached CDN false hit, got (%v, %v)", exists, ok)
	}
	cache.SetReviewsPage("1:ru:*", &SteamReviewsResponse{TotalReviews: 42}, 5*time.Minute)
	if page, ok := cache.GetReviewsPage("1:ru:*"); !ok || page.TotalReviews != 42 {
		t.Fatalf("expected cached reviews page hit")
	}

	// Expired entries purged across all maps
	cache.SetReviewSummary(201, "Bad", 10, 5, 1, -1*time.Second)
	cache.SetTags(202, []string{"Indie"}, -1*time.Second)
	cache.SetCDN("https://cdn.example/old.jpg", true, -1*time.Second)
	cache.SetReviewsPage("old", &SteamReviewsResponse{}, -1*time.Second)
	cache.mu.Lock()
	cache.purgeExpiredLocked()
	rLen := len(cache.reviewScores)
	tLen := len(cache.appTags)
	cLen := len(cache.cdnEntries)
	pLen := len(cache.reviewsPages)
	cache.mu.Unlock()

	if rLen != 1 || tLen != 1 || cLen != 1 || pLen != 1 {
		t.Fatalf("purgeExpiredLocked missed expired entries: reviews=%d tags=%d cdn=%d pages=%d", rLen, tLen, cLen, pLen)
	}
}

func TestSteamService_EnrichGameNilSafe(t *testing.T) {
	db, err := database.InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	svc := NewSteamService(db)
	if _, err := svc.EnrichGame(999999); err == nil {
		t.Fatal("expected error for non-existent game ID, got nil")
	}
}

func TestSteamService_TransientErrorTriggersBackoffNoStub(t *testing.T) {
	db, err := database.InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.UpsertTorrentGames("s1", "S1", []database.HydraDownloadItem{
		{Title: "Transient Game", URIs: []string{"magnet:?xt=urn:btih:trans1"}},
	}); err != nil {
		t.Fatal(err)
	}
	games, err := db.GetTorrentGames()
	if err != nil || len(games) != 1 {
		t.Fatalf("expected 1 game, got %d err=%v", len(games), err)
	}
	gameID := games[0].ID
	_ = db.ResetGameMetadata(gameID)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	svc := NewSteamService(db)
	svc.sgdb = nil
	svc.httpClient = &http.Client{
		Timeout:   3 * time.Second,
		Transport: &rewriteTransport{base: http.DefaultTransport, target: srv.URL},
	}

	svc.enrichSingleGame(context.Background(), database.GameEntity{
		ID:         gameID,
		CleanTitle: "Transient Game",
		SteamAppID: 55555,
	}, "Transient Game", nil)

	if atomic.LoadInt32(&hits) == 0 {
		t.Fatal("expected at least 1 HTTP call")
	}
	if !svc.inBackoff(gameID) {
		t.Fatal("expected game to be placed into transient backoff")
	}
	if synced, err := db.IsGameSynced(gameID); err != nil || synced {
		t.Fatalf("expected game NOT to be marked synced on HTTP 500, synced=%v err=%v", synced, err)
	}
	if meta, err := db.GetSteamMetadataFromCache(55555); err == nil && meta != nil {
		t.Fatalf("expected NO 24h stub saved on HTTP 500, got %+v", meta)
	}
}

func TestSteamService_SearchStopsOn429AndCachesCommunityIcon(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if strings.HasPrefix(r.URL.Path, "/search/suggest") {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/actions/SearchApps/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"appid":"730","name":"Counter-Strike 2","icon":"https://cdn.example/730.jpg","logo":""}]`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := NewSteamService(nil)
	svc.httpClient = &http.Client{
		Timeout:   3 * time.Second,
		Transport: &rewriteTransport{base: http.DefaultTransport, target: srv.URL},
	}

	// 1. 429 on first suggest stops loop immediately (does NOT call storesearch/community)
	_, err := svc.SearchSteamCandidatesCtx(context.Background(), "Some Game Title", true)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("expected search to abort after 1 request on 429, got %d calls", got)
	}

	// 2. queryCommunitySearch caches icon URL in memCache
	svc2 := NewSteamService(nil)
	svc2.httpClient = &http.Client{
		Timeout:   3 * time.Second,
		Transport: &rewriteTransport{base: http.DefaultTransport, target: srv.URL},
	}
	cands, err := svc2.queryCommunitySearch(context.Background(), "Counter-Strike 2", "Counter-Strike 2", true)
	if err != nil || len(cands) != 1 {
		t.Fatalf("queryCommunitySearch failed: cands=%+v err=%v", cands, err)
	}
	if icon, ok := svc2.memCache.GetIcon(730); !ok || icon != "https://cdn.example/730.jpg" {
		t.Fatalf("expected icon cached from SearchApps, got (%q, %v)", icon, ok)
	}
}

func TestSteamService_FetchCommunityHubInfo_SingleCall(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`
			<html><head><title>Steam Community :: Portal 2</title></head>
			<body>
				<div class="apphub_AppName">Portal 2</div>
				<img src="https://avatars.steamstatic.com/community_assets/images/apps/620/abcdef0123456789.jpg" />
			</body></html>
		`))
	}))
	defer srv.Close()

	svc := NewSteamService(nil)
	svc.httpClient = &http.Client{
		Timeout:   3 * time.Second,
		Transport: &rewriteTransport{base: http.DefaultTransport, target: srv.URL},
	}

	title, icon := svc.fetchCommunityHubInfo(context.Background(), 620, true)
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected exactly 1 HTTP request, got %d", hits)
	}
	if title != "Portal 2" {
		t.Errorf("expected title 'Portal 2', got %q", title)
	}
	if icon != "https://avatars.steamstatic.com/community_assets/images/apps/620/abcdef0123456789.jpg" {
		t.Errorf("unexpected icon URL: %q", icon)
	}
}

func TestSteamGridDBService_SingleFlight(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		time.Sleep(25 * time.Millisecond)
		if strings.Contains(r.URL.Path, "autocomplete") {
			_, _ = w.Write([]byte(`{"success":true,"data":[{"id":42,"name":"Hollow Knight"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"game":{"id":42,"name":"Hollow Knight"},"grids":[{"id":1,"width":600,"height":900,"url":"https://sgdb/cover.jpg"}],"heroes":[],"logos":[],"icons":[]}}`))
	}))
	defer srv.Close()

	sgdb := NewSteamGridDBService("")
	sgdb.httpClient = &http.Client{
		Timeout:   3 * time.Second,
		Transport: &rewriteTransport{base: http.DefaultTransport, target: srv.URL},
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assets, err := sgdb.FindAssetsForGameCtx(context.Background(), "Hollow Knight")
			if err != nil || assets == nil || assets.CoverURL != "https://sgdb/cover.jpg" {
				t.Errorf("unexpected SGDB result: assets=%+v err=%v", assets, err)
			}
		}()
	}
	wg.Wait()

	// Exactly 1 autocomplete + 1 home fetch across 6 concurrent callers
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("expected 2 total HTTP calls (1 search + 1 assets), got %d", got)
	}
}
