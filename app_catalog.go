package main

import (
	"gamevault/pkg/appevents"
	"fmt"
	"log"
	"strings"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/metadata"
	"gamevault/pkg/remote"
)

// ==========================================
// Catalog & Games Methods
// ==========================================

func (a *App) GetCatalog(forceRefresh bool) ([]database.GameEntity, error) {
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()

	if a.cfgManager == nil {
		if a.db != nil {
			return a.db.GetAllGames()
		}
		return []database.GameEntity{}, nil
	}

	settings := a.cfgManager.GetSettings()
	if settings.ActiveServer == nil {
		games, err := a.db.GetAllGames()
		return games, err
	}

	activeServer := config.SanitizeServerConfig(*settings.ActiveServer)

	// Auto-detect protocol if misconfigured (e.g. ftp.* hostname with sftp protocol)
	if strings.HasPrefix(strings.ToLower(activeServer.Host), "ftp.") {
		if activeServer.Protocol == "sftp" || activeServer.Protocol == "" {
			activeServer.Protocol = "ftp"
			activeServer.Port = 21
			settings.ActiveServer = &activeServer
			_ = a.cfgManager.SaveSettings(settings)
		}
	}

	serverSig := fmt.Sprintf("%s|%s|%d|%s", activeServer.Protocol, activeServer.Host, activeServer.Port, activeServer.RemoteDir)
	serverChanged := (a.lastScannedServerSig != "" && a.lastScannedServerSig != serverSig)
	if serverChanged {
		forceRefresh = true
		a.catalogCacheValid = false
		a.catalogCache = nil
	}

	if !forceRefresh && a.catalogCacheValid && a.catalogCache != nil {
		res := make([]database.GameEntity, len(a.catalogCache))
		copy(res, a.catalogCache)
		return res, nil
	}

	if forceRefresh {
		_, _ = a.db.PurgeMismatchedMetadata(metadata.CalculateTitleSimilarity, 0.70)
		_, _ = a.db.ResetUnmatchedGames()
		_, _ = a.db.SyncDuplicateGamesMetadata()
	}

	games, err := a.db.GetAllGames()
	if err != nil {
		return nil, err
	}

	// If we already have games and not forcing refresh and server hasn't changed, return cached games
	if len(games) > 0 && !forceRefresh && !serverChanged {
		a.catalogCache = games
		a.catalogCacheValid = true
		res := make([]database.GameEntity, len(games))
		copy(res, games)
		return res, nil
	}

	remoteDir := strings.TrimSpace(activeServer.RemoteDir)
	if remoteDir == "/0" || remoteDir == "0" || remoteDir == "" {
		remoteDir = "/"
		activeServer.RemoteDir = "/"
		settings.ActiveServer = &activeServer
		_ = a.cfgManager.SaveSettings(settings)
	}

	log.Printf("[Remote] Connecting to %s server (%s:%d) to scan directory: \"%s\"...",
		strings.ToUpper(activeServer.Protocol), activeServer.Host, activeServer.Port, remoteDir)

	a.emitEvent(appevents.CatalogStatus, map[string]string{"status": "connecting", "message": "Подключение к серверу..."})
	client := remote.NewRemoteClient(activeServer.Protocol)
	connErr := client.Connect(activeServer)
	if connErr != nil && !strings.EqualFold(activeServer.Protocol, "ftps") {
		// Attempt fallback protocol (FTP on 21 / SFTP on 2022) — never silently downgrade FTPS to plaintext FTP.
		altProto := "ftp"
		altPort := 21
		if strings.ToLower(activeServer.Protocol) == "ftp" {
			altProto = "sftp"
			altPort = 2022
		}
		altServer := activeServer
		altServer.Protocol = altProto
		altServer.Port = altPort
		altClient := remote.NewRemoteClient(altProto)
		if altErr := altClient.Connect(altServer); altErr == nil {
			log.Printf("[Remote] Protocol auto-corrected from %s to %s for %s",
				strings.ToUpper(activeServer.Protocol), strings.ToUpper(altProto), activeServer.Host)
			client = altClient
			connErr = nil
			activeServer = altServer
			settings.ActiveServer = &activeServer
			_ = a.cfgManager.SaveSettings(settings)
		}
	}

	if connErr != nil {
		log.Printf("[Remote] ERROR: Connection failed: %v", connErr)
		a.emitEvent(appevents.CatalogStatus, map[string]string{"status": "error", "message": "Ошибка подключения к серверу"})
		return games, fmt.Errorf("failed to connect to server: %w", connErr)
	}
	defer client.Close()

	a.emitEvent(appevents.CatalogStatus, map[string]string{"status": "scanning", "message": "Сканирование каталога..."})
	remoteItems, err := client.ScanRepositoryProgress(remoteDir, func(foundCount int, currentPath string) {
		a.emitEvent(appevents.CatalogStatus, map[string]string{
			"status":  "scanning",
			"message": fmt.Sprintf("Сканирование каталога... (найдено: %d)", foundCount),
		})
	})
	if err != nil {
		log.Printf("[Remote] ERROR: Repository scan failed: %v", err)
		a.emitEvent(appevents.CatalogStatus, map[string]string{"status": "error", "message": "Ошибка сканирования репозитория"})
		return games, fmt.Errorf("failed to scan repository %s: %w", remoteDir, err)
	}

	log.Printf("[Remote] Repository scan complete: found %d items", len(remoteItems))

	// Replace old remote games with the new scanned items
	if err := a.db.ReplaceRemoteGames(remoteItems); err != nil {
		log.Printf("[Remote] ERROR: Failed to cache games in database: %v", err)
		a.emitEvent(appevents.CatalogStatus, map[string]string{"status": "error", "message": "Ошибка сохранения каталога"})
		return nil, fmt.Errorf("failed to cache games: %w", err)
	}

	a.lastScannedServerSig = serverSig

	a.emitEvent(appevents.CatalogStatus, map[string]string{
		"status":  "ready",
		"message": fmt.Sprintf("Каталог обновлен: %d игр", len(remoteItems)),
	})

	finalGames, finalErr := a.db.GetAllGames()
	if finalErr == nil {
		a.catalogCache = finalGames
		a.catalogCacheValid = true
		a.emitEvent(appevents.CatalogUpdated, finalGames)
		res := make([]database.GameEntity, len(finalGames))
		copy(res, finalGames)
		return res, nil
	}
	return finalGames, finalErr
}

