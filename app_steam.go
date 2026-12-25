package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"gamevault/pkg/community"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/metadata"
	"gamevault/pkg/remote"
	"gamevault/pkg/steam"
)

// AddGameToSteam adds or updates a favorite game shortcut in Steam library with covers, banner, hero, logo
func (a *App) AddGameToSteam(gameID int64) (*steam.SteamExportResult, error) {
	if a.steamManager == nil {
		a.steamManager = steam.NewManager()
	}

	game, err := a.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return nil, fmt.Errorf("игра не найдена: %w", err)
	}

	exePath, launchArgs, _ := a.db.GetFavoriteLaunchConfig(gameID)

	// If no custom exe is set, check if we can find one automatically from local path
	if exePath == "" {
		candidates, err := a.FindGameExecutables(gameID)
		if err == nil && len(candidates) > 0 {
			exePath = candidates[0]
		}
	}

	if exePath == "" {
		return nil, fmt.Errorf("для добавления в Steam необходимо указать исполняемый файл (.exe) в настройках игры")
	}

	details, _ := a.GetGamePageDetails(gameID)

	// Clean title for Steam display: prioritize official Steam metadata title
	cleanTitle := a.resolveGameSteamTitle(game)
	if details != nil {
		dSteamTitle := strings.TrimSpace(details.Game.SteamTitle)
		if dSteamTitle != "" && !strings.HasPrefix(strings.ToLower(dSteamTitle), "steam app ") {
			cleanTitle = cleanSteamTitle(dSteamTitle)
		}
	}
	if cleanTitle == "" {
		cleanTitle = cleanSteamTitle(game.RawName)
	}

	// Artwork URLs
	coverURL := game.CapsuleImage
	heroURL := game.BackgroundImage
	bannerURL := game.HeaderImage
	var logoURL string
	if details != nil {
		logoURL = details.LogoURL
		if details.BannerURL != "" {
			bannerURL = details.BannerURL
		}
		if details.CoverURL != "" {
			coverURL = details.CoverURL
		}
		if details.BackgroundURL != "" {
			heroURL = details.BackgroundURL
		}
	}

	// Fallback to official Steam CDN if steamAppId > 0
	if game.SteamAppID > 0 {
		if coverURL == "" {
			coverURL = fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900_2x.jpg", game.SteamAppID)
		}
		if heroURL == "" {
			heroURL = fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/library_hero.jpg", game.SteamAppID)
		}
		if logoURL == "" {
			logoURL = fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/logo.png", game.SteamAppID)
		}
		if bannerURL == "" {
			bannerURL = fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", game.SteamAppID)
		}
	}

	req := steam.AddShortcutRequest{
		AppName:       cleanTitle,
		ExePath:       exePath,
		LaunchOptions: launchArgs,
		CoverURL:      coverURL,
		HeroURL:       heroURL,
		LogoURL:       logoURL,
		BannerURL:     bannerURL,
		Tags:          []string{"Ducke"},
	}

	if len(game.Genres) > 0 {
		req.Tags = append(req.Tags, game.Genres...)
	}

	return a.steamManager.AddOrUpdateGame(req)
}

// CheckGameInSteam checks if the game is already in user's Steam library
func (a *App) CheckGameInSteam(gameID int64) (bool, error) {
	if a.steamManager == nil {
		a.steamManager = steam.NewManager()
	}

	game, err := a.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return false, err
	}

	exePath, _, _ := a.db.GetFavoriteLaunchConfig(gameID)
	cleanTitle := a.resolveGameSteamTitle(game)

	inSteam, _, err := a.steamManager.IsGameInSteam(cleanTitle, exePath)
	return inSteam, err
}

// RemoveGameFromSteam removes game shortcut and artwork from user's Steam library
func (a *App) RemoveGameFromSteam(gameID int64) error {
	if a.steamManager == nil {
		a.steamManager = steam.NewManager()
	}

	game, err := a.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return err
	}

	exePath, _, _ := a.db.GetFavoriteLaunchConfig(gameID)
	cleanTitle := a.resolveGameSteamTitle(game)

	inSteam, appID, err := a.steamManager.IsGameInSteam(cleanTitle, exePath)
	if err != nil || !inSteam {
		return err
	}

	return a.steamManager.RemoveGameShortcut(appID)
}

