package community

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
	"github.com/zeebo/blake3"
)

func formatSeekTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Seconds())
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func runFFmpegSeekFrame(t *testing.T, ffmpegPath, streamURL string, seekAt time.Duration) (int, time.Duration, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	ts := formatSeekTime(seekAt)
	start := time.Now()
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-ss", ts,
		"-i", streamURL,
		"-frames:v", "1",
		"-f", "image2pipe",
		"-vcodec", "mjpeg",
		"-",
	)
	out, err := cmd.Output()
	elapsed := time.Since(start)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return len(out), elapsed, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return len(out), elapsed, err
	}
	return len(out), elapsed, nil
}

func memMB(v uint64) float64 {
	return float64(v) / (1024 * 1024)
}

func TestLiveVideo_HomePeer_StreamSeekDownload(t *testing.T) {
	if os.Getenv("DUCKE_LIVE_VIDEO_TEST") != "1" {
		t.Skip("set DUCKE_LIVE_VIDEO_TEST=1 to run live remote video E2E test")
	}

	const signalURL = "wss://212.113.98.240:8443/ws"
	ffmpegPath := findMediaTool("ffmpeg")
	ffprobePath := findMediaTool("ffprobe")
	if ffmpegPath == "" || ffprobePath == "" {
		t.Skip("ffmpeg/ffprobe not found")
	}

	dlRoot := largeTestTempDir(t, "live-video-dl")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tester := makeTestService(t, "VideoTester", signalURL)
	var progMu sync.RWMutex
	liveProg := make(map[string]downloader.DownloadProgressEvent)
	dm := downloader.NewDownloadManager(tester.db, tester.cfg, func(ev downloader.DownloadProgressEvent) {
		progMu.Lock()
		liveProg[ev.DownloadID] = ev
		progMu.Unlock()
	})
	getLiveProgress := func(id string) (int64, string, string) {
		progMu.RLock()
		ev, ok := liveProg[id]
		progMu.RUnlock()
		if ok {
			return ev.DownloadedBytes, string(ev.Status), ev.ErrorMessage
		}
		if rec, _ := tester.db.GetDownloadRecord(id); rec != nil {
			return rec.DownloadedBytes, rec.Status, rec.ErrorMessage
		}
		return 0, "", ""
	}
	dm.SetP2PEngine(tester.TransferEngine())

	var joinedRoomID string
	t.Cleanup(func() {
		if joinedRoomID != "" {
			_ = tester.LeaveRoom(joinedRoomID)
		}
		time.Sleep(150 * time.Millisecond)
		dm.Shutdown()
		tester.Stop()
	})

	tester.Start(ctx)
	waitUntil(t, 15*time.Second, "connected to live signaling server", func() bool {
		st, _, _, _ := tester.signal.State()
		return st == StateConnected
	})
	t.Logf("connected to %s as %s", signalURL, tester.id.PeerID)

	// 1. Discover and join "Публичная 1".
	var roomCard *signalproto.PublicRoomCard
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		cards, err := tester.ListPublicRooms(ctx, "Публичная 1", "")
		if err == nil {
			for i := range cards {
				if strings.EqualFold(strings.TrimSpace(cards[i].Title), "Публичная 1") {
					c := cards[i]
					roomCard = &c
					break
				}
			}
			if roomCard == nil && len(cards) > 0 {
				c := cards[0]
				roomCard = &c
			}
		}
		if roomCard != nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if roomCard == nil {
		t.Fatalf("public room 'Публичная 1' not found on %s", signalURL)
	}
	t.Logf("found room: id=%s title=%q online=%d tags=%v", roomCard.RoomID, roomCard.Title, roomCard.OnlineCount, roomCard.Tags)

	roomSum, err := tester.JoinPublicRoom(*roomCard, "")
	if err != nil {
		t.Fatalf("JoinPublicRoom failed: %v", err)
	}
	joinedRoomID = roomSum.RoomID

	// 2. Wait for room peers to handshake and target video share to sync.
	var targetShare *ShareDTO
	shareDeadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(shareDeadline) {
		peers := tester.mesh.ConnectedRoomPeers(roomSum.RendezvousID)
		if len(peers) > 0 {
			shares, err := tester.GetRoomShares(roomSum.RoomID)
			if err == nil {
				for i := range shares {
					sh := shares[i]
					if strings.HasPrefix(strings.ToLower(sh.ManifestHash), "3cfb32ec3018") {
						cp := sh
						targetShare = &cp
						break
					}
				}
				if targetShare == nil {
					for i := range shares {
						sh := shares[i]
						hasMkv := false
						for _, f := range sh.Files {
							if strings.Contains(strings.ToLower(f.RelPath), "ray.gunn") || strings.HasSuffix(strings.ToLower(f.RelPath), ".mkv") {
								hasMkv = true
								break
							}
						}
						if hasMkv || strings.EqualFold(sh.Title, "Видео") {
							cp := sh
							targetShare = &cp
							break
						}
					}
				}
			}
		}
		if targetShare != nil && len(tester.TransferEngine().OnlineSeedersFor(targetShare.ManifestHash)) > 0 {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if targetShare == nil {
		shares, _ := tester.GetRoomShares(roomSum.RoomID)
		for _, s := range shares {
			t.Logf("available share: id=%s title=%q hash=%s bytes=%d seeds=%d", s.ShareID, s.Title, s.ManifestHash, s.TotalBytes, s.OnlineSeeders)
		}
		t.Fatalf("target video share not found in room %s", roomSum.RoomID)
	}
	for _, pid := range tester.mesh.ConnectedRoomPeers(roomSum.RendezvousID) {
		st := tester.mesh.PeerStats(pid)
		t.Logf("room peer: %s connType=%s relayed=%v local=%s(%s:%d) remote=%s(%s:%d) rtt=%.1fms",
			pid, st.ConnType, st.Relayed, st.LocalType, st.LocalAddr, st.LocalPort, st.RemoteType, st.RemoteAddr, st.RemotePort, st.RTTMs)
	}

	// 3. Fetch full manifest & print telemetry.
	manifest, err := tester.FetchFullManifest(ctx, roomSum.RoomID, targetShare.ShareID)
	if err != nil {
		t.Fatalf("FetchFullManifest failed: %v", err)
	}
	seeders := tester.TransferEngine().OnlineSeedersFor(manifest.ManifestHash)
	hasDirectSeeder := false
	for _, pid := range seeders {
		if pid == tester.id.PeerID {
			continue
		}
		st := tester.mesh.PeerStats(pid)
		t.Logf("seeder %s: connType=%s relayed=%v remote=%s(%s:%d) rtt=%.1fms",
			pid, st.ConnType, st.Relayed, st.RemoteType, st.RemoteAddr, st.RemotePort, st.RTTMs)
		if !st.Relayed {
			hasDirectSeeder = true
		}
	}
	t.Logf("MANIFEST: shareID=%s title=%q hash=%s totalBytes=%d (%.2f GiB) pieceSize=%d (%.2f MiB) pieceCount=%d fileCount=%d files=%v onlineSeeders=%v hasDirectSeeder=%v",
		targetShare.ShareID, targetShare.Title, manifest.ManifestHash,
		manifest.TotalBytes, float64(manifest.TotalBytes)/(1<<30),
		manifest.PieceSize, float64(manifest.PieceSize)/(1<<20),
		manifest.PieceCount, manifest.FileCount,
		func() []string {
			out := make([]string, len(manifest.Files))
			for i, f := range manifest.Files {
				out[i] = f.RelPath
			}
			return out
		}(),
		seeders,
		hasDirectSeeder,
	)

	if len(seeders) > 0 && !hasDirectSeeder {
		t0 := time.Now()
		_, sErr := tester.StartVideoStream(ctx, roomSum.RoomID, targetShare.ShareID, "", "", "")
		elapsed := time.Since(t0)
		if sErr == nil {
			t.Fatalf("expected immediate TURN-relay rejection error when all seeders are relayed")
		}
		t.Logf("VERIFIED immediate TURN-relay error (no hang!) in %v: %v", elapsed, sErr)
		return
	}

	httpClient := &http.Client{Timeout: 45 * time.Second}
	var durationSec float64

	// Subtest 1: RAM-Only Stream Startup + Real ffprobe
	t.Run("01_RAMOnlyStreamAndFFprobe", func(t *testing.T) {
		t0 := time.Now()
		sess, err := tester.StartVideoStream(ctx, roomSum.RoomID, targetShare.ShareID, "", "", "")
		if err != nil {
			t.Fatalf("StartVideoStream failed: %v", err)
		}
		defer tester.StopVideoStream(sess.Token)
		if !sess.StreamOnly {
			t.Fatalf("expected StreamOnly=true, got false")
		}
		t.Logf("StartVideoStream took %v, file=%q size=%d url=%s", time.Since(t0), sess.FileName, sess.FileSize, sess.StreamURL)

		probe, elapsed := runFFprobeOnURL(t, ffprobePath, sess.StreamURL)
		t.Logf("ffprobe OK in %v: format=%s duration=%ss size=%s", elapsed, probe.Format.FormatName, probe.Format.Duration, probe.Format.Size)
		for _, st := range probe.Streams {
			t.Logf("  stream: type=%s codec=%s %dx%d", st.CodecType, st.CodecName, st.Width, st.Height)
		}
		if d, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil && d > 0 {
			durationSec = d
		}
		entries, _ := os.ReadDir(dlRoot)
		if len(entries) != 0 {
			t.Fatalf("expected 0 files written to disk in RAM-only mode, found %d", len(entries))
		}
		t.Logf("verified 0 files written to disk in RAM-only mode")
	})

	// Subtest 2: Concurrent Head + Tail HTTP Range (Cold Cache)
	t.Run("02_ConcurrentHeadAndTailRange", func(t *testing.T) {
		// Ensure previous stream job has stopped so cache is cold.
		waitUntil(t, 5*time.Second, "previous stream job stopped", func() bool {
			return tester.TransferEngine().ActiveJob(manifest.ManifestHash) == nil
		})
		sess, err := tester.StartVideoStream(ctx, roomSum.RoomID, targetShare.ShareID, "", "", "")
		if err != nil {
			t.Fatalf("StartVideoStream failed: %v", err)
		}
		defer tester.StopVideoStream(sess.Token)

		const rangeLen = 65536
		var wg sync.WaitGroup
		var headErr, tailErr error
		var headDur, tailDur time.Duration
		var headLen, tailLen int

		client20 := &http.Client{Timeout: 25 * time.Second}
		wg.Add(2)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			req, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", rangeLen-1))
			resp, err := client20.Do(req)
			if err != nil {
				headErr = err
				return
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			headDur = time.Since(t0)
			headLen = len(b)
			if err != nil {
				headErr = err
			} else if resp.StatusCode != http.StatusPartialContent || len(b) != rangeLen {
				headErr = fmt.Errorf("status=%d len=%d want 206/%d", resp.StatusCode, len(b), rangeLen)
			}
		}()
		go func() {
			defer wg.Done()
			t0 := time.Now()
			start := sess.FileSize - rangeLen
			end := sess.FileSize - 1
			req, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
			resp, err := client20.Do(req)
			if err != nil {
				tailErr = err
				return
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			tailDur = time.Since(t0)
			tailLen = len(b)
			if err != nil {
				tailErr = err
			} else if resp.StatusCode != http.StatusPartialContent || len(b) != rangeLen {
				tailErr = fmt.Errorf("status=%d len=%d want 206/%d", resp.StatusCode, len(b), rangeLen)
			}
		}()
		wg.Wait()
		t.Logf("concurrent HEAD: len=%d dur=%v err=%v | TAIL: len=%d dur=%v err=%v",
			headLen, headDur, headErr, tailLen, tailDur, tailErr)
		if headErr != nil {
			t.Errorf("concurrent HEAD range failed: %v", headErr)
		}
		if tailErr != nil {
			t.Errorf("concurrent TAIL range failed: %v", tailErr)
		}
	})

	// Subtest 3: Real ffmpeg Seeking & Frame Decoding + Rapid Scrubbing Stress
	t.Run("03_FFmpegSeekingAndRapidScrub", func(t *testing.T) {
		sess, err := tester.StartVideoStream(ctx, roomSum.RoomID, targetShare.ShareID, "", "", "")
		if err != nil {
			t.Fatalf("StartVideoStream failed: %v", err)
		}
		defer tester.StopVideoStream(sess.Token)

		if durationSec <= 0 {
			durationSec = 3600 // fallback 1h
		}
		targets := []time.Duration{
			5 * time.Second,
			15 * time.Minute,
			45 * time.Minute,
			70 * time.Minute,
			time.Duration(durationSec*0.92) * time.Second,
		}
		for _, ts := range targets {
			if ts >= time.Duration(durationSec)*time.Second {
				ts = time.Duration(durationSec*0.80) * time.Second
			}
			jpgLen, elapsed, err := runFFmpegSeekFrame(t, ffmpegPath, sess.StreamURL, ts)
			if err != nil {
				t.Errorf("ffmpeg seek %s FAILED in %v: %v", formatSeekTime(ts), elapsed, err)
			} else {
				t.Logf("ffmpeg seek %s OK in %v (frame=%d bytes)", formatSeekTime(ts), elapsed, jpgLen)
			}
		}

		// Rapid scrub stress: 7 cancelled seeks + 8th clean 2 MiB read at 55%.
		jumps := []float64{0.10, 0.85, 0.25, 0.70, 0.40, 0.90, 0.15}
		for i, pct := range jumps {
			pos := int64(float64(sess.FileSize) * pct)
			rCtx, rCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			req, _ := http.NewRequestWithContext(rCtx, http.MethodGet, sess.StreamURL, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", pos, pos+(1<<20)-1))
			resp, err := httpClient.Do(req)
			if err == nil && resp != nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			rCancel()
			t.Logf("scrub #%d (%.0f%%) cancelled cleanly", i+1, pct*100)
		}
		finalStart := int64(float64(sess.FileSize) * 0.55)
		finalEnd := finalStart + (2 << 20) - 1
		body, dur, ct := httpFetchRange(t, httpClient, sess.StreamURL, finalStart, finalEnd)
		t.Logf("final scrub read (55%%) OK: %d bytes in %v content-type=%s", len(body), dur, ct)

		if job := tester.TransferEngine().ActiveJob(manifest.ManifestHash); job != nil {
			job.memMu.RLock()
			mb := job.memBytes
			job.memMu.RUnlock()
			t.Logf("RAM-only job memBytes=%.2f MiB (cap=%.2f MiB)", memMB(uint64(mb)), memMB(uint64(streamOnlyCacheBytes())))
			if mb > streamOnlyCacheBytes()+manifest.PieceSize {
				t.Errorf("memBytes exceeded cap: %d > %d", mb, streamOnlyCacheBytes())
			}
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		t.Logf("Go HeapAlloc=%.2f MiB HeapInuse=%.2f MiB Sys=%.2f MiB", memMB(ms.HeapAlloc), memMB(ms.HeapInuse), memMB(ms.Sys))
	})

	// Subtest 4: Real P2P Download + Streaming Handoff + Pause/Resume + BLAKE3 Check
	t.Run("04_DownloadHandoffPauseResumeAndVerify", func(t *testing.T) {
		sess, err := tester.StartVideoStream(ctx, roomSum.RoomID, targetShare.ShareID, "", "", "")
		if err != nil {
			t.Fatalf("StartVideoStream failed: %v", err)
		}
		defer tester.StopVideoStream(sess.Token)

		taskID, err := dm.StartP2PDownload(downloader.P2PDownloadRequest{
			RoomID:       roomSum.RoomID,
			ShareID:      targetShare.ShareID,
			ManifestHash: manifest.ManifestHash,
			Title:        targetShare.Title,
			TotalBytes:   manifest.TotalBytes,
			FileCount:    manifest.FileCount,
			DestDir:      dlRoot,
		})
		if err != nil {
			t.Fatalf("StartP2PDownload failed: %v", err)
		}
		t.Logf("started P2P download taskID=%s dest=%s", taskID, dlRoot)

		// Wait until disk-backed job replaces RAM-only job.
		waitUntil(t, 15*time.Second, "disk-backed job active", func() bool {
			j := tester.TransferEngine().ActiveJob(manifest.ManifestHash)
			return j != nil && !j.IsStreamOnly()
		})

		dlStart := time.Now()
		var lastBytes int64
		var peakHeap uint64
		for time.Since(dlStart) < 18*time.Second {
			curBytes, status, errMsg := getLiveProgress(taskID)
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			if ms.HeapAlloc > peakHeap {
				peakHeap = ms.HeapAlloc
			}
			lastBytes = curBytes
			if status == string(downloader.StatusFailed) {
				t.Fatalf("download failed: %s", errMsg)
			}
			if curBytes >= 80<<20 {
				break
			}
			time.Sleep(1 * time.Second)
		}
		elapsedDl := time.Since(dlStart)
		mbps := (float64(lastBytes) / (1 << 20)) / elapsedDl.Seconds()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		t.Logf("download progress: %.2f MiB in %v (%.2f MiB/s), HeapAlloc=%.2f MiB PeakHeap=%.2f MiB HeapInuse=%.2f MiB",
			float64(lastBytes)/(1<<20), elapsedDl, mbps, memMB(ms.HeapAlloc), memMB(peakHeap), memMB(ms.HeapInuse))

		// Seek through EXISTING sess.StreamURL while downloading to disk.
		midStart := sess.FileSize / 2
		midBody, midDur, _ := httpFetchRange(t, httpClient, sess.StreamURL, midStart, midStart+262143)
		t.Logf("seek during active disk download OK: %d bytes in %v", len(midBody), midDur)

		// Pause download while stream session is still open.
		if err := dm.PauseDownload(taskID); err != nil {
			t.Fatalf("PauseDownload failed: %v", err)
		}
		time.Sleep(700 * time.Millisecond)

		recPaused, _ := tester.db.GetDownloadRecord(taskID)
		if recPaused == nil {
			t.Fatal("missing download record after pause")
		}
		statePath := filepath.Join(recPaused.LocalPath, stateFileName)
		stateBytes, stateErr := os.ReadFile(statePath)
		if stateErr != nil {
			t.Errorf("expected .ducke.p2p.state after pause at %s: %v", statePath, stateErr)
		} else {
			var st p2pDownloadState
			if err := json.Unmarshal(stateBytes, &st); err != nil {
				t.Errorf("invalid .ducke.p2p.state: %v", err)
			} else {
				doneCount := 0
				for _, b := range st.Completed {
					if b == 1 {
						doneCount++
					}
				}
				t.Logf("paused state: status=%s downloaded=%d bytes, savedState completed=%d/%d pieces",
					recPaused.Status, recPaused.DownloadedBytes, doneCount, st.PieceCount)

				// Verify every completed piece on disk matches its BLAKE3 hash!
				offsets := computeFileOffsets(manifest.Files)
				checked := 0
				for i, b := range st.Completed {
					if b != 1 {
						continue
					}
					data, rerr := readLogicalPieceWithCache(recPaused.LocalPath, manifest, offsets, nil, i)
					if rerr != nil {
						t.Errorf("read completed piece %d failed: %v", i, rerr)
						continue
					}
					sum := blake3.Sum256(data)
					if hex.EncodeToString(sum[:]) != manifest.PieceHashes[i] {
						t.Errorf("BLAKE3 mismatch on completed piece %d", i)
					}
					checked++
				}
				t.Logf("BLAKE3 verified %d completed pieces on disk", checked)
			}
		}

		// Verify stream STILL works after pausing the disk download!
		postPauseStart := int64(float64(sess.FileSize) * 0.30)
		postPauseClient := &http.Client{Timeout: 20 * time.Second}
		req, _ := http.NewRequest(http.MethodGet, sess.StreamURL, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", postPauseStart, postPauseStart+65535))
		t0 := time.Now()
		resp, err := postPauseClient.Do(req)
		if err != nil {
			t.Errorf("stream Range after pause FAILED in %v: %v", time.Since(t0), err)
		} else {
			b, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if rerr != nil || resp.StatusCode != http.StatusPartialContent || len(b) != 65536 {
				t.Errorf("stream Range after pause BAD response in %v: status=%d len=%d err=%v", time.Since(t0), resp.StatusCode, len(b), rerr)
			} else {
				t.Logf("stream Range after pause OK: %d bytes in %v", len(b), time.Since(t0))
			}
		}

		// Resume download and verify it continues from saved progress (does not reset to 0).
		if err := dm.ResumeDownload(taskID); err != nil {
			t.Fatalf("ResumeDownload failed: %v", err)
		}
		preResume := recPaused.DownloadedBytes
		waitUntil(t, 15*time.Second, "resumed download advances past paused bytes", func() bool {
			curBytes, _, _ := getLiveProgress(taskID)
			return curBytes > preResume
		})
		resumedBytes, _, _ := getLiveProgress(taskID)
		t.Logf("resume OK: advanced from %.2f MiB to %.2f MiB", float64(preResume)/(1<<20), float64(resumedBytes)/(1<<20))

		// Cleanly cancel download.
		_ = dm.CancelDownload(taskID)
		time.Sleep(300 * time.Millisecond)
	})
}
