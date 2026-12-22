package downloader

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
)

type stubP2PEngine struct {
	allowFinish atomic.Bool
	startedCh   chan struct{}
	pausedCh    chan struct{}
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
