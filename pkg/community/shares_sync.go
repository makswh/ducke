package community

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"time"

	"gamevault/pkg/appevents"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
)

func (s *CommunityService) isAuthorizedRoomPeer(fromPeerID, roomID string) (*database.CommunityRoomRecord, *crypto.RoomManifest, bool) {
	if roomID == "" || s.db == nil {
		return nil, nil, false
	}
	roomRec, _ := s.db.GetCommunityRoom(roomID)
	if roomRec == nil {
		return nil, nil, false
	}
	var roomManifest crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
	if fromPeerID != "" && roomManifest.IsBanned(fromPeerID) {
		return nil, nil, false
	}
	if s.mesh != nil && fromPeerID != "" && !s.mesh.IsPeerInRendezvous(fromPeerID, roomRec.RendezvousID) {
		return nil, nil, false
	}
	return roomRec, &roomManifest, true
}

func (s *CommunityService) handleShareAnnounce(fromPeerID string, msg CtrlMessage) {
	if len(msg.ShareJSON) == 0 {
		return
	}
	var m SharedFolderManifest
	if json.Unmarshal(msg.ShareJSON, &m) != nil {
		return
	}
	if len(m.Title) > 512 || len(m.Description) > 4096 || len(m.Tags) > 16 || len(m.Meta) > 16 {
		return
	}
	for _, f := range m.Files {
		if _, err := SanitizeShareRelPath(f.RelPath); err != nil {
			return
		}
	}
	if err := VerifyShareManifest(&m, false); err != nil {
		return
	}
	_, roomManifestPtr, ok := s.isAuthorizedRoomPeer(fromPeerID, m.RoomID)
	if !ok {
		return
	}
	roomManifest := *roomManifestPtr
	if roomManifest.IsBanned(m.OwnerPeerID) {
		return
	}
	if tombRec, _ := s.db.GetShareTombstone(m.ShareID); tombRec != nil {
		var tomb ShareTombstone
		if json.Unmarshal([]byte(tombRec.TombstoneJSON), &tomb) == nil &&
			tomb.DeletedAt >= m.CreatedAt &&
			(tomb.DeletedByPeerID == m.OwnerPeerID || roomManifest.IsModerator(tomb.DeletedByPeerID)) &&
			VerifyShareTombstone(&tomb, &roomManifest, nil) == nil {
			_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:         "share_delete",
				RoomID:       m.RoomID,
				ShareID:      m.ShareID,
				ManifestHash: m.ManifestHash,
				Tombstone:    &tomb,
			})
			return
		}
	}
	existing, _ := s.db.GetCommunityShare(m.ShareID)
	if existing != nil && (existing.RoomID != m.RoomID || existing.OwnerPeerID != m.OwnerPeerID) {
		return
	}
	// Local changes to seeding state also touch the SQLite timestamp. Only
	// the owner's signed manifest can establish the order of publications.
	var prev SharedFolderManifest
	skipDBUpsert := existing != nil && json.Unmarshal([]byte(existing.ManifestJSON), &prev) == nil && prev.UpdatedAt > m.UpdatedAt
	if !skipDBUpsert && existing != nil && existing.ManifestHash != m.ManifestHash {
		if s.archiveQuality(existing) != nil {
			return
		}
	}
	if !skipDBUpsert {
		// Preserve existing full manifest if we already downloaded it and hash didn't change
		manifestJSON := string(msg.ShareJSON)
		if existing != nil && existing.ManifestHash == m.ManifestHash && len(existing.ManifestJSON) > len(manifestJSON) {
			var full SharedFolderManifest
			if json.Unmarshal([]byte(existing.ManifestJSON), &full) == nil && len(full.PieceHashes) == full.PieceCount {
				full.Title = m.Title
				full.Description = m.Description
				full.Version = m.Version
				full.Tags = m.Tags
				full.Category = m.Category
				full.Meta = m.Meta
				full.SteamAppID = m.SteamAppID
				full.CustomCoverHash = m.CustomCoverHash
				full.UpdatedAt = m.UpdatedAt
				full.OwnerSignature = m.OwnerSignature
				full.OwnerMetaSignature = m.OwnerMetaSignature
				if b, err := json.Marshal(&full); err == nil {
					manifestJSON = string(b)
				}
			}
		}
		_ = s.db.UpsertCommunityShare(database.CommunityShareRecord{
			ShareID:         m.ShareID,
			RoomID:          m.RoomID,
			OwnerPeerID:     m.OwnerPeerID,
			ManifestHash:    m.ManifestHash,
			Title:           m.Title,
			Description:     m.Description,
			Version:         m.Version,
			Tags:            m.Tags,
			SteamAppID:      m.SteamAppID,
			CustomCoverHash: m.CustomCoverHash,
			TotalBytes:      m.TotalBytes,
			FileCount:       m.FileCount,
			ManifestJSON:    manifestJSON,
			CreatedAt:       m.CreatedAt,
			UpdatedAt:       m.UpdatedAt,
		})
	}
	if !skipDBUpsert && (existing == nil || existing.ManifestHash != m.ManifestHash) {
		if existing != nil {
			s.unregisterLocalSeederIfUnused(existing.ManifestHash, m.ShareID)
			s.clearRemoteSeedersIfUnused(existing.ManifestHash)
		}
		s.qRefreshAfterShare(fromPeerID, m.RoomID)
	}
	if s.transfer != nil && !skipDBUpsert {
		if msg.IsSeeding {
			s.transfer.NoteRemoteSeeder(m.ManifestHash, fromPeerID)
		} else {
			s.transfer.RemoveRemoteSeeder(m.ManifestHash, fromPeerID)
		}
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, m.RoomID)
	}
}

