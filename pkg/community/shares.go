package community

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
	"github.com/google/uuid"
	"github.com/zeebo/blake3"
)

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SanitizeShareRelPath validates a relative file path inside a shared folder manifest.
// Rejects absolute paths, traversal segments, backslashes, NUL bytes, and Windows reserved device names.
func SanitizeShareRelPath(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("пустой или недопустимый путь файла")
	}
	if strings.ContainsRune(rel, '\\') || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("недопустимый путь: %s", rel)
	}
	if len(rel) >= 2 && rel[1] == ':' {
		return "", fmt.Errorf("абсолютный путь Windows запрещён: %s", rel)
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("обнаружен опасный сегмент пути: %s", rel)
		}
		base := strings.ToUpper(strings.TrimSuffix(p, filepath.Ext(p)))
		if windowsReservedNames[base] || windowsReservedNames[strings.ToUpper(p)] {
			return "", fmt.Errorf("зарезервированное имя файла Windows: %s", p)
		}
		if strings.HasSuffix(p, " ") || strings.HasSuffix(p, ".") {
			return "", fmt.Errorf("недопустимый символ в конце имени: %s", p)
		}
	}
	return strings.Join(parts, "/"), nil
}

func choosePieceSize(totalBytes int64) int64 {
	const (
		kib512 = 512 * 1024
		mib1   = 1024 * 1024
		mib4   = 4 * 1024 * 1024
		mib8   = 8 * 1024 * 1024
		gib1   = 1 * 1024 * 1024 * 1024
		gib8   = 8 * 1024 * 1024 * 1024
		gib32  = 32 * 1024 * 1024 * 1024
	)
	switch {
	case totalBytes < gib1:
		return kib512
	case totalBytes < gib8:
		return mib1
	case totalBytes < gib32:
		return mib4
	default:
		return mib8
	}
}

func choosePieceSizeForShare(totalBytes int64, isVideo bool) int64 {
	if !isVideo {
		return choosePieceSize(totalBytes)
	}
	const (
		kib512 = 512 * 1024
		mib1   = 1024 * 1024
		mib2   = 2 * 1024 * 1024
		gib1   = 1 * 1024 * 1024 * 1024
		gib4   = 4 * 1024 * 1024 * 1024
	)
	switch {
	case totalBytes < gib1:
		return kib512
	case totalBytes < gib4:
		return mib1
	default:
		return mib2
	}
}

type rawShareFile struct {
	absPath string
	relPath string
	size    int64
}

type fileSpan struct {
	fileIdx int
	start   int
	end     int
	isLast  bool
}

type pieceTask struct {
	idx   int
	buf   []byte // backing slice capacity == pieceSize; len == valid bytes
	spans []fileSpan
	refs  atomic.Int32
}

