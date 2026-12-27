package community

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
	"github.com/google/uuid"
)

type qualityPolicy struct {
	Formed, Trusted int
	Minimum         float64
	Extra           []string
}

var standardTraits = []string{"Всё работает", "Не запускается", "Простая установка", "Ошибки установки", "Соответствует описанию", "Не соответствует описанию", "Все файлы на месте", "Отсутствуют файлы", "Понятная инструкция", "Непонятная инструкция"}

type qualityEvent struct {
	Kind, Room, Share, Hash, Actor, Name, ID, Target, Text, Mention, Action, Subject, First string
	Time, Rev                                                                               int64
	Stars                                                                                   int
	Traits                                                                                  []string
	Policy                                                                                  *qualityPolicy          `json:",omitempty"`
	Proof                                                                                   []deliveryReceipt       `json:",omitempty"`
	History                                                                                 []*SharedFolderManifest `json:",omitempty"`
	Version                                                                                 *SharedFolderManifest   `json:",omitempty"`
	Pub, Sig                                                                                []byte
}

func (e qualityEvent) bytes() []byte { e.Sig = nil; return []byte("ducke/quality/1\n" + qJSON(e)) }
func (e qualityEvent) key() string {
	switch e.Kind {
	case "vote", "review":
		return qKey(e.Kind, e.Share, e.Hash, e.Actor)
	case "policy":
		return "policy"
	case "appeal":
		return qKey("appeal", e.Target, e.Actor)
	case "result", "ack", "taking":
		return qKey(e.Kind, e.Target)
	}
	return qKey(e.Kind, e.Actor, e.ID)
}
func (e qualityEvent) private() bool {
	return slices.Contains([]string{"report", "appeal", "result", "ack", "taking", "audit"}, e.Kind)
}
func (e qualityEvent) row() database.QualityRow {
	return database.QualityRow{Room: e.Room, Kind: e.Kind, Key: e.key(), Revision: e.Rev, Payload: qJSON(e)}
}
func (e *qualityEvent) sign(id *crypto.Identity) {
	e.Actor = id.PeerID
	e.Pub = id.SignPub
	e.Sig = ed25519.Sign(id.SignPriv, e.bytes())
}
func (e qualityEvent) signed() bool {
	return len(e.Pub) == 32 && e.Actor == signalproto.DerivePeerID(e.Pub) && ed25519.Verify(e.Pub, e.bytes(), e.Sig)
}
func (s *CommunityService) qRoom(room string) (*database.CommunityRoomRecord, *crypto.RoomManifest, error) {
	r, err := s.db.GetCommunityRoom(room)
	var m crypto.RoomManifest
	if err != nil || r == nil || json.Unmarshal([]byte(r.ManifestJSON), &m) != nil || m.RoomID != room || m.IsBanned(s.id.PeerID) {
		return nil, nil, errors.New("нет доступа к комнате")
	}
	return r, &m, nil
}
func (s *CommunityService) qEvents(room string) map[string]qualityEvent {
	rows, _ := s.db.QualityRows(s.id.PeerID, room, "")
	out := make(map[string]qualityEvent, len(rows))
	for _, r := range rows {
		var e qualityEvent
		if json.Unmarshal([]byte(r.Payload), &e) == nil && e.Room == room && e.Kind == r.Kind {
			out[r.Key] = e
		}
	}
	return out
}
func qShare(m *SharedFolderManifest, e qualityEvent, owner string) bool {
	return m != nil && m.ShareID == e.Share && m.RoomID == e.Room && m.OwnerPeerID == owner && m.TotalBytes > 0 && m.TotalBytes <= 1<<50 && m.PieceSize > 0 && m.PieceSize <= 1<<24 && m.PieceCount > 0 && int64(m.PieceCount) == (m.TotalBytes-1)/m.PieceSize+1 && VerifyShareManifest(m, false) == nil
}
func qValidTraits(t []string) bool {
	seen := map[string]bool{}
	for _, v := range t {
		v = strings.TrimSpace(v)
		if v == "" || len([]rune(v)) > 60 || seen[v] {
			return false
		}
		seen[v] = true
	}
	return len(t) <= 50
}
func voteTraits(tags []string, events map[string]qualityEvent) bool {
	if !qValidTraits(tags) {
		return false
	}
	p := events["policy"].Policy
	for _, tag := range tags {
		n := slices.Index(standardTraits, tag)
		if n < 0 {
			if p == nil || !slices.Contains(p.Extra, tag) {
				return false
			}
		} else if slices.Contains(tags, standardTraits[n^1]) {
			return false
		}
	}
	return true
}
func (e qualityEvent) allowed(m *crypto.RoomManifest, owner string, events map[string]qualityEvent) bool {
	if e.Room != m.RoomID || m.IsBanned(e.Actor) || e.Rev < 1 || e.Rev > 1<<60 || len(e.Text) > 8000 || len(e.Name) > 256 || len(e.ID) > 64 || len(e.Target) > 1024 || len(e.Mention) > 128 || len(e.Action) > 64 || len(e.Subject) > 128 || len(e.First) > 128 || len(e.Hash) > 128 || e.ID == "" || !e.signed() {
		return false
	}
	if e.Kind != "vote" && (len(e.Proof) != 0 || len(e.History) != 0) {
		return false
	}
	if e.Kind == "policy" {
		own, _ := m.OwnerPeerID()
		p := e.Policy
		return e.Actor == own && p != nil && p.Formed > 0 && p.Trusted >= p.Formed && p.Trusted <= 1000000 && p.Minimum >= 1 && p.Minimum <= 5 && qValidTraits(p.Extra)
	}
	if owner == "" || !qShare(e.Version, e, owner) || e.Hash != e.Version.ManifestHash {
		return false
	}
	target, found := events[e.Target]
	same := found && target.Share == e.Share && target.Hash == e.Hash
	moderator := m.IsModerator(e.Actor) && owner != e.Actor
	text := strings.TrimSpace(e.Text) != ""
	switch e.Kind {
	case "vote":
		if e.Actor == owner || e.Stars < 1 || e.Stars > 5 || !voteTraits(e.Traits, events) || len(e.Proof) > 1024 || len(e.History) > 64 {
			return false
		}
		history := map[string]*SharedFolderManifest{}
		for _, old := range e.History {
			if !qShare(old, e, owner) || VerifyShareManifest(old, true) != nil {
				return false
			}
			history[old.ManifestHash] = old
		}
		if len(history) > 0 && VerifyShareManifest(e.Version, true) != nil {
			return false
		}
		return enough(proofCoverage(e.Version, e.Actor, e.Proof, history), e.Version.TotalBytes)
	case "review":
		return text
	case "reply":
		return text && same && target.Kind == "review"
	case "report":
		return text && (e.Target == "" && e.Subject == "" || same && e.Subject == target.Actor && slices.Contains([]string{"review", "reply", "vote"}, target.Kind))
	case "hide", "exclude":
		return moderator && same && target.Actor != e.Actor && ((e.Kind == "hide" && (target.Kind == "review" || target.Kind == "reply")) || (e.Kind == "exclude" && target.Kind == "vote")) && e.Text == ""
	case "restore":
		return moderator && same && target.Actor != e.Actor && (target.Kind == "hide" || target.Kind == "exclude") && e.Text == ""
	case "appeal":
		return same && text && (target.Kind == "hide" || target.Kind == "exclude") && events[target.Target].Actor == e.Actor && e.First == target.Actor
	case "audit":
		obj := events[target.Target]
		if target.Kind == "restore" {
			obj = events[obj.Target]
		}
		return same && moderator && text && target.Actor == e.Actor && target.Kind == e.Action && (target.Kind == "hide" || target.Kind == "exclude" || target.Kind == "restore") && obj.Actor == e.Subject
	case "ack", "taking", "result":
		return moderator && same && (target.Kind == "report" || target.Kind == "appeal") && target.Actor == e.Subject && target.First != e.Actor && target.Actor != e.Actor && (e.Kind != "result" || text)
	}
	return false
}
func (s *CommunityService) qCreate(e qualityEvent) (qualityEvent, error) {
	return s.qBatch(e)
}

