package community

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gamevault/pkg/appevents"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"github.com/google/uuid"
)

// StartIndexAndPublishFolder registers a persistent background hashing task and begins indexing immediately.
func (s *CommunityService) StartIndexAndPublishFolder(req CreateShareRequest) (IndexTaskDTO, error) {
	roomRec, err := s.db.GetCommunityRoom(req.RoomID)
	if err != nil || roomRec == nil {
		return IndexTaskDTO{}, errors.New("комната не найдена")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filepath.Base(req.LocalPath)
	}
	cleanRoot, err := filepath.Abs(req.LocalPath)
	if err != nil {
		return IndexTaskDTO{}, err
	}
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return IndexTaskDTO{}, errors.New("указанный путь не является папкой")
	}

	now := time.Now().Unix()
	taskID := uuid.NewString()
	baseCtx := s.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	taskCtx, cancel := context.WithCancel(baseCtx)
	dto := IndexTaskDTO{
		TaskID:    taskID,
		RoomID:    req.RoomID,
		Title:     title,
		LocalPath: cleanRoot,
		Status:    "indexing",
		StartedAt: now,
		UpdatedAt: now,
	}

	s.indexMu.Lock()
	if s.indexTasks == nil {
		s.indexTasks = make(map[string]*managedIndexTask)
	}
	s.indexTasks[taskID] = &managedIndexTask{dto: dto, cancel: cancel}
	s.indexMu.Unlock()

	if s.emit != nil {
		s.emit(appevents.CommunityIndexTasks, req.RoomID)
	}

	go func() {
		defer cancel()
		shareDTO, runErr := s.indexAndPublishFolder(taskCtx, req, taskID)
		s.indexMu.Lock()
		t := s.indexTasks[taskID]
		if t != nil {
			t.dto.SpeedBps = 0
			t.dto.CurrentFile = ""
			t.dto.UpdatedAt = time.Now().Unix()
			if runErr == nil && shareDTO != nil {
				t.dto.Status = "done"
				t.dto.ProgressPercent = 100
				t.dto.ProcessedBytes = shareDTO.TotalBytes
				t.dto.TotalBytes = shareDTO.TotalBytes
				t.dto.ShareID = shareDTO.ShareID
				t.dto.Error = ""
			} else if errors.Is(runErr, context.Canceled) || taskCtx.Err() == context.Canceled {
				t.dto.Status = "cancelled"
				t.dto.Error = ""
			} else {
				t.dto.Status = "error"
				if runErr != nil {
					t.dto.Error = runErr.Error()
				}
			}
		}
		s.indexMu.Unlock()
		if s.emit != nil {
			s.emit(appevents.CommunityIndexTasks, req.RoomID)
		}
	}()

	return dto, nil
}

