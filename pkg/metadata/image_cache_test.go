package metadata

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gamevault/pkg/database"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeP2PProvider struct {
	enabled       bool
	communityOnly bool
	imgData       []byte
	imgCalls      atomic.Int32
}

func (f *fakeP2PProvider) LookupMetadata(context.Context, int) (*database.SteamMetadata, database.MetadataProvenance, bool) {
	return nil, database.MetadataProvenance{}, false
}
func (f *fakeP2PProvider) LookupTitleMapping(context.Context, string, string) (int, database.MetadataProvenance, bool) {
	return 0, database.MetadataProvenance{}, false
}
func (f *fakeP2PProvider) LookupReviews(context.Context, int, string, string) (*SteamReviewsResponse, database.MetadataProvenance, bool) {
	return nil, database.MetadataProvenance{}, false
}
func (f *fakeP2PProvider) LookupImage(context.Context, string, int, string) ([]byte, string, database.MetadataProvenance, bool) {
	f.imgCalls.Add(1)
	if len(f.imgData) == 0 {
		return nil, "", database.MetadataProvenance{}, false
	}
	return f.imgData, "image/png", database.MetadataProvenance{
		Source:    "p2p_member",
		PeerID:    "peer-a",
		TrustRank: database.TrustRankP2PMember,
	}, true
}
func (f *fakeP2PProvider) IsCommunityOnly() bool { return f.communityOnly }
func (f *fakeP2PProvider) IsP2PEnabled() bool    { return f.enabled }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestSteamImageCacheP2PFirstAndCommunityOnly(t *testing.T) {
	db, err := database.InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	pngBytes := makeTestPNG(t, 16, 16)
	var upstreamHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	cache := NewSteamImageCache(t.TempDir(), db, 128)
	cache.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			upstreamHits.Add(1)
			r2 := req.Clone(req.Context())
			r2.URL.Scheme = "http"
			r2.URL.Host = strings.TrimPrefix(srv.URL, "http://")
			return http.DefaultTransport.RoundTrip(r2)
		}),
	})

	// 1. CommunityOnly miss -> ZERO upstream calls
	prov := &fakeP2PProvider{enabled: true, communityOnly: true}
	cache.SetP2PProvider(prov)
	_, _, err = cache.GetOrFetch(context.Background(), "https://shared.steamstatic.com/steam/apps/1/header.png", 1, "header")
	if !errors.Is(err, ErrCommunityOnlyMiss) {
		t.Fatalf("expected ErrCommunityOnlyMiss, got %v", err)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("expected 0 upstream calls in CommunityOnly mode, got %d", upstreamHits.Load())
	}

	// 2. P2P hit -> served and cached locally with 0 upstream calls
	prov.imgData = pngBytes
	data, mime, err := cache.GetOrFetch(context.Background(), "https://shared.steamstatic.com/steam/apps/1/header.png", 1, "header")
	if err != nil || mime != "image/png" || len(data) == 0 {
		t.Fatalf("expected P2P image hit, got err=%v mime=%q len=%d", err, mime, len(data))
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("expected 0 upstream calls when P2P succeeds, got %d", upstreamHits.Load())
	}

	// 3. Subsequent read hits local disk (does not call P2P again)
	before := prov.imgCalls.Load()
	data2, _, err := cache.GetOrFetch(context.Background(), "https://shared.steamstatic.com/steam/apps/1/header.png", 1, "header")
	if err != nil || len(data2) == 0 || prov.imgCalls.Load() != before {
		t.Fatalf("expected local disk cache hit without extra P2P call, err=%v calls=%d->%d", err, before, prov.imgCalls.Load())
	}

	// 4. Fallback to upstream when !CommunityOnly and P2P misses
	prov.communityOnly = false
	prov.imgData = nil
	_, _, err = cache.GetOrFetch(context.Background(), "https://shared.steamstatic.com/steam/apps/2/header.png", 2, "header")
	if err != nil {
		t.Fatalf("expected upstream fallback success, got %v", err)
	}
	if upstreamHits.Load() == 0 {
		t.Fatal("expected upstream fallback to be called")
	}

	// 5. Reject non-allowlisted URL
	if _, _, err := cache.GetOrFetch(context.Background(), "https://evil.example/a.png", 3, "header"); err == nil {
		t.Fatal("expected disallowed host to be rejected")
	}
}
