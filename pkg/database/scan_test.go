package database

import "testing"

func TestDeduplicateGamesInheritsNewestUploadDate(t *testing.T) {
	games := []GameEntity{
		{
			ID:           10,
			RawName:      "Cyberpunk 2077 [v1.6]",
			CleanTitle:   "Cyberpunk 2077",
			CanonicalKey: "cyberpunk 2077",
			SteamAppID:   1091500,
			HeaderImage:  "https://example.com/header.jpg",
			UploadDate:   "2023-09-21T10:00:00Z",
			CreatedAt:    "2026-11-01 10:00:00",
			UpdatedAt:    "2026-11-26 09:00:00",
		},
		{
			ID:           200,
			RawName:      "Cyberpunk 2077 [v2.2]",
			CleanTitle:   "Cyberpunk 2077",
			CanonicalKey: "cyberpunk 2077",
			UploadDate:   "2026-11-25T18:30:00Z",
			CreatedAt:    "2026-11-25 19:00:00",
			UpdatedAt:    "2026-11-25 19:00:00",
		},
	}

	deduped := DeduplicateGames(games)
	if len(deduped) != 1 {
		t.Fatalf("expected 1 deduplicated game, got %d", len(deduped))
	}
	if deduped[0].UploadDate != "2026-11-25T18:30:00Z" {
		t.Errorf("expected inherited newest UploadDate %q, got %q", "2026-11-25T18:30:00Z", deduped[0].UploadDate)
	}
	if deduped[0].CreatedAt != "2026-11-25 19:00:00" {
		t.Errorf("expected inherited newest CreatedAt %q, got %q", "2026-11-25 19:00:00", deduped[0].CreatedAt)
	}
}
