package metadata

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/database"
)

// FetchAppDetails retrieves full game details for a given Steam AppID.
// Implements multi-region fallback (US -> KZ -> DE) to bypass regional restrictions,
// includes age-verification headers, and falls back to deterministic CDN metadata for delisted games.
func (s *SteamService) FetchAppDetails(appID int) (*database.SteamMetadata, error) {
	return s.fetchAppDetailsInternal(appID, false)
}

// FetchAppDetailsPriority retrieves full game details with priority over background queue.
func (s *SteamService) FetchAppDetailsPriority(appID int) (*database.SteamMetadata, error) {
	return s.fetchAppDetailsInternal(appID, true)
}

// FetchAppMoviesPriority retrieves fresh trailer/movie metadata with HLS stream URLs.
// If cached metadata lacks HLS URLs (e.g. legacy SQLite entries), it bypasses cache to fetch fresh streams from Steam.
func (s *SteamService) FetchAppMoviesPriority(appID int) ([]database.SteamMovie, error) {
	if appID <= 0 {
		return []database.SteamMovie{}, nil
	}

	meta, _ := s.FetchAppDetailsPriority(appID)
	if meta != nil && len(meta.Movies) > 0 {
		for _, m := range meta.Movies {
			if strings.TrimSpace(m.HLS) != "" {
				return meta.Movies, nil
			}
		}
	}

	key := fmt.Sprintf("appmovies:%d", appID)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		fresh, err := s.fetchAppDetailsNetwork(appID, true)
		if err == nil && fresh != nil && s.memCache != nil {
			s.memCache.SetMetadata(appID, fresh, 15*time.Minute)
		}
		return fresh, err
	})
	if err == nil {
		if fresh, ok := res.(*database.SteamMetadata); ok && fresh != nil && len(fresh.Movies) > 0 {
			return fresh.Movies, nil
		}
	}
	if meta != nil && len(meta.Movies) > 0 {
		return meta.Movies, nil
	}
	return []database.SteamMovie{}, err
}

func (s *SteamService) fetchAppDetailsInternal(appID int, priority bool) (*database.SteamMetadata, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid appid %d", appID)
	}

	// 1. In-memory cache check (instant 0ms lookup)
	if s.memCache != nil {
		if cached, ok := s.memCache.GetMetadata(appID); ok && cached != nil {
			return cached, nil
		}
	}

	// 2. Database SQLite cache check
	if s.db != nil {
		if cached, err := s.db.GetSteamMetadataFromCache(appID); err == nil && cached != nil {
			hasRichContent := (cached.ShortDescription != "" || cached.DetailedDescription != "") || (len(cached.Screenshots) > 0 || len(cached.Genres) > 0)
			if hasRichContent {
				// If cached metadata lacks Steam review score, fetch on demand
				if cached.ReviewScoreDesc == "" && cached.TotalReviews == 0 {
					desc, pct, tot, pos := s.FetchSteamReviewSummary(appID)
					if tot > 0 {
						cached.ReviewScoreDesc = desc
						cached.ReviewPercent = pct
						cached.TotalReviews = tot
						cached.TotalPositive = pos
						_ = s.db.SaveSteamMetadata(*cached)
					}
				}
				// If cached metadata lacks icon, fetch on demand
				if cached.IconURL == "" {
					cached.IconURL = s.FetchGameIcon(appID, cached.Title)
					if cached.IconURL != "" {
						_ = s.db.UpdateSteamMetadataIcon(appID, cached.IconURL)
					}
				}
				// If cached metadata lacks tags, fetch on demand
				if len(cached.Tags) == 0 {
					cached.Tags = s.FetchAppTags(appID)
					if len(cached.Tags) > 0 {
						_ = s.db.UpdateSteamMetadataTags(appID, cached.Tags)
					}
				}
				if s.memCache != nil {
					s.memCache.SetMetadata(appID, cached, 15*time.Minute)
				}
				return cached, nil
			}
			// Cached entry lacks rich store metadata (stub). Only retry network after 24h.
			const stubTTL = 24 * 60 * 60 // seconds
			if cached.CachedAt > 0 && time.Now().Unix()-cached.CachedAt < stubTTL {
				return nil, fmt.Errorf("steam app details not found or unlisted for appid %d (cached stub, retry after 24h)", appID)
			}
			// Stub is stale — fall through to fetch full details
		}
	}

	// 3. Network fetch coalesced with SingleFlightGroup
	key := fmt.Sprintf("appdetails:%d", appID)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		meta, err := s.fetchAppDetailsNetwork(appID, priority)
		if err == nil && meta != nil && s.memCache != nil {
			s.memCache.SetMetadata(appID, meta, 15*time.Minute)
		}
		return meta, err
	})
	if err != nil {
		return nil, err
	}
	if meta, ok := res.(*database.SteamMetadata); ok && meta != nil {
		return meta, nil
	}
	return nil, fmt.Errorf("steam app details not found for appid %d", appID)
}

