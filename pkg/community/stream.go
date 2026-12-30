package community

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxStreamSessions = 32

func isAllowedStreamOrigin(origin string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "wails":
		return host == "wails"
	case "http", "https":
		return host == "wails.localhost" || host == "127.0.0.1" || host == "localhost"
	default:
		return false
	}
}

func validateStreamRequestSecurity(w http.ResponseWriter, r *http.Request, expectedHost string) bool {
	if expectedHost != "" && r.Host != "" && !strings.EqualFold(r.Host, expectedHost) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if !isAllowedStreamOrigin(origin) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return false
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	return true
}

func safeJoinUnderDir(baseDir, relPath string) (string, bool) {
	if baseDir == "" {
		return "", false
	}
	cleanRel, err := SanitizeShareRelPath(relPath)
	if err != nil {
		return "", false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	absFull, err := filepath.Abs(filepath.Join(absBase, filepath.FromSlash(cleanRel)))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absBase, absFull)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	return absFull, true
}

// StreamFileDTO describes a playable video file inside a community share.
type StreamFileDTO struct {
	RelPath string `json:"relPath"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
}

// StreamSubtitleDTO describes an external subtitle track served as WebVTT over loopback.
type StreamSubtitleDTO struct {
	Label   string `json:"label"`
	RelPath string `json:"relPath"`
	URL     string `json:"url"`
}

// StreamSessionDTO contains the loopback HTTP stream URL and playlist info for the player.
type StreamSessionDTO struct {
	Token      string              `json:"token"`
	ShareID    string              `json:"shareId"`
	RoomID     string              `json:"roomId"`
	Title      string              `json:"title"`
	RelPath    string              `json:"relPath"`
	FileName   string              `json:"fileName"`
	StreamURL  string              `json:"streamUrl"`
	MimeType   string              `json:"mimeType"`
	FileSize   int64               `json:"fileSize"`
	IsLocal    bool                `json:"isLocal"`
	StreamOnly bool                `json:"streamOnly,omitempty"`
	DownloadID string              `json:"downloadId,omitempty"`
	Videos     []StreamFileDTO     `json:"videos"`
	Subtitles  []StreamSubtitleDTO `json:"subtitles"`
}

type streamSubtitleRef struct {
	label     string
	relPath   string
	fileIdx   int
	fileEntry ShareFileEntry
	startOff  int64
}

type streamSession struct {
	token            string
	shareID          string
	roomID           string
	manifest         *SharedFolderManifest
	offsets          []int64
	videoIdx         int
	videoEntry       ShareFileEntry
	videoStartOff    int64
	fallbackLocalDir string
	subtitles        []streamSubtitleRef
	lastAccess       time.Time
	mu               sync.Mutex
}

// StreamServer serves community share videos & WebVTT subtitles over 127.0.0.1 with HTTP Range support.
type StreamServer struct {
	svc *CommunityService

	startOnce sync.Once
	startErr  error
	baseURL   string
	server    *http.Server
	listener  net.Listener

	mu       sync.RWMutex
	sessions map[string]*streamSession
	stopCh   chan struct{}
	closed   bool
}

var (
	videoExts = map[string]string{
		".mp4":  "video/mp4",
		".m4v":  "video/mp4",
		".webm": "video/webm",
		".mkv":  "video/x-matroska",
		".mov":  "video/quicktime",
		".avi":  "video/x-msvideo",
		".ogv":  "video/ogg",
	}
	subExts = map[string]bool{
		".srt": true,
		".vtt": true,
	}
	srtTimeRe = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})`)
	numSegRe  = regexp.MustCompile(`(\d+|\D+)`)
)

// IsStreamableVideoPath reports whether relPath has a supported video extension.
func IsStreamableVideoPath(relPath string) bool {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(relPath, "\\", "/")))
	_, ok := videoExts[ext]
	return ok
}

// VideoMimeType returns the HTTP Content-Type for a video filename.
func VideoMimeType(relPath string) string {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(relPath, "\\", "/")))
	if mime, ok := videoExts[ext]; ok {
		return mime
	}
	return "application/octet-stream"
}