// GetIndexTasks returns background folder-hashing tasks for roomID (or all rooms if roomID is empty).
func (s *CommunityService) GetIndexTasks(roomID string) []IndexTaskDTO {
	s.indexMu.Lock()
	out := make([]IndexTaskDTO, 0, len(s.indexTasks))
	for _, t := range s.indexTasks {
		if roomID != "" && t.dto.RoomID != roomID {
			continue
		}
		out = append(out, t.dto)
	}
	s.indexMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		iActive := out[i].Status == "indexing"
		jActive := out[j].Status == "indexing"
		if iActive != jActive {
			return iActive
		}
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

// CancelIndexTask cancels an active folder-hashing task by taskID.
func (s *CommunityService) CancelIndexTask(taskID string) error {
	s.indexMu.Lock()
	t := s.indexTasks[taskID]
	if t == nil {
		s.indexMu.Unlock()
		return errors.New("задача не найдена")
	}
	if t.dto.Status != "indexing" {
		s.indexMu.Unlock()
		return nil
	}
	roomID := t.dto.RoomID
	cancel := t.cancel
	t.dto.Status = "cancelled"
	t.dto.SpeedBps = 0
	t.dto.UpdatedAt = time.Now().Unix()
	s.indexMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s.emit != nil {
		s.emit(appevents.CommunityIndexTasks, roomID)
	}
	return nil
}

// ClearFinishedIndexTasks removes completed, cancelled, and failed tasks for roomID.
func (s *CommunityService) ClearFinishedIndexTasks(roomID string) {
	s.indexMu.Lock()
	for id, t := range s.indexTasks {
		if (roomID == "" || t.dto.RoomID == roomID) && t.dto.Status != "indexing" {
			delete(s.indexTasks, id)
		}
	}
	s.indexMu.Unlock()
	if s.emit != nil {
		s.emit(appevents.CommunityIndexTasks, roomID)
	}
}

// IndexAndPublishFolder scans localPath, computes BLAKE3 file & piece hashes, stores metadata, and announces to room.
func (s *CommunityService) IndexAndPublishFolder(ctx context.Context, req CreateShareRequest) (*ShareDTO, error) {
	return s.indexAndPublishFolder(ctx, req, "")
}

func (s *CommunityService) indexAndPublishFolder(ctx context.Context, req CreateShareRequest, taskID string) (*ShareDTO, error) {
	roomRec, err := s.db.GetCommunityRoom(req.RoomID)
	if err != nil || roomRec == nil {
		return nil, errors.New("комната не найдена")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filepath.Base(req.LocalPath)
	}
	cleanRoot, err := filepath.Abs(req.LocalPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return nil, errors.New("указанный путь не является папкой")
	}

	// Collect regular files strictly inside cleanRoot (no escaping symlinks).
	var rawFiles []rawShareFile
	var totalBytes int64
	err = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if name == ".ducke.p2p.state" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(cleanRoot, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		safeRel, err := SanitizeShareRelPath(relSlash)
		if err != nil {
			return err
		}
		rawFiles = append(rawFiles, rawShareFile{absPath: p, relPath: safeRel, size: fi.Size()})
		totalBytes += fi.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(rawFiles) == 0 {
		return nil, errors.New("папка пуста")
	}
	sort.Slice(rawFiles, func(i, j int) bool { return rawFiles[i].relPath < rawFiles[j].relPath })

	// Process custom cover if supplied.
	customCoverHash, err := s.resolveCoverHash(ctx, req.RoomID, req.CustomCoverPath, req.CustomCoverDataURL, req.CustomCoverURL)
	if err != nil {
		return nil, err
	}

	isVideoShare := NormalizeShareCategory(req.Category) == ShareCategoryVideo
	if !isVideoShare {
		for _, rf := range rawFiles {
			if IsStreamableVideoPath(rf.relPath) {
				isVideoShare = true
				break
			}
		}
	}
	pieceSize := choosePieceSizeForShare(totalBytes, isVideoShare)
	if taskID != "" {
		s.indexMu.Lock()
		if t := s.indexTasks[taskID]; t != nil && t.dto.Status == "indexing" {
			t.dto.TotalBytes = totalBytes
			t.dto.UpdatedAt = time.Now().Unix()
		}
		s.indexMu.Unlock()
		if s.emit != nil {
			s.emit(appevents.CommunityIndexTasks, req.RoomID)
		}
	}
	hashStart := time.Now()
	var onProgress func(relPath string, processed int64)
	if s.emit != nil || taskID != "" {
		onProgress = func(relPath string, processed int64) {
			pct := 0.0
			if totalBytes > 0 {
				pct = float64(processed) * 100 / float64(totalBytes)
			}
			elapsed := time.Since(hashStart).Seconds()
			if elapsed < 0.05 {
				elapsed = 0.05
			}
			speedBps := int64(float64(processed) / elapsed)
			if taskID != "" {
				s.indexMu.Lock()
				if t := s.indexTasks[taskID]; t != nil && t.dto.Status == "indexing" {
					t.dto.CurrentFile = relPath
					t.dto.ProcessedBytes = processed
					t.dto.TotalBytes = totalBytes
					t.dto.ProgressPercent = pct
					t.dto.SpeedBps = speedBps
					t.dto.UpdatedAt = time.Now().Unix()
				}
				s.indexMu.Unlock()
			}
			if s.emit != nil {
				s.emit(appevents.CommunityIndexProgress, IndexProgressEvent{
					RoomID:          req.RoomID,
					LocalPath:       cleanRoot,
					Title:           title,
					CurrentFile:     relPath,
					ProcessedBytes:  processed,
					TotalBytes:      totalBytes,
					ProgressPercent: pct,
				})
				if taskID != "" {
					s.emit(appevents.CommunityIndexTasks, req.RoomID)
				}
			}
		}
	}
	files, pieceHashes, err := hashRawFiles(ctx, rawFiles, totalBytes, pieceSize, onProgress)
	if err != nil {
		return nil, err
	}
	if totalBytes == 0 {
		pieceHashes = []string{}
	}

	now := time.Now().Unix()
	manifestHash := computeManifestHash(files, pieceSize, pieceHashes)
	cleanedTags := cleanTags(req.Tags)
	manifest := &SharedFolderManifest{
		ShareID:         uuid.NewString(),
		RoomID:          req.RoomID,
		OwnerPeerID:     s.id.PeerID,
		OwnerPubKey:     base64.StdEncoding.EncodeToString(s.id.SignPub),
		ManifestHash:    manifestHash,
		Title:           title,
		Description:     strings.TrimSpace(req.Description),
		Version:         strings.TrimSpace(req.Version),
		Tags:            cleanedTags,
		Category:        InferShareCategory(req.Category, req.SteamAppID, cleanedTags, files),
		Meta:            CleanShareMeta(req.Meta),
		SteamAppID:      req.SteamAppID,
		CustomCoverHash: customCoverHash,
		TotalBytes:      totalBytes,
		FileCount:       len(files),
		PieceSize:       pieceSize,
		PieceCount:      len(pieceHashes),
		PieceHashes:     pieceHashes,
		Files:           files,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	var previousHash string
	if req.ReplaceShareID != "" {
		prev, _ := s.db.GetCommunityShare(req.ReplaceShareID)
		if prev == nil || prev.RoomID != req.RoomID || prev.OwnerPeerID != s.id.PeerID {
			return nil, errors.New("нет прав на обновление")
		}
		if err := s.archiveQuality(prev); err != nil {
			return nil, err
		}
		previousHash = prev.ManifestHash
		manifest.ShareID = prev.ShareID
		manifest.CreatedAt = prev.CreatedAt
		now = max(now, prev.UpdatedAt+1)
		manifest.UpdatedAt = now
		if req.CustomCoverPath == "" && req.CustomCoverDataURL == "" && req.CustomCoverURL == "" {
			manifest.CustomCoverHash = prev.CustomCoverHash
			customCoverHash = prev.CustomCoverHash
		}
	}
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareManifestSignBytes(manifest)))
	manifest.OwnerMetaSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareMetaSignBytes(manifest)))
	mJSON, _ := json.Marshal(manifest)

	rec := database.CommunityShareRecord{
		ShareID:         manifest.ShareID,
		RoomID:          manifest.RoomID,
		OwnerPeerID:     manifest.OwnerPeerID,
		ManifestHash:    manifest.ManifestHash,
		Title:           manifest.Title,
		Description:     manifest.Description,
		Version:         manifest.Version,
		Tags:            manifest.Tags,
		SteamAppID:      manifest.SteamAppID,
		CustomCoverHash: manifest.CustomCoverHash,
		TotalBytes:      manifest.TotalBytes,
		FileCount:       manifest.FileCount,
		ManifestJSON:    string(mJSON),
		LocalPath:       cleanRoot,
		IsSeeding:       true,
		CreatedAt:       manifest.CreatedAt,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityShare(rec); err != nil {
		return nil, err
	}

	if previousHash != "" && previousHash != manifest.ManifestHash {
		s.unregisterLocalSeederIfUnused(previousHash, manifest.ShareID)
		s.clearRemoteSeedersIfUnused(previousHash)
	}
	if s.transfer != nil {
		s.transfer.RegisterLocalSeeder(manifest, cleanRoot)
	}

	// Broadcast compact manifest announcement to room peers
	compactJSON, _ := json.Marshal(manifest.CompactCopy())
	s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
		Type:         "share_announce",
		RoomID:       req.RoomID,
		ShareID:      manifest.ShareID,
		ManifestHash: manifest.ManifestHash,
		ShareJSON:    compactJSON,
		IsSeeding:    true,
	}, "")

	if req.PostInChat {
		att, _ := json.Marshal(map[string]any{
			"shareId":    manifest.ShareID,
			"title":      manifest.Title,
			"version":    manifest.Version,
			"category":   manifest.Category,
			"meta":       manifest.Meta,
			"totalBytes": manifest.TotalBytes,
			"fileCount":  manifest.FileCount,
			"steamAppId": manifest.SteamAppID,
			"coverHash":  manifest.CustomCoverHash,
		})
		_, _ = s.SendRoomMessage(req.RoomID, "share_card", manifest.Title, "", string(att))
	}

	if s.emit != nil {
		s.emit(appevents.CommunityIndexProgress, IndexProgressEvent{
			RoomID:          req.RoomID,
			LocalPath:       cleanRoot,
			Title:           title,
			ProcessedBytes:  totalBytes,
			TotalBytes:      totalBytes,
			ProgressPercent: 100,
			Done:            true,
		})
		s.emit(appevents.CommunitySharesUpdated, req.RoomID)
	}

	dto := s.shareRecordToDTO(rec)
	return &dto, nil
}

