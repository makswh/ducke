package community

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/signalproto"
	"github.com/zeebo/blake3"
)

type mediaAssembly struct {
	chunks        [][]byte
	totalChunks   int
	received      int
	receivedBytes int
	mimeType      string
	createdAt     time.Time
}

type mediaScope struct {
	public  bool
	rooms   map[string]struct{}
	dmPeers map[string]struct{}
}

const (
	maxMediaInflightEntries = 32
	mediaAssemblyTTL        = 20 * time.Second
	mediaReqWindow          = 10 * time.Second
	maxMediaReqPerWindow    = 20
	maxMediaChunks          = (MaxMediaImageBytes + MediaChunkBytes - 1) / MediaChunkBytes // 256
)

func (s *CommunityService) recordMediaScope(hash string, isPublic bool, roomID, dmPeerID string) {
	if hash == "" {
		return
	}
	s.mediaScopeMu.Lock()
	if s.mediaScopes == nil {
		s.mediaScopes = make(map[string]*mediaScope)
	}
	sc := s.mediaScopes[hash]
	if sc == nil {
		sc = &mediaScope{
			rooms:   make(map[string]struct{}),
			dmPeers: make(map[string]struct{}),
		}
		s.mediaScopes[hash] = sc
	}
	if isPublic {
		sc.public = true
	}
	if roomID != "" {
		sc.rooms[roomID] = struct{}{}
	}
	if dmPeerID != "" {
		sc.dmPeers[dmPeerID] = struct{}{}
	}
	s.mediaScopeMu.Unlock()
}

func (s *CommunityService) allowMediaRequest(peerID string) bool {
	now := time.Now()
	cutoff := now.Add(-mediaReqWindow)
	s.mediaReqMu.Lock()
	defer s.mediaReqMu.Unlock()
	if s.mediaReqTimes == nil {
		s.mediaReqTimes = make(map[string][]time.Time)
	}
	list := s.mediaReqTimes[peerID]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxMediaReqPerWindow {
		s.mediaReqTimes[peerID] = kept
		return false
	}
	s.mediaReqTimes[peerID] = append(kept, now)
	return true
}

func (s *CommunityService) isPeerAuthorizedForMedia(peerID, hash string) bool {
	if peerID == "" || hash == "" {
		return false
	}
	if s.id != nil && peerID == s.id.PeerID {
		return true
	}
	// Populate scope from DB lazily if not yet cached in memory (e.g. after app restart).
	s.mediaScopeMu.RLock()
	sc := s.mediaScopes[hash]
	var pub bool
	var roomIDs []string
	var dmOK bool
	if sc != nil {
		pub = sc.public
		_, dmOK = sc.dmPeers[peerID]
		for rid := range sc.rooms {
			roomIDs = append(roomIDs, rid)
		}
	}
	s.mediaScopeMu.RUnlock()

	if sc == nil && s.db != nil {
		dbPub, dbRooms, dbDMs := s.db.FindMediaScopeForHash(hash)
		if dbPub || len(dbRooms) > 0 || len(dbDMs) > 0 {
			for _, rid := range dbRooms {
				s.recordMediaScope(hash, false, rid, "")
			}
			for _, pid := range dbDMs {
				s.recordMediaScope(hash, false, "", pid)
			}
			if dbPub {
				s.recordMediaScope(hash, true, "", "")
			}
			pub = dbPub
			roomIDs = dbRooms
			for _, pid := range dbDMs {
				if pid == peerID {
					dmOK = true
					break
				}
			}
		}
	}

	if pub || dmOK {
		return true
	}
	if s.db == nil || len(roomIDs) == 0 {
		return false
	}
	for _, rid := range roomIDs {
		roomRec, err := s.db.GetCommunityRoom(rid)
		if err != nil || roomRec == nil {
			continue
		}
		var manifest crypto.RoomManifest
		_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &manifest)
		if manifest.IsBanned(peerID) {
			continue
		}
		if s.mesh == nil || s.mesh.IsPeerInRendezvous(peerID, roomRec.RendezvousID) {
			return true
		}
	}
	return false
}

