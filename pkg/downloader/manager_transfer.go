package downloader

import (
	"fmt"
	"log"
	"path/filepath"

	"gamevault/pkg/config"
)

// executeDownload coordinates single-file or directory download for a task via FTP or SFTP
func (dm *DownloadManager) executeDownload(task *DownloadTask, srvCfg config.ServerConfig) {
	log.Printf("[Downloader] [%s] Initializing transfer via %s (%s:%d)...",
		task.GameTitle, srvCfg.Protocol, srvCfg.Host, srvCfg.Port)

	ctx, cancel, gen, ok := dm.beginTaskExecution(task, StatusScanning)
	if !ok {
		return
	}
	defer cancel()

	dm.emitTaskEvent(task)

	defer func() {
		if task.deleted.Load() || task.execGen.Load() != gen {
			dm.processQueue()
			return
		}

		task.mu.RLock()
		status := task.Status
		task.mu.RUnlock()

		dm.saveTaskRecord(task, status)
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

	if err != nil {
		task.mu.Lock()
		if task.Status != StatusPaused && task.Status != StatusCancelled {
			task.Status = StatusFailed
			task.ErrorMessage = err.Error()
			task.resetTransferTelemetryLocked()
			log.Printf("[Downloader] ERROR: [%s] Download failed: %v", task.GameTitle, err)
		} else {
			log.Printf("[Downloader] [%s] Download stopped with status: %s", task.GameTitle, task.Status)
		}
		task.mu.Unlock()
		return
	}

	if settings.AutoExtractArchives && !task.IsDirectory && isSupportedArchive(task.LocalPath) {
		destDir := filepath.Dir(task.LocalPath)
		if eErr := dm.runTaskExtraction(ctx, task, task.LocalPath, destDir); eErr != nil {
			if ctx.Err() != nil {
				return
			}
			task.mu.Lock()
			if task.Status != StatusPaused && task.Status != StatusCancelled {
				task.Status = StatusFailed
				task.ErrorMessage = fmt.Sprintf("Ошибка распаковки: %v", eErr)
				task.resetTransferTelemetryLocked()
			}
			task.mu.Unlock()
			log.Printf("[Downloader] ERROR: [%s] Archive extraction failed: %v", task.GameTitle, eErr)
			return
		}
	}

	task.mu.Lock()
	if task.Status == StatusDownloading || task.Status == StatusScanning || task.Status == StatusExtracting {
		task.Status = StatusCompleted
		task.DownloadedBytes.Store(task.TotalBytes)
		task.resetTransferTelemetryLocked()
		task.currentFile = ""
		log.Printf("[Downloader] [%s] Download completed successfully! Total downloaded: %s", task.GameTitle, FormatBytes(task.TotalBytes))
	}
	task.mu.Unlock()
}
