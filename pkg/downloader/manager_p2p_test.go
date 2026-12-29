package downloader

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
	_ "modernc.org/sqlite"
)

type stubP2PEngine struct {
	allowFinish atomic.Bool
	startedCh   chan struct{}
	pausedCh    chan struct{}
}

func (s *stubP2PEngine) DownloadChatFile(
	ctx context.Context,
	fileID, destFilePath string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	return nil
}

func (s *stubP2PEngine) DownloadShare(
	ctx context.Context,
	roomID, shareID, manifestHash, localDir string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	_ = os.MkdirAll(localDir, 0755)
	_ = os.WriteFile(filepath.Join(localDir, "file.bin"), []byte("data"), 0644)

	onProgress(P2PProgressUpdate{
		DownloadedBytes: 512,
		TotalBytes:      1024,
		CurrentFile:     "file.bin",
		FileIndex:       1,
		TotalFiles:      1,
		Seeds:           2,
		Peers:           3,
	})
	select {
	case s.startedCh <- struct{}{}:
	default:
	}

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			select {
			case s.pausedCh <- struct{}{}:
			default:
			}
			return ctx.Err()
		case <-ticker.C:
			if s.allowFinish.Load() {
				onProgress(P2PProgressUpdate{
					DownloadedBytes: 1024,
					TotalBytes:      1024,
					CurrentFile:     "file.bin",
					FileIndex:       1,
					TotalFiles:      1,
					Seeds:           2,
					Peers:           3,
				})
				return nil
			}
		}
	}
}

