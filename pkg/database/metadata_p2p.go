package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

// Trust rank hierarchy for metadata provenance.
const (
	TrustRankSteam     = 100
	TrustRankP2PMod    = 60
	TrustRankP2PMember = 30
)

// MetadataProvenance tracks where a metadata record, mapping, review page, or image originated.
type MetadataProvenance struct {
	Source    string `json:"source"`              // "steam" | "sgdb" | "p2p_mod" | "p2p_member"
	PeerID    string `json:"peerId,omitempty"`    // empty for direct Steam/SGDB
	RoomID    string `json:"roomId,omitempty"`    // empty for direct Steam/SGDB
	TrustRank int    `json:"trustRank"`           // 100 / 60 / 30
}

// ImageCacheRecord represents a row in steam_image_cache.
type ImageCacheRecord struct {
	URLKey         string `json:"urlKey"`
	ContentHash    string `json:"contentHash"`
	MimeType       string `json:"mimeType"`
	SizeBytes      int64  `json:"sizeBytes"`
	AppID          int    `json:"appId"`
	AssetKind      string `json:"assetKind"`
	Source         string `json:"source"`
	SourcePeerID   string `json:"sourcePeerId"`
	TrustRank      int    `json:"trustRank"`
	CreatedAt      int64  `json:"createdAt"`
	LastAccessedAt int64  `json:"lastAccessedAt"`
}

// ImageCacheDBStats summarizes steam_image_cache usage.
type ImageCacheDBStats struct {
	FileCount  int   `json:"fileCount"`
	TotalBytes int64 `json:"totalBytes"`
	P2PCount   int   `json:"p2pCount"`
}

// PurgePeerReport summarizes records removed when rolling back a banned peer's metadata.
type PurgePeerReport struct {
	MetadataDeleted int      `json:"metadataDeleted"`
	MappingsDeleted int      `json:"mappingsDeleted"`
	ReviewsDeleted  int      `json:"reviewsDeleted"`
	ImagesDeleted   int      `json:"imagesDeleted"`
	GamesReset      int      `json:"gamesReset"`
	OrphanedHashes  []string `json:"orphanedHashes"`
}

func isRichSteamMetadata(shortDesc, detailedDesc, headerImg, capsuleImg, genres, screenshots string, appID int) bool {
	if strings.TrimSpace(shortDesc) != "" || strings.TrimSpace(detailedDesc) != "" {
		return true
	}
	if (strings.TrimSpace(genres) != "" && genres != "[]" && genres != "null") ||
		(strings.TrimSpace(screenshots) != "" && screenshots != "[]" && screenshots != "null") {
		return true
	}
	if appID < 0 && (strings.TrimSpace(headerImg) != "" || strings.TrimSpace(capsuleImg) != "") {
		return true
	}
	return false
}