func naturalLess(a, b string) bool {
	pa := numSegRe.FindAllString(strings.ToLower(a), -1)
	pb := numSegRe.FindAllString(strings.ToLower(b), -1)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, erra := strconv.ParseInt(pa[i], 10, 64)
		nb, errb := strconv.ParseInt(pb[i], 10, 64)
		if erra == nil && errb == nil {
			if na != nb {
				return na < nb
			}
			continue
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}

// ListShareVideos returns all video files from a share manifest, naturally sorted for episode playlists.
func ListShareVideos(files []ShareFileEntry) []StreamFileDTO {
	out := make([]StreamFileDTO, 0)
	for _, f := range files {
		if !IsStreamableVideoPath(f.RelPath) {
			continue
		}
		out = append(out, StreamFileDTO{
			RelPath: f.RelPath,
			Name:    path.Base(strings.ReplaceAll(f.RelPath, "\\", "/")),
			Size:    f.Size,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return naturalLess(out[i].RelPath, out[j].RelPath)
	})
	return out
}

// PickDefaultVideo selects the main movie (skipping tiny sample clips) or the first episode.
func PickDefaultVideo(videos []StreamFileDTO) StreamFileDTO {
	if len(videos) == 0 {
		return StreamFileDTO{}
	}
	if len(videos) == 1 {
		return videos[0]
	}
	var nonSample []StreamFileDTO
	for _, v := range videos {
		lower := strings.ToLower(v.Name)
		if strings.Contains(lower, "sample") && v.Size < 250*1024*1024 {
			continue
		}
		nonSample = append(nonSample, v)
	}
	if len(nonSample) > 0 {
		return nonSample[0]
	}
	return videos[0]
}

// ConvertSRTToWebVTT converts raw SRT subtitle bytes into valid WebVTT bytes.
func ConvertSRTToWebVTT(raw []byte) []byte {
	// Strip UTF-8 BOM if present
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if strings.HasPrefix(strings.TrimLeft(text, " \t\n"), "WEBVTT") {
		return []byte(text)
	}
	text = srtTimeRe.ReplaceAllString(text, "$1.$2")
	return []byte("WEBVTT\n\n" + strings.TrimSpace(text) + "\n")
}

func newStreamServer(svc *CommunityService) *StreamServer {
	return &StreamServer{
		svc:      svc,
		sessions: make(map[string]*streamSession),
		stopCh:   make(chan struct{}),
	}
}

func (ss *StreamServer) ensureStarted() error {
	ss.startOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			ss.startErr = fmt.Errorf("не удалось запустить локальный стриминг-сервер: %w", err)
			return
		}
		mux := http.NewServeMux()
		mux.HandleFunc("/stream/", ss.handleStream)
		mux.HandleFunc("/sub/", ss.handleSubtitle)

		srv := &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
		}
		ss.listener = ln
		ss.server = srv
		ss.baseURL = "http://" + ln.Addr().String()

		go func() {
			_ = srv.Serve(ln)
		}()
		go ss.sweepLoop()
	})
	return ss.startErr
}

func (ss *StreamServer) sweepLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ss.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-30 * time.Minute)
			var checkHashes []string
			ss.mu.Lock()
			for tok, sess := range ss.sessions {
				sess.mu.Lock()
				stale := sess.lastAccess.Before(cutoff)
				sess.mu.Unlock()
				if stale {
					if sess.manifest != nil && sess.manifest.ManifestHash != "" {
						checkHashes = append(checkHashes, sess.manifest.ManifestHash)
					}
					delete(ss.sessions, tok)
				}
			}
			var stopHashes []string
			for _, mh := range checkHashes {
				stillUsed := false
				for _, existing := range ss.sessions {
					if existing.manifest != nil && existing.manifest.ManifestHash == mh {
						stillUsed = true
						break
					}
				}
				if !stillUsed {
					stopHashes = append(stopHashes, mh)
				}
			}
			ss.mu.Unlock()
			if ss.svc != nil && ss.svc.transfer != nil {
				for _, mh := range stopHashes {
					ss.svc.transfer.StopStreamJob(mh)
				}
			}
		}
	}
}

