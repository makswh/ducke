package downloader

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader/ddl"
)

func TestDownloadTask_ToEvent(t *testing.T) {
	task := &DownloadTask{
		ID:         "test-id-123",
		GameID:     42,
		GameTitle:  "Half-Life 2",
		TotalBytes: 5000000,
		Status:     StatusDownloading,
	}
	task.DownloadedBytes.Store(2500000)
	task.speedBytesPerSec.Store(1024 * 1024)

	event := task.ToEvent()
	if event.DownloadID != "test-id-123" {
		t.Fatalf("expected ID test-id-123, got %s", event.DownloadID)
	}
	if event.GameTitle != "Half-Life 2" {
		t.Fatalf("expected title Half-Life 2, got %s", event.GameTitle)
	}
	if event.ProgressPercent < 49.9 || event.ProgressPercent > 50.1 {
		t.Fatalf("expected 50%% progress, got %f", event.ProgressPercent)
	}
	if event.SpeedDisplay != "1.00 MB/s" {
		t.Fatalf("expected 1.00 MB/s, got %s", event.SpeedDisplay)
	}
	if event.ETASSeconds <= 0 {
		t.Fatalf("expected positive ETA seconds, got %d", event.ETASSeconds)
	}
}

func TestDownloadTask_CompletedToEvent(t *testing.T) {
	task := &DownloadTask{
		ID:         "test-comp",
		GameID:     99,
		GameTitle:  "Portal",
		TotalBytes: 2000000,
		Status:     StatusCompleted,
	}

	event := task.ToEvent()
	if event.ProgressPercent != 100.0 {
		t.Fatalf("expected 100%% progress for completed task, got %f", event.ProgressPercent)
	}
	if event.DownloadedBytes != 2000000 {
		t.Fatalf("expected downloadedBytes to match totalBytes, got %d", event.DownloadedBytes)
	}
}

func TestDownloadManager_ProcessQueue(t *testing.T) {
	// Verify queue logic: 1 active, 1 queued
	queue := NewQueueController(1)
	var activeCount int32 = 1

	if queue.CanStartNext(int(atomic.LoadInt32(&activeCount))) {
		t.Fatal("expected queue to deny starting another task when 1 is already active")
	}

	atomic.StoreInt32(&activeCount, 0)
	if !queue.CanStartNext(int(atomic.LoadInt32(&activeCount))) {
		t.Fatal("expected queue to allow starting task when 0 active")
	}
}

func TestDownloadManager_SwitchActiveDownload(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("failed to init cfg: %v", err)
	}

	dm := NewDownloadManager(db, cfgMgr, func(event DownloadProgressEvent) {})
	defer dm.Shutdown()

	task1Cancelled := false
	task1 := &DownloadTask{
		ID:         "task-1",
		GameID:     1,
		GameTitle:  "Game 1",
		TotalBytes: 1000,
		Status:     StatusDownloading,
		cancelFunc: func() {
			task1Cancelled = true
		},
	}
	task2 := &DownloadTask{
		ID:         "task-2",
		GameID:     2,
		GameTitle:  "Game 2",
		TotalBytes: 2000,
		Status:     StatusQueued,
	}

	dm.tasksMu.Lock()
	dm.tasks["task-1"] = task1
	dm.tasks["task-2"] = task2
	dm.tasksMu.Unlock()

	// When user clicks Start/Resume on task-2 while task-1 is downloading:
	_ = dm.ResumeDownload("task-2")

	// Task 1 should be paused and cancelled
	task1.mu.RLock()
	if task1.Status != StatusPaused {
		t.Fatalf("expected task-1 to be paused, got %s", task1.Status)
	}
	task1.mu.RUnlock()

	if !task1Cancelled {
		t.Fatal("expected task-1 cancelFunc to have been invoked")
	}

	// Task 2 should have been triggered (Queued or Failed due to no server configured in test)
	task2.mu.RLock()
	if task2.Status == StatusPaused {
		t.Fatalf("expected task-2 not to be paused, got %s", task2.Status)
	}
	task2.mu.RUnlock()
}

