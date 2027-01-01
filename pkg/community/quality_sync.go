package community

import (
	"encoding/json"
	"fmt"
	"gamevault/pkg/appevents"
	"slices"
	"sort"
	"time"

	"gamevault/pkg/community/crypto"
	"github.com/google/uuid"
)

const (
	qualityMax                  = 8 << 20
	qualityChunk                = 12000
	qualityCtrlBufferLimit      = 512 * 1024
	qualityCtrlBackoffRetries   = 200
	qualityCtrlBackoffStep      = 10 * time.Millisecond
	qualityFragmentTTL          = time.Minute
	qualityMaxInflightFragments = 8
	qualityVoteNotifyDelay      = 15 * time.Second
	qualityShareRefreshDelay    = 500 * time.Millisecond
)

var qualityKindOrder = map[string]int{
	qKindPolicy:  0,
	qKindReview:  1,
	qKindVote:    2,
	qKindReply:   3,
	qKindHide:    4,
	qKindExclude: 5,
	qKindRestore: 6,
	qKindReport:  7,
	qKindAppeal:  8,
	qKindAck:     9,
	qKindTaking:  10,
	qKindResult:  11,
	qKindAudit:   12,
}

type qualityFragment struct {
	raw         []byte
	next, total int
	start       time.Time
}

type qualityPacket struct {
	Hello   bool             `json:",omitempty"`
	Event   *qualityEvent    `json:",omitempty"`
	Receipt *deliveryReceipt `json:",omitempty"`
}

func (s *CommunityService) qSend(peer, room string, p qualityPacket) {
	if s.mesh == nil {
		return
	}
	data, err := json.Marshal(p)
	if err != nil || len(data) > qualityMax {
		return
	}
	id := uuid.NewString()
	totalChunks := (len(data) + qualityChunk - 1) / qualityChunk
	for off := 0; off < len(data); off += qualityChunk {
		for n := 0; s.mesh.CtrlBufferedAmount(peer) > qualityCtrlBufferLimit; n++ {
			if n >= qualityCtrlBackoffRetries || (s.ctx != nil && s.ctx.Err() != nil) {
				return
			}
			time.Sleep(qualityCtrlBackoffStep)
		}
		err := s.mesh.SendCtrl(peer, CtrlMessage{
			Type:        ctrlTypeQualityV1,
			RoomID:      room,
			MetaReqID:   id,
			ChunkIndex:  off / qualityChunk,
			TotalChunks: totalChunks,
			ShareJSON:   data[off:min(off+qualityChunk, len(data))],
		})
		if err != nil {
			return
		}
	}
}

func (s *CommunityService) pruneQualityFragmentsLocked(now time.Time) {
	for k, f := range s.qFragments {
		if now.Sub(f.start) > qualityFragmentTTL {
			delete(s.qFragments, k)
		}
	}
}

func (s *CommunityService) qRead(peer string, msg CtrlMessage) []byte {
	if len(msg.ShareJSON) > qualityChunk || len(msg.MetaReqID) > qualityMaxIDLen || msg.TotalChunks < 1 || msg.TotalChunks > 1+qualityMax/qualityChunk {
		return nil
	}
	if msg.TotalChunks == 1 {
		return msg.ShareJSON
	}
	s.qSync.Lock()
	defer s.qSync.Unlock()
	if s.qFragments == nil {
		s.qFragments = make(map[string]*qualityFragment)
	}
	key := qKey(peer, msg.RoomID, msg.MetaReqID)
	s.pruneQualityFragmentsLocked(time.Now())
	if msg.ChunkIndex == 0 && len(s.qFragments) < qualityMaxInflightFragments {
		s.qFragments[key] = &qualityFragment{start: time.Now(), total: msg.TotalChunks}
	}
	f := s.qFragments[key]
	if f == nil || f.total != msg.TotalChunks || msg.ChunkIndex != f.next || len(f.raw)+len(msg.ShareJSON) > qualityMax {
		delete(s.qFragments, key)
		return nil
	}
	f.raw = append(f.raw, msg.ShareJSON...)
	f.next++
	if f.next != f.total {
		return nil
	}
	delete(s.qFragments, key)
	return f.raw
}

