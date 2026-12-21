package metadata

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	maxSteamResponseBytes = 16 << 20 // 16 MiB safety cap for Steam API/HTML responses
)

var (
	// ErrRateLimited indicates a global HTTP 429/403 cooldown is currently active.
	ErrRateLimited = errors.New("steam rate limited (cooldown active)")
	// ErrNotFound indicates the Steam store confirmed the app does not exist or is unlisted.
	ErrNotFound = errors.New("steam app not found or unlisted")

	htmlTitleRegex          = regexp.MustCompile(`(?i)<title>([^<]+)</title>`)
	communityAssetURLRegex  = regexp.MustCompile(`(?i)https://[^"'\s]+(?:community_assets/images/apps|steamcommunity/public/images/apps)/(\d+)/[a-f0-9]+(?:\.jpg|\.ico|\.png)`)
)

type httpStatusError struct {
	Code int
	URL  string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("HTTP %d from %s", e.Code, e.URL)
}

func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotFound) {
		return false
	}
	if errors.Is(err, ErrRateLimited) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var stErr *httpStatusError
	if errors.As(err, &stErr) {
		return stErr.Code == http.StatusTooManyRequests || stErr.Code == http.StatusForbidden || stErr.Code >= 500
	}
	return true
}

func (s *SteamService) doSteamGET(
	ctx context.Context,
	endpoint string,
	acceptHTML bool,
	priority bool,
	heavy bool,
) ([]byte, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var limitErr error
	if heavy {
		limitErr = s.limiter.TakeHeavyCtx(ctx, priority)
	} else {
		limitErr = s.limiter.TakeFastCtx(ctx, priority)
	}
	if limitErr != nil {
		return nil, 0, limitErr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", steamUserAgent)
	req.Header.Set("Cookie", steamAgeCookie)
	if acceptHTML {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		cd := 60 * time.Second
		if heavy {
			cd = 90 * time.Second
		}
		s.limiter.TriggerCooldown(cd)
		log.Printf("[Steam] HTTP %d received for %s — triggering %v global cooldown", resp.StatusCode, endpoint, cd)
		return nil, resp.StatusCode, fmt.Errorf("%w: %v", ErrRateLimited, &httpStatusError{Code: resp.StatusCode, URL: endpoint})
	}

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, &httpStatusError{Code: resp.StatusCode, URL: endpoint}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSteamResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func parseTagsHTML(body []byte) []string {
	matches := appTagRegex.FindAllStringSubmatch(string(body), -1)
	if len(matches) == 0 {
		return nil
	}
	tags := make([]string, 0, len(matches))
	seen := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		if len(m) <= 1 {
			continue
		}
		tag := strings.TrimSpace(html.UnescapeString(m[1]))
		if tag == "" {
			continue
		}
		low := strings.ToLower(tag)
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		tags = append(tags, tag)
		if len(tags) >= 15 {
			break
		}
	}
	return tags
}
