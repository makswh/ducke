package database

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

// GetUnsyncedGames returns list of games needing Steam metadata (skipping duplicate releases to optimize API requests)
func (d *Database) GetUnsyncedGames() ([]GameEntity, error) {
	query := `
		SELECT g.id, g.clean_title, g.search_title, COALESCE(g.canonical_key, ''), g.steam_appid
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid
		WHERE g.steam_synced = 0
		   OR (g.steam_appid > 0 AND s.appid IS NULL)
		ORDER BY g.id ASC
	`
	rows, err := d.db.Query(query)
	if err != nil {
		return make([]GameEntity, 0), err
	}
	defer rows.Close()

	seenKeys := make(map[string]bool)
	games := make([]GameEntity, 0)
	for rows.Next() {
		var g GameEntity
		if err := rows.Scan(&g.ID, &g.CleanTitle, &g.SearchTitle, &g.CanonicalKey, &g.SteamAppID); err != nil {
			return nil, err
		}
		key := g.CanonicalKey
		if key == "" {
			key = remote.CleanCanonicalKey(g.CleanTitle)
		}
		if key == "" {
			key = g.SearchTitle
		}
		if key != "" {
			if seenKeys[key] {
				continue
			}
			seenKeys[key] = true
		}
		games = append(games, g)
	}
	return games, nil
}

// IsGameSynced performs a lightweight single-column check for whether a game is already synced.
func (d *Database) IsGameSynced(gameID int64) (bool, error) {
	var synced int
	if err := d.db.QueryRow(`SELECT steam_synced FROM games WHERE id = ?`, gameID).Scan(&synced); err != nil {
		return false, err
	}
	return synced == 1, nil
}

// SetGameAppID assigns a Steam AppID to a game and all its duplicate releases in DB
func (d *Database) SetGameAppID(gameID int64, appID int) error {
	return d.withWriteLock(func() error {

		var clean, search, canonical string
		_ = d.db.QueryRow(`SELECT clean_title, search_title, canonical_key FROM games WHERE id = ?`, gameID).Scan(&clean, &search, &canonical)
		if canonical == "" && clean != "" {
			canonical = remote.CleanCanonicalKey(clean)
		}

		// Single indexed update covering the primary game and any sibling duplicate releases
		_, err := d.db.Exec(`
			UPDATE games 
			SET steam_appid = ?, steam_synced = 1, updated_at = CURRENT_TIMESTAMP 
			WHERE id = ? 
			   OR (search_title = ? AND search_title != '' AND (steam_appid = 0 OR steam_synced = 0))
			   OR (clean_title = ? AND clean_title != '' AND (steam_appid = 0 OR steam_synced = 0))
			   OR (canonical_key = ? AND canonical_key != '' AND (steam_appid = 0 OR steam_synced = 0))
		`, appID, gameID, search, clean, canonical)
		return err
	})
}

// SyncDuplicateGamesMetadata propagates Steam AppID and synced status to all duplicate rows in DB
func (d *Database) SyncDuplicateGamesMetadata() (int64, error) {
	var syncedCount int64
	err := d.withWriteLock(func() error {
		syncedCount = 0
		rows, err := d.db.Query(`SELECT clean_title, search_title, COALESCE(canonical_key, ''), steam_appid FROM games WHERE steam_appid != 0`)
		if err != nil {
			return err
		}
		defer rows.Close()

		keyToAppID := make(map[string]int)
		searchToAppID := make(map[string]int)
		for rows.Next() {
			var clean, search, cKey string
			var appID int
			if err := rows.Scan(&clean, &search, &cKey, &appID); err == nil && appID != 0 {
				if cKey == "" {
					cKey = remote.CleanCanonicalKey(clean)
				}
				if cKey != "" {
					keyToAppID[cKey] = appID
				}
				if search != "" {
					searchToAppID[search] = appID
				}
			}
		}

		unsyncedRows, err := d.db.Query(`SELECT id, clean_title, search_title, COALESCE(canonical_key, '') FROM games WHERE steam_appid = 0 OR steam_synced = 0`)
		if err != nil {
			return err
		}
		defer unsyncedRows.Close()

		var toUpdate []struct {
			id    int64
			appID int
		}

		for unsyncedRows.Next() {
			var id int64
			var clean, search, cKey string
			if err := unsyncedRows.Scan(&id, &clean, &search, &cKey); err == nil {
				if cKey == "" {
					cKey = remote.CleanCanonicalKey(clean)
				}
				appID := 0
				if a, ok := keyToAppID[cKey]; ok {
					appID = a
				} else if a, ok := searchToAppID[search]; ok {
					appID = a
				}
				if appID != 0 {
					toUpdate = append(toUpdate, struct {
						id    int64
						appID int
					}{id: id, appID: appID})
				}
			}
		}

		if len(toUpdate) > 0 {
			if tx, err := d.db.Begin(); err == nil {
				if stmt, err := tx.Prepare(`UPDATE games SET steam_appid = ?, steam_synced = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`); err == nil {
					for _, item := range toUpdate {
						res, err := stmt.Exec(item.appID, item.id)
						if err == nil {
							if aff, _ := res.RowsAffected(); aff > 0 {
								syncedCount += aff
							}
						}
					}
					stmt.Close()
				}
				if err := tx.Commit(); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return syncedCount, err
}

// MarkGameSynced marks a game as synced (even if no Steam AppID was found)
func (d *Database) MarkGameSynced(gameID int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE games SET steam_synced = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, gameID)
		return err
	})
}

// ResetGameMetadata unlinks steam metadata from a game and marks it unsynced for fresh lookup
func (d *Database) ResetGameMetadata(gameID int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE games SET steam_appid = 0, steam_synced = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, gameID)
		return err
	})
}

