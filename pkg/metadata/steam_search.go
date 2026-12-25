package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gamevault/pkg/database"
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

// querySteamSuggest queries Steam's modern store search endpoint which indexes all games including unreleased/upcoming/AAA.
func (s *SteamService) querySteamSuggest(ctx context.Context, searchTitle, query, lang string, priority bool) ([]SteamCandidate, error) {
	if lang == "" {
		lang = "english"
	}

	endpoint := fmt.Sprintf(
		"https://store.steampowered.com/search/suggest?term=%s&f=games&cc=US&l=%s",
		url.QueryEscape(query),
		lang,
	)

	body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
	if err != nil {
		return nil, err
	}

	htmlContent := string(body)
	if strings.TrimSpace(htmlContent) == "" {
		return nil, nil
	}

	blocks := strings.Split(htmlContent, `<a class="match`)
	candidates := make([]SteamCandidate, 0, len(blocks))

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

// queryLegacyStoreSearch queries Steam's legacy storesearch API endpoint as secondary source.
func (s *SteamService) queryLegacyStoreSearch(ctx context.Context, searchTitle, query string, priority bool) ([]SteamCandidate, error) {
	endpoint := fmt.Sprintf(
		"https://store.steampowered.com/api/storesearch/?term=%s&cc=US&l=english",
		url.QueryEscape(query),
	)

	body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
	if err != nil {
		return nil, err
	}

	var searchResp SteamSearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, err
	}

	candidates := make([]SteamCandidate, 0, len(searchResp.Items))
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
// and opportunistically caches any authentic icons returned in the response.
func (s *SteamService) queryCommunitySearch(ctx context.Context, searchTitle, query string, priority bool) ([]SteamCandidate, error) {
	endpoint := fmt.Sprintf(
		"https://steamcommunity.com/actions/SearchApps/%s",
		url.PathEscape(query),
	)

	body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
	if err != nil {
		return nil, err
	}

	var items []SteamCommunitySearchItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}

	candidates := make([]SteamCandidate, 0, len(items))
	for _, item := range items {
		appID, err := strconv.Atoi(item.AppID)
		if err != nil || appID == 0 {
			continue
		}
		if item.Icon != "" && s.memCache != nil {
			s.memCache.SetIconResult(appID, item.Icon, 2*time.Hour)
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
	return s.SearchSteamCandidatesCtx(context.Background(), searchTitle, true)
}

// SearchSteamCandidatesWithPriority searches Steam Store across Suggest, StoreSearch, and Community APIs.
func (s *SteamService) SearchSteamCandidatesWithPriority(searchTitle string, priority bool) ([]SteamCandidate, error) {
	return s.SearchSteamCandidatesCtx(context.Background(), searchTitle, priority)
}

// SearchSteamCandidatesCtx searches Steam Store with context cancellation and SingleFlight deduplication.
func (s *SteamService) SearchSteamCandidatesCtx(ctx context.Context, searchTitle string, priority bool) ([]SteamCandidate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(searchTitle) == "" {
		return nil, nil
	}

	canonical := remote.CleanCanonicalKey(searchTitle)
	if canonical == "" {
		canonical = strings.ToLower(strings.TrimSpace(searchTitle))
	}

	if s.memCache != nil {
		if cached, ok := s.memCache.GetCandidates(canonical); ok {
			return cached, nil
		}
	}
	if s.isCommunityOnly() {
		return nil, ErrCommunityOnlyMiss
	}

	key := "search:" + canonical
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		candidates, err := s.searchSteamCandidatesInternal(ctx, searchTitle, priority)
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

func mergeCandidates(dst map[int]SteamCandidate, list []SteamCandidate) {
	for _, c := range list {
		if existing, exists := dst[c.AppID]; !exists || c.Score > existing.Score {
			dst[c.AppID] = c
		}
	}
}

func maxCandidateScore(m map[int]SteamCandidate) float64 {
	best := 0.0
	for _, c := range m {
		if c.Score > best {
			best = c.Score
		}
	}
	return best
}

func (s *SteamService) searchSteamCandidatesInternal(ctx context.Context, searchTitle string, priority bool) ([]SteamCandidate, error) {
	queries := GenerateSearchQueries(searchTitle)
	candidateMap := make(map[int]SteamCandidate)
	var lastRateErr error

	for _, query := range queries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// 1. Primary query: Steam English Suggest API
		suggestEnglish, err := s.querySteamSuggest(ctx, searchTitle, query, "english", priority)
		if err != nil {
			if errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				lastRateErr = err
				break
			}
		} else {
			mergeCandidates(candidateMap, suggestEnglish)
		}
		if maxCandidateScore(candidateMap) >= 0.85 {
			break
		}

		// 2. Multilingual query: Steam Russian Suggest API (only for Cyrillic titles)
		if hasCyrillic(searchTitle) || hasCyrillic(query) {
			suggestRussian, err := s.querySteamSuggest(ctx, searchTitle, query, "russian", priority)
			if err != nil {
				if errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					lastRateErr = err
					break
				}
			} else {
				mergeCandidates(candidateMap, suggestRussian)
			}
			if maxCandidateScore(candidateMap) >= 0.85 {
				break
			}
		}

		// 3. Fallback: StoreSearch API
		if maxCandidateScore(candidateMap) < 0.70 {
			legacyResults, err := s.queryLegacyStoreSearch(ctx, searchTitle, query, priority)
			if err != nil {
				if errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					lastRateErr = err
					break
				}
			} else {
				mergeCandidates(candidateMap, legacyResults)
			}
		}
		if maxCandidateScore(candidateMap) >= 0.85 {
			break
		}

		// 4. Additional Fallback: Steam Community Search
		if maxCandidateScore(candidateMap) < 0.70 {
			commResults, err := s.queryCommunitySearch(ctx, searchTitle, query, priority)
			if err != nil {
				if errors.Is(err, ErrRateLimited) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					lastRateErr = err
					break
				}
			} else {
				mergeCandidates(candidateMap, commResults)
			}
		}
		if maxCandidateScore(candidateMap) >= 0.85 {
			break
		}
	}

	if len(candidateMap) == 0 && lastRateErr != nil {
		return nil, lastRateErr
	}

	candidates := make([]SteamCandidate, 0, len(candidateMap))
	for _, c := range candidateMap {
		candidates = append(candidates, c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	return candidates, nil
}

// SearchGame searches Steam Store with priority=true and returns matching AppID and Name if confidence >= 0.70.
func (s *SteamService) SearchGame(searchTitle string) (int, string, error) {
	return s.SearchGameCtx(context.Background(), searchTitle, true)
}

// SearchGameWithPriority searches Steam Store with explicit rate-limiter priority and TTL caching for misses.
func (s *SteamService) SearchGameWithPriority(searchTitle string, priority bool) (int, string, error) {
	return s.SearchGameCtx(context.Background(), searchTitle, priority)
}

// SearchGameCtx searches Steam Store with context cancellation, rate-limiter priority, and TTL caching for misses.
func (s *SteamService) SearchGameCtx(ctx context.Context, searchTitle string, priority bool) (int, string, error) {
	canonical := remote.CleanCanonicalKey(searchTitle)
	if canonical == "" {
		canonical = searchTitle
	}
	if s.memCache != nil {
		if appID, name, ok := s.memCache.GetSearchResult(canonical); ok {
			return appID, name, nil
		}
	}

	// 1. Local SQLite title mapping check
	if s.db != nil {
		if appID, ok := s.db.LookupTitleMapping(canonical, searchTitle); ok && appID != 0 {
			if s.memCache != nil {
				s.memCache.SetSearchResult(canonical, appID, searchTitle, 12*time.Hour)
			}
			return appID, searchTitle, nil
		}
	}

	// 2. P2P-first title mapping lookup
	p2p := s.getP2PProvider()
	if p2p != nil && p2p.IsP2PEnabled() {
		p2pCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		appID, prov, found := p2p.LookupTitleMapping(p2pCtx, canonical, searchTitle)
		cancel()
		if found && appID != 0 {
			if s.db != nil {
				_, _ = s.db.UpsertTitleMappingWithTrust(database.MetadataTitleMapping{
					CanonicalKey: canonical,
					SearchTitle:  searchTitle,
					CleanTitle:   searchTitle,
					AppID:        appID,
				}, prov)
			}
			if s.memCache != nil {
				s.memCache.SetSearchResult(canonical, appID, searchTitle, 12*time.Hour)
			}
			return appID, searchTitle, nil
		}
	}
	if p2p != nil && p2p.IsCommunityOnly() {
		return 0, "", ErrCommunityOnlyMiss
	}

	candidates, err := s.SearchSteamCandidatesCtx(ctx, searchTitle, priority)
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
		if s.db != nil {
			_, _ = s.db.UpsertTitleMappingWithTrust(database.MetadataTitleMapping{
				CanonicalKey: canonical,
				SearchTitle:  searchTitle,
				CleanTitle:   best.Name,
				AppID:        best.AppID,
			}, database.MetadataProvenance{Source: "steam", TrustRank: database.TrustRankSteam})
		}
		return best.AppID, best.Name, nil
	}

	if s.memCache != nil {
		s.memCache.SetSearchResult(canonical, 0, "", 6*time.Hour)
	}
	log.Printf("[Steam] Best candidate for %q was %q with score %.2f (rejected: below 0.70 threshold)", searchTitle, best.Name, best.Score)
	return 0, "", nil
}