// Commit a moderation decision, its public effect and restricted audit
// together. No peer can see a local action that failed to persist.
func (s *CommunityService) qBatch(batch ...qualityEvent) (qualityEvent, error) {
	s.qWrite.Lock()
	defer s.qWrite.Unlock()
	events := s.qEvents(batch[0].Room)
	rows := make([]database.QualityRow, 0, len(batch))
	for i, entry := range batch {
		if entry.Kind == "audit" && i > 0 {
			entry.Target = batch[i-1].key()
		}
		e, err := s.qPrepare(entry, events)
		if err != nil {
			return e, err
		}
		batch[i] = e
		events[e.key()] = e
		rows = append(rows, e.row())
	}
	if _, err := s.db.SaveQuality(s.id.PeerID, rows...); err != nil {
		return qualityEvent{}, err
	}
	for _, e := range batch {
		s.qChanged(e, true)
	}
	return batch[0], nil
}

func (s *CommunityService) qPrepare(e qualityEvent, events map[string]qualityEvent) (qualityEvent, error) {
	_, m, err := s.qRoom(e.Room)
	if err != nil {
		return e, err
	}
	e.ID = uuid.NewString()
	e.Name = s.currentNickname()
	e.Actor = s.id.PeerID
	e.Time = time.Now().Unix()
	e.Rev = 1
	if e.Share != "" && e.Hash == "" {
		if rec, _ := s.db.GetCommunityShare(e.Share); rec != nil {
			e.Hash = rec.ManifestHash
		}
	}
	if prev, ok := events[e.key()]; ok {
		if e.Kind != "vote" && e.Kind != "review" && e.Kind != "policy" {
			return e, errors.New("действие уже выполнено")
		}
		e.Rev = prev.Rev + 1
	}
	var owner string
	if e.Kind != "policy" {
		rec, _ := s.db.GetCommunityShare(e.Share)
		if rec == nil || rec.RoomID != e.Room {
			return e, errors.New("раздача не найдена")
		}
		owner = rec.OwnerPeerID
		var v SharedFolderManifest
		_ = json.Unmarshal([]byte(rec.ManifestJSON), &v)
		if e.Hash == "" {
			e.Hash = rec.ManifestHash
		}
		if e.Hash != v.ManifestHash {
			raw := s.db.QualityItem(s.id.PeerID, e.Room, "archive", qKey(e.Share, e.Hash))
			if json.Unmarshal([]byte(raw), &v) != nil {
				for _, prior := range events {
					if prior.Share == e.Share && prior.Hash == e.Hash && prior.Version != nil {
						v = *prior.Version
						break
					}
				}
			}
		}
		if v.ManifestHash != e.Hash {
			return e, errors.New("версия недоступна")
		}
		e.Version = v.CompactCopy()
		e.Version.Files = nil
		if e.Kind == "vote" {
			rights := s.qRights(&v)
			if !rights.OK {
				return e, fmt.Errorf("нужна полная загрузка и подтверждение 80%%, сейчас %.1f%%", rights.Percent)
			}
			e.Proof = rights.proof
			e.History = rights.history
			if len(e.History) > 0 {
				e.Version = rights.version
			}
		}
		if e.Kind == "report" {
			e.Subject = events[e.Target].Actor
		}
		if e.Kind == "appeal" {
			e.First = events[e.Target].Actor
		}
		if e.Kind == "result" || e.Kind == "ack" || e.Kind == "taking" {
			e.Subject = events[e.Target].Actor
		}
	}
	e.sign(s.id)
	if !e.allowed(m, owner, events) {
		return e, errors.New("действие недоступно или данные некорректны")
	}
	if len(qJSON(qualityPacket{Event: &e})) > qualityMax {
		return e, errors.New("запись превышает лимит синхронизации")
	}
	return e, nil
}

