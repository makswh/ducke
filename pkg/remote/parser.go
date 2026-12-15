package remote

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gamevault/pkg/title"
)

// RemoteItem represents a parsed remote directory/file entry
type RemoteItem struct {
	RawName      string `json:"rawName"`
	CleanTitle   string `json:"cleanTitle"`
	SearchTitle  string `json:"searchTitle"` // Title optimized for Steam Store API search
	SizeBytes    int64  `json:"sizeBytes"`
	SizeDisplay  string `json:"sizeDisplay"`
	RemotePath   string `json:"remotePath"`
	IsDirectory  bool   `json:"isDirectory"`
	IsCollection bool   `json:"isCollection"`
	ParentPath   string `json:"parentPath,omitempty"`
}

var (
	// Comprehensive trailing size extractor: matches size near the end or in brackets/separators
	sizeExtractorRegex = regexp.MustCompile(`(?i)(?:[_\s\-\[\(\{]+|^)\s*(\d+(?:[.,]\d+)*)\s*(TiB|GiB|MiB|KiB|TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)\s*[\]\)\}]*\s*$`)

	// Mid-string size tag allowing underscore/hyphen separators (captures value and unit without stripping outer delimiters)
	sizeTagRegex = regexp.MustCompile(`(?i)(?:^|[\s_\[\(\{-])(\d+(?:[.,]\d+)*)\s*(TiB|GiB|MiB|KiB|TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)(?:$|[\s_\]\)\}-])`)

	collectionMarkerRegex = regexp.MustCompile(`(?i)\b(series|collection|anthology|trilogy|антология|трилогия|сборник)\b`)

	fileSizeParseRegex = regexp.MustCompile(`(?i)^\s*(\d+(?:[.,]\d+)*)\s*([A-Za-zА-Яа-я]+)`)
)

func normalizeUnit(u string) string {
	u = strings.ToUpper(strings.TrimSpace(u))
	switch u {
	case "ТБ", "TB", "TIB":
		return "TB"
	case "ГБ", "GB", "GIB":
		return "GB"
	case "МБ", "MB", "MIB":
		return "MB"
	case "КБ", "KB", "KIB":
		return "KB"
	case "Б", "B":
		return "B"
	default:
		return u
	}
}

func parseSizeNumber(s string) (float64, string) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		s = parts[0] + "." + strings.Join(parts[1:], "")
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, s
	}
	cleanStr := strconv.FormatFloat(val, 'f', -1, 64)
	return val, cleanStr
}

// ParseFolderName parses a folder/file name into a structured RemoteItem.
func ParseFolderName(name string, remotePath string, isDir bool) RemoteItem {
	item := RemoteItem{
		RawName:     name,
		RemotePath:  remotePath,
		IsDirectory: isDir,
	}

	trimmedName := strings.TrimSpace(name)
	titleCandidate := trimmedName

	// 1. Trailing size extraction (most reliable)
	matches := sizeExtractorRegex.FindStringSubmatchIndex(trimmedName)
	if len(matches) >= 6 {
		rawVal := trimmedName[matches[2]:matches[3]]
		rawUnit := trimmedName[matches[4]:matches[5]]

		unit := normalizeUnit(rawUnit)
		numVal, cleanValStr := parseSizeNumber(rawVal)
		if numVal > 0 {
			item.SizeDisplay = fmt.Sprintf("%s %s", cleanValStr, unit)
			item.SizeBytes = calculateBytes(cleanValStr, unit)
			titleCandidate = strings.TrimSpace(trimmedName[:matches[0]])
		}
	}

	// 2. Fallback: mid-string size tag (supports underscore-delimited folders)
	if item.SizeDisplay == "" {
		tagIdx := sizeTagRegex.FindStringSubmatchIndex(trimmedName)
		if len(tagIdx) >= 6 {
			rawVal := trimmedName[tagIdx[2]:tagIdx[3]]
			rawUnit := trimmedName[tagIdx[4]:tagIdx[5]]

			unit := normalizeUnit(rawUnit)
			numVal, cleanValStr := parseSizeNumber(rawVal)
			if numVal > 0 {
				item.SizeDisplay = fmt.Sprintf("%s %s", cleanValStr, unit)
				item.SizeBytes = calculateBytes(cleanValStr, unit)
				titleCandidate = strings.TrimSpace(trimmedName[:tagIdx[2]] + " " + trimmedName[tagIdx[5]:])
			}
		}
	}

	item.CleanTitle = CleanDisplayTitle(titleCandidate)
	item.SearchTitle = SanitizeForSteamSearch(item.CleanTitle)

	// Collection/series container detection (only when no release size is present)
	if isDir && item.SizeDisplay == "" && item.SizeBytes == 0 {
		if collectionMarkerRegex.MatchString(titleCandidate) || collectionMarkerRegex.MatchString(item.CleanTitle) {
			item.IsCollection = true
		}
	}

	return item
}

// CleanDisplayTitle delegates to pkg/title.CleanDisplayTitle.
func CleanDisplayTitle(s string) string {
	return title.CleanDisplayTitle(s)
}

func cleanTitleString(s string) string {
	return title.CleanDisplayTitle(s)
}

func cleanUnderscores(s string) string {
	return title.CleanDisplayTitle(s)
}

// SanitizeForSteamSearch delegates to pkg/title.SanitizeForSteamSearch.
func SanitizeForSteamSearch(raw string) string {
	return title.SanitizeForSteamSearch(raw)
}

func CalculateBytes(valStr, unit string) int64 {
	val, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(valStr), ",", "."), 64)
	if err != nil {
		return 0
	}

	unit = normalizeUnit(unit)
	switch unit {
	case "TB":
		return int64(val * 1024 * 1024 * 1024 * 1024)
	case "GB":
		return int64(val * 1024 * 1024 * 1024)
	case "MB":
		return int64(val * 1024 * 1024)
	case "KB":
		return int64(val * 1024)
	case "B":
		return int64(val)
	default:
		return int64(val * 1024 * 1024 * 1024)
	}
}

func calculateBytes(valStr, unit string) int64 {
	return CalculateBytes(valStr, unit)
}

// ParseFileSize parses human-readable size strings like "9.1 GB", "75.3 GiB", "500MB" into bytes.
func ParseFileSize(fileSizeStr string) int64 {
	s := strings.TrimSpace(fileSizeStr)
	if s == "" {
		return 0
	}
	m := fileSizeParseRegex.FindStringSubmatch(s)
	if len(m) >= 3 {
		return CalculateBytes(m[1], m[2])
	}
	m2 := sizeExtractorRegex.FindStringSubmatch(s)
	if len(m2) >= 3 {
		return CalculateBytes(m2[1], m2[2])
	}
	return 0
}