// Close shuts down the loopback streaming server and clears all active sessions.
func (ss *StreamServer) Close() {
	if ss == nil {
		return
	}
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		return
	}
	ss.closed = true
	close(ss.stopCh)
	var stopHashes []string
	for _, sess := range ss.sessions {
		if sess.manifest != nil && sess.manifest.ManifestHash != "" {
			stopHashes = append(stopHashes, sess.manifest.ManifestHash)
		}
	}
	clear(ss.sessions)
	srv := ss.server
	ss.mu.Unlock()
	if ss.svc != nil && ss.svc.transfer != nil {
		for _, mh := range stopHashes {
			ss.svc.transfer.StopStreamJob(mh)
		}
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

func (ss *StreamServer) removeSession(token string) {
	if ss == nil || token == "" {
		return
	}
	var stopHash string
	ss.mu.Lock()
	removed := ss.sessions[token]
	delete(ss.sessions, token)
	if removed != nil && removed.manifest != nil && removed.manifest.ManifestHash != "" {
		mh := removed.manifest.ManifestHash
		stillUsed := false
		for _, existing := range ss.sessions {
			if existing.manifest != nil && existing.manifest.ManifestHash == mh {
				stillUsed = true
				break
			}
		}
		if !stillUsed {
			stopHash = mh
		}
	}
	ss.mu.Unlock()
	if stopHash != "" && ss.svc != nil && ss.svc.transfer != nil {
		ss.svc.transfer.StopStreamJob(stopHash)
	}
}

func (ss *StreamServer) getSession(token string) *streamSession {
	if token == "" || len(token) > 64 {
		return nil
	}
	ss.mu.RLock()
	sess := ss.sessions[token]
	ss.mu.RUnlock()
	if sess != nil {
		sess.mu.Lock()
		sess.lastAccess = time.Now()
		sess.mu.Unlock()
	}
	return sess
}

func (ss *StreamServer) expectedHost() string {
	if ss.listener == nil {
		return ""
	}
	return ss.listener.Addr().String()
}

func (ss *StreamServer) handleStream(w http.ResponseWriter, r *http.Request) {
	if !validateStreamRequestSecurity(w, r, ss.expectedHost()) {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/stream/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) < 1 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	sess := ss.getSession(parts[0])
	if sess == nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", VideoMimeType(sess.videoEntry.RelPath))
	w.Header().Set("Cache-Control", "no-store")

	reader := &p2pFileReader{
		ctx:               r.Context(),
		svc:               ss.svc,
		te:                ss.svc.transfer,
		roomID:            sess.roomID,
		shareID:           sess.shareID,
		manifest:          sess.manifest,
		offsets:           sess.offsets,
		fileIdx:           sess.videoIdx,
		fileEntry:         sess.videoEntry,
		fileStartOffset:   sess.videoStartOff,
		fallbackLocalDir:  sess.fallbackLocalDir,
		lastPrefetchPiece: -1,
	}

	http.ServeContent(w, r, path.Base(sess.videoEntry.RelPath), time.Time{}, reader)
}

func (ss *StreamServer) handleSubtitle(w http.ResponseWriter, r *http.Request) {
	if !validateStreamRequestSecurity(w, r, ss.expectedHost()) {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/sub/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) != 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	sess := ss.getSession(parts[0])
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	idxStr := strings.TrimSuffix(parts[1], ".vtt")
	idx, err := strconv.Atoi(idxStr)
	if err != nil || idx < 0 || idx >= len(sess.subtitles) {
		http.NotFound(w, r)
		return
	}
	sub := sess.subtitles[idx]

	reader := &p2pFileReader{
		ctx:               r.Context(),
		svc:               ss.svc,
		te:                ss.svc.transfer,
		roomID:            sess.roomID,
		shareID:           sess.shareID,
		manifest:          sess.manifest,
		offsets:           sess.offsets,
		fileIdx:           sub.fileIdx,
		fileEntry:         sub.fileEntry,
		fileStartOffset:   sub.startOff,
		fallbackLocalDir:  sess.fallbackLocalDir,
		lastPrefetchPiece: -1,
	}
	data, err := io.ReadAll(io.LimitReader(reader, 8<<20))
	if err != nil {
		http.Error(w, "subtitle unavailable", http.StatusBadGateway)
		return
	}
	vtt := ConvertSRTToWebVTT(data)
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(vtt)
	}
}