// fetchCommunityGameTitle returns the game title scraped from Steam Community hub.
func (s *SteamService) fetchCommunityGameTitle(appID int) string {
	title, _ := s.fetchCommunityHubInfo(context.Background(), appID, false)
	return title
}

// fetchCommunityHubInfo scrapes a Steam Community hub page ONCE to extract both title and authentic icon URL.
func (s *SteamService) fetchCommunityHubInfo(ctx context.Context, appID int, priority bool) (title string, iconURL string) {
	if appID <= 0 {
		return "", ""
	}
	endpoint := fmt.Sprintf("https://steamcommunity.com/app/%d/", appID)
	body, _, err := s.doSteamGET(ctx, endpoint, true, priority, false)
	if err != nil || len(body) == 0 {
		return "", ""
	}

	content := string(body)

	// Extract game title
	if nameMatch := appHubNameRegex.FindStringSubmatch(content); len(nameMatch) >= 2 {
		if name := strings.TrimSpace(html.UnescapeString(nameMatch[1])); name != "" {
			title = name
		}
	}
	if title == "" {
		if match := communityTitleRegex.FindStringSubmatch(content); len(match) >= 2 {
			t := strings.TrimSpace(html.UnescapeString(match[1]))
			if t != "" && !strings.EqualFold(t, "Steam Community") && !strings.EqualFold(t, "Сообщество Steam") {
				title = t
			}
		} else if titleMatch := htmlTitleRegex.FindStringSubmatch(content); len(titleMatch) >= 2 {
			t := strings.TrimSpace(html.UnescapeString(titleMatch[1]))
			if idx := strings.Index(t, "::"); idx != -1 {
				t = strings.TrimSpace(t[idx+2:])
			}
			if t != "" && !strings.EqualFold(t, "Steam Community") && !strings.EqualFold(t, "Сообщество Steam") {
				title = t
			}
		}
	}

	// Extract authentic icon matching this exact appID using precompiled regex
	targetID := strconv.Itoa(appID)
	allMatches := communityAssetURLRegex.FindAllStringSubmatch(content, -1)
	for _, m := range allMatches {
		if len(m) >= 2 && m[1] == targetID {
			iconURL = m[0]
			if s.memCache != nil {
				s.memCache.SetIconResult(appID, iconURL, 2*time.Hour)
			}
			break
		}
	}

	return title, iconURL
}