// UpsertSteamMetadataWithTrust merges metadata respecting the provenance trust hierarchy.
// Returns applied=true if the record was inserted or updated.
func (d *Database) UpsertSteamMetadataWithTrust(meta SteamMetadata, prov MetadataProvenance) (bool, error) {
	if d == nil || d.db == nil || meta.AppID == 0 {
		return false, nil
	}
	if prov.TrustRank <= 0 {
		prov.TrustRank = TrustRankP2PMember
	}
	if prov.Source == "" {
		if prov.TrustRank >= TrustRankSteam {
			if meta.AppID < 0 {
				prov.Source = "sgdb"
			} else {
				prov.Source = "steam"
			}
		} else if prov.TrustRank >= TrustRankP2PMod {
			prov.Source = "p2p_mod"
		} else {
			prov.Source = "p2p_member"
		}
	}

	var applied bool
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		var (
			existingRank        int
			existingCachedAt    int64
			existingShort       string
			existingDetailed    string
			existingHeader      string
			existingCapsule     string
			existingGenres      string
			existingScreenshots string
		)
		scanErr := d.db.QueryRow(`
			SELECT COALESCE(trust_rank, 100), COALESCE(cached_at, 0),
			       COALESCE(short_description, ''), COALESCE(detailed_description, ''),
			       COALESCE(header_image, ''), COALESCE(capsule_image, ''),
			       COALESCE(genres, '[]'), COALESCE(screenshots, '[]')
			FROM steam_metadata WHERE appid = ?
		`, meta.AppID).Scan(
			&existingRank, &existingCachedAt,
			&existingShort, &existingDetailed,
			&existingHeader, &existingCapsule,
			&existingGenres, &existingScreenshots,
		)

		exists := scanErr == nil
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}

		if exists {
			existingRich := isRichSteamMetadata(existingShort, existingDetailed, existingHeader, existingCapsule, existingGenres, existingScreenshots, meta.AppID)
			if existingRich && existingRank > prov.TrustRank {
				applied = false
				return nil
			}
			if existingRich && existingRank == prov.TrustRank && meta.CachedAt > 0 && existingCachedAt > 0 && meta.CachedAt < existingCachedAt {
				applied = false
				return nil
			}
		}

		screenshotsJSON, _ := json.Marshal(meta.Screenshots)
		moviesJSON, _ := json.Marshal(meta.Movies)
		genresJSON, _ := json.Marshal(meta.Genres)
		tagsJSON, _ := json.Marshal(meta.Tags)
		devsJSON, _ := json.Marshal(meta.Developers)
		pubsJSON, _ := json.Marshal(meta.Publishers)

		cachedAt := meta.CachedAt
		if cachedAt <= 0 {
			cachedAt = time.Now().Unix()
		}

		_, execErr := d.db.Exec(`
			INSERT INTO steam_metadata (
				appid, title, short_description, detailed_description, header_image, capsule_image,
				background_image, icon_url, screenshots, movies, genres, tags, developers, publishers, release_date,
				controller_support, pc_requirements, metacritic_score,
				review_score_desc, review_percent, total_reviews, total_positive, cached_at,
				source, source_peer_id, source_room_id, trust_rank
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
				cached_at = CASE WHEN excluded.cached_at > steam_metadata.cached_at THEN excluded.cached_at ELSE steam_metadata.cached_at END,
				source = excluded.source,
				source_peer_id = excluded.source_peer_id,
				source_room_id = excluded.source_room_id,
				trust_rank = excluded.trust_rank
		`,
			meta.AppID, meta.Title, meta.ShortDescription, meta.DetailedDescription,
			meta.HeaderImage, meta.CapsuleImage, meta.BackgroundImage, meta.IconURL,
			string(screenshotsJSON), string(moviesJSON), string(genresJSON), string(tagsJSON), string(devsJSON), string(pubsJSON),
			meta.ReleaseDate, meta.ControllerSupport, meta.PCRequirements, meta.MetacriticScore,
			meta.ReviewScoreDesc, meta.ReviewPercent, meta.TotalReviews, meta.TotalPositive,
			cachedAt, prov.Source, prov.PeerID, prov.RoomID, prov.TrustRank,
		)
		if execErr == nil {
			applied = true
		}
		return execErr
	}, 3)
	return applied, err
}

// UpsertTitleMappingWithTrust saves a canonical title -> AppID mapping honoring trust rank.
func (d *Database) UpsertTitleMappingWithTrust(mp MetadataTitleMapping, prov MetadataProvenance) (bool, error) {
	if d == nil || d.db == nil || mp.AppID == 0 {
		return false, nil
	}
	canonical := strings.ToLower(strings.TrimSpace(mp.CanonicalKey))
	if canonical == "" && strings.TrimSpace(mp.CleanTitle) != "" {
		canonical = strings.ToLower(strings.TrimSpace(remote.CleanCanonicalKey(mp.CleanTitle)))
	}
	if canonical == "" && strings.TrimSpace(mp.SearchTitle) != "" {
		canonical = strings.ToLower(strings.TrimSpace(remote.CleanCanonicalKey(mp.SearchTitle)))
	}
	if canonical == "" {
		return false, nil
	}
	if prov.TrustRank <= 0 {
		prov.TrustRank = TrustRankP2PMember
	}
	if prov.Source == "" {
		if prov.TrustRank >= TrustRankSteam {
			prov.Source = "steam"
		} else if prov.TrustRank >= TrustRankP2PMod {
			prov.Source = "p2p_mod"
		} else {
			prov.Source = "p2p_member"
		}
	}

	var applied bool
	now := time.Now().Unix()
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		var existingRank int
		scanErr := d.db.QueryRow(`SELECT COALESCE(trust_rank, 100) FROM metadata_title_mappings WHERE canonical_key = ?`, canonical).Scan(&existingRank)
		if scanErr == nil && existingRank > prov.TrustRank {
			applied = false
			return nil
		}
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}

		_, execErr := d.db.Exec(`
			INSERT INTO metadata_title_mappings (
				canonical_key, search_title, clean_title, appid,
				source, source_peer_id, source_room_id, trust_rank, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(canonical_key) DO UPDATE SET
				search_title = CASE WHEN excluded.search_title != '' THEN excluded.search_title ELSE metadata_title_mappings.search_title END,
				clean_title = CASE WHEN excluded.clean_title != '' THEN excluded.clean_title ELSE metadata_title_mappings.clean_title END,
				appid = excluded.appid,
				source = excluded.source,
				source_peer_id = excluded.source_peer_id,
				source_room_id = excluded.source_room_id,
				trust_rank = excluded.trust_rank,
				updated_at = excluded.updated_at
		`, canonical, strings.TrimSpace(mp.SearchTitle), strings.TrimSpace(mp.CleanTitle), mp.AppID,
			prov.Source, prov.PeerID, prov.RoomID, prov.TrustRank, now)
		if execErr == nil {
			applied = true
		}
		return execErr
	}, 3)
	return applied, err
}

