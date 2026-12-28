package downloader

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gamevault/pkg/config"

	"github.com/anacrolix/torrent"
)

// resolveTorrentDestDir resolves the base parent directory where the torrent's files/folder live.
// Uses filepath.Dir(taskLocalPath) when taskLocalPath is set so custom subfolders chosen by the user
// (even inside settingsDownloadPath) are never overwritten on start or resume.
func resolveTorrentDestDir(taskLocalPath string, settingsDownloadPath string) string {
	fallback := strings.TrimSpace(settingsDownloadPath)
	if fallback == "" {
		fallback = config.GetDefaultDownloadPath()
	}
	fallback = filepath.Clean(fallback)

	cleanTaskPath := strings.TrimSpace(taskLocalPath)
	if cleanTaskPath == "" {
		return fallback
	}

	cleanTaskPath = filepath.Clean(cleanTaskPath)
	parent := filepath.Dir(cleanTaskPath)
	if parent == "" || parent == "." || parent == cleanTaskPath {
		return fallback
	}

	// Guard against parent pointing to an existing regular file
	if fi, err := os.Stat(parent); err == nil && !fi.IsDir() {
		return fallback
	}

	return parent
}

// executeTorrentDownload handles torrent lifecycle, metadata resolution, and piece downloads
func (dm *DownloadManager) executeTorrentDownload(task *DownloadTask) {
	log.Printf("[Downloader] [%s] Initializing BitTorrent download (Magnet: %s)...", task.GameTitle, task.MagnetURI)

	ctx, cancel, gen, ok := dm.beginTaskExecution(task, StatusScanning)
	if !ok {
		return
	}
	defer cancel()

	task.mu.RLock()
	taskLocalPath := task.LocalPath
	taskMagnetURI := task.MagnetURI
	task.mu.RUnlock()

	dm.emitTaskEvent(task)

	defer func() {
		// Prevent superseded or deleted task goroutines from writing zombie DB records or stale events
		if task.deleted.Load() || task.execGen.Load() != gen {
			dm.maybeReloadTorrentEngineIfIdle()
			dm.processQueue()
			return
		}

		task.mu.RLock()
		status := task.Status
		task.mu.RUnlock()

		dm.saveTaskRecord(task, status)
		dm.emitTaskEvent(task)
		dm.notifyListChanged()
		dm.maybeReloadTorrentEngineIfIdle()
		dm.processQueue() // Auto-start next queued game
	}()

	dm.maybeReloadTorrentEngineIfIdle()
	te := dm.getTorrentEngine()
	if te == nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = "BitTorrent engine not initialized"
		task.resetTransferTelemetryLocked()
		task.mu.Unlock()
		return
	}

	settings := dm.cfgManager.GetSettings()
	destDir := resolveTorrentDestDir(taskLocalPath, settings.DownloadPath)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = fmt.Sprintf("Не удалось создать папку загрузки: %v", err)
		task.resetTransferTelemetryLocked()
		task.mu.Unlock()
		return
	}

	t, err := te.AddMagnet(task.ID, taskMagnetURI, destDir)
	if err != nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = fmt.Sprintf("Не удалось добавить торрент: %v", err)
		task.resetTransferTelemetryLocked()
		task.mu.Unlock()
		return
	}

	// 1. Resolve metadata (Scanning phase) with timeout so dead torrents don't wedge the queue forever
	metaTimeout := dm.torrentMetadataTimeout
	if metaTimeout <= 0 {
		metaTimeout = defaultTorrentMetadataTimeout
	}
	metaTimer := time.NewTimer(metaTimeout)
	defer metaTimer.Stop()

	scanTicker := time.NewTicker(2 * time.Second)
	defer scanTicker.Stop()

	if err := dm.waitForTorrentMetadata(ctx, task, t, metaTimer, scanTicker); err != nil {
		if ctx.Err() != nil || task.deleted.Load() || task.execGen.Load() != gen {
			return
		}
		te.DropTorrent(task.ID)
		task.mu.Lock()
		if task.Status != StatusPaused && task.Status != StatusCancelled && !task.deleted.Load() {
			task.Status = StatusFailed
			task.ErrorMessage = err.Error()
			task.resetTransferTelemetryLocked()
		}
		task.mu.Unlock()
		return
	}

	info := t.Info()
	if info == nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = "Метаданные торрента повреждены или пусты"
		task.resetTransferTelemetryLocked()
		task.mu.Unlock()
		return
	}

	cleanTorrentName := TorrentRootName(info.BestName())
	actualTorrentPath := filepath.Join(destDir, cleanTorrentName)
	files := t.Files()

	task.mu.Lock()
	if (task.Status != StatusScanning && task.Status != StatusQueued) || task.deleted.Load() || task.execGen.Load() != gen {
		task.mu.Unlock()
		return
	}
	task.Status = StatusDownloading
	task.LocalPath = actualTorrentPath
	task.ErrorMessage = ""
	task.totalFiles = len(files)
	if t.Length() > 0 {
		task.TotalBytes = t.Length()
	}
	task.mu.Unlock()

	if !task.deleted.Load() && task.execGen.Load() == gen {
		_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusDownloading))
		dm.emitTaskEvent(task)
		dm.notifyListChanged()
	}

	if len(files) > 1 {
		_ = os.MkdirAll(actualTorrentPath, 0755)
	} else if len(files) == 1 {
		_ = os.MkdirAll(filepath.Dir(actualTorrentPath), 0755)
	}

	// 2. Register chunk write error callback to halt and surface disk/permission errors cleanly
	writeErrCh := make(chan error, 1)
	t.SetOnWriteChunkError(func(err error) {
		if err == nil {
			return
		}
		log.Printf("[Downloader] ERROR: [%s] Torrent disk chunk write error: %v", task.GameTitle, err)
		select {
		case writeErrCh <- err:
		default:
		}
	})

	// 3. Permit upload/download and request all pieces
	t.AllowDataUpload()
	t.AllowDataDownload()
	t.DownloadAll()

	// 4. Update UI with bytes already confirmed complete in persistent PieceCompletion store
	if verified := t.BytesCompleted(); verified > 0 {
		task.DownloadedBytes.Store(verified)
		dm.emitTaskEvent(task)
		log.Printf("[Downloader] [%s] Resume state: %s already completed on disk", task.GameTitle, FormatBytes(verified))
	} else {
		log.Printf("[Downloader] [%s] Starting piece downloads (Total: %s, Files: %d)...",
			task.GameTitle, FormatBytes(task.TotalBytes), len(files))
	}

	// 5. Monitor completion & disk errors
	dm.monitorTorrentCompletion(ctx, task, gen, t, actualTorrentPath, writeErrCh)
}