func (s *SteamService) fetchAppDetailsNetwork(appID int, priority bool) (*database.SteamMetadata, error) {
	var lastErr error

	// Try store API across fallback regions (US -> KZ -> DE) with Russian localization
	for _, cc := range fallbackRegions {
		s.limiter.TakeHeavy(priority) // Respect heavy endpoint rate limiter

		endpoint := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%d&cc=%s&l=russian", appID, cc)

		req, err := http.NewRequest("GET", endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", steamUserAgent)
		req.Header.Set("Cookie", steamAgeCookie)

		resp, err := s.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("steam appdetails request failed (cc=%s): %w", cc, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			lastErr = fmt.Errorf("steam appdetails returned HTTP %d for cc=%s", resp.StatusCode, cc)
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
				// Back off all workers globally: Steam has rate-limited our IP
				s.limiter.TriggerCooldown(90 * time.Second)
				log.Printf("[Steam] HTTP %d received — triggering 90s global cooldown", resp.StatusCode)
				break
			}
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		var appResp SteamAppDetailsResponse
		if err := json.Unmarshal(body, &appResp); err != nil {
			lastErr = fmt.Errorf("failed to decode appdetails json (cc=%s): %w", cc, err)
			continue
		}

		appKey := fmt.Sprintf("%d", appID)
		entry, exists := appResp[appKey]
		if !exists || !entry.Success {
			lastErr = fmt.Errorf("steam app details not found or unlisted for appid %d in region %s", appID, cc)
			continue
		}

		data := entry.Data

		var genres []string
		for _, g := range data.Genres {
			genres = append(genres, g.Description)
		}

		var screenshots []string
		for _, sc := range data.Screenshots {
			screenshots = append(screenshots, sc.PathFull)
		}

		var movies []database.SteamMovie
		for _, m := range data.Movies {
			hlsUrl := strings.TrimSpace(m.HLSH264)
			if hlsUrl != "" {
				hlsUrl = strings.ReplaceAll(hlsUrl, "http://", "https://")
				hlsUrl = strings.ReplaceAll(hlsUrl, "video.fastly.steamstatic.com", "video.akamai.steamstatic.com")
			}

			mp4Url := m.MP4.Max
			if mp4Url == "" {
				mp4Url = m.MP4.SD
			}
			if mp4Url != "" {
				mp4Url = strings.ReplaceAll(mp4Url, "http://", "https://")
				mp4Url = strings.ReplaceAll(mp4Url, "video.fastly.steamstatic.com", "video.akamai.steamstatic.com")
			}

			webmUrl := m.Webm.Max
			if webmUrl == "" {
				webmUrl = m.Webm.SD
			}
			if webmUrl != "" {
				webmUrl = strings.ReplaceAll(webmUrl, "http://", "https://")
				webmUrl = strings.ReplaceAll(webmUrl, "video.fastly.steamstatic.com", "video.akamai.steamstatic.com")
			}

			thumb := strings.TrimSpace(m.Thumbnail)
			if thumb != "" {
				if strings.HasPrefix(thumb, "//") {
					thumb = "https:" + thumb
				} else if strings.HasPrefix(thumb, "http://") {
					thumb = "https://" + strings.TrimPrefix(thumb, "http://")
				} else if !strings.HasPrefix(thumb, "https://") {
					thumb = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/%s", appID, strings.TrimPrefix(thumb, "/"))
				}
				thumb = strings.ReplaceAll(thumb, "shared.fastly.steamstatic.com", "shared.steamstatic.com")
			}

			movies = append(movies, database.SteamMovie{
				ID:        m.ID,
				Name:      m.Name,
				Thumbnail: thumb,
				MP4:       mp4Url,
				Webm:      webmUrl,
				HLS:       hlsUrl,
			})
		}

		ctrlSupport := data.ControllerSupport
		if ctrlSupport == "" {
			ctrlSupport = "none"
		}

		bgImage := data.BackgroundRaw
		if bgImage == "" {
			bgImage = data.BackgroundImage
		}
		if bgImage == "" {
			bgImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/page_bg_generated_v6b.jpg", appID)
		}

		var (
			capsuleImg    string
			bgOverride    string
			reviewDesc    string
			reviewPercent int
			totalReviews  int
			totalPositive int
			iconURL       string
			tags          []string
		)

		var wg sync.WaitGroup
		wg.Add(4)

		// 1. Cover verify / SGDB fallback
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Cover resolution panic for %d: %v", appID, r)
				}
			}()
			steamCover := fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900.jpg", appID)
			if s.verifyCDNAsset(steamCover) {
				capsuleImg = steamCover
			} else if s.sgdb != nil {
				if sgdbAssets, err := s.sgdb.FindAssetsForGame(data.Name); err == nil && sgdbAssets != nil {
					if sgdbAssets.CoverURL != "" {
						capsuleImg = sgdbAssets.CoverURL
					}
					if (bgImage == "" || strings.Contains(bgImage, "page_bg_generated")) && sgdbAssets.BackgroundURL != "" {
						bgOverride = sgdbAssets.BackgroundURL
					}
				}
			}
		}()

		// 2. Authentic Steam reviews
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Reviews resolution panic for %d: %v", appID, r)
				}
			}()
			reviewDesc, reviewPercent, totalReviews, totalPositive = s.FetchSteamReviewSummary(appID)
		}()

		// 3. Authentic game icon
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Icon resolution panic for %d: %v", appID, r)
				}
			}()
			iconURL = s.FetchGameIcon(appID, data.Name)
		}()

		// 4. Popular Steam tags
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Tags resolution panic for %d: %v", appID, r)
				}
			}()
			tags = s.FetchAppTags(appID)
		}()

		wg.Wait()

		if bgOverride != "" {
			bgImage = bgOverride
		}

		headerImg := data.HeaderImage
		if headerImg == "" {
			headerImg = data.CapsuleImage
		}
		if headerImg == "" {
			headerImg = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", appID)
		}

		if capsuleImg == "" {
			if headerImg != "" {
				capsuleImg = headerImg
			} else if data.CapsuleImage != "" {
				capsuleImg = data.CapsuleImage
			}
		}

		meta := database.SteamMetadata{
			AppID:               appID,
			Title:               data.Name,
			ShortDescription:    data.ShortDescription,
			DetailedDescription: data.DetailedDescription,
			HeaderImage:         headerImg,
			CapsuleImage:        capsuleImg,
			BackgroundImage:     bgImage,
			IconURL:             iconURL,
			Screenshots:         screenshots,
			Movies:              movies,
			Genres:              genres,
			Tags:                tags,
			Developers:          data.Developers,
			Publishers:          data.Publishers,
			ReleaseDate:         data.ReleaseDate.Date,
			ControllerSupport:   ctrlSupport,
			PCRequirements:      data.PCRequirements.Minimum,
			MetacriticScore:     data.Metacritic.Score,
			ReviewScoreDesc:     reviewDesc,
			ReviewPercent:       reviewPercent,
			TotalReviews:        totalReviews,
			TotalPositive:       totalPositive,
			CachedAt:            time.Now().Unix(),
		}

		// Persist in local database cache
		if s.db != nil {
			_ = s.db.SaveSteamMetadata(meta)
		}

		return &meta, nil
	}

	// All store regions returned unlisted/failure. Attempt fallback metadata via Community & Steam CDN for delisted games
	if fallbackMeta := s.fetchFallbackMetadata(appID); fallbackMeta != nil {
		if s.db != nil {
			_ = s.db.SaveSteamMetadata(*fallbackMeta)
		}
		return fallbackMeta, nil
	}

	// Attempt Steam Package / SubID API (for bundles/trilogies like 1323391 or 66683)
	if packageMeta := s.fetchPackageMetadata(appID); packageMeta != nil {
		if s.db != nil {
			_ = s.db.SaveSteamMetadata(*packageMeta)
		}
		return packageMeta, nil
	}

	if lastErr != nil {
		return nil, fmt.Errorf("steam app details not found or unlisted for appid %d across regions (US, KZ, DE): %w", appID, lastErr)
	}
	return nil, fmt.Errorf("steam app details not found or unlisted for appid %d", appID)
}

