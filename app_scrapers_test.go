package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gamevault/pkg/scrapers"
)

func TestAppScraperHelperProcess(t *testing.T) {
	if os.Getenv("DUCKE_APP_SCRAPER_HELPER") != "1" {
		return
	}
	outPath := os.Getenv("DUCKE_OUTPUT_PATH")
	payload := `{"name":"E2E Addon Source","downloads":[{"title":"Addon Game Alpha","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"fileSize":"7 GB","uploadDate":"2026-02-01"}]}`
	_ = os.MkdirAll(filepath.Dir(outPath), 0755)
	if err := os.WriteFile(outPath, []byte(payload), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(`{"type":"result","items":1}`)
	os.Exit(0)
}

func TestAppScrapers_EndToEndImportAndRemove(t *testing.T) {
	app := newTestAppWithDB(t)
	app.initScraperManager()
	t.Cleanup(func() {
		if app.scraperManager != nil {
			app.scraperManager.Shutdown()
		}
	})

	addonDir := filepath.Join(t.TempDir(), "e2e-addon")
	if err := os.MkdirAll(addonDir, 0755); err != nil {
		t.Fatal(err)
	}
	binName := "helper"
	if runtime.GOOS == "windows" {
		binName = "helper.exe"
	}
	src, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	dst, err := os.OpenFile(filepath.Join(addonDir, binName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		_ = src.Close()
		t.Fatal(err)
	}
	_, _ = io.Copy(dst, src)
	_ = src.Close()
	_ = dst.Close()

	manifest := scrapers.Manifest{
		SchemaVersion: 1,
		ID:            "e2e-addon",
		Name:          "E2E Addon",
		Version:       "1.0.0",
		Runtime: scrapers.RuntimeConfig{
			Type:  "binary",
			Entry: scrapers.PlatformEntry{Default: binName},
			Args:  []scrapers.ArgTemplate{{Literal: "-test.run=TestAppScraperHelperProcess"}},
			Env:   map[string]string{"DUCKE_APP_SCRAPER_HELPER": "1"},
		},
		Sources: []scrapers.SourceSpec{
			{ID: "feed", Name: "E2E Feed"},
		},
	}
	mb, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(addonDir, "manifest.json"), mb, 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := app.scraperManager.InstallFromFolder(addonDir); err != nil {
		t.Fatalf("InstallFromFolder failed: %v", err)
	}

	if err := app.scraperManager.RunSourceSync(context.Background(), "e2e-addon", "feed", "update"); err != nil {
		t.Fatalf("RunSourceSync failed: %v", err)
	}

	sources := app.GetTorrentSources()
	if len(sources) != 1 || sources[0].ManagedByAddon != "e2e-addon" || sources[0].AddonSourceID != "feed" {
		t.Fatalf("expected 1 managed TorrentSourceConfig, got %+v", sources)
	}

	games, err := app.db.GetTorrentGames()
	if err != nil || len(games) != 1 || games[0].CleanTitle != "Addon Game Alpha" {
		t.Fatalf("expected imported game 'Addon Game Alpha', got %+v err=%v", games, err)
	}

	if err := NewScrapersAPI(app).RemoveScraperAddon("e2e-addon", true); err != nil {
		t.Fatalf("RemoveScraperAddon failed: %v", err)
	}
	if len(app.GetTorrentSources()) != 0 {
		t.Fatalf("expected managed source removed")
	}
	gamesAfter, err := app.db.GetTorrentGames()
	if err != nil || len(gamesAfter) != 0 {
		t.Fatalf("expected imported games deleted, got %+v err=%v", gamesAfter, err)
	}
}
