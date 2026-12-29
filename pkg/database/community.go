package database

import (
	"database/sql"
	"encoding/json"
	"time"
)

// CommunityRoomRecord persists joined community rooms and their current epoch key.
type CommunityRoomRecord struct {
	RoomID          string `json:"roomId"`
	RendezvousID    string `json:"rendezvousId"`
	SignalURL       string `json:"signalUrl"`
	RoomKey         []byte `json:"-"`
	KeyEpoch        uint32 `json:"keyEpoch"`
	ManifestJSON    string `json:"manifestJson"`
	ManifestVersion uint64 `json:"manifestVersion"`
	IsPublic        bool   `json:"isPublic"`
	UnreadCount     int    `json:"unreadCount"`
	LastReadTs      int64  `json:"lastReadTs"`
	JoinedAt        int64  `json:"joinedAt"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// CommunityPeerRecord caches verified peer public keys and profile metadata.
type CommunityPeerRecord struct {
	PeerID     string `json:"peerId"`
	SignPubKey []byte `json:"-"`
	BoxPubKey  []byte `json:"-"`
	Nickname   string `json:"nickname"`
	AvatarHash string `json:"avatarHash"`
	LastSeenAt int64  `json:"lastSeenAt"`
	IsBlocked  bool   `json:"isBlocked"`
}

// CommunityMessageRecord stores decrypted room messages plus signed ciphertext envelope for catch-up sync.
type CommunityMessageRecord struct {
	MsgID          string `json:"msgId"`
	RoomID         string `json:"roomId"`
	SenderPeerID   string `json:"senderPeerId"`
	KeyEpoch       uint32 `json:"keyEpoch"`
	LamportClock   uint64 `json:"lamportClock"`
	Timestamp      int64  `json:"timestamp"`
	Kind           string `json:"kind"` // "text" | "image" | "file" | "share_card" | "system"
	Body           string `json:"body"`
	ReplyToMsgID   string `json:"replyToMsgId,omitempty"`
	AttachmentJSON string `json:"attachmentJson,omitempty"`
	RawEnvelope    []byte `json:"-"`
	CreatedAt      int64  `json:"createdAt"`
}

// CommunityDMRecord stores direct messages and pending outbox envelopes.
type CommunityDMRecord struct {
	MsgID          string `json:"msgId"`
	PeerID         string `json:"peerId"`    // remote conversation partner
	Direction      string `json:"direction"` // "in" | "out"
	Timestamp      int64  `json:"timestamp"`
	Kind           string `json:"kind"` // "text" | "image" | "file"
	Body           string `json:"body"`
	ReplyToMsgID   string `json:"replyToMsgId,omitempty"`
	AttachmentJSON string `json:"attachmentJson,omitempty"`
	DeliveryStatus string `json:"deliveryStatus"` // "pending" | "sent" | "delivered" | "read"
	RawEnvelope    []byte `json:"-"`
}

// CommunityDMConversation summarises the latest message in a DM thread.
type CommunityDMConversation struct {
	PeerID        string `json:"peerId"`
	Nickname      string `json:"nickname"`
	AvatarHash    string `json:"avatarHash"`
	LastMessage   string `json:"lastMessage"`
	LastTimestamp int64  `json:"lastTimestamp"`
	LastKind      string `json:"lastKind"`
	UnreadCount   int    `json:"unreadCount"`
}

// CommunityShareRecord stores announced shared game folders and local seeding state.
type CommunityShareRecord struct {
	ShareID         string   `json:"shareId"`
	RoomID          string   `json:"roomId"`
	OwnerPeerID     string   `json:"ownerPeerId"`
	ManifestHash    string   `json:"manifestHash"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Version         string   `json:"version"`
	Tags            []string `json:"tags"`
	SteamAppID      int      `json:"steamAppId"`
	CustomCoverHash string   `json:"customCoverHash"`
	TotalBytes      int64    `json:"totalBytes"`
	FileCount       int      `json:"fileCount"`
	ManifestJSON    string   `json:"manifestJson"`
	LocalPath       string   `json:"localPath"`
	IsSeeding       bool     `json:"isSeeding"`
	CreatedAt       int64    `json:"createdAt"`
	UpdatedAt       int64    `json:"updatedAt"`
}

