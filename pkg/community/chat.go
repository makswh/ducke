package community

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"gamevault/pkg/appevents"
	"strconv"
	"strings"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
	"github.com/google/uuid"
)

const (
	maxIncomingWireBytes       = 128 * 1024
	maxIncomingChatBodyBytes   = 16 * 1024
	maxIncomingAttachmentBytes = 64 * 1024
	maxIncomingReplyIDLen      = 128
	maxIncomingMsgIDLen        = 128
	maxSyncResponseEnvelopes   = 200
)

// WireEnvelopeKind wraps room or pairwise envelopes on the "chat" DataChannel.
type WireEnvelopeKind struct {
	Type    string                   `json:"type"` // "room_env" | "pairwise_env"
	RoomEnv *crypto.RoomEnvelope     `json:"roomEnv,omitempty"`
	PairEnv *crypto.PairwiseEnvelope `json:"pairEnv,omitempty"`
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
		s.emit(appevents.CommunityMessage, rec)
	}
	return rec, nil
}

// SendRoomImage reads an image file (≤ 4 MiB), validates it, strips EXIF/GPS metadata, caches it, and broadcasts.
func (s *CommunityService) SendRoomImage(roomID, imagePath, caption string) (database.CommunityMessageRecord, error) {
	return s.SendRoomImageWithReply(roomID, imagePath, caption, "")
}

// SendRoomImageWithReply sends a validated, EXIF-stripped image attachment with optional reply reference.
func (s *CommunityService) SendRoomImageWithReply(roomID, imagePath, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	att, err := s.prepareChatImage(imagePath, roomID, "")
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return s.SendRoomMessage(roomID, "image", caption, replyToMsgID, att)
}

// SendRoomImageDataURL decodes a base64 image data URL (e.g. clipboard paste), strips EXIF/GPS, caches, and broadcasts.
func (s *CommunityService) SendRoomImageDataURL(roomID, dataURL, fileName, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	raw, ext, err := decodeChatImageDataURL(dataURL)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = "screenshot." + ext
	}
	att, err := s.prepareChatImageBytes(raw, fileName, roomID, "")
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return s.SendRoomMessage(roomID, "image", caption, replyToMsgID, att)
}

