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
	"runtime"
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
	memBufferCapBytesOverride.Store(8 << 20) // force multi-eviction on 32 MiB exFAT seek thrash
	t.Cleanup(func() {
		forceNonSparseForTest.Store(false)
		memBufferCapBytesOverride.Store(0)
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

// 8. Slow disk write backpressure keeps Go heap bounded and keeps Seeder UploadSessionDTO aligned with Downloader progress.
func TestScenarioE2E_WriteBackpressureCapsRAMAndSyncsProgress(t *testing.T) {
	testWriteDelay.Store(int64(40 * time.Millisecond))
	t.Cleanup(func() {
		testWriteDelay.Store(0)
	})

	rootDir := largeTestTempDir(t, "sc-backpressure")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	const fileSize = 16 << 20 // 32 pieces of 512 KiB
	writeScenarioFile(t, filepath.Join(srcDir, "bp_movie.mkv"), fileSize, []byte{0x1A, 0x45, 0xDF, 0xA3})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Backpressure Room")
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
		Title:     "Backpressure Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	runtime.GC()
	var baseMS runtime.MemStats
	runtime.ReadMemStats(&baseMS)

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

	var peakHeapDelta uint64
	var midChecked bool
	waitUntil(t, 60*time.Second, "backpressure download completes", func() bool {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		if ms.HeapAlloc > baseMS.HeapAlloc {
			if delta := ms.HeapAlloc - baseMS.HeapAlloc; delta > peakHeapDelta {
				peakHeapDelta = delta
			}
		}
		r, _ := bobDB.GetDownloadRecord(taskID)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("backpressure download failed: %s", r.ErrorMessage)
		}
		if r != nil && r.Status == string(downloader.StatusCompleted) {
			return true
		}
		if !midChecked {
			for _, ev := range bobDM.GetTasks() {
				if ev.DownloadID == taskID && ev.DownloadedBytes >= 2<<20 && ev.DownloadedBytes <= 12<<20 {
					ups := alice.TransferEngine().GetRoomUploads(roomID)
					if len(ups) > 0 {
						diff := ups[0].UploadedBytes - ev.DownloadedBytes
						if diff < 0 {
							diff = -diff
						}
						t.Logf("mid-flight sync: bob=%d alice=%d diff=%d pieces=%d/%d",
							ev.DownloadedBytes, ups[0].UploadedBytes, diff, ups[0].PiecesServed, ups[0].TotalPieces)
						midChecked = true
					}
				}
			}
		}
		return false
	})

	aliceShare, _ := aliceDB.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)

	// Wait briefly for final completion progress frame to arrive on Alice.
	waitUntil(t, 5*time.Second, "alice upload matches 100%", func() bool {
		ups := alice.TransferEngine().GetRoomUploads(roomID)
		return len(ups) > 0 && ups[0].UploadedBytes == sh.TotalBytes && ups[0].PiecesServed == m.PieceCount
	})

	// Go heap growth must stay strictly bounded (never piling up unbounded copies).
	const maxExpectedHeapDelta = uint64(256 << 20)
	if peakHeapDelta > maxExpectedHeapDelta {
		t.Fatalf("peak HeapAlloc delta too high: %.2f MiB (limit %.2f MiB)",
			float64(peakHeapDelta)/(1<<20), float64(maxExpectedHeapDelta)/(1<<20))
	}
	t.Logf("backpressure OK: peakHeapDelta=%.2f MiB, midChecked=%v", float64(peakHeapDelta)/(1<<20), midChecked)

	rec, _ := bobDB.GetDownloadRecord(taskID)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed: %v", err)
	}
}