func (a *App) ensureTorrentCacheLocked(forceRefresh bool) (bool, error) {
	if !forceRefresh && a.torrentCacheValid && a.torrentCache != nil {
		return false, nil
	}

	var enabledIDs []string
	if a.cfgManager != nil {
		sources := a.cfgManager.GetSettings().TorrentSources
		for _, s := range sources {
			if s.Enabled {
				enabledIDs = append(enabledIDs, s.ID)
			}
		}
	}

	if len(enabledIDs) == 0 {
		a.torrentCache = []database.GameEntity{}
		a.rebuildTorrentCacheIndexLocked()
		a.torrentCacheValid = true
		a.queryIndexVersion.Add(1)
		return false, nil
	}

	didSync := false
	games, err := a.db.GetTorrentGamesBySources(enabledIDs)
	if err == nil && len(games) == 0 && len(enabledIDs) > 0 {
		// Unlock temporarily while syncing over network/disk
		a.torrentMu.Unlock()
		_ = a.SyncTorrentSources()
		a.torrentMu.Lock()
		didSync = true
		games, err = a.db.GetTorrentGamesBySources(enabledIDs)
	}

	if err != nil {
		return didSync, err
	}

	a.torrentCache = games
	a.rebuildTorrentCacheIndexLocked()
	a.torrentCacheValid = true
	a.queryIndexVersion.Add(1)
	return didSync, nil
}

func (a *App) GetTorrentCatalog(forceRefresh bool) ([]database.GameEntity, error) {
	start := time.Now()

	// Trigger source sync outside mutex lock so network I/O doesn't block readers
	if forceRefresh {
		_ = a.SyncTorrentSources()
		a.triggerBackgroundEnrichment()
	}

	a.torrentMu.Lock()
	defer a.torrentMu.Unlock()

	if _, err := a.ensureTorrentCacheLocked(forceRefresh); err != nil {
		log.Printf("[Torrent] GetTorrentCatalog: failed with error: %v (took %v)", err, time.Since(start))
		return nil, err
	}

	res := make([]database.GameEntity, len(a.torrentCache))
	copy(res, a.torrentCache)
	log.Printf("[Torrent] GetTorrentCatalog: returned %d games (took %v)", len(res), time.Since(start))
	return res, nil
}

