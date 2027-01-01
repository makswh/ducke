package database

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"gamevault/pkg/remote"
	"gamevault/pkg/title"
)

const latestSchemaVersion = 2

type schemaMigration struct {
	version int
	name    string
	fn      func(tx *sql.Tx) error
}

var schemaMigrations = []schemaMigration{
	{
		version: 1,
		name:    "baseline_schema_and_legacy_upgrade",
		fn:      migrateBaselineV1,
	},
	{
		version: 2,
		name:    "community_attachment_indexes_and_games_fts",
		fn:      migrateV2,
	},
}

func (d *Database) schemaVersion() (int, error) {
	var version int
	if err := d.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func tableHasColumn(tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func ensureColumn(tx *sql.Tx, table, column, columnDef string) error {
	exists, err := tableHasColumn(tx, table, column)
	if err != nil {
		return fmt.Errorf("inspect column %s.%s: %w", table, column, err)
	}
	if exists {
		return nil
	}
	if _, err := tx.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, columnDef)); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}
	return nil
}

func (d *Database) migrate() error {
	currentVersion, err := d.schemaVersion()
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for _, m := range schemaMigrations {
		if m.version <= currentVersion {
			continue
		}
		if err := d.withWriteTx(func(tx *sql.Tx) error {
			if err := m.fn(tx); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, m.version))
			return err
		}); err != nil {
			return fmt.Errorf("migration v%d (%s) failed: %w", m.version, m.name, err)
		}
		log.Printf("[Database] Applied migration v%d: %s", m.version, m.name)
		currentVersion = m.version
	}

	d.startBackgroundMaintenance()
	return nil
}

func (d *Database) startBackgroundMaintenance() {
	d.wg.Add(2)
	go func() {
		defer d.wg.Done()
		d.BackfillCanonicalKeys()
	}()
	go func() {
		defer d.wg.Done()
		d.recomputeTitleKeysIfNeeded("2")
	}()
}

