package main

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gamevault/pkg/database"
	"gamevault/pkg/geoip"
)

const (
	maxSourceDecompressedBytes = 500 << 20 // 500 MiB safety cap on decompressed JSON payload
	sourceStreamBatchSize      = 1000
	sourceDownloadTimeout      = 3 * time.Minute
	sourceCacheStaleTempAge    = 30 * time.Minute
)

// getSourceHTTPClient returns a shared pooled HTTP client for JSON catalog downloads.
func (a *App) getSourceHTTPClient() *http.Client {
	a.syncHTTPOnce.Do(func() {
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}
		if a.countryFilter != nil {
			transport.DialContext = a.countryFilter.DialContextFor(geoip.SubsystemCatalog)
		}
		a.sourceSyncHTTP = &http.Client{
			Transport: transport,
		}
	})
	return a.sourceSyncHTTP
}

func (a *App) closeSourceHTTPIdle() {
	if a.sourceSyncHTTP != nil {
		a.sourceSyncHTTP.CloseIdleConnections()
	}
}

func (a *App) getSyncBaseContext() context.Context {
	if a.syncCtx != nil {
		return a.syncCtx
	}
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) getSourcesCacheDir() string {
	base := a.appDataDir
	if base == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			base = filepath.Join(dir, "Ducke")
		} else {
			base = "."
		}
	}
	cacheDir := filepath.Join(base, "sources_cache")
	_ = os.MkdirAll(cacheDir, 0755)
	return cacheDir
}

func (a *App) sourceCachePath(sourceURL string) string {
	norm := normalizeSourceURL(sourceURL)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(norm)))
	return filepath.Join(a.getSourcesCacheDir(), hash+".json")
}

func (a *App) removeSourceCacheFile(sourceURL string) {
	if !isHTTPSourceURL(sourceURL) {
		return
	}
	cachePath := a.sourceCachePath(sourceURL)
	_ = os.Remove(cachePath)
}

func (a *App) cleanupStaleSourceTempFiles() {
	cacheDir := a.getSourcesCacheDir()
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-sourceCacheStaleTempAge)
	for _, entry := range entries {
		if entry.IsDir() || !strings.Contains(entry.Name(), ".tmp_") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(cacheDir, entry.Name()))
		}
	}
}

func isHTTPSourceURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// normalizeSourceURL trims whitespace and lowercases scheme+host for HTTP(S) URLs while keeping path/query case intact.
func normalizeSourceURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !isHTTPSourceURL(s) {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	return u.String()
}

// resolveLocalSourcePath converts a file:// URI or plain filesystem path into an OS file path.
func resolveLocalSourcePath(sourceURL string) (string, error) {
	s := strings.TrimSpace(sourceURL)
	if !strings.HasPrefix(strings.ToLower(s), "file://") {
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("некорректный file:// путь: %w", err)
	}
	path := u.Path
	// Windows file:///C:/path/to/file.json -> /C:/path/to/file.json
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	// Windows UNC file://server/share/file.json
	if runtime.GOOS == "windows" && u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		path = "//" + u.Host + path
	}
	if path == "" {
		return "", fmt.Errorf("пустой file:// путь")
	}
	return filepath.FromSlash(path), nil
}

func fallbackSourceNameFromRef(ref string) string {
	s := strings.TrimSpace(ref)
	if s == "" {
		return "Пользовательский источник"
	}
	if isHTTPSourceURL(s) {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
		}
	}
	cleanName := filepath.Base(s)
	cleanName = strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
	if cleanName == "" || cleanName == "." || cleanName == "/" || cleanName == "\\" {
		return "Пользовательский источник"
	}
	return cleanName
}

func deriveSourceName(jsonName, fallbackName string) string {
	name := strings.TrimSpace(jsonName)
	if name != "" {
		return name
	}
	fb := strings.TrimSpace(fallbackName)
	if fb != "" {
		return fb
	}
	return "Пользовательский источник"
}