// CheckShareLocalChanges quickly compares file paths and sizes in an owned share's local folder against its manifest.
func (s *CommunityService) CheckShareLocalChanges(shareID string) (*ShareFolderDiffDTO, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return nil, errors.New("только владелец может проверять изменения локальной папки")
	}
	var manifest SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, errors.New("повреждённый манифест раздачи")
	}
	diff := &ShareFolderDiffDTO{
		PrevFiles: len(manifest.Files),
		PrevBytes: manifest.TotalBytes,
	}
	if rec.LocalPath == "" {
		diff.MissingFolder = true
		return diff, nil
	}
	info, err := os.Stat(rec.LocalPath)
	if err != nil || !info.IsDir() {
		diff.MissingFolder = true
		return diff, nil
	}
	prevMap := make(map[string]int64, len(manifest.Files))
	for _, fe := range manifest.Files {
		prevMap[fe.RelPath] = fe.Size
	}
	seen := make(map[string]struct{}, len(manifest.Files))
	_ = filepath.WalkDir(rec.LocalPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.Name() == ".ducke.p2p.state" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(rec.LocalPath, p)
		if err != nil {
			return nil
		}
		safeRel, err := SanitizeShareRelPath(filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		diff.CurrentFiles++
		diff.CurrentBytes += fi.Size()
		seen[safeRel] = struct{}{}
		prevSize, existed := prevMap[safeRel]
		if !existed {
			diff.AddedFiles++
		} else if prevSize != fi.Size() {
			diff.ModifiedFiles++
		}
		return nil
	})
	for rel := range prevMap {
		if _, ok := seen[rel]; !ok {
			diff.RemovedFiles++
		}
	}
	diff.HasChanges = diff.AddedFiles > 0 || diff.RemovedFiles > 0 || diff.ModifiedFiles > 0
	return diff, nil
}

