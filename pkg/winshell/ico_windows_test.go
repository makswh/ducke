//go:build windows

package winshell

import (
	"os"
	"testing"
)

func TestSelectBestICOImage_AppIcon(t *testing.T) {
	ico, err := os.ReadFile("../../build/windows/icon.ico")
	if err != nil {
		t.Fatalf("failed to read build/windows/icon.ico: %v", err)
	}

	for _, target := range []int{16, 24, 32} {
		img, ok := selectBestICOImage(ico, target)
		if !ok || len(img) == 0 {
			t.Errorf("selectBestICOImage(icon.ico, %d) failed to select an image", target)
			continue
		}
		// Valid frame is either PNG signature (89 50 4E 47) or BITMAPINFOHEADER (size 40 = 0x28)
		isPNG := len(img) >= 4 && img[0] == 0x89 && img[1] == 0x50 && img[2] == 0x4E && img[3] == 0x47
		isDIB := len(img) >= 4 && img[0] == 0x28 && img[1] == 0x00 && img[2] == 0x00 && img[3] == 0x00
		if !isPNG && !isDIB {
			t.Errorf("selectBestICOImage(icon.ico, %d) returned unrecognized header bytes: %x", target, img[:min(8, len(img))])
		}
	}
}

func TestSelectBestICOImage_Invalid(t *testing.T) {
	cases := [][]byte{
		nil,
		{},
		{0, 0, 1, 0},                         // truncated header
		{0, 0, 2, 0, 1, 0, 16, 16},           // cursor type (not icon)
		{0, 0, 1, 0, 0, 0},                   // zero count
		{0, 0, 1, 0, 1, 0, 16, 16, 0, 0},     // truncated directory entry
		{0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0, 100, 0, 0, 0, 22, 0, 0, 0}, // offset+size out of bounds
	}
	for i, c := range cases {
		if _, ok := selectBestICOImage(c, 16); ok {
			t.Errorf("case %d: expected false for invalid ICO input", i)
		}
	}
}

func TestLoadWindowIcon_AppIcon(t *testing.T) {
	ico, err := os.ReadFile("../../build/windows/icon.ico")
	if err != nil {
		t.Fatalf("failed to read build/windows/icon.ico: %v", err)
	}

	big, bigOwned := loadWindowIcon(ico, smCxIcon, smCyIcon, 32)
	if big == 0 {
		t.Errorf("loadWindowIcon(big) returned 0")
	} else if bigOwned {
		defer destroyOwnedIcon(big)
	}

	small, smallOwned := loadWindowIcon(ico, smCxSmIcon, smCySmIcon, 16)
	if small == 0 {
		t.Errorf("loadWindowIcon(small) returned 0")
	} else if smallOwned {
		defer destroyOwnedIcon(small)
	}

	// Without .syso resource in go test, nil ICO bytes must cleanly return 0 without panicking.
	if empty, emptyOwned := loadWindowIcon(nil, smCxIcon, smCyIcon, 32); empty != 0 {
		if emptyOwned {
			destroyOwnedIcon(empty)
		}
		t.Errorf("expected 0 when both resource and ICO bytes are absent, got 0x%x", empty)
	}
}
