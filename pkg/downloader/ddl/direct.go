package ddl

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	fileditchRegex  = regexp.MustCompile(`(?i)(?:fileditchstuff\.me|fileditchfiles\.me|fileditch\.com|theditch\.st)`)
	archiveExtRegex = regexp.MustCompile(`(?i)\.(rar|zip|7z|tar|gz|iso|bin|exe|001|part\d+\.rar)$`)
)

// DirectResolver handles Fileditch and direct HTTP file URLs
type DirectResolver struct {
	client *http.Client
}

// NewDirectResolver creates a new direct link resolver with resilient client
func NewDirectResolver() *DirectResolver {
	return &DirectResolver{
		client: NewResilientHTTPClient(12 * time.Second),
	}
}

func (r *DirectResolver) Name() string {
	return HosterFileditch
}

func (r *DirectResolver) CanHandle(rawURL string) bool {
	clean := strings.TrimSpace(rawURL)
	if strings.HasPrefix(strings.ToLower(clean), "magnet:") {
		return false
	}
	if fileditchRegex.MatchString(clean) {
		return true
	}
	return archiveExtRegex.MatchString(clean) || strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "https://")
}

// getFileditchCandidateURLs returns URLs to probe including alternate Fileditch domains if applicable
func getFileditchCandidateURLs(rawURL string) []string {
	urls := []string{rawURL}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return urls
	}

	hostLower := strings.ToLower(parsed.Host)
	if strings.Contains(hostLower, "fileditchstuff.me") {
		// If small.fileditchstuff.me, also add fileditchfiles.me and fileditch.com candidates
		cand1 := *parsed
		cand1.Host = "fileditchfiles.me"
		urls = append(urls, cand1.String())

		cand2 := *parsed
		cand2.Host = "fileditch.com"
		urls = append(urls, cand2.String())
	}

	return urls
}

// Resolve inspects a direct URL to determine file size and filename
func (r *DirectResolver) Resolve(ctx context.Context, rawURL string) (*ResolvedItem, error) {
	const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

	candidateURLs := getFileditchCandidateURLs(rawURL)
	var lastErr error

	for _, targetURL := range candidateURLs {
		item, err := r.probeSingleURL(ctx, targetURL, rawURL, userAgent)
		if err == nil && item != nil {
			return item, nil
		}
		lastErr = err
	}

	return nil, lastErr
}

func (r *DirectResolver) buildHeaders(rawURL, userAgent string) map[string]string {
	headers := map[string]string{
		"User-Agent": userAgent,
	}
	if fileditchRegex.MatchString(rawURL) {
		headers["Referer"] = "https://fileditch.com/"
	}
	return headers
}

func extractMetadataFromResponse(resp *http.Response) (sizeBytes int64, filename string) {
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if slashIdx := strings.LastIndex(cr, "/"); slashIdx != -1 {
			totalStr := strings.TrimSpace(cr[slashIdx+1:])
			sizeBytes, _ = strconv.ParseInt(totalStr, 10, 64)
		}
	}
	if sizeBytes <= 0 {
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			sizeBytes, _ = strconv.ParseInt(cl, 10, 64)
		}
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			filename = strings.TrimSpace(params["filename"])
		}
	}
	return sizeBytes, filename
}

func (r *DirectResolver) doProbe(ctx context.Context, method, targetURL string, headers map[string]string, rangeHeader string) (int, int64, string) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return 0, 0, ""
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "*/*")
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return 0, 0, ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return resp.StatusCode, 0, ""
	}
	sz, fn := extractMetadataFromResponse(resp)
	return resp.StatusCode, sz, fn
}

func (r *DirectResolver) probeSingleURL(ctx context.Context, targetURL, originalURL, userAgent string) (*ResolvedItem, error) {
	headers := r.buildHeaders(targetURL, userAgent)
	var sizeBytes int64
	filename := ""

	// 1. Try fast HEAD probe with 2.5s sub-timeout
	headCtx, headCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	statusCode, headSize, headName := r.doProbe(headCtx, http.MethodHead, targetURL, headers, "")
	headCancel()
	if statusCode == http.StatusOK || statusCode == http.StatusPartialContent {
		sizeBytes = headSize
		filename = headName
	}

	// 2. If HEAD failed or returned 0 bytes, try a Range probe (bytes=0-0)
	if sizeBytes <= 0 {
		probeCtx, probeCancel := context.WithTimeout(ctx, 4*time.Second)
		rStatus, rSize, rName := r.doProbe(probeCtx, http.MethodGet, targetURL, headers, "bytes=0-0")
		probeCancel()
		if rStatus == http.StatusOK || rStatus == http.StatusPartialContent {
			if rSize > 0 {
				sizeBytes = rSize
			}
			if filename == "" {
				filename = rName
			}
			if statusCode == 0 {
				statusCode = rStatus
			}
		} else if statusCode == 0 {
			statusCode = rStatus
		}
	}

	if sizeBytes <= 0 && filename == "" {
		if statusCode >= 400 {
			return nil, fmt.Errorf("probe failed with HTTP %d from %s", statusCode, targetURL)
		}
		return nil, fmt.Errorf("probe failed to retrieve file metadata from %s", targetURL)
	}

	if filename == "" {
		if parsed, err := url.Parse(targetURL); err == nil {
			base := path.Base(parsed.Path)
			if base != "" && base != "/" && base != "." {
				filename = base
			}
		}
	}

	return &ResolvedItem{
		DirectURL:   targetURL,
		Filename:    SanitizeFilename(filename),
		SizeBytes:   sizeBytes,
		Headers:     headers,
		Hoster:      r.determineHoster(originalURL),
		OriginalURL: originalURL,
	}, nil
}

func (r *DirectResolver) determineHoster(rawURL string) string {
	if fileditchRegex.MatchString(rawURL) {
		return HosterFileditch
	}
	return HosterDirect
}