// hashRawFiles hashes rawFiles sequentially from disk using pooled piece-sized buffers,
// dispatching piece BLAKE3 hashing to a CPU worker pool and ordered file BLAKE3 hashing
// to a dedicated worker with zero extra copies.
func hashRawFiles(
	ctx context.Context,
	rawFiles []rawShareFile,
	totalBytes, pieceSize int64,
	onProgress func(relPath string, processed int64),
) ([]ShareFileEntry, []string, error) {
	emptySum := blake3.Sum256(nil)
	emptyHashHex := hex.EncodeToString(emptySum[:])

	files := make([]ShareFileEntry, len(rawFiles))
	if totalBytes == 0 {
		for i, rf := range rawFiles {
			files[i] = ShareFileEntry{
				RelPath: rf.relPath,
				Size:    0,
				BLAKE3:  emptyHashHex,
			}
		}
		return files, []string{}, nil
	}

	expectedPieces := int((totalBytes + pieceSize - 1) / pieceSize)
	pieceHashes := make([]string, expectedPieces)
	var extraMu sync.Mutex
	var extraPieces map[int]string

	numWorkers := runtime.NumCPU()
	if numWorkers < 2 {
		numWorkers = 2
	} else if numWorkers > 8 {
		numWorkers = 8
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	bufPool := sync.Pool{
		New: func() any {
			return &pieceTask{
				buf:   make([]byte, pieceSize),
				spans: make([]fileSpan, 0, 4),
			}
		},
	}
	releaseTask := func(t *pieceTask) {
		if t.refs.Add(-1) == 0 {
			t.buf = t.buf[:cap(t.buf)]
			t.spans = t.spans[:0]
			bufPool.Put(t)
		}
	}

	pieceCh := make(chan *pieceTask, numWorkers)
	fileCh := make(chan *pieceTask, numWorkers)

	var wg sync.WaitGroup
	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range pieceCh {
				if runCtx.Err() == nil {
					sum := blake3.Sum256(task.buf)
					h := hex.EncodeToString(sum[:])
					if task.idx < len(pieceHashes) {
						pieceHashes[task.idx] = h
					} else {
						extraMu.Lock()
						if extraPieces == nil {
							extraPieces = make(map[int]string)
						}
						extraPieces[task.idx] = h
						extraMu.Unlock()
					}
				}
				releaseTask(task)
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		fh := blake3.New()
		curFileIdx := -1
		for task := range fileCh {
			if runCtx.Err() == nil {
				for _, sp := range task.spans {
					if sp.fileIdx != curFileIdx {
						fh.Reset()
						curFileIdx = sp.fileIdx
					}
					if sp.end > sp.start {
						_, _ = fh.Write(task.buf[sp.start:sp.end])
					}
					if sp.isLast {
						files[sp.fileIdx].BLAKE3 = hex.EncodeToString(fh.Sum(nil))
						fh.Reset()
						curFileIdx = -1
					}
				}
			}
			releaseTask(task)
		}
	}()

	cur := bufPool.Get().(*pieceTask)
	cur.buf = cur.buf[:cap(cur.buf)]
	cur.spans = cur.spans[:0]
	filled := 0
	pieceIdx := 0
	var processed int64
	lastEmit := time.Time{}

	dispatchCurrent := func() {
		if filled == 0 {
			return
		}
		cur.idx = pieceIdx
		cur.buf = cur.buf[:filled]
		cur.refs.Store(2)
		pieceCh <- cur
		fileCh <- cur
		pieceIdx++
		cur = bufPool.Get().(*pieceTask)
		cur.buf = cur.buf[:cap(cur.buf)]
		cur.spans = cur.spans[:0]
		filled = 0
	}

	abort := func(err error) ([]ShareFileEntry, []string, error) {
		cancel()
		close(pieceCh)
		close(fileCh)
		wg.Wait()
		return nil, nil, err
	}

	for i, rf := range rawFiles {
		files[i] = ShareFileEntry{
			RelPath: rf.relPath,
			Size:    rf.size,
		}
		f, err := os.Open(rf.absPath)
		if err != nil {
			return abort(err)
		}
		var fileBytesRead int64
		for {
			if ctx.Err() != nil {
				_ = f.Close()
				return abort(ctx.Err())
			}
			n, rerr := f.Read(cur.buf[filled:cap(cur.buf)])
			if n > 0 {
				if len(cur.spans) > 0 && cur.spans[len(cur.spans)-1].fileIdx == i && cur.spans[len(cur.spans)-1].end == filled {
					cur.spans[len(cur.spans)-1].end = filled + n
				} else {
					cur.spans = append(cur.spans, fileSpan{
						fileIdx: i,
						start:   filled,
						end:     filled + n,
					})
				}
				filled += n
				fileBytesRead += int64(n)
				processed += int64(n)
				if onProgress != nil && time.Since(lastEmit) > 150*time.Millisecond {
					lastEmit = time.Now()
					onProgress(rf.relPath, processed)
				}
				if filled == cap(cur.buf) {
					if rerr == io.EOF {
						cur.spans[len(cur.spans)-1].isLast = true
					}
					dispatchCurrent()
				}
			}
			if rerr == io.EOF {
				if fileBytesRead == 0 {
					files[i].Size = 0
					files[i].BLAKE3 = emptyHashHex
				} else if n > 0 && len(cur.spans) > 0 && cur.spans[len(cur.spans)-1].fileIdx == i {
					cur.spans[len(cur.spans)-1].isLast = true
				} else if len(cur.spans) > 0 && cur.spans[len(cur.spans)-1].fileIdx == i {
					cur.spans[len(cur.spans)-1].isLast = true
				} else if n == 0 {
					// Previous read filled and dispatched cur exactly at EOF; emit zero-length finalize marker.
					cur.spans = append(cur.spans, fileSpan{
						fileIdx: i,
						start:   0,
						end:     0,
						isLast:  true,
					})
				}
				if fileBytesRead != rf.size {
					files[i].Size = fileBytesRead
				}
				break
			}
			if rerr != nil {
				_ = f.Close()
				return abort(rerr)
			}
		}
		_ = f.Close()
	}

	if filled > 0 {
		dispatchCurrent()
	} else if len(cur.spans) > 0 {
		cur.buf = cur.buf[:0]
		cur.refs.Store(1)
		fileCh <- cur
	} else {
		cur.buf = cur.buf[:cap(cur.buf)]
		cur.spans = cur.spans[:0]
		bufPool.Put(cur)
	}

	close(pieceCh)
	close(fileCh)
	wg.Wait()

	if pieceIdx <= len(pieceHashes) {
		pieceHashes = pieceHashes[:pieceIdx]
	} else {
		for idx := len(pieceHashes); idx < pieceIdx; idx++ {
			pieceHashes = append(pieceHashes, extraPieces[idx])
		}
	}
	return files, pieceHashes, nil
}

func computeManifestHash(files []ShareFileEntry, pieceSize int64, pieceHashes []string) string {
	h := blake3.New()
	_, _ = h.Write([]byte("ducke-share-manifest-v1\n"))
	_, _ = h.Write([]byte(strconv.FormatInt(pieceSize, 10) + "\n"))
	for _, f := range files {
		_, _ = h.Write([]byte(f.RelPath + "\x00" + strconv.FormatInt(f.Size, 10) + "\x00" + f.BLAKE3 + "\n"))
	}
	_, _ = h.Write([]byte("pieces\n"))
	for _, ph := range pieceHashes {
		_, _ = h.Write([]byte(ph + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func shareManifestSignBytes(m *SharedFolderManifest) []byte {
	return []byte(strings.Join([]string{
		"ducke-share-sign-v1",
		m.ShareID,
		m.RoomID,
		m.OwnerPeerID,
		m.ManifestHash,
		m.Title,
		m.Description,
		m.Version,
		strings.Join(m.Tags, ","),
		strconv.Itoa(m.SteamAppID),
		m.CustomCoverHash,
		strconv.FormatInt(m.TotalBytes, 10),
		strconv.Itoa(m.FileCount),
		strconv.FormatInt(m.PieceSize, 10),
		strconv.Itoa(m.PieceCount),
		strconv.FormatInt(m.UpdatedAt, 10),
	}, "\n"))
}

func shareMetaSignBytes(m *SharedFolderManifest) []byte {
	parts := []string{
		"ducke-share-meta-v1",
		m.ShareID,
		m.RoomID,
		m.OwnerPeerID,
		strconv.FormatInt(m.UpdatedAt, 10),
		m.Category,
	}
	if len(m.Meta) > 0 {
		keys := make([]string, 0, len(m.Meta))
		for k := range m.Meta {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+"="+m.Meta[k])
		}
	}
	return []byte(strings.Join(parts, "\n"))
}

// VerifyShareManifest verifies owner Ed25519 signature and optional full piece hash integrity.
func VerifyShareManifest(m *SharedFolderManifest, verifyFullHashes bool) error {
	pubB, err := base64.StdEncoding.DecodeString(m.OwnerPubKey)
	if err != nil || len(pubB) != ed25519.PublicKeySize {
		return errors.New("некорректный ownerPubKey манифеста")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubB)) != m.OwnerPeerID {
		return errors.New("ownerPeerId не совпадает с ownerPubKey")
	}
	sigB, err := base64.StdEncoding.DecodeString(m.OwnerSignature)
	if err != nil || len(sigB) != ed25519.SignatureSize {
		return errors.New("некорректная подпись манифеста")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubB), shareManifestSignBytes(m), sigB) {
		return errors.New("подпись манифеста расшаренной папки недействительна")
	}
	if m.OwnerMetaSignature != "" {
		metaSigB, err := base64.StdEncoding.DecodeString(m.OwnerMetaSignature)
		if err != nil || len(metaSigB) != ed25519.SignatureSize {
			return errors.New("некорректная подпись метаданных манифеста")
		}
		if !ed25519.Verify(ed25519.PublicKey(pubB), shareMetaSignBytes(m), metaSigB) {
			return errors.New("подпись метаданных расшаренной папки недействительна")
		}
	}
	if verifyFullHashes {
		if len(m.Files) == 0 && m.TotalBytes > 0 {
			return errors.New("в полном манифесте отсутствуют файлы")
		}
		for _, f := range m.Files {
			if _, err := SanitizeShareRelPath(f.RelPath); err != nil {
				return err
			}
		}
		if len(m.PieceHashes) != m.PieceCount {
			return errors.New("количество хэшей чанков не совпадает с pieceCount")
		}
		if computeManifestHash(m.Files, m.PieceSize, m.PieceHashes) != m.ManifestHash {
			return errors.New("хэш манифеста (BLAKE3) не совпадает")
		}
	}
	return nil
}

// CompactCopy returns a copy without the heavy PieceHashes slice for room-wide announcements.
func (m *SharedFolderManifest) CompactCopy() *SharedFolderManifest {
	cp := *m
	cp.PieceHashes = nil
	if len(cp.Files) > 200 {
		cp.Files = cp.Files[:200]
	}
	return &cp
}

// StartIndexAndPublishFolder registers a persistent background hashing task and begins indexing immediately.
func (s *CommunityService) StartIndexAndPublishFolder(req CreateShareRequest) (IndexTaskDTO, error) {
	roomRec, err := s.db.GetCommunityRoom(req.RoomID)
	if err != nil || roomRec == nil {
		return IndexTaskDTO{}, errors.New("комната не найдена")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filepath.Base(req.LocalPath)
	}
	cleanRoot, err := filepath.Abs(req.LocalPath)
	if err != nil {
		return IndexTaskDTO{}, err
	}
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return IndexTaskDTO{}, errors.New("указанный путь не является папкой")
	}

	now := time.Now().Unix()
	taskID := uuid.NewString()
	baseCtx := s.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	taskCtx, cancel := context.WithCancel(baseCtx)
	dto := IndexTaskDTO{
		TaskID:    taskID,
		RoomID:    req.RoomID,
		Title:     title,
		LocalPath: cleanRoot,
		Status:    "indexing",
		StartedAt: now,
		UpdatedAt: now,
	}

	s.indexMu.Lock()
	if s.indexTasks == nil {
		s.indexTasks = make(map[string]*managedIndexTask)
	}
	s.indexTasks[taskID] = &managedIndexTask{dto: dto, cancel: cancel}
	s.indexMu.Unlock()

	if s.emit != nil {
		s.emit("community:index:tasks", req.RoomID)
	}

	go func() {
		defer cancel()
		shareDTO, runErr := s.indexAndPublishFolder(taskCtx, req, taskID)
		s.indexMu.Lock()
		t := s.indexTasks[taskID]
		if t != nil {
			t.dto.SpeedBps = 0
			t.dto.CurrentFile = ""
			t.dto.UpdatedAt = time.Now().Unix()
			if runErr == nil && shareDTO != nil {
				t.dto.Status = "done"
				t.dto.ProgressPercent = 100
				t.dto.ProcessedBytes = shareDTO.TotalBytes
				t.dto.TotalBytes = shareDTO.TotalBytes
				t.dto.ShareID = shareDTO.ShareID
				t.dto.Error = ""
			} else if errors.Is(runErr, context.Canceled) || taskCtx.Err() == context.Canceled {
				t.dto.Status = "cancelled"
				t.dto.Error = ""
			} else {
				t.dto.Status = "error"
				if runErr != nil {
					t.dto.Error = runErr.Error()
				}
			}
		}
		s.indexMu.Unlock()
		if s.emit != nil {
			s.emit("community:index:tasks", req.RoomID)
		}
	}()

	return dto, nil
}

// GetIndexTasks returns background folder-hashing tasks for roomID (or all rooms if roomID is empty).
func (s *CommunityService) GetIndexTasks(roomID string) []IndexTaskDTO {
	s.indexMu.Lock()
	out := make([]IndexTaskDTO, 0, len(s.indexTasks))
	for _, t := range s.indexTasks {
		if roomID != "" && t.dto.RoomID != roomID {
			continue
		}
		out = append(out, t.dto)
	}
	s.indexMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		iActive := out[i].Status == "indexing"
		jActive := out[j].Status == "indexing"
		if iActive != jActive {
			return iActive
		}
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

// CancelIndexTask cancels an active folder-hashing task by taskID.
func (s *CommunityService) CancelIndexTask(taskID string) error {
	s.indexMu.Lock()
	t := s.indexTasks[taskID]
	if t == nil {
		s.indexMu.Unlock()
		return errors.New("задача не найдена")
	}
	if t.dto.Status != "indexing" {
		s.indexMu.Unlock()
		return nil
	}
	roomID := t.dto.RoomID
	cancel := t.cancel
	t.dto.Status = "cancelled"
	t.dto.SpeedBps = 0
	t.dto.UpdatedAt = time.Now().Unix()
	s.indexMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s.emit != nil {
		s.emit("community:index:tasks", roomID)
	}
	return nil
}

// ClearFinishedIndexTasks removes completed, cancelled, and failed tasks for roomID.
func (s *CommunityService) ClearFinishedIndexTasks(roomID string) {
	s.indexMu.Lock()
	for id, t := range s.indexTasks {
		if (roomID == "" || t.dto.RoomID == roomID) && t.dto.Status != "indexing" {
			delete(s.indexTasks, id)
		}
	}
	s.indexMu.Unlock()
	if s.emit != nil {
		s.emit("community:index:tasks", roomID)
	}
}

// IndexAndPublishFolder scans localPath, computes BLAKE3 file & piece hashes, stores metadata, and announces to room.
func (s *CommunityService) IndexAndPublishFolder(ctx context.Context, req CreateShareRequest) (*ShareDTO, error) {
	return s.indexAndPublishFolder(ctx, req, "")
}

func (s *CommunityService) indexAndPublishFolder(ctx context.Context, req CreateShareRequest, taskID string) (*ShareDTO, error) {
	roomRec, err := s.db.GetCommunityRoom(req.RoomID)
	if err != nil || roomRec == nil {
		return nil, errors.New("комната не найдена")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filepath.Base(req.LocalPath)
	}
	cleanRoot, err := filepath.Abs(req.LocalPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return nil, errors.New("указанный путь не является папкой")
	}

	// Collect regular files strictly inside cleanRoot (no escaping symlinks).
	var rawFiles []rawShareFile
	var totalBytes int64
	err = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if name == ".ducke.p2p.state" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(cleanRoot, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		safeRel, err := SanitizeShareRelPath(relSlash)
		if err != nil {
			return err
		}
		rawFiles = append(rawFiles, rawShareFile{absPath: p, relPath: safeRel, size: fi.Size()})
		totalBytes += fi.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(rawFiles) == 0 {
		return nil, errors.New("папка пуста")
	}
	sort.Slice(rawFiles, func(i, j int) bool { return rawFiles[i].relPath < rawFiles[j].relPath })

	// Process custom cover if supplied.
	customCoverHash, err := s.resolveCoverHash(ctx, req.RoomID, req.CustomCoverPath, req.CustomCoverDataURL, req.CustomCoverURL)
	if err != nil {
		return nil, err
	}

	isVideoShare := NormalizeShareCategory(req.Category) == ShareCategoryVideo
	if !isVideoShare {
		for _, rf := range rawFiles {
			if IsStreamableVideoPath(rf.relPath) {
				isVideoShare = true
				break
			}
		}
	}
	pieceSize := choosePieceSizeForShare(totalBytes, isVideoShare)
	if taskID != "" {
		s.indexMu.Lock()
		if t := s.indexTasks[taskID]; t != nil && t.dto.Status == "indexing" {
			t.dto.TotalBytes = totalBytes
			t.dto.UpdatedAt = time.Now().Unix()
		}
		s.indexMu.Unlock()
		if s.emit != nil {
			s.emit("community:index:tasks", req.RoomID)
		}
	}
	hashStart := time.Now()
	var onProgress func(relPath string, processed int64)
	if s.emit != nil || taskID != "" {
		onProgress = func(relPath string, processed int64) {
			pct := 0.0
			if totalBytes > 0 {
				pct = float64(processed) * 100 / float64(totalBytes)
			}
			elapsed := time.Since(hashStart).Seconds()
			if elapsed < 0.05 {
				elapsed = 0.05
			}
			speedBps := int64(float64(processed) / elapsed)
			if taskID != "" {
				s.indexMu.Lock()
				if t := s.indexTasks[taskID]; t != nil && t.dto.Status == "indexing" {
					t.dto.CurrentFile = relPath
					t.dto.ProcessedBytes = processed
					t.dto.TotalBytes = totalBytes
					t.dto.ProgressPercent = pct
					t.dto.SpeedBps = speedBps
					t.dto.UpdatedAt = time.Now().Unix()
				}
				s.indexMu.Unlock()
			}
			if s.emit != nil {
				s.emit("community:index:progress", IndexProgressEvent{
					RoomID:          req.RoomID,
					LocalPath:       cleanRoot,
					Title:           title,
					CurrentFile:     relPath,
					ProcessedBytes:  processed,
					TotalBytes:      totalBytes,
					ProgressPercent: pct,
				})
				if taskID != "" {
					s.emit("community:index:tasks", req.RoomID)
				}
			}
		}
	}
	files, pieceHashes, err := hashRawFiles(ctx, rawFiles, totalBytes, pieceSize, onProgress)
	if err != nil {
		return nil, err
	}
	if totalBytes == 0 {
		pieceHashes = []string{}
	}

	now := time.Now().Unix()
	manifestHash := computeManifestHash(files, pieceSize, pieceHashes)
	cleanedTags := cleanTags(req.Tags)
	manifest := &SharedFolderManifest{
		ShareID:         uuid.NewString(),
		RoomID:          req.RoomID,
		OwnerPeerID:     s.id.PeerID,
		OwnerPubKey:     base64.StdEncoding.EncodeToString(s.id.SignPub),
		ManifestHash:    manifestHash,
		Title:           title,
		Description:     strings.TrimSpace(req.Description),
		Version:         strings.TrimSpace(req.Version),
		Tags:            cleanedTags,
		Category:        InferShareCategory(req.Category, req.SteamAppID, cleanedTags, files),
		Meta:            CleanShareMeta(req.Meta),
		SteamAppID:      req.SteamAppID,
		CustomCoverHash: customCoverHash,
		TotalBytes:      totalBytes,
		FileCount:       len(files),
		PieceSize:       pieceSize,
		PieceCount:      len(pieceHashes),
		PieceHashes:     pieceHashes,
		Files:           files,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	var previousHash string
	if req.ReplaceShareID != "" {
		prev, _ := s.db.GetCommunityShare(req.ReplaceShareID)
		if prev == nil || prev.RoomID != req.RoomID || prev.OwnerPeerID != s.id.PeerID {
			return nil, errors.New("нет прав на обновление")
		}
		if err := s.archiveQuality(prev); err != nil {
			return nil, err
		}
		previousHash = prev.ManifestHash
		manifest.ShareID = prev.ShareID
		manifest.CreatedAt = prev.CreatedAt
		now = max(now, prev.UpdatedAt+1)
		manifest.UpdatedAt = now
		if req.CustomCoverPath == "" && req.CustomCoverDataURL == "" && req.CustomCoverURL == "" {
			manifest.CustomCoverHash = prev.CustomCoverHash
			customCoverHash = prev.CustomCoverHash
		}
	}
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareManifestSignBytes(manifest)))
	manifest.OwnerMetaSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareMetaSignBytes(manifest)))
	mJSON, _ := json.Marshal(manifest)

	rec := database.CommunityShareRecord{
		ShareID:         manifest.ShareID,
		RoomID:          manifest.RoomID,
		OwnerPeerID:     manifest.OwnerPeerID,
		ManifestHash:    manifest.ManifestHash,
		Title:           manifest.Title,
		Description:     manifest.Description,
		Version:         manifest.Version,
		Tags:            manifest.Tags,
		SteamAppID:      manifest.SteamAppID,
		CustomCoverHash: manifest.CustomCoverHash,
		TotalBytes:      manifest.TotalBytes,
		FileCount:       manifest.FileCount,
		ManifestJSON:    string(mJSON),
		LocalPath:       cleanRoot,
		IsSeeding:       true,
		CreatedAt:       manifest.CreatedAt,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityShare(rec); err != nil {
		return nil, err
	}

	if previousHash != "" && previousHash != manifest.ManifestHash {
		s.unregisterLocalSeederIfUnused(previousHash, manifest.ShareID)
		s.clearRemoteSeedersIfUnused(previousHash)
	}
	if s.transfer != nil {
		s.transfer.RegisterLocalSeeder(manifest, cleanRoot)
	}

	// Broadcast compact manifest announcement to room peers
	compactJSON, _ := json.Marshal(manifest.CompactCopy())
	s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
		Type:         "share_announce",
		RoomID:       req.RoomID,
		ShareID:      manifest.ShareID,
		ManifestHash: manifest.ManifestHash,
		ShareJSON:    compactJSON,
		IsSeeding:    true,
	}, "")

	if req.PostInChat {
		att, _ := json.Marshal(map[string]any{
			"shareId":    manifest.ShareID,
			"title":      manifest.Title,
			"version":    manifest.Version,
			"category":   manifest.Category,
			"meta":       manifest.Meta,
			"totalBytes": manifest.TotalBytes,
			"fileCount":  manifest.FileCount,
			"steamAppId": manifest.SteamAppID,
			"coverHash":  manifest.CustomCoverHash,
		})
		_, _ = s.SendRoomMessage(req.RoomID, "share_card", manifest.Title, "", string(att))
	}

	if s.emit != nil {
		s.emit("community:index:progress", IndexProgressEvent{
			RoomID:          req.RoomID,
			LocalPath:       cleanRoot,
			Title:           title,
			ProcessedBytes:  totalBytes,
			TotalBytes:      totalBytes,
			ProgressPercent: 100,
			Done:            true,
		})
		s.emit("community:shares:updated", req.RoomID)
	}

	dto := s.shareRecordToDTO(rec)
	return &dto, nil
}

