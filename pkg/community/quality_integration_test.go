package community

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQualityReputation(t *testing.T) {
	a := computedAuthor([][]qualityScore{{{Stars: 5, Count: 1}, {}, {Stars: 2, Count: 2}}, {{Stars: 4, Count: 8}}}, 5, qualityPolicy{5, 15, 4.5, nil})
	if a.Count != 11 || math.Abs(a.Stars-11.5/3) > 1e-8 || a.Status != "Сформированная репутация" {
		t.Fatal(a)
	}
}

func TestQualityNetwork(t *testing.T) {
	testLAN(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	url := startLoopbackSignal(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	alice := makeTestService(t, "Alice", url)
	bob := makeTestService(t, "Bob", url)
	carol := makeTestService(t, "Carol", url)
	dan := makeTestService(t, "Dan", url)
	for _, s := range []*CommunityService{alice, bob, carol, dan} {
		s.Start(ctx)
		defer s.Stop()
		waitUntil(t, 15*time.Second, "connect", func() bool { state, _, _, _ := s.signal.State(); return state == StateConnected })
	}
	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Quality"})
	check(err)
	id := room.RoomID
	inv, err := alice.GetRoomInviteLink(id)
	check(err)
	_, err = bob.JoinRoomByInvite(inv)
	check(err)
	waitUntil(t, 20*time.Second, "mesh", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})
	dir := t.TempDir()
	check(os.WriteFile(filepath.Join(dir, "test.bin"), make([]byte, 1024*1024+57), 0600))
	d, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{RoomID: id, LocalPath: dir, Title: "Quality test"})
	check(err)
	waitUntil(t, 10*time.Second, "publication", func() bool { r, _ := bob.db.GetCommunityShare(d.ShareID); return r != nil })
	cmd := func(kind, text string, stars int) error {
		return bob.QualityCommand(qJSON(qualityEvent{Room: id, Kind: kind, Share: d.ShareID, Hash: d.ManifestHash, Text: text, Stars: stars}))
	}
	if cmd("vote", "", 5) == nil {
		t.Fatal("unverified vote")
	}
	check(cmd("review", "first", 0))
	check(cmd("review", "edited", 0))
	check(bob.TransferEngine().DownloadShare(ctx, id, d.ShareID, d.ManifestHash, t.TempDir(), nil, nil))
	waitUntil(t, 10*time.Second, "receipts", func() bool { v, _ := bob.qualityView(id, d.ShareID, ""); return v.Rights.OK })
	check(cmd("vote", "", 5))
	check(cmd("vote", "", 4))
	waitUntil(t, 10*time.Second, "one updated vote and review", func() bool {
		v, _ := alice.qualityView(id, d.ShareID, "")
		sc := v.Scores[d.ShareID]
		return sc.Count == 1 && sc.Stars == 4 && sc.Reviews == 1 && sc.Author.Stars == 4
	})
	review := qKey("review", d.ShareID, d.ManifestHash, bob.id.PeerID)
	event := func(s *CommunityService, kind, target string) qualityEvent {
		t.Helper()
		var out qualityEvent
		waitUntil(t, 12*time.Second, kind, func() bool {
			for _, e := range s.qEvents(id) {
				if e.Kind == kind && e.Target == target {
					out = e
					return true
				}
			}
			return false
		})
		return out
	}
	act := func(s *CommunityService, kind, target string) error {
		return s.QualityCommand(qJSON(qualityEvent{Room: id, Kind: kind, Share: d.ShareID, Hash: d.ManifestHash, Target: target, Text: "reason", Action: "accept"}))
	}
	check(act(alice, "report", review))
	report := event(alice, "report", review)
	if act(alice, "result", report.key()) == nil {
		t.Fatal("owner moderated own share")
	}
	for _, mod := range []*CommunityService{carol, dan} {
		_, err = mod.JoinRoomByInvite(inv)
		check(err)
		waitUntil(t, 15*time.Second, "moderator sees review", func() bool { return mod.qEvents(id)[review].Text == "edited" })
		check(alice.SetRoomModerator(id, mod.id.PeerID, true))
		waitUntil(t, 10*time.Second, "moderator role", func() bool { _, m, err := mod.qRoom(id); return err == nil && m.IsModerator(mod.id.PeerID) })
		if mod == carol {
			event(carol, "report", review)
			check(act(carol, "result", report.key()))
			hide := event(bob, "hide", review)
			event(bob, "audit", hide.key())
			if _, ok := bob.qEvents(id)[report.key()]; ok {
				t.Fatal("private complaint leaked")
			}
			v, err := bob.qualityView(id, d.ShareID, "")
			check(err)
			if v.Scores[d.ShareID].Reviews != 0 || v.Scores[d.ShareID].Count != 1 {
				t.Fatal("moderation changed stars")
			}
			check(act(bob, "appeal", hide.key()))
			if act(bob, "appeal", hide.key()) == nil {
				t.Fatal("second appeal")
			}
		}
	}
	hide := event(bob, "hide", review)
	appeal := event(dan, "appeal", hide.key())
	check(act(dan, "result", appeal.key()))
	event(bob, "restore", hide.key())
	if qHidden(bob.qEvents(id))[review] {
		t.Fatal("review still hidden")
	}
	check(os.WriteFile(filepath.Join(dir, "update.txt"), []byte("new"), 0600))
	next, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{RoomID: id, LocalPath: dir, Title: "Quality test", Version: "2", ReplaceShareID: d.ShareID})
	check(err)
	if next.ShareID != d.ShareID || next.ManifestHash == d.ManifestHash {
		t.Fatal("version identity")
	}
	waitUntil(t, 10*time.Second, "new version", func() bool {
		v, _ := bob.qualityView(id, d.ShareID, "")
		return len(v.Versions) == 2 && v.Versions[0].Hash == next.ManifestHash && v.Versions[0].Count == 0 && v.Versions[1].Count == 1 && v.Versions[1].Reviews == 1 && !v.Rights.OK
	})
	old, err := bob.qualityView(id, d.ShareID, d.ManifestHash)
	check(err)
	if !old.Rights.OK {
		t.Fatal("old version rights lost")
	}
	vote := qKey("vote", d.ShareID, d.ManifestHash, bob.id.PeerID)
	check(act(alice, "report", vote))
	fraud := event(carol, "report", vote)
	check(act(carol, "result", fraud.key()))
	event(bob, "exclude", vote)
	after, err := bob.qualityView(id, d.ShareID, d.ManifestHash)
	check(err)
	if after.Scores[d.ShareID].Author.Count != 0 || after.Versions[1].Count != 0 || after.Versions[1].Reviews != 1 {
		t.Fatal("fraud exclusion must preserve the review")
	}
	data, err := bob.ExportQualityProfile("testing123")
	check(err)
	if _, err = bob.ImportQualityProfile(data, "wrong123"); err == nil {
		t.Fatal("wrong password accepted")
	}
	_, err = bob.ImportQualityProfile(data, "testing123")
	check(err)
	fresh := makeTestService(t, "Fresh", url)
	_, err = fresh.ImportQualityProfile(data, "testing123")
	check(err)
	check(ApplyPendingProfile(fresh.appDataDir, fresh.db))
	r, err := fresh.db.GetCommunityRoom(id)
	check(err)
	if r == nil || fresh.db.QualityItem(bob.id.PeerID, id, "verified", qKey(d.ShareID, d.ManifestHash)) == "" {
		t.Fatal("missing data after restart")
	}
}
