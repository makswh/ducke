package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gamevault/pkg/database"
)

func TestFetchHydraSource_LocalFile(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_source_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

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

func TestFetchHydraSource_HTTP_GzipAndCaching(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ducke_http_source_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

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

	const testETag = `"repo-etag-12345"`
	const testLastModified = "Wed, 21 Oct 2026 12:00:00 GMT"

	serverCalls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverCalls++
		if r.Header.Get("If-None-Match") == testETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("ETag", testETag)
		w.Header().Set("Last-Modified", testLastModified)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gzippedBytes)
	}))
	defer ts.Close()

	app := &App{appDataDir: tempDir}

	// 1. First fetch: downloads gzipped payload, parses it, caches it
	res1, err := app.fetchHydraSource(ts.URL, "", "")
	if err != nil {
		t.Fatalf("first fetchHydraSource failed: %v", err)
	}
	if res1.NotModified {
		t.Fatal("expected fresh data, got NotModified")
	}
	if res1.SourceName != "Remote Gzip Repo" {
		t.Errorf("expected 'Remote Gzip Repo', got '%s'", res1.SourceName)
	}
	if res1.ETag != testETag {
		t.Errorf("expected ETag '%s', got '%s'", testETag, res1.ETag)
	}
	if len(res1.SourceFile.Downloads) != 1 {
		t.Errorf("expected 1 download, got %d", len(res1.SourceFile.Downloads))
	}

	// 2. Second fetch with ETag: should receive 304 Not Modified
	res2, err := app.fetchHydraSource(ts.URL, res1.ETag, res1.LastModified)
	if err != nil {
		t.Fatalf("second fetchHydraSource failed: %v", err)
	}
	if !res2.NotModified {
		t.Fatal("expected 304 NotModified, got fresh data")
	}

	if serverCalls != 2 {
		t.Errorf("expected 2 server requests, got %d", serverCalls)
	}
}
