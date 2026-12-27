package ddl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

var (
	pixeldrainFileRegex = regexp.MustCompile(`(?i)pixeldrain\.com/(?:u|api/file)/([a-zA-Z0-9_-]+)`)
	pixeldrainListRegex = regexp.MustCompile(`(?i)pixeldrain\.com/l/([a-zA-Z0-9_-]+)`)
)

// PixelDrainResolver extracts direct download links from pixeldrain.com
type PixelDrainResolver struct {
	client *http.Client
}

// NewPixelDrainResolver creates a new PixelDrain resolver backed by DoH-enabled HTTP transport
func NewPixelDrainResolver() *PixelDrainResolver {
	return &PixelDrainResolver{
		client: NewResilientHTTPClient(15 * time.Second),
	}
}

func (r *PixelDrainResolver) Name() string {
	return HosterPixelDrain
}

func (r *PixelDrainResolver) CanHandle(rawURL string) bool {
	return pixeldrainFileRegex.MatchString(rawURL) || pixeldrainListRegex.MatchString(rawURL)
}

type pixeldrainFileInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Success *bool  `json:"success,omitempty"`
	Message string `json:"message,omitempty"`
}

type pixeldrainListInfo struct {
	ID      string               `json:"id"`
	Title   string               `json:"title"`
	Files   []pixeldrainFileInfo `json:"files"`
	Success *bool                `json:"success,omitempty"`
	Message string               `json:"message,omitempty"`
}

func (r *PixelDrainResolver) fetchJSON(ctx context.Context, apiURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 Ducke/1.0")

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("PixelDrain API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("PixelDrain API returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDDLAPIResponseBytes))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("failed to parse PixelDrain response: %w", err)
	}
	return nil
}

// Resolve extracts the direct download URL for a pixeldrain link
func (r *PixelDrainResolver) Resolve(ctx context.Context, rawURL string) (*ResolvedItem, error) {
	// 1. Single file check
	if m := pixeldrainFileRegex.FindStringSubmatch(rawURL); len(m) >= 2 {
		fileID := m[1]
		var info pixeldrainFileInfo
		if err := r.fetchJSON(ctx, fmt.Sprintf("https://pixeldrain.com/api/file/%s/info", fileID), &info); err != nil {
			return nil, err
		}
		if info.Success != nil && !*info.Success {
			return nil, fmt.Errorf("PixelDrain error: %s", info.Message)
		}

		filename := info.Name
		if filename == "" {
			filename = fileID
		}

		return &ResolvedItem{
			DirectURL:   fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", fileID),
			Filename:    SanitizeFilename(filename),
			SizeBytes:   info.Size,
			Hoster:      HosterPixelDrain,
			OriginalURL: rawURL,
		}, nil
	}

	// 2. List check
	if m := pixeldrainListRegex.FindStringSubmatch(rawURL); len(m) >= 2 {
		listID := m[1]
		var listInfo pixeldrainListInfo
		if err := r.fetchJSON(ctx, fmt.Sprintf("https://pixeldrain.com/api/list/%s", listID), &listInfo); err != nil {
			return nil, err
		}
		if listInfo.Success != nil && !*listInfo.Success {
			return nil, fmt.Errorf("PixelDrain list error: %s", listInfo.Message)
		}
		if len(listInfo.Files) == 0 {
			return nil, fmt.Errorf("PixelDrain list %s contains no files", listID)
		}

		first := listInfo.Files[0]
		filename := first.Name
		if filename == "" {
			filename = first.ID
		}
		return &ResolvedItem{
			DirectURL:   fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", first.ID),
			Filename:    SanitizeFilename(filename),
			SizeBytes:   first.Size,
			Hoster:      HosterPixelDrain,
			OriginalURL: rawURL,
		}, nil
	}

	return nil, fmt.Errorf("unrecognized PixelDrain URL: %s", rawURL)
}
