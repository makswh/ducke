package downloader

import (
	"log"
)

// processQueue checks for available download slots and dispatches the next queued game
func (dm *DownloadManager) processQueue() {
	dm.tasksMu.Lock()
	defer dm.tasksMu.Unlock()
	select {
	case <-dm.stopTicker:
		return
	default:
	}

	activeCount := 0
	var queuedTask *DownloadTask

	for _, task := range dm.tasks {
		task.mu.RLock()
		status := task.Status
		task.mu.RUnlock()

		if status == StatusDownloading || status == StatusScanning {
			activeCount++
		} else if status == StatusQueued && queuedTask == nil {
			queuedTask = task
		}
	}

	if queuedTask != nil && dm.queue.CanStartNext(activeCount) {
		if queuedTask.IsTorrent {
			log.Printf("[Downloader] Queue manager: starting next torrent \"%s\"", queuedTask.GameTitle)
			go dm.executeTorrentDownload(queuedTask)
		} else if queuedTask.IsDDL {
			log.Printf("[Downloader] Queue manager: starting next DDL hoster transfer \"%s\"", queuedTask.GameTitle)
			go dm.executeDDLDownload(queuedTask)
		} else if queuedTask.IsP2P {
			log.Printf("[Downloader] Queue manager: starting next P2P download \"%s\"", queuedTask.GameTitle)
			go dm.executeP2PDownload(queuedTask)
		} else {
			settings := dm.cfgManager.GetSettings()
			if settings.ActiveServer != nil {
				log.Printf("[Downloader] Queue manager: starting next game \"%s\"", queuedTask.GameTitle)
				go dm.executeDownload(queuedTask, *settings.ActiveServer)
			}
		}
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
