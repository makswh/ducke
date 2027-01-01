package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gamevault/pkg/community"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

// DownloadsAPI exposes DownloadsAPI RPC methods as a Wails v3 service.
type DownloadsAPI struct {
	app *App
}

func NewDownloadsAPI(app *App) *DownloadsAPI {
	return &DownloadsAPI{app: app}
}

// ==========================================
// Downloader Methods
// ==========================================

func (s *DownloadsAPI) StartDownload(gameID int64, destinationPath string) (string, error) {
	game, err := s.app.db.GetGameByID(gameID)
	if err == nil && game != nil {
		if game.SourceType == "torrent" || game.MagnetURI != "" || strings.HasPrefix(game.RemotePath, "magnet:") {
			return s.app.downloader.StartTorrentDownload(*game, destinationPath)
		}
		if game.SourceType == "ddl" {
			return s.app.downloader.StartDDLDownload(*game, "", destinationPath)
		}
	}
	return s.app.downloader.StartDownload(gameID, destinationPath)
}

func (s *DownloadsAPI) StartTorrentDownload(gameID int64, destinationPath string) (string, error) {
	game, err := s.app.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return "", fmt.Errorf("игра не найдена: %w", err)
	}
	return s.app.downloader.StartTorrentDownload(*game, destinationPath)
}

func (s *DownloadsAPI) StartDDLDownload(gameID int64, hoster string, destinationPath string) (string, error) {
	game, err := s.app.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return "", fmt.Errorf("игра не найдена: %w", err)
	}
	return s.app.downloader.StartDDLDownload(*game, hoster, destinationPath)
}

func (s *DownloadsAPI) SetAutoExtractArchives(enabled bool) error {
	settings := s.app.cfgManager.GetSettings()
	settings.AutoExtractArchives = enabled
	return s.app.SaveSettings(settings)
}

func (s *DownloadsAPI) PauseDownload(downloadID string) error {
	return s.app.downloader.PauseDownload(downloadID)
}

func (s *DownloadsAPI) ResumeDownload(downloadID string) error {
	return s.app.downloader.ResumeDownload(downloadID)
}

func (s *DownloadsAPI) CancelDownload(downloadID string) error {
	return s.app.downloader.CancelDownload(downloadID)
}

func (s *DownloadsAPI) PauseAllDownloads() {
	s.app.downloader.PauseAll()
}

func (s *DownloadsAPI) ResumeAllDownloads() {
	s.app.downloader.ResumeAll()
}

func (s *DownloadsAPI) CancelAllDownloads() {
	s.app.downloader.CancelAll()
}

func (s *DownloadsAPI) ClearCompletedDownloads() error {
	return s.app.downloader.ClearCompleted()
}

func (s *DownloadsAPI) DeleteDownloadRecord(downloadID string, removeFiles bool) error {
	return s.app.downloader.DeleteTask(downloadID, removeFiles)
}

type DiskSpaceInfo struct {
	FreeBytes  int64  `json:"freeBytes"`
	TotalBytes int64  `json:"totalBytes"`
	FreeGB     string `json:"freeGB"`
	TotalGB    string `json:"totalGB"`
}

func (s *DownloadsAPI) GetDiskSpaceInfo(path string) DiskSpaceInfo {
	if path == "" {
		path = s.app.cfgManager.GetSettings().DownloadPath
	}
	free, total, err := downloader.GetDiskSpace(path)
	if err != nil {
		return DiskSpaceInfo{FreeBytes: 0, TotalBytes: 0, FreeGB: "—", TotalGB: "—"}
	}
	return DiskSpaceInfo{
		FreeBytes:  free,
		TotalBytes: total,
		FreeGB:     fmt.Sprintf("%.1f GB", float64(free)/(1024*1024*1024)),
		TotalGB:    fmt.Sprintf("%.1f GB", float64(total)/(1024*1024*1024)),
	}
}

// GetStorageDrives discovers all available drives (internal, SD cards, USB) with capacity and usage
func (s *DownloadsAPI) GetStorageDrives() []downloader.StorageDriveInfo {
	downloadPath := s.app.cfgManager.GetSettings().DownloadPath
	return downloader.GetSystemDrives(downloadPath)
}

func (s *DownloadsAPI) resolveDownloadContentCategory(isP2P bool, id, remotePath, shareID, existing string) string {
	if existing != "" {
		return existing
	}
	if !isP2P {
		return ""
	}
	if strings.HasPrefix(id, "p2pfile-") || strings.HasPrefix(remotePath, "p2pfile://") {
		return "file"
	}
	if shareID != "" && s.app.db != nil {
		if rec, err := s.app.db.GetCommunityShare(shareID); err == nil && rec != nil {
			var manifest community.SharedFolderManifest
			_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
			return community.InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
		}
	}
	return "other"
}

func (s *DownloadsAPI) GetDownloads() []downloader.DownloadProgressEvent {
	tasks := s.app.downloader.GetTasks()
	for i := range tasks {
		tasks[i].ContentCategory = s.resolveDownloadContentCategory(
			tasks[i].IsP2P,
			tasks[i].DownloadID,
			"",
			tasks[i].CommunityShareID,
			tasks[i].ContentCategory,
		)
	}
	return tasks
}

func (s *DownloadsAPI) GetDownloadHistory() ([]database.DownloadRecord, error) {
	records, err := s.app.db.GetAllDownloads()
	if err != nil {
		return nil, err
	}
	for i := range records {
		records[i].ContentCategory = s.resolveDownloadContentCategory(
			records[i].IsP2P,
			records[i].ID,
			records[i].RemotePath,
			records[i].CommunityShareID,
			records[i].ContentCategory,
		)
	}
	return records, nil
}

// GetTorrentSeedsBatch queries live or cached seeders and leechers for a list of torrent queries
func (s *DownloadsAPI) GetTorrentSeedsBatch(queries []downloader.TorrentSeedQuery) map[int64]downloader.TorrentSeedResult {
	if s.app.downloader == nil {
		return map[int64]downloader.TorrentSeedResult{}
	}
	ctx := s.app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return s.app.downloader.GetTorrentSeedsBatch(ctx, queries)
}