// stripUTF8BOM consumes a leading UTF-8 BOM (EF BB BF) if present.
func stripUTF8BOM(r *bufio.Reader) *bufio.Reader {
	if r == nil {
		return nil
	}
	if b, err := r.Peek(3); err == nil && len(b) == 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		_, _ = r.Discard(3)
	}
	return r
}

// wrapHTTPDecompressor wraps resp.Body for explicit gzip/deflate encodings and caps decompressed bytes.
func wrapHTTPDecompressor(resp *http.Response) (io.Reader, func(), error) {
	cleanup := func() {}
	base := io.Reader(resp.Body)
	enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))

	if enc == "gzip" && !resp.Uncompressed {
		gz, err := gzip.NewReader(base)
		if err != nil {
			return nil, cleanup, fmt.Errorf("ошибка распаковки gzip: %w", err)
		}
		cleanup = func() { _ = gz.Close() }
		base = gz
	} else if enc == "deflate" && !resp.Uncompressed {
		br := bufio.NewReaderSize(base, 32*1024)
		peek, _ := br.Peek(2)
		if len(peek) == 2 && (peek[0]&0x0F) == 8 && ((int(peek[0])<<8)+int(peek[1]))%31 == 0 {
			zr, err := zlib.NewReader(br)
			if err != nil {
				return nil, cleanup, fmt.Errorf("ошибка распаковки deflate (zlib): %w", err)
			}
			cleanup = func() { _ = zr.Close() }
			base = zr
		} else {
			fr := flate.NewReader(br)
			cleanup = func() { _ = fr.Close() }
			base = fr
		}
	}

	// Enforce cap on decompressed bytes (prevents gzip/deflate bomb attacks)
	limited := io.LimitReader(base, maxSourceDecompressedBytes+1)
	return limited, cleanup, nil
}

// limitedReadCheck wraps a reader and returns an error if decompressed content exceeds maxSourceDecompressedBytes.
type limitedReadCheck struct {
	r     io.Reader
	limit int64
	read  int64
}

func (l *limitedReadCheck) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.read > l.limit {
		return 0, fmt.Errorf("размер источника превышает лимит %d МБ", l.limit>>20)
	}
	return n, err
}

// streamHydraSource streams a Hydra JSON object with O(batchSize) memory usage.
// Handles "name" appearing either before or after "downloads", skips unknown fields,
// strips UTF-8 BOM, validates closing braces, and requires at least one download item.
func streamHydraSource(
	r io.Reader,
	fallbackName string,
	batchSize int,
	onBatch func(batch []database.HydraDownloadItem) error,
) (sourceName string, totalItems int, err error) {
	if batchSize <= 0 {
		batchSize = sourceStreamBatchSize
	}

	br := stripUTF8BOM(bufio.NewReaderSize(r, 64*1024))
	dec := json.NewDecoder(br)

	tok, err := dec.Token()
	if err != nil {
		return "", 0, fmt.Errorf("неверный формат источника: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return "", 0, fmt.Errorf("неверный формат источника: ожидался JSON-объект")
	}

	var jsonName string
	sawDownloads := false
	batch := make([]database.HydraDownloadItem, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if onBatch != nil {
			if err := onBatch(batch); err != nil {
				return err
			}
		}
		batch = batch[:0]
		return nil
	}

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return "", totalItems, fmt.Errorf("неверный формат источника: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return "", totalItems, fmt.Errorf("неверный формат источника: ожидалось имя поля")
		}

		switch key {
		case "name":
			var name string
			if err := dec.Decode(&name); err != nil {
				return "", totalItems, fmt.Errorf("ошибка чтения поля name: %w", err)
			}
			jsonName = name
		case "downloads":
			sawDownloads = true
			arrTok, err := dec.Token()
			if err != nil {
				return "", totalItems, fmt.Errorf("неверный формат downloads: %w", err)
			}
			if arrTok == nil {
				continue
			}
			dDelim, ok := arrTok.(json.Delim)
			if !ok || dDelim != '[' {
				return "", totalItems, fmt.Errorf("неверный формат downloads: ожидался массив")
			}

			for dec.More() {
				var item database.HydraDownloadItem
				if err := dec.Decode(&item); err != nil {
					return "", totalItems, fmt.Errorf("ошибка разбора элемента #%d: %w", totalItems+1, err)
				}
				batch = append(batch, item)
				totalItems++
				if len(batch) >= batchSize {
					if err := flush(); err != nil {
						return "", totalItems, err
					}
				}
			}

			closeArr, err := dec.Token()
			if err != nil {
				return "", totalItems, fmt.Errorf("незавершённый массив downloads: %w", err)
			}
			if cDelim, ok := closeArr.(json.Delim); !ok || cDelim != ']' {
				return "", totalItems, fmt.Errorf("ожидалась закрывающая ']' в downloads")
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return "", totalItems, fmt.Errorf("ошибка пропуска поля %q: %w", key, err)
			}
		}
	}

	closeObj, err := dec.Token()
	if err != nil {
		return "", totalItems, fmt.Errorf("незавершённый JSON источника: %w", err)
	}
	if cDelim, ok := closeObj.(json.Delim); !ok || cDelim != '}' {
		return "", totalItems, fmt.Errorf("ожидалась закрывающая '}' в корне JSON")
	}

	if err := flush(); err != nil {
		return "", totalItems, err
	}

	if !sawDownloads || totalItems == 0 {
		return "", 0, fmt.Errorf("источник не содержит раздач")
	}

	return deriveSourceName(jsonName, fallbackName), totalItems, nil
}