// Share announcements and the initial catch-up may cross. Retry once per
// batch when newly discovered publications become available locally.
func (s *CommunityService) qRefreshAfterShare(peer, room string) {
	k := qKey(peer, room)
	s.qSync.Lock()
	defer s.qSync.Unlock()
	if s.qRefresh == nil {
		s.qRefresh = map[string]bool{}
	}
	if s.qRefresh[k] {
		return
	}
	s.qRefresh[k] = true
	time.AfterFunc(qualityShareRefreshDelay, func() {
		s.qSync.Lock()
		delete(s.qRefresh, k)
		s.qSync.Unlock()
		if s.ctx != nil && s.ctx.Err() == nil {
			s.qualityHello(peer, room)
		}
	})
}

func (s *CommunityService) qualityHello(peer, room string) {
	s.qSend(peer, room, qualityPacket{Hello: true})
}

func qRecipient(e qualityEvent, peer string, m *crypto.RoomManifest) bool {
	if m.IsBanned(peer) {
		return false
	}
	if peer == e.Actor {
		return true
	}
	if !e.private() {
		return true
	}
	if peer == e.Subject && (e.Kind == qKindAudit || e.Kind == qKindAck || e.Kind == qKindResult || e.Kind == qKindTaking) {
		return true
	}
	if e.Kind == qKindReport && e.Subject == peer {
		return false
	}
	if e.Kind == qKindAudit {
		return m.IsModerator(peer) || e.Version != nil && peer == e.Version.OwnerPeerID
	}
	return m.IsModerator(peer) && e.Version != nil && e.Version.OwnerPeerID != peer && peer != e.First
}

func (s *CommunityService) qCatchup(peer, room string) {
	rec, m, err := s.qRoom(room)
	if err != nil || !s.mesh.IsPeerInRendezvous(peer, rec.RendezvousID) {
		return
	}
	events := s.qEvents(room)
	list := make([]qualityEvent, 0, len(events))
	for _, e := range events {
		if qRecipient(e, peer, m) {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return qualityKindOrder[list[i].Kind] < qualityKindOrder[list[j].Kind]
	})
	for _, e := range list {
		if e.private() {
			_, cur, err := s.qRoom(room)
			if err != nil || !qRecipient(e, peer, cur) {
				continue
			}
		}
		if !s.mesh.IsPeerInRendezvous(peer, rec.RendezvousID) {
			return
		}
		s.qSend(peer, room, qualityPacket{Event: &e})
	}
	rows, _ := s.db.QualityRows(s.id.PeerID, room, qStoreSent)
	for _, row := range rows {
		var r deliveryReceipt
		if json.Unmarshal([]byte(row.Payload), &r) == nil && r.To == peer {
			s.qSend(peer, room, qualityPacket{Receipt: &r})
		}
	}
}

func (s *CommunityService) handleQualityEvent(room string, m *crypto.RoomManifest, e qualityEvent) {
	if e.Room != room || !qRecipient(e, s.id.PeerID, m) {
		return
	}
	prev := s.db.QualityItem(s.id.PeerID, room, e.Kind, e.key())
	if prev == qJSON(e) {
		return
	}
	var owner string
	if e.Kind != qKindPolicy {
		rec, _ := s.db.GetCommunityShare(e.Share)
		if rec == nil || rec.RoomID != room {
			return
		}
		owner = rec.OwnerPeerID
	}
	if !e.allowed(m, owner, s.qEvents(room)) {
		return
	}
	changed, err := s.db.SaveQuality(s.id.PeerID, e.row())
	if err != nil || !changed {
		return
	}
	s.qChanged(e, false)
	if e.Kind == qKindReport || e.Kind == qKindAppeal {
		_, _ = s.qCreate(qualityEvent{Kind: qKindAck, Room: room, Share: e.Share, Hash: e.Hash, Target: e.key()})
	}
}

