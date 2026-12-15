package metadata

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

// FetchGameIcon retrieves the authentic game icon from Steam Community Search or SteamGridDB.
// Strictly returns only genuine icons; never falls back to banners, capsules, covers, or logos.
func (s *SteamService) FetchGameIcon(appID int, gameTitle string) string {
	if appID > 0 && s.memCache != nil {
		if cached, ok := s.memCache.GetIcon(appID); ok && cached != "" {
			return cached
		}
	}

	cleanTitle := remote.SanitizeForSteamSearch(gameTitle)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(gameTitle)
	}

	key := fmt.Sprintf("icon:%d:%s", appID, cleanTitle)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		icon := s.fetchGameIconInternal(appID, cleanTitle)
		if icon != "" && appID > 0 && s.memCache != nil {
			s.memCache.SetIcon(appID, icon, 2*time.Hour)
		}
		return icon, nil
	})

	if icon, ok := res.(string); ok {
		return icon
	}
	return ""
}

func (s *SteamService) fetchGameIconInternal(appID int, cleanTitle string) string {
	// 1. Try Steam Community SearchApps endpoint
	if cleanTitle != "" {
		s.limiter.TakeFast(false)
		endpoint := fmt.Sprintf(
			"https://steamcommunity.com/actions/SearchApps/%s",
			url.PathEscape(cleanTitle),
		)

		req, err := http.NewRequest("GET", endpoint, nil)
		if err == nil {
			req.Header.Set("User-Agent", steamUserAgent)
			req.Header.Set("Cookie", steamAgeCookie)

			if resp, err := s.httpClient.Do(req); err == nil {
				if resp.StatusCode == http.StatusOK {
					if body, err := io.ReadAll(resp.Body); err == nil {
						var items []SteamCommunitySearchItem
						if err := json.Unmarshal(body, &items); err == nil {
							targetStr := fmt.Sprintf("%d", appID)
							// Exact AppID match
							for _, it := range items {
								if appID > 0 && it.AppID == targetStr {
									if it.Icon != "" {
										resp.Body.Close()
										return it.Icon
									}
								}
							}
							// Title similarity match if appID <= 0 or not matched above
							for _, it := range items {
								sim := CalculateTitleSimilarity(cleanTitle, it.Name)
								if sim >= 0.75 && it.Icon != "" {
									resp.Body.Close()
									return it.Icon
								}
							}
						}
					}
				}
				resp.Body.Close()
			}
		}
	}

	// 2. If appID > 0, extract directly from official Steam Community app page
	if appID > 0 {
		s.limiter.TakeFast(false)
		appURL := fmt.Sprintf("https://steamcommunity.com/app/%d", appID)
		req, err := http.NewRequest("GET", appURL, nil)
		if err == nil {
			req.Header.Set("User-Agent", steamUserAgent)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
			req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
			req.Header.Set("Cookie", steamAgeCookie)
			if resp, err := s.httpClient.Do(req); err == nil {
				if resp.StatusCode == http.StatusOK {
					body, err := io.ReadAll(resp.Body)
					resp.Body.Close()
					if err == nil {
						pattern := fmt.Sprintf(`(?i)https://[^"'\s]+(?:community_assets/images/apps|steamcommunity/public/images/apps)/%d/[a-f0-9]+(?:\.jpg|\.ico|\.png)`, appID)
						re := regexp.MustCompile(pattern)
						if match := re.FindString(string(body)); match != "" {
							return match
						}
					}
				} else {
					resp.Body.Close()
				}
			}
		}
	}

	// 3. Try SteamGridDB for authentic game icon
	if s.sgdb != nil && cleanTitle != "" {
		if sgdbAssets, err := s.sgdb.FindAssetsForGame(cleanTitle); err == nil && sgdbAssets != nil {
			if sgdbAssets.IconURL != "" {
				return sgdbAssets.IconURL
			}
		}
	}

	return ""
}