func TestDownloadManager_StartTorrent_Validation(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("failed to init cfg: %v", err)
	}

	dm := NewDownloadManager(db, cfgMgr, func(event DownloadProgressEvent) {})
	defer dm.Shutdown()

	// 1. Missing magnet
	gameNoMagnet := database.GameEntity{
		ID:         10,
		CleanTitle: "No Magnet Game",
	}
	_, err = dm.StartTorrentDownload(gameNoMagnet, "")
	if err == nil {
		t.Fatalf("expected error starting torrent download without magnet URI")
	}

	// 2. Empty DDL URIs
	gameNoDDL := database.GameEntity{
		ID:         20,
		CleanTitle: "No DDL Game",
	}
	_, err = dm.StartDDLDownload(gameNoDDL, "PixelDrain", "")
	if err == nil {
		t.Fatalf("expected error starting DDL download without URIs")
	}

	// 3. DDL URIs with magnet only -> redirect to torrent
	gameMagnetOnly := database.GameEntity{
		ID:         30,
		CleanTitle: "Redirect Game",
		MagnetURI:  "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=RedirectGame",
		URIs:       []string{"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=RedirectGame"},
	}
	id, err := dm.StartDDLDownload(gameMagnetOnly, "PixelDrain", "")
	if err != nil {
		t.Fatalf("expected successful redirect to torrent download, got error: %v", err)
	}
	if id == "" {
		t.Fatalf("expected non-empty download ID")
	}

	dm.tasksMu.RLock()
	task, ok := dm.tasks[id]
	dm.tasksMu.RUnlock()
	if !ok || !task.IsTorrent {
		t.Fatalf("expected created task to be a torrent task after redirection")
	}
}

func TestDownloadManager_PauseAll_ResumeAll_CancelAll(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("failed to init cfg: %v", err)
	}

	dm := NewDownloadManager(db, cfgMgr, func(event DownloadProgressEvent) {})
	defer dm.Shutdown()

	t1 := &DownloadTask{
		ID:         "t1",
		GameID:     1,
		GameTitle:  "Game 1",
		Status:     StatusDownloading,
		TotalBytes: 5000,
	}
	t2 := &DownloadTask{
		ID:         "t2",
		GameID:     2,
		GameTitle:  "Game 2",
		Status:     StatusQueued,
		TotalBytes: 3000,
	}

	dm.tasksMu.Lock()
	dm.tasks["t1"] = t1
	dm.tasks["t2"] = t2
	dm.tasksMu.Unlock()

	// PauseAll
	dm.PauseAll()

	t1.mu.RLock()
	if t1.Status != StatusPaused {
		t.Errorf("expected t1 to be paused, got %s", t1.Status)
	}
	t1.mu.RUnlock()

	t2.mu.RLock()
	if t2.Status != StatusPaused {
		t.Errorf("expected t2 to be paused, got %s", t2.Status)
	}
	t2.mu.RUnlock()

	// ResumeAll
	dm.ResumeAll()

	t1.mu.RLock()
	if t1.Status != StatusQueued {
		t.Errorf("expected t1 to be queued after ResumeAll, got %s", t1.Status)
	}
	t1.mu.RUnlock()

	// CancelAll
	dm.CancelAll()

	t1.mu.RLock()
	if t1.Status != StatusCancelled {
		t.Errorf("expected t1 to be cancelled after CancelAll, got %s", t1.Status)
	}
	t1.mu.RUnlock()
}

func TestResolveTorrentDestDir_PreservesCustomSubfolders(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "Games")
	customSubdir := filepath.Join(settingsDir, "RPGs", "Custom")
	taskPath := filepath.Join(customSubdir, "My Game")

	got := resolveTorrentDestDir(taskPath, settingsDir)
	if got != filepath.Clean(customSubdir) {
		t.Fatalf("expected custom nested dir %q to be preserved, got %q", customSubdir, got)
	}

	// Empty taskPath falls back cleanly to settingsDir
	if gotFallback := resolveTorrentDestDir("", settingsDir); gotFallback != filepath.Clean(settingsDir) {
		t.Fatalf("expected fallback %q, got %q", settingsDir, gotFallback)
	}

	// Guard against parent pointing to a regular file
	fileParent := filepath.Join(base, "not-a-dir")
	if err := os.WriteFile(fileParent, []byte("x"), 0644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	if gotFileGuard := resolveTorrentDestDir(filepath.Join(fileParent, "Game"), settingsDir); gotFileGuard != filepath.Clean(settingsDir) {
		t.Fatalf("expected fallback to settingsDir when parent is a file, got %q", gotFileGuard)
	}
}

