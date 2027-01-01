package community

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gamevault/pkg/appevents"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
	"github.com/google/uuid"
)

// CreateRoom creates a new room owned by this user and joins its rendezvous ID.
func (s *CommunityService) CreateRoom(req CreateRoomRequest) (*RoomSummaryDTO, error) {
	if req.Title == "" {
		return nil, errors.New("укажите название комнаты")
	}
	roomID := uuid.NewString()
	rendezvousID := signalproto.DeriveRendezvousID(roomID)
	ownerPubB64 := base64.StdEncoding.EncodeToString(s.id.SignPub)
	var roomKey []byte
	var err error
	if req.IsPublic {
		roomKey = crypto.DerivePublicRoomKey(roomID, ownerPubB64, req.Password)
	} else {
		roomKey, err = crypto.GenerateRoomKey()
		if err != nil {
			return nil, err
		}
	}
	now := time.Now().Unix()
	manifest := &crypto.RoomManifest{
		RoomID:             roomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        ownerPubB64,
		InitialOwnerPubKey: ownerPubB64,
		Title:              req.Title,
		Description:        req.Description,
		Tags:               cleanTags(req.Tags),
		IsPublic:           req.IsPublic,
		Moderators:         []string{},
		BannedPeers:        []string{},
		UpdatedAt:          now,
	}
	manifest.Sign(s.id)
	mJSON, _ := json.Marshal(manifest)

	sigURL := s.cfg.GetSettings().Community.ActiveSignalingURL
	rec := database.CommunityRoomRecord{
		RoomID:          roomID,
		RendezvousID:    rendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        1,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 1,
		IsPublic:        req.IsPublic,
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}

	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(rendezvousID)
		if req.IsPublic {
			s.publishManagedPublicRooms()
		}
	}

	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return &dto, nil
}

// JoinRoomByInvite parses a ducke://room/... link, stores the room, and joins its rendezvous ID.
func (s *CommunityService) JoinRoomByInvite(inviteRaw string) (*RoomSummaryDTO, error) {
	inv, err := crypto.DecodeInvite(inviteRaw)
	if err != nil {
		return nil, err
	}
	roomKey, _ := base64.StdEncoding.DecodeString(inv.RoomKey)
	rendezvousID := signalproto.DeriveRendezvousID(inv.RoomID)
	now := time.Now().Unix()
	title := inv.Title
	if title == "" {
		title = "Комната " + inv.RoomID[:8]
	}
	manifest := &crypto.RoomManifest{
		RoomID:      inv.RoomID,
		Version:     1,
		KeyEpoch:    inv.KeyEpoch,
		OwnerPubKey: inv.OwnerPub,
		Title:       title,
		Tags:        []string{},
		Moderators:  []string{},
		BannedPeers: []string{},
		UpdatedAt:   now,
	}
	mJSON, _ := json.Marshal(manifest)
	sigURL := inv.SignalURL
	if sigURL == "" {
		sigURL = s.cfg.GetSettings().Community.ActiveSignalingURL
	}
	rec := database.CommunityRoomRecord{
		RoomID:          inv.RoomID,
		RendezvousID:    rendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        inv.KeyEpoch,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 0, // Accept first verified manifest from owner/peers
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}

	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(rendezvousID)
	}

	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, inv.RoomID)
	}
	return &dto, nil
}

// JoinPublicRoom verifies a signed PublicRoomCard, derives its room key, and joins it.
func (s *CommunityService) JoinPublicRoom(card signalproto.PublicRoomCard, password string) (*RoomSummaryDTO, error) {
	if _, err := signalproto.VerifyPublicRoomCard(card, time.Now()); err != nil {
		return nil, fmt.Errorf("недействительная карточка комнаты: %w", err)
	}
	keySeed := card.KeySeedPubKey
	if keySeed == "" {
		keySeed = card.OwnerPubKey
	}
	roomKey := crypto.DerivePublicRoomKey(card.RoomID, keySeed, password)
	now := time.Now().Unix()
	manifest := &crypto.RoomManifest{
		RoomID:             card.RoomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        card.OwnerPubKey,
		InitialOwnerPubKey: keySeed,
		Title:              card.Title,
		Description:        card.Description,
		Tags:               cleanTags(card.Tags),
		IsPublic:           true,
		Moderators:         []string{},
		BannedPeers:        []string{},
		UpdatedAt:          card.UpdatedAt,
	}
	mJSON, _ := json.Marshal(manifest)
	sigURL := s.cfg.GetSettings().Community.ActiveSignalingURL
	rec := database.CommunityRoomRecord{
		RoomID:          card.RoomID,
		RendezvousID:    card.RendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        1,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 0,
		IsPublic:        true,
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(card.RendezvousID)
	}
	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, card.RoomID)
	}
	return &dto, nil
}