func (s *CommunityService) handleIncomingChat(fromPeerID string, raw []byte) {
	if len(raw) == 0 || len(raw) > maxIncomingWireBytes {
		return
	}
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
	if env == nil || env.RoomID == "" || env.MsgID == "" || len(env.MsgID) > maxIncomingMsgIDLen {
		return false
	}
	if s.mesh != nil && s.mesh.IsSeen(env.MsgID) {
		return false
	}
	roomRec, err := s.db.GetCommunityRoom(env.RoomID)
	if err != nil || roomRec == nil {
		return false
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if manifest.IsBanned(env.SenderPeerID) || (fromPeerID != "" && manifest.IsBanned(fromPeerID)) {
		return false
	}
	if env.KeyEpoch != roomRec.KeyEpoch {
		return false
	}
	plain, err := crypto.VerifyAndDecryptRoomPayload(roomRec.RoomKey, env)
	if err != nil {
		return false
	}
	if s.mesh != nil && !s.mesh.MarkSeen(env.MsgID) {
		return false
	}
	s.observeLamport(env.LamportClock)

	var chatPayload RoomChatPayload
	if json.Unmarshal(plain, &chatPayload) != nil {
		return false
	}
	if len(chatPayload.Body) > maxIncomingChatBodyBytes || len(chatPayload.AttachmentJSON) > maxIncomingAttachmentBytes || len(chatPayload.ReplyToMsgID) > maxIncomingReplyIDLen {
		return false
	}
	if chatPayload.Kind == "" {
		chatPayload.Kind = "text"
	}
	switch chatPayload.Kind {
	case "text", "image", "file", "share_card":
	case "msg_edit":
		targetID := chatPayload.ReplyToMsgID
		newBody := strings.TrimSpace(chatPayload.Body)
		if targetID == "" || newBody == "" {
			return false
		}
		target, err := s.db.GetCommunityMessage(env.RoomID, targetID)
		if err != nil || target == nil {
			return false
		}
		if target.SenderPeerID != env.SenderPeerID || target.Kind == "system" || target.Kind == "share_card" {
			return false
		}
		if target.EditedAt > 0 && env.Timestamp < target.EditedAt {
			return false
		}
		if err := s.db.UpdateCommunityMessageBody(env.RoomID, targetID, newBody, env.Timestamp); err != nil {
			return false
		}
		if s.emit != nil {
			s.emit(appevents.CommunityMessageEdited, map[string]any{
				"roomId":   env.RoomID,
				"msgId":    targetID,
				"body":     newBody,
				"editedAt": env.Timestamp,
			})
		}
		if forward && env.TTLHops > 1 {
			fwd := *env
			fwd.TTLHops--
			wire, _ := json.Marshal(WireEnvelopeKind{Type: "room_env", RoomEnv: &fwd})
			s.mesh.BroadcastChat(roomRec.RendezvousID, wire, fromPeerID)
		}
		return true
	case "system":
		ownerID, _ := manifest.OwnerPeerID()
		isPendingRecipient := manifest.PendingTransfer != nil && manifest.PendingTransfer.ToPeerID == env.SenderPeerID
		if env.SenderPeerID != ownerID && !manifest.IsModerator(env.SenderPeerID) && !isPendingRecipient {
			return false
		}
	default:
		return false
	}
	chatPayload.SenderNick = SanitizeNickname(chatPayload.SenderNick)
	chatPayload.SenderAvatar = sanitizeAvatarHash(chatPayload.SenderAvatar)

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
		s.emit(appevents.CommunityMessage, rec)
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
			s.emit(appevents.CommunityNotify, CommunityNotifyEvent{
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
	if peer.IsBlocked {
		return database.CommunityDMRecord{}, errors.New("Пользователь заблокирован — разблокируйте его, чтобы отправить сообщение")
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
		s.emit(appevents.CommunityDM, rec)
	}
	return rec, nil
}

// SendDirectImage sends a validated, EXIF-stripped E2EE image attachment in a direct message.
func (s *CommunityService) SendDirectImage(targetPeerID, imagePath, caption string) (database.CommunityDMRecord, error) {
	return s.SendDirectImageWithReply(targetPeerID, imagePath, caption, "")
}

// SendDirectImageWithReply sends a validated, EXIF-stripped image attachment in a DM with optional reply reference.
func (s *CommunityService) SendDirectImageWithReply(targetPeerID, imagePath, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	att, err := s.prepareChatImage(imagePath, "", targetPeerID)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return s.SendDirectMessage(targetPeerID, "image", caption, replyToMsgID, att)
}

// SendDirectImageDataURL decodes a base64 image data URL (e.g. clipboard paste), strips EXIF/GPS, and sends it in a DM.
func (s *CommunityService) SendDirectImageDataURL(targetPeerID, dataURL, fileName, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	raw, ext, err := decodeChatImageDataURL(dataURL)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = "screenshot." + ext
	}
	att, err := s.prepareChatImageBytes(raw, fileName, "", targetPeerID)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return s.SendDirectMessage(targetPeerID, "image", caption, replyToMsgID, att)
}

func (s *CommunityService) processPairwiseEnvelope(fromPeerID string, env *crypto.PairwiseEnvelope) {
	if env == nil || env.MsgID == "" || len(env.MsgID) > maxIncomingMsgIDLen {
		return
	}
	if fromPeerID != "" && env.SenderPeerID != fromPeerID {
		return
	}
	plain, err := crypto.DecryptPairwise(s.id, env)
	if err != nil {
		return
	}
	var p DMPayload
	if json.Unmarshal(plain, &p) != nil {
		return
	}

	if p.Type == "key_rotation" {
		s.handleKeyRotation(env.SenderPeerID, p)
		return
	}

	if peerRec, _ := s.db.GetCommunityPeer(env.SenderPeerID); peerRec != nil && peerRec.IsBlocked {
		return
	}
	if s.isPeerBannedInAllSharedRooms(env.SenderPeerID) {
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
		if p.Kind == "" {
			p.Kind = "text"
		}
		switch p.Kind {
		case "text", "image", "file":
		default:
			return
		}
		if len(p.Body) > maxIncomingChatBodyBytes || len(p.AttachmentJSON) > maxIncomingAttachmentBytes || len(p.ReplyToMsgID) > maxIncomingReplyIDLen {
			return
		}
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
			s.emit(appevents.CommunityDM, rec)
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
			s.emit(appevents.CommunityNotify, CommunityNotifyEvent{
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
		if p.AckMsgID != "" && len(p.AckMsgID) <= maxIncomingMsgIDLen {
			_ = s.db.UpdateDMDeliveryStatusForPeer(env.SenderPeerID, p.AckMsgID, "delivered")
			if s.emit != nil {
				s.emit(appevents.CommunityDMStatus, map[string]string{"msgId": p.AckMsgID, "status": "delivered"})
			}
		}
	case "dm_read":
		if p.AckMsgID != "" && len(p.AckMsgID) <= maxIncomingMsgIDLen {
			_ = s.db.UpdateDMDeliveryStatusForPeer(env.SenderPeerID, p.AckMsgID, "read")
			if s.emit != nil {
				s.emit(appevents.CommunityDMStatus, map[string]string{"msgId": p.AckMsgID, "status": "read"})
			}
		}
	case "dm_edit":
		newBody := strings.TrimSpace(p.Body)
		if p.AckMsgID == "" || len(p.AckMsgID) > maxIncomingMsgIDLen || newBody == "" || len(newBody) > maxIncomingChatBodyBytes {
			return
		}
		target, err := s.db.GetCommunityDM(env.SenderPeerID, p.AckMsgID)
		if err != nil || target == nil || target.Direction != "in" {
			return
		}
		if target.EditedAt > 0 && env.Timestamp < target.EditedAt {
			return
		}
		if err := s.db.UpdateCommunityDMBody(env.SenderPeerID, p.AckMsgID, newBody, env.Timestamp); err == nil && s.emit != nil {
			s.emit(appevents.CommunityDMEdited, map[string]any{
				"peerId":   env.SenderPeerID,
				"msgId":    p.AckMsgID,
				"body":     newBody,
				"editedAt": env.Timestamp,
			})
		}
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
	if s.mesh != nil && !s.mesh.IsPeerInRendezvous(peerID, roomRec.RendezvousID) {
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
	// Also sync active pinned messages so new/reconnecting peers see the current pin banner.
	if pins, err := s.db.GetPinnedMessages(msg.RoomID); err == nil && len(pins) > 0 {
		notices := make([]*MessagePinNotice, 0, len(pins))
		for _, p := range pins {
			if p.PinJSON == "" {
				continue
			}
			var n MessagePinNotice
			if json.Unmarshal([]byte(p.PinJSON), &n) == nil && n.MsgID != "" {
				notices = append(notices, &n)
			}
		}
		if len(notices) > 0 {
			_ = s.mesh.SendCtrl(peerID, CtrlMessage{Type: "pin_sync", RoomID: msg.RoomID, PinNotices: notices})
		}
	}
}

func (s *CommunityService) handleSyncResponse(peerID string, msg CtrlMessage) {
	limit := len(msg.Envelopes)
	if limit > maxSyncResponseEnvelopes {
		limit = maxSyncResponseEnvelopes
	}
	for _, raw := range msg.Envelopes[:limit] {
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
	if p.Manifest.RoomID != p.RoomID || p.Manifest.KeyEpoch != p.NewEpoch {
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
			s.emit(appevents.CommunityBanned, map[string]string{"roomId": p.RoomID})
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
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomRec.RoomID)
	}

	for _, bannedID := range p.Manifest.BannedPeers {
		s.mesh.DisconnectPeer(bannedID)
	}
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomRec.RoomID)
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
		s.emit(appevents.CommunityMessageDeleted, map[string]string{
			"roomId": roomID,
			"msgId":  msgID,
		})
		s.emit(appevents.CommunityPinsUpdated, roomID)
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
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if manifest.IsBanned(peerID) || manifest.IsBanned(t.DeletedByPeerID) {
		return
	}
	if s.mesh != nil && !s.mesh.IsPeerInRendezvous(peerID, roomRec.RendezvousID) {
		return
	}
	msgRec, _ := s.db.GetCommunityMessage(t.RoomID, t.MsgID)
	if msgRec == nil {
		return
	}
	if err := verifyMessageTombstone(t, &manifest, msgRec.SenderPeerID); err != nil {
		return
	}
	if err := s.db.DeleteCommunityMessage(t.RoomID, t.MsgID); err != nil {
		return
	}
	s.stopChatFileSeedingForMessage(t.MsgID)
	if s.emit != nil {
		s.emit(appevents.CommunityMessageDeleted, map[string]string{
			"roomId": t.RoomID,
			"msgId":  t.MsgID,
		})
		s.emit(appevents.CommunityPinsUpdated, t.RoomID)
	}
}

// SearchRoomMessages searches room messages (Cyrillic-safe case-insensitive).
func (s *CommunityService) SearchRoomMessages(roomID, query string, limit int) ([]database.CommunityMessageRecord, error) {
	return s.db.SearchCommunityMessages(roomID, query, limit)
}

// SearchDMMessages searches DM messages (Cyrillic-safe case-insensitive).
func (s *CommunityService) SearchDMMessages(peerID, query string, limit int) ([]database.CommunityDMRecord, error) {
	return s.db.SearchCommunityDMs(peerID, query, limit)
}

// GetRoomMessagesAround returns a chronological slice around targetTs for jumping to a search/pin result.
func (s *CommunityService) GetRoomMessagesAround(roomID string, targetTs int64) ([]database.CommunityMessageRecord, error) {
	return s.db.GetCommunityMessagesAround(roomID, targetTs, 40)
}

// GetDMMessagesAround returns a chronological slice around targetTs for jumping to a search result in DMs.
func (s *CommunityService) GetDMMessagesAround(peerID string, targetTs int64) ([]database.CommunityDMRecord, error) {
	return s.db.GetCommunityDMsAround(peerID, targetTs, 40)
}

// GetRoomChatMedia returns image/file attachments from a room chat ordered newest first.
func (s *CommunityService) GetRoomChatMedia(roomID, kind string, limit int) ([]database.CommunityMessageRecord, error) {
	return s.db.GetRoomChatMedia(roomID, kind, limit)
}

// GetDMChatMedia returns image/file attachments from a DM thread ordered newest first.
func (s *CommunityService) GetDMChatMedia(peerID, kind string, limit int) ([]database.CommunityDMRecord, error) {
	return s.db.GetDMChatMedia(peerID, kind, limit)
}

// EditRoomMessage edits the body of an own room message and broadcasts an E2EE edit envelope.
func (s *CommunityService) EditRoomMessage(roomID, msgID, newBody string) (database.CommunityMessageRecord, error) {
	newBody = strings.TrimSpace(newBody)
	if newBody == "" {
		return database.CommunityMessageRecord{}, errors.New("текст сообщения не может быть пустым")
	}
	if len(newBody) > maxIncomingChatBodyBytes {
		return database.CommunityMessageRecord{}, errors.New("сообщение слишком длинное")
	}
	roomRec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return database.CommunityMessageRecord{}, errors.New("комната не найдена")
	}
	msgRec, err := s.db.GetCommunityMessage(roomID, msgID)
	if err != nil || msgRec == nil {
		return database.CommunityMessageRecord{}, errors.New("сообщение не найдено")
	}
	if msgRec.SenderPeerID != s.id.PeerID {
		return database.CommunityMessageRecord{}, errors.New("можно редактировать только свои сообщения")
	}
	if msgRec.Kind == "system" || msgRec.Kind == "share_card" {
		return database.CommunityMessageRecord{}, errors.New("этот тип сообщения нельзя редактировать")
	}
	now := time.Now().Unix()
	if now < msgRec.EditedAt {
		now = msgRec.EditedAt + 1
	}
	if err := s.db.UpdateCommunityMessageBody(roomID, msgID, newBody, now); err != nil {
		return database.CommunityMessageRecord{}, err
	}
	msgRec.Body = newBody
	msgRec.EditedAt = now

	editMsgID := uuid.NewString()
	lamport := s.nextLamport()
	payloadBytes, _ := json.Marshal(RoomChatPayload{
		Kind:         "msg_edit",
		Body:         newBody,
		ReplyToMsgID: msgID,
		SenderNick:   s.currentNickname(),
		SenderAvatar: s.avatarHash,
	})
	if env, err := crypto.EncryptRoomPayload(s.id, roomRec.RoomKey, roomID, roomRec.KeyEpoch, editMsgID, lamport, now, payloadBytes); err == nil {
		s.mesh.MarkSeen(editMsgID)
		wire, _ := json.Marshal(WireEnvelopeKind{Type: "room_env", RoomEnv: env})
		s.mesh.BroadcastChat(roomRec.RendezvousID, wire, "")
	}
	if s.emit != nil {
		s.emit(appevents.CommunityMessageEdited, map[string]any{
			"roomId":   roomID,
			"msgId":    msgID,
			"body":     newBody,
			"editedAt": now,
		})
	}
	return *msgRec, nil
}

// EditDirectMessage edits the body of an outgoing DM and sends an encrypted dm_edit envelope.
func (s *CommunityService) EditDirectMessage(peerID, msgID, newBody string) (database.CommunityDMRecord, error) {
	newBody = strings.TrimSpace(newBody)
	if newBody == "" {
		return database.CommunityDMRecord{}, errors.New("текст сообщения не может быть пустым")
	}
	if len(newBody) > maxIncomingChatBodyBytes {
		return database.CommunityDMRecord{}, errors.New("сообщение слишком длинное")
	}
	dmRec, err := s.db.GetCommunityDM(peerID, msgID)
	if err != nil || dmRec == nil {
		return database.CommunityDMRecord{}, errors.New("сообщение не найдено")
	}
	if dmRec.Direction != "out" {
		return database.CommunityDMRecord{}, errors.New("можно редактировать только свои сообщения")
	}
	now := time.Now().Unix()
	if now < dmRec.EditedAt {
		now = dmRec.EditedAt + 1
	}
	if err := s.db.UpdateCommunityDMBody(peerID, msgID, newBody, now); err != nil {
		return database.CommunityDMRecord{}, err
	}
	dmRec.Body = newBody
	dmRec.EditedAt = now

	if peer, err := s.db.GetCommunityPeer(peerID); err == nil && peer != nil && len(peer.BoxPubKey) == 32 && s.mesh.IsPeerConnected(peerID) {
		var boxPub [32]byte
		copy(boxPub[:], peer.BoxPubKey)
		b, _ := json.Marshal(DMPayload{
			Type:     "dm_edit",
			AckMsgID: msgID,
			Body:     newBody,
		})
		if env, err := crypto.EncryptPairwise(s.id, peerID, boxPub, uuid.NewString(), now, b); err == nil {
			wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: env})
			_ = s.mesh.SendChat(peerID, wire)
		}
	}
	if s.emit != nil {
		s.emit(appevents.CommunityDMEdited, map[string]any{
			"peerId":   peerID,
			"msgId":    msgID,
			"body":     newBody,
			"editedAt": now,
		})
	}
	return *dmRec, nil
}

func messagePinSignBytes(n *MessagePinNotice) []byte {
	pinnedStr := "0"
	if n.Pinned {
		pinnedStr = "1"
	}
	return []byte(strings.Join([]string{
		"ducke-msg-pin-v1",
		n.RoomID,
		n.MsgID,
		pinnedStr,
		n.ActorPeerID,
		strconv.FormatInt(n.Timestamp, 10),
	}, "\n"))
}

func canPinMessage(manifest *crypto.RoomManifest, actorPeerID string) bool {
	ownerID, err := manifest.OwnerPeerID()
	if err == nil && actorPeerID == ownerID {
		return true
	}
	return manifest.IsModerator(actorPeerID)
}

func verifyMessagePinNotice(n *MessagePinNotice, manifest *crypto.RoomManifest) error {
	if n == nil || n.RoomID == "" || n.MsgID == "" || n.ActorPeerID == "" {
		return errors.New("invalid pin notice")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(n.ActorPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid actorPubKey")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubBytes)) != n.ActorPeerID {
		return errors.New("actorPubKey does not match actorPeerId")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(n.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid pin signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), messagePinSignBytes(n), sigBytes) {
		return errors.New("pin signature verification failed")
	}
	if !canPinMessage(manifest, n.ActorPeerID) {
		return errors.New("unauthorized message pin")
	}
	return nil
}

// SetRoomMessagePinned pins or unpins a room message (owner/moderator only) and broadcasts a signed notice.
func (s *CommunityService) SetRoomMessagePinned(roomID, msgID string, pinned bool) error {
	roomRec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return errors.New("комната не найдена")
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if !canPinMessage(&manifest, s.id.PeerID) {
		return errors.New("закреплять сообщения могут только владелец и модераторы")
	}
	if pinned {
		msgRec, err := s.db.GetCommunityMessage(roomID, msgID)
		if err != nil || msgRec == nil {
			return errors.New("сообщение не найдено")
		}
	}
	now := time.Now().Unix()
	notice := &MessagePinNotice{
		MsgID:       msgID,
		RoomID:      roomID,
		Pinned:      pinned,
		ActorPeerID: s.id.PeerID,
		ActorPubKey: base64.StdEncoding.EncodeToString(s.id.SignPub),
		Timestamp:   now,
	}
	notice.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, messagePinSignBytes(notice)))

	if pinned {
		pinJSON, _ := json.Marshal(notice)
		if err := s.db.UpsertPinnedMessage(database.CommunityPinnedMessageRecord{
			RoomID:   roomID,
			MsgID:    msgID,
			PinnedBy: s.id.PeerID,
			PinnedAt: now,
			PinJSON:  string(pinJSON),
		}); err != nil {
			return err
		}
	} else {
		if err := s.db.DeletePinnedMessage(roomID, msgID); err != nil {
			return err
		}
	}

	s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
		Type:   "msg_pin",
		RoomID: roomID,
		MsgPin: notice,
	}, "")
	if s.emit != nil {
		s.emit(appevents.CommunityPinsUpdated, roomID)
	}
	return nil
}

