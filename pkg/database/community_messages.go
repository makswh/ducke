package database

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// extractAttachmentIndexFields extracts indexed fileId and media hash values from a JSON attachment payload.
func extractAttachmentIndexFields(kind, attachmentJSON string) (fileID, mediaHash string) {
	trimmed := strings.TrimSpace(attachmentJSON)
	if trimmed == "" {
		return "", ""
	}
	var att struct {
		FileID string `json:"fileId"`
		Hash   string `json:"hash"`
	}
	if err := json.Unmarshal([]byte(trimmed), &att); err != nil {
		return "", ""
	}
	if kind == "file" || att.FileID != "" {
		fileID = strings.TrimSpace(att.FileID)
	}
	if kind == "image" || att.Hash != "" {
		mediaHash = strings.TrimSpace(att.Hash)
	}
	return fileID, mediaHash
}

// SaveCommunityMessage inserts a room message idempotently (returns inserted=true if new).
func (d *Database) SaveCommunityMessage(m CommunityMessageRecord) (bool, error) {
	var inserted bool
	fileID, mediaHash := extractAttachmentIndexFields(m.Kind, m.AttachmentJSON)
	err := d.withWriteLock(func() error {
		if m.CreatedAt == 0 {
			m.CreatedAt = time.Now().Unix()
		}
		res, err := d.db.Exec(`
			INSERT OR IGNORE INTO community_messages (
				msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
				kind, body, reply_to_msg_id, attachment_json, file_id, media_hash, raw_envelope, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, m.MsgID, m.RoomID, m.SenderPeerID, m.KeyEpoch, m.LamportClock, m.Timestamp,
			m.Kind, m.Body, m.ReplyToMsgID, m.AttachmentJSON, fileID, mediaHash, m.RawEnvelope, m.CreatedAt)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		inserted = n > 0
		return nil
	})
	return inserted, err
}

func (d *Database) GetCommunityMessages(roomID string, beforeTs int64, limit int) ([]CommunityMessageRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if beforeTs > 0 {
		rows, err = d.db.Query(`
			SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
			       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
			FROM community_messages
			WHERE room_id = ? AND timestamp < ?
			ORDER BY timestamp DESC, lamport_clock DESC
			LIMIT ?
		`, roomID, beforeTs, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
			       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
			FROM community_messages
			WHERE room_id = ?
			ORDER BY timestamp DESC, lamport_clock DESC
			LIMIT ?
		`, roomID, limit)
	}
	if err != nil {
		return []CommunityMessageRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityMessageRecord, 0)
	for rows.Next() {
		var m CommunityMessageRecord
		if err := rows.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	// Reverse into chronological order for display.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// GetCommunityMessage returns a single message record by room and message ID.
func (d *Database) GetCommunityMessage(roomID, msgID string) (*CommunityMessageRecord, error) {
	row := d.db.QueryRow(`
		SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
		       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
		FROM community_messages
		WHERE room_id = ? AND msg_id = ?
	`, roomID, msgID)
	var m CommunityMessageRecord
	if err := row.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
		&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// DeleteCommunityMessage removes a message from a room's local history.
func (d *Database) DeleteCommunityMessage(roomID, msgID string) error {
	return d.withWriteTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM community_pinned_messages WHERE room_id = ? AND msg_id = ?`, roomID, msgID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM community_messages WHERE room_id = ? AND msg_id = ?`, roomID, msgID)
		return err
	})
}

// GetRecentRoomEnvelopes returns signed encrypted envelopes since sinceTs for P2P catch-up sync.
func (d *Database) GetRecentRoomEnvelopes(roomID string, sinceTs int64, limit int) ([][]byte, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := d.db.Query(`
		SELECT raw_envelope FROM community_messages
		WHERE room_id = ? AND timestamp >= ? AND raw_envelope IS NOT NULL AND length(raw_envelope) > 0
		ORDER BY timestamp ASC, lamport_clock ASC
		LIMIT ?
	`, roomID, sinceTs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err == nil && len(b) > 0 {
			out = append(out, b)
		}
	}
	return out, nil
}

// GetKnownRoomMsgIDs returns IDs of recent messages in a room to optimize catch-up sync.
func (d *Database) GetKnownRoomMsgIDs(roomID string, sinceTs int64) (map[string]struct{}, error) {
	rows, err := d.db.Query(`
		SELECT msg_id FROM community_messages WHERE room_id = ? AND timestamp >= ?
	`, roomID, sinceTs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			known[id] = struct{}{}
		}
	}
	return known, nil
}