func (dm *DownloadManager) waitForTorrentMetadata(
	ctx context.Context,
	task *DownloadTask,
	t *torrent.Torrent,
	metaTimer *time.Timer,
	scanTicker *time.Ticker,
) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.GotInfo():
			log.Printf("[Downloader] [%s] Torrent metadata resolved: %s (Length: %s)",
				task.GameTitle, t.Name(), FormatBytes(t.Length()))
			return nil
		case <-metaTimer.C:
			return fmt.Errorf("Не удалось получить метаданные торрента (нет активных пиров или сидов)")
		case <-scanTicker.C:
			stats := t.Stats()
			task.mu.Lock()
			task.TorrentSeeds = stats.ConnectedSeeders
			task.TorrentPeers = stats.ActivePeers
			if task.TorrentPeers == 0 && stats.TotalPeers > 0 {
				task.TorrentPeers = stats.TotalPeers
			}
			peers := task.TorrentPeers
			seeds := task.TorrentSeeds
			task.mu.Unlock()
			dm.emitTaskEvent(task)
			log.Printf("[Downloader] [%s] Resolving torrent metadata... (Peers: %d, Seeders: %d)",
				task.GameTitle, peers, seeds)
		}
	}
}

func (dm *DownloadManager) monitorTorrentCompletion(
	ctx context.Context,
	task *DownloadTask,
	gen uint64,
	t *torrent.Torrent,
	actualTorrentPath string,
	writeErrCh <-chan error,
) {
	markCompleted := func() {
		// Release file handles, peer sockets and temporary piece-completion DB upon completion
		if te := dm.getTorrentEngine(); te != nil {
			te.PurgeState(task.ID)
		}
		if task.deleted.Load() || task.execGen.Load() != gen {
			return
		}
		if dm.cfgManager != nil && dm.cfgManager.GetSettings().AutoExtractArchives {
			if archivePath, extractDest := findExtractableArchiveInPath(actualTorrentPath); archivePath != "" {
				if eErr := dm.runTaskExtraction(ctx, task, archivePath, extractDest); eErr != nil {
					if ctx.Err() != nil || task.deleted.Load() || task.execGen.Load() != gen {
						return
					}
					task.mu.Lock()
					if task.Status != StatusPaused && task.Status != StatusCancelled && !task.deleted.Load() {
						task.Status = StatusFailed
						task.ErrorMessage = fmt.Sprintf("Ошибка распаковки: %v", eErr)
						task.resetTransferTelemetryLocked()
					}
					task.mu.Unlock()
					log.Printf("[Downloader] ERROR: [%s] Torrent archive extraction failed: %v", task.GameTitle, eErr)
					return
				}
			}
		}
		if task.deleted.Load() || task.execGen.Load() != gen {
			return
		}
		task.mu.Lock()
		if task.Status == StatusDownloading || task.Status == StatusScanning || task.Status == StatusExtracting {
			task.Status = StatusCompleted
			task.LocalPath = actualTorrentPath
			if task.TotalBytes > 0 {
				task.DownloadedBytes.Store(task.TotalBytes)
			} else if t.Length() > 0 {
				task.TotalBytes = t.Length()
				task.DownloadedBytes.Store(task.TotalBytes)
			}
			task.resetTransferTelemetryLocked()
			log.Printf("[Downloader] [%s] Torrent download completed successfully! Total: %s",
				task.GameTitle, FormatBytes(task.TotalBytes))
		}
		task.mu.Unlock()
	}

	isComplete := func() bool {
		if t.Complete().Bool() {
			return true
		}
		length := t.Length()
		return length > 0 && t.BytesCompleted() >= length
	}

	if isComplete() {
		markCompleted()
		return
	}

	completeFlag := t.Complete()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Printf("[Downloader] [%s] Torrent download context stopped", task.GameTitle)
			return
		case wErr := <-writeErrCh:
			if te := dm.getTorrentEngine(); te != nil {
				te.PauseTorrent(task.ID)
			}
			task.mu.Lock()
			if task.Status != StatusPaused && task.Status != StatusCancelled && !task.deleted.Load() {
				task.Status = StatusFailed
				task.ErrorMessage = fmt.Sprintf("Ошибка записи на диск: %v", wErr)
				task.resetTransferTelemetryLocked()
			}
			task.mu.Unlock()
			return
		case <-completeFlag.On():
			markCompleted()
			return
		case <-ticker.C:
			if isComplete() {
				markCompleted()
				return
			}
		}
	}
}