// CheckShareLocalChanges quickly compares file paths and sizes in an owned share's local folder against its manifest.
func (s *CommunityService) CheckShareLocalChanges(shareID string) (*ShareFolderDiffDTO, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return nil, errors.New("только владелец может проверять изменения локальной папки")
	}
	var manifest SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, errors.New("повреждённый манифест раздачи")
	}
	diff := &ShareFolderDiffDTO{
		PrevFiles: len(manifest.Files),
		PrevBytes: manifest.TotalBytes,
	}
	if rec.LocalPath == "" {
		diff.MissingFolder = true
		return diff, nil
	}
	info, err := os.Stat(rec.LocalPath)
	if err != nil || !info.IsDir() {
		diff.MissingFolder = true
		return diff, nil
	}
	prevMap := make(map[string]int64, len(manifest.Files))
	for _, fe := range manifest.Files {
		prevMap[fe.RelPath] = fe.Size
	}
	seen := make(map[string]struct{}, len(manifest.Files))
	_ = filepath.WalkDir(rec.LocalPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.Name() == ".ducke.p2p.state" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(rec.LocalPath, p)
		if err != nil {
			return nil
		}
		safeRel, err := SanitizeShareRelPath(filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		diff.CurrentFiles++
		diff.CurrentBytes += fi.Size()
		seen[safeRel] = struct{}{}
		prevSize, existed := prevMap[safeRel]
		if !existed {
			diff.AddedFiles++
		} else if prevSize != fi.Size() {
			diff.ModifiedFiles++
		}
		return nil
	})
	for rel := range prevMap {
		if _, ok := seen[rel]; !ok {
			diff.RemovedFiles++
		}
	}
	diff.HasChanges = diff.AddedFiles > 0 || diff.RemovedFiles > 0 || diff.ModifiedFiles > 0
	return diff, nil
}

