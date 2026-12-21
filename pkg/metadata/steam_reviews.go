package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

const (
	reviewHitTTL  = 30 * time.Minute
	reviewMissTTL = 1 * time.Hour
	reviewsPageTTL = 10 * time.Minute
)

// FetchSteamReviewSummary queries Steam's official appreviews API for community score & review count.
func (s *SteamService) FetchSteamReviewSummary(appID int) (string, int, int, int) {
	return s.FetchSteamReviewSummaryCtx(context.Background(), appID, false)
}

// FetchSteamReviewSummaryCtx queries Steam's review summary with context cancellation and negative caching.
func (s *SteamService) FetchSteamReviewSummaryCtx(ctx context.Context, appID int, priority bool) (string, int, int, int) {
	if appID <= 0 {
		return "", 0, 0, 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.memCache != nil {
		if desc, pct, tot, pos, ok := s.memCache.GetReviewSummary(appID); ok {
			return desc, pct, tot, pos
		}
	}

	key := fmt.Sprintf("reviews:%d", appID)
	res, _, _ := s.sf.Do(key, func() (interface{}, error) {
		endpoint := fmt.Sprintf("https://store.steampowered.com/ajaxappreviews/%d?json=1&language=all&purchase_type=all&l=russian&num_per_page=1", appID)
		body, _, err := s.doSteamGET(ctx, endpoint, false, priority, false)
		if err != nil {
			return reviewSummaryData{}, err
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
		if s.memCache != nil {
			ttl := reviewMissTTL
			if total > 0 {
				ttl = reviewHitTTL
			}
			s.memCache.SetReviewSummary(appID, desc, percent, total, pos, ttl)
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

// FetchReviews fetches depersonalized community reviews from Steam's official API with pagination support.
func (s *SteamService) FetchReviews(appID int, cursor string, language string) (*SteamReviewsResponse, error) {
	return s.FetchReviewsCtx(context.Background(), appID, cursor, language)
}

// FetchReviewsCtx fetches depersonalized community reviews with context cancellation and bounded cache.
func (s *SteamService) FetchReviewsCtx(ctx context.Context, appID int, cursor string, language string) (*SteamReviewsResponse, error) {
	if appID <= 0 {
		return &SteamReviewsResponse{Reviews: []SteamAnonymizedReview{}, HasMore: false}, nil
	}
	if ctx == nil {
		ctx = context.Background()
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
	if s.memCache != nil {
		if cached, ok := s.memCache.GetReviewsPage(cacheKey); ok {
			return cached, nil
		}
	}

	key := fmt.Sprintf("fetch_revs:%s", cacheKey)
	res, err, _ := s.sf.Do(key, func() (interface{}, error) {
		endpoint := fmt.Sprintf(
			"https://store.steampowered.com/ajaxappreviews/%d?json=1&cursor=%s&language=%s&filter=all&review_type=all&purchase_type=all&num_per_page=10",
			appID,
			url.QueryEscape(cleanCursor),
			url.QueryEscape(cleanLang),
		)

		body, _, err := s.doSteamGET(ctx, endpoint, false, true, false)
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

		if s.memCache != nil {
			s.memCache.SetReviewsPage(cacheKey, response, reviewsPageTTL)
		}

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
