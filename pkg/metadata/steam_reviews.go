package metadata

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// FetchSteamReviewSummary queries Steam's official appreviews API for community score & review count
func (s *SteamService) FetchSteamReviewSummary(appID int) (string, int, int, int) {
	if appID <= 0 {
		return "", 0, 0, 0
	}
	if s.memCache != nil {
		if desc, pct, tot, pos, ok := s.memCache.GetReviewSummary(appID); ok {
			return desc, pct, tot, pos
		}
	}

	key := fmt.Sprintf("reviews:%d", appID)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		s.limiter.TakeFast(false)

		endpoint := fmt.Sprintf("https://store.steampowered.com/ajaxappreviews/%d?json=1&language=all&purchase_type=all&l=russian&num_per_page=1", appID)
		req, err := http.NewRequest("GET", endpoint, nil)
		if err != nil {
			return reviewSummaryData{}, nil
		}
		req.Header.Set("User-Agent", steamUserAgent)
		req.Header.Set("Cookie", steamAgeCookie)

		resp, err := s.httpClient.Do(req)
		if err != nil {
			return reviewSummaryData{}, nil
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return reviewSummaryData{}, nil
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return reviewSummaryData{}, nil
		}

		var revResp SteamReviewSummaryResponse
		if err := json.Unmarshal(body, &revResp); err != nil {
			return reviewSummaryData{}, nil
		}

		total := revResp.QuerySummary.TotalReviews
		pos := revResp.QuerySummary.TotalPositive
		desc := revResp.QuerySummary.ReviewScoreDesc

		percent := 0
		if total > 0 {
			percent = int(math.Round(float64(pos) / float64(total) * 100))
		}

		data := reviewSummaryData{Desc: desc, Percent: percent, Total: total, Pos: pos}
		if s.memCache != nil && total > 0 {
			s.memCache.SetReviewSummary(appID, desc, percent, total, pos, 30*time.Minute)
		}
		return data, nil
	})

	if r, ok := res.(reviewSummaryData); ok {
		return r.Desc, r.Percent, r.Total, r.Pos
	}
	return "", 0, 0, 0
}

func formatPlaytimeHours(minutes int) string {
	if minutes <= 0 {
		return "0 ч."
	}
	hours := float64(minutes) / 60.0
	if hours < 0.1 {
		return "< 0.1 ч."
	}
	if hours < 10 {
		return fmt.Sprintf("%.1f ч.", hours)
	}
	return fmt.Sprintf("%d ч.", int(math.Round(hours)))
}

// FetchReviews fetches depersonalized community reviews from Steam's official API with pagination support
func (s *SteamService) FetchReviews(appID int, cursor string, language string) (*SteamReviewsResponse, error) {
	if appID <= 0 {
		return &SteamReviewsResponse{Reviews: []SteamAnonymizedReview{}, HasMore: false}, nil
	}
	cleanLang := strings.TrimSpace(strings.ToLower(language))
	if cleanLang == "" {
		cleanLang = "russian"
	}
	cleanCursor := strings.TrimSpace(cursor)
	if cleanCursor == "" {
		cleanCursor = "*"
	}

	cacheKey := fmt.Sprintf("%d:%s:%s", appID, cleanLang, cleanCursor)
	if val, ok := s.reviewsListCache.Load(cacheKey); ok {
		if item, ok := val.(steamReviewsCacheItem); ok && time.Now().Before(item.expiresAt) {
			return item.data, nil
		}
	}

	key := fmt.Sprintf("fetch_revs:%s", cacheKey)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		s.limiter.TakeFast(true)

		endpoint := fmt.Sprintf(
			"https://store.steampowered.com/ajaxappreviews/%d?json=1&cursor=%s&language=%s&filter=all&review_type=all&purchase_type=all&num_per_page=10",
			appID,
			url.QueryEscape(cleanCursor),
			url.QueryEscape(cleanLang),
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
			return nil, fmt.Errorf("steam reviews api returned status %d", resp.StatusCode)
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}

		var raw steamRawReviewsResponse
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}

		response := &SteamReviewsResponse{
			Reviews:      make([]SteamAnonymizedReview, 0, len(raw.Reviews)),
			Cursor:       raw.Cursor,
			TotalReviews: raw.QuerySummary.TotalReviews,
			HasMore:      false,
		}

		for _, r := range raw.Reviews {
			cleanText := strings.TrimSpace(r.Review)
			if cleanText == "" {
				continue
			}

			item := SteamAnonymizedReview{
				ID:               r.RecommendationID,
				VotedUp:          r.VotedUp,
				Review:           cleanText,
				PlaytimeHours:    formatPlaytimeHours(r.Author.PlaytimeForever),
				VotesUp:          r.VotesUp,
				VotesFunny:       r.VotesFunny,
				TimestampCreated: r.TimestampCreated,
				Language:         r.Language,
			}
			if r.Author.PlaytimeAtReview > 0 && r.Author.PlaytimeAtReview != r.Author.PlaytimeForever {
				item.PlaytimeAtReview = formatPlaytimeHours(r.Author.PlaytimeAtReview)
			}
			response.Reviews = append(response.Reviews, item)
		}

		if len(raw.Reviews) > 0 && raw.Cursor != "" && raw.Cursor != cleanCursor {
			response.HasMore = true
		}

		s.reviewsListCache.Store(cacheKey, steamReviewsCacheItem{
			data:      response,
			expiresAt: time.Now().Add(10 * time.Minute),
		})

		return response, nil
	})

	if err != nil {
		return &SteamReviewsResponse{Reviews: []SteamAnonymizedReview{}, HasMore: false}, err
	}

	if r, ok := res.(*SteamReviewsResponse); ok {
		return r, nil
	}
	return &SteamReviewsResponse{Reviews: []SteamAnonymizedReview{}, HasMore: false}, nil
}
