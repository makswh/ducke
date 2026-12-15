package metadata

import (
	"context"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/database"
	"gamevault/pkg/remote"
)

// EnrichGame provides on-demand instant enrichment for a single game
func (s *SteamService) EnrichGame(gameID int64) (*database.GameEntity, error) {
	game, err := s.db.GetGameByID(gameID)
	if err != nil {
		return nil, err
	}

	targetAppID := game.SteamAppID
	searchTerm := game.SearchTitle
	if searchTerm == "" {
		searchTerm = game.CleanTitle
	}

	if targetAppID == 0 {
		sanitized := remote.SanitizeForSteamSearch(searchTerm)
		query := searchTerm
		if sanitized != "" {
			query = sanitized
		}

		appID, _, _ := s.SearchGame(query)
		targetAppID = appID
	}

	if targetAppID > 0 {
		meta, _ := s.FetchAppDetailsPriority(targetAppID)
		if meta != nil && (meta.CapsuleImage == "" || IsHorizontalAsset(meta.CapsuleImage) || meta.BackgroundImage == "" || strings.Contains(meta.BackgroundImage, "page_bg_generated")) {
			// Fallback missing cover or background from SteamGridDB
			if s.sgdb != nil {
				sgdbTitle := searchTerm
				if meta.Title != "" {
					sgdbTitle = meta.Title
				}
				if sgdbAssets, err := s.sgdb.FindAssetsForGame(sgdbTitle); err == nil && sgdbAssets != nil {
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
	} else {
		// Game not found on Steam (e.g. Need for Speed Carbon, non-Steam games).
		// Fallback to SteamGridDB for box art, hero backdrop, and clean title!
		foundSGDB := false
		if s.sgdb != nil {
			if sgdbAssets, err := s.sgdb.FindAssetsForGame(searchTerm); err == nil && sgdbAssets != nil {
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
				foundSGDB = true
			}
		}
		if !foundSGDB {
			_ = s.db.MarkGameSynced(gameID)
		}
	}

	return s.db.GetGameByID(gameID)
}

// enrichSingleGame enriches a single game with Steam/SteamGridDB metadata and persists it
func (s *SteamService) enrichSingleGame(game database.GameEntity, searchTerm string, onGameUpdated func(gameID int64, appID int)) {
	targetAppID := game.SteamAppID

	if targetAppID == 0 {
		sanitized := remote.SanitizeForSteamSearch(searchTerm)
		query := searchTerm
		if sanitized != "" {
			query = sanitized
		}

		appID, _, err := s.SearchGameWithPriority(query, false)
		if err == nil {
			targetAppID = appID
		}
	}

	if targetAppID > 0 {
		details, err := s.FetchAppDetails(targetAppID)
		if err != nil {
			log.Printf("[Steam] AppDetails error for %d: %v", targetAppID, err)
			_ = s.db.MarkGameSynced(game.ID)
			// Save minimal stub so GetUnsyncedGames won't hammer Steam for this unlisted/failing appid
			_ = s.db.SaveSteamMetadata(database.SteamMetadata{
				AppID:    targetAppID,
				Title:    game.CleanTitle,
				CachedAt: time.Now().Unix(),
			})
		} else if details != nil {
			_ = s.db.SetGameAppID(game.ID, targetAppID)
			if onGameUpdated != nil {
				onGameUpdated(game.ID, targetAppID)
			}
		}
	} else {
		// Fallback to SteamGridDB for non-Steam games (e.g. Need for Speed Carbon)
		foundSGDB := false
		if s.sgdb != nil {
			if sgdbAssets, err := s.sgdb.FindAssetsForGame(searchTerm); err == nil && sgdbAssets != nil {
				sgdbAppID := -sgdbAssets.GameID
				meta := database.SteamMetadata{
					AppID:           sgdbAppID,
					Title:           sgdbAssets.GameTitle,
					CapsuleImage:    sgdbAssets.CoverURL,
					BackgroundImage: sgdbAssets.BackgroundURL,
					HeaderImage:     sgdbAssets.HeaderURL,
					ReleaseDate:     sgdbAssets.ReleaseDate,
					CachedAt:        time.Now().Unix(),
				}
				_ = s.db.SaveSteamMetadata(meta)
				_ = s.db.SetGameAppID(game.ID, sgdbAppID)
				foundSGDB = true
				if onGameUpdated != nil {
					onGameUpdated(game.ID, sgdbAppID)
				}
			}
		}
		if !foundSGDB {
			_ = s.db.MarkGameSynced(game.ID)
		}
	}
}

// StartBackgroundEnrichment runs an async worker pool that enriches unsynced games concurrently and progressively
func (s *SteamService) StartBackgroundEnrichment(onGameUpdated func(gameID int64, appID int), onProgress ...func(progress MetadataProgress)) {
	s.mu.Lock()
	if len(onProgress) > 0 {
		s.onProgress = onProgress[0]
	}
	if s.isEnriching {
		s.mu.Unlock()
		return
	}
	s.isEnriching = true
	s.workerCtx, s.cancelFunc = context.WithCancel(context.Background())
	s.mu.Unlock()

	// Fill in missing icons for already synced games in background
	go s.populateMissingIcons(onGameUpdated)

	go func() {
		defer func() {
			s.mu.Lock()
			s.isEnriching = false
			s.mu.Unlock()
			s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
		}()

		const numWorkers = 4

		for {
			select {
			case <-s.workerCtx.Done():
				return
			default:
			}

			unsynced, err := s.db.GetUnsyncedGames()
			if err != nil || len(unsynced) == 0 {
				s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
				select {
				case <-s.workerCtx.Done():
					return
				case <-time.After(5 * time.Second):
					continue
				}
			}

			total := len(unsynced)
			var current atomic.Int64
			s.updateProgress(MetadataProgress{IsSyncing: true, Current: 0, Total: total, CurrentGame: ""})

			gameChan := make(chan database.GameEntity, total)
			for _, g := range unsynced {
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
						select {
						case <-s.workerCtx.Done():
							return
						default:
						}

						searchTerm := game.SearchTitle
						if searchTerm == "" {
							searchTerm = game.CleanTitle
						}

						// Check if game was already enriched by on-demand user action or a sibling worker
						if cur, err := s.db.GetGameByID(game.ID); err == nil && cur.SteamSynced {
							c := int(current.Add(1))
							s.updateProgress(MetadataProgress{IsSyncing: true, Current: c, Total: total, CurrentGame: searchTerm})
							continue
						}

						s.updateProgress(MetadataProgress{IsSyncing: true, Current: int(current.Load()), Total: total, CurrentGame: searchTerm})

						s.enrichSingleGame(game, searchTerm, onGameUpdated)

						c := int(current.Add(1))
						s.updateProgress(MetadataProgress{IsSyncing: true, Current: c, Total: total, CurrentGame: searchTerm})
					}
				}()
			}

			wg.Wait()

			s.updateProgress(MetadataProgress{IsSyncing: false, Current: total, Total: total, CurrentGame: ""})

			// Pause between sync batches to avoid hammering Steam API immediately on next iteration
			select {
			case <-s.workerCtx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
}

// StopBackgroundEnrichment stops the background worker
func (s *SteamService) StopBackgroundEnrichment() {
	s.mu.Lock()
	if s.cancelFunc != nil {
		s.cancelFunc()
	}
	s.isEnriching = false
	s.mu.Unlock()
	s.updateProgress(MetadataProgress{IsSyncing: false, Current: 0, Total: 0, CurrentGame: ""})
}

// populateMissingIcons iterates over games with missing icon_url and fetches authentic icons using a bounded worker pool
func (s *SteamService) populateMissingIcons(onGameUpdated func(gameID int64, appID int)) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Steam] Recovered from panic in populateMissingIcons: %v", r)
		}
	}()

	time.Sleep(8000 * time.Millisecond) // Give startup and frontend catalog loading priority before fetching icons
	if s.db == nil {
		return
	}

	missing, err := s.db.GetGamesMissingIcons()
	if err != nil || len(missing) == 0 {
		return
	}

	log.Printf("[Steam] Fast Icon Enrichment: fetching icons for %d games concurrently using bounded pool...", len(missing))

	const concurrency = 8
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
				if s.workerCtx != nil {
					select {
					case <-s.workerCtx.Done():
						return
					default:
					}
				}

				title := it.Title
				if it.AppID > 0 {
					if ct := s.fetchCommunityGameTitle(it.AppID); ct != "" {
						title = ct
						_ = s.db.UpdateSteamMetadataTitle(it.AppID, ct)
					}
				}

				icon := s.FetchGameIcon(it.AppID, title)
				if icon != "" {
					_ = s.db.UpdateSteamMetadataIcon(it.AppID, icon)
				}
				if onGameUpdated != nil {
					onGameUpdated(it.GameID, it.AppID)
				}
			}
		}()
	}

	wg.Wait()
	log.Printf("[Steam] Fast Icon Enrichment completed for %d games", len(missing))
}
