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

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

func (s *CommunityService) archiveQuality(rec *database.CommunityShareRecord) error {
	_, err := s.db.SaveQuality(s.id.PeerID, database.QualityRow{Room: rec.RoomID, Kind: "archive", Key: qKey(rec.ShareID, rec.ManifestHash), Revision: rec.UpdatedAt, Payload: rec.ManifestJSON})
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

func computedAuthor(versions [][]qualityScore, people int, p qualityPolicy) authorScore {
	a := authorScore{People: people, Status: "Нет оценок"}
	var denominator float64
	for _, vs := range versions {
		var sum, n float64
		factor := 1.
		for _, v := range vs {
			if v.Count == 0 {
				continue
			}
			a.Count += v.Count
			weight := factor * float64(v.Count)
			n += weight
			sum += weight * v.Stars
			factor *= .5
		}
		if n > 0 {
			a.Stars += sum / math.Sqrt(n)
			denominator += math.Sqrt(n)
		}
	}
	if denominator > 0 {
		a.Stars /= denominator
		a.Status = "Мало оценок"
		if people >= p.Formed {
			a.Status = "Сформированная репутация"
		}
		if people >= p.Trusted && a.Stars >= p.Minimum {
			a.Status = "Проверенный автор"
		}
	}
	return a
}
func qHidden(events map[string]qualityEvent) map[string]bool {
	undo := map[string]bool{}
	hidden := map[string]bool{}
	for _, e := range events {
		if e.Kind == "restore" {
			undo[e.Target] = true
		}
	}
	for k, e := range events {
		if (e.Kind == "hide" || e.Kind == "exclude") && !undo[k] {
			hidden[e.Target] = true
		}
	}
	return hidden
}
func (s *CommunityService) qualityView(room, share, hash string) (qualityView, error) {
	v := qualityView{Me: s.id.PeerID, Policy: qualityPolicy{5, 15, 4.5, nil}, Scores: map[string]qualitySummary{}, Authors: map[string]authorScore{}}
	r, m, err := s.qRoom(room)
	if err != nil {
		return v, err
	}
	owner, _ := m.OwnerPeerID()
	v.Owner = owner == v.Me
	v.Moderator = m.IsModerator(v.Me)
	_ = json.Unmarshal([]byte(s.db.QualityItem(v.Me, room, "prefs", "mute")), &v.Muted)
	events := s.qEvents(room)
	hidden := qHidden(events)
	if e := events["policy"]; e.Policy != nil && e.Actor == owner {
		v.Policy = *e.Policy
	}
	v.Traits = append(slices.Clone(standardTraits), v.Policy.Extra...)
	recs, err := s.db.GetRoomShares(room)
	if err != nil {
		return v, err
	}
	byID := map[string]database.CommunityShareRecord{}
	versions := map[string]map[string]*qualityScore{}
	voters := map[string]map[string]bool{}
	for _, rec := range recs {
		byID[rec.ShareID] = rec
		versions[rec.ShareID] = map[string]*qualityScore{rec.ManifestHash: {Version: rec.Version, Hash: rec.ManifestHash, Updated: math.MaxInt64, Traits: map[string]int{}}}
		voters[rec.OwnerPeerID] = map[string]bool{}
		if rec.ShareID == share && hash == "" {
			hash = rec.ManifestHash
		}
	}
	if share != "" {
		rows, _ := s.db.QualityRows(v.Me, room, "archive")
		for _, row := range rows {
			var old SharedFolderManifest
			if json.Unmarshal([]byte(row.Payload), &old) == nil && old.ShareID == share && versions[share] != nil && versions[share][old.ManifestHash] == nil {
				versions[share][old.ManifestHash] = &qualityScore{Hash: old.ManifestHash, Version: old.Version, Updated: old.UpdatedAt, Traits: map[string]int{}}
			}
		}
	}
	for key, e := range events {
		rec, ok := byID[e.Share]
		if !ok || e.Version == nil {
			continue
		}
		x := versions[e.Share][e.Hash]
		if x == nil {
			x = &qualityScore{Hash: e.Hash, Traits: map[string]int{}}
			versions[e.Share][e.Hash] = x
		}
		if e.Version.UpdatedAt > x.Updated {
			x.Updated = e.Version.UpdatedAt
			x.Version = e.Version.Version
		}
		if !hidden[key] {
			switch e.Kind {
			case "vote":
				x.Stars += float64(e.Stars)
				x.Count++
				x.Distribution[e.Stars-1]++
				voters[rec.OwnerPeerID][e.Actor] = true
				for _, tag := range e.Traits {
					x.Traits[tag]++
				}
			case "review":
				x.Reviews++
			}
		}
		if share == "" && e.Kind != "policy" && !e.private() && e.Kind != "hide" && e.Kind != "exclude" && e.Kind != "restore" {
			continue
		}
		if share != "" && e.Share != share {
			continue
		}
		if e.private() && e.Actor != v.Me && !qRecipient(e, v.Me, m) {
			continue
		}
		if (e.Kind == "hide" || e.Kind == "exclude" || e.Kind == "restore") && !v.Moderator && rec.OwnerPeerID != v.Me && events[e.Target].Actor != v.Me {
			continue
		}
		item := qualityItem{Key: key, Kind: e.Kind, Actor: e.Actor, Name: e.Name, Target: e.Target, Text: e.Text, Mention: e.Mention, Action: e.Action, Subject: e.Subject, First: e.First, Share: e.Share, Hash: e.Hash, Stars: e.Stars, Traits: e.Traits, Time: e.Time, Rev: e.Rev, Hidden: hidden[key]}
		if v.Moderator && (e.Kind == "report" || e.Kind == "appeal") {
			obj := events[e.Target]
			if e.Kind == "appeal" {
				obj = events[obj.Target]
			}
			switch obj.Kind {
			case "vote":
				item.Evidence = obj.Name + " · ★ " + strconv.Itoa(obj.Stars) + " · " + strings.Join(obj.Traits, ", ")
			case "review", "reply":
				item.Evidence = obj.Name + " · " + obj.Text
			}
		}
		if item.Hidden {
			item.Text = ""
			item.Traits = nil
		}
		v.Items = append(v.Items, item)
	}
	sort.Slice(v.Items, func(i, j int) bool { return v.Items[i].Time > v.Items[j].Time })
	totals := map[string][][]qualityScore{}
	var sum, n float64
	for _, rec := range recs {
		var list []qualityScore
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
			var data SharedFolderManifest
			raw := rec.ManifestJSON
			if hash != rec.ManifestHash {
				raw = s.db.QualityItem(v.Me, room, "verified", qKey(share, hash))
			}
			if json.Unmarshal([]byte(raw), &data) == nil {
				v.Rights = s.qRights(&data)
			}
		}
		cur := versions[rec.ShareID][rec.ManifestHash]
		sum += cur.Stars * float64(cur.Count)
		n += float64(cur.Count)
	}
	mean := 3.
	if n > 0 {
		mean = sum / n
	}
	for peer, all := range totals {
		v.Authors[peer] = computedAuthor(all, len(voters[peer]), v.Policy)
	}
	for _, rec := range recs {
		x := *versions[rec.ShareID][rec.ManifestHash]
		a := v.Authors[rec.OwnerPeerID]
		online := 0
		if s.transfer != nil && s.mesh != nil {
			for _, pid := range s.transfer.OnlineSeedersFor(rec.ManifestHash) {
				if pid != v.Me && !m.IsBanned(pid) && s.mesh.IsPeerInRendezvous(pid, r.RendezvousID) && !s.mesh.IsRelayed(pid) {
					online++
				}
			}
			if rec.ShareID == share {
				s.transfer.mu.RLock()
				if j := s.transfer.activeJobs[rec.ManifestHash]; j != nil {
					v.ActiveRoom = j.room
				}
				s.transfer.mu.RUnlock()
			}
		}
		quality := (x.Stars*float64(x.Count) + 5*mean) / (float64(x.Count) + 5)
		rep := a.Stars
		if a.Count == 0 {
			rep = 3
		}
		rank := .6*(quality-1)/4 + .2*(rep-1)/4 + .2*min(1., float64(online)/5)
		if online > 0 {
			rank++
		}
		v.Scores[rec.ShareID] = qualitySummary{x, a, quality, rank, online}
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
func (s *CommunityService) QualityCommand(raw string) error {
	if len(raw) > 32000 {
		return errors.New("слишком большой запрос")
	}
	var cmd struct {
		Kind, Room, Share, Hash, Text, Target, Mention, Action string
		Stars                                                  int
		Traits                                                 []string
		Policy                                                 *qualityPolicy
	}
	if err := json.Unmarshal([]byte(raw), &cmd); err != nil {
		return err
	}
	_, m, err := s.qRoom(cmd.Room)
	if err != nil {
		return err
	}
	e := qualityEvent{Kind: cmd.Kind, Room: cmd.Room, Share: cmd.Share, Hash: cmd.Hash, Text: strings.TrimSpace(cmd.Text), Target: cmd.Target, Mention: cmd.Mention}
	events := s.qEvents(cmd.Room)
	switch cmd.Kind {
	case "prefs":
		_, err = s.db.SaveQuality(s.id.PeerID, database.QualityRow{Room: cmd.Room, Kind: "prefs", Key: "mute", Revision: time.Now().UnixNano(), Payload: qJSON(cmd.Traits)})
		return err
	case "switch":
		rec, _ := s.db.GetCommunityShare(e.Share)
		if rec == nil || rec.RoomID != e.Room || rec.ManifestHash != e.Hash || s.transfer == nil {
			return errors.New("источник недоступен")
		}
		s.transfer.mu.RLock()
		job := s.transfer.activeJobs[e.Hash]
		s.transfer.mu.RUnlock()
		if job == nil || job.source == nil || job.share == e.Share {
			return errors.New("нет активной загрузки")
		}
		select {
		case job.source <- &downloader.ChangeSource{Room: e.Room, Share: e.Share}:
			return nil
		default:
			return errors.New("смена источника уже выполняется")
		}
	case "policy":
		e.Policy = cmd.Policy
	case "vote":
		e.Stars = cmd.Stars
		e.Traits = cmd.Traits
	case "review", "reply", "report", "appeal", "taking":
	case "result":
		t := events[e.Target]
		if t.Kind != "report" && t.Kind != "appeal" || !m.IsModerator(s.id.PeerID) || t.Version == nil || t.Version.OwnerPeerID == s.id.PeerID || t.First == s.id.PeerID || t.Subject == s.id.PeerID || t.Actor == s.id.PeerID || e.Text == "" || e.Share != t.Share || e.Hash != t.Hash {
			return errors.New("решение недоступно")
		}
		if _, ok := events[qKey("result", e.Target)]; ok {
			return errors.New("уже рассмотрено")
		}
		e.Action = cmd.Action
		if cmd.Action != "accept" && cmd.Action != "reject" {
			return errors.New("укажите решение")
		}
		if cmd.Action == "accept" && t.Target != "" {
			obj := events[t.Target]
			if obj.Kind == "" {
				return errors.New("нет объекта для принятия меры")
			}
			action := "hide"
			if t.Kind == "appeal" {
				action = "restore"
			} else if obj.Kind == "vote" {
				action = "exclude"
			}
			effect := qualityEvent{Kind: action, Room: t.Room, Share: t.Share, Hash: t.Hash, Target: t.Target}
			if action == "restore" {
				obj = events[obj.Target]
			}
			audit := qualityEvent{Kind: "audit", Room: t.Room, Share: t.Share, Hash: t.Hash, Subject: obj.Actor, Text: e.Text, Action: action}
			_, err = s.qBatch(effect, audit, e)
			return err
		}
	default:
		return errors.New("неизвестная операция")
	}
	_, err = s.qCreate(e)
	return err
}
