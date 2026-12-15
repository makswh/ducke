package remote

import (
	"context"
	"io"
	"testing"

	"gamevault/pkg/config"
)

type mockRemoteClient struct {
	dirs map[string][]RemoteItem
}

func (m *mockRemoteClient) Connect(cfg config.ServerConfig) error { return nil }
func (m *mockRemoteClient) Close() error                          { return nil }
func (m *mockRemoteClient) ScanRepository(rootPath string) ([]RemoteItem, error) {
	return scanClientRepository(m, rootPath, nil)
}
func (m *mockRemoteClient) ScanRepositoryProgress(rootPath string, cb ScanProgressCallback) ([]RemoteItem, error) {
	return scanClientRepository(m, rootPath, cb)
}
func (m *mockRemoteClient) ListDirectory(dirPath string) ([]RemoteItem, error) {
	return m.dirs[dirPath], nil
}
func (m *mockRemoteClient) OpenRead(remoteFilePath string, offset int64) (io.ReadCloser, int64, error) {
	return nil, 0, nil
}
func (m *mockRemoteClient) GetFileSize(remoteFilePath string) (int64, error) { return 0, nil }
func (m *mockRemoteClient) ListFilesRecursive(dirPath string) ([]RemoteFileEntry, error) {
	return nil, nil
}

func TestScanClientRepositoryWithDepth(t *testing.T) {
	mock := &mockRemoteClient{
		dirs: map[string][]RemoteItem{
			"/": {
				ParseFolderName("Игры", "/Игры", true),
			},
			"/Игры": {
				ParseFolderName("RPG", "/Игры/RPG", true),
				ParseFolderName("Hades_5.2GiB", "/Игры/Hades_5.2GiB", true),
			},
			"/Игры/RPG": {
				ParseFolderName("Антология Ведьмак", "/Игры/RPG/Антология Ведьмак", true),
			},
			"/Игры/RPG/Антология Ведьмак": {
				ParseFolderName("The Witcher 3_55GB", "/Игры/RPG/Антология Ведьмак/The Witcher 3_55GB", true),
			},
		},
	}

	items, err := scanClientRepositoryWithDepth(context.Background(), mock, "/", 3, nil)
	if err != nil {
		t.Fatalf("scanClientRepositoryWithDepth returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 games across 3 levels, got %d: %+v", len(items), items)
	}
}

func TestParseFolderName(t *testing.T) {
	tests := []struct {
		name          string
		folderName    string
		remotePath    string
		isDir         bool
		expectedTitle string
		expectedSize  string
		isCollection  bool
	}{
		{
			name:          "Standard Title with GB",
			folderName:    "Atomic Heart_80.1GB",
			remotePath:    "/public/Atomic Heart_80.1GB",
			isDir:         true,
			expectedTitle: "Atomic Heart",
			expectedSize:  "80.1 GB",
			isCollection:  false,
		},
		{
			name:          "Breathedge space separated size",
			folderName:    "Breathedge 2.75GB",
			remotePath:    "/public/Breathedge 2.75GB",
			isDir:         true,
			expectedTitle: "Breathedge",
			expectedSize:  "2.75 GB",
			isCollection:  false,
		},
		{
			name:          "Breathedge multiple dots in size",
			folderName:    "Breathedge 2.7.5GB",
			remotePath:    "/public/Breathedge 2.7.5GB",
			isDir:         true,
			expectedTitle: "Breathedge",
			expectedSize:  "2.75 GB",
			isCollection:  false,
		},
		{
			name:          "Breathedge brackets and space",
			folderName:    "Breathedge [2.75 GB]",
			remotePath:    "/public/Breathedge [2.75 GB]",
			isDir:         true,
			expectedTitle: "Breathedge",
			expectedSize:  "2.75 GB",
			isCollection:  false,
		},
		{
			name:          "Cyrillic unit ГБ",
			folderName:    "Смута 15.4 ГБ",
			remotePath:    "/public/Смута 15.4 ГБ",
			isDir:         true,
			expectedTitle: "Смута",
			expectedSize:  "15.4 GB",
			isCollection:  false,
		},
		{
			name:          "Title with Underscores and Size",
			folderName:    "Cyberpunk_2077_v2.0_65.4GB",
			remotePath:    "/public/Cyberpunk_2077_v2.0_65.4GB",
			isDir:         true,
			expectedTitle: "Cyberpunk 2077 v2 0",
			expectedSize:  "65.4 GB",
			isCollection:  false,
		},
		{
			name:          "Collection folder without size",
			folderName:    "A Plague Tale Series",
			remotePath:    "/public/A Plague Tale Series",
			isDir:         true,
			expectedTitle: "A Plague Tale Series",
			expectedSize:  "",
			isCollection:  true,
		},
		{
			name:          "Megabytes size folder",
			folderName:    "Celeste_1200MB",
			remotePath:    "/public/Celeste_1200MB",
			isDir:         true,
			expectedTitle: "Celeste",
			expectedSize:  "1200 MB",
			isCollection:  false,
		},
		{
			name:          "Platform prefix {LINUX}",
			folderName:    "{LINUX} Cronos The New Dawn_18.9GB",
			remotePath:    "/public/{LINUX} Cronos The New Dawn_18.9GB",
			isDir:         true,
			expectedTitle: "Cronos The New Dawn",
			expectedSize:  "18.9 GB",
			isCollection:  false,
		},
		{
			name:          "Trilogy release with size is not a collection",
			folderName:    "Mafia Trilogy 45.2GB",
			remotePath:    "/public/Mafia Trilogy 45.2GB",
			isDir:         true,
			expectedTitle: "Mafia Trilogy",
			expectedSize:  "45.2 GB",
			isCollection:  false,
		},
		{
			name:          "Collection release with size is not a collection",
			folderName:    "Borderlands The Handsome Collection [35 GB]",
			remotePath:    "/public/Borderlands The Handsome Collection [35 GB]",
			isDir:         true,
			expectedTitle: "Borderlands The Handsome Collection",
			expectedSize:  "35 GB",
			isCollection:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := ParseFolderName(tt.folderName, tt.remotePath, tt.isDir)
			if item.CleanTitle != tt.expectedTitle {
				t.Errorf("CleanTitle mismatch: got %q, want %q", item.CleanTitle, tt.expectedTitle)
			}
			if item.SizeDisplay != tt.expectedSize {
				t.Errorf("SizeDisplay mismatch: got %q, want %q", item.SizeDisplay, tt.expectedSize)
			}
			if item.IsCollection != tt.isCollection {
				t.Errorf("IsCollection mismatch: got %v, want %v", item.IsCollection, tt.isCollection)
			}
		})
	}
}

