package database

import (
	"database/sql"
	"fmt"
	"time"
)

func (d *Database) SaveDownloadRecord(rec DownloadRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		now := time.Now().Unix()
		if rec.CreatedAt == 0 {
			rec.CreatedAt = now
		}
		rec.UpdatedAt = now

		if rec.Status == "completed" && rec.TotalBytes > 0 && rec.DownloadedBytes < rec.TotalBytes {
			rec.DownloadedBytes = rec.TotalBytes
		}

		isTorrentInt := 0
		if rec.IsTorrent {
			isTorrentInt = 1
		}
		isDDLInt := 0
		if rec.IsDDL {
			isDDLInt = 1
		}
		isP2PInt := 0
		if rec.IsP2P {
			isP2PInt = 1
		}
		isDirInt := 0
		if rec.IsDirectory {
			isDirInt = 1
		}

		_, err := d.db.Exec(`
			INSERT INTO downloads (
				id, game_id, game_title, remote_path, local_path, total_bytes, downloaded_bytes,
				status, error_message, is_torrent, magnet_uri, is_ddl, ddl_host, current_part, total_parts,
				is_p2p, is_directory, community_room_id, community_share_id, community_manifest_hash, content_category,
				selected_files_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				local_path = excluded.local_path,
				total_bytes = excluded.total_bytes,
				downloaded_bytes = excluded.downloaded_bytes,
				status = excluded.status,
				error_message = excluded.error_message,
				is_torrent = excluded.is_torrent,
				magnet_uri = excluded.magnet_uri,
				is_ddl = excluded.is_ddl,
				ddl_host = excluded.ddl_host,
				current_part = excluded.current_part,
				total_parts = excluded.total_parts,
				is_p2p = excluded.is_p2p,
				is_directory = excluded.is_directory,
				community_room_id = excluded.community_room_id,
				community_share_id = excluded.community_share_id,
				community_manifest_hash = excluded.community_manifest_hash,
				content_category = excluded.content_category,
				selected_files_json = excluded.selected_files_json,
				updated_at = excluded.updated_at
		`,
			rec.ID, rec.GameID, rec.GameTitle, rec.RemotePath, rec.LocalPath,
			rec.TotalBytes, rec.DownloadedBytes, rec.Status, rec.ErrorMessage,
			isTorrentInt, rec.MagnetURI, isDDLInt, rec.DDLHost, rec.CurrentPart, rec.TotalParts,
			isP2PInt, isDirInt, rec.CommunityRoomID, rec.CommunityShareID, rec.CommunityManifestHash, rec.ContentCategory,
			rec.SelectedFilesJSON, rec.CreatedAt, rec.UpdatedAt,
		)
		return err
	}, 3)
}

func (d *Database) GetAllDownloads() ([]DownloadRecord, error) {
	rows, err := d.db.Query(`
		SELECT id, game_id, game_title, remote_path, local_path, total_bytes, downloaded_bytes,
		       status, error_message, COALESCE(is_torrent, 0), COALESCE(magnet_uri, ''),
		       COALESCE(is_ddl, 0), COALESCE(ddl_host, ''), COALESCE(current_part, 0), COALESCE(total_parts, 0),
		       COALESCE(is_p2p, 0), COALESCE(is_directory, 0), COALESCE(community_room_id, ''), COALESCE(community_share_id, ''), COALESCE(community_manifest_hash, ''),
		       COALESCE(content_category, ''), COALESCE(selected_files_json, ''),
		       created_at, updated_at
		FROM downloads
		ORDER BY created_at DESC
	`)
	if err != nil {
		return make([]DownloadRecord, 0), err
	}
	defer rows.Close()

	records := make([]DownloadRecord, 0)
	for rows.Next() {
		var r DownloadRecord
		var isTorrentInt, isDDLInt, isP2PInt, isDirInt int
		if err := rows.Scan(
			&r.ID, &r.GameID, &r.GameTitle, &r.RemotePath, &r.LocalPath,
			&r.TotalBytes, &r.DownloadedBytes, &r.Status, &r.ErrorMessage,
			&isTorrentInt, &r.MagnetURI,
			&isDDLInt, &r.DDLHost, &r.CurrentPart, &r.TotalParts,
			&isP2PInt, &isDirInt, &r.CommunityRoomID, &r.CommunityShareID, &r.CommunityManifestHash,
			&r.ContentCategory, &r.SelectedFilesJSON,
			&r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.IsTorrent = isTorrentInt == 1
		r.IsDDL = isDDLInt == 1
		r.IsP2P = isP2PInt == 1
		r.IsDirectory = isDirInt == 1
		if r.Status == "completed" && r.TotalBytes > 0 && r.DownloadedBytes < r.TotalBytes {
			r.DownloadedBytes = r.TotalBytes
		}
		records = append(records, r)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// SaveTorrentProgress updates only an existing active torrent. A delayed tick
// must never recreate a deleted task or overwrite a pause or cancellation.
func (d *Database) SaveTorrentProgress(id string, downloaded int64, pause bool) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()

		_, err := d.db.Exec(`
			UPDATE downloads SET downloaded_bytes = ?, updated_at = ?,
				status = CASE WHEN ? THEN 'paused' ELSE status END
			WHERE id = ? AND is_torrent = 1 AND status = 'downloading'
				AND (downloaded_bytes <> ? OR ?)
		`, downloaded, time.Now().Unix(), pause, id, downloaded, pause)
		return err
	}, 3)
}

