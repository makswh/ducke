package community

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ShareCategoryGame     = "game"
	ShareCategorySoftware = "software"
	ShareCategoryVideo    = "video"
	ShareCategoryMusic    = "music"
	ShareCategoryBooks    = "books"
	ShareCategoryMods     = "mods"
	ShareCategoryOther    = "other"

	maxRawCoverBytes = 12 << 20 // 12 MiB before auto-compression
	maxDownloadCover = 8 << 20  // 8 MiB max downloaded cover image
)

var validShareCategories = map[string]struct{}{
	ShareCategoryGame:     {},
	ShareCategorySoftware: {},
	ShareCategoryVideo:    {},
	ShareCategoryMusic:    {},
	ShareCategoryBooks:    {},
	ShareCategoryMods:     {},
	ShareCategoryOther:    {},
}

var allowedShareMetaKeys = map[string]struct{}{
	"subcategory":  {},
	"year":         {},
	"platform":     {},
	"arch":         {},
	"softwareType": {},
	"quality":      {},
	"audio":        {},
	"subtitles":    {},
	"artist":       {},
	"author":       {},
	"format":       {},
	"language":     {},
	"targetGame":   {},
	"requirements": {},
	"note":         {},
}

var (
	yearHintRe    = regexp.MustCompile(`\b(19[5-9]\d|20[0-3]\d)\b`)
	htmlTagRe     = regexp.MustCompile(`<[^>]*>`)
	coverBaseName = map[string]int{
		"cover":   100,
		"poster":  95,
		"folder":  90,
		"front":   85,
		"artwork": 80,
		"thumb":   75,
		"banner":  70,
	}
	coverExts = map[string]bool{
		".jpg":  true,
		".jpeg": true,
		".png":  true,
		".webp": true,
	}
)

// FolderInspectionDTO describes auto-detected metadata for a folder selected for sharing.
type FolderInspectionDTO struct {
	Title              string            `json:"title"`
	SuggestedCategory  string            `json:"suggestedCategory"`
	SuggestedCoverPath string            `json:"suggestedCoverPath,omitempty"`
	SuggestedMeta      map[string]string `json:"suggestedMeta,omitempty"`
	FileCount          int               `json:"fileCount"`
	TotalBytes         int64             `json:"totalBytes"`
}

