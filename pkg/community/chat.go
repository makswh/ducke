package community

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

// WireEnvelopeKind wraps room or pairwise envelopes on the "chat" DataChannel.
type WireEnvelopeKind struct {
	Type     string                   `json:"type"` // "room_env" | "pairwise_env"
	RoomEnv  *crypto.RoomEnvelope     `json:"roomEnv,omitempty"`
	PairEnv  *crypto.PairwiseEnvelope `json:"pairEnv,omitempty"`
}

type mediaAssembly struct {
	chunks        [][]byte
	totalChunks   int
	received      int
	receivedBytes int
	mimeType      string
	createdAt     time.Time
}

type mediaScope struct {
	public  bool
	rooms   map[string]struct{}
	dmPeers map[string]struct{}
}

const (
	maxMediaInflightEntries = 32
	mediaAssemblyTTL        = 20 * time.Second
	mediaReqWindow          = 10 * time.Second
	maxMediaReqPerWindow    = 20
	maxMediaChunks          = (MaxMediaImageBytes + MediaChunkBytes - 1) / MediaChunkBytes // 256
)

func (s *CommunityService) recordMediaScope(hash string, isPublic bool, roomID, dmPeerID string) {
	if hash == "" {
		return
	}
	s.mediaScopeMu.Lock()
	if s.mediaScopes == nil {
		s.mediaScopes = make(map[string]*mediaScope)
	}
	sc := s.mediaScopes[hash]
	if sc == nil {
		sc = &mediaScope{
			rooms:   make(map[string]struct{}),
			dmPeers: make(map[string]struct{}),
		}
		s.mediaScopes[hash] = sc
	}
	if isPublic {
		sc.public = true
	}
	if roomID != "" {
		sc.rooms[roomID] = struct{}{}
	}
	if dmPeerID != "" {
		sc.dmPeers[dmPeerID] = struct{}{}
	}
	s.mediaScopeMu.Unlock()
}

func (s *CommunityService) allowMediaRequest(peerID string) bool {
	now := time.Now()
	cutoff := now.Add(-mediaReqWindow)
	s.mediaReqMu.Lock()
	defer s.mediaReqMu.Unlock()
	if s.mediaReqTimes == nil {
		s.mediaReqTimes = make(map[string][]time.Time)
	}
	list := s.mediaReqTimes[peerID]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxMediaReqPerWindow {
		s.mediaReqTimes[peerID] = kept
		return false
	}
	s.mediaReqTimes[peerID] = append(kept, now)
	return true
}

func (s *CommunityService) isPeerAuthorizedForMedia(peerID, hash string) bool {
	if peerID == "" || hash == "" {
		return false
	}
	if s.id != nil && peerID == s.id.PeerID {
		return true
	}
	// Populate scope from DB lazily if not yet cached in memory (e.g. after app restart).
	s.mediaScopeMu.RLock()
	sc := s.mediaScopes[hash]
	var pub bool
	var roomIDs []string
	var dmOK bool
	if sc != nil {
		pub = sc.public
		_, dmOK = sc.dmPeers[peerID]
		for rid := range sc.rooms {
			roomIDs = append(roomIDs, rid)
		}
	}
	s.mediaScopeMu.RUnlock()

	if sc == nil && s.db != nil {
		dbPub, dbRooms, dbDMs := s.db.FindMediaScopeForHash(hash)
		if dbPub || len(dbRooms) > 0 || len(dbDMs) > 0 {
			for _, rid := range dbRooms {
				s.recordMediaScope(hash, false, rid, "")
			}
			for _, pid := range dbDMs {
				s.recordMediaScope(hash, false, "", pid)
			}
			if dbPub {
				s.recordMediaScope(hash, true, "", "")
			}
			pub = dbPub
			roomIDs = dbRooms
			for _, pid := range dbDMs {
				if pid == peerID {
					dmOK = true
					break
				}
			}
		}
	}

	if pub || dmOK {
		return true
	}
	if s.db == nil || len(roomIDs) == 0 {
		return false
	}
	for _, rid := range roomIDs {
		roomRec, err := s.db.GetCommunityRoom(rid)
		if err != nil || roomRec == nil {
			continue
		}
		var manifest crypto.RoomManifest
		_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
		if manifest.IsBanned(peerID) {
			continue
		}
		if s.mesh == nil || s.mesh.IsPeerInRendezvous(peerID, roomRec.RendezvousID) {
			return true
		}
	}
	return false
}

