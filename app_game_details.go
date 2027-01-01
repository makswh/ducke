package main

import (
	"gamevault/pkg/appevents"
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

type GamePageDetails struct {
	Game             database.GameEntity               `json:"game"`
	DownloadStatus   string                            `json:"downloadStatus"` // "none", "queued", "downloading", "paused", "completed", "failed"
	DownloadProgress *downloader.DownloadProgressEvent `json:"downloadProgress,omitempty"`
	LocalPath        string                            `json:"localPath,omitempty"`
	IsInstalled      bool                              `json:"isInstalled"`
	LogoURL          string                            `json:"logoUrl,omitempty"`
	BannerURL        string                            `json:"bannerUrl,omitempty"`
	CoverURL         string                            `json:"coverUrl,omitempty"`
	BackgroundURL    string                            `json:"backgroundUrl,omitempty"`
}

func (a *App) GetGameDetails(gameID int64) (*database.GameEntity, error) {
	if a.db == nil || gameID <= 0 {
		return nil, nil
	}
	return a.db.GetGameByID(gameID)
}

// hasValidGameExecutable checks if a folder or file is/contains a playable executable (.exe, .bat, .cmd)
func hasValidGameExecutable(folderPath string) bool {
	if folderPath == "" {
		return false
	}
	fi, err := os.Stat(folderPath)
	if err != nil {
		return false
	}
	if !fi.IsDir() {
		ext := strings.ToLower(filepath.Ext(folderPath))
		return ext == ".exe" || ext == ".bat" || ext == ".cmd"
	}
	// If companion .duckestate exists or folder contains .duckestate, download is incomplete
	if _, err := os.Stat(folderPath + ".duckestate"); err == nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(folderPath, ".duckestate")); err == nil {
		return false
	}

	found := false
	baseDepth := strings.Count(filepath.Clean(folderPath), string(os.PathSeparator))
	_ = filepath.WalkDir(folderPath, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || found {
			return nil
		}
		if d.IsDir() {
			currentDepth := strings.Count(filepath.Clean(path), string(os.PathSeparator))
			if currentDepth-baseDepth > 3 {
				return filepath.SkipDir
			}
			lowerDir := strings.ToLower(d.Name())
			if lowerDir == "$recycle.bin" || lowerDir == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".exe" || ext == ".bat" || ext == ".cmd" {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// GetGamePageDetails returns complete unified game page details including live download/installation state and resolved artwork
func (a *App) GetGamePageDetails(gameID int64) (*GamePageDetails, error) {
	game, err := a.db.GetGameByID(gameID)
	if err != nil {
		return nil, err
	}
	if game == nil {
		return nil, fmt.Errorf("game not found")
	}

	details := &GamePageDetails{
		Game:           *game,
		DownloadStatus: "none",
	}

	// 1. Check if game is in active download tasks (match primary game ID or any variant ID)
	matchIDs := map[int64]bool{gameID: true}
	for _, v := range game.Variants {
		matchIDs[v.ID] = true
	}

	if a.downloader != nil {
		tasks := a.downloader.GetTasks()
		for _, t := range tasks {
			if matchIDs[t.GameID] {
				taskCopy := t
				details.DownloadProgress = &taskCopy
				details.DownloadStatus = string(t.Status)
				details.LocalPath = t.LocalPath
				break
			}
		}
	}

	// 2. If not active, check download history in database
	if details.DownloadProgress == nil {
		for mID := range matchIDs {
			if rec, err := a.db.GetDownloadRecordByGameID(mID); err == nil && rec != nil {
				details.DownloadStatus = rec.Status
				details.LocalPath = rec.LocalPath
				break
			}
		}
	}

	// 3. Check installation state on disk
	switch details.DownloadStatus {
	case "downloading", "queued", "scanning", "paused", "cancelled", "failed":
		// An active or incomplete download is NEVER considered installed
		details.IsInstalled = false
	case "completed":
		// Completed download: verify files actually exist on disk
		if details.LocalPath != "" {
			if fi, err := os.Stat(details.LocalPath); err == nil {
				if fi.IsDir() {
					if entries, err := os.ReadDir(details.LocalPath); err == nil && len(entries) > 0 {
						details.IsInstalled = true
					}
				} else {
					details.IsInstalled = true
				}
			}
		}
		// If files were deleted from disk by user or clean up, reset state so user can re-download
		if !details.IsInstalled {
			details.DownloadStatus = "none"
		}
	default: // "none" (not in active tasks and no download record in DB)
		// Check if user set a custom launch config that actually exists
		if customExe, _, err := a.db.GetFavoriteLaunchConfig(gameID); err == nil && customExe != "" {
			if _, err := os.Stat(customExe); err == nil {
				details.LocalPath = filepath.Dir(customExe)
				details.IsInstalled = true
			}
		}

		if !details.IsInstalled {
			settings := a.cfgManager.GetSettings()
			candidates := []string{
				filepath.Join(settings.DownloadPath, game.CleanTitle),
				filepath.Join(settings.DownloadPath, game.RawName),
			}
			for _, c := range candidates {
				if fi, err := os.Stat(c); err == nil {
					// Check companion .duckestate - if present, this was an incomplete download
					if _, err := os.Stat(c + ".duckestate"); err == nil {
						continue
					}
					if fi.IsDir() {
						if _, err := os.Stat(filepath.Join(c, ".duckestate")); err == nil {
							continue
						}
						if hasValidGameExecutable(c) {
							details.LocalPath = c
							details.IsInstalled = true
							break
						}
					} else {
						ext := strings.ToLower(filepath.Ext(c))
						if ext == ".exe" || ext == ".bat" || ext == ".cmd" {
							details.LocalPath = c
							details.IsInstalled = true
							break
						}
					}
				}
			}
		}
	}

	// 4. Fast local artwork resolution (zero network delay)
	if game.SteamAppID > 0 {
		details.LogoURL = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/logo.png", game.SteamAppID)
	}
	if game.HeaderImage != "" {
		details.BannerURL = game.HeaderImage
	}
	if game.CapsuleImage != "" {
		details.CoverURL = game.CapsuleImage
	}
	details.BackgroundURL = game.BackgroundImage

	// 5. Asynchronously fetch missing Steam store details, tags, and reviews in background if needed (non-blocking)
	if details.Game.SteamAppID > 0 {
		needReviews := details.Game.TotalReviews == 0 || details.Game.ReviewScoreDesc == ""
		needDetails := (details.Game.ShortDescription == "" && details.Game.DetailedDescription == "") || (len(details.Game.Screenshots) == 0 && len(details.Game.Genres) == 0)
		needTags := len(details.Game.Tags) == 0
		if needReviews || needDetails || needTags {
			appID := details.Game.SteamAppID
			if _, loaded := a.enrichmentInFlight.LoadOrStore(appID, true); !loaded {
				go func(gameID int64, appID int, fetchReviews, fetchDetails, fetchTags bool) {
					defer func() {
						if r := recover(); r != nil {
							log.Printf("[GameDetails] Recovered from panic in background detail fetching: %v", r)
						}
						a.enrichmentInFlight.Delete(appID)
					}()
					if a.steamService != nil {
						if fetchDetails {
							meta, err := a.steamService.FetchAppDetailsPriority(appID)
							if err == nil && meta != nil {
								if updatedGame, err := a.db.GetGameByID(gameID); err == nil && updatedGame != nil {
									a.updateAllCachedGameItems(updatedGame)
									a.emitEvent(appevents.GameEnriched, updatedGame)
								}
								// If reviews were populated by FetchAppDetails, notify UI immediately without a second request
								if meta.TotalReviews > 0 {
									a.updateCachedReviewSummary(appID, meta.ReviewScoreDesc, meta.ReviewPercent, meta.TotalReviews)
									a.emitEvent(appevents.GameReviewsUpdated, map[string]interface{}{
										"gameId":          gameID,
										"steamAppId":      appID,
										"reviewScoreDesc": meta.ReviewScoreDesc,
										"reviewPercent":   meta.ReviewPercent,
										"totalReviews":    meta.TotalReviews,
										"positiveReviews": meta.TotalPositive,
									})
								}
							}
						} else {
							if fetchTags {
								tags := a.steamService.FetchAppTags(appID)
								if len(tags) > 0 {
									_ = a.db.UpdateSteamMetadataTags(appID, tags)
									if updatedGame, err := a.db.GetGameByID(gameID); err == nil && updatedGame != nil {
										a.updateAllCachedGameItems(updatedGame)
										a.emitEvent(appevents.GameEnriched, updatedGame)
									}
								}
							}
							if fetchReviews {
								desc, pct, tot, pos := a.steamService.FetchSteamReviewSummary(appID)
								if tot > 0 {
									_ = a.db.UpdateSteamReviewSummary(appID, desc, pct, tot, pos)
									a.updateCachedReviewSummary(appID, desc, pct, tot)
									a.emitEvent(appevents.GameReviewsUpdated, map[string]interface{}{
										"gameId":          gameID,
										"steamAppId":      appID,
										"reviewScoreDesc": desc,
										"reviewPercent":   pct,
										"totalReviews":    tot,
										"positiveReviews": pos,
									})
								}
							}
						}
					}
				}(details.Game.ID, appID, needReviews, needDetails, needTags)
			}
		}
	}

	return details, nil
}

var (
	dominantColorHTTPOnce   sync.Once
	dominantColorHTTPClient *http.Client
)

func getDominantColorHTTPClient() *http.Client {
	dominantColorHTTPOnce.Do(func() {
		dominantColorHTTPClient = &http.Client{
			Timeout: 4 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     60 * time.Second,
			},
		}
	})
	return dominantColorHTTPClient
}

// ExtractDominantColor computes the primary vivid accent color for UI background theming
func (a *App) ExtractDominantColor(imageURL string) string {
	if imageURL == "" {
		return "#66c0f4"
	}

	if val, ok := a.dominantColorCache.Load(imageURL); ok {
		if col, ok := val.(string); ok && col != "" {
			return col
		}
	}

	var img image.Image
	var err error
	targetURL := imageURL
	appID := 0
	kind := ""
	if strings.HasPrefix(imageURL, "/api/steam-image") {
		if parsed, pErr := url.Parse(imageURL); pErr == nil {
			if raw := parsed.Query().Get("url"); raw != "" {
				targetURL = raw
			}
			appID, _ = strconv.Atoi(parsed.Query().Get("appId"))
			kind = parsed.Query().Get("kind")
		}
	}
	if a.steamImageCache != nil {
		if data, _, cErr := a.steamImageCache.GetOrFetch(context.Background(), targetURL, appID, kind); cErr == nil && len(data) > 0 {
			img, _, err = image.Decode(bytes.NewReader(data))
		}
	}
	if img == nil {
		if a.cfgManager != nil && a.cfgManager.GetSettings().MetadataP2P.CommunityOnly {
			return "#66c0f4"
		}
		resp, getErr := getDominantColorHTTPClient().Get(targetURL)
		if getErr != nil || resp.StatusCode != http.StatusOK {
			return "#66c0f4"
		}
		defer resp.Body.Close()

		// Guard against memory exhaustion with bounded reader (max 10MB)
		img, _, err = image.Decode(io.LimitReader(resp.Body, 10<<20))
	}
	if err != nil || img == nil {
		return "#66c0f4"
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return "#66c0f4"
	}

	var bestColor string
	var maxScore float64 = -1
	var rSum, gSum, bSum, count uint64

	stepX := w / 32
	if stepX < 1 {
		stepX = 1
	}
	stepY := h / 32
	if stepY < 1 {
		stepY = 1
	}

	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r32, g32, b32, a32 := img.At(x, y).RGBA()
			if a32 < 0x8000 {
				continue
			}
			r := float64(r32 >> 8)
			g := float64(g32 >> 8)
			b := float64(b32 >> 8)

			brightness := (r*299 + g*587 + b*114) / 1000.0
			if brightness < 30 || brightness > 235 {
				continue
			}

			maxC := math.Max(r, math.Max(g, b))
			minC := math.Min(r, math.Min(g, b))
			delta := maxC - minC
			var saturation float64
			if maxC > 0 {
				saturation = delta / maxC
			}

			// Score favoring saturated, vivid colors for dark mode UI
			score := saturation*3.0 + (1.0 - math.Abs(brightness-130)/130.0)
			if score > maxScore && saturation > 0.20 {
				maxScore = score
				bestColor = fmt.Sprintf("rgb(%d, %d, %d)", int(r), int(g), int(b))
			}
			rSum += uint64(r)
			gSum += uint64(g)
			bSum += uint64(b)
			count++
		}
	}

	result := "#66c0f4"
	if maxScore > 0.5 && bestColor != "" {
		result = bestColor
	} else if count > 0 {
		result = fmt.Sprintf("rgb(%d, %d, %d)", rSum/count, gSum/count, bSum/count)
	}

	if a.dominantColorCount.Add(1) > 512 {
		a.dominantColorCache.Range(func(key, _ any) bool {
			a.dominantColorCache.Delete(key)
			return true
		})
		a.dominantColorCount.Store(1)
	}
	a.dominantColorCache.Store(imageURL, result)
	return result
}
