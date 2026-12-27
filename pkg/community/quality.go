package community

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
)

const (
	qualityDefaultMean      = 3.0
	qualityPriorWeight      = 5.0
	qualityWeightScore      = 0.6
	qualityWeightReputation = 0.2
	qualityWeightOnline     = 0.2
	qualityOnlineCap        = 5.0
)

func (s *CommunityService) archiveQuality(rec *database.CommunityShareRecord) error {
	_, err := s.db.SaveQuality(s.id.PeerID, database.QualityRow{
		Room:     rec.RoomID,
		Kind:     qStoreArchive,
		Key:      qKey(rec.ShareID, rec.ManifestHash),
		Revision: rec.UpdatedAt,
		Payload:  rec.ManifestJSON,
	})
	return err
}

type qualityScore struct {
	Stars         float64
	Count         int
	Distribution  [5]int
	Traits        map[string]int
	Reviews       int
	Updated       int64
	Version, Hash string
}

type authorScore struct {
	Stars         float64
	Count, People int
	Status        string
}

type qualitySummary struct {
	qualityScore
	Author        authorScore
	Quality, Rank float64
	Online        int
}

type qualityItem struct {
	Evidence                                                                           string
	Key, Kind, Target, Actor, Name, Text, Mention, Action, Subject, First, Share, Hash string
	Stars                                                                              int
	Traits                                                                             []string
	Time, Rev                                                                          int64
	Hidden                                                                             bool
}

type qualityView struct {
	Me               string
	Owner, Moderator bool
	Policy           qualityPolicy
	Traits, Muted    []string
	Scores           map[string]qualitySummary
	Authors          map[string]authorScore
	Versions         []qualityScore
	Items            []qualityItem
	Rights           qualityRights
	ActiveRoom       string
}

type qualityCommandRequest struct {
	Kind, Room, Share, Hash, Text, Target, Mention, Action string
	Stars                                                  int
	Traits                                                 []string
	Policy                                                 *qualityPolicy
}

func computedAuthor(versions [][]qualityScore, people int, p qualityPolicy) authorScore {
	a := authorScore{People: people, Status: authorStatusNone}
	var denominator float64
	for _, vs := range versions {
		var sum, n float64
		factor := 1.0
		for _, v := range vs {
			if v.Count == 0 {
				continue
			}
			a.Count += v.Count
			weight := factor * float64(v.Count)
			n += weight
			sum += weight * v.Stars
			factor *= 0.5
		}
		if n > 0 {
			a.Stars += sum / math.Sqrt(n)
			denominator += math.Sqrt(n)
		}
	}
	if denominator > 0 {
		a.Stars /= denominator
		a.Status = authorStatusLow
		if people >= p.Formed {
			a.Status = authorStatusFormed
		}
		if people >= p.Trusted && a.Stars >= p.Minimum {
			a.Status = authorStatusTrusted
		}
	}
	return a
}

func qHidden(events map[string]qualityEvent) map[string]bool {
	undo := map[string]bool{}
	hidden := map[string]bool{}
	for _, e := range events {
		if e.Kind == qKindRestore {
			undo[e.Target] = true
		}
	}
	for k, e := range events {
		if (e.Kind == qKindHide || e.Kind == qKindExclude) && !undo[k] {
			hidden[e.Target] = true
		}
	}
	return hidden
}

func initQualityVersions(share, hash string, recs []database.CommunityShareRecord) (
	map[string]database.CommunityShareRecord,
	map[string]map[string]*qualityScore,
	map[string]map[string]bool,
	string,
) {
	byID := make(map[string]database.CommunityShareRecord, len(recs))
	versions := make(map[string]map[string]*qualityScore, len(recs))
	voters := make(map[string]map[string]bool)
	resolvedHash := hash
	for _, rec := range recs {
		byID[rec.ShareID] = rec
		versions[rec.ShareID] = map[string]*qualityScore{
			rec.ManifestHash: {
				Version: rec.Version,
				Hash:    rec.ManifestHash,
				Updated: math.MaxInt64,
				Traits:  map[string]int{},
			},
		}
		voters[rec.OwnerPeerID] = map[string]bool{}
		if rec.ShareID == share && resolvedHash == "" {
			resolvedHash = rec.ManifestHash
		}
	}
	return byID, versions, voters, resolvedHash
}

