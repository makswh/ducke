package community

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

const (
	chatFileSendWindow       = 60 * time.Second
	maxChatFileSendsPerWin   = 5
	chatFileInlinePieceLimit = 16
	chatFileManifestInline   = 32 * 1024
	chatFileManifestChunkSz  = 16 * 1024
	chatFileManifestMaxChunk = 512
	chatFileIndexEventMinSz  = 8 * 1024 * 1024
)

func computeChatFileManifestHash(fileName string, totalBytes, pieceSize int64, pieceHashes []string) string {
	h := blake3.New()
	_, _ = h.Write([]byte("ducke-chat-file-v1\n"))
	_, _ = h.Write([]byte(SanitizeChatFilename(fileName) + "\x00" + strconv.FormatInt(totalBytes, 10) + "\x00" + strconv.FormatInt(pieceSize, 10) + "\n"))
	for _, ph := range pieceHashes {
		_, _ = h.Write([]byte(ph + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func chatFileManifestSignBytes(m *ChatFileManifest) []byte {
	return []byte(strings.Join([]string{
		"ducke-chat-file-manifest-v1",
		m.FileID,
		m.Scope,
		m.RoomID,
		m.OwnerPeerID,
		m.ManifestHash,
		m.FileName,
		strconv.FormatInt(m.TotalBytes, 10),
		strconv.FormatInt(m.PieceSize, 10),
		strconv.Itoa(m.PieceCount),
		m.FileBLAKE3,
		strconv.FormatInt(m.CreatedAt, 10),
	}, "\n"))
}

func verifyChatFileManifest(m *ChatFileManifest, expectedManifestHash string) error {
	if m == nil || m.FileID == "" || m.OwnerPeerID == "" || m.TotalBytes <= 0 || m.PieceSize <= 0 || m.PieceCount <= 0 {
		return errors.New("некорректный манифест файла")
	}
	if len(m.PieceHashes) != m.PieceCount {
		return errors.New("несовпадение количества хэшей кусков файла")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(m.OwnerPubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("некорректный публичный ключ владельца файла")
	}
	if signalproto.DerivePeerID(ed25519.PublicKey(pubBytes)) != m.OwnerPeerID {
		return errors.New("публичный ключ не совпадает с PeerID владельца файла")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(m.OwnerSignature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("некорректная подпись манифеста файла")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), chatFileManifestSignBytes(m), sigBytes) {
		return errors.New("подпись манифеста файла не прошла проверку")
	}
	computed := computeChatFileManifestHash(m.FileName, m.TotalBytes, m.PieceSize, m.PieceHashes)
	if computed != m.ManifestHash {
		return errors.New("хэш манифеста файла (BLAKE3) не совпадает")
	}
	if expectedManifestHash != "" && m.ManifestHash != expectedManifestHash {
		return errors.New("манифест не соответствует ожидаемому хэшу сообщения")
	}
	return nil
}

func chatFilePreview(attachmentJSON string) string {
	var att ChatFileAttachment
	if json.Unmarshal([]byte(attachmentJSON), &att) == nil && att.Name != "" {
		return "Файл: " + SanitizeChatFilename(att.Name)
	}
	return "[Файл]"
}

func (s *CommunityService) allowChatFileSend() bool {
	now := time.Now()
	cutoff := now.Add(-chatFileSendWindow)
	s.chatFileSendMu.Lock()
	defer s.chatFileSendMu.Unlock()
	kept := s.chatFileSendTimes[:0]
	for _, t := range s.chatFileSendTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= maxChatFileSendsPerWin {
		s.chatFileSendTimes = kept
		return false
	}
	s.chatFileSendTimes = append(kept, now)
	return true
}

// InspectChatFile runs filename sanitization, extension checks, and magic-byte anti-spoofing on a local file.
func (s *CommunityService) InspectChatFile(filePath string) (FileInspection, error) {
	return InspectLocalFile(filePath)
}

func indexSingleFile(
	ctx context.Context,
	filePath string,
	onProgress func(processed, total int64),
) (totalBytes, pieceSize int64, pieceHashes []string, fileBLAKE3 string, err error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return 0, 0, nil, "", err
	}
	totalBytes = info.Size()
	if totalBytes <= 0 {
		return 0, 0, nil, "", errors.New("пустой файл")
	}
	pieceSize = choosePieceSize(totalBytes)
	expectedPieces := int((totalBytes + pieceSize - 1) / pieceSize)
	pieceHashes = make([]string, 0, expectedPieces)

	f, err := os.Open(filePath)
	if err != nil {
		return 0, 0, nil, "", err
	}
	defer f.Close()

	wholeHasher := blake3.New()
	buf := make([]byte, pieceSize)
	var processed int64
	lastEmit := time.Now()

	for {
		if ctx != nil && ctx.Err() != nil {
			return 0, 0, nil, "", ctx.Err()
		}
		n, readErr := io.ReadFull(f, buf)
		if n > 0 {
			chunk := buf[:n]
			sum := blake3.Sum256(chunk)
			pieceHashes = append(pieceHashes, hex.EncodeToString(sum[:]))
			_, _ = wholeHasher.Write(chunk)
			processed += int64(n)
			if onProgress != nil && time.Since(lastEmit) >= 150*time.Millisecond {
				lastEmit = time.Now()
				onProgress(processed, totalBytes)
			}
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			return 0, 0, nil, "", readErr
		}
	}
	if onProgress != nil {
		onProgress(processed, totalBytes)
	}
	fileBLAKE3 = hex.EncodeToString(wholeHasher.Sum(nil))
	return totalBytes, pieceSize, pieceHashes, fileBLAKE3, nil
}

func (s *CommunityService) prepareOutgoingChatFile(
	ctx context.Context,
	scope, roomID, dmPeerID, filePath string,
) (database.CommunityChatFileRecord, *ChatFileManifest, string, error) {
	if !s.allowChatFileSend() {
		return database.CommunityChatFileRecord{}, nil, "", errors.New("слишком много файлов подряд — подождите минуту")
	}
	insp, err := InspectLocalFile(filePath)
	if err != nil {
		return database.CommunityChatFileRecord{}, nil, "", err
	}
	if !insp.CanSend || insp.RiskLevel == FileRiskBlocked {
		msg := insp.RiskReason
		if msg == "" {
			msg = "отправка этого типа файла заблокирована политикой безопасности"
		}
		return database.CommunityChatFileRecord{}, nil, "", errors.New(msg)
	}

	targetID := roomID
	if scope == "dm" {
		targetID = dmPeerID
	}
	emitProgress := func(processed, total int64) {
		if s.emit == nil || total < chatFileIndexEventMinSz {
			return
		}
		pct := 0.0
		if total > 0 {
			pct = float64(processed) * 100 / float64(total)
		}
		s.emit("community:chatfile:indexing", ChatFileIndexProgressEvent{
			Scope:     scope,
			TargetID:  targetID,
			FileName:  insp.SafeName,
			Processed: processed,
			Total:     total,
			Percent:   pct,
			Done:      processed >= total,
		})
	}

	totalBytes, pieceSize, pieceHashes, fileBLAKE3, err := indexSingleFile(ctx, filePath, emitProgress)
	if err != nil {
		return database.CommunityChatFileRecord{}, nil, "", err
	}
	if s.emit != nil && totalBytes >= chatFileIndexEventMinSz {
		s.emit("community:chatfile:indexing", ChatFileIndexProgressEvent{
			Scope:     scope,
			TargetID:  targetID,
			FileName:  insp.SafeName,
			Processed: totalBytes,
			Total:     totalBytes,
			Percent:   100,
			Done:      true,
		})
	}

	fileKey := make([]byte, 32)
	if _, err := rand.Read(fileKey); err != nil {
		return database.CommunityChatFileRecord{}, nil, "", err
	}

	fileID := uuid.NewString()
	now := time.Now().Unix()
	manifestHash := computeChatFileManifestHash(insp.SafeName, totalBytes, pieceSize, pieceHashes)
	manifest := &ChatFileManifest{
		FileID:       fileID,
		Scope:        scope,
		RoomID:       roomID,
		OwnerPeerID:  s.id.PeerID,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(s.id.SignPub),
		ManifestHash: manifestHash,
		FileName:     insp.SafeName,
		TotalBytes:   totalBytes,
		PieceSize:    pieceSize,
		PieceCount:   len(pieceHashes),
		PieceHashes:  pieceHashes,
		FileBLAKE3:   fileBLAKE3,
		CreatedAt:    now,
	}
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, chatFileManifestSignBytes(manifest)))
	manifestJSON, _ := json.Marshal(manifest)

	rec := database.CommunityChatFileRecord{
		FileID:       fileID,
		Scope:        scope,
		RoomID:       roomID,
		PeerID:       dmPeerID,
		SenderPeerID: s.id.PeerID,
		ManifestHash: manifestHash,
		FileName:     insp.SafeName,
		TotalBytes:   totalBytes,
		PieceSize:    pieceSize,
		PieceCount:   len(pieceHashes),
		FileKey:      fileKey,
		ManifestJSON: string(manifestJSON),
		LocalPath:    filePath,
		IsSeeding:    true,
		CreatedAt:    now,
	}
	if err := s.db.UpsertCommunityChatFile(rec); err != nil {
		return database.CommunityChatFileRecord{}, nil, "", err
	}
	if s.transfer != nil {
		s.transfer.RegisterChatFileSeeder(rec, manifest)
	}

	att := ChatFileAttachment{
		FileID:       fileID,
		ManifestHash: manifestHash,
		Name:         insp.SafeName,
		Size:         totalBytes,
		PieceSize:    pieceSize,
		PieceCount:   len(pieceHashes),
		Mime:         insp.DetectedMime,
		RiskLevel:    insp.RiskLevel,
		FileKey:      base64.StdEncoding.EncodeToString(fileKey),
		FileBLAKE3:   fileBLAKE3,
	}
	if len(pieceHashes) <= chatFileInlinePieceLimit {
		att.InlinePieceHashes = pieceHashes
	}
	attBytes, _ := json.Marshal(att)
	return rec, manifest, string(attBytes), nil
}

// SendRoomFile validates, indexes, seeds directly from disk, and broadcasts an E2EE room file message.
func (s *CommunityService) SendRoomFile(ctx context.Context, roomID, filePath, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	if _, err := s.db.GetCommunityRoom(roomID); err != nil {
		return database.CommunityMessageRecord{}, errors.New("комната не найдена")
	}
	fileRec, _, attJSON, err := s.prepareOutgoingChatFile(ctx, "room", roomID, "", filePath)
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	msgRec, err := s.SendRoomMessage(roomID, "file", caption, replyToMsgID, attJSON)
	if err != nil {
		if s.transfer != nil {
			s.transfer.UnregisterLocalSeeder(fileRec.ManifestHash)
		}
		return database.CommunityMessageRecord{}, err
	}
	fileRec.MsgID = msgRec.MsgID
	_ = s.db.UpsertCommunityChatFile(fileRec)
	return msgRec, nil
}

// SendDirectFile validates, indexes, seeds strictly for targetPeerID, and sends an E2EE DM file message.
func (s *CommunityService) SendDirectFile(ctx context.Context, targetPeerID, filePath, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	peer, err := s.db.GetCommunityPeer(targetPeerID)
	if err != nil || peer == nil || len(peer.BoxPubKey) != 32 {
		return database.CommunityDMRecord{}, errors.New("публичный ключ собеседника неизвестен — необходимо сначала встретиться в комнате")
	}
	fileRec, _, attJSON, err := s.prepareOutgoingChatFile(ctx, "dm", "", targetPeerID, filePath)
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	dmRec, err := s.SendDirectMessage(targetPeerID, "file", caption, replyToMsgID, attJSON)
	if err != nil {
		if s.transfer != nil {
			s.transfer.UnregisterLocalSeeder(fileRec.ManifestHash)
		}
		return database.CommunityDMRecord{}, err
	}
	fileRec.MsgID = dmRec.MsgID
	_ = s.db.UpsertCommunityChatFile(fileRec)
	return dmRec, nil
}

func (s *CommunityService) registerIncomingChatFile(scope, roomID, dmPeerID, senderPeerID, msgID, attachmentJSON string) {
	var att ChatFileAttachment
	if json.Unmarshal([]byte(attachmentJSON), &att) != nil {
		return
	}
	if att.FileID == "" || !signalproto.IsValidRendezvousID(att.ManifestHash) || att.Size <= 0 || att.PieceSize <= 0 || att.PieceCount <= 0 {
		return
	}
	fileKey, err := base64.StdEncoding.DecodeString(att.FileKey)
	if err != nil || len(fileKey) != 32 {
		return
	}
	safeName := SanitizeChatFilename(att.Name)
	var manifestJSON string
	if len(att.InlinePieceHashes) > 0 && len(att.InlinePieceHashes) == att.PieceCount {
		if computeChatFileManifestHash(safeName, att.Size, att.PieceSize, att.InlinePieceHashes) == att.ManifestHash {
			m := ChatFileManifest{
				FileID:       att.FileID,
				Scope:        scope,
				RoomID:       roomID,
				OwnerPeerID:  senderPeerID,
				ManifestHash: att.ManifestHash,
				FileName:     safeName,
				TotalBytes:   att.Size,
				PieceSize:    att.PieceSize,
				PieceCount:   att.PieceCount,
				PieceHashes:  att.InlinePieceHashes,
				FileBLAKE3:   att.FileBLAKE3,
				CreatedAt:    time.Now().Unix(),
			}
			if b, err := json.Marshal(&m); err == nil {
				manifestJSON = string(b)
			}
		}
	}
	rec := database.CommunityChatFileRecord{
		FileID:       att.FileID,
		Scope:        scope,
		RoomID:       roomID,
		PeerID:       dmPeerID,
		SenderPeerID: senderPeerID,
		MsgID:        msgID,
		ManifestHash: att.ManifestHash,
		FileName:     safeName,
		TotalBytes:   att.Size,
		PieceSize:    att.PieceSize,
		PieceCount:   att.PieceCount,
		FileKey:      fileKey,
		ManifestJSON: manifestJSON,
		IsSeeding:    false,
		CreatedAt:    time.Now().Unix(),
	}
	if s.db != nil {
		_ = s.db.UpsertCommunityChatFile(rec)
	}
}

func (s *CommunityService) stopChatFileSeedingForMessage(msgID string) {
	if s.db == nil || msgID == "" {
		return
	}
	rec, err := s.db.GetCommunityChatFileByMsgID(msgID)
	if err != nil || rec == nil {
		return
	}
	_ = s.db.DisableChatFileSeedingByMsgID(msgID)
	if s.transfer != nil && rec.ManifestHash != "" {
		s.transfer.UnregisterLocalSeeder(rec.ManifestHash)
	}
	if s.emit != nil {
		s.emit("community:chatfile:updated", rec.FileID)
	}
}

// restoreSeedingChatFiles re-registers persisted live chat files with the Swarm engine on startup.
func (s *CommunityService) restoreSeedingChatFiles() {
	if s.db == nil || s.transfer == nil {
		return
	}
	list, err := s.db.ListSeedingChatFiles()
	if err != nil {
		return
	}
	for _, rec := range list {
		if rec.LocalPath == "" || len(rec.FileKey) != 32 {
			continue
		}
		if info, err := os.Stat(rec.LocalPath); err != nil || info.IsDir() || info.Size() != rec.TotalBytes {
			continue
		}
		var m ChatFileManifest
		if json.Unmarshal([]byte(rec.ManifestJSON), &m) != nil || len(m.PieceHashes) != m.PieceCount {
			continue
		}
		s.transfer.RegisterChatFileSeeder(rec, &m)
	}
}

// EnsureChatFileRecord returns the community_chat_files record for fileID, rebuilding it
// from the persisted room or DM message attachment if the index row is missing.
func (s *CommunityService) EnsureChatFileRecord(fileID string) (*database.CommunityChatFileRecord, error) {
	if s.db == nil || fileID == "" {
		return nil, nil
	}
	rec, err := s.db.GetCommunityChatFile(fileID)
	if err != nil || rec != nil {
		return rec, err
	}
	scope, roomID, peerID, senderPeerID, msgID, attJSON, found := s.db.FindChatFileSourceMessage(fileID)
	if !found {
		return nil, nil
	}
	if scope == "dm" && senderPeerID == "" && s.id != nil {
		senderPeerID = s.id.PeerID
	}
	s.registerIncomingChatFile(scope, roomID, peerID, senderPeerID, msgID, attJSON)
	return s.db.GetCommunityChatFile(fileID)
}

// GetChatFileStatuses returns local existence, independent risk classification, and online seeder counts.
func (s *CommunityService) GetChatFileStatuses(fileIDs []string) map[string]ChatFileStatusDTO {
	out := make(map[string]ChatFileStatusDTO, len(fileIDs))
	if s.db == nil {
		return out
	}
	for _, fid := range fileIDs {
		if fid == "" {
			continue
		}
		rec, err := s.EnsureChatFileRecord(fid)
		if err != nil || rec == nil {
			continue
		}
		safeName, _, risk, reason := ClassifyChatFilename(rec.FileName)
		localExists := false
		if rec.LocalPath != "" {
			if info, err := os.Stat(rec.LocalPath); err == nil && info.Mode().IsRegular() {
				localExists = true
			}
		}
		seeders := 0
		if localExists && rec.IsSeeding {
			seeders++
		}
		if rec.Scope == "dm" {
			if rec.SenderPeerID != s.id.PeerID && s.mesh != nil && s.mesh.IsPeerConnected(rec.SenderPeerID) && !s.mesh.IsRelayed(rec.SenderPeerID) {
				seeders++
			}
		} else if rec.RoomID != "" && s.mesh != nil {
			if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil {
				for _, pid := range s.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
					if !s.mesh.IsRelayed(pid) {
						seeders++
					}
				}
			}
		}
		out[fid] = ChatFileStatusDTO{
			FileID:        rec.FileID,
			ManifestHash:  rec.ManifestHash,
			FileName:      safeName,
			LocalPath:     rec.LocalPath,
			LocalExists:   localExists,
			IsSeeding:     rec.IsSeeding,
			OnlineSeeders: seeders,
			RiskLevel:     risk,
			RiskReason:    reason,
		}
	}
	return out
}

func (s *CommunityService) handleChatFileManifestRequest(fromPeerID string, msg CtrlMessage) {
	if s.db == nil || msg.FileID == "" {
		return
	}
	rec, err := s.db.GetCommunityChatFile(msg.FileID)
	if err != nil || rec == nil || rec.ManifestJSON == "" {
		return
	}
	// Strict ACL enforcement before serving any piece-hash manifest.
	if rec.Scope == "dm" {
		if fromPeerID != rec.PeerID {
			return
		}
	} else if rec.Scope == "room" {
		roomRec, err := s.db.GetCommunityRoom(rec.RoomID)
		if err != nil || roomRec == nil {
			return
		}
		var rm crypto.RoomManifest
		_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &rm)
		if rm.IsBanned(fromPeerID) {
			return
		}
		if s.mesh != nil && !s.mesh.IsPeerInRendezvous(fromPeerID, roomRec.RendezvousID) {
			return
		}
	} else {
		return
	}

	raw := []byte(rec.ManifestJSON)
	var m ChatFileManifest
	if json.Unmarshal(raw, &m) != nil || len(m.PieceHashes) != m.PieceCount {
		return
	}
	if len(raw) <= chatFileManifestInline {
		_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
			Type:         "chat_file_manifest_resp",
			RoomID:       rec.RoomID,
			FileID:       rec.FileID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    raw,
		})
		return
	}

	sendKey := fromPeerID + ":" + rec.FileID
	s.chatFileManifestSendMu.Lock()
	if s.chatFileManifestSending == nil {
		s.chatFileManifestSending = make(map[string]time.Time)
	}
	if startedAt, active := s.chatFileManifestSending[sendKey]; active && time.Since(startedAt) < 20*time.Second {
		s.chatFileManifestSendMu.Unlock()
		return
	}
	s.chatFileManifestSending[sendKey] = time.Now()
	s.chatFileManifestSendMu.Unlock()

	fileID, roomID, manifestHash := rec.FileID, rec.RoomID, rec.ManifestHash
	go func() {
		defer func() {
			s.chatFileManifestSendMu.Lock()
			delete(s.chatFileManifestSending, sendKey)
			s.chatFileManifestSendMu.Unlock()
		}()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(raw); err != nil {
			_ = gz.Close()
			return
		}
		if err := gz.Close(); err != nil {
			return
		}
		payload := buf.Bytes()
		total := (len(payload) + chatFileManifestChunkSz - 1) / chatFileManifestChunkSz
		if total <= 0 || total > chatFileManifestMaxChunk {
			return
		}
		isRelayed := s.mesh.IsRelayed(fromPeerID)
		for i := 0; i < total; i++ {
			for wait := 0; wait < 500 && s.mesh.CtrlBufferedAmount(fromPeerID) > 64*1024; wait++ {
				if s.ctx != nil && s.ctx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			if isRelayed && i > 0 {
				time.Sleep(600 * time.Millisecond)
			}
			start := i * chatFileManifestChunkSz
			end := start + chatFileManifestChunkSz
			if end > len(payload) {
				end = len(payload)
			}
			chunk := make([]byte, end-start)
			copy(chunk, payload[start:end])
			if err := s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:         "chat_file_manifest_chunk",
				RoomID:       roomID,
				FileID:       fileID,
				ManifestHash: manifestHash,
				ChunkIndex:   i,
				TotalChunks:  total,
				Compressed:   true,
				ShareJSON:    chunk,
			}); err != nil {
				log.Printf("[Community/ChatFiles] failed to send manifest chunk %d/%d for %s: %v", i+1, total, fileID, err)
				return
			}
		}
	}()
}

