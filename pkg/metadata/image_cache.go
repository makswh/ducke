package metadata

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeebo/blake3"

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

const (
	defaultImageCacheMaxMB = 1024
	imageTouchInterval     = 5 * time.Minute
	p2pImageLookupTimeout  = 2500 * time.Millisecond
)

// ImageCacheStats summarizes local disk steam image cache usage.
type ImageCacheStats struct {
	FileCount  int   `json:"fileCount"`
	TotalBytes int64 `json:"totalBytes"`
	MaxBytes   int64 `json:"maxBytes"`
	P2PCount   int   `json:"p2pCount"`
}

// SteamImageCache stores Steam/SteamGridDB images on disk content-addressed by BLAKE3 hash with LRU eviction.
type SteamImageCache struct {
	baseDir    string
	db         *database.Database
	httpClient *http.Client
	sf         *SingleFlightGroup

	provider        atomic.Pointer[P2PMetadataProvider]
	downloadLimiter atomic.Pointer[downloader.RateLimiter]
	maxBytes        atomic.Int64
	evictRunning    atomic.Bool

	touchMu     sync.Mutex
	lastTouched map[string]time.Time
}

// NewSteamImageCache initializes a local content-addressed LRU image cache under <appDataDir>/cache/steam-images.
func NewSteamImageCache(appDataDir string, db *database.Database, maxMB int) *SteamImageCache {
	if maxMB <= 0 {
		maxMB = defaultImageCacheMaxMB
	}
	baseDir := filepath.Join(appDataDir, "cache", "steam-images")
	_ = os.MkdirAll(baseDir, 0755)
	c := &SteamImageCache{
		baseDir: baseDir,
		db:      db,
		httpClient: &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        64,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     60 * time.Second,
			},
		},
		sf:          NewSingleFlightGroup(),
		lastTouched: make(map[string]time.Time),
	}
	c.maxBytes.Store(int64(maxMB) * 1024 * 1024)
	return c
}

// SetP2PProvider attaches the community P2P metadata provider.
func (c *SteamImageCache) SetP2PProvider(p P2PMetadataProvider) {
	if p == nil {
		c.provider.Store(nil)
		return
	}
	c.provider.Store(&p)
}

// SetDownloadLimiter attaches the global shared download rate limiter.
func (c *SteamImageCache) SetDownloadLimiter(l *downloader.RateLimiter) {
	c.downloadLimiter.Store(l)
}

// SetHTTPClient overrides the upstream HTTP client (primarily for tests).
func (c *SteamImageCache) SetHTTPClient(client *http.Client) {
	if client != nil {
		c.httpClient = client
	}
}

// SetMaxSizeMB updates the disk cache LRU quota and triggers eviction asynchronously if over budget.
func (c *SteamImageCache) SetMaxSizeMB(mb int) {
	if mb < 128 {
		mb = 128
	} else if mb > 10240 {
		mb = 10240
	}
	c.maxBytes.Store(int64(mb) * 1024 * 1024)
	go c.EvictLRU()
}

// BaseDir returns the root directory of the cached image files.
func (c *SteamImageCache) BaseDir() string {
	return c.baseDir
}

func (c *SteamImageCache) getProvider() P2PMetadataProvider {
	p := c.provider.Load()
	if p == nil {
		return nil
	}
	return *p
}

func isSafeHexHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	for i := 0; i < len(h); i++ {
		ch := h[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func (c *SteamImageCache) pathForHash(hash, mime string) string {
	return filepath.Join(c.baseDir, hash[:2], hash+extForImageMime(mime))
}

func (c *SteamImageCache) writeAtomic(hash, mime string, data []byte) (string, error) {
	if !isSafeHexHash(hash) {
		return "", errors.New("invalid content hash")
	}
	target := c.pathForHash(hash, mime)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return "", err
	}
	if _, err := os.Stat(target); err == nil {
		return target, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		if _, statErr := os.Stat(target); statErr == nil {
			return target, nil
		}
		return "", err
	}
	return target, nil
}

func (c *SteamImageCache) touchAsync(urlKey string) {
	now := time.Now()
	c.touchMu.Lock()
	if prev, ok := c.lastTouched[urlKey]; ok && now.Sub(prev) < imageTouchInterval {
		c.touchMu.Unlock()
		return
	}
	if len(c.lastTouched) > 10000 {
		c.lastTouched = make(map[string]time.Time)
	}
	c.lastTouched[urlKey] = now
	c.touchMu.Unlock()
	if c.db != nil {
		go func() { _ = c.db.TouchImageCache(urlKey, now.Unix()) }()
	}
}

// ReadLocalByURL returns a validated cached image from disk by URL without touching network or P2P.
func (c *SteamImageCache) ReadLocalByURL(rawURL string) ([]byte, string, string, error) {
	urlKey, ok := CanonicalizeMediaURL(rawURL)
	if !ok {
		return nil, "", "", errors.New("disallowed media URL")
	}
	if c.db == nil {
		return nil, "", "", errors.New("database not initialized")
	}
	rec, err := c.db.GetImageCacheByURL(urlKey)
	if err != nil || rec == nil || !isSafeHexHash(rec.ContentHash) {
		return nil, "", "", errors.New("cache miss")
	}
	data, err := os.ReadFile(c.pathForHash(rec.ContentHash, rec.MimeType))
	if err != nil {
		return nil, "", "", err
	}
	c.touchAsync(urlKey)
	return data, rec.MimeType, rec.ContentHash, nil
}

// StoreLocalImage validates, strips EXIF, writes to disk, and records a cached image with given provenance.
func (c *SteamImageCache) StoreLocalImage(rawURL string, appID int, assetKind string, data []byte, prov database.MetadataProvenance) (string, string, error) {
	urlKey, ok := CanonicalizeMediaURL(rawURL)
	if !ok {
		return "", "", errors.New("disallowed media URL")
	}
	maxBytes := maxBytesForStrictAssetKind(assetKind)
	cleaned, mime, err := SanitizeSafeImageBytes(data, maxBytes)
	if err != nil {
		return "", "", err
	}
	sum := blake3.Sum256(cleaned)
	hash := hex.EncodeToString(sum[:])
	if _, err := c.writeAtomic(hash, mime, cleaned); err != nil {
		return "", "", err
	}
	now := time.Now().Unix()
	if c.db != nil {
		_, err = c.db.UpsertImageCacheWithTrust(database.ImageCacheRecord{
			URLKey:         urlKey,
			ContentHash:    hash,
			MimeType:       mime,
			SizeBytes:      int64(len(cleaned)),
			AppID:          appID,
			AssetKind:      assetKind,
			Source:         prov.Source,
			SourcePeerID:   prov.PeerID,
			TrustRank:      prov.TrustRank,
			CreatedAt:      now,
			LastAccessedAt: now,
		})
		if err != nil {
			return "", "", err
		}
	}
	go c.EvictLRU()
	return hash, mime, nil
}

type cachedImageResult struct {
	data []byte
	mime string
}

// GetOrFetch resolves an image with strict priority: Local disk -> P2P community -> upstream Steam/SGDB CDN.
func (c *SteamImageCache) GetOrFetch(ctx context.Context, rawURL string, appID int, assetKind string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	urlKey, ok := CanonicalizeMediaURL(rawURL)
	if !ok {
		return nil, "", errors.New("disallowed media URL")
	}
	if data, mime, _, err := c.ReadLocalByURL(urlKey); err == nil && len(data) > 0 {
		return data, mime, nil
	}

	res, err, _ := c.sf.Do("img:"+urlKey, func() (interface{}, error) {
		if data, mime, _, err := c.ReadLocalByURL(urlKey); err == nil && len(data) > 0 {
			return cachedImageResult{data: data, mime: mime}, nil
		}

		maxBytes := maxBytesForStrictAssetKind(assetKind)
		prov := c.getProvider()

		// 1. P2P-first lookup
		if prov != nil && prov.IsP2PEnabled() {
			p2pCtx, cancel := context.WithTimeout(ctx, p2pImageLookupTimeout)
			data, _, metaProv, found := prov.LookupImage(p2pCtx, urlKey, appID, assetKind)
			cancel()
			if found && len(data) > 0 {
				cleaned, cleanMime, sanErr := SanitizeSafeImageBytes(data, maxBytes)
				if sanErr == nil {
					if _, _, storeErr := c.StoreLocalImage(urlKey, appID, assetKind, cleaned, metaProv); storeErr == nil {
						return cachedImageResult{data: cleaned, mime: cleanMime}, nil
					}
					return cachedImageResult{data: cleaned, mime: cleanMime}, nil
				}
			}
		}

		// 2. Respect CommunityOnly mode (zero external requests)
		if prov != nil && prov.IsCommunityOnly() {
			return nil, ErrCommunityOnlyMiss
		}

		// 3. Upstream Steam/SGDB CDN fallback with mirror cascade for portrait covers
		candidates := buildImageMirrorURLs(urlKey, appID)
		var lastErr error
		for _, candidateURL := range candidates {
			data, mime, fetchErr := c.fetchUpstream(ctx, candidateURL, maxBytes)
			if fetchErr != nil {
				lastErr = fetchErr
				continue
			}
			src := "steam"
			if strings.Contains(urlKey, "steamgriddb.com") || appID < 0 {
				src = "sgdb"
			}
			_, _, _ = c.StoreLocalImage(urlKey, appID, assetKind, data, database.MetadataProvenance{
				Source:    src,
				TrustRank: database.TrustRankSteam,
			})
			return cachedImageResult{data: data, mime: mime}, nil
		}
		if lastErr == nil {
			lastErr = errors.New("image fetch failed")
		}
		return nil, lastErr
	})
	if err != nil {
		return nil, "", err
	}
	if r, ok := res.(cachedImageResult); ok {
		return r.data, r.mime, nil
	}
	return nil, "", errors.New("image unavailable")
}

func buildImageMirrorURLs(canonicalURL string, appID int) []string {
	urls := []string{canonicalURL}
	if appID > 0 && strings.Contains(canonicalURL, "/library_600x900.jpg") {
		mirrors := []string{
			fmt.Sprintf("https://steamcdn-a.akamaihd.net/steam/apps/%d/library_600x900.jpg", appID),
			fmt.Sprintf("https://cdn.cloudflare.steamstatic.com/steam/apps/%d/library_600x900.jpg", appID),
			fmt.Sprintf("https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900_2x.jpg", appID),
		}
		for _, m := range mirrors {
			if m != canonicalURL {
				urls = append(urls, m)
			}
		}
	}
	return urls
}

func (c *SteamImageCache) fetchUpstream(ctx context.Context, urlStr string, maxBytes int) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", steamUserAgent)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("upstream HTTP %d", resp.StatusCode)
	}

	var limiter *downloader.RateLimiter
	if l := c.downloadLimiter.Load(); l != nil {
		limiter = l
	}

	buf := make([]byte, 0, 32*1024)
	tmp := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(tmp)
		if n > 0 {
			if len(buf)+n > maxBytes {
				return nil, "", fmt.Errorf("upstream image exceeds max size (%d bytes)", maxBytes)
			}
			if limiter != nil {
				if waitErr := limiter.Wait(ctx, int64(n)); waitErr != nil {
					return nil, "", waitErr
				}
			}
			buf = append(buf, tmp[:n]...)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, "", readErr
		}
	}
	return SanitizeSafeImageBytes(buf, maxBytes)
}

