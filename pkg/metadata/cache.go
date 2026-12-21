package metadata

import (
	"sync"
	"time"

	"gamevault/pkg/database"
)

const (
	maxMetaCacheEntries       = 2000
	maxCandCacheEntries       = 2000
	maxSearchCacheEntries     = 10000
	maxIconCacheEntries       = 5000
	maxReviewScoreEntries     = 5000
	maxAppTagsEntries         = 5000
	maxCDNCacheEntries        = 10000
	maxReviewsPageEntries     = 1000
)

type cacheEntry[T any] struct {
	val       T
	expiresAt time.Time
}

func (e cacheEntry[T]) isExpired() bool {
	return time.Now().After(e.expiresAt)
}

// MemoryCache provides a bounded, in-memory, thread-safe TTL cache for Steam metadata and negative lookups.
type MemoryCache struct {
	mu            sync.RWMutex
	metaEntries   map[int]cacheEntry[*database.SteamMetadata]
	candEntries   map[string]cacheEntry[[]SteamCandidate]
	searchResults map[string]cacheEntry[searchCacheEntry]
	iconEntries   map[int]cacheEntry[string]
	reviewScores  map[int]cacheEntry[reviewSummaryData]
	appTags       map[int]cacheEntry[[]string]
	cdnEntries    map[string]cacheEntry[bool]
	reviewsPages  map[string]cacheEntry[*SteamReviewsResponse]
}

type reviewSummaryData struct {
	Desc    string
	Percent int
	Total   int
	Pos     int
}

// NewMemoryCache initializes an empty MemoryCache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		metaEntries:   make(map[int]cacheEntry[*database.SteamMetadata]),
		candEntries:   make(map[string]cacheEntry[[]SteamCandidate]),
		searchResults: make(map[string]cacheEntry[searchCacheEntry]),
		iconEntries:   make(map[int]cacheEntry[string]),
		reviewScores:  make(map[int]cacheEntry[reviewSummaryData]),
		appTags:       make(map[int]cacheEntry[[]string]),
		cdnEntries:    make(map[string]cacheEntry[bool]),
		reviewsPages:  make(map[string]cacheEntry[*SteamReviewsResponse]),
	}
}

func evictIfFull[K comparable, V any](m map[K]cacheEntry[V], maxLen int) {
	if len(m) < maxLen {
		return
	}
	now := time.Now()
	for k, e := range m {
		if now.After(e.expiresAt) {
			delete(m, k)
		}
	}
	if len(m) >= maxLen {
		target := maxLen / 5
		if target < 1 {
			target = 1
		}
		removed := 0
		for k := range m {
			delete(m, k)
			removed++
			if removed >= target {
				break
			}
		}
	}
}

// GetMetadata retrieves cached SteamMetadata for appID if not expired.
func (c *MemoryCache) GetMetadata(appID int) (*database.SteamMetadata, bool) {
	if appID <= 0 {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.metaEntries[appID]
	if !ok || e.isExpired() {
		return nil, false
	}
	return e.val, true
}

// SetMetadata caches SteamMetadata for appID with the given TTL.
func (c *MemoryCache) SetMetadata(appID int, meta *database.SteamMetadata, ttl time.Duration) {
	if appID <= 0 || meta == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.metaEntries, maxMetaCacheEntries)
	c.metaEntries[appID] = cacheEntry[*database.SteamMetadata]{
		val:       meta,
		expiresAt: time.Now().Add(ttl),
	}
}

// GetCandidates retrieves cached search candidates for a normalized query.
func (c *MemoryCache) GetCandidates(query string) ([]SteamCandidate, bool) {
	if query == "" {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.candEntries[query]
	if !ok || e.isExpired() {
		return nil, false
	}
	return e.val, true
}

// SetCandidates caches search candidates for a normalized query with the given TTL.
func (c *MemoryCache) SetCandidates(query string, candidates []SteamCandidate, ttl time.Duration) {
	if query == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.candEntries, maxCandCacheEntries)
	c.candEntries[query] = cacheEntry[[]SteamCandidate]{
		val:       candidates,
		expiresAt: time.Now().Add(ttl),
	}
}

// GetIcon retrieves cached game icon URL (or cached empty string miss) for appID.
func (c *MemoryCache) GetIcon(appID int) (string, bool) {
	if appID <= 0 {
		return "", false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.iconEntries[appID]
	if !ok || e.isExpired() {
		return "", false
	}
	return e.val, true
}

// SetIcon caches a non-empty game icon URL for appID.
func (c *MemoryCache) SetIcon(appID int, iconURL string, ttl time.Duration) {
	if appID <= 0 || iconURL == "" {
		return
	}
	c.SetIconResult(appID, iconURL, ttl)
}

// SetIconResult caches a game icon lookup result, including empty string negative hits.
func (c *MemoryCache) SetIconResult(appID int, iconURL string, ttl time.Duration) {
	if appID <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.iconEntries, maxIconCacheEntries)
	c.iconEntries[appID] = cacheEntry[string]{
		val:       iconURL,
		expiresAt: time.Now().Add(ttl),
	}
}