// GetRoomInviteLink encodes a ducke://room/... link for a joined room.
func (s *CommunityService) GetRoomInviteLink(roomID string) (string, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return "", errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	return crypto.EncodeInvite(crypto.InvitePayload{
		RoomID:    rec.RoomID,
		RoomKey:   base64.StdEncoding.EncodeToString(rec.RoomKey),
		KeyEpoch:  rec.KeyEpoch,
		OwnerPub:  m.OwnerPubKey,
		SignalURL: rec.SignalURL,
		Title:     m.Title,
	})
}

// LeaveRoom unsubscribes from signaling and removes local room data for non-owners.
// Room owners must transfer ownership first, or delete an empty room via DeleteEmptyRoom.
func (s *CommunityService) LeaveRoom(roomID string) error {
	rec, _ := s.db.GetCommunityRoom(roomID)
	if rec != nil {
		var m crypto.RoomManifest
		_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
		if ownerID, err := m.OwnerPeerID(); err == nil && ownerID == s.id.PeerID {
			return errors.New("владелец не может покинуть комнату — передайте права владельца или удалите пустую комнату в разделе «Управление»")
		}
		s.mu.RLock()
		sc := s.signal
		s.mu.RUnlock()
		if sc != nil {
			_ = sc.LeaveRoom(rec.RendezvousID)
		}
		if s.mesh != nil {
			s.mesh.LeaveRoom(rec.RendezvousID)
		}
	}
	if err := s.db.DeleteCommunityRoom(roomID); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// GetRooms returns all joined rooms enriched with live counts and role flags.
func (s *CommunityService) GetRooms() ([]RoomSummaryDTO, error) {
	recs, err := s.db.GetCommunityRooms()
	if err != nil {
		return []RoomSummaryDTO{}, err
	}
	out := make([]RoomSummaryDTO, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.roomRecordToDTO(r))
	}
	return out, nil
}