type sourceStreamResult struct {
	SourceName   string
	TotalItems   int
	ETag         string
	LastModified string
	NotModified  bool
	FromFallback bool
}

// fetchAndStreamHydraSource fetches a remote/local JSON catalog and streams batches to onBatch.
// Never overwrites the disk cache on invalid, empty, or truncated responses.
func (a *App) fetchAndStreamHydraSource(
	ctx context.Context,
	sourceURL string,
	currentETag, currentLastModified string,
	bypassCache bool,
	onBatch func(batch []database.HydraDownloadItem) error,
) (*sourceStreamResult, error) {
	sourceURL = strings.TrimSpace(sourceURL)
	if sourceURL == "" {
		return nil, fmt.Errorf("URL или путь к источнику не может быть пустым")
	}
	fallbackName := fallbackSourceNameFromRef(sourceURL)

	if isHTTPSourceURL(sourceURL) {
		return a.fetchAndStreamHTTP(ctx, sourceURL, fallbackName, currentETag, currentLastModified, bypassCache, onBatch)
	}
	return a.fetchAndStreamLocalFile(sourceURL, fallbackName, currentLastModified, bypassCache, onBatch)
}

func (a *App) fetchAndStreamHTTP(
	ctx context.Context,
	sourceURL, fallbackName string,
	currentETag, currentLastModified string,
	bypassCache bool,
	onBatch func(batch []database.HydraDownloadItem) error,
) (*sourceStreamResult, error) {
	cachePath := a.sourceCachePath(sourceURL)
	reqCtx, cancel := context.WithTimeout(ctx, sourceDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ошибка создания запроса: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Ducke/1.0")
	// Note: omit manual Accept-Encoding so Go's http.Transport transparently negotiates and decompresses gzip.

	if !bypassCache {
		if currentETag != "" {
			req.Header.Set("If-None-Match", currentETag)
		}
		if currentLastModified != "" {
			req.Header.Set("If-Modified-Since", currentLastModified)
		}
	}

	resp, err := a.getSourceHTTPClient().Do(req)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			if _, statErr := os.Stat(cachePath); statErr == nil {
				log.Printf("[Torrent] Network fetch failed (%v), loading from cached fallback: %s", err, cachePath)
				res, fbErr := streamFromFilePath(cachePath, fallbackName, "", true, onBatch)
				if fbErr == nil {
					res.ETag = currentETag
					res.LastModified = currentLastModified
					res.FromFallback = true
					return res, nil
				}
			}
		}
		return nil, fmt.Errorf("не удалось загрузить источник: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return &sourceStreamResult{
			NotModified:  true,
			ETag:         currentETag,
			LastModified: currentLastModified,
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("сервер вернул статус %d", resp.StatusCode)
	}

	newETag := resp.Header.Get("ETag")
	newLM := resp.Header.Get("Last-Modified")

	decompressed, closeDecomp, err := wrapHTTPDecompressor(resp)
	if err != nil {
		return nil, err
	}
	defer closeDecomp()

	checkedReader := &limitedReadCheck{
		r:     decompressed,
		limit: maxSourceDecompressedBytes,
	}

	// Stream simultaneously into a temp cache file; rename atomically only after full validation succeeds.
	tmpCachePath := fmt.Sprintf("%s.tmp_%d_%d", cachePath, os.Getpid(), time.Now().UnixNano())
	var cacheFile *os.File
	var cacheBuf *bufio.Writer
	var reader io.Reader = checkedReader

	if f, errCreate := os.Create(tmpCachePath); errCreate == nil {
		cacheFile = f
		cacheBuf = bufio.NewWriterSize(f, 64*1024)
		reader = io.TeeReader(checkedReader, cacheBuf)
	}

	cleanupTemp := func() {
		if cacheFile != nil {
			_ = cacheFile.Close()
			cacheFile = nil
			_ = os.Remove(tmpCachePath)
		}
	}

	srcName, totalItems, streamErr := streamHydraSource(reader, fallbackName, sourceStreamBatchSize, onBatch)
	if streamErr != nil {
		cleanupTemp()
		return nil, streamErr
	}

	if cacheFile != nil {
		if flushErr := cacheBuf.Flush(); flushErr != nil {
			cleanupTemp()
			log.Printf("[Torrent] Failed to flush source cache %s: %v", tmpCachePath, flushErr)
		} else if closeErr := cacheFile.Close(); closeErr != nil {
			cacheFile = nil
			_ = os.Remove(tmpCachePath)
			log.Printf("[Torrent] Failed to close source cache %s: %v", tmpCachePath, closeErr)
		} else {
			cacheFile = nil
			if renErr := os.Rename(tmpCachePath, cachePath); renErr != nil {
				_ = os.Remove(tmpCachePath)
				log.Printf("[Torrent] Failed to commit source cache %s: %v", cachePath, renErr)
			}
		}
	}

	return &sourceStreamResult{
		SourceName:   srcName,
		TotalItems:   totalItems,
		ETag:         newETag,
		LastModified: newLM,
		NotModified:  false,
	}, nil
}