// ReindexSharedFolder starts a background re-indexing job for an owned share while keeping its ShareID and metadata.
func (s *CommunityService) ReindexSharedFolder(roomID, shareID string, postInChat bool) (IndexTaskDTO, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return IndexTaskDTO{}, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return IndexTaskDTO{}, errors.New("только владелец может переиндексировать раздачу")
	}
	if rec.LocalPath == "" {
		return IndexTaskDTO{}, errors.New("локальная папка раздачи не указана")
	}
	if info, err := os.Stat(rec.LocalPath); err != nil || !info.IsDir() {
		return IndexTaskDTO{}, errors.New("локальная папка раздачи недоступна")
	}
	var manifest SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	return s.StartIndexAndPublishFolder(CreateShareRequest{
		ReplaceShareID: shareID,
		RoomID:         roomID,
		LocalPath:      rec.LocalPath,
		Title:          rec.Title,
		Description:    rec.Description,
		Version:        rec.Version,
		Tags:           rec.Tags,
		Category:       manifest.Category,
		Meta:           manifest.Meta,
		SteamAppID:     rec.SteamAppID,
		PostInChat:     postInChat,
	})
}

// UpdateSharedFolder updates editable metadata of an owned share and re-broadcasts.
func (s *CommunityService) UpdateSharedFolder(req UpdateShareRequest) (*ShareDTO, error) {
	rec, err := s.db.GetCommunityShare(req.ShareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return nil, errors.New("редактировать раздачу может только её владелец")
	}
	var manifest SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Title) != "" {
		manifest.Title = strings.TrimSpace(req.Title)
	}
	manifest.Description = strings.TrimSpace(req.Description)
	manifest.Version = strings.TrimSpace(req.Version)
	manifest.Tags = cleanTags(req.Tags)
	if c := NormalizeShareCategory(req.Category); c != "" {
		manifest.Category = c
	} else {
		manifest.Category = InferShareCategory(manifest.Category, req.SteamAppID, manifest.Tags, manifest.Files)
	}
	manifest.Meta = CleanShareMeta(req.Meta)
	manifest.SteamAppID = req.SteamAppID
	if req.ClearCover {
		manifest.CustomCoverHash = ""
	} else if req.CustomCoverPath != "" || req.CustomCoverDataURL != "" || req.CustomCoverURL != "" {
		h, err := s.resolveCoverHash(context.Background(), rec.RoomID, req.CustomCoverPath, req.CustomCoverDataURL, req.CustomCoverURL)
		if err != nil {
			return nil, err
		}
		manifest.CustomCoverHash = h
	}
	manifest.UpdatedAt = max(time.Now().Unix(), manifest.UpdatedAt+1)
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareManifestSignBytes(&manifest)))
	manifest.OwnerMetaSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareMetaSignBytes(&manifest)))
	mJSON, _ := json.Marshal(&manifest)

	rec.Title = manifest.Title
	rec.Description = manifest.Description
	rec.Version = manifest.Version
	rec.Tags = manifest.Tags
	rec.SteamAppID = manifest.SteamAppID
	rec.CustomCoverHash = manifest.CustomCoverHash
	rec.ManifestJSON = string(mJSON)
	rec.UpdatedAt = manifest.UpdatedAt
	if err := s.db.UpsertCommunityShare(*rec); err != nil {
		return nil, err
	}

	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      manifest.ShareID,
			ManifestHash: manifest.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    rec.IsSeeding && rec.LocalPath != "",
		}, "")
	}
	if s.emit != nil {
		s.emit("community:shares:updated", rec.RoomID)
	}
	dto := s.shareRecordToDTO(*rec)
	return &dto, nil
}

