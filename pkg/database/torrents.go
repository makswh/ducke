package database

import (
	"encoding/json"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/remote"
	"gamevault/pkg/title"
)

// GetTorrentGames returns all Torrent and DDL games with joined Steam metadata
func (d *Database) GetTorrentGames() ([]GameEntity, error) {
	query := `
		SELECT ` + gameSelectFieldsLite + `
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0
		LEFT JOIN favorites f ON g.id = f.game_id
		WHERE g.source_type IN ('torrent', 'ddl') OR (g.torrent_source != '' AND g.torrent_source IS NOT NULL)
		ORDER BY g.id DESC
	`

	rows, err := d.db.Query(query)
	if err != nil {
		return make([]GameEntity, 0), err
	}
	defer rows.Close()

	games := make([]GameEntity, 0)
	for rows.Next() {
		g, err := d.scanGameLite(rows)
		if err != nil {
			return nil, err
		}
		games = append(games, g)
	}

	return DeduplicateGames(games), nil
}

// GetTorrentGamesBySources returns games belonging strictly to the specified source IDs
func (d *Database) GetTorrentGamesBySources(sourceIDs []string) ([]GameEntity, error) {
	if len(sourceIDs) == 0 {
		return make([]GameEntity, 0), nil
	}

	placeholders := make([]string, len(sourceIDs))
	args := make([]interface{}, len(sourceIDs))
	for i, id := range sourceIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf(`
		SELECT ` + gameSelectFieldsLite + `
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0
		LEFT JOIN favorites f ON g.id = f.game_id
		WHERE (g.source_type IN ('torrent', 'ddl') OR (g.torrent_source != '' AND g.torrent_source IS NOT NULL))
		  AND g.torrent_source IN (%s)
		ORDER BY g.id DESC
	`, strings.Join(placeholders, ","))

	rows, err := d.db.Query(query, args...)
	if err != nil {
		return make([]GameEntity, 0), err
	}
	defer rows.Close()

	games := make([]GameEntity, 0)
	for rows.Next() {
		g, err := d.scanGameLite(rows)
		if err != nil {
			return nil, err
		}
		games = append(games, g)
	}

	return DeduplicateGames(games), nil
}

