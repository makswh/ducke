package community

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConvertSRTToWebVTT(t *testing.T) {
	srt := "\xEF\xBB\xBF1\r\n00:00:01,250 --> 00:00:04,500\r\nПривет, мир!\r\n\r\n2\r\n00:01:02,000 --> 00:01:05,750\r\nВторая строка\r\n"
	got := string(ConvertSRTToWebVTT([]byte(srt)))
	want := "WEBVTT\n\n1\n00:00:01.250 --> 00:00:04.500\nПривет, мир!\n\n2\n00:01:02.000 --> 00:01:05.750\nВторая строка\n"
	if got != want {
		t.Fatalf("ConvertSRTToWebVTT mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestListShareVideosAndPickDefault(t *testing.T) {
	files := []ShareFileEntry{
		{RelPath: "Show/S01E10.mkv", Size: 500 << 20},
		{RelPath: "Show/S01E2.mkv", Size: 500 << 20},
		{RelPath: "Show/sample.mkv", Size: 5 << 20},
		{RelPath: "Show/poster.jpg", Size: 100 << 10},
		{RelPath: "Show/S01E1.mkv", Size: 500 << 20},
	}
	vids := ListShareVideos(files)
	if len(vids) != 4 {
		t.Fatalf("expected 4 video files, got %d", len(vids))
	}
	if vids[0].Name != "S01E1.mkv" || vids[1].Name != "S01E2.mkv" || vids[2].Name != "S01E10.mkv" {
		t.Fatalf("unexpected natural sort order: %+v", vids)
	}
	def := PickDefaultVideo(vids)
	if def.Name != "S01E1.mkv" {
		t.Fatalf("PickDefaultVideo = %q, want S01E1.mkv", def.Name)
	}
}

func TestOpenInExternalPlayer_RejectsNonLoopback(t *testing.T) {
	if err := OpenInExternalPlayer("system", "https://example.com/movie.mp4", "Evil"); err == nil {
		t.Fatal("expected non-loopback URL to be rejected")
	}
	if err := OpenInExternalPlayer("system", "http://192.168.1.5:8080/x.mp4", "LAN"); err == nil {
		t.Fatal("expected LAN URL to be rejected")
	}
}

func TestStreamServer_RangeRequestsAndSubtitle(t *testing.T) {
	dir := t.TempDir()
	videoData := bytes.Repeat([]byte("0123456789ABCDEF"), 128) // 2048 bytes
	subData := []byte("1\r\n00:00:00,500 --> 00:00:02,000\r\nHello\r\n")
	if err := os.WriteFile(filepath.Join(dir, "movie.mp4"), videoData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.srt"), subData, 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := &SharedFolderManifest{
		ShareID:   "s1",
		RoomID:    "r1",
		PieceSize: 512,
		Files: []ShareFileEntry{
			{RelPath: "movie.mp4", Size: int64(len(videoData))},
			{RelPath: "movie.srt", Size: int64(len(subData))},
		},
	}
	offsets := computeFileOffsets(manifest.Files)
	svc := &CommunityService{}
	ss := newStreamServer(svc)
	defer ss.Close()
	if err := ss.ensureStarted(); err != nil {
		t.Fatal(err)
	}

	sess := &streamSession{
		token:            "tok123",
		shareID:          "s1",
		roomID:           "r1",
		manifest:         manifest,
		offsets:          offsets,
		videoIdx:         0,
		videoEntry:       manifest.Files[0],
		videoStartOff:    offsets[0],
		fallbackLocalDir: dir,
		subtitles: []streamSubtitleRef{
			{label: "movie", relPath: "movie.srt", fileIdx: 1, fileEntry: manifest.Files[1], startOff: offsets[1]},
		},
		lastAccess: time.Now(),
	}
	ss.mu.Lock()
	ss.sessions[sess.token] = sess
	ss.mu.Unlock()

	client := &http.Client{Timeout: 5 * time.Second}
	// Test Range request in the middle of the file
	req, _ := http.NewRequest(http.MethodGet, ss.baseURL+"/stream/tok123/movie.mp4", nil)
	req.Header.Set("Range", "bytes=100-199")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", resp.StatusCode)
	}
	if !bytes.Equal(body, videoData[100:200]) {
		t.Fatalf("range body mismatch")
	}

	// Test subtitle VTT conversion endpoint
	subResp, err := client.Get(ss.baseURL + "/sub/tok123/0.vtt")
	if err != nil {
		t.Fatal(err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK {
		t.Fatalf("subtitle status = %d, want 200", subResp.StatusCode)
	}
	if !bytes.HasPrefix(subBody, []byte("WEBVTT\n\n")) || !bytes.Contains(subBody, []byte("00:00:00.500 --> 00:00:02.000")) {
		t.Fatalf("unexpected subtitle body: %q", string(subBody))
	}

	// Keep encoding/json referenced only if needed by future tests
	_ = json.Valid
}