func TestDownloadManager_P2PStartPauseResumeCompleteAndDelete(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	dm := NewDownloadManager(db, cfgMgr, func(DownloadProgressEvent) {})
	defer dm.Shutdown()

	stub := &stubP2PEngine{
		startedCh: make(chan struct{}, 2),
		pausedCh:  make(chan struct{}, 2),
	}
	dm.SetP2PEngine(stub)

	destDir := filepath.Join(dir, "dest")
	taskID, err := dm.StartP2PDownload(P2PDownloadRequest{
		RoomID:       "r1",
		ShareID:      "sh-1",
		ManifestHash: "mh-1",
		Title:        "TestP2PGame",
		TotalBytes:   1024,
		FileCount:    1,
		DestDir:      destDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-stub.startedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for P2P task start")
	}

	// Verify active task fields & SQLite persistence.
	rec, err := db.GetDownloadRecord(taskID)
	if err != nil || rec == nil || !rec.IsP2P || rec.CommunityShareID != "sh-1" {
		t.Fatalf("expected persisted P2P download record, got %+v err=%v", rec, err)
	}

	// Pause task -> context cancelled and telemetry reset.
	if err := dm.PauseDownload(taskID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stub.pausedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for P2P pause cancellation")
	}
	var pausedEv DownloadProgressEvent
	for _, ev := range dm.GetTasks() {
		if ev.DownloadID == taskID {
			pausedEv = ev
		}
	}
	if pausedEv.Status != StatusPaused || pausedEv.P2PSeeds != 0 || pausedEv.P2PPeers != 0 {
		t.Fatalf("expected paused event with reset telemetry, got %+v", pausedEv)
	}

	// Resume task & let it complete.
	stub.allowFinish.Store(true)
	if err := dm.ResumeDownload(taskID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := db.GetDownloadRecord(taskID)
		if r != nil && r.Status == string(StatusCompleted) && r.DownloadedBytes == 1024 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	doneRec, _ := db.GetDownloadRecord(taskID)
	if doneRec == nil || doneRec.Status != string(StatusCompleted) || doneRec.DownloadedBytes != 1024 {
		t.Fatalf("expected completed P2P download record, got %+v", doneRec)
	}

	// Delete task with removeFiles=true removes local folder and DB record.
	if err := dm.DeleteTask(taskID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(doneRec.LocalPath); !os.IsNotExist(err) {
		t.Fatalf("expected local folder removed, err=%v", err)
	}
	if r, _ := db.GetDownloadRecord(taskID); r != nil {
		t.Fatalf("expected DB record deleted, got %+v", r)
	}
}

func TestP2PWireBytesSmoothSpeedMetrics(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}

	var lastSpeed atomic.Int64
	dm := NewDownloadManager(db, cfgMgr, func(ev DownloadProgressEvent) {
		if ev.IsP2P {
			lastSpeed.Store(ev.SpeedBytesPerSec)
		}
	})
	defer dm.Shutdown()

	// Case 1: WireBytes advances while DownloadedBytes stays 0 (mid-piece).
	task := &DownloadTask{
		ID:             "p2p-wire-1",
		GameTitle:      "WireSpeedTest",
		TotalBytes:     4 * 1024 * 1024,
		Status:         StatusDownloading,
		IsP2P:          true,
		lastSampleTime: time.Now().Add(-1 * time.Second),
	}
	task.DownloadedBytes.Store(0)
	task.p2pWireBytes.Store(160 * 1024)
	dm.tasksMu.Lock()
	dm.tasks[task.ID] = task
	dm.tasksMu.Unlock()

	dm.calculateSpeedAndEmit()
	spd1 := task.speedBytesPerSec.Load()
	if spd1 < 120*1024 || spd1 > 200*1024 {
		t.Fatalf("expected smooth speed ~160 KB/s from WireBytes, got %d B/s", spd1)
	}

	// Next tick: another 160 KiB arrives while DownloadedBytes is still 0.
	task.mu.Lock()
	task.lastSampleTime = time.Now().Add(-1 * time.Second)
	task.mu.Unlock()
	task.p2pWireBytes.Store(320 * 1024)
	dm.calculateSpeedAndEmit()
	spd2 := task.speedBytesPerSec.Load()
	if spd2 < 120*1024 || spd2 > 200*1024 {
		t.Fatalf("expected steady speed ~160 KB/s on second mid-piece tick, got %d B/s", spd2)
	}

	// Case 2: Fallback to DownloadedBytes when WireBytes is 0 (legacy/mock engine).
	taskFallback := &DownloadTask{
		ID:             "p2p-fallback-1",
		GameTitle:      "FallbackTest",
		TotalBytes:     2 * 1024 * 1024,
		Status:         StatusDownloading,
		IsP2P:          true,
		lastSampleTime: time.Now().Add(-1 * time.Second),
	}
	taskFallback.DownloadedBytes.Store(100 * 1024)
	dm.tasksMu.Lock()
	dm.tasks[taskFallback.ID] = taskFallback
	dm.tasksMu.Unlock()

	dm.calculateSpeedAndEmit()
	spdFb := taskFallback.speedBytesPerSec.Load()
	if spdFb < 80*1024 || spdFb > 120*1024 {
		t.Fatalf("expected fallback speed ~100 KB/s from DownloadedBytes, got %d B/s", spdFb)
	}
}

func TestP2PProgressClearsManifestNoteAndUpdatesCurrentFile(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	dm := NewDownloadManager(db, cfgMgr, func(DownloadProgressEvent) {})
	defer dm.Shutdown()

	updates := []struct {
		upd  P2PProgressUpdate
		want string
	}{
		{
			upd:  P2PProgressUpdate{StatusNote: "Получение манифеста файлов..."},
			want: "Получение манифеста файлов...",
		},
		{
			upd:  P2PProgressUpdate{DownloadedBytes: 0, WireBytes: 32768, TotalBytes: 1048576, Seeds: 1},
			want: "Загрузка данных...",
		},
		{
			upd:  P2PProgressUpdate{DownloadedBytes: 524288, WireBytes: 524288, TotalBytes: 1048576, CurrentFile: "Data/game.bin", FileIndex: 2, TotalFiles: 5, Seeds: 1},
			want: "Data/game.bin",
		},
		{
			upd:  P2PProgressUpdate{DownloadedBytes: 524288, WireBytes: 524288, TotalBytes: 1048576, CurrentFile: "Data/game.bin", StatusNote: "Ожидание онлайн-сидеров...", Seeds: 0},
			want: "Ожидание онлайн-сидеров...",
		},
	}

	stepCh := make(chan int, 1)
	ackCh := make(chan struct{}, 1)
	engine := &scriptedP2PEngine{
		run: func(ctx context.Context, onProgress func(P2PProgressUpdate)) error {
			for i := range updates {
				<-stepCh
				onProgress(updates[i].upd)
				ackCh <- struct{}{}
			}
			<-ctx.Done()
			return ctx.Err()
		},
	}
	dm.SetP2PEngine(engine)

	taskID, err := dm.StartP2PDownload(P2PDownloadRequest{
		RoomID:       "r1",
		ShareID:      "sh-note",
		ManifestHash: "mh-note",
		Title:        "NoteTestGame",
		TotalBytes:   1048576,
		FileCount:    5,
		DestDir:      filepath.Join(dir, "dest"),
	})
	if err != nil {
		t.Fatal(err)
	}

	for i, tc := range updates {
		stepCh <- i
		<-ackCh
		var got string
		for _, ev := range dm.GetTasks() {
			if ev.DownloadID == taskID {
				got = ev.CurrentFile
			}
		}
		if got != tc.want {
			t.Fatalf("step %d: expected CurrentFile=%q, got %q", i, tc.want, got)
		}
	}
	_ = dm.PauseDownload(taskID)
}

func TestP2PPreManifestStatusNotePreservesResumedDownloadedBytes(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	dm := NewDownloadManager(db, cfgMgr, func(DownloadProgressEvent) {})
	defer dm.Shutdown()

	stepCh := make(chan struct{}, 2)
	ackCh := make(chan struct{}, 2)
	engine := &scriptedP2PEngine{
		run: func(ctx context.Context, onProgress func(P2PProgressUpdate)) error {
			<-stepCh
			// Initial pre-manifest update carries zero DownloadedBytes and zero TotalBytes.
			onProgress(P2PProgressUpdate{StatusNote: "Получение манифеста файлов..."})
			ackCh <- struct{}{}
			<-stepCh
			// Subsequent update with TotalBytes > 0 should update DownloadedBytes.
			onProgress(P2PProgressUpdate{DownloadedBytes: 512 * 1024, TotalBytes: 1024 * 1024, CurrentFile: "data.bin"})
			ackCh <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		},
	}
	dm.SetP2PEngine(engine)

	task := &DownloadTask{
		ID:                    "p2p-resume-preserve",
		GameTitle:             "ResumePreserve",
		LocalPath:             filepath.Join(dir, "dest"),
		TotalBytes:            1024 * 1024,
		Status:                StatusPaused,
		IsP2P:                 true,
		CommunityRoomID:       "r1",
		CommunityShareID:      "sh-resume",
		CommunityManifestHash: "mh-resume",
		lastSampleTime:        time.Now(),
	}
	task.DownloadedBytes.Store(256 * 1024)
	dm.tasksMu.Lock()
	dm.tasks[task.ID] = task
	dm.tasksMu.Unlock()

	if err := dm.ResumeDownload(task.ID); err != nil {
		t.Fatal(err)
	}

	stepCh <- struct{}{}
	<-ackCh
	if got := task.DownloadedBytes.Load(); got != 256*1024 {
		t.Fatalf("expected pre-manifest update to preserve DownloadedBytes=%d, got %d", 256*1024, got)
	}

	stepCh <- struct{}{}
	<-ackCh
	if got := task.DownloadedBytes.Load(); got != 512*1024 {
		t.Fatalf("expected real progress update to set DownloadedBytes=%d, got %d", 512*1024, got)
	}
	_ = dm.PauseDownload(task.ID)
}

type scriptedP2PEngine struct {
	run func(ctx context.Context, onProgress func(P2PProgressUpdate)) error
}

func (s *scriptedP2PEngine) DownloadShare(
	ctx context.Context,
	roomID, shareID, manifestHash, localDir string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	return s.run(ctx, onProgress)
}

func (s *scriptedP2PEngine) DownloadChatFile(
	ctx context.Context,
	fileID, destFilePath string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	if s.run != nil {
		return s.run(ctx, onProgress)
	}
	return nil
}

type routingProbeP2PEngine struct {
	shareCalls atomic.Int32
	chatCalls  atomic.Int32
	lastShare  atomic.Value
	lastChat   atomic.Value
	shareDone  chan string
	chatDone   chan string
}

func (r *routingProbeP2PEngine) DownloadShare(
	ctx context.Context,
	roomID, shareID, manifestHash, localDir string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	r.shareCalls.Add(1)
	r.lastShare.Store(shareID)
	if r.shareDone != nil {
		select {
		case r.shareDone <- shareID:
		default:
		}
	}
	return nil
}

func (r *routingProbeP2PEngine) DownloadChatFile(
	ctx context.Context,
	fileID, destFilePath string,
	limiter *RateLimiter,
	onProgress func(P2PProgressUpdate),
) error {
	r.chatCalls.Add(1)
	r.lastChat.Store(fileID)
	if r.chatDone != nil {
		select {
		case r.chatDone <- fileID:
		default:
		}
	}
	return nil
}

func TestDownloadManager_P2PShareAndChatFileSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}

	dm1 := NewDownloadManager(db, cfgMgr, func(DownloadProgressEvent) {})
	// No P2P engine attached yet so tasks stay paused/failed cleanly before restart.
	shareTaskID, err := dm1.StartP2PDownload(P2PDownloadRequest{
		RoomID:       "room-1",
		ShareID:      "share-1",
		ManifestHash: "mh-share-1",
		Title:        "MySharedFolder",
		TotalBytes:   2048,
		FileCount:    2,
		DestDir:      filepath.Join(dir, "dest"),
	})
	if err != nil {
		dm1.Shutdown()
		_ = db.Close()
		t.Fatal(err)
	}
	chatTaskID, err := dm1.StartP2PChatFileDownload(P2PChatFileDownloadRequest{
		FileID:       "chatfile-1",
		RoomID:       "room-1",
		ManifestHash: "mh-chat-1",
		FileName:     "archive.zip",
		TotalBytes:   1024,
		DestFilePath: filepath.Join(dir, "dest", "archive.zip"),
	})
	if err != nil {
		dm1.Shutdown()
		_ = db.Close()
		t.Fatal(err)
	}
	// Wait briefly for initial async dispatch attempts to persist.
	time.Sleep(100 * time.Millisecond)

	shareRec, err := db.GetDownloadRecord(shareTaskID)
	if err != nil || shareRec == nil || !shareRec.IsDirectory {
		dm1.Shutdown()
		_ = db.Close()
		t.Fatalf("expected share task saved with IsDirectory=true, got %+v err=%v", shareRec, err)
	}
	chatRec, err := db.GetDownloadRecord(chatTaskID)
	if err != nil || chatRec == nil || chatRec.IsDirectory {
		dm1.Shutdown()
		_ = db.Close()
		t.Fatalf("expected chat file task saved with IsDirectory=false, got %+v err=%v", chatRec, err)
	}
	dm1.Shutdown()
	_ = db.Close()

	// 1. Restart with persisted is_directory column intact.
	db2, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	dm2 := NewDownloadManager(db2, cfgMgr, func(DownloadProgressEvent) {})
	probe2 := &routingProbeP2PEngine{
		shareDone: make(chan string, 2),
		chatDone:  make(chan string, 2),
	}
	dm2.SetP2PEngine(probe2)

	if err := dm2.ResumeDownload(shareTaskID); err != nil {
		dm2.Shutdown()
		_ = db2.Close()
		t.Fatal(err)
	}
	select {
	case got := <-probe2.shareDone:
		if got != "share-1" {
			t.Fatalf("expected share-1 routed to DownloadShare, got %s", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for DownloadShare after restart (chatCalls=%d)", probe2.chatCalls.Load())
	}
	if probe2.chatCalls.Load() != 0 {
		t.Fatalf("share task must NOT be routed to DownloadChatFile, got %d calls", probe2.chatCalls.Load())
	}

	if err := dm2.ResumeDownload(chatTaskID); err != nil {
		dm2.Shutdown()
		_ = db2.Close()
		t.Fatal(err)
	}
	select {
	case got := <-probe2.chatDone:
		if got != "chatfile-1" {
			t.Fatalf("expected chatfile-1 routed to DownloadChatFile, got %s", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for DownloadChatFile after restart (shareCalls=%d)", probe2.shareCalls.Load())
	}
	dm2.Shutdown()
	_ = db2.Close()

	// 2. Simulate pre-migration legacy DB row where is_directory defaulted to 0 for a p2p:// share.
	rawDB, err := sql.Open("sqlite", filepath.Join(dir, "gamevault.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`UPDATE downloads SET is_directory = 0, status = 'paused' WHERE id = ?`, shareTaskID); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	_ = rawDB.Close()

	db3, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db3.Close()
	dm3 := NewDownloadManager(db3, cfgMgr, func(DownloadProgressEvent) {})
	defer dm3.Shutdown()
	probe3 := &routingProbeP2PEngine{
		shareDone: make(chan string, 2),
		chatDone:  make(chan string, 2),
	}
	dm3.SetP2PEngine(probe3)

	// Calling StartP2PDownload again hits deduplication -> must resume as share (DownloadShare), not chat file.
	reusedID, err := dm3.StartP2PDownload(P2PDownloadRequest{
		RoomID:       "room-1",
		ShareID:      "share-1",
		ManifestHash: "mh-share-1",
		Title:        "MySharedFolder",
		TotalBytes:   2048,
		FileCount:    2,
		DestDir:      filepath.Join(dir, "dest"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if reusedID != shareTaskID {
		t.Fatalf("expected StartP2PDownload to reuse legacy restored task %s, got %s", shareTaskID, reusedID)
	}
	select {
	case got := <-probe3.shareDone:
		if got != "share-1" {
			t.Fatalf("expected legacy share-1 routed to DownloadShare, got %s", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for legacy DownloadShare after restart (chatCalls=%d)", probe3.chatCalls.Load())
	}
	if probe3.chatCalls.Load() != 0 {
		t.Fatalf("legacy share task must NOT be routed to DownloadChatFile, got %d calls", probe3.chatCalls.Load())
	}
}
