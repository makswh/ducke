package downloader

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/segments"
	"github.com/anacrolix/torrent/storage"
)

const defaultTorrentMaxOpenFiles = 64

type pooledHandle struct {
	path          string
	file          *os.File
	writable      bool
	dirty         atomic.Bool
	refs          int
	closing       bool
	waiterClosing bool
	lruElem       *list.Element
}

// fileHandlePool keeps a bounded LRU set of open *os.File handles shared across
// concurrent chunk writes and piece reads/hashes. It avoids CreateFileMapping (mmap)
// and per-chunk Open/Close syscalls on Windows, syncing only on file promotion,
// pause, or close.
type fileHandlePool struct {
	mu      sync.Mutex
	cond    *sync.Cond
	maxOpen int
	entries map[string]*pooledHandle
	lru     *list.List
}

func newFileHandlePool(maxOpen int) *fileHandlePool {
	if maxOpen <= 0 {
		maxOpen = defaultTorrentMaxOpenFiles
	}
	p := &fileHandlePool{
		maxOpen: maxOpen,
		entries: make(map[string]*pooledHandle),
		lru:     list.New(),
	}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func openPooledFile(path string, writable bool) (*os.File, error) {
	if !writable {
		return os.Open(path)
	}
	const perm = 0o666
	flag := os.O_RDWR | os.O_CREATE
	f, err := os.OpenFile(path, flag, perm)
	if err == nil {
		return f, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr != nil {
			return nil, mkErr
		}
	} else if errors.Is(err, fs.ErrPermission) {
		if chErr := os.Chmod(path, perm); chErr != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	return os.OpenFile(path, flag, perm)
}

func (p *fileHandlePool) acquire(path string, writable bool) (*pooledHandle, error) {
	p.mu.Lock()
	var evicted []*pooledHandle
	if existing, ok := p.entries[path]; ok && !existing.closing {
		if !writable || existing.writable {
			existing.refs++
			if existing.lruElem != nil {
				p.lru.MoveToFront(existing.lruElem)
			}
			p.mu.Unlock()
			return existing, nil
		}
		// Upgrade read-only handle to read-write.
		delete(p.entries, path)
		if existing.lruElem != nil {
			p.lru.Remove(existing.lruElem)
			existing.lruElem = nil
		}
		existing.closing = true
		if existing.refs == 0 {
			evicted = append(evicted, existing)
		}
	}
	p.mu.Unlock()

	for _, h := range evicted {
		_ = h.file.Close()
	}

	f, err := openPooledFile(path, writable)
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	if existing, ok := p.entries[path]; ok && !existing.closing && (!writable || existing.writable) {
		existing.refs++
		if existing.lruElem != nil {
			p.lru.MoveToFront(existing.lruElem)
		}
		p.mu.Unlock()
		_ = f.Close()
		return existing, nil
	}

	var toClose []*pooledHandle
	if existing, ok := p.entries[path]; ok {
		delete(p.entries, path)
		if existing.lruElem != nil {
			p.lru.Remove(existing.lruElem)
			existing.lruElem = nil
		}
		existing.closing = true
		if existing.refs == 0 {
			toClose = append(toClose, existing)
		}
	}

	h := &pooledHandle{
		path:     path,
		file:     f,
		writable: writable,
		refs:     1,
	}
	h.lruElem = p.lru.PushFront(h)
	p.entries[path] = h

	// Evict least-recently-used idle handles without fsyncing to keep multi-file torrents fast.
	for len(p.entries) > p.maxOpen {
		var victim *pooledHandle
		for elem := p.lru.Back(); elem != nil; elem = elem.Prev() {
			cand := elem.Value.(*pooledHandle)
			if cand != h && cand.refs == 0 && !cand.closing {
				victim = cand
				break
			}
		}
		if victim == nil {
			break
		}
		delete(p.entries, victim.path)
		if victim.lruElem != nil {
			p.lru.Remove(victim.lruElem)
			victim.lruElem = nil
		}
		victim.closing = true
		toClose = append(toClose, victim)
	}
	p.mu.Unlock()

	for _, v := range toClose {
		_ = v.file.Close()
	}
	return h, nil
}

func (p *fileHandlePool) release(h *pooledHandle) {
	if h == nil {
		return
	}
	var shouldClose bool
	p.mu.Lock()
	h.refs--
	if h.refs == 0 {
		p.cond.Broadcast()
		if h.closing && !h.waiterClosing {
			shouldClose = true
		}
	}
	p.mu.Unlock()
	if shouldClose {
		_ = h.file.Close()
	}
}

func (p *fileHandlePool) closePath(path string, syncDirty bool) error {
	p.mu.Lock()
	h, ok := p.entries[path]
	if !ok {
		p.mu.Unlock()
		return nil
	}
	delete(p.entries, path)
	if h.lruElem != nil {
		p.lru.Remove(h.lruElem)
		h.lruElem = nil
	}
	h.closing = true
	h.waiterClosing = true
	for h.refs > 0 {
		p.cond.Wait()
	}
	p.mu.Unlock()

	var syncErr error
	if syncDirty && h.dirty.Swap(false) {
		syncErr = h.file.Sync()
	}
	closeErr := h.file.Close()
	return errors.Join(syncErr, closeErr)
}

func (p *fileHandlePool) syncAll() error {
	p.mu.Lock()
	var dirtyHandles []*pooledHandle
	for _, h := range p.entries {
		if h.writable && !h.closing && h.dirty.Load() {
			h.refs++
			dirtyHandles = append(dirtyHandles, h)
		}
	}
	p.mu.Unlock()

	var errs []error
	for _, h := range dirtyHandles {
		if h.dirty.Swap(false) {
			if err := h.file.Sync(); err != nil {
				h.dirty.Store(true)
				errs = append(errs, fmt.Errorf("sync %q: %w", h.path, err))
			}
		}
		p.release(h)
	}
	return errors.Join(errs...)
}

func (p *fileHandlePool) closeAll(syncDirty bool) error {
	p.mu.Lock()
	all := make([]*pooledHandle, 0, len(p.entries))
	for path, h := range p.entries {
		delete(p.entries, path)
		if h.lruElem != nil {
			p.lru.Remove(h.lruElem)
			h.lruElem = nil
		}
		h.closing = true
		h.waiterClosing = true
		all = append(all, h)
	}
	for _, h := range all {
		for h.refs > 0 {
			p.cond.Wait()
		}
	}
	p.mu.Unlock()

	var errs []error
	for _, h := range all {
		if syncDirty && h.dirty.Swap(false) {
			if err := h.file.Sync(); err != nil {
				errs = append(errs, fmt.Errorf("sync %q: %w", h.path, err))
			}
		}
		if err := h.file.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close %q: %w", h.path, err))
		}
	}
	return errors.Join(errs...)
}

func (p *fileHandlePool) openCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

type pooledFileEntry struct {
	mu       sync.RWMutex
	safePath string
	partPath string
	info     *metainfo.Info
	fileInfo metainfo.FileInfo
	promoted atomic.Bool
}

func (f *pooledFileEntry) beginPiece() int {
	return f.fileInfo.BeginPieceIndex(f.info.PieceLength)
}

func (f *pooledFileEntry) endPiece() int {
	return f.fileInfo.EndPieceIndex(f.info.PieceLength)
}

func (f *pooledFileEntry) length() int64 {
	return f.fileInfo.Length
}

func (f *pooledFileEntry) torrentOffset() int64 {
	return f.fileInfo.TorrentOffset
}

func (f *pooledFileEntry) activeWritePath() string {
	if f.promoted.Load() {
		return f.safePath
	}
	return f.partPath
}

type pooledFileStorage struct {
	baseDir    string
	completion storage.PieceCompletion
	maxOpen    int
	onOpen     func(infoHash metainfo.Hash, ts *pooledTorrentStorage)
	onClose    func(infoHash metainfo.Hash, ts *pooledTorrentStorage)
}

func newPooledFileStorage(
	baseDir string,
	completion storage.PieceCompletion,
	maxOpen int,
	onOpen func(metainfo.Hash, *pooledTorrentStorage),
	onClose func(metainfo.Hash, *pooledTorrentStorage),
) *pooledFileStorage {
	if completion == nil {
		completion = storage.NewMapPieceCompletion()
	}
	if maxOpen <= 0 {
		maxOpen = defaultTorrentMaxOpenFiles
	}
	return &pooledFileStorage{
		baseDir:    filepath.Clean(baseDir),
		completion: completion,
		maxOpen:    maxOpen,
		onOpen:     onOpen,
		onClose:    onClose,
	}
}

func createZeroLengthTorrentFile(name string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		if st, statErr := os.Stat(name); statErr == nil && st.Mode().IsRegular() && st.Size() == 0 {
			return nil
		}
		return err
	}
	return f.Close()
}

