package downloader

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"gamevault/pkg/database"
	"github.com/google/uuid"
)

// ChangeSource hands the same verified file set to another publication after user consent.
type ChangeSource struct{ Room, Share string }

func (*ChangeSource) Error() string { return "смена источника" }

// P2PProgressUpdate carries live transfer metrics from pkg/community into DownloadManager.
type P2PProgressUpdate struct {
	DownloadedBytes int64
	WireBytes       int64
	TotalBytes      int64
	CurrentFile     string
	FileIndex       int
	TotalFiles      int
	Seeds           int
	Peers           int
	StatusNote      string
}

// P2PTransferEngine decouples DownloadManager from pkg/community while reusing the unified queue & UI.
type P2PTransferEngine interface {
	DownloadShare(
		ctx context.Context,
		roomID string,
		shareID string,
		manifestHash string,
		localDir string,
		limiter *RateLimiter,
		onProgress func(P2PProgressUpdate),
	) error
	DownloadChatFile(
		ctx context.Context,
		fileID string,
		destFilePath string,
		limiter *RateLimiter,
		onProgress func(P2PProgressUpdate),
	) error
}

// P2PChatFileDownloadRequest describes a single direct chat/DM file download.
type P2PChatFileDownloadRequest struct {
	FileID       string
	RoomID       string
	ManifestHash string
	FileName     string
	TotalBytes   int64
	DestFilePath string
}

// P2PDownloadRequest describes a new community shared-folder download.
type P2PDownloadRequest struct {
	RoomID       string
	ShareID      string
	ManifestHash string
	Title        string
	CoverImage   string
	TotalBytes   int64
	FileCount    int
	DestDir      string
}

// SetP2PEngine attaches the community P2P transfer engine to the DownloadManager.
func (dm *DownloadManager) SetP2PEngine(engine P2PTransferEngine) {
	dm.tasksMu.Lock()
	dm.p2pEngine = engine
	dm.tasksMu.Unlock()
}

// StartP2PDownload enqueues (and starts if slot available) a community shared-folder P2P download.
func (dm *DownloadManager) StartP2PDownload(req P2PDownloadRequest) (string, error) {
	if req.RoomID == "" || req.ShareID == "" || req.ManifestHash == "" {
		return "", fmt.Errorf("некорректные параметры P2P загрузки")
	}
	settings := dm.cfgManager.GetSettings()
	destRoot := req.DestDir
	if destRoot == "" {
		destRoot = settings.DownloadPath
	}
	localPath := filepath.Join(destRoot, sanitizeFolderName(req.Title))

	// Check if task for this share already exists
	dm.tasksMu.Lock()
	for id, existing := range dm.tasks {
		if existing.IsP2P && existing.CommunityShareID == req.ShareID &&
			existing.Status != StatusCancelled && existing.Status != StatusCompleted {
			dm.tasksMu.Unlock()
			_ = dm.ResumeDownload(id)
			return id, nil
		}
	}

	taskID := "p2p-" + uuid.NewString()
	task := &DownloadTask{
		ID:                    taskID,
		GameID:                0,
		GameTitle:             req.Title,
		CoverImage:            req.CoverImage,
		RemotePath:            "p2p://" + req.RoomID + "/" + req.ShareID,
		LocalPath:             localPath,
		IsDirectory:           true,
		TotalBytes:            req.TotalBytes,
		Status:                StatusQueued,
		IsP2P:                 true,
		CommunityRoomID:       req.RoomID,
		CommunityShareID:      req.ShareID,
		CommunityManifestHash: req.ManifestHash,
		totalFiles:            req.FileCount,
		lastSampleTime:        time.Now(),
		limiter:               dm.downloadLimiter,
	}
	dm.tasks[taskID] = task
	dm.tasksMu.Unlock()

	if dm.db != nil {
		_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusQueued))
	}
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()
	return taskID, nil
}

// StartP2PChatFileDownload enqueues a single direct chat/DM file P2P download.
func (dm *DownloadManager) StartP2PChatFileDownload(req P2PChatFileDownloadRequest) (string, error) {
	if req.FileID == "" || req.ManifestHash == "" || req.DestFilePath == "" {
		return "", fmt.Errorf("некорректные параметры загрузки файла")
	}

	dm.tasksMu.Lock()
	for id, existing := range dm.tasks {
		if existing.IsP2P && !existing.IsDirectory && existing.CommunityShareID == req.FileID &&
			existing.Status != StatusCancelled && existing.Status != StatusCompleted {
			dm.tasksMu.Unlock()
			_ = dm.ResumeDownload(id)
			return id, nil
		}
	}

	taskID := "p2pfile-" + uuid.NewString()
	remote := "p2pfile://dm/" + req.FileID
	if req.RoomID != "" {
		remote = "p2pfile://" + req.RoomID + "/" + req.FileID
	}
	task := &DownloadTask{
		ID:                    taskID,
		GameID:                0,
		GameTitle:             req.FileName,
		RemotePath:            remote,
		LocalPath:             req.DestFilePath,
		IsDirectory:           false,
		TotalBytes:            req.TotalBytes,
		Status:                StatusQueued,
		IsP2P:                 true,
		CommunityRoomID:       req.RoomID,
		CommunityShareID:      req.FileID,
		CommunityManifestHash: req.ManifestHash,
		totalFiles:            1,
		lastSampleTime:        time.Now(),
		limiter:               dm.downloadLimiter,
	}
	dm.tasks[taskID] = task
	dm.tasksMu.Unlock()

	if dm.db != nil {
		_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusQueued))
	}
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()
	return taskID, nil
}

