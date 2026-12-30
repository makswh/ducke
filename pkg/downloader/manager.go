package downloader

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/geoip"
)

const defaultTorrentMetadataTimeout = 4 * time.Minute

// DownloadManager coordinates tasks, concurrency, rate limiting, and progress telemetry
type DownloadManager struct {
	db                     *database.Database
	cfgManager             *config.ConfigManager
	tasks                  map[string]*DownloadTask
	tasksMu                sync.RWMutex
	queue                  *QueueController
	onEvent                func(event DownloadProgressEvent)
	onListChanged          func()
	engineMu               sync.RWMutex
	torrentEngine          *TorrentEngine
	pendingUTPReload       atomic.Bool
	p2pEngine              P2PTransferEngine
	countryFilter          *geoip.CountryFilter
	downloadLimiter        *RateLimiter
	uploadLimiter          *RateLimiter
	scraper                *TrackerScraper
	ticker                 *time.Ticker
	stopTicker             chan struct{}
	shutdownOnce           sync.Once
	torrentMetadataTimeout time.Duration
}

// NewDownloadManager creates a manager, restores incomplete tasks from SQLite, and starts telemetry
func NewDownloadManager(
	db *database.Database,
	cfgManager *config.ConfigManager,
	onEvent func(event DownloadProgressEvent),
	onListChanged ...func(),
) *DownloadManager {
	settings := cfgManager.GetSettings()
	geoDB, isCustomGeo, geoErr := geoip.LoadDatabase(cfgManager.AppDir())
	if geoErr != nil {
		log.Printf("[GeoIP] Warning: failed to load GeoIP database: %v", geoErr)
	} else {
		v4, v6, cc, _, _ := geoDB.Stats()
		log.Printf("[GeoIP] Database loaded (IPv4 ranges: %d, IPv6 ranges: %d, Countries: %d, Custom: %v)",
			v4, v6, cc, isCustomGeo)
	}
	countryFilter := geoip.NewCountryFilter(geoDB, settings.TorrentAllowedCountries, isCustomGeo)
	countryFilter.SetPolicy(settings.TorrentAllowedCountries, settings.CountryAllowLAN, settings.CountryStrictMode)
	return NewDownloadManagerWithFilter(db, cfgManager, countryFilter, onEvent, onListChanged...)
}

// NewDownloadManagerWithFilter creates a DownloadManager sharing an app-level CountryFilter.
func NewDownloadManagerWithFilter(
	db *database.Database,
	cfgManager *config.ConfigManager,
	countryFilter *geoip.CountryFilter,
	onEvent func(event DownloadProgressEvent),
	onListChanged ...func(),
) *DownloadManager {
	settings := cfgManager.GetSettings()
	if countryFilter == nil {
		countryFilter = geoip.NewCountryFilter(nil, settings.TorrentAllowedCountries, false)
		countryFilter.SetPolicy(settings.TorrentAllowedCountries, settings.CountryAllowLAN, settings.CountryStrictMode)
	}

	downloadLimiter := NewSharedRateLimiter(settings.MaxSpeedKBps)
	uploadLimiter := NewSharedRateLimiter(settings.MaxUploadSpeedKBps)

	te, err := NewTorrentEngineWithOptions(settings.DownloadPath, downloadLimiter, uploadLimiter, countryFilter, TorrentEngineOptions{
		EnableUTP:    settings.EnableTorrentUTP,
		MaxOpenFiles: defaultTorrentMaxOpenFiles,
	})
	if err != nil {
		log.Printf("[Downloader] Warning: failed to init torrent engine: %v", err)
	}

	var listChangedCb func()
	if len(onListChanged) > 0 {
		listChangedCb = onListChanged[0]
	}

	dm := &DownloadManager{
		db:                     db,
		cfgManager:             cfgManager,
		tasks:                  make(map[string]*DownloadTask),
		queue:                  NewQueueController(1), // Default: 1 active game downloading at a time (Steam-style)
		onEvent:                onEvent,
		onListChanged:          listChangedCb,
		torrentEngine:          te,
		countryFilter:          countryFilter,
		downloadLimiter:        downloadLimiter,
		uploadLimiter:          uploadLimiter,
		scraper:                NewTrackerScraper(),
		stopTicker:             make(chan struct{}),
		torrentMetadataTimeout: defaultTorrentMetadataTimeout,
	}

	// Restore incomplete tasks from database on launch
	restoredCount := 0
	restoredTorrentIDs := make(map[string]bool)
	if history, err := db.GetAllDownloads(); err == nil {
		for _, rec := range history {
			if rec.Status != string(StatusCompleted) && rec.Status != string(StatusCancelled) {
				task := dm.restoreTaskFromRecord(rec, StatusPaused)
				dm.tasks[rec.ID] = task
				if rec.IsTorrent {
					restoredTorrentIDs[rec.ID] = true
				}
				restoredCount++

				// Ensure database record is updated to paused so DB state matches in-memory state
				if rec.Status != string(StatusPaused) {
					rec.Status = string(StatusPaused)
					_ = db.SaveDownloadRecord(rec)
				}
			}
		}
		if te != nil {
			te.CleanupOrphanStates(restoredTorrentIDs)
		}
	} else {
		log.Printf("[Downloader] Cannot restore downloads, preserving torrent state: %v", err)
	}

	if restoredCount > 0 {
		log.Printf("[Downloader] Initialized. Restored %d pending task(s) from database", restoredCount)
	} else {
		log.Printf("[Downloader] Initialized. Queue is empty")
	}

	dm.startMetricsLoop()
	return dm
}

