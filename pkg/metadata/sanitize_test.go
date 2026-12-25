package metadata

import (
	"strings"
	"testing"

	"gamevault/pkg/database"
)

func TestCanonicalizeMediaURL(t *testing.T) {
	u, ok := CanonicalizeMediaURL("http://shared.fastly.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg")
	if !ok || u != "https://shared.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg" {
		t.Fatalf("unexpected canonical url: ok=%v url=%q", ok, u)
	}
	if _, ok := CanonicalizeMediaURL("https://cdn2.steamgriddb.com/grid/abc.png"); !ok {
		t.Fatal("expected steamgriddb cdn to be allowed")
	}
	for _, bad := range []string{
		"https://evil.example/tracker.png",
		"http://127.0.0.1:8080/secret.png",
		"file:///C:/Windows/win.ini",
		"javascript:alert(1)",
		"data:image/png;base64,iVBORw0KGgo=",
		"https://user:pass@shared.steamstatic.com/a.jpg",
	} {
		if got, ok := CanonicalizeMediaURL(bad); ok {
			t.Fatalf("expected URL %q to be rejected, got %q", bad, got)
		}
	}
}

func TestSanitizeSteamHTML(t *testing.T) {
	raw := `<p onclick="alert(1)">Hello <b>World</b></p>` +
		`<script>alert('xss')</script>` +
		`<svg onload="alert(2)"><circle/></svg>` +
		`<img src="https://evil.example/x.png" onerror="alert(3)" />` +
		`<img src="https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/10/header.jpg" alt="ok" onerror="evil()" />` +
		`<a href="javascript:alert(4)">bad</a>` +
		`<a href="https://store.steampowered.com/app/10/">good</a>`

	out := SanitizeSteamHTML(raw)
	for _, forbidden := range []string{"<script", "alert(", "onclick", "onerror", "onload", "<svg", "javascript:", "evil.example"} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Fatalf("sanitized HTML still contains %q: %s", forbidden, out)
		}
	}
	if !strings.Contains(out, "<b>World</b>") {
		t.Fatalf("expected safe formatting tag to survive: %s", out)
	}
	if !strings.Contains(out, `src="https://shared.steamstatic.com/store_item_assets/steam/apps/10/header.jpg"`) {
		t.Fatalf("expected allowlisted steam img to survive: %s", out)
	}
	if !strings.Contains(out, `href="https://store.steampowered.com/app/10/"`) {
		t.Fatalf("expected allowlisted steam link to survive: %s", out)
	}
}

func TestValidateAndSanitizeP2PMetadata(t *testing.T) {
	in := &database.SteamMetadata{
		AppID:            1091500,
		Title:            "Cyberpunk 2077",
		ShortDescription: `<p>Action RPG</p><script>steal()</script>`,
		HeaderImage:      "https://evil.example/hack.jpg",
		CapsuleImage:     "http://cdn.fastly.steamstatic.com/steam/apps/1091500/library_600x900.jpg",
		Screenshots:      []string{"https://evil.example/s.jpg", "https://shared.steamstatic.com/s1.jpg"},
		Genres:           []string{"RPG", "rpg", "Action"},
		MetacriticScore:  999,
		TotalReviews:     100,
		TotalPositive:    500, // invalid > total
	}
	out, err := ValidateAndSanitizeP2PMetadata(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out.ShortDescription, "<script") {
		t.Fatalf("script leaked: %s", out.ShortDescription)
	}
	if out.HeaderImage != "" {
		t.Fatalf("expected evil headerImage dropped, got %q", out.HeaderImage)
	}
	if out.CapsuleImage != "https://cdn.akamai.steamstatic.com/steam/apps/1091500/library_600x900.jpg" {
		t.Fatalf("unexpected capsuleImage: %q", out.CapsuleImage)
	}
	if len(out.Screenshots) != 1 {
		t.Fatalf("expected 1 valid screenshot, got %v", out.Screenshots)
	}
	if len(out.Genres) != 2 {
		t.Fatalf("expected deduplicated genres, got %v", out.Genres)
	}
	if out.MetacriticScore != 0 || out.TotalPositive != 0 {
		t.Fatalf("expected invalid scores clamped to 0, got meta=%d pos=%d", out.MetacriticScore, out.TotalPositive)
	}

	// Fingerprints should be stable across genre ordering
	m2 := *out
	m2.Genres = []string{"action", "RPG"}
	if FingerprintMetadata(out) != FingerprintMetadata(&m2) {
		t.Fatal("expected stable fingerprint regardless of genre order/case")
	}

	// Stub record rejected
	if _, err := ValidateAndSanitizeP2PMetadata(&database.SteamMetadata{AppID: 123, Title: "Stub"}); err == nil {
		t.Fatal("expected stub record to be rejected")
	}
}

func TestValidateSafeImageBytesAVIF(t *testing.T) {
	avif := []byte{
		0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p',
		'a', 'v', 'i', 'f', 0x00, 0x00, 0x00, 0x00,
		'a', 'v', 'i', 'f', 'm', 'i', 'f', '1',
	}
	mime, err := ValidateSafeImageBytes(avif, MaxScreenshotCacheBytes)
	if err != nil || mime != "image/avif" {
		t.Fatalf("expected image/avif, got mime=%q err=%v", mime, err)
	}
	mp4 := []byte{
		0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p',
		'm', 'p', '4', '2', 0x00, 0x00, 0x00, 0x00,
		'i', 's', 'o', 'm',
	}
	if _, err := ValidateSafeImageBytes(mp4, MaxScreenshotCacheBytes); err == nil {
		t.Fatal("expected non-AVIF mp4 ftyp to be rejected")
	}
}
