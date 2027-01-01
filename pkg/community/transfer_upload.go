package community

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"gamevault/pkg/appevents"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"gamevault/pkg/community/crypto"
)

type uploadTracker struct {
	roomID              string
	shareID             string
	manifestHash        string
	title               string
	peerID              string
	totalBytes          int64
	totalPieces         int
	completedBytes      int64
	inFlightBytes       map[uint32]int64
	seenPieces          map[uint32]struct{}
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
		te.svc.emit(appevents.CommunityUploadsUpdated, roomID)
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
		te.svc.emit(appevents.CommunityUploadsUpdated, roomID)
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
		te.svc.emit(appevents.CommunityUploadsUpdated, roomID)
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