func (s *CommunityService) ensureStreamServer() *StreamServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streamServer == nil {
		s.streamServer = newStreamServer(s)
	}
	return s.streamServer
}

// StartVideoStream creates a loopback HTTP Range streaming session for a video file inside a community share.
func (s *CommunityService) StartVideoStream(ctx context.Context, roomID, shareID, relPath, downloadID, fallbackLocalDir string) (*StreamSessionDTO, error) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return nil, errors.New("раздача не найдена")
	}

	var manifest SharedFolderManifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, errors.New("некорректный манифест раздачи")
	}
	if len(manifest.Files) == 0 || (downloadID == "" && len(manifest.PieceHashes) != manifest.PieceCount) {
		full, ferr := s.FetchFullManifest(ctx, roomID, shareID)
		if ferr != nil {
			return nil, ferr
		}
		manifest = *full
	}

	videos := ListShareVideos(manifest.Files)
	if len(videos) == 0 {
		return nil, errors.New("в этой раздаче нет видеофайлов")
	}

	chosen := PickDefaultVideo(videos)
	if strings.TrimSpace(relPath) != "" {
		want := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
		for _, v := range videos {
			if v.RelPath == want {
				chosen = v
				break
			}
		}
	}

	offsets := computeFileOffsets(manifest.Files)
	videoIdx := -1
	for i, f := range manifest.Files {
		if f.RelPath == chosen.RelPath {
			videoIdx = i
			break
		}
	}
	if videoIdx < 0 {
		return nil, errors.New("выбранный видеофайл не найден в манифесте")
	}
	videoEntry := manifest.Files[videoIdx]
	if _, err := SanitizeShareRelPath(videoEntry.RelPath); err != nil {
		return nil, errors.New("недопустимый путь видеофайла в манифесте")
	}
	videoStartOff := offsets[videoIdx]

	// Discover external subtitles (.srt/.vtt) in the share.
	// Prefer exact video-stem matches so multi-episode folders never attach Episode 1 subtitles to Episode 10.
	videoDir := path.Dir(videoEntry.RelPath)
	videoStem := strings.ToLower(strings.TrimSuffix(path.Base(videoEntry.RelPath), path.Ext(videoEntry.RelPath)))
	var matchedSubs []streamSubtitleRef
	var dirSubs []streamSubtitleRef
	for i, f := range manifest.Files {
		ext := strings.ToLower(path.Ext(f.RelPath))
		if !subExts[ext] || f.Size <= 0 || f.Size > 8<<20 {
			continue
		}
		if _, err := SanitizeShareRelPath(f.RelPath); err != nil {
			continue
		}
		subDir := path.Dir(f.RelPath)
		subBase := strings.ToLower(strings.TrimSuffix(path.Base(f.RelPath), ext))
		isStemMatch := subBase == videoStem ||
			strings.HasPrefix(subBase, videoStem+".") ||
			strings.HasPrefix(subBase, videoStem+"_") ||
			strings.HasPrefix(subBase, videoStem+" ") ||
			strings.HasPrefix(subBase, videoStem+"-")
		if subDir != videoDir && !isStemMatch {
			continue
		}
		label := strings.TrimSuffix(path.Base(f.RelPath), ext)
		if strings.HasPrefix(subBase, videoStem+".") {
			suffix := strings.TrimSpace(path.Base(f.RelPath)[len(videoStem)+1:])
			suffix = strings.TrimSuffix(suffix, path.Ext(suffix))
			if suffix != "" {
				label = strings.ToUpper(suffix)
			}
		}
		ref := streamSubtitleRef{
			label:     label,
			relPath:   f.RelPath,
			fileIdx:   i,
			fileEntry: f,
			startOff:  offsets[i],
		}
		if isStemMatch {
			matchedSubs = append(matchedSubs, ref)
		} else if len(videos) == 1 || subDir == videoDir {
			dirSubs = append(dirSubs, ref)
		}
	}
	subs := matchedSubs
	if len(subs) == 0 && len(videos) == 1 {
		subs = dirSubs
	}

	ss := s.ensureStreamServer()
	if err := ss.ensureStarted(); err != nil {
		return nil, err
	}

	var tokBuf [16]byte
	if _, err := rand.Read(tokBuf[:]); err != nil {
		return nil, fmt.Errorf("не удалось сгенерировать токен потока: %w", err)
	}
	token := hex.EncodeToString(tokBuf[:])

	sess := &streamSession{
		token:            token,
		shareID:          shareID,
		roomID:           roomID,
		manifest:         &manifest,
		offsets:          offsets,
		videoIdx:         videoIdx,
		videoEntry:       videoEntry,
		videoStartOff:    videoStartOff,
		fallbackLocalDir: fallbackLocalDir,
		subtitles:        subs,
		lastAccess:       time.Now(),
	}

	ss.mu.Lock()
	for len(ss.sessions) >= maxStreamSessions {
		var oldestTok string
		var oldestAt time.Time
		for tok, existing := range ss.sessions {
			existing.mu.Lock()
			at := existing.lastAccess
			existing.mu.Unlock()
			if oldestTok == "" || at.Before(oldestAt) {
				oldestTok = tok
				oldestAt = at
			}
		}
		if oldestTok == "" {
			break
		}
		delete(ss.sessions, oldestTok)
	}
	ss.sessions[token] = sess
	ss.mu.Unlock()

	isLocal := false
	if rec.LocalPath != "" {
		if full, ok := safeJoinUnderDir(rec.LocalPath, videoEntry.RelPath); ok {
			if _, statErr := os.Stat(full); statErr == nil {
				isLocal = true
			}
		}
	}

	// Pre-prioritize head + tail (MP4 moov / MKV Cues) + subtitle pieces for fast playback start.
	// When no disk download is running (downloadID == ""), start a pure RAM-only LRU stream job.
	streamOnly := false
	if !isLocal && manifest.PieceSize > 0 && manifest.PieceCount > 0 && s.transfer != nil {
		job := s.transfer.ActiveJob(manifest.ManifestHash)
		if job == nil && downloadID == "" {
			if s.mesh != nil {
				s.mesh.RefreshConnectionTypes()
				allSeeders := s.transfer.OnlineSeedersFor(manifest.ManifestHash)
				directCount, relayedCount := 0, 0
				for _, pid := range allSeeders {
					if s.id != nil && pid == s.id.PeerID {
						continue
					}
					if s.mesh.IsRelayed(pid) {
						relayedCount++
					} else {
						directCount++
					}
				}
				if relayedCount > 0 && directCount == 0 {
					ss.removeSession(token)
					return nil, errors.New("прямое P2P-соединение с сидером недоступно (подключение через TURN-релей; передача видео через сервер запрещена)")
				}
			}
			var jErr error
			job, jErr = s.transfer.EnsureStreamJob(roomID, shareID, &manifest)
			if jErr != nil {
				ss.removeSession(token)
				return nil, jErr
			}
			streamOnly = true
		} else if job != nil && job.IsStreamOnly() {
			streamOnly = true
		}

		firstPiece := int(videoStartOff / manifest.PieceSize)
		lastByte := videoStartOff + max(int64(0), videoEntry.Size-1)
		lastPiece := int(lastByte / manifest.PieceSize)
		maxPrio := 8
		if streamOnly {
			capBytes := streamOnlyCacheBytes()
			if job != nil && job.cacheCapBytes > 0 {
				capBytes = job.cacheCapBytes
			}
			half := int(capBytes/manifest.PieceSize) / 2
			if half < 2 {
				half = 2
			}
			if half < maxPrio {
				maxPrio = half
			}
		}
		prio := make([]int, 0, maxPrio+len(subs))
		prio = append(prio, firstPiece)
		if lastPiece > firstPiece && len(prio) < maxPrio {
			prio = append(prio, lastPiece)
		}
		for i := 1; i <= 4 && firstPiece+i < lastPiece && len(prio) < maxPrio; i++ {
			prio = append(prio, firstPiece+i)
		}
		for _, sub := range subs {
			sp := int(sub.startOff / manifest.PieceSize)
			prio = append(prio, sp)
		}
		if job != nil {
			job.requestPriority(prio)
		} else {
			go func(mh string, p []int) {
				deadline := time.Now().Add(10 * time.Second)
				for time.Now().Before(deadline) {
					if j := s.transfer.ActiveJob(mh); j != nil {
						j.requestPriority(p)
						return
					}
					time.Sleep(150 * time.Millisecond)
				}
			}(manifest.ManifestHash, prio)
		}
	}

	subDTOs := make([]StreamSubtitleDTO, len(subs))
	for i, sub := range subs {
		subDTOs[i] = StreamSubtitleDTO{
			Label:   sub.label,
			RelPath: sub.relPath,
			URL:     fmt.Sprintf("%s/sub/%s/%d.vtt", ss.baseURL, token, i),
		}
	}

	fileName := SanitizeChatFilename(path.Base(videoEntry.RelPath))
	ext := strings.ToLower(path.Ext(videoEntry.RelPath))
	if _, ok := videoExts[ext]; !ok {
		ext = ".bin"
	}
	streamURL := fmt.Sprintf("%s/stream/%s/video%s", ss.baseURL, token, ext)

	return &StreamSessionDTO{
		Token:      token,
		ShareID:    shareID,
		RoomID:     roomID,
		Title:      rec.Title,
		RelPath:    videoEntry.RelPath,
		FileName:   fileName,
		StreamURL:  streamURL,
		MimeType:   VideoMimeType(videoEntry.RelPath),
		FileSize:   videoEntry.Size,
		IsLocal:    isLocal,
		StreamOnly: streamOnly,
		DownloadID: downloadID,
		Videos:     videos,
		Subtitles:  subDTOs,
	}, nil
}

