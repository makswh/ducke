package downloader

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

func buildTestInfo(pieceLen int64, files []metainfo.FileInfo, name string, payload []byte) (*metainfo.Info, metainfo.Hash) {
	info := &metainfo.Info{
		Name:        name,
		PieceLength: pieceLen,
		Files:       files,
	}
	if len(files) == 0 {
		info.Length = int64(len(payload))
	}
	var pieces []byte
	for off := int64(0); off < int64(len(payload)); off += pieceLen {
		end := off + pieceLen
		if end > int64(len(payload)) {
			end = int64(len(payload))
		}
		sum := sha1.Sum(payload[off:end])
		pieces = append(pieces, sum[:]...)
	}
	info.Pieces = pieces
	var ih metainfo.Hash
	copy(ih[:], []byte("12345678901234567890"))
	return info, ih
}

func TestPooledStorage_HandleReuseAndLRUEviction(t *testing.T) {
	baseDir := t.TempDir()
	const pieceLen = 16
	files := []metainfo.FileInfo{
		{Path: []string{"f0.bin"}, Length: 16},
		{Path: []string{"f1.bin"}, Length: 16},
		{Path: []string{"f2.bin"}, Length: 16},
		{Path: []string{"f3.bin"}, Length: 16},
	}
	payload := bytes.Repeat([]byte("A"), 16)
	payload = append(payload, bytes.Repeat([]byte("B"), 16)...)
	payload = append(payload, bytes.Repeat([]byte("C"), 16)...)
	payload = append(payload, bytes.Repeat([]byte("D"), 16)...)

	info, ih := buildTestInfo(pieceLen, files, "lru-test", payload)
	comp := storage.NewMapPieceCompletion()
	var opened *pooledTorrentStorage
	ps := newPooledFileStorage(baseDir, comp, 2, func(_ metainfo.Hash, ts *pooledTorrentStorage) {
		opened = ts
	}, nil)

	ti, err := ps.OpenTorrent(context.Background(), info, ih)
	if err != nil {
		t.Fatalf("OpenTorrent failed: %v", err)
	}
	defer ti.Close()

	// Multiple writes/reads to piece 0 must reuse a single pooled handle.
	p0 := ti.Piece(info.Piece(0))
	if _, err := p0.WriteAt(payload[0:8], 0); err != nil {
		t.Fatalf("WriteAt p0 first half: %v", err)
	}
	if _, err := p0.WriteAt(payload[8:16], 8); err != nil {
		t.Fatalf("WriteAt p0 second half: %v", err)
	}
	buf := make([]byte, 16)
	if n, err := p0.ReadAt(buf, 0); err != nil || n != 16 || !bytes.Equal(buf, payload[0:16]) {
		t.Fatalf("ReadAt p0 = (%d, %v, %q), want 16 bytes of A", n, err, buf)
	}
	if got := opened.OpenHandleCount(); got != 1 {
		t.Fatalf("expected 1 reused handle after write+write+read on same file, got %d", got)
	}

	// Write across 4 files with maxOpen=2: pool size must stay bounded at <= 2.
	for i := 1; i < 4; i++ {
		pi := ti.Piece(info.Piece(i))
		start := int64(i) * pieceLen
		if _, err := pi.WriteAt(payload[start:start+pieceLen], 0); err != nil {
			t.Fatalf("WriteAt p%d: %v", i, err)
		}
		if got := opened.OpenHandleCount(); got > 2 {
			t.Fatalf("LRU bound violated after p%d: open=%d > 2", i, got)
		}
	}

	// Verify all 4 files still read back correctly after eviction.
	for i := 0; i < 4; i++ {
		pi := ti.Piece(info.Piece(i))
		start := int64(i) * pieceLen
		got := make([]byte, pieceLen)
		if n, err := pi.ReadAt(got, 0); err != nil || n != int(pieceLen) || !bytes.Equal(got, payload[start:start+pieceLen]) {
			t.Fatalf("ReadAt p%d = (%d, %v, %q), want %q", i, n, err, got, payload[start:start+pieceLen])
		}
	}
}