func (s *CommunityService) isAuthorizedRoomPeer(fromPeerID, roomID string) (*database.CommunityRoomRecord, *crypto.RoomManifest, bool) {
	if roomID == "" || s.db == nil {
		return nil, nil, false
	}
	roomRec, _ := s.db.GetCommunityRoom(roomID)
	if roomRec == nil {
		return nil, nil, false
	}
	var roomManifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
	if fromPeerID != "" && roomManifest.IsBanned(fromPeerID) {
		return nil, nil, false
	}
	if s.mesh != nil && fromPeerID != "" && !s.mesh.IsPeerInRendezvous(fromPeerID, roomRec.RendezvousID) {
		return nil, nil, false
	}
	return roomRec, &roomManifest, true
}

func (s *CommunityService) handleShareAnnounce(fromPeerID string, msg CtrlMessage) {
	if len(msg.ShareJSON) == 0 {
		return
	}
	var m SharedFolderManifest
	if json.Unmarshal(msg.ShareJSON, &m) != nil {
		return
	}
	if len(m.Title) > 512 || len(m.Description) > 4096 || len(m.Tags) > 16 || len(m.Meta) > 16 {
		return
	}
	for _, f := range m.Files {
		if _, err := SanitizeShareRelPath(f.RelPath); err != nil {
			return
		}
	}
	if err := VerifyShareManifest(&m, false); err != nil {
		return
	}
	_, roomManifestPtr, ok := s.isAuthorizedRoomPeer(fromPeerID, m.RoomID)
	if !ok {
		return
	}
	roomManifest := *roomManifestPtr
	if roomManifest.IsBanned(m.OwnerPeerID) {
		return
	}
	if tombRec, _ := s.db.GetShareTombstone(m.ShareID); tombRec != nil {
		var tomb ShareTombstone
		if json.Unmarshal([]byte(tombRec.TombstoneJSON), &tomb) == nil &&
			tomb.DeletedAt >= m.CreatedAt &&
			(tomb.DeletedByPeerID == m.OwnerPeerID || roomManifest.IsModerator(tomb.DeletedByPeerID)) &&
			VerifyShareTombstone(&tomb, &roomManifest, nil) == nil {
			_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:         "share_delete",
				RoomID:       m.RoomID,
				ShareID:      m.ShareID,
				ManifestHash: m.ManifestHash,
				Tombstone:    &tomb,
			})
			return
		}
	}
	existing, _ := s.db.GetCommunityShare(m.ShareID)
	if existing != nil && (existing.RoomID != m.RoomID || existing.OwnerPeerID != m.OwnerPeerID) {
		return
	}
	// Local changes to seeding state also touch the SQLite timestamp. Only
	// the owner's signed manifest can establish the order of publications.
	var prev SharedFolderManifest
	skipDBUpsert := existing != nil && json.Unmarshal([]byte(existing.ManifestJSON), &prev) == nil && prev.UpdatedAt > m.UpdatedAt
	if !skipDBUpsert && existing != nil && existing.ManifestHash != m.ManifestHash {
		if s.archiveQuality(existing) != nil {
			return
		}
	}
	if !skipDBUpsert {
		// Preserve existing full manifest if we already downloaded it and hash didn't change
		manifestJSON := string(msg.ShareJSON)
		if existing != nil && existing.ManifestHash == m.ManifestHash && len(existing.ManifestJSON) > len(manifestJSON) {
			var full SharedFolderManifest
			if json.Unmarshal([]byte(existing.ManifestJSON), &full) == nil && len(full.PieceHashes) == full.PieceCount {
				full.Title = m.Title
				full.Description = m.Description
				full.Version = m.Version
				full.Tags = m.Tags
				full.Category = m.Category
				full.Meta = m.Meta
				full.SteamAppID = m.SteamAppID
				full.CustomCoverHash = m.CustomCoverHash
				full.UpdatedAt = m.UpdatedAt
				full.OwnerSignature = m.OwnerSignature
				full.OwnerMetaSignature = m.OwnerMetaSignature
				if b, err := json.Marshal(&full); err == nil {
					manifestJSON = string(b)
				}
			}
		}
		_ = s.db.UpsertCommunityShare(database.CommunityShareRecord{
			ShareID:         m.ShareID,
			RoomID:          m.RoomID,
			OwnerPeerID:     m.OwnerPeerID,
			ManifestHash:    m.ManifestHash,
			Title:           m.Title,
			Description:     m.Description,
			Version:         m.Version,
			Tags:            m.Tags,
			SteamAppID:      m.SteamAppID,
			CustomCoverHash: m.CustomCoverHash,
			TotalBytes:      m.TotalBytes,
			FileCount:       m.FileCount,
			ManifestJSON:    manifestJSON,
			CreatedAt:       m.CreatedAt,
			UpdatedAt:       m.UpdatedAt,
		})
	}
	if !skipDBUpsert && (existing == nil || existing.ManifestHash != m.ManifestHash) {
		if existing != nil {
			s.unregisterLocalSeederIfUnused(existing.ManifestHash, m.ShareID)
			s.clearRemoteSeedersIfUnused(existing.ManifestHash)
		}
		s.qRefreshAfterShare(fromPeerID, m.RoomID)
	}
	if s.transfer != nil && !skipDBUpsert {
		if msg.IsSeeding {
			s.transfer.NoteRemoteSeeder(m.ManifestHash, fromPeerID)
		} else {
			s.transfer.RemoveRemoteSeeder(m.ManifestHash, fromPeerID)
		}
	}
	if s.emit != nil {
		s.emit("community:shares:updated", m.RoomID)
	}
}

// SetShareSeeding toggles local seeding for a share and broadcasts the updated seeding state to room peers.
func (s *CommunityService) SetShareSeeding(shareID string, enabled bool) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return errors.New("раздача не найдена")
	}
	var manifest SharedFolderManifest
	haveManifest := json.Unmarshal([]byte(rec.ManifestJSON), &manifest) == nil
	var mPtr *SharedFolderManifest
	if haveManifest {
		mPtr = &manifest
	}
	if enabled {
		switch s.checkLocalShareHealth(rec.LocalPath, mPtr) {
		case shareHealthDriveOffline:
			s.healthMu.Lock()
			s.drivePaused[shareID] = true
			delete(s.missingStrikes, shareID)
			s.healthMu.Unlock()
			s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)
			return errors.New("диск с папкой временно недоступен — подключите накопитель")
		case shareHealthMissing:
			s.handleMissingLocalShare(*rec, mPtr)
			return errors.New("папка или её файлы были удалены с компьютера")
		}
		s.clearShareHealthState(shareID)
	} else {
		s.healthMu.Lock()
		delete(s.drivePaused, shareID)
		s.healthMu.Unlock()
	}

	if err := s.db.SetShareSeeding(shareID, enabled, ""); err != nil {
		return err
	}
	isSeedingNow := enabled && rec.LocalPath != ""

	if s.transfer != nil {
		if isSeedingNow {
			if haveManifest && len(manifest.PieceHashes) == manifest.PieceCount {
				s.transfer.RegisterLocalSeeder(&manifest, rec.LocalPath)
			} else if full, ferr := s.FetchFullManifest(context.Background(), rec.RoomID, shareID); ferr == nil {
				manifest = *full
				haveManifest = true
				s.transfer.RegisterLocalSeeder(&manifest, rec.LocalPath)
			}
		} else {
			s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)
		}
	}

	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil && haveManifest {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    isSeedingNow,
		}, "")
		if isSeedingNow && s.transfer != nil {
			for _, pid := range s.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
				s.transfer.SendHaveNotification(pid, rec.ManifestHash, manifest.PieceCount)
			}
		}
	}
	if s.emit != nil {
		s.emit("community:shares:updated", rec.RoomID)
	}
	return nil
}