func (s *CommunityService) roomRecordToDTO(r database.CommunityRoomRecord) RoomSummaryDTO {
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(r.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	online, isLarge := s.mesh.RoomOnlineCount(r.RendezvousID)
	if m.Tags == nil {
		m.Tags = []string{}
	}
	if m.Moderators == nil {
		m.Moderators = []string{}
	}
	if m.BannedPeers == nil {
		m.BannedPeers = []string{}
	}
	notifyMode := r.NotifyMode
	if notifyMode == "" {
		notifyMode = "default"
	}
	return RoomSummaryDTO{
		RoomID:          r.RoomID,
		RendezvousID:    r.RendezvousID,
		SignalURL:       r.SignalURL,
		Title:           m.Title,
		Description:     m.Description,
		Tags:            m.Tags,
		IsPublic:        r.IsPublic,
		KeyEpoch:        r.KeyEpoch,
		OwnerPeerID:     ownerID,
		Moderators:      m.Moderators,
		BannedPeers:     m.BannedPeers,
		OnlineCount:     online,
		UnreadCount:     r.UnreadCount,
		IsOwner:         ownerID == s.id.PeerID,
		IsModerator:     m.IsModerator(s.id.PeerID),
		IsMeshLarge:     isLarge,
		NotifyMode:      notifyMode,
		UpdatedAt:       r.UpdatedAt,
		PendingTransfer: s.buildPendingTransferDTO(&m, time.Now().Unix()),
	}
}

// SetRoomNotifyMode updates the per-room notification preference ("default" | "all" | "mentions" | "muted").
func (s *CommunityService) SetRoomNotifyMode(roomID, mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "default", "all", "mentions", "muted":
	default:
		return errors.New("некорректный режим уведомлений комнаты")
	}
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	if err := s.db.UpdateCommunityRoomNotifyMode(roomID, mode); err != nil {
		return err
	}
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// ReconnectPeer triggers a fresh WebRTC offer/ICE negotiation with peerID.
func (s *CommunityService) ReconnectPeer(peerID string) error {
	if s.mesh == nil {
		return errors.New("сеть сообщества не запущена")
	}
	return s.mesh.ReconnectPeer(peerID)
}

// ReconnectRelayedRoomPeers restarts direct P2P connections for peers currently routed via TURN relay in roomID.
func (s *CommunityService) ReconnectRelayedRoomPeers(roomID string) (int, error) {
	if s.mesh == nil {
		return 0, errors.New("сеть сообщества не запущена")
	}
	rid := ""
	if roomID != "" {
		rec, err := s.db.GetCommunityRoom(roomID)
		if err != nil || rec == nil {
			return 0, errors.New("комната не найдена")
		}
		rid = rec.RendezvousID
	}
	return s.mesh.ReconnectRelayedPeers(rid), nil
}

// DiagnoseNetwork reports VPN adapter detection and direct vs TURN-relayed peer counts.
func (s *CommunityService) DiagnoseNetwork() NetworkDiagnosticsDTO {
	adapters := DetectVPNAdapters()
	if adapters == nil {
		adapters = []string{}
	}
	direct := 0
	relayed := 0
	if s.mesh != nil {
		s.mesh.RefreshConnectionTypes()
		direct = len(s.mesh.DirectConnectedPeers())
		total := s.mesh.ConnectedPeersCount()
		if total > direct {
			relayed = total - direct
		}
	}
	hint := ""
	switch {
	case len(adapters) > 0 && relayed > 0:
		hint = "Обнаружен VPN/TUN-адаптер (" + strings.Join(adapters, ", ") + ") и TURN-релей. Попробуйте отключить VPN или включить UPnP на роутере."
	case len(adapters) > 0:
		hint = "Обнаружен активный VPN/TUN-адаптер: " + strings.Join(adapters, ", ") + ". Он может мешать прямому P2P-соединению."
	case relayed > 0:
		hint = "Часть пиров подключена через TURN-релей (Symmetric NAT). Включите UPnP на роутере или нажмите «Переподключить P2P»."
	}
	return NetworkDiagnosticsDTO{
		HasVPNAdapter: len(adapters) > 0,
		VPNAdapters:   adapters,
		RelayedPeers:  relayed,
		DirectPeers:   direct,
		Hint:          hint,
	}
}

// SetPeerBlocked sets the local DM/chat block state for a peer.
func (s *CommunityService) SetPeerBlocked(peerID string, blocked bool) error {
	if peerID == "" || peerID == s.id.PeerID {
		return errors.New("некорректный peerId")
	}
	if err := s.db.SetCommunityPeerBlocked(peerID, blocked); err != nil {
		return err
	}
	s.emitPeersUpdate()
	return nil
}

// GetBlockedPeers returns locally blocked peers.
func (s *CommunityService) GetBlockedPeers() ([]BannedPeerDTO, error) {
	peers, err := s.db.GetBlockedCommunityPeers()
	if err != nil {
		return []BannedPeerDTO{}, err
	}
	out := make([]BannedPeerDTO, 0, len(peers))
	for _, p := range peers {
		out = append(out, BannedPeerDTO{
			PeerID:     p.PeerID,
			Nickname:   p.Nickname,
			AvatarHash: p.AvatarHash,
		})
	}
	return out, nil
}

// DeleteDMConversation deletes local DM history with peerID and stops seeding DM-scoped files.
func (s *CommunityService) DeleteDMConversation(peerID string) error {
	if peerID == "" {
		return errors.New("некорректный peerId")
	}
	if err := s.db.DeleteCommunityDMConversation(peerID); err != nil {
		return err
	}
	if s.emit != nil {
		s.emit(appevents.CommunityDMDeleted, peerID)
	}
	s.emitPeersUpdate()
	return nil
}

// GetRoomMembers returns online and cached room members with roles and connection types.
func (s *CommunityService) GetRoomMembers(roomID string) ([]RoomMemberDTO, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return []RoomMemberDTO{}, errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()

	roleOf := func(pid string) string {
		if pid == ownerID {
			return "owner"
		}
		if slices.Contains(m.Moderators, pid) {
			return "moderator"
		}
		return "member"
	}

	out := []RoomMemberDTO{{
		PeerID:     s.id.PeerID,
		Nickname:   s.currentNickname(),
		AvatarHash: s.avatarHash,
		Role:       roleOf(s.id.PeerID),
		Online:     true,
		ConnType:   "self",
		IsSelf:     true,
	}}
	for _, pid := range s.mesh.ConnectedRoomPeers(rec.RendezvousID) {
		nick := pid[:6]
		av := ""
		if p, _ := s.db.GetCommunityPeer(pid); p != nil {
			if p.Nickname != "" {
				nick = p.Nickname
			}
			av = p.AvatarHash
		}
		out = append(out, RoomMemberDTO{
			PeerID:     pid,
			Nickname:   nick,
			AvatarHash: av,
			Role:       roleOf(pid),
			Online:     true,
			ConnType:   s.mesh.PeerConnType(pid),
		})
	}
	return out, nil
}

// GetRoomShares returns all shares in a room enriched with live seeder counts.
func (s *CommunityService) GetRoomShares(roomID string) ([]ShareDTO, error) {
	recs, err := s.db.GetRoomShares(roomID)
	if err != nil {
		return []ShareDTO{}, err
	}
	out := make([]ShareDTO, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.shareRecordToDTO(r))
	}
	return out, nil
}