func (d *Database) SaveCommunityDM(m CommunityDMRecord) (bool, error) {
	var inserted bool
	fileID, mediaHash := extractAttachmentIndexFields(m.Kind, m.AttachmentJSON)
	err := d.withWriteLock(func() error {
		res, err := d.db.Exec(`
			INSERT OR IGNORE INTO community_dms (
				msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
				attachment_json, file_id, media_hash, delivery_status, raw_envelope
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, m.MsgID, m.PeerID, m.Direction, m.Timestamp, m.Kind, m.Body,
			m.ReplyToMsgID, m.AttachmentJSON, fileID, mediaHash, m.DeliveryStatus, m.RawEnvelope)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		inserted = n > 0
		return nil
	})
	return inserted, err
}

func (d *Database) GetCommunityDMs(peerID string, beforeTs int64, limit int) ([]CommunityDMRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if beforeTs > 0 {
		rows, err = d.db.Query(`
			SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
			       attachment_json, delivery_status, COALESCE(edited_at, 0)
			FROM community_dms
			WHERE peer_id = ? AND timestamp < ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, peerID, beforeTs, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
			       attachment_json, delivery_status, COALESCE(edited_at, 0)
			FROM community_dms
			WHERE peer_id = ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, peerID, limit)
	}
	if err != nil {
		return []CommunityDMRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityDMRecord, 0)
	for rows.Next() {
		var m CommunityDMRecord
		if err := rows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (d *Database) GetPendingOutboxDMs(peerID string) ([]CommunityDMRecord, error) {
	rows, err := d.db.Query(`
		SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
		       attachment_json, delivery_status, raw_envelope
		FROM community_dms
		WHERE peer_id = ? AND direction = 'out' AND delivery_status IN ('pending', 'sent')
		ORDER BY timestamp ASC
		LIMIT 100
	`, peerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommunityDMRecord
	for rows.Next() {
		var m CommunityDMRecord
		if err := rows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.RawEnvelope); err == nil {
			out = append(out, m)
		}
	}
	return out, nil
}

func (d *Database) UpdateDMDeliveryStatus(msgID, status string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = ? WHERE msg_id = ?`, status, msgID)
		return err
	})
}

// UpdateDMDeliveryStatusForPeer updates delivery_status only for an outgoing DM sent to peerID.
func (d *Database) UpdateDMDeliveryStatusForPeer(peerID, msgID, status string) error {
	if peerID == "" || msgID == "" {
		return nil
	}
	if status != "delivered" && status != "read" {
		return nil
	}
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = ? WHERE msg_id = ? AND peer_id = ? AND direction = 'out'`, status, msgID, peerID)
		return err
	})
}

func (d *Database) GetCommunityDMConversations() ([]CommunityDMConversation, error) {
	rows, err := d.db.Query(`
		SELECT d.peer_id, COALESCE(p.nickname, ''), COALESCE(p.avatar_hash, ''),
		       d.body, d.timestamp, d.kind,
		       (SELECT COUNT(*) FROM community_dms u WHERE u.peer_id = d.peer_id AND u.direction = 'in' AND u.delivery_status != 'read'),
		       COALESCE(p.is_blocked, 0)
		FROM community_dms d
		LEFT JOIN community_peers p ON p.peer_id = d.peer_id
		WHERE d.rowid IN (
			SELECT MAX(rowid) FROM community_dms GROUP BY peer_id
		)
		ORDER BY d.timestamp DESC
	`)
	if err != nil {
		return []CommunityDMConversation{}, err
	}
	defer rows.Close()
	out := make([]CommunityDMConversation, 0)
	for rows.Next() {
		var c CommunityDMConversation
		var blocked int
		if err := rows.Scan(&c.PeerID, &c.Nickname, &c.AvatarHash, &c.LastMessage, &c.LastTimestamp, &c.LastKind, &c.UnreadCount, &blocked); err != nil {
			return nil, err
		}
		c.IsBlocked = blocked == 1
		out = append(out, c)
	}
	return out, nil
}

func (d *Database) MarkDMRead(peerID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = 'read' WHERE peer_id = ? AND direction = 'in'`, peerID)
		return err
	})
}

// UpdateCommunityMessageBody updates the body and edited_at timestamp for an existing room message.
func (d *Database) UpdateCommunityMessageBody(roomID, msgID, newBody string, editedAt int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE community_messages SET body = ?, edited_at = ?
			WHERE room_id = ? AND msg_id = ?
		`, newBody, editedAt, roomID, msgID)
		return err
	})
}