func (d *Database) DeleteDownloadRecord(id string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	_, err := d.db.Exec(`DELETE FROM downloads WHERE id = ?`, id)
	return err
}

func (d *Database) ClearCompletedDownloads() error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	_, err := d.db.Exec(`DELETE FROM downloads WHERE status IN ('completed', 'cancelled')`)
	return err
}

// GetDownloadRecord retrieves a download record by its unique task ID
func (d *Database) GetDownloadRecord(id string) (*DownloadRecord, error) {
	row := d.db.QueryRow(`
		SELECT id, game_id, game_title, remote_path, local_path, total_bytes, downloaded_bytes,
		       status, error_message, COALESCE(is_torrent, 0), COALESCE(magnet_uri, ''),
		       COALESCE(is_ddl, 0), COALESCE(ddl_host, ''), COALESCE(current_part, 0), COALESCE(total_parts, 0),
		       COALESCE(is_p2p, 0), COALESCE(is_directory, 0), COALESCE(community_room_id, ''), COALESCE(community_share_id, ''), COALESCE(community_manifest_hash, ''),
		       COALESCE(content_category, ''), COALESCE(selected_files_json, ''),
		       created_at, updated_at
		FROM downloads
		WHERE id = ?
	`, id)

	var r DownloadRecord
	var isTorrentInt, isDDLInt, isP2PInt, isDirInt int
	if err := row.Scan(
		&r.ID, &r.GameID, &r.GameTitle, &r.RemotePath, &r.LocalPath,
		&r.TotalBytes, &r.DownloadedBytes, &r.Status, &r.ErrorMessage,
		&isTorrentInt, &r.MagnetURI,
		&isDDLInt, &r.DDLHost, &r.CurrentPart, &r.TotalParts,
		&isP2PInt, &isDirInt, &r.CommunityRoomID, &r.CommunityShareID, &r.CommunityManifestHash,
		&r.ContentCategory, &r.SelectedFilesJSON,
		&r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	r.IsTorrent = isTorrentInt == 1
	r.IsDDL = isDDLInt == 1
	r.IsP2P = isP2PInt == 1
	r.IsDirectory = isDirInt == 1
	return &r, nil
}

// GetDownloadRecordByGameID retrieves the latest download record for a game
func (d *Database) GetDownloadRecordByGameID(gameID int64) (*DownloadRecord, error) {
	row := d.db.QueryRow(`
		SELECT id, game_id, game_title, remote_path, local_path, total_bytes, downloaded_bytes,
		       status, error_message, COALESCE(is_torrent, 0), COALESCE(magnet_uri, ''), created_at, updated_at
		FROM downloads
		WHERE game_id = ?
		ORDER BY updated_at DESC
		LIMIT 1
	`, gameID)

	var r DownloadRecord
	var isTorrentInt int
	if err := row.Scan(
		&r.ID, &r.GameID, &r.GameTitle, &r.RemotePath, &r.LocalPath,
		&r.TotalBytes, &r.DownloadedBytes, &r.Status, &r.ErrorMessage,
		&isTorrentInt, &r.MagnetURI,
		&r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return nil, err
	}
	r.IsTorrent = isTorrentInt == 1
	return &r, nil
}

func formatBytes(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
	)
	switch {
	case bytes >= tb:
		return fmt.Sprintf("%.2f TB", float64(bytes)/float64(tb))
	case bytes >= gb:
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.1f KB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
