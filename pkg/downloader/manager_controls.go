package downloader

import (
	"context"
	"fmt"
	"log"

	"gamevault/pkg/geoip"
)

// PauseDownload pauses an active download
func (dm *DownloadManager) PauseDownload(downloadID string) error {
	dm.tasksMu.RLock()
	task, exists := dm.tasks[downloadID]
	dm.tasksMu.RUnlock()

	if !exists {
		return fmt.Errorf("download task not found")
	}

	var isTorrent bool
	var dlBytes, totalBytes int64
	var gameTitle string

	task.mu.Lock()
	if task.Status == StatusDownloading || task.Status == StatusScanning || task.Status == StatusQueued {
		task.Status = StatusPaused
		task.resetTransferTelemetryLocked()
		if task.cancelFunc != nil {
			task.cancelFunc()
		}
		isTorrent = task.IsTorrent
	}
	dlBytes = task.DownloadedBytes.Load()
	totalBytes = task.TotalBytes
	gameTitle = task.GameTitle
	task.mu.Unlock()

	if isTorrent && dm.torrentEngine != nil {
		dm.torrentEngine.PauseTorrent(downloadID)
	}

	log.Printf("[Downloader] [%s] Download paused (Progress: %s / %s)",
		gameTitle, FormatBytes(dlBytes), FormatBytes(totalBytes))

	_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusPaused))

	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()
	return nil
}

// ResumeDownload resumes a paused, failed, or enqueued download, making it the active download (Steam-style switch)
func (dm *DownloadManager) ResumeDownload(downloadID string) error {
	dm.tasksMu.Lock()
	task, exists := dm.tasks[downloadID]

	if !exists {
		// Restore from database history
		history, _ := dm.db.GetAllDownloads()
		for _, rec := range history {
			if rec.ID == downloadID {
				task = dm.restoreTaskFromRecord(rec, StatusQueued)
				dm.tasks[downloadID] = task
				exists = true
				break
			}
		}
	} else {
		// Refresh IsDirectory and URIs if missing
		if g, err := dm.db.GetGameByID(task.GameID); err == nil && g != nil {
			task.mu.Lock()
			task.IsDirectory = g.IsDirectory
			if len(task.URIs) == 0 && len(g.URIs) > 0 {
				task.URIs = g.URIs
			}
			task.mu.Unlock()
		}
	}

	if !exists || task == nil {
		dm.tasksMu.Unlock()
		return fmt.Errorf("download task not found")
	}

	// 1. If this task is already active (downloading or scanning), nothing to do.
	task.mu.RLock()
	alreadyActive := (task.Status == StatusDownloading || task.Status == StatusScanning)
	task.mu.RUnlock()
	if alreadyActive {
		dm.tasksMu.Unlock()
		return nil
	}

	log.Printf("[Downloader] [%s] Download resume requested (Current: %s / %s)",
		task.GameTitle, FormatBytes(task.DownloadedBytes.Load()), FormatBytes(task.TotalBytes))

	// 2. Pause any other currently downloading/scanning tasks so this one takes over the active slot
	otherTasksToPause := make([]*DownloadTask, 0)
	for id, other := range dm.tasks {
		if id != downloadID {
			other.mu.RLock()
			if other.Status == StatusDownloading || other.Status == StatusScanning {
				otherTasksToPause = append(otherTasksToPause, other)
			}
			other.mu.RUnlock()
		}
	}
	dm.tasksMu.Unlock()

	for _, other := range otherTasksToPause {
		var otherIsTorrent bool
		other.mu.Lock()
		if other.Status == StatusDownloading || other.Status == StatusScanning {
			other.Status = StatusPaused
			other.resetTransferTelemetryLocked()
			if other.cancelFunc != nil {
				other.cancelFunc()
			}
			otherIsTorrent = other.IsTorrent
		}
		other.mu.Unlock()

		if otherIsTorrent && dm.torrentEngine != nil {
			dm.torrentEngine.PauseTorrent(other.ID)
		}

		log.Printf("[Downloader] [%s] Paused to prioritize active download", other.GameTitle)

		_ = dm.db.SaveDownloadRecord(other.ToRecord(StatusPaused))
		dm.emitTaskEvent(other)
	}

	// 3. Mark the requested task as queued and immediately execute it
	task.mu.Lock()
	hadError := task.ErrorMessage != "" || task.Status == StatusFailed
	task.Status = StatusQueued
	task.ErrorMessage = ""
	task.resetTransferTelemetryLocked()
	task.mu.Unlock()

	dm.emitTaskEvent(task)
	dm.notifyListChanged()

	if task.IsTorrent {
		if dm.torrentEngine != nil {
			if hadError {
				dm.torrentEngine.DropTorrent(task.ID)
			} else {
				dm.torrentEngine.ResumeTorrent(task.ID)
			}
		}
		go dm.executeTorrentDownload(task)
	} else if task.IsDDL {
		go dm.executeDDLDownload(task)
	} else if task.IsP2P {
		go dm.executeP2PDownload(task)
	} else {
		settings := dm.cfgManager.GetSettings()
		if settings.ActiveServer != nil {
			go dm.executeDownload(task, *settings.ActiveServer)
		} else {
			task.mu.Lock()
			task.Status = StatusFailed
			task.ErrorMessage = "No active FTP/SFTP server configured"
			task.mu.Unlock()
			log.Printf("[Downloader] ERROR: [%s] Cannot resume: no active FTP/SFTP server configured", task.GameTitle)
			dm.emitTaskEvent(task)
			dm.notifyListChanged()
		}
	}

	return nil
}