// UpdateCommunityDMBody updates the body and edited_at timestamp for an existing DM.
func (d *Database) UpdateCommunityDMBody(peerID, msgID, newBody string, editedAt int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE community_dms SET body = ?, edited_at = ?
			WHERE peer_id = ? AND msg_id = ?
		`, newBody, editedAt, peerID, msgID)
		return err
	})
}

// GetCommunityDM returns a single DM record by conversation partner and message ID.
func (d *Database) GetCommunityDM(peerID, msgID string) (*CommunityDMRecord, error) {
	row := d.db.QueryRow(`
		SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
		       attachment_json, delivery_status, COALESCE(edited_at, 0)
		FROM community_dms
		WHERE peer_id = ? AND msg_id = ?
	`, peerID, msgID)
	var m CommunityDMRecord
	if err := row.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
		&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// UpsertPinnedMessage inserts or updates a pinned message entry for a room.
func (d *Database) UpsertPinnedMessage(r CommunityPinnedMessageRecord) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			INSERT INTO community_pinned_messages (room_id, msg_id, pinned_by, pinned_at, pin_json)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(room_id, msg_id) DO UPDATE SET
				pinned_by = excluded.pinned_by,
				pinned_at = excluded.pinned_at,
				pin_json = excluded.pin_json
		`, r.RoomID, r.MsgID, r.PinnedBy, r.PinnedAt, r.PinJSON)
		return err
	})
}

// DeletePinnedMessage removes a pinned message entry from a room.
func (d *Database) DeletePinnedMessage(roomID, msgID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`DELETE FROM community_pinned_messages WHERE room_id = ? AND msg_id = ?`, roomID, msgID)
		return err
	})
}