// SetRoomModerator promotes or demotes a moderator (owner only).
func (s *CommunityService) SetRoomModerator(roomID, targetPeerID string, isMod bool) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("назначать модераторов может только владелец комнаты")
	}
	mods := make([]string, 0, len(m.Moderators)+1)
	for _, existing := range m.Moderators {
		if existing != targetPeerID {
			mods = append(mods, existing)
		}
	}
	if isMod {
		mods = append(mods, targetPeerID)
	}
	m.Moderators = mods
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)
	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	_ = s.db.UpsertCommunityRoom(*rec)
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

func (s *CommunityService) sendPairwiseKeyRotation(roomID string, rec *database.CommunityRoomRecord, m *crypto.RoomManifest, newKey []byte) {
	rotPayload, _ := json.Marshal(DMPayload{
		Type:     "key_rotation",
		RoomID:   roomID,
		NewEpoch: m.KeyEpoch,
		NewKey:   base64.StdEncoding.EncodeToString(newKey),
		Manifest: m,
	})
	for _, pid := range s.mesh.ConnectedRoomPeers(rec.RendezvousID) {
		if m.IsBanned(pid) {
			continue
		}
		peer, _ := s.db.GetCommunityPeer(pid)
		if peer == nil || len(peer.BoxPubKey) != 32 {
			continue
		}
		var boxPub [32]byte
		copy(boxPub[:], peer.BoxPubKey)
		if env, err := crypto.EncryptPairwise(s.id, pid, boxPub, uuid.NewString(), time.Now().Unix(), rotPayload); err == nil {
			wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: env})
			_ = s.mesh.SendChat(pid, wire)
		}
	}
}

// GetBannedPeers returns the room's banned peers enriched with cached nicknames and avatars.
func (s *CommunityService) GetBannedPeers(roomID string) ([]BannedPeerDTO, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return []BannedPeerDTO{}, errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	out := make([]BannedPeerDTO, 0, len(m.BannedPeers))
	for _, pid := range m.BannedPeers {
		entry := BannedPeerDTO{PeerID: pid}
		if peer, _ := s.db.GetCommunityPeer(pid); peer != nil {
			entry.Nickname = peer.Nickname
			entry.AvatarHash = peer.AvatarHash
		}
		out = append(out, entry)
	}
	return out, nil
}

