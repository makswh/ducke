package community

import (
	"container/list"
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
	"github.com/zeebo/blake3"
)

// Binary swarm message types on the "swarm" DataChannel.
// Frame header: [1 byte type][64 bytes ascii manifestHash][payload...]
const (
	swarmMsgHaveQuery byte = 1
	swarmMsgBitfield  byte = 2
	swarmMsgReqPiece  byte = 3
	swarmMsgPieceData    byte = 4
	swarmMsgPieceErr     byte = 5
	swarmMsgPeerProgress byte = 6
	swarmMsgCancelPiece  byte = 7

	swarmHeaderLen      = 1 + 64
	swarmSubChunk       = 16384 // 16 KiB slices for low loss amplification on WAN
	swarmSubChunkLarge  = 32768 // 32 KiB slices for pieces > 2 MiB (129 chunks for 4 MiB)
	swarmSubChunkXLarge = 49152 // 48 KiB slices for pieces > 4 MiB (176 chunks for 8 MiB)
	fileHandleCacheCap  = 32
	roomAuthCacheTTL    = 2 * time.Second
	stateFileName       = ".ducke.p2p.state"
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

func encodeCancelPiecePayload(pieceIdx int, reqID uint32) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint32(buf[0:4], uint32(pieceIdx))
	binary.BigEndian.PutUint32(buf[4:8], reqID)
	return buf[:]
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

func encodePeerProgressPayload(completedPieces int, downloadedBytes int64) []byte {
	var buf [12]byte
	if completedPieces < 0 {
		completedPieces = 0
	}
	if downloadedBytes < 0 {
		downloadedBytes = 0
	}
	binary.BigEndian.PutUint32(buf[0:4], uint32(completedPieces))
	binary.BigEndian.PutUint64(buf[4:12], uint64(downloadedBytes))
	return buf[:]
}

type cachedRoomAuth struct {
	roomKey      []byte
	rendezvousID string
	banned       map[string]bool
	expiresAt    time.Time
}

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

type localSeedEntry struct {
	manifest       *SharedFolderManifest
	offsets        []int64
	localDir       string
	roomID         string
	isSingleFile   bool
	singleFilePath string
	customKey      []byte
	allowedPeerID  string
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
	source       chan *downloader.ChangeSource
	room, share  string
	manifestHash string
	roomKey      []byte
	localDir     string
	manifest     *SharedFolderManifest
	offsets      []int64
	pieceCh      chan pieceDelivery
	priorityCh   chan []int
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

type uploadTracker struct {
	roomID         string
	shareID        string
	manifestHash   string
	title          string
	peerID         string
	totalBytes     int64
	totalPieces    int
	completedBytes int64
	inFlightBytes  map[uint32]int64
	seenPieces     map[uint32]struct{}
	windowStart         time.Time
	windowBytes         int64
	speedBps            int64
	lastActive          time.Time
	peerHasProgress     bool
	peerDownloadedBytes int64
	peerCompletedPieces int
}

func (u *uploadTracker) effectiveUploadedBytes(includeInFlight bool) int64 {
	total := u.completedBytes
	if includeInFlight {
		for _, n := range u.inFlightBytes {
			total += n
		}
	}
	if u.totalBytes > 0 && total > u.totalBytes {
		total = u.totalBytes
	}
	return total
}

type pieceRequestScope [2]string

func (sc pieceRequestScope) roomID() string  { return sc[0] }
func (sc pieceRequestScope) shareID() string { return sc[1] }

type pieceServeReq struct {
	scope        pieceRequestScope
	manifestHash string
	pieceIdx     uint32
	reqID        uint32
}

type preparedPiece struct {
	confirm      bool
	entry        *localSeedEntry
	manifestHash string
	pieceIdx     uint32
	reqID        uint32
	sealed       []byte
	errMsg       string
}

type peerUploadPipe struct {
	peerID    string
	reqCh     chan pieceServeReq
	prepCh    chan preparedPiece
	fileCache *fileHandleCache
	dedupMu   sync.Mutex
	queued    map[string]uint32
	cancelled map[string]uint32
	ctx       context.Context
	cancel    context.CancelFunc
	stopCh    chan struct{}
	once      sync.Once
}

func (p *peerUploadPipe) markCancelled(key string, reqID uint32) {
	p.dedupMu.Lock()
	if p.cancelled == nil {
		p.cancelled = make(map[string]uint32)
	}
	if len(p.cancelled) > 256 {
		clear(p.cancelled)
	}
	p.cancelled[key] = reqID
	p.dedupMu.Unlock()
}

func (p *peerUploadPipe) consumeCancelled(key string, reqID uint32) bool {
	p.dedupMu.Lock()
	defer p.dedupMu.Unlock()
	cReq, ok := p.cancelled[key]
	if !ok {
		return false
	}
	if cReq == 0 || cReq == reqID {
		delete(p.cancelled, key)
		return true
	}
	return false
}

func (p *peerUploadPipe) clearCancelled(key string, reqID uint32) {
	p.dedupMu.Lock()
	if cReq, ok := p.cancelled[key]; ok && (cReq == 0 || cReq == reqID) {
		delete(p.cancelled, key)
	}
	p.dedupMu.Unlock()
}

func (p *peerUploadPipe) stop() {
	p.once.Do(func() {
		p.cancel()
		close(p.stopCh)
	})
}

type manifestWaiter struct {
	resultCh   chan *SharedFolderManifest
	progressCh chan struct{}
}

// TransferEngine implements downloader.P2PTransferEngine and serves seeded chunks.
type TransferEngine struct {
	svc *CommunityService

	mu            sync.RWMutex
	localSeeders  map[string]*localSeedEntry      // manifestHash -> local folder
	remoteSeeders map[string]map[string]time.Time // manifestHash -> peerId -> lastSeen
	activeJobs    map[string]*activeSwarmJob

	waitersMu       sync.Mutex
	manifestWaiters map[string]*manifestWaiter

	sendMu      sync.Mutex
	peerSenders map[string]*peerUploadPipe

	uploadMu       sync.Mutex
	uploads        map[string]*uploadTracker
	lastUploadEmit time.Time

	roomAuthMu    sync.Mutex
	roomAuthCache map[string]cachedRoomAuth

	uploadLimiter   *downloader.RateLimiter
	cancelledPieces atomic.Int64
	reqSeq          atomic.Uint32
}

func (te *TransferEngine) nextReqID() uint32 {
	for {
		if id := te.reqSeq.Add(1); id != 0 {
			return id
		}
	}
}

// NewTransferEngine constructs the P2P swarm & seeding engine.
func NewTransferEngine(svc *CommunityService) *TransferEngine {
	maxUp := svc.cfg.GetSettings().Community.MaxUploadKBps
	te := &TransferEngine{
		svc:             svc,
		localSeeders:    make(map[string]*localSeedEntry),
		remoteSeeders:   make(map[string]map[string]time.Time),
		activeJobs:      make(map[string]*activeSwarmJob),
		manifestWaiters: make(map[string]*manifestWaiter),
		peerSenders:     make(map[string]*peerUploadPipe),
		uploads:         make(map[string]*uploadTracker),
		roomAuthCache:   make(map[string]cachedRoomAuth),
		uploadLimiter:   downloader.NewRateLimiter(maxUp),
	}
	var seed [4]byte
	if _, err := crand.Read(seed[:]); err == nil {
		if v := binary.BigEndian.Uint32(seed[:]); v != 0 {
			te.reqSeq.Store(v)
		}
	}
	te.loadExistingSeeders()
	return te
}

// InvalidateRoomAuth immediately drops cached room auth state (e.g. after ban or key rotation).
func (te *TransferEngine) InvalidateRoomAuth(roomID string) {
	if te == nil || roomID == "" {
		return
	}
	te.roomAuthMu.Lock()
	delete(te.roomAuthCache, roomID)
	te.roomAuthMu.Unlock()
}

func (te *TransferEngine) getRoomAuth(roomID string) (roomKey []byte, rendezvousID string, banned map[string]bool, ok bool) {
	now := time.Now()
	te.roomAuthMu.Lock()
	if te.roomAuthCache == nil {
		te.roomAuthCache = make(map[string]cachedRoomAuth)
	}
	if cached, hit := te.roomAuthCache[roomID]; hit && now.Before(cached.expiresAt) {
		te.roomAuthMu.Unlock()
		return cached.roomKey, cached.rendezvousID, cached.banned, true
	}
	te.roomAuthMu.Unlock()

	roomRec, _ := te.svc.db.GetCommunityRoom(roomID)
	if roomRec == nil {
		return nil, "", nil, false
	}
	var rm crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &rm)
	banMap := make(map[string]bool, len(rm.BannedPeers))
	for _, pid := range rm.BannedPeers {
		banMap[pid] = true
	}
	te.roomAuthMu.Lock()
	te.roomAuthCache[roomID] = cachedRoomAuth{
		roomKey:      roomRec.RoomKey,
		rendezvousID: roomRec.RendezvousID,
		banned:       banMap,
		expiresAt:    now.Add(roomAuthCacheTTL),
	}
	te.roomAuthMu.Unlock()
	return roomRec.RoomKey, roomRec.RendezvousID, banMap, true
}

func (te *TransferEngine) UpdateUploadLimit(kbps int) {
	te.mu.Lock()
	defer te.mu.Unlock()
	if te.uploadLimiter != nil {
		te.uploadLimiter.SetLimit(kbps)
	} else {
		te.uploadLimiter = downloader.NewSharedRateLimiter(kbps)
	}
}

// SetUploadLimiter swaps in the shared global upload RateLimiter (Torrents + Community P2P).
func (te *TransferEngine) SetUploadLimiter(limiter *downloader.RateLimiter) {
	if limiter == nil {
		return
	}
	te.mu.Lock()
	te.uploadLimiter = limiter
	te.mu.Unlock()
}

func (te *TransferEngine) loadExistingSeeders() {
	rooms, err := te.svc.db.GetCommunityRooms()
	if err != nil {
		return
	}
	for _, r := range rooms {
		shares, err := te.svc.db.GetRoomShares(r.RoomID)
		if err != nil {
			continue
		}
		for _, rec := range shares {
			if !rec.IsSeeding || rec.LocalPath == "" {
				continue
			}
			var m SharedFolderManifest
			if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil && len(m.Files) > 0 {
				switch te.svc.checkLocalShareHealth(rec.LocalPath, &m) {
				case shareHealthOK:
					te.RegisterLocalSeeder(&m, rec.LocalPath)
				case shareHealthDriveOffline:
					te.svc.healthMu.Lock()
					te.svc.drivePaused[rec.ShareID] = true
					te.svc.healthMu.Unlock()
				case shareHealthMissing:
					if rec.OwnerPeerID != te.svc.id.PeerID {
						_ = te.svc.db.ClearShareLocalPath(rec.ShareID)
					} else {
						// Defer owner tombstone until health loop runs after peers connect.
						te.svc.healthMu.Lock()
						te.svc.missingStrikes[rec.ShareID] = 1
						te.svc.healthMu.Unlock()
					}
				}
			}
		}
	}
}

// RegisterLocalSeeder enables seeding chunks for manifest from localDir.
func (te *TransferEngine) RegisterLocalSeeder(m *SharedFolderManifest, localDir string) {
	offsets := computeFileOffsets(m.Files)
	te.mu.Lock()
	te.localSeeders[m.ManifestHash] = &localSeedEntry{
		manifest: m,
		offsets:  offsets,
		localDir: localDir,
		roomID:   m.RoomID,
	}
	te.mu.Unlock()
}

// RegisterChatFileSeeder enables Swarm seeding for a single chat or DM file directly from disk.
// For DM files, allowedPeerID restricts serving strictly to the DM conversation partner.
func (te *TransferEngine) RegisterChatFileSeeder(rec database.CommunityChatFileRecord, m *ChatFileManifest) {
	if m == nil || rec.LocalPath == "" || len(rec.FileKey) != 32 {
		return
	}
	compat := &SharedFolderManifest{
		ShareID:      rec.FileID,
		RoomID:       rec.RoomID,
		OwnerPeerID:  rec.SenderPeerID,
		ManifestHash: rec.ManifestHash,
		Title:        rec.FileName,
		TotalBytes:   rec.TotalBytes,
		FileCount:    1,
		PieceSize:    rec.PieceSize,
		PieceCount:   rec.PieceCount,
		PieceHashes:  m.PieceHashes,
		Files: []ShareFileEntry{
			{RelPath: rec.FileName, Size: rec.TotalBytes, BLAKE3: m.FileBLAKE3},
		},
	}
	keyCopy := make([]byte, len(rec.FileKey))
	copy(keyCopy, rec.FileKey)
	allowedPeer := ""
	if rec.Scope == "dm" {
		allowedPeer = rec.PeerID
	}
	te.mu.Lock()
	te.localSeeders[rec.ManifestHash] = &localSeedEntry{
		manifest:       compat,
		localDir:       filepath.Dir(rec.LocalPath),
		roomID:         rec.RoomID,
		isSingleFile:   true,
		singleFilePath: rec.LocalPath,
		customKey:      keyCopy,
		allowedPeerID:  allowedPeer,
	}
	te.mu.Unlock()
}

// UnregisterLocalSeeder stops serving chunks for manifestHash.
func (te *TransferEngine) UnregisterLocalSeeder(manifestHash string) {
	te.mu.Lock()
	entry := te.localSeeders[manifestHash]
	delete(te.localSeeders, manifestHash)
	te.mu.Unlock()
	if entry != nil && entry.localDir != "" {
		te.sendMu.Lock()
		for _, p := range te.peerSenders {
			p.fileCache.closeDir(entry.localDir)
		}
		te.sendMu.Unlock()
	}

	var rooms []string
	te.uploadMu.Lock()
	for _, u := range te.uploads {
		if u.manifestHash == manifestHash && !u.lastActive.IsZero() {
			u.speedBps = 0
			u.lastActive = time.Time{}
			clear(u.inFlightBytes)
			rooms = append(rooms, u.roomID)
		}
	}
	te.uploadMu.Unlock()
	if te.svc.emit != nil {
		for _, rid := range rooms {
			te.svc.emit("community:uploads:updated", rid)
		}
	}
}

// NoteRemoteSeeder records that peerID advertises availability of manifestHash.
func (te *TransferEngine) NoteRemoteSeeder(manifestHash, peerID string) {
	if manifestHash == "" || peerID == "" || peerID == te.svc.id.PeerID {
		return
	}
	te.mu.Lock()
	if te.remoteSeeders[manifestHash] == nil {
		te.remoteSeeders[manifestHash] = make(map[string]time.Time)
	}
	te.remoteSeeders[manifestHash][peerID] = time.Now()
	te.mu.Unlock()
}

// RemoveRemoteSeeder removes peerID as a seeder for manifestHash.
func (te *TransferEngine) RemoveRemoteSeeder(manifestHash, peerID string) {
	if manifestHash == "" || peerID == "" {
		return
	}
	te.mu.Lock()
	if rm := te.remoteSeeders[manifestHash]; rm != nil {
		delete(rm, peerID)
	}
	te.mu.Unlock()
}

// OnlineSeedersFor returns currently connected peers holding manifestHash (including self if seeding).
func (te *TransferEngine) OnlineSeedersFor(manifestHash string) []string {
	te.mu.RLock()
	_, selfSeeding := te.localSeeders[manifestHash]
	rm := te.remoteSeeders[manifestHash]
	candidates := make([]string, 0, len(rm)+1)
	if selfSeeding {
		candidates = append(candidates, te.svc.id.PeerID)
	}
	for pid := range rm {
		if te.svc.mesh.IsPeerConnected(pid) {
			candidates = append(candidates, pid)
		}
	}
	te.mu.RUnlock()
	return candidates
}

// HasOtherOnlineSeeders reports whether at least one connected remote peer currently seeds manifestHash.
func (te *TransferEngine) HasOtherOnlineSeeders(manifestHash string) bool {
	te.mu.RLock()
	rm := te.remoteSeeders[manifestHash]
	for pid := range rm {
		if pid != te.svc.id.PeerID && te.svc.mesh.IsPeerConnected(pid) {
			te.mu.RUnlock()
			return true
		}
	}
	te.mu.RUnlock()
	return false
}

// ClearRemoteSeeders removes all cached remote seeder entries for manifestHash.
func (te *TransferEngine) ClearRemoteSeeders(manifestHash string) {
	te.mu.Lock()
	delete(te.remoteSeeders, manifestHash)
	te.mu.Unlock()
}

// RemovePeer drops a disconnected peer from remote seeder maps.
func (te *TransferEngine) RemovePeer(peerID string) {
	te.sendMu.Lock()
	pipe := te.peerSenders[peerID]
	delete(te.peerSenders, peerID)
	te.sendMu.Unlock()
	if pipe != nil {
		pipe.stop()
	}

	te.mu.Lock()
	for _, rm := range te.remoteSeeders {
		delete(rm, peerID)
	}
	te.mu.Unlock()

	var rooms []string
	te.uploadMu.Lock()
	for _, u := range te.uploads {
		if u.peerID == peerID && !u.lastActive.IsZero() {
			u.speedBps = 0
			u.lastActive = time.Time{}
			clear(u.inFlightBytes)
			rooms = append(rooms, u.roomID)
		}
	}
	te.uploadMu.Unlock()
	if te.svc.emit != nil {
		for _, rid := range rooms {
			te.svc.emit("community:uploads:updated", rid)
		}
	}
}

func (te *TransferEngine) recordUploadChunk(entry *localSeedEntry, toPeerID string, pieceIdx uint32, chunkBytes int64, pieceComplete bool) {
	now := time.Now()
	pLen := pieceLength(entry.manifest, int(pieceIdx))
	if pLen < 0 {
		pLen = 0
	}
	key := entry.manifest.ManifestHash + ":" + toPeerID
	te.uploadMu.Lock()
	u := te.uploads[key]
	isNew := false
	if u == nil {
		isNew = true
		u = &uploadTracker{
			roomID:        entry.roomID,
			shareID:       entry.manifest.ShareID,
			manifestHash:  entry.manifest.ManifestHash,
			title:         entry.manifest.Title,
			peerID:        toPeerID,
			totalBytes:    entry.manifest.TotalBytes,
			totalPieces:   entry.manifest.PieceCount,
			inFlightBytes: make(map[uint32]int64),
			seenPieces:    make(map[uint32]struct{}),
			windowStart:   now,
		}
		te.uploads[key] = u
	} else {
		wasInactive := u.lastActive.IsZero() || now.Sub(u.lastActive) > 4*time.Second
		if wasInactive && u.totalPieces > 0 && (len(u.seenPieces) >= u.totalPieces || (u.peerHasProgress && u.peerCompletedPieces >= u.totalPieces)) {
			isNew = true
			u.completedBytes = 0
			u.seenPieces = make(map[uint32]struct{})
			u.inFlightBytes = make(map[uint32]int64)
			u.windowBytes = 0
			u.windowStart = now
			u.speedBps = 0
			u.peerHasProgress = false
			u.peerDownloadedBytes = 0
			u.peerCompletedPieces = 0
		} else if u.inFlightBytes == nil {
			u.inFlightBytes = make(map[uint32]int64)
		}
	}
	u.windowBytes += chunkBytes
	elapsed := now.Sub(u.windowStart).Seconds()
	if elapsed >= 0.5 {
		instant := float64(u.windowBytes) / elapsed
		if u.speedBps == 0 {
			u.speedBps = int64(instant)
		} else {
			u.speedBps = int64(0.6*instant + 0.4*float64(u.speedBps))
		}
		u.windowStart = now
		u.windowBytes = 0
	} else if u.speedBps == 0 {
		denom := elapsed
		if denom < 0.1 {
			denom = 0.1
		}
		u.speedBps = int64(float64(u.windowBytes) / denom)
	}
	allDone := false
	if _, alreadySeen := u.seenPieces[pieceIdx]; !alreadySeen {
		if pieceComplete {
			delete(u.inFlightBytes, pieceIdx)
			u.seenPieces[pieceIdx] = struct{}{}
			u.completedBytes += pLen
			if u.totalBytes > 0 && u.completedBytes > u.totalBytes {
				u.completedBytes = u.totalBytes
			}
		} else {
			next := u.inFlightBytes[pieceIdx] + chunkBytes
			if pLen > 0 && next > pLen {
				next = pLen
			}
			u.inFlightBytes[pieceIdx] = next
		}
	}
	if u.totalPieces > 0 && len(u.seenPieces) >= u.totalPieces {
		allDone = true
		clear(u.inFlightBytes)
		if u.totalBytes > 0 {
			u.completedBytes = u.totalBytes
		}
	}
	u.lastActive = now
	shouldEmit := te.svc.emit != nil && (isNew || allDone || now.Sub(te.lastUploadEmit) >= 350*time.Millisecond)
	if shouldEmit {
		te.lastUploadEmit = now
	}
	roomID := u.roomID
	te.uploadMu.Unlock()

	if shouldEmit {
		te.svc.emit("community:uploads:updated", roomID)
	}
}

func (te *TransferEngine) recordPeerProgress(entry *localSeedEntry, fromPeerID string, completedPieces int, downloadedBytes int64) {
	if entry == nil || entry.manifest == nil || completedPieces < 0 || downloadedBytes < 0 {
		return
	}
	if entry.manifest.PieceCount > 0 && completedPieces > entry.manifest.PieceCount {
		completedPieces = entry.manifest.PieceCount
	}
	if entry.manifest.TotalBytes > 0 && downloadedBytes > entry.manifest.TotalBytes {
		downloadedBytes = entry.manifest.TotalBytes
	}
	now := time.Now()
	key := entry.manifest.ManifestHash + ":" + fromPeerID
	te.uploadMu.Lock()
	u := te.uploads[key]
	isNew := false
	if u == nil {
		isNew = true
		u = &uploadTracker{
			roomID:        entry.roomID,
			shareID:       entry.manifest.ShareID,
			manifestHash:  entry.manifest.ManifestHash,
			title:         entry.manifest.Title,
			peerID:        fromPeerID,
			totalBytes:    entry.manifest.TotalBytes,
			totalPieces:   entry.manifest.PieceCount,
			inFlightBytes: make(map[uint32]int64),
			seenPieces:    make(map[uint32]struct{}),
			windowStart:   now,
		}
		te.uploads[key] = u
	}
	u.peerHasProgress = true
	u.peerCompletedPieces = completedPieces
	u.peerDownloadedBytes = downloadedBytes
	u.lastActive = now
	allDone := u.totalPieces > 0 && completedPieces >= u.totalPieces
	if allDone {
		clear(u.inFlightBytes)
		if u.totalBytes > 0 {
			u.completedBytes = u.totalBytes
		}
	}
	shouldEmit := te.svc.emit != nil && (isNew || allDone || now.Sub(te.lastUploadEmit) >= 350*time.Millisecond)
	if shouldEmit {
		te.lastUploadEmit = now
	}
	roomID := u.roomID
	te.uploadMu.Unlock()

	if shouldEmit {
		te.svc.emit("community:uploads:updated", roomID)
	}
}

// GetRoomUploads returns active and recent outgoing upload sessions for a room.
func (te *TransferEngine) GetRoomUploads(roomID string) []UploadSessionDTO {
	now := time.Now()
	te.uploadMu.Lock()
	out := make([]UploadSessionDTO, 0, len(te.uploads))
	for k, u := range te.uploads {
		active := !u.lastActive.IsZero() && now.Sub(u.lastActive) <= 4*time.Second
		if !active && !u.lastActive.IsZero() && now.Sub(u.lastActive) > 30*time.Minute {
			delete(te.uploads, k)
			continue
		}
		if roomID != "" && u.roomID != roomID {
			continue
		}
		if !active && len(u.inFlightBytes) > 0 {
			clear(u.inFlightBytes)
		}
		speed := u.speedBps
		if !active {
			speed = 0
		}
		lastTs := int64(0)
		if !u.lastActive.IsZero() {
			lastTs = u.lastActive.Unix()
		}
		uploadedBytes := u.effectiveUploadedBytes(active)
		piecesServed := len(u.seenPieces)
		if u.peerHasProgress {
			uploadedBytes = u.peerDownloadedBytes
			piecesServed = u.peerCompletedPieces
		}
		out = append(out, UploadSessionDTO{
			SessionKey:    k,
			RoomID:        u.roomID,
			ShareID:       u.shareID,
			ManifestHash:  u.manifestHash,
			Title:         u.title,
			PeerID:        u.peerID,
			UploadedBytes: uploadedBytes,
			TotalBytes:    u.totalBytes,
			SpeedBps:      speed,
			PiecesServed:  piecesServed,
			TotalPieces:   u.totalPieces,
			Active:        active,
			LastActiveAt:  lastTs,
		})
	}
	te.uploadMu.Unlock()

	for i := range out {
		nick := out[i].PeerID
		if len(nick) > 8 {
			nick = nick[:8]
		}
		if peer, err := te.svc.db.GetCommunityPeer(out[i].PeerID); err == nil && peer != nil && peer.Nickname != "" {
			nick = peer.Nickname
		}
		out[i].PeerNickname = nick
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].LastActiveAt > out[j].LastActiveAt
	})
	return out
}