// fetchFallbackMetadata generates deterministic high-res CDN metadata for unlisted or delisted games
func (s *SteamService) fetchFallbackMetadata(appID int) *database.SteamMetadata {
	baseCDN := fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d", appID)
	headerImage := fmt.Sprintf("%s/header.jpg", baseCDN)
	capsuleImage := fmt.Sprintf("%s/capsule_616x353.jpg", baseCDN)
	backgroundImage := fmt.Sprintf("%s/page_bg_generated_v6b.jpg", baseCDN)

	// Verify if assets actually exist on Steam CDN using a lightweight HEAD request
	if !s.verifyCDNAsset(headerImage) && !s.verifyCDNAsset(capsuleImage) {
		return nil
	}

	title := s.fetchCommunityGameTitle(appID)
	// Do NOT set "Steam App <id>" as a title! If title cannot be determined from Steam,
	// keep it empty so the game's actual cleanTitle is preserved and not overridden.
	iconURL := s.FetchGameIcon(appID, title)
	tags := s.FetchAppTags(appID)

	return &database.SteamMetadata{
		AppID:           appID,
		Title:           title,
		HeaderImage:     headerImage,
		CapsuleImage:    capsuleImage,
		BackgroundImage: backgroundImage,
		IconURL:         iconURL,
		Screenshots:     []string{},
		Movies:          []database.SteamMovie{},
		Genres:          []string{},
		Tags:            tags,
		Developers:      []string{},
		Publishers:      []string{},
		CachedAt:        time.Now().Unix(),
	}
}

