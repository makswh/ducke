package downloader

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestIsPathWithinDir(t *testing.T) {
	base := t.TempDir()
	dest := filepath.Join(base, "dest")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}

	if !isPathWithinDir(dest, filepath.Join(dest, "sub", "file.bin")) {
		t.Fatal("expected nested file to be within dest")
	}
	if !isPathWithinDir(dest, dest) {
		t.Fatal("expected dest itself to be within dest")
	}
	if isPathWithinDir(dest, filepath.Join(dest, "..", "escape.bin")) {
		t.Fatal("expected parent traversal to be rejected")
	}
	if isPathWithinDir(dest, filepath.Join(base, "destEvil", "pwn.exe")) {
		t.Fatal("expected sibling prefix bypass to be rejected")
	}
}

func TestExtractZipBlocksZipSlip(t *testing.T) {
	base := t.TempDir()
	dest := filepath.Join(base, "dest")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(base, "sample.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)

	w1, err := zw.Create("safe/ok.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w1.Write([]byte("ok"))

	w2, err := zw.Create("../destEvil/pwn.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte("bad"))

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	if err := extractZipWithProgress(context.Background(), zipPath, dest, nil); err != nil {
		t.Fatalf("extractZipWithProgress failed: %v", err)
	}

	safeData, err := os.ReadFile(filepath.Join(dest, "safe", "ok.txt"))
	if err != nil || string(safeData) != "ok" {
		t.Fatalf("expected safe file extracted, got %q (err=%v)", string(safeData), err)
	}
	if _, err := os.Stat(filepath.Join(base, "destEvil", "pwn.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected ZipSlip entry to be blocked, stat err=%v", err)
	}
}

func TestSleepWithContext(t *testing.T) {
	if !sleepWithContext(context.Background(), 5*time.Millisecond) {
		t.Fatal("expected sleepWithContext to return true on normal completion")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if sleepWithContext(ctx, 5*time.Second) {
		t.Fatal("expected sleepWithContext to return false immediately when cancelled")
	}
}

func makeMultiFileTestZip(t *testing.T, zipPath string, files map[string][]byte) {
	t.Helper()
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExtractZipWithProgress(t *testing.T) {
	base := t.TempDir()
	zipPath := filepath.Join(base, "bundle.zip")
	dest := filepath.Join(base, "out")
	partA := bytes.Repeat([]byte("A"), 128*1024)
	partB := bytes.Repeat([]byte("B"), 128*1024)
	makeMultiFileTestZip(t, zipPath, map[string][]byte{
		"dir/a.bin": partA,
		"dir/b.bin": partB,
	})

	var events []ExtractProgress
	err := ExtractArchiveWithProgress(context.Background(), zipPath, dest, func(p ExtractProgress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatalf("ExtractArchiveWithProgress failed: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("expected progress events to be emitted")
	}
	var lastPct float64
	for _, ev := range events {
		if ev.Percent < lastPct {
			t.Fatalf("percent went backwards: %v -> %v", lastPct, ev.Percent)
		}
		lastPct = ev.Percent
	}
	final := events[len(events)-1]
	if final.Percent != 100 || final.BytesExtracted != int64(len(partA)+len(partB)) || final.TotalFiles != 2 {
		t.Fatalf("unexpected final progress: %+v", final)
	}
}

func TestExtractZipWithProgressCancellation(t *testing.T) {
	base := t.TempDir()
	zipPath := filepath.Join(base, "cancel.zip")
	dest := filepath.Join(base, "out")
	makeMultiFileTestZip(t, zipPath, map[string][]byte{
		"a.bin": bytes.Repeat([]byte("x"), 64*1024),
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ExtractArchiveWithProgress(ctx, zipPath, dest, nil); err == nil {
		t.Fatal("expected cancellation error")
	}
}

func TestParseExternalExtractLine(t *testing.T) {
	pct, hasPct, fname := parseExternalExtractLine(" 42% - data/pak0.bin")
	if !hasPct || pct != 42 || fname != "pak0.bin" {
		t.Fatalf("7z line = (%v, %v, %q), want (42, true, pak0.bin)", pct, hasPct, fname)
	}

	pct, hasPct, fname = parseExternalExtractLine("Extracting  setup.exe  67%")
	if !hasPct || pct != 67 || fname != "setup.exe" {
		t.Fatalf("unrar line = (%v, %v, %q), want (67, true, setup.exe)", pct, hasPct, fname)
	}

	pct, hasPct, fname = parseExternalExtractLine("100%")
	if !hasPct || pct != 100 || fname != "" {
		t.Fatalf("100%% line = (%v, %v, %q), want (100, true, \"\")", pct, hasPct, fname)
	}
}

func TestSelectPrimaryArchiveAndFindExtractable(t *testing.T) {
	got := selectPrimaryArchive([]string{"game.part2.rar", "game.part01.rar", "readme.zip"})
	if got != "game.part01.rar" {
		t.Fatalf("selectPrimaryArchive = %q, want game.part01.rar", got)
	}

	base := t.TempDir()
	// Directory with ONLY archive volumes should be extractable
	archDir := filepath.Join(base, "archives")
	if err := os.MkdirAll(archDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(archDir, "game.part01.rar"), []byte("1"), 0644)
	_ = os.WriteFile(filepath.Join(archDir, "game.part02.rar"), []byte("2"), 0644)
	archPath, archDest := findExtractableArchiveInPath(archDir)
	if archPath != filepath.Join(archDir, "game.part01.rar") || archDest != archDir {
		t.Fatalf("archive dir = (%q, %q), unexpected", archPath, archDest)
	}

	// Normal game directory containing an exe + zip must NOT be auto-extracted
	gameDir := filepath.Join(base, "game")
	if err := os.MkdirAll(gameDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(gameDir, "game.exe"), []byte("exe"), 0644)
	_ = os.WriteFile(filepath.Join(gameDir, "data.zip"), []byte("zip"), 0644)
	if ap, ad := findExtractableArchiveInPath(gameDir); ap != "" || ad != "" {
		t.Fatalf("normal game dir must not be extracted, got (%q, %q)", ap, ad)
	}
}

func TestRunTaskExtractionEmitsExtractingStatus(t *testing.T) {
	base := t.TempDir()
	zipPath := filepath.Join(base, "task.zip")
	dest := filepath.Join(base, "out")
	makeMultiFileTestZip(t, zipPath, map[string][]byte{
		"file1.bin": bytes.Repeat([]byte("1"), 64*1024),
	})

	var mu sync.Mutex
	var events []DownloadProgressEvent
	dm := &DownloadManager{
		tasks: make(map[string]*DownloadTask),
		onEvent: func(ev DownloadProgressEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	}
	task := &DownloadTask{
		ID:         "ext-task",
		GameTitle:  "Extract Test",
		TotalBytes: 64 * 1024,
		Status:     StatusDownloading,
	}

	if err := dm.runTaskExtraction(context.Background(), task, zipPath, dest); err != nil {
		t.Fatalf("runTaskExtraction failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 {
		t.Fatal("expected StatusExtracting events")
	}
	saw100 := false
	for _, ev := range events {
		if ev.Status != StatusExtracting {
			t.Fatalf("expected StatusExtracting, got %s", ev.Status)
		}
		if ev.ProgressPercent == 100 {
			saw100 = true
		}
	}
	if !saw100 {
		t.Fatalf("expected final 100%% extracting event, got %+v", events)
	}
}
