package database

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

const (
	MetadataExportFormat  = "ducke-metadata"
	MetadataExportVersion = 1
)

// MetadataTitleMapping maps normalized game titles to a Steam/SGDB AppID.
type MetadataTitleMapping struct {
	CanonicalKey string `json:"canonicalKey,omitempty"`
	SearchTitle  string `json:"searchTitle,omitempty"`
	CleanTitle   string `json:"cleanTitle,omitempty"`
	AppID        int    `json:"appId"`
}

// MetadataExportBundle is the portable archive payload for Ducke metadata cache & title links.
type MetadataExportBundle struct {
	Format     string                 `json:"format"`
	Version    int                    `json:"version"`
	ExportedAt int64                  `json:"exportedAt"`
	Metadata   []SteamMetadata        `json:"metadata"`
	Mappings   []MetadataTitleMapping `json:"mappings"`
}

// MetadataExportResult describes the result of exporting the metadata database.
type MetadataExportResult struct {
	Cancelled     bool   `json:"cancelled"`
	FilePath      string `json:"filePath"`
	MetadataCount int    `json:"metadataCount"`
	MappingCount  int    `json:"mappingCount"`
	FileSizeBytes int64  `json:"fileSizeBytes"`
}

// MetadataImportResult describes the result of importing a metadata database bundle.
type MetadataImportResult struct {
	Cancelled     bool   `json:"cancelled"`
	FilePath      string `json:"filePath"`
	MetadataCount int    `json:"metadataCount"`
	LinkedGames   int    `json:"linkedGames"`
}

