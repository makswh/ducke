package community

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

func writeScenarioFile(t *testing.T, path string, size int, magic []byte) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	if len(magic) > 0 && len(magic) <= len(buf) {
		copy(buf[:len(magic)], magic)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf
}

func setupTwoPeerRoom(t *testing.T, rootDir, title string) (
	ctx context.Context,
	cancel context.CancelFunc,
	wsURL string,
	aliceDir, bobDir string,
	alice *CommunityService,
	aliceDB *database.Database,
	bob *CommunityService,
	bobDB *database.Database,
	bobDM *downloader.DownloadManager,
	roomID string,
) {
	t.Helper()
	wsURL = startLoopbackSignal(t)
	ctx, cancel = context.WithCancel(context.Background())
	aliceDir = filepath.Join(rootDir, "alice_cfg")
	bobDir = filepath.Join(rootDir, "bob_cfg")
	a, aDB, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	b, bDB, bCfg := openRestartableService(t, bobDir, "Bob", wsURL)
	dm := downloader.NewDownloadManager(bDB, bCfg, func(downloader.DownloadProgressEvent) {})
	dm.SetP2PEngine(b.TransferEngine())
	a.Start(ctx)
	b.Start(ctx)

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := a.signal.State()
		sb, _, _, _ := b.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := a.CreateRoom(CreateRoomRequest{Title: title})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := a.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "direct WebRTC mesh", func() bool {
		return a.mesh.IsPeerConnected(b.id.PeerID) && b.mesh.IsPeerConnected(a.id.PeerID)
	})

	return ctx, cancel, wsURL, aliceDir, bobDir, a, aDB, b, bDB, dm, room.RoomID
}