// GetCachedFilePath resolves a local filesystem path for an image (used by OS notifications).
func (c *SteamImageCache) GetCachedFilePath(ctx context.Context, rawURL string, appID int, assetKind string) (string, error) {
	urlKey, ok := CanonicalizeMediaURL(rawURL)
	if !ok {
		return "", errors.New("disallowed media URL")
	}
	if _, _, err := c.GetOrFetch(ctx, urlKey, appID, assetKind); err != nil {
		return "", err
	}
	rec, err := c.db.GetImageCacheByURL(urlKey)
	if err != nil || rec == nil || !isSafeHexHash(rec.ContentHash) {
		return "", errors.New("cache record missing")
	}
	p := c.pathForHash(rec.ContentHash, rec.MimeType)
	if _, err := os.Stat(p); err != nil {
		return "", err
	}
	return p, nil
}

// EvictLRU trims the disk cache to stay within the configured quota.
func (c *SteamImageCache) EvictLRU() {
	if c.db == nil || !c.evictRunning.CompareAndSwap(false, true) {
		return
	}
	defer c.evictRunning.Store(false)
	orphans, err := c.db.EvictImageCacheLRU(c.maxBytes.Load())
	if err != nil || len(orphans) == 0 {
		return
	}
	c.DeleteOrphanedHashes(orphans)
}

// DeleteOrphanedHashes removes image files from disk for hashes no longer referenced in SQLite.
func (c *SteamImageCache) DeleteOrphanedHashes(hashes []string) {
	for _, h := range hashes {
		if !isSafeHexHash(h) {
			continue
		}
		for _, ext := range []string{".jpg", ".png", ".gif", ".webp", ".avif"} {
			_ = os.Remove(filepath.Join(c.baseDir, h[:2], h+ext))
		}
	}
}

// ClearAll removes all cached images from SQLite and disk.
func (c *SteamImageCache) ClearAll() error {
	if c.db != nil {
		hashes, err := c.db.ClearImageCacheTable()
		if err != nil {
			return err
		}
		c.DeleteOrphanedHashes(hashes)
	}
	c.touchMu.Lock()
	c.lastTouched = make(map[string]time.Time)
	c.touchMu.Unlock()
	_ = os.RemoveAll(c.baseDir)
	return os.MkdirAll(c.baseDir, 0755)
}

// Stats returns current disk usage, file count, quota, and P2P-sourced count.
func (c *SteamImageCache) Stats() ImageCacheStats {
	st := ImageCacheStats{MaxBytes: c.maxBytes.Load()}
	if c.db == nil {
		return st
	}
	if dbSt, err := c.db.GetImageCacheStats(); err == nil {
		st.FileCount = dbSt.FileCount
		st.TotalBytes = dbSt.TotalBytes
		st.P2PCount = dbSt.P2PCount
	}
	return st
}
