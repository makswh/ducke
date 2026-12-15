package downloader

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/types/infohash"
	"github.com/google/uuid"
)

func resolveGameCover(game database.GameEntity) string {
	if game.BackgroundImage != "" {
		return game.BackgroundImage
	}
	if game.HeaderImage != "" {
		return game.HeaderImage
	}
	return game.CapsuleImage
}

func resolveSafeDestDir(destinationPath string, settingsDownloadPath string) string {
	if destinationPath == "" {
		destinationPath = settingsDownloadPath
	}
	if destinationPath == "" {
		destinationPath = config.GetDefaultDownloadPath()
	}
	// Guard against destinationPath pointing to an existing regular file
	if fi, err := os.Stat(destinationPath); err == nil && !fi.IsDir() {
		safeDir := config.GetDefaultDownloadPath()
		log.Printf("[Downloader] WARN: Destination path \"%s\" is a regular file, not a directory! Redirecting to \"%s\"", destinationPath, safeDir)
		return safeDir
	}
	return filepath.Clean(destinationPath)
}

func ensureSufficientDiskSpace(destDir string, requiredBytes int64) error {
	if requiredBytes <= 0 {
		return nil
	}
	free, _, err := GetDiskSpace(destDir)
	if err == nil && free > 0 && free < requiredBytes {
		return fmt.Errorf("недостаточно места на диске: требуется %s, доступно %s", FormatBytes(requiredBytes), FormatBytes(free))
	}
	return nil
}

// StartDownload initiates a download task or enqueues it if another download is already active
func (dm *DownloadManager) StartDownload(gameID int64, destinationPath string) (string, error) {
	game, err := dm.db.GetGameByID(gameID)
	if err != nil {
		log.Printf("[Downloader] ERROR: Game ID %d not found in database: %v", gameID, err)
		return "", fmt.Errorf("game not found: %w", err)
	}

	settings := dm.cfgManager.GetSettings()
	if settings.ActiveServer == nil {
		log.Printf("[Downloader] ERROR: Cannot start download for \"%s\": no active server configured", game.CleanTitle)
		return "", fmt.Errorf("no active FTP/SFTP server configured")
	}

	destinationPath = resolveSafeDestDir(destinationPath, settings.DownloadPath)
	if err := ensureSufficientDiskSpace(destinationPath, game.SizeBytes); err != nil {
		return "", err
	}

	downloadID := uuid.New().String()
	sanitizedTitle := SanitizeFilename(game.CleanTitle)
	targetLocalPath := filepath.Join(destinationPath, sanitizedTitle)

	log.Printf("[Downloader] Download requested: \"%s\" (Size: %s, Directory: %v) -> Target: %s",
		game.CleanTitle, FormatBytes(game.SizeBytes), game.IsDirectory, targetLocalPath)

	task := &DownloadTask{
		ID:             downloadID,
		GameID:         game.ID,
		GameTitle:      game.CleanTitle,
		CoverImage:     resolveGameCover(*game),
		RemotePath:     game.RemotePath,
		LocalPath:      targetLocalPath,
		IsDirectory:    game.IsDirectory,
		TotalBytes:     game.SizeBytes,
		Status:         StatusQueued,
		lastSampleTime: time.Now(),
	}

	dm.tasksMu.Lock()
	dm.tasks[downloadID] = task
	dm.tasksMu.Unlock()

	_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusQueued))

	log.Printf("[Downloader] Task enqueued: \"%s\" [ID: %s]", game.CleanTitle, downloadID)
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()

	return downloadID, nil
}