// CommunityShareTombstoneRecord stores signed deletions to prevent offline peers from resurrecting deleted shares.
type CommunityShareTombstoneRecord struct {
	ShareID       string `json:"shareId"`
	RoomID        string `json:"roomId"`
	DeletedBy     string `json:"deletedBy"`
	DeletedAt     int64  `json:"deletedAt"`
	TombstoneJSON string `json:"tombstoneJson"`
}

func (d *Database) UpsertCommunityRoom(r CommunityRoomRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		now := time.Now().Unix()
		if r.JoinedAt == 0 {
			r.JoinedAt = now
		}
		if r.UpdatedAt == 0 {
			r.UpdatedAt = now
		}
		isPub := 0
		if r.IsPublic {
			isPub = 1
		}
		_, err := d.db.Exec(`
			INSERT INTO community_rooms (
				room_id, rendezvous_id, signal_url, room_key_enc, key_epoch,
				manifest_json, manifest_version, is_public, unread_count, last_read_ts,
				joined_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(room_id) DO UPDATE SET
				signal_url = excluded.signal_url,
				room_key_enc = excluded.room_key_enc,
				key_epoch = excluded.key_epoch,
				manifest_json = excluded.manifest_json,
				manifest_version = excluded.manifest_version,
				is_public = excluded.is_public,
				updated_at = excluded.updated_at
		`, r.RoomID, r.RendezvousID, r.SignalURL, r.RoomKey, r.KeyEpoch,
			r.ManifestJSON, r.ManifestVersion, isPub, r.UnreadCount, r.LastReadTs,
			r.JoinedAt, r.UpdatedAt)
		return err
	}, 3)
}

func (d *Database) GetCommunityRooms() ([]CommunityRoomRecord, error) {
	rows, err := d.db.Query(`
		SELECT room_id, rendezvous_id, signal_url, room_key_enc, key_epoch,
		       manifest_json, manifest_version, is_public, unread_count, last_read_ts,
		       joined_at, updated_at
		FROM community_rooms
		ORDER BY updated_at DESC
	`)
	if err != nil {
		return []CommunityRoomRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityRoomRecord, 0)
	for rows.Next() {
		var r CommunityRoomRecord
		var isPub int
		if err := rows.Scan(&r.RoomID, &r.RendezvousID, &r.SignalURL, &r.RoomKey, &r.KeyEpoch,
			&r.ManifestJSON, &r.ManifestVersion, &isPub, &r.UnreadCount, &r.LastReadTs,
			&r.JoinedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.IsPublic = isPub == 1
		out = append(out, r)
	}
	return out, nil
}

func (d *Database) GetCommunityRoom(roomID string) (*CommunityRoomRecord, error) {
	row := d.db.QueryRow(`
		SELECT room_id, rendezvous_id, signal_url, room_key_enc, key_epoch,
		       manifest_json, manifest_version, is_public, unread_count, last_read_ts,
		       joined_at, updated_at
		FROM community_rooms WHERE room_id = ?
	`, roomID)
	var r CommunityRoomRecord
	var isPub int
	if err := row.Scan(&r.RoomID, &r.RendezvousID, &r.SignalURL, &r.RoomKey, &r.KeyEpoch,
		&r.ManifestJSON, &r.ManifestVersion, &isPub, &r.UnreadCount, &r.LastReadTs,
		&r.JoinedAt, &r.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	r.IsPublic = isPub == 1
	return &r, nil
}

func (d *Database) DeleteCommunityRoom(roomID string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, _ = d.db.Exec(`DELETE FROM community_messages WHERE room_id = ?`, roomID)
	_, _ = d.db.Exec(`DELETE FROM community_shares WHERE room_id = ?`, roomID)
	_, _ = d.db.Exec(`DELETE FROM community_share_tombstones WHERE room_id = ?`, roomID)
	_, err := d.db.Exec(`DELETE FROM community_rooms WHERE room_id = ?`, roomID)
	return err
}

func (d *Database) UpdateCommunityRoomUnread(roomID string, unread int, lastReadTs int64) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE community_rooms SET unread_count = ?, last_read_ts = ? WHERE room_id = ?`, unread, lastReadTs, roomID)
	return err
}

func (d *Database) IncrementCommunityRoomUnread(roomID string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE community_rooms SET unread_count = unread_count + 1, updated_at = ? WHERE room_id = ?`, time.Now().Unix(), roomID)
	return err
}