// StopVideoStream closes a streaming session by token.
func (s *CommunityService) StopVideoStream(token string) {
	s.mu.Lock()
	ss := s.streamServer
	s.mu.Unlock()
	if ss != nil {
		ss.removeSession(token)
	}
}

type p2pFileReader struct {
	ctx               context.Context
	svc               *CommunityService
	te                *TransferEngine
	roomID            string
	shareID           string
	manifest          *SharedFolderManifest
	offsets           []int64
	fileIdx           int
	fileEntry         ShareFileEntry
	fileStartOffset   int64
	fallbackLocalDir  string
	pos               int64
	lastPrefetchPiece int
}

func (r *p2pFileReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = r.fileEntry.Size + offset
	default:
		return r.pos, errors.New("invalid whence")
	}
	if next < 0 {
		return r.pos, errors.New("negative position")
	}
	if next > r.fileEntry.Size {
		next = r.fileEntry.Size
	}
	r.pos = next
	return r.pos, nil
}

func (r *p2pFileReader) resolveLocalFilePath() string {
	if r.svc != nil && r.svc.db != nil {
		if rec, err := r.svc.db.GetCommunityShare(r.shareID); err == nil && rec != nil && rec.LocalPath != "" {
			if p, ok := safeJoinUnderDir(rec.LocalPath, r.fileEntry.RelPath); ok {
				if _, statErr := os.Stat(p); statErr == nil {
					return p
				}
			}
		}
		// Never treat an unverified partial download in fallbackLocalDir as a finished local file.
		return ""
	}
	if r.fallbackLocalDir != "" {
		if p, ok := safeJoinUnderDir(r.fallbackLocalDir, r.fileEntry.RelPath); ok {
			if _, statErr := os.Stat(p); statErr == nil {
				return p
			}
		}
	}
	return ""
}