// ClearInactiveUploads removes non-active outgoing upload entries for roomID.
func (te *TransferEngine) ClearInactiveUploads(roomID string) {
	now := time.Now()
	te.uploadMu.Lock()
	for k, u := range te.uploads {
		if roomID != "" && u.roomID != roomID {
			continue
		}
		active := !u.lastActive.IsZero() && now.Sub(u.lastActive) <= 4*time.Second
		if !active {
			delete(te.uploads, k)
		}
	}
	te.uploadMu.Unlock()
	if te.svc.emit != nil {
		te.svc.emit("community:uploads:updated", roomID)
	}
}

func (te *TransferEngine) RegisterManifestWaiter(shareID string) (chan *SharedFolderManifest, chan struct{}) {
	w := &manifestWaiter{
		resultCh:   make(chan *SharedFolderManifest, 1),
		progressCh: make(chan struct{}, 1),
	}
	te.waitersMu.Lock()
	te.manifestWaiters[shareID] = w
	te.waitersMu.Unlock()
	return w.resultCh, w.progressCh
}

func (te *TransferEngine) NotifyManifestProgress(shareID string) {
	te.waitersMu.Lock()
	w := te.manifestWaiters[shareID]
	te.waitersMu.Unlock()
	if w != nil {
		select {
		case w.progressCh <- struct{}{}:
		default:
		}
	}
}