// LinkUnsyncedGamesByMapping attaches an AppID to unsynced local games matching the mapping.
func (d *Database) LinkUnsyncedGamesByMapping(mp MetadataTitleMapping) (int64, error) {
	if d == nil || d.db == nil || mp.AppID == 0 {
		return 0, nil
	}
	canonical := strings.ToLower(strings.TrimSpace(mp.CanonicalKey))
	search := strings.ToLower(strings.TrimSpace(mp.SearchTitle))
	clean := strings.ToLower(strings.TrimSpace(mp.CleanTitle))
	if canonical == "" && search == "" && clean == "" {
		return 0, nil
	}

	var affected int64
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		var clauses []string
		var args []any
		args = append(args, mp.AppID)
		if canonical != "" {
			clauses = append(clauses, "LOWER(canonical_key) = ?")
			args = append(args, canonical)
		}
		if search != "" {
			clauses = append(clauses, "LOWER(search_title) = ?")
			args = append(args, search)
		}
		if clean != "" {
			clauses = append(clauses, "LOWER(clean_title) = ?")
			args = append(args, clean)
		}
		query := fmt.Sprintf(`
			UPDATE games
			SET steam_appid = ?, steam_synced = 1, updated_at = CURRENT_TIMESTAMP
			WHERE (steam_appid = 0 OR steam_synced = 0) AND (%s)
		`, strings.Join(clauses, " OR "))
		res, execErr := d.db.Exec(query, args...)
		if execErr != nil {
			return execErr
		}
		affected, _ = res.RowsAffected()
		return nil
	}, 3)
	return affected, err
}

// LookupTitleMapping looks up a cached AppID by canonical key or search title.
func (d *Database) LookupTitleMapping(canonicalKey, searchTitle string) (int, bool) {
	if d == nil || d.db == nil {
		return 0, false
	}
	ck := strings.ToLower(strings.TrimSpace(canonicalKey))
	st := strings.ToLower(strings.TrimSpace(searchTitle))

	var appID int
	if ck != "" {
		err := d.db.QueryRow(`SELECT appid FROM metadata_title_mappings WHERE canonical_key = ? LIMIT 1`, ck).Scan(&appID)
		if err == nil && appID != 0 {
			return appID, true
		}
		err = d.db.QueryRow(`SELECT steam_appid FROM games WHERE LOWER(canonical_key) = ? AND steam_appid != 0 LIMIT 1`, ck).Scan(&appID)
		if err == nil && appID != 0 {
			return appID, true
		}
	}
	if st != "" {
		err := d.db.QueryRow(`SELECT appid FROM metadata_title_mappings WHERE LOWER(search_title) = ? LIMIT 1`, st).Scan(&appID)
		if err == nil && appID != 0 {
			return appID, true
		}
		err = d.db.QueryRow(`SELECT steam_appid FROM games WHERE LOWER(search_title) = ? AND steam_appid != 0 LIMIT 1`, st).Scan(&appID)
		if err == nil && appID != 0 {
			return appID, true
		}
	}
	return 0, false
}

// GetSteamReviewsCache returns cached paginated Steam reviews JSON if not older than maxAgeSec (0 = no age limit).
func (d *Database) GetSteamReviewsCache(cacheKey string, maxAgeSec int64) (string, bool) {
	if d == nil || d.db == nil || cacheKey == "" {
		return "", false
	}
	var payload string
	var cachedAt int64
	err := d.db.QueryRow(`SELECT response_json, cached_at FROM steam_reviews_cache WHERE cache_key = ?`, cacheKey).Scan(&payload, &cachedAt)
	if err != nil || payload == "" {
		return "", false
	}
	if maxAgeSec > 0 && time.Now().Unix()-cachedAt > maxAgeSec {
		return "", false
	}
	return payload, true
}