func shareTombstoneSignBytes(t *ShareTombstone) []byte {
	return []byte(strings.Join([]string{
		"ducke-share-tombstone-v1",
		t.ShareID,
		t.RoomID,
		t.OwnerPeerID,
		t.DeletedByPeerID,
		strconv.FormatInt(t.DeletedAt, 10),
	}, "\n"))
}

// VerifyShareTombstone validates a signed deletion record and checks owner/moderator authorization.
func VerifyShareTombstone(t *ShareTombstone, roomManifest *crypto.RoomManifest, existingShare *database.CommunityShareRecord) error {
	if t == nil || t.ShareID == "" || t.RoomID == "" || t.DeletedByPeerID == "" {
		return errors.New("некорректная запись удаления раздачи")
	}
	pubB, err := base64.StdEncoding.DecodeString(t.DeletedByPubKey)
	if err != nil || len(pubB) != ed25519.PublicKeySize {
		return errors.New("некорректный ключ автора удаления раздачи")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubB)) != t.DeletedByPeerID {
		return errors.New("deletedByPeerId не совпадает с ключом")
	}
	sigB, err := base64.StdEncoding.DecodeString(t.Signature)
	if err != nil || len(sigB) != ed25519.SignatureSize {
		return errors.New("некорректная подпись удаления раздачи")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubB), shareTombstoneSignBytes(t), sigB) {
		return errors.New("подпись удаления раздачи недействительна")
	}
	if roomManifest != nil && roomManifest.IsModerator(t.DeletedByPeerID) {
		return nil
	}
	if existingShare != nil && existingShare.OwnerPeerID == t.DeletedByPeerID {
		return nil
	}
	if existingShare == nil && t.OwnerPeerID != "" && t.OwnerPeerID == t.DeletedByPeerID {
		return nil
	}
	return errors.New("недостаточно прав для удаления раздачи из комнаты")
}

// DeleteSharedFolder removes a shared folder locally. If called by the share owner or a room
// owner/moderator, it also records a signed tombstone and broadcasts share_delete to the room.
func (s *CommunityService) DeleteSharedFolder(roomID, shareID string) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil {
		return err
	}
	if rec == nil {
		return nil
	}
	s.clearShareHealthState(shareID)
	s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)

	roomRec, _ := s.db.GetCommunityRoom(rec.RoomID)
	var roomManifest crypto.RoomManifest
	if roomRec != nil {
		_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
	}
	canDeleteForRoom := rec.OwnerPeerID == s.id.PeerID || (roomRec != nil && roomManifest.IsModerator(s.id.PeerID))

	if canDeleteForRoom {
		tomb := &ShareTombstone{
			ShareID:         rec.ShareID,
			RoomID:          rec.RoomID,
			OwnerPeerID:     rec.OwnerPeerID,
			DeletedByPeerID: s.id.PeerID,
			DeletedByPubKey: base64.StdEncoding.EncodeToString(s.id.SignPub),
			DeletedAt:       time.Now().Unix(),
		}
		tomb.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareTombstoneSignBytes(tomb)))
		tombJSON, _ := json.Marshal(tomb)
		_ = s.db.UpsertShareTombstone(database.CommunityShareTombstoneRecord{
			ShareID:       tomb.ShareID,
			RoomID:        tomb.RoomID,
			DeletedBy:     tomb.DeletedByPeerID,
			DeletedAt:     tomb.DeletedAt,
			TombstoneJSON: string(tombJSON),
		})
		if err := s.db.DeleteCommunityShare(shareID); err != nil {
			return err
		}
		s.clearRemoteSeedersIfUnused(rec.ManifestHash)
		if roomRec != nil {
			s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
				Type:         "share_delete",
				RoomID:       rec.RoomID,
				ShareID:      rec.ShareID,
				ManifestHash: rec.ManifestHash,
				Tombstone:    tomb,
			}, "")
		}
	} else {
		if rec.IsSeeding && roomRec != nil {
			var m SharedFolderManifest
			if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil {
				compactJSON, _ := json.Marshal(m.CompactCopy())
				s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
					Type:         "share_announce",
					RoomID:       rec.RoomID,
					ShareID:      rec.ShareID,
					ManifestHash: rec.ManifestHash,
					ShareJSON:    compactJSON,
					IsSeeding:    false,
				}, "")
			}
		}
		if err := s.db.DeleteCommunityShare(shareID); err != nil {
			return err
		}
	}

	if s.emit != nil {
		s.emit("community:shares:updated", rec.RoomID)
	}
	return nil
}

func (s *CommunityService) handleShareDelete(fromPeerID string, msg CtrlMessage) {
	if msg.Tombstone == nil {
		return
	}
	roomRec, roomManifestPtr, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.Tombstone.RoomID)
	if !ok {
		return
	}
	roomManifest := *roomManifestPtr
	if roomManifest.IsBanned(msg.Tombstone.DeletedByPeerID) {
		return
	}
	existing, _ := s.db.GetCommunityShare(msg.Tombstone.ShareID)
	if err := VerifyShareTombstone(msg.Tombstone, &roomManifest, existing); err != nil {
		return
	}
	tombJSON, _ := json.Marshal(msg.Tombstone)
	_ = s.db.UpsertShareTombstone(database.CommunityShareTombstoneRecord{
		ShareID:       msg.Tombstone.ShareID,
		RoomID:        msg.Tombstone.RoomID,
		DeletedBy:     msg.Tombstone.DeletedByPeerID,
		DeletedAt:     msg.Tombstone.DeletedAt,
		TombstoneJSON: string(tombJSON),
	})
	if existing != nil {
		s.clearShareHealthState(existing.ShareID)
		s.unregisterLocalSeederIfUnused(existing.ManifestHash, existing.ShareID)
		_ = s.db.DeleteCommunityShare(existing.ShareID)
		s.clearRemoteSeedersIfUnused(existing.ManifestHash)
		if s.emit != nil {
			s.emit("community:shares:updated", roomRec.RoomID)
		}
	}
}

func (s *CommunityService) handleShareListRequest(fromPeerID string, msg CtrlMessage) {
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.RoomID); !ok {
		return
	}
	shares, err := s.db.GetRoomShares(msg.RoomID)
	if err != nil {
		return
	}
	for _, rec := range shares {
		var m SharedFolderManifest
		if json.Unmarshal([]byte(rec.ManifestJSON), &m) != nil {
			continue
		}
		seedingNow := rec.IsSeeding && rec.LocalPath != "" && !s.isShareDrivePaused(rec.ShareID)
		compactJSON, _ := json.Marshal(m.CompactCopy())
		_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    seedingNow,
		})
		if seedingNow && s.transfer != nil {
			s.transfer.SendHaveNotification(fromPeerID, rec.ManifestHash, m.PieceCount)
		}
	}
	if tombstones, err := s.db.GetRoomShareTombstones(msg.RoomID); err == nil {
		var roomManifest crypto.RoomManifest
		if roomRec, _ := s.db.GetCommunityRoom(msg.RoomID); roomRec != nil {
			_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
		}
		for _, tr := range tombstones {
			var tomb ShareTombstone
			if json.Unmarshal([]byte(tr.TombstoneJSON), &tomb) != nil {
				continue
			}
			if VerifyShareTombstone(&tomb, &roomManifest, nil) != nil {
				continue
			}
			_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:      "share_delete",
				RoomID:    msg.RoomID,
				ShareID:   tr.ShareID,
				Tombstone: &tomb,
			})
		}
	}
}