// GetTorrentGamesCountBySources returns the total number of games belonging strictly to the specified source IDs
func (d *Database) GetTorrentGamesCountBySources(sourceIDs []string) (int, error) {
	if len(sourceIDs) == 0 {
		return 0, nil
	}

	placeholders := make([]string, len(sourceIDs))
	args := make([]interface{}, len(sourceIDs))
	for i, id := range sourceIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM games
		WHERE (source_type IN ('torrent', 'ddl') OR (torrent_source != '' AND torrent_source IS NOT NULL))
		  AND torrent_source IN (%s)
	`, strings.Join(placeholders, ","))

	var count int
	err := d.db.QueryRow(query, args...).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

type preparedTorrentRow struct {
	rawName      string
	cleanTitle   string
	searchTitle  string
	canonicalKey string
	primaryURI   string
	sizeBytes    int64
	sizeDisplay  string
	sourceName   string
	steamAppID   int
	steamSynced  int
	sourceType   string
	sourceID     string
	urisJSON     string
	uploadDate   string
}

// UpsertTorrentGames adds or updates games imported from a Hydra torrent source
func (d *Database) UpsertTorrentGames(sourceID, sourceName string, items []HydraDownloadItem) error {
	if len(items) == 0 {
		return nil
	}

	// 1. Pre-load known Steam metadata titles into memory for lightning-fast O(1) matching
	cachedMetadata := make(map[string]int)
	cachedCanonical := make(map[string]int)
	if rows, err := d.db.Query(`SELECT LOWER(title), appid FROM steam_metadata WHERE appid > 0`); err == nil {
		for rows.Next() {
			var t string
			var aid int
			if err := rows.Scan(&t, &aid); err == nil && aid > 0 {
				cachedMetadata[t] = aid
				cKey := remote.CleanCanonicalKey(t)
				if cKey != "" {
					if _, exists := cachedCanonical[cKey]; !exists {
						cachedCanonical[cKey] = aid
					}
				}
				bKey := remote.CleanCanonicalKey(title.SanitizeBaseTitle(t))
				if bKey != "" && bKey != cKey {
					if _, exists := cachedCanonical[bKey]; !exists {
						cachedCanonical[bKey] = aid
					}
				}
			}
		}
		rows.Close()
	}

	// 2. Parallel pre-processing: title sanitization, size parsing, and steam matching across CPU cores
	numCPU := runtime.NumCPU()
	if numCPU < 1 {
		numCPU = 1
	}
	preparedRows := make([]preparedTorrentRow, len(items))
	var wg sync.WaitGroup
	chunkSize := (len(items) + numCPU - 1) / numCPU

	for w := 0; w < numCPU; w++ {
		startIdx := w * chunkSize
		endIdx := startIdx + chunkSize
		if startIdx >= len(items) {
			break
		}
		if endIdx > len(items) {
			endIdx = len(items)
		}

		wg.Add(1)
		go func(s, e int) {
			defer wg.Done()
			for idx := s; idx < e; idx++ {
				item := items[idx]
				if len(item.URIs) == 0 || strings.TrimSpace(item.URIs[0]) == "" {
					continue
				}
				primaryURI := strings.TrimSpace(item.URIs[0])
				sourceType := "torrent"
				hasMagnet := false
				for _, u := range item.URIs {
					trimmed := strings.TrimSpace(u)
					if strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
						hasMagnet = true
						primaryURI = trimmed
						break
					}
				}

				if !hasMagnet && IsDDLURIs(item.URIs) {
					sourceType = "ddl"
				}

				urisJSON, _ := json.Marshal(item.URIs)

				cleanTitle := remote.CleanDisplayTitle(item.Title)
				searchTitle := remote.SanitizeForSteamSearch(cleanTitle)
				canonicalKey := remote.CleanCanonicalKey(cleanTitle)
				sizeBytes := remote.ParseFileSize(item.FileSize)
				sizeDisplay := strings.TrimSpace(item.FileSize)
				if sizeDisplay == "" && sizeBytes > 0 {
					sizeDisplay = formatBytes(sizeBytes)
				}

				steamAppID := 0
				steamSynced := 0
				if aid, ok := cachedMetadata[strings.ToLower(cleanTitle)]; ok && aid > 0 {
					steamAppID = aid
					steamSynced = 1
				} else if aid, ok := cachedMetadata[strings.ToLower(searchTitle)]; ok && aid > 0 {
					steamAppID = aid
					steamSynced = 1
				} else if aid, ok := cachedCanonical[canonicalKey]; ok && aid > 0 {
					steamAppID = aid
					steamSynced = 1
				}

				preparedRows[idx] = preparedTorrentRow{
					rawName:      item.Title,
					cleanTitle:   cleanTitle,
					searchTitle:  searchTitle,
					canonicalKey: canonicalKey,
					primaryURI:   primaryURI,
					sizeBytes:    sizeBytes,
					sizeDisplay:  sizeDisplay,
					sourceName:   sourceName,
					steamAppID:   steamAppID,
					steamSynced:  steamSynced,
					sourceType:   sourceType,
					sourceID:     sourceID,
					urisJSON:     string(urisJSON),
					uploadDate:   item.UploadDate,
				}
			}
		}(startIdx, endIdx)
	}
	wg.Wait()

	// Filter out empty rows
	validRows := make([]preparedTorrentRow, 0, len(preparedRows))
	for _, r := range preparedRows {
		if r.primaryURI != "" {
			validRows = append(validRows, r)
		}
	}
	if len(validRows) == 0 {
		return nil
	}

	// 3. Multi-row bulk insert: batches of 50 rows (700 parameters) per statement inside WAL transactions
	const rowsPerStmt = 50
	const txBatchSize = 1000

	for i := 0; i < len(validRows); i += txBatchSize {
		end := i + txBatchSize
		if end > len(validRows) {
			end = len(validRows)
		}
		txChunk := validRows[i:end]

		if err := func() error {
			d.writeMu.Lock()
			defer d.writeMu.Unlock()

			tx, err := d.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()

			for j := 0; j < len(txChunk); j += rowsPerStmt {
				jEnd := j + rowsPerStmt
				if jEnd > len(txChunk) {
					jEnd = len(txChunk)
				}
				batch := txChunk[j:jEnd]
				count := len(batch)

				var sb strings.Builder
				sb.WriteString(`INSERT INTO games (
					raw_name, clean_title, search_title, canonical_key, remote_path, size_bytes, size_display,
					is_directory, is_collection, parent_path, steam_appid, steam_synced,
					source_type, torrent_source, uris, upload_date, updated_at
				) VALUES `)

				args := make([]interface{}, 0, count*14)
				for k, row := range batch {
					if k > 0 {
						sb.WriteString(",")
					}
					sb.WriteString("(?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)")
					args = append(args,
						row.rawName, row.cleanTitle, row.searchTitle, row.canonicalKey, row.primaryURI,
						row.sizeBytes, row.sizeDisplay, row.sourceName, row.steamAppID, row.steamSynced,
						row.sourceType, row.sourceID, row.urisJSON, row.uploadDate,
					)
				}

				sb.WriteString(` ON CONFLICT(remote_path) DO UPDATE SET
					raw_name = excluded.raw_name,
					clean_title = excluded.clean_title,
					search_title = excluded.search_title,
					canonical_key = excluded.canonical_key,
					size_bytes = excluded.size_bytes,
					size_display = excluded.size_display,
					steam_appid = CASE WHEN games.steam_appid = 0 AND excluded.steam_appid > 0 THEN excluded.steam_appid ELSE games.steam_appid END,
					steam_synced = CASE WHEN games.steam_appid = 0 AND excluded.steam_appid > 0 THEN 1 ELSE games.steam_synced END,
					source_type = excluded.source_type,
					torrent_source = excluded.torrent_source,
					uris = excluded.uris,
					upload_date = CASE WHEN excluded.upload_date != '' THEN excluded.upload_date ELSE games.upload_date END,
					updated_at = CURRENT_TIMESTAMP`)

				if _, err := tx.Exec(sb.String(), args...); err != nil {
					log.Printf("[Database] Multi-row batch upsert failed: %v", err)
					return err
				}
			}

			return tx.Commit()
		}(); err != nil {
			return err
		}

		// Yield briefly between transactions so readers/concurrent writers slip in seamlessly
		if end < len(validRows) {
			time.Sleep(1 * time.Millisecond)
		}
	}

	d.InvalidateLibraryMatcher()
	return nil
}

// DeleteTorrentGamesBySource prunes games belonging to a specific torrent source
func (d *Database) DeleteTorrentGamesBySource(sourceID string, sourceName ...string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	var err error
	if len(sourceName) > 0 && strings.TrimSpace(sourceName[0]) != "" {
		name := strings.TrimSpace(sourceName[0])
		_, err = d.db.Exec(`
			DELETE FROM games 
			WHERE torrent_source = ? 
			   OR (parent_path = ? AND (source_type IN ('torrent', 'ddl') OR (torrent_source != '' AND torrent_source IS NOT NULL)))
		`, sourceID, name)
	} else {
		_, err = d.db.Exec(`
			DELETE FROM games 
			WHERE torrent_source = ? 
			   OR ((source_type IN ('torrent', 'ddl') OR (torrent_source != '' AND torrent_source IS NOT NULL)) AND parent_path = ?)
		`, sourceID, sourceID)
	}

	_, _ = d.db.Exec(`DELETE FROM favorites WHERE game_id NOT IN (SELECT id FROM games)`)
	d.InvalidateLibraryMatcher()
	return err
}

// PruneOrphanTorrentGames prunes all games belonging to torrent sources that are no longer configured
func (d *Database) PruneOrphanTorrentGames(validSourceIDs []string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	var err error
	if len(validSourceIDs) == 0 {
		_, err = d.db.Exec(`
			DELETE FROM games 
			WHERE source_type IN ('torrent', 'ddl') 
			   OR (torrent_source != '' AND torrent_source IS NOT NULL)
		`)
	} else {
		placeholders := make([]string, len(validSourceIDs))
		args := make([]interface{}, len(validSourceIDs))
		for i, id := range validSourceIDs {
			placeholders[i] = "?"
			args[i] = id
		}
		query := fmt.Sprintf(`
			DELETE FROM games 
			WHERE (source_type IN ('torrent', 'ddl') OR (torrent_source != '' AND torrent_source IS NOT NULL))
			  AND torrent_source NOT IN (%s)
		`, strings.Join(placeholders, ","))
		_, err = d.db.Exec(query, args...)
	}

	_, _ = d.db.Exec(`DELETE FROM favorites WHERE game_id NOT IN (SELECT id FROM games)`)
	d.InvalidateLibraryMatcher()
	return err
}