func isP2PChatFileTask(id, remotePath string) bool {
	return strings.HasPrefix(remotePath, "p2pfile://") || strings.HasPrefix(id, "p2pfile-")
}

// restoreTaskFromRecord reconstructs a DownloadTask from a persistent database record
func (dm *DownloadManager) restoreTaskFromRecord(rec database.DownloadRecord, status DownloadStatus) *DownloadTask {
	bg := ""
	isDir := rec.IsDirectory
	var gameEntity *database.GameEntity
	if dm.db != nil {
		if g, err := dm.db.GetGameByID(rec.GameID); err == nil && g != nil {
			gameEntity = g
			bg = g.BackgroundImage
			if bg == "" {
				bg = g.HeaderImage
			}
			if bg == "" {
				bg = g.CapsuleImage
			}
			if !rec.IsP2P {
				isDir = g.IsDirectory
			}
		}
	}
	if rec.IsP2P {
		isDir = !isP2PChatFileTask(rec.ID, rec.RemotePath)
	}
	task := &DownloadTask{
		ID:             rec.ID,
		GameID:         rec.GameID,
		GameTitle:      rec.GameTitle,
		CoverImage:     bg,
		RemotePath:     rec.RemotePath,
		LocalPath:      rec.LocalPath,
		IsDirectory:    isDir,
		TotalBytes:     rec.TotalBytes,
		Status:         status,
		IsTorrent:      rec.IsTorrent,
		MagnetURI:      rec.MagnetURI,
		IsDDL:                 rec.IsDDL,
		DDLHost:               rec.DDLHost,
		TotalParts:            rec.TotalParts,
		IsP2P:                 rec.IsP2P,
		CommunityRoomID:       rec.CommunityRoomID,
		CommunityShareID:      rec.CommunityShareID,
		CommunityManifestHash: rec.CommunityManifestHash,
		ContentCategory:       rec.ContentCategory,
		lastSampleTime:        time.Now(),
	}
	task.CurrentPart.Store(int32(rec.CurrentPart))
	if rec.SelectedFilesJSON != "" {
		var sel []string
		if json.Unmarshal([]byte(rec.SelectedFilesJSON), &sel) == nil && len(sel) > 0 {
			task.SelectedFiles = cleanSelectedFiles(sel)
		}
	}
	if gameEntity != nil && len(gameEntity.URIs) > 0 {
		task.URIs = gameEntity.URIs
	}
	task.DownloadedBytes.Store(rec.DownloadedBytes)
	return task
}

// ToRecord converts a DownloadTask snapshot into a persistent database.DownloadRecord
func (t *DownloadTask) ToRecord(status DownloadStatus) database.DownloadRecord {
	t.mu.RLock()
	defer t.mu.RUnlock()
	dlBytes := t.DownloadedBytes.Load()
	if status == StatusCompleted && t.TotalBytes > 0 && dlBytes < t.TotalBytes {
		dlBytes = t.TotalBytes
	}
	var selJSON string
	if len(t.SelectedFiles) > 0 {
		if b, err := json.Marshal(t.SelectedFiles); err == nil {
			selJSON = string(b)
		}
	}
	return database.DownloadRecord{
		ID:                    t.ID,
		GameID:                t.GameID,
		GameTitle:             t.GameTitle,
		RemotePath:            t.RemotePath,
		LocalPath:             t.LocalPath,
		TotalBytes:            t.TotalBytes,
		DownloadedBytes:       dlBytes,
		Status:                string(status),
		ErrorMessage:          t.ErrorMessage,
		IsTorrent:             t.IsTorrent,
		MagnetURI:             t.MagnetURI,
		IsDDL:                 t.IsDDL,
		DDLHost:               t.DDLHost,
		CurrentPart:           int(t.CurrentPart.Load()),
		TotalParts:            t.TotalParts,
		IsP2P:                 t.IsP2P,
		IsDirectory:           t.IsDirectory,
		CommunityRoomID:       t.CommunityRoomID,
		CommunityShareID:      t.CommunityShareID,
		CommunityManifestHash: t.CommunityManifestHash,
		ContentCategory:       t.ContentCategory,
		SelectedFilesJSON:     selJSON,
	}
}

func (dm *DownloadManager) saveTaskRecord(task *DownloadTask, status DownloadStatus) {
	if dm.db == nil || task == nil {
		return
	}
	_ = dm.db.SaveDownloadRecord(task.ToRecord(status))
}