// 1. Multi-episode playlist, sample skip, natural sorting, episode switch, and 4 concurrent Range requests + HEAD + VTT.
func TestScenarioE2E_MultiEpisodeSwitchAndConcurrentRanges(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-multiep")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	mp4Magic := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}
	writeScenarioFile(t, filepath.Join(srcDir, "sample_trailer.mp4"), 512*1024, mp4Magic)
	e01Data := writeScenarioFile(t, filepath.Join(srcDir, "Season1", "Show.S01E01.mp4"), 3<<20, mp4Magic)
	writeScenarioFile(t, filepath.Join(srcDir, "Season1", "Show.S01E02.mp4"), 3<<20, mp4Magic)
	e10Data := writeScenarioFile(t, filepath.Join(srcDir, "Season1", "Show.S01E10.mp4"), 3<<20, mp4Magic)

	srtE01 := "1\n00:00:01,000 --> 00:00:02,500\nСерия 1\n"
	srtE10 := "1\n00:00:02,000 --> 00:00:04,000\nСерия 10\n"
	if err := os.WriteFile(filepath.Join(srcDir, "Season1", "Show.S01E01.ru.srt"), []byte(srtE01), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "Season1", "Show.S01E10.ru.srt"), []byte(srtE10), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "MultiEp Room")
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		alice.Stop()
		cancel()
		_ = bobDB.Close()
		_ = aliceDB.Close()
	}()

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    roomID,
		LocalPath: srcDir,
		Title:     "Show Season 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default video must skip sample_trailer.mp4 and pick Show.S01E01.mp4.
	s1, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "", taskID, dstDir)
	if err != nil {
		t.Fatalf("StartVideoStream default failed: %v", err)
	}
	defer bob.StopVideoStream(s1.Token)

	if s1.RelPath != "Season1/Show.S01E01.mp4" {
		t.Fatalf("expected default video Season1/Show.S01E01.mp4, got %s", s1.RelPath)
	}
	wantOrder := []string{
		"sample_trailer.mp4",
		"Season1/Show.S01E01.mp4",
		"Season1/Show.S01E02.mp4",
		"Season1/Show.S01E10.mp4",
	}
	if len(s1.Videos) != len(wantOrder) {
		t.Fatalf("expected %d videos, got %d (%+v)", len(wantOrder), len(s1.Videos), s1.Videos)
	}
	for i, w := range wantOrder {
		if s1.Videos[i].RelPath != w {
			t.Fatalf("playlist[%d] = %s, want %s", i, s1.Videos[i].RelPath, w)
		}
	}

	// Immediately switch to episode 10 while E01 is downloading.
	s10, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "Season1/Show.S01E10.mp4", taskID, dstDir)
	if err != nil {
		t.Fatalf("StartVideoStream E10 failed: %v", err)
	}
	defer bob.StopVideoStream(s10.Token)

	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	type rangeReq struct {
		url   string
		data  []byte
		start int64
		end   int64
		label string
	}
	reqs := []rangeReq{
		{s1.StreamURL, e01Data, 0, chunk - 1, "e01-head"},
		{s1.StreamURL, e01Data, int64(len(e01Data)) - chunk, int64(len(e01Data)) - 1, "e01-tail"},
		{s10.StreamURL, e10Data, int64(len(e10Data)) / 2, int64(len(e10Data))/2 + chunk - 1, "e10-mid"},
		{s10.StreamURL, e10Data, int64(len(e10Data)) - chunk, int64(len(e10Data)) - 1, "e10-tail"},
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(reqs)+2)
	for _, rr := range reqs {
		rr := rr
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, _, _ := httpFetchRange(t, client, rr.url, rr.start, rr.end)
			if !bytes.Equal(got, rr.data[rr.start:rr.end+1]) {
				errCh <- fmt.Errorf("%s bytes mismatch", rr.label)
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		headReq, _ := http.NewRequest(http.MethodHead, s10.StreamURL, nil)
		resp, err := client.Do(headReq)
		if err != nil {
			errCh <- fmt.Errorf("HEAD e10 failed: %w", err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(e10Data)) {
			errCh <- fmt.Errorf("HEAD e10 status=%d len=%d want=%d", resp.StatusCode, resp.ContentLength, len(e10Data))
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if len(s10.Subtitles) == 0 {
			errCh <- fmt.Errorf("expected subtitle for E10")
			return
		}
		resp, err := client.Get(s10.Subtitles[0].URL)
		if err != nil {
			errCh <- fmt.Errorf("subtitle E10 fetch failed: %w", err)
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !bytes.Contains(b, []byte("WEBVTT")) || !bytes.Contains(b, []byte("Серия 10")) {
			errCh <- fmt.Errorf("unexpected E10 subtitle status=%d body=%q", resp.StatusCode, string(b))
		}
	}()

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}

	waitUntil(t, 60*time.Second, "multi-episode download completes", func() bool {
		r, _ := bob.db.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bob.db.GetDownloadRecord(taskID)
	aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed: %v", err)
	}
}

// 2. Stream -> pause -> full Bob restart -> resume stream -> complete -> seamless local disk transition on same URL.
func TestScenarioE2E_StreamPauseRestartResumeAndLocalTransition(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-restart-stream")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	videoPath := filepath.Join(srcDir, "movie.mkv")
	var videoSize int64
	if ffmpegPath != "" {
		videoSize = generateTestVideo(t, ffmpegPath, videoPath)
	} else {
		data := writeScenarioFile(t, videoPath, 8<<20, []byte{0x1A, 0x45, 0xDF, 0xA3})
		videoSize = int64(len(data))
	}

	wsURL := startLoopbackSignal(t)
	aliceDir := filepath.Join(rootDir, "alice_cfg")
	bobDir := filepath.Join(rootDir, "bob_cfg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice, aliceDB, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	defer func() { alice.Stop(); _ = aliceDB.Close() }()
	bob1, bobDB1, bobCfg1 := openRestartableService(t, bobDir, "Bob", wsURL)
	bobDM1 := downloader.NewDownloadManager(bobDB1, bobCfg1, func(downloader.DownloadProgressEvent) {})
	bobDM1.SetP2PEngine(bob1.TransferEngine())
	alice.Start(ctx)
	bob1.Start(ctx)

	waitUntil(t, 10*time.Second, "signal connected (s1)", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob1.signal.State()
		return sa == StateConnected && sb == StateConnected
	})
	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Restart Stream Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob1.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected (s1)", func() bool {
		return alice.mesh.IsPeerConnected(bob1.id.PeerID) && bob1.mesh.IsPeerConnected(alice.id.PeerID)
	})

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Restart Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob1 sees share", func() bool {
		rec, _ := bob1.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	taskID, err := bobDM1.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	s1, err := bob1.StartVideoStream(ctx, room.RoomID, sh.ShareID, "movie.mkv", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	head1, _, _ := httpFetchRange(t, client, s1.StreamURL, 0, chunk-1)
	if !bytes.Equal(head1, readFileRange(t, videoPath, 0, chunk-1)) {
		t.Fatal("session 1 head bytes mismatch")
	}
	_ = bobDM1.PauseDownload(taskID)
	bob1.StopVideoStream(s1.Token)
	bobDM1.Shutdown()
	bob1.Stop()
	_ = bobDB1.Close()

	// Session 2: reopen Bob, reconnect, re-call StartP2PDownload (resumes restored task) + StartVideoStream.
	bob2, bobDB2, bobCfg2 := openRestartableService(t, bobDir, "Bob", wsURL)
	defer func() { bob2.Stop(); _ = bobDB2.Close() }()
	bobDM2 := downloader.NewDownloadManager(bobDB2, bobCfg2, func(downloader.DownloadProgressEvent) {})
	defer bobDM2.Shutdown()
	bobDM2.SetP2PEngine(bob2.TransferEngine())
	bob2.Start(ctx)

	waitUntil(t, 15*time.Second, "mesh reconnected (s2)", func() bool {
		return alice.mesh.IsPeerConnected(bob2.id.PeerID) && bob2.mesh.IsPeerConnected(alice.id.PeerID)
	})

	taskID2, err := bobDM2.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatalf("StartP2PDownload resume failed: %v", err)
	}
	if taskID2 != taskID {
		t.Fatalf("expected resumed task %s, got %s", taskID, taskID2)
	}

	s2, err := bob2.StartVideoStream(ctx, room.RoomID, sh.ShareID, "movie.mkv", taskID2, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob2.StopVideoStream(s2.Token)

	midStart := videoSize / 2
	mid2, _, _ := httpFetchRange(t, client, s2.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(mid2, readFileRange(t, videoPath, midStart, midStart+chunk-1)) {
		t.Fatal("session 2 mid bytes mismatch")
	}
	tail2, _, _ := httpFetchRange(t, client, s2.StreamURL, videoSize-chunk, videoSize-1)
	if !bytes.Equal(tail2, readFileRange(t, videoPath, videoSize-chunk, videoSize-1)) {
		t.Fatal("session 2 tail bytes mismatch")
	}

	if ffprobePath != "" {
		probe, dur := runFFprobeOnURL(t, ffprobePath, s2.StreamURL)
		if len(probe.Streams) < 2 {
			t.Fatalf("ffprobe expected >=2 streams after restart, got %+v", probe)
		}
		t.Logf("resumed stream ffprobe OK in %v", dur)
	}

	waitUntil(t, 60*time.Second, "download completes after restart", func() bool {
		r, _ := bobDB2.GetDownloadRecord(taskID2)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("download failed after restart: %s", r.ErrorMessage)
		}
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	waitUntil(t, 5*time.Second, "ActiveJob cleared on completion", func() bool {
		return bob2.TransferEngine().ActiveJob(sh.ManifestHash) == nil
	})

	// Same stream URL must now read seamlessly from the finished local file on disk.
	postHead, _, _ := httpFetchRange(t, client, s2.StreamURL, 0, chunk-1)
	if !bytes.Equal(postHead, readFileRange(t, videoPath, 0, chunk-1)) {
		t.Fatal("post-completion local transition head mismatch")
	}
	postMid, _, _ := httpFetchRange(t, client, s2.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(postMid, readFileRange(t, videoPath, midStart, midStart+chunk-1)) {
		t.Fatal("post-completion local transition mid mismatch")
	}
}

// 3. Seeder disconnects mid-stream and reconnects -> Bob recovers automatically without failing.
func TestScenarioE2E_SeederDisconnectAndReconnectMidStream(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-reconnect")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	videoPath := filepath.Join(srcDir, "reconnect_movie.mkv")
	data := writeScenarioFile(t, videoPath, 10<<20, []byte{0x1A, 0x45, 0xDF, 0xA3})

	wsURL := startLoopbackSignal(t)
	aliceDir := filepath.Join(rootDir, "alice_cfg")
	bobDir := filepath.Join(rootDir, "bob_cfg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice1, aliceDB1, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	bob, bobDB, bobCfg := openRestartableService(t, bobDir, "Bob", wsURL)
	// Throttle download speed slightly so the transfer is genuinely mid-flight when Alice drops.
	s := bobCfg.GetSettings()
	s.MaxSpeedKBps = 1500
	_ = bobCfg.SaveSettings(s)
	bobDM := downloader.NewDownloadManager(bobDB, bobCfg, func(downloader.DownloadProgressEvent) {})
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		_ = bobDB.Close()
	}()
	bobDM.SetP2PEngine(bob.TransferEngine())
	alice1.Start(ctx)
	bob.Start(ctx)

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice1.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})
	room, err := alice1.CreateRoom(CreateRoomRequest{Title: "Reconnect Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice1.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice1.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice1.id.PeerID)
	})

	sh, err := alice1.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Reconnect Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "reconnect_movie.mkv", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	head, _, _ := httpFetchRange(t, client, sess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, data[:chunk]) {
		t.Fatal("initial head mismatch")
	}

	// Disconnect Alice mid-download.
	alice1.Stop()
	_ = aliceDB1.Close()
	time.Sleep(1500 * time.Millisecond)

	// Reconnect Alice from the same DB/identity directory.
	alice2, aliceDB2, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	defer func() { alice2.Stop(); _ = aliceDB2.Close() }()
	alice2.Start(ctx)
	waitUntil(t, 20*time.Second, "alice2 reconnects to bob", func() bool {
		return alice2.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice2.id.PeerID)
	})

	// Bob must automatically rediscover Alice and finish cleanly.
	tailStart := int64(len(data)) - chunk
	tail, _, _ := httpFetchRange(t, client, sess.StreamURL, tailStart, int64(len(data))-1)
	if !bytes.Equal(tail, data[tailStart:]) {
		t.Fatal("post-reconnect tail mismatch")
	}

	waitUntil(t, 60*time.Second, "download finishes after seeder reconnect", func() bool {
		r, _ := bobDB.GetDownloadRecord(taskID)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("download failed during reconnect: %s", r.ErrorMessage)
		}
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bobDB.GetDownloadRecord(taskID)
	aliceShare, _ := aliceDB2.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed after reconnect: %v", err)
	}
}

// 4. Three-peer swarm: Alice seeds, Charlie downloads and re-seeds, Bob downloads while Alice drops -> completes from Charlie.
func TestScenarioE2E_MultiSeederSwarmWithOneSeederDropping(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-swarm3")
	srcDir := filepath.Join(rootDir, "src")
	charlieDst := filepath.Join(rootDir, "charlie_dl")
	bobDst := filepath.Join(rootDir, "bob_dl")
	_ = os.MkdirAll(charlieDst, 0o755)
	_ = os.MkdirAll(bobDst, 0o755)

	writeScenarioFile(t, filepath.Join(srcDir, "a.bin"), 3<<20, nil)
	writeScenarioFile(t, filepath.Join(srcDir, "b.bin"), 3<<20, nil)
	writeScenarioFile(t, filepath.Join(srcDir, "c.bin"), 2<<20, nil)

	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice, aliceDB, _ := openRestartableService(t, filepath.Join(rootDir, "alice_cfg"), "Alice", wsURL)
	charlie, charlieDB, charlieCfg := openRestartableService(t, filepath.Join(rootDir, "charlie_cfg"), "Charlie", wsURL)
	bob, bobDB, bobCfg := openRestartableService(t, filepath.Join(rootDir, "bob_cfg"), "Bob", wsURL)

	charlieDM := downloader.NewDownloadManager(charlieDB, charlieCfg, func(downloader.DownloadProgressEvent) {})
	charlieDM.SetP2PEngine(charlie.TransferEngine())
	bobDM := downloader.NewDownloadManager(bobDB, bobCfg, func(downloader.DownloadProgressEvent) {})
	bobDM.SetP2PEngine(bob.TransferEngine())
	defer func() {
		bobDM.Shutdown()
		charlieDM.Shutdown()
		bob.Stop()
		charlie.Stop()
		_ = bobDB.Close()
		_ = charlieDB.Close()
	}()

	alice.Start(ctx)
	charlie.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 10*time.Second, "all 3 peers on signal", func() bool {
		s1, _, _, _ := alice.signal.State()
		s2, _, _, _ := charlie.signal.State()
		s3, _, _, _ := bob.signal.State()
		return s1 == StateConnected && s2 == StateConnected && s3 == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Swarm3 Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := charlie.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 20*time.Second, "full 3-peer mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(charlie.id.PeerID) &&
			alice.mesh.IsPeerConnected(bob.id.PeerID) &&
			charlie.mesh.IsPeerConnected(bob.id.PeerID)
	})

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Swarm3 Bundle",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "charlie and bob see share", func() bool {
		rc, _ := charlie.db.GetCommunityShare(sh.ShareID)
		rb, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rc != nil && rb != nil
	})

	// Charlie downloads fully and begins re-seeding.
	cTask, err := charlieDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      charlieDst,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 60*time.Second, "charlie finishes download", func() bool {
		r, _ := charlieDB.GetDownloadRecord(cTask)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})

	aliceShare, _ := aliceDB.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)

	// Bob starts downloading, then Alice drops — Bob must complete from Charlie alone.
	bTask, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       room.RoomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      bobDst,
	})
	if err != nil {
		t.Fatal(err)
	}
	alice.Stop()
	_ = aliceDB.Close()

	waitUntil(t, 60*time.Second, "bob completes from charlie alone", func() bool {
		r, _ := bobDB.GetDownloadRecord(bTask)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("bob failed after alice dropped: %s", r.ErrorMessage)
		}
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	bRec, _ := bobDB.GetDownloadRecord(bTask)
	if err := VerifyFolderMatchesManifest(bRec.LocalPath, &m); err != nil {
		t.Fatalf("bob VerifyFolderMatchesManifest failed: %v", err)
	}
}