func TestPooledStorage_PartPromotionAndBoltResume(t *testing.T) {
	baseDir := t.TempDir()
	stateDir := t.TempDir()
	const pieceLen = 16
	payload := []byte("0123456789abcdefFEDCBA9876543210") // 2 pieces, 1 file
	info, ih := buildTestInfo(pieceLen, nil, "single.bin", payload)

	comp1, err := storage.NewDefaultPieceCompletionForDir(stateDir)
	if err != nil {
		t.Fatalf("NewDefaultPieceCompletionForDir: %v", err)
	}
	ps1 := newPooledFileStorage(baseDir, comp1, 4, nil, nil)
	ti1, err := ps1.OpenTorrent(context.Background(), info, ih)
	if err != nil {
		t.Fatalf("OpenTorrent 1: %v", err)
	}

	// Complete only piece 0: file must remain .part.
	p0 := ti1.Piece(info.Piece(0))
	if _, err := p0.WriteAt(payload[:16], 0); err != nil {
		t.Fatalf("WriteAt p0: %v", err)
	}
	if err := p0.MarkComplete(); err != nil {
		t.Fatalf("MarkComplete p0: %v", err)
	}
	finalPath := filepath.Join(baseDir, "single.bin")
	partPath := finalPath + ".part"
	if _, err := os.Stat(partPath); err != nil {
		t.Fatalf("expected .part file after partial completion: %v", err)
	}
	if _, err := os.Stat(finalPath); !os.IsNotExist(err) {
		t.Fatalf("final file must not exist before all pieces complete")
	}

	_ = ti1.Close()
	_ = comp1.Close()

	// Reopen with fresh bbolt handle: piece 0 must still be complete (resume preserved).
	comp2, err := storage.NewDefaultPieceCompletionForDir(stateDir)
	if err != nil {
		t.Fatalf("NewDefaultPieceCompletionForDir reopen: %v", err)
	}
	defer comp2.Close()
	ps2 := newPooledFileStorage(baseDir, comp2, 4, nil, nil)
	ti2, err := ps2.OpenTorrent(context.Background(), info, ih)
	if err != nil {
		t.Fatalf("OpenTorrent 2: %v", err)
	}
	defer ti2.Close()

	c0 := ti2.Piece(info.Piece(0)).Completion()
	if !c0.Ok || !c0.Complete || c0.Err != nil {
		t.Fatalf("expected piece 0 complete after reopen, got %+v", c0)
	}

	// Complete piece 1: file must be synced and promoted from .part -> final.
	p1 := ti2.Piece(info.Piece(1))
	if _, err := p1.WriteAt(payload[16:], 0); err != nil {
		t.Fatalf("WriteAt p1: %v", err)
	}
	if err := p1.MarkComplete(); err != nil {
		t.Fatalf("MarkComplete p1: %v", err)
	}
	got, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("expected final file after all pieces complete: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("final file content = %q, want %q", got, payload)
	}
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf(".part file should be renamed away after promotion")
	}
}

func TestPooledStorage_CrossFilePieceAndTraversalGuard(t *testing.T) {
	baseDir := t.TempDir()
	const pieceLen = 16
	files := []metainfo.FileInfo{
		{Path: []string{"a.bin"}, Length: 10},
		{Path: []string{"b.bin"}, Length: 10},
	}
	payload := []byte("0123456789abcdefghij") // 20 bytes split across 2 files
	info, ih := buildTestInfo(pieceLen, files, "cross", payload)

	ps := newPooledFileStorage(baseDir, storage.NewMapPieceCompletion(), 4, nil, nil)
	ti, err := ps.OpenTorrent(context.Background(), info, ih)
	if err != nil {
		t.Fatalf("OpenTorrent: %v", err)
	}
	defer ti.Close()

	// Piece 0 spans a.bin (10 bytes) + b.bin (6 bytes).
	p0 := ti.Piece(info.Piece(0))
	if _, err := p0.WriteAt(payload[:16], 0); err != nil {
		t.Fatalf("WriteAt cross-file p0: %v", err)
	}
	got := make([]byte, 16)
	if n, err := p0.ReadAt(got, 0); (err != nil && err != io.EOF) || n != 16 || !bytes.Equal(got, payload[:16]) {
		t.Fatalf("ReadAt cross-file p0 = (%d, %v, %q), want %q", n, err, got, payload[:16])
	}

	// Verify base-dir escape guard rejects malicious path components even without sanitization changes.
	var badInfo metainfo.Info
	badInfo.Name = ".."
	badInfo.PieceLength = 16
	badInfo.Files = []metainfo.FileInfo{{Path: []string{"..", "escape.bin"}, Length: 4}}
	// SanitizeFilename neutralizes ".." into "unnamed", so verify direct isPathWithinDir rejection too.
	if isPathWithinDir(baseDir, filepath.Join(baseDir, "..", "escape.bin")) {
		t.Fatal("expected isPathWithinDir to reject parent escape")
	}
}

