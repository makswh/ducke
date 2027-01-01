package database

import (
	"database/sql"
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
	NotifyMode      string `json:"notifyMode"` // "default" | "all" | "mentions" | "muted"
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
	EditedAt       int64  `json:"editedAt,omitempty"`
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
	EditedAt       int64  `json:"editedAt,omitempty"`
}

// CommunityPinnedMessageRecord stores a signed pinned message reference for a room.
type CommunityPinnedMessageRecord struct {
	RoomID   string `json:"roomId"`
	MsgID    string `json:"msgId"`
	PinnedBy string `json:"pinnedBy"`
	PinnedAt int64  `json:"pinnedAt"`
	PinJSON  string `json:"pinJson,omitempty"`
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
	IsBlocked     bool   `json:"isBlocked"`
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
	return d.withWriteLock(func() error {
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
	})
}

func (d *Database) GetCommunityRooms() ([]CommunityRoomRecord, error) {
	rows, err := d.db.Query(`
		SELECT room_id, rendezvous_id, signal_url, room_key_enc, key_epoch,
		       manifest_json, manifest_version, is_public, unread_count, last_read_ts,
		       COALESCE(notify_mode, 'default'), joined_at, updated_at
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
			&r.NotifyMode, &r.JoinedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if r.NotifyMode == "" {
			r.NotifyMode = "default"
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
		       COALESCE(notify_mode, 'default'), joined_at, updated_at
		FROM community_rooms WHERE room_id = ?
	`, roomID)
	var r CommunityRoomRecord
	var isPub int
	if err := row.Scan(&r.RoomID, &r.RendezvousID, &r.SignalURL, &r.RoomKey, &r.KeyEpoch,
		&r.ManifestJSON, &r.ManifestVersion, &isPub, &r.UnreadCount, &r.LastReadTs,
		&r.NotifyMode, &r.JoinedAt, &r.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if r.NotifyMode == "" {
		r.NotifyMode = "default"
	}
	r.IsPublic = isPub == 1
	return &r, nil
}

func (d *Database) DeleteCommunityRoom(roomID string) error {
	return d.withWriteTx(func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM community_pinned_messages WHERE room_id = ?`,
			`DELETE FROM community_messages WHERE room_id = ?`,
			`DELETE FROM community_shares WHERE room_id = ?`,
			`DELETE FROM community_share_tombstones WHERE room_id = ?`,
			`DELETE FROM community_rooms WHERE room_id = ?`,
		} {
			if _, err := tx.Exec(q, roomID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *Database) UpdateCommunityRoomNotifyMode(roomID, mode string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_rooms SET notify_mode = ? WHERE room_id = ?`, mode, roomID)
		return err
	})
}

func (d *Database) UpdateCommunityRoomUnread(roomID string, unread int, lastReadTs int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_rooms SET unread_count = ?, last_read_ts = ? WHERE room_id = ?`, unread, lastReadTs, roomID)
		return err
	})
}

func (d *Database) IncrementCommunityRoomUnread(roomID string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`UPDATE community_rooms SET unread_count = unread_count + 1, updated_at = ? WHERE room_id = ?`, time.Now().Unix(), roomID)
		return err
	})
}

func (d *Database) UpsertCommunityPeer(p CommunityPeerRecord) error {
	return d.withWriteLock(func() error {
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
	})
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

// SetCommunityPeerBlocked sets the local DM/chat block flag for a peer.
func (d *Database) SetCommunityPeerBlocked(peerID string, blocked bool) error {
	val := 0
	if blocked {
		val = 1
	}
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			INSERT INTO community_peers (peer_id, sign_pub_key, box_pub_key, nickname, avatar_hash, last_seen_at, is_blocked)
			VALUES (?, X'', X'', '', '', ?, ?)
			ON CONFLICT(peer_id) DO UPDATE SET is_blocked = excluded.is_blocked
		`, peerID, time.Now().Unix(), val)
		return err
	})
}

// GetBlockedCommunityPeers returns all locally blocked peers.
func (d *Database) GetBlockedCommunityPeers() ([]CommunityPeerRecord, error) {
	rows, err := d.db.Query(`
		SELECT peer_id, sign_pub_key, box_pub_key, nickname, avatar_hash, last_seen_at, is_blocked
		FROM community_peers WHERE is_blocked = 1
		ORDER BY last_seen_at DESC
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

// DeleteCommunityDMConversation deletes all local DM messages with peerID and stops seeding DM-scoped files.
