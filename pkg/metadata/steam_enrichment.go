package metadata

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/database"
	"gamevault/pkg/remote"
)

func (s *SteamService) applySGDBFallbackUnmatched(ctx context.Context, gameID int64, searchTerm string, onGameUpdated func(gameID int64, appID int)) (bool, int) {
	if s.isCommunityOnly() {
		return false, 0
	}
	if s.sgdb == nil || strings.TrimSpace(searchTerm) == "" {
		return false, 0
	}
	sgdbAssets, err := s.sgdb.FindAssetsForGameCtx(ctx, searchTerm)
	if err != nil || sgdbAssets == nil {
		return false, 0
	}
	sgdbAppID := -sgdbAssets.GameID
	meta := database.SteamMetadata{
		AppID:           sgdbAppID,
		Title:           sgdbAssets.GameTitle,
		CapsuleImage:    sgdbAssets.CoverURL,
		BackgroundImage: sgdbAssets.BackgroundURL,
		HeaderImage:     sgdbAssets.HeaderURL,
		IconURL:         sgdbAssets.IconURL,
		ReleaseDate:     sgdbAssets.ReleaseDate,
		CachedAt:        time.Now().Unix(),
	}
	_ = s.db.SaveSteamMetadata(meta)
	_ = s.db.SetGameAppID(gameID, sgdbAppID)
	if onGameUpdated != nil {
		onGameUpdated(gameID, sgdbAppID)
	}
	return true, sgdbAppID
}

// EnrichGame provides on-demand instant enrichment for a single game.
func (s *SteamService) EnrichGame(gameID int64) (*database.GameEntity, error) {
	ctx := context.Background()
	game, err := s.db.GetGameByID(gameID)
	if err != nil {
		return nil, err
	}
	if game == nil {
		return nil, fmt.Errorf("game %d not found", gameID)
	}

	targetAppID := game.SteamAppID
	searchTerm := game.SearchTitle
	if searchTerm == "" {
		searchTerm = game.CleanTitle
	}

	if targetAppID == 0 {
		query := searchTerm
		if sanitized := remote.SanitizeForSteamSearch(searchTerm); sanitized != "" {
			query = sanitized
		}
		if appID, _, searchErr := s.SearchGameCtx(ctx, query, true); searchErr == nil {
			targetAppID = appID
		} else if errors.Is(searchErr, ErrRateLimited) {
			return game, searchErr
		}
	}

	if targetAppID > 0 {
		meta, fetchErr := s.FetchAppDetailsCtx(ctx, targetAppID, true)
		if errors.Is(fetchErr, ErrRateLimited) {
			return game, fetchErr
		}
		if meta != nil && (meta.CapsuleImage == "" || IsHorizontalAsset(meta.CapsuleImage) || meta.BackgroundImage == "" || strings.Contains(meta.BackgroundImage, "page_bg_generated")) {
			if s.sgdb != nil && !s.isCommunityOnly() {
				sgdbTitle := searchTerm
				if meta.Title != "" {
					sgdbTitle = meta.Title
				}
				if sgdbAssets, err := s.sgdb.FindAssetsForGameCtx(ctx, sgdbTitle); err == nil && sgdbAssets != nil {
					updated := false
					if (meta.CapsuleImage == "" || IsHorizontalAsset(meta.CapsuleImage)) && sgdbAssets.CoverURL != "" {
						meta.CapsuleImage = sgdbAssets.CoverURL
						updated = true
					}
					if (meta.BackgroundImage == "" || strings.Contains(meta.BackgroundImage, "page_bg_generated")) && sgdbAssets.BackgroundURL != "" {
						meta.BackgroundImage = sgdbAssets.BackgroundURL
						updated = true
					}
					if meta.HeaderImage == "" && sgdbAssets.HeaderURL != "" {
						meta.HeaderImage = sgdbAssets.HeaderURL
						updated = true
					}
					if meta.IconURL == "" && sgdbAssets.IconURL != "" {
						meta.IconURL = sgdbAssets.IconURL
						updated = true
					}
					if updated {
						_ = s.db.SaveSteamMetadata(*meta)
					}
				}
			}
		}
		if meta != nil && meta.CapsuleImage == "" && meta.HeaderImage != "" {
			meta.CapsuleImage = meta.HeaderImage
			_ = s.db.SaveSteamMetadata(*meta)
		}
		_ = s.db.SetGameAppID(gameID, targetAppID)
		s.clearBackoff(gameID)
	} else {
		if matched, _ := s.applySGDBFallbackUnmatched(ctx, gameID, searchTerm, nil); !matched {
			_ = s.db.MarkGameSynced(gameID)
		}
	}

	return s.db.GetGameByID(gameID)
}

