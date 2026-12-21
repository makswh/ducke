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

// GetTorrentGamesCountsBySource returns the number of rows in games per non-empty torrent_source.
func (d *Database) GetTorrentGamesCountsBySource() (map[string]int, error) {
	rows, err := d.db.Query(`
		SELECT torrent_source, COUNT(*)
		FROM games
		WHERE torrent_source != '' AND torrent_source IS NOT NULL
		GROUP BY torrent_source
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var srcID string
		var cnt int
		if err := rows.Scan(&srcID, &cnt); err == nil && srcID != "" {
			counts[srcID] = cnt
		}
	}
	return counts, rows.Err()
}

// SteamTitleIndex caches normalized steam_metadata titles for O(1) reuse across multiple sources in a sync run.
type SteamTitleIndex struct {
	byLower     map[string]int
	byCanonical map[string]int
}

// BuildSteamTitleIndex loads all known Steam metadata titles once into memory.
func (d *Database) BuildSteamTitleIndex() *SteamTitleIndex {
	idx := &SteamTitleIndex{
		byLower:     make(map[string]int),
		byCanonical: make(map[string]int),
	}
	rows, err := d.db.Query(`SELECT LOWER(title), appid FROM steam_metadata WHERE appid > 0`)
	if err != nil {
		return idx
	}
	defer rows.Close()

	for rows.Next() {
		var t string
		var aid int
		if err := rows.Scan(&t, &aid); err == nil && aid > 0 {
			idx.byLower[t] = aid
			cKey := remote.CleanCanonicalKey(t)
			if cKey != "" {
				if _, exists := idx.byCanonical[cKey]; !exists {
					idx.byCanonical[cKey] = aid
				}
			}
			bKey := remote.CleanCanonicalKey(title.SanitizeBaseTitle(t))
			if bKey != "" && bKey != cKey {
				if _, exists := idx.byCanonical[bKey]; !exists {
					idx.byCanonical[bKey] = aid
				}
			}
		}
	}
	return idx
}

func (idx *SteamTitleIndex) Match(cleanTitle, searchTitle, canonicalKey string) (appID int, synced int) {
	if idx == nil {
		return 0, 0
	}
	if aid, ok := idx.byLower[strings.ToLower(cleanTitle)]; ok && aid > 0 {
		return aid, 1
	}
	if searchTitle != "" {
		if aid, ok := idx.byLower[strings.ToLower(searchTitle)]; ok && aid > 0 {
			return aid, 1
		}
	}
	if canonicalKey != "" {
		if aid, ok := idx.byCanonical[canonicalKey]; ok && aid > 0 {
			return aid, 1
		}
	}
	return 0, 0
}

// SourceSyncStats tracks exact row-level changes during a source sync.
type SourceSyncStats struct {
	Processed       int
	Added           int
	Updated         int
	Unchanged       int
	SkippedConflict int
	Removed         int
}

type normalizedTorrentInput struct {
	item        HydraDownloadItem
	primaryURI  string
	sourceType  string
	urisJSON    string
	sizeDisplay string
	uploadDate  string
}

type existingTorrentRow struct {
	id            int64
	rawName       string
	cleanTitle    string
	searchTitle   string
	canonicalKey  string
	sizeDisplay   string
	urisJSON      string
	uploadDate    string
	torrentSource string
	parentPath    string
	steamAppID    int
	sourceType    string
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
	isUpdate     bool
}

func normalizeTorrentItem(item HydraDownloadItem) (normalizedTorrentInput, bool) {
	titleTrimmed := strings.TrimSpace(item.Title)
	if titleTrimmed == "" || len(item.URIs) == 0 {
		return normalizedTorrentInput{}, false
	}

	cleanedURIs := make([]string, 0, len(item.URIs))
	primaryURI := ""
	hasMagnet := false
	for _, u := range item.URIs {
		trimmed := strings.TrimSpace(u)
		if trimmed == "" {
			continue
		}
		cleanedURIs = append(cleanedURIs, trimmed)
		if primaryURI == "" {
			primaryURI = trimmed
		}
		if !hasMagnet && strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
			hasMagnet = true
			primaryURI = trimmed
		}
	}
	if primaryURI == "" || len(cleanedURIs) == 0 {
		return normalizedTorrentInput{}, false
	}

	sourceType := "torrent"
	if !hasMagnet && IsDDLURIs(cleanedURIs) {
		sourceType = "ddl"
	}

	urisBytes, err := json.Marshal(cleanedURIs)
	if err != nil {
		log.Printf("[Database] Skipping item %q due to invalid URIs JSON: %v", titleTrimmed, err)
		return normalizedTorrentInput{}, false
	}

	item.Title = titleTrimmed
	item.URIs = cleanedURIs
	return normalizedTorrentInput{
		item:        item,
		primaryURI:  primaryURI,
		sourceType:  sourceType,
		urisJSON:    string(urisBytes),
		sizeDisplay: strings.TrimSpace(item.FileSize),
		uploadDate:  strings.TrimSpace(item.UploadDate),
	}, true
}

func prepareTorrentRow(in normalizedTorrentInput, sourceID, sourceName string, steamIdx *SteamTitleIndex, isUpdate bool) preparedTorrentRow {
	cleanTitle := remote.CleanDisplayTitle(in.item.Title)
	searchTitle := remote.SanitizeForSteamSearch(cleanTitle)
	canonicalKey := remote.CleanCanonicalKey(cleanTitle)
	sizeBytes := remote.ParseFileSize(in.item.FileSize)
	sizeDisplay := in.sizeDisplay
	if sizeDisplay == "" && sizeBytes > 0 {
		sizeDisplay = formatBytes(sizeBytes)
	}
	steamAppID, steamSynced := steamIdx.Match(cleanTitle, searchTitle, canonicalKey)

	return preparedTorrentRow{
		rawName:      in.item.Title,
		cleanTitle:   cleanTitle,
		searchTitle:  searchTitle,
		canonicalKey: canonicalKey,
		primaryURI:   in.primaryURI,
		sizeBytes:    sizeBytes,
		sizeDisplay:  sizeDisplay,
		sourceName:   sourceName,
		steamAppID:   steamAppID,
		steamSynced:  steamSynced,
		sourceType:   in.sourceType,
		sourceID:     sourceID,
		urisJSON:     in.urisJSON,
		uploadDate:   in.uploadDate,
		isUpdate:     isUpdate,
	}
}

// UpsertTorrentGamesBatch processes one batch of Hydra items with diffing against existing SQLite rows,
// owner preservation on remote_path conflicts, and optional recording of seen row IDs for stale pruning.
func (d *Database) UpsertTorrentGamesBatch(
	sourceID, sourceName string,
	items []HydraDownloadItem,
	steamIdx *SteamTitleIndex,
	activeSourceIDs map[string]struct{},
	seenIDs map[int64]struct{},
) (SourceSyncStats, error) {
	var stats SourceSyncStats
	if len(items) == 0 {
		return stats, nil
	}

	if steamIdx == nil {
		steamIdx = d.BuildSteamTitleIndex()
	}

	// Normalize and deduplicate inside batch by primaryURI
	dedup := make(map[string]int, len(items))
	normalized := make([]normalizedTorrentInput, 0, len(items))
	for _, item := range items {
		in, ok := normalizeTorrentItem(item)
		if !ok {
			continue
		}
		if prevIdx, exists := dedup[in.primaryURI]; exists {
			normalized[prevIdx] = in
			continue
		}
		dedup[in.primaryURI] = len(normalized)
		normalized = append(normalized, in)
	}
	if len(normalized) == 0 {
		return stats, nil
	}
	stats.Processed = len(normalized)

	const preSelectChunk = 400
	const rowsPerStmt = 50
	const txBatchSize = 1000

	for i := 0; i < len(normalized); i += txBatchSize {
		end := i + txBatchSize
		if end > len(normalized) {
			end = len(normalized)
		}
		txChunk := normalized[i:end]

		if err := func() error {
			d.writeMu.Lock()
			defer d.writeMu.Unlock()

			tx, err := d.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()

			// Atomic pre-SELECT inside writeMu to eliminate TOCTOU owner conflicts and skip unchanged rows
			existingMap := make(map[string]existingTorrentRow, len(txChunk))
			for p := 0; p < len(txChunk); p += preSelectChunk {
				pEnd := p + preSelectChunk
				if pEnd > len(txChunk) {
					pEnd = len(txChunk)
				}
				sub := txChunk[p:pEnd]
				placeholders := make([]string, len(sub))
				args := make([]interface{}, len(sub))
				for k, in := range sub {
					placeholders[k] = "?"
					args[k] = in.primaryURI
				}
				query := fmt.Sprintf(`
					SELECT id, remote_path, raw_name, clean_title, search_title, COALESCE(canonical_key, ''),
					       COALESCE(size_display, ''), COALESCE(uris, '[]'), COALESCE(upload_date, ''),
					       COALESCE(torrent_source, ''), COALESCE(parent_path, ''), steam_appid, COALESCE(source_type, '')
					FROM games
					WHERE remote_path IN (%s)
				`, strings.Join(placeholders, ","))
				rows, err := tx.Query(query, args...)
				if err != nil {
					return err
				}
				for rows.Next() {
					var rp string
					var er existingTorrentRow
					if err := rows.Scan(
						&er.id, &rp, &er.rawName, &er.cleanTitle, &er.searchTitle, &er.canonicalKey,
						&er.sizeDisplay, &er.urisJSON, &er.uploadDate,
						&er.torrentSource, &er.parentPath, &er.steamAppID, &er.sourceType,
					); err == nil {
						existingMap[rp] = er
					}
				}
				if err := rows.Err(); err != nil {
					rows.Close()
					return err
				}
				rows.Close()
			}

			type workItem struct {
				in       normalizedTorrentInput
				isUpdate bool
			}
			work := make([]workItem, 0, len(txChunk))

			for _, in := range txChunk {
				ex, exists := existingMap[in.primaryURI]
				if !exists {
					work = append(work, workItem{in: in, isUpdate: false})
					continue
				}

				// Preserve existing owner if it is a different source that is still configured/active
				if ex.torrentSource != "" && ex.torrentSource != sourceID && activeSourceIDs != nil {
					if _, ownerActive := activeSourceIDs[ex.torrentSource]; ownerActive {
						stats.SkippedConflict++
						continue
					}
				}

				// Same owner & identical payload: skip heavy regex title cleaning and SQLite WAL write
				sameOwner := ex.torrentSource == sourceID
				samePayload := ex.rawName == in.item.Title &&
					ex.urisJSON == in.urisJSON &&
					ex.sizeDisplay == in.sizeDisplay &&
					ex.sourceType == in.sourceType &&
					(in.uploadDate == "" || ex.uploadDate == in.uploadDate) &&
					ex.parentPath == sourceName

				if sameOwner && samePayload {
					needsSteamLink := false
					if ex.steamAppID == 0 {
						if aid, _ := steamIdx.Match(ex.cleanTitle, ex.searchTitle, ex.canonicalKey); aid > 0 {
							needsSteamLink = true
						}
					}
					if !needsSteamLink {
						if seenIDs != nil {
							seenIDs[ex.id] = struct{}{}
						}
						stats.Unchanged++
						continue
					}
				}

				work = append(work, workItem{in: in, isUpdate: true})
			}

			if len(work) == 0 {
				return nil
			}

			// Prepare rows (parallelize only for larger dirty batches to avoid goroutine overhead on tiny diffs)
			prepared := make([]preparedTorrentRow, len(work))
			if len(work) >= 128 {
				numCPU := runtime.NumCPU()
				if numCPU < 1 {
					numCPU = 1
				}
				var wg sync.WaitGroup
				chunkSize := (len(work) + numCPU - 1) / numCPU
				for w := 0; w < numCPU; w++ {
					startIdx := w * chunkSize
					endIdx := startIdx + chunkSize
					if startIdx >= len(work) {
						break
					}
					if endIdx > len(work) {
						endIdx = len(work)
					}
					wg.Add(1)
					go func(s, e int) {
						defer wg.Done()
						for idx := s; idx < e; idx++ {
							prepared[idx] = prepareTorrentRow(work[idx].in, sourceID, sourceName, steamIdx, work[idx].isUpdate)
						}
					}(startIdx, endIdx)
				}
				wg.Wait()
			} else {
				for idx, wi := range work {
					prepared[idx] = prepareTorrentRow(wi.in, sourceID, sourceName, steamIdx, wi.isUpdate)
				}
			}

			for j := 0; j < len(prepared); j += rowsPerStmt {
				jEnd := j + rowsPerStmt
				if jEnd > len(prepared) {
					jEnd = len(prepared)
				}
				batch := prepared[j:jEnd]

				var sb strings.Builder
				sb.WriteString(`INSERT INTO games (
					raw_name, clean_title, search_title, canonical_key, remote_path, size_bytes, size_display,
					is_directory, is_collection, parent_path, steam_appid, steam_synced,
					source_type, torrent_source, uris, upload_date, updated_at
				) VALUES `)

				args := make([]interface{}, 0, len(batch)*14)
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
					if row.isUpdate {
						stats.Updated++
					} else {
						stats.Added++
					}
				}

				sb.WriteString(` ON CONFLICT(remote_path) DO UPDATE SET
					raw_name = excluded.raw_name,
					clean_title = excluded.clean_title,
					search_title = excluded.search_title,
					canonical_key = excluded.canonical_key,
					size_bytes = excluded.size_bytes,
					size_display = excluded.size_display,
					parent_path = excluded.parent_path,
					steam_appid = CASE WHEN games.steam_appid = 0 AND excluded.steam_appid > 0 THEN excluded.steam_appid ELSE games.steam_appid END,
					steam_synced = CASE WHEN games.steam_appid = 0 AND excluded.steam_appid > 0 THEN 1 ELSE games.steam_synced END,
					source_type = excluded.source_type,
					torrent_source = excluded.torrent_source,
					uris = excluded.uris,
					upload_date = CASE WHEN excluded.upload_date != '' THEN excluded.upload_date ELSE games.upload_date END,
					updated_at = CURRENT_TIMESTAMP
					RETURNING id`)

				rRows, err := tx.Query(sb.String(), args...)
				if err != nil {
					log.Printf("[Database] Multi-row batch upsert failed: %v", err)
					return err
				}
				for rRows.Next() {
					var id int64
					if err := rRows.Scan(&id); err == nil && seenIDs != nil {
						seenIDs[id] = struct{}{}
					}
				}
				if err := rRows.Err(); err != nil {
					rRows.Close()
					return err
				}
				rRows.Close()
			}

			return tx.Commit()
		}(); err != nil {
			return stats, err
		}

		if end < len(normalized) {
			time.Sleep(1 * time.Millisecond)
		}
	}

	return stats, nil
}

// FinalizeSourceSync updates parent_path if the source name changed and optionally prunes stale games
// belonging to sourceID that were not seen in the completed sync (always protecting favorites and active downloads).
func (d *Database) FinalizeSourceSync(sourceID, finalSourceName string, seenIDs map[int64]struct{}, pruneStale bool) (removed int, nameUpdated bool, err error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if strings.TrimSpace(finalSourceName) != "" {
		res, execErr := d.db.Exec(`UPDATE games SET parent_path = ? WHERE torrent_source = ? AND parent_path != ?`, finalSourceName, sourceID, finalSourceName)
		if execErr != nil {
			return 0, false, execErr
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			nameUpdated = true
		}
	}

	if !pruneStale || len(seenIDs) == 0 {
		return 0, nameUpdated, nil
	}

	rows, err := d.db.Query(`SELECT id FROM games WHERE torrent_source = ?`, sourceID)
	if err != nil {
		return 0, nameUpdated, err
	}
	var staleIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			if _, ok := seenIDs[id]; !ok {
				staleIDs = append(staleIDs, id)
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, nameUpdated, err
	}
	rows.Close()

	if len(staleIDs) == 0 {
		return 0, nameUpdated, nil
	}

	tx, err := d.db.Begin()
	if err != nil {
		return 0, nameUpdated, err
	}
	defer tx.Rollback()

	const deleteChunk = 400
	for i := 0; i < len(staleIDs); i += deleteChunk {
		end := i + deleteChunk
		if end > len(staleIDs) {
			end = len(staleIDs)
		}
		sub := staleIDs[i:end]
		placeholders := make([]string, len(sub))
		args := make([]interface{}, 0, len(sub)+1)
		args = append(args, sourceID)
		for k, id := range sub {
			placeholders[k] = "?"
			args = append(args, id)
		}
		query := fmt.Sprintf(`
			DELETE FROM games
			WHERE torrent_source = ?
			  AND id IN (%s)
			  AND id NOT IN (SELECT game_id FROM favorites)
			  AND id NOT IN (SELECT game_id FROM downloads WHERE status IN ('queued','downloading','paused'))
		`, strings.Join(placeholders, ","))
		res, err := tx.Exec(query, args...)
		if err != nil {
			return removed, nameUpdated, err
		}
		if aff, _ := res.RowsAffected(); aff > 0 {
			removed += int(aff)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, nameUpdated, err
	}

	return removed, nameUpdated, nil
}

// UpsertTorrentGames adds or updates games imported from a Hydra torrent source
func (d *Database) UpsertTorrentGames(sourceID, sourceName string, items []HydraDownloadItem) error {
	if len(items) == 0 {
		return nil
	}
	steamIdx := d.BuildSteamTitleIndex()
	stats, err := d.UpsertTorrentGamesBatch(sourceID, sourceName, items, steamIdx, nil, nil)
	if err != nil {
		return err
	}
	if stats.Added > 0 || stats.Updated > 0 {
		d.InvalidateLibraryMatcher()
	}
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
