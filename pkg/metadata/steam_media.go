package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

const (
	iconHitTTL  = 2 * time.Hour
	iconMissTTL = 6 * time.Hour
	tagsHitTTL  = 30 * time.Minute
	tagsMissTTL = 2 * time.Hour
	cdnHitTTL   = 12 * time.Hour
	cdnMissTTL  = 1 * time.Hour
)

// FetchGameIcon retrieves the authentic game icon from Steam Community Search or SteamGridDB.
func (s *SteamService) FetchGameIcon(appID int, gameTitle string) string {
	return s.FetchGameIconCtx(context.Background(), appID, gameTitle, false)
}

// FetchGameIconCtx retrieves the authentic game icon with context cancellation, negative caching, and SingleFlight.
func (s *SteamService) FetchGameIconCtx(ctx context.Context, appID int, gameTitle string, priority bool) string {
	if ctx == nil {
		ctx = context.Background()
	}
	if appID > 0 && s.memCache != nil {
		if cached, ok := s.memCache.GetIcon(appID); ok {
			return cached
		}
	}
	if s.isCommunityOnly() {
		return ""
	}

	cleanTitle := remote.SanitizeForSteamSearch(gameTitle)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(gameTitle)
	}

	key := fmt.Sprintf("icon:%d:%s", appID, cleanTitle)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		icon, definitive := s.fetchGameIconInternal(ctx, appID, cleanTitle, priority, true)
		if appID > 0 && s.memCache != nil {
			if icon != "" {
				s.memCache.SetIconResult(appID, icon, iconHitTTL)
			} else if definitive {
				s.memCache.SetIconResult(appID, "", iconMissTTL)
			}
		}
		return icon, nil
	})

	if icon, ok := res.(string); ok {
		return icon
	}
	return ""
}

func (s *SteamService) fetchGameIconInternal(ctx context.Context, appID int, cleanTitle string, priority bool, allowHubScrape bool) (icon string, definitive bool) {
	definitive = true

	// 1. Try Steam Community SearchApps endpoint
	if cleanTitle != "" {
		endpoint := fmt.Sprintf(
			"https://steamcommunity.com/actions/SearchApps/%s",
			url.PathEscape(cleanTitle),
		)
		body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
		if err != nil {
			if isTransientError(err) {
				definitive = false
			}
		} else {
			var items []SteamCommunitySearchItem
			if json.Unmarshal(body, &items) == nil {
				targetStr := fmt.Sprintf("%d", appID)
				for _, it := range items {
					if appID > 0 && it.AppID == targetStr && it.Icon != "" {
						return it.Icon, true
					}
				}
				for _, it := range items {
					if it.Icon != "" && CalculateTitleSimilarity(cleanTitle, it.Name) >= 0.75 {
						return it.Icon, true
					}
				}
			}
		}
	}

	// 2. If appID > 0, extract directly from official Steam Community app page (single shared scraper)
	if appID > 0 && allowHubScrape && ctx.Err() == nil && !(priority && s.limiter.InCooldown()) {
		_, hubIcon := s.fetchCommunityHubInfo(ctx, appID, priority)
		if hubIcon != "" {
			return hubIcon, true
		}
	}

	// 3. Try SteamGridDB for authentic game icon
	if s.sgdb != nil && cleanTitle != "" && ctx.Err() == nil {
		if sgdbAssets, err := s.sgdb.FindAssetsForGameCtx(ctx, cleanTitle); err == nil && sgdbAssets != nil {
			if sgdbAssets.IconURL != "" {
				return sgdbAssets.IconURL, true
			}
		}
	}

	return "", definitive
}

// FetchAppTags fetches popular user tags for a Steam app using the lightweight apphoverpublic endpoint.
func (s *SteamService) FetchAppTags(appID int) []string {
	return s.FetchAppTagsCtx(context.Background(), appID, false)
}

// FetchAppTagsCtx fetches popular user tags with context cancellation, EN fallback, and negative caching.
func (s *SteamService) FetchAppTagsCtx(ctx context.Context, appID int, priority bool) []string {
	if appID <= 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.memCache != nil {
		if tags, ok := s.memCache.GetTags(appID); ok {
			return tags
		}
	}
	if s.isCommunityOnly() {
		return nil
	}

	key := fmt.Sprintf("tags:%d", appID)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		tags, definitive := s.fetchAppTagsByLang(ctx, appID, "russian", priority)
		if len(tags) == 0 && ctx.Err() == nil {
			enTags, enDef := s.fetchAppTagsByLang(ctx, appID, "english", priority)
			if len(enTags) > 0 {
				tags = enTags
				definitive = true
			} else if !enDef {
				definitive = false
			}
		}
		if s.memCache != nil {
			if len(tags) > 0 {
				s.memCache.SetTags(appID, tags, tagsHitTTL)
			} else if definitive {
				s.memCache.SetTags(appID, []string{}, tagsMissTTL)
			}
		}
		return tags, nil
	})

	if t, ok := res.([]string); ok {
		return t
	}
	return nil
}

