package community

import (
	"container/list"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"

	"gamevault/pkg/database"
	"github.com/zeebo/blake3"
)

type fileCacheEntry struct {
	path   string
	file   *os.File
	sparse bool
	size   int64
}

type fileHandleCache struct {
	mu    sync.Mutex
	cap   int
	write bool
	order *list.List
	items map[string]*list.Element
}

func newFileHandleCache(cap int, write bool) *fileHandleCache {
	if cap <= 0 {
		cap = fileHandleCacheCap
	}
	return &fileHandleCache{
		cap:   cap,
		write: write,
		order: list.New(),
		items: make(map[string]*list.Element, cap),
	}
}

var forceNonSparseForTest atomic.Bool

func (c *fileHandleCache) getEntry(fullPath string) (*fileCacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[fullPath]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*fileCacheEntry), nil
	}
	var f *os.File
	var err error
	var sparse bool
	var curSize int64
	if c.write {
		f, err = os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil && errors.Is(err, os.ErrNotExist) {
			if mkErr := os.MkdirAll(filepath.Dir(fullPath), 0755); mkErr != nil {
				return nil, mkErr
			}
			f, err = os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY, 0644)
		}
		if err == nil {
			sparse = !forceNonSparseForTest.Load() && markFileSparse(f)
			if info, statErr := f.Stat(); statErr == nil {
				curSize = info.Size()
			}
		}
	} else {
		f, err = os.Open(fullPath)
	}
	if err != nil {
		return nil, err
	}
	if c.order.Len() >= c.cap {
		if oldest := c.order.Back(); oldest != nil {
			ent := oldest.Value.(*fileCacheEntry)
			_ = ent.file.Close()
			delete(c.items, ent.path)
			c.order.Remove(oldest)
		}
	}
	entry := &fileCacheEntry{path: fullPath, file: f, sparse: sparse, size: curSize}
	el := c.order.PushFront(entry)
	c.items[fullPath] = el
	return entry, nil
}

func (c *fileHandleCache) get(fullPath string) (*os.File, error) {
	ent, err := c.getEntry(fullPath)
	if err != nil {
		return nil, err
	}
	return ent.file, nil
}

func (c *fileHandleCache) closeAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.order.Front(); el != nil; el = el.Next() {
		_ = el.Value.(*fileCacheEntry).file.Close()
	}
	c.order.Init()
	clear(c.items)
}

func (c *fileHandleCache) closeDir(dir string) {
	if c == nil || dir == "" {
		return
	}
	cleanDir := filepath.Clean(dir)
	prefix := cleanDir + string(os.PathSeparator)
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.order.Front(); el != nil; {
		next := el.Next()
		ent := el.Value.(*fileCacheEntry)
		cp := filepath.Clean(ent.path)
		if cp == cleanDir || len(cp) > len(prefix) && cp[:len(prefix)] == prefix {
			_ = ent.file.Close()
			delete(c.items, ent.path)
			c.order.Remove(el)
		}
		el = next
	}
}

func computeFileOffsets(files []ShareFileEntry) []int64 {
	offsets := make([]int64, len(files))
	var cursor int64
	for i, fe := range files {
		offsets[i] = cursor
		cursor += fe.Size
	}
	return offsets
}

func firstFileIdxForOffset(offsets []int64, files []ShareFileEntry, start int64) int {
	if len(files) == 0 {
		return 0
	}
	idx := sort.Search(len(files), func(i int) bool {
		return offsets[i]+files[i].Size > start
	})
	if idx >= len(files) {
		return len(files) - 1
	}
	return idx
}

func fileForPiece(m *SharedFolderManifest, offsets []int64, pieceIdx int) (string, int) {
	if m == nil || len(m.Files) == 0 {
		return "", 0
	}
	if len(offsets) != len(m.Files) {
		offsets = computeFileOffsets(m.Files)
	}
	pieceStart := int64(pieceIdx) * m.PieceSize
	if pieceStart < 0 {
		pieceStart = 0
	}
	idx := firstFileIdxForOffset(offsets, m.Files, pieceStart)
	return m.Files[idx].RelPath, idx + 1
}

func reverifyLocalPieces(ctx context.Context, localDir string, manifest *SharedFolderManifest, offsets []int64, state *p2pDownloadState, hasExisting bool, hasSavedState bool) error {
	var readCache *fileHandleCache
	if hasExisting {
		readCache = newFileHandleCache(fileHandleCacheCap, false)
		defer readCache.closeAll()
	}
	for i := range state.Completed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if hasSavedState && state.Completed[i] == 0 {
			continue
		}
		state.Completed[i] = 0
		if !hasExisting {
			continue
		}
		if data, err := readLogicalPieceWithCache(localDir, manifest, offsets, readCache, i); err == nil {
			h := blake3.Sum256(data)
			if hex.EncodeToString(h[:]) == manifest.PieceHashes[i] {
				state.Completed[i] = 1
			}
		}
	}
	return nil
}