func TestDownloadManager_PauseResetsSpeedAndDeletePreventsZombieRecord(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("failed to init cfg: %v", err)
	}

	dm := NewDownloadManager(db, cfgMgr, func(event DownloadProgressEvent) {})
	dm.torrentMetadataTimeout = 150 * time.Millisecond
	defer dm.Shutdown()

	game := database.GameEntity{
		ID:         777,
		CleanTitle: "Metadata Timeout Test",
		MagnetURI:  "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=TimeoutTest",
	}

	id, err := dm.StartTorrentDownload(game, "")
	if err != nil {
		t.Fatalf("StartTorrentDownload failed: %v", err)
	}

	// Duplicate active InfoHash must be rejected cleanly
	if _, dupErr := dm.StartTorrentDownload(game, ""); dupErr == nil {
		t.Fatal("expected duplicate active torrent download to be rejected")
	}

	// Simulate active transfer metrics then pause -> telemetry must zero immediately
	dm.tasksMu.RLock()
	task := dm.tasks[id]
	dm.tasksMu.RUnlock()

	task.mu.Lock()
	task.Status = StatusDownloading
	task.speedBytesPerSec.Store(2048000)
	task.smoothedSpeed = 2048000
	task.lastWireBytes = 99999
	task.TorrentSeeds = 12
	task.TorrentPeers = 25
	task.mu.Unlock()

	if err := dm.PauseDownload(id); err != nil {
		t.Fatalf("PauseDownload failed: %v", err)
	}

	ev := task.ToEvent()
	if ev.SpeedBytesPerSec != 0 || ev.TorrentSeeds != 0 || ev.TorrentPeers != 0 {
		t.Fatalf("expected zeroed speed/peers on pause, got speed=%d seeds=%d peers=%d",
			ev.SpeedBytesPerSec, ev.TorrentSeeds, ev.TorrentPeers)
	}

	// Delete task while metadata/download goroutine could be winding down -> record must stay deleted in SQLite
	if err := dm.DeleteTask(id, false); err != nil {
		t.Fatalf("DeleteTask failed: %v", err)
	}
	time.Sleep(250 * time.Millisecond)

	if rec, _ := db.GetDownloadRecord(id); rec != nil {
		t.Fatalf("expected deleted torrent record not to resurrect in DB, got %+v", rec)
	}
}

