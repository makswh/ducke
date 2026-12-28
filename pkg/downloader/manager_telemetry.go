package downloader

import (
	"log"
	"time"
)

const (
	torrentProgressInterval = 5 * time.Second
	torrentDiagInterval     = 15 * time.Second
)

func (dm *DownloadManager) saveTorrentProgress(id string, downloaded int64, pause bool) {
	if dm.db == nil {
		return
	}
	if err := dm.db.SaveTorrentProgress(id, downloaded, pause); err != nil {
		log.Printf("[Downloader] Failed to save torrent progress for %s: %v", id, err)
	}
}

func computeWireDelta(prev, current int64, zeroOnFirst bool) int64 {
	if prev == 0 {
		if zeroOnFirst {
			return 0
		}
		return current
	}
	if current >= prev {
		return current - prev
	}
	// Counter reset (e.g. handle re-attached after pause/restart)
	return current
}

// startMetricsLoop ticks every second to compute smooth speed and stream progress
func (dm *DownloadManager) startMetricsLoop() {
	dm.ticker = time.NewTicker(1 * time.Second)
	go func() {
		nextSave := time.Now().Add(torrentProgressInterval)
		nextDiag := time.Now().Add(torrentDiagInterval)
		for {
			select {
			case <-dm.stopTicker:
				return
			case now := <-dm.ticker.C:
				save := !now.Before(nextSave)
				if save {
					nextSave = now.Add(torrentProgressInterval)
				}
				logDiag := !now.Before(nextDiag)
				if logDiag {
					nextDiag = now.Add(torrentDiagInterval)
				}
				dm.collectMetrics(save, logDiag)
			}
		}
	}()
}

// calculateSpeedAndEmit snapshots active tasks and invokes external callbacks outside locks
func (dm *DownloadManager) calculateSpeedAndEmit() {
	dm.collectMetrics(false, false)
}

func (dm *DownloadManager) collectMetrics(save, logDiag bool) {
	dm.tasksMu.RLock()
	taskList := make([]*DownloadTask, 0, len(dm.tasks))
	for _, task := range dm.tasks {
		taskList = append(taskList, task)
	}
	dm.tasksMu.RUnlock()

	now := time.Now()
	var eventsToEmit []DownloadProgressEvent

	for _, task := range taskList {
		task.mu.RLock()
		isActive := isActiveDownloadStatus(task.Status)
		status := task.Status
		task.mu.RUnlock()

		if isActive {
			var overrideDelta int64 = -1
			if status == StatusExtracting {
				extBytes := task.extractBytes.Load()
				if extBytes > 0 {
					task.mu.Lock()
					overrideDelta = computeWireDelta(task.lastWireBytes, extBytes, false)
					task.lastWireBytes = extBytes
					task.mu.Unlock()
				}
			} else if task.IsTorrent {
				if te := dm.getTorrentEngine(); te != nil {
					if t, ok := te.GetTorrent(task.ID); ok && t != nil {
						stats := t.Stats()
						task.mu.Lock()
						task.TorrentSeeds = stats.ConnectedSeeders
						task.TorrentPeers = stats.ActivePeers
						if task.TorrentPeers == 0 && stats.TotalPeers > 0 {
							task.TorrentPeers = stats.TotalPeers
						}
						if task.Status == StatusDownloading {
							bytes := t.BytesCompleted()
							task.DownloadedBytes.Store(bytes)
							if t.Length() > 0 && task.TotalBytes != t.Length() {
								task.TotalBytes = t.Length()
							}
						}

						// Use continuous wire read metrics for silky smooth, stable speed measurement
						wireBytes := stats.BytesReadUsefulData.Int64()
						if wireBytes == 0 {
							wireBytes = stats.BytesReadData.Int64()
						}
						overrideDelta = computeWireDelta(task.lastWireBytes, wireBytes, true)
						task.lastWireBytes = wireBytes
						task.mu.Unlock()
					}
				}
			} else if task.IsP2P {
				wireBytes := task.p2pWireBytes.Load()
				if wireBytes > 0 {
					task.mu.Lock()
					overrideDelta = computeWireDelta(task.lastWireBytes, wireBytes, false)
					task.lastWireBytes = wireBytes
					task.mu.Unlock()
				}
			}
			if overrideDelta >= 0 {
				UpdateTaskMetrics(task, now, overrideDelta)
			} else {
				UpdateTaskMetrics(task, now)
			}
			event := task.ToEvent()
			if save && task.IsTorrent && event.Status == StatusDownloading && !task.deleted.Load() {
				dm.saveTorrentProgress(task.ID, event.DownloadedBytes, false)
			}
			if logDiag && task.IsTorrent && event.Status == StatusDownloading && !task.deleted.Load() {
				if te := dm.getTorrentEngine(); te != nil {
					if d, ok := te.CollectTorrentDiagnostics(task.ID); ok {
						log.Printf("[Downloader] [Diag] [%s] speed=%s progress=%.1f%% peers=%d (tcp=%d utp=%d transferring=%d seeds=%d halfOpen=%d) wastedChunks=%d openHandles=%d uTP=%v",
							event.GameTitle, FormatSpeed(event.SpeedBytesPerSec), event.ProgressPercent,
							d.ActivePeers, d.TCPPeers, d.UTPPeers, d.ActiveTransferPeers,
							d.ConnectedSeeders, d.HalfOpenPeers, d.WastedChunks, d.OpenHandles, d.UTPEnabled)
					}
				}
			}
			eventsToEmit = append(eventsToEmit, event)
		}
	}

	if dm.onEvent != nil {
		for _, ev := range eventsToEmit {
			dm.onEvent(ev)
		}
	}
}
