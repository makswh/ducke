package winshell

import "unicode/utf16"

// ProgressState represents the Windows taskbar progress bar state.
type ProgressState uint32

const (
	ProgressNone ProgressState = iota
	ProgressIndeterminate
	ProgressNormal
	ProgressError
	ProgressPaused
)

// TrayCallbacks holds callbacks invoked from system tray interactions.
type TrayCallbacks struct {
	OnShow func()
	OnQuit func()
}

// truncateTooltip ensures the tooltip fits within NOTIFYICONDATAW.szTip (127 UTF-16 code units + null terminator).
func truncateTooltip(s string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	encoded := utf16.Encode([]rune(s))
	if len(encoded) <= maxUnits {
		return s
	}
	// Avoid splitting a UTF-16 surrogate pair
	cut := maxUnits
	if cut > 0 && encoded[cut-1] >= 0xD800 && encoded[cut-1] <= 0xDBFF {
		cut--
	}
	return string(utf16.Decode(encoded[:cut]))
}