func (s *CommunityService) loadArchivedShareVersions(room, share string, shareVersions map[string]*qualityScore) {
	if share == "" || shareVersions == nil {
		return
	}
	rows, _ := s.db.QualityRows(s.id.PeerID, room, qStoreArchive)
	for _, row := range rows {
		var old SharedFolderManifest
		if json.Unmarshal([]byte(row.Payload), &old) == nil && old.ShareID == share && shareVersions[old.ManifestHash] == nil {
			shareVersions[old.ManifestHash] = &qualityScore{
				Hash:    old.ManifestHash,
				Version: old.Version,
				Updated: old.UpdatedAt,
				Traits:  map[string]int{},
			}
		}
	}
}

func applyQualityEventToScores(
	key string,
	e qualityEvent,
	rec database.CommunityShareRecord,
	hidden map[string]bool,
	versions map[string]map[string]*qualityScore,
	voters map[string]map[string]bool,
) {
	score := versions[e.Share][e.Hash]
	if score == nil {
		score = &qualityScore{Hash: e.Hash, Traits: map[string]int{}}
		versions[e.Share][e.Hash] = score
	}
	if e.Version.UpdatedAt > score.Updated {
		score.Updated = e.Version.UpdatedAt
		score.Version = e.Version.Version
	}
	if hidden[key] {
		return
	}
	switch e.Kind {
	case qKindVote:
		score.Stars += float64(e.Stars)
		score.Count++
		score.Distribution[e.Stars-1]++
		voters[rec.OwnerPeerID][e.Actor] = true
		for _, tag := range e.Traits {
			score.Traits[tag]++
		}
	case qKindReview:
		score.Reviews++
	}
}

func isQualityModerationAction(kind string) bool {
	return kind == qKindHide || kind == qKindExclude || kind == qKindRestore
}

func isQualityItemVisible(
	e qualityEvent,
	rec database.CommunityShareRecord,
	share, me string,
	isModerator bool,
	m *crypto.RoomManifest,
	events map[string]qualityEvent,
) bool {
	if share == "" && e.Kind != qKindPolicy && !e.private() && !isQualityModerationAction(e.Kind) {
		return false
	}
	if share != "" && e.Share != share {
		return false
	}
	if e.private() && e.Actor != me && !qRecipient(e, me, m) {
		return false
	}
	if isQualityModerationAction(e.Kind) && !isModerator && rec.OwnerPeerID != me && events[e.Target].Actor != me {
		return false
	}
	return true
}

func formatModerationEvidence(e qualityEvent, events map[string]qualityEvent) string {
	obj := resolveModerationSubjectEvent(e, events)
	switch obj.Kind {
	case qKindVote:
		return obj.Name + " · ★ " + strconv.Itoa(obj.Stars) + " · " + strings.Join(obj.Traits, ", ")
	case qKindReview, qKindReply:
		return obj.Name + " · " + obj.Text
	}
	return ""
}

func buildQualityItem(key string, e qualityEvent, isModerator, isHidden bool, events map[string]qualityEvent) qualityItem {
	item := qualityItem{
		Key:     key,
		Kind:    e.Kind,
		Actor:   e.Actor,
		Name:    e.Name,
		Target:  e.Target,
		Text:    e.Text,
		Mention: e.Mention,
		Action:  e.Action,
		Subject: e.Subject,
		First:   e.First,
		Share:   e.Share,
		Hash:    e.Hash,
		Stars:   e.Stars,
		Traits:  e.Traits,
		Time:    e.Time,
		Rev:     e.Rev,
		Hidden:  isHidden,
	}
	if isModerator && (e.Kind == qKindReport || e.Kind == qKindAppeal) {
		item.Evidence = formatModerationEvidence(e, events)
	}
	if item.Hidden {
		item.Text = ""
		item.Traits = nil
	}
	return item
}

func (s *CommunityService) resolveShareRights(room, hash string, rec database.CommunityShareRecord) qualityRights {
	var data SharedFolderManifest
	raw := rec.ManifestJSON
	if hash != rec.ManifestHash {
		raw = s.db.QualityItem(s.id.PeerID, room, qStoreVerified, qKey(rec.ShareID, hash))
	}
	if json.Unmarshal([]byte(raw), &data) == nil {
		return s.qRights(&data)
	}
	return qualityRights{}
}