// ResetUnmatchedGames resets all games without a Steam AppID back to unsynced so the new engine can match them
func (d *Database) ResetUnmatchedGames() (int64, error) {
	var affected int64
	err := d.withWriteLock(func() error {
		// Re-sanitize search_title only for games in DB with missing search_title
		if rows, err := d.db.Query(`SELECT id, clean_title FROM games WHERE search_title = '' OR search_title IS NULL`); err == nil {
			var updates []struct {
				id     int64
				search string
			}
			for rows.Next() {
				var id int64
				var clean string
				if err := rows.Scan(&id, &clean); err == nil {
					sanitized := remote.SanitizeForSteamSearch(clean)
					if sanitized != "" {
						updates = append(updates, struct {
							id     int64
							search string
						}{id: id, search: sanitized})
					}
				}
			}
			rows.Close()

			if len(updates) > 0 {
				if tx, err := d.db.Begin(); err == nil {
					if stmt, err := tx.Prepare(`UPDATE games SET search_title = ? WHERE id = ?`); err == nil {
						for _, u := range updates {
							_, _ = stmt.Exec(u.search, u.id)
						}
						stmt.Close()
					}
					if err := tx.Commit(); err != nil {
						return err
					}
				}
			}
		}

		res, err := d.db.Exec(`
			UPDATE games SET steam_synced = 0, updated_at = CURRENT_TIMESTAMP
			WHERE steam_appid = 0
			   OR id IN (
				   SELECT g.id FROM games g
				   LEFT JOIN steam_metadata s ON g.steam_appid = s.appid
				   WHERE g.steam_appid > 0 AND (s.appid IS NULL OR s.title = '' OR (s.short_description = '' AND s.detailed_description = ''))
			   )
		`)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	return affected, err
}

// PurgeMismatchedMetadata detects and resets any existing corrupt or false metadata matches in DB.
// Similarity scoring runs outside writeMu so concurrent writers are not blocked.
func (d *Database) PurgeMismatchedMetadata(similarityChecker func(query, candidate string) float64, threshold float64) (int, error) {
	rows, err := d.db.Query(`
		SELECT g.id, g.clean_title, COALESCE(s.title, ''), g.steam_appid
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid
		WHERE g.steam_appid > 0
	`)
	if err != nil {
		return 0, err
	}

	type mismatch struct {
		id    int64
		clean string
		steam string
		appID int
	}

	var mismatches []mismatch
	for rows.Next() {
		var m mismatch
		if err := rows.Scan(&m.id, &m.clean, &m.steam, &m.appID); err == nil {
			if strings.TrimSpace(m.steam) == "" {
				mismatches = append(mismatches, m)
				continue
			}
			scoreClean := similarityChecker(m.clean, m.steam)
			sanitized := remote.SanitizeForSteamSearch(m.clean)
			scoreSanitized := similarityChecker(sanitized, m.steam)
			bestScore := scoreClean
			if scoreSanitized > bestScore {
				bestScore = scoreSanitized
			}

			if scoreSanitized < threshold || bestScore < threshold {
				mismatches = append(mismatches, m)
			}
		}
	}
	rows.Close()

	if len(mismatches) == 0 {
		return 0, nil
	}

	purged := 0
	err = d.withWriteTx(func(tx *sql.Tx) error {
		purged = 0
		stmt, err := tx.Prepare(`UPDATE games SET steam_appid = 0, steam_synced = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, m := range mismatches {
			res, err := stmt.Exec(m.id)
			if err == nil {
				if aff, _ := res.RowsAffected(); aff > 0 {
					purged += int(aff)
				}
			}
		}
		return nil
	})
	return purged, err
}

// SaveSteamMetadata saves Steam store details to cache
func (d *Database) SaveSteamMetadata(meta SteamMetadata) error {
	return d.withWriteLock(func() error {

		screenshotsJSON, _ := json.Marshal(meta.Screenshots)
		moviesJSON, _ := json.Marshal(meta.Movies)
		genresJSON, _ := json.Marshal(meta.Genres)
		tagsJSON, _ := json.Marshal(meta.Tags)
		devsJSON, _ := json.Marshal(meta.Developers)
		pubsJSON, _ := json.Marshal(meta.Publishers)

		src := "steam"
		if meta.AppID < 0 {
			src = "sgdb"
		}
		_, err := d.db.Exec(`
			INSERT INTO steam_metadata (
				appid, title, short_description, detailed_description, header_image, capsule_image,
				background_image, icon_url, screenshots, movies, genres, tags, developers, publishers, release_date,
				controller_support, pc_requirements, metacritic_score,
				review_score_desc, review_percent, total_reviews, total_positive, cached_at,
				source, source_peer_id, source_room_id, trust_rank
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', 100)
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
				cached_at = excluded.cached_at,
				source = excluded.source,
				source_peer_id = '',
				source_room_id = '',
				trust_rank = 100
		`,
			meta.AppID, meta.Title, meta.ShortDescription, meta.DetailedDescription,
			meta.HeaderImage, meta.CapsuleImage, meta.BackgroundImage, meta.IconURL,
			string(screenshotsJSON), string(moviesJSON), string(genresJSON), string(tagsJSON), string(devsJSON), string(pubsJSON),
			meta.ReleaseDate, meta.ControllerSupport, meta.PCRequirements, meta.MetacriticScore,
			meta.ReviewScoreDesc, meta.ReviewPercent, meta.TotalReviews, meta.TotalPositive,
			time.Now().Unix(), src,
		)

		return err
	})
}

// GetSteamMetadataFromCache retrieves cached Steam metadata for an AppID
func (d *Database) GetSteamMetadataFromCache(appID int) (*SteamMetadata, error) {
	row := d.db.QueryRow(`
		SELECT appid, title, short_description, detailed_description, header_image, capsule_image,
		       background_image, COALESCE(icon_url, ''), screenshots, COALESCE(movies, '[]'), genres, COALESCE(tags, '[]'), developers, publishers, release_date,
		       controller_support, pc_requirements, metacritic_score,
		       COALESCE(review_score_desc, ''), COALESCE(review_percent, 0), COALESCE(total_reviews, 0), COALESCE(total_positive, 0),
		       cached_at
		FROM steam_metadata WHERE appid = ?
	`, appID)

	var m SteamMetadata
	var screenshotsJSON, moviesJSON, genresJSON, tagsJSON, devsJSON, pubsJSON string

	err := row.Scan(
		&m.AppID, &m.Title, &m.ShortDescription, &m.DetailedDescription,
		&m.HeaderImage, &m.CapsuleImage, &m.BackgroundImage,
		&m.IconURL,
		&screenshotsJSON, &moviesJSON, &genresJSON, &tagsJSON, &devsJSON, &pubsJSON,
		&m.ReleaseDate, &m.ControllerSupport, &m.PCRequirements, &m.MetacriticScore,
		&m.ReviewScoreDesc, &m.ReviewPercent, &m.TotalReviews, &m.TotalPositive,
		&m.CachedAt,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal([]byte(screenshotsJSON), &m.Screenshots)
	_ = json.Unmarshal([]byte(moviesJSON), &m.Movies)
	_ = json.Unmarshal([]byte(genresJSON), &m.Genres)
	_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
	_ = json.Unmarshal([]byte(devsJSON), &m.Developers)
	_ = json.Unmarshal([]byte(pubsJSON), &m.Publishers)

	return &m, nil
}

// UpdateSteamMetadataTags updates the tags for a given appID
func (d *Database) UpdateSteamMetadataTags(appID int, tags []string) error {
	return d.withWriteLock(func() error {
		tagsJSON, _ := json.Marshal(tags)
		_, err := d.db.Exec(`UPDATE steam_metadata SET tags = ? WHERE appid = ?`, string(tagsJSON), appID)
		return err
	})
}

// UpdateSteamMetadataCover updates the capsule_image for a given appID
func (d *Database) UpdateSteamMetadataCover(appID int, coverURL string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE steam_metadata SET capsule_image = ? WHERE appid = ?`, coverURL, appID)
		return err
	})
}

// UpdateSteamMetadataIcon updates the icon_url for a given appID
func (d *Database) UpdateSteamMetadataIcon(appID int, iconURL string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE steam_metadata SET icon_url = ? WHERE appid = ?`, iconURL, appID)
		return err
	})
}

// UpdateSteamMetadataTitle updates the title for a given appID
func (d *Database) UpdateSteamMetadataTitle(appID int, title string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE steam_metadata SET title = ? WHERE appid = ?`, title, appID)
		return err
	})
}