func migrateBaselineV1(tx *sql.Tx) error {
	schema := `
	CREATE TABLE IF NOT EXISTS games (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		raw_name TEXT NOT NULL,
		clean_title TEXT NOT NULL,
		search_title TEXT NOT NULL,
		canonical_key TEXT DEFAULT '',
		remote_path TEXT NOT NULL UNIQUE,
		size_bytes INTEGER DEFAULT 0,
		size_display TEXT DEFAULT '',
		is_directory INTEGER DEFAULT 1,
		is_collection INTEGER DEFAULT 0,
		parent_path TEXT DEFAULT '',
		steam_appid INTEGER DEFAULT 0,
		steam_synced INTEGER DEFAULT 0,
		source_type TEXT DEFAULT 'ftp',
		torrent_source TEXT DEFAULT '',
		uris TEXT DEFAULT '[]',
		upload_date TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS steam_metadata (
		appid INTEGER PRIMARY KEY,
		title TEXT NOT NULL,
		short_description TEXT,
		detailed_description TEXT,
		header_image TEXT,
		capsule_image TEXT,
		background_image TEXT,
		screenshots TEXT,
		movies TEXT DEFAULT '[]',
		genres TEXT,
		tags TEXT DEFAULT '[]',
		developers TEXT,
		publishers TEXT,
		release_date TEXT,
		controller_support TEXT,
		pc_requirements TEXT,
		metacritic_score INTEGER DEFAULT 0,
		review_score_desc TEXT DEFAULT '',
		review_percent INTEGER DEFAULT 0,
		total_reviews INTEGER DEFAULT 0,
		total_positive INTEGER DEFAULT 0,
		icon_url TEXT DEFAULT '',
		source TEXT NOT NULL DEFAULT 'steam',
		source_peer_id TEXT NOT NULL DEFAULT '',
		source_room_id TEXT NOT NULL DEFAULT '',
		trust_rank INTEGER NOT NULL DEFAULT 100,
		cached_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS downloads (
		id TEXT PRIMARY KEY,
		game_id INTEGER DEFAULT 0,
		game_title TEXT NOT NULL,
		remote_path TEXT NOT NULL,
		local_path TEXT NOT NULL,
		total_bytes INTEGER DEFAULT 0,
		downloaded_bytes INTEGER DEFAULT 0,
		status TEXT DEFAULT 'queued',
		error_message TEXT DEFAULT '',
		is_torrent INTEGER DEFAULT 0,
		magnet_uri TEXT DEFAULT '',
		is_ddl INTEGER DEFAULT 0,
		ddl_host TEXT DEFAULT '',
		current_part INTEGER DEFAULT 0,
		total_parts INTEGER DEFAULT 0,
		is_p2p INTEGER DEFAULT 0,
		community_room_id TEXT DEFAULT '',
		community_share_id TEXT DEFAULT '',
		community_manifest_hash TEXT DEFAULT '',
		content_category TEXT DEFAULT '',
		is_directory INTEGER DEFAULT 0,
		selected_files_json TEXT DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS stopgame_cache (
		cache_key TEXT PRIMARY KEY,
		response_json TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS favorites (
		game_id INTEGER PRIMARY KEY,
		status TEXT NOT NULL DEFAULT 'planned',
		game_data TEXT NOT NULL DEFAULT '',
		added_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		custom_exe_path TEXT NOT NULL DEFAULT '',
		launch_arguments TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS app_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS community_rooms (
		room_id TEXT PRIMARY KEY,
		rendezvous_id TEXT NOT NULL,
		signal_url TEXT NOT NULL,
		room_key_enc BLOB NOT NULL,
		key_epoch INTEGER NOT NULL DEFAULT 1,
		manifest_json TEXT NOT NULL,
		manifest_version INTEGER NOT NULL DEFAULT 1,
		is_public INTEGER DEFAULT 0,
		unread_count INTEGER DEFAULT 0,
		last_read_ts INTEGER DEFAULT 0,
		notify_mode TEXT NOT NULL DEFAULT 'default',
		joined_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS community_peers (
		peer_id TEXT PRIMARY KEY,
		sign_pub_key BLOB NOT NULL,
		box_pub_key BLOB NOT NULL,
		nickname TEXT NOT NULL DEFAULT '',
		avatar_hash TEXT DEFAULT '',
		last_seen_at INTEGER NOT NULL DEFAULT 0,
		is_blocked INTEGER DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS community_messages (
		msg_id TEXT PRIMARY KEY,
		room_id TEXT NOT NULL,
		sender_peer_id TEXT NOT NULL,
		key_epoch INTEGER NOT NULL,
		lamport_clock INTEGER NOT NULL,
		timestamp INTEGER NOT NULL,
		kind TEXT NOT NULL DEFAULT 'text',
		body TEXT NOT NULL DEFAULT '',
		reply_to_msg_id TEXT DEFAULT '',
		attachment_json TEXT DEFAULT '',
		raw_envelope BLOB,
		created_at INTEGER NOT NULL,
		edited_at INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS community_dms (
		msg_id TEXT PRIMARY KEY,
		peer_id TEXT NOT NULL,
		direction TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		kind TEXT NOT NULL DEFAULT 'text',
		body TEXT NOT NULL DEFAULT '',
		reply_to_msg_id TEXT DEFAULT '',
		attachment_json TEXT DEFAULT '',
		delivery_status TEXT NOT NULL DEFAULT 'pending',
		raw_envelope BLOB,
		edited_at INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS community_shares (
		share_id TEXT PRIMARY KEY,
		room_id TEXT NOT NULL,
		owner_peer_id TEXT NOT NULL,
		manifest_hash TEXT NOT NULL,
		title TEXT NOT NULL,
		description TEXT DEFAULT '',
		version TEXT DEFAULT '',
		tags_json TEXT DEFAULT '[]',
		steam_appid INTEGER DEFAULT 0,
		custom_cover_hash TEXT DEFAULT '',
		total_bytes INTEGER DEFAULT 0,
		file_count INTEGER DEFAULT 0,
		manifest_json TEXT NOT NULL,
		local_path TEXT DEFAULT '',
		is_seeding INTEGER DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS community_share_tombstones (
		share_id TEXT PRIMARY KEY,
		room_id TEXT NOT NULL,
		deleted_by TEXT NOT NULL,
		deleted_at INTEGER NOT NULL,
		tombstone_json TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS community_chat_files (
		file_id TEXT PRIMARY KEY,
		scope TEXT NOT NULL,
		room_id TEXT DEFAULT '',
		peer_id TEXT DEFAULT '',
		sender_peer_id TEXT NOT NULL,
		msg_id TEXT DEFAULT '',
		manifest_hash TEXT NOT NULL,
		file_name TEXT NOT NULL,
		total_bytes INTEGER NOT NULL,
		piece_size INTEGER NOT NULL,
		piece_count INTEGER NOT NULL,
		file_key BLOB NOT NULL,
		manifest_json TEXT DEFAULT '',
		local_path TEXT DEFAULT '',
		is_seeding INTEGER DEFAULT 0,
		created_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS community_pinned_messages (
		room_id TEXT NOT NULL,
		msg_id TEXT NOT NULL,
		pinned_by TEXT NOT NULL,
		pinned_at INTEGER NOT NULL,
		pin_json TEXT DEFAULT '',
		PRIMARY KEY (room_id, msg_id)
	);

	CREATE TABLE IF NOT EXISTS metadata_title_mappings (
		canonical_key TEXT PRIMARY KEY,
		search_title TEXT NOT NULL DEFAULT '',
		clean_title TEXT NOT NULL DEFAULT '',
		appid INTEGER NOT NULL,
		source TEXT NOT NULL DEFAULT 'steam',
		source_peer_id TEXT NOT NULL DEFAULT '',
		source_room_id TEXT NOT NULL DEFAULT '',
		trust_rank INTEGER NOT NULL DEFAULT 100,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS steam_reviews_cache (
		cache_key TEXT PRIMARY KEY,
		appid INTEGER NOT NULL,
		language TEXT NOT NULL,
		cursor TEXT NOT NULL,
		response_json TEXT NOT NULL,
		source TEXT NOT NULL DEFAULT 'steam',
		source_peer_id TEXT NOT NULL DEFAULT '',
		trust_rank INTEGER NOT NULL DEFAULT 100,
		cached_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS steam_image_cache (
		url_key TEXT PRIMARY KEY,
		content_hash TEXT NOT NULL,
		mime_type TEXT NOT NULL,
		size_bytes INTEGER NOT NULL,
		appid INTEGER NOT NULL DEFAULT 0,
		asset_kind TEXT NOT NULL DEFAULT '',
		source TEXT NOT NULL DEFAULT 'steam',
		source_peer_id TEXT NOT NULL DEFAULT '',
		trust_rank INTEGER NOT NULL DEFAULT 100,
		created_at INTEGER NOT NULL,
		last_accessed_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS community_quality_v1 (
		profile    TEXT    NOT NULL,
		room       TEXT    NOT NULL,
		kind       TEXT    NOT NULL,
		object_key TEXT    NOT NULL,
		revision   INTEGER NOT NULL,
		payload    TEXT    NOT NULL,
		PRIMARY KEY(profile, room, kind, object_key)
	) WITHOUT ROWID;
	`
	if _, err := tx.Exec(schema); err != nil {
		return err
	}

	// Ensure legacy pre-v1 databases receive all expected columns before creating indexes.
	cols := []struct {
		table string
		name  string
		def   string
	}{
		{"games", "canonical_key", "TEXT DEFAULT ''"},
		{"games", "source_type", "TEXT DEFAULT 'ftp'"},
		{"games", "torrent_source", "TEXT DEFAULT ''"},
		{"games", "uris", "TEXT DEFAULT '[]'"},
		{"games", "upload_date", "TEXT DEFAULT ''"},

		{"steam_metadata", "movies", "TEXT DEFAULT '[]'"},
		{"steam_metadata", "review_score_desc", "TEXT DEFAULT ''"},
		{"steam_metadata", "review_percent", "INTEGER DEFAULT 0"},
		{"steam_metadata", "total_reviews", "INTEGER DEFAULT 0"},
		{"steam_metadata", "total_positive", "INTEGER DEFAULT 0"},
		{"steam_metadata", "icon_url", "TEXT DEFAULT ''"},
		{"steam_metadata", "tags", "TEXT DEFAULT '[]'"},
		{"steam_metadata", "source", "TEXT NOT NULL DEFAULT 'steam'"},
		{"steam_metadata", "source_peer_id", "TEXT NOT NULL DEFAULT ''"},
		{"steam_metadata", "source_room_id", "TEXT NOT NULL DEFAULT ''"},
		{"steam_metadata", "trust_rank", "INTEGER NOT NULL DEFAULT 100"},

		{"downloads", "is_torrent", "INTEGER DEFAULT 0"},
		{"downloads", "magnet_uri", "TEXT DEFAULT ''"},
		{"downloads", "is_ddl", "INTEGER DEFAULT 0"},
		{"downloads", "ddl_host", "TEXT DEFAULT ''"},
		{"downloads", "current_part", "INTEGER DEFAULT 0"},
		{"downloads", "total_parts", "INTEGER DEFAULT 0"},
		{"downloads", "is_p2p", "INTEGER DEFAULT 0"},
		{"downloads", "community_room_id", "TEXT DEFAULT ''"},
		{"downloads", "community_share_id", "TEXT DEFAULT ''"},
		{"downloads", "community_manifest_hash", "TEXT DEFAULT ''"},
		{"downloads", "content_category", "TEXT DEFAULT ''"},
		{"downloads", "is_directory", "INTEGER DEFAULT 0"},
		{"downloads", "selected_files_json", "TEXT DEFAULT ''"},

		{"favorites", "custom_exe_path", "TEXT NOT NULL DEFAULT ''"},
		{"favorites", "launch_arguments", "TEXT NOT NULL DEFAULT ''"},

		{"community_rooms", "notify_mode", "TEXT NOT NULL DEFAULT 'default'"},
		{"community_messages", "edited_at", "INTEGER NOT NULL DEFAULT 0"},
		{"community_dms", "edited_at", "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, c := range cols {
		if err := ensureColumn(tx, c.table, c.name, c.def); err != nil {
			return err
		}
	}

	indexes := `
	CREATE INDEX IF NOT EXISTS idx_games_clean_title ON games(clean_title);
	CREATE INDEX IF NOT EXISTS idx_games_search_title ON games(search_title);
	CREATE INDEX IF NOT EXISTS idx_games_steam_appid ON games(steam_appid);
	CREATE INDEX IF NOT EXISTS idx_games_steam_synced ON games(steam_synced);
	CREATE INDEX IF NOT EXISTS idx_games_synced_appid ON games(steam_synced, steam_appid);
	CREATE INDEX IF NOT EXISTS idx_games_canonical_key ON games(canonical_key);
	CREATE INDEX IF NOT EXISTS idx_games_source_type ON games(source_type);
	CREATE INDEX IF NOT EXISTS idx_games_torrent_source ON games(torrent_source);
	CREATE INDEX IF NOT EXISTS idx_games_source_id ON games(source_type, id DESC);
	CREATE INDEX IF NOT EXISTS idx_downloads_status ON downloads(status);
	CREATE INDEX IF NOT EXISTS idx_favorites_status ON favorites(status);
	CREATE INDEX IF NOT EXISTS idx_comm_msg_room_ts ON community_messages(room_id, timestamp DESC, lamport_clock DESC);
	CREATE INDEX IF NOT EXISTS idx_comm_dm_peer_ts ON community_dms(peer_id, timestamp DESC);
	CREATE INDEX IF NOT EXISTS idx_comm_dm_pending ON community_dms(delivery_status) WHERE delivery_status = 'pending';
	CREATE INDEX IF NOT EXISTS idx_comm_shares_room ON community_shares(room_id, updated_at DESC);
	CREATE INDEX IF NOT EXISTS idx_comm_shares_hash ON community_shares(manifest_hash);
	CREATE INDEX IF NOT EXISTS idx_comm_share_tombstones_room ON community_share_tombstones(room_id, deleted_at DESC);
	CREATE INDEX IF NOT EXISTS idx_chat_files_manifest ON community_chat_files(manifest_hash);
	CREATE INDEX IF NOT EXISTS idx_chat_files_msg ON community_chat_files(msg_id);
	CREATE INDEX IF NOT EXISTS idx_chat_files_scope ON community_chat_files(scope, room_id, peer_id);
	CREATE INDEX IF NOT EXISTS idx_comm_pinned_room ON community_pinned_messages(room_id, pinned_at DESC);
	CREATE INDEX IF NOT EXISTS idx_steam_metadata_source_peer ON steam_metadata(source_peer_id);
	CREATE INDEX IF NOT EXISTS idx_meta_mappings_search ON metadata_title_mappings(search_title);
	CREATE INDEX IF NOT EXISTS idx_meta_mappings_source_peer ON metadata_title_mappings(source_peer_id);
	CREATE INDEX IF NOT EXISTS idx_steam_reviews_appid ON steam_reviews_cache(appid);
	CREATE INDEX IF NOT EXISTS idx_steam_reviews_source_peer ON steam_reviews_cache(source_peer_id);
	CREATE INDEX IF NOT EXISTS idx_steam_img_lru ON steam_image_cache(last_accessed_at ASC);
	CREATE INDEX IF NOT EXISTS idx_steam_img_hash ON steam_image_cache(content_hash);
	CREATE INDEX IF NOT EXISTS idx_steam_img_source_peer ON steam_image_cache(source_peer_id);
	`
	if _, err := tx.Exec(indexes); err != nil {
		return err
	}

	// One-time legacy data cleanups (only executed on pre-v1 databases).
	cleanups := []string{
		`DELETE FROM steam_metadata WHERE movies IS NOT NULL AND movies != '[]' AND movies != 'null' AND movies NOT LIKE '%hls%'`,
		`UPDATE games SET steam_synced = 0 WHERE steam_appid > 0 AND steam_appid NOT IN (SELECT appid FROM steam_metadata)`,
		`UPDATE steam_metadata SET capsule_image = '' WHERE capsule_image LIKE '%capsule_231x87%' OR capsule_image LIKE '%capsule_616x353%' OR capsule_image LIKE '%capsule_467x181%' OR capsule_image LIKE '%header%'`,
		`UPDATE games SET source_type = 'ddl' WHERE source_type = 'torrent' AND (uris LIKE '%http://%' OR uris LIKE '%https://%')`,
		`UPDATE steam_metadata SET title = '' WHERE title LIKE 'Steam App %'`,
		`UPDATE downloads SET downloaded_bytes = total_bytes WHERE status = 'completed' AND total_bytes > 0 AND downloaded_bytes < total_bytes`,
	}
	for _, q := range cleanups {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}

	return nil
}

func backfillAttachmentIndexColumn(tx *sql.Tx, table string) error {
	rows, err := tx.Query(fmt.Sprintf(`
		SELECT msg_id, kind, attachment_json
		FROM %s
		WHERE attachment_json != '' AND file_id = '' AND media_hash = ''
	`, table))
	if err != nil {
		return err
	}

	type attBackfill struct {
		msgID     string
		fileID    string
		mediaHash string
	}
	var updates []attBackfill
	for rows.Next() {
		var msgID, kind, attJSON string
		if err := rows.Scan(&msgID, &kind, &attJSON); err != nil {
			rows.Close()
			return err
		}
		fileID, mediaHash := extractAttachmentIndexFields(kind, attJSON)
		if fileID != "" || mediaHash != "" {
			updates = append(updates, attBackfill{
				msgID:     msgID,
				fileID:    fileID,
				mediaHash: mediaHash,
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(updates) == 0 {
		return nil
	}

	stmt, err := tx.Prepare(fmt.Sprintf(`UPDATE %s SET file_id = ?, media_hash = ? WHERE msg_id = ?`, table))
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, u := range updates {
		if _, err := stmt.Exec(u.fileID, u.mediaHash, u.msgID); err != nil {
			return err
		}
	}
	return nil
}

func migrateV2(tx *sql.Tx) error {
	cols := []struct {
		table string
		name  string
		def   string
	}{
		{"community_messages", "file_id", "TEXT NOT NULL DEFAULT ''"},
		{"community_messages", "media_hash", "TEXT NOT NULL DEFAULT ''"},
		{"community_dms", "file_id", "TEXT NOT NULL DEFAULT ''"},
		{"community_dms", "media_hash", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, c := range cols {
		if err := ensureColumn(tx, c.table, c.name, c.def); err != nil {
			return err
		}
	}

	if err := backfillAttachmentIndexColumn(tx, "community_messages"); err != nil {
		return fmt.Errorf("backfill community_messages: %w", err)
	}
	if err := backfillAttachmentIndexColumn(tx, "community_dms"); err != nil {
		return fmt.Errorf("backfill community_dms: %w", err)
	}

	indexes := `
	CREATE INDEX IF NOT EXISTS idx_comm_msg_file_id ON community_messages(file_id) WHERE file_id != '';
	CREATE INDEX IF NOT EXISTS idx_comm_msg_media_hash ON community_messages(media_hash) WHERE media_hash != '';
	CREATE INDEX IF NOT EXISTS idx_comm_dm_file_id ON community_dms(file_id) WHERE file_id != '';
	CREATE INDEX IF NOT EXISTS idx_comm_dm_media_hash ON community_dms(media_hash) WHERE media_hash != '';
	CREATE INDEX IF NOT EXISTS idx_comm_peers_avatar_hash ON community_peers(avatar_hash) WHERE avatar_hash != '';
	CREATE INDEX IF NOT EXISTS idx_comm_shares_cover_hash ON community_shares(custom_cover_hash) WHERE custom_cover_hash != '';
	CREATE INDEX IF NOT EXISTS idx_comm_msg_room_kind_ts ON community_messages(room_id, kind, timestamp DESC, lamport_clock DESC);
	CREATE INDEX IF NOT EXISTS idx_comm_dm_peer_kind_ts ON community_dms(peer_id, kind, timestamp DESC);
	`
	if _, err := tx.Exec(indexes); err != nil {
		return fmt.Errorf("create v2 indexes: %w", err)
	}

	ftsSQL := `
	CREATE VIRTUAL TABLE IF NOT EXISTS games_fts USING fts5(
		clean_title,
		raw_name,
		search_title,
		content='games',
		content_rowid='id',
		tokenize='unicode61 remove_diacritics 2'
	);

	CREATE TRIGGER IF NOT EXISTS trg_games_fts_ai AFTER INSERT ON games BEGIN
		INSERT INTO games_fts(rowid, clean_title, raw_name, search_title)
		VALUES (new.id, new.clean_title, new.raw_name, new.search_title);
	END;

	CREATE TRIGGER IF NOT EXISTS trg_games_fts_ad AFTER DELETE ON games BEGIN
		INSERT INTO games_fts(games_fts, rowid, clean_title, raw_name, search_title)
		VALUES ('delete', old.id, old.clean_title, old.raw_name, old.search_title);
	END;

	CREATE TRIGGER IF NOT EXISTS trg_games_fts_au AFTER UPDATE OF clean_title, raw_name, search_title ON games BEGIN
		INSERT INTO games_fts(games_fts, rowid, clean_title, raw_name, search_title)
		VALUES ('delete', old.id, old.clean_title, old.raw_name, old.search_title);
		INSERT INTO games_fts(rowid, clean_title, raw_name, search_title)
		VALUES (new.id, new.clean_title, new.raw_name, new.search_title);
	END;

	INSERT INTO games_fts(games_fts) VALUES('rebuild');
	`
	if _, err := tx.Exec(ftsSQL); err != nil {
		return fmt.Errorf("create games_fts: %w", err)
	}

	return nil
}

func (d *Database) isCancelled() bool {
	return d.ctx != nil && d.ctx.Err() != nil
}

// recomputeTitleKeysIfNeeded runs a one-time non-blocking batch recomputation of clean_title,
// search_title, and canonical_key whenever the title pipeline version changes.
func (d *Database) recomputeTitleKeysIfNeeded(targetVersion string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Database] Recovered from panic in recomputeTitleKeysIfNeeded: %v", r)
		}
	}()

	if d.isCancelled() {
		return
	}

	var currentVersion string
	_ = d.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'title_algo_version'`).Scan(&currentVersion)
	if currentVersion == targetVersion {
		return
	}

	const batchSize = 500
	var lastID int64
	updatedTotal := 0

	for {
		if d.isCancelled() {
			return
		}

		rows, err := d.db.Query(`
			SELECT id, raw_name, clean_title, search_title, canonical_key
			FROM games
			WHERE id > ?
			ORDER BY id ASC
			LIMIT ?
		`, lastID, batchSize)
		if err != nil {
			return
		}

		type updateRow struct {
			id           int64
			cleanTitle   string
			searchTitle  string
			canonicalKey string
		}
		var updates []updateRow
		count := 0

		for rows.Next() {
			var id int64
			var raw, curClean, curSearch, curCanonical string
			if err := rows.Scan(&id, &raw, &curClean, &curSearch, &curCanonical); err == nil {
				count++
				if id > lastID {
					lastID = id
				}
				src := raw
				if src == "" {
					src = curClean
				}
				newClean := remote.CleanDisplayTitle(src)
				if newClean == "" {
					newClean = curClean
				}
				newSearch := title.SanitizeForSteamSearch(newClean)
				newCanonical := title.CanonicalKey(newClean)
				if newClean != curClean || newSearch != curSearch || newCanonical != curCanonical {
					updates = append(updates, updateRow{
						id:           id,
						cleanTitle:   newClean,
						searchTitle:  newSearch,
						canonicalKey: newCanonical,
					})
				}
			}
		}
		rows.Close()

		if count == 0 {
			break
		}

		if d.isCancelled() {
			return
		}

		if len(updates) > 0 {
			err := d.withWriteTx(func(tx *sql.Tx) error {
				stmt, err := tx.Prepare(`UPDATE games SET clean_title = ?, search_title = ?, canonical_key = ? WHERE id = ?`)
				if err != nil {
					return err
				}
				defer stmt.Close()
				for _, u := range updates {
					if _, err := stmt.Exec(u.cleanTitle, u.searchTitle, u.canonicalKey, u.id); err != nil {
						return err
					}
				}
				return nil
			})
			if err == nil {
				updatedTotal += len(updates)
			}
		}

		if count < batchSize {
			break
		}
		if d.ctx != nil {
			select {
			case <-d.ctx.Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}

	if d.isCancelled() {
		return
	}

	_ = d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			INSERT INTO app_meta (key, value) VALUES ('title_algo_version', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, targetVersion)
		return err
	})

	if updatedTotal > 0 {
		d.InvalidateLibraryMatcher()
		log.Printf("[Database] Recomputed title keys (algo v%s) for %d games", targetVersion, updatedTotal)
	}
}

// BackfillCanonicalKeys ensures all legacy records have a precomputed canonical_key
func (d *Database) BackfillCanonicalKeys() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Database] Recovered from panic in BackfillCanonicalKeys: %v", r)
		}
	}()

	if d.isCancelled() {
		return
	}

	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if d.isCancelled() {
		return
	}

	rows, err := d.db.Query(`SELECT id, clean_title FROM games WHERE canonical_key IS NULL OR canonical_key = '' LIMIT 25000`)
	if err != nil {
		return
	}
	defer rows.Close()

	type keyItem struct {
		id    int64
		title string
	}
	var items []keyItem
	for rows.Next() {
		var it keyItem
		if err := rows.Scan(&it.id, &it.title); err == nil {
			items = append(items, it)
		}
	}
	rows.Close()

	if len(items) == 0 || d.isCancelled() {
		return
	}

	tx, err := d.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`UPDATE games SET canonical_key = ? WHERE id = ?`)
	if err != nil {
		return
	}
	defer stmt.Close()

	for _, it := range items {
		cKey := remote.CleanCanonicalKey(it.title)
		_, _ = stmt.Exec(cKey, it.id)
	}

	if err := tx.Commit(); err == nil {
		log.Printf("[Database] Backfilled canonical_key for %d games", len(items))
	}
}
