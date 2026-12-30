package community

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"runtime/debug"
	"time"

	"gamevault/pkg/community/crypto"
	"github.com/zeebo/blake3"
)

// EnsureStreamJob returns an existing active swarm job for manifestHash (either disk-backed
// DownloadShare or RAM-only stream), or starts a new pure RAM-only LRU streaming job with zero
// disk writes and no background downloading of unrequested pieces.
func (te *TransferEngine) EnsureStreamJob(roomID, shareID string, manifest *SharedFolderManifest) (*activeSwarmJob, error) {
	if te == nil || manifest == nil || manifest.ManifestHash == "" {
		return nil, errors.New("некорректный манифест для стриминга")
	}
	te.mu.Lock()
	if existing := te.activeJobs[manifest.ManifestHash]; existing != nil {
		te.mu.Unlock()
		return existing, nil
	}
	roomRec, err := te.svc.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		te.mu.Unlock()
		return nil, errors.New("комната не найдена")
	}

	parentCtx := te.svc.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	jobCtx, cancel := context.WithCancel(parentCtx)
	pieceChCap := budgetedCount(24<<20, manifest.PieceSize, 4, 16)
	maxAsmEntries := budgetedCount(48<<20, manifest.PieceSize, 8, 24)
	job := &activeSwarmJob{
		room:          roomID,
		share:         shareID,
		manifestHash:  manifest.ManifestHash,
		roomKey:       roomRec.RoomKey,
		manifest:      manifest,
		offsets:       computeFileOffsets(manifest.Files),
		pieceCh:       make(chan pieceDelivery, pieceChCap),
		priorityCh:    make(chan []int, 16),
		activeReqs:    make(map[uint32]uint32),
		pieceAsm:      make(map[pieceAsmKey]*pieceAssembler),
		maxAsmEntries: maxAsmEntries,
		peerLastRecv:  make(map[string]time.Time),
		completedBits: make([]byte, manifest.PieceCount),
		pieceWaiters:  make(map[int][]chan struct{}),
		streamOnly:    true,
		cancelFunc:    cancel,
		cacheCapBytes: streamOnlyCacheBytes(),
	}
	te.activeJobs[manifest.ManifestHash] = job
	te.mu.Unlock()

	go te.runStreamOnlyJob(jobCtx, job, roomRec.RendezvousID, roomRec.RoomKey)
	return job, nil
}