func (s *CommunityService) countDirectRoomSeeders(r *database.CommunityRoomRecord, m *crypto.RoomManifest, manifestHash string) int {
	if s.transfer == nil || s.mesh == nil {
		return 0
	}
	online := 0
	for _, pid := range s.transfer.OnlineSeedersFor(manifestHash) {
		if pid != s.id.PeerID && !m.IsBanned(pid) && s.mesh.IsPeerInRendezvous(pid, r.RendezvousID) && !s.mesh.IsRelayed(pid) {
			online++
		}
	}
	return online
}

func computeQualitySummary(score qualityScore, author authorScore, roomMean float64, online int) qualitySummary {
	quality := (score.Stars*float64(score.Count) + qualityPriorWeight*roomMean) / (float64(score.Count) + qualityPriorWeight)
	rep := author.Stars
	if author.Count == 0 {
		rep = qualityDefaultMean
	}
	rank := qualityWeightScore*(quality-1)/4 +
		qualityWeightReputation*(rep-1)/4 +
		qualityWeightOnline*min(1.0, float64(online)/qualityOnlineCap)
	if online > 0 {
		rank++
	}
	return qualitySummary{
		qualityScore: score,
		Author:       author,
		Quality:      quality,
		Rank:         rank,
		Online:       online,
	}
}

func (s *CommunityService) qualityView(room, share, hash string) (qualityView, error) {
	v := qualityView{
		Me:      s.id.PeerID,
		Policy:  qualityPolicy{5, 15, 4.5, nil},
		Scores:  map[string]qualitySummary{},
		Authors: map[string]authorScore{},
	}
	r, m, err := s.qRoom(room)
	if err != nil {
		return v, err
	}
	owner, _ := m.OwnerPeerID()
	v.Owner = owner == v.Me
	v.Moderator = m.IsModerator(v.Me)
	_ = json.Unmarshal([]byte(s.db.QualityItem(v.Me, room, qStorePrefs, qPrefsMuteKey)), &v.Muted)
	events := s.qEvents(room)
	hidden := qHidden(events)
	if e := events[qKindPolicy]; e.Policy != nil && e.Actor == owner {
		v.Policy = *e.Policy
	}
	v.Traits = append(slices.Clone(standardTraits), v.Policy.Extra...)
	recs, err := s.db.GetRoomShares(room)
	if err != nil {
		return v, err
	}
	byID, versions, voters, resolvedHash := initQualityVersions(share, hash, recs)
	s.loadArchivedShareVersions(room, share, versions[share])
	for key, e := range events {
		rec, ok := byID[e.Share]
		if !ok || e.Version == nil {
			continue
		}
		applyQualityEventToScores(key, e, rec, hidden, versions, voters)
		if isQualityItemVisible(e, rec, share, v.Me, v.Moderator, m, events) {
			v.Items = append(v.Items, buildQualityItem(key, e, v.Moderator, hidden[key], events))
		}
	}
	sort.Slice(v.Items, func(i, j int) bool { return v.Items[i].Time > v.Items[j].Time })

	totals := map[string][][]qualityScore{}
	var sum, n float64
	for _, rec := range recs {
		list := make([]qualityScore, 0, len(versions[rec.ShareID]))
		for _, x := range versions[rec.ShareID] {
			if x.Count > 0 {
				x.Stars /= float64(x.Count)
			}
			list = append(list, *x)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Updated == list[j].Updated {
				return list[i].Hash < list[j].Hash
			}
			return list[i].Updated > list[j].Updated
		})
		totals[rec.OwnerPeerID] = append(totals[rec.OwnerPeerID], list)
		if rec.ShareID == share {
			v.Versions = list
			v.Rights = s.resolveShareRights(room, resolvedHash, rec)
		}
		cur := versions[rec.ShareID][rec.ManifestHash]
		sum += cur.Stars * float64(cur.Count)
		n += float64(cur.Count)
	}
	roomMean := qualityDefaultMean
	if n > 0 {
		roomMean = sum / n
	}
	for peer, all := range totals {
		v.Authors[peer] = computedAuthor(all, len(voters[peer]), v.Policy)
	}
	for _, rec := range recs {
		score := *versions[rec.ShareID][rec.ManifestHash]
		online := s.countDirectRoomSeeders(r, m, rec.ManifestHash)
		if rec.ShareID == share && s.transfer != nil {
			v.ActiveRoom = s.transfer.ActiveJobRoom(rec.ManifestHash)
		}
		v.Scores[rec.ShareID] = computeQualitySummary(score, v.Authors[rec.OwnerPeerID], roomMean, online)
	}
	return v, nil
}

