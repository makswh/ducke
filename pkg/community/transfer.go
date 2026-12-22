package community

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/zeebo/blake3"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
)

// Binary swarm message types on the "swarm" DataChannel.
// Frame header: [1 byte type][64 bytes ascii manifestHash][payload...]
const (
	swarmMsgHaveQuery byte = 1
	swarmMsgBitfield  byte = 2
	swarmMsgReqPiece  byte = 3
	swarmMsgPieceData byte = 4
	swarmMsgPieceErr  byte = 5

	swarmHeaderLen = 1 + 64
	swarmSubChunk  = 32768 // 32 KiB slices so frames stay well below Pion SCTP's 64 KiB max message size
	stateFileName  = ".ducke.p2p.state"
)

type localSeedEntry struct {
	manifest *SharedFolderManifest
	localDir string
	roomID   string
}

type p2pDownloadState struct {
	ManifestHash string `json:"manifestHash"`
	TotalBytes   int64  `json:"totalBytes"`
	PieceCount   int    `json:"pieceCount"`
	Completed    []byte `json:"completed"` // 1 byte per piece (0 or 1)
}

type pieceDelivery struct {
	pieceIdx uint32
	data     []byte
	errText  string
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
}

type activeSwarmJob struct {
	manifestHash string
	roomKey      []byte
	pieceCh      chan pieceDelivery
	asmMu        sync.Mutex
	pieceAsm     map[pieceAsmKey]*pieceAssembler
}

type uploadTracker struct {
	roomID        string
	shareID       string
	manifestHash  string
	title         string
	peerID        string
	totalBytes    int64
	totalPieces   int
	uploadedBytes int64
	seenPieces    map[uint32]struct{}
	windowStart   time.Time
	windowBytes   int64
	speedBps      int64
	lastActive    time.Time
}

// TransferEngine implements downloader.P2PTransferEngine and serves seeded chunks.
type TransferEngine struct {
	svc *CommunityService

	mu            sync.RWMutex
	localSeeders  map[string]*localSeedEntry // manifestHash -> local folder
	remoteSeeders map[string]map[string]time.Time // manifestHash -> peerId -> lastSeen
	activeJobs    map[string]*activeSwarmJob

	waitersMu       sync.Mutex
	manifestWaiters map[string]chan *SharedFolderManifest

	uploadMu       sync.Mutex
	uploads        map[string]*uploadTracker
	lastUploadEmit time.Time

	uploadLimiter *downloader.RateLimiter
}

// NewTransferEngine constructs the P2P swarm & seeding engine.
func NewTransferEngine(svc *CommunityService) *TransferEngine {
	maxUp := svc.cfg.GetSettings().Community.MaxUploadKBps
	te := &TransferEngine{
		svc:             svc,
		localSeeders:    make(map[string]*localSeedEntry),
		remoteSeeders:   make(map[string]map[string]time.Time),
		activeJobs:      make(map[string]*activeSwarmJob),
		manifestWaiters: make(map[string]chan *SharedFolderManifest),
		uploads:         make(map[string]*uploadTracker),
		uploadLimiter:   downloader.NewRateLimiter(maxUp),
	}
	te.loadExistingSeeders()
	return te
}

func (te *TransferEngine) UpdateUploadLimit(kbps int) {
	te.mu.Lock()
	defer te.mu.Unlock()
	if te.uploadLimiter != nil {
		te.uploadLimiter.SetLimit(kbps)
	} else if kbps > 0 {
		te.uploadLimiter = downloader.NewRateLimiter(kbps)
	}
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
	te.mu.Lock()
	te.localSeeders[m.ManifestHash] = &localSeedEntry{
		manifest: m,
		localDir: localDir,
		roomID:   m.RoomID,
	}
	te.mu.Unlock()
}