// CancelDownload cancels an active or queued download
func (dm *DownloadManager) CancelDownload(downloadID string) error {
	dm.tasksMu.RLock()
	task, exists := dm.tasks[downloadID]
	dm.tasksMu.RUnlock()

	if !exists {
		return fmt.Errorf("download task not found")
	}

	var isTorrent bool
	var gameTitle string

	task.mu.Lock()
	task.Status = StatusCancelled
	task.resetTransferTelemetryLocked()
	if task.cancelFunc != nil {
		task.cancelFunc()
	}
	isTorrent = task.IsTorrent
	gameTitle = task.GameTitle
	task.mu.Unlock()

	if isTorrent && dm.torrentEngine != nil {
		dm.torrentEngine.PurgeState(downloadID)
	}

	log.Printf("[Downloader] [%s] Download cancelled by user", gameTitle)

	_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusCancelled))

	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()
	return nil
}

// PauseAll pauses all active and queued downloads
func (dm *DownloadManager) PauseAll() {
	dm.tasksMu.RLock()
	var ids []string
	for id, task := range dm.tasks {
		task.mu.RLock()
		if task.Status == StatusDownloading || task.Status == StatusScanning || task.Status == StatusQueued {
			ids = append(ids, id)
		}
		task.mu.RUnlock()
	}
	dm.tasksMu.RUnlock()

	if len(ids) > 0 {
		log.Printf("[Downloader] Pausing all active downloads (%d tasks)", len(ids))
	}
	for _, id := range ids {
		_ = dm.PauseDownload(id)
	}
	dm.notifyListChanged()
}

// ResumeAll marks all paused or failed downloads as queued and triggers queue processing
func (dm *DownloadManager) ResumeAll() {
	dm.tasksMu.Lock()
	var tasksToEmit []*DownloadTask
	for _, task := range dm.tasks {
		task.mu.Lock()
		if task.Status == StatusPaused || task.Status == StatusFailed {
			task.Status = StatusQueued
			task.ErrorMessage = ""
			tasksToEmit = append(tasksToEmit, task)
		}
		task.mu.Unlock()
	}
	dm.tasksMu.Unlock()

	for _, task := range tasksToEmit {
		dm.emitTaskEvent(task)
	}

	if len(tasksToEmit) > 0 {
		log.Printf("[Downloader] Resuming %d downloads", len(tasksToEmit))
	}
	dm.notifyListChanged()
	dm.processQueue()
}

// CancelAll cancels all queued and active downloads
func (dm *DownloadManager) CancelAll() {
	dm.tasksMu.RLock()
	var ids []string
	for id, task := range dm.tasks {
		task.mu.RLock()
		if task.Status == StatusDownloading || task.Status == StatusScanning || task.Status == StatusQueued || task.Status == StatusPaused {
			ids = append(ids, id)
		}
		task.mu.RUnlock()
	}
	dm.tasksMu.RUnlock()

	if len(ids) > 0 {
		log.Printf("[Downloader] Cancelling all downloads (%d tasks)", len(ids))
	}
	for _, id := range ids {
		_ = dm.CancelDownload(id)
	}
	dm.notifyListChanged()
}