func (s *SteamService) fetchAppTagsByLang(ctx context.Context, appID int, lang string, priority bool) (tags []string, definitive bool) {
	endpoint := fmt.Sprintf("https://store.steampowered.com/apphoverpublic/%d?l=%s", appID, lang)
	body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
	if err != nil {
		return nil, !isTransientError(err)
	}
	return parseTagsHTML(body), true
}

// verifyCDNAsset performs a lightweight check to confirm asset presence on Steam CDN.
func (s *SteamService) verifyCDNAsset(assetURL string) bool {
	return s.verifyCDNAssetCtx(context.Background(), assetURL, false)
}

func (s *SteamService) verifyCDNAssetCtx(ctx context.Context, assetURL string, priority bool) bool {
	if assetURL == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.memCache != nil {
		if valid, ok := s.memCache.GetCDN(assetURL); ok {
			return valid
		}
	}

	if err := s.limiter.TakeFastCtx(ctx, priority); err != nil {
		return false
	}

	// Fast HEAD first
	if req, err := http.NewRequestWithContext(ctx, http.MethodHead, assetURL, nil); err == nil {
		req.Header.Set("User-Agent", steamUserAgent)
		if resp, err := s.httpClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if s.memCache != nil {
					s.memCache.SetCDN(assetURL, true, cdnHitTTL)
				}
				return true
			}
		}
	}

	// Fallback to GET Range: bytes=0-0
	reqRange, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return false
	}
	reqRange.Header.Set("User-Agent", steamUserAgent)
	reqRange.Header.Set("Range", "bytes=0-0")

	respRange, err := s.httpClient.Do(reqRange)
	if err != nil {
		return false
	}
	defer respRange.Body.Close()

	valid := respRange.StatusCode == http.StatusOK || respRange.StatusCode == http.StatusPartialContent
	if s.memCache != nil {
		ttl := cdnMissTTL
		if valid {
			ttl = cdnHitTTL
		}
		s.memCache.SetCDN(assetURL, valid, ttl)
	}
	return valid
}

// IsHorizontalAsset returns true if an image URL is known to be a horizontal banner or capsule.
func IsHorizontalAsset(url string) bool {
	if url == "" {
		return false
	}
	u := strings.ToLower(url)
	return strings.Contains(u, "capsule_231x87") ||
		strings.Contains(u, "capsule_616x353") ||
		strings.Contains(u, "capsule_467x181") ||
		strings.Contains(u, "header.jpg") ||
		strings.Contains(u, "header_alt")
}

// GetSteamGridCover returns a portrait 600x900 cover from SteamGridDB for the given title.
func (s *SteamService) GetSteamGridCover(title string) (string, error) {
	if s.isCommunityOnly() {
		return "", ErrCommunityOnlyMiss
	}
	if s.sgdb == nil {
		return "", fmt.Errorf("steamgriddb service not initialized")
	}
	clean := remote.SanitizeForSteamSearch(title)
	if clean == "" {
		clean = strings.TrimSpace(title)
	}
	if clean == "" {
		return "", fmt.Errorf("empty title")
	}
	assets, err := s.sgdb.FindAssetsForGame(clean)
	if err != nil {
		return "", err
	}
	if assets == nil || assets.CoverURL == "" {
		return "", fmt.Errorf("no portrait cover found on steamgriddb for %q", title)
	}
	return assets.CoverURL, nil
}

// GetSteamGridBanner returns a landscape or portrait banner/cover from SteamGridDB for the given title.
func (s *SteamService) GetSteamGridBanner(title string) (string, error) {
	if s.isCommunityOnly() {
		return "", ErrCommunityOnlyMiss
	}
	if s.sgdb == nil {
		return "", fmt.Errorf("steamgriddb service not initialized")
	}
	clean := remote.SanitizeForSteamSearch(title)
	if clean == "" {
		clean = strings.TrimSpace(title)
	}
	if clean == "" {
		return "", fmt.Errorf("empty title")
	}
	assets, err := s.sgdb.FindAssetsForGame(clean)
	if err != nil {
		return "", err
	}
	if assets == nil {
		return "", fmt.Errorf("no assets found on steamgriddb for %q", title)
	}
	if assets.BackgroundURL != "" {
		return assets.BackgroundURL, nil
	}
	if assets.HeaderURL != "" {
		return assets.HeaderURL, nil
	}
	if assets.CoverURL != "" {
		return assets.CoverURL, nil
	}
	return "", fmt.Errorf("no artwork found on steamgriddb for %q", title)
}

// GetSteamGridLogo returns a transparent logo from SteamGridDB for the given title.
func (s *SteamService) GetSteamGridLogo(title string) (string, error) {
	if s.isCommunityOnly() {
		return "", ErrCommunityOnlyMiss
	}
	if s.sgdb == nil {
		return "", fmt.Errorf("steamgriddb service not initialized")
	}
	clean := remote.SanitizeForSteamSearch(title)
	if clean == "" {
		clean = strings.TrimSpace(title)
	}
	if clean == "" {
		return "", fmt.Errorf("empty title")
	}
	assets, err := s.sgdb.FindAssetsForGame(clean)
	if err != nil {
		return "", err
	}
	if assets == nil || assets.LogoURL == "" {
		return "", fmt.Errorf("no logo found on steamgriddb for %q", title)
	}
	return assets.LogoURL, nil
}
