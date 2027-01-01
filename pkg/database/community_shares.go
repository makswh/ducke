package database

import (
	"database/sql"
	"encoding/json"
	"time"
)

func (d *Database) UpsertCommunityShare(s CommunityShareRecord) error {
	return d.withWriteLock(func() error {
		now := time.Now().Unix()
		if s.CreatedAt == 0 {
			s.CreatedAt = now
		}
		if s.UpdatedAt == 0 {
			s.UpdatedAt = now
		}
		tagsBytes, _ := json.Marshal(s.Tags)
		if len(tagsBytes) == 0 {
			tagsBytes = []byte("[]")
		}
		seeding := 0
		if s.IsSeeding {
			seeding = 1
		}
		_, err := d.db.Exec(`
			INSERT INTO community_shares (
				share_id, room_id, owner_peer_id, manifest_hash, title, description, version,
				tags_json, steam_appid, custom_cover_hash, total_bytes, file_count,
				manifest_json, local_path, is_seeding, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(share_id) DO UPDATE SET
				manifest_hash = excluded.manifest_hash,
				title = excluded.title,
				description = excluded.description,
				version = excluded.version,
				tags_json = excluded.tags_json,
				steam_appid = excluded.steam_appid,
				custom_cover_hash = excluded.custom_cover_hash,
				total_bytes = excluded.total_bytes,
				file_count = excluded.file_count,
				manifest_json = excluded.manifest_json,
                local_path = CASE WHEN excluded.local_path != '' OR excluded.manifest_hash != community_shares.manifest_hash THEN excluded.local_path ELSE community_shares.local_path END,
                is_seeding = CASE WHEN excluded.local_path != '' OR excluded.manifest_hash != community_shares.manifest_hash THEN excluded.is_seeding ELSE community_shares.is_seeding END,
				updated_at = excluded.updated_at
		`, s.ShareID, s.RoomID, s.OwnerPeerID, s.ManifestHash, s.Title, s.Description, s.Version,
			string(tagsBytes), s.SteamAppID, s.CustomCoverHash, s.TotalBytes, s.FileCount,
			s.ManifestJSON, s.LocalPath, seeding, s.CreatedAt, s.UpdatedAt)
		return err
	})
}

func scanShareRow(row rowScanner) (CommunityShareRecord, error) {
	var s CommunityShareRecord
	var tagsJSON string
	var seeding int
	if err := row.Scan(&s.ShareID, &s.RoomID, &s.OwnerPeerID, &s.ManifestHash, &s.Title, &s.Description, &s.Version,
		&tagsJSON, &s.SteamAppID, &s.CustomCoverHash, &s.TotalBytes, &s.FileCount,
		&s.ManifestJSON, &s.LocalPath, &seeding, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return s, err
	}
	_ = json.Unmarshal([]byte(tagsJSON), &s.Tags)
	if s.Tags == nil {
		s.Tags = []string{}
	}
	s.IsSeeding = seeding == 1
	return s, nil
}

