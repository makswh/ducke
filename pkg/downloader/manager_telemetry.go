package downloader

import (
	"time"
)

// startMetricsLoop ticks every second to compute smooth speed and stream progress
func (dm *DownloadManager) startMetricsLoop() {
	dm.ticker = time.NewTicker(1 * time.Second)
	go func() {
		for {
			select {
			case <-dm.stopTicker:
				return
			case <-dm.ticker.C:
				dm.calculateSpeedAndEmit()
			}
		}
	}()
}

// calculateSpeedAndEmit snapshots active tasks and invokes external callbacks outside locks
func (dm *DownloadManager) calculateSpeedAndEmit() {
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
		isActive := task.Status == StatusDownloading || task.Status == StatusScanning
		task.mu.RUnlock()

		if isActive {
			var overrideDelta int64 = -1
			if task.IsTorrent && dm.torrentEngine != nil {
				if t, ok := dm.torrentEngine.GetTorrent(task.ID); ok && t != nil {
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
					if task.lastWireBytes == 0 {
						overrideDelta = 0
					} else if wireBytes >= task.lastWireBytes {
						overrideDelta = wireBytes - task.lastWireBytes
					} else {
						// Counter reset (e.g. torrent handle re-attached after pause/restart)
						overrideDelta = wireBytes
					}
					task.lastWireBytes = wireBytes
					task.mu.Unlock()
				}
			} else if task.IsP2P {
				wireBytes := task.p2pWireBytes.Load()
				if wireBytes > 0 {
					task.mu.Lock()
					if task.lastWireBytes == 0 {
						overrideDelta = wireBytes
					} else if wireBytes >= task.lastWireBytes {
						overrideDelta = wireBytes - task.lastWireBytes
					} else {
						overrideDelta = wireBytes
					}
					task.lastWireBytes = wireBytes
					task.mu.Unlock()
				}
			}
			if overrideDelta >= 0 {
				UpdateTaskMetrics(task, now, overrideDelta)
			} else {
				UpdateTaskMetrics(task, now)
			}
			eventsToEmit = append(eventsToEmit, task.ToEvent())
		}
	}

	if dm.onEvent != nil {
		for _, ev := range eventsToEmit {
			dm.onEvent(ev)
		}
	}
}
