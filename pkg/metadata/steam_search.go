package metadata

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gamevault/pkg/remote"
)

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// querySteamSuggest queries Steam's modern store search endpoint which indexes all games including unreleased/upcoming/AAA
func (s *SteamService) querySteamSuggest(searchTitle, query, lang string, priority ...bool) ([]SteamCandidate, error) {
	isPriority := len(priority) > 0 && priority[0]
	s.limiter.TakeFast(isPriority)

	if lang == "" {
		lang = "english"
	}

	endpoint := fmt.Sprintf(
		"https://store.steampowered.com/search/suggest?term=%s&f=games&cc=US&l=%s",
		url.QueryEscape(query),
		lang,
	)

	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Cookie", steamAgeCookie)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
			s.limiter.TriggerCooldown(60 * time.Second)
		}
		return nil, fmt.Errorf("steam suggest returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	htmlContent := string(body)
	if strings.TrimSpace(htmlContent) == "" {
		return nil, nil
	}

	// Split items by match class
	blocks := strings.Split(htmlContent, `<a class="match`)
	var candidates []SteamCandidate

	for _, block := range blocks {
		if !strings.Contains(block, "data-ds-appid") {
			continue
		}

		appIDMatches := suggestAppIDRegex.FindStringSubmatch(block)
		nameMatches := suggestNameRegex.FindStringSubmatch(block)
		imgMatches := suggestImgRegex.FindStringSubmatch(block)

		if len(appIDMatches) < 2 || len(nameMatches) < 2 {
			continue
		}

		appID, err := strconv.Atoi(appIDMatches[1])
		if err != nil || appID == 0 {
			continue
		}

		name := strings.TrimSpace(html.UnescapeString(nameMatches[1]))
		img := ""
		if len(imgMatches) >= 2 {
			img = imgMatches[1]
		}

		score := CalculateTitleSimilarity(searchTitle, name)
		candidates = append(candidates, SteamCandidate{
			AppID:     appID,
			Name:      name,
			TinyImage: img,
			Score:     score,
		})
	}

	return candidates, nil
}

// queryLegacyStoreSearch queries Steam's legacy storesearch API endpoint as secondary source
func (s *SteamService) queryLegacyStoreSearch(searchTitle, query string, priority ...bool) ([]SteamCandidate, error) {
	isPriority := len(priority) > 0 && priority[0]
	s.limiter.TakeFast(isPriority)

	endpoint := fmt.Sprintf(
		"https://store.steampowered.com/api/storesearch/?term=%s&cc=US&l=english",
		url.QueryEscape(query),
	)

	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Cookie", steamAgeCookie)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
			s.limiter.TriggerCooldown(60 * time.Second)
		}
		return nil, fmt.Errorf("steam storesearch returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var searchResp SteamSearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, err
	}

	var candidates []SteamCandidate
	for _, item := range searchResp.Items {
		score := CalculateTitleSimilarity(searchTitle, item.Name)
		candidates = append(candidates, SteamCandidate{
			AppID:     item.ID,
			Name:      item.Name,
			TinyImage: item.TinyImage,
			Score:     score,
		})
	}

	return candidates, nil
}

// queryCommunitySearch queries Steam Community's SearchApps endpoint as a third-tier search fallback
func (s *SteamService) queryCommunitySearch(searchTitle, query string, priority ...bool) ([]SteamCandidate, error) {
	isPriority := len(priority) > 0 && priority[0]
	s.limiter.TakeFast(isPriority)

	endpoint := fmt.Sprintf(
		"https://steamcommunity.com/actions/SearchApps/%s",
		url.PathEscape(query),
	)

	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Cookie", steamAgeCookie)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steam community search returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var items []SteamCommunitySearchItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}

	var candidates []SteamCandidate
	for _, item := range items {
		appID, err := strconv.Atoi(item.AppID)
		if err != nil || appID == 0 {
			continue
		}
		score := CalculateTitleSimilarity(searchTitle, item.Name)
		img := item.Logo
		if img == "" {
			img = item.Icon
		}
		candidates = append(candidates, SteamCandidate{
			AppID:     appID,
			Name:      item.Name,
			TinyImage: img,
			Score:     score,
		})
	}

	return candidates, nil
}

// SearchSteamCandidates searches Steam Store with priority=true for on-demand interactive requests.
func (s *SteamService) SearchSteamCandidates(searchTitle string) ([]SteamCandidate, error) {
	return s.SearchSteamCandidatesWithPriority(searchTitle, true)
}

// SearchSteamCandidatesWithPriority searches Steam Store across Suggest, StoreSearch, and Community APIs.
func (s *SteamService) SearchSteamCandidatesWithPriority(searchTitle string, priority bool) ([]SteamCandidate, error) {
	if strings.TrimSpace(searchTitle) == "" {
		return nil, nil
	}

	canonical := remote.CleanCanonicalKey(searchTitle)
	if canonical == "" {
		canonical = strings.ToLower(strings.TrimSpace(searchTitle))
	}

	// 1. Check in-memory candidate cache
	if s.memCache != nil {
		if cached, ok := s.memCache.GetCandidates(canonical); ok {
			return cached, nil
		}
	}

	// 2. Coalesce concurrent search requests using SingleFlight
	key := "search:" + canonical
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		candidates, err := s.searchSteamCandidatesInternal(searchTitle, priority)
		if err == nil && s.memCache != nil && len(candidates) > 0 {
			s.memCache.SetCandidates(canonical, candidates, 30*time.Minute)
		}
		return candidates, err
	})
	if err != nil {
		return nil, err
	}
	if list, ok := res.([]SteamCandidate); ok {
		return list, nil
	}
	return nil, nil
}

