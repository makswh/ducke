package ddl

import (
	"context"
	"path/filepath"
	"strings"
)

// Known hoster names
const (
	HosterPixelDrain = "PixelDrain"
	HosterGoFile     = "GoFile"
	HosterFileditch  = "Fileditch"
	Hoster1fichier   = "1fichier"
	HosterDirect     = "Direct"

	maxDDLAPIResponseBytes = 4 << 20 // 4 MB cap for hoster JSON responses
)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SanitizeFilename sanitizes a remote filename to prevent path traversal and invalid Windows/Unix names.
func SanitizeFilename(raw string) string {
	// Take only the last path segment across both slash styles before stripping characters
	replaced := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	base := filepath.Base(replaced)
	if idx := strings.LastIndex(replaced, "/"); idx >= 0 {
		base = replaced[idx+1:]
	}

	var b strings.Builder
	for _, r := range base {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}

	cleaned := strings.Trim(strings.Join(strings.Fields(b.String()), " "), " .")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "download.bin"
	}

	upper := strings.ToUpper(cleaned)
	if dot := strings.IndexByte(upper, '.'); dot >= 0 {
		upper = upper[:dot]
	}
	if _, reserved := windowsReservedNames[upper]; reserved {
		cleaned = "_" + cleaned
	}
	return cleaned
}

// ResolvedItem represents a resolved direct download link
type ResolvedItem struct {
	DirectURL   string            `json:"directUrl"`
	Filename    string            `json:"filename"`
	SizeBytes   int64             `json:"sizeBytes"`
	Headers     map[string]string `json:"headers,omitempty"`
	Hoster      string            `json:"hoster"`
	OriginalURL string            `json:"originalUrl"`
}

// HosterResolver defines the interface for link extractors
type HosterResolver interface {
	Name() string
	CanHandle(rawURL string) bool
	Resolve(ctx context.Context, rawURL string) (*ResolvedItem, error)
}

// PartPlan contains mirrors for a specific archive part/chunk
type PartPlan struct {
	PartIndex   int             `json:"partIndex"` // 1-indexed: 1, 2, ...
	TotalParts  int             `json:"totalParts"`
	Mirrors     []*ResolvedItem `json:"mirrors"` // all hosters offering this part
	SelectedURL *ResolvedItem   `json:"selectedUrl,omitempty"`
}

// GameDownloadPlan encapsulates all resolved parts and mirrors for a game
type GameDownloadPlan struct {
	GameTitle       string     `json:"gameTitle"`
	Parts           []PartPlan `json:"parts"`
	TotalBytes      int64      `json:"totalBytes"`
	AvailableHosts  []string   `json:"availableHosts"`
	SelectedHoster  string     `json:"selectedHoster"`
}