// GetGamesMissingIcons returns distinct games that have SteamAppID but lack an icon or title
func (d *Database) GetGamesMissingIcons() ([]MissingIconItem, error) {
	rows, err := d.db.Query(`
		SELECT g.id, g.steam_appid, COALESCE(NULLIF(s.title, ''), g.clean_title)
		FROM games g
		JOIN steam_metadata s ON g.steam_appid = s.appid
		WHERE (s.icon_url IS NULL OR s.icon_url = '' OR s.title = '') AND g.steam_appid != 0
		GROUP BY g.steam_appid
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []MissingIconItem
	for rows.Next() {
		var it MissingIconItem
		if err := rows.Scan(&it.GameID, &it.AppID, &it.Title); err == nil {
			items = append(items, it)
		}
	}
	return items, nil
}

// UpdateSteamReviewSummary updates review score description, percent and counts for an appID
func (d *Database) UpdateSteamReviewSummary(appID int, desc string, percent, total, positive int) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE steam_metadata
			SET review_score_desc = ?, review_percent = ?, total_reviews = ?, total_positive = ?
			WHERE appid = ?
		`, desc, percent, total, positive, appID)
		return err
	})
}

// MetadataDBStats summarizes catalog metadata synchronization coverage in SQLite.
type MetadataDBStats struct {
	TotalGames     int `json:"totalGames"`
	SyncedGames    int `json:"syncedGames"`
	MatchedSteam   int `json:"matchedSteam"`
	MatchedSGDB    int `json:"matchedSgdb"`
	UnmatchedGames int `json:"unmatchedGames"`
	PendingGames   int `json:"pendingGames"`
	CachedMetadata int `json:"cachedMetadata"`
	MissingIcons   int `json:"missingIcons"`
}