// ReindexSharedFolder starts a background re-indexing job for an owned share while keeping its ShareID and metadata.
func (s *CommunityService) ReindexSharedFolder(roomID, shareID string, postInChat bool) (IndexTaskDTO, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return IndexTaskDTO{}, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return IndexTaskDTO{}, errors.New("только владелец может переиндексировать раздачу")
	}
	if rec.LocalPath == "" {
		return IndexTaskDTO{}, errors.New("локальная папка раздачи не указана")
	}
	if info, err := os.Stat(rec.LocalPath); err != nil || !info.IsDir() {
		return IndexTaskDTO{}, errors.New("локальная папка раздачи недоступна")
	}
	var manifest SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	return s.StartIndexAndPublishFolder(CreateShareRequest{
		ReplaceShareID: shareID,
		RoomID:         roomID,
		LocalPath:      rec.LocalPath,
		Title:          rec.Title,
		Description:    rec.Description,
		Version:        rec.Version,
		Tags:           rec.Tags,
		Category:       manifest.Category,
		Meta:           manifest.Meta,
		SteamAppID:     rec.SteamAppID,
		PostInChat:     postInChat,
	})
}

// UpdateSharedFolder updates editable metadata of an owned share and re-broadcasts.
func (s *CommunityService) UpdateSharedFolder(req UpdateShareRequest) (*ShareDTO, error) {
	rec, err := s.db.GetCommunityShare(req.ShareID)
	if err != nil || rec == nil {
		return nil, errors.New("раздача не найдена")
	}
	if rec.OwnerPeerID != s.id.PeerID {
		return nil, errors.New("редактировать раздачу может только её владелец")
	}
	var manifest SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Title) != "" {
		manifest.Title = strings.TrimSpace(req.Title)
	}
	manifest.Description = strings.TrimSpace(req.Description)
	manifest.Version = strings.TrimSpace(req.Version)
	manifest.Tags = cleanTags(req.Tags)
	if c := NormalizeShareCategory(req.Category); c != "" {
		manifest.Category = c
	} else {
		manifest.Category = InferShareCategory(manifest.Category, req.SteamAppID, manifest.Tags, manifest.Files)
	}
	manifest.Meta = CleanShareMeta(req.Meta)
	manifest.SteamAppID = req.SteamAppID
	if req.ClearCover {
		manifest.CustomCoverHash = ""
	} else if req.CustomCoverPath != "" || req.CustomCoverDataURL != "" || req.CustomCoverURL != "" {
		h, err := s.resolveCoverHash(context.Background(), rec.RoomID, req.CustomCoverPath, req.CustomCoverDataURL, req.CustomCoverURL)
		if err != nil {
			return nil, err
		}
		manifest.CustomCoverHash = h
	}
	manifest.UpdatedAt = max(time.Now().Unix(), manifest.UpdatedAt+1)
	manifest.OwnerSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareManifestSignBytes(&manifest)))
	manifest.OwnerMetaSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareMetaSignBytes(&manifest)))
	mJSON, _ := json.Marshal(&manifest)

	rec.Title = manifest.Title
	rec.Description = manifest.Description
	rec.Version = manifest.Version
	rec.Tags = manifest.Tags
	rec.SteamAppID = manifest.SteamAppID
	rec.CustomCoverHash = manifest.CustomCoverHash
	rec.ManifestJSON = string(mJSON)
	rec.UpdatedAt = manifest.UpdatedAt
	if err := s.db.UpsertCommunityShare(*rec); err != nil {
		return nil, err
	}

	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      manifest.ShareID,
			ManifestHash: manifest.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    rec.IsSeeding && rec.LocalPath != "",
		}, "")
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
	dto := s.shareRecordToDTO(*rec)
	return &dto, nil
}