// fetchPackageMetadata queries Steam store packagedetails API for Steam Package/SubIDs (e.g. bundles or trilogies)
func (s *SteamService) fetchPackageMetadata(packageID int) *database.SteamMetadata {
	s.limiter.TakeFast(false)

	endpoint := fmt.Sprintf("https://store.steampowered.com/api/packagedetails?packageids=%d&cc=US&l=russian", packageID)
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Cookie", steamAgeCookie)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var pkgResp SteamPackageDetailsResponse
	if err := json.Unmarshal(body, &pkgResp); err != nil {
		return nil
	}

	pkgKey := fmt.Sprintf("%d", packageID)
	entry, exists := pkgResp[pkgKey]
	if !exists || !entry.Success {
		return nil
	}

	data := entry.Data
	title := strings.TrimSpace(data.Name)
	if title == "" {
		title = fmt.Sprintf("Steam Package %d", packageID)
	}

	headerImg := strings.TrimSpace(data.HeaderImage)
	if headerImg == "" {
		headerImg = strings.TrimSpace(data.PageImage)
	}
	capsuleImg := strings.TrimSpace(data.SmallLogo)
	if capsuleImg == "" {
		capsuleImg = headerImg
	}
	bgImg := strings.TrimSpace(data.PageImage)
	if bgImg == "" {
		bgImg = headerImg
	}

	headerImg = strings.ReplaceAll(headerImg, "http://", "https://")
	capsuleImg = strings.ReplaceAll(capsuleImg, "http://", "https://")
	bgImg = strings.ReplaceAll(bgImg, "http://", "https://")

	meta := database.SteamMetadata{
		AppID:               packageID,
		Title:               title,
		ShortDescription:    data.Name,
		DetailedDescription: data.PageContent,
		HeaderImage:         headerImg,
		CapsuleImage:        capsuleImg,
		BackgroundImage:     bgImg,
		Screenshots:         []string{},
		Movies:              []database.SteamMovie{},
		Genres:              []string{"Bundle"},
		Developers:          []string{},
		Publishers:          []string{},
		CachedAt:            time.Now().Unix(),
	}

	// If the package contains child apps, borrow screenshots and media from primary app
	if len(data.Apps) > 0 {
		primaryAppID := data.Apps[0].ID
		if primaryAppID > 0 {
			if primaryMeta, err := s.FetchAppDetails(primaryAppID); err == nil && primaryMeta != nil {
				if len(primaryMeta.Screenshots) > 0 {
					meta.Screenshots = primaryMeta.Screenshots
				}
				if len(primaryMeta.Movies) > 0 {
					meta.Movies = primaryMeta.Movies
				}
				if len(primaryMeta.Genres) > 0 {
					meta.Genres = primaryMeta.Genres
				}
				if len(primaryMeta.Tags) > 0 {
					meta.Tags = primaryMeta.Tags
				}
				if len(primaryMeta.Developers) > 0 {
					meta.Developers = primaryMeta.Developers
				}
				if len(primaryMeta.Publishers) > 0 {
					meta.Publishers = primaryMeta.Publishers
				}
			}
		}
	}

	log.Printf("[Steam] Successfully resolved package/subid %d (\"%s\") with %d apps", packageID, title, len(data.Apps))
	return &meta
}