// GetPinnedMessages returns all pinned messages for a room ordered newest-pinned first.
func (d *Database) GetPinnedMessages(roomID string) ([]CommunityPinnedMessageRecord, error) {
	rows, err := d.db.Query(`
		SELECT room_id, msg_id, pinned_by, pinned_at, COALESCE(pin_json, '')
		FROM community_pinned_messages
		WHERE room_id = ?
		ORDER BY pinned_at DESC
	`, roomID)
	if err != nil {
		return []CommunityPinnedMessageRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityPinnedMessageRecord, 0)
	for rows.Next() {
		var r CommunityPinnedMessageRecord
		if err := rows.Scan(&r.RoomID, &r.MsgID, &r.PinnedBy, &r.PinnedAt, &r.PinJSON); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func attachmentMatchesQuery(attachmentJSON, lowerQ string) bool {
	if attachmentJSON == "" || lowerQ == "" {
		return false
	}
	var att struct {
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	if json.Unmarshal([]byte(attachmentJSON), &att) != nil {
		return false
	}
	return (att.Name != "" && strings.Contains(strings.ToLower(att.Name), lowerQ)) ||
		(att.Title != "" && strings.Contains(strings.ToLower(att.Title), lowerQ))
}

// SearchCommunityMessages performs a Cyrillic-safe case-insensitive search over recent room messages.
func (d *Database) SearchCommunityMessages(roomID, query string, limit int) ([]CommunityMessageRecord, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []CommunityMessageRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := d.db.Query(`
		SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
		       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
		FROM community_messages
		WHERE room_id = ? AND kind != 'system'
		ORDER BY timestamp DESC, lamport_clock DESC
		LIMIT 5000
	`, roomID)
	if err != nil {
		return []CommunityMessageRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityMessageRecord, 0)
	for rows.Next() {
		var m CommunityMessageRecord
		if err := rows.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToLower(m.Body), q) || attachmentMatchesQuery(m.AttachmentJSON, q) {
			out = append(out, m)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// SearchCommunityDMs performs a Cyrillic-safe case-insensitive search over recent DM messages.
func (d *Database) SearchCommunityDMs(peerID, query string, limit int) ([]CommunityDMRecord, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []CommunityDMRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := d.db.Query(`
		SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
		       attachment_json, delivery_status, COALESCE(edited_at, 0)
		FROM community_dms
		WHERE peer_id = ?
		ORDER BY timestamp DESC
		LIMIT 5000
	`, peerID)
	if err != nil {
		return []CommunityDMRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityDMRecord, 0)
	for rows.Next() {
		var m CommunityDMRecord
		if err := rows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToLower(m.Body), q) || attachmentMatchesQuery(m.AttachmentJSON, q) {
			out = append(out, m)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// GetCommunityMessagesAround returns a chronological window of room messages around targetTs.
func (d *Database) GetCommunityMessagesAround(roomID string, targetTs int64, halfWindow int) ([]CommunityMessageRecord, error) {
	if halfWindow <= 0 || halfWindow > 100 {
		halfWindow = 40
	}
	beforeRows, err := d.db.Query(`
		SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
		       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
		FROM community_messages
		WHERE room_id = ? AND timestamp <= ?
		ORDER BY timestamp DESC, lamport_clock DESC
		LIMIT ?
	`, roomID, targetTs, halfWindow)
	if err != nil {
		return []CommunityMessageRecord{}, err
	}
	before := make([]CommunityMessageRecord, 0)
	for beforeRows.Next() {
		var m CommunityMessageRecord
		if err := beforeRows.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
			beforeRows.Close()
			return nil, err
		}
		before = append(before, m)
	}
	beforeRows.Close()
	for i, j := 0, len(before)-1; i < j; i, j = i+1, j-1 {
		before[i], before[j] = before[j], before[i]
	}

	afterRows, err := d.db.Query(`
		SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
		       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
		FROM community_messages
		WHERE room_id = ? AND timestamp > ?
		ORDER BY timestamp ASC, lamport_clock ASC
		LIMIT ?
	`, roomID, targetTs, halfWindow)
	if err != nil {
		return before, nil
	}
	defer afterRows.Close()
	for afterRows.Next() {
		var m CommunityMessageRecord
		if err := afterRows.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
			return nil, err
		}
		before = append(before, m)
	}
	return before, nil
}

// GetCommunityDMsAround returns a chronological window of DM messages around targetTs.
func (d *Database) GetCommunityDMsAround(peerID string, targetTs int64, halfWindow int) ([]CommunityDMRecord, error) {
	if halfWindow <= 0 || halfWindow > 100 {
		halfWindow = 40
	}
	beforeRows, err := d.db.Query(`
		SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
		       attachment_json, delivery_status, COALESCE(edited_at, 0)
		FROM community_dms
		WHERE peer_id = ? AND timestamp <= ?
		ORDER BY timestamp DESC
		LIMIT ?
	`, peerID, targetTs, halfWindow)
	if err != nil {
		return []CommunityDMRecord{}, err
	}
	before := make([]CommunityDMRecord, 0)
	for beforeRows.Next() {
		var m CommunityDMRecord
		if err := beforeRows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
			beforeRows.Close()
			return nil, err
		}
		before = append(before, m)
	}
	beforeRows.Close()
	for i, j := 0, len(before)-1; i < j; i, j = i+1, j-1 {
		before[i], before[j] = before[j], before[i]
	}

	afterRows, err := d.db.Query(`
		SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
		       attachment_json, delivery_status, COALESCE(edited_at, 0)
		FROM community_dms
		WHERE peer_id = ? AND timestamp > ?
		ORDER BY timestamp ASC
		LIMIT ?
	`, peerID, targetTs, halfWindow)
	if err != nil {
		return before, nil
	}
	defer afterRows.Close()
	for afterRows.Next() {
		var m CommunityDMRecord
		if err := afterRows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
			return nil, err
		}
		before = append(before, m)
	}
	return before, nil
}

// GetRoomChatMedia returns image/file messages in a room ordered newest first.
func (d *Database) GetRoomChatMedia(roomID, kind string, limit int) ([]CommunityMessageRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if kind == "image" || kind == "file" {
		rows, err = d.db.Query(`
			SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
			       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
			FROM community_messages
			WHERE room_id = ? AND kind = ?
			ORDER BY timestamp DESC, lamport_clock DESC
			LIMIT ?
		`, roomID, kind, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
			       kind, body, reply_to_msg_id, attachment_json, created_at, COALESCE(edited_at, 0)
			FROM community_messages
			WHERE room_id = ? AND kind IN ('image', 'file')
			ORDER BY timestamp DESC, lamport_clock DESC
			LIMIT ?
		`, roomID, limit)
	}
	if err != nil {
		return []CommunityMessageRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityMessageRecord, 0)
	for rows.Next() {
		var m CommunityMessageRecord
		if err := rows.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt, &m.EditedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// GetDMChatMedia returns image/file messages in a DM thread ordered newest first.
func (d *Database) GetDMChatMedia(peerID, kind string, limit int) ([]CommunityDMRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if kind == "image" || kind == "file" {
		rows, err = d.db.Query(`
			SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
			       attachment_json, delivery_status, COALESCE(edited_at, 0)
			FROM community_dms
			WHERE peer_id = ? AND kind = ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, peerID, kind, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
			       attachment_json, delivery_status, COALESCE(edited_at, 0)
			FROM community_dms
			WHERE peer_id = ? AND kind IN ('image', 'file')
			ORDER BY timestamp DESC
			LIMIT ?
		`, peerID, limit)
	}
	if err != nil {
		return []CommunityDMRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityDMRecord, 0)
	for rows.Next() {
		var m CommunityDMRecord
		if err := rows.Scan(&m.MsgID, &m.PeerID, &m.Direction, &m.Timestamp, &m.Kind,
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus, &m.EditedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Database) DeleteCommunityDMConversation(peerID string) error {
	return d.withWriteTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE community_chat_files SET is_seeding = 0 WHERE scope = 'dm' AND peer_id = ?`, peerID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM community_dms WHERE peer_id = ?`, peerID)
		return err
	})
}