// SetShareSeeding toggles local seeding for a share and broadcasts the updated seeding state to room peers.
func (s *CommunityService) SetShareSeeding(shareID string, enabled bool) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return errors.New("раздача не найдена")
	}
	var manifest SharedFolderManifest
	haveManifest := json.Unmarshal([]byte(rec.ManifestJSON), &manifest) == nil
	var mPtr *SharedFolderManifest
	if haveManifest {
		mPtr = &manifest
	}
	if enabled {
		switch s.checkLocalShareHealth(rec.LocalPath, mPtr) {
		case shareHealthDriveOffline:
			s.shareHealthState().SetDrivePausedAndResetStrikes(shareID)
			s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)
			return errors.New("диск с папкой временно недоступен — подключите накопитель")
		case shareHealthMissing:
			s.handleMissingLocalShare(*rec, mPtr)
			return errors.New("папка или её файлы были удалены с компьютера")
		}
		s.clearShareHealthState(shareID)
	} else {
		s.shareHealthState().SetDrivePaused(shareID, false)
	}

	if err := s.db.SetShareSeeding(shareID, enabled, ""); err != nil {
		return err
	}
	isSeedingNow := enabled && rec.LocalPath != ""

	if s.transfer != nil {
		if isSeedingNow {
			if haveManifest && len(manifest.PieceHashes) == manifest.PieceCount {
				s.transfer.RegisterLocalSeeder(&manifest, rec.LocalPath)
			} else if full, ferr := s.FetchFullManifest(context.Background(), rec.RoomID, shareID); ferr == nil {
				manifest = *full
				haveManifest = true
				s.transfer.RegisterLocalSeeder(&manifest, rec.LocalPath)
			}
		} else {
			s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)
		}
	}

	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil && haveManifest {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    isSeedingNow,
		}, "")
		if isSeedingNow && s.transfer != nil {
			for _, pid := range s.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
				s.transfer.SendHaveNotification(pid, rec.ManifestHash, manifest.PieceCount)
			}
		}
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
	return nil
}