func (te *TransferEngine) RemoveManifestWaiter(shareID string) {
	te.waitersMu.Lock()
	delete(te.manifestWaiters, shareID)
	te.waitersMu.Unlock()
}

// HasManifestWaiter reports whether a full manifest request for shareID is currently active.
func (te *TransferEngine) HasManifestWaiter(shareID string) bool {
	if te == nil || shareID == "" {
		return false
	}
	te.waitersMu.Lock()
	_, ok := te.manifestWaiters[shareID]
	te.waitersMu.Unlock()
	return ok
}

func (te *TransferEngine) DeliverManifestResponse(shareID string, m *SharedFolderManifest) {
	te.waitersMu.Lock()
	w := te.manifestWaiters[shareID]
	te.waitersMu.Unlock()
	if w != nil {
		select {
		case w.resultCh <- m:
		default:
		}
	}
}

func encodeSwarmFrame(msgType byte, manifestHash string, payload []byte) []byte {
	frame := make([]byte, swarmHeaderLen+len(payload))
	frame[0] = msgType
	copy(frame[1:swarmHeaderLen], manifestHash)
	copy(frame[swarmHeaderLen:], payload)
	return frame
}

// SendHaveNotification tells peerID that we hold a full copy of manifestHash.
func (te *TransferEngine) SendHaveNotification(peerID, manifestHash string, pieceCount int) {
	// Compact payload: [4 bytes pieceCount][1 byte fullFlag=1]
	buf := make([]byte, 5)
	binary.BigEndian.PutUint32(buf[:4], uint32(pieceCount))
	buf[4] = 1
	_ = te.svc.mesh.SendSwarm(peerID, encodeSwarmFrame(swarmMsgBitfield, manifestHash, buf))
}

func (te *TransferEngine) handleSwarmFrame(fromPeerID string, raw []byte) {
	if len(raw) < swarmHeaderLen {
		return
	}
	msgType := raw[0]
	manifestHash := string(raw[1:swarmHeaderLen])
	payload := raw[swarmHeaderLen:]

	switch msgType {
	case swarmMsgHaveQuery:
		te.mu.RLock()
		entry := te.localSeeders[manifestHash]
		te.mu.RUnlock()
		if entry != nil {
			if entry.allowedPeerID != "" && entry.allowedPeerID != fromPeerID {
				return
			}
			if entry.roomID != "" && entry.allowedPeerID == "" {
				_, rdv, banned, ok := te.getRoomAuth(entry.roomID)
				if !ok || banned[fromPeerID] {
					return
				}
				if te.svc.mesh != nil && !te.svc.mesh.IsPeerInRendezvous(fromPeerID, rdv) {
					return
				}
			}
			te.SendHaveNotification(fromPeerID, manifestHash, entry.manifest.PieceCount)
		}
	case swarmMsgBitfield:
		if len(payload) >= 5 && payload[4] == 1 {
			te.NoteRemoteSeeder(manifestHash, fromPeerID)
		}
	case swarmMsgReqPiece:
		if len(payload) < 4 {
			return
		}
		pieceIdx := binary.BigEndian.Uint32(payload[:4])
		var reqID uint32
		if len(payload) >= 8 {
			reqID = binary.BigEndian.Uint32(payload[4:8])
		}
		var scope pieceRequestScope
		if len(payload) > 8 && (len(payload) > 512 || json.Unmarshal(payload[8:], &scope) != nil) {
			return
		}
		te.enqueuePieceServe(fromPeerID, manifestHash, pieceIdx, reqID, scope)
	case swarmMsgPieceData:
		if len(payload) < 12 {
			return
		}
		pieceIdx := binary.BigEndian.Uint32(payload[0:4])
		reqID := binary.BigEndian.Uint32(payload[4:8])
		subIdx := int(binary.BigEndian.Uint16(payload[8:10]))
		subTotal := int(binary.BigEndian.Uint16(payload[10:12]))
		if subTotal <= 0 || subTotal > 2048 || subIdx < 0 || subIdx >= subTotal {
			return
		}
		te.mu.RLock()
		job := te.activeJobs[manifestHash]
		te.mu.RUnlock()
		if job == nil {
			return
		}
		slice := make([]byte, len(payload)-12)
		copy(slice, payload[12:])

		maxPieceBytes := 16 * 1024 * 1024
		if job.manifest != nil && job.manifest.PieceSize > 0 {
			maxPieceBytes = int(job.manifest.PieceSize) + 4096
			if maxPieceBytes < 64*1024 {
				maxPieceBytes = 64 * 1024
			}
		}
		if len(slice) > maxPieceBytes {
			return
		}

		key := pieceAsmKey{pieceIdx: pieceIdx, reqID: reqID}
		now := time.Now()
		var deliver *pieceDelivery
		job.asmMu.Lock()
		if job.peerLastRecv == nil {
			job.peerLastRecv = make(map[string]time.Time)
		}
		job.peerLastRecv[fromPeerID] = now
		if job.activeReqs != nil {
			expectedReq, active := job.activeReqs[pieceIdx]
			if !active || (reqID != 0 && expectedReq != 0 && reqID != expectedReq) {
				job.asmMu.Unlock()
				return
			}
		}
		maxAsm := job.maxAsmEntries
		if maxAsm <= 0 {
			maxAsm = 16
		}
		asm := job.pieceAsm[key]
		if asm == nil || asm.total != subTotal {
			if len(job.pieceAsm) >= maxAsm {
				for k, old := range job.pieceAsm {
					if now.Sub(old.lastRecv) > 15*time.Second {
						delete(job.pieceAsm, k)
					}
				}
			}
			if asm == nil && len(job.pieceAsm) >= maxAsm {
				job.asmMu.Unlock()
				return
			}
			asm = &pieceAssembler{
				parts:    make([][]byte, subTotal),
				total:    subTotal,
				lastRecv: now,
			}
			job.pieceAsm[key] = asm
		}
		if asm.parts[subIdx] == nil {
			if asm.size+len(slice) > maxPieceBytes {
				delete(job.pieceAsm, key)
				job.asmMu.Unlock()
				return
			}
			asm.parts[subIdx] = slice
			asm.received++
			asm.size += len(slice)
			asm.lastRecv = now
			job.wireBytes.Add(int64(len(slice)))
			if asm.received == asm.total {
				deliver = &pieceDelivery{
					pieceIdx:   pieceIdx,
					reqID:      reqID,
					fromPeerID: fromPeerID,
					parts:      asm.parts,
					totalSize:  asm.size,
				}
				delete(job.pieceAsm, key)
			}
		}
		job.asmMu.Unlock()

		if deliver != nil {
			select {
			case job.pieceCh <- *deliver:
			default:
				// Avoid silently dropping completed pieces under burst load.
				d := *deliver
				go func() {
					select {
					case job.pieceCh <- d:
					case <-time.After(5 * time.Second):
					}
				}()
			}
		}
	case swarmMsgPieceErr:
		if len(payload) < 4 {
			return
		}
		pieceIdx := binary.BigEndian.Uint32(payload[:4])
		te.mu.RLock()
		job := te.activeJobs[manifestHash]
		te.mu.RUnlock()
		if job != nil {
			d := pieceDelivery{pieceIdx: pieceIdx, fromPeerID: fromPeerID, errText: string(payload[4:])}
			select {
			case job.pieceCh <- d:
			default:
				go func() {
					select {
					case job.pieceCh <- d:
					case <-time.After(2 * time.Second):
					}
				}()
			}
		}
	case swarmMsgPeerProgress:
		if len(payload) < 12 {
			return
		}
		te.mu.RLock()
		entry := te.localSeeders[manifestHash]
		te.mu.RUnlock()
		if entry == nil {
			return
		}
		if entry.allowedPeerID != "" && entry.allowedPeerID != fromPeerID {
			return
		}
		if entry.roomID != "" && entry.allowedPeerID == "" {
			_, rdv, banned, ok := te.getRoomAuth(entry.roomID)
			if !ok || banned[fromPeerID] {
				return
			}
			if te.svc.mesh != nil && !te.svc.mesh.IsPeerInRendezvous(fromPeerID, rdv) {
				return
			}
		}
		completedPieces := int(binary.BigEndian.Uint32(payload[0:4]))
		downloadedBytes := int64(binary.BigEndian.Uint64(payload[4:12]))
		te.recordPeerProgress(entry, fromPeerID, completedPieces, downloadedBytes)
	case swarmMsgCancelPiece:
		if len(payload) < 8 {
			return
		}
		pieceIdx := binary.BigEndian.Uint32(payload[0:4])
		reqID := binary.BigEndian.Uint32(payload[4:8])
		te.cancelPieceServe(fromPeerID, manifestHash, pieceIdx, reqID)
	}
}

func pieceDedupKey(manifestHash string, pieceIdx uint32) string {
	return manifestHash + ":" + strconv.FormatUint(uint64(pieceIdx), 10)
}

func (te *TransferEngine) removeUploadPipe(pipe *peerUploadPipe) {
	te.sendMu.Lock()
	if te.peerSenders[pipe.peerID] == pipe {
		delete(te.peerSenders, pipe.peerID)
	}
	te.sendMu.Unlock()
	pipe.stop()
}

func (te *TransferEngine) cancelPieceServe(fromPeerID, manifestHash string, pieceIdx, reqID uint32) {
	te.sendMu.Lock()
	pipe := te.peerSenders[fromPeerID]
	te.sendMu.Unlock()
	if pipe == nil {
		return
	}
	key := pieceDedupKey(manifestHash, pieceIdx)
	pipe.dedupMu.Lock()
	if qReq, exists := pipe.queued[key]; exists && (reqID == 0 || qReq == reqID) {
		delete(pipe.queued, key)
	}
	if pipe.cancelled == nil {
		pipe.cancelled = make(map[string]uint32)
	}
	if len(pipe.cancelled) > 256 {
		clear(pipe.cancelled)
	}
	pipe.cancelled[key] = reqID
	pipe.dedupMu.Unlock()
}