func (s *CommunityService) handleShareDelete(fromPeerID string, msg CtrlMessage) {
	if msg.Tombstone == nil {
		return
	}
	roomRec, roomManifestPtr, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.Tombstone.RoomID)
	if !ok {
		return
	}
	roomManifest := *roomManifestPtr
	if roomManifest.IsBanned(msg.Tombstone.DeletedByPeerID) {
		return
	}
	existing, _ := s.db.GetCommunityShare(msg.Tombstone.ShareID)
	if err := VerifyShareTombstone(msg.Tombstone, &roomManifest, existing); err != nil {
		return
	}
	tombJSON, _ := json.Marshal(msg.Tombstone)
	_ = s.db.UpsertShareTombstone(database.CommunityShareTombstoneRecord{
		ShareID:       msg.Tombstone.ShareID,
		RoomID:        msg.Tombstone.RoomID,
		DeletedBy:     msg.Tombstone.DeletedByPeerID,
		DeletedAt:     msg.Tombstone.DeletedAt,
		TombstoneJSON: string(tombJSON),
	})
	if existing != nil {
		s.clearShareHealthState(existing.ShareID)
		s.unregisterLocalSeederIfUnused(existing.ManifestHash, existing.ShareID)
		_ = s.db.DeleteCommunityShare(existing.ShareID)
		s.clearRemoteSeedersIfUnused(existing.ManifestHash)
		if s.emit != nil {
			s.emit(appevents.CommunitySharesUpdated, roomRec.RoomID)
		}
	}
}

func (s *CommunityService) handleShareListRequest(fromPeerID string, msg CtrlMessage) {
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.RoomID); !ok {
		return
	}
	shares, err := s.db.GetRoomShares(msg.RoomID)
	if err != nil {
		return
	}
	for _, rec := range shares {
		var m SharedFolderManifest
		if json.Unmarshal([]byte(rec.ManifestJSON), &m) != nil {
			continue
		}
		seedingNow := rec.IsSeeding && rec.LocalPath != "" && !s.isShareDrivePaused(rec.ShareID)
		compactJSON, _ := json.Marshal(m.CompactCopy())
		_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    seedingNow,
		})
		if seedingNow && s.transfer != nil {
			s.transfer.SendHaveNotification(fromPeerID, rec.ManifestHash, m.PieceCount)
		}
	}
	if tombstones, err := s.db.GetRoomShareTombstones(msg.RoomID); err == nil {
		var roomManifest crypto.RoomManifest
		if roomRec, _ := s.db.GetCommunityRoom(msg.RoomID); roomRec != nil {
			_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
		}
		for _, tr := range tombstones {
			var tomb ShareTombstone
			if json.Unmarshal([]byte(tr.TombstoneJSON), &tomb) != nil {
				continue
			}
			if VerifyShareTombstone(&tomb, &roomManifest, nil) != nil {
				continue
			}
			_ = s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:      "share_delete",
				RoomID:    msg.RoomID,
				ShareID:   tr.ShareID,
				Tombstone: &tomb,
			})
		}
	}
}