// GetMetadataStats computes aggregate counts for the metadata status screen.
func (d *Database) GetMetadataStats() (MetadataDBStats, error) {
	var stats MetadataDBStats

	err := d.db.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN g.steam_synced = 1 AND (g.steam_appid <= 0 OR s.appid IS NOT NULL) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN g.steam_appid > 0 AND s.appid IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN g.steam_appid < 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN g.steam_synced = 1 AND g.steam_appid = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN g.steam_synced = 0 OR (g.steam_appid > 0 AND s.appid IS NULL) THEN 1 ELSE 0 END), 0)
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid
	`).Scan(
		&stats.TotalGames,
		&stats.SyncedGames,
		&stats.MatchedSteam,
		&stats.MatchedSGDB,
		&stats.UnmatchedGames,
		&stats.PendingGames,
	)
	if err != nil {
		return stats, err
	}

	_ = d.db.QueryRow(`SELECT COUNT(*) FROM steam_metadata`).Scan(&stats.CachedMetadata)
	_ = d.db.QueryRow(`
		SELECT COUNT(DISTINCT g.steam_appid)
		FROM games g
		JOIN steam_metadata s ON g.steam_appid = s.appid
		WHERE (s.icon_url IS NULL OR s.icon_url = '' OR s.title = '') AND g.steam_appid != 0
	`).Scan(&stats.MissingIcons)

	return stats, nil
}