func (s *SteamService) searchSteamCandidatesInternal(searchTitle string, priority bool) ([]SteamCandidate, error) {
	queries := GenerateSearchQueries(searchTitle)
	candidateMap := make(map[int]SteamCandidate)

QueryLoop:
	for _, query := range queries {
		// 1. Primary query: Steam English Suggest API
		suggestEnglish, err := s.querySteamSuggest(searchTitle, query, "english", priority)
		if err == nil {
			for _, c := range suggestEnglish {
				if existing, exists := candidateMap[c.AppID]; !exists || c.Score > existing.Score {
					candidateMap[c.AppID] = c
				}
			}
		}

		// If we found an exceptionally strong match (score >= 0.85), stop immediately!
		for _, c := range candidateMap {
			if c.Score >= 0.85 {
				break QueryLoop
			}
		}

		// 2. Multilingual query: Steam Russian Suggest API (only for titles containing Cyrillic characters)
		if hasCyrillic(searchTitle) || hasCyrillic(query) {
			suggestRussian, err := s.querySteamSuggest(searchTitle, query, "russian", priority)
			if err == nil {
				for _, c := range suggestRussian {
					if existing, exists := candidateMap[c.AppID]; !exists || c.Score > existing.Score {
						candidateMap[c.AppID] = c
					}
				}
			}

			for _, c := range candidateMap {
				if c.Score >= 0.85 {
					break QueryLoop
				}
			}
		}

		// 3. Fallback: StoreSearch API (only if no acceptable match >= 0.70)
		hasAcceptable := false
		for _, c := range candidateMap {
			if c.Score >= 0.70 {
				hasAcceptable = true
				break
			}
		}
		if !hasAcceptable {
			legacyResults, err := s.queryLegacyStoreSearch(searchTitle, query, priority)
			if err == nil {
				for _, c := range legacyResults {
					if existing, exists := candidateMap[c.AppID]; !exists || c.Score > existing.Score {
						candidateMap[c.AppID] = c
					}
				}
			}
		}

		for _, c := range candidateMap {
			if c.Score >= 0.85 {
				break QueryLoop
			}
		}

		// 4. Additional Fallback: Steam Community Search (finds unlisted/restricted games)
		hasHighConfidence := false
		for _, c := range candidateMap {
			if c.Score >= 0.70 {
				hasHighConfidence = true
				break
			}
		}
		if !hasHighConfidence {
			commResults, err := s.queryCommunitySearch(searchTitle, query, priority)
			if err == nil {
				for _, c := range commResults {
					if existing, exists := candidateMap[c.AppID]; !exists || c.Score > existing.Score {
						candidateMap[c.AppID] = c
					}
				}
			}
		}

		for _, c := range candidateMap {
			if c.Score >= 0.85 {
				break QueryLoop
			}
		}
	}

	var candidates []SteamCandidate
	for _, c := range candidateMap {
		candidates = append(candidates, c)
	}

	// Sort by highest similarity score first
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	return candidates, nil
}

// SearchGame searches Steam Store with priority=true and returns matching AppID and Name if confidence >= 0.70.
func (s *SteamService) SearchGame(searchTitle string) (int, string, error) {
	return s.SearchGameWithPriority(searchTitle, true)
}

// SearchGameWithPriority searches Steam Store with explicit rate-limiter priority and TTL caching for misses.
func (s *SteamService) SearchGameWithPriority(searchTitle string, priority bool) (int, string, error) {
	canonical := remote.CleanCanonicalKey(searchTitle)
	if canonical == "" {
		canonical = searchTitle
	}
	if s.memCache != nil {
		if appID, name, ok := s.memCache.GetSearchResult(canonical); ok {
			return appID, name, nil
		}
	}

	candidates, err := s.SearchSteamCandidatesWithPriority(searchTitle, priority)
	if err != nil {
		return 0, "", err
	}

	if len(candidates) == 0 {
		if s.memCache != nil {
			s.memCache.SetSearchResult(canonical, 0, "", 6*time.Hour)
		}
		return 0, "", nil
	}

	best := candidates[0]
	if best.Score >= 0.70 {
		if s.memCache != nil {
			s.memCache.SetSearchResult(canonical, best.AppID, best.Name, 12*time.Hour)
		}
		return best.AppID, best.Name, nil
	}

	if s.memCache != nil {
		s.memCache.SetSearchResult(canonical, 0, "", 6*time.Hour)
	}
	log.Printf("[Steam] Best candidate for %q was %q with score %.2f (rejected: below 0.70 threshold)", searchTitle, best.Name, best.Score)
	return 0, "", nil
}

// fetchCommunityGameTitle attempts to scrape the game title from the public Steam Community hub page
func (s *SteamService) fetchCommunityGameTitle(appID int) string {
	endpoint := fmt.Sprintf("https://steamcommunity.com/app/%d/", appID)
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
	req.Header.Set("Cookie", steamAgeCookie)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ""
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}

	content := string(body)

	// Try apphub_AppName first (most accurate on Community Hub)
	if nameMatch := appHubNameRegex.FindStringSubmatch(content); len(nameMatch) >= 2 {
		name := strings.TrimSpace(html.UnescapeString(nameMatch[1]))
		if name != "" {
			return name
		}
	}

	// Fallback to <title>
	if titleMatch := regexp.MustCompile(`(?i)<title>([^<]+)</title>`).FindStringSubmatch(content); len(titleMatch) >= 2 {
		t := strings.TrimSpace(html.UnescapeString(titleMatch[1]))
		if idx := strings.Index(t, "::"); idx != -1 {
			t = strings.TrimSpace(t[idx+2:])
		}
		if t != "" && !strings.EqualFold(t, "Steam Community") && !strings.EqualFold(t, "Сообщество Steam") {
			return t
		}
	}

	return ""
}
