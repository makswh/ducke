package community

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareChatImage(t *testing.T) {
	for _, tc := range []struct{ name, room, peer string }{
		{"room", "room-1", ""},
		{"dm", "", "peer-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &CommunityService{appDataDir: t.TempDir()}
			path := filepath.Join(s.appDataDir, "photo.png")
			if err := os.WriteFile(path, makeTestPNG(t, 16, 16), 0600); err != nil {
				t.Fatal(err)
			}
			raw, err := s.prepareChatImage(path, tc.room, tc.peer)
			if err != nil {
				t.Fatal(err)
			}
			var att struct {
				Hash string
				Name string
				Size int
			}
			if err := json.Unmarshal([]byte(raw), &att); err != nil {
				t.Fatal(err)
			}
			data, err := s.ReadLocalMedia(att.Hash)
			if err != nil || len(data) != att.Size || att.Name != "photo.png" {
				t.Fatalf("unexpected attachment %s, cached bytes %d, error %v", raw, len(data), err)
			}
			scope := s.mediaScopes[att.Hash]
			if scope == nil || scope.public || len(scope.rooms)+len(scope.dmPeers) != 1 {
				t.Fatalf("unexpected media scope %+v", scope)
			}
			_, room := scope.rooms["room-1"]
			_, peer := scope.dmPeers["peer-1"]
			if room != (tc.room != "") || peer != (tc.peer != "") {
				t.Fatalf("wrong recipient %+v", scope)
			}
		})
	}
}