func (a *App) fetchAndStreamLocalFile(
	sourceURL, fallbackName string,
	currentLastModified string,
	bypassCache bool,
	onBatch func(batch []database.HydraDownloadItem) error,
) (*sourceStreamResult, error) {
	filePath, err := resolveLocalSourcePath(sourceURL)
	if err != nil {
		return nil, err
	}
	return streamFromFilePath(filePath, fallbackName, currentLastModified, bypassCache, onBatch)
}

func streamFromFilePath(
	filePath, fallbackName string,
	currentLastModified string,
	bypassCache bool,
	onBatch func(batch []database.HydraDownloadItem) error,
) (*sourceStreamResult, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения локального файла: %w", err)
	}
	defer file.Close()

	newLM := currentLastModified
	if stat, errStat := file.Stat(); errStat == nil {
		fileModTime := stat.ModTime().UTC().Format(http.TimeFormat)
		if !bypassCache && currentLastModified != "" && currentLastModified == fileModTime {
			return &sourceStreamResult{
				NotModified:  true,
				LastModified: currentLastModified,
			}, nil
		}
		newLM = fileModTime
	}

	checkedReader := &limitedReadCheck{
		r:     file,
		limit: maxSourceDecompressedBytes,
	}

	srcName, totalItems, err := streamHydraSource(checkedReader, fallbackName, sourceStreamBatchSize, onBatch)
	if err != nil {
		return nil, err
	}

	return &sourceStreamResult{
		SourceName:   srcName,
		TotalItems:   totalItems,
		LastModified: newLM,
		NotModified:  false,
	}, nil
}
