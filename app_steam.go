package main

import (
	"gamevault/pkg/appevents"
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

// SteamAPI exposes SteamAPI RPC methods as a Wails v3 service.
type SteamAPI struct {
	app *App
}

func NewSteamAPI(app *App) *SteamAPI {
	return &SteamAPI{app: app}
}

// AddGameToSteam adds or updates a favorite game shortcut in Steam library with covers, banner, hero, logo
func (s *SteamAPI) AddGameToSteam(gameID int64) (*steam.SteamExportResult, error) {
	if s.app.steamManager == nil {
		s.app.steamManager = steam.NewManager()
	}

	game, err := s.app.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return nil, fmt.Errorf("игра не найдена: %w", err)
	}

	exePath, launchArgs, _ := s.app.db.GetFavoriteLaunchConfig(gameID)

	// If no custom exe is set, check if we can find one automatically from local path
	if exePath == "" {
		candidates, err := s.app.FindGameExecutables(gameID)
		if err == nil && len(candidates) > 0 {
			exePath = candidates[0]
		}
	}

	if exePath == "" {
		return nil, fmt.Errorf("для добавления в Steam необходимо указать исполняемый файл (.exe) в настройках игры")
	}

	details, _ := s.app.GetGamePageDetails(gameID)

	// Clean title for Steam display: prioritize official Steam metadata title
	cleanTitle := s.app.resolveGameSteamTitle(game)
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

	return s.app.steamManager.AddOrUpdateGame(req)
}

// CheckGameInSteam checks if the game is already in user's Steam library
func (s *SteamAPI) CheckGameInSteam(gameID int64) (bool, error) {
	if s.app.steamManager == nil {
		s.app.steamManager = steam.NewManager()
	}

	game, err := s.app.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return false, err
	}

	exePath, _, _ := s.app.db.GetFavoriteLaunchConfig(gameID)
	cleanTitle := s.app.resolveGameSteamTitle(game)

	inSteam, _, err := s.app.steamManager.IsGameInSteam(cleanTitle, exePath)
	return inSteam, err
}