// SaveSteamReviewsCache persists a paginated Steam reviews response respecting trust rank.
func (d *Database) SaveSteamReviewsCache(cacheKey string, appID int, lang, cursor, responseJSON string, prov MetadataProvenance) (bool, error) {
	if d == nil || d.db == nil || cacheKey == "" || appID <= 0 || responseJSON == "" {
		return false, nil
	}
	if prov.TrustRank <= 0 {
		prov.TrustRank = TrustRankP2PMember
	}
	if prov.Source == "" {
		if prov.TrustRank >= TrustRankSteam {
			prov.Source = "steam"
		} else if prov.TrustRank >= TrustRankP2PMod {
			prov.Source = "p2p_mod"
		} else {
			prov.Source = "p2p_member"
		}
	}
	now := time.Now().Unix()
	var applied bool
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		var existingRank int
		scanErr := d.db.QueryRow(`SELECT COALESCE(trust_rank, 100) FROM steam_reviews_cache WHERE cache_key = ?`, cacheKey).Scan(&existingRank)
		if scanErr == nil && existingRank > prov.TrustRank {
			applied = false
			return nil
		}
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		_, execErr := d.db.Exec(`
			INSERT INTO steam_reviews_cache (
				cache_key, appid, language, cursor, response_json,
				source, source_peer_id, trust_rank, cached_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(cache_key) DO UPDATE SET
				response_json = excluded.response_json,
				source = excluded.source,
				source_peer_id = excluded.source_peer_id,
				trust_rank = excluded.trust_rank,
				cached_at = excluded.cached_at
		`, cacheKey, appID, lang, cursor, responseJSON, prov.Source, prov.PeerID, prov.TrustRank, now)
		if execErr == nil {
			applied = true
		}
		return execErr
	}, 3)
	return applied, err
}

// GetMissingMetadataTargets returns distinct AppIDs and canonical keys from the local catalog
// that are currently missing rich metadata or title mappings.
func (d *Database) GetMissingMetadataTargets(limit int) ([]int, []string, error) {
	if d == nil || d.db == nil {
		return nil, nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	appIDs := make([]int, 0)
	rows, err := d.db.Query(`
		SELECT DISTINCT g.steam_appid
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid
		WHERE g.steam_appid != 0
		  AND (
			s.appid IS NULL
			OR (g.steam_appid > 0 AND COALESCE(s.short_description, '') = '' AND COALESCE(s.detailed_description, '') = '' AND (COALESCE(s.genres, '[]') = '[]' OR s.genres = ''))
			OR (g.steam_appid < 0 AND COALESCE(s.header_image, '') = '' AND COALESCE(s.capsule_image, '') = '')
		  )
		ORDER BY g.id ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil && id != 0 {
			appIDs = append(appIDs, id)
		}
	}
	rows.Close()

	keys := make([]string, 0)
	kRows, err := d.db.Query(`
		SELECT DISTINCT LOWER(TRIM(g.canonical_key))
		FROM games g
		LEFT JOIN metadata_title_mappings m ON LOWER(TRIM(g.canonical_key)) = m.canonical_key
		WHERE g.steam_appid = 0 AND g.steam_synced = 0
		  AND g.canonical_key IS NOT NULL AND TRIM(g.canonical_key) != ''
		  AND m.canonical_key IS NULL
		ORDER BY g.id ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return appIDs, nil, err
	}
	for kRows.Next() {
		var k string
		if kRows.Scan(&k) == nil && k != "" {
			keys = append(keys, k)
		}
	}
	kRows.Close()

	return appIDs, keys, nil
}

// GetAvailableMetadataMatches checks which of the requested AppIDs and canonical keys are available locally as rich metadata.
func (d *Database) GetAvailableMetadataMatches(appIDs []int, canonicalKeys []string) ([]int, []string, error) {
	if d == nil || d.db == nil {
		return nil, nil, nil
	}
	haveAppIDs := make([]int, 0)
	if len(appIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(appIDs)), ",")
		args := make([]any, len(appIDs))
		for i, id := range appIDs {
			args[i] = id
		}
		q := fmt.Sprintf(`
			SELECT appid FROM steam_metadata
			WHERE appid IN (%s)
			  AND (
				(appid > 0 AND (COALESCE(short_description, '') != '' OR COALESCE(detailed_description, '') != '' OR (COALESCE(genres, '[]') != '[]' AND genres != '')))
				OR (appid < 0 AND (COALESCE(header_image, '') != '' OR COALESCE(capsule_image, '') != ''))
			  )
		`, placeholders)
		rows, err := d.db.Query(q, args...)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var id int
			if rows.Scan(&id) == nil {
				haveAppIDs = append(haveAppIDs, id)
			}
		}
		rows.Close()
	}

	haveKeys := make([]string, 0)
	if len(canonicalKeys) > 0 {
		seen := make(map[string]struct{})
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(canonicalKeys)), ",")
		args := make([]any, len(canonicalKeys))
		for i, k := range canonicalKeys {
			args[i] = strings.ToLower(strings.TrimSpace(k))
		}
		q := fmt.Sprintf(`SELECT canonical_key FROM metadata_title_mappings WHERE canonical_key IN (%s)`, placeholders)
		if rows, err := d.db.Query(q, args...); err == nil {
			for rows.Next() {
				var k string
				if rows.Scan(&k) == nil && k != "" {
					seen[k] = struct{}{}
					haveKeys = append(haveKeys, k)
				}
			}
			rows.Close()
		}
		q2 := fmt.Sprintf(`SELECT DISTINCT LOWER(TRIM(canonical_key)) FROM games WHERE steam_appid != 0 AND LOWER(TRIM(canonical_key)) IN (%s)`, placeholders)
		if rows, err := d.db.Query(q2, args...); err == nil {
			for rows.Next() {
				var k string
				if rows.Scan(&k) == nil && k != "" {
					if _, ok := seen[k]; !ok {
						seen[k] = struct{}{}
						haveKeys = append(haveKeys, k)
					}
				}
			}
			rows.Close()
		}
	}

	return haveAppIDs, haveKeys, nil
}

