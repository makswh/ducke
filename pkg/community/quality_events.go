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

const (
	qKindVote    = "vote"
	qKindReview  = "review"
	qKindReply   = "reply"
	qKindReport  = "report"
	qKindAppeal  = "appeal"
	qKindHide    = "hide"
	qKindExclude = "exclude"
	qKindRestore = "restore"
	qKindAudit   = "audit"
	qKindAck     = "ack"
	qKindTaking  = "taking"
	qKindResult  = "result"
	qKindPolicy  = "policy"

	qStoreSent     = "sent"
	qStoreReceipt  = "receipt"
	qStoreVerified = "verified"
	qStoreArchive  = "archive"
	qStorePrefs    = "prefs"
	qPrefsMuteKey  = "mute"

	qCmdSwitch    = "switch"
	qActionAccept = "accept"
	qActionReject = "reject"

	ctrlTypeQualityV1   = "quality_v1"
	eventQualityUpdated = "community:quality:updated"

	authorStatusNone    = "Нет оценок"
	authorStatusLow     = "Мало оценок"
	authorStatusFormed  = "Сформированная репутация"
	authorStatusTrusted = "Проверенный автор"

	qualityMaxCommandBytes     = 32000
	qualityMaxRev              = 1 << 60
	qualityMaxTextLen          = 8000
	qualityMaxNameLen          = 256
	qualityMaxIDLen            = 64
	qualityMaxTargetLen        = 1024
	qualityMaxPeerLen          = 128
	qualityMaxActionLen        = 64
	qualityMaxTraits           = 50
	qualityMaxTraitRunes       = 60
	qualityMaxProofReceipts    = 1024
	qualityMaxHistoryManifests = 64
	qualityMaxTrustedThreshold = 1000000
	qualityMaxShareBytes       = 1 << 50
	qualityMaxPieceSize        = 1 << 24
)

type qualityPolicy struct {
	Formed, Trusted int
	Minimum         float64
	Extra           []string
}

var standardTraits = []string{
	"Всё работает",
	"Не запускается",
	"Простая установка",
	"Ошибки установки",
	"Соответствует описанию",
	"Не соответствует описанию",
	"Все файлы на месте",
	"Отсутствуют файлы",
	"Понятная инструкция",
	"Непонятная инструкция",
}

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

func (e qualityEvent) bytes() []byte {
	e.Sig = nil
	return []byte("ducke/quality/1\n" + qJSON(e))
}

func (e qualityEvent) key() string {
	switch e.Kind {
	case qKindVote, qKindReview:
		return qKey(e.Kind, e.Share, e.Hash, e.Actor)
	case qKindPolicy:
		return qKindPolicy
	case qKindAppeal:
		return qKey(qKindAppeal, e.Target, e.Actor)
	case qKindResult, qKindAck, qKindTaking:
		return qKey(e.Kind, e.Target)
	}
	return qKey(e.Kind, e.Actor, e.ID)
}

func (e qualityEvent) private() bool {
	switch e.Kind {
	case qKindReport, qKindAppeal, qKindResult, qKindAck, qKindTaking, qKindAudit:
		return true
	}
	return false
}

func (e qualityEvent) row() database.QualityRow {
	return database.QualityRow{
		Room:     e.Room,
		Kind:     e.Kind,
		Key:      e.key(),
		Revision: e.Rev,
		Payload:  qJSON(e),
	}
}

func (e *qualityEvent) sign(id *crypto.Identity) {
	e.Actor = id.PeerID
	e.Pub = id.SignPub
	e.Sig = ed25519.Sign(id.SignPriv, e.bytes())
}

func (e qualityEvent) signed() bool {
	return len(e.Pub) == 32 &&
		e.Actor == signalproto.DerivePeerID(e.Pub) &&
		ed25519.Verify(e.Pub, e.bytes(), e.Sig)
}

// resolveModerationSubjectEvent dereferences the underlying content event targeted
// by a report, appeal, restore, or audit record.
func resolveModerationSubjectEvent(e qualityEvent, events map[string]qualityEvent) qualityEvent {
	obj := events[e.Target]
	if e.Kind == qKindAppeal {
		return events[obj.Target]
	}
	if e.Kind == qKindAudit {
		obj = events[obj.Target]
		if events[e.Target].Kind == qKindRestore {
			obj = events[obj.Target]
		}
		return obj
	}
	return obj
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
	if m == nil || m.ShareID != e.Share || m.RoomID != e.Room || m.OwnerPeerID != owner {
		return false
	}
	if m.TotalBytes <= 0 || m.TotalBytes > qualityMaxShareBytes {
		return false
	}
	if m.PieceSize <= 0 || m.PieceSize > qualityMaxPieceSize || m.PieceCount <= 0 {
		return false
	}
	if int64(m.PieceCount) != (m.TotalBytes-1)/m.PieceSize+1 {
		return false
	}
	return VerifyShareManifest(m, false) == nil
}