// owner/moderator, it also records a signed tombstone and broadcasts share_delete to the room.
func (s *CommunityService) DeleteSharedFolder(roomID, shareID string) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil {
		return err
	}
	if rec == nil {
		return nil
	}
	s.clearShareHealthState(shareID)
	s.unregisterLocalSeederIfUnused(rec.ManifestHash, shareID)

	roomRec, _ := s.db.GetCommunityRoom(rec.RoomID)
	var roomManifest crypto.RoomManifest
	if roomRec != nil {
		_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &roomManifest)
	}
	canDeleteForRoom := rec.OwnerPeerID == s.id.PeerID || (roomRec != nil && roomManifest.IsModerator(s.id.PeerID))

	if canDeleteForRoom {
		tomb := &ShareTombstone{
			ShareID:         rec.ShareID,
			RoomID:          rec.RoomID,
			OwnerPeerID:     rec.OwnerPeerID,
			DeletedByPeerID: s.id.PeerID,
			DeletedByPubKey: base64.StdEncoding.EncodeToString(s.id.SignPub),
			DeletedAt:       time.Now().Unix(),
		}
		tomb.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, shareTombstoneSignBytes(tomb)))
		tombJSON, _ := json.Marshal(tomb)
		_ = s.db.UpsertShareTombstone(database.CommunityShareTombstoneRecord{
			ShareID:       tomb.ShareID,
			RoomID:        tomb.RoomID,
			DeletedBy:     tomb.DeletedByPeerID,
			DeletedAt:     tomb.DeletedAt,
			TombstoneJSON: string(tombJSON),
		})
		if err := s.db.DeleteCommunityShare(shareID); err != nil {
			return err
		}
		s.clearRemoteSeedersIfUnused(rec.ManifestHash)
		if roomRec != nil {
			s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
				Type:         "share_delete",
				RoomID:       rec.RoomID,
				ShareID:      rec.ShareID,
				ManifestHash: rec.ManifestHash,
				Tombstone:    tomb,
			}, "")
		}
	} else {
		if rec.IsSeeding && roomRec != nil {
			var m SharedFolderManifest
			if json.Unmarshal([]byte(rec.ManifestJSON), &m) == nil {
				compactJSON, _ := json.Marshal(m.CompactCopy())
				s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
					Type:         "share_announce",
					RoomID:       rec.RoomID,
					ShareID:      rec.ShareID,
					ManifestHash: rec.ManifestHash,
					ShareJSON:    compactJSON,
					IsSeeding:    false,
				}, "")
			}
		}
		if err := s.db.DeleteCommunityShare(shareID); err != nil {
			return err
		}
	}

	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
	return nil
}