// 9. Bob downloads part of a share, pauses, Alice restarts (wiping in-memory upload tracker) ->
// resuming Bob immediately syncs cumulative progress to Alice via swarmMsgPeerProgress.
func TestScenarioE2E_ResumeSyncsSeederUploadProgressAfterRestart(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-ressync")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(dstDir, 0o755)

	const fileSize = 12 << 20 // 24 pieces of 512 KiB
	writeScenarioFile(t, filepath.Join(srcDir, "sync_movie.mkv"), fileSize, []byte{0x1A, 0x45, 0xDF, 0xA3})

	wsURL := startLoopbackSignal(t)
	aliceDir := filepath.Join(rootDir, "alice_cfg")
	bobDir := filepath.Join(rootDir, "bob_cfg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice1, aliceDB1, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	bob, bobDB, bobCfg := openRestartableService(t, bobDir, "Bob", wsURL)
	s := bobCfg.GetSettings()
	s.MaxSpeedKBps = 2000 // ~2 MB/s so we can reliably pause mid-download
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
	room, err := alice1.CreateRoom(CreateRoomRequest{Title: "Resume Sync Room"})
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
		Title:     "Sync Movie",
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

	// Wait until Bob has downloaded at least 3 MiB and then pause before completion.
	waitUntil(t, 30*time.Second, "bob reaches >=3 MiB", func() bool {
		for _, ev := range bobDM.GetTasks() {
			if ev.DownloadID == taskID && ev.DownloadedBytes >= 3<<20 {
				return true
			}
		}
		return false
	})
	if err := bobDM.PauseDownload(taskID); err != nil {
		t.Fatal(err)
	}
	// Remove speed limit so second half finishes quickly.
	s = bobCfg.GetSettings()
	s.MaxSpeedKBps = 0
	_ = bobCfg.SaveSettings(s)
	bobDM.UpdateSpeedLimit(0)

	// Restart Alice completely so her in-memory upload tracker starts empty.
	alice1.Stop()
	_ = aliceDB1.Close()

	alice2, aliceDB2, _ := openRestartableService(t, aliceDir, "Alice", wsURL)
	defer func() { alice2.Stop(); _ = aliceDB2.Close() }()
	alice2.Start(ctx)
	waitUntil(t, 20*time.Second, "alice2 reconnects", func() bool {
		return alice2.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice2.id.PeerID)
	})

	if err := bobDM.ResumeDownload(taskID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 45*time.Second, "bob completes after alice restart", func() bool {
		r, _ := bobDB.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	aliceShare, _ := aliceDB2.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	waitUntil(t, 5*time.Second, "alice2 reports 100% cumulative uploaded bytes and pieces", func() bool {
		ups := alice2.TransferEngine().GetRoomUploads(room.RoomID)
		return len(ups) > 0 && ups[0].UploadedBytes == sh.TotalBytes && ups[0].PiecesServed == m.PieceCount
	})
	ups := alice2.TransferEngine().GetRoomUploads(room.RoomID)
	t.Logf("post-restart seeder synced: uploaded=%d/%d pieces=%d/%d",
		ups[0].UploadedBytes, ups[0].TotalBytes, ups[0].PiecesServed, ups[0].TotalPieces)
}

func TestChoosePieceSizeForShare_VideoCap2MiB(t *testing.T) {
	const (
		kib512 = 512 * 1024
		mib1   = 1024 * 1024
		mib2   = 2 * 1024 * 1024
		mib4   = 4 * 1024 * 1024
		mib8   = 8 * 1024 * 1024
		gib    = int64(1 << 30)
	)
	cases := []struct {
		size    int64
		isVideo bool
		want    int64
	}{
		{500 << 20, true, kib512},
		{2 * gib, true, mib1},
		{4 * gib, true, mib2},
		{14 * gib, true, mib2},
		{30 * gib, true, mib2},
		{100 * gib, true, mib2},
		{14 * gib, false, mib4},
		{40 * gib, false, mib8},
	}
	for _, tc := range cases {
		if got := choosePieceSizeForShare(tc.size, tc.isVideo); got != tc.want {
			t.Fatalf("choosePieceSizeForShare(%d, %v) = %d, want %d", tc.size, tc.isVideo, got, tc.want)
		}
	}
}

// Pure RAM-only streaming: zero files written to Bob's download directory, LRU ring eviction,
// real ffmpeg/ffprobe MKV + tail-moov MP4 playback, WebVTT subtitles, and clean StopVideoStream teardown.
func TestScenarioE2E_PureRAMStream_ZeroDiskWrites_AndFFprobe(t *testing.T) {
	streamOnlyCacheBytesOverride.Store(4 << 20) // tight 4 MiB ring buffer to exercise LRU eviction
	t.Cleanup(func() { streamOnlyCacheBytesOverride.Store(0) })

	rootDir := largeTestTempDir(t, "sc-ramonly")
	srcDir := filepath.Join(rootDir, "src")
	bobDlDir := filepath.Join(rootDir, "bob_dl_empty")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(bobDlDir, 0o755)

	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	mkvPath := filepath.Join(srcDir, "ram_movie.mkv")
	mp4Path := filepath.Join(srcDir, "ram_movie_tailmoov.mp4")
	var mkvSize, mp4Size int64
	if ffmpegPath != "" {
		mkvSize = generateTestVideo(t, ffmpegPath, mkvPath)
		mp4Size = generateTestVideo(t, ffmpegPath, mp4Path)
	} else {
		mkvSize = int64(len(writeScenarioFile(t, mkvPath, 10<<20, []byte{0x1A, 0x45, 0xDF, 0xA3})))
		mp4Size = int64(len(writeScenarioFile(t, mp4Path, 10<<20, []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'})))
	}
	srtData := "1\r\n00:00:00,500 --> 00:00:02,000\r\nRAM Stream Sub\r\n"
	if err := os.WriteFile(filepath.Join(srcDir, "ram_movie.ru.srt"), []byte(srtData), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "RAM Stream Room")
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
		Title:     "RAM Movie Share",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	// No DownloadManager download started — pure RAM-only stream.
	mkvSess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "ram_movie.mkv", "", "")
	if err != nil {
		t.Fatalf("StartVideoStream MKV failed: %v", err)
	}
	if !mkvSess.StreamOnly {
		t.Fatalf("expected StreamOnly=true for MKV session")
	}
	mp4Sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "ram_movie_tailmoov.mp4", "", "")
	if err != nil {
		t.Fatalf("StartVideoStream MP4 failed: %v", err)
	}
	if !mp4Sess.StreamOnly {
		t.Fatalf("expected StreamOnly=true for MP4 session")
	}

	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	head, _, _ := httpFetchRange(t, client, mkvSess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, readFileRange(t, mkvPath, 0, chunk-1)) {
		t.Fatal("RAM-only MKV head mismatch")
	}
	tail, _, _ := httpFetchRange(t, client, mkvSess.StreamURL, mkvSize-chunk, mkvSize-1)
	if !bytes.Equal(tail, readFileRange(t, mkvPath, mkvSize-chunk, mkvSize-1)) {
		t.Fatal("RAM-only MKV tail mismatch")
	}
	midStart := mkvSize / 2
	mid, _, _ := httpFetchRange(t, client, mkvSess.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(mid, readFileRange(t, mkvPath, midStart, midStart+chunk-1)) {
		t.Fatal("RAM-only MKV mid mismatch")
	}

	// Re-fetch head after LRU eviction under tight 4 MiB cache -> must seamlessly re-fetch from seeder.
	headAgain, _, _ := httpFetchRange(t, client, mkvSess.StreamURL, 0, chunk-1)
	if !bytes.Equal(headAgain, readFileRange(t, mkvPath, 0, chunk-1)) {
		t.Fatal("RAM-only MKV re-fetch head mismatch after LRU eviction")
	}

	if len(mkvSess.Subtitles) == 0 {
		t.Fatal("expected subtitle on RAM-only MKV session")
	}
	subResp, err := client.Get(mkvSess.Subtitles[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK || !bytes.Contains(subBody, []byte("RAM Stream Sub")) {
		t.Fatalf("unexpected subtitle body: %q", string(subBody))
	}

	if ffprobePath != "" {
		mkvProbe, d1 := runFFprobeOnURL(t, ffprobePath, mkvSess.StreamURL)
		if len(mkvProbe.Streams) < 2 {
			t.Fatalf("MKV RAM-only ffprobe expected >=2 streams, got %+v", mkvProbe)
		}
		mp4Probe, d2 := runFFprobeOnURL(t, ffprobePath, mp4Sess.StreamURL)
		if len(mp4Probe.Streams) < 2 {
			t.Fatalf("MP4(tail-moov) RAM-only ffprobe expected >=2 streams, got %+v", mp4Probe)
		}
		t.Logf("RAM-only ffprobe OK: MKV=%v MP4=%v (size=%.2f+%.2f MiB)", d1, d2, float64(mkvSize)/(1<<20), float64(mp4Size)/(1<<20))
	}

	// Confirm ZERO files were written to bob's download directory.
	entries, err := os.ReadDir(bobDlDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 files written in RAM-only mode, found %d", len(entries))
	}

	// Stop both sessions -> RAM-only job must be stopped and removed cleanly.
	bob.StopVideoStream(mkvSess.Token)
	if bob.TransferEngine().ActiveJob(sh.ManifestHash) == nil {
		t.Fatal("expected RAM-only job to stay alive while MP4 session is still open")
	}
	bob.StopVideoStream(mp4Sess.Token)
	waitUntil(t, 5*time.Second, "RAM-only job stopped after last session closed", func() bool {
		return bob.TransferEngine().ActiveJob(sh.ManifestHash) == nil
	})
}

// Rapid seeks on a rate-limited seeder send swarmMsgCancelPiece and cancel obsolete pieces on the seeder.
func TestScenarioE2E_CancelPieceOnSeekStopsSeederMidTransmission(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-cancel")
	srcDir := filepath.Join(rootDir, "src")
	_ = os.MkdirAll(srcDir, 0o755)

	const fileSize = 16 << 20
	videoPath := filepath.Join(srcDir, "cancel_seek.mkv")
	data := writeScenarioFile(t, videoPath, fileSize, []byte{0x1A, 0x45, 0xDF, 0xA3})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Cancel Seek Room")
	defer func() {
		bobDM.Shutdown()
		bob.Stop()
		alice.Stop()
		cancel()
		_ = bobDB.Close()
		_ = aliceDB.Close()
	}()

	// Throttle Alice's upload so seeks catch pieces genuinely in-flight/queued on the seeder.
	alice.TransferEngine().UpdateUploadLimit(400)

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    roomID,
		LocalPath: srcDir,
		Title:     "Cancel Seek Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "cancel_seek.mkv", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	// Immediately jump to multiple far-apart offsets to trigger CANCEL frames on initial head+lookahead pieces.
	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(32 * 1024)
	for _, off := range []int64{fileSize - chunk, 10 << 20, 4 << 20} {
		// Short-lived request to fire seek priority and cancel previous window.
		rCtx, rCancel := context.WithTimeout(ctx, 180*time.Millisecond)
		req, _ := http.NewRequestWithContext(rCtx, http.MethodGet, sess.StreamURL, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+chunk-1))
		if resp, err := client.Do(req); err == nil {
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		rCancel()
	}

	// Remove limit and perform a clean final seek verifying exact bytes.
	alice.TransferEngine().UpdateUploadLimit(0)
	finalOff := int64(12 << 20)
	got, _, _ := httpFetchRange(t, client, sess.StreamURL, finalOff, finalOff+chunk-1)
	if !bytes.Equal(got, data[finalOff:finalOff+chunk]) {
		t.Fatal("final seek bytes mismatch after cancel storm")
	}

	waitUntil(t, 5*time.Second, "seeder registered cancelled pieces", func() bool {
		return alice.TransferEngine().cancelledPieces.Load() > 0
	})
	t.Logf("swarmMsgCancelPiece verified: seeder cancelled %d obsolete piece(s)", alice.TransferEngine().cancelledPieces.Load())
}

// Start watching in pure RAM-only mode, then click "Download" mid-playback ->
// DownloadShare seamlessly replaces the streamOnly job while the SAME StreamURL continues working.
func TestScenarioE2E_UpgradeRAMStreamToFullDiskDownloadSeamlessly(t *testing.T) {
	rootDir := largeTestTempDir(t, "sc-upgrade")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	const fileSize = 10 << 20
	videoPath := filepath.Join(srcDir, "upgrade.mkv")
	data := writeScenarioFile(t, videoPath, fileSize, []byte{0x1A, 0x45, 0xDF, 0xA3})

	ctx, cancel, _, _, _, alice, aliceDB, bob, bobDB, bobDM, roomID := setupTwoPeerRoom(t, rootDir, "Upgrade Room")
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
		Title:     "Upgrade Movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	// 1. Start pure RAM-only stream.
	sess, err := bob.StartVideoStream(ctx, roomID, sh.ShareID, "upgrade.mkv", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)
	if !sess.StreamOnly {
		t.Fatal("expected initial session to be StreamOnly=true")
	}

	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	head, _, _ := httpFetchRange(t, client, sess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, data[:chunk]) {
		t.Fatal("initial RAM-only head mismatch")
	}

	// 2. Upgrade to full disk download mid-session using DownloadManager.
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

	// 3. Same StreamURL must serve mid & tail cleanly during/after upgrade.
	midStart := int64(fileSize / 2)
	mid, _, _ := httpFetchRange(t, client, sess.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(mid, data[midStart:midStart+chunk]) {
		t.Fatal("upgraded stream mid mismatch")
	}

	waitUntil(t, 45*time.Second, "upgraded disk download completes", func() bool {
		r, _ := bobDB.GetDownloadRecord(taskID)
		if r != nil && r.Status == string(downloader.StatusFailed) {
			t.Fatalf("upgraded download failed: %s", r.ErrorMessage)
		}
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})

	// 4. After completion, same StreamURL reads seamlessly from finished file on disk.
	postTail, _, _ := httpFetchRange(t, client, sess.StreamURL, fileSize-chunk, fileSize-1)
	if !bytes.Equal(postTail, data[fileSize-chunk:]) {
		t.Fatal("post-upgrade local disk tail mismatch")
	}

	rec, _ := bobDB.GetDownloadRecord(taskID)
	aliceShare, _ := aliceDB.GetCommunityShare(sh.ShareID)
	var m SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &m)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &m); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed after upgrade: %v", err)
	}
}
