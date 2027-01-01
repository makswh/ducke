package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/remote"
	"gamevault/pkg/title"
)

const (
	sgdbBaseURL          = "https://www.steamgriddb.com"
	sgdbUserAgent        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	maxSGDBResponseBytes = 8 << 20
	maxSGDBCacheEntries  = 2000
)

// SteamGridDBGridItem represents a box art / cover grid
type SteamGridDBGridItem struct {
	ID     int    `json:"id"`
	Style  string `json:"style"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	URL    string `json:"url"`
	Thumb  string `json:"thumb"`
	NSFW   bool   `json:"nsfw"`
	Humor  bool   `json:"humor"`
}

// SteamGridDBHeroItem represents a widescreen hero banner / backdrop
type SteamGridDBHeroItem struct {
	ID     int    `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	URL    string `json:"url"`
	Thumb  string `json:"thumb"`
	NSFW   bool   `json:"nsfw"`
	Humor  bool   `json:"humor"`
}

// SteamGridDBLogoItem represents a transparent game logo
type SteamGridDBLogoItem struct {
	ID    int    `json:"id"`
	URL   string `json:"url"`
	Thumb string `json:"thumb"`
	NSFW  bool   `json:"nsfw"`
	Humor bool   `json:"humor"`
}

// SteamGridDBIconItem represents a game icon
type SteamGridDBIconItem struct {
	ID    int    `json:"id"`
	URL   string `json:"url"`
	Thumb string `json:"thumb"`
}

// SteamGridDBGameHomeData represents the data payload returned by /api/public/game/:id/home
type SteamGridDBGameHomeData struct {
	Game struct {
		ID          int    `json:"id"`
		Name        string `json:"name"`
		ReleaseDate int64  `json:"release_date"`
		Verified    bool   `json:"verified"`
	} `json:"game"`
	Grids  []SteamGridDBGridItem `json:"grids"`
	Heroes []SteamGridDBHeroItem `json:"heroes"`
	Logos  []SteamGridDBLogoItem `json:"logos"`
	Icons  []SteamGridDBIconItem `json:"icons"`
}

// SteamGridDBGameHomeResponse is the response wrapper
type SteamGridDBGameHomeResponse struct {
	Success bool                     `json:"success"`
	Data    *SteamGridDBGameHomeData `json:"data"`
}

// SteamGridDBSearchItem represents an autocomplete result item
type SteamGridDBSearchItem struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Verified    bool   `json:"verified"`
	ReleaseDate int64  `json:"release_date"`
}

// SteamGridDBAutocompleteResponse is the autocomplete response
type SteamGridDBAutocompleteResponse struct {
	Success bool                    `json:"success"`
	Data    []SteamGridDBSearchItem `json:"data"`
}

// SteamGridDBAssets contains extracted cover, backdrop, and metadata
type SteamGridDBAssets struct {
	GameID        int    `json:"gameId"`
	GameTitle     string `json:"gameTitle"`
	CoverURL      string `json:"coverUrl"`      // Vertical 600x900 poster
	BackgroundURL string `json:"backgroundUrl"` // Widescreen 1920x620 hero
	HeaderURL     string `json:"headerUrl"`     // Landscape 920x430 or 460x215 capsule
	LogoURL       string `json:"logoUrl"`
	IconURL       string `json:"iconUrl"`
	ReleaseDate   string `json:"releaseDate"`
}

type sgdbSearchCacheEntry struct {
	item      *SteamGridDBSearchItem
	expiresAt time.Time
}

type sgdbAssetCacheEntry struct {
	assets    *SteamGridDBAssets
	expiresAt time.Time
}

// SteamGridDBService handles searching and fetching assets from SteamGridDB
type SteamGridDBService struct {
	httpClient    *http.Client
	apiKey        string
	sf            SingleFlightGroup
	mu            sync.RWMutex
	baseCtx       context.Context
	assetCache    map[string]sgdbAssetCacheEntry
	searchCache   map[string]sgdbSearchCacheEntry
	cooldownUntil time.Time
}