func (s *CommunityService) shareRecordToDTO(rec database.CommunityShareRecord) ShareDTO {
	var manifest SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	ownerNick := ""
	if rec.OwnerPeerID == s.id.PeerID {
		ownerNick = s.currentNickname()
	} else if p, _ := s.db.GetCommunityPeer(rec.OwnerPeerID); p != nil {
		ownerNick = p.Nickname
	}
	var seeders []string
	if s.transfer != nil {
		seeders = s.transfer.OnlineSeedersFor(rec.ManifestHash)
	}
	if seeders == nil {
		seeders = []string{}
	}
	var steamCap, steamHdr string
	if rec.SteamAppID > 0 && s.steamService != nil {
		if meta, err := s.db.GetSteamMetadataFromCache(rec.SteamAppID); err == nil && meta != nil {
			steamCap = meta.CapsuleImage
			steamHdr = meta.HeaderImage
		}
	}
	driveOffline := s.isShareDrivePaused(rec.ShareID)
	cat := InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
	return ShareDTO{
		ShareID:         rec.ShareID,
		RoomID:          rec.RoomID,
		OwnerPeerID:     rec.OwnerPeerID,
		OwnerNickname:   ownerNick,
		ManifestHash:    rec.ManifestHash,
		Title:           rec.Title,
		Description:     rec.Description,
		Version:         rec.Version,
		Tags:            rec.Tags,
		Category:        cat,
		Meta:            manifest.Meta,
		SteamAppID:      rec.SteamAppID,
		CustomCoverHash: rec.CustomCoverHash,
		SteamCapsuleURL: steamCap,
		SteamHeaderURL:  steamHdr,
		TotalBytes:      rec.TotalBytes,
		FileCount:       rec.FileCount,
		LocalPath:       rec.LocalPath,
		IsSeeding:       rec.IsSeeding && !driveOffline,
		DriveOffline:    driveOffline,
		IsOwner:         rec.OwnerPeerID == s.id.PeerID,
		OnlineSeeders:   len(seeders),
		SeederPeerIDs:   seeders,
		Files:           manifest.Files,
		CreatedAt:       rec.CreatedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
}

// SearchRoomShares filters a room's shared folders by case-insensitive query (title/description/version/tags) and optional exact tag.
func (s *CommunityService) SearchRoomShares(roomID, query, tag string) ([]ShareDTO, error) {
	all, err := s.GetRoomShares(roomID)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	tFilter := strings.ToLower(strings.TrimSpace(tag))
	out := make([]ShareDTO, 0, len(all))
	for _, item := range all {
		if tFilter != "" {
			matchedTag := false
			for _, t := range item.Tags {
				if strings.ToLower(t) == tFilter {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		if q != "" {
			var metaParts []string
			for _, v := range item.Meta {
				metaParts = append(metaParts, v)
			}
			hay := strings.ToLower(item.Title + " " + item.Description + " " + item.Version + " " + item.Category + " " + strings.Join(item.Tags, " ") + " " + strings.Join(metaParts, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *CommunityService) resolveCoverHash(ctx context.Context, roomID, coverPath, coverDataURL, coverURL string) (string, error) {
	var rawCov []byte
	var err error
	switch {
	case strings.TrimSpace(coverDataURL) != "":
		rawCov, err = DecodeImageDataURL(coverDataURL)
		if err != nil {
			return "", fmt.Errorf("обложка: %w", err)
		}
	case strings.TrimSpace(coverPath) != "":
		rawCov, err = ReadFileBounded(coverPath, maxRawCoverBytes)
		if err != nil {
			return "", fmt.Errorf("не удалось прочитать обложку: %w", err)
		}
	case strings.TrimSpace(coverURL) != "":
		rawCov, err = DownloadCoverFromURL(ctx, coverURL)
		if err != nil {
			return "", fmt.Errorf("обложка: %w", err)
		}
	default:
		return "", nil
	}
	covBytes, err := PrepareCoverBytes(rawCov)
	if err != nil {
		return "", fmt.Errorf("обложка: %w", err)
	}
	h, err := s.StoreLocalMedia(covBytes, MaxCoverImageBytes)
	if err != nil {
		return "", fmt.Errorf("обложка: %w", err)
	}
	s.recordMediaScope(h, false, roomID, "")
	return h, nil
}

// PostShareToChat publishes an existing share's embed card into its room chat.
func (s *CommunityService) PostShareToChat(roomID, shareID string) error {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return errors.New("раздача не найдена")
	}
	dto := s.shareRecordToDTO(*rec)
	att, _ := json.Marshal(map[string]any{
		"shareId":    dto.ShareID,
		"title":      dto.Title,
		"version":    dto.Version,
		"category":   dto.Category,
		"meta":       dto.Meta,
		"totalBytes": dto.TotalBytes,
		"fileCount":  dto.FileCount,
		"steamAppId": dto.SteamAppID,
		"coverHash":  dto.CustomCoverHash,
	})
	_, err = s.SendRoomMessage(roomID, "share_card", dto.Title, "", string(att))
	return err
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{})
	for _, t := range tags {
		v := strings.TrimSpace(t)
		if v == "" || len([]rune(v)) > 24 || strings.Contains(v, ",") || strings.Contains(v, "\n") {
			continue
		}
		if _, dup := seen[strings.ToLower(v)]; dup {
			continue
		}
		seen[strings.ToLower(v)] = struct{}{}
		out = append(out, v)
		if len(out) >= 8 {
			break
		}
	}
	return out
}
