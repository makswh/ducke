package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestSanitize_DownloadPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Testing Windows drive root normalization")
	}

	tests := []struct {
		input    string
		expected string
	}{
		{"F:", `F:\Ducke`},
		{`F:\`, `F:\Ducke`},
		{"D:", `D:\Ducke`},
		{`D:\`, `D:\Ducke`},
		{`C:\`, `C:\Ducke`},
		{`F:\Games`, `F:\Games`},
		{`D:\MyFolder\Games`, `D:\MyFolder\Games`},
		{"", `C:\Ducke`},
	}

	for _, tc := range tests {
		s := &AppSettings{
			DownloadPath: tc.input,
		}
		s.Sanitize()
		cleanGot := filepath.Clean(s.DownloadPath)
		cleanExp := filepath.Clean(tc.expected)
		if !strings.EqualFold(cleanGot, cleanExp) {
			t.Errorf("Sanitize(%q) = %q, expected %q", tc.input, s.DownloadPath, tc.expected)
		}
	}
}

func TestSaveSettings_DeleteTorrentSources(t *testing.T) {
	tempDir := t.TempDir()
	cm, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}

	// 1. Add a torrent source
	settings := cm.GetSettings()
	settings.TorrentSources = []TorrentSourceConfig{
		{ID: "src_1", Name: "Source 1", URL: "https://example.com/source.json", Enabled: true},
	}
	if err := cm.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings with source failed: %v", err)
	}
	if len(cm.GetSettings().TorrentSources) != 1 {
		t.Fatalf("expected 1 source, got %d", len(cm.GetSettings().TorrentSources))
	}

	// 2. Clear torrent sources by passing empty slice []
	settings.TorrentSources = []TorrentSourceConfig{}
	if err := cm.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings clearing sources failed: %v", err)
	}
	if len(cm.GetSettings().TorrentSources) != 0 {
		t.Errorf("expected 0 sources after clearing with empty slice, got %d", len(cm.GetSettings().TorrentSources))
	}

	// 3. SetTorrentSources with empty slice
	if err := cm.SetTorrentSources([]TorrentSourceConfig{}); err != nil {
		t.Fatalf("SetTorrentSources failed: %v", err)
	}
	if len(cm.GetSettings().TorrentSources) != 0 {
		t.Errorf("expected 0 sources after SetTorrentSources, got %d", len(cm.GetSettings().TorrentSources))
	}
}

func TestSaveSettings_TorrentAllowedCountries(t *testing.T) {
	tempDir := t.TempDir()
	cm, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}

	// 1. Normalization, deduplication, sorting, and filtering of invalid/sentinel codes
	settings := cm.GetSettings()
	settings.TorrentAllowedCountries = []string{"ru", " KZ ", "123", "USA", "zz", "ru", "de"}
	if err := cm.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got := cm.GetSettings().TorrentAllowedCountries
	want := []string{"DE", "KZ", "RU"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// 2. Omitted field (nil) preserves existing countries
	settings.TorrentAllowedCountries = nil
	if err := cm.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings with nil countries failed: %v", err)
	}
	if len(cm.GetSettings().TorrentAllowedCountries) != 3 {
		t.Fatalf("expected omitted field to preserve 3 countries, got %v", cm.GetSettings().TorrentAllowedCountries)
	}

	// 3. Explicit empty slice [] clears allowed countries
	settings.TorrentAllowedCountries = []string{}
	if err := cm.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings clearing countries failed: %v", err)
	}
	if len(cm.GetSettings().TorrentAllowedCountries) != 0 {
		t.Fatalf("expected 0 countries after clearing with [], got %v", cm.GetSettings().TorrentAllowedCountries)
	}

	// 4. SetTorrentAllowedCountries updates and persists
	if err := cm.SetTorrentAllowedCountries([]string{"kz", "ru"}); err != nil {
		t.Fatalf("SetTorrentAllowedCountries failed: %v", err)
	}
	if got := cm.GetSettings().TorrentAllowedCountries; len(got) != 2 || got[0] != "KZ" || got[1] != "RU" {
		t.Fatalf("unexpected countries after SetTorrentAllowedCountries: %v", got)
	}
}

func TestUpdateTorrentSources_ConcurrentNoLostUpdates(t *testing.T) {
	tempDir := t.TempDir()
	cm, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}

	if err := cm.SetTorrentSources([]TorrentSourceConfig{
		{ID: "src_1", Name: "Source 1", URL: "https://example.com/1.json", Enabled: true},
		{ID: "src_2", Name: "Source 2", URL: "https://example.com/2.json", Enabled: true},
	}); err != nil {
		t.Fatalf("SetTorrentSources failed: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = cm.UpdateTorrentSources(func(sources []TorrentSourceConfig) bool {
				for j := range sources {
					if sources[j].ID == "src_1" {
						sources[j].ItemCount = i + 1
						return true
					}
				}
				return false
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = cm.UpdateTorrentSources(func(sources []TorrentSourceConfig) bool {
				for j := range sources {
					if sources[j].ID == "src_2" {
						sources[j].ItemCount = (i + 1) * 10
						return true
					}
				}
				return false
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = cm.SetTorrentAllowedCountries([]string{"RU"})
		}
	}()
	wg.Wait()

	final := cm.GetSettings()
	if len(final.TorrentSources) != 2 {
		t.Fatalf("expected 2 sources, got %d", len(final.TorrentSources))
	}
	for _, s := range final.TorrentSources {
		if s.ID == "src_1" && s.ItemCount != 20 {
			t.Errorf("expected src_1 ItemCount=20, got %d", s.ItemCount)
		}
		if s.ID == "src_2" && s.ItemCount != 200 {
			t.Errorf("expected src_2 ItemCount=200, got %d", s.ItemCount)
		}
	}
	if len(final.TorrentAllowedCountries) != 1 || final.TorrentAllowedCountries[0] != "RU" {
		t.Errorf("expected allowed countries [RU], got %v", final.TorrentAllowedCountries)
	}
}

func TestConfigManager_AutoCheckUpdatesDefaultAndPersist(t *testing.T) {
	// 1. Fresh config defaults to true
	freshDir := t.TempDir()
	cm, err := NewConfigManager(freshDir)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}
	if !cm.GetSettings().AutoCheckUpdates {
		t.Fatalf("expected fresh config AutoCheckUpdates to default to true")
	}

	// 2. Saving false persists and reloads as false
	s := cm.GetSettings()
	s.AutoCheckUpdates = false
	if err := cm.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	cmReloaded, err := NewConfigManager(freshDir)
	if err != nil {
		t.Fatalf("reload NewConfigManager failed: %v", err)
	}
	if cmReloaded.GetSettings().AutoCheckUpdates {
		t.Fatalf("expected reloaded AutoCheckUpdates to be false")
	}

	// 3. Legacy JSON without autoCheckUpdates field defaults to true
	legacyDir := t.TempDir()
	legacyJSON := `{"downloadPath":"` + filepath.ToSlash(legacyDir) + `","maxConcurrentFiles":4,"theme":"dark"}`
	if err := os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(legacyJSON), 0644); err != nil {
		t.Fatalf("failed to write legacy config: %v", err)
	}
	cmLegacy, err := NewConfigManager(legacyDir)
	if err != nil {
		t.Fatalf("legacy NewConfigManager failed: %v", err)
	}
	if !cmLegacy.GetSettings().AutoCheckUpdates {
		t.Fatalf("expected legacy config without autoCheckUpdates to default to true")
	}
}

func TestSaveSettings_ThemeAndAccentColor(t *testing.T) {
	tempDir := t.TempDir()
	cm, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}

	// 1. Fresh defaults
	initial := cm.GetSettings()
	if initial.Theme != "dark" {
		t.Fatalf("expected default theme 'dark', got %q", initial.Theme)
	}
	if initial.AccentColor != "steam" {
		t.Fatalf("expected default accentColor 'steam', got %q", initial.AccentColor)
	}

	// 2. Persist light theme + preset accent (case/whitespace normalized)
	s := initial
	s.Theme = " LIGHT "
	s.AccentColor = " Emerald "
	if err := cm.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got := cm.GetSettings()
	if got.Theme != "light" || got.AccentColor != "emerald" {
		t.Fatalf("unexpected normalized values: theme=%q accent=%q", got.Theme, got.AccentColor)
	}

	// 3. Persist system theme + custom hex accent
	s = got
	s.Theme = "system"
	s.AccentColor = "#3B82F6"
	if err := cm.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	got = reloaded.GetSettings()
	if got.Theme != "system" || got.AccentColor != "#3b82f6" {
		t.Fatalf("unexpected reloaded values: theme=%q accent=%q", got.Theme, got.AccentColor)
	}

	// 4. Invalid values fall back safely
	s = got
	s.Theme = "sepia"
	s.AccentColor = "not-a-color"
	if err := reloaded.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings invalid failed: %v", err)
	}
	got = reloaded.GetSettings()
	if got.Theme != "dark" || got.AccentColor != "steam" {
		t.Fatalf("expected fallbacks dark/steam, got theme=%q accent=%q", got.Theme, got.AccentColor)
	}
}

func TestSaveSettings_PreservesCommunityWhenOmittedAndAtomicNoTmp(t *testing.T) {
	tempDir := t.TempDir()
	cm, err := NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}

	s := cm.GetSettings()
	s.Community.Nickname = "DuckeCaptain"
	s.Community.ActiveSignalingURL = "wss://signal.example.org/ws"
	s.Community.SignalingServers = []string{"wss://signal.example.org/ws"}
	if err := cm.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings community failed: %v", err)
	}

	// Simulate caller that omits Community (like older/partial UI)
	partial := cm.GetSettings()
	partial.Community = CommunitySettings{}
	partial.MaxConcurrentFiles = 6
	if err := cm.SaveSettings(partial); err != nil {
		t.Fatalf("SaveSettings partial failed: %v", err)
	}

	got := cm.GetSettings()
	if got.MaxConcurrentFiles != 6 {
		t.Fatalf("expected MaxConcurrentFiles=6, got %d", got.MaxConcurrentFiles)
	}
	if got.Community.Nickname != "DuckeCaptain" || got.Community.ActiveSignalingURL != "wss://signal.example.org/ws" {
		t.Fatalf("expected omitted Community to be preserved, got %+v", got.Community)
	}

	// Explicit Configured=true update must take effect
	updated := got
	updated.Community.Nickname = "NewCaptain"
	updated.Community.Configured = true
	if err := cm.SaveSettings(updated); err != nil {
		t.Fatalf("SaveSettings explicit community failed: %v", err)
	}
	if got2 := cm.GetSettings(); got2.Community.Nickname != "NewCaptain" {
		t.Fatalf("expected explicit update to set Nickname=NewCaptain, got %q", got2.Community.Nickname)
	}

	// Ensure atomic save leaves no config-*.tmp files
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "config-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp config file found: %s", e.Name())
		}
	}
}
