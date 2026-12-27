package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

var profileScopedTables = [...]string{
	"community_rooms",
	"community_peers",
	"community_messages",
	"community_dms",
	"community_shares",
	"community_share_tombstones",
	"community_chat_files",
	"downloads",
}

func swapProfileTable(tx *sql.Tx, table, from, to string) error {
	where := ""
	if table == "downloads" {
		where = " WHERE is_p2p = 1"
	}
	backup := "saved_" + table
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS " + backup + " AS SELECT '' AS saved_profile, * FROM " + table + " WHERE 0"); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM "+backup+" WHERE saved_profile = ?", from); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO "+backup+" SELECT ?, * FROM "+table+where, from); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM " + table + where); err != nil {
		return err
	}
	var cols string
	if err := tx.QueryRow(`SELECT group_concat('"' || replace(name, '"', '""') || '"', ',') FROM pragma_table_info(?)`, table).Scan(&cols); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO "+table+" SELECT "+cols+" FROM "+backup+" WHERE saved_profile = ?", to); err != nil {
		return err
	}
	return nil
}

// ActivateQualityProfile runs before any manager loads tasks. Save the old
// profile's local tables and restore the target in one SQLite transaction.
func (d *Database) ActivateQualityProfile(from, to string, rooms []CommunityRoomRecord, rights []QualityRow) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS community_active_profile (id INTEGER PRIMARY KEY, peer TEXT NOT NULL)`); err != nil {
		return err
	}
	var active string
	if err = tx.QueryRow(`SELECT COALESCE((SELECT peer FROM community_active_profile WHERE id = 1), ?)`, from).Scan(&active); err != nil {
		return err
	}
	if active != to {
		if active != from {
			return fmt.Errorf("активный профиль изменился")
		}
		for _, table := range profileScopedTables {
			if err = swapProfileTable(tx, table, from, to); err != nil {
				return err
			}
		}
	}
	for _, r := range rooms {
		_, err = tx.Exec(`
			INSERT INTO community_rooms (
				room_id, rendezvous_id, signal_url, room_key_enc, key_epoch,
				manifest_json, manifest_version, is_public, unread_count, last_read_ts,
				joined_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)
			ON CONFLICT(room_id) DO NOTHING
		`, r.RoomID, r.RendezvousID, r.SignalURL, r.RoomKey, r.KeyEpoch, r.ManifestJSON, r.ManifestVersion, r.IsPublic, r.JoinedAt, r.UpdatedAt)
		if err != nil {
			return err
		}
	}
	for _, v := range rights {
		if !json.Valid([]byte(v.Payload)) {
			return fmt.Errorf("повреждены подтверждения")
		}
		if _, err = tx.Exec(`
			INSERT INTO community_quality_v1 VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(profile, room, kind, object_key) DO UPDATE SET
				revision = excluded.revision,
				payload  = excluded.payload
			WHERE excluded.revision > revision
		`, to, v.Room, v.Kind, v.Key, v.Revision, v.Payload); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`INSERT OR REPLACE INTO community_active_profile VALUES (1, ?)`, to); err != nil {
		return err
	}
	return tx.Commit()
}
