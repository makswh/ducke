package database

import (
	"database/sql"
	"strings"
	"time"
)

// CommunityChatFileRecord stores metadata, per-file encryption key, signed manifest,
// and local seeding state for direct chat/DM file attachments.
type CommunityChatFileRecord struct {
	FileID       string `json:"fileId"`
	Scope        string `json:"scope"` // "room" | "dm"
	RoomID       string `json:"roomId"`
	PeerID       string `json:"peerId"` // remote conversation partner for DM
	SenderPeerID string `json:"senderPeerId"`
	MsgID        string `json:"msgId"`
	ManifestHash string `json:"manifestHash"`
	FileName     string `json:"fileName"`
	TotalBytes   int64  `json:"totalBytes"`
	PieceSize    int64  `json:"pieceSize"`
	PieceCount   int    `json:"pieceCount"`
	FileKey      []byte `json:"-"`
	ManifestJSON string `json:"manifestJson,omitempty"`
	LocalPath    string `json:"localPath,omitempty"`
	IsSeeding    bool   `json:"isSeeding"`
	CreatedAt    int64  `json:"createdAt"`
}

func (d *Database) UpsertCommunityChatFile(r CommunityChatFileRecord) error {
	return d.withWriteLock(func() error {
		if r.CreatedAt == 0 {
			r.CreatedAt = time.Now().Unix()
		}
		isSeed := 0
		if r.IsSeeding {
			isSeed = 1
		}
		_, err := d.db.Exec(`
			INSERT INTO community_chat_files (
				file_id, scope, room_id, peer_id, sender_peer_id, msg_id,
				manifest_hash, file_name, total_bytes, piece_size, piece_count,
				file_key, manifest_json, local_path, is_seeding, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(file_id) DO UPDATE SET
				msg_id = CASE WHEN excluded.msg_id != '' THEN excluded.msg_id ELSE community_chat_files.msg_id END,
				manifest_json = CASE WHEN excluded.manifest_json != '' THEN excluded.manifest_json ELSE community_chat_files.manifest_json END,
				local_path = CASE WHEN excluded.local_path != '' THEN excluded.local_path ELSE community_chat_files.local_path END,
				is_seeding = CASE WHEN excluded.local_path != '' THEN excluded.is_seeding ELSE community_chat_files.is_seeding END
		`, r.FileID, r.Scope, r.RoomID, r.PeerID, r.SenderPeerID, r.MsgID,
			r.ManifestHash, r.FileName, r.TotalBytes, r.PieceSize, r.PieceCount,
			r.FileKey, r.ManifestJSON, r.LocalPath, isSeed, r.CreatedAt)
		return err
	})
}

