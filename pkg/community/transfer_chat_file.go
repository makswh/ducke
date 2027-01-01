package community

import (
	"gamevault/pkg/appevents"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
	"github.com/zeebo/blake3"
)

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
		te.svc.emit(appevents.CommunityChatFileUpdated, fileID)
	}
	emitProgress(true, "")
	return nil
}