// ExportMetadataBundle reads all cached Steam/SGDB metadata records and deduplicated title mappings.
func (d *Database) ExportMetadataBundle() (*MetadataExportBundle, error) {
	if d == nil || d.db == nil {
		return nil, errors.New("база данных не инициализирована")
	}

	bundle := &MetadataExportBundle{
		Format:     MetadataExportFormat,
		Version:    MetadataExportVersion,
		ExportedAt: time.Now().Unix(),
		Metadata:   make([]SteamMetadata, 0),
		Mappings:   make([]MetadataTitleMapping, 0),
	}

	rows, err := d.db.Query(`
		SELECT
			appid,
			COALESCE(title, ''),
			COALESCE(short_description, ''),
			COALESCE(detailed_description, ''),
			COALESCE(header_image, ''),
			COALESCE(capsule_image, ''),
			COALESCE(background_image, ''),
			COALESCE(icon_url, ''),
			COALESCE(screenshots, '[]'),
			COALESCE(movies, '[]'),
			COALESCE(genres, '[]'),
			COALESCE(tags, '[]'),
			COALESCE(developers, '[]'),
			COALESCE(publishers, '[]'),
			COALESCE(release_date, ''),
			COALESCE(controller_support, ''),
			COALESCE(pc_requirements, ''),
			COALESCE(metacritic_score, 0),
			COALESCE(review_score_desc, ''),
			COALESCE(review_percent, 0),
			COALESCE(total_reviews, 0),
			COALESCE(total_positive, 0),
			COALESCE(cached_at, 0)
		FROM steam_metadata
		ORDER BY appid ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var m SteamMetadata
		var screenshotsJSON, moviesJSON, genresJSON, tagsJSON, devsJSON, pubsJSON string
		if err := rows.Scan(
			&m.AppID, &m.Title, &m.ShortDescription, &m.DetailedDescription,
			&m.HeaderImage, &m.CapsuleImage, &m.BackgroundImage, &m.IconURL,
			&screenshotsJSON, &moviesJSON, &genresJSON, &tagsJSON, &devsJSON, &pubsJSON,
			&m.ReleaseDate, &m.ControllerSupport, &m.PCRequirements, &m.MetacriticScore,
			&m.ReviewScoreDesc, &m.ReviewPercent, &m.TotalReviews, &m.TotalPositive,
			&m.CachedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(screenshotsJSON), &m.Screenshots)
		_ = json.Unmarshal([]byte(moviesJSON), &m.Movies)
		_ = json.Unmarshal([]byte(genresJSON), &m.Genres)
		_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
		_ = json.Unmarshal([]byte(devsJSON), &m.Developers)
		_ = json.Unmarshal([]byte(pubsJSON), &m.Publishers)
		bundle.Metadata = append(bundle.Metadata, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	mapRows, err := d.db.Query(`
		SELECT COALESCE(canonical_key, ''), COALESCE(search_title, ''), COALESCE(clean_title, ''), steam_appid
		FROM games
		WHERE steam_appid != 0
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer mapRows.Close()

	seen := make(map[string]struct{})
	for mapRows.Next() {
		var mp MetadataTitleMapping
		if err := mapRows.Scan(&mp.CanonicalKey, &mp.SearchTitle, &mp.CleanTitle, &mp.AppID); err != nil {
			return nil, err
		}
		mp.CanonicalKey = strings.TrimSpace(mp.CanonicalKey)
		mp.SearchTitle = strings.TrimSpace(mp.SearchTitle)
		mp.CleanTitle = strings.TrimSpace(mp.CleanTitle)
		if mp.CanonicalKey == "" && mp.CleanTitle != "" {
			mp.CanonicalKey = remote.CleanCanonicalKey(mp.CleanTitle)
		}
		if mp.CanonicalKey == "" && mp.SearchTitle == "" && mp.CleanTitle == "" {
			continue
		}
		dedupeKey := strings.ToLower(mp.CanonicalKey + "|" + mp.SearchTitle + "|" + mp.CleanTitle)
		if _, exists := seen[dedupeKey]; exists {
			continue
		}
		seen[dedupeKey] = struct{}{}
		bundle.Mappings = append(bundle.Mappings, mp)
	}
	if err := mapRows.Err(); err != nil {
		return nil, err
	}

	return bundle, nil
}

// ImportMetadataBundle merges metadata records non-destructively and links matching unsynced games.
func (d *Database) ImportMetadataBundle(bundle *MetadataExportBundle) (metadataImported int, linkedGames int, err error) {
	if d == nil || d.db == nil {
		return 0, 0, errors.New("база данных не инициализирована")
	}
	if bundle == nil {
		return 0, 0, errors.New("пустой файл импорта")
	}
	if bundle.Format != "" && bundle.Format != MetadataExportFormat {
		return 0, 0, errors.New("файл не является базой метаданных Ducke")
	}
	if len(bundle.Metadata) == 0 && len(bundle.Mappings) == 0 {
		return 0, 0, errors.New("файл не содержит записей метаданных")
	}

	d.writeMu.Lock()
	tx, err := d.db.Begin()
	if err != nil {
		d.writeMu.Unlock()
		return 0, 0, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	upsertStmt, err := tx.Prepare(`
		INSERT INTO steam_metadata (
			appid, title, short_description, detailed_description, header_image, capsule_image,
			background_image, icon_url, screenshots, movies, genres, tags, developers, publishers, release_date,
			controller_support, pc_requirements, metacritic_score,
			review_score_desc, review_percent, total_reviews, total_positive, cached_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(appid) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE steam_metadata.title END,
			short_description = CASE WHEN excluded.short_description != '' THEN excluded.short_description ELSE steam_metadata.short_description END,
			detailed_description = CASE WHEN excluded.detailed_description != '' THEN excluded.detailed_description ELSE steam_metadata.detailed_description END,
			header_image = CASE WHEN excluded.header_image != '' THEN excluded.header_image ELSE steam_metadata.header_image END,
			capsule_image = CASE WHEN excluded.capsule_image != '' THEN excluded.capsule_image ELSE steam_metadata.capsule_image END,
			background_image = CASE WHEN excluded.background_image != '' THEN excluded.background_image ELSE steam_metadata.background_image END,
			icon_url = CASE WHEN excluded.icon_url != '' THEN excluded.icon_url ELSE steam_metadata.icon_url END,
			screenshots = CASE WHEN excluded.screenshots != '[]' AND excluded.screenshots != '' THEN excluded.screenshots ELSE steam_metadata.screenshots END,
			movies = CASE WHEN excluded.movies != '[]' AND excluded.movies != '' THEN excluded.movies ELSE steam_metadata.movies END,
			genres = CASE WHEN excluded.genres != '[]' AND excluded.genres != '' THEN excluded.genres ELSE steam_metadata.genres END,
			tags = CASE WHEN excluded.tags != '[]' AND excluded.tags != '' THEN excluded.tags ELSE steam_metadata.tags END,
			developers = CASE WHEN excluded.developers != '[]' AND excluded.developers != '' THEN excluded.developers ELSE steam_metadata.developers END,
			publishers = CASE WHEN excluded.publishers != '[]' AND excluded.publishers != '' THEN excluded.publishers ELSE steam_metadata.publishers END,
			release_date = CASE WHEN excluded.release_date != '' THEN excluded.release_date ELSE steam_metadata.release_date END,
			controller_support = CASE WHEN excluded.controller_support != '' THEN excluded.controller_support ELSE steam_metadata.controller_support END,
			pc_requirements = CASE WHEN excluded.pc_requirements != '' THEN excluded.pc_requirements ELSE steam_metadata.pc_requirements END,
			metacritic_score = CASE WHEN excluded.metacritic_score > 0 THEN excluded.metacritic_score ELSE steam_metadata.metacritic_score END,
			review_score_desc = CASE WHEN excluded.review_score_desc != '' THEN excluded.review_score_desc ELSE steam_metadata.review_score_desc END,
			review_percent = CASE WHEN excluded.review_percent > 0 THEN excluded.review_percent ELSE steam_metadata.review_percent END,
			total_reviews = CASE WHEN excluded.total_reviews > 0 THEN excluded.total_reviews ELSE steam_metadata.total_reviews END,
			total_positive = CASE WHEN excluded.total_positive > 0 THEN excluded.total_positive ELSE steam_metadata.total_positive END,
			cached_at = CASE WHEN excluded.cached_at > steam_metadata.cached_at THEN excluded.cached_at ELSE steam_metadata.cached_at END
	`)
	if err != nil {
		d.writeMu.Unlock()
		return 0, 0, err
	}
	defer upsertStmt.Close()

	nowUnix := time.Now().Unix()
	knownAppIDs := make(map[int]struct{}, len(bundle.Metadata))

	for _, m := range bundle.Metadata {
		if m.AppID == 0 {
			continue
		}
		screenshotsJSON, _ := json.Marshal(m.Screenshots)
		moviesJSON, _ := json.Marshal(m.Movies)
		genresJSON, _ := json.Marshal(m.Genres)
		tagsJSON, _ := json.Marshal(m.Tags)
		devsJSON, _ := json.Marshal(m.Developers)
		pubsJSON, _ := json.Marshal(m.Publishers)
		cachedAt := m.CachedAt
		if cachedAt <= 0 {
			cachedAt = nowUnix
		}
		if _, err := upsertStmt.Exec(
			m.AppID, m.Title, m.ShortDescription, m.DetailedDescription,
			m.HeaderImage, m.CapsuleImage, m.BackgroundImage, m.IconURL,
			string(screenshotsJSON), string(moviesJSON), string(genresJSON), string(tagsJSON), string(devsJSON), string(pubsJSON),
			m.ReleaseDate, m.ControllerSupport, m.PCRequirements, m.MetacriticScore,
			m.ReviewScoreDesc, m.ReviewPercent, m.TotalReviews, m.TotalPositive,
			cachedAt,
		); err != nil {
			d.writeMu.Unlock()
			return 0, 0, err
		}
		knownAppIDs[m.AppID] = struct{}{}
		metadataImported++
	}

	byCanonical := make(map[string]int, len(bundle.Mappings)+len(bundle.Metadata))
	bySearch := make(map[string]int, len(bundle.Mappings))
	byClean := make(map[string]int, len(bundle.Mappings))

	for _, mp := range bundle.Mappings {
		if mp.AppID == 0 {
			continue
		}
		if ck := strings.ToLower(strings.TrimSpace(mp.CanonicalKey)); ck != "" {
			if _, ok := byCanonical[ck]; !ok {
				byCanonical[ck] = mp.AppID
			}
		}
		if st := strings.ToLower(strings.TrimSpace(mp.SearchTitle)); st != "" {
			if _, ok := bySearch[st]; !ok {
				bySearch[st] = mp.AppID
			}
		}
		if ct := strings.ToLower(strings.TrimSpace(mp.CleanTitle)); ct != "" {
			if _, ok := byClean[ct]; !ok {
				byClean[ct] = mp.AppID
			}
		}
	}

	// Fallback title-based mapping directly from metadata records
	for _, m := range bundle.Metadata {
		if m.AppID == 0 || strings.TrimSpace(m.Title) == "" {
			continue
		}
		if ck := strings.ToLower(strings.TrimSpace(remote.CleanCanonicalKey(m.Title))); ck != "" {
			if _, ok := byCanonical[ck]; !ok {
				byCanonical[ck] = m.AppID
			}
		}
		if ct := strings.ToLower(strings.TrimSpace(m.Title)); ct != "" {
			if _, ok := byClean[ct]; !ok {
				byClean[ct] = m.AppID
			}
		}
	}

	type pendingLink struct {
		gameID int64
		appID  int
	}
	var links []pendingLink

	if len(byCanonical) > 0 || len(bySearch) > 0 || len(byClean) > 0 {
		rows, err := tx.Query(`
			SELECT id, COALESCE(canonical_key, ''), COALESCE(search_title, ''), COALESCE(clean_title, '')
			FROM games
			WHERE steam_appid = 0 OR steam_synced = 0
		`)
		if err != nil {
			d.writeMu.Unlock()
			return 0, 0, err
		}
		for rows.Next() {
			var id int64
			var cKey, sTitle, clean string
			if err := rows.Scan(&id, &cKey, &sTitle, &clean); err != nil {
				rows.Close()
				d.writeMu.Unlock()
				return 0, 0, err
			}
			appID := 0
			if ck := strings.ToLower(strings.TrimSpace(cKey)); ck != "" {
				appID = byCanonical[ck]
			}
			if appID == 0 {
				if st := strings.ToLower(strings.TrimSpace(sTitle)); st != "" {
					appID = bySearch[st]
				}
			}
			if appID == 0 {
				if ct := strings.ToLower(strings.TrimSpace(clean)); ct != "" {
					appID = byClean[ct]
				}
			}
			if appID == 0 && strings.TrimSpace(clean) != "" {
				if ck := strings.ToLower(strings.TrimSpace(remote.CleanCanonicalKey(clean))); ck != "" {
					appID = byCanonical[ck]
				}
			}
			if appID != 0 {
				if _, ok := knownAppIDs[appID]; ok || len(knownAppIDs) == 0 {
					links = append(links, pendingLink{gameID: id, appID: appID})
				} else if len(bundle.Mappings) > 0 {
					links = append(links, pendingLink{gameID: id, appID: appID})
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			d.writeMu.Unlock()
			return 0, 0, err
		}
	}

	if len(links) > 0 {
		updateStmt, err := tx.Prepare(`UPDATE games SET steam_appid = ?, steam_synced = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`)
		if err != nil {
			d.writeMu.Unlock()
			return 0, 0, err
		}
		defer updateStmt.Close()
		for _, lk := range links {
			res, err := updateStmt.Exec(lk.appID, lk.gameID)
			if err != nil {
				d.writeMu.Unlock()
				return 0, 0, err
			}
			if aff, _ := res.RowsAffected(); aff > 0 {
				linkedGames += int(aff)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		d.writeMu.Unlock()
		return 0, 0, err
	}
	tx = nil
	d.writeMu.Unlock()

	// Propagate newly linked metadata across duplicate releases and clear matcher cache
	_, _ = d.SyncDuplicateGamesMetadata()
	d.InvalidateLibraryMatcher()

	return metadataImported, linkedGames, nil
}

// ExportMetadataToFile writes the exported metadata bundle atomically to a .json.gz or .json file.
func (d *Database) ExportMetadataToFile(filePath string) (*MetadataExportResult, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, errors.New("не указан путь к файлу экспорта")
	}
	bundle, err := d.ExportMetadataBundle()
	if err != nil {
		return nil, err
	}

	tmpPath := filePath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("не удалось создать файл экспорта: %w", err)
	}

	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	bw := bufio.NewWriterSize(f, 64*1024)
	useGzip := strings.HasSuffix(strings.ToLower(filePath), ".gz")

	if useGzip {
		gz, err := gzip.NewWriterLevel(bw, gzip.BestSpeed)
		if err != nil {
			cleanup()
			return nil, err
		}
		if err := json.NewEncoder(gz).Encode(bundle); err != nil {
			_ = gz.Close()
			cleanup()
			return nil, err
		}
		if err := gz.Close(); err != nil {
			cleanup()
			return nil, err
		}
	} else {
		if err := json.NewEncoder(bw).Encode(bundle); err != nil {
			cleanup()
			return nil, err
		}
	}

	if err := bw.Flush(); err != nil {
		cleanup()
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	var sizeBytes int64
	if info, err := os.Stat(filePath); err == nil {
		sizeBytes = info.Size()
	}

	return &MetadataExportResult{
		FilePath:      filePath,
		MetadataCount: len(bundle.Metadata),
		MappingCount:  len(bundle.Mappings),
		FileSizeBytes: sizeBytes,
	}, nil
}

// ImportMetadataFromFile reads a .json.gz or .json metadata bundle (auto-detecting gzip) and imports it.
func (d *Database) ImportMetadataFromFile(filePath string) (*MetadataImportResult, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, errors.New("не указан путь к файлу импорта")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть файл: %w", err)
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 64*1024)
	var dec *json.Decoder
	magic, _ := br.Peek(2)
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("ошибка чтения gzip-архива: %w", err)
		}
		defer gz.Close()
		dec = json.NewDecoder(gz)
	} else {
		dec = json.NewDecoder(br)
	}

	var bundle MetadataExportBundle
	if err := dec.Decode(&bundle); err != nil {
		return nil, fmt.Errorf("ошибка разбора JSON: %w", err)
	}

	metaCount, linked, err := d.ImportMetadataBundle(&bundle)
	if err != nil {
		return nil, err
	}

	return &MetadataImportResult{
		FilePath:      filePath,
		MetadataCount: metaCount,
		LinkedGames:   linked,
	}, nil
}