// FetchAppTags fetches popular user tags for a Steam app using the lightweight apphoverpublic endpoint
func (s *SteamService) FetchAppTags(appID int) []string {
	if appID <= 0 {
		return nil
	}
	if s.memCache != nil {
		if tags, ok := s.memCache.GetTags(appID); ok {
			return tags
		}
	}

	key := fmt.Sprintf("tags:%d", appID)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		tags := s.fetchAppTagsInternal(appID)
		if s.memCache != nil && len(tags) > 0 {
			s.memCache.SetTags(appID, tags, 30*time.Minute)
		}
		return tags, nil
	})

	if t, ok := res.([]string); ok {
		return t
	}
	return nil
}

func (s *SteamService) fetchAppTagsInternal(appID int) []string {
	s.limiter.TakeFast(false)

	endpoint := fmt.Sprintf("https://store.steampowered.com/apphoverpublic/%d?l=russian", appID)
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

	matches := appTagRegex.FindAllStringSubmatch(string(body), -1)
	if len(matches) == 0 {
		// Fallback to English if no Russian tags were parsed
		return s.fetchAppTagsEnglish(appID)
	}

	var tags []string
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) > 1 {
			tag := strings.TrimSpace(html.UnescapeString(m[1]))
			if tag != "" && !seen[strings.ToLower(tag)] {
				seen[strings.ToLower(tag)] = true
				tags = append(tags, tag)
				if len(tags) >= 15 {
					break
				}
			}
		}
	}

	return tags
}

func (s *SteamService) fetchAppTagsEnglish(appID int) []string {
	s.limiter.TakeFast(false)

	endpoint := fmt.Sprintf("https://store.steampowered.com/apphoverpublic/%d?l=english", appID)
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

	matches := appTagRegex.FindAllStringSubmatch(string(body), -1)
	var tags []string
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) > 1 {
			tag := strings.TrimSpace(html.UnescapeString(m[1]))
			if tag != "" && !seen[strings.ToLower(tag)] {
				seen[strings.ToLower(tag)] = true
				tags = append(tags, tag)
				if len(tags) >= 15 {
					break
				}
			}
		}
	}
	return tags
}

// verifyCDNAsset performs a lightweight check to confirm asset presence on Steam CDN
func (s *SteamService) verifyCDNAsset(assetURL string) bool {
	if assetURL == "" {
		return false
	}
	if val, ok := s.cdnCache.Load(assetURL); ok {
		return val.(bool)
	}

	s.limiter.TakeFast(false)

	// Try fast HEAD first
	req, err := http.NewRequest("HEAD", assetURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", steamUserAgent)
		resp, err := s.httpClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.cdnCache.Store(assetURL, true)
				return true
			}
		}
	}

	// Fallback to GET with Range: bytes=0-0 (supported by all Steam CDNs, fetches only 1 byte)
	reqRange, err := http.NewRequest("GET", assetURL, nil)
	if err != nil {
		s.cdnCache.Store(assetURL, false)
		return false
	}
	reqRange.Header.Set("User-Agent", steamUserAgent)
	reqRange.Header.Set("Range", "bytes=0-0")

	respRange, err := s.httpClient.Do(reqRange)
	if err != nil {
		s.cdnCache.Store(assetURL, false)
		return false
	}
	defer respRange.Body.Close()

	valid := respRange.StatusCode == http.StatusOK || respRange.StatusCode == http.StatusPartialContent
	s.cdnCache.Store(assetURL, valid)
	return valid
}

// IsHorizontalAsset returns true if an image URL is known to be a horizontal banner or capsule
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

// GetSteamGridCover returns a portrait 600x900 cover from SteamGridDB for the given title
func (s *SteamService) GetSteamGridCover(title string) (string, error) {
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

// GetSteamGridBanner returns a landscape or portrait banner/cover from SteamGridDB for the given title
func (s *SteamService) GetSteamGridBanner(title string) (string, error) {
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

// GetSteamGridLogo returns a transparent logo from SteamGridDB for the given title
func (s *SteamService) GetSteamGridLogo(title string) (string, error) {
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
