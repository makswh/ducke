package community

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"gamevault/pkg/appevents"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

type declinedOfferTracker struct {
	mu     sync.Mutex
	offers map[string]uint64
}

func newDeclinedOfferTracker() *declinedOfferTracker {
	return &declinedOfferTracker{offers: make(map[string]uint64)}
}

func (d *declinedOfferTracker) IsDeclined(roomID string, offerVersion uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.offers[roomID] == offerVersion
}

func (d *declinedOfferTracker) RecordDeclined(roomID string, offerVersion uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.offers == nil {
		d.offers = make(map[string]uint64)
	}
	d.offers[roomID] = offerVersion
}

func ownershipDeclineSignBytes(n *OwnershipDeclineNotice) []byte {
	return []byte(fmt.Sprintf("ducke-room-owner-decline-v1|%s|%d|%s", n.RoomID, n.OfferVersion, n.ToPeerID))
}

func (s *CommunityService) peerDisplayName(peerID string) string {
	if s.id != nil && peerID == s.id.PeerID {
		return s.currentNickname()
	}
	if p, _ := s.db.GetCommunityPeer(peerID); p != nil && p.Nickname != "" {
		return p.Nickname
	}
	if len(peerID) > 6 {
		return peerID[:6]
	}
	return peerID
}

func (s *CommunityService) declinedOfferTracker() *declinedOfferTracker {
	if s.declinedOffers == nil {
		s.declinedOffers = newDeclinedOfferTracker()
	}
	return s.declinedOffers
}

func (s *CommunityService) isOfferDeclinedLocally(roomID string, offerVersion uint64) bool {
	return s.declinedOfferTracker().IsDeclined(roomID, offerVersion)
}

func (s *CommunityService) markOfferDeclinedLocally(roomID string, offerVersion uint64) {
	s.declinedOfferTracker().RecordDeclined(roomID, offerVersion)
}

func (s *CommunityService) buildPendingTransferDTO(m *crypto.RoomManifest, now int64) *PendingTransferDTO {
	if m == nil || m.PendingTransfer == nil {
		return nil
	}
	o := m.PendingTransfer
	if now > o.ExpiresAt {
		return nil
	}
	if s.isOfferDeclinedLocally(m.RoomID, o.ManifestVersion) && o.ToPeerID == s.id.PeerID {
		return nil
	}
	fromID := ""
	if pub, err := base64.StdEncoding.DecodeString(o.FromOwnerPubKey); err == nil && len(pub) == ed25519.PublicKeySize {
		fromID = signalproto.DerivePeerID(ed25519.PublicKey(pub))
	}
	return &PendingTransferDTO{
		FromPeerID:   fromID,
		FromNickname: s.peerDisplayName(fromID),
		ToPeerID:     o.ToPeerID,
		ToNickname:   s.peerDisplayName(o.ToPeerID),
		CreatedAt:    o.CreatedAt,
		ExpiresAt:    o.ExpiresAt,
		IsForMe:      o.ToPeerID == s.id.PeerID,
		IsByMe:       fromID == s.id.PeerID,
	}
}