// StartTorrentDownload enqueues a torrent download task
func (dm *DownloadManager) StartTorrentDownload(game database.GameEntity, destinationPath string) (string, error) {
	magnetURI := strings.TrimSpace(game.MagnetURI)
	if magnetURI == "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(game.RemotePath)), "magnet:") {
		magnetURI = strings.TrimSpace(game.RemotePath)
	}
	if magnetURI == "" {
		return "", fmt.Errorf("torrent game has no magnet URI")
	}

	parsedMag, err := metainfo.ParseMagnetUri(magnetURI)
	if err != nil {
		return "", fmt.Errorf("некорректная magnet-ссылка: %w", err)
	}
	newIH := infohash.T(parsedMag.InfoHash)

	// Reject duplicate non-terminal torrent task for the same InfoHash
	if !newIH.IsZero() {
		dm.tasksMu.RLock()
		for _, existing := range dm.tasks {
			if !existing.IsTorrent || existing.deleted.Load() {
				continue
			}
			existing.mu.RLock()
			status := existing.Status
			existingMag := existing.MagnetURI
			existing.mu.RUnlock()
			if status == StatusCompleted || status == StatusCancelled {
				continue
			}
			if pm, pErr := metainfo.ParseMagnetUri(existingMag); pErr == nil && infohash.T(pm.InfoHash) == newIH {
				dm.tasksMu.RUnlock()
				return "", fmt.Errorf("этот торрент уже добавлен в загрузки")
			}
		}
		dm.tasksMu.RUnlock()
	}

	settings := dm.cfgManager.GetSettings()
	destinationPath = resolveSafeDestDir(destinationPath, settings.DownloadPath)
	if err := ensureSufficientDiskSpace(destinationPath, game.SizeBytes); err != nil {
		return "", err
	}

	downloadID := uuid.New().String()
	sanitizedTitle := SanitizeFilename(game.CleanTitle)
	targetLocalPath := filepath.Join(destinationPath, sanitizedTitle)

	task := &DownloadTask{
		ID:             downloadID,
		GameID:         game.ID,
		GameTitle:      game.CleanTitle,
		CoverImage:     resolveGameCover(game),
		RemotePath:     magnetURI,
		LocalPath:      targetLocalPath,
		TotalBytes:     game.SizeBytes,
		Status:         StatusQueued,
		IsTorrent:      true,
		MagnetURI:      magnetURI,
		lastSampleTime: time.Now(),
	}

	dm.tasksMu.Lock()
	dm.tasks[downloadID] = task
	dm.tasksMu.Unlock()

	_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusQueued))

	log.Printf("[Downloader] Torrent task enqueued: \"%s\" [ID: %s]", game.CleanTitle, downloadID)
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()

	return downloadID, nil
}

// StartDDLDownload enqueues a direct file hoster download task
func (dm *DownloadManager) StartDDLDownload(game database.GameEntity, preferredHoster string, destinationPath string) (string, error) {
	uris := game.URIs
	if len(uris) == 0 && game.RemotePath != "" {
		uris = []string{game.RemotePath}
	}
	if len(uris) == 0 {
		return "", fmt.Errorf("игра не содержит ссылок для загрузки")
	}

	// Filter out magnet links from DDL URIs, but preserve magnet link for failover
	var cleanDDLURIs []string
	foundMagnet := game.MagnetURI
	for _, u := range uris {
		trimmed := strings.TrimSpace(u)
		if strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
			if foundMagnet == "" {
				foundMagnet = trimmed
			}
			continue
		}
		cleanDDLURIs = append(cleanDDLURIs, trimmed)
	}

	// If no DDL links found but game has a torrent magnet, start torrent download directly
	if len(cleanDDLURIs) == 0 {
		if foundMagnet != "" {
			log.Printf("[Downloader] [%s] Game has torrent magnet only, redirecting to Torrent download...", game.CleanTitle)
			return dm.StartTorrentDownload(game, destinationPath)
		}
		return "", fmt.Errorf("игра не содержит ссылок для прямой загрузки")
	}

	settings := dm.cfgManager.GetSettings()
	destinationPath = resolveSafeDestDir(destinationPath, settings.DownloadPath)
	if err := ensureSufficientDiskSpace(destinationPath, game.SizeBytes); err != nil {
		return "", err
	}

	downloadID := uuid.New().String()
	sanitizedTitle := SanitizeFilename(game.CleanTitle)
	targetLocalPath := filepath.Join(destinationPath, sanitizedTitle)

	task := &DownloadTask{
		ID:             downloadID,
		GameID:         game.ID,
		GameTitle:      game.CleanTitle,
		CoverImage:     resolveGameCover(game),
		RemotePath:     cleanDDLURIs[0],
		LocalPath:      targetLocalPath,
		TotalBytes:     game.SizeBytes,
		Status:         StatusQueued,
		IsDDL:          true,
		DDLHost:        preferredHoster,
		URIs:           cleanDDLURIs,
		MagnetURI:      foundMagnet,
		lastSampleTime: time.Now(),
	}

	dm.tasksMu.Lock()
	dm.tasks[downloadID] = task
	dm.tasksMu.Unlock()

	_ = dm.db.SaveDownloadRecord(task.ToRecord(StatusQueued))

	log.Printf("[Downloader] DDL task enqueued: \"%s\" (Host: %s, %d URIs) [ID: %s]",
		game.CleanTitle, preferredHoster, len(uris), downloadID)
	dm.emitTaskEvent(task)
	dm.notifyListChanged()
	dm.processQueue()

	return downloadID, nil
}
