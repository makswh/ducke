package metadata

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"sync"
	"time"

	"gamevault/pkg/database"
)

const (
	steamUserAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	steamAgeCookie      = "birthtime=283993201; mature_content=1; wants_mature_content=1; lastagecheckage=1-January-1990; path=/;"
	progressThrottle    = 200 * time.Millisecond
	backoffBaseDuration = 1 * time.Minute
	backoffMaxDuration  = 30 * time.Minute
	maxBackoffEntries   = 10000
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

type backoffEntry struct {
	attempts   int
	retryAfter time.Time
}

type SteamService struct {
	db             *database.Database
	httpClient     *http.Client
	limiter        *AdaptiveLimiter
	memCache       *MemoryCache
	sf             *SingleFlightGroup
	sgdb           *SteamGridDBService
	p2pProvider    P2PMetadataProvider
	imageCache     *SteamImageCache
	baseCtx        context.Context
	workerCtx      context.Context
	cancelFunc       context.CancelFunc
	workerWG         sync.WaitGroup
	mu               sync.Mutex
	isEnriching      bool
	isPaused         bool
	resumeCh         chan struct{}
	batchStartedAt   time.Time
	pausedAt         time.Time
	pausedDur        time.Duration
	sessionProcessed int
	sessionMatched   int
	sessionSgdb      int
	sessionP2P       int
	sessionNotFound  int
	sessionErrors    int
	startedAt        int64
	recentItems      []MetadataRecentItem
	progress         MetadataProgress
	lastProgressAt   time.Time
	onProgress       func(progress MetadataProgress)
	failedBackoff    map[int64]backoffEntry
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
		limiter:       NewAdaptiveLimiter(),
		memCache:      NewMemoryCache(),
		sf:            NewSingleFlightGroup(),
		sgdb:          NewSteamGridDBService(""),
		failedBackoff: make(map[int64]backoffEntry),
	}
}

// SetBaseContext sets the root cancellable context used for default metadata requests.
func (s *SteamService) SetBaseContext(ctx context.Context) {
	s.mu.Lock()
	s.baseCtx = ctx
	sgdb := s.sgdb
	s.mu.Unlock()
	if sgdb != nil {
		sgdb.SetBaseContext(ctx)
	}
}

func (s *SteamService) defaultCtx() context.Context {
	s.mu.Lock()
	ctx := s.baseCtx
	s.mu.Unlock()
	if ctx != nil {
		return ctx
	}
	return context.Background()
}

// SetP2PProvider attaches the community P2P metadata provider.
func (s *SteamService) SetP2PProvider(p P2PMetadataProvider) {
	s.mu.Lock()
	s.p2pProvider = p
	s.mu.Unlock()
}

// SetImageCache attaches the local content-addressed Steam/SGDB image cache.
func (s *SteamService) SetImageCache(c *SteamImageCache) {
	s.mu.Lock()
	s.imageCache = c
	s.mu.Unlock()
}

func (s *SteamService) getP2PProvider() P2PMetadataProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p2pProvider
}

func (s *SteamService) isCommunityOnly() bool {
	p := s.getP2PProvider()
	return p != nil && p.IsCommunityOnly()
}

// ClearMemoryCache flushes the in-memory metadata, candidate, and transient backoff caches.
func (s *SteamService) ClearMemoryCache() {
	if s.memCache != nil {
		s.memCache.Clear()
	}
	s.mu.Lock()
	s.failedBackoff = make(map[int64]backoffEntry)
	s.mu.Unlock()
}

const maxRecentMetadataItems = 50

// GetProgress returns the current background metadata synchronization state.
func (s *SteamService) GetProgress() MetadataProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.progress
	p.IsPaused = s.isPaused
	return p
}

// IsPaused reports whether background metadata enrichment is currently paused.
func (s *SteamService) IsPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isPaused
}

// IsEnriching reports whether the background metadata worker loop is running.
func (s *SteamService) IsEnriching() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isEnriching
}

// ClearBackoff clears all transient retry backoffs so deferred games can be retried immediately.
func (s *SteamService) ClearBackoff() {
	s.mu.Lock()
	s.failedBackoff = make(map[int64]backoffEntry)
	s.mu.Unlock()
}

// PauseEnrichment pauses all background metadata workers until ResumeEnrichment or StopBackgroundEnrichment is called.
func (s *SteamService) PauseEnrichment() MetadataProgress {
	s.mu.Lock()
	if !s.isPaused {
		s.isPaused = true
		s.resumeCh = make(chan struct{})
		s.pausedAt = time.Now()
		s.progress.IsPaused = true
		s.progress.SpeedPerMin = 0
		s.progress.EtaSeconds = 0
	}
	p := s.progress
	cb := s.onProgress
	s.lastProgressAt = time.Now()
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
	return p
}

// ResumeEnrichment wakes up paused background metadata workers.
func (s *SteamService) ResumeEnrichment() MetadataProgress {
	s.mu.Lock()
	if s.isPaused {
		if !s.pausedAt.IsZero() {
			s.pausedDur += time.Since(s.pausedAt)
			s.pausedAt = time.Time{}
		}
		s.isPaused = false
		if s.resumeCh != nil {
			close(s.resumeCh)
			s.resumeCh = nil
		}
		s.progress.IsPaused = false
	}
	p := s.progress
	cb := s.onProgress
	s.lastProgressAt = time.Now()
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
	return p
}