// MediaSearchResult is a unified online metadata/cover search result for games, movies/series, music, or books.
type MediaSearchResult struct {
	Source      string            `json:"source"`
	Title       string            `json:"title"`
	Subtitle    string            `json:"subtitle,omitempty"`
	Year        string            `json:"year,omitempty"`
	CoverURL    string            `json:"coverUrl,omitempty"`
	Description string            `json:"description,omitempty"`
	AppID       int               `json:"appId,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// NormalizeShareCategory returns the canonical category id or empty string if unknown.
func NormalizeShareCategory(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := validShareCategories[v]; ok {
		return v
	}
	return ""
}

// InferShareCategory determines a share's category from explicit input, Steam AppID, file entries, or tags.
func InferShareCategory(explicit string, steamAppID int, tags []string, files []ShareFileEntry) string {
	if c := NormalizeShareCategory(explicit); c != "" {
		return c
	}
	if steamAppID > 0 {
		return ShareCategoryGame
	}

	var videoScore, musicScore, booksScore, modsScore, gameScore, softwareScore int
	for _, f := range files {
		lower := strings.ToLower(f.RelPath)
		base := filepath.Base(lower)
		ext := filepath.Ext(base)

		switch ext {
		case ".mkv", ".mp4", ".avi", ".mov", ".m4v", ".webm", ".ts", ".m2ts":
			videoScore += 3
		case ".flac", ".mp3", ".wav", ".ogg", ".opus", ".m4a", ".aac", ".alac", ".ape", ".wv":
			musicScore += 3
		case ".pdf", ".epub", ".fb2", ".djvu", ".mobi", ".azw3", ".cbz", ".cbr":
			booksScore += 3
		case ".pak", ".esp", ".esm", ".esl", ".bsa", ".ba2", ".vpk", ".scs", ".blend", ".fbx", ".psd":
			modsScore += 3
		case ".nsp", ".xci", ".cia", ".iso":
			if strings.Contains(lower, "setup") || strings.Contains(lower, "win") || strings.Contains(lower, "office") {
				softwareScore += 2
			} else {
				gameScore += 2
			}
		case ".msi", ".msix", ".dmg", ".pkg", ".deb", ".rpm", ".appimage":
			softwareScore += 4
		case ".exe":
			if strings.Contains(base, "setup") || strings.Contains(base, "install") || strings.Contains(base, "portable") {
				softwareScore += 2
			} else {
				softwareScore++
			}
		}

		if strings.Contains(base, "steam_api") ||
			base == "steam_appid.txt" ||
			base == "unityplayer.dll" ||
			base == "gameassembly.dll" {
			gameScore += 6
		}
		if strings.Contains(lower, "/mods/") || strings.Contains(lower, "bepinex") || strings.Contains(lower, "modloader") {
			modsScore += 4
		}
	}

	if gameScore >= 6 {
		return ShareCategoryGame
	}

	bestCat := ""
	bestScore := 0
	for _, cand := range []struct {
		cat   string
		score int
	}{
		{ShareCategoryVideo, videoScore},
		{ShareCategoryMusic, musicScore},
		{ShareCategoryBooks, booksScore},
		{ShareCategoryMods, modsScore},
		{ShareCategoryGame, gameScore},
		{ShareCategorySoftware, softwareScore},
	} {
		if cand.score > bestScore {
			bestScore = cand.score
			bestCat = cand.cat
		}
	}
	if bestScore >= 2 {
		return bestCat
	}

	tagBlob := strings.ToLower(strings.Join(tags, " "))
	switch {
	case containsAny(tagBlob, "игр", "game", "repack", "репак", "steam", "co-op", "coop"):
		return ShareCategoryGame
	case containsAny(tagBlob, "софт", "soft", "app", "portable", "установщик", "инсталлер", "программ", "утилит", "tool"):
		return ShareCategorySoftware
	case containsAny(tagBlob, "фильм", "сериал", "кино", "movie", "series", "anime", "аниме", "видео", "video", "4k", "1080p", "bdremux"):
		return ShareCategoryVideo
	case containsAny(tagBlob, "музык", "альбом", "ost", "flac", "music", "audio", "саундтрек", "soundtrack", "mp3"):
		return ShareCategoryMusic
	case containsAny(tagBlob, "книг", "курс", "book", "pdf", "epub", "fb2", "учеб", "документ", "комикс", "манга"):
		return ShareCategoryBooks
	case containsAny(tagBlob, "мод", "mod", "ассет", "asset", "русификатор", "патч", "patch", "текстур", "shader"):
		return ShareCategoryMods
	}
	return ShareCategoryOther
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// CleanShareMeta sanitizes category-specific key-value metadata for storage and signing.
func CleanShareMeta(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	keys := make([]string, 0, len(meta))
	for k := range meta {
		if _, ok := allowedShareMetaKeys[k]; ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make(map[string]string)
	for _, k := range keys {
		v := strings.TrimSpace(meta[k])
		v = strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == 0 {
				return ' '
			}
			return r
		}, v)
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if utf8.RuneCountInString(v) > 80 {
			rs := []rune(v)
			v = string(rs[:80])
		}
		out[k] = v
		if len(out) >= 12 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// InspectShareFolder inspects a local directory to suggest title, category, cover image path, and metadata hints.
func InspectShareFolder(localPath string) (*FolderInspectionDTO, error) {
	cleanRoot, err := filepath.Abs(strings.TrimSpace(localPath))
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return nil, errors.New("указанный путь не является папкой")
	}

	title := filepath.Base(cleanRoot)
	const maxInspectFiles = 4000
	files := make([]ShareFileEntry, 0, 64)
	var totalBytes int64
	var bestCoverPath string
	var bestCoverRank int

	_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if len(files) >= maxInspectFiles {
			return filepath.SkipAll
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if name == ".ducke.p2p.state" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(cleanRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		files = append(files, ShareFileEntry{RelPath: relSlash, Size: fi.Size()})
		totalBytes += fi.Size()

		ext := strings.ToLower(filepath.Ext(name))
		if coverExts[ext] && fi.Size() > 0 && fi.Size() <= maxRawCoverBytes {
			base := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
			if score, ok := coverBaseName[base]; ok {
				rank := score
				if !strings.Contains(relSlash, "/") {
					rank += 20 // prefer root folder covers
				}
				if rank > bestCoverRank {
					bestCoverRank = rank
					bestCoverPath = p
				}
			}
		}
		return nil
	})

	cat := InferShareCategory("", 0, nil, files)
	meta := extractMetaHints(title, cat, files)

	return &FolderInspectionDTO{
		Title:              title,
		SuggestedCategory:  cat,
		SuggestedCoverPath: bestCoverPath,
		SuggestedMeta:      meta,
		FileCount:          len(files),
		TotalBytes:         totalBytes,
	}, nil
}

func extractMetaHints(title, category string, files []ShareFileEntry) map[string]string {
	meta := make(map[string]string)
	lowerTitle := strings.ToLower(title)

	if m := yearHintRe.FindString(title); m != "" {
		meta["year"] = m
	}

	switch category {
	case ShareCategoryVideo:
		videoCount := 0
		for _, f := range files {
			ext := strings.ToLower(filepath.Ext(f.RelPath))
			if ext == ".mkv" || ext == ".mp4" || ext == ".avi" || ext == ".mov" || ext == ".m4v" || ext == ".webm" {
				videoCount++
			}
		}
		switch {
		case containsAny(lowerTitle, "anime", "аниме"):
			meta["subcategory"] = "Аниме"
		case containsAny(lowerTitle, "season", "сезон", "серия", "s01", "s02", "s03", "s1e", "s2e") || videoCount >= 3:
			meta["subcategory"] = "Сериалы"
		default:
			meta["subcategory"] = "Фильмы"
		}
		switch {
		case containsAny(lowerTitle, "bdremux", "remux"):
			meta["quality"] = "BDRemux"
		case containsAny(lowerTitle, "2160p", "4k", "uhd"):
			meta["quality"] = "4K"
		case containsAny(lowerTitle, "1080p", "fhd"):
			meta["quality"] = "1080p"
		case containsAny(lowerTitle, "720p"):
			meta["quality"] = "720p"
		case containsAny(lowerTitle, "web-dl", "webdl"):
			meta["quality"] = "WEB-DL"
		}
		if ext := dominantExt(files, ".mkv", ".mp4", ".avi", ".mov", ".webm"); ext != "" {
			meta["format"] = strings.ToUpper(strings.TrimPrefix(ext, "."))
		}

	case ShareCategoryMusic:
		if containsAny(lowerTitle, "ost", "soundtrack", "саундтрек") {
			meta["subcategory"] = "Саундтреки (OST)"
		} else {
			meta["subcategory"] = "Альбомы"
		}
		if ext := dominantExt(files, ".flac", ".mp3", ".wav", ".opus", ".ogg", ".m4a", ".alac", ".aac"); ext != "" {
			meta["format"] = strings.ToUpper(strings.TrimPrefix(ext, "."))
		}

	case ShareCategoryBooks:
		if hasAnyExt(files, ".cbz", ".cbr") {
			meta["subcategory"] = "Комиксы и манга"
		}
		if ext := dominantExt(files, ".pdf", ".epub", ".fb2", ".djvu", ".mobi", ".azw3", ".cbz", ".cbr"); ext != "" {
			meta["format"] = strings.ToUpper(strings.TrimPrefix(ext, "."))
		}

	case ShareCategoryMods:
		if containsAny(lowerTitle, "русификатор", "rus", "localization", "перевод") {
			meta["subcategory"] = "Русификаторы"
		}

	case ShareCategorySoftware:
		if containsAny(lowerTitle, "portable", "портатив") {
			meta["softwareType"] = "Portable"
		} else if hasAnyExt(files, ".msi", ".msix", ".exe", ".dmg", ".pkg", ".deb", ".rpm") {
			for _, f := range files {
				lb := strings.ToLower(filepath.Base(f.RelPath))
				if strings.Contains(lb, "setup") || strings.Contains(lb, "install") || strings.HasSuffix(lb, ".msi") {
					meta["softwareType"] = "Установщик"
					break
				}
			}
		}
		switch {
		case hasAnyExt(files, ".dmg", ".pkg") || containsAny(lowerTitle, "macos", "mac os"):
			meta["platform"] = "macOS"
		case hasAnyExt(files, ".deb", ".rpm", ".appimage") || containsAny(lowerTitle, "linux"):
			meta["platform"] = "Linux"
		case hasAnyExt(files, ".exe", ".msi", ".msix") || containsAny(lowerTitle, "windows", "win64", "win32"):
			meta["platform"] = "Windows"
		}
		if containsAny(lowerTitle, "x64", "amd64", "64-bit", "win64") {
			meta["arch"] = "x64"
		} else if containsAny(lowerTitle, "arm64", "aarch64") {
			meta["arch"] = "ARM64"
		}
	}

	return CleanShareMeta(meta)
}

func dominantExt(files []ShareFileEntry, candidates ...string) string {
	allowed := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		allowed[c] = true
	}
	counts := make(map[string]int)
	bestExt := ""
	bestCount := 0
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.RelPath))
		if !allowed[ext] {
			continue
		}
		counts[ext]++
		if counts[ext] > bestCount {
			bestCount = counts[ext]
			bestExt = ext
		}
	}
	return bestExt
}

func hasAnyExt(files []ShareFileEntry, exts ...string) bool {
	set := make(map[string]bool, len(exts))
	for _, e := range exts {
		set[e] = true
	}
	for _, f := range files {
		if set[strings.ToLower(filepath.Ext(f.RelPath))] {
			return true
		}
	}
	return false
}

// PrepareCoverBytes validates a cover image and auto-compresses it to JPEG <= MaxCoverImageBytes when oversized.
func PrepareCoverBytes(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("пустое изображение обложки")
	}
	if len(raw) > maxRawCoverBytes {
		return nil, fmt.Errorf("изображение слишком большое (макс. %d МБ)", maxRawCoverBytes>>20)
	}
	if _, err := ValidateSafeImageBytes(raw); err != nil {
		return nil, err
	}
	if len(raw) <= MaxCoverImageBytes {
		out, _, err := SanitizeImageForSend(raw)
		return out, err
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("не удалось декодировать изображение для сжатия: %w", err)
	}

	for _, maxDim := range []int{1000, 720} {
		scaled := resizeFitImage(src, maxDim)
		for _, q := range []int{84, 72, 60} {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			if buf.Len() <= MaxCoverImageBytes {
				cleaned, _, err := SanitizeImageForSend(buf.Bytes())
				return cleaned, err
			}
		}
	}
	return nil, errors.New("не удалось сжать обложку до 512 КБ")
}

func resizeFitImage(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if sw <= maxDim && sh <= maxDim {
		dst := image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst
	}
	var dw, dh int
	if sw >= sh {
		dw = maxDim
		dh = max(1, (sh*maxDim)/sw)
	} else {
		dh = maxDim
		dw = max(1, (sw*maxDim)/sh)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(dh) - 0.5
		y0 := int(sy)
		if y0 < 0 {
			y0 = 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}
		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dw) - 0.5
			x0 := int(sx)
			if x0 < 0 {
				x0 = 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}
			r00, g00, b00, a00 := src.At(b.Min.X+x0, b.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(b.Min.X+x1, b.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(b.Min.X+x0, b.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(b.Min.X+x1, b.Min.Y+y1).RGBA()

			lerp := func(c00, c10, c01, c11 uint32) uint8 {
				top := float64(c00)*(1-fx) + float64(c10)*fx
				bot := float64(c01)*(1-fx) + float64(c11)*fx
				val := (top*(1-fy) + bot*fy) / 257.0
				if val < 0 {
					return 0
				}
				if val > 255 {
					return 255
				}
				return uint8(val + 0.5)
			}

			i := dst.PixOffset(x, y)
			dst.Pix[i] = lerp(r00, r10, r01, r11)
			dst.Pix[i+1] = lerp(g00, g10, g01, g11)
			dst.Pix[i+2] = lerp(b00, b10, b01, b11)
			dst.Pix[i+3] = lerp(a00, a10, a01, a11)
		}
	}
	return dst
}

// DecodeImageDataURL decodes a base64 data URL (png/jpeg/webp) bounded to maxRawCoverBytes.
func DecodeImageDataURL(dataURL string) ([]byte, error) {
	s := strings.TrimSpace(dataURL)
	if !strings.HasPrefix(s, "data:image/") {
		return nil, errors.New("некорректный формат data URL изображения")
	}
	comma := strings.IndexByte(s, ',')
	if comma <= 0 {
		return nil, errors.New("некорректный data URL изображения")
	}
	header := strings.ToLower(s[:comma])
	if !strings.HasSuffix(header, ";base64") {
		return nil, errors.New("поддерживается только base64 data URL")
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	switch mime {
	case "image/png", "image/jpeg", "image/jpg", "image/webp":
	default:
		return nil, errors.New("неподдерживаемый тип изображения")
	}
	payload := s[comma+1:]
	if len(payload) > (maxRawCoverBytes*4)/3+1024 {
		return nil, errors.New("изображение слишком большое")
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, errors.New("ошибка декодирования изображения")
	}
	if len(raw) > maxRawCoverBytes {
		return nil, errors.New("изображение слишком большое")
	}
	return raw, nil
}

// isAllowedCoverHost strictly allowlists HTTPS cover CDNs to prevent SSRF.
func isAllowedCoverHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	switch h {
	case "static.tvmaze.com",
		"covers.openlibrary.org",
		"cdn.akamai.steamstatic.com",
		"shared.akamai.steamstatic.com",
		"shared.fastly.steamstatic.com":
		return true
	}
	return strings.HasSuffix(h, ".mzstatic.com") && len(h) > len(".mzstatic.com")
}

// isAllowedMediaSearchHost strictly allowlists HTTPS metadata search API hosts to prevent SSRF.
func isAllowedMediaSearchHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	switch h {
	case "itunes.apple.com", "api.tvmaze.com", "openlibrary.org":
		return true
	}
	return false
}

func newSafeExternalHTTPClient(timeout time.Duration, hostCheck func(string) bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("слишком много перенаправлений")
			}
			if req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || !hostCheck(req.URL.Hostname()) {
				return errors.New("перенаправление на запрещённый адрес")
			}
			return nil
		},
	}
}

// DownloadCoverFromURL safely downloads a cover image from an allowlisted HTTPS host and compresses it.
func DownloadCoverFromURL(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !isAllowedCoverHost(u.Hostname()) {
		return nil, errors.New("источник обложки не поддерживается")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Ducke/1.3")
	client := newSafeExternalHTTPClient(8*time.Second, isAllowedCoverHost)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ошибка загрузки обложки: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadCover+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownloadCover {
		return nil, errors.New("загруженная обложка превышает лимит размера")
	}
	return PrepareCoverBytes(data)
}

// SearchMediaForShare queries keyless public APIs for video (iTunes + TVMaze), music (iTunes), or books (OpenLibrary).
func SearchMediaForShare(ctx context.Context, category, query string) ([]MediaSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []MediaSearchResult{}, nil
	}
	cCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	client := newSafeExternalHTTPClient(6*time.Second, isAllowedMediaSearchHost)

	switch NormalizeShareCategory(category) {
	case ShareCategoryVideo:
		var (
			wg      sync.WaitGroup
			movies  []MediaSearchResult
			series  []MediaSearchResult
			movieEr error
			serEr   error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			movies, movieEr = searchITunesMovies(cCtx, client, q)
		}()
		go func() {
			defer wg.Done()
			series, serEr = searchTVMazeShows(cCtx, client, q)
		}()
		wg.Wait()
		out := make([]MediaSearchResult, 0, 8)
		for i := 0; i < len(movies) || i < len(series); i++ {
			if i < len(movies) && len(out) < 8 {
				out = append(out, movies[i])
			}
			if i < len(series) && len(out) < 8 {
				out = append(out, series[i])
			}
		}
		if len(out) == 0 && movieEr != nil && serEr != nil {
			return []MediaSearchResult{}, movieEr
		}
		return out, nil

	case ShareCategoryMusic:
		return searchITunesMusic(cCtx, client, q)

	case ShareCategoryBooks:
		return searchOpenLibraryBooks(cCtx, client, q)

	default:
		return []MediaSearchResult{}, nil
	}
}

func fetchJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Ducke/1.3")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}

func searchITunesMovies(ctx context.Context, client *http.Client, query string) ([]MediaSearchResult, error) {
	endpoint := "https://itunes.apple.com/search?media=movie&limit=5&term=" + url.QueryEscape(query)
	var payload struct {
		Results []struct {
			TrackName        string `json:"trackName"`
			ArtistName       string `json:"artistName"`
			ReleaseDate      string `json:"releaseDate"`
			ArtworkUrl100    string `json:"artworkUrl100"`
			ShortDescription string `json:"shortDescription"`
			LongDescription  string `json:"longDescription"`
		} `json:"results"`
	}
	if err := fetchJSON(ctx, client, endpoint, &payload); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.TrackName == "" {
			continue
		}
		year := ""
		if len(r.ReleaseDate) >= 4 {
			year = r.ReleaseDate[:4]
		}
		cover := strings.Replace(r.ArtworkUrl100, "100x100bb", "600x600bb", 1)
		desc := strings.TrimSpace(r.ShortDescription)
		if desc == "" {
			desc = strings.TrimSpace(r.LongDescription)
		}
		meta := map[string]string{"subcategory": "Фильмы"}
		if year != "" {
			meta["year"] = year
		}
		out = append(out, MediaSearchResult{
			Source:      "iTunes",
			Title:       r.TrackName,
			Subtitle:    r.ArtistName,
			Year:        year,
			CoverURL:    cover,
			Description: desc,
			Meta:        meta,
		})
	}
	return out, nil
}

func searchTVMazeShows(ctx context.Context, client *http.Client, query string) ([]MediaSearchResult, error) {
	endpoint := "https://api.tvmaze.com/search/shows?q=" + url.QueryEscape(query)
	var payload []struct {
		Show struct {
			Name      string `json:"name"`
			Premiered string `json:"premiered"`
			Summary   string `json:"summary"`
			Image     struct {
				Original string `json:"original"`
				Medium   string `json:"medium"`
			} `json:"image"`
		} `json:"show"`
	}
	if err := fetchJSON(ctx, client, endpoint, &payload); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, min(5, len(payload)))
	for _, entry := range payload {
		if entry.Show.Name == "" {
			continue
		}
		year := ""
		if len(entry.Show.Premiered) >= 4 {
			year = entry.Show.Premiered[:4]
		}
		cover := entry.Show.Image.Original
		if cover == "" {
			cover = entry.Show.Image.Medium
		}
		cover = strings.Replace(cover, "http://", "https://", 1)
		summary := strings.TrimSpace(htmlTagRe.ReplaceAllString(entry.Show.Summary, ""))
		meta := map[string]string{"subcategory": "Сериалы"}
		if year != "" {
			meta["year"] = year
		}
		out = append(out, MediaSearchResult{
			Source:      "TVMaze",
			Title:       entry.Show.Name,
			Subtitle:    "Сериал",
			Year:        year,
			CoverURL:    cover,
			Description: summary,
			Meta:        meta,
		})
		if len(out) >= 5 {
			break
		}
	}
	return out, nil
}

func searchITunesMusic(ctx context.Context, client *http.Client, query string) ([]MediaSearchResult, error) {
	endpoint := "https://itunes.apple.com/search?media=music&entity=album&limit=8&term=" + url.QueryEscape(query)
	var payload struct {
		Results []struct {
			CollectionName string `json:"collectionName"`
			ArtistName     string `json:"artistName"`
			ReleaseDate    string `json:"releaseDate"`
			ArtworkUrl100  string `json:"artworkUrl100"`
		} `json:"results"`
	}
	if err := fetchJSON(ctx, client, endpoint, &payload); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.CollectionName == "" {
			continue
		}
		year := ""
		if len(r.ReleaseDate) >= 4 {
			year = r.ReleaseDate[:4]
		}
		cover := strings.Replace(r.ArtworkUrl100, "100x100bb", "600x600bb", 1)
		meta := map[string]string{"subcategory": "Альбомы"}
		if r.ArtistName != "" {
			meta["artist"] = r.ArtistName
		}
		if year != "" {
			meta["year"] = year
		}
		out = append(out, MediaSearchResult{
			Source:   "iTunes",
			Title:    r.CollectionName,
			Subtitle: r.ArtistName,
			Year:     year,
			CoverURL: cover,
			Meta:     meta,
		})
	}
	return out, nil
}

func searchOpenLibraryBooks(ctx context.Context, client *http.Client, query string) ([]MediaSearchResult, error) {
	endpoint := "https://openlibrary.org/search.json?limit=8&fields=title,author_name,first_publish_year,cover_i&q=" + url.QueryEscape(query)
	var payload struct {
		Docs []struct {
			Title            string   `json:"title"`
			AuthorName       []string `json:"author_name"`
			FirstPublishYear int      `json:"first_publish_year"`
			CoverI           int      `json:"cover_i"`
		} `json:"docs"`
	}
	if err := fetchJSON(ctx, client, endpoint, &payload); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, len(payload.Docs))
	for _, d := range payload.Docs {
		if d.Title == "" {
			continue
		}
		author := ""
		if len(d.AuthorName) > 0 {
			author = d.AuthorName[0]
		}
		year := ""
		if d.FirstPublishYear > 0 {
			year = strconv.Itoa(d.FirstPublishYear)
		}
		cover := ""
		if d.CoverI > 0 {
			cover = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-L.jpg", d.CoverI)
		}
		meta := map[string]string{}
		if author != "" {
			meta["author"] = author
		}
		if year != "" {
			meta["year"] = year
		}
		out = append(out, MediaSearchResult{
			Source:   "OpenLibrary",
			Title:    d.Title,
			Subtitle: author,
			Year:     year,
			CoverURL: cover,
			Meta:     meta,
		})
	}
	return out, nil
}