func sanitizeFolderName(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			out = append(out, '_')
		default:
			if r >= 32 {
				out = append(out, r)
			}
		}
	}
	if len(out) == 0 {
		return "ducke_share"
	}
	return string(out)
}

func (dm *DownloadManager) executeP2PDownload(task *DownloadTask) {
	dm.tasksMu.RLock()
	engine := dm.p2pEngine
	dm.tasksMu.RUnlock()

	if engine == nil {
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = "P2P движок сообщества не инициализирован"
		task.mu.Unlock()
		if dm.db != nil {
			_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusFailed))
		}
		dm.emitTaskEvent(task)
		dm.notifyListChanged()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	myGen := task.execGen.Add(1)

	task.mu.Lock()
	task.cancelCtx = ctx
	task.cancelFunc = cancel
	task.Status = StatusDownloading
	task.ErrorMessage = ""
	task.p2pWireBytes.Store(0)
	task.lastWireBytes = 0
	if task.limiter == nil {
		if dm.downloadLimiter != nil {
			task.limiter = dm.downloadLimiter
		} else {
			task.limiter = NewSharedRateLimiter(dm.cfgManager.GetSettings().MaxSpeedKBps)
		}
	}
	roomID := task.CommunityRoomID
	shareID := task.CommunityShareID
	manifestHash := task.CommunityManifestHash
	localPath := task.LocalPath
	isDir := task.IsDirectory
	limiter := task.limiter
	task.mu.Unlock()

	if dm.db != nil {
		_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusDownloading))
	}
	dm.emitTaskEvent(task)
	dm.notifyListChanged()

	progressCb := func(upd P2PProgressUpdate) {
		if task.execGen.Load() != myGen || task.deleted.Load() {
			return
		}
		if upd.TotalBytes > 0 || upd.DownloadedBytes > 0 {
			task.DownloadedBytes.Store(upd.DownloadedBytes)
		}
		if upd.WireBytes > 0 {
			task.p2pWireBytes.Store(upd.WireBytes)
		}
		task.mu.Lock()
		if upd.TotalBytes > 0 {
			task.TotalBytes = upd.TotalBytes
		}
		if upd.StatusNote != "" {
			task.currentFile = upd.StatusNote
		} else if upd.CurrentFile != "" {
			task.currentFile = upd.CurrentFile
		} else if upd.DownloadedBytes > 0 || upd.WireBytes > 0 {
			task.currentFile = "Загрузка данных..."
		}
		if upd.TotalFiles > 0 {
			task.totalFiles = upd.TotalFiles
		}
		task.fileIndex.Store(int32(upd.FileIndex))
		task.P2PSeeds = upd.Seeds
		task.P2PPeers = upd.Peers
		task.mu.Unlock()
	}

	var err error
	if isDir {
		log.Printf("[Downloader/P2P] Starting P2P swarm download \"%s\" (share=%s)", task.GameTitle, shareID)
		for {
			err = engine.DownloadShare(ctx, roomID, shareID, manifestHash, localPath, limiter, progressCb)
			var next *ChangeSource
			if !errors.As(err, &next) || ctx.Err() != nil || task.execGen.Load() != myGen {
				break
			}
			roomID, shareID = next.Room, next.Share
			task.mu.Lock()
			task.CommunityRoomID = roomID
			task.CommunityShareID = shareID
			task.mu.Unlock()
			if dm.db != nil {
				_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusDownloading))
			}
			dm.emitTaskEvent(task)
		}
	} else {
		log.Printf("[Downloader/P2P] Starting P2P chat file download \"%s\" (file=%s)", task.GameTitle, shareID)
		err = engine.DownloadChatFile(ctx, shareID, localPath, limiter, progressCb)
	}

	if task.execGen.Load() != myGen || task.deleted.Load() {
		return
	}

	if err != nil {
		if ctx.Err() != nil {
			// Paused or cancelled externally; leave status as set by Pause/Cancel.
			return
		}
		task.mu.Lock()
		task.Status = StatusFailed
		task.ErrorMessage = err.Error()
		task.resetTransferTelemetryLocked()
		task.mu.Unlock()
		if dm.db != nil {
			_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusFailed))
		}
		dm.emitTaskEvent(task)
		dm.notifyListChanged()
		dm.processQueue()
		return
	}

	task.mu.Lock()
	if task.TotalBytes > 0 {
		task.DownloadedBytes.Store(task.TotalBytes)
	}
	task.Status = StatusCompleted
	task.ErrorMessage = ""
	task.resetTransferTelemetryLocked()
	task.mu.Unlock()
	if dm.db != nil {
		_ = dm.db.SaveDownloadRecord(database.DownloadRecord{
			ID:                    task.ID,
			GameID:                task.GameID,
			GameTitle:             task.GameTitle,
			RemotePath:            task.RemotePath,
			LocalPath:             task.LocalPath,
			TotalBytes:            task.TotalBytes,
			DownloadedBytes:       task.TotalBytes,
			Status:                string(StatusCompleted),
			IsP2P:                 true,
			CommunityRoomID:       task.CommunityRoomID,
			CommunityShareID:      task.CommunityShareID,
			CommunityManifestHash: task.CommunityManifestHash,
		})
	}
	log.Printf("[Downloader/P2P] Completed P2P download \"%s\"", task.GameTitle)
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()
}