// GetTasks returns point-in-time snapshots of all tasks for UI queries
func (dm *DownloadManager) GetTasks() []DownloadProgressEvent {
	dm.tasksMu.RLock()
	defer dm.tasksMu.RUnlock()

	events := make([]DownloadProgressEvent, 0, len(dm.tasks))
	for _, task := range dm.tasks {
		events = append(events, task.ToEvent())
	}
	return events
}

// ClearCompleted removes completed and cancelled tasks from memory and database
func (dm *DownloadManager) ClearCompleted() error {
	dm.tasksMu.Lock()
	count := 0
	for id, task := range dm.tasks {
		task.mu.RLock()
		if task.Status == StatusCompleted || task.Status == StatusCancelled {
			delete(dm.tasks, id)
			count++
		}
		task.mu.RUnlock()
	}
	dm.tasksMu.Unlock()

	log.Printf("[Downloader] Cleared %d completed/cancelled downloads from view", count)
	dm.notifyListChanged()
	return dm.db.ClearCompletedDownloads()
}

// DeleteTask removes task record and optionally deletes local files from disk
func (dm *DownloadManager) DeleteTask(downloadID string, removeFiles bool) error {
	dm.tasksMu.Lock()
	task, exists := dm.tasks[downloadID]
	var localPath string
	var isTorrent bool
	if exists {
		task.deleted.Store(true)
		task.mu.Lock()
		if task.cancelFunc != nil {
			task.cancelFunc()
		}
		task.resetTransferTelemetryLocked()
		isTorrent = task.IsTorrent
		localPath = task.LocalPath
		task.mu.Unlock()
		delete(dm.tasks, downloadID)
	}
	dm.tasksMu.Unlock()

	if te := dm.getTorrentEngine(); te != nil && (isTorrent || !exists) {
		// Perform handle drop, BoltDB close and .torrent_state removal outside locks
		te.PurgeState(downloadID)
	}

	if removeFiles {
		if localPath == "" && dm.db != nil {
			if rec, err := dm.db.GetDownloadRecord(downloadID); err == nil && rec != nil {
				localPath = rec.LocalPath
			}
		}
		if localPath != "" {
			log.Printf("[Downloader] Removing files from disk for deleted task: %s", localPath)
			_ = os.RemoveAll(localPath)
			_ = os.Remove(localPath + ".duckestate")
		}
	}

	log.Printf("[Downloader] Deleted task record: %s (Delete files: %v)", downloadID, removeFiles)
	dm.notifyListChanged()
	dm.processQueue()
	return dm.db.DeleteDownloadRecord(downloadID)
}

// GetTorrentSeedsBatch queries live or cached seed counts for a batch of torrent variants
func (dm *DownloadManager) GetTorrentSeedsBatch(ctx context.Context, queries []TorrentSeedQuery) map[int64]TorrentSeedResult {
	dm.tasksMu.RLock()
	scraper := dm.scraper
	dm.tasksMu.RUnlock()
	if scraper == nil {
		dm.tasksMu.Lock()
		if dm.scraper == nil {
			dm.scraper = NewTrackerScraper()
		}
		scraper = dm.scraper
		dm.tasksMu.Unlock()
	}
	return scraper.ScrapeBatch(ctx, queries)
}

// Shutdown stops telemetry, cancels all active tasks to flush files, and cleanly closes the torrent engine
func (dm *DownloadManager) Shutdown() {
	dm.shutdownOnce.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Downloader] Recovered from panic in Shutdown: %v", r)
			}
		}()

		if dm.stopTicker != nil {
			select {
			case <-dm.stopTicker:
			default:
				close(dm.stopTicker)
			}
		}
		if dm.ticker != nil {
			dm.ticker.Stop()
		}

		dm.tasksMu.RLock()
		cancels := make([]context.CancelFunc, 0, len(dm.tasks))
		var activeTorrents []*DownloadTask
		for _, task := range dm.tasks {
			if task.deleted.Swap(true) {
				continue
			}
			task.mu.RLock()
			if task.IsTorrent && task.Status == StatusDownloading {
				activeTorrents = append(activeTorrents, task)
			}
			if task.cancelFunc != nil {
				cancels = append(cancels, task.cancelFunc)
			}
			task.mu.RUnlock()
		}
		dm.tasksMu.RUnlock()

		for _, cancel := range cancels {
			cancel()
		}

		// Shutdown suppresses the worker's deferred save. Capture the latest
		// engine count before closing storage, even between telemetry ticks.
		te := dm.getTorrentEngine()
		for _, task := range activeTorrents {
			downloaded := task.DownloadedBytes.Load()
			if te != nil {
				if t, ok := te.GetTorrent(task.ID); ok && t != nil && t.Info() != nil {
					downloaded = t.BytesCompleted()
				}
			}
			dm.saveTorrentProgress(task.ID, downloaded, true)
		}

		if te != nil {
			if err := te.Close(); err != nil {
				log.Printf("[Downloader] Torrent shutdown: %v", err)
			}
		}
	})
}