func (s *CommunityService) pruneMediaCacheIfNeeded() {
	dir := s.mediaDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cacheFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []cacheFile
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, cacheFile{
			path:    filepath.Join(dir, e.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	if total <= MaxMediaCacheBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, f := range files {
		if total <= MaxMediaCacheBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

func (s *CommunityService) mediaDir() string {
	dir := filepath.Join(s.appDataDir, "community_media")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// StoreLocalMedia validates raster image bytes, hashes with BLAKE3, and caches under community_media/.
func (s *CommunityService) StoreLocalMedia(data []byte, maxBytes int) (string, error) {
	if len(data) == 0 {
		return "", errors.New("пустой файл")
	}
	if len(data) > maxBytes {
		return "", fmt.Errorf("файл превышает лимит (%d КБ)", maxBytes/1024)
	}
	if _, err := ValidateSafeImageBytes(data); err != nil {
		return "", err
	}
	sum := blake3.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	path := filepath.Join(s.mediaDir(), hash+".bin")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			return "", err
		}
		go s.pruneMediaCacheIfNeeded()
	}
	return hash, nil
}

// ReadLocalMedia loads a cached media blob by BLAKE3 hash.
func (s *CommunityService) ReadLocalMedia(hash string) ([]byte, error) {
	if !signalproto.IsValidRendezvousID(hash) {
		return nil, errors.New("invalid media hash")
	}
	return os.ReadFile(filepath.Join(s.mediaDir(), hash+".bin"))
}

func (s *CommunityService) prepareChatImageBytes(raw []byte, fileName, roomID, dmPeerID string) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("пустое изображение")
	}
	if len(raw) > MaxMediaImageBytes {
		return "", fmt.Errorf("изображение слишком большое (макс. %d МБ)", MaxMediaImageBytes/(1024*1024))
	}
	data, _, err := SanitizeImageForSend(raw)
	if err != nil {
		return "", err
	}
	hash, err := s.StoreLocalMedia(data, MaxMediaImageBytes)
	if err != nil {
		return "", err
	}
	s.recordMediaScope(hash, false, roomID, dmPeerID)
	name := SanitizeChatFilename(fileName)
	if name == "" {
		name = "image.png"
	}
	att, err := json.Marshal(map[string]any{
		"hash": hash,
		"size": len(data),
		"name": name,
	})
	return string(att), err
}

func (s *CommunityService) prepareChatImage(imagePath, roomID, dmPeerID string) (string, error) {
	raw, err := ReadFileBounded(imagePath, MaxMediaImageBytes)
	if err != nil {
		return "", err
	}
	return s.prepareChatImageBytes(raw, filepath.Base(imagePath), roomID, dmPeerID)
}

func decodeChatImageDataURL(dataURL string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(dataURL)
	comma := strings.IndexByte(trimmed, ',')
	if comma <= 0 {
		return nil, "", errors.New("некорректный формат изображения")
	}
	header := strings.ToLower(trimmed[:comma])
	var ext string
	switch header {
	case "data:image/png;base64":
		ext = "png"
	case "data:image/jpeg;base64", "data:image/jpg;base64":
		ext = "jpg"
	case "data:image/webp;base64":
		ext = "webp"
	case "data:image/gif;base64":
		ext = "gif"
	default:
		return nil, "", errors.New("поддерживаются только изображения PNG, JPEG, WebP и GIF")
	}
	b64 := trimmed[comma+1:]
	if len(b64) == 0 {
		return nil, "", errors.New("пустое изображение")
	}
	if len(b64) > (MaxMediaImageBytes*4/3)+64 {
		return nil, "", fmt.Errorf("изображение слишком большое (макс. %d МБ)", MaxMediaImageBytes/(1024*1024))
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", errors.New("не удалось декодировать изображение")
	}
	if len(raw) == 0 {
		return nil, "", errors.New("пустое изображение")
	}
	if len(raw) > MaxMediaImageBytes {
		return nil, "", fmt.Errorf("изображение слишком большое (макс. %d МБ)", MaxMediaImageBytes/(1024*1024))
	}
	return raw, ext, nil
}

// InspectChatImageFile validates a local image file and returns a bounded data URL preview for staging.
func InspectChatImageFile(filePath string) (*ChatImagePreviewDTO, error) {
	raw, err := ReadFileBounded(filePath, MaxMediaImageBytes)
	if err != nil {
		return nil, err
	}
	mime, err := ValidateSafeImageBytes(raw)
	if err != nil {
		return nil, err
	}
	name := SanitizeChatFilename(filepath.Base(filePath))
	if name == "" {
		name = "image.png"
	}
	return &ChatImagePreviewDTO{
		DataURL:  "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw),
		Name:     name,
		Size:     int64(len(raw)),
		MimeType: mime,
	}, nil
}

func (s *CommunityService) handleIncomingMedia(fromPeerID string, raw []byte) {
	var frame MediaFrame
	if json.Unmarshal(raw, &frame) != nil {
		return
	}
	switch frame.Type {
	case "steam_img_req", "steam_img_chunk", "steam_img_err":
		s.handleIncomingSteamImage(fromPeerID, frame)
		return
	}
	if !signalproto.IsValidRendezvousID(frame.Hash) {
		return
	}
	switch frame.Type {
	case "media_req":
		// Hard-block images/covers over TURN relay connections (strictly direct P2P only).
		if s.mesh.IsRelayed(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "direct_p2p_required"})
			return
		}
		if !s.allowMediaRequest(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "rate_limited"})
			return
		}
		if !s.isPeerAuthorizedForMedia(fromPeerID, frame.Hash) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "unauthorized"})
			return
		}
		data, err := s.ReadLocalMedia(frame.Hash)
		if err != nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "not found"})
			return
		}
		if _, err := ValidateSafeImageBytes(data); err != nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "media_err", Hash: frame.Hash, Error: "invalid media"})
			return
		}
		totalChunks := (len(data) + MediaChunkBytes - 1) / MediaChunkBytes
		for i := 0; i < totalChunks; i++ {
			for wait := 0; wait < 200 && s.mesh.MediaBufferedAmount(fromPeerID) > 1024*1024; wait++ {
				time.Sleep(15 * time.Millisecond)
			}
			start := i * MediaChunkBytes
			end := start + MediaChunkBytes
			if end > len(data) {
				end = len(data)
			}
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{
				Type:       "media_chunk",
				Hash:       frame.Hash,
				TotalSize:  len(data),
				ChunkIndex: i,
				TotalChunk: totalChunks,
				Data:       data[start:end],
			})
		}
	case "media_chunk":
		// Reject unsolicited chunks — only accept hashes actively requested by a waiter.
		s.mediaWaitMu.Lock()
		hasWaiter := len(s.mediaWaiters[frame.Hash]) > 0
		s.mediaWaitMu.Unlock()
		if !hasWaiter {
			return
		}
		if frame.TotalChunk <= 0 || frame.TotalChunk > maxMediaChunks {
			return
		}
		if frame.TotalSize <= 0 || frame.TotalSize > MaxMediaImageBytes {
			return
		}
		if len(frame.Data) == 0 || len(frame.Data) > MediaChunkBytes {
			return
		}
		if frame.ChunkIndex < 0 || frame.ChunkIndex >= frame.TotalChunk {
			return
		}

		now := time.Now()
		s.mediaMu.Lock()
		if s.mediaInflight == nil {
			s.mediaInflight = make(map[string]*mediaAssembly)
		}
		for h, old := range s.mediaInflight {
			if now.Sub(old.createdAt) > mediaAssemblyTTL {
				delete(s.mediaInflight, h)
			}
		}
		asm := s.mediaInflight[frame.Hash]
		if asm == nil {
			if len(s.mediaInflight) >= maxMediaInflightEntries {
				s.mediaMu.Unlock()
				return
			}
			asm = &mediaAssembly{
				chunks:      make([][]byte, frame.TotalChunk),
				totalChunks: frame.TotalChunk,
				mimeType:    frame.MimeType,
				createdAt:   now,
			}
			s.mediaInflight[frame.Hash] = asm
		}
		if asm.totalChunks != frame.TotalChunk {
			s.mediaMu.Unlock()
			return
		}
		var completed []byte
		if asm.chunks[frame.ChunkIndex] == nil {
			if asm.receivedBytes+len(frame.Data) > MaxMediaImageBytes {
				delete(s.mediaInflight, frame.Hash)
				s.mediaMu.Unlock()
				return
			}
			chunkCopy := make([]byte, len(frame.Data))
			copy(chunkCopy, frame.Data)
			asm.chunks[frame.ChunkIndex] = chunkCopy
			asm.received++
			asm.receivedBytes += len(chunkCopy)
			if asm.received == asm.totalChunks {
				completed = make([]byte, 0, asm.receivedBytes)
				for _, c := range asm.chunks {
					completed = append(completed, c...)
				}
				delete(s.mediaInflight, frame.Hash)
			}
		}
		s.mediaMu.Unlock()
		if len(completed) > 0 {
			if _, err := ValidateSafeImageBytes(completed); err != nil {
				return
			}
			sum := blake3.Sum256(completed)
			if hex.EncodeToString(sum[:]) == frame.Hash {
				if _, err := s.StoreLocalMedia(completed, MaxMediaImageBytes); err != nil {
					return
				}
				s.mediaWaitMu.Lock()
				for _, ch := range s.mediaWaiters[frame.Hash] {
					close(ch)
				}
				delete(s.mediaWaiters, frame.Hash)
				delete(s.mediaRemaining, frame.Hash)
				s.mediaWaitMu.Unlock()
			}
		}
	case "media_err":
		// Only wake waiters early if every queried peer reported not found.
		s.mediaWaitMu.Lock()
		if rem, ok := s.mediaRemaining[frame.Hash]; ok {
			rem--
			if rem <= 0 {
				delete(s.mediaRemaining, frame.Hash)
				for _, ch := range s.mediaWaiters[frame.Hash] {
					close(ch)
				}
				delete(s.mediaWaiters, frame.Hash)
			} else {
				s.mediaRemaining[frame.Hash] = rem
			}
		}
		s.mediaWaitMu.Unlock()
	}
}

