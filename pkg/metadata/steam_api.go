package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/database"
)

// FetchAppDetails retrieves full game details for a given Steam AppID.
func (s *SteamService) FetchAppDetails(appID int) (*database.SteamMetadata, error) {
	return s.fetchAppDetailsInternal(context.Background(), appID, false)
}

// FetchAppDetailsPriority retrieves full game details with priority over background queue.
func (s *SteamService) FetchAppDetailsPriority(appID int) (*database.SteamMetadata, error) {
	return s.fetchAppDetailsInternal(context.Background(), appID, true)
}

// FetchAppDetailsCtx retrieves full game details with explicit context cancellation and priority.
func (s *SteamService) FetchAppDetailsCtx(ctx context.Context, appID int, priority bool) (*database.SteamMetadata, error) {
	return s.fetchAppDetailsInternal(ctx, appID, priority)
}

// FetchAppMoviesPriority retrieves fresh trailer/movie metadata with HLS stream URLs.
func (s *SteamService) FetchAppMoviesPriority(appID int) ([]database.SteamMovie, error) {
	if appID <= 0 {
		return []database.SteamMovie{}, nil
	}

	ctx := context.Background()
	meta, _ := s.FetchAppDetailsPriority(appID)
	if meta != nil && len(meta.Movies) > 0 {
		for _, m := range meta.Movies {
			if strings.TrimSpace(m.HLS) != "" {
				return meta.Movies, nil
			}
		}
	}
	if s.isCommunityOnly() {
		if meta != nil && len(meta.Movies) > 0 {
			return meta.Movies, nil
		}
		return []database.SteamMovie{}, ErrCommunityOnlyMiss
	}

	key := fmt.Sprintf("appmovies:%d", appID)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		fresh, err := s.fetchAppDetailsNetwork(ctx, appID, true)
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

func (s *SteamService) fetchAppDetailsInternal(ctx context.Context, appID int, priority bool) (*database.SteamMetadata, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid appid %d", appID)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// 1. In-memory cache check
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
				// On-demand lightweight fills (skipped when CommunityOnly is enabled)
				if !s.isCommunityOnly() {
					if cached.ReviewScoreDesc == "" && cached.TotalReviews == 0 {
						desc, pct, tot, pos := s.FetchSteamReviewSummaryCtx(ctx, appID, priority)
						if tot > 0 {
							cached.ReviewScoreDesc = desc
							cached.ReviewPercent = pct
							cached.TotalReviews = tot
							cached.TotalPositive = pos
							_ = s.db.UpdateSteamReviewSummary(appID, desc, pct, tot, pos)
						}
					}
					if cached.IconURL == "" {
						if icon := s.FetchGameIconCtx(ctx, appID, cached.Title, priority); icon != "" {
							cached.IconURL = icon
							_ = s.db.UpdateSteamMetadataIcon(appID, icon)
						}
					}
					if len(cached.Tags) == 0 {
						if tags := s.FetchAppTagsCtx(ctx, appID, priority); len(tags) > 0 {
							cached.Tags = tags
							_ = s.db.UpdateSteamMetadataTags(appID, tags)
						}
					}
				}
				if s.memCache != nil {
					s.memCache.SetMetadata(appID, cached, 15*time.Minute)
				}
				return cached, nil
			}
			const stubTTL = 24 * 60 * 60
			if !s.isCommunityOnly() && cached.CachedAt > 0 && time.Now().Unix()-cached.CachedAt < stubTTL {
				return nil, fmt.Errorf("%w: appid %d (cached stub)", ErrNotFound, appID)
			}
		}
	}

	// 2.5 P2P-first community lookup before Steam API
	p2p := s.getP2PProvider()
	if p2p != nil && p2p.IsP2PEnabled() {
		p2pCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		meta, prov, found := p2p.LookupMetadata(p2pCtx, appID)
		cancel()
		if found && meta != nil {
			if clean, sanErr := ValidateAndSanitizeP2PMetadata(meta); sanErr == nil {
				if s.db != nil {
					_, _ = s.db.UpsertSteamMetadataWithTrust(*clean, prov)
				}
				if s.memCache != nil {
					s.memCache.SetMetadata(appID, clean, 15*time.Minute)
				}
				return clean, nil
			}
		}
	}
	if p2p != nil && p2p.IsCommunityOnly() {
		return nil, ErrCommunityOnlyMiss
	}

	// 3. Network fetch coalesced with SingleFlightGroup
	key := fmt.Sprintf("appdetails:%d", appID)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		meta, err := s.fetchAppDetailsNetwork(ctx, appID, priority)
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
	return nil, fmt.Errorf("%w: appid %d", ErrNotFound, appID)
}

