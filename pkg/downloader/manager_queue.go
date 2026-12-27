package downloader

import (
	"context"
	"log"
	"path/filepath"
	"time"
)

// beginTaskExecution cancels any previous run on task, increments execGen, and registers a fresh context.
func (dm *DownloadManager) beginTaskExecution(task *DownloadTask, initialStatus DownloadStatus) (context.Context, context.CancelFunc, uint64, bool) {
	task.mu.Lock()
	defer task.mu.Unlock()
	if task.deleted.Load() {
		return nil, nil, 0, false
	}
	if task.cancelFunc != nil {
		task.cancelFunc()
	}
	gen := task.execGen.Add(1)
	ctx, cancel := context.WithCancel(context.Background())
	task.Status = initialStatus
	task.ErrorMessage = ""
	task.cancelCtx = ctx
	task.cancelFunc = cancel
	task.lastWireBytes = 0
	task.lastSampleTime = time.Now()
	return ctx, cancel, gen, true
}

// dispatchTask launches the appropriate executor goroutine for task.
// When called from processQueue (failOnNoServer=false), missing FTP/SFTP server config leaves the task queued.
// When called from ResumeDownload (failOnNoServer=true), missing config transitions the task to StatusFailed.
func (dm *DownloadManager) dispatchTask(task *DownloadTask, failOnNoServer bool) bool {
	if task == nil {
		return false
	}
	if task.IsTorrent {
		task.mu.Lock()
		if task.deleted.Load() {
			task.mu.Unlock()
			return false
		}
		task.Status = StatusScanning
		task.mu.Unlock()
		log.Printf("[Downloader] Queue manager: starting torrent \"%s\"", task.GameTitle)
		go dm.executeTorrentDownload(task)
		return true
	}
	if task.IsDDL {
		task.mu.Lock()
		if task.deleted.Load() {
			task.mu.Unlock()
			return false
		}
		task.Status = StatusScanning
		task.mu.Unlock()
		log.Printf("[Downloader] Queue manager: starting DDL hoster transfer \"%s\"", task.GameTitle)
		go dm.executeDDLDownload(task)
		return true
	}
	if task.IsP2P {
		task.mu.Lock()
		if task.deleted.Load() {
			task.mu.Unlock()
			return false
		}
		task.Status = StatusScanning
		task.mu.Unlock()
		log.Printf("[Downloader] Queue manager: starting P2P download \"%s\"", task.GameTitle)
		go dm.executeP2PDownload(task)
		return true
	}

	settings := dm.cfgManager.GetSettings()
	if settings.ActiveServer == nil {
		if failOnNoServer {
			task.mu.Lock()
			task.Status = StatusFailed
			task.ErrorMessage = "No active FTP/SFTP server configured"
			task.resetTransferTelemetryLocked()
			task.mu.Unlock()
			log.Printf("[Downloader] ERROR: [%s] Cannot start: no active FTP/SFTP server configured", task.GameTitle)
			dm.saveTaskRecord(task, StatusFailed)
			dm.emitTaskEvent(task)
			dm.notifyListChanged()
		}
		return false
	}
	task.mu.Lock()
	if task.deleted.Load() {
		task.mu.Unlock()
		return false
	}
	task.Status = StatusScanning
	task.mu.Unlock()
	log.Printf("[Downloader] Queue manager: starting game \"%s\"", task.GameTitle)
	go dm.executeDownload(task, *settings.ActiveServer)
	return true
}

// processQueue checks for available download slots and dispatches the next queued game
func (dm *DownloadManager) processQueue() {
	dm.tasksMu.Lock()
	defer dm.tasksMu.Unlock()
	if dm.stopTicker != nil {
		select {
		case <-dm.stopTicker:
			return
		default:
		}
	}

	activeCount := 0
	var queuedTask *DownloadTask

	for _, task := range dm.tasks {
		task.mu.RLock()
		status := task.Status
		task.mu.RUnlock()

		if isActiveDownloadStatus(status) {
			activeCount++
		} else if status == StatusQueued && queuedTask == nil {
			queuedTask = task
		}
	}

	if queuedTask != nil && dm.queue != nil && dm.queue.CanStartNext(activeCount) {
		dm.dispatchTask(queuedTask, false)
	}
}

// emitTaskEvent snapshots a single task and dispatches event to UI outside task lock
func (dm *DownloadManager) emitTaskEvent(task *DownloadTask) {
	if dm.onEvent != nil && task != nil {
		dm.onEvent(task.ToEvent())
	}
}

// notifyListChanged notifies frontend that the queue or tasks set has structurally changed
func (dm *DownloadManager) notifyListChanged() {
	if dm.onListChanged != nil {
		dm.onListChanged()
	}
}

// runTaskExtraction executes archive extraction as a visible StatusExtracting stage on the task.
func (dm *DownloadManager) runTaskExtraction(ctx context.Context, task *DownloadTask, archivePath string, destDir string) error {
	if !sleepWithContext(ctx, 250*time.Millisecond) {
		return ctx.Err()
	}

	task.mu.Lock()
	task.Status = StatusExtracting
	task.ErrorMessage = ""
	task.resetTransferTelemetryLocked()
	task.currentFile = filepath.Base(archivePath)
	task.lastSampleTime = time.Now()
	task.mu.Unlock()

	dm.emitTaskEvent(task)
	dm.notifyListChanged()

	var lastEmit time.Time
	err := ExtractArchiveWithProgress(ctx, archivePath, destDir, func(p ExtractProgress) {
		if task.deleted.Load() || ctx.Err() != nil {
			return
		}
		task.mu.Lock()
		if task.Status != StatusExtracting {
			task.mu.Unlock()
			return
		}
		task.extractPercent = p.Percent
		if p.TotalBytes > 0 {
			task.extractTotalBytes = p.TotalBytes
			task.extractBytes.Store(p.BytesExtracted)
		}
		if p.CurrentFile != "" {
			task.currentFile = p.CurrentFile
		}
		if p.TotalFiles > 0 {
			task.totalFiles = p.TotalFiles
			task.fileIndex.Store(int32(p.FileIndex))
		}
		task.mu.Unlock()

		now := time.Now()
		if lastEmit.IsZero() || now.Sub(lastEmit) >= 150*time.Millisecond || p.Percent >= 100 {
			lastEmit = now
			dm.emitTaskEvent(task)
		}
	})
	return err
}