// FetchMedia ensures a media blob is cached locally by requesting it from online peers if missing.
func (s *CommunityService) FetchMedia(hash string, timeout time.Duration) ([]byte, error) {
	return s.FetchMediaScoped(hash, "", "", timeout)
}

// FetchMediaScoped fetches a media blob strictly from peers authorized for the given scope
// ("dm" -> only targetID, "room" -> only connected members of room targetID).
func (s *CommunityService) FetchMediaScoped(hash, scope, targetID string, timeout time.Duration) ([]byte, error) {
	if data, err := s.ReadLocalMedia(hash); err == nil {
		if _, vErr := ValidateSafeImageBytes(data); vErr != nil {
			return nil, vErr
		}
		return data, nil
	}
	if !signalproto.IsValidRendezvousID(hash) {
		return nil, errors.New("invalid hash")
	}

	var roomRendezvous string
	if scope == "room" && targetID != "" && s.db != nil {
		if roomRec, _ := s.db.GetCommunityRoom(targetID); roomRec != nil {
			roomRendezvous = roomRec.RendezvousID
		}
	}

	var peerIDs []string
	if scope == "dm" && targetID != "" {
		if s.mesh.IsPeerDirectConnected(targetID) {
			peerIDs = append(peerIDs, targetID)
		}
	} else if scope == "room" && roomRendezvous != "" {
		for _, pid := range s.mesh.ConnectedRoomPeers(roomRendezvous) {
			if !s.mesh.IsRelayed(pid) {
				peerIDs = append(peerIDs, pid)
			}
		}
	} else {
		peerIDs = s.mesh.DirectConnectedPeers()
	}
	if len(peerIDs) == 0 {
		return nil, errors.New("no direct P2P peers available for media transfer")
	}

	ch := make(chan struct{})
	s.mediaWaitMu.Lock()
	if s.mediaWaiters == nil {
		s.mediaWaiters = make(map[string][]chan struct{})
	}
	if s.mediaRemaining == nil {
		s.mediaRemaining = make(map[string]int)
	}
	s.mediaWaiters[hash] = append(s.mediaWaiters[hash], ch)
	s.mediaRemaining[hash] = len(peerIDs)
	s.mediaWaitMu.Unlock()

	for _, pid := range peerIDs {
		_ = s.mesh.SendMedia(pid, MediaFrame{Type: "media_req", Hash: hash})
	}
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	select {
	case <-ch:
		return s.ReadLocalMedia(hash)
	case <-time.After(timeout):
		s.mediaWaitMu.Lock()
		waiters := s.mediaWaiters[hash]
		for i, w := range waiters {
			if w == ch {
				s.mediaWaiters[hash] = append(waiters[:i], waiters[i+1:]...)
				break
			}
		}
		if len(s.mediaWaiters[hash]) == 0 {
			delete(s.mediaWaiters, hash)
			delete(s.mediaRemaining, hash)
		}
		s.mediaWaitMu.Unlock()
		return nil, errors.New("media fetch timeout")
	}
}

// mediaState keeps transient reassembly, ACL scope, and rate-limit maps inside CommunityService.
type mediaState struct {
	mediaMu        sync.Mutex
	mediaInflight  map[string]*mediaAssembly
	mediaWaitMu    sync.Mutex
	mediaWaiters   map[string][]chan struct{}
	mediaRemaining map[string]int
	mediaScopeMu   sync.RWMutex
	mediaScopes    map[string]*mediaScope
	mediaReqMu     sync.Mutex
	mediaReqTimes  map[string][]time.Time
}