func renameWithRetry(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || !isTransientStorageWriteErr(err) {
		return err
	}
	for _, wait := range storageRetryBackoffs {
		time.Sleep(wait)
		err = os.Rename(from, to)
		if err == nil || !isTransientStorageWriteErr(err) {
			return err
		}
	}
	return err
}

func (s *pooledFileStorage) OpenTorrent(_ context.Context, info *metainfo.Info, infoHash metainfo.Hash) (storage.TorrentImpl, error) {
	upverted := info.UpvertedFiles()
	files := make([]pooledFileEntry, len(upverted))
	for i, fi := range upverted {
		rel := torrentFilePath(storage.FilePathMakerOpts{
			Info: info,
			File: &fi,
		})
		safePath := filepath.Join(s.baseDir, rel)
		if !isPathWithinDir(s.baseDir, safePath) {
			return storage.TorrentImpl{}, fmt.Errorf("file %d: path %q escapes base dir %q", i, safePath, s.baseDir)
		}
		files[i] = pooledFileEntry{
			safePath: safePath,
			partPath: safePath + ".part",
			info:     info,
			fileInfo: fi,
		}
		if fi.Length == 0 {
			if err := createZeroLengthTorrentFile(safePath); err != nil {
				return storage.TorrentImpl{}, fmt.Errorf("creating zero-length file %q: %w", safePath, err)
			}
			files[i].promoted.Store(true)
			continue
		}
		if st, err := os.Stat(safePath); err == nil && st.Mode().IsRegular() && st.Size() == fi.Length {
			files[i].promoted.Store(true)
		}
	}

	// Mark pieces complete only when every constituent file is already finalized at its exact size.
	// Never clear persisted bbolt records for .part files here so resumed downloads keep verified pieces.
	numPieces := info.NumPieces()
	if numPieces > 0 {
		incomplete := make([]bool, numPieces)
		for i := range files {
			if files[i].promoted.Load() {
				continue
			}
			for p := files[i].beginPiece(); p < files[i].endPiece() && p < numPieces; p++ {
				incomplete[p] = true
			}
		}
		for p := 0; p < numPieces; p++ {
			if !incomplete[p] {
				if err := s.completion.Set(metainfo.PieceKey{InfoHash: infoHash, Index: p}, true); err != nil {
					log.Printf("[Torrent] Failed to mark finalized piece %d complete: %v", p, err)
				}
			}
		}
	}

	ts := &pooledTorrentStorage{
		info:       info,
		infoHash:   infoHash,
		files:      files,
		segIndex:   info.FileSegmentsIndex(),
		completion: s.completion,
		pool:       newFileHandlePool(s.maxOpen),
		onClose:    s.onClose,
	}
	if s.onOpen != nil {
		s.onOpen(infoHash, ts)
	}

	return storage.TorrentImpl{
		Piece: func(p metainfo.Piece) storage.PieceImpl {
			return wrapRetryWritePiece(&pooledPiece{
				ts: ts,
				p:  p,
			}, isTransientStorageWriteErr, storageRetryBackoffs)
		},
		Close: ts.Close,
	}, nil
}