func (a *App) GetTorrentCatalogCount() int {
	start := time.Now()
	var enabledIDs []string
	if a.cfgManager != nil {
		sources := a.cfgManager.GetSettings().TorrentSources
		for _, s := range sources {
			if s.Enabled {
				enabledIDs = append(enabledIDs, s.ID)
			}
		}
	}
	if len(enabledIDs) == 0 {
		a.torrentMu.Lock()
		a.torrentCache = []database.GameEntity{}
		a.rebuildTorrentCacheIndexLocked()
		a.torrentCacheValid = true
		a.torrentMu.Unlock()
		return 0
	}

	// 1. Fast path: check in-memory cache under RLock
	a.torrentMu.RLock()
	if a.torrentCacheValid && a.torrentCache != nil {
		count := len(a.torrentCache)
		a.torrentMu.RUnlock()
		log.Printf("[Torrent] GetTorrentCatalogCount: returned %d (cached, took %v)", count, time.Since(start))
		return count
	}
	a.torrentMu.RUnlock()

	// 2. Fast instant DB count (< 3ms) from SQLite index without blocking on slice building or mutex contention
	dbCount, err := a.db.GetTorrentGamesCountBySources(enabledIDs)
	if err == nil && dbCount > 0 {
		log.Printf("[Torrent] GetTorrentCatalogCount: returned %d (fast DB query, took %v)", dbCount, time.Since(start))
		return dbCount
	}

	// 3. Fallback: if DB count was 0 or error, warm up cache directly
	log.Printf("[Torrent] GetTorrentCatalogCount: cache not ready and DB empty, warming up...")
	a.torrentMu.Lock()
	_, _ = a.ensureTorrentCacheLocked(false)
	count := len(a.torrentCache)
	a.torrentMu.Unlock()
	log.Printf("[Torrent] GetTorrentCatalogCount: returned %d after warm-up (took %v)", count, time.Since(start))
	return count
}

func (a *App) GetTorrentCatalogChunk(offset int, limit int) []database.GameEntity {
	start := time.Now()

	a.torrentMu.RLock()
	ready := a.torrentCacheValid && a.torrentCache != nil
	a.torrentMu.RUnlock()

	if !ready {
		a.torrentMu.Lock()
		_, _ = a.ensureTorrentCacheLocked(false)
		a.torrentMu.Unlock()
	}

	a.torrentMu.RLock()
	defer a.torrentMu.RUnlock()

	total := len(a.torrentCache)
	if offset < 0 || offset >= total || limit <= 0 {
		return []database.GameEntity{}
	}

	end := offset + limit
	if end > total {
		end = total
	}

	chunk := make([]database.GameEntity, end-offset)
	copy(chunk, a.torrentCache[offset:end])
	log.Printf("[Torrent] GetTorrentCatalogChunk: returned chunk [%d:%d] of %d games (took %v)", offset, end, total, time.Since(start))
	return chunk
}

// GetFtpCatalogCount returns the number of FTP games without transferring the full catalog slice to WebView2.
func (a *App) GetFtpCatalogCount() int {
	a.catalogMu.Lock()
	if a.catalogCacheValid && a.catalogCache != nil {
		count := len(a.catalogCache)
		a.catalogMu.Unlock()
		return count
	}
	a.catalogMu.Unlock()

	if a.db == nil {
		return 0
	}
	count, err := a.db.GetFtpGamesCount()
	if err != nil {
		return 0
	}
	return count
}

func (a *App) invalidateTorrentCache() {
	a.torrentMu.Lock()
	a.torrentCache = nil
	a.torrentCacheByID = nil
	a.torrentCacheByAppID = nil
	a.torrentCacheValid = false
	a.torrentMu.Unlock()
	a.queryIndexVersion.Add(1)
	if a.db != nil {
		a.db.InvalidateLibraryMatcher()
	}
}

func (a *App) invalidateCatalogCache() {
	a.catalogMu.Lock()
	a.catalogCache = nil
	a.catalogCacheValid = false
	a.catalogMu.Unlock()
	a.queryIndexVersion.Add(1)
}