// enrichSingleGame enriches a single game with Steam/SteamGridDB metadata and persists it.
// Transient errors (network/timeout/429/5xx) trigger exponential in-memory backoff instead of writing 24h stubs.
func (s *SteamService) enrichSingleGame(ctx context.Context, game database.GameEntity, searchTerm string, onGameUpdated func(gameID int64, appID int)) {
	if ctx.Err() != nil {
		return
	}

	targetAppID := game.SteamAppID
	if targetAppID == 0 {
		query := searchTerm
		if sanitized := remote.SanitizeForSteamSearch(searchTerm); sanitized != "" {
			query = sanitized
		}
		appID, _, err := s.SearchGameCtx(ctx, query, false)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrCommunityOnlyMiss) {
				s.recordBackoff(game.ID)
				return
			}
			if isTransientError(err) {
				s.recordBackoff(game.ID)
				s.recordRecentItem(MetadataRecentItem{
					GameID:  game.ID,
					Title:   searchTerm,
					Status:  "backoff",
					Message: err.Error(),
				})
				return
			}
		} else {
			targetAppID = appID
		}
	}

	if ctx.Err() != nil {
		return
	}

	if targetAppID > 0 {
		details, err := s.FetchAppDetailsCtx(ctx, targetAppID, false)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrCommunityOnlyMiss) {
				s.recordBackoff(game.ID)
				return
			}
			if errors.Is(err, ErrNotFound) {
				log.Printf("[Steam] App %d confirmed unlisted/not found: %v", targetAppID, err)
				_ = s.db.MarkGameSynced(game.ID)
				_ = s.db.SaveSteamMetadata(database.SteamMetadata{
					AppID:    targetAppID,
					Title:    game.CleanTitle,
					CachedAt: time.Now().Unix(),
				})
				s.clearBackoff(game.ID)
				s.recordRecentItem(MetadataRecentItem{
					GameID:  game.ID,
					Title:   searchTerm,
					AppID:   targetAppID,
					Status:  "not_found",
					Message: "Снята с публикации",
				})
				return
			}
			log.Printf("[Steam] Transient AppDetails error for %d (backoff applied): %v", targetAppID, err)
			s.recordBackoff(game.ID)
			s.recordRecentItem(MetadataRecentItem{
				GameID:  game.ID,
				Title:   searchTerm,
				AppID:   targetAppID,
				Status:  "backoff",
				Message: err.Error(),
			})
			return
		}
		if details != nil {
			_ = s.db.SetGameAppID(game.ID, targetAppID)
			s.clearBackoff(game.ID)
			s.recordRecentItem(MetadataRecentItem{
				GameID: game.ID,
				Title:  searchTerm,
				AppID:  targetAppID,
				Status: "steam",
			})
			if onGameUpdated != nil {
				onGameUpdated(game.ID, targetAppID)
			}
		}
	} else {
		if matched, sgdbID := s.applySGDBFallbackUnmatched(ctx, game.ID, searchTerm, onGameUpdated); matched {
			s.recordRecentItem(MetadataRecentItem{
				GameID: game.ID,
				Title:  searchTerm,
				AppID:  sgdbID,
				Status: "sgdb",
			})
		} else {
			_ = s.db.MarkGameSynced(game.ID)
			s.recordRecentItem(MetadataRecentItem{
				GameID: game.ID,
				Title:  searchTerm,
				Status: "not_found",
			})
		}
		s.clearBackoff(game.ID)
	}
}

