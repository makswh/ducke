package downloader

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gamevault/pkg/downloader/ddl"
)

// executeDDLDownload manages the full download lifecycle for direct file hoster downloads
func (dm *DownloadManager) executeDDLDownload(task *DownloadTask) {
	log.Printf("[Downloader] [%s] Starting DDL file hoster transfer (Host: %s, URIs: %d)...",
		task.GameTitle, task.DDLHost, len(task.URIs))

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

	// 1. Build multi-part and mirror download plan
	grouper := ddl.NewGrouper("")
	plan, err := grouper.BuildPlan(task.URIs, task.DDLHost)
	if err != nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.resetTransferTelemetryLocked()
		if task.MagnetURI != "" {
			task.ErrorMessage = fmt.Sprintf("Не удалось запустить DDL (%v). Доступна альтернативная загрузка через торрент.", err)
		} else {
			task.ErrorMessage = fmt.Sprintf("failed to build download plan: %v", err)
		}
		task.mu.Unlock()
		return
	}

	settings := dm.cfgManager.GetSettings()
	limiter := dm.downloadLimiter
	if limiter == nil {
		limiter = NewSharedRateLimiter(settings.MaxSpeedKBps)
		dm.downloadLimiter = limiter
	}

	task.mu.Lock()
	task.TotalParts = len(plan.Parts)
	task.totalFiles = len(plan.Parts)
	task.DDLHost = plan.SelectedHoster
	task.limiter = limiter
	task.Status = StatusDownloading
	task.mu.Unlock()

	if err := os.MkdirAll(task.LocalPath, 0755); err != nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.resetTransferTelemetryLocked()
		task.ErrorMessage = fmt.Sprintf("failed to create destination folder: %v", err)
		task.mu.Unlock()
		return
	}

	var downloadedParts []string
	task.DownloadedBytes.Store(0)

	// 2. Download all parts in sequence
	for _, part := range plan.Parts {
		select {
		case <-ctx.Done():
			return
		default:
		}

		task.CurrentPart.Store(int32(part.PartIndex))
		task.fileIndex.Store(int32(part.PartIndex))

		// Snapshot cumulative bytes completed from prior parts so mirror retries never double-count
		bytesBeforePart := task.DownloadedBytes.Load()

		// Try mirrors for this part (selected mirror first, then remaining mirrors as failover)
		mirrors := orderPartMirrors(part, task.DDLHost)
		var partErr error
		var partSavedPath string

		for _, mirror := range mirrors {
			select {
			case <-ctx.Done():
				return
			default:
			}

			// Restore baseline byte count before attempting mirror
			task.DownloadedBytes.Store(bytesBeforePart)

			log.Printf("[Downloader] [%s] Resolving Part %d/%d from %s (%s)...",
				task.GameTitle, part.PartIndex, task.TotalParts, mirror.Hoster, mirror.OriginalURL)

			resolved, rErr := grouper.ResolvePartDirectURL(ctx, mirror)
			if rErr != nil {
				log.Printf("[Downloader] WARN: [%s] Failed to resolve %s: %v. Trying next mirror...",
					task.GameTitle, mirror.Hoster, rErr)
				partErr = fmt.Errorf("%s: %w", mirror.Hoster, rErr)
				continue
			}

			safeFilename := ddl.SanitizeFilename(resolved.Filename)
			targetFilePath := filepath.Join(task.LocalPath, safeFilename)

			task.mu.Lock()
			task.currentFile = safeFilename
			if task.TotalParts == 1 && task.TotalBytes <= 0 && resolved.SizeBytes > 0 {
				task.TotalBytes = resolved.SizeBytes
			}
			task.mu.Unlock()
			dm.emitTaskEvent(task)

			dErr := dm.downloadSingleDDLFile(ctx, task, resolved, targetFilePath, bytesBeforePart)
			if dErr != nil {
				if ctx.Err() != nil {
					// User paused or cancelled
					return
				}
				log.Printf("[Downloader] WARN: [%s] Download failed from %s: %v. Trying next mirror...",
					task.GameTitle, mirror.Hoster, dErr)
				partErr = fmt.Errorf("%s: %w", mirror.Hoster, dErr)
				continue
			}

			// Successfully downloaded part!
			partSavedPath = targetFilePath
			partErr = nil
			break
		}

		if partErr != nil {
			task.mu.Lock()
			task.Status = StatusFailed
			task.resetTransferTelemetryLocked()
			if task.MagnetURI != "" {
				task.ErrorMessage = fmt.Sprintf("Часть %d не загружена (%v). Доступна альтернативная загрузка через торрент.", part.PartIndex, partErr)
			} else {
				task.ErrorMessage = fmt.Sprintf("Часть %d не загружена: %v", part.PartIndex, partErr)
			}
			task.mu.Unlock()
			return
		}

		downloadedParts = append(downloadedParts, partSavedPath)
	}

	// 3. Automatic extraction before marking completed so progress is visible on Downloads screen
	if settings.AutoExtractArchives && len(downloadedParts) > 0 {
		if archivePath := selectPrimaryArchive(downloadedParts); archivePath != "" {
			if eErr := dm.runTaskExtraction(ctx, task, archivePath, task.LocalPath); eErr != nil {
				if ctx.Err() != nil {
					return
				}
				task.mu.Lock()
				task.Status = StatusFailed
				task.ErrorMessage = fmt.Sprintf("Ошибка распаковки: %v", eErr)
				task.resetTransferTelemetryLocked()
				task.mu.Unlock()
				log.Printf("[Downloader] ERROR: [%s] Archive extraction failed: %v", task.GameTitle, eErr)
				return
			}
		}
	}

	// 4. All parts downloaded (and extracted if applicable)
	task.mu.Lock()
	task.Status = StatusCompleted
	if task.TotalBytes > 0 {
		task.DownloadedBytes.Store(task.TotalBytes)
	} else {
		task.TotalBytes = task.DownloadedBytes.Load()
	}
	task.resetTransferTelemetryLocked()
	task.currentFile = ""
	task.mu.Unlock()
	log.Printf("[Downloader] [%s] All %d parts successfully downloaded to %s",
		task.GameTitle, task.TotalParts, task.LocalPath)
}

// orderPartMirrors places preferred hoster mirror first, followed by others ordered by rank
func orderPartMirrors(part ddl.PartPlan, preferredHost string) []*ddl.ResolvedItem {
	var ordered []*ddl.ResolvedItem
	var primary *ddl.ResolvedItem

	for _, m := range part.Mirrors {
		if strings.EqualFold(m.Hoster, preferredHost) {
			primary = m
			break
		}
	}

	if primary != nil {
		ordered = append(ordered, primary)
	}

	for _, m := range part.Mirrors {
		if m != primary {
			ordered = append(ordered, m)
		}
	}

	return ordered
}
