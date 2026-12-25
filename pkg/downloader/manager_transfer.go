package downloader

import (
	"context"
	"log"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
)

// executeDownload coordinates single-file or directory download for a task via FTP or SFTP
func (dm *DownloadManager) executeDownload(task *DownloadTask, srvCfg config.ServerConfig) {
	log.Printf("[Downloader] [%s] Initializing transfer via %s (%s:%d)...",
		task.GameTitle, srvCfg.Protocol, srvCfg.Host, srvCfg.Port)

	task.mu.Lock()
	if task.deleted.Load() {
		task.mu.Unlock()
		return
	}
	if task.cancelFunc != nil {
		task.cancelFunc()
	}
	gen := task.execGen.Add(1)
	task.Status = StatusScanning
	task.ErrorMessage = ""
	ctx, cancel := context.WithCancel(context.Background())
	task.cancelCtx = ctx
	task.cancelFunc = cancel
	task.mu.Unlock()

	dm.emitTaskEvent(task)

	defer func() {
		if task.deleted.Load() || task.execGen.Load() != gen {
			dm.processQueue()
			return
		}

		task.mu.RLock()
		status := task.Status
		errMsg := task.ErrorMessage
		task.mu.RUnlock()

		_ = dm.db.SaveDownloadRecord(database.DownloadRecord{
			ID:              task.ID,
			GameID:          task.GameID,
			GameTitle:       task.GameTitle,
			RemotePath:      task.RemotePath,
			LocalPath:       task.LocalPath,
			TotalBytes:      task.TotalBytes,
			DownloadedBytes: task.DownloadedBytes.Load(),
			Status:          string(status),
			ErrorMessage:    errMsg,
		})

		dm.emitTaskEvent(task)
		dm.notifyListChanged()
		dm.processQueue() // Auto-start next queued game
	}()

	settings := dm.cfgManager.GetSettings()
	limiter := dm.downloadLimiter
	if limiter == nil {
		limiter = NewSharedRateLimiter(settings.MaxSpeedKBps)
		dm.downloadLimiter = limiter
	}

	task.mu.Lock()
	task.limiter = limiter
	task.mu.Unlock()

	var err error
	if task.IsDirectory {
		err = downloadDirectory(ctx, task, srvCfg, settings.MaxConcurrentFiles, limiter)
	} else {
		err = downloadSingleFile(ctx, task, srvCfg, settings.MaxConcurrentFiles, limiter)
	}

	task.mu.Lock()
	defer task.mu.Unlock()

	if err != nil {
		if task.Status != StatusPaused && task.Status != StatusCancelled {
			task.Status = StatusFailed
			task.ErrorMessage = err.Error()
			log.Printf("[Downloader] ERROR: [%s] Download failed: %v", task.GameTitle, err)
		} else {
			log.Printf("[Downloader] [%s] Download stopped with status: %s", task.GameTitle, task.Status)
		}
		return
	}

	if task.Status == StatusDownloading || task.Status == StatusScanning {
		task.Status = StatusCompleted
		task.DownloadedBytes.Store(task.TotalBytes)
		task.speedBytesPerSec.Store(0)
		task.smoothedSpeed = 0
		task.currentFile = ""
		log.Printf("[Downloader] [%s] Download completed successfully! Total downloaded: %s", task.GameTitle, FormatBytes(task.TotalBytes))
	}
}
