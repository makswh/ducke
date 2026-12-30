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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gamevault/pkg/downloader"
)

func largeTestTempDir(t *testing.T, prefix string) string {
	t.Helper()
	base := ""
	if runtime.GOOS == "windows" {
		if st, err := os.Stat(`D:\`); err == nil && st.IsDir() {
			base = `D:\`
		}
	}
	dir, err := os.MkdirTemp(base, "ducke-real-test-"+prefix+"-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return dir
}

func findMediaTool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		candidate := filepath.Join(`D:\_Pyth\WebDlna\ff\bin`, name+".exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func generateTestVideo(t *testing.T, ffmpegPath, outPath string, extraArgs ...string) int64 {
	t.Helper()
	// Generate ~12-16 MB of incompressible high-entropy noise + audio so pieces are realistic.
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=12",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=12",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k",
	}
	args = append(args, extraArgs...)
	args = append(args, outPath)
	cmd := exec.Command(ffmpegPath, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg failed for %s: %v\n%s", filepath.Base(outPath), err, string(out))
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat %s failed: %v", outPath, err)
	}
	if info.Size() < 2<<20 {
		t.Fatalf("generated video %s too small: %d bytes", filepath.Base(outPath), info.Size())
	}
	return info.Size()
}

type ffprobeResult struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		Size       string `json:"size"`
	} `json:"format"`
}

func runFFprobeOnURL(t *testing.T, ffprobePath, streamURL string) (ffprobeResult, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	start := time.Now()
	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		streamURL,
	)
	out, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ffprobe failed after %v on %s: %v\n%s", elapsed, streamURL, err, string(out))
	}
	var res ffprobeResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("ffprobe json parse failed: %v\nraw: %s", err, string(out))
	}
	return res, elapsed
}

func httpFetchRange(t *testing.T, client *http.Client, url string, start, end int64) ([]byte, time.Duration, string) {
	t.Helper()
	t0 := time.Now()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("HTTP Range %d-%d failed: %v", start, end, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("HTTP Range %d-%d read body failed: %v", start, end, err)
	}
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("HTTP Range %d-%d status = %d, want 206 (body=%q)", start, end, resp.StatusCode, string(body))
	}
	wantLen := end - start + 1
	if int64(len(body)) != wantLen {
		t.Fatalf("HTTP Range %d-%d len = %d, want %d", start, end, len(body), wantLen)
	}
	return body, elapsed, resp.Header.Get("Content-Type")
}

func readFileRange(t *testing.T, path string, start, end int64) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	buf := make([]byte, end-start+1)
	if _, err := f.ReadAt(buf, start); err != nil {
		t.Fatalf("ReadAt %d failed: %v", start, err)
	}
	return buf
}

func TestStreamE2E_RealMKVAndMP4_WithFFprobe(t *testing.T) {
	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	if ffmpegPath == "" || ffprobePath == "" {
		t.Skip("ffmpeg/ffprobe not found")
	}

	rootDir := largeTestTempDir(t, "mkv-mp4")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	mkvPath := filepath.Join(srcDir, "sample_movie.mkv")
	mp4Path := filepath.Join(srcDir, "sample_movie_tailmoov.mp4")
	srtPath := filepath.Join(srcDir, "sample_movie.ru.srt")

	mkvSize := generateTestVideo(t, ffmpegPath, mkvPath)
	mp4Size := generateTestVideo(t, ffmpegPath, mp4Path) // no +faststart -> moov atom at tail!
	srtData := "1\r\n00:00:00,500 --> 00:00:03,000\r\nПроверка субтитров\r\n"
	if err := os.WriteFile(srtPath, []byte(srtData), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("generated real MKV=%.2f MiB, MP4(tail-moov)=%.2f MiB", float64(mkvSize)/(1<<20), float64(mp4Size)/(1<<20))

	sigURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "StreamAlice", sigURL)
	bob := makeTestService(t, "StreamBob", sigURL)
	defer alice.Stop()
	defer bob.Stop()

	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	alice.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 10*time.Second, "alice & bob connected to loopback signal", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Stream E2E Room", Description: "Real video streaming test"})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "direct WebRTC mesh between Alice and Bob", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Real Video Share",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share announce", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	// Start progressive download & streaming session concurrently, mirroring App.StartCommunityVideoStream.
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

	mkvSess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "sample_movie.mkv", taskID, dstDir)
	if err != nil {
		t.Fatalf("StartVideoStream MKV failed: %v", err)
	}
	defer bob.StopVideoStream(mkvSess.Token)

	mp4Sess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "sample_movie_tailmoov.mp4", taskID, dstDir)
	if err != nil {
		t.Fatalf("StartVideoStream MP4 failed: %v", err)
	}
	defer bob.StopVideoStream(mp4Sess.Token)

	if len(mkvSess.Subtitles) == 0 {
		t.Fatalf("expected external .srt subtitle detected for MKV, got none")
	}

	client := &http.Client{Timeout: 45 * time.Second}

	// Verify real concurrent Range requests (head + tail + mid) while downloading.
	const chunk = int64(64 * 1024)
	head, headDur, mkvCT := httpFetchRange(t, client, mkvSess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, readFileRange(t, mkvPath, 0, chunk-1)) {
		t.Fatal("MKV head range bytes mismatch")
	}
	if !bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		t.Fatalf("MKV head missing EBML magic: %x", head[:4])
	}
	tailStart := mkvSize - chunk
	tail, tailDur, _ := httpFetchRange(t, client, mkvSess.StreamURL, tailStart, mkvSize-1)
	if !bytes.Equal(tail, readFileRange(t, mkvPath, tailStart, mkvSize-1)) {
		t.Fatal("MKV tail range bytes mismatch")
	}
	midStart := mkvSize / 2
	mid, midDur, _ := httpFetchRange(t, client, mkvSess.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(mid, readFileRange(t, mkvPath, midStart, midStart+chunk-1)) {
		t.Fatal("MKV mid range bytes mismatch")
	}
	t.Logf("MKV live Range 206 OK (ct=%s): head=%v tail=%v mid=%v", mkvCT, headDur, tailDur, midDur)

	// Verify subtitle VTT endpoint live.
	subResp, err := client.Get(mkvSess.Subtitles[0].URL)
	if err != nil {
		t.Fatalf("subtitle fetch failed: %v", err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK || !bytes.Contains(subBody, []byte("WEBVTT")) || !bytes.Contains(subBody, []byte("00:00:00.500 --> 00:00:03.000")) {
		t.Fatalf("unexpected subtitle response status=%d body=%q", subResp.StatusCode, string(subBody))
	}
	t.Logf("MKV subtitle WebVTT OK (%d bytes)", len(subBody))

	// Run real ffprobe against both live MKV and tail-moov MP4 loopback streams.
	mkvProbe, mkvProbeDur := runFFprobeOnURL(t, ffprobePath, mkvSess.StreamURL)
	if len(mkvProbe.Streams) < 2 {
		t.Fatalf("MKV ffprobe expected >=2 streams, got %+v", mkvProbe)
	}
	t.Logf("MKV ffprobe OK in %v: format=%s dur=%s streams=%+v", mkvProbeDur, mkvProbe.Format.FormatName, mkvProbe.Format.Duration, mkvProbe.Streams)

	mp4Probe, mp4ProbeDur := runFFprobeOnURL(t, ffprobePath, mp4Sess.StreamURL)
	if len(mp4Probe.Streams) < 2 {
		t.Fatalf("MP4 ffprobe expected >=2 streams, got %+v", mp4Probe)
	}
	t.Logf("MP4(tail-moov) ffprobe OK in %v: format=%s dur=%s streams=%+v", mp4ProbeDur, mp4Probe.Format.FormatName, mp4Probe.Format.Duration, mp4Probe.Streams)

	// Wait for full download completion and verify BLAKE3 manifest integrity.
	tWait := time.Now()
	waitUntil(t, 90*time.Second, "bob DownloadManager finishes real video share", func() bool {
		r, _ := bob.db.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bob.db.GetDownloadRecord(taskID)
	aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
	var fullManifest SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &fullManifest)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &fullManifest); err != nil {
		t.Fatalf("final BLAKE3 verification failed: %v", err)
	}
	mb := float64(fullManifest.TotalBytes) / (1 << 20)
	t.Logf("Full P2P share verified (BLAKE3 OK): %.2f MiB, post-probe wait=%v", mb, time.Since(tWait))
}

func TestStreamE2E_NonSparseExFAT_LargeGapAndMemPieces(t *testing.T) {
	forceNonSparseForTest.Store(true)
	t.Cleanup(func() {
		forceNonSparseForTest.Store(false)
	})

	rootDir := largeTestTempDir(t, "nonsparse")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	const fileSize = int64(28 << 20) // 28 MiB > 16 MiB nonSparseMaxGapBytes
	srcFile := filepath.Join(srcDir, "exfat_movie.mkv")
	data := make([]byte, fileSize)
	_, _ = rand.Read(data)
	copy(data[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) // EBML magic header
	if err := os.WriteFile(srcFile, data, 0o644); err != nil {
		t.Fatal(err)
	}

	sigURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "ExfatAlice", sigURL)
	bob := makeTestService(t, "ExfatBob", sigURL)
	defer alice.Stop()
	defer bob.Stop()

	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	alice.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 10*time.Second, "alice & bob connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "ExFAT Sim Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "direct WebRTC mesh", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "ExFAT Movie",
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
	sess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "exfat_movie.mkv", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	client := &http.Client{Timeout: 60 * time.Second}
	const chunk = int64(64 * 1024)

	// Immediately fetch tail (>27 MiB, well beyond 16 MiB gap guard) + mid (~20 MiB) + head (0).
	tailStart := fileSize - chunk
	tail, tailDur, _ := httpFetchRange(t, client, sess.StreamURL, tailStart, fileSize-1)
	if !bytes.Equal(tail, data[tailStart:tailStart+chunk]) {
		t.Fatal("non-sparse tail range mismatch")
	}
	midStart := int64(20 << 20)
	mid, midDur, _ := httpFetchRange(t, client, sess.StreamURL, midStart, midStart+chunk-1)
	if !bytes.Equal(mid, data[midStart:midStart+chunk]) {
		t.Fatal("non-sparse mid range mismatch")
	}
	head, headDur, _ := httpFetchRange(t, client, sess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, data[:chunk]) {
		t.Fatal("non-sparse head range mismatch")
	}
	t.Logf("Non-sparse (exFAT sim) 28 MiB Range 206 OK: tail=%v mid=%v head=%v", tailDur, midDur, headDur)

	waitUntil(t, 90*time.Second, "bob finishes 28 MiB non-sparse download", func() bool {
		r, _ := bob.db.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bob.db.GetDownloadRecord(taskID)
	aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
	var fullManifest SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &fullManifest)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &fullManifest); err != nil {
		t.Fatalf("non-sparse final BLAKE3 verification failed: %v", err)
	}
	t.Logf("Non-sparse 28 MiB memPieces flush & BLAKE3 verification PASSED")
}

func TestStreamE2E_LargeSparseFile_2GiB_NoZeroFillHang(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows NTFS sparse verification test")
	}
	dir := largeTestTempDir(t, "sparse-2g")
	fullPath := filepath.Join(dir, "odyssey_sparse_test.mkv")
	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if !markFileSparse(f) {
		t.Fatalf("markFileSparse returned false on %s", dir)
	}

	const offset = int64(2560) << 20 // 2.5 GiB
	const pieceLen = 2 << 20          // 2 MiB
	payload := make([]byte, pieceLen)
	_, _ = rand.Read(payload)

	start := time.Now()
	n, err := f.WriteAt(payload, offset)
	elapsed := time.Since(start)
	if err != nil || n != len(payload) {
		t.Fatalf("WriteAt at 2.5 GiB failed: n=%d err=%v", n, err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("WriteAt at 2.5 GiB took %v (expected <2s, sparse failed?)", elapsed)
	}
	_ = f.Close()

	// Verify real allocated ranges via fsutil on Windows NTFS.
	out, err := exec.Command("fsutil", "sparse", "queryrange", fullPath).CombinedOutput()
	if err != nil {
		t.Logf("fsutil queryrange skipped/failed: %v (%s)", err, strings.TrimSpace(string(out)))
	} else {
		t.Logf("fsutil sparse queryrange:\n%s", strings.TrimSpace(string(out)))
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != offset+pieceLen {
		t.Fatalf("logical size = %d, want %d", info.Size(), offset+pieceLen)
	}
	t.Logf("Sparse 2.5 GiB tail write PASSED in %v (logical=%.2f GiB, wrote=2 MiB)", elapsed, float64(info.Size())/(1<<30))
}

func TestStreamE2E_LiveSignalingServer_RealMKV(t *testing.T) {
	wsURL := os.Getenv("DUCKE_LIVE_SIGNAL_URL")
	if wsURL == "" {
		t.Skip("set DUCKE_LIVE_SIGNAL_URL=wss://... to run live signaling streaming test")
	}
	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	if ffmpegPath == "" || ffprobePath == "" {
		t.Skip("ffmpeg/ffprobe not found")
	}

	rootDir := largeTestTempDir(t, "live-mkv")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	mkvPath := filepath.Join(srcDir, "live_odyssey_sample.mkv")
	mkvSize := generateTestVideo(t, ffmpegPath, mkvPath)
	t.Logf("generated live test MKV: %.2f MiB", float64(mkvSize)/(1<<20))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "LiveStreamAlice", wsURL)
	bob := makeTestService(t, "LiveStreamBob", wsURL)
	var roomID string
	t.Cleanup(func() {
		if roomID != "" {
			_ = alice.LeaveRoom(roomID)
			_ = bob.LeaveRoom(roomID)
		}
		time.Sleep(150 * time.Millisecond)
		bob.Stop()
		alice.Stop()
	})

	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	alice.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 12*time.Second, "alice & bob connected to live signal server", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{
		Title:       "Live Stream Test Temp",
		Description: "Ephemeral MKV streaming E2E",
		Tags:        []string{"livestreamtest"},
	})
	if err != nil {
		t.Fatal(err)
	}
	roomID = room.RoomID
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 20*time.Second, "direct WebRTC P2P via live server", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})
	connType := alice.mesh.PeerConnType(bob.id.PeerID)
	t.Logf("live WebRTC connType=%s", connType)

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Live MKV Stream Test",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 12*time.Second, "bob receives live share announce", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	dlStart := time.Now()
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
	sess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "live_odyssey_sample.mkv", taskID, dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.StopVideoStream(sess.Token)

	client := &http.Client{Timeout: 45 * time.Second}
	const chunk = int64(64 * 1024)
	head, headDur, ct := httpFetchRange(t, client, sess.StreamURL, 0, chunk-1)
	if !bytes.Equal(head, readFileRange(t, mkvPath, 0, chunk-1)) {
		t.Fatal("live MKV head mismatch")
	}
	tail, tailDur, _ := httpFetchRange(t, client, sess.StreamURL, mkvSize-chunk, mkvSize-1)
	if !bytes.Equal(tail, readFileRange(t, mkvPath, mkvSize-chunk, mkvSize-1)) {
		t.Fatal("live MKV tail mismatch")
	}
	t.Logf("live MKV Range 206 OK (ct=%s): head=%v tail=%v", ct, headDur, tailDur)

	probe, probeDur := runFFprobeOnURL(t, ffprobePath, sess.StreamURL)
	if len(probe.Streams) < 2 {
		t.Fatalf("live MKV ffprobe expected >=2 streams, got %+v", probe)
	}
	t.Logf("live MKV ffprobe OK in %v: format=%s dur=%s streams=%+v", probeDur, probe.Format.FormatName, probe.Format.Duration, probe.Streams)

	waitUntil(t, 90*time.Second, "bob completes live MKV download", func() bool {
		r, _ := bob.db.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	dlElapsed := time.Since(dlStart)
	rec, _ := bob.db.GetDownloadRecord(taskID)
	aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
	var fullManifest SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &fullManifest)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &fullManifest); err != nil {
		t.Fatalf("live MKV final BLAKE3 verification failed: %v", err)
	}
	t.Logf("live MKV full transfer PASSED in %v (%.2f MB/s)", dlElapsed, (float64(mkvSize)/(1<<20))/dlElapsed.Seconds())
}

func TestStreamE2E_RealMKV_ConcurrentSeekScrubPauseResume(t *testing.T) {
	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	if ffmpegPath == "" || ffprobePath == "" {
		t.Skip("ffmpeg/ffprobe not found")
	}

	rootDir := largeTestTempDir(t, "mkv-full-e2e")
	srcDir := filepath.Join(rootDir, "src")
	dstDir := filepath.Join(rootDir, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(dstDir, 0o755)

	// Generate a realistic ~25-35 MiB H.264+AAC MKV (30s) so 2 MiB video pieces give 12-18+ pieces.
	mkvPath := filepath.Join(srcDir, "full_test_movie.mkv")
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=30",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=30",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p",
		"-g", "30", "-keyint_min", "30",
		"-c:a", "aac", "-b:a", "128k",
		mkvPath,
	}
	if out, err := exec.Command(ffmpegPath, args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate failed: %v\n%s", err, string(out))
	}
	info, err := os.Stat(mkvPath)
	if err != nil {
		t.Fatal(err)
	}
	mkvSize := info.Size()
	t.Logf("generated real MKV=%.2f MiB (duration=30s)", float64(mkvSize)/(1<<20))

	sigURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "FullAlice", sigURL)
	bob := makeTestService(t, "FullBob", sigURL)
	defer alice.Stop()
	defer bob.Stop()

	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	alice.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 10*time.Second, "alice & bob connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Full Video E2E"})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "direct WebRTC mesh", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:    room.RoomID,
		LocalPath: srcDir,
		Title:     "Full MKV Test",
		Category:  ShareCategoryVideo,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees share announce", func() bool {
		rec, _ := bob.db.GetCommunityShare(sh.ShareID)
		return rec != nil
	})

	aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
	var manifest SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &manifest)
	t.Logf("manifest: pieceSize=%.2f MiB pieceCount=%d totalBytes=%d", float64(manifest.PieceSize)/(1<<20), manifest.PieceCount, manifest.TotalBytes)

	httpClient := &http.Client{Timeout: 45 * time.Second}

	// 1. Cold RAM-only concurrent HEAD + TAIL HTTP Range (no deadlock, no disk writes).
	sess, err := bob.StartVideoStream(ctx, room.RoomID, sh.ShareID, "full_test_movie.mkv", "", "")
	if err != nil {
		t.Fatalf("StartVideoStream failed: %v", err)
	}
	defer bob.StopVideoStream(sess.Token)
	if !sess.StreamOnly {
		t.Fatalf("expected StreamOnly=true")
	}

	const rangeLen = 65536
	headDone := make(chan error, 1)
	tailDone := make(chan error, 1)
	var headDur, tailDur time.Duration
	go func() {
		t0 := time.Now()
		b, d, _ := httpFetchRange(t, httpClient, sess.StreamURL, 0, rangeLen-1)
		headDur = d
		if !bytes.Equal(b, readFileRange(t, mkvPath, 0, rangeLen-1)) {
			headDone <- fmt.Errorf("HEAD bytes mismatch")
			return
		}
		_ = t0
		headDone <- nil
	}()
	go func() {
		b, d, _ := httpFetchRange(t, httpClient, sess.StreamURL, mkvSize-rangeLen, mkvSize-1)
		tailDur = d
		if !bytes.Equal(b, readFileRange(t, mkvPath, mkvSize-rangeLen, mkvSize-1)) {
			tailDone <- fmt.Errorf("TAIL bytes mismatch")
			return
		}
		tailDone <- nil
	}()
	if err := <-headDone; err != nil {
		t.Fatal(err)
	}
	if err := <-tailDone; err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dstDir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 files on disk in RAM-only mode, got %d", len(entries))
	}
	t.Logf("1. Concurrent HEAD=%v TAIL=%v OK (0 disk files)", headDur, tailDur)

	// 2. Real ffprobe on StreamURL.
	probe, probeDur := runFFprobeOnURL(t, ffprobePath, sess.StreamURL)
	if len(probe.Streams) < 2 {
		t.Fatalf("expected >=2 streams, got %+v", probe.Streams)
	}
	t.Logf("2. ffprobe OK in %v: format=%s duration=%s streams=%+v", probeDur, probe.Format.FormatName, probe.Format.Duration, probe.Streams)

	// 3. Real ffmpeg frame seeking at 5 timestamps + 8-jump rapid scrub stress.
	for _, ts := range []time.Duration{0, 6 * time.Second, 15 * time.Second, 22 * time.Second, 27 * time.Second} {
		jpgLen, dur, err := runFFmpegSeekFrame(t, ffmpegPath, sess.StreamURL, ts)
		if err != nil {
			t.Fatalf("ffmpeg seek %v failed in %v: %v", ts, dur, err)
		}
		t.Logf("3a. ffmpeg seek %v OK in %v (jpeg=%d bytes)", ts, dur, jpgLen)
	}
	for i, pct := range []float64{0.10, 0.85, 0.25, 0.70, 0.40, 0.90, 0.15} {
		pos := int64(float64(mkvSize) * pct)
		rCtx, rCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		req, _ := http.NewRequestWithContext(rCtx, http.MethodGet, sess.StreamURL, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", pos, pos+(1<<20)-1))
		resp, err := httpClient.Do(req)
		if err == nil && resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		rCancel()
		_ = i
	}
	sPos := int64(float64(mkvSize) * 0.55)
	sEnd := sPos + (2 << 20) - 1
	if sEnd >= mkvSize {
		sEnd = mkvSize - 1
	}
	sBody, sDur, _ := httpFetchRange(t, httpClient, sess.StreamURL, sPos, sEnd)
	if !bytes.Equal(sBody, readFileRange(t, mkvPath, sPos, sEnd)) {
		t.Fatal("final scrub bytes mismatch")
	}
	if job := bob.TransferEngine().ActiveJob(sh.ManifestHash); job != nil {
		job.memMu.RLock()
		mb := job.memBytes
		job.memMu.RUnlock()
		if mb > streamOnlyCacheBytes() {
			t.Fatalf("RAM-only cache exceeded cap: %d > %d", mb, streamOnlyCacheBytes())
		}
		t.Logf("3b. Rapid scrub 8th read OK in %v (memBytes=%.2f MiB / %.2f MiB)", sDur, float64(mb)/(1<<20), float64(streamOnlyCacheBytes())/(1<<20))
	}

	// 4. Stream -> Disk Download handoff + Pause fallback to RAM-only + Resume completion + BLAKE3 verify.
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
	waitUntil(t, 15*time.Second, "disk-backed job replaces RAM-only job", func() bool {
		j := bob.TransferEngine().ActiveJob(sh.ManifestHash)
		return j != nil && !j.IsStreamOnly()
	})
	mid := mkvSize / 2
	midBody, midDur, _ := httpFetchRange(t, httpClient, sess.StreamURL, mid, mid+65535)
	if !bytes.Equal(midBody, readFileRange(t, mkvPath, mid, mid+65535)) {
		t.Fatal("seek during active download bytes mismatch")
	}
	t.Logf("4a. Seek during active disk download OK in %v", midDur)

	// Pause download while stream is open and verify seamless RAM-only fallback.
	if err := bobDM.PauseDownload(taskID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, "download paused", func() bool {
		j := bob.TransferEngine().ActiveJob(sh.ManifestHash)
		return j == nil || j.IsStreamOnly()
	})
	pPos := int64(float64(mkvSize) * 0.30)
	pBody, pDur, _ := httpFetchRange(t, httpClient, sess.StreamURL, pPos, pPos+65535)
	if !bytes.Equal(pBody, readFileRange(t, mkvPath, pPos, pPos+65535)) {
		t.Fatal("stream Range after pause bytes mismatch")
	}
	t.Logf("4b. Stream after PauseDownload seamlessly fell back to RAM-only OK in %v", pDur)

	// Resume download and verify full BLAKE3 integrity.
	if err := bobDM.ResumeDownload(taskID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 60*time.Second, "bob completes download after resume", func() bool {
		r, _ := bob.db.GetDownloadRecord(taskID)
		return r != nil && r.Status == string(downloader.StatusCompleted)
	})
	rec, _ := bob.db.GetDownloadRecord(taskID)
	if err := VerifyFolderMatchesManifest(rec.LocalPath, &manifest); err != nil {
		t.Fatalf("final BLAKE3 verification failed: %v", err)
	}
	t.Logf("4c. Resume + full BLAKE3 verification PASSED")
}