// StartBackgroundEnrichment runs an async worker pool that enriches unsynced games concurrently and progressively.
func (s *SteamService) StartBackgroundEnrichment(onGameUpdated func(gameID int64, appID int), onProgress ...func(progress MetadataProgress)) {
	s.mu.Lock()
	if len(onProgress) > 0 {
		s.onProgress = onProgress[0]
	}
	if s.isEnriching {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.isEnriching = true
	s.workerCtx = ctx
	s.cancelFunc = cancel
	s.batchStartedAt = time.Time{}
	s.pausedAt = time.Time{}
	s.pausedDur = 0
	s.startedAt = time.Now().Unix()
	s.mu.Unlock()

	// Fill in missing icons for already synced games in background (tracked by workerWG and ctx)
	s.workerWG.Add(1)
	go func() {
		defer s.workerWG.Done()
		s.populateMissingIcons(ctx, onGameUpdated)
	}()

	s.workerWG.Add(1)
	go func() {
		defer s.workerWG.Done()
		defer func() {
			s.mu.Lock()
			s.isEnriching = false
			s.mu.Unlock()
			s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
		}()

		const numWorkers = 4

		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			if err := s.waitIfPaused(ctx); err != nil {
				return
			}

			unsynced, err := s.db.GetUnsyncedGames()
			if err != nil || len(unsynced) == 0 {
				s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
				timer := time.NewTimer(5 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					continue
				}
			}

			// Filter out games currently in transient backoff
			batch := make([]database.GameEntity, 0, len(unsynced))
			for _, g := range unsynced {
				if !s.inBackoff(g.ID) {
					batch = append(batch, g)
				}
			}
			if len(batch) == 0 {
				s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
				timer := time.NewTimer(15 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					continue
				}
			}

			total := len(batch)
			var current atomic.Int64
			s.mu.Lock()
			s.batchStartedAt = time.Now()
			s.pausedDur = 0
			if s.isPaused {
				s.pausedAt = s.batchStartedAt
			} else {
				s.pausedAt = time.Time{}
			}
			s.mu.Unlock()
			s.updateProgress(MetadataProgress{IsSyncing: true, Current: 0, Total: total, CurrentGame: ""})

			gameChan := make(chan database.GameEntity, total)
			for _, g := range batch {
				gameChan <- g
			}
			close(gameChan)

			var wg sync.WaitGroup
			for w := 0; w < numWorkers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() {
						if r := recover(); r != nil {
							log.Printf("[Steam] Recovered from panic in background enrichment worker: %v", r)
						}
					}()
					for game := range gameChan {
						if err := s.waitIfPaused(ctx); err != nil {
							return
						}
						select {
						case <-ctx.Done():
							return
						default:
						}

						searchTerm := game.SearchTitle
						if searchTerm == "" {
							searchTerm = game.CleanTitle
						}

						// Lightweight single-column check instead of full GetGameByID
						if synced, err := s.db.IsGameSynced(game.ID); err == nil && synced {
							c := int(current.Add(1))
							s.updateProgress(MetadataProgress{IsSyncing: true, Current: c, Total: total, CurrentGame: searchTerm})
							continue
						}

						s.enrichSingleGame(ctx, game, searchTerm, onGameUpdated)

						c := int(current.Add(1))
						s.updateProgress(MetadataProgress{IsSyncing: true, Current: c, Total: total, CurrentGame: searchTerm})
					}
				}()
			}

			wg.Wait()

			s.updateProgress(MetadataProgress{IsSyncing: false, Current: total, Total: total, CurrentGame: ""})

			timer := time.NewTimer(3 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

// StopBackgroundEnrichment cancels all background metadata workers and waits briefly for them to exit cleanly.
func (s *SteamService) StopBackgroundEnrichment() {
	s.mu.Lock()
	cancel := s.cancelFunc
	s.isEnriching = false
	if s.isPaused && s.resumeCh != nil {
		close(s.resumeCh)
		s.resumeCh = nil
	}
	s.isPaused = false
	s.pausedAt = time.Time{}
	s.pausedDur = 0
	s.batchStartedAt = time.Time{}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.workerWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	s.updateProgress(MetadataProgress{IsSyncing: false, IsPaused: false, Current: 0, Total: 0, CurrentGame: ""})
}

// populateMissingIcons fetches missing authentic icons using a bounded worker pool (concurrency=4)
// and scrapes community hub HTML at most ONCE per appID when the title is missing.
func (s *SteamService) populateMissingIcons(ctx context.Context, onGameUpdated func(gameID int64, appID int)) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Steam] Recovered from panic in populateMissingIcons: %v", r)
		}
	}()

	timer := time.NewTimer(8 * time.Second)
	select {
	case <-ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	if s.db == nil || s.isCommunityOnly() {
		return
	}

	missing, err := s.db.GetGamesMissingIcons()
	if err != nil || len(missing) == 0 {
		return
	}

	log.Printf("[Steam] Fast Icon Enrichment: fetching icons for %d games (concurrency=4)...", len(missing))

	const concurrency = 4
	jobs := make(chan database.MissingIconItem, len(missing))
	for _, item := range missing {
		jobs <- item
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Recovered from panic in icon worker: %v", r)
				}
			}()

			for it := range jobs {
				if err := s.waitIfPaused(ctx); err != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				default:
				}

				title := strings.TrimSpace(it.Title)
				icon := ""
				needsTitle := it.AppID > 0 && (title == "" || strings.HasPrefix(title, "Steam App "))

				if needsTitle {
					// Single HTML scrape extracts BOTH title and icon
					ct, hubIcon := s.fetchCommunityHubInfo(ctx, it.AppID, false)
					if ct != "" {
						title = ct
						_ = s.db.UpdateSteamMetadataTitle(it.AppID, ct)
					}
					if hubIcon != "" {
						icon = hubIcon
					} else {
						// Fallback without scraping community hub a second time
						icon, _ = s.fetchGameIconInternal(ctx, it.AppID, title, false, false)
						if s.memCache != nil && icon == "" {
							s.memCache.SetIconResult(it.AppID, "", iconMissTTL)
						}
					}
				} else {
					icon = s.FetchGameIconCtx(ctx, it.AppID, title, false)
				}

				if icon != "" {
					_ = s.db.UpdateSteamMetadataIcon(it.AppID, icon)
					if onGameUpdated != nil {
						onGameUpdated(it.GameID, it.AppID)
					}
				} else if needsTitle && onGameUpdated != nil && title != "" {
					onGameUpdated(it.GameID, it.AppID)
				}
			}
		}()
	}

	wg.Wait()
	log.Printf("[Steam] Fast Icon Enrichment completed for %d games", len(missing))
}