func (s *CommunityService) pruneMediaCacheIfNeeded() {
	dir := s.mediaDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cacheFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []cacheFile
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, cacheFile{
			path:    filepath.Join(dir, e.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	if total <= MaxMediaCacheBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, f := range files {
		if total <= MaxMediaCacheBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

func (s *CommunityService) mediaDir() string {
	dir := filepath.Join(s.appDataDir, "community_media")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// StoreLocalMedia validates raster image bytes, hashes with BLAKE3, and caches under community_media/.
func (s *CommunityService) StoreLocalMedia(data []byte, maxBytes int) (string, error) {
	if len(data) == 0 {
		return "", errors.New("пустой файл")
	}
	if len(data) > maxBytes {
		return "", fmt.Errorf("файл превышает лимит (%d КБ)", maxBytes/1024)
	}
	if _, err := ValidateSafeImageBytes(data); err != nil {
		return "", err
	}
	sum := blake3.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	path := filepath.Join(s.mediaDir(), hash+".bin")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			return "", err
		}
		go s.pruneMediaCacheIfNeeded()
	}
	return hash, nil
}

// ReadLocalMedia loads a cached media blob by BLAKE3 hash.
func (s *CommunityService) ReadLocalMedia(hash string) ([]byte, error) {
	if !signalproto.IsValidRendezvousID(hash) {
		return nil, errors.New("invalid media hash")
	}
	return os.ReadFile(filepath.Join(s.mediaDir(), hash+".bin"))
}

// SendRoomMessage encrypts, saves, broadcasts, and returns a new room chat message.
func (s *CommunityService) SendRoomMessage(roomID, kind, body, replyToMsgID, attachmentJSON string) (database.CommunityMessageRecord, error) {
	roomRec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return database.CommunityMessageRecord{}, errors.New("комната не найдена")
	}
	if kind == "" {
		kind = "text"
	}
	now := time.Now().Unix()
	msgID := uuid.NewString()
	lamport := s.nextLamport()

	nick := s.currentNickname()
	payloadBytes, err := json.Marshal(RoomChatPayload{
		Kind:           kind,
		Body:           body,
		ReplyToMsgID:   replyToMsgID,
		AttachmentJSON: attachmentJSON,
		SenderNick:     nick,
		SenderAvatar:   s.avatarHash,
	})
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}

	env, err := crypto.EncryptRoomPayload(s.id, roomRec.RoomKey, roomID, roomRec.KeyEpoch, msgID, lamport, now, payloadBytes)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	rawEnv, _ := json.Marshal(env)

	rec := database.CommunityMessageRecord{
		MsgID:          msgID,
		RoomID:         roomID,
		SenderPeerID:   s.id.PeerID,
		KeyEpoch:       roomRec.KeyEpoch,
		LamportClock:   lamport,
		Timestamp:      now,
		Kind:           kind,
		Body:           body,
		ReplyToMsgID:   replyToMsgID,
		AttachmentJSON: attachmentJSON,
		RawEnvelope:    rawEnv,
		CreatedAt:      now,
	}
	_, _ = s.db.SaveCommunityMessage(rec)
	s.mesh.MarkSeen(msgID)

	wire, _ := json.Marshal(WireEnvelopeKind{Type: "room_env", RoomEnv: env})
	s.mesh.BroadcastChat(roomRec.RendezvousID, wire, "")

	if s.emit != nil {
		s.emit("community:message", rec)
	}
	return rec, nil
}

// SendRoomImage reads an image file (≤ 4 MiB), validates it, strips EXIF/GPS metadata, caches it, and broadcasts.
func (s *CommunityService) SendRoomImage(roomID, imagePath, caption string) (database.CommunityMessageRecord, error) {
	raw, err := ReadFileBounded(imagePath, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	data, _, err := SanitizeImageForSend(raw)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	hash, err := s.StoreLocalMedia(data, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	s.recordMediaScope(hash, false, roomID, "")
	att, _ := json.Marshal(map[string]any{
		"hash": hash,
		"size": len(data),
		"name": SanitizeChatFilename(filepath.Base(imagePath)),
	})
	return s.SendRoomMessage(roomID, "image", caption, "", string(att))
}

func (s *CommunityService) handleIncomingChat(fromPeerID string, raw []byte) {
	var wire WireEnvelopeKind
	if json.Unmarshal(raw, &wire) != nil {
		return
	}
	switch wire.Type {
	case "room_env":
		if wire.RoomEnv != nil {
			s.processRoomEnvelope(fromPeerID, wire.RoomEnv, true)
		}
	case "pairwise_env":
		if wire.PairEnv != nil {
			s.processPairwiseEnvelope(fromPeerID, wire.PairEnv)
		}
	}
}

func (s *CommunityService) processRoomEnvelope(fromPeerID string, env *crypto.RoomEnvelope, forward bool) bool {
	if env == nil || !s.mesh.MarkSeen(env.MsgID) {
		return false
	}
	roomRec, err := s.db.GetCommunityRoom(env.RoomID)
	if err != nil || roomRec == nil {
		return false
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if manifest.IsBanned(env.SenderPeerID) {
		return false
	}
	if env.KeyEpoch != roomRec.KeyEpoch {
		return false
	}
	plain, err := crypto.VerifyAndDecryptRoomPayload(roomRec.RoomKey, env)
	if err != nil {
		return false
	}
	s.observeLamport(env.LamportClock)

	var chatPayload RoomChatPayload
	if json.Unmarshal(plain, &chatPayload) != nil {
		return false
	}

	if chatPayload.SenderNick != "" {
		if existing, _ := s.db.GetCommunityPeer(env.SenderPeerID); existing != nil {
			changed := existing.Nickname != chatPayload.SenderNick || (chatPayload.SenderAvatar != "" && existing.AvatarHash != chatPayload.SenderAvatar)
			existing.Nickname = chatPayload.SenderNick
			if chatPayload.SenderAvatar != "" {
				existing.AvatarHash = chatPayload.SenderAvatar
			}
			existing.LastSeenAt = time.Now().Unix()
			_ = s.db.UpsertCommunityPeer(*existing)
			if changed {
				s.emitPeersUpdate()
			}
		} else {
			signPub, _ := base64.StdEncoding.DecodeString(env.SenderPubKey)
			_ = s.db.UpsertCommunityPeer(database.CommunityPeerRecord{
				PeerID:     env.SenderPeerID,
				SignPubKey: signPub,
				Nickname:   chatPayload.SenderNick,
				AvatarHash: chatPayload.SenderAvatar,
				LastSeenAt: env.Timestamp,
			})
			s.emitPeersUpdate()
		}
	}

	rawEnv, _ := json.Marshal(env)
	rec := database.CommunityMessageRecord{
		MsgID:          env.MsgID,
		RoomID:         env.RoomID,
		SenderPeerID:   env.SenderPeerID,
		KeyEpoch:       env.KeyEpoch,
		LamportClock:   env.LamportClock,
		Timestamp:      env.Timestamp,
		Kind:           chatPayload.Kind,
		Body:           chatPayload.Body,
		ReplyToMsgID:   chatPayload.ReplyToMsgID,
		AttachmentJSON: chatPayload.AttachmentJSON,
		RawEnvelope:    rawEnv,
		CreatedAt:      time.Now().Unix(),
	}
	inserted, err := s.db.SaveCommunityMessage(rec)
	if err != nil || !inserted {
		return false
	}

	if chatPayload.Kind == "image" && chatPayload.AttachmentJSON != "" {
		var imgAtt struct {
			Hash string `json:"hash"`
		}
		if json.Unmarshal([]byte(chatPayload.AttachmentJSON), &imgAtt) == nil && signalproto.IsValidRendezvousID(imgAtt.Hash) {
			s.recordMediaScope(imgAtt.Hash, false, env.RoomID, "")
		}
	}
	if chatPayload.Kind == "file" && chatPayload.AttachmentJSON != "" {
		s.registerIncomingChatFile("room", env.RoomID, "", env.SenderPeerID, env.MsgID, chatPayload.AttachmentJSON)
	}

	if env.SenderPeerID != s.id.PeerID {
		_ = s.db.IncrementCommunityRoomUnread(env.RoomID)
	}
	if s.emit != nil {
		s.emit("community:message", rec)
		// Emit OS/sound notification only for live incoming messages (not catch-up history).
		if forward && env.SenderPeerID != s.id.PeerID && chatPayload.Kind != "system" {
			senderNick := chatPayload.SenderNick
			if senderNick == "" {
				if peer, _ := s.db.GetCommunityPeer(env.SenderPeerID); peer != nil && peer.Nickname != "" {
					senderNick = peer.Nickname
				}
			}
			if senderNick == "" {
				senderNick = env.SenderPeerID
				if len(senderNick) > 8 {
					senderNick = senderNick[:8]
				}
			}
			preview := chatPayload.Body
			switch chatPayload.Kind {
			case "image":
				if preview == "" {
					preview = "[Изображение]"
				}
			case "file":
				if preview == "" {
					preview = chatFilePreview(chatPayload.AttachmentJSON)
				}
			case "share_card":
				preview = "Поделился папкой: " + preview
			}
			replySender := ""
			if chatPayload.ReplyToMsgID != "" {
				if replied, err := s.db.GetCommunityMessage(env.RoomID, chatPayload.ReplyToMsgID); err == nil && replied != nil {
					replySender = replied.SenderPeerID
				}
			}
			myNick := ""
			if s.cfg != nil {
				myNick = s.cfg.GetSettings().Community.Nickname
			}
			mentioned := detectRoomMention(chatPayload.Body, myNick, replySender, s.id.PeerID)
			s.emit("community:notify", CommunityNotifyEvent{
				Kind:      "room",
				MsgID:     env.MsgID,
				RoomID:    env.RoomID,
				RoomTitle: manifest.Title,
				PeerID:    env.SenderPeerID,
				Sender:    senderNick,
				MsgKind:   chatPayload.Kind,
				Body:      preview,
				Mentioned: mentioned,
			})
		}
	}

	// Gossip forwarding for large rooms
	if forward && env.TTLHops > 1 {
		fwd := *env
		fwd.TTLHops--
		wire, _ := json.Marshal(WireEnvelopeKind{Type: "room_env", RoomEnv: &fwd})
		s.mesh.BroadcastChat(roomRec.RendezvousID, wire, fromPeerID)
	}
	return true
}

// SendDirectMessage encrypts a DM, persists it in the local outbox, and delivers immediately if online.
func (s *CommunityService) SendDirectMessage(targetPeerID, kind, body, replyToMsgID, attachmentJSON string) (database.CommunityDMRecord, error) {
	peer, err := s.db.GetCommunityPeer(targetPeerID)
	if err != nil || peer == nil || len(peer.BoxPubKey) != 32 {
		return database.CommunityDMRecord{}, errors.New("публичный ключ собеседника неизвестен — необходимо сначала встретиться в комнате")
	}
	if kind == "" {
		kind = "text"
	}
	var boxPub [32]byte
	copy(boxPub[:], peer.BoxPubKey)
	msgID := uuid.NewString()
	now := time.Now().Unix()

	payloadBytes, _ := json.Marshal(DMPayload{
		Type:           "dm",
		Kind:           kind,
		Body:           body,
		ReplyToMsgID:   replyToMsgID,
		AttachmentJSON: attachmentJSON,
	})
	env, err := crypto.EncryptPairwise(s.id, targetPeerID, boxPub, msgID, now, payloadBytes)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	rawEnv, _ := json.Marshal(env)

	rec := database.CommunityDMRecord{
		MsgID:          msgID,
		PeerID:         targetPeerID,
		Direction:      "out",
		Timestamp:      now,
		Kind:           kind,
		Body:           body,
		ReplyToMsgID:   replyToMsgID,
		AttachmentJSON: attachmentJSON,
		DeliveryStatus: "pending",
		RawEnvelope:    rawEnv,
	}
	_, _ = s.db.SaveCommunityDM(rec)

	// Attempt live delivery (or open direct WebRTC connection on demand)
	if s.mesh.IsPeerConnected(targetPeerID) {
		wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: env})
		if s.mesh.SendChat(targetPeerID, wire) == nil {
			rec.DeliveryStatus = "sent"
			_ = s.db.UpdateDMDeliveryStatus(msgID, "sent")
		}
	} else {
		_ = s.mesh.EnsureDirectConnection(targetPeerID, "", signalproto.PurposeDM)
	}

	if s.emit != nil {
		s.emit("community:dm", rec)
	}
	return rec, nil
}

// SendDirectImage sends a validated, EXIF-stripped E2EE image attachment in a direct message.
func (s *CommunityService) SendDirectImage(targetPeerID, imagePath, caption string) (database.CommunityDMRecord, error) {
	raw, err := ReadFileBounded(imagePath, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	data, _, err := SanitizeImageForSend(raw)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	hash, err := s.StoreLocalMedia(data, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	s.recordMediaScope(hash, false, "", targetPeerID)
	att, _ := json.Marshal(map[string]any{
		"hash": hash,
		"size": len(data),
		"name": SanitizeChatFilename(filepath.Base(imagePath)),
	})
	return s.SendDirectMessage(targetPeerID, "image", caption, "", string(att))
}

func (s *CommunityService) processPairwiseEnvelope(fromPeerID string, env *crypto.PairwiseEnvelope) {
	plain, err := crypto.DecryptPairwise(s.id, env)
	if err != nil {
		return
	}
	var p DMPayload
	if json.Unmarshal(plain, &p) != nil {
		return
	}

	// Cache sender's verified keys for reply/outbox.
	if signB, err1 := base64.StdEncoding.DecodeString(env.SenderSign); err1 == nil {
		if boxB, err2 := base64.StdEncoding.DecodeString(env.SenderBox); err2 == nil {
			_ = s.db.UpsertCommunityPeer(database.CommunityPeerRecord{
				PeerID:     env.SenderPeerID,
				SignPubKey: signB,
				BoxPubKey:  boxB,
				LastSeenAt: time.Now().Unix(),
			})
		}
	}

	switch p.Type {
	case "dm":
		rec := database.CommunityDMRecord{
			MsgID:          env.MsgID,
			PeerID:         env.SenderPeerID,
			Direction:      "in",
			Timestamp:      env.Timestamp,
			Kind:           p.Kind,
			Body:           p.Body,
			ReplyToMsgID:   p.ReplyToMsgID,
			AttachmentJSON: p.AttachmentJSON,
			DeliveryStatus: "delivered",
		}
		if p.Kind == "image" && p.AttachmentJSON != "" {
			var imgAtt struct {
				Hash string `json:"hash"`
			}
			if json.Unmarshal([]byte(p.AttachmentJSON), &imgAtt) == nil && signalproto.IsValidRendezvousID(imgAtt.Hash) {
				s.recordMediaScope(imgAtt.Hash, false, "", env.SenderPeerID)
			}
		}
		if p.Kind == "file" && p.AttachmentJSON != "" {
			s.registerIncomingChatFile("dm", "", env.SenderPeerID, env.SenderPeerID, env.MsgID, p.AttachmentJSON)
		}
		if inserted, _ := s.db.SaveCommunityDM(rec); inserted && s.emit != nil {
			s.emit("community:dm", rec)
			senderNick := env.SenderPeerID
			if len(senderNick) > 8 {
				senderNick = senderNick[:8]
			}
			if peer, _ := s.db.GetCommunityPeer(env.SenderPeerID); peer != nil && peer.Nickname != "" {
				senderNick = peer.Nickname
			}
			preview := p.Body
			if p.Kind == "image" && preview == "" {
				preview = "[Изображение]"
			} else if p.Kind == "file" && preview == "" {
				preview = chatFilePreview(p.AttachmentJSON)
			}
			s.emit("community:notify", CommunityNotifyEvent{
				Kind:    "dm",
				MsgID:   env.MsgID,
				PeerID:  env.SenderPeerID,
				Sender:  senderNick,
				MsgKind: p.Kind,
				Body:    preview,
			})
		}
		s.sendDMAck(env.SenderPeerID, env.MsgID, "dm_ack")
	case "dm_ack":
		if p.AckMsgID != "" {
			_ = s.db.UpdateDMDeliveryStatus(p.AckMsgID, "delivered")
			if s.emit != nil {
				s.emit("community:dm:status", map[string]string{"msgId": p.AckMsgID, "status": "delivered"})
			}
		}
	case "dm_read":
		if p.AckMsgID != "" {
			_ = s.db.UpdateDMDeliveryStatus(p.AckMsgID, "read")
			if s.emit != nil {
				s.emit("community:dm:status", map[string]string{"msgId": p.AckMsgID, "status": "read"})
			}
		}
	case "key_rotation":
		s.handleKeyRotation(env.SenderPeerID, p)
	}
}

func (s *CommunityService) sendDMAck(targetPeerID, ackMsgID, ackType string) {
	peer, _ := s.db.GetCommunityPeer(targetPeerID)
	if peer == nil || len(peer.BoxPubKey) != 32 {
		return
	}
	var boxPub [32]byte
	copy(boxPub[:], peer.BoxPubKey)
	b, _ := json.Marshal(DMPayload{Type: ackType, AckMsgID: ackMsgID})
	env, err := crypto.EncryptPairwise(s.id, targetPeerID, boxPub, uuid.NewString(), time.Now().Unix(), b)
	if err != nil {
		return
	}
	wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: env})
	_ = s.mesh.SendChat(targetPeerID, wire)
}

func (s *CommunityService) flushDMOutbox(peerID string) {
	pending, err := s.db.GetPendingOutboxDMs(peerID)
	if err != nil || len(pending) == 0 {
		return
	}
	for _, rec := range pending {
		if len(rec.RawEnvelope) == 0 {
			continue
		}
		var env crypto.PairwiseEnvelope
		if json.Unmarshal(rec.RawEnvelope, &env) != nil {
			continue
		}
		wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: &env})
		// Retry briefly while chat DataChannel finishes opening right after ctrl handshake.
		for attempt := 0; attempt < 20; attempt++ {
			if s.mesh.SendChat(peerID, wire) == nil {
				_ = s.db.UpdateDMDeliveryStatus(rec.MsgID, "sent")
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// requestCatchupSync asks a peer for missing encrypted envelopes over the last CatchupHistoryDays.
func (s *CommunityService) requestCatchupSync(peerID, roomID string) {
	days := s.cfg.GetSettings().Community.CatchupHistoryDays
	if days <= 0 {
		days = 7
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	knownMap, _ := s.db.GetKnownRoomMsgIDs(roomID, since)
	knownIDs := make([]string, 0, len(knownMap))
	for id := range knownMap {
		if len(knownIDs) >= 500 {
			break
		}
		knownIDs = append(knownIDs, id)
	}
	_ = s.mesh.SendCtrl(peerID, CtrlMessage{
		Type:     "sync_req",
		RoomID:   roomID,
		SinceTs:  since,
		KnownIDs: knownIDs,
	})
}

func (s *CommunityService) handleSyncRequest(peerID string, msg CtrlMessage) {
	roomRec, _ := s.db.GetCommunityRoom(msg.RoomID)
	if roomRec == nil {
		return
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if manifest.IsBanned(peerID) {
		return
	}
	envs, err := s.db.GetRecentRoomEnvelopes(msg.RoomID, msg.SinceTs, 500)
	if err != nil || len(envs) == 0 {
		return
	}
	known := make(map[string]struct{}, len(msg.KnownIDs))
	for _, id := range msg.KnownIDs {
		known[id] = struct{}{}
	}
	missing := make([][]byte, 0)
	for _, raw := range envs {
		var env crypto.RoomEnvelope
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		if _, has := known[env.MsgID]; has {
			continue
		}
		if env.KeyEpoch != roomRec.KeyEpoch {
			continue
		}
		missing = append(missing, raw)
		if len(missing) >= 100 {
			_ = s.mesh.SendCtrl(peerID, CtrlMessage{Type: "sync_resp", RoomID: msg.RoomID, Envelopes: missing})
			missing = missing[:0]
		}
	}
	if len(missing) > 0 {
		_ = s.mesh.SendCtrl(peerID, CtrlMessage{Type: "sync_resp", RoomID: msg.RoomID, Envelopes: missing})
	}
}

func (s *CommunityService) handleSyncResponse(peerID string, msg CtrlMessage) {
	for _, raw := range msg.Envelopes {
		var env crypto.RoomEnvelope
		if json.Unmarshal(raw, &env) == nil {
			s.processRoomEnvelope(peerID, &env, false)
		}
	}
}

func (s *CommunityService) handleKeyRotation(senderPeerID string, p DMPayload) {
	if p.Manifest == nil || p.RoomID == "" || p.NewKey == "" {
		return
	}
	roomRec, _ := s.db.GetCommunityRoom(p.RoomID)
	if roomRec == nil {
		return
	}
	var prev crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &prev)
	signer, _ := s.db.GetCommunityPeer(senderPeerID)
	if signer == nil || len(signer.SignPubKey) != ed25519.PublicKeySize {
		return
	}
	if err := p.Manifest.Verify(&prev, ed25519.PublicKey(signer.SignPubKey)); err != nil {
		return
	}
	if p.Manifest.IsBanned(s.id.PeerID) {
		// We were banned; leave room locally and emit notice.
		_ = s.LeaveRoom(p.RoomID)
		if s.emit != nil {
			s.emit("community:banned", map[string]string{"roomId": p.RoomID})
		}
		return
	}
	newKey, err := base64.StdEncoding.DecodeString(p.NewKey)
	if err != nil || len(newKey) != 32 {
		return
	}
	mBytes, _ := json.Marshal(p.Manifest)
	roomRec.RoomKey = newKey
	roomRec.KeyEpoch = p.Manifest.KeyEpoch
	roomRec.ManifestJSON = string(mBytes)
	roomRec.ManifestVersion = p.Manifest.Version
	roomRec.UpdatedAt = time.Now().Unix()
	_ = s.db.UpsertCommunityRoom(*roomRec)

	for _, bannedID := range p.Manifest.BannedPeers {
		s.mesh.DisconnectPeer(bannedID)
	}
	if s.emit != nil {
		s.emit("community:room:updated", roomRec.RoomID)
	}
}

func messageTombstoneSignBytes(t *MessageTombstone) []byte {
	return []byte(strings.Join([]string{
		"ducke-msg-tombstone-v1",
		t.RoomID,
		t.MsgID,
		t.DeletedByPeerID,
		strconv.FormatInt(t.DeletedAt, 10),
	}, "\n"))
}

func canDeleteMessage(manifest *crypto.RoomManifest, actorPeerID, msgSenderPeerID string) bool {
	if actorPeerID == msgSenderPeerID {
		return true
	}
	ownerID, err := manifest.OwnerPeerID()
	if err == nil && actorPeerID == ownerID {
		return true
	}
	if manifest.IsModerator(actorPeerID) && msgSenderPeerID != ownerID && !manifest.IsModerator(msgSenderPeerID) {
		return true
	}
	return false
}

func verifyMessageTombstone(t *MessageTombstone, manifest *crypto.RoomManifest, msgSenderPeerID string) error {
	if t == nil || t.MsgID == "" || t.RoomID == "" || t.DeletedByPeerID == "" {
		return errors.New("invalid message tombstone")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(t.DeletedByPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid deletedByPubKey")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubBytes)) != t.DeletedByPeerID {
		return errors.New("deletedByPubKey does not match deletedByPeerId")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(t.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid tombstone signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), messageTombstoneSignBytes(t), sigBytes) {
		return errors.New("tombstone signature verification failed")
	}
	if !canDeleteMessage(manifest, t.DeletedByPeerID, msgSenderPeerID) {
		return errors.New("unauthorized message deletion")
	}
	return nil
}

// DeleteRoomMessage deletes a message locally (author, owner, or moderator for regular members)
// and broadcasts a signed tombstone to room peers.
func (s *CommunityService) DeleteRoomMessage(roomID, msgID string) error {
	roomRec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return errors.New("комната не найдена")
	}
	msgRec, err := s.db.GetCommunityMessage(roomID, msgID)
	if err != nil {
		return err
	}
	if msgRec == nil {
		return nil
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if !canDeleteMessage(&manifest, s.id.PeerID, msgRec.SenderPeerID) {
		return errors.New("недостаточно прав для удаления этого сообщения")
	}
	if err := s.db.DeleteCommunityMessage(roomID, msgID); err != nil {
		return err
	}
	s.stopChatFileSeedingForMessage(msgID)
	tomb := &MessageTombstone{
		MsgID:           msgID,
		RoomID:          roomID,
		DeletedByPeerID: s.id.PeerID,
		DeletedByPubKey: base64.StdEncoding.EncodeToString(s.id.SignPub),
		DeletedAt:       time.Now().Unix(),
	}
	tomb.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, messageTombstoneSignBytes(tomb)))
	s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
		Type:         "msg_delete",
		RoomID:       roomID,
		MsgTombstone: tomb,
	}, "")
	if s.emit != nil {
		s.emit("community:message:deleted", map[string]string{
			"roomId": roomID,
			"msgId":  msgID,
		})
	}
	return nil
}

func (s *CommunityService) handleMessageDelete(peerID string, msg CtrlMessage) {
	t := msg.MsgTombstone
	if t == nil || t.RoomID == "" || t.MsgID == "" {
		return
	}
	roomRec, _ := s.db.GetCommunityRoom(t.RoomID)
	if roomRec == nil {
		return
	}
	msgRec, _ := s.db.GetCommunityMessage(t.RoomID, t.MsgID)
	if msgRec == nil {
		return
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if err := verifyMessageTombstone(t, &manifest, msgRec.SenderPeerID); err != nil {
		return
	}
	if err := s.db.DeleteCommunityMessage(t.RoomID, t.MsgID); err != nil {
		return
	}
	s.stopChatFileSeedingForMessage(t.MsgID)
	if s.emit != nil {
		s.emit("community:message:deleted", map[string]string{
			"roomId": t.RoomID,
			"msgId":  t.MsgID,
		})
	}
}

func (s *CommunityService) handleIncomingMedia(fromPeerID string, raw []byte) {
	var frame MediaFrame
	if json.Unmarshal(raw, &frame) != nil {
		return
	}
	switch frame.Type {
	case "steam_img_req", "steam_img_chunk", "steam_img_err":
		s.handleIncomingSteamImage(fromPeerID, frame)
		return
	}
	if !signalproto.IsValidRendezvousID(frame.Hash) {
		return
	}
	switch frame.Type {
	case "media_req":
		// Hard-block images/covers over TURN relay connections (strictly direct P2P only).
		if s.mesh.IsRelayed(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "direct_p2p_required"})
			return
		}
		if !s.allowMediaRequest(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "rate_limited"})
			return
		}
		if !s.isPeerAuthorizedForMedia(fromPeerID, frame.Hash) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "unauthorized"})
			return
		}
		data, err := s.ReadLocalMedia(frame.Hash)
		if err != nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "not found"})
			return
		}
		if _, err := ValidateSafeImageBytes(data); err != nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "invalid media"})
			return
		}
		totalChunks := (len(data) + MediaChunkBytes - 1) / MediaChunkBytes
		for i := 0; i < totalChunks; i++ {
			for wait := 0; wait < 200 && s.mesh.MediaBufferedAmount(fromPeerID) > 1024*1024; wait++ {
				time.Sleep(15 * time.Millisecond)
			}
			start := i * MediaChunkBytes
			end := start + MediaChunkBytes
			if end > len(data) {
				end = len(data)
			}
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{
				Type:       "media_chunk",
				Hash:       frame.Hash,
				TotalSize:  len(data),
				ChunkIndex: i,
				TotalChunk: totalChunks,
				Data:       data[start:end],
			})
		}
	case "media_chunk":
		// Reject unsolicited chunks — only accept hashes actively requested by a waiter.
		s.mediaWaitMu.Lock()
		hasWaiter := len(s.mediaWaiters[frame.Hash]) > 0
		s.mediaWaitMu.Unlock()
		if !hasWaiter {
			return
		}
		if frame.TotalChunk <= 0 || frame.TotalChunk > maxMediaChunks {
			return
		}
		if frame.TotalSize <= 0 || frame.TotalSize > MaxMediaImageBytes {
			return
		}
		if len(frame.Data) == 0 || len(frame.Data) > MediaChunkBytes {
			return
		}
		if frame.ChunkIndex < 0 || frame.ChunkIndex >= frame.TotalChunk {
			return
		}

		now := time.Now()
		s.mediaMu.Lock()
		if s.mediaInflight == nil {
			s.mediaInflight = make(map[string]*mediaAssembly)
		}
		for h, old := range s.mediaInflight {
			if now.Sub(old.createdAt) > mediaAssemblyTTL {
				delete(s.mediaInflight, h)
			}
		}
		asm := s.mediaInflight[frame.Hash]
		if asm == nil {
			if len(s.mediaInflight) >= maxMediaInflightEntries {
				s.mediaMu.Unlock()
				return
			}
			asm = &mediaAssembly{
				chunks:      make([][]byte, frame.TotalChunk),
				totalChunks: frame.TotalChunk,
				mimeType:    frame.MimeType,
				createdAt:   now,
			}
			s.mediaInflight[frame.Hash] = asm
		}
		if asm.totalChunks != frame.TotalChunk {
			s.mediaMu.Unlock()
			return
		}
		var completed []byte
		if asm.chunks[frame.ChunkIndex] == nil {
			if asm.receivedBytes+len(frame.Data) > MaxMediaImageBytes {
				delete(s.mediaInflight, frame.Hash)
				s.mediaMu.Unlock()
				return
			}
			chunkCopy := make([]byte, len(frame.Data))
			copy(chunkCopy, frame.Data)
			asm.chunks[frame.ChunkIndex] = chunkCopy
			asm.received++
			asm.receivedBytes += len(chunkCopy)
			if asm.received == asm.totalChunks {
				completed = make([]byte, 0, asm.receivedBytes)
				for _, c := range asm.chunks {
					completed = append(completed, c...)
				}
				delete(s.mediaInflight, frame.Hash)
			}
		}
		s.mediaMu.Unlock()
		if len(completed) > 0 {
			if _, err := ValidateSafeImageBytes(completed); err != nil {
				return
			}
			sum := blake3.Sum256(completed)
			if hex.EncodeToString(sum[:]) == frame.Hash {
				if _, err := s.StoreLocalMedia(completed, MaxMediaImageBytes); err != nil {
					return
				}
				s.mediaWaitMu.Lock()
				for _, ch := range s.mediaWaiters[frame.Hash] {
					close(ch)
				}
				delete(s.mediaWaiters, frame.Hash)
				delete(s.mediaRemaining, frame.Hash)
				s.mediaWaitMu.Unlock()
			}
		}
	case "media_err":
		// Only wake waiters early if every queried peer reported not found.
		s.mediaWaitMu.Lock()
		if rem, ok := s.mediaRemaining[frame.Hash]; ok {
			rem--
			if rem <= 0 {
				delete(s.mediaRemaining, frame.Hash)
				for _, ch := range s.mediaWaiters[frame.Hash] {
					close(ch)
				}
				delete(s.mediaWaiters, frame.Hash)
			} else {
				s.mediaRemaining[frame.Hash] = rem
			}
		}
		s.mediaWaitMu.Unlock()
	}
}

