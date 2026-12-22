//go:build windows

package updater

import (
	"strings"
	"testing"
)

func TestBuildWindowsUpdaterBatch(t *testing.T) {
	script := buildWindowsUpdaterBatch(
		12345,
		`C:\Users\Test User\AppData\Roaming\Ducke\updates\Ducke.exe.new`,
		`C:\Program Files\Ducke\Ducke.exe`,
		`C:\Program Files\Ducke\Ducke.exe.old`,
		`C:\Users\Test User\AppData\Roaming\Ducke\updates\Ducke-v1.2.7-windows-x64.zip`,
		`C:\Program Files\Ducke`,
	)

	required := []string{
		"setlocal enabledelayedexpansion",
		"set /a TRIES=0",
		"if !TRIES! lss 30",
		"if not exist \"C:\\Users\\Test User\\AppData\\Roaming\\Ducke\\updates\\Ducke.exe.new\" goto AFTER_MOVE",
		"set /a MOVETRIES=0",
		":RETRY_MOVE",
		"if !MOVETRIES! lss 10",
		":AFTER_MOVE",
	}
	for _, needle := range required {
		if !strings.Contains(script, needle) {
			t.Errorf("expected batch script to contain %q\nscript:\n%s", needle, script)
		}
	}

	if strings.Contains(script, "set /aTRIES=0") {
		t.Errorf("batch script still contains malformed set /aTRIES=0")
	}

	// Ensure :RETRY_MOVE is at top level (not nested inside an `if exist (...)` block)
	retryIdx := strings.Index(script, ":RETRY_MOVE")
	beforeRetry := script[:retryIdx]
	if strings.Contains(beforeRetry, "if exist \"C:\\Users\\Test User\\AppData\\Roaming\\Ducke\\updates\\Ducke.exe.new\" (") {
		t.Errorf("batch script must not nest :RETRY_MOVE inside if exist (...) block")
	}
}
