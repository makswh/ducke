package title

import "testing"

func TestCleanDisplayTitle(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"S.T.A.L.K.E.R. 2 Heart of Chornobyl [RePack]", "S.T.A.L.K.E.R. 2 Heart of Chornobyl"},
		{"{LINUX} S.T.A.L.K.E.R.: Shadow of Chernobyl_12.5GB", "S.T.A.L.K.E.R.: Shadow of Chernobyl"},
		{"L.A. Noire Complete Edition", "L.A. Noire Complete Edition"},
		{"Cyberpunk_2077_v2.0_65.4GB", "Cyberpunk 2077 v2 0"},
		{"Left 4 Dead 2 2009 l R G Origins", "Left 4 Dead 2"},
		{"Rayman Origins_6.5GB", "Rayman Origins"},
		{"Hogwarts Legacy [FitGirl Repack]", "Hogwarts Legacy"},
		{"B&#333; Path of the Teal Lotus", "Bō Path of the Teal Lotus"},
		{"EndlessJourney &#26080;&#20241;&#20185;&#36884;", "EndlessJourney"},
	}

	for _, tt := range tests {
		got := CleanDisplayTitle(tt.input)
		if got != tt.want {
			t.Errorf("CleanDisplayTitle(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestCanonicalKey(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"Cyberpunk 2077 v2.0 Deluxe Edition [GOG]", "cyberpunk 2077"},
		{"Sid Meier’s Civilization® VI", "sid meier civilization vi"},
		{"BioShock Remastered [FitGirl Repack]", "bio shock"},
		{"Being a DIK - Season 1 & 2", "being dik 1 and 2"},
		{"Half-Life 2: Complete Edition", "half life 2"},
		{"God of War Ragnarök", "god of war ragnarok"},
		// Crucial regressions fixed: real game words preserved & Remake distinguished from base game
		{"Rayman Origins", "rayman origins"},
		{"Hogwarts Legacy", "hogwarts legacy"},
		{"World of Warcraft", "world of warcraft"},
		{"Resident Evil 2 Remake", "resident evil 2 remake"},
		{"Resident Evil 2", "resident evil 2"},
		{"S.T.A.L.K.E.R. 2", "stalker 2"},
		{"S T A L K E R 2 Heart of Chornobyl", "stalker 2 heart of chornobyl"},
	}

	for _, tt := range tests {
		got := CanonicalKey(tt.input)
		if got != tt.want {
			t.Errorf("CanonicalKey(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestSanitizeForSteamSearchAndBase(t *testing.T) {
	if got := SanitizeForSteamSearch("Resident Evil 2 Remake [FitGirl Repack]"); got != "Resident Evil 2 Remake" {
		t.Fatalf("SanitizeForSteamSearch dropped remake unexpectedly: %q", got)
	}
	if got := SanitizeBaseTitle("Resident Evil 2 Remake [FitGirl Repack]"); got != "Resident Evil 2" {
		t.Fatalf("SanitizeBaseTitle = %q, want %q", got, "Resident Evil 2")
	}
	if got := SanitizeForSteamSearch("Assassin's Creed Origins Deluxe Edition"); got != "Assassins Creed Origins" {
		t.Fatalf("SanitizeForSteamSearch stripped origins: %q", got)
	}
}

func TestTranslitAndLevenshteinRunes(t *testing.T) {
	if got := TransliterateCyrillicToLatin("Ведьмак 3"); got != "witcher 3" {
		t.Errorf("TransliterateCyrillicToLatin(Ведьмак 3) = %q, want %q", got, "witcher 3")
	}
	if dist := LevenshteinRunes("привет", "привед"); dist != 1 {
		t.Errorf("LevenshteinRunes Cyrillic = %d, want 1", dist)
	}
	if dist := LevenshteinRunes("Ragnarök", "Ragnarok"); dist != 1 {
		t.Errorf("LevenshteinRunes diacritics = %d, want 1", dist)
	}
}