// 5. Non-sparse (exFAT sim) 32 MiB file with rapid concurrent seeks exceeding memPieces capacity (24 * 512 KiB = 12 MiB).
func TestScenarioE2E_NonSparseEvictionThrashWithActiveSeeks(t *testing.T) {
	forceNonSparseForTest.Store(true)
	t.Cleanup(func() {
		forceNonSparseForTest.Store(false)
	})

	rootDir := largeTestTempDir(t, "sc-evict-thrash")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	const fileSize = 32 << 20
	data := writeScenarioFile(t, filepath.Join(srcDir, "thrash.mkv"), fileSize, []byte{0x1A, 0x45, 0xDF, 0xA3})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Evict Thrash Room")
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		alice.Stop()
		cancel()
		_ = bobDB.Close()
		_ = aliceDB.Close()
	}()

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    roomID,
		LocalPath: srcDir,
		Title:     "Evict Thrash Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "thrash.mkv", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	// 16 distinct offsets in upper half (18 MiB..31.9 MiB) -> forces memPieces evictions & LRU hits.
	offsets := make([]int64, 0, 16)
	for off := int64(18 << 20); off < int64(fileSize-128*1024); off += int64(900 * 1024) {
		offsets = append(offsets, off)
	}
	const chunk = int64(64 * 1024)
	client := &http.Client{Timeout: 60 * time.Second}

	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for worker := 0; worker < 2; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := worker; i < len(offsets); i += 2 {
				start := offsets[i]
				got, _, _ := httpFetchRange(t, client, sess.StreamURL, start, start+chunk-1)
				if !bytes.Equal(got, data[start:start+chunk]) {
					errCh <- fmt.Errorf("thrash seek offset %d mismatch", start)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}

	waitUntil(t, 90*time.Second, "non-sparse thrash download completes", func() bool {
		r, _ := bobDB.GetDownloadRecord(taskID)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("thrash download failed: %s", r.ErrorMessage)
		}
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bobDB.GetDownloadRecord(taskID)
	aliceShare, _ := aliceDB.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed: %v", err)
	}
}

