package community

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSanitizeChatFilename(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"../../evil.exe", "evil.exe"},
		{"..\\..\\secret\\save.sav", "save.sav"},
		{"photo\u202Egpj.exe", "photogpj.exe"},
		{"test\x00name.txt", "testname.txt"},
		{"report.pdf. . ", "report.pdf"},
		{"CON.txt", "_CON.txt"},
		{"lpt1.cfg", "_lpt1.cfg"},
		{"bad:name*with?chars.zip", "bad_name_with_chars.zip"},
		{"", "file"},
		{"...", "file"},
	}
	for _, tc := range tests {
		got := SanitizeChatFilename(tc.raw)
		if got != tc.want {
			t.Errorf("SanitizeChatFilename(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestClassifyChatFilename(t *testing.T) {
	blocked := []string{
		"run.bat", "script.cmd", "hack.ps1", "drop.vbs", "evil.js",
		"shortcut.lnk", "site.url", "screen.scr", "app.hta", "fix.reg",
		"mod.jar", "launcher.desktop",
		"photo.jpg.exe", "readme.txt.msi", "archive.png.scr",
	}
	for _, name := range blocked {
		_, _, risk, _ := ClassifyChatFilename(name)
		if risk != FileRiskBlocked {
			t.Errorf("ClassifyChatFilename(%q) risk = %q, want %q", name, risk, FileRiskBlocked)
		}
	}

	warnings := []string{
		"setup.exe", "installer.msi", "patch.dll", "mod.zip", "pack.7z",
		"game.rar", "disc.iso", "budget.xlsm", "tool.sh", "app.apk",
	}
	for _, name := range warnings {
		_, _, risk, _ := ClassifyChatFilename(name)
		if risk != FileRiskWarning {
			t.Errorf("ClassifyChatFilename(%q) risk = %q, want %q", name, risk, FileRiskWarning)
		}
	}

	safe := []string{"notes.txt", "save01.sav", "settings.cfg", "shot.png", "clip.mp4", "doc.pdf"}
	for _, name := range safe {
		_, _, risk, _ := ClassifyChatFilename(name)
		if risk != FileRiskSafe {
			t.Errorf("ClassifyChatFilename(%q) risk = %q, want %q", name, risk, FileRiskSafe)
		}
	}
}

func TestInspectMagicBytesAntiSpoofing(t *testing.T) {
	pe := []byte{'M', 'Z', 0x90, 0x00, 0x03, 0x00}
	elf := []byte{0x7F, 'E', 'L', 'F', 0x02, 0x01}
	lnk := []byte{0x4C, 0x00, 0x00, 0x00, 0x01, 0x14, 0x02, 0x00}
	shebang := []byte("#!/bin/sh\necho hi\n")

	if risk, _ := InspectMagicBytes("photo.jpg", pe); risk != FileRiskBlocked {
		t.Errorf("PE disguised as .jpg must be blocked, got %s", risk)
	}
	if risk, _ := InspectMagicBytes("save.txt", pe); risk != FileRiskBlocked {
		t.Errorf("PE disguised as .txt must be blocked, got %s", risk)
	}
	if risk, _ := InspectMagicBytes("installer.exe", pe); risk != FileRiskWarning {
		t.Errorf("real .exe should be warning, got %s", risk)
	}
	if risk, _ := InspectMagicBytes("icon.png", elf); risk != FileRiskBlocked {
		t.Errorf("ELF disguised as .png must be blocked, got %s", risk)
	}
	if risk, _ := InspectMagicBytes("doc.pdf", lnk); risk != FileRiskBlocked {
		t.Errorf("LNK disguised as .pdf must be blocked, got %s", risk)
	}
	if risk, _ := InspectMagicBytes("notes.txt", shebang); risk != FileRiskBlocked {
		t.Errorf("shebang disguised as .txt must be blocked, got %s", risk)
	}
}

func TestValidateSafeImageBytesAndEXIFStrip(t *testing.T) {
	// Reject HTML and SVG
	if _, err := ValidateSafeImageBytes([]byte("<html><script>alert(1)</script></html>")); err == nil {
		t.Error("expected HTML bytes to be rejected")
	}
	if _, err := ValidateSafeImageBytes([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")); err == nil {
		t.Error("expected SVG bytes to be rejected")
	}

	// Reject PNG decompression bomb header (65535x65535)
	var bomb bytes.Buffer
	bomb.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'})
	_ = binary.Write(&bomb, binary.BigEndian, uint32(13))
	bomb.WriteString("IHDR")
	_ = binary.Write(&bomb, binary.BigEndian, uint32(65535))
	_ = binary.Write(&bomb, binary.BigEndian, uint32(65535))
	bomb.Write([]byte{8, 2, 0, 0, 0})
	bomb.Write([]byte{0, 0, 0, 0}) // dummy CRC
	if _, err := ValidateSafeImageBytes(bomb.Bytes()); err == nil {
		t.Error("expected 65535x65535 PNG bomb to be rejected")
	}

	// Build JPEG with synthetic APP1 EXIF marker containing GPS text
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 120, G: 200, B: 80, A: 255})
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	rawJPEG := jpegBuf.Bytes()
	exifPayload := []byte("Exif\x00\x00GPS_SECRET_COORDS")
	var withEXIF bytes.Buffer
	withEXIF.Write(rawJPEG[:2])
	withEXIF.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&withEXIF, binary.BigEndian, uint16(len(exifPayload)+2))
	withEXIF.Write(exifPayload)
	withEXIF.Write(rawJPEG[2:])

	cleanedJPEG, mime, err := SanitizeImageForSend(withEXIF.Bytes())
	if err != nil {
		t.Fatalf("SanitizeImageForSend jpeg failed: %v", err)
	}
	if mime != "image/jpeg" {
		t.Fatalf("got mime %q, want image/jpeg", mime)
	}
	if bytes.Contains(cleanedJPEG, []byte("GPS_SECRET_COORDS")) {
		t.Error("EXIF GPS payload was not stripped from JPEG")
	}

	// Build PNG with synthetic tEXt metadata chunk
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	rawPNG := pngBuf.Bytes()
	textData := []byte("Comment\x00SECRET_DEVICE_ID")
	var withText bytes.Buffer
	withText.Write(rawPNG[:8])
	_ = binary.Write(&withText, binary.BigEndian, uint32(len(textData)))
	chunkBody := append([]byte("tEXt"), textData...)
	withText.Write(chunkBody)
	_ = binary.Write(&withText, binary.BigEndian, crc32.ChecksumIEEE(chunkBody))
	withText.Write(rawPNG[8:])

	cleanedPNG, pMime, err := SanitizeImageForSend(withText.Bytes())
	if err != nil {
		t.Fatalf("SanitizeImageForSend png failed: %v", err)
	}
	if pMime != "image/png" {
		t.Fatalf("got mime %q, want image/png", pMime)
	}
	if bytes.Contains(cleanedPNG, []byte("SECRET_DEVICE_ID")) {
		t.Error("PNG tEXt metadata chunk was not stripped")
	}
}

func TestWriteMarkOfTheWeb(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific Zone.Identifier ADS test")
	}
	dir := t.TempDir()
	fp := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(fp, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := WriteMarkOfTheWeb(fp); err != nil {
		t.Fatalf("WriteMarkOfTheWeb failed: %v", err)
	}
	ads, err := os.ReadFile(fp + ":Zone.Identifier")
	if err != nil {
		t.Fatalf("expected Zone.Identifier ADS to exist: %v", err)
	}
	if !strings.Contains(string(ads), "ZoneId=3") {
		t.Errorf("unexpected Zone.Identifier contents: %q", string(ads))
	}
}