// StopStreamJob cancels a pure RAM-only streaming job. It never stops a disk-backed DownloadShare job.
func (te *TransferEngine) StopStreamJob(manifestHash string) {
	if te == nil || manifestHash == "" {
		return
	}
	var cancel context.CancelFunc
	te.mu.Lock()
	if job := te.activeJobs[manifestHash]; job != nil && job.streamOnly {
		delete(te.activeJobs, manifestHash)
		cancel = job.cancelFunc
	}
	te.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (te *TransferEngine) runStreamOnlyJob(ctx context.Context, job *activeSwarmJob, roomRendezvous string, roomKey []byte) {
	manifest := job.manifest
	manifestHash := job.manifestHash
	roomID := job.room
	shareID := job.share

	type inFlightEntry struct {
		peerID string
		reqID  uint32
		sentAt time.Time
	}
	inFlight := make(map[int]inFlightEntry)
	retryAt := make(map[int]time.Time)
	var nextQueue []int
	var relayedOnlySince time.Time

	defer func() {
		for idx, ent := range inFlight {
			_ = te.svc.mesh.SendSwarm(ent.peerID, encodeSwarmFrame(swarmMsgCancelPiece, manifestHash, encodeCancelPiecePayload(idx, ent.reqID)))
		}
		te.mu.Lock()
		if te.activeJobs[manifestHash] == job {
			delete(te.activeJobs, manifestHash)
		}
		te.mu.Unlock()
		job.clearMemPieces()
		job.finishWaiters(false)
		debug.FreeOSMemory()
	}()

	usableSeeders := func() []string {
		all := te.OnlineSeedersFor(manifestHash)
		usable := make([]string, 0, len(all))
		for _, pid := range all {
			if pid == te.svc.id.PeerID {
				continue
			}
			if !te.svc.mesh.IsPeerInRendezvous(pid, roomRendezvous) {
				continue
			}
			if te.svc.mesh.IsRelayed(pid) {
				continue
			}
			usable = append(usable, pid)
		}
		return usable
	}

	querySeeders := func() []string {
		peers := te.svc.mesh.ConnectedRoomPeers(roomRendezvous)
		q := encodeSwarmFrame(swarmMsgHaveQuery, manifestHash, nil)
		for _, pid := range peers {
			_ = te.svc.mesh.SendSwarm(pid, q)
		}
		return usableSeeders()
	}

	clearAsm := func(pieceIdx int, reqID uint32) {
		idxU32 := uint32(pieceIdx)
		job.asmMu.Lock()
		if job.activeReqs[idxU32] == reqID {
			delete(job.activeReqs, idxU32)
		}
		for k := range job.pieceAsm {
			if k.pieceIdx == idxU32 && (reqID == 0 || k.reqID == reqID) {
				delete(job.pieceAsm, k)
			}
		}
		job.asmMu.Unlock()
	}

	seeders := querySeeders()
	if len(seeders) == 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
		seeders = querySeeders()
	}

	maxPipeline := budgetedCount(16<<20, manifest.PieceSize, 2, 6)
	seederRR := 0
	lastQuery := time.Now()

	dispatch := func() {
		if len(seeders) == 0 || len(nextQueue) == 0 {
			return
		}
		maxTotal := len(seeders) * maxPipeline
		for len(inFlight) < maxTotal && len(nextQueue) > 0 {
			idx := nextQueue[0]
			nextQueue = nextQueue[1:]
			if idx < 0 || idx >= manifest.PieceCount || job.isPieceReady(idx) {
				continue
			}
			if _, already := inFlight[idx]; already {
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
			if err := te.svc.mesh.SendSwarm(pid, encodeSwarmFrame(swarmMsgReqPiece, manifestHash, append(reqBuf[:], []byte(qJSON(pieceRequestScope{roomID, shareID}))...))); err == nil {
				inFlight[idx] = inFlightEntry{peerID: pid, reqID: thisReq, sentAt: time.Now()}
			} else {
				clearAsm(idx, thisReq)
				nextQueue = append(nextQueue, idx)
				break
			}
		}
	}

	dropSeeder := func(peerID string) {
		if peerID == "" {
			return
		}
		kept := seeders[:0]
		for _, pid := range seeders {
			if pid != peerID {
				kept = append(kept, pid)
			}
		}
		seeders = kept
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case prio := <-job.priorityCh:
			waiters := job.activeWaiterPieces()
			prioSet := make(map[int]struct{}, len(prio)+len(waiters))
			desired := make([]int, 0, len(prio)+len(waiters))
			addDesired := func(idx int) {
				if idx < 0 || idx >= manifest.PieceCount {
					return
				}
				if _, dup := prioSet[idx]; dup {
					return
				}
				prioSet[idx] = struct{}{}
				desired = append(desired, idx)
			}
			for _, idx := range prio {
				addDesired(idx)
			}
			for _, idx := range waiters {
				addDesired(idx)
			}
			// Cancel in-flight pieces outside the new seek + active waiter window so seeders switch immediately.
			for idx, ent := range inFlight {
				if _, keep := prioSet[idx]; keep {
					continue
				}
				_ = te.svc.mesh.SendSwarm(ent.peerID, encodeSwarmFrame(swarmMsgCancelPiece, manifestHash, encodeCancelPiecePayload(idx, ent.reqID)))
				delete(inFlight, idx)
				clearAsm(idx, ent.reqID)
			}
			nextQueue = nextQueue[:0]
			for _, idx := range desired {
				if job.isPieceReady(idx) {
					continue
				}
				if _, active := inFlight[idx]; active {
					continue
				}
				if until, cooling := retryAt[idx]; cooling && time.Now().Before(until) {
					continue
				}
				delete(retryAt, idx)
				nextQueue = append(nextQueue, idx)
			}
			if len(seeders) == 0 {
				seeders = usableSeeders()
			}
			dispatch()
		case del := <-job.pieceCh:
			idx := int(del.pieceIdx)
			ent, ok := inFlight[idx]
			if !ok || (del.reqID != 0 && ent.reqID != del.reqID) {
				continue
			}
			delete(inFlight, idx)
			clearAsm(idx, ent.reqID)

			if del.errText != "" || idx < 0 || idx >= manifest.PieceCount || idx >= len(manifest.PieceHashes) {
				if del.errText == "direct_p2p_required" {
					dropSeeder(del.fromPeerID)
				}
				if !job.isPieceReady(idx) {
					retryAt[idx] = time.Now().Add(500 * time.Millisecond)
				}
				dispatch()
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
			plain, derr := crypto.DecryptFileChunkInPlace(roomKey, manifestHash, del.pieceIdx, sealed)
			sealed = nil
			if derr != nil {
				if !job.isPieceReady(idx) {
					retryAt[idx] = time.Now().Add(500 * time.Millisecond)
				}
				dispatch()
				continue
			}
			sum := blake3.Sum256(plain)
			if hex.EncodeToString(sum[:]) != manifest.PieceHashes[idx] {
				if !job.isPieceReady(idx) {
					retryAt[idx] = time.Now().Add(500 * time.Millisecond)
				}
				dispatch()
				continue
			}
			delete(retryAt, idx)
			job.storeMemPiece(idx, plain)
			job.markPieceReady(idx)
			dispatch()
		case <-ticker.C:
			now := time.Now()
			if len(seeders) == 0 {
				if now.Sub(lastQuery) >= 2*time.Second {
					seeders = querySeeders()
					lastQuery = now
				} else {
					seeders = usableSeeders()
				}
			} else if now.Sub(lastQuery) >= 5*time.Second {
				seeders = querySeeders()
				lastQuery = now
			}
			if len(seeders) == 0 {
				all := te.OnlineSeedersFor(manifestHash)
				hasRemote := false
				for _, pid := range all {
					if pid != te.svc.id.PeerID {
						hasRemote = true
						break
					}
				}
				if hasRemote {
					if relayedOnlySince.IsZero() {
						relayedOnlySince = now
					} else if now.Sub(relayedOnlySince) > 10*time.Second {
						job.setError(errors.New("прямое P2P-соединение с сидером недоступно (подключение через TURN-релей; передача видео через сервер запрещена)"))
						return
					}
				} else {
					relayedOnlySince = time.Time{}
				}
			} else {
				relayedOnlySince = time.Time{}
			}
			// Flush due retry cooldowns back into nextQueue.
			for idx, until := range retryAt {
				if !now.Before(until) {
					delete(retryAt, idx)
					if !job.isPieceReady(idx) {
						nextQueue = append([]int{idx}, nextQueue...)
					}
				}
			}
			// Guarantee no active waiter piece is ever stranded outside inFlight/nextQueue/retryAt.
			if waiters := job.activeWaiterPieces(); len(waiters) > 0 {
				inQueue := make(map[int]struct{}, len(nextQueue))
				for _, qIdx := range nextQueue {
					inQueue[qIdx] = struct{}{}
				}
				var missing []int
				for _, wIdx := range waiters {
					if job.isPieceReady(wIdx) {
						continue
					}
					if _, active := inFlight[wIdx]; active {
						continue
					}
					if _, queued := inQueue[wIdx]; queued {
						continue
					}
					if _, cooling := retryAt[wIdx]; cooling {
						continue
					}
					missing = append(missing, wIdx)
				}
				if len(missing) > 0 {
					nextQueue = append(missing, nextQueue...)
				}
			}
			job.asmMu.Lock()
			peerLastRecv := make(map[string]time.Time, len(job.peerLastRecv))
			for pid, ts := range job.peerLastRecv {
				peerLastRecv[pid] = ts
			}
			job.asmMu.Unlock()
			for idx, ent := range inFlight {
				connected := te.svc.mesh.IsPeerConnected(ent.peerID)
				lastRecv := peerLastRecv[ent.peerID]
				idle := now.Sub(ent.sentAt)
				if !lastRecv.IsZero() && lastRecv.After(ent.sentAt) {
					idle = now.Sub(lastRecv)
				}
				if !connected || idle > 12*time.Second {
					delete(inFlight, idx)
					clearAsm(idx, ent.reqID)
					if !job.isPieceReady(idx) {
						nextQueue = append([]int{idx}, nextQueue...)
					}
				}
			}
			dispatch()
		}
	}
}