func (a *App) rebuildTorrentCacheIndexLocked() {
	a.torrentCacheByID = make(map[int64]int, len(a.torrentCache)*2)
	a.torrentCacheByAppID = make(map[int][]int, len(a.torrentCache))
	for i := range a.torrentCache {
		g := &a.torrentCache[i]
		a.torrentCacheByID[g.ID] = i
		for _, v := range g.Variants {
			a.torrentCacheByID[v.ID] = i
		}
		if g.SteamAppID > 0 {
			a.torrentCacheByAppID[g.SteamAppID] = append(a.torrentCacheByAppID[g.SteamAppID], i)
		}
	}
}

func applyEnrichedFields(item, enriched *database.GameEntity) {
	if item == nil || enriched == nil {
		return
	}
	// Handle full metadata reset
	if enriched.SteamAppID == 0 && !enriched.SteamSynced {
		item.SteamAppID = 0
		item.SteamSynced = false
		item.SteamTitle = ""
		item.HeaderImage = ""
		item.CapsuleImage = ""
		item.BackgroundImage = ""
		item.IconURL = ""
		item.Genres = nil
		item.Tags = nil
		item.Developers = nil
		item.Publishers = nil
		item.ReleaseDate = ""
		item.ControllerSupport = ""
		item.MetacriticScore = 0
		item.ReviewScoreDesc = ""
		item.ReviewPercent = 0
		item.TotalReviews = 0
		item.ShortDescription = ""
		item.DetailedDescription = ""
		item.Screenshots = nil
		item.Movies = nil
		return
	}

	if enriched.SteamAppID > 0 {
		item.SteamAppID = enriched.SteamAppID
		item.SteamSynced = true
	} else if enriched.SteamSynced {
		item.SteamSynced = true
	}
	if enriched.SteamTitle != "" {
		item.SteamTitle = enriched.SteamTitle
	}
	if enriched.HeaderImage != "" {
		item.HeaderImage = enriched.HeaderImage
	}
	if enriched.CapsuleImage != "" {
		item.CapsuleImage = enriched.CapsuleImage
	}
	if enriched.BackgroundImage != "" {
		item.BackgroundImage = enriched.BackgroundImage
	}
	if enriched.IconURL != "" {
		item.IconURL = enriched.IconURL
	}
	if len(enriched.Genres) > 0 {
		item.Genres = append([]string(nil), enriched.Genres...)
	}
	if len(enriched.Tags) > 0 {
		item.Tags = append([]string(nil), enriched.Tags...)
	}
	if len(enriched.Developers) > 0 {
		item.Developers = append([]string(nil), enriched.Developers...)
	}
	if len(enriched.Publishers) > 0 {
		item.Publishers = append([]string(nil), enriched.Publishers...)
	}
	if enriched.ReleaseDate != "" {
		item.ReleaseDate = enriched.ReleaseDate
	}
	if enriched.ControllerSupport != "" {
		item.ControllerSupport = enriched.ControllerSupport
	}
	if enriched.MetacriticScore > 0 {
		item.MetacriticScore = enriched.MetacriticScore
	}
	if enriched.ReviewScoreDesc != "" {
		item.ReviewScoreDesc = enriched.ReviewScoreDesc
	}
	if enriched.ReviewPercent > 0 {
		item.ReviewPercent = enriched.ReviewPercent
	}
	if enriched.TotalReviews > 0 {
		item.TotalReviews = enriched.TotalReviews
	}
	if enriched.ShortDescription != "" {
		item.ShortDescription = enriched.ShortDescription
	}
	if enriched.DetailedDescription != "" {
		item.DetailedDescription = enriched.DetailedDescription
	}
	if len(enriched.Screenshots) > 0 {
		item.Screenshots = append([]string(nil), enriched.Screenshots...)
	}
	if len(enriched.Movies) > 0 {
		item.Movies = append([]database.SteamMovie(nil), enriched.Movies...)
	}
}