func scanChatFileRecord(row interface{ Scan(dest ...any) error }) (*CommunityChatFileRecord, error) {
	var r CommunityChatFileRecord
	var isSeed int
	err := row.Scan(
		&r.FileID, &r.Scope, &r.RoomID, &r.PeerID, &r.SenderPeerID, &r.MsgID,
		&r.ManifestHash, &r.FileName, &r.TotalBytes, &r.PieceSize, &r.PieceCount,
		&r.FileKey, &r.ManifestJSON, &r.LocalPath, &isSeed, &r.CreatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	r.IsSeeding = isSeed != 0
	return &r, nil
}

const chatFileSelectCols = `
	file_id, scope, room_id, peer_id, sender_peer_id, msg_id,
	manifest_hash, file_name, total_bytes, piece_size, piece_count,
	file_key, manifest_json, local_path, is_seeding, created_at
`

func (d *Database) GetCommunityChatFile(fileID string) (*CommunityChatFileRecord, error) {
	row := d.db.QueryRow(`SELECT `+chatFileSelectCols+` FROM community_chat_files WHERE file_id = ?`, fileID)
	return scanChatFileRecord(row)
}

func (d *Database) GetCommunityChatFileByManifestHash(manifestHash string) (*CommunityChatFileRecord, error) {
	row := d.db.QueryRow(`SELECT `+chatFileSelectCols+` FROM community_chat_files WHERE manifest_hash = ? LIMIT 1`, manifestHash)
	return scanChatFileRecord(row)
}

func (d *Database) GetCommunityChatFileByMsgID(msgID string) (*CommunityChatFileRecord, error) {
	row := d.db.QueryRow(`SELECT `+chatFileSelectCols+` FROM community_chat_files WHERE msg_id = ? LIMIT 1`, msgID)
	return scanChatFileRecord(row)
}

func (d *Database) ListSeedingChatFiles() ([]CommunityChatFileRecord, error) {
	rows, err := d.db.Query(`SELECT ` + chatFileSelectCols + ` FROM community_chat_files WHERE is_seeding = 1 AND local_path != ''`)
	if err != nil {
		return []CommunityChatFileRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityChatFileRecord, 0)
	for rows.Next() {
		r, err := scanChatFileRecord(rows)
		if err != nil {
			return nil, err
		}
		if r != nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (d *Database) UpdateChatFileLocalState(fileID, localPath string, isSeeding bool) error {
	return d.withWriteLock(func() error {
		isSeed := 0
		if isSeeding {
			isSeed = 1
		}
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET local_path = ?, is_seeding = ? WHERE file_id = ?
		`, localPath, isSeed, fileID)
		return err
	})
}

func (d *Database) UpdateChatFileManifest(fileID, manifestJSON string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET manifest_json = ? WHERE file_id = ?
		`, manifestJSON, fileID)
		return err
	})
}

func (d *Database) DisableChatFileSeedingByMsgID(msgID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET is_seeding = 0 WHERE msg_id = ?
		`, msgID)
		return err
	})
}

// FindChatFileSourceMessage searches persisted room messages and DMs for a file attachment matching fileID.
// For outgoing DMs, senderPeerID is returned empty so the caller fills in its own local PeerID.
func (d *Database) FindChatFileSourceMessage(fileID string) (scope, roomID, peerID, senderPeerID, msgID, attachmentJSON string, found bool) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return "", "", "", "", "", "", false
	}

	var rID, sID, mID, att string
	if err := d.db.QueryRow(`
		SELECT room_id, sender_peer_id, msg_id, attachment_json
		FROM community_messages
		WHERE file_id = ? AND file_id != ''
		LIMIT 1
	`, fileID).Scan(&rID, &sID, &mID, &att); err == nil {
		return "room", rID, "", sID, mID, att, true
	}

	var pID, dir string
	if err := d.db.QueryRow(`
		SELECT peer_id, direction, msg_id, attachment_json
		FROM community_dms
		WHERE file_id = ? AND file_id != ''
		LIMIT 1
	`, fileID).Scan(&pID, &dir, &mID, &att); err == nil {
		sID = pID
		if dir == "out" {
			sID = ""
		}
		return "dm", "", pID, sID, mID, att, true
	}

	return "", "", "", "", "", "", false
}

// FindMediaScopeForHash resolves whether a cached media hash belongs to public avatars/covers,
// specific rooms, or specific DM conversations for post-restart ACL enforcement.
func (d *Database) FindMediaScopeForHash(hash string) (isPublic bool, roomIDs []string, dmPeerIDs []string) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return false, nil, nil
	}

	var one int
	if err := d.db.QueryRow(`SELECT 1 FROM community_peers WHERE avatar_hash = ? LIMIT 1`, hash).Scan(&one); err == nil {
		isPublic = true
	}
	if rows, err := d.db.Query(`SELECT DISTINCT room_id FROM community_shares WHERE custom_cover_hash = ?`, hash); err == nil {
		for rows.Next() {
			var rid string
			if rows.Scan(&rid) == nil && rid != "" {
				roomIDs = append(roomIDs, rid)
			}
		}
		rows.Close()
	}
	if rows, err := d.db.Query(`SELECT DISTINCT room_id FROM community_messages WHERE media_hash = ? AND media_hash != ''`, hash); err == nil {
		for rows.Next() {
			var rid string
			if rows.Scan(&rid) == nil && rid != "" {
				roomIDs = append(roomIDs, rid)
			}
		}
		rows.Close()
	}
	if rows, err := d.db.Query(`SELECT DISTINCT peer_id FROM community_dms WHERE media_hash = ? AND media_hash != ''`, hash); err == nil {
		for rows.Next() {
			var pid string
			if rows.Scan(&pid) == nil && pid != "" {
				dmPeerIDs = append(dmPeerIDs, pid)
			}
		}
		rows.Close()
	}
	return isPublic, roomIDs, dmPeerIDs
}
