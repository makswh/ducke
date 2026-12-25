package metadata

import (
	"bytes"
	"encoding/json"
	"time"

	"gamevault/pkg/database"
)

// SteamReviewSummaryResponse matches Steam's appreviews query_summary schema
type SteamReviewSummaryResponse struct {
	Success      int `json:"success"`
	QuerySummary struct {
		NumReviews      int    `json:"num_reviews"`
		ReviewScore     int    `json:"review_score"`
		ReviewScoreDesc string `json:"review_score_desc"`
		TotalPositive   int    `json:"total_positive"`
		TotalNegative   int    `json:"total_negative"`
		TotalReviews    int    `json:"total_reviews"`
	} `json:"query_summary"`
}

// SteamCommunitySearchItem represents an item returned by Steam Community SearchApps endpoint
type SteamCommunitySearchItem struct {
	AppID string `json:"appid"`
	Name  string `json:"name"`
	Logo  string `json:"logo"`
	Icon  string `json:"icon"`
}

// SteamSearchResultItem represents an item returned by Steam Store Search
type SteamSearchResultItem struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	TinyImage string `json:"tiny_image"`
}

type SteamSearchResponse struct {
	Total int                     `json:"total"`
	Items []SteamSearchResultItem `json:"items"`
}

// SteamCandidate represents a scored matching candidate for UI or auto-matching
type SteamCandidate struct {
	AppID     int     `json:"appId"`
	Name      string  `json:"name"`
	TinyImage string  `json:"tinyImage"`
	Score     float64 `json:"score"`
}

// FlexibleRequirements safely decodes Steam requirements which can be an object, an empty array "[]", or null
type FlexibleRequirements struct {
	Minimum     string `json:"minimum"`
	Recommended string `json:"recommended"`
}

func (f *FlexibleRequirements) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		f.Minimum = ""
		f.Recommended = ""
		return nil
	}
	type Alias FlexibleRequirements
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		f.Minimum = ""
		f.Recommended = ""
		return nil
	}
	*f = FlexibleRequirements(aux)
	return nil
}

// FlexibleMetacritic safely decodes Metacritic which can be an object, an empty array "[]", or null
type FlexibleMetacritic struct {
	Score int    `json:"score"`
	URL   string `json:"url"`
}

func (f *FlexibleMetacritic) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		f.Score = 0
		f.URL = ""
		return nil
	}
	type Alias FlexibleMetacritic
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		f.Score = 0
		f.URL = ""
		return nil
	}
	*f = FlexibleMetacritic(aux)
	return nil
}

// FlexibleMovieMedia safely decodes movie media which can be an object or empty array "[]"
type FlexibleMovieMedia struct {
	SD  string `json:"480"`
	Max string `json:"max"`
}

func (f *FlexibleMovieMedia) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		f.SD = ""
		f.Max = ""
		return nil
	}
	type Alias FlexibleMovieMedia
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		f.SD = ""
		f.Max = ""
		return nil
	}
	*f = FlexibleMovieMedia(aux)
	return nil
}

// SteamAppDetailsData matches Steam's appdetails API schema
type SteamAppDetailsData struct {
	Type                string               `json:"type"`
	Name                string               `json:"name"`
	SteamAppID          int                  `json:"steam_appid"`
	RequiredAge         interface{}          `json:"required_age"`
	IsFree              bool                 `json:"is_free"`
	DetailedDescription string               `json:"detailed_description"`
	ShortDescription    string               `json:"short_description"`
	HeaderImage         string               `json:"header_image"`
	CapsuleImage        string               `json:"capsule_image"`
	BackgroundImage     string               `json:"background"`
	BackgroundRaw       string               `json:"background_raw"`
	Website             string               `json:"website"`
	PCRequirements      FlexibleRequirements `json:"pc_requirements"`
	MacRequirements     FlexibleRequirements `json:"mac_requirements"`
	LinuxRequirements   FlexibleRequirements `json:"linux_requirements"`
	Developers          []string             `json:"developers"`
	Publishers          []string             `json:"publishers"`
	Metacritic          FlexibleMetacritic   `json:"metacritic"`
	Genres              []struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	} `json:"genres"`
	Screenshots []struct {
		ID            int    `json:"id"`
		PathThumbnail string `json:"path_thumbnail"`
		PathFull      string `json:"path_full"`
	} `json:"screenshots"`
	Movies []struct {
		ID        int                `json:"id"`
		Name      string             `json:"name"`
		Thumbnail string             `json:"thumbnail"`
		HLSH264   string             `json:"hls_h264"`
		DashH264  string             `json:"dash_h264"`
		DashAV1   string             `json:"dash_av1"`
		Webm      FlexibleMovieMedia `json:"webm"`
		MP4       FlexibleMovieMedia `json:"mp4"`
		Highlight bool               `json:"highlight"`
	} `json:"movies"`
	ReleaseDate struct {
		ComingSoon bool   `json:"coming_soon"`
		Date       string `json:"date"`
	} `json:"release_date"`
	ControllerSupport string `json:"controller_support"` // "full", "partial"
}