func qValidTraits(t []string) bool {
	seen := make(map[string]bool, len(t))
	for _, v := range t {
		v = strings.TrimSpace(v)
		if v == "" || len([]rune(v)) > qualityMaxTraitRunes || seen[v] {
			return false
		}
		seen[v] = true
	}
	return len(t) <= qualityMaxTraits
}

func voteTraits(tags []string, events map[string]qualityEvent) bool {
	if !qValidTraits(tags) {
		return false
	}
	p := events[qKindPolicy].Policy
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

func (e qualityEvent) validEnvelope(m *crypto.RoomManifest) bool {
	if e.Room != m.RoomID || m.IsBanned(e.Actor) {
		return false
	}
	if e.Rev < 1 || e.Rev > qualityMaxRev || e.ID == "" {
		return false
	}
	if len(e.Text) > qualityMaxTextLen ||
		len(e.Name) > qualityMaxNameLen ||
		len(e.ID) > qualityMaxIDLen ||
		len(e.Target) > qualityMaxTargetLen ||
		len(e.Mention) > qualityMaxPeerLen ||
		len(e.Action) > qualityMaxActionLen ||
		len(e.Subject) > qualityMaxPeerLen ||
		len(e.First) > qualityMaxPeerLen ||
		len(e.Hash) > qualityMaxPeerLen {
		return false
	}
	if !e.signed() {
		return false
	}
	if e.Kind != qKindVote && (len(e.Proof) != 0 || len(e.History) != 0) {
		return false
	}
	return true
}

func (e qualityEvent) validPolicy(m *crypto.RoomManifest) bool {
	own, _ := m.OwnerPeerID()
	p := e.Policy
	return e.Actor == own &&
		p != nil &&
		p.Formed > 0 &&
		p.Trusted >= p.Formed &&
		p.Trusted <= qualityMaxTrustedThreshold &&
		p.Minimum >= 1 &&
		p.Minimum <= 5 &&
		qValidTraits(p.Extra)
}

func (e qualityEvent) validVote(owner string, events map[string]qualityEvent) bool {
	if e.Actor == owner || e.Stars < 1 || e.Stars > 5 {
		return false
	}
	if !voteTraits(e.Traits, events) || len(e.Proof) > qualityMaxProofReceipts || len(e.History) > qualityMaxHistoryManifests {
		return false
	}
	history := make(map[string]*SharedFolderManifest, len(e.History))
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
}

func (e qualityEvent) allowed(m *crypto.RoomManifest, owner string, events map[string]qualityEvent) bool {
	if !e.validEnvelope(m) {
		return false
	}
	if e.Kind == qKindPolicy {
		return e.validPolicy(m)
	}
	if owner == "" || !qShare(e.Version, e, owner) || e.Hash != e.Version.ManifestHash {
		return false
	}
	target, found := events[e.Target]
	same := found && target.Share == e.Share && target.Hash == e.Hash
	moderator := m.IsModerator(e.Actor) && owner != e.Actor
	hasText := strings.TrimSpace(e.Text) != ""
	switch e.Kind {
	case qKindVote:
		return e.validVote(owner, events)
	case qKindReview:
		return hasText
	case qKindReply:
		return hasText && same && target.Kind == qKindReview
	case qKindReport:
		return hasText && (e.Target == "" && e.Subject == "" ||
			same && e.Subject == target.Actor && slices.Contains([]string{qKindReview, qKindReply, qKindVote}, target.Kind))
	case qKindHide, qKindExclude:
		return moderator && same && target.Actor != e.Actor && e.Text == "" &&
			((e.Kind == qKindHide && (target.Kind == qKindReview || target.Kind == qKindReply)) ||
				(e.Kind == qKindExclude && target.Kind == qKindVote))
	case qKindRestore:
		return moderator && same && target.Actor != e.Actor && e.Text == "" &&
			(target.Kind == qKindHide || target.Kind == qKindExclude)
	case qKindAppeal:
		return same && hasText &&
			(target.Kind == qKindHide || target.Kind == qKindExclude) &&
			events[target.Target].Actor == e.Actor &&
			e.First == target.Actor
	case qKindAudit:
		obj := resolveModerationSubjectEvent(qualityEvent{Kind: qKindAudit, Target: e.Target}, events)
		return same && moderator && hasText &&
			target.Actor == e.Actor &&
			target.Kind == e.Action &&
			(target.Kind == qKindHide || target.Kind == qKindExclude || target.Kind == qKindRestore) &&
			obj.Actor == e.Subject
	case qKindAck, qKindTaking, qKindResult:
		return moderator && same &&
			(target.Kind == qKindReport || target.Kind == qKindAppeal) &&
			target.Actor == e.Subject &&
			target.First != e.Actor &&
			target.Actor != e.Actor &&
			(e.Kind != qKindResult || hasText)
	}
	return false
}

func (s *CommunityService) qCreate(e qualityEvent) (qualityEvent, error) {
	return s.qBatch(e)
}

// Commit a moderation decision, its public effect and restricted audit
// together. No peer can see a local action that failed to persist.
func (s *CommunityService) qBatch(batch ...qualityEvent) (qualityEvent, error) {
	if len(batch) == 0 {
		return qualityEvent{}, errors.New("пустой пакет событий")
	}
	s.qWrite.Lock()
	defer s.qWrite.Unlock()
	events := s.qEvents(batch[0].Room)
	rows := make([]database.QualityRow, 0, len(batch))
	for i, entry := range batch {
		if entry.Kind == qKindAudit && i > 0 {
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

func (s *CommunityService) resolveShareVersionManifest(room, share, hash string, rec *database.CommunityShareRecord, events map[string]qualityEvent) (SharedFolderManifest, error) {
	var version SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &version)
	if hash != version.ManifestHash {
		raw := s.db.QualityItem(s.id.PeerID, room, qStoreArchive, qKey(share, hash))
		if json.Unmarshal([]byte(raw), &version) != nil {
			for _, prior := range events {
				if prior.Share == share && prior.Hash == hash && prior.Version != nil {
					version = *prior.Version
					break
				}
			}
		}
	}
	if version.ManifestHash != hash {
		return SharedFolderManifest{}, errors.New("версия недоступна")
	}
	return version, nil
}

func (s *CommunityService) applyVoteRights(e *qualityEvent, version *SharedFolderManifest) error {
	rights := s.qRights(version)
	if !rights.OK {
		return fmt.Errorf("нужна полная загрузка и подтверждение 80%%, сейчас %.1f%%", rights.Percent)
	}
	e.Proof = rights.proof
	e.History = rights.history
	if len(e.History) > 0 {
		e.Version = rights.version
	}
	return nil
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

	var rec *database.CommunityShareRecord
	if e.Share != "" {
		rec, _ = s.db.GetCommunityShare(e.Share)
		if e.Hash == "" && rec != nil {
			e.Hash = rec.ManifestHash
		}
	}
	if prev, ok := events[e.key()]; ok {
		if e.Kind != qKindVote && e.Kind != qKindReview && e.Kind != qKindPolicy {
			return e, errors.New("действие уже выполнено")
		}
		e.Rev = prev.Rev + 1
	}

	var owner string
	if e.Kind != qKindPolicy {
		if rec == nil || rec.RoomID != e.Room {
			return e, errors.New("раздача не найдена")
		}
		owner = rec.OwnerPeerID
		version, err := s.resolveShareVersionManifest(e.Room, e.Share, e.Hash, rec, events)
		if err != nil {
			return e, err
		}
		e.Version = version.CompactCopy()
		e.Version.Files = nil
		switch e.Kind {
		case qKindVote:
			if err := s.applyVoteRights(&e, &version); err != nil {
				return e, err
			}
		case qKindReport, qKindResult, qKindAck, qKindTaking:
			e.Subject = events[e.Target].Actor
		case qKindAppeal:
			e.First = events[e.Target].Actor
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
	verifiedJSON := s.db.QualityItem(s.id.PeerID, m.RoomID, qStoreVerified, qKey(m.ShareID, m.ManifestHash))
	var current SharedFolderManifest
	if json.Unmarshal([]byte(verifiedJSON), &current) != nil || current.ManifestHash != m.ManifestHash {
		return rights
	}
	rights.Complete = true
	rights.version = &current

	rows, _ := s.db.QualityRows(s.id.PeerID, m.RoomID, qStoreReceipt)
	priorManifests := map[string]*SharedFolderManifest{}
	var priorReceipts []deliveryReceipt
	for _, row := range rows {
		var r deliveryReceipt
		if json.Unmarshal([]byte(row.Payload), &r) != nil || r.Share != m.ShareID || r.To != s.id.PeerID {
			continue
		}
		if r.Hash == m.ManifestHash {
			rights.proof = append(rights.proof, r)
		} else {
			priorReceipts = append(priorReceipts, r)
		}
	}
	coveredBytes := proofCoverage(&current, s.id.PeerID, rights.proof, nil)
	if !enough(coveredBytes, current.TotalBytes) && len(priorReceipts) > 0 {
		for _, r := range priorReceipts {
			if priorManifests[r.Hash] == nil {
				var prev SharedFolderManifest
				raw := s.db.QualityItem(s.id.PeerID, m.RoomID, qStoreVerified, qKey(r.Share, r.Hash))
				if json.Unmarshal([]byte(raw), &prev) != nil || prev.UpdatedAt > current.UpdatedAt {
					continue
				}
				priorManifests[r.Hash] = &prev
				rights.history = append(rights.history, &prev)
			}
			rights.proof = append(rights.proof, r)
		}
		coveredBytes = proofCoverage(&current, s.id.PeerID, rights.proof, priorManifests)
	}
	rights.OK = enough(coveredBytes, current.TotalBytes)
	rights.Percent = 100 * float64(coveredBytes) / float64(current.TotalBytes)
	return rights
}
