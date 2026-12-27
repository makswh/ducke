package community

import (
	"gamevault/pkg/community/crypto"
	"testing"
)

func TestQualitySourceSwitch(t *testing.T) {
	first, _ := crypto.GenerateIdentity()
	second, _ := crypto.GenerateIdentity()
	user, _ := crypto.GenerateIdentity()
	for _, split := range []int{6, 8} {
		a := deliveryReceipt{Room: "A", Share: "a", Hash: "same", To: user.PeerID}
		b := deliveryReceipt{Room: "B", Share: "b", Hash: "same", To: user.PeerID}
		for i := 0; i < 10; i++ {
			if i < split {
				a.add(first, i)
			} else {
				b.add(second, i)
			}
		}
		for _, src := range []deliveryReceipt{a, b} {
			m := &SharedFolderManifest{RoomID: src.Room, ShareID: src.Share, ManifestHash: "same", PieceSize: 10, PieceCount: 10, TotalBytes: 100}
			n := proofCoverage(m, user.PeerID, []deliveryReceipt{a, b}, nil)
			if enough(n, 100) != (split == 8 && src.Room == "A") {
				t.Fatalf("split %d, room %s got %d", split, src.Room, n)
			}
		}
	}
}

func TestQualityTraits(t *testing.T) {
	events := map[string]qualityEvent{"policy": {Policy: &qualityPolicy{Extra: []string{"Русская озвучка"}}}}
	if voteTraits([]string{standardTraits[0], standardTraits[1]}, events) || voteTraits([]string{"unknown"}, events) || !voteTraits([]string{"Русская озвучка", standardTraits[0]}, events) {
		t.Fatal("invalid characteristic validation")
	}
}

func TestQualityThreePeers(t *testing.T) {
	a, _ := crypto.GenerateIdentity()
	b, _ := crypto.GenerateIdentity()
	user, _ := crypto.GenerateIdentity()
	m := &SharedFolderManifest{RoomID: "a", ShareID: "x", ManifestHash: "v1", PieceSize: 10, PieceCount: 10, TotalBytes: 100, Files: []ShareFileEntry{{BLAKE3: "same", Size: 80}, {BLAKE3: "old", Size: 20}}}
	r := deliveryReceipt{Room: "a", Share: "x", Hash: "v1", To: user.PeerID}
	other := deliveryReceipt{Room: "b", Share: "y", Hash: "v1", To: user.PeerID}
	for i := 0; i < 8; i++ {
		r.add(a, i)
		other.add(b, i)
	}
	if !r.valid() || r.add(a, 1) {
		t.Fatal("invalid receipt or duplicate")
	}
	if n := proofCoverage(m, user.PeerID, []deliveryReceipt{r, r, other}, nil); n != 80 || !enough(n, 100) || enough(7999, 10000) {
		t.Fatal(n)
	}
	v := *m
	v.ManifestHash = "v2"
	v.Files = []ShareFileEntry{{BLAKE3: "new", Size: 20}, {BLAKE3: "same", Size: 80}}
	if n := proofCoverage(&v, user.PeerID, []deliveryReceipt{r}, map[string]*SharedFolderManifest{"v1": m}); n != 80 {
		t.Fatal(n)
	}
	other.Room = "a"
	if other.valid() {
		t.Fatal("accepted altered room")
	}
}

func TestQualityBatchEmpty(t *testing.T) {
	s := &CommunityService{}
	if _, err := s.qBatch(); err == nil {
		t.Fatal("expected error for empty batch")
	}
}

func TestResolveModerationSubjectEvent(t *testing.T) {
	events := map[string]qualityEvent{
		"review": {Kind: qKindReview, Actor: "author", Text: "ok"},
		"hide":   {Kind: qKindHide, Target: "review"},
		"rest":   {Kind: qKindRestore, Target: "hide"},
	}
	if got := resolveModerationSubjectEvent(qualityEvent{Kind: qKindReport, Target: "review"}, events); got.Actor != "author" || got.Kind != qKindReview {
		t.Fatalf("unexpected direct subject: %+v", got)
	}
	if got := resolveModerationSubjectEvent(qualityEvent{Kind: qKindAppeal, Target: "hide"}, events); got.Actor != "author" || got.Kind != qKindReview {
		t.Fatalf("unexpected appeal subject: %+v", got)
	}
	if got := resolveModerationSubjectEvent(qualityEvent{Kind: qKindAudit, Target: "rest"}, events); got.Actor != "author" || got.Kind != qKindReview {
		t.Fatalf("unexpected restore audit subject: %+v", got)
	}
}