// UnbanRoomPeer removes targetPeerID from the room's banned list (owner or moderator).
func (s *CommunityService) UnbanRoomPeer(roomID, targetPeerID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if !m.IsModerator(s.id.PeerID) {
		return errors.New("недостаточно прав для разбана участника")
	}
	nextBanned := make([]string, 0, len(m.BannedPeers))
	found := false
	for _, pid := range m.BannedPeers {
		if pid == targetPeerID {
			found = true
			continue
		}
		nextBanned = append(nextBanned, pid)
	}
	if !found {
		return nil
	}
	m.BannedPeers = nextBanned
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// RotateRoomKey generates a new room encryption key epoch and distributes it pairwise (owner only).
func (s *CommunityService) RotateRoomKey(roomID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("обновлять ключ комнаты может только владелец")
	}
	newKey, err := crypto.GenerateRoomKey()
	if err != nil {
		return err
	}
	m.Version++
	m.KeyEpoch++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.RoomKey = newKey
	rec.KeyEpoch = m.KeyEpoch
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	s.sendPairwiseKeyRotation(roomID, rec, &m, newKey)
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// BanRoomPeer bans targetPeerID, rotates RoomKey to keyEpoch+1, distributes the new key pairwise, and disconnects the peer.
func (s *CommunityService) BanRoomPeer(roomID, targetPeerID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if !m.IsModerator(s.id.PeerID) {
		return errors.New("недостаточно прав для бана участника")
	}
	ownerID, _ := m.OwnerPeerID()
	if targetPeerID == ownerID || (s.id.PeerID != ownerID && m.IsModerator(targetPeerID)) {
		return errors.New("невозможно забанить владельца или другого модератора")
	}

	if !slices.Contains(m.BannedPeers, targetPeerID) {
		m.BannedPeers = append(m.BannedPeers, targetPeerID)
	}
	newKey, err := crypto.GenerateRoomKey()
	if err != nil {
		return err
	}
	m.Version++
	m.KeyEpoch++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.RoomKey = newKey
	rec.KeyEpoch = m.KeyEpoch
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}

	// Send pairwise encrypted key rotation to all remaining online non-banned peers.
	s.sendPairwiseKeyRotation(roomID, rec, &m, newKey)

	s.mesh.DisconnectPeer(targetPeerID)
	go s.purgePeerMetadata(targetPeerID)
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// UpdateRoomInfo updates room title, description, tags, and public listing flag (owner only).
func (s *CommunityService) UpdateRoomInfo(roomID, title, description string, tags []string, isPublic bool) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("редактировать комнату может только владелец")
	}
	prevIsPublic := m.IsPublic
	trimmedTitle := strings.TrimSpace(title)
	trimmedDesc := strings.TrimSpace(description)
	if trimmedTitle == "" {
		return errors.New("укажите название комнаты")
	}
	if len([]rune(trimmedTitle)) > 80 {
		return errors.New("название комнаты не должно превышать 80 символов")
	}
	if len([]rune(trimmedDesc)) > 400 {
		return errors.New("описание комнаты не должно превышать 400 символов")
	}
	m.Title = trimmedTitle
	m.Description = trimmedDesc
	m.Tags = cleanTags(tags)
	m.IsPublic = isPublic
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)
	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.IsPublic = isPublic
	rec.UpdatedAt = m.UpdatedAt

	rotatedToPublic := false
	if !prevIsPublic && isPublic && m.KeyEpoch == 1 {
		rec.RoomKey = crypto.DerivePublicRoomKey(roomID, m.OwnerPubKey, "")
		rotatedToPublic = true
	}

	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if rotatedToPublic {
		s.sendPairwiseKeyRotation(roomID, rec, &m, rec.RoomKey)
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if isPublic {
		s.publishManagedPublicRooms()
	} else {
		s.mu.RLock()
		sc := s.signal
		s.mu.RUnlock()
		if sc != nil {
			_ = sc.UnpublishPublicRoom(rec.RendezvousID)
		}
	}
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// ListPublicRooms queries the active signaling server's ephemeral public directory.
func (s *CommunityService) ListPublicRooms(ctx context.Context, query, tag string) ([]signalproto.PublicRoomCard, error) {
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc == nil {
		return nil, errors.New("нет подключения к сигнальному серверу")
	}
	return sc.ListPublicRooms(ctx, query, tag)
}

// Ensure unused fmt import stays clean.
var _ = fmt.Sprintf