// DownloadLimiter returns the shared global download RateLimiter.
func (dm *DownloadManager) DownloadLimiter() *RateLimiter {
	if dm == nil {
		return nil
	}
	return dm.downloadLimiter
}

// UploadLimiter returns the shared global upload RateLimiter (Torrents + Community P2P).
func (dm *DownloadManager) UploadLimiter() *RateLimiter {
	if dm == nil {
		return nil
	}
	return dm.uploadLimiter
}

// UpdateSpeedLimit updates the shared global download rate limiter dynamically across all active tasks.
func (dm *DownloadManager) UpdateSpeedLimit(kbps int) {
	if kbps <= 0 {
		log.Printf("[Downloader] Global download speed limit updated: unlimited")
	} else {
		log.Printf("[Downloader] Global download speed limit updated: %s", FormatSpeed(int64(kbps)*1024))
	}
	if dm.downloadLimiter != nil {
		dm.downloadLimiter.SetLimit(kbps)
	} else if dm.torrentEngine != nil {
		dm.torrentEngine.SetSpeedLimit(kbps)
	}
}

// UpdateUploadSpeedLimit updates the shared global upload rate limiter dynamically (Torrents + P2P).
func (dm *DownloadManager) UpdateUploadSpeedLimit(kbps int) {
	if kbps <= 0 {
		log.Printf("[Downloader] Global upload speed limit updated: unlimited")
	} else {
		log.Printf("[Downloader] Global upload speed limit updated: %s", FormatSpeed(int64(kbps)*1024))
	}
	if dm.uploadLimiter != nil {
		dm.uploadLimiter.SetLimit(kbps)
	} else if dm.torrentEngine != nil {
		dm.torrentEngine.SetUploadSpeedLimit(kbps)
	}
}

// ApplyCountryPolicy enforces the active CountryFilter across existing torrent peer connections.
func (dm *DownloadManager) ApplyCountryPolicy() int {
	if dm == nil || dm.torrentEngine == nil {
		return 0
	}
	return dm.torrentEngine.EnforceCountryFilterOnActivePeers()
}

// UpdateTorrentCountries updates the allowed country whitelist for torrent peers and
// immediately disconnects any existing peers that do not match the whitelist.
func (dm *DownloadManager) UpdateTorrentCountries(codes []string) {
	if dm.torrentEngine != nil {
		dm.torrentEngine.ApplyCountryFilter(codes)
	} else if dm.countryFilter != nil {
		dm.countryFilter.SetAllowedCountries(codes)
	}
}

// GetGeoIPStatus returns current GeoIP database statistics and filter status.
func (dm *DownloadManager) GetGeoIPStatus() geoip.StatusInfo {
	if dm.countryFilter == nil {
		return geoip.StatusInfo{AllowedCountries: []string{}}
	}
	return dm.countryFilter.Status()
}

// GetAvailableCountries returns all countries supported by the active GeoIP database.
func (dm *DownloadManager) GetAvailableCountries() []geoip.CountryInfo {
	return dm.countryFilter.AvailableCountries()
}

// UpdateGeoIPDatabase downloads the latest GeoIP database, persists it to disk,
// atomically swaps it into the live CountryFilter, and enforces it on active peers.
func (dm *DownloadManager) UpdateGeoIPDatabase(ctx context.Context) (geoip.StatusInfo, error) {
	if dm.cfgManager == nil {
		return dm.GetGeoIPStatus(), fmt.Errorf("config manager unavailable")
	}
	newDB, err := geoip.UpdateDatabaseOnDisk(ctx, dm.cfgManager.AppDir())
	if err != nil {
		return dm.GetGeoIPStatus(), err
	}
	if dm.countryFilter != nil {
		dm.countryFilter.SetDatabase(newDB, true)
	}
	if dm.torrentEngine != nil {
		closed := dm.torrentEngine.EnforceCountryFilterOnActivePeers()
		if closed > 0 {
			log.Printf("[Torrent] [GeoIP] Disconnected %d peer(s) after GeoIP database update", closed)
		}
	}
	v4, v6, cc, _, _ := newDB.Stats()
	log.Printf("[GeoIP] Database updated successfully (IPv4 ranges: %d, IPv6 ranges: %d, Countries: %d)", v4, v6, cc)
	return dm.GetGeoIPStatus(), nil
}