var (
	rxSpacedAbbr7  = regexp.MustCompile(`\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b`)
	rxSpacedAbbr6  = regexp.MustCompile(`\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b`)
	rxSpacedAbbr5  = regexp.MustCompile(`\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b`)
	rxSpacedAbbr4  = regexp.MustCompile(`\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b`)
	rxSpacedAbbr3  = regexp.MustCompile(`\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b`)

	rxAllBrackets  = regexp.MustCompile(`\[[^\]]*\]`)
	rxParenYears   = regexp.MustCompile(`\(\s*\d{4}(?:\s*[-–—/]\s*\d{4})?\s*\)`)
	rxParenTags    = regexp.MustCompile(`(?i)\((?:repack|rip|версия|от|by|portable|gog|pc|v\s*\d|build|update|patch|hotfix|[\d.,\s/\\+-]+)[^\)]*\)`)
	rxEmptyParens  = regexp.MustCompile(`\(\s*\)`)
	rxVersionTag   = regexp.MustCompile(`(?i)\b(?:v\s*\d+([._\s]\d+)*|build\s*\d+|patch\s*\d+|update\s*\d*|hotfix)\b`)
	rxStandalone   = regexp.MustCompile(`(?i)\b(repack|репак|rip|рип|portable|unpacked|steamrip|gog|xatab|fitgirl|dodi|decepticon|elamigos|codex|empress|multi\d*)\b`)
	rxTrailingPC   = regexp.MustCompile(`(?i)\s*\b(pc|mac|linux|win|windows)\s*$`)
	rxTrailingSize = regexp.MustCompile(`(?i)(?:[\s\-_]+)?(?:\[|\()?(\d+([.,]\d+)?\s*(?:gb|mb|tb|гб|мб|тб|g|m|t))(?:\)|\])?$`)
	rxMultiSpace   = regexp.MustCompile(`\s+`)
)