type pooledTorrentStorage struct {
	info       *metainfo.Info
	infoHash   metainfo.Hash
	files      []pooledFileEntry
	segIndex   segments.Index
	completion storage.PieceCompletion
	pool       *fileHandlePool
	onClose    func(metainfo.Hash, *pooledTorrentStorage)
	closeOnce  sync.Once
}

func (ts *pooledTorrentStorage) Sync() error {
	if ts == nil || ts.pool == nil {
		return nil
	}
	return ts.pool.syncAll()
}

func (ts *pooledTorrentStorage) OpenHandleCount() int {
	if ts == nil || ts.pool == nil {
		return 0
	}
	return ts.pool.openCount()
}

func (ts *pooledTorrentStorage) Close() error {
	var err error
	ts.closeOnce.Do(func() {
		err = ts.pool.closeAll(true)
		if ts.onClose != nil {
			ts.onClose(ts.infoHash, ts)
		}
	})
	return err
}

type pooledPiece struct {
	ts *pooledTorrentStorage
	p  metainfo.Piece
}

func (pp *pooledPiece) pieceKey() metainfo.PieceKey {
	return metainfo.PieceKey{
		InfoHash: pp.ts.infoHash,
		Index:    pp.p.Index(),
	}
}

func (pp *pooledPiece) extent() segments.Extent {
	return segments.Extent{
		Start:  pp.p.Offset(),
		Length: pp.p.Length(),
	}
}