func (d *Database) UpsertCommunityPeer(p CommunityPeerRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		blocked := 0
		if p.IsBlocked {
			blocked = 1
		}
		_, err := d.db.Exec(`
			INSERT INTO community_peers (peer_id, sign_pub_key, box_pub_key, nickname, avatar_hash, last_seen_at, is_blocked)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(peer_id) DO UPDATE SET
				sign_pub_key = excluded.sign_pub_key,
				box_pub_key = excluded.box_pub_key,
				nickname = CASE WHEN excluded.nickname != '' THEN excluded.nickname ELSE community_peers.nickname END,
				avatar_hash = CASE WHEN excluded.avatar_hash != '' THEN excluded.avatar_hash ELSE community_peers.avatar_hash END,
				last_seen_at = excluded.last_seen_at
		`, p.PeerID, p.SignPubKey, p.BoxPubKey, p.Nickname, p.AvatarHash, p.LastSeenAt, blocked)
		return err
	}, 3)
}

func (d *Database) GetCommunityPeer(peerID string) (*CommunityPeerRecord, error) {
	row := d.db.QueryRow(`
		SELECT peer_id, sign_pub_key, box_pub_key, nickname, avatar_hash, last_seen_at, is_blocked
		FROM community_peers WHERE peer_id = ?
	`, peerID)
	var p CommunityPeerRecord
	var blocked int
	if err := row.Scan(&p.PeerID, &p.SignPubKey, &p.BoxPubKey, &p.Nickname, &p.AvatarHash, &p.LastSeenAt, &blocked); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	p.IsBlocked = blocked == 1
	return &p, nil
}

func (d *Database) GetCommunityPeers() ([]CommunityPeerRecord, error) {
	rows, err := d.db.Query(`
		SELECT peer_id, sign_pub_key, box_pub_key, nickname, avatar_hash, last_seen_at, is_blocked
		FROM community_peers ORDER BY last_seen_at DESC
	`)
	if err != nil {
		return []CommunityPeerRecord{}, err
	}
	defer rows.Close()
	out := make([]CommunityPeerRecord, 0)
	for rows.Next() {
		var p CommunityPeerRecord
		var blocked int
		if err := rows.Scan(&p.PeerID, &p.SignPubKey, &p.BoxPubKey, &p.Nickname, &p.AvatarHash, &p.LastSeenAt, &blocked); err != nil {
			return nil, err
		}
		p.IsBlocked = blocked == 1
		out = append(out, p)
	}
	return out, nil
}

// SaveCommunityMessage inserts a room message idempotently (returns inserted=true if new).
func (d *Database) SaveCommunityMessage(m CommunityMessageRecord) (bool, error) {
	var inserted bool
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		if m.CreatedAt == 0 {
			m.CreatedAt = time.Now().Unix()
		}
		res, err := d.db.Exec(`
			INSERT OR IGNORE INTO community_messages (
				msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
				kind, body, reply_to_msg_id, attachment_json, raw_envelope, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, m.MsgID, m.RoomID, m.SenderPeerID, m.KeyEpoch, m.LamportClock, m.Timestamp,
			m.Kind, m.Body, m.ReplyToMsgID, m.AttachmentJSON, m.RawEnvelope, m.CreatedAt)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		inserted = n > 0
		return nil
	}, 3)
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
			       kind, body, reply_to_msg_id, attachment_json, created_at
			FROM community_messages
			WHERE room_id = ? AND timestamp < ?
			ORDER BY timestamp DESC, lamport_clock DESC
			LIMIT ?
		`, roomID, beforeTs, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, room_id, sender_peer_id, key_epoch, lamport_clock, timestamp,
			       kind, body, reply_to_msg_id, attachment_json, created_at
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
			&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt); err != nil {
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
		       kind, body, reply_to_msg_id, attachment_json, created_at
		FROM community_messages
		WHERE room_id = ? AND msg_id = ?
	`, roomID, msgID)
	var m CommunityMessageRecord
	if err := row.Scan(&m.MsgID, &m.RoomID, &m.SenderPeerID, &m.KeyEpoch, &m.LamportClock, &m.Timestamp,
		&m.Kind, &m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// DeleteCommunityMessage removes a message from a room's local history.
func (d *Database) DeleteCommunityMessage(roomID, msgID string) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		_, err := d.db.Exec(`DELETE FROM community_messages WHERE room_id = ? AND msg_id = ?`, roomID, msgID)
		return err
	}, 3)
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
	err := withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		res, err := d.db.Exec(`
			INSERT OR IGNORE INTO community_dms (
				msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
				attachment_json, delivery_status, raw_envelope
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, m.MsgID, m.PeerID, m.Direction, m.Timestamp, m.Kind, m.Body,
			m.ReplyToMsgID, m.AttachmentJSON, m.DeliveryStatus, m.RawEnvelope)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		inserted = n > 0
		return nil
	}, 3)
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
			       attachment_json, delivery_status
			FROM community_dms
			WHERE peer_id = ? AND timestamp < ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, peerID, beforeTs, limit)
	} else {
		rows, err = d.db.Query(`
			SELECT msg_id, peer_id, direction, timestamp, kind, body, reply_to_msg_id,
			       attachment_json, delivery_status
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
			&m.Body, &m.ReplyToMsgID, &m.AttachmentJSON, &m.DeliveryStatus); err != nil {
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
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = ? WHERE msg_id = ?`, status, msgID)
	return err
}