// NewSteamGridDBService creates a new SteamGridDB service
func NewSteamGridDBService(apiKey string) *SteamGridDBService {
	tr := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   false,
	}
	return &SteamGridDBService{
		httpClient: &http.Client{
			Timeout:   10 * time.Second,
			Transport: tr,
		},
		apiKey:      strings.TrimSpace(apiKey),
		assetCache:  make(map[string]sgdbAssetCacheEntry),
		searchCache: make(map[string]sgdbSearchCacheEntry),
	}
}

func (s *SteamGridDBService) inCooldown() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Now().Before(s.cooldownUntil)
}

func (s *SteamGridDBService) triggerCooldown(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := time.Now().Add(d)
	if until.After(s.cooldownUntil) {
		s.cooldownUntil = until
	}
}

func (s *SteamGridDBService) getSearchCache(key string) (*SteamGridDBSearchItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.searchCache[key]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.item, true
}

func (s *SteamGridDBService) setSearchCache(key string, item *SteamGridDBSearchItem, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searchCache == nil {
		s.searchCache = make(map[string]sgdbSearchCacheEntry)
	}
	if len(s.searchCache) >= maxSGDBCacheEntries {
		now := time.Now()
		for k, e := range s.searchCache {
			if now.After(e.expiresAt) {
				delete(s.searchCache, k)
			}
		}
		if len(s.searchCache) >= maxSGDBCacheEntries {
			// Evict oldest-seen batch by map iteration
			removed := 0
			for k := range s.searchCache {
				delete(s.searchCache, k)
				removed++
				if removed >= maxSGDBCacheEntries/5 {
					break
				}
			}
		}
	}
	s.searchCache[key] = sgdbSearchCacheEntry{item: item, expiresAt: time.Now().Add(ttl)}
}

func (s *SteamGridDBService) getAssetCache(key string) (*SteamGridDBAssets, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.assetCache[key]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.assets, true
}

func (s *SteamGridDBService) setAssetCache(key string, assets *SteamGridDBAssets, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.assetCache == nil {
		s.assetCache = make(map[string]sgdbAssetCacheEntry)
	}
	if len(s.assetCache) >= maxSGDBCacheEntries {
		now := time.Now()
		for k, e := range s.assetCache {
			if now.After(e.expiresAt) {
				delete(s.assetCache, k)
			}
		}
		if len(s.assetCache) >= maxSGDBCacheEntries {
			removed := 0
			for k := range s.assetCache {
				delete(s.assetCache, k)
				removed++
				if removed >= maxSGDBCacheEntries/5 {
					break
				}
			}
		}
	}
	s.assetCache[key] = sgdbAssetCacheEntry{assets: assets, expiresAt: time.Now().Add(ttl)}
}

// SetBaseContext attaches the root cancellable context for default SteamGridDB requests.
func (s *SteamGridDBService) SetBaseContext(ctx context.Context) {
	s.mu.Lock()
	s.baseCtx = ctx
	s.mu.Unlock()
}

func (s *SteamGridDBService) defaultCtx() context.Context {
	s.mu.RLock()
	ctx := s.baseCtx
	s.mu.RUnlock()
	if ctx != nil {
		return ctx
	}
	return context.Background()
}

