package community

import (
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"gamevault/pkg/appevents"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

type cachedRoomAuth struct {
	roomKey      []byte
	rendezvousID string
	banned       map[string]bool
	expiresAt    time.Time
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
					te.svc.shareHealthState().SetDrivePaused(rec.ShareID, true)
				case shareHealthMissing:
					if rec.OwnerPeerID != te.svc.id.PeerID {
						_ = te.svc.db.ClearShareLocalPath(rec.ShareID)
					} else {
						// Defer owner tombstone until health loop runs after peers connect.
						te.svc.shareHealthState().SetMissingStrike(rec.ShareID, 1)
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
			te.svc.emit(appevents.CommunityUploadsUpdated, rid)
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
			te.svc.emit(appevents.CommunityUploadsUpdated, rid)
		}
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
