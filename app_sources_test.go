package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
)

func newTestAppWithDB(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &App{
		appDataDir: dir,
		cfgManager: cfgMgr,
		db:         db,
	}
}

func TestFetchHydraSource_LocalFile(t *testing.T) {
	tempDir := t.TempDir()

	srcData := database.HydraSourceFile{
		Name: "Local Test Repo",
		Downloads: []database.HydraDownloadItem{
			{
				Title:      "Local Game 1",
				URIs:       []string{"magnet:?xt=urn:btih:local1"},
				FileSize:   "10 GB",
				UploadDate: "2024-05-01",
			},
			{
				Title:      "Local Game 2",
				URIs:       []string{"magnet:?xt=urn:btih:local2"},
				FileSize:   "5 GB",
				UploadDate: "2024-05-02",
			},
		},
	}

	jsonBytes, err := json.Marshal(srcData)
	if err != nil {
		t.Fatal(err)
	}

	jsonPath := filepath.Join(tempDir, "repo.json")
	if err := os.WriteFile(jsonPath, jsonBytes, 0644); err != nil {
		t.Fatal(err)
	}

	app := &App{appDataDir: tempDir}
	res, err := app.fetchHydraSource(jsonPath, "", "")
	if err != nil {
		t.Fatalf("fetchHydraSource failed for local file: %v", err)
	}

	if res.SourceName != "Local Test Repo" {
		t.Errorf("expected source name 'Local Test Repo', got '%s'", res.SourceName)
	}
	if len(res.SourceFile.Downloads) != 2 {
		t.Errorf("expected 2 downloads, got %d", len(res.SourceFile.Downloads))
	}
}

func TestStreamHydraSource_EdgeCases(t *testing.T) {
	// 1. UTF-8 BOM + unknown fields + "name" AFTER "downloads"
	payload := "\xef\xbb\xbf" + `{
		"extra": {"nested": [1, 2, 3]},
		"downloads": [
			{"title": "Game A", "fileSize": "4 GB", "uris": ["magnet:?xt=urn:btih:aaa"]},
			{"title": "Game B", "fileSize": "8 GB", "uris": ["magnet:?xt=urn:btih:bbb"]}
		],
		"name": "Late Name Repo"
	}`

	var got []database.HydraDownloadItem
	name, total, err := streamHydraSource(strings.NewReader(payload), "fallback", 1, func(batch []database.HydraDownloadItem) error {
		got = append(got, batch...)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "Late Name Repo" || total != 2 || len(got) != 2 {
		t.Fatalf("unexpected result: name=%q total=%d len=%d", name, total, len(got))
	}

	// 2. Truncated JSON must error
	truncated := `{"name": "Broken", "downloads": [{"title": "Game A", "uris": ["magnet:?xt=urn:btih:aaa"]}`
	if _, _, err := streamHydraSource(strings.NewReader(truncated), "fallback", 10, nil); err == nil {
		t.Fatal("expected error for truncated JSON")
	}

	// 3. Empty downloads must error
	empty := `{"name": "Empty", "downloads": []}`
	if _, _, err := streamHydraSource(strings.NewReader(empty), "fallback", 10, nil); err == nil {
		t.Fatal("expected error for empty downloads")
	}
}

func TestFetchHydraSource_HTTP_GzipDeflateAndCaching(t *testing.T) {
	tempDir := t.TempDir()

	srcData := database.HydraSourceFile{
		Name: "Remote Gzip Repo",
		Downloads: []database.HydraDownloadItem{
			{
				Title:      "Remote Game 1",
				URIs:       []string{"magnet:?xt=urn:btih:rem1"},
				FileSize:   "15.5 GB",
				UploadDate: "2024-06-01",
			},
		},
	}

	rawJSON, _ := json.Marshal(srcData)
	var gzBuf bytes.Buffer
	gzWriter := gzip.NewWriter(&gzBuf)
	_, _ = gzWriter.Write(rawJSON)
	_ = gzWriter.Close()
	gzippedBytes := gzBuf.Bytes()

	var zlBuf bytes.Buffer
	zlWriter := zlib.NewWriter(&zlBuf)
	_, _ = zlWriter.Write(rawJSON)
	_ = zlWriter.Close()
	deflatedBytes := zlBuf.Bytes()

	const testETag = `"repo-etag-12345"`
	const testLastModified = "Wed, 21 Oct 2026 12:00:00 GMT"

	serverCalls := 0
	mode := "gzip"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverCalls++
		if r.Header.Get("If-None-Match") == testETag && mode == "gzip" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", testETag)
		w.Header().Set("Last-Modified", testLastModified)
		if mode == "deflate" {
			w.Header().Set("Content-Encoding", "deflate")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(deflatedBytes)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gzippedBytes)
	}))
	defer ts.Close()

	app := &App{appDataDir: tempDir}

	// 1. Gzip fetch
	res1, err := app.fetchHydraSource(ts.URL, "", "")
	if err != nil {
		t.Fatalf("first fetchHydraSource failed: %v", err)
	}
	if res1.NotModified || res1.SourceName != "Remote Gzip Repo" || res1.ETag != testETag || len(res1.SourceFile.Downloads) != 1 {
		t.Fatalf("unexpected res1: %+v", res1)
	}

	// 2. 304 Not Modified
	res2, err := app.fetchHydraSource(ts.URL, res1.ETag, res1.LastModified)
	if err != nil || !res2.NotModified {
		t.Fatalf("expected 304 NotModified, got res=%+v err=%v", res2, err)
	}

	// 3. Deflate encoding support
	mode = "deflate"
	res3, err := app.fetchHydraSource(ts.URL+"/deflate", "", "")
	if err != nil || len(res3.SourceFile.Downloads) != 1 {
		t.Fatalf("deflate fetch failed: res=%+v err=%v", res3, err)
	}
}

