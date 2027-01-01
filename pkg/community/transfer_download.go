package community

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gamevault/pkg/appevents"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/downloader"
	"github.com/zeebo/blake3"
)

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
			te.svc.emit(appevents.CommunitySharesUpdated, roomID)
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
		te.svc.emit(appevents.CommunitySharesUpdated, roomID)
	}
	return nil
}