func (r *p2pFileReader) readAtPath(fullPath string, buf []byte) (int, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n, err := f.ReadAt(buf, r.pos)
	r.pos += int64(n)
	if err == io.EOF && r.pos < r.fileEntry.Size {
		return n, nil
	}
	return n, err
}

func (r *p2pFileReader) Read(p []byte) (int, error) {
	if r.pos >= r.fileEntry.Size {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	rem := r.fileEntry.Size - r.pos
	toRead := int64(len(p))
	if toRead > rem {
		toRead = rem
	}

	// Fast path: if the share is already fully downloaded/seeded on disk, read directly.
	var job *activeSwarmJob
	if r.te != nil {
		job = r.te.ActiveJob(r.manifest.ManifestHash)
	}
	if job == nil {
		if lp := r.resolveLocalFilePath(); lp != "" {
			return r.readAtPath(lp, p[:toRead])
		}
		if r.te != nil && r.roomID != "" && r.manifest.PieceSize > 0 && r.manifest.PieceCount > 0 {
			if streamJob, jErr := r.te.EnsureStreamJob(r.roomID, r.shareID, r.manifest); jErr == nil && streamJob != nil {
				job = streamJob
			}
		}
	}
	if job == nil {
		// Wait briefly for a freshly queued progressive download job to start.
		deadline := time.Now().Add(30 * time.Second)
		for job == nil && time.Now().Before(deadline) {
			select {
			case <-r.ctx.Done():
				return 0, r.ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
			if r.te != nil {
				job = r.te.ActiveJob(r.manifest.ManifestHash)
			}
			if job == nil {
				if lp := r.resolveLocalFilePath(); lp != "" {
					return r.readAtPath(lp, p[:toRead])
				}
			}
		}
		if job == nil {
			return 0, io.ErrUnexpectedEOF
		}
	}

	pieceSize := r.manifest.PieceSize
	if pieceSize <= 0 {
		return 0, errors.New("invalid piece size")
	}
	globalPos := r.fileStartOffset + r.pos
	pieceIdx := int(globalPos / pieceSize)
	firstFilePiece := int(r.fileStartOffset / pieceSize)
	lastFileByte := r.fileStartOffset + max(int64(0), r.fileEntry.Size-1)
	lastFilePiece := int(lastFileByte / pieceSize)

	for attempt := 0; attempt < 6; attempt++ {
		if r.te != nil {
			if cur := r.te.ActiveJob(r.manifest.ManifestHash); cur != nil && cur != job {
				job = cur
				r.lastPrefetchPiece = -1
			}
		}
		// Prioritize current piece + lookahead pieces inside this file.
		lookahead := 6
		if pieceSize > 2*1024*1024 {
			lookahead = 3
		} else if pieceSize > 1024*1024 {
			lookahead = 5
		}
		if job.IsStreamOnly() {
			capBytes := job.cacheCapBytes
			if capBytes <= 0 {
				capBytes = streamOnlyCacheBytes()
			}
			maxAhead := int(capBytes/pieceSize)/2 - 1
			if maxAhead < 1 {
				maxAhead = 1
			}
			if lookahead > maxAhead {
				lookahead = maxAhead
			}
		}
		buildPrio := func() []int {
			prio := make([]int, 0, lookahead+3)
			for i := 0; i <= lookahead && pieceIdx+i <= lastFilePiece; i++ {
				prio = append(prio, pieceIdx+i)
			}
			// Preserve MKV Cues / MP4 moov tail prefetch during initial head read.
			if pieceIdx == firstFilePiece && lastFilePiece > firstFilePiece && !job.isPieceReady(lastFilePiece) {
				if lastFilePiece > firstFilePiece+lookahead {
					prio = append(prio, lastFilePiece)
				}
				if lastFilePiece-1 > firstFilePiece+lookahead && !job.isPieceReady(lastFilePiece-1) {
					prio = append(prio, lastFilePiece-1)
				}
			}
			return prio
		}
		if !job.isPieceReady(pieceIdx) || pieceIdx != r.lastPrefetchPiece {
			r.lastPrefetchPiece = pieceIdx
			job.requestPriority(buildPrio())
		}

		if !job.isPieceReady(pieceIdx) {
			ready := false
			var err error
			for waitTry := 0; waitTry < 10; waitTry++ {
				waitCtx, waitCancel := context.WithTimeout(r.ctx, 6*time.Second)
				ready, err = job.waitForPiece(waitCtx, pieceIdx)
				waitCancel()
				if err == nil || r.ctx.Err() != nil {
					break
				}
				if !errors.Is(err, context.DeadlineExceeded) {
					break
				}
				if cur := r.te.ActiveJob(r.manifest.ManifestHash); cur != nil && cur != job {
					break
				}
				job.requestPriority(buildPrio())
			}
			if err != nil {
				if lp := r.resolveLocalFilePath(); lp != "" {
					return r.readAtPath(lp, p[:toRead])
				}
				if r.ctx.Err() == nil && r.te != nil {
					if cur := r.te.ActiveJob(r.manifest.ManifestHash); cur != nil && cur != job {
						job = cur
						r.lastPrefetchPiece = -1
						continue
					}
					if r.te.ActiveJob(r.manifest.ManifestHash) == nil && r.roomID != "" && r.manifest.PieceSize > 0 && r.manifest.PieceCount > 0 {
						if streamJob, jErr := r.te.EnsureStreamJob(r.roomID, r.shareID, r.manifest); jErr == nil && streamJob != nil {
							job = streamJob
							r.lastPrefetchPiece = -1
							continue
						}
					}
				}
				return 0, err
			}
			if !ready {
				if lp := r.resolveLocalFilePath(); lp != "" {
					return r.readAtPath(lp, p[:toRead])
				}
				if r.ctx.Err() == nil && r.te != nil {
					if cur := r.te.ActiveJob(r.manifest.ManifestHash); cur != nil && cur != job {
						job = cur
						r.lastPrefetchPiece = -1
						continue
					}
					if r.te.ActiveJob(r.manifest.ManifestHash) == nil && r.roomID != "" && r.manifest.PieceSize > 0 && r.manifest.PieceCount > 0 {
						if streamJob, jErr := r.te.EnsureStreamJob(r.roomID, r.shareID, r.manifest); jErr == nil && streamJob != nil {
							job = streamJob
							r.lastPrefetchPiece = -1
							continue
						}
					}
				}
				return 0, io.ErrUnexpectedEOF
			}
		}

		// Clamp read to the end of the verified piece so we never read unverified trailing bytes.
		pieceEndGlobal := int64(pieceIdx+1) * pieceSize
		pieceRem := pieceEndGlobal - globalPos
		readLen := toRead
		if pieceRem > 0 && readLen > pieceRem {
			readLen = pieceRem
		}

		offsetInPiece := int(globalPos - int64(pieceIdx)*pieceSize)
		if n, ok := job.readMemPiece(pieceIdx, offsetInPiece, p[:readLen]); ok {
			r.pos += int64(n)
			return n, nil
		}
		// Piece may have been evicted from memPieces between isPieceReady and readMemPiece.
		if job.IsStreamOnly() || !job.isPieceReady(pieceIdx) {
			r.lastPrefetchPiece = -1
			continue
		}

		targetDir := job.localDir
		if targetDir == "" {
			targetDir = r.fallbackLocalDir
		}
		fullPath, ok := safeJoinUnderDir(targetDir, r.fileEntry.RelPath)
		if !ok {
			return 0, errors.New("unsafe file path")
		}
		if _, statErr := os.Stat(fullPath); statErr != nil {
			if lp := r.resolveLocalFilePath(); lp != "" {
				fullPath = lp
			}
		}
		return r.readAtPath(fullPath, p[:readLen])
	}
	return 0, io.ErrUnexpectedEOF
}
