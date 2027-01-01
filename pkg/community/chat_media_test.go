package community

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestDecodeChatImageDataURL(t *testing.T) {
	pngBytes := makeTestPNG(t, 12, 12)
	validURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	got, ext, err := decodeChatImageDataURL(validURL)
	if err != nil || ext != "png" || len(got) != len(pngBytes) {
		t.Fatalf("expected valid png decode, got ext=%q len=%d err=%v", ext, len(got), err)
	}

	// Reject SVG, HTML, malformed base64, and empty payloads.
	bad := []string{
		"data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=",
		"data:text/html;base64,PGh0bWw+",
		"data:image/png;base64,!!!not-base64!!!",
		"data:image/png;base64,",
		"not-a-data-url",
	}
	for _, u := range bad {
		if _, _, err := decodeChatImageDataURL(u); err == nil {
			t.Fatalf("expected error for invalid data URL %q", u)
		}
	}

	// Reject oversized base64 payload before decoding.
	oversized := "data:image/png;base64," + strings.Repeat("A", (MaxMediaImageBytes*4/3)+128)
	if _, _, err := decodeChatImageDataURL(oversized); err == nil {
		t.Fatalf("expected error for oversized data URL")
	}
}

func TestPrepareChatImageBytesAndPreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.png")
	if err := os.WriteFile(path, makeTestPNG(t, 20, 20), 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := InspectChatImageFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(preview.DataURL, "data:image/png;base64,") || preview.Name != "clip.png" || preview.MimeType != "image/png" {
		t.Fatalf("unexpected preview DTO: %+v", preview)
	}
}

func TestSendRoomImageDataURL(t *testing.T) {
	svc := newTestSecurityService(t)
	room := makeTestRoom(t, svc, svc.id)
	orig, err := svc.SendRoomMessage(room.RoomID, "text", "parent", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(makeTestPNG(t, 16, 16))
	msg, err := svc.SendRoomImageDataURL(room.RoomID, dataURL, "", "Скриншот", orig.MsgID)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Kind != "image" || msg.ReplyToMsgID != orig.MsgID || msg.Body != "Скриншот" {
		t.Fatalf("unexpected image message: %+v", msg)
	}
	var att struct {
		Hash string `json:"hash"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(msg.AttachmentJSON), &att); err != nil || att.Hash == "" || att.Name != "screenshot.png" {
		t.Fatalf("unexpected attachment: %s err=%v", msg.AttachmentJSON, err)
	}
	if _, err := svc.ReadLocalMedia(att.Hash); err != nil {
		t.Fatalf("expected cached media for %s, err=%v", att.Hash, err)
	}
}
