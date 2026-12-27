package ddl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"sync"
	"time"
)

var (
	gofileRegex = regexp.MustCompile(`(?i)gofile\.io/(?:d|f)/([a-zA-Z0-9_-]+)`)

	gofileTokenMu   sync.Mutex
	gofileToken     string
	gofileTokenTime time.Time
)

const (
	// gofilePrimarySalt is the latest salt extracted from gofile-downloader / wt.obf.js
	gofilePrimarySalt   = "12af056dacea0b"
	gofileSecondarySalt = "9844d94d963d30"
	gofileTimeBucket    = 14400 // 4 hours in seconds
	// gofileUserAgent must exactly match the string used in hashing
	gofileUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	gofileLang      = "en-US"
)

// GoFileResolver extracts direct download links from gofile.io
type GoFileResolver struct {
	client *http.Client
}

// NewGoFileResolver creates a new GoFile resolver with DoH resilient client
func NewGoFileResolver() *GoFileResolver {
	return &GoFileResolver{
		client: NewResilientHTTPClient(25 * time.Second),
	}
}

func (r *GoFileResolver) Name() string {
	return HosterGoFile
}

func (r *GoFileResolver) CanHandle(rawURL string) bool {
	return gofileRegex.MatchString(rawURL)
}

func parseGoFileContentID(rawURL string) (string, error) {
	matches := gofileRegex.FindStringSubmatch(rawURL)
	if len(matches) < 2 {
		return "", fmt.Errorf("invalid GoFile URL: %s", rawURL)
	}
	return matches[1], nil
}

func getActiveSalt() string {
	if s := os.Getenv("GOFILE_SALT"); s != "" {
		return s
	}
	return gofilePrimarySalt
}

// generateWebsiteToken calculates SHA256 signature required by GoFile API
func generateWebsiteToken(userAgent, apiToken, salt string) string {
	bucket := time.Now().Unix() / gofileTimeBucket
	raw := fmt.Sprintf("%s::%s::%s::%d::%s", userAgent, gofileLang, apiToken, bucket, salt)
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

// getGuestToken fetches or returns a cached guest account token
func (r *GoFileResolver) getGuestToken(ctx context.Context) (string, error) {
	gofileTokenMu.Lock()
	defer gofileTokenMu.Unlock()

	// Token is valid for 12 hours
	if gofileToken != "" && time.Since(gofileTokenTime) < 12*time.Hour {
		return gofileToken, nil
	}

	salt := getActiveSalt()
	wt := generateWebsiteToken(gofileUserAgent, "", salt)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.gofile.io/accounts", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", gofileUserAgent)
	req.Header.Set("X-Website-Token", wt)
	req.Header.Set("X-BL", gofileLang)
	req.Header.Set("Origin", "https://gofile.io")
	req.Header.Set("Referer", "https://gofile.io/")

	resp, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to create GoFile guest account: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GoFile account endpoint returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDDLAPIResponseBytes))
	if err != nil {
		return "", err
	}

	var res struct {
		Status string `json:"status"`
		Data   struct {
			Token string `json:"token"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("failed to parse GoFile account response: %w", err)
	}

	if res.Status != "ok" || res.Data.Token == "" {
		return "", fmt.Errorf("GoFile account creation returned status %s", res.Status)
	}

	gofileToken = res.Data.Token
	gofileTokenTime = time.Now()
	return gofileToken, nil
}

func invalidateGoFileToken(stale string) {
	gofileTokenMu.Lock()
	defer gofileTokenMu.Unlock()
	if gofileToken == stale {
		gofileToken = ""
		gofileTokenTime = time.Time{}
	}
}

type gofileChild struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	Link string `json:"link"`
}

// Resolve extracts the direct download URL for a gofile link
func (r *GoFileResolver) Resolve(ctx context.Context, rawURL string) (*ResolvedItem, error) {
	contentID, err := parseGoFileContentID(rawURL)
	if err != nil {
		return nil, err
	}

	salts := []string{getActiveSalt()}
	if salts[0] != gofileSecondarySalt {
		salts = append(salts, gofileSecondarySalt)
	}

	var lastErr error
	for tokenRetry := 0; tokenRetry < 2; tokenRetry++ {
		token, tErr := r.getGuestToken(ctx)
		if tErr != nil {
			return nil, tErr
		}

		needFreshToken := false
		for _, salt := range salts {
			item, statusCode, sErr := r.fetchContent(ctx, rawURL, contentID, token, salt)
			if sErr == nil && item != nil {
				return item, nil
			}
			lastErr = sErr
			if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
				invalidateGoFileToken(token)
				needFreshToken = true
				break
			}
			if statusCode == http.StatusTooManyRequests {
				return nil, sErr
			}
			log.Printf("[GoFile] Fetch with salt %s returned error: %v, trying fallback salt...", salt, sErr)
		}
		if !needFreshToken {
			break
		}
	}

	return nil, lastErr
}

func (r *GoFileResolver) fetchContent(ctx context.Context, rawURL, contentID, token, salt string) (*ResolvedItem, int, error) {
	wt := generateWebsiteToken(gofileUserAgent, token, salt)

	apiURL := fmt.Sprintf("https://api.gofile.io/contents/%s?cache=true&sortField=createTime&sortDirection=1", contentID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("User-Agent", gofileUserAgent)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Cookie", "accountToken="+token)
	req.Header.Set("X-Website-Token", wt)
	req.Header.Set("X-BL", gofileLang)
	req.Header.Set("Origin", "https://gofile.io")
	req.Header.Set("Referer", "https://gofile.io/")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("GoFile API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("GoFile API returned HTTP status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDDLAPIResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}

	var res struct {
		Status string `json:"status"`
		Data   struct {
			Name     string                 `json:"name"`
			Children map[string]gofileChild `json:"children"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &res); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("failed to unmarshal GoFile content: %w", err)
	}

	if res.Status != "ok" {
		return nil, resp.StatusCode, fmt.Errorf("GoFile returned non-ok status: %s", res.Status)
	}

	if len(res.Data.Children) == 0 {
		return nil, resp.StatusCode, fmt.Errorf("GoFile folder %s has no files or is empty", contentID)
	}

	// Collect and deterministically select the primary downloadable file (largest size first, then name)
	files := make([]gofileChild, 0, len(res.Data.Children))
	for _, child := range res.Data.Children {
		if child.Type == "file" && child.Link != "" {
			files = append(files, child)
		}
	}

	if len(files) == 0 {
		return nil, resp.StatusCode, fmt.Errorf("no valid downloadable file found in GoFile folder %s", contentID)
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].Size != files[j].Size {
			return files[i].Size > files[j].Size
		}
		return files[i].Name < files[j].Name
	})
	selectedFile := files[0]

	headers := map[string]string{
		"User-Agent":    gofileUserAgent,
		"Authorization": "Bearer " + token,
		"Cookie":        "accountToken=" + token,
		"Referer":       "https://gofile.io/",
	}

	return &ResolvedItem{
		DirectURL:   selectedFile.Link,
		Filename:    SanitizeFilename(selectedFile.Name),
		SizeBytes:   selectedFile.Size,
		Headers:     headers,
		Hoster:      HosterGoFile,
		OriginalURL: rawURL,
	}, resp.StatusCode, nil
}
