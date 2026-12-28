package config

import "testing"

func TestCountryPolicyDefaultsAndMigration(t *testing.T) {
	var s AppSettings
	s.Community.MaxUploadKBps = 2048
	s.Sanitize()

	if !s.CountryPolicyConfigured {
		t.Fatal("expected CountryPolicyConfigured=true")
	}
	if !s.CountryAllowLAN {
		t.Fatal("expected CountryAllowLAN=true by default")
	}
	if s.CountryStrictMode {
		t.Fatal("expected CountryStrictMode=false by default")
	}
	if s.MaxUploadSpeedKBps != 2048 {
		t.Fatalf("expected legacy Community.MaxUploadKBps migrated to 2048, got %d", s.MaxUploadSpeedKBps)
	}

	tmp := t.TempDir()
	cm, err := NewConfigManager(tmp)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	if err := cm.SetCountryPolicy([]string{"ru", "kz"}, false, true); err != nil {
		t.Fatalf("SetCountryPolicy: %v", err)
	}
	got := cm.GetSettings()
	if got.CountryAllowLAN || !got.CountryStrictMode {
		t.Fatalf("unexpected saved country policy: %+v", got)
	}
	if len(got.TorrentAllowedCountries) != 2 || got.TorrentAllowedCountries[0] != "KZ" || got.TorrentAllowedCountries[1] != "RU" {
		t.Fatalf("unexpected normalized countries: %v", got.TorrentAllowedCountries)
	}
}

func TestTorrentUTPDefaultAndMigration(t *testing.T) {
	var s AppSettings
	s.Sanitize()
	if !s.TorrentUTPConfigured {
		t.Fatal("expected TorrentUTPConfigured=true after Sanitize")
	}
	if s.EnableTorrentUTP != DefaultEnableTorrentUTP() {
		t.Fatalf("expected EnableTorrentUTP=%v, got %v", DefaultEnableTorrentUTP(), s.EnableTorrentUTP)
	}

	// Explicit user override must be preserved once configured.
	s.EnableTorrentUTP = !DefaultEnableTorrentUTP()
	s.Sanitize()
	if s.EnableTorrentUTP != !DefaultEnableTorrentUTP() {
		t.Fatal("Sanitize must preserve explicit EnableTorrentUTP when TorrentUTPConfigured=true")
	}
}
