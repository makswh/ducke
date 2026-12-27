package ddl

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGrouperWithUserExample(t *testing.T) {
	uris := []string{
		"https://gofile.io/d/7vkx6I",
		"https://small.fileditchstuff.me/s16/dLITTKHFdhziMVEMuyrn.rar",
		"https://pixeldrain.com/u/2QYQVULw",
		"https://1fichier.com/?d79rdlypo3qdf4tfyhfv",
		"https://gofile.io/d/2ElBtJ",
		"https://small.fileditchstuff.me/s16/nSVyQTMnbjLNDpdYuClK.rar",
		"https://pixeldrain.com/u/DssFWXh4",
		"https://1fichier.com/?qxanthc19ntz7a2k4hcr",
	}

	grouper := NewGrouper("")
	plan, err := grouper.BuildPlan(uris, "")
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}

	if len(plan.Parts) != 2 {
		t.Fatalf("expected 2 parts, got %d", len(plan.Parts))
	}

	if len(plan.AvailableHosts) != 4 {
		t.Fatalf("expected 4 available hosts, got %d: %v", len(plan.AvailableHosts), plan.AvailableHosts)
	}

	// Priority order: PixelDrain -> GoFile -> Fileditch -> 1fichier
	if plan.SelectedHoster != HosterPixelDrain {
		t.Errorf("expected selected hoster %s, got %s", HosterPixelDrain, plan.SelectedHoster)
	}

	for i, part := range plan.Parts {
		if part.PartIndex != i+1 {
			t.Errorf("part index mismatch: expected %d, got %d", i+1, part.PartIndex)
		}
		if len(part.Mirrors) != 4 {
			t.Errorf("part %d: expected 4 mirrors, got %d", part.PartIndex, len(part.Mirrors))
		}
		if part.SelectedURL == nil || part.SelectedURL.Hoster != HosterPixelDrain {
			t.Errorf("part %d: expected selected URL to be PixelDrain", part.PartIndex)
		}
	}

	// Test with preferred hoster override: GoFile
	planGoFile, err := grouper.BuildPlan(uris, HosterGoFile)
	if err != nil {
		t.Fatalf("BuildPlan with preferred hoster failed: %v", err)
	}
	if planGoFile.SelectedHoster != HosterGoFile {
		t.Errorf("expected selected hoster %s, got %s", HosterGoFile, planGoFile.SelectedHoster)
	}
	if planGoFile.Parts[0].SelectedURL.OriginalURL != "https://gofile.io/d/7vkx6I" {
		t.Errorf("expected part 1 gofile url https://gofile.io/d/7vkx6I, got %s", planGoFile.Parts[0].SelectedURL.OriginalURL)
	}
	if planGoFile.Parts[1].SelectedURL.OriginalURL != "https://gofile.io/d/2ElBtJ" {
		t.Errorf("expected part 2 gofile url https://gofile.io/d/2ElBtJ, got %s", planGoFile.Parts[1].SelectedURL.OriginalURL)
	}
}

func TestWebsiteTokenGeneration(t *testing.T) {
	// 1. Account creation token (empty accountToken)
	tokenAcc := generateWebsiteToken(gofileUserAgent, "", gofilePrimarySalt)
	if len(tokenAcc) != 64 {
		t.Fatalf("expected 64-char SHA256 hex string, got %d chars: %s", len(tokenAcc), tokenAcc)
	}

	// 2. Content retrieval token (with apiToken and primary salt)
	tokenContent := generateWebsiteToken(gofileUserAgent, "test_token_123", gofilePrimarySalt)
	if len(tokenContent) != 64 {
		t.Fatalf("expected 64-char SHA256 hex string, got %d chars: %s", len(tokenContent), tokenContent)
	}

	// 3. Content retrieval token with secondary salt
	tokenContentSec := generateWebsiteToken(gofileUserAgent, "test_token_123", gofileSecondarySalt)
	if len(tokenContentSec) != 64 {
		t.Fatalf("expected 64-char SHA256 hex string, got %d chars: %s", len(tokenContentSec), tokenContentSec)
	}

	if tokenContent == tokenContentSec {
		t.Fatalf("different salts should produce different tokens")
	}
}