const (
	manifestInlineLimit  = 32 * 1024
	manifestChunkRawSize = 12 * 1024
	manifestMaxChunks    = 4096
	manifestMaxAsmBytes  = 32 * 1024 * 1024
	manifestMaxGunzipped = 64 * 1024 * 1024
)

type manifestChunkAssembly struct {
	chunks     [][]byte
	received   int
	totalBytes int
	compressed bool
	createdAt  time.Time
}

func (s *CommunityService) handleFullManifestRequest(fromPeerID string, msg CtrlMessage) {
	rec, _ := s.db.GetCommunityShare(msg.ShareID)
	if rec == nil {
		return
	}
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, rec.RoomID); !ok {
		return
	}
	raw := []byte(rec.ManifestJSON)
	// Only answer if we actually hold a full manifest (not a 200-file compact room preview).
	var m SharedFolderManifest
	if json.Unmarshal(raw, &m) != nil || len(m.PieceHashes) != m.PieceCount || (m.TotalBytes > 0 && len(m.Files) == 0) {
		return
	}
	if len(raw) <= manifestInlineLimit {
		if err := s.mesh.SendCtrl(fromPeerID, CtrlMessage{
			Type:         "share_manifest_resp",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    raw,
		}); err != nil {
			log.Printf("[Community/Shares] failed to send inline manifest %s to %s: %v", rec.ShareID, fromPeerID, err)
		}
		return
	}

	roomID, shareID, manifestHash := rec.RoomID, rec.ShareID, rec.ManifestHash
	sendKey := fromPeerID + ":" + shareID
	s.manifestSendMu.Lock()
	if s.manifestSending == nil {
		s.manifestSending = make(map[string]time.Time)
	}
	if startedAt, active := s.manifestSending[sendKey]; active && time.Since(startedAt) < 20*time.Second {
		s.manifestSendMu.Unlock()
		return
	}
	s.manifestSending[sendKey] = time.Now()
	s.manifestSendMu.Unlock()

	go func() {
		defer func() {
			s.manifestSendMu.Lock()
			delete(s.manifestSending, sendKey)
			s.manifestSendMu.Unlock()
		}()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(raw); err != nil {
			_ = gz.Close()
			log.Printf("[Community/Shares] gzip write failed for manifest %s: %v", shareID, err)
			return
		}
		if err := gz.Close(); err != nil {
			log.Printf("[Community/Shares] gzip close failed for manifest %s: %v", shareID, err)
			return
		}
		payload := buf.Bytes()
		total := (len(payload) + manifestChunkRawSize - 1) / manifestChunkRawSize
		if total <= 0 || total > manifestMaxChunks {
			log.Printf("[Community/Shares] manifest %s chunk count out of bounds: %d", shareID, total)
			return
		}
		isRelayed := s.mesh.IsRelayed(fromPeerID)
		for i := 0; i < total; i++ {
			for wait := 0; wait < 1000 && s.mesh.CtrlBufferedAmount(fromPeerID) > 64*1024; wait++ {
				if s.ctx != nil && s.ctx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			if isRelayed && i > 0 {
				// Respect TURN 32 KB/s limiter so ICE keepalives never starve.
				time.Sleep(600 * time.Millisecond)
			}
			start := i * manifestChunkRawSize
			end := start + manifestChunkRawSize
			if end > len(payload) {
				end = len(payload)
			}
			chunk := make([]byte, end-start)
			copy(chunk, payload[start:end])
			if err := s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:         "share_manifest_chunk",
				RoomID:       roomID,
				ShareID:      shareID,
				ManifestHash: manifestHash,
				ChunkIndex:   i,
				TotalChunks:  total,
				Compressed:   true,
				ShareJSON:    chunk,
			}); err != nil {
				log.Printf("[Community/Shares] failed to send manifest %s chunk %d/%d to %s: %v", shareID, i+1, total, fromPeerID, err)
				return
			}
		}
	}()
}

func (s *CommunityService) handleFullManifestChunk(fromPeerID string, msg CtrlMessage) {
	if msg.TotalChunks <= 0 || msg.TotalChunks > manifestMaxChunks || msg.ChunkIndex < 0 || msg.ChunkIndex >= msg.TotalChunks {
		return
	}
	if msg.ShareID == "" || msg.ManifestHash == "" || len(msg.ShareJSON) == 0 {
		return
	}
	if s.transfer != nil && !s.transfer.HasManifestWaiter(msg.ShareID) {
		return
	}
	if msg.RoomID != "" {
		if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.RoomID); !ok {
			return
		}
	}
	key := fromPeerID + ":" + msg.ShareID + ":" + msg.ManifestHash
	now := time.Now()

	s.manifestAsmMu.Lock()
	if s.manifestAsm == nil {
		s.manifestAsm = make(map[string]*manifestChunkAssembly)
	}
	for k, a := range s.manifestAsm {
		if now.Sub(a.createdAt) > 60*time.Second {
			delete(s.manifestAsm, k)
		}
	}
	asm := s.manifestAsm[key]
	if asm == nil || len(asm.chunks) != msg.TotalChunks {
		asm = &manifestChunkAssembly{
			chunks:     make([][]byte, msg.TotalChunks),
			compressed: msg.Compressed,
			createdAt:  now,
		}
		s.manifestAsm[key] = asm
	}
	if asm.chunks[msg.ChunkIndex] == nil {
		if asm.totalBytes+len(msg.ShareJSON) > manifestMaxAsmBytes {
			delete(s.manifestAsm, key)
			s.manifestAsmMu.Unlock()
			return
		}
		cp := make([]byte, len(msg.ShareJSON))
		copy(cp, msg.ShareJSON)
		asm.chunks[msg.ChunkIndex] = cp
		asm.received++
		asm.totalBytes += len(cp)
		if s.transfer != nil {
			s.transfer.NotifyManifestProgress(msg.ShareID)
		}
	}
	if asm.received < msg.TotalChunks {
		s.manifestAsmMu.Unlock()
		return
	}
	chunks := asm.chunks
	compressed := asm.compressed
	totalBytes := asm.totalBytes
	delete(s.manifestAsm, key)
	s.manifestAsmMu.Unlock()

	joined := make([]byte, 0, totalBytes)
	for _, c := range chunks {
		joined = append(joined, c...)
	}
	fullJSON := joined
	if compressed {
		gz, err := gzip.NewReader(bytes.NewReader(joined))
		if err != nil {
			return
		}
		decompressed, err := io.ReadAll(io.LimitReader(gz, manifestMaxGunzipped))
		_ = gz.Close()
		if err != nil {
			return
		}
		fullJSON = decompressed
	}
	s.handleFullManifestResponse(fromPeerID, CtrlMessage{
		RoomID:       msg.RoomID,
		ShareID:      msg.ShareID,
		ManifestHash: msg.ManifestHash,
		ShareJSON:    fullJSON,
	})
}

func (s *CommunityService) handleFullManifestResponse(fromPeerID string, msg CtrlMessage) {
	var m SharedFolderManifest
	if json.Unmarshal(msg.ShareJSON, &m) != nil {
		return
	}
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, m.RoomID); !ok {
		return
	}
	if err := VerifyShareManifest(&m, true); err != nil {
		return
	}
	existing, _ := s.db.GetCommunityShare(m.ShareID)
	if existing == nil || existing.RoomID != m.RoomID || existing.OwnerPeerID != m.OwnerPeerID || existing.ManifestHash != m.ManifestHash {
		return
	}
	existing.ManifestJSON = string(msg.ShareJSON)
	_ = s.db.UpsertCommunityShare(*existing)
	if s.transfer != nil {
		s.transfer.DeliverManifestResponse(m.ShareID, &m)
	}
}

