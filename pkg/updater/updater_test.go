package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func newMockReleasesServer(t *testing.T, releases []GitHubRelease) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/makswh/ducke/releases" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(releases)
			return
		}
		if r.URL.Path == "/download/ducke.zip" {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write([]byte("PK\x03\x04mock-update-payload"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
}

func TestCheckForUpdates_AssetSelectionAndMissingFallback(t *testing.T) {
	releasesWithMissingNewest := []GitHubRelease{
		{
			TagName: "v1.2.6",
			Name:    "Ducke v1.2.6",
			HTMLURL: "https://github.com/makswh/ducke/releases/tag/v1.2.6",
			Assets:  nil,
		},
		{
			TagName: "v1.2.5",
			Name:    "Ducke v1.2.5",
			HTMLURL: "https://github.com/makswh/ducke/releases/tag/v1.2.5",
			Assets: []GitHubAsset{
				{Name: "Ducke-v1.2.5-windows-x64.zip", Size: 100, BrowserDownloadURL: "https://example.com/win.zip"},
				{Name: "Ducke-v1.2.5-linux-x64.tar.gz", Size: 100, BrowserDownloadURL: "https://example.com/linux.tar.gz"},
				{Name: "Ducke-v1.2.5-SteamDeck.zip", Size: 100, BrowserDownloadURL: "https://example.com/deck.zip"},
			},
		},
		{
			TagName: "v1.2.9",
			Draft:   true,
			Assets: []GitHubAsset{
				{Name: "Ducke-v1.2.9-windows-x64.zip", Size: 100, BrowserDownloadURL: "https://example.com/draft.zip"},
				{Name: "Ducke-v1.2.9-linux-x64.tar.gz", Size: 100, BrowserDownloadURL: "https://example.com/draft.tar.gz"},
			},
		},
		{
			TagName:    "v1.2.8",
			Prerelease: true,
			Assets: []GitHubAsset{
				{Name: "Ducke-v1.2.8-windows-x64.zip", Size: 100, BrowserDownloadURL: "https://example.com/pre.zip"},
				{Name: "Ducke-v1.2.8-linux-x64.tar.gz", Size: 100, BrowserDownloadURL: "https://example.com/pre.tar.gz"},
			},
		},
	}

	srv := newMockReleasesServer(t, releasesWithMissingNewest)
	defer srv.Close()

	// Case 1: Current 1.2.3 -> skips asset-less v1.2.6, draft v1.2.9, prerelease v1.2.8, selects v1.2.5
	u1 := NewUpdater("makswh/ducke", "1.2.3", t.TempDir())
	u1.APIBaseURL = srv.URL
	info1, err := u1.CheckForUpdates(context.Background())
	if err != nil {
		t.Fatalf("Case 1 CheckForUpdates error: %v", err)
	}
	if !info1.HasUpdate || info1.AssetMissing || info1.LatestVersion != "v1.2.5" || info1.DownloadURL == "" {
		t.Fatalf("Case 1 unexpected info: %+v", info1)
	}

	// Case 2: Current 1.2.5 -> v1.2.6 exists with 0 assets -> HasUpdate=false, AssetMissing=true
	u2 := NewUpdater("makswh/ducke", "1.2.5", t.TempDir())
	u2.APIBaseURL = srv.URL
	info2, err := u2.CheckForUpdates(context.Background())
	if err != nil {
		t.Fatalf("Case 2 CheckForUpdates error: %v", err)
	}
	if info2.HasUpdate || !info2.AssetMissing || info2.LatestVersion != "v1.2.6" || info2.DownloadURL != "" {
		t.Fatalf("Case 2 unexpected info: %+v", info2)
	}

	// Case 3: Current 1.2.6 with newer v1.2.7 having assets -> HasUpdate=true
	srv3 := newMockReleasesServer(t, []GitHubRelease{
		{
			TagName: "v1.2.7",
			Name:    "Ducke v1.2.7",
			Assets: []GitHubAsset{
				{Name: "Ducke-v1.2.7-windows-x64.zip", Size: 22, BrowserDownloadURL: srv.URL + "/download/ducke.zip"},
				{Name: "Ducke-v1.2.7-linux-x64.tar.gz", Size: 22, BrowserDownloadURL: srv.URL + "/download/ducke.zip"},
				{Name: "Ducke-v1.2.7-SteamDeck.zip", Size: 22, BrowserDownloadURL: srv.URL + "/download/ducke.zip"},
			},
		},
	})
	defer srv3.Close()

	u3 := NewUpdater("makswh/ducke", "1.2.6", t.TempDir())
	u3.APIBaseURL = srv3.URL
	info3, err := u3.CheckForUpdates(context.Background())
	if err != nil {
		t.Fatalf("Case 3 CheckForUpdates error: %v", err)
	}
	if !info3.HasUpdate || info3.AssetMissing || info3.LatestVersion != "v1.2.7" || info3.DownloadURL == "" {
		t.Fatalf("Case 3 unexpected info: %+v", info3)
	}

	// Verify DownloadUpdate against mock server
	var sawDone bool
	destPath, err := u3.DownloadUpdate(context.Background(), func(p UpdateProgress) {
		if p.Done {
			sawDone = true
		}
	})
	if err != nil {
		t.Fatalf("DownloadUpdate error: %v", err)
	}
	if !sawDone {
		t.Errorf("expected DownloadUpdate progress callback with Done=true")
	}
	if _, err := os.Stat(destPath); err != nil {
		t.Errorf("expected downloaded file at %s: %v", destPath, err)
	}
	if st := u3.GetStatus(); st.State != "ready_to_install" {
		t.Errorf("expected state ready_to_install, got %q", st.State)
	}
}

func TestCleanReleaseNotes(t *testing.T) {
	boilerplate := "**Full Changelog**: https://github.com/makswh/ducke/compare/v1.3.6...v1.3.7\n\n**Full Changelog**: https://github.com/makswh/ducke/compare/v1.3.6...v1.3.7\n"
	if got := cleanReleaseNotes(boilerplate); got != "" {
		t.Fatalf("expected empty string for boilerplate notes, got %q", got)
	}

	mixed := "### Исправления\r\n- Фикс #1\r\n\r\n\r\n- Фикс #2\r\n\r\n**Full Changelog**: https://github.com/makswh/ducke/compare/v1.3.7...v1.3.8\r\n"
	want := "### Исправления\n- Фикс #1\n\n- Фикс #2"
	if got := cleanReleaseNotes(mixed); got != want {
		t.Fatalf("cleanReleaseNotes mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestExtractChangelogSection(t *testing.T) {
	md := "# Changelog\n\n## [1.3.8] - 2026-12-28\n\n### Новое\n- Пункт A\n\n## [1.3.7] - 2026-12-27\n- Старый пункт\n"
	got := extractChangelogSection(md, "v1.3.8")
	want := "### Новое\n- Пункт A"
	if got != want {
		t.Fatalf("extractChangelogSection mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if empty := extractChangelogSection(md, "v9.9.9"); empty != "" {
		t.Fatalf("expected empty for missing version, got %q", empty)
	}
}

func TestCheckForUpdates_FallsBackToChangelogWhenBodyIsBoilerplate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/makswh/ducke/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]GitHubRelease{
			{
				TagName: "v1.3.8",
				Name:    "Ducke v1.3.8",
				Body:    "**Full Changelog**: https://github.com/makswh/ducke/compare/v1.3.7...v1.3.8\n\n**Full Changelog**: https://github.com/makswh/ducke/compare/v1.3.7...v1.3.8",
				Assets: []GitHubAsset{
					{Name: "Ducke-windows-amd64.zip", Size: 100, BrowserDownloadURL: "https://example.com/win.zip"},
					{Name: "Ducke-linux-amd64.tar.gz", Size: 100, BrowserDownloadURL: "https://example.com/linux.tar.gz"},
				},
			},
		})
	})
	mux.HandleFunc("/makswh/ducke/v1.3.8/CHANGELOG.md", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("# Changelog\n\n## [1.3.8] - 2026-12-28\n\n### Исправления\n- Реальный список изменений\n\n## [1.3.7] - 2026-12-27\n- Старое\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u := NewUpdater("makswh/ducke", "1.3.7", t.TempDir())
	u.APIBaseURL = srv.URL
	u.RawBaseURL = srv.URL
	info, err := u.CheckForUpdates(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdates error: %v", err)
	}
	want := "### Исправления\n- Реальный список изменений"
	if info.ReleaseNotes != want {
		t.Fatalf("unexpected ReleaseNotes:\ngot:  %q\nwant: %q", info.ReleaseNotes, want)
	}
}
