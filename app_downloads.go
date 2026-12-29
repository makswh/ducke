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

// ==========================================
// Downloader Methods
// ==========================================

func (a *App) StartDownload(gameID int64, destinationPath string) (string, error) {
	game, err := a.db.GetGameByID(gameID)
	if err == nil && game != nil {
		if game.SourceType == "torrent" || game.MagnetURI != "" || strings.HasPrefix(game.RemotePath, "magnet:") {
			return a.downloader.StartTorrentDownload(*game, destinationPath)
		}
		if game.SourceType == "ddl" {
			return a.downloader.StartDDLDownload(*game, "", destinationPath)
		}
	}
	return a.downloader.StartDownload(gameID, destinationPath)
}

func (a *App) StartTorrentDownload(gameID int64, destinationPath string) (string, error) {
	game, err := a.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return "", fmt.Errorf("игра не найдена: %w", err)
	}
	return a.downloader.StartTorrentDownload(*game, destinationPath)
}

func (a *App) StartDDLDownload(gameID int64, hoster string, destinationPath string) (string, error) {
	game, err := a.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return "", fmt.Errorf("игра не найдена: %w", err)
	}
	return a.downloader.StartDDLDownload(*game, hoster, destinationPath)
}

func (a *App) SetAutoExtractArchives(enabled bool) error {
	settings := a.cfgManager.GetSettings()
	settings.AutoExtractArchives = enabled
	return a.SaveSettings(settings)
}

func (a *App) PauseDownload(downloadID string) error {
	return a.downloader.PauseDownload(downloadID)
}

func (a *App) ResumeDownload(downloadID string) error {
	return a.downloader.ResumeDownload(downloadID)
}

func (a *App) CancelDownload(downloadID string) error {
	return a.downloader.CancelDownload(downloadID)
}

func (a *App) PauseAllDownloads() {
	a.downloader.PauseAll()
}

func (a *App) ResumeAllDownloads() {
	a.downloader.ResumeAll()
}

func (a *App) CancelAllDownloads() {
	a.downloader.CancelAll()
}

func (a *App) ClearCompletedDownloads() error {
	return a.downloader.ClearCompleted()
}

func (a *App) DeleteDownloadRecord(downloadID string, removeFiles bool) error {
	return a.downloader.DeleteTask(downloadID, removeFiles)
}

type DiskSpaceInfo struct {
	FreeBytes  int64  `json:"freeBytes"`
	TotalBytes int64  `json:"totalBytes"`
	FreeGB     string `json:"freeGB"`
	TotalGB    string `json:"totalGB"`
}

func (a *App) GetDiskSpaceInfo(path string) DiskSpaceInfo {
	if path == "" {
		path = a.cfgManager.GetSettings().DownloadPath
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
func (a *App) GetStorageDrives() []downloader.StorageDriveInfo {
	downloadPath := a.cfgManager.GetSettings().DownloadPath
	return downloader.GetSystemDrives(downloadPath)
}

func (a *App) resolveDownloadContentCategory(isP2P bool, id, remotePath, shareID, existing string) string {
	if existing != "" {
		return existing
	}
	if !isP2P {
		return ""
	}
	if strings.HasPrefix(id, "p2pfile-") || strings.HasPrefix(remotePath, "p2pfile://") {
		return "file"
	}
	if shareID != "" && a.db != nil {
		if rec, err := a.db.GetCommunityShare(shareID); err == nil && rec != nil {
			var manifest community.SharedFolderManifest
			_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
			return community.InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
		}
	}
	return "other"
}

func (a *App) GetDownloads() []downloader.DownloadProgressEvent {
	tasks := a.downloader.GetTasks()
	for i := range tasks {
		tasks[i].ContentCategory = a.resolveDownloadContentCategory(
			tasks[i].IsP2P,
			tasks[i].DownloadID,
			"",
			tasks[i].CommunityShareID,
			tasks[i].ContentCategory,
		)
	}
	return tasks
}

func (a *App) GetDownloadHistory() ([]database.DownloadRecord, error) {
	records, err := a.db.GetAllDownloads()
	if err != nil {
		return nil, err
	}
	for i := range records {
		records[i].ContentCategory = a.resolveDownloadContentCategory(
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
func (a *App) GetTorrentSeedsBatch(queries []downloader.TorrentSeedQuery) map[int64]downloader.TorrentSeedResult {
	if a.downloader == nil {
		return map[int64]downloader.TorrentSeedResult{}
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.downloader.GetTorrentSeedsBatch(ctx, queries)
}