func readLogicalPiece(rootDir string, m *SharedFolderManifest, pieceIdx int) ([]byte, error) {
	return readLogicalPieceWithCache(rootDir, m, computeFileOffsets(m.Files), nil, pieceIdx)
}

func readLogicalPieceWithCache(rootDir string, m *SharedFolderManifest, offsets []int64, cache *fileHandleCache, pieceIdx int) ([]byte, error) {
	if pieceIdx < 0 || pieceIdx >= m.PieceCount {
		return nil, errors.New("piece index out of range")
	}
	if len(offsets) != len(m.Files) {
		offsets = computeFileOffsets(m.Files)
	}
	pieceStart := int64(pieceIdx) * m.PieceSize
	pieceEnd := pieceStart + m.PieceSize
	if pieceEnd > m.TotalBytes {
		pieceEnd = m.TotalBytes
	}
	want := int(pieceEnd - pieceStart)
	out := make([]byte, want)
	written := 0

	startIdx := firstFileIdxForOffset(offsets, m.Files, pieceStart)
	for i := startIdx; i < len(m.Files); i++ {
		fe := m.Files[i]
		cursor := offsets[i]
		if cursor >= pieceEnd {
			break
		}
		fileEnd := cursor + fe.Size
		if fileEnd <= pieceStart {
			continue
		}
		readStart := pieceStart - cursor
		if readStart < 0 {
			readStart = 0
		}
		readEnd := pieceEnd - cursor
		if readEnd > fe.Size {
			readEnd = fe.Size
		}
		chunkLen := int(readEnd - readStart)
		if chunkLen <= 0 {
			continue
		}
		fullPath := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		var f *os.File
		var err error
		if cache != nil {
			f, err = cache.get(fullPath)
		} else {
			f, err = os.Open(fullPath)
		}
		if err != nil {
			return nil, err
		}
		_, err = f.ReadAt(out[written:written+chunkLen], readStart)
		if cache == nil {
			_ = f.Close()
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if err == io.EOF {
			return nil, io.ErrUnexpectedEOF
		}
		written += chunkLen
	}
	return out[:written], nil
}

func writeLogicalPiece(rootDir string, m *SharedFolderManifest, pieceIdx int, data []byte) error {
	return writeLogicalPieceWithCache(rootDir, m, computeFileOffsets(m.Files), nil, pieceIdx, data)
}

func canWritePieceWithoutZeroFill(rootDir string, m *SharedFolderManifest, offsets []int64, cache *fileHandleCache, pieceIdx int, dataLen int) (bool, error) {
	return canWritePieceWithoutZeroFillSelected(rootDir, m, offsets, cache, pieceIdx, dataLen, nil)
}

func canWritePieceWithoutZeroFillSelected(rootDir string, m *SharedFolderManifest, offsets []int64, cache *fileHandleCache, pieceIdx int, dataLen int, selectedSet map[string]bool) (bool, error) {
	if cache == nil || dataLen <= 0 {
		return true, nil
	}
	if len(offsets) != len(m.Files) {
		offsets = computeFileOffsets(m.Files)
	}
	pieceStart := int64(pieceIdx) * m.PieceSize
	pieceEnd := pieceStart + int64(dataLen)
	startIdx := firstFileIdxForOffset(offsets, m.Files, pieceStart)
	for i := startIdx; i < len(m.Files); i++ {
		fe := m.Files[i]
		cursor := offsets[i]
		if cursor >= pieceEnd {
			break
		}
		fileEnd := cursor + fe.Size
		if fileEnd <= pieceStart {
			continue
		}
		if len(selectedSet) > 0 && !selectedSet[fe.RelPath] {
			continue
		}
		writeStart := pieceStart - cursor
		if writeStart < 0 {
			writeStart = 0
		}
		fullPath := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		ent, err := cache.getEntry(fullPath)
		if err != nil {
			return false, err
		}
		if !ent.sparse && writeStart > ent.size+nonSparseMaxGapBytes {
			return false, nil
		}
	}
	return true, nil
}

func writeLogicalPieceWithCache(rootDir string, m *SharedFolderManifest, offsets []int64, cache *fileHandleCache, pieceIdx int, data []byte) error {
	return writeLogicalPieceWithCacheSelected(rootDir, m, offsets, cache, pieceIdx, data, nil)
}

func writeLogicalPieceWithCacheSelected(rootDir string, m *SharedFolderManifest, offsets []int64, cache *fileHandleCache, pieceIdx int, data []byte, selectedSet map[string]bool) error {
	if len(offsets) != len(m.Files) {
		offsets = computeFileOffsets(m.Files)
	}
	pieceStart := int64(pieceIdx) * m.PieceSize
	pieceEnd := pieceStart + int64(len(data))
	var dataOffset int

	startIdx := firstFileIdxForOffset(offsets, m.Files, pieceStart)
	for i := startIdx; i < len(m.Files); i++ {
		fe := m.Files[i]
		cursor := offsets[i]
		if cursor >= pieceEnd {
			break
		}
		fileEnd := cursor + fe.Size
		if fileEnd <= pieceStart {
			continue
		}
		writeStart := pieceStart - cursor
		if writeStart < 0 {
			writeStart = 0
		}
		writeEnd := pieceEnd - cursor
		if writeEnd > fe.Size {
			writeEnd = fe.Size
		}
		chunkLen := int(writeEnd - writeStart)
		if chunkLen <= 0 {
			continue
		}

		if len(selectedSet) > 0 && !selectedSet[fe.RelPath] {
			dataOffset += chunkLen
			continue
		}

		fullPath := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		var ent *fileCacheEntry
		var f *os.File
		var err error
		if cache != nil {
			ent, err = cache.getEntry(fullPath)
			if err == nil {
				f = ent.file
			}
		} else {
			f, err = os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY, 0644)
			if err != nil && errors.Is(err, os.ErrNotExist) {
				if mkErr := os.MkdirAll(filepath.Dir(fullPath), 0755); mkErr != nil {
					return mkErr
				}
				f, err = os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY, 0644)
			}
		}
		if err != nil {
			return err
		}
		_, err = f.WriteAt(data[dataOffset:dataOffset+chunkLen], writeStart)
		if cache == nil {
			_ = f.Close()
		}
		if err != nil {
			return err
		}
		if ent != nil {
			cache.mu.Lock()
			if end := writeStart + int64(chunkLen); end > ent.size {
				ent.size = end
			}
			cache.mu.Unlock()
		}
		dataOffset += chunkLen
	}
	return nil
}