// GetRoomPinnedMessages returns active pinned messages enriched with preview text/sender metadata.
func (s *CommunityService) GetRoomPinnedMessages(roomID string) ([]PinnedMessageDTO, error) {
	pins, err := s.db.GetPinnedMessages(roomID)
	if err != nil {
		return []PinnedMessageDTO{}, err
	}
	out := make([]PinnedMessageDTO, 0, len(pins))
	for _, p := range pins {
		msgRec, err := s.db.GetCommunityMessage(roomID, p.MsgID)
		if err != nil || msgRec == nil {
			continue
		}
		nick := msgRec.SenderPeerID
		if len(nick) > 8 {
			nick = nick[:8]
		}
		if peer, _ := s.db.GetCommunityPeer(msgRec.SenderPeerID); peer != nil && peer.Nickname != "" {
			nick = peer.Nickname
		}
		out = append(out, PinnedMessageDTO{
			RoomID:       p.RoomID,
			MsgID:        p.MsgID,
			PinnedBy:     p.PinnedBy,
			PinnedAt:     p.PinnedAt,
			SenderPeerID: msgRec.SenderPeerID,
			SenderNick:   nick,
			Kind:         msgRec.Kind,
			Body:         msgRec.Body,
			Timestamp:    msgRec.Timestamp,
		})
	}
	return out, nil
}