type qualityRights struct {
	OK, Complete bool
	Percent      float64
	proof        []deliveryReceipt
	history      []*SharedFolderManifest
	version      *SharedFolderManifest
}

func (s *CommunityService) qRights(m *SharedFolderManifest) qualityRights {
	var rights qualityRights
	if m == nil || m.TotalBytes <= 0 || s.id.PeerID == m.OwnerPeerID {
		return rights
	}
	raw := s.db.QualityItem(s.id.PeerID, m.RoomID, "verified", qKey(m.ShareID, m.ManifestHash))
	var current SharedFolderManifest
	if json.Unmarshal([]byte(raw), &current) != nil || current.ManifestHash != m.ManifestHash {
		return rights
	}
	rights.Complete = true
	rights.version = &current
	rows, _ := s.db.QualityRows(s.id.PeerID, m.RoomID, "receipt")
	old := map[string]*SharedFolderManifest{}
	var previous []deliveryReceipt
	for _, row := range rows {
		var r deliveryReceipt
		if json.Unmarshal([]byte(row.Payload), &r) != nil || r.Share != m.ShareID || r.To != s.id.PeerID {
			continue
		}
		if r.Hash == m.ManifestHash {
			rights.proof = append(rights.proof, r)
		} else {
			previous = append(previous, r)
		}
	}
	n := proofCoverage(&current, s.id.PeerID, rights.proof, nil)
	if !enough(n, current.TotalBytes) && len(previous) > 0 {
		for _, r := range previous {
			if r.Hash != m.ManifestHash && old[r.Hash] == nil {
				var prev SharedFolderManifest
				if json.Unmarshal([]byte(s.db.QualityItem(s.id.PeerID, m.RoomID, "verified", qKey(r.Share, r.Hash))), &prev) != nil || prev.UpdatedAt > current.UpdatedAt {
					continue
				}
				old[r.Hash] = &prev
				rights.history = append(rights.history, &prev)
			}
			rights.proof = append(rights.proof, r)
		}
		n = proofCoverage(&current, s.id.PeerID, rights.proof, old)
	}
	rights.OK = enough(n, current.TotalBytes)
	rights.Percent = 100 * float64(n) / float64(current.TotalBytes)
	return rights
}
