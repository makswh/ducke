//go:build windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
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

func TestValidateAndEscapeWindowsBatchPath(t *testing.T) {
	for _, bad := range []string{"", "C:\\bad\npath.exe", "C:\\bad\rpath.exe", "C:\\bad\"path.exe", "C:\\bad\x00path.exe"} {
		if err := validateWindowsBatchPath(bad); err == nil {
			t.Errorf("validateWindowsBatchPath(%q) expected error, got nil", bad)
		}
	}
	raw := `C:\Temp\a%OS%!test!&dir\Ducke.exe`
	if err := validateWindowsBatchPath(raw); err != nil {
		t.Fatalf("unexpected error for valid path: %v", err)
	}
	esc := escapeBatchQuoted(raw)
	if esc != `C:\Temp\a%%OS%%^!test^!&dir\Ducke.exe` {
		t.Fatalf("escapeBatchQuoted(%q) = %q", raw, esc)
	}

	// Verify under real cmd.exe with enabledelayedexpansion that the escaped path prints literally.
	bat := filepath.Join(t.TempDir(), "esc_test.bat")
	content := "@echo off\r\nsetlocal enabledelayedexpansion\r\necho \"" + esc + "\"\r\n"
	if err := os.WriteFile(bat, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("cmd.exe", "/D", "/C", bat).Output()
	if err != nil {
		t.Fatalf("cmd.exe failed: %v", err)
	}
	got := strings.TrimSpace(string(out))
	want := `"` + raw + `"`
	if got != want {
		t.Fatalf("cmd.exe expanded path:\ngot:  %s\nwant: %s", got, want)
	}
}
