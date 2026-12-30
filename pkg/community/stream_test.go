package community

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zeebo/blake3"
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

func TestMarkFileSparse_AndNonSparseMemPieceStreaming(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "sparse_test.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	if !markFileSparse(f) {
		t.Log("markFileSparse returned false (filesystem may not support sparse files)")
	}
	_ = f.Close()

	// Test byte-bounded in-memory piece buffer, LRU eviction, and p2pFileReader read-from-memory.
	pieceSize := int64(64)
	const capPieces = 4
	memBufferCapBytesOverride.Store(pieceSize * capPieces)
	t.Cleanup(func() { memBufferCapBytesOverride.Store(0) })
	totalPieces := capPieces + 2
	manifest := &SharedFolderManifest{
		ShareID:      "sh-mem",
		RoomID:       "r-mem",
		ManifestHash: "memhash",
		PieceSize:    pieceSize,
		PieceCount:   totalPieces,
		TotalBytes:   pieceSize * int64(totalPieces),
		Files: []ShareFileEntry{
			{RelPath: "movie.mkv", Size: pieceSize * int64(totalPieces)},
		},
	}
	job := &activeSwarmJob{
		manifestHash:  "memhash",
		manifest:      manifest,
		localDir:      dir,
		completedBits: make([]byte, totalPieces),
		pieceWaiters:  make(map[int][]chan struct{}),
	}

	// Store capPieces + 1 pieces; piece 0 must be evicted and marked incomplete.
	for i := 0; i <= capPieces; i++ {
		data := bytes.Repeat([]byte{byte('A' + (i % 26))}, int(pieceSize))
		evicted := job.storeMemPiece(i, data)
		job.markPieceReady(i)
		if i < capPieces && len(evicted) > 0 {
			t.Fatalf("unexpected eviction at piece %d: %v", i, evicted)
		}
		if i == capPieces {
			if len(evicted) != 1 || evicted[0] != 0 {
				t.Fatalf("expected piece 0 evicted, got evicted=%v", evicted)
			}
			if job.isPieceReady(0) {
				t.Fatal("evicted piece 0 must no longer be marked ready")
			}
		}
	}

	// p2pFileReader must read piece capPieces directly from memPieces without touching disk.
	targetPiece := capPieces
	te := &TransferEngine{activeJobs: map[string]*activeSwarmJob{"memhash": job}}
	reader := &p2pFileReader{
		ctx:             context.Background(),
		te:              te,
		shareID:         "sh-mem",
		manifest:        manifest,
		fileEntry:       manifest.Files[0],
		fileStartOffset: 0,
		pos:             int64(targetPiece) * pieceSize,
	}
	buf := make([]byte, pieceSize)
	n, err := reader.Read(buf)
	if err != nil {
		t.Fatalf("read from memPieces failed: %v", err)
	}
	want := bytes.Repeat([]byte{byte('A' + (targetPiece % 26))}, int(pieceSize))
	if n != int(pieceSize) || !bytes.Equal(buf, want) {
		t.Fatalf("memPiece data mismatch: n=%d", n)
	}

	// Non-sparse gap guard must defer distant piece writes (>16 MiB beyond current size).
	cache := newFileHandleCache(4, true)
	defer cache.closeAll()
	nonSparsePath := filepath.Join(dir, "exfat_sim.mkv")
	ent, err := cache.getEntry(nonSparsePath)
	if err != nil {
		t.Fatal(err)
	}
	ent.sparse = false
	ent.size = 0
	bigManifest := &SharedFolderManifest{
		PieceSize:  512 * 1024,
		PieceCount: 200,
		Files:      []ShareFileEntry{{RelPath: "exfat_sim.mkv", Size: 200 * 512 * 1024}},
	}
	ok, err := canWritePieceWithoutZeroFill(dir, bigManifest, computeFileOffsets(bigManifest.Files), cache, 100, 512*1024)
	if err != nil || ok {
		t.Fatalf("expected distant piece on non-sparse file to be deferred, got ok=%v err=%v", ok, err)
	}
	okNear, err := canWritePieceWithoutZeroFill(dir, bigManifest, computeFileOffsets(bigManifest.Files), cache, 0, 512*1024)
	if err != nil || !okNear {
		t.Fatalf("expected piece 0 on non-sparse file to be writable, got ok=%v err=%v", okNear, err)
	}

	// When svc.db is present, resolveLocalFilePath must NOT return an unverified file from fallbackLocalDir.
	partialFile := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(partialFile, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	secSvc := newTestSecurityService(t)
	dbReader := &p2pFileReader{
		svc:              secSvc,
		shareID:          "not-in-db",
		fileEntry:        ShareFileEntry{RelPath: "movie.mkv"},
		fallbackLocalDir: dir,
	}
	if lp := dbReader.resolveLocalFilePath(); lp != "" {
		t.Fatalf("expected empty local path for unverified fallbackLocalDir when DB is attached, got %q", lp)
	}
}