func (pp *pooledPiece) WriteAt(b []byte, off int64) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	total := 0
	absOff := pp.p.Offset() + off
	for fileIdx, ext := range pp.ts.segIndex.LocateIter(segments.Extent{
		Start:  absOff,
		Length: int64(len(b)),
	}) {
		f := &pp.ts.files[fileIdx]
		f.mu.RLock()
		target := f.activeWritePath()
		h, err := pp.ts.pool.acquire(target, true)
		if err != nil {
			f.mu.RUnlock()
			return total, err
		}
		chunk := b[:ext.Length]
		n, wErr := h.file.WriteAt(chunk, ext.Start)
		if n > 0 {
			h.dirty.Store(true)
		}
		pp.ts.pool.release(h)
		f.mu.RUnlock()

		total += n
		b = b[n:]
		if wErr != nil {
			return total, wErr
		}
		if int64(n) != ext.Length {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

func (pp *pooledPiece) ReadAt(b []byte, off int64) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	total := 0
	absOff := pp.p.Offset() + off
	for fileIdx, ext := range pp.ts.segIndex.LocateIter(segments.Extent{
		Start:  absOff,
		Length: int64(len(b)),
	}) {
		f := &pp.ts.files[fileIdx]
		n, err := pp.readFileSegment(f, b[:ext.Length], ext.Start)
		total += n
		b = b[n:]
		if int64(n) == ext.Length {
			if err != nil && err != io.EOF {
				return total, err
			}
			continue
		}
		return total, err
	}
	if len(b) > 0 {
		return total, io.EOF
	}
	return total, nil
}

func (pp *pooledPiece) readFileSegment(f *pooledFileEntry, dst []byte, off int64) (int, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	primary := f.partPath
	fallback := f.safePath
	if f.promoted.Load() {
		primary = f.safePath
		fallback = f.partPath
	}
	h, err := pp.ts.pool.acquire(primary, false)
	if errors.Is(err, fs.ErrNotExist) {
		h, err = pp.ts.pool.acquire(fallback, false)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return 0, io.EOF
	}
	if err != nil {
		return 0, err
	}
	defer pp.ts.pool.release(h)

	if rem := f.length() - off; rem <= 0 {
		return 0, io.EOF
	} else if int64(len(dst)) > rem {
		dst = dst[:rem]
	}

	readTotal := 0
	for len(dst) > 0 {
		n, rErr := h.file.ReadAt(dst, off)
		readTotal += n
		off += int64(n)
		dst = dst[n:]
		if n == 0 {
			if rErr == nil {
				return readTotal, io.EOF
			}
			return readTotal, rErr
		}
		if rErr != nil && rErr != io.EOF {
			return readTotal, rErr
		}
		if rErr == io.EOF && len(dst) > 0 {
			return readTotal, io.EOF
		}
	}
	return readTotal, nil
}

func (pp *pooledPiece) Completion() storage.Completion {
	c, err := pp.ts.completion.Get(pp.pieceKey())
	if err != nil {
		c.Err = errors.Join(c.Err, err)
	}
	if !c.Ok || c.Err != nil || !c.Complete {
		return c
	}
	// Verify every constituent file still exists with at least the required byte length.
	for fileIdx, ext := range pp.ts.segIndex.LocateIter(pp.extent()) {
		f := &pp.ts.files[fileIdx]
		f.mu.RLock()
		st, statErr := os.Stat(f.safePath)
		if errors.Is(statErr, fs.ErrNotExist) {
			st, statErr = os.Stat(f.partPath)
		}
		f.mu.RUnlock()
		if statErr != nil {
			if errors.Is(statErr, fs.ErrNotExist) {
				c.Complete = false
				pp.markIncompletePieces(f, 0)
				return c
			}
			c.Err = fmt.Errorf("checking file %q: %w", f.safePath, statErr)
			c.Complete = false
			return c
		}
		if st.Size() < ext.End() {
			c.Complete = false
			pp.markIncompletePieces(f, st.Size())
			return c
		}
	}
	return c
}

func (pp *pooledPiece) markIncompletePieces(f *pooledFileEntry, size int64) {
	if size >= f.length() || pp.ts.info.PieceLength <= 0 {
		return
	}
	pieceLen := pp.ts.info.PieceLength
	begin := int((f.torrentOffset() + size) / pieceLen)
	end := int((f.torrentOffset() + f.length() + pieceLen - 1) / pieceLen)
	for p := begin; p < end; p++ {
		if err := pp.ts.completion.Set(metainfo.PieceKey{InfoHash: pp.ts.infoHash, Index: p}, false); err != nil {
			log.Printf("[Torrent] Failed to mark piece %d incomplete: %v", p, err)
			return
		}
	}
}

func (pp *pooledPiece) allFilePiecesComplete(f *pooledFileEntry) (bool, error) {
	begin := f.beginPiece()
	end := f.endPiece()
	for cmpl := range storage.GetPieceCompletionRange(pp.ts.completion, pp.ts.infoHash, begin, end) {
		if cmpl.Err != nil {
			return false, cmpl.Err
		}
		if !cmpl.Ok || !cmpl.Complete {
			return false, nil
		}
	}
	return true, nil
}

func (pp *pooledPiece) MarkComplete() error {
	if err := pp.ts.completion.Set(pp.pieceKey(), true); err != nil {
		return err
	}
	// Do NOT fsync on every piece. Sync once when the whole file finishes and promote .part -> final.
	for fileIdx := range pp.ts.segIndex.LocateIter(pp.extent()) {
		f := &pp.ts.files[fileIdx]
		if f.promoted.Load() {
			continue
		}
		done, err := pp.allFilePiecesComplete(f)
		if err != nil {
			return err
		}
		if !done {
			continue
		}
		if err := pp.promoteFile(f); err != nil {
			return fmt.Errorf("promoting part file %q: %w", f.safePath, err)
		}
	}
	return nil
}

func (pp *pooledPiece) promoteFile(f *pooledFileEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.promoted.Load() {
		return nil
	}
	syncErr := pp.ts.pool.closePath(f.partPath, true)
	if syncErr != nil {
		log.Printf("[Torrent] Warning syncing completed file %q: %v", f.partPath, syncErr)
	}
	_ = pp.ts.pool.closePath(f.safePath, false)

	err := renameWithRetry(f.partPath, f.safePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if st, statErr := os.Stat(f.safePath); statErr == nil && st.Mode().IsRegular() && st.Size() >= f.length() {
				f.promoted.Store(true)
				return nil
			}
		}
		return err
	}
	f.promoted.Store(true)
	return nil
}

func (pp *pooledPiece) MarkNotComplete() error {
	if err := pp.ts.completion.Set(pp.pieceKey(), false); err != nil {
		return err
	}
	for fileIdx := range pp.ts.segIndex.LocateIter(pp.extent()) {
		f := &pp.ts.files[fileIdx]
		if !f.promoted.Load() {
			continue
		}
		f.mu.Lock()
		if f.promoted.Load() {
			_ = pp.ts.pool.closePath(f.safePath, false)
			_ = pp.ts.pool.closePath(f.partPath, false)
			if err := renameWithRetry(f.safePath, f.partPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				f.mu.Unlock()
				return fmt.Errorf("restoring part file %q: %w", f.safePath, err)
			}
			f.promoted.Store(false)
		}
		f.mu.Unlock()
	}
	return nil
}
