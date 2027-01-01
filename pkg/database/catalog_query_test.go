package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestMigrationV1ToV2_BackfillsCommunityAttachmentIndexes(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "gamevault.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	v1Schema := `
	CREATE TABLE community_peers (
		peer_id TEXT PRIMARY KEY,
		sign_pub_key BLOB NOT NULL,
		box_pub_key BLOB NOT NULL,
		nickname TEXT NOT NULL DEFAULT '',
		avatar_hash TEXT DEFAULT '',
		last_seen_at INTEGER NOT NULL DEFAULT 0,
		is_blocked INTEGER DEFAULT 0
	);
	CREATE TABLE community_shares (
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
	CREATE TABLE community_messages (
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
	CREATE TABLE community_dms (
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
	CREATE TABLE games (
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
	CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '');
	INSERT INTO community_messages (msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp, kind, body, attachment_json, created_at)
	VALUES ('m-file-1', 'room-a', 'peer-1', 1, 1, 1000, 'file', '', '{"fileId":"file-room-123","name":"test.zip"}', 1000);
	INSERT INTO community_messages (msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp, kind, body, attachment_json, created_at)
	VALUES ('m-img-1', 'room-b', 'peer-1', 1, 2, 1001, 'image', '', '{"hash":"hash-room-xyz"}', 1001);
	INSERT INTO community_dms (msg_id, peer_id, direction, timestamp, kind, body, attachment_json, delivery_status)
	VALUES ('dm-file-1', 'peer-dm', 'out', 1002, 'file', '', '{"fileId":"file-dm-456","name":"doc.pdf"}', 'sent');
	INSERT INTO community_dms (msg_id, peer_id, direction, timestamp, kind, body, attachment_json, delivery_status)
	VALUES ('dm-img-1', 'peer-dm2', 'in', 1003, 'image', '', '{"hash":"hash-dm-abc"}', 'read');
	INSERT INTO games (raw_name, clean_title, search_title, remote_path)
	VALUES ('Cyberpunk 2077 [Repack]', 'Cyberpunk 2077', 'Cyberpunk 2077', 'magnet:?xt=urn:btih:cp77');
	PRAGMA user_version = 1;
	`
	if _, err := rawDB.Exec(v1Schema); err != nil {
		rawDB.Close()
		t.Fatalf("seed v1 db: %v", err)
	}
	rawDB.Close()

	db, err := InitDB(tempDir)
	if err != nil {
		t.Fatalf("InitDB v1->v2 failed: %v", err)
	}
	defer db.Close()

	var version int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != 2 {
		t.Fatalf("expected user_version=2, got %d", version)
	}

	// Verify backfilled file lookups
	scope, roomID, peerID, senderID, msgID, _, found := db.FindChatFileSourceMessage("file-room-123")
	if !found || scope != "room" || roomID != "room-a" || senderID != "peer-1" || msgID != "m-file-1" {
		t.Fatalf("unexpected room file lookup: found=%v scope=%s room=%s sender=%s msg=%s", found, scope, roomID, senderID, msgID)
	}
	scope, roomID, peerID, senderID, msgID, _, found = db.FindChatFileSourceMessage("file-dm-456")
	if !found || scope != "dm" || peerID != "peer-dm" || senderID != "" || msgID != "dm-file-1" {
		t.Fatalf("unexpected dm file lookup: found=%v scope=%s peer=%s sender=%s msg=%s", found, scope, peerID, senderID, msgID)
	}

	// Verify backfilled media lookups
	isPub, rooms, dms := db.FindMediaScopeForHash("hash-room-xyz")
	if isPub || len(rooms) != 1 || rooms[0] != "room-b" || len(dms) != 0 {
		t.Fatalf("unexpected room media lookup: pub=%v rooms=%v dms=%v", isPub, rooms, dms)
	}
	isPub, rooms, dms = db.FindMediaScopeForHash("hash-dm-abc")
	if isPub || len(rooms) != 0 || len(dms) != 1 || dms[0] != "peer-dm2" {
		t.Fatalf("unexpected dm media lookup: pub=%v rooms=%v dms=%v", isPub, rooms, dms)
	}

	// Verify EXPLAIN QUERY PLAN uses partial indexes (no full table SCAN)
	planChecks := []struct {
		query string
		arg   string
		index string
	}{
		{`EXPLAIN QUERY PLAN SELECT room_id, sender_peer_id, msg_id, attachment_json FROM community_messages WHERE file_id = ? AND file_id != '' LIMIT 1`, "file-room-123", "idx_comm_msg_file_id"},
		{`EXPLAIN QUERY PLAN SELECT peer_id, direction, msg_id, attachment_json FROM community_dms WHERE file_id = ? AND file_id != '' LIMIT 1`, "file-dm-456", "idx_comm_dm_file_id"},
		{`EXPLAIN QUERY PLAN SELECT DISTINCT room_id FROM community_messages WHERE media_hash = ? AND media_hash != ''`, "hash-room-xyz", "idx_comm_msg_media_hash"},
		{`EXPLAIN QUERY PLAN SELECT DISTINCT peer_id FROM community_dms WHERE media_hash = ? AND media_hash != ''`, "hash-dm-abc", "idx_comm_dm_media_hash"},
	}
	for _, pc := range planChecks {
		rows, err := db.db.Query(pc.query, pc.arg)
		if err != nil {
			t.Fatalf("explain failed for %s: %v", pc.index, err)
		}
		var plan strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err == nil {
				plan.WriteString(detail)
				plan.WriteRune(' ')
			}
		}
		rows.Close()
		if !strings.Contains(plan.String(), pc.index) {
			t.Errorf("expected query plan to use %s, got: %s", pc.index, plan.String())
		}
	}

	// Verify FTS5 rebuild indexed existing v1 game
	ids, err := db.SearchGameIDsFTS("cyberpunk", 10)
	if err != nil || len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("expected FTS5 match for pre-existing v1 game, got ids=%v err=%v", ids, err)
	}
}

func TestGamesFTS5_TriggersAndSearch(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.db.Exec(`
		INSERT INTO games (raw_name, clean_title, search_title, remote_path, source_type)
		VALUES
			('The Witcher 3 Wild Hunt', 'The Witcher 3: Wild Hunt', 'The Witcher 3 Wild Hunt', 'magnet:?xt=urn:btih:w3', 'torrent'),
			('Ведьмак 3 Дикая Охота', 'Ведьмак 3: Дикая Охота', 'Ведьмак 3 Дикая Охота', 'magnet:?xt=urn:btih:w3ru', 'torrent')
	`)
	if err != nil {
		t.Fatalf("insert games: %v", err)
	}

	// Latin prefix
	ids, err := db.SearchGameIDsFTS("witch", 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("expected 1 match for 'witch', got %v err=%v", ids, err)
	}

	// Cyrillic prefix
	ids, err = db.SearchGameIDsFTS("ведьм", 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("expected 1 match for 'ведьм', got %v err=%v", ids, err)
	}

	// Special characters / quotes safely sanitized
	ids, err = db.SearchGameIDsFTS(`"witcher"* (3):`, 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("expected sanitized FTS match, got %v err=%v", ids, err)
	}

	// UPDATE trigger keeps FTS in sync
	if _, err := db.db.Exec(`UPDATE games SET clean_title = 'Baldur Gate 3', search_title = 'Baldur Gate 3' WHERE id = 1`); err != nil {
		t.Fatalf("update game: %v", err)
	}
	if ids, _ := db.SearchGameIDsFTS("baldur", 10); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("expected FTS update trigger to find 'baldur', got %v", ids)
	}

	// DELETE trigger keeps FTS in sync
	if _, err := db.db.Exec(`DELETE FROM games WHERE id = 1`); err != nil {
		t.Fatalf("delete game: %v", err)
	}
	if ids, _ := db.SearchGameIDsFTS("baldur", 10); len(ids) != 0 {
		t.Fatalf("expected FTS delete trigger to remove 'baldur', got %v", ids)
	}
}

func TestScanGameLite_StripsMagnetAndPreservesSourceAndHosters(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	items := []HydraDownloadItem{
		{
			Title:    "Torrent Game",
			FileSize: "10 GB",
			URIs:     []string{"magnet:?xt=urn:btih:1234567890abcdef1234567890abcdef12345678&dn=TorrentGame"},
		},
		{
			Title:    "DDL Game",
			FileSize: "5 GB",
			URIs:     []string{"https://pixeldrain.com/u/abc123"},
		},
	}
	if err := db.UpsertTorrentGames("src1", "Source 1", items); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	list, err := db.GetTorrentGames()
	if err != nil || len(list) != 2 {
		t.Fatalf("GetTorrentGames expected 2, got %d err=%v", len(list), err)
	}

	var torrentID, ddlID int64
	for _, g := range list {
		if g.SourceType == "torrent" {
			torrentID = g.ID
			if g.MagnetURI != "" || len(g.URIs) != 0 || g.RemotePath != "" {
				t.Errorf("expected torrent lite row stripped, got magnet=%q uris=%v remote=%q", g.MagnetURI, g.URIs, g.RemotePath)
			}
		} else if g.SourceType == "ddl" {
			ddlID = g.ID
			if len(g.Hosters) != 1 || g.Hosters[0] != "PixelDrain" {
				t.Errorf("expected ddl Hosters=[PixelDrain], got %v", g.Hosters)
			}
			if g.MagnetURI != "" || len(g.URIs) != 0 || g.RemotePath != "" {
				t.Errorf("expected ddl lite row stripped, got magnet=%q uris=%v remote=%q", g.MagnetURI, g.URIs, g.RemotePath)
			}
		}
	}

	// Full detail lookup MUST preserve MagnetURI, URIs, and RemotePath
	fullTor, err := db.GetGameByID(torrentID)
	if err != nil || fullTor == nil || !strings.HasPrefix(fullTor.MagnetURI, "magnet:") || len(fullTor.URIs) != 1 {
		t.Fatalf("expected full torrent details preserved, got %+v err=%v", fullTor, err)
	}
	fullDDL, err := db.GetGameByID(ddlID)
	if err != nil || fullDDL == nil || len(fullDDL.URIs) != 1 || fullDDL.RemotePath == "" {
		t.Fatalf("expected full ddl details preserved, got %+v err=%v", fullDDL, err)
	}
}

func BenchmarkCommunityIndexedLookups(b *testing.B) {
	dir, err := os.MkdirTemp("", "ducke_bench_comm_*")
	if err != nil {
		b.Fatal(err)
	}
	defer os.RemoveAll(dir)

	db, err := InitDB(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	_ = db.withWriteTx(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`
			INSERT INTO community_messages (msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp, kind, body, attachment_json, file_id, media_hash, created_at)
			VALUES (?, 'room-bench', 'peer-1', 1, ?, ?, ?, '', ?, ?, ?, ?)
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for i := 0; i < 10000; i++ {
			fid := ""
			mhash := ""
			kind := "text"
			att := ""
			if i%10 == 0 {
				kind = "file"
				fid = fmt.Sprintf("fid-%d", i)
				att = fmt.Sprintf(`{"fileId":"%s","name":"f%d.bin"}`, fid, i)
			} else if i%10 == 1 {
				kind = "image"
				mhash = fmt.Sprintf("mh-%d", i)
				att = fmt.Sprintf(`{"hash":"%s"}`, mhash)
			}
			if _, err := stmt.Exec(fmt.Sprintf("m-%d", i), i, now+int64(i), kind, att, fid, mhash, now); err != nil {
				return err
			}
		}
		return nil
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, _, _, _, _, found := db.FindChatFileSourceMessage("fid-9990"); !found {
			b.Fatal("expected fid-9990 found")
		}
		if _, rooms, _ := db.FindMediaScopeForHash("mh-9991"); len(rooms) != 1 {
			b.Fatal("expected mh-9991 found")
		}
	}
}