func (s *SteamService) fetchAppDetailsNetwork(ctx context.Context, appID int, priority bool) (*database.SteamMetadata, error) {
	var (
		lastErr      error
		sawUnlisted  bool
		sawTransient bool
	)

	if priority && s.limiter.InCooldown() {
		return nil, ErrRateLimited
	}

	for _, cc := range fallbackRegions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		endpoint := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%d&cc=%s&l=russian", appID, cc)
		body, _, err := s.doSteamGET(ctx, endpoint, false, priority, true)
		if err != nil {
			lastErr = fmt.Errorf("steam appdetails (cc=%s): %w", cc, err)
			sawTransient = true
			if errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				break
			}
			continue
		}

		var appResp SteamAppDetailsResponse
		if err := json.Unmarshal(body, &appResp); err != nil {
			lastErr = fmt.Errorf("failed to decode appdetails json (cc=%s): %w", cc, err)
			sawTransient = true
			continue
		}

		appKey := fmt.Sprintf("%d", appID)
		entry, exists := appResp[appKey]
		if !exists || !entry.Success {
			sawUnlisted = true
			lastErr = fmt.Errorf("%w: appid %d in region %s", ErrNotFound, appID, cc)
			continue
		}

		data := entry.Data

		genres := make([]string, 0, len(data.Genres))
		for _, g := range data.Genres {
			genres = append(genres, g.Description)
		}

		screenshots := make([]string, 0, len(data.Screenshots))
		for _, sc := range data.Screenshots {
			screenshots = append(screenshots, sc.PathFull)
		}

		movies := make([]database.SteamMovie, 0, len(data.Movies))
		for _, m := range data.Movies {
			hlsUrl := normalizeVideoURL(strings.TrimSpace(m.HLSH264))
			mp4Url := m.MP4.Max
			if mp4Url == "" {
				mp4Url = m.MP4.SD
			}
			mp4Url = normalizeVideoURL(mp4Url)
			webmUrl := m.Webm.Max
			if webmUrl == "" {
				webmUrl = m.Webm.SD
			}
			webmUrl = normalizeVideoURL(webmUrl)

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

		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Cover resolution panic for %d: %v", appID, r)
				}
			}()
			steamCover := fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900.jpg", appID)
			if s.verifyCDNAssetCtx(ctx, steamCover, priority) {
				capsuleImg = steamCover
			} else if s.sgdb != nil {
				if sgdbAssets, err := s.sgdb.FindAssetsForGameCtx(ctx, data.Name); err == nil && sgdbAssets != nil {
					if sgdbAssets.CoverURL != "" {
						capsuleImg = sgdbAssets.CoverURL
					}
					if (bgImage == "" || strings.Contains(bgImage, "page_bg_generated")) && sgdbAssets.BackgroundURL != "" {
						bgOverride = sgdbAssets.BackgroundURL
					}
				}
			}
		}()

		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Reviews resolution panic for %d: %v", appID, r)
				}
			}()
			reviewDesc, reviewPercent, totalReviews, totalPositive = s.FetchSteamReviewSummaryCtx(ctx, appID, priority)
		}()

		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Icon resolution panic for %d: %v", appID, r)
				}
			}()
			iconURL = s.FetchGameIconCtx(ctx, appID, data.Name, priority)
		}()

		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[Steam] Tags resolution panic for %d: %v", appID, r)
				}
			}()
			tags = s.FetchAppTagsCtx(ctx, appID, priority)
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

		if s.db != nil {
			_ = s.db.SaveSteamMetadata(meta)
		}
		return &meta, nil
	}

	// Only run delisted/package fallbacks when Steam actually reported unlisted (not on transient/429 outages).
	if sawUnlisted && ctx.Err() == nil {
		if fallbackMeta := s.fetchFallbackMetadata(ctx, appID, priority); fallbackMeta != nil {
			if s.db != nil {
				_ = s.db.SaveSteamMetadata(*fallbackMeta)
			}
			return fallbackMeta, nil
		}
		if packageMeta := s.fetchPackageMetadata(ctx, appID, priority); packageMeta != nil {
			if s.db != nil {
				_ = s.db.SaveSteamMetadata(*packageMeta)
			}
			return packageMeta, nil
		}
		return nil, fmt.Errorf("%w: appid %d across regions", ErrNotFound, appID)
	}

	if sawTransient && lastErr != nil {
		return nil, lastErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: appid %d", ErrNotFound, appID)
}

func normalizeVideoURL(raw string) string {
	if raw == "" {
		return ""
	}
	raw = strings.ReplaceAll(raw, "http://", "https://")
	return strings.ReplaceAll(raw, "video.fastly.steamstatic.com", "video.akamai.steamstatic.com")
}

// fetchFallbackMetadata generates deterministic CDN metadata for unlisted/delisted games using ONE community HTML scrape.
func (s *SteamService) fetchFallbackMetadata(ctx context.Context, appID int, priority bool) *database.SteamMetadata {
	baseCDN := fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d", appID)
	headerImage := fmt.Sprintf("%s/header.jpg", baseCDN)
	capsuleImage := fmt.Sprintf("%s/capsule_616x353.jpg", baseCDN)
	backgroundImage := fmt.Sprintf("%s/page_bg_generated_v6b.jpg", baseCDN)

	if !s.verifyCDNAssetCtx(ctx, headerImage, priority) && !s.verifyCDNAssetCtx(ctx, capsuleImage, priority) {
		return nil
	}

	title, iconURL := s.fetchCommunityHubInfo(ctx, appID, priority)
	if iconURL == "" {
		iconURL, _ = s.fetchGameIconInternal(ctx, appID, title, priority, false)
	}
	tags := s.FetchAppTagsCtx(ctx, appID, priority)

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

// fetchPackageMetadata queries Steam store packagedetails API for Steam Package/SubIDs.
func (s *SteamService) fetchPackageMetadata(ctx context.Context, packageID int, priority bool) *database.SteamMetadata {
	endpoint := fmt.Sprintf("https://store.steampowered.com/api/packagedetails?packageids=%d&cc=US&l=russian", packageID)
	body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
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

	if len(data.Apps) > 0 && data.Apps[0].ID > 0 {
		if primaryMeta, err := s.FetchAppDetailsCtx(ctx, data.Apps[0].ID, priority); err == nil && primaryMeta != nil {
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

	log.Printf("[Steam] Successfully resolved package/subid %d (\"%s\") with %d apps", packageID, title, len(data.Apps))
	return &meta
}