type SteamAppDetailsResponse map[string]struct {
	Success bool                `json:"success"`
	Data    SteamAppDetailsData `json:"data"`
}

// MetadataProgress contains information about active background Steam metadata sync
type MetadataProgress struct {
	IsSyncing   bool    `json:"isSyncing"`
	IsPaused    bool    `json:"isPaused"`
	Current     int     `json:"current"`
	Total       int     `json:"total"`
	CurrentGame string  `json:"currentGame"`
	SpeedPerMin float64 `json:"speedPerMin"`
	EtaSeconds  int     `json:"etaSeconds"`
}

// MetadataRecentItem represents a recently processed game in background metadata sync.
type MetadataRecentItem struct {
	GameID    int64  `json:"gameId"`
	Title     string `json:"title"`
	AppID     int    `json:"appId"`
	Status    string `json:"status"` // "steam" | "sgdb" | "p2p" | "not_found" | "backoff"
	Message   string `json:"message,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// MetadataDetailedStatus aggregates live progress, DB coverage, limiter state, and recent activity.
type MetadataDetailedStatus struct {
	Progress         MetadataProgress         `json:"progress"`
	Stats            database.MetadataDBStats `json:"stats"`
	IsRunning        bool                     `json:"isRunning"`
	IsPaused         bool                     `json:"isPaused"`
	CooldownSeconds  int                      `json:"cooldownSeconds"`
	BackoffCount     int                      `json:"backoffCount"`
	SessionProcessed int                      `json:"sessionProcessed"`
	SessionMatched   int                      `json:"sessionMatched"`
	SessionSgdb      int                      `json:"sessionSgdb"`
	SessionP2P       int                      `json:"sessionP2p"`
	SessionNotFound  int                      `json:"sessionNotFound"`
	SessionErrors    int                      `json:"sessionErrors"`
	StartedAt        int64                    `json:"startedAt"`
	RecentItems      []MetadataRecentItem     `json:"recentItems"`
}

type searchCacheEntry struct {
	appID int
	name  string
}

// SteamAnonymizedReview represents an authentic Steam user review with all personal identities stripped
type SteamAnonymizedReview struct {
	ID               string `json:"id"`
	VotedUp          bool   `json:"votedUp"`
	Review           string `json:"review"`
	PlaytimeHours    string `json:"playtimeHours"`
	PlaytimeAtReview string `json:"playtimeAtReview,omitempty"`
	VotesUp          int    `json:"votesUp"`
	VotesFunny       int    `json:"votesFunny"`
	TimestampCreated int64  `json:"timestampCreated"`
	Language         string `json:"language"`
}

// SteamReviewsResponse represents paginated anonymized Steam reviews
type SteamReviewsResponse struct {
	Reviews      []SteamAnonymizedReview `json:"reviews"`
	Cursor       string                  `json:"cursor"`
	TotalReviews int                     `json:"totalReviews"`
	HasMore      bool                    `json:"hasMore"`
}

type steamReviewsCacheItem struct {
	data      *SteamReviewsResponse
	expiresAt time.Time
}

type steamRawReviewAuthor struct {
	PlaytimeForever  int `json:"playtime_forever"`
	PlaytimeAtReview int `json:"playtime_at_review"`
}

type steamRawReviewItem struct {
	RecommendationID string               `json:"recommendationid"`
	Author           steamRawReviewAuthor `json:"author"`
	Language         string               `json:"language"`
	Review           string               `json:"review"`
	TimestampCreated int64                `json:"timestamp_created"`
	VotedUp          bool                 `json:"voted_up"`
	VotesUp          int                  `json:"votes_up"`
	VotesFunny       int                  `json:"votes_funny"`
}

type steamRawReviewsResponse struct {
	Success      int                  `json:"success"`
	QuerySummary struct {
		NumReviews   int `json:"num_reviews"`
		TotalReviews int `json:"total_reviews"`
	} `json:"query_summary"`
	Cursor  string               `json:"cursor"`
	Reviews []steamRawReviewItem `json:"reviews"`
}

type SteamPackageDetailsResponse map[string]struct {
	Success bool `json:"success"`
	Data    struct {
		Name        string `json:"name"`
		PageContent string `json:"page_content"`
		PageImage   string `json:"page_image"`
		HeaderImage string `json:"header_image"`
		SmallLogo   string `json:"small_logo"`
		Apps        []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"apps"`
	} `json:"data"`
}
