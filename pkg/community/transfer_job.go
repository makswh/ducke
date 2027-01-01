package community

import (
	"context"
	"errors"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/downloader"
)

const (
	nonSparseMaxGapBytes        = 16 * 1024 * 1024
	defaultMaxMemBufferedBytes  = int64(32 * 1024 * 1024) // 32 MiB hard RAM cap for non-sparse seek cache
	defaultStreamOnlyCacheBytes = int64(64 * 1024 * 1024) // 64 MiB LRU RAM ring cache for pure streaming
	maxPendingWriteBytes        = int64(32 * 1024 * 1024) // 32 MiB hard cap for verified-but-unwritten pieces
)

var (
	memBufferCapBytesOverride    atomic.Int64
	streamOnlyCacheBytesOverride atomic.Int64
	testWriteDelay               atomic.Int64 // nanoseconds; 0 in production, used by backpressure tests
)

func memBufferCapBytes() int64 {
	if v := memBufferCapBytesOverride.Load(); v > 0 {
		return v
	}
	return defaultMaxMemBufferedBytes
}

func streamOnlyCacheBytes() int64 {
	if v := streamOnlyCacheBytesOverride.Load(); v > 0 {
		return v
	}
	return defaultStreamOnlyCacheBytes
}

func budgetedCount(budgetBytes, pieceSize int64, minVal, maxVal int) int {
	if pieceSize <= 0 {
		return maxVal
	}
	n := int(budgetBytes / pieceSize)
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

type p2pDownloadState struct {
	ManifestHash  string   `json:"manifestHash"`
	TotalBytes    int64    `json:"totalBytes"`
	PieceCount    int      `json:"pieceCount"`
	Completed     []byte   `json:"completed"` // 1 byte per piece (0 or 1)
	SelectedFiles []string `json:"selectedFiles,omitempty"`
}

type pieceDelivery struct {
	pieceIdx   uint32
	reqID      uint32
	fromPeerID string
	parts      [][]byte
	totalSize  int
	errText    string
}

type pieceAsmKey struct {
	pieceIdx uint32
	reqID    uint32
}

type pieceAssembler struct {
	parts    [][]byte
	received int
	total    int
	size     int
	lastRecv time.Time
}

type activeSwarmJob struct {
	source        chan *downloader.ChangeSource
	room, share   string
	manifestHash  string
	roomKey       []byte
	localDir      string
	manifest      *SharedFolderManifest
	offsets       []int64
	pieceCh       chan pieceDelivery
	priorityCh    chan []int
	asmMu         sync.Mutex
	activeReqs    map[uint32]uint32
	pieceAsm      map[pieceAsmKey]*pieceAssembler
	maxAsmEntries int
	peerLastRecv  map[string]time.Time
	wireBytes     atomic.Int64

	readyMu       sync.Mutex
	completedBits []byte
	pieceWaiters  map[int][]chan struct{}
	jobClosed     bool
	jobCompleted  bool
	jobErr        error

	memMu         sync.RWMutex
	memPieces     map[int][]byte
	memOrder      []int
	memBytes      int64
	streamOnly    bool
	cancelFunc    context.CancelFunc
	cacheCapBytes int64
}

func (j *activeSwarmJob) IsStreamOnly() bool {
	return j != nil && j.streamOnly
}

func (j *activeSwarmJob) clearMemPieces() {
	j.memMu.Lock()
	clear(j.memPieces)
	j.memOrder = nil
	j.memBytes = 0
	j.memMu.Unlock()
}

func (j *activeSwarmJob) storeMemPiece(idx int, data []byte) (evicted []int) {
	capBytes := j.cacheCapBytes
	if capBytes <= 0 {
		capBytes = memBufferCapBytes()
	}

	j.memMu.Lock()
	if j.memPieces == nil {
		j.memPieces = make(map[int][]byte)
	}
	if old, exists := j.memPieces[idx]; exists {
		j.memBytes -= int64(len(old))
		j.memPieces[idx] = data
		j.memBytes += int64(len(data))
		for i, v := range j.memOrder {
			if v == idx {
				if i != len(j.memOrder)-1 {
					copy(j.memOrder[i:], j.memOrder[i+1:])
					j.memOrder[len(j.memOrder)-1] = idx
				}
				break
			}
		}
	} else {
		j.memPieces[idx] = data
		j.memOrder = append(j.memOrder, idx)
		j.memBytes += int64(len(data))
	}
	for j.memBytes > capBytes && len(j.memOrder) > 1 {
		evIdx := j.memOrder[0]
		j.memOrder = j.memOrder[1:]
		if old, ok := j.memPieces[evIdx]; ok {
			j.memBytes -= int64(len(old))
			delete(j.memPieces, evIdx)
			evicted = append(evicted, evIdx)
		}
	}
	j.memMu.Unlock()

	if len(evicted) > 0 {
		j.readyMu.Lock()
		for _, evIdx := range evicted {
			if evIdx >= 0 && evIdx < len(j.completedBits) {
				j.completedBits[evIdx] = 0
			}
		}
		j.readyMu.Unlock()
	}
	return evicted
}

func (j *activeSwarmJob) readMemPiece(idx int, offInPiece int, dst []byte) (int, bool) {
	if offInPiece < 0 || len(dst) == 0 {
		return 0, false
	}
	j.memMu.Lock()
	buf, ok := j.memPieces[idx]
	if !ok || offInPiece >= len(buf) {
		j.memMu.Unlock()
		return 0, false
	}
	n := copy(dst, buf[offInPiece:])
	// Promote recently read piece to the back of memOrder so active playback seeks resist eviction.
	for i, v := range j.memOrder {
		if v == idx {
			if i != len(j.memOrder)-1 {
				copy(j.memOrder[i:], j.memOrder[i+1:])
				j.memOrder[len(j.memOrder)-1] = idx
			}
			break
		}
	}
	j.memMu.Unlock()
	return n, true
}

func (j *activeSwarmJob) hasWaiters(idx int) bool {
	j.readyMu.Lock()
	defer j.readyMu.Unlock()
	return len(j.pieceWaiters[idx]) > 0
}

func (j *activeSwarmJob) activeWaiterPieces() []int {
	j.readyMu.Lock()
	if len(j.pieceWaiters) == 0 {
		j.readyMu.Unlock()
		return nil
	}
	out := make([]int, 0, len(j.pieceWaiters))
	for idx, waiters := range j.pieceWaiters {
		if len(waiters) > 0 {
			out = append(out, idx)
		}
	}
	j.readyMu.Unlock()
	sort.Ints(out)
	return out
}

func (j *activeSwarmJob) getMemPiece(idx int) ([]byte, bool) {
	j.memMu.RLock()
	buf, ok := j.memPieces[idx]
	j.memMu.RUnlock()
	return buf, ok
}

func (j *activeSwarmJob) deleteMemPiece(idx int) {
	j.memMu.Lock()
	if old, ok := j.memPieces[idx]; ok {
		j.memBytes -= int64(len(old))
		delete(j.memPieces, idx)
		for i, v := range j.memOrder {
			if v == idx {
				j.memOrder = append(j.memOrder[:i], j.memOrder[i+1:]...)
				break
			}
		}
	}
	j.memMu.Unlock()
}

func (j *activeSwarmJob) setError(err error) {
	if err == nil {
		return
	}
	j.readyMu.Lock()
	if j.jobErr == nil {
		j.jobErr = err
	}
	j.readyMu.Unlock()
}

func (j *activeSwarmJob) isPieceReady(idx int) bool {
	j.readyMu.Lock()
	defer j.readyMu.Unlock()
	if j.jobCompleted {
		return true
	}
	return idx >= 0 && idx < len(j.completedBits) && j.completedBits[idx] == 1
}

func (j *activeSwarmJob) markPieceReady(idx int) {
	j.readyMu.Lock()
	if idx >= 0 && idx < len(j.completedBits) {
		j.completedBits[idx] = 1
	}
	waiters := j.pieceWaiters[idx]
	if len(waiters) > 0 {
		delete(j.pieceWaiters, idx)
	}
	j.readyMu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
}

func (j *activeSwarmJob) finishWaiters(completed bool) {
	j.readyMu.Lock()
	j.jobClosed = true
	j.jobCompleted = completed
	all := make([]chan struct{}, 0, len(j.pieceWaiters))
	for idx, list := range j.pieceWaiters {
		all = append(all, list...)
		delete(j.pieceWaiters, idx)
	}
	j.readyMu.Unlock()
	for _, ch := range all {
		close(ch)
	}
}

func (j *activeSwarmJob) waitForPiece(ctx context.Context, idx int) (bool, error) {
	j.readyMu.Lock()
	if j.jobCompleted || (idx >= 0 && idx < len(j.completedBits) && j.completedBits[idx] == 1) {
		j.readyMu.Unlock()
		return true, nil
	}
	if j.jobClosed {
		err := j.jobErr
		j.readyMu.Unlock()
		if err != nil {
			return false, err
		}
		return false, io.ErrUnexpectedEOF
	}
	ch := make(chan struct{})
	j.pieceWaiters[idx] = append(j.pieceWaiters[idx], ch)
	j.readyMu.Unlock()

	select {
	case <-ch:
		j.readyMu.Lock()
		ready := j.jobCompleted || (idx >= 0 && idx < len(j.completedBits) && j.completedBits[idx] == 1)
		err := j.jobErr
		j.readyMu.Unlock()
		if ready {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return false, io.ErrUnexpectedEOF
	case <-ctx.Done():
		j.readyMu.Lock()
		list := j.pieceWaiters[idx]
		for i, w := range list {
			if w == ch {
				j.pieceWaiters[idx] = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(j.pieceWaiters[idx]) == 0 {
			delete(j.pieceWaiters, idx)
		}
		j.readyMu.Unlock()
		return false, ctx.Err()
	}
}

func (j *activeSwarmJob) requestPriority(pieces []int) {
	if len(pieces) == 0 || j.priorityCh == nil {
		return
	}
	cp := append([]int(nil), pieces...)
	select {
	case j.priorityCh <- cp:
	default:
		select {
		case <-j.priorityCh:
		default:
		}
		select {
		case j.priorityCh <- cp:
		default:
		}
	}
}

// ActiveJob returns the currently running swarm download job for manifestHash, if any.
func (te *TransferEngine) ActiveJob(manifestHash string) *activeSwarmJob {
	te.mu.RLock()
	defer te.mu.RUnlock()
	return te.activeJobs[manifestHash]
}

func (te *TransferEngine) ActiveJobRoom(manifestHash string) string {
	te.mu.RLock()
	defer te.mu.RUnlock()
	if job := te.activeJobs[manifestHash]; job != nil {
		return job.room
	}
	return ""
}

// RequestSourceSwitch asks the active swarm download for manifestHash to switch
// to another publication of the same verified file set.
func (te *TransferEngine) RequestSourceSwitch(manifestHash, roomID, shareID string) error {
	te.mu.RLock()
	job := te.activeJobs[manifestHash]
	te.mu.RUnlock()
	if job == nil || job.source == nil || job.share == shareID {
		return errors.New("нет активной загрузки")
	}
	select {
	case job.source <- &downloader.ChangeSource{Room: roomID, Share: shareID}:
		return nil
	default:
		return errors.New("смена источника уже выполняется")
	}
}
