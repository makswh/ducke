package community

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gamevault/pkg/signalproto"
)

func TestInferShareCategory(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		steamID  int
		tags     []string
		files    []ShareFileEntry
		want     string
	}{
		{"explicit overrides", "books", 730, nil, nil, ShareCategoryBooks},
		{"legacy steamAppId", "", 730, nil, nil, ShareCategoryGame},
		{"video files", "", 0, nil, []ShareFileEntry{{RelPath: "movie.mkv"}}, ShareCategoryVideo},
		{"music files", "", 0, nil, []ShareFileEntry{{RelPath: "01.flac"}, {RelPath: "02.flac"}}, ShareCategoryMusic},
		{"book files", "", 0, nil, []ShareFileEntry{{RelPath: "book.epub"}}, ShareCategoryBooks},
		{"mod files", "", 0, nil, []ShareFileEntry{{RelPath: "skyrim.esp"}}, ShareCategoryMods},
		{"game runtime", "", 0, nil, []ShareFileEntry{{RelPath: "bin/UnityPlayer.dll"}}, ShareCategoryGame},
		{"software msi", "", 0, nil, []ShareFileEntry{{RelPath: "Setup.msi"}}, ShareCategorySoftware},
		{"tag fallback software", "", 0, []string{"Portable"}, []ShareFileEntry{{RelPath: "data.bin"}}, ShareCategorySoftware},
		{"fallback other", "", 0, nil, []ShareFileEntry{{RelPath: "readme.txt"}}, ShareCategoryOther},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InferShareCategory(tc.explicit, tc.steamID, tc.tags, tc.files)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInspectShareFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Blade Runner 2049 2017 1080p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(dir, "poster.jpg")
	if err := os.WriteFile(coverPath, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := InspectShareFolder(dir)
	if err != nil {
		t.Fatalf("InspectShareFolder failed: %v", err)
	}
	if res.SuggestedCategory != ShareCategoryVideo {
		t.Errorf("category = %q, want %q", res.SuggestedCategory, ShareCategoryVideo)
	}
	if res.SuggestedCoverPath != coverPath {
		t.Errorf("cover = %q, want %q", res.SuggestedCoverPath, coverPath)
	}
	if res.SuggestedMeta["year"] != "2049" && res.SuggestedMeta["year"] != "2017" {
		t.Errorf("unexpected year hint: %q", res.SuggestedMeta["year"])
	}
	if res.SuggestedMeta["quality"] != "1080p" {
		t.Errorf("quality = %q, want 1080p", res.SuggestedMeta["quality"])
	}
	if res.SuggestedMeta["format"] != "MKV" {
		t.Errorf("format = %q, want MKV", res.SuggestedMeta["format"])
	}
	if res.SuggestedMeta["subcategory"] != "Фильмы" {
		t.Errorf("subcategory = %q, want Фильмы", res.SuggestedMeta["subcategory"])
	}
}

func TestPrepareCoverBytes(t *testing.T) {
	// Invalid oversized bytes must still be rejected.
	if _, err := PrepareCoverBytes(make([]byte, MaxCoverImageBytes+10)); err == nil {
		t.Fatal("expected invalid oversized bytes to fail")
	}

	// Build a noisy high-entropy PNG > 512 KiB so auto-compression triggers.
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	noise := make([]byte, 1200*900*4)
	_, _ = rand.Read(noise)
	for i := 0; i < 1200*900; i++ {
		img.Pix[i*4] = noise[i*4]
		img.Pix[i*4+1] = noise[i*4+1]
		img.Pix[i*4+2] = noise[i*4+2]
		img.Pix[i*4+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= MaxCoverImageBytes {
		t.Fatalf("test PNG too small: %d", buf.Len())
	}

	out, err := PrepareCoverBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("PrepareCoverBytes failed to compress valid PNG: %v", err)
	}
	if len(out) == 0 || len(out) > MaxCoverImageBytes {
		t.Fatalf("compressed cover size out of range: %d", len(out))
	}

	// Small valid PNG passes through.
	small := image.NewRGBA(image.Rect(0, 0, 16, 16))
	small.Set(0, 0, color.RGBA{R: 255, G: 128, A: 255})
	buf.Reset()
	if err := png.Encode(&buf, small); err != nil {
		t.Fatal(err)
	}
	if smallOut, err := PrepareCoverBytes(buf.Bytes()); err != nil || len(smallOut) == 0 {
		t.Fatalf("small PNG failed: %v", err)
	}
}

func TestVerifyShareManifest_MetaSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &SharedFolderManifest{
		ShareID:      "s1",
		RoomID:       "r1",
		OwnerPeerID:  signalproto.DerivePeerID(pub),
		OwnerPubKey:  base64.StdEncoding.EncodeToString(pub),
		ManifestHash: "abc",
		Title:        "Test Film",
		Category:     ShareCategoryVideo,
		Meta:         map[string]string{"year": "2024", "quality": "4K"},
		TotalBytes:   100,
		FileCount:    1,
		PieceSize:    1024,
		PieceCount:   1,
		UpdatedAt:    1700000000,
	}
	m.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, shareManifestSignBytes(m)))
	if err := VerifyShareManifest(m, false); err != nil {
		t.Fatalf("legacy manifest without OwnerMetaSignature should verify: %v", err)
	}

	m.OwnerMetaSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, shareMetaSignBytes(m)))
	if err := VerifyShareManifest(m, false); err != nil {
		t.Fatalf("signed meta manifest should verify: %v", err)
	}

	// Tampering with Category must fail verification.
	tampered := *m
	tampered.Category = ShareCategorySoftware
	if err := VerifyShareManifest(&tampered, false); err == nil {
		t.Fatal("expected tampered category to fail VerifyShareManifest")
	}
}
