package downloader

import (
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gamevault/pkg/database"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/types/infohash"
)

func TestTorrentEngineRestoresVerifiedPieceOffline(t *testing.T) {
	dir := t.TempDir()
	const size = 16384
	first := make([]byte, size)
	first[0] = 1
	hash := sha1.Sum(first)
	info, err := bencode.Marshal(metainfo.Info{
		Name: "partial.bin", Length: 2 * size, PieceLength: size,
		Pieces: append(hash[:], hash[:]...),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "partial.bin.part"), first, 0600); err != nil {
		t.Fatal(err)
	}
	magnet := fmt.Sprintf("magnet:?xt=urn:btih:%x", sha1.Sum(info))
	open := func() (*TorrentEngine, *torrent.Torrent) {
		cfg := torrent.NewDefaultClientConfig()
		cfg.DataDir = dir
		cfg.DisableTrackers, cfg.NoDHT, cfg.NoDefaultPortForwarding = true, true, true
		cfg.DisableTCP, cfg.DisableUTP = true, true
		client, err := torrent.NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		engine := &TorrentEngine{
			client: client, dataDir: dir, torrents: make(map[string]*torrent.Torrent),
			infoHashOwners: make(map[infohash.T]string),
		}
		t.Cleanup(func() { _ = engine.Close() })
		handle, err := engine.AddMagnet("offline", magnet, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := handle.SetInfoBytes(info); err != nil {
			t.Fatal(err)
		}
		return engine, handle
	}
	engine, handle := open()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := handle.VerifyDataContext(ctx); err != nil {
		t.Fatal(err)
	}
	if got := handle.BytesCompleted(); got != size {
		t.Fatalf("verified %d bytes, want %d", got, size)
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	second, resumed := open()
	if got := resumed.BytesCompleted(); got != size {
		t.Fatalf("resumed with %d bytes, want %d", got, size)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(dir, "partial.bin.part"), 0); err != nil {
		t.Fatal(err)
	}
	_, truncated := open()
	if got := truncated.BytesCompleted(); got != 0 {
		t.Fatalf("truncated file still counted as %d bytes", got)
	}
}

func TestTorrentProgressAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	task := &DownloadTask{ID: "restart", IsTorrent: true, Status: StatusDownloading, TotalBytes: 1000}
	dm := &DownloadManager{
		db: db, tasks: map[string]*DownloadTask{task.ID: task}, stopTicker: make(chan struct{}),
	}
	if err := db.SaveDownloadRecord(task.ToRecord(StatusDownloading)); err != nil {
		t.Fatal(err)
	}
	task.DownloadedBytes.Store(230)
	dm.collectMetrics(true, false)
	rec, err := db.GetDownloadRecord(task.ID)
	if err != nil || rec == nil || rec.DownloadedBytes != 230 || rec.Status != "downloading" {
		t.Fatalf("periodic save: %+v, %v", rec, err)
	}

	task.DownloadedBytes.Store(420)
	dm.Shutdown()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rec, err = reopened.GetDownloadRecord(task.ID)
	if err != nil || rec == nil || rec.Status != "paused" {
		t.Fatalf("shutdown save: %+v, %v", rec, err)
	}
	restarted := &DownloadManager{db: reopened}
	event := restarted.restoreTaskFromRecord(*rec, StatusPaused).ToEvent()
	if event.DownloadedBytes != 420 || event.ProgressPercent != 42 {
		t.Fatalf("restored progress: %+v", event)
	}
}

func TestDelayedTorrentProgressCannotReviveTask(t *testing.T) {
	db, err := database.InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, status := range []string{"paused", "completed", "cancelled", "deleted"} {
		t.Run(status, func(t *testing.T) {
			if status != "deleted" {
				err := db.SaveDownloadRecord(database.DownloadRecord{
					ID: status, IsTorrent: true, Status: status, DownloadedBytes: 500,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, pause := range []bool{false, true} {
				if err := db.SaveTorrentProgress(status, 100, pause); err != nil {
					t.Fatal(err)
				}
			}
			rec, err := db.GetDownloadRecord(status)
			if err != nil {
				t.Fatal(err)
			}
			if status == "deleted" {
				if rec != nil {
					t.Fatal("deleted task recreated")
				}
			} else if rec == nil || rec.Status != status || rec.DownloadedBytes != 500 {
				t.Fatalf("stale progress overwrote task: %+v", rec)
			}
		})
	}
}