// UnregisterLocalSeeder stops serving chunks for manifestHash.
func (te *TransferEngine) UnregisterLocalSeeder(manifestHash string) {
	te.mu.Lock()
	delete(te.localSeeders, manifestHash)
	te.mu.Unlock()

	var rooms []string
	te.uploadMu.Lock()
	for _, u := range te.uploads {
		if u.manifestHash == manifestHash && !u.lastActive.IsZero() {
			u.speedBps = 0
			u.lastActive = time.Time{}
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
	key := entry.manifest.ManifestHash + ":" + toPeerID
	te.uploadMu.Lock()
	u := te.uploads[key]
	isNew := false
	if u == nil {
		isNew = true
		u = &uploadTracker{
			roomID:       entry.roomID,
			shareID:      entry.manifest.ShareID,
			manifestHash: entry.manifest.ManifestHash,
			title:        entry.manifest.Title,
			peerID:       toPeerID,
			totalBytes:   entry.manifest.TotalBytes,
			totalPieces:  entry.manifest.PieceCount,
			seenPieces:   make(map[uint32]struct{}),
			windowStart:  now,
		}
		te.uploads[key] = u
	}
	u.uploadedBytes += chunkBytes
	u.windowBytes += chunkBytes
	elapsed := now.Sub(u.windowStart).Seconds()
	if elapsed >= 0.4 {
		u.speedBps = int64(float64(u.windowBytes) / elapsed)
		u.windowStart = now
		u.windowBytes = 0
	} else {
		if elapsed < 0.1 {
			elapsed = 0.1
		}
		u.speedBps = int64(float64(u.windowBytes) / elapsed)
	}
	allDone := false
	if pieceComplete {
		u.seenPieces[pieceIdx] = struct{}{}
		if u.totalPieces > 0 && len(u.seenPieces) >= u.totalPieces {
			allDone = true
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
		speed := u.speedBps
		if !active {
			speed = 0
		}
		lastTs := int64(0)
		if !u.lastActive.IsZero() {
			lastTs = u.lastActive.Unix()
		}
		out = append(out, UploadSessionDTO{
			SessionKey:    k,
			RoomID:        u.roomID,
			ShareID:       u.shareID,
			ManifestHash:  u.manifestHash,
			Title:         u.title,
			PeerID:        u.peerID,
			UploadedBytes: u.uploadedBytes,
			TotalBytes:    u.totalBytes,
			SpeedBps:      speed,
			PiecesServed:  len(u.seenPieces),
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

func (te *TransferEngine) RegisterManifestWaiter(shareID string) chan *SharedFolderManifest {
	ch := make(chan *SharedFolderManifest, 1)
	te.waitersMu.Lock()
	te.manifestWaiters[shareID] = ch
	te.waitersMu.Unlock()
	return ch
}

func (te *TransferEngine) RemoveManifestWaiter(shareID string) {
	te.waitersMu.Lock()
	delete(te.manifestWaiters, shareID)
	te.waitersMu.Unlock()
}

func (te *TransferEngine) DeliverManifestResponse(shareID string, m *SharedFolderManifest) {
	te.waitersMu.Lock()
	ch := te.manifestWaiters[shareID]
	te.waitersMu.Unlock()
	if ch != nil {
		select {
		case ch <- m:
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
		go te.servePiece(fromPeerID, manifestHash, pieceIdx, reqID)
	case swarmMsgPieceData:
		if len(payload) < 12 {
			return
		}
		pieceIdx := binary.BigEndian.Uint32(payload[0:4])
		reqID := binary.BigEndian.Uint32(payload[4:8])
		subIdx := int(binary.BigEndian.Uint16(payload[8:10]))
		subTotal := int(binary.BigEndian.Uint16(payload[10:12]))
		if subTotal <= 0 || subTotal > 256 || subIdx < 0 || subIdx >= subTotal {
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

		key := pieceAsmKey{pieceIdx: pieceIdx, reqID: reqID}
		var assembled []byte
		job.asmMu.Lock()
		asm := job.pieceAsm[key]
		if asm == nil || asm.total != subTotal {
			asm = &pieceAssembler{
				parts: make([][]byte, subTotal),
				total: subTotal,
			}
			job.pieceAsm[key] = asm
		}
		if asm.parts[subIdx] == nil {
			asm.parts[subIdx] = slice
			asm.received++
			asm.size += len(slice)
			if asm.received == asm.total {
				assembled = make([]byte, 0, asm.size)
				for _, p := range asm.parts {
					assembled = append(assembled, p...)
				}
				delete(job.pieceAsm, key)
			}
		}
		job.asmMu.Unlock()

		if assembled != nil {
			select {
			case job.pieceCh <- pieceDelivery{pieceIdx: pieceIdx, data: assembled}:
			default:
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
			select {
			case job.pieceCh <- pieceDelivery{pieceIdx: pieceIdx, errText: string(payload[4:])}:
			default:
			}
		}
	}
}

func (te *TransferEngine) servePiece(toPeerID, manifestHash string, pieceIdx, reqID uint32) {
	sendErr := func(msg string) {
		buf := make([]byte, 4+len(msg))
		binary.BigEndian.PutUint32(buf[:4], pieceIdx)
		copy(buf[4:], msg)
		_ = te.svc.mesh.SendSwarm(toPeerID, encodeSwarmFrame(swarmMsgPieceErr, manifestHash, buf))
	}

	// Hard-block all bulk file transfers over TURN relay connections (strictly direct P2P only).
	if te.svc.mesh.IsRelayed(toPeerID) {
		sendErr("direct_p2p_required")
		return
	}

	te.mu.RLock()
	entry := te.localSeeders[manifestHash]
	te.mu.RUnlock()
	if entry == nil {
		sendErr("not_seeding")
		return
	}
	roomRec, _ := te.svc.db.GetCommunityRoom(entry.roomID)
	if roomRec == nil {
		sendErr("room_missing")
		return
	}
	var rm crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &rm)
	if rm.IsBanned(toPeerID) {
		sendErr("banned")
		return
	}

	plain, err := readLogicalPiece(entry.localDir, entry.manifest, int(pieceIdx))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			go te.svc.VerifySingleShareNow(entry.manifest.ShareID)
		}
		sendErr("read_error")
		return
	}
	sealed, err := crypto.EncryptFileChunk(roomRec.RoomKey, manifestHash, pieceIdx, plain)
	if err != nil {
		sendErr("encrypt_error")
		return
	}

	subTotal := (len(sealed) + swarmSubChunk - 1) / swarmSubChunk
	if subTotal == 0 {
		subTotal = 1
	}
	for subIdx := 0; subIdx < subTotal; subIdx++ {
		start := subIdx * swarmSubChunk
		end := start + swarmSubChunk
		if end > len(sealed) {
			end = len(sealed)
		}
		// Wait briefly if DataChannel buffer is saturated (backpressure).
		for i := 0; i < 120 && te.svc.mesh.SwarmBufferedAmount(toPeerID) > 2*1024*1024; i++ {
			time.Sleep(25 * time.Millisecond)
		}
		chunk := sealed[start:end]
		te.mu.RLock()
		upLim := te.uploadLimiter
		te.mu.RUnlock()
		if upLim != nil {
			_ = upLim.Wait(context.Background(), int64(len(chunk)))
		}
		buf := make([]byte, 12+len(chunk))
		binary.BigEndian.PutUint32(buf[0:4], pieceIdx)
		binary.BigEndian.PutUint32(buf[4:8], reqID)
		binary.BigEndian.PutUint16(buf[8:10], uint16(subIdx))
		binary.BigEndian.PutUint16(buf[10:12], uint16(subTotal))
		copy(buf[12:], chunk)
		if err := te.svc.mesh.SendSwarm(toPeerID, encodeSwarmFrame(swarmMsgPieceData, manifestHash, buf)); err != nil {
			sendErr("send_error")
			return
		}
		te.recordUploadChunk(entry, toPeerID, pieceIdx, int64(len(chunk)), subIdx == subTotal-1)
	}
}

func readLogicalPiece(rootDir string, m *SharedFolderManifest, pieceIdx int) ([]byte, error) {
	if pieceIdx < 0 || pieceIdx >= m.PieceCount {
		return nil, errors.New("piece index out of range")
	}
	pieceStart := int64(pieceIdx) * m.PieceSize
	pieceEnd := pieceStart + m.PieceSize
	if pieceEnd > m.TotalBytes {
		pieceEnd = m.TotalBytes
	}
	want := int(pieceEnd - pieceStart)
	out := make([]byte, 0, want)

	var cursor int64
	for _, fe := range m.Files {
		fileEnd := cursor + fe.Size
		if fileEnd <= pieceStart {
			cursor = fileEnd
			continue
		}
		if cursor >= pieceEnd {
			break
		}
		readStart := pieceStart - cursor
		if readStart < 0 {
			readStart = 0
		}
		readEnd := pieceEnd - cursor
		if readEnd > fe.Size {
			readEnd = fe.Size
		}
		fullPath := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		f, err := os.Open(fullPath)
		if err != nil {
			return nil, err
		}
		if _, err := f.Seek(readStart, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
		buf := make([]byte, readEnd-readStart)
		_, err = io.ReadFull(f, buf)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, buf...)
		cursor = fileEnd
	}
	return out, nil
}

func writeLogicalPiece(rootDir string, m *SharedFolderManifest, pieceIdx int, data []byte) error {
	pieceStart := int64(pieceIdx) * m.PieceSize
	pieceEnd := pieceStart + int64(len(data))
	var cursor int64
	var dataOffset int

	for _, fe := range m.Files {
		fileEnd := cursor + fe.Size
		if fileEnd <= pieceStart {
			cursor = fileEnd
			continue
		}
		if cursor >= pieceEnd {
			break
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

		fullPath := filepath.Join(rootDir, filepath.FromSlash(fe.RelPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			return err
		}
		f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		if _, err := f.WriteAt(data[dataOffset:dataOffset+chunkLen], writeStart); err != nil {
			_ = f.Close()
			return err
		}
		_ = f.Close()
		dataOffset += chunkLen
		cursor = fileEnd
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
	roomRec, err := te.svc.db.GetCommunityRoom(roomID)
	if err != nil || roomRec == nil {
		return errors.New("комната не найдена")
	}
	if err := os.MkdirAll(localDir, 0755); err != nil {
		return fmt.Errorf("не удалось создать папку назначения: %w", err)
	}

	if onProgress != nil {
		onProgress(downloader.P2PProgressUpdate{StatusNote: "Получение манифеста файлов..."})
	}
	manifest, err := te.svc.FetchFullManifest(ctx, roomID, shareID)
	if err != nil {
		return err
	}
	if manifest.ManifestHash != manifestHash {
		return errors.New("хэш манифеста изменился")
	}

	// Free disk space check.
	if free, _, err := downloader.GetDiskSpace(localDir); err == nil && free > 0 && free < manifest.TotalBytes {
		return fmt.Errorf("недостаточно места на диске (требуется %s)", downloader.FormatBytes(manifest.TotalBytes))
	}

	// Pre-create empty zero-byte files so folder structure is complete.
	for _, fe := range manifest.Files {
		safe, err := SanitizeShareRelPath(fe.RelPath)
		if err != nil {
			return err
		}
		fp := filepath.Join(localDir, filepath.FromSlash(safe))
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
		ManifestHash: manifestHash,
		TotalBytes:   manifest.TotalBytes,
		PieceCount:   manifest.PieceCount,
		Completed:    make([]byte, manifest.PieceCount),
	}
	if b, err := os.ReadFile(statePath); err == nil {
		var saved p2pDownloadState
		if json.Unmarshal(b, &saved) == nil && saved.ManifestHash == manifestHash && len(saved.Completed) == manifest.PieceCount {
			state = saved
		}
	}
	saveState := func() {
		if b, err := json.Marshal(&state); err == nil {
			_ = os.WriteFile(statePath, b, 0644)
		}
	}

	var downloadedBytes int64
	remaining := make([]int, 0, manifest.PieceCount)
	for i := 0; i < manifest.PieceCount; i++ {
		if state.Completed[i] == 1 {
			downloadedBytes += pieceLength(manifest, i)
		} else {
			remaining = append(remaining, i)
		}
	}

	job := &activeSwarmJob{
		manifestHash: manifestHash,
		roomKey:      roomRec.RoomKey,
		pieceCh:      make(chan pieceDelivery, 64),
		pieceAsm:     make(map[pieceAsmKey]*pieceAssembler),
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
		sentAt time.Time
	}
	inFlight := make(map[int]inFlightEntry)
	retryQueue := make(map[int]time.Time)
	const maxPipelinePerSeeder = 4
	nextQueue := append([]int(nil), remaining...)
	lastStateSave := time.Now()
	lastQuery := time.Now()
	seederRR := 0

	var reqSeq uint32
	scheduleRetry := func(idx int, delay time.Duration) {
		if _, already := retryQueue[idx]; !already {
			retryQueue[idx] = time.Now().Add(delay)
		}
	}

	dispatchMore := func() {
		if len(seeders) == 0 || len(nextQueue) == 0 {
			return
		}
		maxTotal := len(seeders) * maxPipelinePerSeeder
		for len(inFlight) < maxTotal && len(nextQueue) > 0 {
			idx := nextQueue[0]
			nextQueue = nextQueue[1:]
			peerID := seeders[seederRR%len(seeders)]
			seederRR++
			reqSeq++
			var reqBuf [8]byte
			binary.BigEndian.PutUint32(reqBuf[0:4], uint32(idx))
			binary.BigEndian.PutUint32(reqBuf[4:8], reqSeq)
			if err := te.svc.mesh.SendSwarm(peerID, encodeSwarmFrame(swarmMsgReqPiece, manifestHash, reqBuf[:])); err == nil {
				inFlight[idx] = inFlightEntry{peerID: peerID, sentAt: time.Now()}
			} else {
				nextQueue = append(nextQueue, idx)
				break
			}
		}
	}

	dispatchMore()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for len(nextQueue) > 0 || len(inFlight) > 0 || len(retryQueue) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if onProgress != nil {
			note := ""
			if len(seeders) == 0 {
				all := te.OnlineSeedersFor(manifestHash)
				if len(all) > 0 {
					note = "Прямое P2P недоступно (Symmetric NAT); передача файлов через сервер-релей запрещена"
				} else {
					note = "Ожидание онлайн-сидеров..."
				}
			}
			onProgress(downloader.P2PProgressUpdate{
				DownloadedBytes: downloadedBytes,
				TotalBytes:      manifest.TotalBytes,
				Seeds:           len(seeders),
				Peers:           len(te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID)),
				TotalFiles:      manifest.FileCount,
				StatusNote:      note,
			})
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case del := <-job.pieceCh:
			idx := int(del.pieceIdx)
			delete(inFlight, idx)
			if idx < 0 || idx >= manifest.PieceCount || state.Completed[idx] == 1 {
				dispatchMore()
				continue
			}
			if del.errText != "" {
				scheduleRetry(idx, 500*time.Millisecond)
				continue
			}
			plain, err := crypto.DecryptFileChunk(roomRec.RoomKey, manifestHash, del.pieceIdx, del.data)
			if err != nil {
				scheduleRetry(idx, 500*time.Millisecond)
				continue
			}
			sum := blake3.Sum256(plain)
			if hex.EncodeToString(sum[:]) != manifest.PieceHashes[idx] {
				// Corrupted chunk — schedule backed-off retry so stale/mixed frames cannot spin-loop.
				scheduleRetry(idx, 500*time.Millisecond)
				continue
			}
			if limiter != nil {
				if err := limiter.Wait(ctx, int64(len(plain))); err != nil {
					return err
				}
			}
			if err := writeLogicalPiece(localDir, manifest, idx, plain); err != nil {
				return err
			}
			state.Completed[idx] = 1
			downloadedBytes += int64(len(plain))
			if time.Since(lastStateSave) > 2*time.Second {
				saveState()
				lastStateSave = time.Now()
			}
			if onProgress != nil {
				onProgress(downloader.P2PProgressUpdate{
					DownloadedBytes: downloadedBytes,
					TotalBytes:      manifest.TotalBytes,
					Seeds:           len(seeders),
					Peers:           len(te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID)),
					TotalFiles:      manifest.FileCount,
				})
			}
			dispatchMore()
		case <-ticker.C:
			now := time.Now()
			requeued := false
			for idx, readyAt := range retryQueue {
				if !now.Before(readyAt) {
					delete(retryQueue, idx)
					if state.Completed[idx] == 0 {
						nextQueue = append(nextQueue, idx)
						requeued = true
					}
				}
			}
			pieceTimeout := 15 * time.Second
			if scaled := time.Duration(manifest.PieceSize/(256*1024)) * time.Second; scaled > pieceTimeout {
				pieceTimeout = scaled
			}
			for idx, entry := range inFlight {
				if now.Sub(entry.sentAt) > pieceTimeout {
					delete(inFlight, idx)
					if state.Completed[idx] == 0 {
						nextQueue = append(nextQueue, idx)
						requeued = true
					}
				}
			}
			if requeued || time.Since(lastQuery) > 5*time.Second {
				seeders = querySeeders()
				lastQuery = now
			}
			if len(seeders) > 0 && len(nextQueue) > 0 && (requeued || len(inFlight) == 0) {
				dispatchMore()
			}
		}
	}

	// Complete! Mark completed so defer does not recreate state file, then remove it.
	completed = true
	_ = os.Remove(statePath)
	autoSeed := te.svc.cfg.GetSettings().Community.AutoSeedDownloads
	if existing, _ := te.svc.db.GetCommunityShare(shareID); existing != nil {
		existing.LocalPath = localDir
		existing.IsSeeding = autoSeed
		existing.UpdatedAt = time.Now().Unix()
		_ = te.svc.db.UpsertCommunityShare(*existing)
	} else {
		_ = te.svc.db.SetShareSeeding(shareID, autoSeed, localDir)
	}
	if autoSeed {
		te.RegisterLocalSeeder(manifest, localDir)
		for _, pid := range te.svc.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
			te.SendHaveNotification(pid, manifestHash, manifest.PieceCount)
		}
	}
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

// VerifyFolderMatchesManifest helper for tests/verification.
func VerifyFolderMatchesManifest(rootDir string, m *SharedFolderManifest) error {
	buf := make([]byte, 1024*1024)
	h := blake3.New()
	for _, fe := range m.Files {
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