// FetchFullManifest retrieves and cryptographically verifies the full piece-hash manifest from any online seeder.
func (s *CommunityService) FetchFullManifest(ctx context.Context, roomID, shareID string) (*SharedFolderManifest, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	var m SharedFolderManifest
	if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil && len(m.PieceHashes) == m.PieceCount && (m.PieceCount > 0 || m.TotalBytes == 0) {
		if VerifyShareManifest(&m, true) == nil {
			return &m, nil
		}
	}
	roomRec, _ := s.db.GetCommunityRoom(roomID)
	if roomRec == nil {
		return nil, errors.New("комната не найдена")
	}

	waitCh, progressCh := s.transfer.RegisterManifestWaiter(shareID)
	defer s.transfer.RemoveManifestWaiter(shareID)

	sendReq := func() int {
		peers := s.mesh.ConnectedRoomPeers(roomRec.RendezvousID)
		for _, pid := range peers {
			_ = s.mesh.SendCtrl(pid, CtrlMessage{
				Type:         "share_manifest_req",
				RoomID:       roomID,
				ShareID:      shareID,
				ManifestHash: rec.ManifestHash,
			})
		}
		return len(peers)
	}
	if sendReq() == 0 {
		return nil, errors.New("в комнате нет онлайн-участников")
	}
	resetTimer := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
	}
	idleTimer := time.NewTimer(20 * time.Second)
	defer idleTimer.Stop()
	retryTimer := time.NewTimer(3 * time.Second)
	defer retryTimer.Stop()
	maxTimer := time.NewTimer(120 * time.Second)
	defer maxTimer.Stop()
	for {
		select {
		case got := <-waitCh:
			if got == nil {
				return nil, errors.New("не удалось получить манифест")
			}
			return got, nil
		case <-progressCh:
			resetTimer(idleTimer, 20*time.Second)
			resetTimer(retryTimer, 12*time.Second)
		case <-retryTimer.C:
			sendReq()
			resetTimer(retryTimer, 3*time.Second)
		case <-idleTimer.C:
			return nil, errors.New("таймаут получения манифеста от сидеров")
		case <-maxTimer.C:
			return nil, errors.New("таймаут получения манифеста от сидеров")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (s *CommunityService) shareRecordToDTO(rec database.CommunityShareRecord) ShareDTO {
	var manifest SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	ownerNick := ""
	if rec.OwnerPeerID == s.id.PeerID {
		ownerNick = s.currentNickname()
	} else if p, _ := s.db.GetCommunityPeer(rec.OwnerPeerID); p != nil {
		ownerNick = p.Nickname
	}
	var seeders []string
	if s.transfer != nil {
		seeders = s.transfer.OnlineSeedersFor(rec.ManifestHash)
	}
	if seeders == nil {
		seeders = []string{}
	}
	var steamCap, steamHdr string
	if rec.SteamAppID > 0 && s.steamService != nil {
		if meta, err := s.db.GetSteamMetadataFromCache(rec.SteamAppID); err == nil && meta != nil {
			steamCap = meta.CapsuleImage
			steamHdr = meta.HeaderImage
		}
	}
	driveOffline := s.isShareDrivePaused(rec.ShareID)
	cat := InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
	return ShareDTO{
		ShareID:         rec.ShareID,
		RoomID:          rec.RoomID,
		OwnerPeerID:     rec.OwnerPeerID,
		OwnerNickname:   ownerNick,
		ManifestHash:    rec.ManifestHash,
		Title:           rec.Title,
		Description:     rec.Description,
		Version:         rec.Version,
		Tags:            rec.Tags,
		Category:        cat,
		Meta:            manifest.Meta,
		SteamAppID:      rec.SteamAppID,
		CustomCoverHash: rec.CustomCoverHash,
		SteamCapsuleURL: steamCap,
		SteamHeaderURL:  steamHdr,
		TotalBytes:      rec.TotalBytes,
		FileCount:       rec.FileCount,
		LocalPath:       rec.LocalPath,
		IsSeeding:       rec.IsSeeding && !driveOffline,
		DriveOffline:    driveOffline,
		IsOwner:         rec.OwnerPeerID == s.id.PeerID,
		OnlineSeeders:   len(seeders),
		SeederPeerIDs:   seeders,
		Files:           manifest.Files,
		CreatedAt:       rec.CreatedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
}

// SearchRoomShares filters a room's shared folders by case-insensitive query (title/description/version/tags) and optional exact tag.
func (s *CommunityService) SearchRoomShares(roomID, query, tag string) ([]ShareDTO, error) {
	all, err := s.GetRoomShares(roomID)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	tFilter := strings.ToLower(strings.TrimSpace(tag))
	out := make([]ShareDTO, 0, len(all))
	for _, item := range all {
		if tFilter != "" {
			matchedTag := false
			for _, t := range item.Tags {
				if strings.ToLower(t) == tFilter {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		if q != "" {
			var metaParts []string
			for _, v := range item.Meta {
				metaParts = append(metaParts, v)
			}
			hay := strings.ToLower(item.Title + " " + item.Description + " " + item.Version + " " + item.Category + " " + strings.Join(item.Tags, " ") + " " + strings.Join(metaParts, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *CommunityService) resolveCoverHash(ctx context.Context, roomID, coverPath, coverDataURL, coverURL string) (string, error) {
	var rawCov []byte
	var err error
	switch {
	case strings.TrimSpace(coverDataURL) != "":
		rawCov, err = DecodeImageDataURL(coverDataURL)
		if err != nil {
			return "", fmt.Errorf("обложка: %w", err)
		}
	case strings.TrimSpace(coverPath) != "":
		rawCov, err = ReadFileBounded(coverPath, maxRawCoverBytes)
		if err != nil {
			return "", fmt.Errorf("не удалось прочитать обложку: %w", err)
		}
	case strings.TrimSpace(coverURL) != "":
		rawCov, err = DownloadCoverFromURL(ctx, coverURL)
		if err != nil {
			return "", fmt.Errorf("обложка: %w", err)
		}
	default:
		return "", nil
	}
	covBytes, err := PrepareCoverBytes(rawCov)
	if err != nil {
		return "", fmt.Errorf("обложка: %w", err)
	}
	h, err := s.StoreLocalMedia(covBytes, MaxCoverImageBytes)
	if err != nil {
		return "", fmt.Errorf("обложка: %w", err)
	}
	s.recordMediaScope(h, false, roomID, "")
	return h, nil
}

// PostShareToChat publishes an existing share's embed card into its room chat.
func (s *CommunityService) PostShareToChat(roomID, shareID string) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return errors.New("раздача не найдена")
	}
	dto := s.shareRecordToDTO(*rec)
	att, _ := json.Marshal(map[string]any{
		"shareId":    dto.ShareID,
		"title":      dto.Title,
		"version":    dto.Version,
		"category":   dto.Category,
		"meta":       dto.Meta,
		"totalBytes": dto.TotalBytes,
		"fileCount":  dto.FileCount,
		"steamAppId": dto.SteamAppID,
		"coverHash":  dto.CustomCoverHash,
	})
	_, err = s.SendRoomMessage(roomID, "share_card", dto.Title, "", string(att))
	return err
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{})
	for _, t := range tags {
		v := strings.TrimSpace(t)
		if v == "" || len([]rune(v)) > 24 || strings.Contains(v, ",") || strings.Contains(v, "\n") {
			continue
		}
		if _, dup := seen[strings.ToLower(v)]; dup {
			continue
		}
		seen[strings.ToLower(v)] = struct{}{}
		out = append(out, v)
		if len(out) >= 8 {
			break
		}
	}
	return out
}