// UpdateDMDeliveryStatusForPeer updates delivery_status only for an outgoing DM sent to peerID.
func (d *Database) UpdateDMDeliveryStatusForPeer(peerID, msgID, status string) error {
	if peerID == "" || msgID == "" {
		return nil
	}
	if status != "delivered" && status != "read" {
		return nil
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = ? WHERE msg_id = ? AND peer_id = ? AND direction = 'out'`, status, msgID, peerID)
	return err
}

func (d *Database) GetCommunityDMConversations() ([]CommunityDMConversation, error) {
	rows, err := d.db.Query(`
		SELECT d.peer_id, COALESCE(p.nickname, ''), COALESCE(p.avatar_hash, ''),
		       d.body, d.timestamp, d.kind,
		       (SELECT COUNT(*) FROM community_dms u WHERE u.peer_id = d.peer_id AND u.direction = 'in' AND u.delivery_status != 'read')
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
		if err := rows.Scan(&c.PeerID, &c.Nickname, &c.AvatarHash, &c.LastMessage, &c.LastTimestamp, &c.LastKind, &c.UnreadCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (d *Database) MarkDMRead(peerID string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`UPDATE community_dms SET delivery_status = 'read' WHERE peer_id = ? AND direction = 'in'`, peerID)
	return err
}

func (d *Database) UpsertCommunityShare(s CommunityShareRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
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
	}, 3)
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
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.db.Exec(`DELETE FROM community_shares WHERE share_id = ?`, shareID)
	return err
}

// AttachVerifiedShare never points a newer publication at an older download.
func (d *Database) AttachVerifiedShare(id, hash, path string, seed bool) (bool, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	result, err := d.db.Exec("UPDATE community_shares SET local_path=?, is_seeding=? WHERE share_id=? AND manifest_hash=?", path, seed, id, hash)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func (d *Database) SetShareSeeding(shareID string, seeding bool, localPath string) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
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
}

func (d *Database) ClearShareLocalPath(shareID string) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		_, err := d.db.Exec(`UPDATE community_shares SET is_seeding = 0, local_path = '', updated_at = ? WHERE share_id = ?`,
			time.Now().Unix(), shareID)
		return err
	}, 3)
}

func (d *Database) UpsertShareTombstone(t CommunityShareTombstoneRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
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
	}, 3)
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

func (d *Database) PruneOldShareTombstones(beforeTs int64) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		_, err := d.db.Exec(`DELETE FROM community_share_tombstones WHERE deleted_at < ?`, beforeTs)
		return err
	}, 3)
}

func (d *Database) UpsertCommunityChatFile(r CommunityChatFileRecord) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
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
	}, 3)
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
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		isSeed := 0
		if isSeeding {
			isSeed = 1
		}
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET local_path = ?, is_seeding = ? WHERE file_id = ?
		`, localPath, isSeed, fileID)
		return err
	}, 3)
}

func (d *Database) UpdateChatFileManifest(fileID, manifestJSON string) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET manifest_json = ? WHERE file_id = ?
		`, manifestJSON, fileID)
		return err
	}, 3)
}

func (d *Database) DisableChatFileSeedingByMsgID(msgID string) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		_, err := d.db.Exec(`
			UPDATE community_chat_files SET is_seeding = 0 WHERE msg_id = ?
		`, msgID)
		return err
	}, 3)
}

