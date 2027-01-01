package community

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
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
// Rejects absolute paths, traversal segments, backslashes, NUL bytes, ADS/colons,
// Windows forbidden/control characters, and Windows reserved device names (even with multiple extensions).
func SanitizeShareRelPath(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("пустой или недопустимый путь файла")
	}
	if strings.ContainsRune(rel, '\\') || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("недопустимый путь: %s", rel)
	}
	if strings.ContainsRune(rel, ':') {
		return "", fmt.Errorf("двоеточие/абсолютный путь/ADS запрещены: %s", rel)
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("обнаружен опасный сегмент пути: %s", rel)
		}
		if strings.HasSuffix(p, " ") || strings.HasSuffix(p, ".") {
			return "", fmt.Errorf("недопустимый символ в конце имени: %s", p)
		}
		for _, r := range p {
			if r < 0x20 || r == 0x7F || strings.ContainsRune(`<>:"|?*`, r) {
				return "", fmt.Errorf("недопустимый символ в имени файла: %s", p)
			}
		}
		stem := p
		if dot := strings.IndexByte(p, '.'); dot >= 0 {
			stem = p[:dot]
		}
		stem = strings.ToUpper(strings.TrimRight(stem, " "))
		if windowsReservedNames[stem] || windowsReservedNames[strings.ToUpper(p)] {
			return "", fmt.Errorf("зарезервированное имя файла Windows: %s", p)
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