func (s *CommunityService) QualitySnapshot(room, share, hash string) (string, error) {
	v, err := s.qualityView(room, share, hash)
	if err != nil {
		return "", err
	}
	return qJSON(v), nil
}

func (s *CommunityService) handleQualityPrefs(room string, muted []string) error {
	_, err := s.db.SaveQuality(s.id.PeerID, database.QualityRow{
		Room:     room,
		Kind:     qStorePrefs,
		Key:      qPrefsMuteKey,
		Revision: time.Now().UnixNano(),
		Payload:  qJSON(muted),
	})
	return err
}

func (s *CommunityService) handleQualitySwitch(room, share, hash string) error {
	rec, _ := s.db.GetCommunityShare(share)
	if rec == nil || rec.RoomID != room || rec.ManifestHash != hash || s.transfer == nil {
		return errors.New("источник недоступен")
	}
	return s.transfer.RequestSourceSwitch(hash, room, share)
}

func (s *CommunityService) handleQualityModerationResult(m *crypto.RoomManifest, e qualityEvent, action string, events map[string]qualityEvent) error {
	t := events[e.Target]
	if (t.Kind != qKindReport && t.Kind != qKindAppeal) ||
		!m.IsModerator(s.id.PeerID) ||
		t.Version == nil ||
		t.Version.OwnerPeerID == s.id.PeerID ||
		t.First == s.id.PeerID ||
		t.Subject == s.id.PeerID ||
		t.Actor == s.id.PeerID ||
		e.Text == "" ||
		e.Share != t.Share ||
		e.Hash != t.Hash {
		return errors.New("решение недоступно")
	}
	if _, ok := events[qKey(qKindResult, e.Target)]; ok {
		return errors.New("уже рассмотрено")
	}
	e.Action = action
	if action != qActionAccept && action != qActionReject {
		return errors.New("укажите решение")
	}
	if action != qActionAccept || t.Target == "" {
		_, err := s.qCreate(e)
		return err
	}
	obj := events[t.Target]
	if obj.Kind == "" {
		return errors.New("нет объекта для принятия меры")
	}
	measure := qKindHide
	if t.Kind == qKindAppeal {
		measure = qKindRestore
	} else if obj.Kind == qKindVote {
		measure = qKindExclude
	}
	effect := qualityEvent{Kind: measure, Room: t.Room, Share: t.Share, Hash: t.Hash, Target: t.Target}
	if measure == qKindRestore {
		obj = events[obj.Target]
	}
	audit := qualityEvent{Kind: qKindAudit, Room: t.Room, Share: t.Share, Hash: t.Hash, Subject: obj.Actor, Text: e.Text, Action: measure}
	_, err := s.qBatch(effect, audit, e)
	return err
}

func (s *CommunityService) QualityCommand(raw string) error {
	if len(raw) > qualityMaxCommandBytes {
		return errors.New("слишком большой запрос")
	}
	var cmd qualityCommandRequest
	if err := json.Unmarshal([]byte(raw), &cmd); err != nil {
		return err
	}
	_, m, err := s.qRoom(cmd.Room)
	if err != nil {
		return err
	}
	e := qualityEvent{
		Kind:    cmd.Kind,
		Room:    cmd.Room,
		Share:   cmd.Share,
		Hash:    cmd.Hash,
		Text:    strings.TrimSpace(cmd.Text),
		Target:  cmd.Target,
		Mention: cmd.Mention,
	}
	switch cmd.Kind {
	case qStorePrefs:
		return s.handleQualityPrefs(cmd.Room, cmd.Traits)
	case qCmdSwitch:
		return s.handleQualitySwitch(e.Room, e.Share, e.Hash)
	case qKindPolicy:
		e.Policy = cmd.Policy
	case qKindVote:
		e.Stars = cmd.Stars
		e.Traits = cmd.Traits
	case qKindReview, qKindReply, qKindReport, qKindAppeal, qKindTaking:
	case qKindResult:
		return s.handleQualityModerationResult(m, e, cmd.Action, s.qEvents(cmd.Room))
	default:
		return errors.New("неизвестная операция")
	}
	_, err = s.qCreate(e)
	return err
}