// FindChatFileSourceMessage searches persisted room messages and DMs for a file attachment matching fileID.
// For outgoing DMs, senderPeerID is returned empty so the caller fills in its own local PeerID.
func (d *Database) FindChatFileSourceMessage(fileID string) (scope, roomID, peerID, senderPeerID, msgID, attachmentJSON string, found bool) {
	if fileID == "" {
		return "", "", "", "", "", "", false
	}
	pattern := "%" + fileID + "%"
	var attMeta struct {
		FileID string `json:"fileId"`
	}

	if rows, err := d.db.Query(`
		SELECT room_id, sender_peer_id, msg_id, attachment_json
		FROM community_messages
		WHERE kind = 'file' AND attachment_json LIKE ?
	`, pattern); err == nil {
		defer rows.Close()
		for rows.Next() {
			var rID, sID, mID, att string
			if rows.Scan(&rID, &sID, &mID, &att) != nil {
				continue
			}
			attMeta.FileID = ""
			if json.Unmarshal([]byte(att), &attMeta) == nil && attMeta.FileID == fileID {
				return "room", rID, "", sID, mID, att, true
			}
		}
	}

	if rows, err := d.db.Query(`
		SELECT peer_id, direction, msg_id, attachment_json
		FROM community_dms
		WHERE kind = 'file' AND attachment_json LIKE ?
	`, pattern); err == nil {
		defer rows.Close()
		for rows.Next() {
			var pID, dir, mID, att string
			if rows.Scan(&pID, &dir, &mID, &att) != nil {
				continue
			}
			attMeta.FileID = ""
			if json.Unmarshal([]byte(att), &attMeta) == nil && attMeta.FileID == fileID {
				sID := pID
				if dir == "out" {
					sID = ""
				}
				return "dm", "", pID, sID, mID, att, true
			}
		}
	}

	return "", "", "", "", "", "", false
}

// FindMediaScopeForHash resolves whether a cached media hash belongs to public avatars/covers,
// specific rooms, or specific DM conversations for post-restart ACL enforcement.
func (d *Database) FindMediaScopeForHash(hash string) (isPublic bool, roomIDs []string, dmPeerIDs []string) {
	if hash == "" {
		return false, nil, nil
	}
	pattern := "%" + hash + "%"

	var cnt int
	if err := d.db.QueryRow(`SELECT COUNT(1) FROM community_peers WHERE avatar_hash = ?`, hash).Scan(&cnt); err == nil && cnt > 0 {
		isPublic = true
	}
	if err := d.db.QueryRow(`SELECT COUNT(1) FROM community_shares WHERE custom_cover_hash = ?`, hash).Scan(&cnt); err == nil && cnt > 0 {
		if rows, err := d.db.Query(`SELECT DISTINCT room_id FROM community_shares WHERE custom_cover_hash = ?`, hash); err == nil {
			for rows.Next() {
				var rid string
				if rows.Scan(&rid) == nil && rid != "" {
					roomIDs = append(roomIDs, rid)
				}
			}
			rows.Close()
		}
	}
	if rows, err := d.db.Query(`SELECT DISTINCT room_id FROM community_messages WHERE kind = 'image' AND attachment_json LIKE ?`, pattern); err == nil {
		for rows.Next() {
			var rid string
			if rows.Scan(&rid) == nil && rid != "" {
				roomIDs = append(roomIDs, rid)
			}
		}
		rows.Close()
	}
	if rows, err := d.db.Query(`SELECT DISTINCT peer_id FROM community_dms WHERE kind = 'image' AND attachment_json LIKE ?`, pattern); err == nil {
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

// GetKnownRoomPeerIDs returns distinct non-empty peer IDs that have posted messages, shares, or chat files in roomID.
func (d *Database) GetKnownRoomPeerIDs(roomID string) ([]string, error) {
	if d == nil || d.db == nil || roomID == "" {
		return nil, nil
	}
	seen := make(map[string]struct{})
	addRows := func(query string) {
		rows, err := d.db.Query(query, roomID)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var pid string
			if rows.Scan(&pid) == nil && pid != "" {
				seen[pid] = struct{}{}
			}
		}
	}
	addRows(`SELECT DISTINCT sender_peer_id FROM community_messages WHERE room_id = ?`)
	addRows(`SELECT DISTINCT owner_peer_id FROM community_shares WHERE room_id = ?`)
	addRows(`SELECT DISTINCT sender_peer_id FROM community_chat_files WHERE room_id = ?`)
	out := make([]string, 0, len(seen))
	for pid := range seen {
		out = append(out, pid)
	}
	return out, nil
}
