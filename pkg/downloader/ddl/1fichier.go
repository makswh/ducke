package ddl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	oneFichierRegex = regexp.MustCompile(`(?i)1fichier\.com/\?([a-zA-Z0-9_-]+)`)
)

// OneFichierResolver handles 1fichier links via API or web ticket
type OneFichierResolver struct {
	client *http.Client
	apiKey string
}

// NewOneFichierResolver creates a 1fichier resolver
func NewOneFichierResolver(apiKey string) *OneFichierResolver {
	if apiKey == "" {
		apiKey = os.Getenv("ONEFICHIER_API_KEY")
	}
	return &OneFichierResolver{
		client: NewResilientHTTPClient(20 * time.Second),
		apiKey: apiKey,
	}
}

func (r *OneFichierResolver) Name() string {
	return Hoster1fichier
}

func (r *OneFichierResolver) CanHandle(rawURL string) bool {
	return oneFichierRegex.MatchString(rawURL)
}

// Resolve extracts the direct link if API key is present or provides ticket info
func (r *OneFichierResolver) Resolve(ctx context.Context, rawURL string) (*ResolvedItem, error) {
	if r.apiKey != "" {
		endpoint := "https://api.1fichier.com/v1/download/get_token.pl"
		payload, _ := json.Marshal(map[string]any{
			"url":            rawURL,
			"amilgotthelock": 1,
		})

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBuffer(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+r.apiKey)

		resp, err := r.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("1fichier API error: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("1fichier API returned HTTP %d", resp.StatusCode)
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, maxDDLAPIResponseBytes))
		if err != nil {
			return nil, err
		}

		var res struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			URL     string `json:"url"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, fmt.Errorf("failed to parse 1fichier response: %w", err)
		}

		if res.Status != "OK" || res.URL == "" {
			return nil, fmt.Errorf("1fichier error: %s", res.Message)
		}

		filename := "1fichier_download"
		var sizeBytes int64
		if parsed, pErr := url.Parse(res.URL); pErr == nil {
			base := path.Base(parsed.Path)
			if base != "" && base != "/" && base != "." {
				filename = base
			}
		}
		// Quick HEAD probe for Content-Disposition filename and Content-Length
		headCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if headReq, hErr := http.NewRequestWithContext(headCtx, http.MethodHead, res.URL, nil); hErr == nil {
			if headResp, doErr := r.client.Do(headReq); doErr == nil {
				if headResp.StatusCode == http.StatusOK || headResp.StatusCode == http.StatusPartialContent {
					if cl := headResp.Header.Get("Content-Length"); cl != "" {
						sizeBytes, _ = strconv.ParseInt(cl, 10, 64)
					}
					if cd := headResp.Header.Get("Content-Disposition"); cd != "" {
						if _, params, mErr := mime.ParseMediaType(cd); mErr == nil && strings.TrimSpace(params["filename"]) != "" {
							filename = params["filename"]
						}
					}
				}
				_ = headResp.Body.Close()
			}
		}
		cancel()

		return &ResolvedItem{
			DirectURL:   res.URL,
			Filename:    SanitizeFilename(filename),
			SizeBytes:   sizeBytes,
			Hoster:      Hoster1fichier,
			OriginalURL: rawURL,
		}, nil
	}

	// Without API key, 1fichier free tier has wait queues and captchas.
	// We report that free download requires mirrors or API key.
	return nil, fmt.Errorf("1fichier free downloads require waiting queues; please use alternative mirrors (PixelDrain, GoFile, Fileditch)")
}