func (s *CommunityService) acceptIncomingChatFileManifest(fileID string, raw []byte) {
	if s.db == nil {
		return
	}
	rec, err := s.db.GetCommunityChatFile(fileID)
	if err != nil || rec == nil {
		return
	}
	var m ChatFileManifest
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	if err := verifyChatFileManifest(&m, rec.ManifestHash); err != nil {
		log.Printf("[Community/ChatFiles] rejected invalid manifest for %s: %v", fileID, err)
		return
	}
	if m.OwnerPeerID != rec.SenderPeerID {
		return
	}
	_ = s.db.UpdateChatFileManifest(fileID, string(raw))
	s.chatFileWaitersMu.Lock()
	ch := s.chatFileWaiters[fileID]
	delete(s.chatFileWaiters, fileID)
	s.chatFileWaitersMu.Unlock()
	if ch != nil {
		ch <- &m
	}
}

func (s *CommunityService) handleChatFileManifestResponse(fromPeerID string, msg CtrlMessage) {
	if msg.FileID == "" || len(msg.ShareJSON) == 0 {
		return
	}
	s.acceptIncomingChatFileManifest(msg.FileID, msg.ShareJSON)
}

func (s *CommunityService) handleChatFileManifestChunk(fromPeerID string, msg CtrlMessage) {
	if msg.FileID == "" || msg.TotalChunks <= 0 || msg.TotalChunks > chatFileManifestMaxChunk || msg.ChunkIndex < 0 || msg.ChunkIndex >= msg.TotalChunks {
		return
	}
	key := fromPeerID + ":" + msg.FileID
	s.chatFileManifestAsmMu.Lock()
	if s.chatFileManifestAsm == nil {
		s.chatFileManifestAsm = make(map[string]*manifestChunkAssembly)
	}
	asm := s.chatFileManifestAsm[key]
	if asm == nil || len(asm.chunks) != msg.TotalChunks {
		asm = &manifestChunkAssembly{
			chunks:     make([][]byte, msg.TotalChunks),
			compressed: msg.Compressed,
			createdAt:  time.Now(),
		}
		s.chatFileManifestAsm[key] = asm
	}
	var completed []byte
	compressed := asm.compressed
	if asm.chunks[msg.ChunkIndex] == nil {
		c := make([]byte, len(msg.ShareJSON))
		copy(c, msg.ShareJSON)
		asm.chunks[msg.ChunkIndex] = c
		asm.received++
		asm.totalBytes += len(c)
		if asm.received == len(asm.chunks) {
			for _, part := range asm.chunks {
				completed = append(completed, part...)
			}
			delete(s.chatFileManifestAsm, key)
		}
	}
	s.chatFileManifestAsmMu.Unlock()
	if len(completed) == 0 {
		return
	}
	if compressed {
		gr, err := gzip.NewReader(bytes.NewReader(completed))
		if err != nil {
			return
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(io.LimitReader(gr, 8*1024*1024))
		if err != nil {
			return
		}
		completed = decompressed
	}
	s.acceptIncomingChatFileManifest(msg.FileID, completed)
}

// FetchChatFileManifest resolves and cryptographically verifies the piece-hash manifest for rec.
func (s *CommunityService) FetchChatFileManifest(ctx context.Context, rec *database.CommunityChatFileRecord) (*ChatFileManifest, error) {
	if rec == nil {
		return nil, errors.New("файл не найден")
	}
	if rec.ManifestJSON != "" {
		var m ChatFileManifest
		if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil && len(m.PieceHashes) == m.PieceCount {
			if computeChatFileManifestHash(m.FileName, m.TotalBytes, m.PieceSize, m.PieceHashes) == rec.ManifestHash {
				return &m, nil
			}
		}
	}

	var peerIDs []string
	if rec.Scope == "dm" {
		if !s.mesh.IsPeerConnected(rec.SenderPeerID) {
			_ = s.mesh.EnsureDirectConnection(rec.SenderPeerID, "", signalproto.PurposeDM)
			deadline := time.Now().Add(6 * time.Second)
			for time.Now().Before(deadline) && !s.mesh.IsPeerConnected(rec.SenderPeerID) {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
		if !s.mesh.IsPeerConnected(rec.SenderPeerID) {
			return nil, errors.New("отправитель не в сети")
		}
		peerIDs = []string{rec.SenderPeerID}
	} else {
		roomRec, _ := s.db.GetCommunityRoom(rec.RoomID)
		if roomRec == nil {
			return nil, errors.New("комната не найдена")
		}
		peerIDs = s.mesh.ConnectedRoomPeers(roomRec.RendezvousID)
		if len(peerIDs) == 0 {
			return nil, errors.New("нет участников комнаты в сети")
		}
	}

	ch := make(chan *ChatFileManifest, 1)
	s.chatFileWaitersMu.Lock()
	if s.chatFileWaiters == nil {
		s.chatFileWaiters = make(map[string]chan *ChatFileManifest)
	}
	s.chatFileWaiters[rec.FileID] = ch
	s.chatFileWaitersMu.Unlock()
	defer func() {
		s.chatFileWaitersMu.Lock()
		if s.chatFileWaiters[rec.FileID] == ch {
			delete(s.chatFileWaiters, rec.FileID)
		}
		s.chatFileWaitersMu.Unlock()
	}()

	req := CtrlMessage{
		Type:         "chat_file_manifest_req",
		RoomID:       rec.RoomID,
		FileID:       rec.FileID,
		ManifestHash: rec.ManifestHash,
	}
	for _, pid := range peerIDs {
		_ = s.mesh.SendCtrl(pid, req)
	}

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case m := <-ch:
		return m, nil
	case <-timer.C:
		return nil, errors.New("таймаут получения метаданных файла от отправителя")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