func (s *CommunityService) getRoomOwnershipCandidates(rec *database.CommunityRoomRecord, m *crypto.RoomManifest) ([]RoomMemberDTO, int) {
	onlinePeers := s.mesh.ConnectedRoomPeers(rec.RendezvousID)
	onlineSet := make(map[string]struct{}, len(onlinePeers))
	peerSet := make(map[string]struct{}, len(onlinePeers)+len(m.Moderators))
	onlineOthers := 0
	for _, pid := range onlinePeers {
		if pid == "" || pid == s.id.PeerID || m.IsBanned(pid) {
			continue
		}
		onlineSet[pid] = struct{}{}
		peerSet[pid] = struct{}{}
		onlineOthers++
	}
	for _, pid := range m.Moderators {
		if pid == "" || pid == s.id.PeerID || m.IsBanned(pid) {
			continue
		}
		peerSet[pid] = struct{}{}
	}
	if known, err := s.db.GetKnownRoomPeerIDs(rec.RoomID); err == nil {
		for _, pid := range known {
			if pid == "" || pid == s.id.PeerID || m.IsBanned(pid) {
				continue
			}
			peerSet[pid] = struct{}{}
		}
	}

	candidates := make([]RoomMemberDTO, 0, len(peerSet))
	for pid := range peerSet {
		_, isOnline := onlineSet[pid]
		peerRec, _ := s.db.GetCommunityPeer(pid)
		hasKey := peerRec != nil && len(peerRec.SignPubKey) == ed25519.PublicKeySize
		if !isOnline && !hasKey {
			continue
		}
		nick := pid
		if len(nick) > 6 {
			nick = pid[:6]
		}
		av := ""
		if peerRec != nil {
			if peerRec.Nickname != "" {
				nick = peerRec.Nickname
			}
			av = peerRec.AvatarHash
		}
		role := "member"
		if slices.Contains(m.Moderators, pid) {
			role = "moderator"
		}
		connType := "offline"
		if isOnline {
			connType = s.mesh.PeerConnType(pid)
		}
		candidates = append(candidates, RoomMemberDTO{
			PeerID:     pid,
			Nickname:   nick,
			AvatarHash: av,
			Role:       role,
			Online:     isOnline,
			ConnType:   connType,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		modI := candidates[i].Role == "moderator"
		modJ := candidates[j].Role == "moderator"
		if modI != modJ {
			return modI
		}
		if candidates[i].Online != candidates[j].Online {
			return candidates[i].Online
		}
		return strings.ToLower(candidates[i].Nickname) < strings.ToLower(candidates[j].Nickname)
	})
	return candidates, onlineOthers
}

// CheckRoomLeaveStatus reports whether the caller may leave, delete, or must transfer ownership first.
func (s *CommunityService) CheckRoomLeaveStatus(roomID string) (*RoomLeaveCheckDTO, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return nil, errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	isOwner := ownerID == s.id.PeerID
	candidates, onlineOthers := s.getRoomOwnershipCandidates(rec, &m)
	otherCount := len(candidates)
	if onlineOthers > otherCount {
		otherCount = onlineOthers
	}
	dto := &RoomLeaveCheckDTO{
		RoomID:            rec.RoomID,
		RoomTitle:         m.Title,
		IsOwner:           isOwner,
		OtherMembersCount: otherCount,
		OnlineOtherPeers:  onlineOthers,
		PendingTransfer:   s.buildPendingTransferDTO(&m, time.Now().Unix()),
		Candidates:        candidates,
	}
	if !isOwner {
		dto.CanLeave = true
		dto.CanDelete = false
		return dto, nil
	}
	if otherCount > 0 {
		dto.CanLeave = false
		dto.CanDelete = false
		dto.Reason = "В комнате есть другие участники — сначала передайте права владельца"
		return dto, nil
	}
	dto.CanLeave = false
	dto.CanDelete = true
	return dto, nil
}

func (s *CommunityService) postSystemRoomMessage(roomID, body string) {
	if roomID == "" || body == "" {
		return
	}
	_, _ = s.SendRoomMessage(roomID, "system", body, "", "")
}

// OfferRoomOwnership sends a signed two-step ownership transfer offer to targetPeerID (owner only).
func (s *CommunityService) OfferRoomOwnership(roomID, targetPeerID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("передать права владельца может только текущий владелец комнаты")
	}
	if targetPeerID == "" || targetPeerID == s.id.PeerID {
		return errors.New("выберите другого участника комнаты")
	}
	if m.IsBanned(targetPeerID) {
		return errors.New("невозможно передать права забаненному участнику")
	}
	targetPeer, err := s.db.GetCommunityPeer(targetPeerID)
	if err != nil || targetPeer == nil || len(targetPeer.SignPubKey) != ed25519.PublicKeySize {
		return errors.New("публичный ключ выбранного участника ещё не получен — дождитесь его подключения")
	}

	now := time.Now().Unix()
	nextVersion := m.Version + 1
	targetPubB64 := base64.StdEncoding.EncodeToString(targetPeer.SignPubKey)
	offer, err := crypto.SignOwnershipOffer(s.id, roomID, targetPeerID, targetPubB64, nextVersion, now, crypto.OwnershipTransferTTLSeconds)
	if err != nil {
		return err
	}
	m.InitialOwnerPubKey = m.EffectiveInitialOwnerPubKey()
	m.PendingTransfer = offer
	m.Version = nextVersion
	m.UpdatedAt = now
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	go s.postSystemRoomMessage(roomID, fmt.Sprintf("Владелец предложил передать права владельца участнику %s", s.peerDisplayName(targetPeerID)))
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// CancelRoomOwnershipOffer revokes a pending ownership transfer offer (owner only).
func (s *CommunityService) CancelRoomOwnershipOffer(roomID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("отозвать предложение может только текущий владелец комнаты")
	}
	if m.PendingTransfer == nil {
		return errors.New("нет активного предложения о передаче прав")
	}
	m.PendingTransfer = nil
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
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// AcceptRoomOwnership countersigns a pending transfer offer and makes the caller the new room owner.
func (s *CommunityService) AcceptRoomOwnership(roomID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if m.PendingTransfer == nil {
		return errors.New("нет активного предложения о передаче прав")
	}
	now := time.Now().Unix()
	if m.PendingTransfer.ToPeerID != s.id.PeerID {
		return errors.New("это предложение адресовано другому участнику")
	}
	if now > m.PendingTransfer.ExpiresAt {
		return errors.New("срок действия предложения о передаче прав истёк")
	}
	if err := crypto.VerifyOwnershipOffer(m.PendingTransfer, m.RoomID, m.OwnerPubKey); err != nil {
		return fmt.Errorf("недействительное предложение передачи прав: %w", err)
	}
	transferRec, err := crypto.SignOwnershipAccept(s.id, m.PendingTransfer, now)
	if err != nil {
		return err
	}

	oldOwnerID, _ := m.OwnerPeerID()
	m.InitialOwnerPubKey = m.EffectiveInitialOwnerPubKey()
	m.OwnerHistory = append(m.OwnerHistory, *transferRec)
	m.OwnerPubKey = base64.StdEncoding.EncodeToString(s.id.SignPub)

	// Retain previous owner as moderator so they can safely leave after transfer.
	mods := make([]string, 0, len(m.Moderators)+1)
	if oldOwnerID != "" && oldOwnerID != s.id.PeerID {
		mods = append(mods, oldOwnerID)
	}
	for _, existing := range m.Moderators {
		if existing != s.id.PeerID && existing != oldOwnerID {
			mods = append(mods, existing)
		}
	}
	m.Moderators = mods
	m.PendingTransfer = nil
	m.Version++
	m.UpdatedAt = now
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	go s.postSystemRoomMessage(roomID, fmt.Sprintf("%s принял(а) права владельца комнаты", s.currentNickname()))
	if m.IsPublic {
		go s.publishManagedPublicRooms()
	}
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

// DeclineRoomOwnership rejects a pending ownership transfer offer and notifies the room owner.
func (s *CommunityService) DeclineRoomOwnership(roomID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if m.PendingTransfer == nil || m.PendingTransfer.ToPeerID != s.id.PeerID {
		return errors.New("нет активного предложения о передаче прав для вас")
	}
	notice := &OwnershipDeclineNotice{
		RoomID:       roomID,
		OfferVersion: m.PendingTransfer.ManifestVersion,
		ToPeerID:     s.id.PeerID,
		ToPubKey:     base64.StdEncoding.EncodeToString(s.id.SignPub),
	}
	notice.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, ownershipDeclineSignBytes(notice)))
	s.markOfferDeclinedLocally(roomID, notice.OfferVersion)
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{
		Type:             "ownership_decline",
		RoomID:           roomID,
		OwnershipDecline: notice,
	}, "")
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, roomID)
	}
	return nil
}