func (te *TransferEngine) enqueuePieceServe(toPeerID, manifestHash string, pieceIdx, reqID uint32, scope ...pieceRequestScope) {
	te.sendMu.Lock()
	if te.peerSenders == nil {
		te.peerSenders = make(map[string]*peerUploadPipe)
	}
	pipe := te.peerSenders[toPeerID]
	if pipe == nil {
		pCtx, pCancel := context.WithCancel(context.Background())
		pipe = &peerUploadPipe{
			peerID:    toPeerID,
			reqCh:     make(chan pieceServeReq, 64),
			prepCh:    make(chan preparedPiece, 2),
			fileCache: newFileHandleCache(fileHandleCacheCap, false),
			queued:    make(map[string]uint32),
			cancelled: make(map[string]uint32),
			ctx:       pCtx,
			cancel:    pCancel,
			stopCh:    make(chan struct{}),
		}
		te.peerSenders[toPeerID] = pipe
		go te.runUploadPrepStage(pipe)
		go te.runUploadSendStage(pipe)
	}
	te.sendMu.Unlock()

	key := pieceDedupKey(manifestHash, pieceIdx)
	pipe.dedupMu.Lock()
	if _, exists := pipe.queued[key]; exists {
		pipe.queued[key] = reqID
		pipe.dedupMu.Unlock()
		return
	}
	pipe.queued[key] = reqID
	pipe.dedupMu.Unlock()

	req := pieceServeReq{manifestHash: manifestHash, pieceIdx: pieceIdx, reqID: reqID}
	if len(scope) > 0 {
		req.scope = scope[0]
	}
	select {
	case pipe.reqCh <- req:
	default:
		// Queue saturated; deliver asynchronously without blocking DataChannel OnMessage.
		go func() {
			select {
			case pipe.reqCh <- req:
			case <-pipe.stopCh:
				pipe.dedupMu.Lock()
				delete(pipe.queued, key)
				pipe.dedupMu.Unlock()
			}
		}()
	}
}

func (te *TransferEngine) runUploadPrepStage(pipe *peerUploadPipe) {
	defer te.removeUploadPipe(pipe)
	defer close(pipe.prepCh)
	defer pipe.fileCache.closeAll()
	idle := time.NewTimer(30 * time.Second)
	defer idle.Stop()
	// Release OS read handles quickly when idle so Windows users can rename/delete shared folders.
	handleIdle := time.NewTimer(250 * time.Millisecond)
	defer handleIdle.Stop()
	resetTimer := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
	}

	for {
		select {
		case <-pipe.stopCh:
			return
		case <-idle.C:
			return
		case <-handleIdle.C:
			pipe.fileCache.closeAll()
		case req := <-pipe.reqCh:
			resetTimer(idle, 30*time.Second)
			resetTimer(handleIdle, 250*time.Millisecond)
			key := pieceDedupKey(req.manifestHash, req.pieceIdx)
			if pipe.consumeCancelled(key, req.reqID) {
				te.cancelledPieces.Add(1)
				continue
			}
			pipe.dedupMu.Lock()
			if latestReqID, ok := pipe.queued[key]; ok {
				req.reqID = latestReqID
				delete(pipe.queued, key)
			}
			pipe.dedupMu.Unlock()
			if pipe.consumeCancelled(key, req.reqID) {
				te.cancelledPieces.Add(1)
				continue
			}
			prep := te.preparePiece(pipe.peerID, req, pipe.fileCache)
			select {
			case pipe.prepCh <- prep:
			case <-pipe.stopCh:
				return
			}
			if len(pipe.reqCh) == 0 && prep.entry != nil && prep.entry.manifest != nil && int(prep.pieceIdx) >= prep.entry.manifest.PieceCount-1 {
				pipe.fileCache.closeAll()
			}
			resetTimer(handleIdle, 250*time.Millisecond)
		}
	}
}

// ActiveJobRoom returns the room ID of an active swarm download for manifestHash, if any.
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