func (a *App) updateTorrentCacheItem(enriched *database.GameEntity) {
	if enriched == nil {
		return
	}
	a.torrentMu.Lock()
	if !a.torrentCacheValid || len(a.torrentCache) == 0 {
		a.torrentMu.Unlock()
		return
	}

	targetIndices := make(map[int]bool)
	if a.torrentCacheByID != nil {
		if idx, ok := a.torrentCacheByID[enriched.ID]; ok {
			targetIndices[idx] = true
		}
	}
	if enriched.SteamAppID > 0 && a.torrentCacheByAppID != nil {
		if indices, ok := a.torrentCacheByAppID[enriched.SteamAppID]; ok {
			for _, idx := range indices {
				targetIndices[idx] = true
			}
		}
	}

	if len(targetIndices) == 0 {
		a.torrentMu.Unlock()
		return
	}

	for idx := range targetIndices {
		if idx < 0 || idx >= len(a.torrentCache) {
			continue
		}
		item := &a.torrentCache[idx]
		oldAppID := item.SteamAppID
		applyEnrichedFields(item, enriched)
		if item.SteamAppID != oldAppID && a.torrentCacheByAppID != nil {
			if item.SteamAppID > 0 {
				a.torrentCacheByAppID[item.SteamAppID] = append(a.torrentCacheByAppID[item.SteamAppID], idx)
			}
		}
	}
	a.torrentMu.Unlock()
	a.patchQueryIndexesEnriched(enriched)
}

func (a *App) updateCatalogCacheItem(enriched *database.GameEntity) {
	if enriched == nil {
		return
	}
	a.catalogMu.Lock()
	if !a.catalogCacheValid || len(a.catalogCache) == 0 {
		a.catalogMu.Unlock()
		return
	}

	matchedAny := false
	for i := range a.catalogCache {
		item := &a.catalogCache[i]
		matches := item.ID == enriched.ID
		if !matches && enriched.SteamAppID > 0 && item.SteamAppID == enriched.SteamAppID {
			matches = true
		}
		if !matches {
			for _, v := range item.Variants {
				if v.ID == enriched.ID {
					matches = true
					break
				}
			}
		}

		if matches {
			applyEnrichedFields(item, enriched)
			matchedAny = true
		}
	}
	a.catalogMu.Unlock()
	if matchedAny {
		a.patchQueryIndexesEnriched(enriched)
	}
}

func (a *App) updateAllCachedGameItems(enriched *database.GameEntity) {
	if enriched == nil {
		return
	}
	a.updateTorrentCacheItem(enriched)
	a.updateCatalogCacheItem(enriched)
}

func (a *App) updateCachedFavoriteStatus(gameID int64, status string) {
	a.torrentMu.Lock()
	if a.torrentCacheValid && a.torrentCacheByID != nil {
		if idx, ok := a.torrentCacheByID[gameID]; ok && idx >= 0 && idx < len(a.torrentCache) {
			a.torrentCache[idx].FavoriteStatus = status
		}
	}
	a.torrentMu.Unlock()

	a.catalogMu.Lock()
	if a.catalogCacheValid {
		for i := range a.catalogCache {
			item := &a.catalogCache[i]
			if item.ID == gameID {
				item.FavoriteStatus = status
				continue
			}
			for _, v := range item.Variants {
				if v.ID == gameID {
					item.FavoriteStatus = status
					break
				}
			}
		}
	}
	a.catalogMu.Unlock()
	a.patchQueryIndexesFavorite(gameID, status)
}

func (a *App) updateCachedReviewSummary(appID int, desc string, pct, tot int) {
	if appID <= 0 {
		return
	}
	a.torrentMu.Lock()
	if a.torrentCacheValid && a.torrentCacheByAppID != nil {
		if indices, ok := a.torrentCacheByAppID[appID]; ok {
			for _, idx := range indices {
				if idx >= 0 && idx < len(a.torrentCache) {
					a.torrentCache[idx].ReviewScoreDesc = desc
					a.torrentCache[idx].ReviewPercent = pct
					a.torrentCache[idx].TotalReviews = tot
				}
			}
		}
	}
	a.torrentMu.Unlock()

	a.catalogMu.Lock()
	if a.catalogCacheValid {
		for i := range a.catalogCache {
			if a.catalogCache[i].SteamAppID == appID {
				a.catalogCache[i].ReviewScoreDesc = desc
				a.catalogCache[i].ReviewPercent = pct
				a.catalogCache[i].TotalReviews = tot
			}
		}
	}
	a.catalogMu.Unlock()
	a.patchQueryIndexesReview(appID, desc, pct, tot)
}