func TestSanitizeForSteamSearch(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Atomic Heart", "Atomic Heart"},
		{"Cyberpunk 2077 v2 0 Deluxe Edition", "Cyberpunk 2077"},
		{"Elden Ring [FitGirl Repack]", "Elden Ring"},
		{"Witcher 3: Wild Hunt - GOTY Edition", "Witcher 3 Wild Hunt"},
		{"Breathedge 2 7 5GB", "Breathedge"},
		{"Breathedge 2.7.5GB", "Breathedge"},
		{"The Pale Beyond (rus)", "The Pale Beyond"},
		{"Ready or Not Scene Rune", "Ready or Not"},
		{"Resident Evil Village HardwareMining", "Resident Evil Village"},
		{"Far Cry 4 dixen18", "Far Cry 4"},
		{"Dead Island 2 Other s", "Dead Island 2"},
		{"Lacuna A Sci Fi Noir Adventure Save the World Edition GOG", "Lacuna A Sci Fi Noir Adventure"},
		{"Spintires MudRunner от xatab", "Spintires MudRunner"},
		{"Left 4 Dead 2 2009 l R G Origins", "Left 4 Dead 2"},
		{"B&#333; Path of the Teal Lotus", "Bō Path of the Teal Lotus"},
		{"&#201;t&#233;", "Été"},
		{"EndlessJourney &#26080;&#20241;&#20185;&#36884;", "EndlessJourney"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := SanitizeForSteamSearch(tt.input)
			if got != tt.expected {
				t.Errorf("SanitizeForSteamSearch(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestCleanDisplayTitle(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Ready or Not Scene Rune", "Ready or Not"},
		{"Resident Evil Village HardwareMining", "Resident Evil Village"},
		{"Far Cry 4 dixen18", "Far Cry 4"},
		{"Dead Island 2 Other s", "Dead Island 2"},
		{"B&#333; Path of the Teal Lotus", "Bō Path of the Teal Lotus"},
		{"&#201;t&#233;", "Été"},
		{"EndlessJourney &#26080;&#20241;&#20185;&#36884;", "EndlessJourney"},
		{"Hitman The Complete First Season s PC | от xatab", "Hitman The Complete First Season s PC"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := CleanDisplayTitle(tt.input)
			if got != tt.expected {
				t.Errorf("CleanDisplayTitle(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestCleanCanonicalKey(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Cyberpunk 2077 v2.0 Deluxe Edition [GOG]", "cyberpunk 2077"},
		{"Sid Meier’s Civilization® VI", "sid meier civilization vi"},
		{"BioShock Remastered [FitGirl Repack]", "bio shock"},
		{"Being a DIK - Season 1 & 2", "being dik 1 and 2"},
		{"Half-Life 2: Complete Edition", "half life 2"},
		{"God of War Ragnarök", "god of war ragnarok"},
	}

	for _, tt := range tests {
		got := CleanCanonicalKey(tt.input)
		if got != tt.expected {
			t.Errorf("CleanCanonicalKey(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func BenchmarkCleanDisplayTitle(b *testing.B) {
	titles := []string{
		"Cyberpunk 2077 v2.0 Deluxe Edition [FitGirl Repack]",
		"The Witcher 3: Wild Hunt - GOTY Edition | от xatab",
		"Breathedge 2.7.5GB {LINUX}",
		"Resident Evil Village HardwareMining Scene Rune",
		"EndlessJourney 无休之途 (2023) [Portable]",
		"Half-Life 2: Episode Two",
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := titles[i%len(titles)]
		_ = CleanDisplayTitle(t)
	}
}

func BenchmarkCleanCanonicalKey(b *testing.B) {
	titles := []string{
		"Cyberpunk 2077 v2.0 Deluxe Edition",
		"The Witcher 3: Wild Hunt",
		"Breathedge",
		"Resident Evil Village",
		"EndlessJourney 无休之途",
		"Half-Life 2: Episode Two",
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := titles[i%len(titles)]
		_ = CleanCanonicalKey(t)
	}
}