func (s *CommunityService) handleOwnershipDecline(fromPeerID string, msg CtrlMessage) {
	n := msg.OwnershipDecline
	if n == nil || n.RoomID == "" {
		return
	}
	rec, err := s.db.GetCommunityRoom(n.RoomID)
	if err != nil || rec == nil {
		return
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID || m.PendingTransfer == nil {
		return
	}
	if m.PendingTransfer.ToPeerID != n.ToPeerID || m.PendingTransfer.ManifestVersion != n.OfferVersion {
		return
	}
	toPub, err := base64.StdEncoding.DecodeString(n.ToPubKey)
	if err != nil || len(toPub) != ed25519.PublicKeySize || n.ToPubKey != m.PendingTransfer.ToOwnerPubKey {
		return
	}
	sig, err := base64.StdEncoding.DecodeString(n.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return
	}
	if !ed25519.Verify(ed25519.PublicKey(toPub), ownershipDeclineSignBytes(n), sig) {
		return
	}
	m.PendingTransfer = nil
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: n.RoomID, Manifest: &m}, "")
	go s.postSystemRoomMessage(n.RoomID, fmt.Sprintf("%s отклонил(а) передачу прав владельца", s.peerDisplayName(n.ToPeerID)))
	if s.emit != nil {
		s.emit(appevents.CommunityRoomUpdated, n.RoomID)
	}
}

// DeleteEmptyRoom permanently deletes an empty room (owner only, exact title confirmation required).
func (s *CommunityService) DeleteEmptyRoom(roomID, confirmTitle string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("удалить комнату может только владелец")
	}
	status, err := s.CheckRoomLeaveStatus(roomID)
	if err != nil {
		return err
	}
	if !status.CanDelete {
		return errors.New("нельзя удалить комнату, пока в ней есть другие участники — сначала передайте права владельца")
	}
	if strings.TrimSpace(confirmTitle) != strings.TrimSpace(m.Title) {
		return errors.New("введённое название не совпадает с названием комнаты")
	}
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.LeaveRoom(rec.RendezvousID)
		if rec.IsPublic {
			_ = sc.UnpublishPublicRoom(rec.RendezvousID)
		}
	}
	if s.mesh != nil {
		s.mesh.LeaveRoom(rec.RendezvousID)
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