const (
	manifestInlineLimit  = 32 * 1024
	manifestChunkRawSize = 12 * 1024
	manifestMaxChunks    = 4096
	manifestMaxAsmBytes  = 32 * 1024 * 1024
	manifestMaxGunzipped = 64 * 1024 * 1024
)

func (s *CommunityService) shareManifestRelay() *manifestRelay {
	if s.shareManifests == nil {
		s.shareManifests = newManifestRelay()
	}
	return s.shareManifests
}

func (s *CommunityService) handleFullManifestRequest(fromPeerID string, msg CtrlMessage) {
	rec, _ := s.db.GetCommunityShare(msg.ShareID)
	if rec == nil {
		return
	}
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, rec.RoomID); !ok {
		return
	}
	raw := []byte(rec.ManifestJSON)
	// Only answer if we actually hold a full manifest (not a 200-file compact room preview).
	var m SharedFolderManifest
	if json.Unmarshal(raw, &m) != nil || len(m.PieceHashes) != m.PieceCount || (m.TotalBytes > 0 && len(m.Files) == 0) {
		return
	}
	if len(raw) <= manifestInlineLimit {
		if err := s.mesh.SendCtrl(fromPeerID, CtrlMessage{
			Type:         "share_manifest_resp",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    raw,
		}); err != nil {
			log.Printf("[Community/Shares] failed to send inline manifest %s to %s: %v", rec.ShareID, fromPeerID, err)
		}
		return
	}

	roomID, shareID, manifestHash := rec.RoomID, rec.ShareID, rec.ManifestHash
	sendKey := fromPeerID + ":" + shareID
	relay := s.shareManifestRelay()
	if !relay.TryAcquireSend(sendKey, 20*time.Second) {
		return
	}

	go func() {
		defer relay.ReleaseSend(sendKey)
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(raw); err != nil {
			_ = gz.Close()
			log.Printf("[Community/Shares] gzip write failed for manifest %s: %v", shareID, err)
			return
		}
		if err := gz.Close(); err != nil {
			log.Printf("[Community/Shares] gzip close failed for manifest %s: %v", shareID, err)
			return
		}
		payload := buf.Bytes()
		total := (len(payload) + manifestChunkRawSize - 1) / manifestChunkRawSize
		if total <= 0 || total > manifestMaxChunks {
			log.Printf("[Community/Shares] manifest %s chunk count out of bounds: %d", shareID, total)
			return
		}
		isRelayed := s.mesh.IsRelayed(fromPeerID)
		for i := 0; i < total; i++ {
			for wait := 0; wait < 1000 && s.mesh.CtrlBufferedAmount(fromPeerID) > 64*1024; wait++ {
				if s.ctx != nil && s.ctx.Err() != nil {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			if isRelayed && i > 0 {
				// Respect TURN 32 KB/s limiter so ICE keepalives never starve.
				time.Sleep(600 * time.Millisecond)
			}
			start := i * manifestChunkRawSize
			end := start + manifestChunkRawSize
			if end > len(payload) {
				end = len(payload)
			}
			chunk := make([]byte, end-start)
			copy(chunk, payload[start:end])
			if err := s.mesh.SendCtrl(fromPeerID, CtrlMessage{
				Type:         "share_manifest_chunk",
				RoomID:       roomID,
				ShareID:      shareID,
				ManifestHash: manifestHash,
				ChunkIndex:   i,
				TotalChunks:  total,
				Compressed:   true,
				ShareJSON:    chunk,
			}); err != nil {
				log.Printf("[Community/Shares] failed to send manifest %s chunk %d/%d to %s: %v", shareID, i+1, total, fromPeerID, err)
				return
			}
		}
	}()
}

func (s *CommunityService) handleFullManifestChunk(fromPeerID string, msg CtrlMessage) {
	if msg.TotalChunks <= 0 || msg.TotalChunks > manifestMaxChunks || msg.ChunkIndex < 0 || msg.ChunkIndex >= msg.TotalChunks {
		return
	}
	if msg.ShareID == "" || msg.ManifestHash == "" || len(msg.ShareJSON) == 0 {
		return
	}
	if s.transfer != nil && !s.transfer.HasManifestWaiter(msg.ShareID) {
		return
	}
	if msg.RoomID != "" {
		if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, msg.RoomID); !ok {
			return
		}
	}
	key := fromPeerID + ":" + msg.ShareID + ":" + msg.ManifestHash
	joined, compressed, added, complete, err := s.shareManifestRelay().AddChunk(
		key, msg.TotalChunks, msg.ChunkIndex, msg.ShareJSON, msg.Compressed, manifestMaxAsmBytes, 60*time.Second,
	)
	if err != nil {
		return
	}
	if added && s.transfer != nil {
		s.transfer.NotifyManifestProgress(msg.ShareID)
	}
	if !complete {
		return
	}
	fullJSON := joined
	if compressed {
		gz, err := gzip.NewReader(bytes.NewReader(joined))
		if err != nil {
			return
		}
		decompressed, err := io.ReadAll(io.LimitReader(gz, manifestMaxGunzipped))
		_ = gz.Close()
		if err != nil {
			return
		}
		fullJSON = decompressed
	}
	s.handleFullManifestResponse(fromPeerID, CtrlMessage{
		RoomID:       msg.RoomID,
		ShareID:      msg.ShareID,
		ManifestHash: msg.ManifestHash,
		ShareJSON:    fullJSON,
	})
}