// GetReviewSummary retrieves cached Steam reviews (including 0-review negative hits).
func (c *MemoryCache) GetReviewSummary(appID int) (string, int, int, int, bool) {
	if appID <= 0 {
		return "", 0, 0, 0, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.reviewScores[appID]
	if !ok || e.isExpired() {
		return "", 0, 0, 0, false
	}
	return e.val.Desc, e.val.Percent, e.val.Total, e.val.Pos, true
}

// SetReviewSummary caches Steam reviews (including total == 0 negative hits).
func (c *MemoryCache) SetReviewSummary(appID int, desc string, percent, total, pos int, ttl time.Duration) {
	if appID <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.reviewScores, maxReviewScoreEntries)
	c.reviewScores[appID] = cacheEntry[reviewSummaryData]{
		val:       reviewSummaryData{Desc: desc, Percent: percent, Total: total, Pos: pos},
		expiresAt: time.Now().Add(ttl),
	}
}

// GetTags retrieves cached tags (including empty slice negative hits).
func (c *MemoryCache) GetTags(appID int) ([]string, bool) {
	if appID <= 0 {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.appTags[appID]
	if !ok || e.isExpired() {
		return nil, false
	}
	return e.val, true
}

// SetTags caches tags (including empty slice negative hits).
func (c *MemoryCache) SetTags(appID int, tags []string, ttl time.Duration) {
	if appID <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.appTags, maxAppTagsEntries)
	c.appTags[appID] = cacheEntry[[]string]{
		val:       tags,
		expiresAt: time.Now().Add(ttl),
	}
}

// GetCDN retrieves cached Steam CDN existence check result.
func (c *MemoryCache) GetCDN(assetURL string) (bool, bool) {
	if assetURL == "" {
		return false, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.cdnEntries[assetURL]
	if !ok || e.isExpired() {
		return false, false
	}
	return e.val, true
}

// SetCDN caches a Steam CDN existence check result.
func (c *MemoryCache) SetCDN(assetURL string, exists bool, ttl time.Duration) {
	if assetURL == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.cdnEntries, maxCDNCacheEntries)
	c.cdnEntries[assetURL] = cacheEntry[bool]{
		val:       exists,
		expiresAt: time.Now().Add(ttl),
	}
}

// GetReviewsPage retrieves a cached paginated reviews response.
func (c *MemoryCache) GetReviewsPage(key string) (*SteamReviewsResponse, bool) {
	if key == "" {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.reviewsPages[key]
	if !ok || e.isExpired() {
		return nil, false
	}
	return e.val, true
}

// SetReviewsPage caches a paginated reviews response.
func (c *MemoryCache) SetReviewsPage(key string, resp *SteamReviewsResponse, ttl time.Duration) {
	if key == "" || resp == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.reviewsPages, maxReviewsPageEntries)
	c.reviewsPages[key] = cacheEntry[*SteamReviewsResponse]{
		val:       resp,
		expiresAt: time.Now().Add(ttl),
	}
}

// InvalidateAppID removes cached metadata for a specific appID.
func (c *MemoryCache) InvalidateAppID(appID int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.metaEntries, appID)
	delete(c.iconEntries, appID)
	delete(c.reviewScores, appID)
	delete(c.appTags, appID)
}

// GetSearchResult retrieves a cached search resolution (including negative TTL entries).
func (c *MemoryCache) GetSearchResult(key string) (int, string, bool) {
	if key == "" {
		return 0, "", false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	e, ok := c.searchResults[key]
	if !ok || e.isExpired() {
		return 0, "", false
	}
	return e.val.appID, e.val.name, true
}

// SetSearchResult caches a search resolution with the given TTL.
func (c *MemoryCache) SetSearchResult(key string, appID int, name string, ttl time.Duration) {
	if key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	evictIfFull(c.searchResults, maxSearchCacheEntries)
	c.searchResults[key] = cacheEntry[searchCacheEntry]{
		val:       searchCacheEntry{appID: appID, name: name},
		expiresAt: time.Now().Add(ttl),
	}
}

// Clear wipes all cached entries.
func (c *MemoryCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.metaEntries = make(map[int]cacheEntry[*database.SteamMetadata])
	c.candEntries = make(map[string]cacheEntry[[]SteamCandidate])
	c.searchResults = make(map[string]cacheEntry[searchCacheEntry])
	c.iconEntries = make(map[int]cacheEntry[string])
	c.reviewScores = make(map[int]cacheEntry[reviewSummaryData])
	c.appTags = make(map[int]cacheEntry[[]string])
	c.cdnEntries = make(map[string]cacheEntry[bool])
	c.reviewsPages = make(map[string]cacheEntry[*SteamReviewsResponse])
}

func (c *MemoryCache) purgeExpiredLocked() {
	now := time.Now()
	for k, e := range c.metaEntries {
		if now.After(e.expiresAt) {
			delete(c.metaEntries, k)
		}
	}
	for k, e := range c.candEntries {
		if now.After(e.expiresAt) {
			delete(c.candEntries, k)
		}
	}
	for k, e := range c.searchResults {
		if now.After(e.expiresAt) {
			delete(c.searchResults, k)
		}
	}
	for k, e := range c.iconEntries {
		if now.After(e.expiresAt) {
			delete(c.iconEntries, k)
		}
	}
	for k, e := range c.reviewScores {
		if now.After(e.expiresAt) {
			delete(c.reviewScores, k)
		}
	}
	for k, e := range c.appTags {
		if now.After(e.expiresAt) {
			delete(c.appTags, k)
		}
	}
	for k, e := range c.cdnEntries {
		if now.After(e.expiresAt) {
			delete(c.cdnEntries, k)
		}
	}
	for k, e := range c.reviewsPages {
		if now.After(e.expiresAt) {
			delete(c.reviewsPages, k)
		}
	}
}