func (te *TransferEngine) resolveScopedSeedEntry(toPeerID string, req pieceServeReq, entry *localSeedEntry) (*localSeedEntry, bool) {
	rec, _ := te.svc.db.GetCommunityShare(req.scope.shareID())
	room, _ := te.svc.db.GetCommunityRoom(req.scope.roomID())
	if room == nil || rec == nil || entry.isSingleFile || rec.RoomID != room.RoomID || !rec.IsSeeding || rec.ManifestHash != req.manifestHash || !te.svc.mesh.IsPeerInRendezvous(toPeerID, room.RendezvousID) {
		return nil, false
	}
	if entry.manifest.ShareID == rec.ShareID {
		return entry, true
	}
	var alt SharedFolderManifest
	if json.Unmarshal([]byte(rec.ManifestJSON), &alt) != nil || VerifyShareManifest(&alt, true) != nil || rec.LocalPath == "" {
		return nil, false
	}
	return &localSeedEntry{
		manifest: &alt,
		roomID:   rec.RoomID,
		offsets:  computeFileOffsets(alt.Files),
		localDir: rec.LocalPath,
	}, true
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

func (te *TransferEngine) preparePiece(toPeerID string, req pieceServeReq, cache *fileHandleCache) preparedPiece {
	out := preparedPiece{
		manifestHash: req.manifestHash,
		pieceIdx:     req.pieceIdx,
		reqID:        req.reqID,
	}
	// Hard-block all bulk file transfers over TURN relay connections (strictly direct P2P only).
	if te.svc.mesh.IsRelayed(toPeerID) {
		out.errMsg = "direct_p2p_required"
		return out
	}

	te.mu.RLock()
	entry := te.localSeeders[req.manifestHash]
	te.mu.RUnlock()
	if entry == nil {
		out.errMsg = "not_seeding"
		return out
	}
	if req.scope.roomID() != "" {
		resolved, ok := te.resolveScopedSeedEntry(toPeerID, req, entry)
		if !ok {
			out.errMsg = "invalid_source"
			return out
		}
		entry = resolved
		out.confirm = true
	}
	if entry.allowedPeerID != "" && entry.allowedPeerID != toPeerID {
		out.errMsg = "unauthorized"
		return out
	}

	var encKey []byte
	if len(entry.customKey) == 32 {
		encKey = entry.customKey
		if entry.roomID != "" && entry.allowedPeerID == "" {
			_, rdv, banned, ok := te.getRoomAuth(entry.roomID)
			if !ok {
				out.errMsg = "room_missing"
				return out
			}
			if banned[toPeerID] {
				out.errMsg = "banned"
				return out
			}
			if te.svc.mesh != nil && !te.svc.mesh.IsPeerInRendezvous(toPeerID, rdv) {
				out.errMsg = "unauthorized"
				return out
			}
		}
	} else {
		roomKey, rdv, banned, ok := te.getRoomAuth(entry.roomID)
		if !ok {
			out.errMsg = "room_missing"
			return out
		}
		if banned[toPeerID] {
			out.errMsg = "banned"
			return out
		}
		if te.svc.mesh != nil && !te.svc.mesh.IsPeerInRendezvous(toPeerID, rdv) {
			out.errMsg = "unauthorized"
			return out
		}
		encKey = roomKey
	}

	var plain []byte
	var err error
	if entry.isSingleFile {
		plain, err = readSingleFilePiece(entry.singleFilePath, entry.manifest.TotalBytes, entry.manifest.PieceSize, cache, int(req.pieceIdx))
	} else {
		plain, err = readLogicalPieceWithCache(entry.localDir, entry.manifest, entry.offsets, cache, int(req.pieceIdx))
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !entry.isSingleFile {
			go te.svc.VerifySingleShareNow(entry.manifest.ShareID)
		}
		out.errMsg = "read_error"
		return out
	}
	sealed, err := crypto.EncryptFileChunk(encKey, req.manifestHash, req.pieceIdx, plain)
	if err != nil {
		out.errMsg = "encrypt_error"
		return out
	}
	out.entry = entry
	out.sealed = sealed
	return out
}

func (te *TransferEngine) runUploadSendStage(pipe *peerUploadPipe) {
	defer te.removeUploadPipe(pipe)
	sendErr := func(manifestHash string, pieceIdx uint32, msg string) {
		buf := make([]byte, 4+len(msg))
		binary.BigEndian.PutUint32(buf[:4], pieceIdx)
		copy(buf[4:], msg)
		_ = te.svc.mesh.SendSwarm(pipe.peerID, encodeSwarmFrame(swarmMsgPieceErr, manifestHash, buf))
	}

	for {
		select {
		case <-pipe.stopCh:
			return
		case prep, ok := <-pipe.prepCh:
			if !ok {
				return
			}
			if prep.errMsg != "" {
				sendErr(prep.manifestHash, prep.pieceIdx, prep.errMsg)
				continue
			}
			key := pieceDedupKey(prep.manifestHash, prep.pieceIdx)
			if pipe.consumeCancelled(key, prep.reqID) {
				te.cancelledPieces.Add(1)
				prep.sealed = nil
				continue
			}
			sealed := prep.sealed
			subSize := swarmSubChunk
			if len(sealed) > 4*1024*1024+1024 {
				subSize = swarmSubChunkXLarge
			} else if len(sealed) > 2*1024*1024 {
				subSize = swarmSubChunkLarge
			}
			subTotal := (len(sealed) + subSize - 1) / subSize
			if subTotal == 0 {
				subTotal = 1
			}
			cancelledMid := false
			for subIdx := 0; subIdx < subTotal; subIdx++ {
				if pipe.consumeCancelled(key, prep.reqID) {
					te.cancelledPieces.Add(1)
					cancelledMid = true
					break
				}
				if !te.svc.mesh.WaitSwarmBufferLow(pipe.ctx, pipe.peerID, swarmBufferHighWater) {
					return
				}
				start := subIdx * subSize
				end := start + subSize
				if end > len(sealed) {
					end = len(sealed)
				}
				chunk := sealed[start:end]
				te.mu.RLock()
				upLim := te.uploadLimiter
				te.mu.RUnlock()
				if upLim != nil {
					if err := upLim.Wait(pipe.ctx, int64(len(chunk))); err != nil {
						return
					}
				}
				buf := make([]byte, 12+len(chunk))
				binary.BigEndian.PutUint32(buf[0:4], prep.pieceIdx)
				binary.BigEndian.PutUint32(buf[4:8], prep.reqID)
				binary.BigEndian.PutUint16(buf[8:10], uint16(subIdx))
				binary.BigEndian.PutUint16(buf[10:12], uint16(subTotal))
				copy(buf[12:], chunk)
				if err := te.svc.mesh.SendSwarm(pipe.peerID, encodeSwarmFrame(swarmMsgPieceData, prep.manifestHash, buf)); err != nil {
					if !te.svc.mesh.IsPeerConnected(pipe.peerID) || err.Error() == "swarm channel not open" || err.Error() == "peer not connected" {
						return
					}
					sendErr(prep.manifestHash, prep.pieceIdx, "send_error")
					break
				}
				te.recordUploadChunk(prep.entry, pipe.peerID, prep.pieceIdx, int64(len(chunk)), subIdx == subTotal-1)
				if prep.confirm && subIdx == subTotal-1 {
					te.svc.delivered(pipe.peerID, prep.entry.manifest, int(prep.pieceIdx))
				}
			}
			if !cancelledMid {
				pipe.clearCancelled(key, prep.reqID)
			}
			prep.sealed = nil
			sealed = nil
		}
	}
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

// DownloadShare implements downloader.P2PTransferEngine with multi-peer swarming, BLAKE3 verification, and resume state.
func (te *TransferEngine) DownloadShare(
	ctx context.Context,
	roomID string,
	shareID string,
	manifestHash string,
	localDir string,
	limiter *downloader.RateLimiter,
	onProgress func(downloader.P2PProgressUpdate),
) error {
	return te.downloadShareInternal(ctx, roomID, shareID, manifestHash, localDir, nil, limiter, onProgress)
}

// DownloadShareSelected implements downloader.P2PSelectiveTransferEngine, downloading and verifying only selectedFiles.
// Partial downloads do not register as full-manifest local seeders.
func (te *TransferEngine) DownloadShareSelected(
	ctx context.Context,
	roomID string,
	shareID string,
	manifestHash string,
	localDir string,
	selectedFiles []string,
	limiter *downloader.RateLimiter,
	onProgress func(downloader.P2PProgressUpdate),
) error {
	return te.downloadShareInternal(ctx, roomID, shareID, manifestHash, localDir, selectedFiles, limiter, onProgress)
}

func sameSelectionSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, s := range a {
		set[s] = struct{}{}
	}
	for _, s := range b {
		if _, ok := set[s]; !ok {
			return false
		}
	}
	return true
}

func (te *TransferEngine) downloadShareInternal(
	ctx context.Context,
	roomID string,
	shareID string,
	manifestHash string,
	localDir string,
	selectedFiles []string,
	limiter *downloader.RateLimiter,
	onProgress func(downloader.P2PProgressUpdate),
) (retErr error) {
	roomRec, err := te.svc.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return errors.New("комната не найдена")
	}
	if err := os.MkdirAll(localDir, 0755); err != nil {
		return fmt.Errorf("не удалось создать папку назначения: %w", err)
	}

	te.svc.mesh.RefreshConnectionTypes()
	allSeeders := te.OnlineSeedersFor(manifestHash)
	directCount, relayedCount := 0, 0
	for _, pid := range allSeeders {
		if pid == te.svc.id.PeerID {
			continue
		}
		if te.svc.mesh.IsRelayed(pid) {
			relayedCount++
		} else {
			directCount++
		}
	}
	if relayedCount > 0 && directCount == 0 {
		if onProgress != nil {
			onProgress(downloader.P2PProgressUpdate{
				StatusNote: "Прямое P2P недоступно (TURN-релей); передача файлов через сервер запрещена",
			})
		}
		return errors.New("прямое P2P-соединение с сидером недоступно (подключение через TURN-релей; передача файлов через сервер запрещена — включите UPnP на роутере)")
	}

	if onProgress != nil {
		onProgress(downloader.P2PProgressUpdate{StatusNote: "Получение манифеста файлов..."})
	}
	manifest, err := te.svc.FetchFullManifest(ctx, roomID, shareID)
	if err != nil {
		return err
	}
	if manifest.ManifestHash != manifestHash || manifest.RoomID != roomID || manifest.ShareID != shareID || VerifyShareManifest(manifest, true) != nil {
		return errors.New("хэш манифеста изменился")
	}

	hasExisting := false
	var selectedSet map[string]bool
	var selectedNormalized []string
	if len(selectedFiles) > 0 {
		reqSet := make(map[string]bool, len(selectedFiles))
		for _, raw := range selectedFiles {
			if safe, err := SanitizeShareRelPath(raw); err == nil {
				reqSet[safe] = true
			}
		}
		selectedSet = make(map[string]bool, len(reqSet))
		for _, fe := range manifest.Files {
			if reqSet[fe.RelPath] {
				selectedSet[fe.RelPath] = true
				selectedNormalized = append(selectedNormalized, fe.RelPath)
			}
		}
		if len(selectedSet) == 0 {
			return errors.New("выбранные файлы не найдены в раздаче")
		}
	}
	isPartial := len(selectedSet) > 0 && len(selectedSet) < len(manifest.Files)
	targetTotalFiles := manifest.FileCount
	targetTotalBytes := manifest.TotalBytes
	if isPartial {
		targetTotalFiles = len(selectedSet)
		targetTotalBytes = 0
		for _, fe := range manifest.Files {
			if selectedSet[fe.RelPath] {
				targetTotalBytes += fe.Size
			}
		}
	}

	// Pre-create parent dirs & empty zero-byte files (only for selected files when partial).
	for _, fe := range manifest.Files {
		safe, err := SanitizeShareRelPath(fe.RelPath)
		if err != nil {
			return err
		}
		if isPartial && !selectedSet[safe] {
			continue
		}
		fp := filepath.Join(localDir, filepath.FromSlash(safe))
		if !hasExisting && fe.Size > 0 {
			if info, err := os.Stat(fp); err == nil && info.Size() > 0 {
				hasExisting = true
			}
		}
		if err := os.MkdirAll(filepath.Dir(fp), 0755); err != nil {
			return err
		}
		if fe.Size == 0 {
			f, err := os.OpenFile(fp, os.O_CREATE|os.O_WRONLY, 0644)
			if err == nil {
				_ = f.Close()
			}
		}
	}

	// Load or initialize resume state (.ducke.p2p.state).
	statePath := filepath.Join(localDir, stateFileName)
	state := p2pDownloadState{
		ManifestHash:  manifestHash,
		TotalBytes:    manifest.TotalBytes,
		PieceCount:    manifest.PieceCount,
		Completed:     make([]byte, manifest.PieceCount),
		SelectedFiles: selectedNormalized,
	}
	hasSavedState := false
	if b, err := os.ReadFile(statePath); err == nil {
		var saved p2pDownloadState
		if json.Unmarshal(b, &saved) == nil && saved.ManifestHash == manifestHash && len(saved.Completed) == manifest.PieceCount {
			if !isPartial || sameSelectionSlices(saved.SelectedFiles, selectedNormalized) {
				state = saved
				hasSavedState = true
			}
		}
	}
	saveState := func() {
		tmpPath := statePath + ".tmp"
		if b, err := json.Marshal(&state); err == nil {
			if os.WriteFile(tmpPath, b, 0644) == nil {
				_ = os.Rename(tmpPath, statePath)
			}
		}
	}

	offsets := computeFileOffsets(manifest.Files)
	var wantedPieces []bool
	if isPartial {
		wantedPieces = make([]bool, manifest.PieceCount)
		for i, fe := range manifest.Files {
			if !selectedSet[fe.RelPath] || fe.Size <= 0 {
				continue
			}
			fStart := offsets[i]
			fEnd := fStart + fe.Size
			pStart := int(fStart / manifest.PieceSize)
			pEnd := int((fEnd - 1) / manifest.PieceSize)
			if pStart < 0 {
				pStart = 0
			}
			if pEnd >= manifest.PieceCount {
				pEnd = manifest.PieceCount - 1
			}
			for p := pStart; p <= pEnd; p++ {
				wantedPieces[p] = true
			}
		}
		if hasExisting && !hasSavedState {
			// Verify already-present selected files individually without touching unselected neighbors.
			for i, fe := range manifest.Files {
				if !selectedSet[fe.RelPath] || fe.Size <= 0 {
					continue
				}
				fp := filepath.Join(localDir, filepath.FromSlash(fe.RelPath))
				if info, err := os.Stat(fp); err == nil && info.Size() == fe.Size {
					if verifySingleFileBLAKE3(fp, fe.Size, fe.BLAKE3) == nil {
						fStart := offsets[i]
						fEnd := fStart + fe.Size
						pStart := int(fStart / manifest.PieceSize)
						pEnd := int((fEnd - 1) / manifest.PieceSize)
						for p := pStart; p <= pEnd; p++ {
							pByteStart := int64(p) * manifest.PieceSize
							pByteEnd := pByteStart + pieceLength(manifest, p)
							if pByteStart >= fStart && pByteEnd <= fEnd {
								state.Completed[p] = 1
							}
						}
					}
				}
			}
		}
	} else {
		// Recheck local ranges before trusting a resume bitmap or reusing an old version.
		if err := reverifyLocalPieces(ctx, localDir, manifest, offsets, &state, hasExisting, hasSavedState); err != nil {
			return err
		}
	}
	var downloadedBytes int64
	wantedTotalCount := 0
	remaining := make([]int, 0, manifest.PieceCount)
	for i := 0; i < manifest.PieceCount; i++ {
		if isPartial && !wantedPieces[i] {
			continue
		}
		wantedTotalCount++
		if state.Completed[i] == 1 {
			downloadedBytes += pieceLength(manifest, i)
		} else {
			remaining = append(remaining, i)
		}
	}
	if isPartial && downloadedBytes > targetTotalBytes {
		downloadedBytes = targetTotalBytes
	}

	required := targetTotalBytes - downloadedBytes
	if required < 0 {
		required = 0
	}
	if free, _, err := downloader.GetDiskSpace(localDir); err == nil && free > 0 && free < required {
		return fmt.Errorf("недостаточно места на диске (требуется %s)", downloader.FormatBytes(required))
	}
	pieceChCap := budgetedCount(32<<20, manifest.PieceSize, 4, 16)
	verifyChCap := budgetedCount(16<<20, manifest.PieceSize, 2, 8)
	maxAsmEntries := budgetedCount(64<<20, manifest.PieceSize, 8, 32)
	maxPendingWrites := budgetedCount(maxPendingWriteBytes, manifest.PieceSize, 2, 16)

	job := &activeSwarmJob{
		source:        make(chan *downloader.ChangeSource, 1),
		room:          roomID,
		share:         shareID,
		manifestHash:  manifestHash,
		roomKey:       roomRec.RoomKey,
		localDir:      localDir,
		manifest:      manifest,
		offsets:       offsets,
		pieceCh:       make(chan pieceDelivery, pieceChCap),
		priorityCh:    make(chan []int, 16),
		activeReqs:    make(map[uint32]uint32),
		pieceAsm:      make(map[pieceAsmKey]*pieceAssembler),
		maxAsmEntries: maxAsmEntries,
		peerLastRecv:  make(map[string]time.Time),
		completedBits: append([]byte(nil), state.Completed...),
		pieceWaiters:  make(map[int][]chan struct{}),
	}
	completed := false
	var cancelAllInFlight func()
	var oldStreamCancel context.CancelFunc
	te.mu.Lock()
	if old := te.activeJobs[manifestHash]; old != nil && old.streamOnly {
		oldStreamCancel = old.cancelFunc
	}
	te.activeJobs[manifestHash] = job
	te.mu.Unlock()
	if oldStreamCancel != nil {
		oldStreamCancel()
	}
	defer func() {
		if !completed && cancelAllInFlight != nil {
			cancelAllInFlight()
		}
		te.mu.Lock()
		if te.activeJobs[manifestHash] == job {
			delete(te.activeJobs, manifestHash)
		}
		te.mu.Unlock()
		if !completed && retErr != nil {
			job.setError(retErr)
		}
		job.finishWaiters(completed)
		if !completed {
			saveState()
		}
		if manifest.TotalBytes >= 64<<20 {
			debug.FreeOSMemory()
		}
	}()

	// Async verify workers: assemble sub-chunks, decrypt in-place, and BLAKE3-verify off the network loop.
	type verifiedPiece struct {
		pieceIdx   uint32
		reqID      uint32
		fromPeerID string
		plain      []byte
		errText    string
		ok         bool
	}
	numVerify := runtime.NumCPU()
	if numVerify < 2 {
		numVerify = 2
	} else if numVerify > 4 {
		numVerify = 4
	}
	if manifest.PieceSize >= 4<<20 {
		numVerify = 2
	}
	workerDone := make(chan struct{})
	verifiedCh := make(chan verifiedPiece, verifyChCap)
	var verifyWg sync.WaitGroup
	for w := 0; w < numVerify; w++ {
		verifyWg.Add(1)
		go func() {
			defer verifyWg.Done()
			for {
				select {
				case <-workerDone:
					return
				case del := <-job.pieceCh:
					res := verifiedPiece{
						pieceIdx:   del.pieceIdx,
						reqID:      del.reqID,
						fromPeerID: del.fromPeerID,
						errText:    del.errText,
					}
					idx := int(del.pieceIdx)
					if del.errText == "" && idx >= 0 && idx < manifest.PieceCount {
						var sealed []byte
						if len(del.parts) == 1 {
							sealed = del.parts[0]
						} else {
							sealed = make([]byte, 0, del.totalSize)
							for _, p := range del.parts {
								sealed = append(sealed, p...)
							}
						}
						del.parts = nil
						plain, derr := crypto.DecryptFileChunkInPlace(roomRec.RoomKey, manifestHash, del.pieceIdx, sealed)
						sealed = nil
						if derr == nil {
							sum := blake3.Sum256(plain)
							if hex.EncodeToString(sum[:]) == manifest.PieceHashes[idx] {
								res.plain = plain
								res.ok = true
							}
						}
					}
					select {
					case verifiedCh <- res:
					case <-workerDone:
						return
					}
				}
			}
		}()
	}

	// Dedicated single-writer disk goroutine with pooled LRU file handles.
	type writeReq struct {
		pieceIdx int
		plain    []byte
	}
	type writeRes struct {
		pieceIdx      int
		size          int64
		err           error
		deferredToMem bool
		evicted       []int
		flushed       []int
	}
	writtenChCap := maxPendingWrites
	if writtenChCap < 4 {
		writtenChCap = 4
	}
	writeDone := make(chan struct{})
	writeCh := make(chan writeReq, 2)
	writtenCh := make(chan writeRes, writtenChCap)
	var writeWg sync.WaitGroup
	writeWg.Add(1)
	go func() {
		defer writeWg.Done()
		writeCache := newFileHandleCache(fileHandleCacheCap, true)
		defer writeCache.closeAll()
		var deferredPieces []int
		for {
			select {
			case <-writeDone:
				return
			case wr := <-writeCh:
				if d := testWriteDelay.Load(); d > 0 {
					time.Sleep(time.Duration(d))
				}
				canWrite, checkErr := canWritePieceWithoutZeroFillSelected(localDir, manifest, offsets, writeCache, wr.pieceIdx, len(wr.plain), selectedSet)
				if checkErr == nil && !canWrite {
					plainLen := int64(len(wr.plain))
					evicted := job.storeMemPiece(wr.pieceIdx, wr.plain)
					wr.plain = nil
					if len(evicted) > 0 {
						evMap := make(map[int]struct{}, len(evicted))
						for _, evIdx := range evicted {
							evMap[evIdx] = struct{}{}
						}
						kept := deferredPieces[:0]
						for _, id := range deferredPieces {
							if _, dropped := evMap[id]; !dropped {
								kept = append(kept, id)
							}
						}
						deferredPieces = kept
					}
					deferredPieces = append(deferredPieces, wr.pieceIdx)
					sort.Ints(deferredPieces)
					select {
					case writtenCh <- writeRes{
						pieceIdx:      wr.pieceIdx,
						size:          plainLen,
						deferredToMem: true,
						evicted:       evicted,
					}:
					case <-writeDone:
						return
					}
					continue
				}
				plainLen := int64(len(wr.plain))
				werr := writeLogicalPieceWithCacheSelected(localDir, manifest, offsets, writeCache, wr.pieceIdx, wr.plain, selectedSet)
				wr.plain = nil
				var flushed []int
				if werr == nil && len(deferredPieces) > 0 {
					kept := deferredPieces[:0]
					for _, dIdx := range deferredPieces {
						buf, ok := job.getMemPiece(dIdx)
						if !ok {
							continue
						}
						okWrite, cErr := canWritePieceWithoutZeroFillSelected(localDir, manifest, offsets, writeCache, dIdx, len(buf), selectedSet)
						if cErr == nil && okWrite {
							if ferr := writeLogicalPieceWithCacheSelected(localDir, manifest, offsets, writeCache, dIdx, buf, selectedSet); ferr != nil {
								werr = ferr
								break
							}
							job.deleteMemPiece(dIdx)
							flushed = append(flushed, dIdx)
						} else {
							kept = append(kept, dIdx)
						}
					}
					deferredPieces = kept
				}
				select {
				case writtenCh <- writeRes{pieceIdx: wr.pieceIdx, size: plainLen, err: werr, flushed: flushed}:
				case <-writeDone:
					return
				}
			}
		}
	}()
	var stopWorkersOnce sync.Once
	stopWorkers := func() {
		stopWorkersOnce.Do(func() {
			close(workerDone)
			close(writeDone)
			verifyWg.Wait()
			writeWg.Wait()
		})
	}
	defer stopWorkers()

	// Query all connected room peers for HAVE.
	querySeeders := func() []string {
		peers := te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID)
		q := encodeSwarmFrame(swarmMsgHaveQuery, manifestHash, nil)
		for _, pid := range peers {
			_ = te.svc.mesh.SendSwarm(pid, q)
		}
		all := te.OnlineSeedersFor(manifestHash)
		usable := make([]string, 0, len(all))
		for _, pid := range all {
			if pid == te.svc.id.PeerID {
				continue
			}
			if !te.svc.mesh.IsPeerInRendezvous(pid, roomRec.RendezvousID) {
				continue
			}
			// Files are strictly direct P2P only — never transfer through TURN relays.
			if te.svc.mesh.IsRelayed(pid) {
				continue
			}
			usable = append(usable, pid)
		}
		return usable
	}

	seeders := querySeeders()
	if len(seeders) == 0 {
		time.Sleep(400 * time.Millisecond)
		seeders = querySeeders()
	}

	type inFlightEntry struct {
		peerID string
		reqID  uint32
		sentAt time.Time
	}
	inFlight := make(map[int]inFlightEntry)
	cancelAllInFlight = func() {
		for idx, ent := range inFlight {
			_ = te.svc.mesh.SendSwarm(ent.peerID, encodeSwarmFrame(swarmMsgCancelPiece, manifestHash, encodeCancelPiecePayload(idx, ent.reqID)))
		}
	}
	retryQueue := make(map[int]time.Time)
	writingSet := make(map[int]bool)
	deferredSet := make(map[int]bool)
	var pendingWriteBuf []writeReq
	pendingWrites := 0
	var pendingWriteBytes int64

	maxPipelineCap := budgetedCount(16<<20, manifest.PieceSize, 2, 8)
	minPipeline := 2
	pipelinePerSeeder := minPipeline
	completedSinceGrow := 0
	completedPieces := wantedTotalCount - len(remaining)
	retryCount := 0
	timeoutCount := 0

	nextQueue := append([]int(nil), remaining...)
	lastStateSave := time.Now()
	lastQuery := time.Now()
	lastMaint := time.Now()
	lastStatsLog := time.Now()
	lastStatsWire := int64(0)
	var lastProgressEmit time.Time
	var lastProgressSent time.Time
	lastNote := ""
	currentFile := ""
	currentFileIdx := 0
	if len(remaining) > 0 {
		currentFile, currentFileIdx = fileForPiece(manifest, offsets, remaining[0])
	}
	seederRR := 0

	clearPieceAsm := func(pieceIdx int, matchReqID uint32) {
		idxU32 := uint32(pieceIdx)
		job.asmMu.Lock()
		if matchReqID == 0 {
			delete(job.activeReqs, idxU32)
		} else if job.activeReqs[idxU32] == matchReqID {
			delete(job.activeReqs, idxU32)
		}
		for k := range job.pieceAsm {
			if k.pieceIdx == idxU32 && (matchReqID == 0 || k.reqID == matchReqID) {
				delete(job.pieceAsm, k)
			}
		}
		job.asmMu.Unlock()
	}

	scheduleRetry := func(idx int, delay time.Duration) {
		if _, already := retryQueue[idx]; !already {
			retryQueue[idx] = time.Now().Add(delay)
			retryCount++
		}
	}

	dispatchMore := func() {
		if len(seeders) == 0 || len(nextQueue) == 0 {
			return
		}
		maxTotal := len(seeders) * pipelinePerSeeder
		for len(inFlight) < maxTotal && len(nextQueue) > 0 {
			if pendingWriteBytes >= maxPendingWriteBytes || len(pendingWriteBuf)+pendingWrites >= maxPendingWrites {
				break
			}
			idx := nextQueue[0]
			nextQueue = nextQueue[1:]
			if state.Completed[idx] == 1 || writingSet[idx] || deferredSet[idx] {
				continue
			}
			peerID := seeders[seederRR%len(seeders)]
			seederRR++
			thisReq := te.nextReqID()
			job.asmMu.Lock()
			job.activeReqs[uint32(idx)] = thisReq
			job.asmMu.Unlock()
			var reqBuf [8]byte
			binary.BigEndian.PutUint32(reqBuf[0:4], uint32(idx))
			binary.BigEndian.PutUint32(reqBuf[4:8], thisReq)
			if err := te.svc.mesh.SendSwarm(peerID, encodeSwarmFrame(swarmMsgReqPiece, manifestHash, append(reqBuf[:], []byte(qJSON(pieceRequestScope{roomID, shareID}))...))); err == nil {
				inFlight[idx] = inFlightEntry{peerID: peerID, reqID: thisReq, sentAt: time.Now()}
			} else {
				clearPieceAsm(idx, thisReq)
				nextQueue = append(nextQueue, idx)
				break
			}
		}
	}

	emitProgress := func(force bool, note string) {
		if onProgress == nil {
			return
		}
		if !force && note == lastNote && time.Since(lastProgressEmit) < 200*time.Millisecond {
			return
		}
		lastNote = note
		lastProgressEmit = time.Now()
		fName := currentFile
		fIdx := currentFileIdx
		if note != "" {
			fName = ""
			fIdx = 0
		}
		repDownloaded := downloadedBytes
		if isPartial && repDownloaded > targetTotalBytes {
			repDownloaded = targetTotalBytes
		}
		onProgress(downloader.P2PProgressUpdate{
			DownloadedBytes: repDownloaded,
			WireBytes:       job.wireBytes.Load(),
			TotalBytes:      targetTotalBytes,
			CurrentFile:     fName,
			FileIndex:       fIdx,
			TotalFiles:      targetTotalFiles,
			Seeds:           len(seeders),
			Peers:           len(te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID)),
			StatusNote:      note,
		})
	}

	sendPeerProgress := func(force bool) {
		if len(seeders) == 0 {
			return
		}
		if !force && time.Since(lastProgressSent) < 500*time.Millisecond {
			return
		}
		lastProgressSent = time.Now()
		frame := encodeSwarmFrame(swarmMsgPeerProgress, manifestHash, encodePeerProgressPayload(completedPieces, downloadedBytes))
		for _, pid := range seeders {
			_ = te.svc.mesh.SendSwarm(pid, frame)
		}
	}

	sendPeerProgress(true)
	dispatchMore()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for len(nextQueue) > 0 || len(inFlight) > 0 || len(retryQueue) > 0 || len(pendingWriteBuf) > 0 || pendingWrites > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		note := ""
		if len(seeders) == 0 {
			all := te.OnlineSeedersFor(manifestHash)
			if len(all) > 0 {
				note = "Прямое P2P недоступно (Symmetric NAT); передача файлов через сервер-релей запрещена"
			} else {
				note = "Ожидание онлайн-сидеров..."
			}
		}
		emitProgress(false, note)

		var outWriteCh chan<- writeReq
		var nextWrite writeReq
		if len(pendingWriteBuf) > 0 {
			outWriteCh = writeCh
			nextWrite = pendingWriteBuf[0]
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case change := <-job.source:
			return change
		case prio := <-job.priorityCh:
			waiters := job.activeWaiterPieces()
			seen := make(map[int]struct{}, len(prio)+len(waiters))
			front := make([]int, 0, len(prio)+len(waiters))
			addPrio := func(idx int) {
				if idx < 0 || idx >= manifest.PieceCount {
					return
				}
				if _, dup := seen[idx]; dup {
					return
				}
				seen[idx] = struct{}{}
				if state.Completed[idx] == 1 || writingSet[idx] || deferredSet[idx] {
					return
				}
				if _, inf := inFlight[idx]; inf {
					return
				}
				delete(retryQueue, idx)
				front = append(front, idx)
			}
			for _, idx := range prio {
				addPrio(idx)
			}
			for _, idx := range waiters {
				addPrio(idx)
			}
			if len(front) > 0 {
				var cancelled []int
				for idx, ent := range inFlight {
					if _, keep := seen[idx]; keep {
						continue
					}
					_ = te.svc.mesh.SendSwarm(ent.peerID, encodeSwarmFrame(swarmMsgCancelPiece, manifestHash, encodeCancelPiecePayload(idx, ent.reqID)))
					delete(inFlight, idx)
					clearPieceAsm(idx, ent.reqID)
					if state.Completed[idx] == 0 && !writingSet[idx] && !deferredSet[idx] {
						cancelled = append(cancelled, idx)
					}
				}
				filteredQueue := make([]int, 0, len(nextQueue)+len(cancelled))
				for _, qIdx := range nextQueue {
					if _, moved := seen[qIdx]; !moved {
						filteredQueue = append(filteredQueue, qIdx)
					}
				}
				if len(cancelled) > 0 {
					filteredQueue = append(cancelled, filteredQueue...)
				}
				nextQueue = append(front, filteredQueue...)
				dispatchMore()
			}
		case outWriteCh <- nextWrite:
			pendingWriteBuf[0] = writeReq{}
			pendingWriteBuf = pendingWriteBuf[1:]
			if len(pendingWriteBuf) == 0 {
				pendingWriteBuf = nil
			}
			pendingWrites++
		case wr := <-writtenCh:
			pendingWrites--
			pendingWriteBytes -= wr.size
			if pendingWriteBytes < 0 {
				pendingWriteBytes = 0
			}
			delete(writingSet, wr.pieceIdx)
			if wr.err != nil {
				return wr.err
			}
			for _, fIdx := range wr.flushed {
				delete(deferredSet, fIdx)
				state.Completed[fIdx] = 1
			}
			if wr.deferredToMem {
				deferredSet[wr.pieceIdx] = true
				for _, evIdx := range wr.evicted {
					delete(deferredSet, evIdx)
					completedPieces--
					downloadedBytes -= pieceLength(manifest, evIdx)
					if downloadedBytes < 0 {
						downloadedBytes = 0
					}
					if job.hasWaiters(evIdx) {
						nextQueue = append([]int{evIdx}, nextQueue...)
					} else {
						nextQueue = append(nextQueue, evIdx)
					}
				}
			} else {
				state.Completed[wr.pieceIdx] = 1
			}
			job.markPieceReady(wr.pieceIdx)
			completedPieces++
			downloadedBytes += wr.size
			currentFile, currentFileIdx = fileForPiece(manifest, offsets, wr.pieceIdx)
			if time.Since(lastStateSave) > 2*time.Second {
				saveState()
				lastStateSave = time.Now()
			}
			allDone := len(nextQueue)+len(inFlight)+len(retryQueue)+len(pendingWriteBuf)+pendingWrites == 0
			emitProgress(allDone, "")
			sendPeerProgress(allDone)
			dispatchMore()
		case vp := <-verifiedCh:
			idx := int(vp.pieceIdx)
			if vp.errText != "" || !vp.ok {
				inf, exists := inFlight[idx]
				if !exists {
					continue
				}
				if vp.reqID != 0 && inf.reqID != vp.reqID {
					continue
				}
				delete(inFlight, idx)
				clearPieceAsm(idx, inf.reqID)
				if idx < 0 || idx >= manifest.PieceCount || state.Completed[idx] == 1 || writingSet[idx] {
					dispatchMore()
					continue
				}
				scheduleRetry(idx, 500*time.Millisecond)
				continue
			}
			delete(inFlight, idx)
			delete(retryQueue, idx)
			clearPieceAsm(idx, 0)
			if idx < 0 || idx >= manifest.PieceCount || state.Completed[idx] == 1 || writingSet[idx] {
				dispatchMore()
				continue
			}
			if limiter != nil {
				if err := limiter.Wait(ctx, int64(len(vp.plain))); err != nil {
					return err
				}
			}
			completedSinceGrow++
			if completedSinceGrow >= 2 && pipelinePerSeeder < maxPipelineCap {
				pipelinePerSeeder++
				completedSinceGrow = 0
			}
			writingSet[idx] = true
			pendingWriteBytes += int64(len(vp.plain))
			pendingWriteBuf = append(pendingWriteBuf, writeReq{pieceIdx: idx, plain: vp.plain})
			// Keep wire saturated up to the pendingWriteBytes backpressure cap.
			dispatchMore()
		case <-ticker.C:
			now := time.Now()
			if now.Sub(lastMaint) < time.Second {
				continue
			}
			lastMaint = now

			requeued := false
			for idx, readyAt := range retryQueue {
				if !now.Before(readyAt) {
					delete(retryQueue, idx)
					if state.Completed[idx] == 0 && !writingSet[idx] {
						nextQueue = append(nextQueue, idx)
						requeued = true
					}
				}
			}

			job.asmMu.Lock()
			peerLastRecv := make(map[string]time.Time, len(job.peerLastRecv))
			for pid, ts := range job.peerLastRecv {
				peerLastRecv[pid] = ts
			}
			job.asmMu.Unlock()

			hardCap := 120 * time.Second
			if manifest.PieceSize > 0 {
				// Scale hard cap so even slow links + FIFO-queued pipeline pieces never livelock.
				if scaled := time.Duration(manifest.PieceSize/(32*1024)) * time.Second * time.Duration(pipelinePerSeeder); scaled > hardCap {
					hardCap = scaled
				}
			}

			timedOutAny := false
			for idx, entry := range inFlight {
				peerConnected := te.svc.mesh.IsPeerConnected(entry.peerID)
				lastRecv := peerLastRecv[entry.peerID]
				peerIdle := now.Sub(entry.sentAt)
				if !lastRecv.IsZero() && lastRecv.After(entry.sentAt) {
					peerIdle = now.Sub(lastRecv)
				}
				if !peerConnected || peerIdle > 12*time.Second || now.Sub(entry.sentAt) > hardCap {
					delete(inFlight, idx)
					if !peerConnected {
						clearPieceAsm(idx, entry.reqID)
					}
					if state.Completed[idx] == 0 && !writingSet[idx] {
						nextQueue = append(nextQueue, idx)
						requeued = true
						timeoutCount++
						timedOutAny = true
					}
				}
			}
			if timedOutAny {
				pipelinePerSeeder = minPipeline
				completedSinceGrow = 0
			}
			if len(seeders) == 0 {
				if time.Since(lastQuery) >= 2*time.Second {
					seeders = querySeeders()
					lastQuery = now
				} else {
					all := te.OnlineSeedersFor(manifestHash)
					usable := make([]string, 0, len(all))
					for _, pid := range all {
						if pid == te.svc.id.PeerID {
							continue
						}
						if !te.svc.mesh.IsPeerInRendezvous(pid, roomRec.RendezvousID) {
							continue
						}
						if te.svc.mesh.IsRelayed(pid) {
							continue
						}
						usable = append(usable, pid)
					}
					seeders = usable
				}
			} else if requeued || time.Since(lastQuery) > 5*time.Second {
				seeders = querySeeders()
				lastQuery = now
			}
			if len(seeders) > 0 && len(nextQueue) > 0 && (requeued || len(inFlight) < len(seeders)*pipelinePerSeeder) {
				dispatchMore()
			}
			job.asmMu.Lock()
			for k, asm := range job.pieceAsm {
				if now.Sub(asm.lastRecv) > 60*time.Second {
					delete(job.pieceAsm, k)
				}
			}
			job.asmMu.Unlock()
			if now.Sub(lastStatsLog) >= 10*time.Second {
				curWire := job.wireBytes.Load()
				kbps := float64(curWire-lastStatsWire) / now.Sub(lastStatsLog).Seconds() / 1024.0
				connType := "none"
				if len(seeders) > 0 {
					connType = te.svc.mesh.PeerConnType(seeders[0])
				}
				log.Printf("[Community/Transfer] share=%s conn=%s speed=%.1f KB/s done=%d/%d inFlight=%d pipe=%d retries=%d timeouts=%d",
					shareID, connType, kbps, completedPieces, manifest.PieceCount, len(inFlight), pipelinePerSeeder, retryCount, timeoutCount)
				lastStatsLog = now
				lastStatsWire = curWire
			}
		}
	}

	connType := "none"
	if len(seeders) > 0 {
		connType = te.svc.mesh.PeerConnType(seeders[0])
	}
	log.Printf("[Community/Transfer] share=%s complete conn=%s done=%d/%d wire=%d retries=%d timeouts=%d",
		shareID, connType, completedPieces, manifest.PieceCount, job.wireBytes.Load(), retryCount, timeoutCount)

	stopWorkers()

	if len(deferredSet) > 0 {
		remainingDeferred := make([]int, 0, len(deferredSet))
		for idx := range deferredSet {
			remainingDeferred = append(remainingDeferred, idx)
		}
		sort.Ints(remainingDeferred)
		flushCache := newFileHandleCache(fileHandleCacheCap, true)
		for _, idx := range remainingDeferred {
			buf, ok := job.getMemPiece(idx)
			if !ok {
				flushCache.closeAll()
				return fmt.Errorf("внутренний буфер куска %d потерян до записи на диск", idx)
			}
			if err := writeLogicalPieceWithCacheSelected(localDir, manifest, offsets, flushCache, idx, buf, selectedSet); err != nil {
				flushCache.closeAll()
				return err
			}
			job.deleteMemPiece(idx)
			state.Completed[idx] = 1
		}
		flushCache.closeAll()
	}

	if isPartial {
		if err := VerifySelectedFilesMatchManifest(localDir, manifest, selectedSet); err != nil {
			return err
		}
		completed = true
		_ = os.Remove(statePath)
		if te.svc.emit != nil {
			te.svc.emit("community:shares:updated", roomID)
		}
		return nil
	}

	if err := VerifyFolderMatchesManifest(localDir, manifest); err != nil {
		return err
	}
	if err := te.svc.verifiedDownload(manifest); err != nil {
		return err
	}
	// Complete! Mark completed so defer does not recreate state file, then remove it.
	completed = true
	_ = os.Remove(statePath)
	autoSeed := te.svc.cfg.GetSettings().Community.AutoSeedDownloads
	// A new version may have appeared while this download was in flight.
	current, err := te.svc.db.AttachVerifiedShare(shareID, manifestHash, localDir, autoSeed)
	if err != nil {
		return err
	}
	if !current {
		return nil
	}
	if autoSeed {
		te.RegisterLocalSeeder(manifest, localDir)
		for _, pid := range te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
			te.SendHaveNotification(pid, manifestHash, manifest.PieceCount)
		}
	}
	sendPeerProgress(true)
	if te.svc.emit != nil {
		te.svc.emit("community:shares:updated", roomID)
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
// atomic rename, Windows Mark-of-the-Web tagging, and room-only re-seeding.
func (te *TransferEngine) DownloadChatFile(
	ctx context.Context,
	fileID string,
	destFilePath string,
	limiter *downloader.RateLimiter,
	onProgress func(downloader.P2PProgressUpdate),
) error {
	rec, err := te.svc.EnsureChatFileRecord(fileID)
	if err != nil || rec == nil {
		return errors.New("файл чата не найден")
	}
	if len(rec.FileKey) != 32 {
		return errors.New("отсутствует ключ шифрования файла")
	}
	_, _, risk, riskReason := ClassifyChatFilename(rec.FileName)
	if risk == FileRiskBlocked {
		return errors.New(riskReason)
	}

	if err := os.MkdirAll(filepath.Dir(destFilePath), 0755); err != nil {
		return fmt.Errorf("не удалось создать папку назначения: %w", err)
	}

	var roomRendezvous string
	if rec.Scope == "room" {
		roomRec, err := te.svc.db.GetCommunityRoom(rec.RoomID)
		if err != nil || roomRec == nil {
			return errors.New("комната не найдена")
		}
		roomRendezvous = roomRec.RendezvousID
	}

	if onProgress != nil {
		onProgress(downloader.P2PProgressUpdate{
			TotalBytes:  rec.TotalBytes,
			CurrentFile: rec.FileName,
			TotalFiles:  1,
			StatusNote:  "Получение метаданных файла…",
		})
	}

	manifest, err := te.svc.FetchChatFileManifest(ctx, rec)
	if err != nil {
		return err
	}
	manifestHash := rec.ManifestHash
	partPath := destFilePath + ".ducke.part"
	statePath := partPath + ".state"

	var state p2pDownloadState
	if raw, err := os.ReadFile(statePath); err == nil {
		if json.Unmarshal(raw, &state) != nil || state.ManifestHash != manifestHash || state.PieceCount != manifest.PieceCount {
			state = p2pDownloadState{}
		}
	}
	if len(state.Completed) != manifest.PieceCount {
		state = p2pDownloadState{
			ManifestHash: manifestHash,
			TotalBytes:   manifest.TotalBytes,
			PieceCount:   manifest.PieceCount,
			Completed:    make([]byte, manifest.PieceCount),
		}
	}

	saveState := func() {
		if b, err := json.Marshal(&state); err == nil {
			_ = os.WriteFile(statePath, b, 0600)
		}
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return fmt.Errorf("не удалось создать временный файл: %w", err)
	}
	defer f.Close()

	var downloadedBytes int64
	remaining := make([]int, 0, manifest.PieceCount)
	for i := 0; i < manifest.PieceCount; i++ {
		start := int64(i) * manifest.PieceSize
		end := start + manifest.PieceSize
		if end > manifest.TotalBytes {
			end = manifest.TotalBytes
		}
		if state.Completed[i] == 1 {
			downloadedBytes += end - start
		} else {
			remaining = append(remaining, i)
		}
	}

	chatPieceChCap := budgetedCount(32<<20, manifest.PieceSize, 4, 16)
	chatMaxAsm := budgetedCount(64<<20, manifest.PieceSize, 8, 32)
	job := &activeSwarmJob{
		manifestHash:  manifestHash,
		manifest:      &SharedFolderManifest{PieceSize: manifest.PieceSize, PieceCount: manifest.PieceCount, TotalBytes: manifest.TotalBytes},
		roomKey:       rec.FileKey,
		pieceCh:       make(chan pieceDelivery, chatPieceChCap),
		activeReqs:    make(map[uint32]uint32),
		pieceAsm:      make(map[pieceAsmKey]*pieceAssembler),
		maxAsmEntries: chatMaxAsm,
		peerLastRecv:  make(map[string]time.Time),
	}
	completed := false
	te.mu.Lock()
	te.activeJobs[manifestHash] = job
	te.mu.Unlock()
	defer func() {
		te.mu.Lock()
		delete(te.activeJobs, manifestHash)
		te.mu.Unlock()
		if !completed {
			saveState()
		}
	}()

	querySeeders := func() ([]string, bool) {
		var relayedSeen bool
		q := encodeSwarmFrame(swarmMsgHaveQuery, manifestHash, nil)
		if rec.Scope == "dm" {
			if !te.svc.mesh.IsPeerConnected(rec.SenderPeerID) {
				_ = te.svc.mesh.EnsureDirectConnection(rec.SenderPeerID, "", signalproto.PurposeDM)
				return nil, false
			}
			if te.svc.mesh.IsRelayed(rec.SenderPeerID) {
				return nil, true
			}
			_ = te.svc.mesh.SendSwarm(rec.SenderPeerID, q)
			return []string{rec.SenderPeerID}, false
		}
		peers := te.svc.mesh.ConnectedRoomPeers(roomRendezvous)
		for _, pid := range peers {
			if te.svc.mesh.IsRelayed(pid) {
				relayedSeen = true
				continue
			}
			_ = te.svc.mesh.SendSwarm(pid, q)
		}
		all := te.OnlineSeedersFor(manifestHash)
		usable := make([]string, 0, len(all))
		for _, pid := range all {
			if pid == te.svc.id.PeerID {
				continue
			}
			if te.svc.mesh.IsRelayed(pid) {
				relayedSeen = true
				continue
			}
			usable = append(usable, pid)
		}
		return usable, relayedSeen
	}

	seeders, relayedOnly := querySeeders()
	if len(seeders) == 0 {
		time.Sleep(350 * time.Millisecond)
		seeders, relayedOnly = querySeeders()
	}

	type inFlightEntry struct {
		peerID string
		reqID  uint32
		sentAt time.Time
	}
	inFlight := make(map[int]inFlightEntry)
	nextQueue := append([]int(nil), remaining...)
	seederRR := 0
	lastQuery := time.Now()
	lastStateSave := time.Now()
	var lastEmit time.Time

	clearAsm := func(pieceIdx int, reqID uint32) {
		idxU32 := uint32(pieceIdx)
		job.asmMu.Lock()
		if job.activeReqs[idxU32] == reqID {
			delete(job.activeReqs, idxU32)
		}
		for k := range job.pieceAsm {
			if k.pieceIdx == idxU32 && k.reqID == reqID {
				delete(job.pieceAsm, k)
			}
		}
		job.asmMu.Unlock()
	}

	emitProgress := func(force bool, note string) {
		if onProgress == nil {
			return
		}
		if !force && time.Since(lastEmit) < 180*time.Millisecond {
			return
		}
		lastEmit = time.Now()
		onProgress(downloader.P2PProgressUpdate{
			DownloadedBytes: downloadedBytes,
			WireBytes:       job.wireBytes.Load(),
			TotalBytes:      manifest.TotalBytes,
			CurrentFile:     manifest.FileName,
			FileIndex:       1,
			TotalFiles:      1,
			Seeds:           len(seeders),
			Peers:           len(seeders),
			StatusNote:      note,
		})
	}

	dispatch := func() {
		if len(seeders) == 0 || len(nextQueue) == 0 {
			return
		}
		maxInFlight := len(seeders) * budgetedCount(16<<20, manifest.PieceSize, 2, 8)
		if maxInFlight > 16 {
			maxInFlight = 16
		}
		for len(inFlight) < maxInFlight && len(nextQueue) > 0 {
			idx := nextQueue[0]
			nextQueue = nextQueue[1:]
			if state.Completed[idx] == 1 {
				continue
			}
			pid := seeders[seederRR%len(seeders)]
			seederRR++
			thisReq := te.nextReqID()
			job.asmMu.Lock()
			job.activeReqs[uint32(idx)] = thisReq
			job.asmMu.Unlock()
			var reqBuf [8]byte
			binary.BigEndian.PutUint32(reqBuf[0:4], uint32(idx))
			binary.BigEndian.PutUint32(reqBuf[4:8], thisReq)
			if err := te.svc.mesh.SendSwarm(pid, encodeSwarmFrame(swarmMsgReqPiece, manifestHash, reqBuf[:])); err == nil {
				inFlight[idx] = inFlightEntry{peerID: pid, reqID: thisReq, sentAt: time.Now()}
			} else {
				clearAsm(idx, thisReq)
				nextQueue = append(nextQueue, idx)
				break
			}
		}
	}

	dispatch()
	if len(seeders) == 0 {
		if relayedOnly {
			emitProgress(true, "Требуется прямое P2P-соединение (TURN отключён для файлов)")
		} else {
			emitProgress(true, "Ожидание отправителя онлайн…")
		}
	} else {
		emitProgress(true, "")
	}

	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()

	for downloadedBytes < manifest.TotalBytes || len(nextQueue) > 0 || len(inFlight) > 0 {
		if len(remaining) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case del := <-job.pieceCh:
			idx := int(del.pieceIdx)
			ent, ok := inFlight[idx]
			if !ok || ent.reqID != del.reqID {
				continue
			}
			delete(inFlight, idx)
			clearAsm(idx, del.reqID)

			if del.errText != "" || idx < 0 || idx >= manifest.PieceCount {
				if del.errText == "direct_p2p_required" {
					emitProgress(true, "Требуется прямое P2P-соединение")
				}
				nextQueue = append(nextQueue, idx)
				continue
			}
			var sealed []byte
			if len(del.parts) == 1 {
				sealed = del.parts[0]
			} else {
				sealed = make([]byte, 0, del.totalSize)
				for _, p := range del.parts {
					sealed = append(sealed, p...)
				}
			}
			del.parts = nil
			plain, derr := crypto.DecryptFileChunkInPlace(rec.FileKey, manifestHash, del.pieceIdx, sealed)
			sealed = nil
			if derr != nil {
				nextQueue = append(nextQueue, idx)
				continue
			}
			sum := blake3.Sum256(plain)
			if hex.EncodeToString(sum[:]) != manifest.PieceHashes[idx] {
				nextQueue = append(nextQueue, idx)
				continue
			}
			if limiter != nil {
				if err := limiter.Wait(ctx, int64(len(plain))); err != nil {
					return err
				}
			}
			offset := int64(idx) * manifest.PieceSize
			if _, err := f.WriteAt(plain, offset); err != nil {
				return fmt.Errorf("ошибка записи файла: %w", err)
			}
			state.Completed[idx] = 1
			downloadedBytes += int64(len(plain))
			if time.Since(lastStateSave) >= 2*time.Second {
				saveState()
				lastStateSave = time.Now()
			}
			dispatch()
			emitProgress(false, "")
		case <-tick.C:
			now := time.Now()
			for idx, ent := range inFlight {
				if now.Sub(ent.sentAt) > 15*time.Second {
					delete(inFlight, idx)
					clearAsm(idx, ent.reqID)
					nextQueue = append(nextQueue, idx)
				}
			}
			if len(seeders) == 0 {
				if now.Sub(lastQuery) >= 2*time.Second {
					seeders, relayedOnly = querySeeders()
					lastQuery = now
				} else if rec.Scope == "dm" {
					if te.svc.mesh.IsPeerConnected(rec.SenderPeerID) {
						if te.svc.mesh.IsRelayed(rec.SenderPeerID) {
							relayedOnly = true
						} else {
							seeders = []string{rec.SenderPeerID}
							relayedOnly = false
						}
					}
				} else {
					all := te.OnlineSeedersFor(manifestHash)
					usable := make([]string, 0, len(all))
					relayedSeen := false
					for _, pid := range all {
						if pid == te.svc.id.PeerID {
							continue
						}
						if te.svc.mesh.IsRelayed(pid) {
							relayedSeen = true
							continue
						}
						usable = append(usable, pid)
					}
					if len(usable) > 0 {
						seeders = usable
						relayedOnly = false
					} else if relayedSeen {
						relayedOnly = true
					}
				}
				if len(seeders) == 0 && relayedOnly {
					emitProgress(false, "Требуется прямое P2P-соединение (TURN отключён для файлов)")
				}
			}
			dispatch()
		}
		allDone := true
		for i := range state.Completed {
			if state.Completed[i] != 1 {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
	}

	if err := f.Sync(); err != nil {
		return err
	}
	_ = f.Close()

	// Post-download security gate: verify file magic bytes against declared filename before exposing it.
	hf, err := os.Open(partPath)
	if err != nil {
		return err
	}
	hdr := make([]byte, fileInspectHeaderBytes)
	hn, _ := io.ReadFull(hf, hdr)
	_ = hf.Close()
	if mRisk, mReason := InspectMagicBytes(rec.FileName, hdr[:hn]); mRisk == FileRiskBlocked {
		_ = os.Remove(partPath)
		_ = os.Remove(statePath)
		return fmt.Errorf("загрузка заблокирована: %s", mReason)
	}

	// Replace destination cleanly on Windows if user confirmed overwrite in SaveFileDialog.
	if _, statErr := os.Stat(destFilePath); statErr == nil {
		_ = os.Remove(destFilePath)
	}
	if err := os.Rename(partPath, destFilePath); err != nil {
		return fmt.Errorf("не удалось сохранить файл: %w", err)
	}
	_ = os.Remove(statePath)
	_ = WriteMarkOfTheWeb(destFilePath)
	completed = true

	shouldSeed := rec.Scope == "room" && te.svc.cfg.GetSettings().Community.AutoSeedDownloads
	_ = te.svc.db.UpdateChatFileLocalState(fileID, destFilePath, shouldSeed)
	if shouldSeed {
		rec.LocalPath = destFilePath
		rec.IsSeeding = true
		te.RegisterChatFileSeeder(*rec, manifest)
		for _, pid := range te.svc.mesh.ConnectedRoomPeers(roomRendezvous) {
			te.SendHaveNotification(pid, manifestHash, manifest.PieceCount)
		}
	}
	if te.svc.emit != nil {
		te.svc.emit("community:chatfile:updated", fileID)
	}
	emitProgress(true, "")
	return nil
}

// VerifyFolderMatchesManifest helper for tests/verification.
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
