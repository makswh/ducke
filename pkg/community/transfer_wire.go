package community

import (
	"encoding/binary"
	"encoding/json"
	"time"
)

// Binary swarm message types on the "swarm" DataChannel.
// Frame header: [1 byte type][64 bytes ascii manifestHash][payload...]
const (
	swarmMsgHaveQuery    byte = 1
	swarmMsgBitfield     byte = 2
	swarmMsgReqPiece     byte = 3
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
)

func encodeCancelPiecePayload(pieceIdx int, reqID uint32) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint32(buf[0:4], uint32(pieceIdx))
	binary.BigEndian.PutUint32(buf[4:8], reqID)
	return buf[:]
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