// FetchMedia ensures a media blob is cached locally by requesting it from online peers if missing.
func (s *CommunityService) FetchMedia(hash string, timeout time.Duration) ([]byte, error) {
	return s.FetchMediaScoped(hash, "", "", timeout)
}

// FetchMediaScoped fetches a media blob strictly from peers authorized for the given scope
// ("dm" -> only targetID, "room" -> only connected members of room targetID).
func (s *CommunityService) FetchMediaScoped(hash, scope, targetID string, timeout time.Duration) ([]byte, error) {
	if data, err := s.ReadLocalMedia(hash); err == nil {
		if _, vErr := ValidateSafeImageBytes(data); vErr != nil {
			return nil, vErr
		}
		return data, nil
	}
	if !signalproto.IsValidRendezvousID(hash) {
		return nil, errors.New("invalid hash")
	}

	var roomRendezvous string
	if scope == "room" && targetID != "" && s.db != nil {
		if roomRec, _ := s.db.GetCommunityRoom(targetID); roomRec != nil {
			roomRendezvous = roomRec.RendezvousID
		}
	}

	var peerIDs []string
	if scope == "dm" && targetID != "" {
		s.mesh.mu.RLock()
		pl := s.mesh.peers[targetID]
		if pl != nil && pl.ready.Load() && !pl.relayed.Load() {
			peerIDs = append(peerIDs, targetID)
		}
		s.mesh.mu.RUnlock()
	} else if scope == "room" && roomRendezvous != "" {
		for _, pid := range s.mesh.ConnectedRoomPeers(roomRendezvous) {
			if !s.mesh.IsRelayed(pid) {
				peerIDs = append(peerIDs, pid)
			}
		}
	} else {
		s.mesh.mu.RLock()
		peerIDs = make([]string, 0, len(s.mesh.peers))
		for pid, pl := range s.mesh.peers {
			if pl.ready.Load() && !pl.relayed.Load() {
				peerIDs = append(peerIDs, pid)
			}
		}
		s.mesh.mu.RUnlock()
	}
	if len(peerIDs) == 0 {
		return nil, errors.New("no direct P2P peers available for media transfer")
	}

	ch := make(chan struct{})
	s.mediaWaitMu.Lock()
	if s.mediaWaiters == nil {
		s.mediaWaiters = make(map[string][]chan struct{})
	}
	if s.mediaRemaining == nil {
		s.mediaRemaining = make(map[string]int)
	}
	s.mediaWaiters[hash] = append(s.mediaWaiters[hash], ch)
	s.mediaRemaining[hash] = len(peerIDs)
	s.mediaWaitMu.Unlock()

	for _, pid := range peerIDs {
		_ = s.mesh.SendMedia(pid, MediaFrame{Type: "media_req", Hash: hash})
	}
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	select {
	case <-ch:
		return s.ReadLocalMedia(hash)
	case <-time.After(timeout):
		s.mediaWaitMu.Lock()
		waiters := s.mediaWaiters[hash]
		for i, w := range waiters {
			if w == ch {
				s.mediaWaiters[hash] = append(waiters[:i], waiters[i+1:]...)
				break
			}
		}
		if len(s.mediaWaiters[hash]) == 0 {
			delete(s.mediaWaiters, hash)
			delete(s.mediaRemaining, hash)
		}
		s.mediaWaitMu.Unlock()
		return nil, errors.New("media fetch timeout")
	}
}

// mediaState keeps transient reassembly, ACL scope, and rate-limit maps inside CommunityService.
type mediaState struct {
	mediaMu        sync.Mutex
	mediaInflight  map[string]*mediaAssembly
	mediaWaitMu    sync.Mutex
	mediaWaiters   map[string][]chan struct{}
	mediaRemaining map[string]int
	mediaScopeMu   sync.RWMutex
	mediaScopes    map[string]*mediaScope
	mediaReqMu     sync.Mutex
	mediaReqTimes  map[string][]time.Time
}
