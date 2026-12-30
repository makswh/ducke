package database

import (
	"log"
	"time"

	"gamevault/pkg/remote"
	"gamevault/pkg/title"
)

func (d *Database) migrate() error {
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
		movies TEXT,
		genres TEXT,
		tags TEXT,
		developers TEXT,
		publishers TEXT,
		release_date TEXT,
		controller_support TEXT,
		pc_requirements TEXT,
		metacritic_score INTEGER DEFAULT 0,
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
		content_category TEXT DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_games_clean_title ON games(clean_title);
	CREATE INDEX IF NOT EXISTS idx_games_search_title ON games(search_title);
	CREATE INDEX IF NOT EXISTS idx_games_steam_appid ON games(steam_appid);
	CREATE INDEX IF NOT EXISTS idx_games_steam_synced ON games(steam_synced);
	CREATE INDEX IF NOT EXISTS idx_games_synced_appid ON games(steam_synced, steam_appid);
	CREATE INDEX IF NOT EXISTS idx_downloads_status ON downloads(status);
	`

	if _, err := d.db.Exec(schema); err != nil {
		return err
	}

	// Automatic schema migration for existing databases
	_, _ = d.db.Exec("ALTER TABLE games ADD COLUMN canonical_key TEXT DEFAULT ''")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_canonical_key ON games(canonical_key)")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN movies TEXT DEFAULT '[]'")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN review_score_desc TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN review_percent INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN total_reviews INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN total_positive INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN icon_url TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN tags TEXT DEFAULT '[]'")
	// Invalidate and delete any legacy cached steam_metadata where movies exist but lack modern HLS streams
	_, _ = d.db.Exec("DELETE FROM steam_metadata WHERE movies IS NOT NULL AND movies != '[]' AND movies != 'null' AND movies NOT LIKE '%hls%'")
	// Also mark those games as unsynced so background worker immediately refreshes them
	_, _ = d.db.Exec("UPDATE games SET steam_synced = 0 WHERE steam_appid > 0 AND steam_appid NOT IN (SELECT appid FROM steam_metadata)")
	// Invalidate horizontal capsules (e.g. 231x87, 616x353) stored in capsule_image so portrait 600x900 covers are used instead
	_, _ = d.db.Exec("UPDATE steam_metadata SET capsule_image = '' WHERE capsule_image LIKE '%capsule_231x87%' OR capsule_image LIKE '%capsule_616x353%' OR capsule_image LIKE '%capsule_467x181%' OR capsule_image LIKE '%header%'")
	_, _ = d.db.Exec(`
		CREATE TABLE IF NOT EXISTS stopgame_cache (
			cache_key TEXT PRIMARY KEY,
			response_json TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		);
	`)

	// Torrent sources and downloads support
	_, _ = d.db.Exec("ALTER TABLE games ADD COLUMN source_type TEXT DEFAULT 'ftp'")
	_, _ = d.db.Exec("ALTER TABLE games ADD COLUMN torrent_source TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE games ADD COLUMN uris TEXT DEFAULT '[]'")
	_, _ = d.db.Exec("ALTER TABLE games ADD COLUMN upload_date TEXT DEFAULT ''")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_source_type ON games(source_type)")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_torrent_source ON games(torrent_source)")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_source_id ON games(source_type, id DESC)")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_search_title ON games(search_title)")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_games_synced_appid ON games(steam_synced, steam_appid)")

	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN is_torrent INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN magnet_uri TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN is_ddl INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN ddl_host TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN current_part INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN total_parts INTEGER DEFAULT 0")
	_, _ = d.db.Exec("UPDATE games SET source_type = 'ddl' WHERE source_type = 'torrent' AND (uris LIKE '%http://%' OR uris LIKE '%https://%')")
	_, _ = d.db.Exec("UPDATE steam_metadata SET title = '' WHERE title LIKE 'Steam App %'")

	// Favorites and offline backlog table
	_, _ = d.db.Exec(`
		CREATE TABLE IF NOT EXISTS favorites (
			game_id INTEGER PRIMARY KEY,
			status TEXT NOT NULL DEFAULT 'planned',
			game_data TEXT NOT NULL DEFAULT '',
			added_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			custom_exe_path TEXT NOT NULL DEFAULT '',
			launch_arguments TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS idx_favorites_status ON favorites(status);
	`)
	_, _ = d.db.Exec(`ALTER TABLE favorites ADD COLUMN custom_exe_path TEXT NOT NULL DEFAULT ''`)
	_, _ = d.db.Exec(`ALTER TABLE favorites ADD COLUMN launch_arguments TEXT NOT NULL DEFAULT ''`)
	_, _ = d.db.Exec(`UPDATE downloads SET downloaded_bytes = total_bytes WHERE status = 'completed' AND total_bytes > 0 AND downloaded_bytes < total_bytes`)

	// Versioned metadata/title recomputation table
	_, _ = d.db.Exec(`
		CREATE TABLE IF NOT EXISTS app_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT ''
		);
	`)

	// Community P2P tables
	_, _ = d.db.Exec(`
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
			created_at INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_comm_msg_room_ts ON community_messages(room_id, timestamp DESC, lamport_clock DESC);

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
			raw_envelope BLOB
		);
		CREATE INDEX IF NOT EXISTS idx_comm_dm_peer_ts ON community_dms(peer_id, timestamp DESC);
		CREATE INDEX IF NOT EXISTS idx_comm_dm_pending ON community_dms(delivery_status) WHERE delivery_status = 'pending';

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
		CREATE INDEX IF NOT EXISTS idx_comm_shares_room ON community_shares(room_id, updated_at DESC);
		CREATE INDEX IF NOT EXISTS idx_comm_shares_hash ON community_shares(manifest_hash);

		CREATE TABLE IF NOT EXISTS community_share_tombstones (
			share_id TEXT PRIMARY KEY,
			room_id TEXT NOT NULL,
			deleted_by TEXT NOT NULL,
			deleted_at INTEGER NOT NULL,
			tombstone_json TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_comm_share_tombstones_room ON community_share_tombstones(room_id, deleted_at DESC);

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
		CREATE INDEX IF NOT EXISTS idx_chat_files_manifest ON community_chat_files(manifest_hash);
		CREATE INDEX IF NOT EXISTS idx_chat_files_msg ON community_chat_files(msg_id);
		CREATE INDEX IF NOT EXISTS idx_chat_files_scope ON community_chat_files(scope, room_id, peer_id);
	`)

	// P2P download columns
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN is_p2p INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN community_room_id TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN community_share_id TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN community_manifest_hash TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN content_category TEXT DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN is_directory INTEGER DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE downloads ADD COLUMN selected_files_json TEXT DEFAULT ''")

	// Community messenger & room notification columns / tables
	_, _ = d.db.Exec("ALTER TABLE community_rooms ADD COLUMN notify_mode TEXT NOT NULL DEFAULT 'default'")
	_, _ = d.db.Exec("ALTER TABLE community_messages ADD COLUMN edited_at INTEGER NOT NULL DEFAULT 0")
	_, _ = d.db.Exec("ALTER TABLE community_dms ADD COLUMN edited_at INTEGER NOT NULL DEFAULT 0")
	_, _ = d.db.Exec(`
		CREATE TABLE IF NOT EXISTS community_pinned_messages (
			room_id TEXT NOT NULL,
			msg_id TEXT NOT NULL,
			pinned_by TEXT NOT NULL,
			pinned_at INTEGER NOT NULL,
			pin_json TEXT DEFAULT '',
			PRIMARY KEY (room_id, msg_id)
		);
		CREATE INDEX IF NOT EXISTS idx_comm_pinned_room ON community_pinned_messages(room_id, pinned_at DESC);
	`)

	// Metadata provenance & P2P cache exchange tables
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN source TEXT NOT NULL DEFAULT 'steam'")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN source_peer_id TEXT NOT NULL DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN source_room_id TEXT NOT NULL DEFAULT ''")
	_, _ = d.db.Exec("ALTER TABLE steam_metadata ADD COLUMN trust_rank INTEGER NOT NULL DEFAULT 100")
	_, _ = d.db.Exec("CREATE INDEX IF NOT EXISTS idx_steam_metadata_source_peer ON steam_metadata(source_peer_id)")

	_, _ = d.db.Exec(`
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
		CREATE INDEX IF NOT EXISTS idx_meta_mappings_search ON metadata_title_mappings(search_title);
		CREATE INDEX IF NOT EXISTS idx_meta_mappings_source_peer ON metadata_title_mappings(source_peer_id);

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
		CREATE INDEX IF NOT EXISTS idx_steam_reviews_appid ON steam_reviews_cache(appid);
		CREATE INDEX IF NOT EXISTS idx_steam_reviews_source_peer ON steam_reviews_cache(source_peer_id);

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
		CREATE INDEX IF NOT EXISTS idx_steam_img_lru ON steam_image_cache(last_accessed_at ASC);
		CREATE INDEX IF NOT EXISTS idx_steam_img_hash ON steam_image_cache(content_hash);
		CREATE INDEX IF NOT EXISTS idx_steam_img_source_peer ON steam_image_cache(source_peer_id);
	`)

	// Backfill missing canonical keys and trigger non-blocking title recomputation when algorithm upgrades
	go d.BackfillCanonicalKeys()
	go d.recomputeTitleKeysIfNeeded("2")

	return nil
}

// recomputeTitleKeysIfNeeded runs a one-time non-blocking batch recomputation of clean_title,
// search_title, and canonical_key whenever the title pipeline version changes.
func (d *Database) recomputeTitleKeysIfNeeded(targetVersion string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Database] Recovered from panic in recomputeTitleKeysIfNeeded: %v", r)
		}
	}()

	var currentVersion string
	_ = d.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'title_algo_version'`).Scan(&currentVersion)
	if currentVersion == targetVersion {
		return
	}

	const batchSize = 500
	var lastID int64
	updatedTotal := 0

	for {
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

		if len(updates) > 0 {
			d.writeMu.Lock()
			if tx, err := d.db.Begin(); err == nil {
				if stmt, err := tx.Prepare(`UPDATE games SET clean_title = ?, search_title = ?, canonical_key = ? WHERE id = ?`); err == nil {
					for _, u := range updates {
						_, _ = stmt.Exec(u.cleanTitle, u.searchTitle, u.canonicalKey, u.id)
					}
					stmt.Close()
				}
				if err := tx.Commit(); err == nil {
					updatedTotal += len(updates)
				}
			}
			d.writeMu.Unlock()
		}

		if count < batchSize {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	d.writeMu.Lock()
	_, _ = d.db.Exec(`
		INSERT INTO app_meta (key, value) VALUES ('title_algo_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, targetVersion)
	d.writeMu.Unlock()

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

	d.writeMu.Lock()
	defer d.writeMu.Unlock()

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

	if len(items) == 0 {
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