func TestReverifyLocalPieces_SkipsUncompletedWhenSavedStatePresent(t *testing.T) {
	dir := t.TempDir()
	p0 := bytes.Repeat([]byte("1"), 64)
	p1 := bytes.Repeat([]byte("2"), 64)
	if err := os.WriteFile(filepath.Join(dir, "data.bin"), append(p0, p1...), 0o644); err != nil {
		t.Fatal(err)
	}
	h0 := blake3.Sum256(p0)
	h1 := blake3.Sum256(p1)
	manifest := &SharedFolderManifest{
		PieceSize:  64,
		PieceCount: 2,
		TotalBytes: 128,
		Files:      []ShareFileEntry{{RelPath: "data.bin", Size: 128}},
		PieceHashes: []string{
			hex.EncodeToString(h0[:]),
			hex.EncodeToString(h1[:]),
		},
	}
	state := p2pDownloadState{
		ManifestHash: "h",
		TotalBytes:   128,
		PieceCount:   2,
		Completed:    []byte{1, 0},
	}
	if err := reverifyLocalPieces(context.Background(), dir, manifest, computeFileOffsets(manifest.Files), &state, true, true); err != nil {
		t.Fatal(err)
	}
	if state.Completed[0] != 1 || state.Completed[1] != 0 {
		t.Fatalf("expected completed=[1,0] when hasSavedState=true, got %v", state.Completed)
	}
}

func TestActiveWaiterPiecesAndCancelDedup(t *testing.T) {
	job := &activeSwarmJob{
		pieceWaiters: map[int][]chan struct{}{
			9: {make(chan struct{})},
			2: {make(chan struct{}), make(chan struct{})},
			5: {},
		},
	}
	got := job.activeWaiterPieces()
	if len(got) != 2 || got[0] != 2 || got[1] != 9 {
		t.Fatalf("expected active waiter pieces [2 9], got %v", got)
	}

	// Verify cancelling an older request ID does not cancel a newer request ID for the same piece.
	pipe := &peerUploadPipe{
		queued:    make(map[string]uint32),
		cancelled: make(map[string]uint32),
	}
	key := pieceDedupKey("abc", 3)
	pipe.markCancelled(key, 1)
	if !pipe.consumeCancelled(key, 1) {
		t.Fatal("expected reqID=1 to be consumed as cancelled")
	}
	pipe.markCancelled(key, 1)
	if pipe.consumeCancelled(key, 2) {
		t.Fatal("expected reqID=2 NOT to be cancelled by stale cancel for reqID=1")
	}
}

func TestTransferEngine_NextReqIDUniqueAndStopStreamJobSync(t *testing.T) {
	te := &TransferEngine{
		activeJobs: make(map[string]*activeSwarmJob),
	}
	seen := make(map[uint32]bool)
	for i := 0; i < 16; i++ {
		id := te.nextReqID()
		if id == 0 {
			t.Fatal("nextReqID returned 0")
		}
		if seen[id] {
			t.Fatalf("nextReqID returned duplicate id %d", id)
		}
		seen[id] = true
	}

	cancelled := false
	te.activeJobs["stream-hash"] = &activeSwarmJob{
		manifestHash: "stream-hash",
		streamOnly:   true,
		cancelFunc:   func() { cancelled = true },
	}
	te.StopStreamJob("stream-hash")
	if !cancelled {
		t.Fatal("expected streamOnly job cancelFunc to be called")
	}
	if te.ActiveJob("stream-hash") != nil {
		t.Fatal("expected streamOnly job to be synchronously removed from activeJobs")
	}

	diskCancelled := false
	te.activeJobs["disk-hash"] = &activeSwarmJob{
		manifestHash: "disk-hash",
		streamOnly:   false,
		cancelFunc:   func() { diskCancelled = true },
	}
	te.StopStreamJob("disk-hash")
	if diskCancelled || te.ActiveJob("disk-hash") == nil {
		t.Fatal("expected disk-backed job to remain untouched by StopStreamJob")
	}
}