// GetSteamMetadataBatch loads full rich metadata records and title mappings for peer responses.
func (d *Database) GetSteamMetadataBatch(appIDs []int, canonicalKeys []string) ([]SteamMetadata, []MetadataTitleMapping, error) {
	if d == nil || d.db == nil {
		return nil, nil, nil
	}
	mappings := make([]MetadataTitleMapping, 0)
	extraAppIDs := make([]int, 0)

	if len(canonicalKeys) > 0 {
		seenKey := make(map[string]struct{})
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(canonicalKeys)), ",")
		args := make([]any, len(canonicalKeys))
		for i, k := range canonicalKeys {
			args[i] = strings.ToLower(strings.TrimSpace(k))
		}
		q := fmt.Sprintf(`
			SELECT canonical_key, COALESCE(search_title, ''), COALESCE(clean_title, ''), appid
			FROM metadata_title_mappings WHERE canonical_key IN (%s)
		`, placeholders)
		if rows, err := d.db.Query(q, args...); err == nil {
			for rows.Next() {
				var mp MetadataTitleMapping
				if rows.Scan(&mp.CanonicalKey, &mp.SearchTitle, &mp.CleanTitle, &mp.AppID) == nil && mp.AppID != 0 {
					seenKey[mp.CanonicalKey] = struct{}{}
					mappings = append(mappings, mp)
					extraAppIDs = append(extraAppIDs, mp.AppID)
				}
			}
			rows.Close()
		}
		q2 := fmt.Sprintf(`
			SELECT LOWER(TRIM(canonical_key)), COALESCE(search_title, ''), COALESCE(clean_title, ''), steam_appid
			FROM games WHERE steam_appid != 0 AND LOWER(TRIM(canonical_key)) IN (%s)
		`, placeholders)
		if rows, err := d.db.Query(q2, args...); err == nil {
			for rows.Next() {
				var mp MetadataTitleMapping
				if rows.Scan(&mp.CanonicalKey, &mp.SearchTitle, &mp.CleanTitle, &mp.AppID) == nil && mp.AppID != 0 {
					if _, ok := seenKey[mp.CanonicalKey]; !ok {
						seenKey[mp.CanonicalKey] = struct{}{}
						mappings = append(mappings, mp)
						extraAppIDs = append(extraAppIDs, mp.AppID)
					}
				}
			}
			rows.Close()
		}
	}

	// Deduplicate combined AppIDs
	idSet := make(map[int]struct{}, len(appIDs)+len(extraAppIDs))
	combined := make([]int, 0, len(appIDs)+len(extraAppIDs))
	for _, id := range appIDs {
		if id != 0 {
			if _, ok := idSet[id]; !ok {
				idSet[id] = struct{}{}
				combined = append(combined, id)
			}
		}
	}
	for _, id := range extraAppIDs {
		if id != 0 {
			if _, ok := idSet[id]; !ok {
				idSet[id] = struct{}{}
				combined = append(combined, id)
			}
		}
	}

	metas := make([]SteamMetadata, 0, len(combined))
	if len(combined) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(combined)), ",")
		args := make([]any, len(combined))
		for i, id := range combined {
			args[i] = id
		}
		q := fmt.Sprintf(`
			SELECT
				appid, COALESCE(title, ''), COALESCE(short_description, ''), COALESCE(detailed_description, ''),
				COALESCE(header_image, ''), COALESCE(capsule_image, ''), COALESCE(background_image, ''), COALESCE(icon_url, ''),
				COALESCE(screenshots, '[]'), COALESCE(movies, '[]'), COALESCE(genres, '[]'), COALESCE(tags, '[]'),
				COALESCE(developers, '[]'), COALESCE(publishers, '[]'), COALESCE(release_date, ''),
				COALESCE(controller_support, ''), COALESCE(pc_requirements, ''), COALESCE(metacritic_score, 0),
				COALESCE(review_score_desc, ''), COALESCE(review_percent, 0), COALESCE(total_reviews, 0), COALESCE(total_positive, 0),
				COALESCE(cached_at, 0)
			FROM steam_metadata
			WHERE appid IN (%s)
			  AND (
				(appid > 0 AND (COALESCE(short_description, '') != '' OR COALESCE(detailed_description, '') != '' OR (COALESCE(genres, '[]') != '[]' AND genres != '')))
				OR (appid < 0 AND (COALESCE(header_image, '') != '' OR COALESCE(capsule_image, '') != ''))
			  )
		`, placeholders)
		rows, err := d.db.Query(q, args...)
		if err != nil {
			return metas, mappings, err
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
				continue
			}
			_ = json.Unmarshal([]byte(screenshotsJSON), &m.Screenshots)
			_ = json.Unmarshal([]byte(moviesJSON), &m.Movies)
			_ = json.Unmarshal([]byte(genresJSON), &m.Genres)
			_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
			_ = json.Unmarshal([]byte(devsJSON), &m.Developers)
			_ = json.Unmarshal([]byte(pubsJSON), &m.Publishers)
			metas = append(metas, m)
		}
	}

	return metas, mappings, nil
}