func TestSyncTorrentSources_304PartialFailureAndNoLostUpdates(t *testing.T) {
	app := newTestAppWithDB(t)

	const etagOK = `"ok-v1"`
	var okCalls int
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalls++
		if r.Header.Get("If-None-Match") == etagOK {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		time.Sleep(30 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", etagOK)
		_, _ = w.Write([]byte(`{"name":"OK Repo","downloads":[{"title":"Alpha","uris":["magnet:?xt=urn:btih:alpha"]}]}`))
	}))
	defer okServer.Close()

	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failServer.Close()

	if _, err := app.AddTorrentSource(okServer.URL); err != nil {
		t.Fatalf("AddTorrentSource(ok) failed: %v", err)
	}
	// Seed a failing source directly
	if err := app.cfgManager.MutateTorrentSources(func(sources []config.TorrentSourceConfig) ([]config.TorrentSourceConfig, bool, error) {
		sources = append(sources, config.TorrentSourceConfig{
			ID:      "src_fail",
			Name:    "Fail Repo",
			URL:     failServer.URL,
			Enabled: true,
		})
		return sources, true, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Sync while concurrently modifying unrelated setting (must not be lost)
	var wg sync.WaitGroup
	var rep *SourceSyncReport
	wg.Add(2)
	go func() {
		defer wg.Done()
		rep, _ = app.SyncTorrentSourcesDetailed(false)
	}()
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		_ = app.cfgManager.SetTorrentAllowedCountries([]string{"DE", "KZ"})
	}()
	wg.Wait()

	if rep == nil || rep.NotModified != 1 || rep.Failed != 1 || rep.DataChanged {
		t.Fatalf("unexpected sync report: %+v", rep)
	}
	countries := app.cfgManager.GetSettings().TorrentAllowedCountries
	if len(countries) != 2 || countries[0] != "DE" || countries[1] != "KZ" {
		t.Fatalf("unrelated setting lost during sync: %v", countries)
	}

	// Verify per-source error metadata persisted
	var failSrc *config.TorrentSourceConfig
	for _, s := range app.GetTorrentSources() {
		if s.ID == "src_fail" {
			cp := s
			failSrc = &cp
		}
	}
	if failSrc == nil || failSrc.LastStatus != "error" || failSrc.LastError == "" {
		t.Fatalf("expected error status/message persisted for failing source, got %+v", failSrc)
	}

	// Force sync bypasses ETag
	callsBefore := okCalls
	repForce, err := app.SyncTorrentSourcesDetailed(true)
	if err != nil {
		t.Fatal(err)
	}
	if okCalls <= callsBefore || repForce.Succeeded != 1 {
		t.Fatalf("expected force sync to re-fetch OK source, calls=%d->%d report=%+v", callsBefore, okCalls, repForce)
	}

	// Remove source deletes disk cache file
	cachePath := app.sourceCachePath(okServer.URL)
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("expected cache file to exist before removal: %v", err)
	}
	var okID string
	for _, s := range app.GetTorrentSources() {
		if s.URL == okServer.URL {
			okID = s.ID
		}
	}
	if err := app.RemoveTorrentSource(okID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("expected cache file removed after RemoveTorrentSource, stat err=%v", err)
	}

	// Now only fail source remains -> SyncTorrentSources() must return error
	if err := app.SyncTorrentSources(); err == nil {
		t.Fatal("expected SyncTorrentSources() to return error when all enabled sources fail")
	}
}
