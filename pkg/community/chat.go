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
	chunks      [][]byte
	totalChunks int
	received    int
	mimeType    string
}

func (s *CommunityService) mediaDir() string {
	dir := filepath.Join(s.appDataDir, "community_media")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// StoreLocalMedia hashes bytes with BLAKE3 and caches them under community_media/.
func (s *CommunityService) StoreLocalMedia(data []byte, maxBytes int) (string, error) {
	if len(data) == 0 {
		return "", errors.New("пустой файл")
	}
	if len(data) > maxBytes {
		return "", fmt.Errorf("файл превышает лимит (%d КБ)", maxBytes/1024)
	}
	sum := blake3.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	path := filepath.Join(s.mediaDir(), hash+".bin")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			return "", err
		}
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

// SendRoomImage reads an image file (≤ 4 MiB), caches it, sends a message referencing its hash, and broadcasts.
func (s *CommunityService) SendRoomImage(roomID, imagePath, caption string) (database.CommunityMessageRecord, error) {
	data, err := os.ReadFile(imagePath)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	hash, err := s.StoreLocalMedia(data, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	att, _ := json.Marshal(map[string]any{
		"hash": hash,
		"size": len(data),
		"name": filepath.Base(imagePath),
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
			case "share_card":
				preview = "Поделился папкой: " + preview
			}
			s.emit("community:notify", CommunityNotifyEvent{
				Kind:      "room",
				RoomID:    env.RoomID,
				RoomTitle: manifest.Title,
				PeerID:    env.SenderPeerID,
				Sender:    senderNick,
				MsgKind:   chatPayload.Kind,
				Body:      preview,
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

// SendDirectImage sends an E2EE image attachment in a direct message.
func (s *CommunityService) SendDirectImage(targetPeerID, imagePath, caption string) (database.CommunityDMRecord, error) {
	data, err := os.ReadFile(imagePath)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	hash, err := s.StoreLocalMedia(data, MaxMediaImageBytes)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	att, _ := json.Marshal(map[string]any{
		"hash": hash,
		"size": len(data),
		"name": filepath.Base(imagePath),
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
			}
			s.emit("community:notify", CommunityNotifyEvent{
				Kind:    "dm",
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
	case "media_req":
		// Hard-block images/covers over TURN relay connections (strictly direct P2P only).
		if s.mesh.IsRelayed(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "direct_p2p_required"})
			return
		}
		data, err := s.ReadLocalMedia(frame.Hash)
		if err != nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "not found"})
			return
		}
		totalChunks := (len(data) + MediaChunkBytes - 1) / MediaChunkBytes
		for i := 0; i < totalChunks; i++ {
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
		s.mediaMu.Lock()
		asm := s.mediaInflight[frame.Hash]
		if asm == nil && frame.TotalChunk > 0 && frame.TotalChunk <= 512 {
			asm = &mediaAssembly{
				chunks:      make([][]byte, frame.TotalChunk),
				totalChunks: frame.TotalChunk,
				mimeType:    frame.MimeType,
			}
			s.mediaInflight[frame.Hash] = asm
		}
		var completed []byte
		if asm != nil && frame.ChunkIndex >= 0 && frame.ChunkIndex < asm.totalChunks && asm.chunks[frame.ChunkIndex] == nil {
			asm.chunks[frame.ChunkIndex] = frame.Data
			asm.received++
			if asm.received == asm.totalChunks {
				completed = make([]byte, 0, frame.TotalSize)
				for _, c := range asm.chunks {
					completed = append(completed, c...)
				}
				delete(s.mediaInflight, frame.Hash)
			}
		}
		s.mediaMu.Unlock()
		if len(completed) > 0 {
			sum := blake3.Sum256(completed)
			if hex.EncodeToString(sum[:]) == frame.Hash {
				_, _ = s.StoreLocalMedia(completed, MaxMediaImageBytes)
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
	if data, err := s.ReadLocalMedia(hash); err == nil {
		return data, nil
	}
	if !signalproto.IsValidRendezvousID(hash) {
		return nil, errors.New("invalid hash")
	}

	s.mesh.mu.RLock()
	peerIDs := make([]string, 0, len(s.mesh.peers))
	for pid, pl := range s.mesh.peers {
		if pl.ready.Load() && !pl.relayed.Load() {
			peerIDs = append(peerIDs, pid)
		}
	}
	s.mesh.mu.RUnlock()
	if len(peerIDs) == 0 {
		return nil, errors.New("no direct P2P peers available for media transfer")
	}

	ch := make(chan struct{})
	s.mediaWaitMu.Lock()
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
		return nil, errors.New("media fetch timeout")
	}
}

// mediaState keeps transient reassembly maps inside CommunityService.
type mediaState struct {
	mediaMu        sync.Mutex
	mediaInflight  map[string]*mediaAssembly
	mediaWaitMu    sync.Mutex
	mediaWaiters   map[string][]chan struct{}
	mediaRemaining map[string]int
}