func (s *CommunityService) qualityReceive(peer string, msg CtrlMessage) {
	room := msg.RoomID
	rec, m, err := s.qRoom(room)
	if err != nil || m.IsBanned(peer) || !s.mesh.IsPeerInRendezvous(peer, rec.RendezvousID) {
		return
	}
	raw := s.qRead(peer, msg)
	if raw == nil {
		return
	}
	var p qualityPacket
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if p.Hello {
		go s.qCatchup(peer, room)
		return
	}
	if p.Receipt != nil {
		s.acceptReceipt(peer, room, *p.Receipt)
		return
	}
	if p.Event == nil {
		return
	}
	s.handleQualityEvent(room, m, *p.Event)
}

func (s *CommunityService) qChanged(e qualityEvent, local bool) {
	if s.emit != nil {
		s.emit(eventQualityUpdated, e.Room)
	}
	if local && s.mesh != nil {
		r, m, err := s.qRoom(e.Room)
		if err != nil {
			return
		}
		for _, pid := range s.mesh.ConnectedRoomPeers(r.RendezvousID) {
			if qRecipient(e, pid, m) {
				s.qSend(pid, e.Room, qualityPacket{Event: &e})
			}
		}
	}
	if !local && s.emit != nil {
		s.qNotify(e)
	}
}

func (s *CommunityService) scheduleVoteNotification(me, shareTitle string, e qualityEvent) {
	key := qKey(me, e.Room, e.Share, e.Hash)
	s.qSync.Lock()
	if s.qCounts == nil {
		s.qCounts = make(map[string]int)
	}
	s.qCounts[key]++
	n := s.qCounts[key]
	s.qSync.Unlock()
	if n != 1 {
		return
	}
	time.AfterFunc(qualityVoteNotifyDelay, func() {
		s.qSync.Lock()
		count := s.qCounts[key]
		delete(s.qCounts, key)
		s.qSync.Unlock()
		if s.ctx != nil && s.ctx.Err() == nil && s.id.PeerID == me {
			s.emit(appevents.CommunityNotify, CommunityNotifyEvent{
				Kind:    "room",
				RoomID:  e.Room,
				Sender:  "Оценки",
				Body:    fmt.Sprintf("%s · новых оценок: %d", shareTitle, count),
				MsgID:   e.ID,
				MsgKind: "text",
			})
		}
	})
}

func (s *CommunityService) qNotify(e qualityEvent) {
	me := s.id.PeerID
	rec, _ := s.db.GetCommunityShare(e.Share)
	if rec == nil {
		return
	}
	var muted []string
	_ = json.Unmarshal([]byte(s.db.QualityItem(me, e.Room, qStorePrefs, qPrefsMuteKey)), &muted)
	if slices.Contains(muted, e.Kind) {
		return
	}
	body, name := e.Text, e.Name
	switch e.Kind {
	case qKindVote:
		if rec.OwnerPeerID != me {
			return
		}
		s.scheduleVoteNotification(me, rec.Title, e)
		return
	case qKindReview:
		if rec.OwnerPeerID != me {
			return
		}
	case qKindReply:
		if s.qEvents(e.Room)[e.Target].Actor != me && e.Mention != me {
			return
		}
	case qKindReport, qKindAppeal, qKindResult, qKindAudit, qKindTaking:
		name = "Ducke"
		body = "Обновление обращения в комнате"
	default:
		return
	}
	s.emit(appevents.CommunityNotify, CommunityNotifyEvent{
		Kind:      "room",
		RoomID:    e.Room,
		Sender:    name,
		Body:      body,
		MsgID:     e.ID,
		MsgKind:   "text",
		Mentioned: e.Mention == me,
	})
}