func TestPooledStorage_ConcurrentReadWriteComplete(t *testing.T) {
	baseDir := t.TempDir()
	const numPieces = 16
	const pieceLen = 1024
	payload := make([]byte, numPieces*pieceLen)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	info, ih := buildTestInfo(pieceLen, nil, "concurrent.bin", payload)
	ps := newPooledFileStorage(baseDir, storage.NewMapPieceCompletion(), 4, nil, nil)
	ti, err := ps.OpenTorrent(context.Background(), info, ih)
	if err != nil {
		t.Fatalf("OpenTorrent: %v", err)
	}
	defer ti.Close()

	var wg sync.WaitGroup
	errCh := make(chan error, numPieces)
	for i := 0; i < numPieces; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p := ti.Piece(info.Piece(idx))
			start := idx * pieceLen
			end := start + pieceLen
			if _, err := p.WriteAt(payload[start:end], 0); err != nil {
				errCh <- fmt.Errorf("piece %d write: %w", idx, err)
				return
			}
			buf := make([]byte, pieceLen)
			if _, err := p.ReadAt(buf, 0); err != nil {
				errCh <- fmt.Errorf("piece %d read: %w", idx, err)
				return
			}
			if !bytes.Equal(buf, payload[start:end]) {
				errCh <- fmt.Errorf("piece %d data mismatch", idx)
				return
			}
			if err := p.MarkComplete(); err != nil {
				errCh <- fmt.Errorf("piece %d mark complete: %w", idx, err)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	finalData, err := os.ReadFile(filepath.Join(baseDir, "concurrent.bin"))
	if err != nil {
		t.Fatalf("read final concurrent file: %v", err)
	}
	if !bytes.Equal(finalData, payload) {
		t.Fatal("concurrent final file payload mismatch")
	}
}

func TestPooledStorage_CloseWaitsWithoutDoubleClose(t *testing.T) {
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.bin")
	pathB := filepath.Join(dir, "b.bin")
	pool := newFileHandlePool(4)

	// 1. closePath waits for active ref instead of racing with release().
	hA, err := pool.acquire(pathA, true)
	if err != nil {
		t.Fatalf("acquire a: %v", err)
	}
	if _, err := hA.file.WriteAt([]byte("hello"), 0); err != nil {
		pool.release(hA)
		t.Fatalf("WriteAt a: %v", err)
	}
	hA.dirty.Store(true)

	closePathDone := make(chan error, 1)
	go func() {
		closePathDone <- pool.closePath(pathA, true)
	}()
	time.Sleep(20 * time.Millisecond)
	pool.release(hA)
	if err := <-closePathDone; err != nil {
		t.Fatalf("closePath returned error (expected nil, no double-close): %v", err)
	}
	if got, err := os.ReadFile(pathA); err != nil || string(got) != "hello" {
		t.Fatalf("file a = (%q, %v), want (\"hello\", nil)", got, err)
	}

	// 2. closeAll waits for active ref instead of racing with release().
	hB, err := pool.acquire(pathB, true)
	if err != nil {
		t.Fatalf("acquire b: %v", err)
	}
	if _, err := hB.file.WriteAt([]byte("world"), 0); err != nil {
		pool.release(hB)
		t.Fatalf("WriteAt b: %v", err)
	}
	hB.dirty.Store(true)

	closeAllDone := make(chan error, 1)
	go func() {
		closeAllDone <- pool.closeAll(true)
	}()
	time.Sleep(20 * time.Millisecond)
	pool.release(hB)
	if err := <-closeAllDone; err != nil {
		t.Fatalf("closeAll returned error (expected nil, no double-close): %v", err)
	}
	if got, err := os.ReadFile(pathB); err != nil || string(got) != "world" {
		t.Fatalf("file b = (%q, %v), want (\"world\", nil)", got, err)
	}
}
