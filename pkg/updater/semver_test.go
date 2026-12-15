package updater

import "testing"

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		v1       string
		v2       string
		expected int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"v1.2.0", "v1.2.1", -1},
		{"v1.2.1", "v1.2.0", 1},
		{"v1.10.0", "v1.9.0", 1},
		{"v2.0.0", "v1.99.99", 1},
		{"v1.2.0-beta", "v1.2.0", 0},
		{"1.2", "1.2.0", 0},
		{"1", "1.0.0", 0},
		{"v1.2.1", "v1.2.10", -1},
	}

	for _, tc := range tests {
		actual := CompareVersions(tc.v1, tc.v2)
		if actual != tc.expected {
			t.Errorf("CompareVersions(%q, %q) = %d; expected %d", tc.v1, tc.v2, actual, tc.expected)
		}
	}
}

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("1.2.0", "1.2.1") {
		t.Errorf("expected 1.2.1 to be newer than 1.2.0")
	}
	if IsNewerVersion("1.2.1", "1.2.0") {
		t.Errorf("expected 1.2.0 NOT to be newer than 1.2.1")
	}
	if IsNewerVersion("1.2.0", "1.2.0") {
		t.Errorf("expected 1.2.0 NOT to be newer than 1.2.0")
	}
}

func TestFindMatchingAssetForEnv(t *testing.T) {
	u := NewUpdater("makswh/ducke", "1.2.2", t.TempDir())
	assets := []GitHubAsset{
		{Name: "Ducke-v1.2.3-linux-x64.tar.gz", Size: 21252408, BrowserDownloadURL: "https://example.com/linux.tar.gz"},
		{Name: "Ducke-v1.2.3-SteamDeck.zip", Size: 16449941, BrowserDownloadURL: "https://example.com/steamdeck.zip"},
		{Name: "Ducke-v1.2.3-windows-x64.zip", Size: 20984406, BrowserDownloadURL: "https://example.com/windows.zip"},
	}

	winAsset := u.findMatchingAssetForEnv(assets, "windows", "amd64", false, false)
	if winAsset == nil || winAsset.Name != "Ducke-v1.2.3-windows-x64.zip" {
		t.Fatalf("expected Windows asset, got %+v", winAsset)
	}

	linuxNativeAsset := u.findMatchingAssetForEnv(assets, "linux", "amd64", false, false)
	if linuxNativeAsset == nil || linuxNativeAsset.Name != "Ducke-v1.2.3-linux-x64.tar.gz" {
		t.Fatalf("expected Linux native tar.gz asset, got %+v", linuxNativeAsset)
	}

	flatpakAsset := u.findMatchingAssetForEnv(assets, "linux", "amd64", true, false)
	if flatpakAsset == nil || flatpakAsset.Name != "Ducke-v1.2.3-SteamDeck.zip" {
		t.Fatalf("expected SteamDeck Flatpak asset for Flatpak env, got %+v", flatpakAsset)
	}
}