func (d *Database) GetRoomShares(roomID string) ([]CommunityShareRecord, error) {
	rows, err := d.db.Query(`
		SELECT share_id, room_id, owner_peer_id, manifest_hash, title, description, version,
		       tags_json, steam_appid, custom_cover_hash, total_bytes, file_count,
		       manifest_json, local_path, is_seeding, created_at, updated_at
		FROM community_shares WHERE room_id = ?
		ORDER BY updated_at DESC
	`, roomID)
	if err != nil {
		return []CommunityShareRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityShareRecord, 0)
	for rows.Next() {
		s, err := scanShareRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (d *Database) GetCommunityShare(shareID string) (*CommunityShareRecord, error) {
	row := d.db.QueryRow(`
		SELECT share_id, room_id, owner_peer_id, manifest_hash, title, description, version,
		       tags_json, steam_appid, custom_cover_hash, total_bytes, file_count,
		       manifest_json, local_path, is_seeding, created_at, updated_at
		FROM community_shares WHERE share_id = ?
	`, shareID)
	s, err := scanShareRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &s, nil
}

func (d *Database) GetSharesByManifestHash(manifestHash string) ([]CommunityShareRecord, error) {
	rows, err := d.db.Query(`
		SELECT share_id, room_id, owner_peer_id, manifest_hash, title, description, version,
		       tags_json, steam_appid, custom_cover_hash, total_bytes, file_count,
		       manifest_json, local_path, is_seeding, created_at, updated_at
		FROM community_shares WHERE manifest_hash = ?
	`, manifestHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommunityShareRecord
	for rows.Next() {
		if s, err := scanShareRow(rows); err == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

func (d *Database) DeleteCommunityShare(shareID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`DELETE FROM community_shares WHERE share_id = ?`, shareID)
		return err
	})
}

// AttachVerifiedShare never points a newer publication at an older download.
func (d *Database) AttachVerifiedShare(id, hash, path string, seed bool) (bool, error) {
	var ok bool
	err := d.withWriteLock(func() error {
		result, err := d.db.Exec("UPDATE community_shares SET local_path=?, is_seeding=? WHERE share_id=? AND manifest_hash=?", path, seed, id, hash)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		ok = n > 0
		return nil
	})
	return ok, err
}

func (d *Database) SetShareSeeding(shareID string, seeding bool, localPath string) error {
	return d.withWriteLock(func() error {
		flag := 0
		if seeding {
			flag = 1
		}
		if localPath != "" {
			_, err := d.db.Exec(`UPDATE community_shares SET is_seeding = ?, local_path = ?, updated_at = ? WHERE share_id = ?`,
				flag, localPath, time.Now().Unix(), shareID)
			return err
		}
		_, err := d.db.Exec(`UPDATE community_shares SET is_seeding = ?, updated_at = ? WHERE share_id = ?`,
			flag, time.Now().Unix(), shareID)
		return err
	})
}

func (d *Database) ClearShareLocalPath(shareID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_shares SET is_seeding = 0, local_path = '', updated_at = ? WHERE share_id = ?`,
			time.Now().Unix(), shareID)
		return err
	})
}

func (d *Database) UpsertShareTombstone(t CommunityShareTombstoneRecord) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			INSERT INTO community_share_tombstones (share_id, room_id, deleted_by, deleted_at, tombstone_json)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(share_id) DO UPDATE SET
				room_id = excluded.room_id,
				deleted_by = excluded.deleted_by,
				deleted_at = excluded.deleted_at,
				tombstone_json = excluded.tombstone_json
		`, t.ShareID, t.RoomID, t.DeletedBy, t.DeletedAt, t.TombstoneJSON)
		return err
	})
}

func (d *Database) GetShareTombstone(shareID string) (*CommunityShareTombstoneRecord, error) {
	row := d.db.QueryRow(`
		SELECT share_id, room_id, deleted_by, deleted_at, tombstone_json
		FROM community_share_tombstones WHERE share_id = ?
	`, shareID)
	var t CommunityShareTombstoneRecord
	if err := row.Scan(&t.ShareID, &t.RoomID, &t.DeletedBy, &t.DeletedAt, &t.TombstoneJSON); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

func (d *Database) GetRoomShareTombstones(roomID string) ([]CommunityShareTombstoneRecord, error) {
	rows, err := d.db.Query(`
		SELECT share_id, room_id, deleted_by, deleted_at, tombstone_json
		FROM community_share_tombstones
		WHERE room_id = ?
		ORDER BY deleted_at DESC
		LIMIT 500
	`, roomID)
	if err != nil {
		return []CommunityShareTombstoneRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityShareTombstoneRecord, 0)
	for rows.Next() {
		var t CommunityShareTombstoneRecord
		if err := rows.Scan(&t.ShareID, &t.RoomID, &t.DeletedBy, &t.DeletedAt, &t.TombstoneJSON); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (d *Database) PruneOldShareTombstones(beforeTs int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`DELETE FROM community_share_tombstones WHERE deleted_at < ?`, beforeTs)
		return err
	})
}
