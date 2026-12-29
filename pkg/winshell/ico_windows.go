//go:build windows

package winshell

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

const (
	smCxIcon     = 11
	smCyIcon     = 12
	smCxSmIcon   = 49
	smCySmIcon   = 50
	imageIcon    = 1
	lrShared     = 0x00008000
	idiAppIcon   = 32512
	wailsIconID  = 3
	lrDefaultVer = 0x00030000
)

var (
	procGetSystemMetrics         = user32DLL.NewProc("GetSystemMetrics")
	procCreateIconFromResourceEx = user32DLL.NewProc("CreateIconFromResourceEx")
	procLoadImageW               = user32DLL.NewProc("LoadImageW")
	procLoadIconW                = user32DLL.NewProc("LoadIconW")
	procDestroyIcon              = user32DLL.NewProc("DestroyIcon")
)

type icoCandidate struct {
	width    int
	height   int
	bitCount int
	offset   uint32
	size     uint32
}

// selectBestICOImage parses a standard Windows .ico buffer and selects the best frame for targetSize.
func selectBestICOImage(ico []byte, targetSize int) ([]byte, bool) {
	if len(ico) < 6 {
		return nil, false
	}
	reserved := binary.LittleEndian.Uint16(ico[0:2])
	iconType := binary.LittleEndian.Uint16(ico[2:4])
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if reserved != 0 || iconType != 1 || count <= 0 {
		return nil, false
	}
	if targetSize <= 0 {
		targetSize = 16
	}

	dirEnd := 6 + count*16
	if dirEnd > len(ico) {
		return nil, false
	}

	var best *icoCandidate
	for i := 0; i < count; i++ {
		entry := ico[6+i*16 : 6+(i+1)*16]
		w := int(entry[0])
		if w == 0 {
			w = 256
		}
		h := int(entry[1])
		if h == 0 {
			h = 256
		}
		bitCount := int(binary.LittleEndian.Uint16(entry[6:8]))
		bytesInRes := binary.LittleEndian.Uint32(entry[8:12])
		imageOffset := binary.LittleEndian.Uint32(entry[12:16])

		if bytesInRes == 0 {
			continue
		}
		if uint64(imageOffset)+uint64(bytesInRes) > uint64(len(ico)) {
			continue
		}

		cand := icoCandidate{
			width:    w,
			height:   h,
			bitCount: bitCount,
			offset:   imageOffset,
			size:     bytesInRes,
		}
		if best == nil || isBetterICOCandidate(cand, *best, targetSize) {
			copyCand := cand
			best = &copyCand
		}
	}

	if best == nil {
		return nil, false
	}
	return ico[best.offset : best.offset+best.size], true
}

func isBetterICOCandidate(a, b icoCandidate, target int) bool {
	aFits := a.width >= target
	bFits := b.width >= target
	if aFits != bFits {
		return aFits
	}
	if aFits {
		// Both are >= target: prefer smallest size >= target, then highest bit depth
		if a.width != b.width {
			return a.width < b.width
		}
		return a.bitCount > b.bitCount
	}
	// Both are < target: prefer largest size, then highest bit depth
	if a.width != b.width {
		return a.width > b.width
	}
	return a.bitCount > b.bitCount
}

func loadTrayIcon(ico []byte) (hIcon uintptr, owned bool) {
	cxRet, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cyRet, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	cx := int(cxRet)
	cy := int(cyRet)
	if cx <= 0 {
		cx = 16
	}
	if cy <= 0 {
		cy = cx
	}

	if img, ok := selectBestICOImage(ico, cx); ok && len(img) > 0 {
		h, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&img[0])),
			uintptr(len(img)),
			1, // fIcon = TRUE
			lrDefaultVer,
			uintptr(cx),
			uintptr(cy),
			0,
		)
		if h != 0 {
			return h, true
		}
	}

	// Fallback 1: embedded executable icon resource (Wails default AppIconID = 3)
	hMod, _, _ := procGetModuleHandleW.Call(0)
	if hMod != 0 {
		h, _, _ := procLoadImageW.Call(
			hMod,
			uintptr(wailsIconID),
			imageIcon,
			uintptr(cx),
			uintptr(cy),
			lrShared,
		)
		if h != 0 {
			return h, false
		}
	}

	// Fallback 2: system default application icon
	h, _, _ := procLoadIconW.Call(0, uintptr(idiAppIcon))
	return h, false
}

func loadWindowIcon(ico []byte, cxMetric, cyMetric uintptr, fallbackSize int) (hIcon uintptr, owned bool) {
	cxRet, _, _ := procGetSystemMetrics.Call(cxMetric)
	cyRet, _, _ := procGetSystemMetrics.Call(cyMetric)
	cx := int(cxRet)
	cy := int(cyRet)
	if cx <= 0 {
		cx = fallbackSize
	}
	if cy <= 0 {
		cy = cx
	}

	// Primary: embedded executable icon resource (Wails default AppIconID = 3)
	hMod, _, _ := procGetModuleHandleW.Call(0)
	if hMod != 0 {
		h, _, _ := procLoadImageW.Call(
			hMod,
			uintptr(wailsIconID),
			imageIcon,
			uintptr(cx),
			uintptr(cy),
			lrShared,
		)
		if h != 0 {
			return h, false
		}
	}

	// Fallback: embedded .ico bytes (works in `go run` or builds without .syso)
	if img, ok := selectBestICOImage(ico, cx); ok && len(img) > 0 {
		h, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&img[0])),
			uintptr(len(img)),
			1, // fIcon = TRUE
			lrDefaultVer,
			uintptr(cx),
			uintptr(cy),
			0,
		)
		if h != 0 {
			return h, true
		}
	}

	return 0, false
}

func destroyOwnedIcon(hIcon uintptr) {
	if hIcon != 0 {
		_, _, _ = procDestroyIcon.Call(hIcon)
	}
}

func init() {
	// Reference syscall to satisfy unused checks if needed in future edits
	_ = syscall.Errno(0)
}