func pieceLength(m *SharedFolderManifest, idx int) int64 {
	start := int64(idx) * m.PieceSize
	end := start + m.PieceSize
	if end > m.TotalBytes {
		end = m.TotalBytes
	}
	return end - start
}

func readSingleFilePiece(filePath string, totalBytes, pieceSize int64, cache *fileHandleCache, pieceIdx int) ([]byte, error) {
	if pieceIdx < 0 || pieceSize <= 0 {
		return nil, errors.New("invalid piece index")
	}
	start := int64(pieceIdx) * pieceSize
	if start >= totalBytes {
		return nil, io.EOF
	}
	length := pieceSize
	if start+length > totalBytes {
		length = totalBytes - start
	}
	f, err := cache.get(filePath)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf[:n], nil
}

// DownloadChatFile implements single-file Swarm download for room chats and DMs with
// per-file encryption, BLAKE3 piece verification, post-download magic-byte anti-spoofing,

func VerifyFolderMatchesManifest(rootDir string, m *SharedFolderManifest) error {
	return VerifySelectedFilesMatchManifest(rootDir, m, nil)
}

func verifySingleFileBLAKE3(fp string, wantSize int64, wantBLAKE3 string) error {
	f, err := os.Open(fp)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 1024*1024)
	h := blake3.New()
	n, err := io.CopyBuffer(h, f, buf)
	if err != nil {
		return err
	}
	if n != wantSize {
		return fmt.Errorf("size mismatch for %s: got %d want %d", filepath.Base(fp), n, wantSize)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantBLAKE3 {
		return fmt.Errorf("BLAKE3 mismatch for %s", filepath.Base(fp))
	}
	return nil
}

// VerifySelectedFilesMatchManifest verifies BLAKE3 hashes for selectedSet (or all files if selectedSet is nil/empty).
func VerifySelectedFilesMatchManifest(rootDir string, m *SharedFolderManifest, selectedSet map[string]bool) error {
	buf := make([]byte, 1024*1024)
	h := blake3.New()
	for _, fe := range m.Files {
		if len(selectedSet) > 0 && !selectedSet[fe.RelPath] {
			continue
		}
		fp := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		f, err := os.Open(fp)
		if err != nil {
			return err
		}
		h.Reset()
		n, err := io.CopyBuffer(h, f, buf)
		_ = f.Close()
		if err != nil {
			return err
		}
		if n != fe.Size {
			return fmt.Errorf("size mismatch for %s: got %d want %d", fe.RelPath, n, fe.Size)
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != fe.BLAKE3 {
			return fmt.Errorf("BLAKE3 mismatch for %s", fe.RelPath)
		}
	}
	return nil
}

// Ensure unused database import stays clean if refactored.
var _ = database.CommunityShareRecord{}