func cleanSteamTitle(rawTitle string) string {
	if rawTitle == "" {
		return ""
	}
	s := strings.TrimSpace(rawTitle)

	// 1. Spaced abbreviations like S T A L K E R
	s = rxSpacedAbbr7.ReplaceAllString(s, "$1.$2.$3.$4.$5.$6.$7.")
	s = rxSpacedAbbr6.ReplaceAllString(s, "$1.$2.$3.$4.$5.$6.")
	s = rxSpacedAbbr5.ReplaceAllString(s, "$1.$2.$3.$4.$5.")
	s = rxSpacedAbbr4.ReplaceAllString(s, "$1.$2.$3.$4.")
	s = rxSpacedAbbr3.ReplaceAllString(s, "$1.$2.$3.")

	// 2. Strip all square brackets [ ... ] (e.g. [DL], [В разработке], [P], [RUS / ENG], [v1.2])
	s = rxAllBrackets.ReplaceAllString(s, " ")

	// 3. Strip years in parentheses (2019) or (2003-2020)
	s = rxParenYears.ReplaceAllString(s, " ")

	// 4. Strip release notes in parentheses (repack by ...)
	s = rxParenTags.ReplaceAllString(s, " ")

	// 5. Dual titles (e.g. "Game / Игра") - done after stripping brackets so brackets with slashes don't break
	if strings.Contains(s, " / ") {
		parts := strings.Split(s, " / ")
		if len(parts) >= 2 && len(strings.TrimSpace(parts[0])) >= 3 {
			s = parts[0]
		}
	} else if strings.Contains(s, " | ") {
		parts := strings.Split(s, " | ")
		if len(parts) >= 2 && len(strings.TrimSpace(parts[0])) >= 3 {
			s = parts[0]
		}
	}

	// 6. Strip version markers (v 1 3 3, build 1234, etc.)
	s = rxVersionTag.ReplaceAllString(s, " ")

	// 7. Strip standalone release words (RePack, portable, etc.)
	s = rxStandalone.ReplaceAllString(s, " ")

	// 8. Strip trailing platform markers (PC, Linux, Windows) and sizes
	s = rxTrailingPC.ReplaceAllString(s, " ")
	s = rxTrailingSize.ReplaceAllString(s, " ")

	// 9. Strip any emptied parentheses left after stripping versions/tags
	s = rxEmptyParens.ReplaceAllString(s, " ")

	// 10. Strip curly braces and boundary separators
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	s = strings.Trim(s, " -_:/\\")

	s = rxMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func (a *App) resolveGameSteamTitle(game *database.GameEntity) string {
	if game == nil {
		return ""
	}
	steamTitle := strings.TrimSpace(game.SteamTitle)
	if steamTitle != "" && !strings.HasPrefix(strings.ToLower(steamTitle), "steam app ") {
		return cleanSteamTitle(steamTitle)
	}

	raw := strings.TrimSpace(game.CleanTitle)
	if raw == "" {
		raw = strings.TrimSpace(game.RawName)
	}
	return cleanSteamTitle(raw)
}

func (a *App) UpdateSteamAppID(gameID int64, appID int) error {
	if appID > 0 {
		_, _ = a.steamService.FetchAppDetailsPriority(appID)
		if err := a.db.SetGameAppID(gameID, appID); err != nil {
			return err
		}
	} else {
		if err := a.db.ResetGameMetadata(gameID); err != nil {
			return err
		}
	}

	a.db.InvalidateLibraryMatcher()
	if game, err := a.db.GetGameByID(gameID); err == nil && game != nil {
		a.updateAllCachedGameItems(game)
		a.emitEvent("game:enriched", game)
	}
	return nil
}

func (a *App) ResetGameMetadata(gameID int64) error {
	if err := a.db.ResetGameMetadata(gameID); err != nil {
		return err
	}
	a.db.InvalidateLibraryMatcher()
	if game, err := a.db.GetGameByID(gameID); err == nil && game != nil {
		a.updateAllCachedGameItems(game)
		a.emitEvent("game:enriched", game)
	}
	return nil
}

func (a *App) EnrichGameNow(gameID int64) (*database.GameEntity, error) {
	game, err := a.steamService.EnrichGame(gameID)
	if err == nil && game != nil {
		a.db.InvalidateLibraryMatcher()
		a.updateAllCachedGameItems(game)
		a.emitEvent("game:enriched", game)
	}
	return game, err
}

func (a *App) GetMetadataProgress() metadata.MetadataProgress {
	if a.steamService == nil {
		return metadata.MetadataProgress{}
	}
	return a.steamService.GetProgress()
}

func (a *App) SearchSteamCandidates(query string) ([]metadata.SteamCandidate, error) {
	return a.steamService.SearchSteamCandidates(query)
}

// GetGameMovies retrieves fresh trailers (including modern HLS streams) for a given Steam AppID
func (a *App) GetGameMovies(appID int) ([]database.SteamMovie, error) {
	if appID <= 0 || a.steamService == nil {
		return []database.SteamMovie{}, nil
	}
	return a.steamService.FetchAppMoviesPriority(appID)
}

// GetSteamReviews fetches depersonalized community reviews from Steam's official API
func (a *App) GetSteamReviews(appID int, cursor string, language string) (*metadata.SteamReviewsResponse, error) {
	if a.steamService == nil {
		return &metadata.SteamReviewsResponse{Reviews: []metadata.SteamAnonymizedReview{}, HasMore: false}, nil
	}
	return a.steamService.FetchReviews(appID, cursor, language)
}

type SteamSearchResult struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func (a *App) SearchSteam(query string) ([]SteamSearchResult, error) {
	appID, name, err := a.steamService.SearchGame(query)
	if err != nil {
		return nil, err
	}
	if appID == 0 {
		return []SteamSearchResult{}, nil
	}
	return []SteamSearchResult{
		{ID: appID, Name: name},
	}, nil
}

// ResolveGameCover looks up a vertical 600x900 cover on SteamGridDB for games where Steam portrait cover is missing
func (a *App) ResolveGameCover(gameID int64, title string, steamAppID int) (string, error) {
	if a.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	coverURL, err := a.steamService.GetSteamGridCover(cleanTitle)
	if (err != nil || coverURL == "") && cleanTitle != title {
		coverURL, err = a.steamService.GetSteamGridCover(title)
	}
	if err != nil || coverURL == "" {
		return "", err
	}

	// Update in database cache if steamAppID is valid
	if steamAppID != 0 && a.db != nil {
		_ = a.db.UpdateSteamMetadataCover(steamAppID, coverURL)
	}

	return coverURL, nil
}

// ResolveGameBanner returns a landscape or portrait banner/cover for download cards
func (a *App) ResolveGameBanner(gameID int64, title string, steamAppID int) (string, error) {
	if a.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	bannerURL, err := a.steamService.GetSteamGridBanner(cleanTitle)
	if (err != nil || bannerURL == "") && cleanTitle != title {
		bannerURL, err = a.steamService.GetSteamGridBanner(title)
	}
	if err == nil && bannerURL != "" {
		return bannerURL, nil
	}

	// Fallback to portrait cover
	return a.ResolveGameCover(gameID, title, steamAppID)
}

// ResolveGameLogo returns a transparent logo from SteamGridDB or Steam for the given game
func (a *App) ResolveGameLogo(gameID int64, title string, steamAppID int) (string, error) {
	if a.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	// 1. Try SteamGridDB logo first (SteamGridDB logos are high quality, transparent PNGs)
	logoURL, err := a.steamService.GetSteamGridLogo(cleanTitle)
	if (err != nil || logoURL == "") && cleanTitle != title {
		logoURL, err = a.steamService.GetSteamGridLogo(title)
	}
	if err == nil && logoURL != "" {
		return logoURL, nil
	}

	// 2. If steamAppID is present, fallback to Steam store logo
	if steamAppID > 0 {
		steamLogo := fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/logo.png", steamAppID)
		return steamLogo, nil
	}

	return "", fmt.Errorf("no logo found for %q", title)
}

// GetMetadataStatus returns detailed background metadata sync status, DB coverage, and recent activity.
func (a *App) GetMetadataStatus() metadata.MetadataDetailedStatus {
	if a.steamService == nil {
		return metadata.MetadataDetailedStatus{RecentItems: []metadata.MetadataRecentItem{}}
	}
	return a.steamService.GetDetailedStatus()
}

// PauseMetadataSync pauses background metadata enrichment workers.
func (a *App) PauseMetadataSync() metadata.MetadataProgress {
	if a.steamService == nil {
		return metadata.MetadataProgress{}
	}
	return a.steamService.PauseEnrichment()
}

// ResumeMetadataSync resumes paused background metadata enrichment (starting workers if stopped).
func (a *App) ResumeMetadataSync() metadata.MetadataProgress {
	if a.steamService == nil {
		return metadata.MetadataProgress{}
	}
	p := a.steamService.ResumeEnrichment()
	if !a.steamService.IsEnriching() {
		a.triggerBackgroundEnrichment()
	}
	return p
}

// StartMetadataSync clears transient backoffs, unpauses, and ensures background metadata sync is running.
func (a *App) StartMetadataSync() metadata.MetadataProgress {
	if a.steamService == nil {
		return metadata.MetadataProgress{}
	}
	a.steamService.ClearBackoff()
	a.steamService.ResumeEnrichment()
	a.triggerBackgroundEnrichment()
	return a.steamService.GetProgress()
}

// StopMetadataSync stops background metadata enrichment workers.
func (a *App) StopMetadataSync() metadata.MetadataProgress {
	if a.steamService == nil {
		return metadata.MetadataProgress{}
	}
	a.steamService.StopBackgroundEnrichment()
	return a.steamService.GetProgress()
}

// RetryFailedMetadata clears backoff/memory caches, resets unmatched games, and starts sync.
func (a *App) RetryFailedMetadata() (int64, error) {
	if a.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if a.steamService != nil {
		a.steamService.ClearMemoryCache()
		a.steamService.ResumeEnrichment()
	}
	resetCount, err := a.db.ResetUnmatchedGames()
	if err != nil {
		return 0, err
	}
	a.invalidateTorrentCache()
	a.invalidateCatalogCache()
	a.triggerBackgroundEnrichment()
	return resetCount, nil
}

// ClearMetadataCache resets unmatched and purged metadata cache
func (a *App) ClearMetadataCache() (int, error) {
	if a.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if a.steamService != nil {
		a.steamService.ClearMemoryCache()
		a.steamService.ResumeEnrichment()
	}
	purged, err := a.db.PurgeMismatchedMetadata(metadata.CalculateTitleSimilarity, 0.70)
	resetCount, _ := a.db.ResetUnmatchedGames()
	_, _ = a.db.SyncDuplicateGamesMetadata()
	a.invalidateTorrentCache()
	a.invalidateCatalogCache()
	a.triggerBackgroundEnrichment()
	return purged + int(resetCount), err
}

// ExportMetadataDatabase exports all cached metadata and title mappings to a .json.gz or .json file.
func (a *App) ExportMetadataDatabase(targetPath string) (*database.MetadataExportResult, error) {
	if a.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(targetPath) == "" {
		defaultFilename := fmt.Sprintf("ducke_metadata_%s.json.gz", time.Now().Format("20060102_150405"))
		chosenPath, err := a.saveFileDialog(
			"Экспорт базы метаданных",
			defaultFilename,
			fileFilter{DisplayName: "Сжатая база Ducke (*.json.gz)", Pattern: "*.json.gz;*.gz"},
			fileFilter{DisplayName: "JSON файл (*.json)", Pattern: "*.json"},
			fileFilter{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
		)
		if err != nil {
			return nil, err
		}
		if chosenPath == "" {
			return &database.MetadataExportResult{Cancelled: true}, nil
		}
		targetPath = chosenPath
	}
	return a.db.ExportMetadataToFile(targetPath)
}

// ImportMetadataDatabase imports a metadata database file (.json.gz or .json) and links matching games.
func (a *App) ImportMetadataDatabase(sourcePath string) (*database.MetadataImportResult, error) {
	if a.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(sourcePath) == "" {
		chosenPath, err := a.openFileDialog(
			"Импорт базы метаданных",
			"",
			fileFilter{DisplayName: "База метаданных Ducke (*.json.gz;*.json)", Pattern: "*.json.gz;*.gz;*.json"},
			fileFilter{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
		)
		if err != nil {
			return nil, err
		}
		if chosenPath == "" {
			return &database.MetadataImportResult{Cancelled: true}, nil
		}
		sourcePath = chosenPath
	}

	res, err := a.db.ImportMetadataFromFile(sourcePath)
	if err != nil {
		return nil, err
	}

	if a.steamService != nil {
		a.steamService.ClearMemoryCache()
	}
	a.invalidateTorrentCache()
	a.invalidateCatalogCache()
	a.emitEvent("torrents:updated", nil)
	return res, nil
}

// MetadataRoomOption describes a joined community room selectable in trust settings.
type MetadataRoomOption struct {
	RoomID   string `json:"roomId"`
	Title    string `json:"title"`
	IsPublic bool   `json:"isPublic"`
}

// MetadataP2PStatus aggregates P2P metadata settings, live counters, disk cache usage, and eligible peers.
type MetadataP2PStatus struct {
	Settings            config.MetadataP2PSettings `json:"settings"`
	Stats               community.MetadataP2PStats `json:"stats"`
	CacheStats          metadata.ImageCacheStats   `json:"cacheStats"`
	OnlineEligiblePeers int                        `json:"onlineEligiblePeers"`
	Rooms               []MetadataRoomOption       `json:"rooms"`
}

// GetMetadataP2PStatus returns current P2P metadata/cache settings, counters, and disk cache usage.
func (a *App) GetMetadataP2PStatus() MetadataP2PStatus {
	out := MetadataP2PStatus{
		Rooms: make([]MetadataRoomOption, 0),
	}
	if a.cfgManager != nil {
		out.Settings = a.cfgManager.GetSettings().MetadataP2P
	}
	if a.steamImageCache != nil {
		out.CacheStats = a.steamImageCache.Stats()
	}
	if a.community != nil {
		out.Stats = a.community.GetMetadataP2PStats()
		out.OnlineEligiblePeers = a.community.OnlineEligibleMetadataPeers()
		if rooms, err := a.community.GetRooms(); err == nil {
			for _, r := range rooms {
				out.Rooms = append(out.Rooms, MetadataRoomOption{
					RoomID:   r.RoomID,
					Title:    r.Title,
					IsPublic: r.IsPublic,
				})
			}
		}
	}
	return out
}

// UpdateMetadataP2PSettings persists P2P metadata/cache exchange settings and updates the disk cache quota live.
func (a *App) UpdateMetadataP2PSettings(cfg config.MetadataP2PSettings) error {
	if a.cfgManager == nil {
		return fmt.Errorf("config manager not initialized")
	}
	if err := a.cfgManager.UpdateMetadataP2PSettings(cfg); err != nil {
		return err
	}
	updated := a.cfgManager.GetSettings().MetadataP2P
	if a.steamImageCache != nil {
		a.steamImageCache.SetMaxSizeMB(updated.ImageCacheMaxMB)
	}
	a.emitEvent("settings:updated", a.cfgManager.GetSettings())
	return nil
}

// ClearSteamImageCache removes all locally cached Steam/SteamGridDB images from SQLite and disk.
func (a *App) ClearSteamImageCache() error {
	if a.steamImageCache == nil {
		return fmt.Errorf("image cache not initialized")
	}
	return a.steamImageCache.ClearAll()
}

// TriggerCommunityMetadataSync triggers an immediate hybrid sync pass across eligible online community peers.
func (a *App) TriggerCommunityMetadataSync() error {
	if a.community == nil {
		return fmt.Errorf("community service not initialized")
	}
	a.community.TriggerMetadataSync()
	return nil
}