func TestDownloadManager_TorrentMetadataTimeoutMarksFailed(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("failed to init cfg: %v", err)
	}

	dm := NewDownloadManager(db, cfgMgr, func(event DownloadProgressEvent) {})
	dm.torrentMetadataTimeout = 80 * time.Millisecond
	defer dm.Shutdown()

	// Syntactically valid magnet with unreachable non-existent hash and no local peers
	game := database.GameEntity{
		ID:         888,
		CleanTitle: "Unreachable Swarm",
		MagnetURI:  "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&dn=Unreachable",
	}

	id, err := dm.StartTorrentDownload(game, filepath.Join(tempDir, "DL"))
	if err != nil {
		t.Fatalf("StartTorrentDownload failed: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		dm.tasksMu.RLock()
		task := dm.tasks[id]
		dm.tasksMu.RUnlock()
		if task != nil {
			task.mu.RLock()
			status := task.Status
			errMsg := task.ErrorMessage
			task.mu.RUnlock()
			if status == StatusFailed && errMsg != "" {
				return
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatal("expected unreachable torrent to fail cleanly on metadata timeout")
}

func TestDDLStream_ResumeFailoverAndNoDoubleCounting(t *testing.T) {
	payload := make([]byte, 64*1024)
	for i := range payload {
		payload[i] = byte('A' + (i % 26))
	}
	// Fake valid ZIP signature so isValidPartialDownload passes
	copy(payload[:4], []byte("PK\x03\x04"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/range-ok.zip":
			rangeHdr := r.Header.Get("Range")
			if rangeHdr == "" {
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(payload)
				return
			}
			var start int
			_, _ = fmt.Sscanf(rangeHdr, "bytes=%d-", &start)
			if start < 0 || start >= len(payload) {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start:])

		case "/ignore-range.zip":
			// Server ignores Range and replies 200 OK with full body
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()

	tempDir := t.TempDir()
	db, err := database.InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(tempDir)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}
	dm := NewDownloadManager(db, cfgMgr, func(DownloadProgressEvent) {})
	defer dm.Shutdown()

	// 1. Test Range resume without double counting bytesBeforePart
	part2Path := filepath.Join(tempDir, "part2.zip")
	if err := os.WriteFile(part2Path, payload[:16*1024], 0644); err != nil {
		t.Fatalf("write partial failed: %v", err)
	}

	task := &DownloadTask{
		ID:         "ddl-resume-test",
		GameTitle:  "DDL Resume Test",
		TotalBytes: int64(2 * len(payload)),
		Status:     StatusDownloading,
	}
	bytesBeforePart := int64(len(payload)) // simulating Part 1 already completed
	resolvedOK := &ddl.ResolvedItem{
		DirectURL: srv.URL + "/range-ok.zip",
		Filename:  "part2.zip",
		SizeBytes: int64(len(payload)),
		Hoster:    ddl.HosterDirect,
	}

	if err := dm.downloadSingleDDLFile(t.Context(), task, resolvedOK, part2Path, bytesBeforePart); err != nil {
		t.Fatalf("downloadSingleDDLFile resume failed: %v", err)
	}
	gotBytes, err := os.ReadFile(part2Path)
	if err != nil || len(gotBytes) != len(payload) {
		t.Fatalf("expected full %d bytes on resume, got %d (err=%v)", len(payload), len(gotBytes), err)
	}
	if task.DownloadedBytes.Load() != bytesBeforePart+int64(len(payload)) {
		t.Fatalf("expected DownloadedBytes=%d, got %d", bytesBeforePart+int64(len(payload)), task.DownloadedBytes.Load())
	}

	// 2. Test partial file when server returns 200 OK instead of 206 Partial Content
	ignoreRangePath := filepath.Join(tempDir, "ignore-range.zip")
	if err := os.WriteFile(ignoreRangePath, payload[:8*1024], 0644); err != nil {
		t.Fatalf("write partial failed: %v", err)
	}
	resolvedNoRange := &ddl.ResolvedItem{
		DirectURL: srv.URL + "/ignore-range.zip",
		Filename:  "ignore-range.zip",
		SizeBytes: int64(len(payload)),
		Hoster:    ddl.HosterDirect,
	}
	if err := dm.downloadSingleDDLFile(t.Context(), task, resolvedNoRange, ignoreRangePath, bytesBeforePart); err != nil {
		t.Fatalf("downloadSingleDDLFile 200-OK fallback failed: %v", err)
	}
	gotNoRange, err := os.ReadFile(ignoreRangePath)
	if err != nil || len(gotNoRange) != len(payload) {
		t.Fatalf("expected truncated clean %d bytes when server ignores Range, got %d", len(payload), len(gotNoRange))
	}
}

func TestDownloadTask_ToRecordPreservesFields(t *testing.T) {
	task := &DownloadTask{
		ID:           "rec-1",
		GameID:       7,
		GameTitle:    "Test Game",
		TotalBytes:   1000,
		ErrorMessage: "disk error",
		IsDDL:        true,
		MagnetURI:    "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
	}
	task.DownloadedBytes.Store(450)

	failed := task.ToRecord(StatusFailed)
	if failed.ErrorMessage != "disk error" || failed.MagnetURI != task.MagnetURI || failed.DownloadedBytes != 450 {
		t.Fatalf("unexpected failed record: %+v", failed)
	}

	completed := task.ToRecord(StatusCompleted)
	if completed.DownloadedBytes != 1000 {
		t.Fatalf("expected completed DownloadedBytes=1000, got %d", completed.DownloadedBytes)
	}
}

func TestDownloadManager_ShutdownIdempotent(t *testing.T) {
	dm := &DownloadManager{
		tasks: make(map[string]*DownloadTask),
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dm.Shutdown()
		}()
	}
	wg.Wait()
	dm.Shutdown()
}

func TestComputeWireDelta(t *testing.T) {
	if got := computeWireDelta(0, 500, true); got != 0 {
		t.Fatalf("zeroOnFirst=true: got %d, want 0", got)
	}
	if got := computeWireDelta(0, 500, false); got != 500 {
		t.Fatalf("zeroOnFirst=false: got %d, want 500", got)
	}
	if got := computeWireDelta(500, 900, true); got != 400 {
		t.Fatalf("normal delta: got %d, want 400", got)
	}
	if got := computeWireDelta(900, 120, true); got != 120 {
		t.Fatalf("counter reset: got %d, want 120", got)
	}
}

func TestFormatErrorPayloadSnippet(t *testing.T) {
	long := []byte("<html>\n\t<body>\n" + strings.Repeat("err ", 120) + "</body></html>")
	got := formatErrorPayloadSnippet(long)
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("expected whitespace collapsed, got %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis suffix for oversized snippet, got len=%d", len(got))
	}
	if short := formatErrorPayloadSnippet([]byte(`{"error":  "boom"}`)); short != `{"error": "boom"}` {
		t.Fatalf("unexpected short snippet: %q", short)
	}
}
