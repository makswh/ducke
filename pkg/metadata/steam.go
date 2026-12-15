package metadata

import (
	"context"
	"net/http"
	"regexp"
	"sync"
	"time"

	"gamevault/pkg/database"
)

const (
	steamUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	steamAgeCookie = "birthtime=283993201; mature_content=1; wants_mature_content=1; lastagecheckage=1-January-1990; path=/;"
)

var (
	fallbackRegions = []string{"US", "KZ", "DE"}

	suggestAppIDRegex   = regexp.MustCompile(`data-ds-appid="(\d+)"`)
	suggestNameRegex    = regexp.MustCompile(`<div class="match_name">([^<]+)</div>`)
	suggestImgRegex     = regexp.MustCompile(`<div class="match_img">\s*<img\s+src="([^"]+)"`)
	communityTitleRegex = regexp.MustCompile(`(?i)<title>(?:Steam Community|Сообщество Steam|\S+)\s*::\s*([^<]+)</title>`)
	appHubNameRegex     = regexp.MustCompile(`(?i)<div[^>]*class="[^"]*apphub_AppName[^"]*"[^>]*>([^<]+)</div>`)
	appTagRegex         = regexp.MustCompile(`<div class="app_tag">([^<]+)</div>`)
)

type SteamService struct {
	db          *database.Database
	httpClient  *http.Client
	limiter     *AdaptiveLimiter
	memCache    *MemoryCache
	sf          *SingleFlightGroup
	sgdb        *SteamGridDBService
	workerCtx   context.Context
	cancelFunc  context.CancelFunc
	mu          sync.Mutex
	isEnriching bool
	progress    MetadataProgress
	onProgress       func(progress MetadataProgress)
	cdnCache         sync.Map // url string -> bool
	reviewsListCache sync.Map // cacheKey string -> steamReviewsCacheItem
}

func NewSteamService(db *database.Database) *SteamService {
	tr := &http.Transport{
		MaxIdleConns:        150,
		MaxIdleConnsPerHost: 30,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   false,
	}
	return &SteamService{
		db: db,
		httpClient: &http.Client{
			Timeout:   8 * time.Second,
			Transport: tr,
		},
		limiter:  NewAdaptiveLimiter(),
		memCache: NewMemoryCache(),
		sf:       NewSingleFlightGroup(),
		sgdb:     NewSteamGridDBService(""),
	}
}

// ClearMemoryCache flushes the in-memory metadata and candidate cache.
func (s *SteamService) ClearMemoryCache() {
	if s.memCache != nil {
		s.memCache.Clear()
	}
}

// GetProgress returns the current background metadata synchronization state
func (s *SteamService) GetProgress() MetadataProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.progress
}

func (s *SteamService) updateProgress(p MetadataProgress) {
	s.mu.Lock()
	s.progress = p
	cb := s.onProgress
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
}