// GetImageCacheByURL fetches image cache metadata by canonical URL key.
func (d *Database) GetImageCacheByURL(urlKey string) (*ImageCacheRecord, error) {
	if d == nil || d.db == nil || urlKey == "" {
		return nil, sql.ErrNoRows
	}
	var r ImageCacheRecord
	err := d.db.QueryRow(`
		SELECT url_key, content_hash, mime_type, size_bytes, appid, asset_kind,
		       source, source_peer_id, trust_rank, created_at, last_accessed_at
		FROM steam_image_cache WHERE url_key = ?
	`, urlKey).Scan(
		&r.URLKey, &r.ContentHash, &r.MimeType, &r.SizeBytes, &r.AppID, &r.AssetKind,
		&r.Source, &r.SourcePeerID, &r.TrustRank, &r.CreatedAt, &r.LastAccessedAt,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// TouchImageCache updates last_accessed_at for LRU tracking.
func (d *Database) TouchImageCache(urlKey string, now int64) error {
	if d == nil || d.db == nil || urlKey == "" {
		return nil
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE steam_image_cache SET last_accessed_at = ? WHERE url_key = ?`, now, urlKey)
	return err
}

// UpsertImageCacheWithTrust records a cached image honoring provenance trust rank.
func (d *Database) UpsertImageCacheWithTrust(rec ImageCacheRecord) (bool, error) {
	if d == nil || d.db == nil || rec.URLKey == "" || rec.ContentHash == "" {
		return false, nil
	}
	now := time.Now().Unix()
	if rec.CreatedAt <= 0 {
		rec.CreatedAt = now
	}
	if rec.LastAccessedAt <= 0 {
		rec.LastAccessedAt = now
	}
	if rec.TrustRank <= 0 {
		rec.TrustRank = TrustRankP2PMember
	}

	var applied bool
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		var existingRank int
		scanErr := d.db.QueryRow(`SELECT COALESCE(trust_rank, 100) FROM steam_image_cache WHERE url_key = ?`, rec.URLKey).Scan(&existingRank)
		if scanErr == nil && existingRank > rec.TrustRank {
			applied = false
			return nil
		}
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		_, execErr := d.db.Exec(`
			INSERT INTO steam_image_cache (
				url_key, content_hash, mime_type, size_bytes, appid, asset_kind,
				source, source_peer_id, trust_rank, created_at, last_accessed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(url_key) DO UPDATE SET
				content_hash = excluded.content_hash,
				mime_type = excluded.mime_type,
				size_bytes = excluded.size_bytes,
				appid = CASE WHEN excluded.appid != 0 THEN excluded.appid ELSE steam_image_cache.appid END,
				asset_kind = CASE WHEN excluded.asset_kind != '' THEN excluded.asset_kind ELSE steam_image_cache.asset_kind END,
				source = excluded.source,
				source_peer_id = excluded.source_peer_id,
				trust_rank = excluded.trust_rank,
				last_accessed_at = excluded.last_accessed_at
		`, rec.URLKey, rec.ContentHash, rec.MimeType, rec.SizeBytes, rec.AppID, rec.AssetKind,
			rec.Source, rec.SourcePeerID, rec.TrustRank, rec.CreatedAt, rec.LastAccessedAt)
		if execErr == nil {
			applied = true
		}
		return execErr
	}, 3)
	return applied, err
}

// GetImageCacheStats returns total unique cached file count, bytes, and P2P-sourced record count.
func (d *Database) GetImageCacheStats() (ImageCacheDBStats, error) {
	var st ImageCacheDBStats
	if d == nil || d.db == nil {
		return st, nil
	}
	_ = d.db.QueryRow(`
		SELECT COUNT(DISTINCT content_hash), COALESCE(SUM(size_bytes), 0)
		FROM (SELECT content_hash, MAX(size_bytes) AS size_bytes FROM steam_image_cache GROUP BY content_hash)
	`).Scan(&st.FileCount, &st.TotalBytes)
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM steam_image_cache WHERE source LIKE 'p2p%'`).Scan(&st.P2PCount)
	return st, nil
}

// EvictImageCacheLRU deletes oldest image cache records until distinct disk usage <= maxBytes.
// Returns content hashes that are no longer referenced by any row and can be removed from disk.
func (d *Database) EvictImageCacheLRU(maxBytes int64) ([]string, error) {
	if d == nil || d.db == nil || maxBytes <= 0 {
		return nil, nil
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	var totalBytes int64
	_ = d.db.QueryRow(`
		SELECT COALESCE(SUM(size_bytes), 0)
		FROM (SELECT content_hash, MAX(size_bytes) AS size_bytes FROM steam_image_cache GROUP BY content_hash)
	`).Scan(&totalBytes)
	if totalBytes <= maxBytes {
		return nil, nil
	}

	rows, err := d.db.Query(`SELECT url_key, content_hash, size_bytes FROM steam_image_cache ORDER BY last_accessed_at ASC`)
	if err != nil {
		return nil, err
	}
	type lruRow struct {
		urlKey string
		hash   string
		size   int64
	}
	var candidates []lruRow
	for rows.Next() {
		var r lruRow
		if rows.Scan(&r.urlKey, &r.hash, &r.size) == nil {
			candidates = append(candidates, r)
		}
	}
	rows.Close()

	// Track remaining ref counts per hash
	refCounts := make(map[string]int)
	rcRows, err := d.db.Query(`SELECT content_hash, COUNT(*) FROM steam_image_cache GROUP BY content_hash`)
	if err == nil {
		for rcRows.Next() {
			var h string
			var c int
			if rcRows.Scan(&h, &c) == nil {
				refCounts[h] = c
			}
		}
		rcRows.Close()
	}

	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`DELETE FROM steam_image_cache WHERE url_key = ?`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	orphans := make([]string, 0)
	for _, c := range candidates {
		if totalBytes <= maxBytes {
			break
		}
		if _, err := stmt.Exec(c.urlKey); err != nil {
			return nil, err
		}
		if rc, ok := refCounts[c.hash]; ok {
			rc--
			refCounts[c.hash] = rc
			if rc <= 0 {
				totalBytes -= c.size
				orphans = append(orphans, c.hash)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return orphans, nil
}

// ClearImageCacheTable removes all rows from steam_image_cache and returns all hashes to delete from disk.
func (d *Database) ClearImageCacheTable() ([]string, error) {
	if d == nil || d.db == nil {
		return nil, nil
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	hashes := make([]string, 0)
	rows, err := d.db.Query(`SELECT DISTINCT content_hash FROM steam_image_cache`)
	if err == nil {
		for rows.Next() {
			var h string
			if rows.Scan(&h) == nil && h != "" {
				hashes = append(hashes, h)
			}
		}
		rows.Close()
	}
	if _, err := d.db.Exec(`DELETE FROM steam_image_cache`); err != nil {
		return nil, err
	}
	return hashes, nil
}

// PurgeMetadataByPeer atomically deletes all metadata, mappings, reviews, and images attributed to peerID.
// Resets affected games so they can be cleanly re-fetched, and returns orphaned image hashes for disk cleanup.
func (d *Database) PurgeMetadataByPeer(peerID string) (PurgePeerReport, error) {
	var report PurgePeerReport
	if d == nil || d.db == nil || strings.TrimSpace(peerID) == "" {
		return report, nil
	}

	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	tx, err := d.db.Begin()
	if err != nil {
		return report, err
	}
	defer tx.Rollback()

	affectedAppIDs := make(map[int]struct{})
	if rows, err := tx.Query(`SELECT appid FROM steam_metadata WHERE source_peer_id = ?`, peerID); err == nil {
		for rows.Next() {
			var id int
			if rows.Scan(&id) == nil && id != 0 {
				affectedAppIDs[id] = struct{}{}
			}
		}
		rows.Close()
	}
	if rows, err := tx.Query(`SELECT appid FROM metadata_title_mappings WHERE source_peer_id = ?`, peerID); err == nil {
		for rows.Next() {
			var id int
			if rows.Scan(&id) == nil && id != 0 {
				affectedAppIDs[id] = struct{}{}
			}
		}
		rows.Close()
	}

	candidateHashes := make([]string, 0)
	if rows, err := tx.Query(`SELECT DISTINCT content_hash FROM steam_image_cache WHERE source_peer_id = ?`, peerID); err == nil {
		for rows.Next() {
			var h string
			if rows.Scan(&h) == nil && h != "" {
				candidateHashes = append(candidateHashes, h)
			}
		}
		rows.Close()
	}

	if res, err := tx.Exec(`DELETE FROM steam_metadata WHERE source_peer_id = ?`, peerID); err == nil {
		aff, _ := res.RowsAffected()
		report.MetadataDeleted = int(aff)
	} else {
		return report, err
	}
	if res, err := tx.Exec(`DELETE FROM metadata_title_mappings WHERE source_peer_id = ?`, peerID); err == nil {
		aff, _ := res.RowsAffected()
		report.MappingsDeleted = int(aff)
	} else {
		return report, err
	}
	if res, err := tx.Exec(`DELETE FROM steam_reviews_cache WHERE source_peer_id = ?`, peerID); err == nil {
		aff, _ := res.RowsAffected()
		report.ReviewsDeleted = int(aff)
	} else {
		return report, err
	}
	if res, err := tx.Exec(`DELETE FROM steam_image_cache WHERE source_peer_id = ?`, peerID); err == nil {
		aff, _ := res.RowsAffected()
		report.ImagesDeleted = int(aff)
	} else {
		return report, err
	}

	if len(affectedAppIDs) > 0 {
		ids := make([]any, 0, len(affectedAppIDs))
		for id := range affectedAppIDs {
			ids = append(ids, id)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		q := fmt.Sprintf(`UPDATE games SET steam_appid = 0, steam_synced = 0, updated_at = CURRENT_TIMESTAMP WHERE steam_appid IN (%s)`, placeholders)
		if res, err := tx.Exec(q, ids...); err == nil {
			aff, _ := res.RowsAffected()
			report.GamesReset = int(aff)
		}
	}

	for _, h := range candidateHashes {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM steam_image_cache WHERE content_hash = ?`, h).Scan(&count); err == nil && count == 0 {
			report.OrphanedHashes = append(report.OrphanedHashes, h)
		}
	}

	if err := tx.Commit(); err != nil {
		return report, err
	}
	return report, nil
}