func (s *CommunityService) handleFullManifestResponse(fromPeerID string, msg CtrlMessage) {
	var m SharedFolderManifest
	if json.Unmarshal(msg.ShareJSON, &m) != nil {
		return
	}
	if _, _, ok := s.isAuthorizedRoomPeer(fromPeerID, m.RoomID); !ok {
		return
	}
	if err := VerifyShareManifest(&m, true); err != nil {
		return
	}
	existing, _ := s.db.GetCommunityShare(m.ShareID)
	if existing == nil || existing.RoomID != m.RoomID || existing.OwnerPeerID != m.OwnerPeerID || existing.ManifestHash != m.ManifestHash {
		return
	}
	existing.ManifestJSON = string(msg.ShareJSON)
	_ = s.db.UpsertCommunityShare(*existing)
	if s.transfer != nil {
		s.transfer.DeliverManifestResponse(m.ShareID, &m)
	}
}

// FetchFullManifest retrieves and cryptographically verifies the full piece-hash manifest from any online seeder.
func (s *CommunityService) FetchFullManifest(ctx context.Context, roomID, shareID string) (*SharedFolderManifest, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	var m SharedFolderManifest
	if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil && len(m.PieceHashes) == m.PieceCount && (m.PieceCount > 0 || m.TotalBytes == 0) {
		if VerifyShareManifest(&m, true) == nil {
			return &m, nil
		}
	}
	roomRec, _ := s.db.GetCommunityRoom(roomID)
	if roomRec == nil {
		return nil, errors.New("комната не найдена")
	}

	waitCh, progressCh := s.transfer.RegisterManifestWaiter(shareID)
	defer s.transfer.RemoveManifestWaiter(shareID)

	sendReq := func() int {
		peers := s.mesh.ConnectedRoomPeers(roomRec.RendezvousID)
		for _, pid := range peers {
			_ = s.mesh.SendCtrl(pid, CtrlMessage{
				Type:         "share_manifest_req",
				RoomID:       roomID,
				ShareID:      shareID,
				ManifestHash: rec.ManifestHash,
			})
		}
		return len(peers)
	}
	if sendReq() == 0 {
		return nil, errors.New("в комнате нет онлайн-участников")
	}
	resetTimer := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
	}
	idleTimer := time.NewTimer(20 * time.Second)
	defer idleTimer.Stop()
	retryTimer := time.NewTimer(3 * time.Second)
	defer retryTimer.Stop()
	maxTimer := time.NewTimer(120 * time.Second)
	defer maxTimer.Stop()
	for {
		select {
		case got := <-waitCh:
			if got == nil {
				return nil, errors.New("не удалось получить манифест")
			}
			return got, nil
		case <-progressCh:
			resetTimer(idleTimer, 20*time.Second)
			resetTimer(retryTimer, 12*time.Second)
		case <-retryTimer.C:
			sendReq()
			resetTimer(retryTimer, 3*time.Second)
		case <-idleTimer.C:
			return nil, errors.New("таймаут получения манифеста от сидеров")
		case <-maxTimer.C:
			return nil, errors.New("таймаут получения манифеста от сидеров")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