func (s *CommunityService) applyPinNotice(peerID string, n *MessagePinNotice) bool {
	if n == nil || n.RoomID == "" || n.MsgID == "" {
		return false
	}
	roomRec, _ := s.db.GetCommunityRoom(n.RoomID)
	if roomRec == nil {
		return false
	}
	var manifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
	if manifest.IsBanned(peerID) || manifest.IsBanned(n.ActorPeerID) {
		return false
	}
	if s.mesh != nil && !s.mesh.IsPeerInRendezvous(peerID, roomRec.RendezvousID) {
		return false
	}
	if verifyMessagePinNotice(n, &manifest) != nil {
		return false
	}
	if n.Pinned {
		pinJSON, _ := json.Marshal(n)
		_ = s.db.UpsertPinnedMessage(database.CommunityPinnedMessageRecord{
			RoomID:   n.RoomID,
			MsgID:    n.MsgID,
			PinnedBy: n.ActorPeerID,
			PinnedAt: n.Timestamp,
			PinJSON:  string(pinJSON),
		})
	} else {
		_ = s.db.DeletePinnedMessage(n.RoomID, n.MsgID)
	}
	return true
}

func (s *CommunityService) handleMessagePin(peerID string, msg CtrlMessage) {
	if s.applyPinNotice(peerID, msg.MsgPin) && s.emit != nil {
		s.emit(appevents.CommunityPinsUpdated, msg.MsgPin.RoomID)
	}
}

func (s *CommunityService) handlePinSync(peerID string, msg CtrlMessage) {
	if len(msg.PinNotices) == 0 {
		return
	}
	limit := len(msg.PinNotices)
	if limit > 50 {
		limit = 50
	}
	updatedRoom := ""
	for _, n := range msg.PinNotices[:limit] {
		if s.applyPinNotice(peerID, n) {
			updatedRoom = n.RoomID
		}
	}
	if updatedRoom != "" && s.emit != nil {
		s.emit(appevents.CommunityPinsUpdated, updatedRoom)
	}
}