func TestGrouperIgnoresMagnetLinks(t *testing.T) {
	uris := []string{
		"magnet:?xt=urn:btih:b6dd88bf126a7f770ebd5d75a129596d368cfc0e&dn=Baldur%27s+Gate+3",
		"https://gofile.io/d/TOlKmF",
		"https://pixeldrain.com/u/abc12345",
	}

	grouper := NewGrouper("")
	plan, err := grouper.BuildPlan(uris, "")
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}

	// Verify magnet link was completely omitted from DDL plan
	for _, part := range plan.Parts {
		for _, m := range part.Mirrors {
			if m.Hoster == "" || m.Hoster == "Direct" && m.OriginalURL[:7] == "magnet:" {
				t.Fatalf("magnet URI should never be treated as a DDL mirror: %s", m.OriginalURL)
			}
		}
	}

	if len(plan.Parts) != 1 {
		t.Fatalf("expected 1 DDL part, got %d", len(plan.Parts))
	}
}

func TestSanitizeFilename_TraversalAndReserved(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"../../evil.exe", "evil.exe"},
		{`..\sub\CON.rar`, "_CON.rar"},
		{"game:part1?.zip", "game_part1_.zip"},
		{"   ...   ", "download.bin"},
		{"/", "download.bin"},
		{"valid-archive.part01.rar", "valid-archive.part01.rar"},
	}
	for _, tc := range cases {
		if got := SanitizeFilename(tc.in); got != tc.want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDirectResolver_ProbesAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive.zip":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Disposition", `attachment; filename="../../bad:name.zip"`)
			w.Header().Set("Content-Range", "bytes 0-0/2048")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("P"))
		case "/missing.rar":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	resolver := NewDirectResolver()
	item, err := resolver.Resolve(context.Background(), srv.URL+"/archive.zip")
	if err != nil {
		t.Fatalf("expected successful resolve via Range fallback, got %v", err)
	}
	if item.SizeBytes != 2048 {
		t.Errorf("expected SizeBytes=2048, got %d", item.SizeBytes)
	}
	if item.Filename != "bad_name.zip" {
		t.Errorf("expected sanitized filename bad_name.zip, got %q", item.Filename)
	}
	if _, hasReferer := item.Headers["Referer"]; hasReferer {
		t.Errorf("non-Fileditch direct URL should not inject fileditch.com Referer header")
	}

	missingItem, missingErr := resolver.Resolve(context.Background(), srv.URL+"/missing.rar")
	if missingErr == nil {
		t.Fatal("expected error for 404 URL")
	}
	if missingItem != nil {
		t.Errorf("expected nil ResolvedItem on error, got %+v", missingItem)
	}
}

func TestGrouper_DeduplicatesDuplicateURLs(t *testing.T) {
	uris := []string{
		"https://pixeldrain.com/u/abc12345",
		"  https://pixeldrain.com/u/abc12345 ",
	}
	grouper := NewGrouper("")
	plan, err := grouper.BuildPlan(uris, "")
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}
	if len(plan.Parts) != 1 {
		t.Fatalf("expected duplicate URL to collapse into 1 part, got %d", len(plan.Parts))
	}
}

func TestDoHCacheCap(t *testing.T) {
	dohCacheMu.Lock()
	dohCache = make(map[string]dohEntry)
	dohCacheMu.Unlock()
	t.Cleanup(func() {
		dohCacheMu.Lock()
		dohCache = make(map[string]dohEntry)
		dohCacheMu.Unlock()
	})

	cacheIPs("expired.example", []string{"1.1.1.1"}, -time.Minute)
	for i := 0; i < maxDoHCacheEntries+15; i++ {
		cacheIPs(fmt.Sprintf("host-%d.example", i), []string{"127.0.0.1"}, time.Duration(i+1)*time.Minute)
	}

	dohCacheMu.RLock()
	defer dohCacheMu.RUnlock()
	if len(dohCache) > maxDoHCacheEntries {
		t.Fatalf("dohCache exceeded cap: got %d, want <= %d", len(dohCache), maxDoHCacheEntries)
	}
	if _, exists := dohCache["expired.example"]; exists {
		t.Fatal("expected expired DoH entry to be pruned first")
	}
}

func TestCloseIdleConnectionsSafeBeforeInit(t *testing.T) {
	CloseIdleConnections()
	_ = NewResilientHTTPClient(time.Second)
	CloseIdleConnections()
}