func (s *SteamService) waitIfPaused(ctx context.Context) error {
	for {
		s.mu.Lock()
		if !s.isPaused || s.resumeCh == nil {
			s.mu.Unlock()
			return ctx.Err()
		}
		ch := s.resumeCh
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

// RecordP2PItem logs a metadata item received from community P2P in recent sync activity.
func (s *SteamService) RecordP2PItem(gameID int64, title string, appID int, message string) {
	s.recordRecentItem(MetadataRecentItem{
		GameID:  gameID,
		Title:   title,
		AppID:   appID,
		Status:  "p2p",
		Message: message,
	})
}

func (s *SteamService) recordRecentItem(item MetadataRecentItem) {
	if item.Timestamp == 0 {
		item.Timestamp = time.Now().Unix()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionProcessed++
	switch item.Status {
	case "steam":
		s.sessionMatched++
	case "sgdb":
		s.sessionSgdb++
	case "p2p":
		s.sessionP2P++
	case "not_found":
		s.sessionNotFound++
	case "backoff":
		s.sessionErrors++
	}
	next := make([]MetadataRecentItem, 0, min(len(s.recentItems)+1, maxRecentMetadataItems))
	next = append(next, item)
	remaining := maxRecentMetadataItems - 1
	if len(s.recentItems) < remaining {
		remaining = len(s.recentItems)
	}
	next = append(next, s.recentItems[:remaining]...)
	s.recentItems = next
}

// GetDetailedStatus returns a snapshot of progress, DB coverage, limiter cooldown, and recent activity.
func (s *SteamService) GetDetailedStatus() MetadataDetailedStatus {
	var stats database.MetadataDBStats
	if s.db != nil {
		if st, err := s.db.GetMetadataStats(); err == nil {
			stats = st
		}
	}

	now := time.Now()
	s.mu.Lock()
	activeBackoff := 0
	for k, e := range s.failedBackoff {
		if now.After(e.retryAfter) {
			delete(s.failedBackoff, k)
		} else {
			activeBackoff++
		}
	}
	recentCopy := make([]MetadataRecentItem, len(s.recentItems))
	copy(recentCopy, s.recentItems)
	p := s.progress
	p.IsPaused = s.isPaused
	status := MetadataDetailedStatus{
		Progress:         p,
		Stats:            stats,
		IsRunning:        s.isEnriching,
		IsPaused:         s.isPaused,
		BackoffCount:     activeBackoff,
		SessionProcessed: s.sessionProcessed,
		SessionMatched:   s.sessionMatched,
		SessionSgdb:      s.sessionSgdb,
		SessionP2P:       s.sessionP2P,
		SessionNotFound:  s.sessionNotFound,
		SessionErrors:    s.sessionErrors,
		StartedAt:        s.startedAt,
		RecentItems:      recentCopy,
	}
	s.mu.Unlock()

	if s.limiter != nil {
		rem := s.limiter.CooldownRemaining()
		if rem > 0 {
			status.CooldownSeconds = int(math.Ceil(rem.Seconds()))
		}
	}
	return status
}

func (s *SteamService) updateProgress(p MetadataProgress) {
	s.mu.Lock()
	prevPaused := s.progress.IsPaused
	p.IsPaused = s.isPaused
	if p.IsSyncing && !p.IsPaused && p.Current > 0 && !s.batchStartedAt.IsZero() {
		elapsed := time.Since(s.batchStartedAt) - s.pausedDur
		secs := elapsed.Seconds()
		if secs >= 2.0 {
			ratePerSec := float64(p.Current) / secs
			p.SpeedPerMin = math.Round(ratePerSec*60*10) / 10
			if p.Total > p.Current && ratePerSec > 0 {
				p.EtaSeconds = int(float64(p.Total-p.Current) / ratePerSec)
			}
		}
	}
	s.progress = p
	now := time.Now()
	forceEmit := !p.IsSyncing || p.Current == 0 || (p.Total > 0 && p.Current >= p.Total) || p.IsPaused != prevPaused
	if !forceEmit && !s.lastProgressAt.IsZero() && now.Sub(s.lastProgressAt) < progressThrottle {
		s.mu.Unlock()
		return
	}
	s.lastProgressAt = now
	cb := s.onProgress
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
}

func (s *SteamService) recordBackoff(gameID int64) {
	if gameID <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failedBackoff == nil {
		s.failedBackoff = make(map[int64]backoffEntry)
	}
	if len(s.failedBackoff) >= maxBackoffEntries {
		now := time.Now()
		for k, e := range s.failedBackoff {
			if now.After(e.retryAfter) {
				delete(s.failedBackoff, k)
			}
		}
	}
	cur := s.failedBackoff[gameID]
	attempts := cur.attempts + 1
	delay := backoffBaseDuration << uint(min(attempts-1, 5))
	if delay > backoffMaxDuration {
		delay = backoffMaxDuration
	}
	s.failedBackoff[gameID] = backoffEntry{
		attempts:   attempts,
		retryAfter: time.Now().Add(delay),
	}
}

func (s *SteamService) clearBackoff(gameID int64) {
	if gameID <= 0 {
		return
	}
	s.mu.Lock()
	delete(s.failedBackoff, gameID)
	s.mu.Unlock()
}

func (s *SteamService) inBackoff(gameID int64) bool {
	if gameID <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.failedBackoff[gameID]
	if !ok {
		return false
	}
	if time.Now().After(e.retryAfter) {
		delete(s.failedBackoff, gameID)
		return false
	}
	return true
}