// RemoveGameFromSteam removes game shortcut and artwork from user's Steam library
func (s *SteamAPI) RemoveGameFromSteam(gameID int64) error {
	if s.app.steamManager == nil {
		s.app.steamManager = steam.NewManager()
	}

	game, err := s.app.db.GetGameByID(gameID)
	if err != nil || game == nil {
		return err
	}

	exePath, _, _ := s.app.db.GetFavoriteLaunchConfig(gameID)
	cleanTitle := s.app.resolveGameSteamTitle(game)

	inSteam, appID, err := s.app.steamManager.IsGameInSteam(cleanTitle, exePath)
	if err != nil || !inSteam {
		return err
	}

	return s.app.steamManager.RemoveGameShortcut(appID)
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

func (s *SteamAPI) UpdateSteamAppID(gameID int64, appID int) error {
	if appID > 0 {
		_, _ = s.app.steamService.FetchAppDetailsPriority(appID)
		if err := s.app.db.SetGameAppID(gameID, appID); err != nil {
			return err
		}
	} else {
		if err := s.app.db.ResetGameMetadata(gameID); err != nil {
			return err
		}
	}

	s.app.db.InvalidateLibraryMatcher()
	if game, err := s.app.db.GetGameByID(gameID); err == nil && game != nil {
		s.app.updateAllCachedGameItems(game)
		s.app.emitEvent(appevents.GameEnriched, game)
	}
	return nil
}

func (s *SteamAPI) ResetGameMetadata(gameID int64) error {
	if err := s.app.db.ResetGameMetadata(gameID); err != nil {
		return err
	}
	s.app.db.InvalidateLibraryMatcher()
	if game, err := s.app.db.GetGameByID(gameID); err == nil && game != nil {
		s.app.updateAllCachedGameItems(game)
		s.app.emitEvent(appevents.GameEnriched, game)
	}
	return nil
}

func (s *SteamAPI) EnrichGameNow(gameID int64) (*database.GameEntity, error) {
	game, err := s.app.steamService.EnrichGame(gameID)
	if err == nil && game != nil {
		s.app.db.InvalidateLibraryMatcher()
		s.app.updateAllCachedGameItems(game)
		s.app.emitEvent(appevents.GameEnriched, game)
	}
	return game, err
}

func (s *SteamAPI) GetMetadataProgress() metadata.MetadataProgress {
	if s.app.steamService == nil {
		return metadata.MetadataProgress{}
	}
	return s.app.steamService.GetProgress()
}

func (s *SteamAPI) SearchSteamCandidates(query string) ([]metadata.SteamCandidate, error) {
	return s.app.steamService.SearchSteamCandidates(query)
}

// GetGameMovies retrieves fresh trailers (including modern HLS streams) for a given Steam AppID
func (s *SteamAPI) GetGameMovies(appID int) ([]database.SteamMovie, error) {
	if appID <= 0 || s.app.steamService == nil {
		return []database.SteamMovie{}, nil
	}
	return s.app.steamService.FetchAppMoviesPriority(appID)
}

// GetSteamReviews fetches depersonalized community reviews from Steam's official API
func (s *SteamAPI) GetSteamReviews(appID int, cursor string, language string) (*metadata.SteamReviewsResponse, error) {
	if s.app.steamService == nil {
		return &metadata.SteamReviewsResponse{Reviews: []metadata.SteamAnonymizedReview{}, HasMore: false}, nil
	}
	return s.app.steamService.FetchReviews(appID, cursor, language)
}

type SteamSearchResult struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func (s *SteamAPI) SearchSteam(query string) ([]SteamSearchResult, error) {
	appID, name, err := s.app.steamService.SearchGame(query)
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
func (s *SteamAPI) ResolveGameCover(gameID int64, title string, steamAppID int) (string, error) {
	if s.app.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	coverURL, err := s.app.steamService.GetSteamGridCover(cleanTitle)
	if (err != nil || coverURL == "") && cleanTitle != title {
		coverURL, err = s.app.steamService.GetSteamGridCover(title)
	}
	if err != nil || coverURL == "" {
		return "", err
	}

	// Update in database cache if steamAppID is valid
	if steamAppID != 0 && s.app.db != nil {
		_ = s.app.db.UpdateSteamMetadataCover(steamAppID, coverURL)
	}

	return coverURL, nil
}

// ResolveGameBanner returns a landscape or portrait banner/cover for download cards
func (s *SteamAPI) ResolveGameBanner(gameID int64, title string, steamAppID int) (string, error) {
	if s.app.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	bannerURL, err := s.app.steamService.GetSteamGridBanner(cleanTitle)
	if (err != nil || bannerURL == "") && cleanTitle != title {
		bannerURL, err = s.app.steamService.GetSteamGridBanner(title)
	}
	if err == nil && bannerURL != "" {
		return bannerURL, nil
	}

	// Fallback to portrait cover
	return s.ResolveGameCover(gameID, title, steamAppID)
}

// ResolveGameLogo returns a transparent logo from SteamGridDB or Steam for the given game
func (s *SteamAPI) ResolveGameLogo(gameID int64, title string, steamAppID int) (string, error) {
	if s.app.steamService == nil {
		return "", fmt.Errorf("steam service not initialized")
	}

	cleanTitle := remote.SanitizeForSteamSearch(title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}

	// 1. Try SteamGridDB logo first (SteamGridDB logos are high quality, transparent PNGs)
	logoURL, err := s.app.steamService.GetSteamGridLogo(cleanTitle)
	if (err != nil || logoURL == "") && cleanTitle != title {
		logoURL, err = s.app.steamService.GetSteamGridLogo(title)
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
func (s *SteamAPI) GetMetadataStatus() metadata.MetadataDetailedStatus {
	if s.app.steamService == nil {
		return metadata.MetadataDetailedStatus{RecentItems: []metadata.MetadataRecentItem{}}
	}
	return s.app.steamService.GetDetailedStatus()
}

// PauseMetadataSync pauses background metadata enrichment workers.
func (s *SteamAPI) PauseMetadataSync() metadata.MetadataProgress {
	if s.app.steamService == nil {
		return metadata.MetadataProgress{}
	}
	return s.app.steamService.PauseEnrichment()
}

// ResumeMetadataSync resumes paused background metadata enrichment (starting workers if stopped).
func (s *SteamAPI) ResumeMetadataSync() metadata.MetadataProgress {
	if s.app.steamService == nil {
		return metadata.MetadataProgress{}
	}
	p := s.app.steamService.ResumeEnrichment()
	if !s.app.steamService.IsEnriching() {
		s.app.triggerBackgroundEnrichment()
	}
	return p
}

// StartMetadataSync clears transient backoffs, unpauses, and ensures background metadata sync is running.
func (s *SteamAPI) StartMetadataSync() metadata.MetadataProgress {
	if s.app.steamService == nil {
		return metadata.MetadataProgress{}
	}
	s.app.steamService.ClearBackoff()
	s.app.steamService.ResumeEnrichment()
	s.app.triggerBackgroundEnrichment()
	return s.app.steamService.GetProgress()
}

// StopMetadataSync stops background metadata enrichment workers.
func (s *SteamAPI) StopMetadataSync() metadata.MetadataProgress {
	if s.app.steamService == nil {
		return metadata.MetadataProgress{}
	}
	s.app.steamService.StopBackgroundEnrichment()
	return s.app.steamService.GetProgress()
}

// RetryFailedMetadata clears backoff/memory caches, resets unmatched games, and starts sync.
func (s *SteamAPI) RetryFailedMetadata() (int64, error) {
	if s.app.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if s.app.steamService != nil {
		s.app.steamService.ClearMemoryCache()
		s.app.steamService.ResumeEnrichment()
	}
	resetCount, err := s.app.db.ResetUnmatchedGames()
	if err != nil {
		return 0, err
	}
	s.app.invalidateTorrentCache()
	s.app.invalidateCatalogCache()
	s.app.triggerBackgroundEnrichment()
	return resetCount, nil
}

// ClearMetadataCache resets unmatched and purged metadata cache
func (s *SteamAPI) ClearMetadataCache() (int, error) {
	if s.app.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if s.app.steamService != nil {
		s.app.steamService.ClearMemoryCache()
		s.app.steamService.ResumeEnrichment()
	}
	purged, err := s.app.db.PurgeMismatchedMetadata(metadata.CalculateTitleSimilarity, 0.70)
	resetCount, _ := s.app.db.ResetUnmatchedGames()
	_, _ = s.app.db.SyncDuplicateGamesMetadata()
	s.app.invalidateTorrentCache()
	s.app.invalidateCatalogCache()
	s.app.triggerBackgroundEnrichment()
	return purged + int(resetCount), err
}

// ExportMetadataDatabase exports all cached metadata and title mappings to a .json.gz or .json file.
func (s *SteamAPI) ExportMetadataDatabase(targetPath string) (*database.MetadataExportResult, error) {
	if s.app.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(targetPath) == "" {
		defaultFilename := fmt.Sprintf("ducke_metadata_%s.json.gz", time.Now().Format("20060102_150405"))
		chosenPath, err := s.app.saveFileDialog(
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
	return s.app.db.ExportMetadataToFile(targetPath)
}

// ImportMetadataDatabase imports a metadata database file (.json.gz or .json) and links matching games.
func (s *SteamAPI) ImportMetadataDatabase(sourcePath string) (*database.MetadataImportResult, error) {
	if s.app.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(sourcePath) == "" {
		chosenPath, err := s.app.openFileDialog(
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

	res, err := s.app.db.ImportMetadataFromFile(sourcePath)
	if err != nil {
		return nil, err
	}

	if s.app.steamService != nil {
		s.app.steamService.ClearMemoryCache()
	}
	s.app.invalidateTorrentCache()
	s.app.invalidateCatalogCache()
	s.app.emitEvent(appevents.TorrentsUpdated, nil)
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
func (s *SteamAPI) GetMetadataP2PStatus() MetadataP2PStatus {
	out := MetadataP2PStatus{
		Rooms: make([]MetadataRoomOption, 0),
	}
	if s.app.cfgManager != nil {
		out.Settings = s.app.cfgManager.GetSettings().MetadataP2P
	}
	if s.app.steamImageCache != nil {
		out.CacheStats = s.app.steamImageCache.Stats()
	}
	if s.app.community != nil {
		out.Stats = s.app.community.GetMetadataP2PStats()
		out.OnlineEligiblePeers = s.app.community.OnlineEligibleMetadataPeers()
		if rooms, err := s.app.community.GetRooms(); err == nil {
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
func (s *SteamAPI) UpdateMetadataP2PSettings(cfg config.MetadataP2PSettings) error {
	if s.app.cfgManager == nil {
		return fmt.Errorf("config manager not initialized")
	}
	if err := s.app.cfgManager.UpdateMetadataP2PSettings(cfg); err != nil {
		return err
	}
	updated := s.app.cfgManager.GetSettings().MetadataP2P
	if s.app.steamImageCache != nil {
		s.app.steamImageCache.SetMaxSizeMB(updated.ImageCacheMaxMB)
	}
	s.app.emitEvent(appevents.SettingsUpdated, s.app.cfgManager.GetSettings())
	return nil
}

// ClearSteamImageCache removes all locally cached Steam/SteamGridDB images from SQLite and disk.
func (s *SteamAPI) ClearSteamImageCache() error {
	if s.app.steamImageCache == nil {
		return fmt.Errorf("image cache not initialized")
	}
	return s.app.steamImageCache.ClearAll()
}

// TriggerCommunityMetadataSync triggers an immediate hybrid sync pass across eligible online community peers.
func (s *SteamAPI) TriggerCommunityMetadataSync() error {
	if s.app.community == nil {
		return fmt.Errorf("community service not initialized")
	}
	s.app.community.TriggerMetadataSync()
	return nil
}