// 6. Stream server security headers, Host/Origin checks, unknown token 404, and StopVideoStream keeping download alive.
func TestScenarioE2E_StreamSecurityAndSessionLifecycle(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-sec")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	data := writeScenarioFile(t, filepath.Join(srcDir, "sec.mp4"), 2<<20, []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Sec Room")
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		alice.Stop()
		cancel()
		_ = bobDB.Close()
		_ = aliceDB.Close()
	}()

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    roomID,
		LocalPath: srcDir,
		Title:     "Sec Video",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})
	taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "sec.mp4", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 30 * time.Second}

	// Forged Host -> 403
	reqHost, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
	reqHost.Host = "evil.example:9999"
	respHost, err := client.Do(reqHost)
	if err != nil {
		t.Fatal(err)
	}
	respHost.Body.Close()
	if respHost.StatusCode != http.StatusForbidden {
		t.Fatalf("forged Host status = %d, want 403", respHost.StatusCode)
	}

	// Disallowed Origin -> 403
	reqBadOrig, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
	reqBadOrig.Header.Set("Origin", "https://evil.example")
	respBadOrig, err := client.Do(reqBadOrig)
	if err != nil {
		t.Fatal(err)
	}
	respBadOrig.Body.Close()
	if respBadOrig.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed Origin status = %d, want 403", respBadOrig.StatusCode)
	}

	// Allowed Origin -> 206 + ACAO + nosniff
	reqGoodOrig, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
	reqGoodOrig.Header.Set("Origin", "http://wails.localhost:9245")
	reqGoodOrig.Header.Set("Range", "bytes=0-1023")
	respGoodOrig, err := client.Do(reqGoodOrig)
	if err != nil {
		t.Fatal(err)
	}
	bodyGood, _ := io.ReadAll(respGoodOrig.Body)
	respGoodOrig.Body.Close()
	if respGoodOrig.StatusCode != http.StatusPartialContent {
		t.Fatalf("allowed Origin status = %d, want 206", respGoodOrig.StatusCode)
	}
	if respGoodOrig.Header.Get("Access-Control-Allow-Origin") != "http://wails.localhost:9245" {
		t.Fatalf("missing/wrong ACAO: %q", respGoodOrig.Header.Get("Access-Control-Allow-Origin"))
	}
	if respGoodOrig.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if !bytes.Equal(bodyGood, data[:1024]) {
		t.Fatal("allowed Origin bytes mismatch")
	}

	// HEAD -> 200 + Accept-Ranges: bytes + Content-Length
	reqHead, _ := http.NewRequest(http.MethodHead, sess.StreamURL, nil)
	respHead, err := client.Do(reqHead)
	if err != nil {
		t.Fatal(err)
	}
	respHead.Body.Close()
	if respHead.StatusCode != http.StatusOK || respHead.Header.Get("Accept-Ranges") != "bytes" || respHead.ContentLength != int64(len(data)) {
		t.Fatalf("HEAD unexpected: status=%d accept-ranges=%q len=%d", respHead.StatusCode, respHead.Header.Get("Accept-Ranges"), respHead.ContentLength)
	}

	// Unknown token -> 404
	ss := bob.ensureStreamServer()
	resp404, err := client.Get(ss.baseURL + "/stream/doesnotexisttoken/video.mp4")
	if err != nil {
		t.Fatal(err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown token status = %d, want 404", resp404.StatusCode)
	}

	// StopVideoStream invalidates URL (404) without interrupting background download.
	bob.StopVideoStream(sess.Token)
	respStopped, err := client.Get(sess.StreamURL)
	if err != nil {
		t.Fatal(err)
	}
	respStopped.Body.Close()
	if respStopped.StatusCode != http.StatusNotFound {
		t.Fatalf("stopped token status = %d, want 404", respStopped.StatusCode)
	}

	waitUntil(t, 45*time.Second, "background download finishes after StopVideoStream", func() bool {
		r, _ := bobDB.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
}

// 7. Share was fully downloaded (LocalPath set in DB), folder deleted from disk -> fresh download + stream recovers.
func TestScenarioE2E_DeletedLocalFolderRecovery(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-delrec")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	data := writeScenarioFile(t, filepath.Join(srcDir, "recover.mkv"), 3<<20, []byte{0x1A, 0x45, 0xDF, 0xA3})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Recover Room")
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		alice.Stop()
		cancel()
		_ = bobDB.Close()
		_ = aliceDB.Close()
	}()

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    roomID,
		LocalPath: srcDir,
		Title:     "Recover Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	t1, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 45*time.Second, "initial download completes", func() bool {
		r, _ := bobDB.GetDownloadRecord(t1)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec1, _ := bobDB.GetDownloadRecord(t1)
	if err := os.RemoveAll(rec1.LocalPath); err != nil {
		t.Fatal(err)
	}

	// Re-download and stream into the recovered folder while DB still remembers old LocalPath.
	t2, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      sh.ShareID,
		ManifestHash: sh.ManifestHash,
		Title:        sh.Title,
		TotalBytes:   sh.TotalBytes,
		FileCount:    sh.FileCount,
		DestDir:      dstDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "recover.mkv", t2, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	client := &http.Client{Timeout: 45 * time.Second}
	got, _, _ := httpFetchRange(t, client, sess.StreamURL, 0, 64*1024-1)
	if !bytes.Equal(got, data[:64*1024]) {
		t.Fatal("recovered stream head mismatch")
	}

	waitUntil(t, 45*time.Second, "recovery download completes", func() bool {
		r, _ := bobDB.GetDownloadRecord(t2)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	aliceShare, _ := aliceDB.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	rec2, _ := bobDB.GetDownloadRecord(t2)
	if err := VerifyFolderMatchesManifest(rec2.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed after recovery: %v", err)
	}
}