func (s *SteamGridDBService) doGET(ctx context.Context, endpoint, referer string) ([]byte, error) {
	if ctx == nil {
		ctx = s.defaultCtx()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.inCooldown() {
		return nil, fmt.Errorf("steamgriddb rate limited (cooldown active)")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", sgdbUserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		s.triggerCooldown(60 * time.Second)
		return nil, fmt.Errorf("steamgriddb returned HTTP %d (cooldown triggered)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steamgriddb returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxSGDBResponseBytes))
}

// SearchGame searches SteamGridDB for the best matching game.
func (s *SteamGridDBService) SearchGame(gameTitle string) (*SteamGridDBSearchItem, error) {
	return s.SearchGameCtx(s.defaultCtx(), gameTitle)
}

// SearchGameCtx searches SteamGridDB with context cancellation and SingleFlight deduplication.
func (s *SteamGridDBService) SearchGameCtx(ctx context.Context, gameTitle string) (*SteamGridDBSearchItem, error) {
	clean := remote.SanitizeForSteamSearch(gameTitle)
	if clean == "" {
		clean = strings.TrimSpace(gameTitle)
	}
	if clean == "" {
		return nil, fmt.Errorf("empty search title")
	}

	if item, hit := s.getSearchCache(clean); hit {
		if item == nil {
			return nil, fmt.Errorf("no games found on steamgriddb for %q", gameTitle)
		}
		return item, nil
	}

	res, err, _ := s.sf.Do("sgdb_search:"+clean, func() (interface{}, error) {
		endpoint := fmt.Sprintf("%s/api/public/search/autocomplete?term=%s", sgdbBaseURL, url.QueryEscape(clean))
		body, reqErr := s.doGET(ctx, endpoint, "https://www.steamgriddb.com/")
		if reqErr != nil {
			return nil, fmt.Errorf("steamgriddb search request failed: %w", reqErr)
		}

		var autoResp SteamGridDBAutocompleteResponse
		if err := json.Unmarshal(body, &autoResp); err != nil {
			return nil, fmt.Errorf("failed to parse steamgriddb search json: %w", err)
		}

		if !autoResp.Success || len(autoResp.Data) == 0 {
			s.setSearchCache(clean, nil, 6*time.Hour)
			return nil, fmt.Errorf("no games found on steamgriddb for %q", gameTitle)
		}

		type scoredItem struct {
			item  SteamGridDBSearchItem
			score float64
		}
		scored := make([]scoredItem, 0, len(autoResp.Data))
		baseTitle := title.SanitizeBaseTitle(gameTitle)

		for _, item := range autoResp.Data {
			sc := CalculateTitleSimilarity(gameTitle, item.Name)
			if baseTitle != "" && baseTitle != gameTitle {
				if scBase := CalculateTitleSimilarity(baseTitle, item.Name) * 0.95; scBase > sc {
					sc = scBase
				}
			}
			scored = append(scored, scoredItem{item: item, score: sc})
		}

		sort.Slice(scored, func(i, j int) bool {
			return scored[i].score > scored[j].score
		})

		best := scored[0]
		if best.score < 0.60 {
			s.setSearchCache(clean, nil, 6*time.Hour)
			return nil, fmt.Errorf("similarity too low (%.2f) for %q vs %q", best.score, gameTitle, best.item.Name)
		}

		matched := best.item
		s.setSearchCache(clean, &matched, 12*time.Hour)
		return &matched, nil
	})
	if err != nil {
		return nil, err
	}
	if item, ok := res.(*SteamGridDBSearchItem); ok && item != nil {
		return item, nil
	}
	return nil, fmt.Errorf("no games found on steamgriddb for %q", gameTitle)
}

// FetchGameAssets fetches covers, heroes, and logos for a given SteamGridDB game ID.
func (s *SteamGridDBService) FetchGameAssets(gameID int) (*SteamGridDBAssets, error) {
	return s.FetchGameAssetsCtx(s.defaultCtx(), gameID)
}

// FetchGameAssetsCtx fetches SteamGridDB assets with context cancellation and SingleFlight deduplication.
func (s *SteamGridDBService) FetchGameAssetsCtx(ctx context.Context, gameID int) (*SteamGridDBAssets, error) {
	if gameID <= 0 {
		return nil, fmt.Errorf("invalid steamgriddb game ID: %d", gameID)
	}

	res, err, _ := s.sf.Do(fmt.Sprintf("sgdb_assets:%d", gameID), func() (interface{}, error) {
		endpoint := fmt.Sprintf("%s/api/public/game/%d/home", sgdbBaseURL, gameID)
		body, reqErr := s.doGET(ctx, endpoint, fmt.Sprintf("https://www.steamgriddb.com/game/%d", gameID))
		if reqErr != nil {
			return nil, fmt.Errorf("steamgriddb game assets request failed: %w", reqErr)
		}

		var homeResp SteamGridDBGameHomeResponse
		if err := json.Unmarshal(body, &homeResp); err != nil {
			return nil, fmt.Errorf("failed to parse steamgriddb game home json: %w", err)
		}

		if !homeResp.Success || homeResp.Data == nil {
			return nil, fmt.Errorf("no assets returned for steamgriddb game ID %d", gameID)
		}

		data := homeResp.Data
		assets := &SteamGridDBAssets{
			GameID:    data.Game.ID,
			GameTitle: data.Game.Name,
		}

		if data.Game.ReleaseDate > 0 {
			assets.ReleaseDate = time.Unix(data.Game.ReleaseDate, 0).Format("02.01.2006")
		}

		// 1. Vertical Cover (prefer 600x900)
		for _, g := range data.Grids {
			if g.NSFW || g.Humor {
				continue
			}
			if (g.Width == 600 && g.Height == 900) || (g.Height > g.Width) {
				assets.CoverURL = g.URL
				break
			}
		}
		if assets.CoverURL == "" && len(data.Grids) > 0 {
			for _, g := range data.Grids {
				if !g.NSFW && g.Height >= g.Width {
					assets.CoverURL = g.URL
					break
				}
			}
		}

		// 2. Landscape Header Capsule
		for _, g := range data.Grids {
			if g.NSFW || g.Humor {
				continue
			}
			if g.Width > g.Height {
				assets.HeaderURL = g.URL
				break
			}
		}

		// 3. Background Hero
		for _, h := range data.Heroes {
			if h.NSFW || h.Humor {
				continue
			}
			assets.BackgroundURL = h.URL
			break
		}
		if assets.HeaderURL == "" && assets.BackgroundURL != "" {
			assets.HeaderURL = assets.BackgroundURL
		}

		// 4. Logo
		for _, l := range data.Logos {
			if !l.NSFW && !l.Humor {
				assets.LogoURL = l.URL
				break
			}
		}

		// 5. Icon
		if len(data.Icons) > 0 {
			assets.IconURL = data.Icons[0].URL
		}

		return assets, nil
	})
	if err != nil {
		return nil, err
	}
	if a, ok := res.(*SteamGridDBAssets); ok && a != nil {
		return a, nil
	}
	return nil, fmt.Errorf("no assets returned for steamgriddb game ID %d", gameID)
}

// FindAssetsForGame searches for a game by title and retrieves its assets.
func (s *SteamGridDBService) FindAssetsForGame(title string) (*SteamGridDBAssets, error) {
	return s.FindAssetsForGameCtx(s.defaultCtx(), title)
}

// FindAssetsForGameCtx searches for a game by title and retrieves its assets with SingleFlight coalescing.
func (s *SteamGridDBService) FindAssetsForGameCtx(ctx context.Context, title string) (*SteamGridDBAssets, error) {
	clean := remote.SanitizeForSteamSearch(title)
	if clean == "" {
		clean = strings.TrimSpace(title)
	}
	if clean == "" {
		return nil, fmt.Errorf("empty title")
	}

	if assets, hit := s.getAssetCache(clean); hit {
		if assets == nil {
			return nil, fmt.Errorf("no assets found on steamgriddb for %q", title)
		}
		return assets, nil
	}

	res, err, _ := s.sf.Do("sgdb_find:"+clean, func() (interface{}, error) {
		item, err := s.SearchGameCtx(ctx, title)
		if err != nil {
			// Negative-cache only genuine misses, not transient network/cooldown failures
			if strings.Contains(err.Error(), "no games found") || strings.Contains(err.Error(), "similarity too low") {
				s.setAssetCache(clean, nil, 6*time.Hour)
			}
			return nil, err
		}
		assets, err := s.FetchGameAssetsCtx(ctx, item.ID)
		if err == nil && assets != nil {
			s.setAssetCache(clean, assets, 12*time.Hour)
		}
		return assets, err
	})
	if err != nil {
		return nil, err
	}
	if assets, ok := res.(*SteamGridDBAssets); ok && assets != nil {
		return assets, nil
	}
	return nil, fmt.Errorf("no assets found on steamgriddb for %q", title)
}
