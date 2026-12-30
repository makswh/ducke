package community

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/geoip"
	"gamevault/pkg/metadata"
	"gamevault/pkg/signalproto"
	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
)

// CommunityService coordinates identity, signaling, WebRTC mesh, chat, DMs, shared folders, and P2P transfers.
type CommunityService struct {
	appDataDir   string
	db           *database.Database
	cfg          *config.ConfigManager
	steamService *metadata.SteamService
	emit         func(eventName string, data ...any)

	id         *crypto.Identity
	avatarHash string
	lastNick   string
	signal       *SignalClient
	mesh         *MeshManager
	transfer     *TransferEngine
	streamServer *StreamServer

	lamport atomic.Uint64
	mediaState
	qualityState
	metaSync metadataSyncState

	indexMu    sync.Mutex
	indexTasks map[string]*managedIndexTask

	healthMu            sync.Mutex
	missingStrikes      map[string]int
	drivePaused         map[string]bool
	shareHealthInterval time.Duration
	volumeCheckFn       func(string) bool

	manifestAsmMu sync.Mutex
	manifestAsm   map[string]*manifestChunkAssembly

	manifestSendMu  sync.Mutex
	manifestSending map[string]time.Time

	natMapper *natMapper

	declinedOffersMu sync.Mutex
	declinedOffers   map[string]uint64

	chatFileSendMu    sync.Mutex
	countryFilter     *geoip.CountryFilter
	chatFileSendTimes []time.Time

	chatFileManifestAsmMu sync.Mutex
	chatFileManifestAsm   map[string]*manifestChunkAssembly

	chatFileManifestSendMu  sync.Mutex
	chatFileManifestSending map[string]time.Time

	chatFileWaitersMu sync.Mutex
	chatFileWaiters   map[string]chan *ChatFileManifest

	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.RWMutex
}

type managedIndexTask struct {
	dto    IndexTaskDTO
	cancel context.CancelFunc
}

// NewCommunityService initializes identity and internal P2P components.
func NewCommunityService(
	appDataDir string,
	db *database.Database,
	cfg *config.ConfigManager,
	steamService *metadata.SteamService,
	emit func(eventName string, data ...any),
) (*CommunityService, error) {
	return newCommunityService(appDataDir, db, cfg, steamService, emit, NewMeshManager)
}

func newCommunityService(appDataDir string, db *database.Database, cfg *config.ConfigManager, steamService *metadata.SteamService, emit func(string, ...any), newMesh func(string, meshCallbacks) *MeshManager) (*CommunityService, error) {
	id, err := crypto.LoadOrCreateIdentity(appDataDir)
	if err != nil {
		return nil, err
	}

	svc := &CommunityService{
		appDataDir:   appDataDir,
		db:           db,
		cfg:          cfg,
		steamService: steamService,
		emit:         emit,
		id:           id,
		mediaState: mediaState{
			mediaInflight: make(map[string]*mediaAssembly),
			mediaWaiters:  make(map[string][]chan struct{}),
			mediaScopes:   make(map[string]*mediaScope),
			mediaReqTimes: make(map[string][]time.Time),
		},
		metaSync:            newMetadataSyncState(),
		indexTasks:          make(map[string]*managedIndexTask),
		missingStrikes:      make(map[string]int),
		drivePaused:         make(map[string]bool),
		shareHealthInterval: 10 * time.Second,
		volumeCheckFn:       isVolumeAvailable,
		manifestAsm:         make(map[string]*manifestChunkAssembly),
		manifestSending:     make(map[string]time.Time),
		declinedOffers:      make(map[string]uint64),
	}

	// Set a readable default nickname if unset.
	settings := cfg.GetSettings()
	if settings.Community.Nickname == "" {
		suffix := id.PeerID
		if len(suffix) > 5 {
			suffix = suffix[:5]
		}
		settings.Community.Nickname = "Ducke-" + suffix
		_ = cfg.SaveSettings(settings)
	}
	svc.lastNick = settings.Community.Nickname

	svc.mesh = newMesh(id.PeerID, meshCallbacks{
		getICEServers:     svc.buildICEServers,
		getLocalBundle:    svc.localBundle,
		getJoinedRooms:    svc.joinedRendezvousIDs,
		isPeerBannedInAny: svc.isPeerBannedInAllSharedRooms,
		sendSignal: func(p signalproto.SignalPayload) error {
			svc.mu.RLock()
			sc := svc.signal
			svc.mu.RUnlock()
			if sc == nil {
				return errors.New("signaling not connected")
			}
			return sc.SendSignal(p)
		},
		onPeerReady:      svc.onPeerReady,
		onPeerJoinedRoom: svc.onPeerJoinedRoom,
		onConnTypeChanged: func(peerID, connType string) {
			svc.emitPeersUpdate()
		},
		onChatOpen: func(peerID string) {
			svc.flushDMOutbox(peerID)
		},
		onPeerClosed: svc.onPeerClosed,
		onCtrl:       svc.handleCtrl,
		onChat:       svc.handleIncomingChat,
		onMedia:      svc.handleIncomingMedia,
		onSwarm: func(peerID string, raw []byte) {
			if svc.transfer != nil {
				svc.transfer.handleSwarmFrame(peerID, raw)
			}
		},
	})

	svc.transfer = NewTransferEngine(svc)
	return svc, nil
}

// Start connects to the configured signaling server and joins saved rooms.
func (s *CommunityService) Start(parentCtx context.Context) {
	s.ctx, s.cancel = context.WithCancel(parentCtx)
	settings := s.cfg.GetSettings().Community
	if !settings.Enabled {
		return
	}
	_ = s.db.PruneOldShareTombstones(time.Now().Add(-60 * 24 * time.Hour).Unix())
	s.restoreSeedingChatFiles()
	s.connectSignal(settings.ActiveSignalingURL)
	// A virtual socket is not bound to the host. Never request a mapping
	// on the physical gateway for a port allocated by a test network.
	if s.mesh != nil && s.mesh.cb.customNet == nil && s.mesh.LocalUDPPort() > 0 {
		s.natMapper = startUPnPMapper(s.ctx, s.mesh.LocalUDPPort())
	}
	go s.publicRoomHeartbeatLoop()
	go s.meshReconcileLoop()
	go s.shareHealthLoop()
}

func (s *CommunityService) meshReconcileLoop() {
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.RLock()
			sc := s.signal
			s.mu.RUnlock()
			if sc == nil {
				continue
			}
			if st, _, _, _ := sc.State(); st == StateConnected && s.mesh != nil {
				if sc.ICEExpiringSoon(10 * time.Minute) {
					go func() {
						ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
						defer cancel()
						_, _ = sc.FetchICEServers(ctx)
					}()
				}
				s.mesh.Reconcile()
				for _, rid := range s.mesh.RoomsNeedingRefresh(6, 60*time.Second) {
					_ = sc.RefreshRoomPeers(rid)
				}
			}
		}
	}
}

// Stop closes signaling, WebRTC connections, and background goroutines.
func (s *CommunityService) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.natMapper != nil {
		s.natMapper.Close()
		s.natMapper = nil
	}
	s.mu.Lock()
	sc := s.signal
	s.signal = nil
	s.mu.Unlock()
	if sc != nil {
		sc.Stop()
	}
	if s.streamServer != nil {
		s.streamServer.Close()
		s.streamServer = nil
	}
	if s.mesh != nil {
		s.mesh.Close()
	}
}

// SetCountryFilter attaches the shared app-wide GeoIP filter to the P2P mesh and signaling client.
func (s *CommunityService) SetCountryFilter(f *geoip.CountryFilter) {
	s.mu.Lock()
	s.countryFilter = f
	sc := s.signal
	s.mu.Unlock()
	if s.mesh != nil {
		s.mesh.SetCountryFilter(f)
	}
	if sc != nil {
		sc.SetCountryFilter(f)
	}
}

// ApplyCountryPolicy enforces the updated GeoIP country policy across active P2P peers.
func (s *CommunityService) ApplyCountryPolicy() int {
	if s == nil || s.mesh == nil {
		return 0
	}
	return s.mesh.ApplyCountryPolicy()
}

// SetUploadLimiter attaches the shared global upload RateLimiter (Torrents + Community P2P).
func (s *CommunityService) SetUploadLimiter(limiter *downloader.RateLimiter) {
	if s == nil {
		return
	}
	s.metaSync.uploadLimiter.Store(limiter)
	if s.transfer != nil {
		s.transfer.SetUploadLimiter(limiter)
	}
}

// ApplySettings hot-reloads signaling URL, upload speed limit, and enable toggle.
func (s *CommunityService) ApplySettings(cs config.CommunitySettings) {
	if s.transfer != nil {
		s.transfer.UpdateUploadLimit(cs.MaxUploadKBps)
	}
	if !cs.Enabled {
		s.mu.Lock()
		sc := s.signal
		s.signal = nil
		s.mu.Unlock()
		if sc != nil {
			sc.Stop()
		}
		if s.emit != nil {
			s.emit("community:state", s.GetStatus())
		}
		return
	}
	s.mu.Lock()
	nickChanged := cs.Nickname != "" && cs.Nickname != s.lastNick
	if nickChanged {
		s.lastNick = cs.Nickname
	}
	curURL := ""
	if s.signal != nil {
		curURL = s.signal.URL()
	}
	s.mu.Unlock()
	if curURL != cs.ActiveSignalingURL && s.ctx != nil {
		s.connectSignal(cs.ActiveSignalingURL)
	}
	if nickChanged {
		s.broadcastProfileUpdate()
		s.emitPeersUpdate()
		return
	}
	if s.emit != nil {
		s.emit("community:state", s.GetStatus())
	}
}

func (s *CommunityService) connectSignal(url string) {
	s.mu.Lock()
	old := s.signal
	s.signal = nil
	s.mu.Unlock()
	if old != nil {
		old.Stop()
	}
	if url == "" {
		if s.emit != nil {
			s.emit("community:state", s.GetStatus())
		}
		return
	}

	var sc *SignalClient
	sc = NewSignalClient(s.id, url, signalCallbacks{
		onStateChange: func(state ConnectionState, errMsg string) {
			if s.emit != nil {
				s.emit("community:state", s.GetStatus())
			}
		},
		onConnected: func() {
			if rooms, err := s.db.GetCommunityRooms(); err == nil {
				for _, r := range rooms {
					_ = sc.JoinRoom(r.RendezvousID)
				}
			}
			s.publishManagedPublicRooms()
		},
		onRoomPeers: func(p signalproto.RoomPeersPayload) {
			s.mesh.HandleRoomPeers(p)
			s.emitPeersUpdate()
		},
		onPeerJoined: func(p signalproto.PeerPresencePayload) {
			s.mesh.HandlePeerJoined(p)
			s.emitPeersUpdate()
		},
		onPeerLeft: func(p signalproto.PeerPresencePayload) {
			s.mesh.HandlePeerLeft(p)
			s.emitPeersUpdate()
		},
		onSignal: func(p signalproto.SignalPayload) {
			s.mesh.HandleSignal(p)
		},
	})

	sc.SetCountryFilter(s.countryFilter)
	s.mu.Lock()
	s.signal = sc
	s.mu.Unlock()
	sc.Start(s.ctx)
}

func (s *CommunityService) publicRoomHeartbeatLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.publishManagedPublicRooms()
		}
	}
}

func (s *CommunityService) publishManagedPublicRooms() {
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc == nil {
		return
	}
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return
	}
	selfPubB64 := base64.StdEncoding.EncodeToString(s.id.SignPub)
	for _, r := range rooms {
		if !r.IsPublic {
			continue
		}
		var m crypto.RoomManifest
		if json.Unmarshal([]byte(r.ManifestJSON), &m) != nil {
			continue
		}
		ownerID, err := m.OwnerPeerID()
		if err != nil {
			continue
		}
		keySeed := ""
		if m.EffectiveInitialOwnerPubKey() != m.OwnerPubKey {
			keySeed = m.EffectiveInitialOwnerPubKey()
		}
		if ownerID == s.id.PeerID {
			card := signalproto.PublicRoomCard{
				RoomID:        r.RoomID,
				RendezvousID:  r.RendezvousID,
				OwnerPubKey:   selfPubB64,
				KeySeedPubKey: keySeed,
				Title:         m.Title,
				Description:   m.Description,
				Tags:          m.Tags,
				UpdatedAt:     time.Now().Unix(),
			}
			card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, signalproto.PublicRoomCardSignPayload(card)))
			_ = sc.PublishPublicRoom(card)
			continue
		}
		// Moderator heartbeat: keep public room listed when the owner is offline.
		if m.IsModerator(s.id.PeerID) && !m.IsBanned(s.id.PeerID) && !s.mesh.IsPeerConnected(ownerID) {
			card := signalproto.PublicRoomCard{
				RoomID:          r.RoomID,
				RendezvousID:    r.RendezvousID,
				OwnerPubKey:     m.OwnerPubKey,
				KeySeedPubKey:   m.EffectiveInitialOwnerPubKey(),
				PublisherPubKey: selfPubB64,
				Title:           m.Title,
				Description:     m.Description,
				Tags:            m.Tags,
				UpdatedAt:       time.Now().Unix(),
			}
			card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.id.SignPriv, signalproto.PublicRoomCardSignPayload(card)))
			_ = sc.PublishPublicRoomWithManifest(card, r.ManifestJSON)
		}
	}
}

// TransferEngine returns the downloader.P2PTransferEngine implementation.
func (s *CommunityService) TransferEngine() *TransferEngine {
	return s.transfer
}

// GetRoomUploads returns active and recent outgoing P2P upload sessions for a room.
func (s *CommunityService) GetRoomUploads(roomID string) []UploadSessionDTO {
	if s.transfer == nil {
		return []UploadSessionDTO{}
	}
	return s.transfer.GetRoomUploads(roomID)
}

// ClearInactiveUploads removes completed/disconnected outgoing upload entries for a room.
func (s *CommunityService) ClearInactiveUploads(roomID string) {
	if s.transfer != nil {
		s.transfer.ClearInactiveUploads(roomID)
	}
}

// Identity returns the local crypto identity.
func (s *CommunityService) Identity() *crypto.Identity {
	return s.id
}

// GetStatus returns current signaling/identity status.
func (s *CommunityService) GetStatus() CommunityStatus {
	cs := s.cfg.GetSettings().Community
	st := CommunityStatus{
		Enabled:        cs.Enabled,
		State:          string(StateDisconnected),
		SignalURL:      cs.ActiveSignalingURL,
		PeerID:         s.id.PeerID,
		Nickname:       cs.Nickname,
		AvatarHash:     s.avatarHash,
		ConnectedPeers: s.mesh.ConnectedPeersCount(),
	}
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		connState, lastErr, turnEn, pubDir := sc.State()
		st.State = string(connState)
		st.LastError = lastErr
		st.TurnEnabled = turnEn
		st.PublicDir = pubDir
	}
	if rooms, err := s.db.GetCommunityRooms(); err == nil {
		for _, r := range rooms {
			st.TotalUnread += r.UnreadCount
		}
	}
	return st
}

// SanitizeNickname strips control/BiDi spoofing runes, trims whitespace, and caps length to 32 runes.
func SanitizeNickname(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if isSpoofControlRune(r) || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(clean) > 32 {
		rs := []rune(clean)
		clean = strings.TrimSpace(string(rs[:32]))
	}
	return clean
}

func sanitizeAvatarHash(hash string) string {
	h := strings.TrimSpace(hash)
	if !signalproto.IsValidRendezvousID(h) {
		return ""
	}
	return h
}

// UpdateProfile updates nickname and optional local avatar (≤ 64 KiB).
func (s *CommunityService) UpdateProfile(nickname, avatarPath string) error {
	nickname = SanitizeNickname(nickname)
	settings := s.cfg.GetSettings()
	if nickname != "" {
		settings.Community.Nickname = nickname
		if err := s.cfg.SaveSettings(settings); err != nil {
			return err
		}
		s.mu.Lock()
		s.lastNick = nickname
		s.mu.Unlock()
	}
	if avatarPath != "" {
		raw, err := ReadFileBounded(avatarPath, MaxAvatarBytes)
		if err != nil {
			return err
		}
		b, _, err := SanitizeImageForSend(raw)
		if err != nil {
			return err
		}
		hash, err := s.StoreLocalMedia(b, MaxAvatarBytes)
		if err != nil {
			return err
		}
		s.recordMediaScope(hash, true, "", "")
		s.avatarHash = hash
	}
	s.broadcastProfileUpdate()
	s.emitPeersUpdate()
	return nil
}

func (s *CommunityService) broadcastProfileUpdate() {
	if s.mesh == nil {
		return
	}
	bundle := s.localBundle()
	s.mesh.BroadcastCtrlAll(CtrlMessage{Type: "profile_update", Bundle: &bundle})
}

// ReplaceIdentity imports a restored .ducke-key backup and persists it.
func (s *CommunityService) ReplaceIdentity(id *crypto.Identity) error {
	if err := crypto.SaveIdentity(s.appDataDir, id); err != nil {
		return err
	}
	s.id = id
	if s.ctx != nil {
		cs := s.cfg.GetSettings().Community
		if cs.Enabled && cs.ActiveSignalingURL != "" {
			s.connectSignal(cs.ActiveSignalingURL)
		}
	}
	if s.emit != nil {
		s.emit("community:state", s.GetStatus())
	}
	return nil
}

func (s *CommunityService) currentNickname() string {
	n := s.cfg.GetSettings().Community.Nickname
	if n == "" {
		return s.id.PeerID[:6]
	}
	return n
}

func (s *CommunityService) localBundle() crypto.PublicBundle {
	return s.id.ToPublicBundle(s.currentNickname(), s.avatarHash)
}

func (s *CommunityService) joinedRendezvousIDs() []string {
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(rooms))
	for _, r := range rooms {
		out = append(out, r.RendezvousID)
	}
	return out
}

func (s *CommunityService) isPeerBannedInAllSharedRooms(peerID string) bool {
	rooms, err := s.db.GetCommunityRooms()
	if err != nil || len(rooms) == 0 {
		return false
	}
	bannedCount := 0
	for _, r := range rooms {
		var m crypto.RoomManifest
		if json.Unmarshal([]byte(r.ManifestJSON), &m) == nil && m.IsBanned(peerID) {
			bannedCount++
		}
	}
	return bannedCount == len(rooms)
}

func (s *CommunityService) buildICEServers() []webrtc.ICEServer {
	cs := s.cfg.GetSettings().Community
	out := make([]webrtc.ICEServer, 0, 4)

	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		for _, srv := range sc.CachedICEServers() {
			// Respect AllowTurnFallback toggle.
			if srv.Username != "" && !cs.AllowTurnFallback {
				continue
			}
			out = append(out, webrtc.ICEServer{
				URLs:       srv.URLs,
				Username:   srv.Username,
				Credential: srv.Credential,
			})
		}
	}
	if len(cs.CustomSTUNServers) > 0 {
		out = append(out, webrtc.ICEServer{URLs: cs.CustomSTUNServers})
	} else if !hasSTUNServer(out) {
		for _, fallback := range []string{"stun:stun.l.google.com:19302", "stun:stun.cloudflare.com:3478"} {
			out = append(out, webrtc.ICEServer{URLs: []string{fallback}})
		}
	}
	return out
}

func hasSTUNServer(servers []webrtc.ICEServer) bool {
	for _, srv := range servers {
		for _, u := range srv.URLs {
			low := strings.ToLower(strings.TrimSpace(u))
			if strings.HasPrefix(low, "stun:") || strings.HasPrefix(low, "stuns:") {
				return true
			}
		}
	}
	return false
}

func (s *CommunityService) syncPeerForRoom(peerID string, r database.CommunityRoomRecord) {
	var m crypto.RoomManifest
	if json.Unmarshal([]byte(r.ManifestJSON), &m) == nil {
		if m.IsBanned(peerID) {
			s.mesh.DisconnectPeer(peerID)
			return
		}
		_ = s.mesh.SendCtrl(peerID, CtrlMessage{Type: "manifest_sync", RoomID: r.RoomID, Manifest: &m})
	}
	go s.requestCatchupSync(peerID, r.RoomID)
	go s.qualityHello(peerID, r.RoomID)
	_ = s.mesh.SendCtrl(peerID, CtrlMessage{Type: "share_list_req", RoomID: r.RoomID})
}

func (s *CommunityService) onPeerJoinedRoom(peerID, rendezvousID string) {
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return
	}
	for _, r := range rooms {
		if r.RendezvousID == rendezvousID {
			s.syncPeerForRoom(peerID, r)
			break
		}
	}
	s.emitPeersUpdate()
}

func (s *CommunityService) onPeerReady(peerID string, bundle crypto.PublicBundle, remoteRooms []string) {
	signB, _ := base64.StdEncoding.DecodeString(bundle.SignPub)
	boxB, _ := base64.StdEncoding.DecodeString(bundle.BoxPub)
	_ = s.db.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     peerID,
		SignPubKey: signB,
		BoxPubKey:  boxB,
		Nickname:   SanitizeNickname(bundle.Nickname),
		AvatarHash: sanitizeAvatarHash(bundle.AvatarHash),
		LastSeenAt: time.Now().Unix(),
	})

	// Flush pending DMs immediately.
	go s.flushDMOutbox(peerID)

	// Sync manifest, chat history, and shared folder announcements for shared rooms.
	rooms, _ := s.db.GetCommunityRooms()
	for _, r := range rooms {
		if !slices.Contains(remoteRooms, r.RendezvousID) {
			continue
		}
		s.syncPeerForRoom(peerID, r)
	}
	s.scheduleBackgroundMetadataSync(peerID)
	s.emitPeersUpdate()
}

func (s *CommunityService) onPeerClosed(peerID string) {
	if s.transfer != nil {
		s.transfer.RemovePeer(peerID)
	}
	s.emitPeersUpdate()
}

func (s *CommunityService) handleCtrl(peerID string, msg CtrlMessage) {
	switch msg.Type {
	case "quality_v1":
		s.qualityReceive(peerID, msg)
	case "profile_update":
		s.handleProfileUpdate(peerID, msg.Bundle)
	case "manifest_sync":
		if msg.Manifest != nil {
			s.handleManifestSync(peerID, msg.Manifest)
		}
	case "sync_req":
		s.handleSyncRequest(peerID, msg)
	case "sync_resp":
		s.handleSyncResponse(peerID, msg)
	case "share_announce":
		s.handleShareAnnounce(peerID, msg)
	case "share_delete":
		s.handleShareDelete(peerID, msg)
	case "share_list_req":
		s.handleShareListRequest(peerID, msg)
	case "share_manifest_req":
		s.handleFullManifestRequest(peerID, msg)
	case "share_manifest_resp":
		s.handleFullManifestResponse(peerID, msg)
	case "share_manifest_chunk":
		s.handleFullManifestChunk(peerID, msg)
	case "msg_delete":
		s.handleMessageDelete(peerID, msg)
	case "msg_pin":
		s.handleMessagePin(peerID, msg)
	case "pin_sync":
		s.handlePinSync(peerID, msg)
	case "chat_file_manifest_req":
		s.handleChatFileManifestRequest(peerID, msg)
	case "chat_file_manifest_resp":
		s.handleChatFileManifestResponse(peerID, msg)
	case "chat_file_manifest_chunk":
		s.handleChatFileManifestChunk(peerID, msg)
	case "meta_have_req":
		s.handleMetaHaveReq(peerID, msg)
	case "meta_have_resp":
		s.handleMetaHaveResp(peerID, msg)
	case "meta_batch_req":
		s.handleMetaBatchReq(peerID, msg)
	case "meta_batch_chunk":
		s.handleMetaBatchChunk(peerID, msg)
	case "meta_reviews_req":
		s.handleMetaReviewsReq(peerID, msg)
	case "meta_reviews_resp":
		s.handleMetaReviewsResp(peerID, msg)
	case "ownership_decline":
		s.handleOwnershipDecline(peerID, msg)
	}
}

func (s *CommunityService) handleProfileUpdate(peerID string, bundle *crypto.PublicBundle) {
	if bundle == nil {
		return
	}
	signPub, boxPub, err := bundle.Verify()
	if err != nil || bundle.PeerID != peerID {
		return
	}
	_ = s.db.UpsertCommunityPeer(database.CommunityPeerRecord{
		PeerID:     peerID,
		SignPubKey: signPub,
		BoxPubKey:  boxPub[:],
		Nickname:   SanitizeNickname(bundle.Nickname),
		AvatarHash: sanitizeAvatarHash(bundle.AvatarHash),
		LastSeenAt: time.Now().Unix(),
	})
	s.emitPeersUpdate()
}

func (s *CommunityService) handleManifestSync(senderPeerID string, incoming *crypto.RoomManifest) {
	roomRec, _ := s.db.GetCommunityRoom(incoming.RoomID)
	if roomRec == nil || incoming.Version <= roomRec.ManifestVersion {
		return
	}
	var prev crypto.RoomManifest
	_ = json.Unmarshal([]byte(roomRec.ManifestJSON), &prev)
	var signerPub ed25519.PublicKey
	if pub, ok := incoming.SignerPublicKey(); ok {
		signerPub = pub
	} else {
		signer, _ := s.db.GetCommunityPeer(incoming.SignerPeerID)
		if signer == nil || len(signer.SignPubKey) != ed25519.PublicKeySize {
			return
		}
		signerPub = ed25519.PublicKey(signer.SignPubKey)
	}
	// Invitations carry an unsigned placeholder. Its display version must
	// not suppress the first authenticated version from the room owner.
	prev.Version = roomRec.ManifestVersion
	if err := incoming.Verify(&prev, signerPub); err != nil {
		return
	}
	if incoming.IsBanned(s.id.PeerID) {
		_ = s.LeaveRoom(incoming.RoomID)
		if s.emit != nil {
			s.emit("community:banned", map[string]string{"roomId": incoming.RoomID})
		}
		return
	}
	newOfferForMe := incoming.PendingTransfer != nil &&
		incoming.PendingTransfer.ToPeerID == s.id.PeerID &&
		(prev.PendingTransfer == nil || prev.PendingTransfer.ManifestVersion != incoming.PendingTransfer.ManifestVersion)
	b, _ := json.Marshal(incoming)
	roomRec.ManifestJSON = string(b)
	roomRec.ManifestVersion = incoming.Version
	roomRec.IsPublic = incoming.IsPublic
	roomRec.UpdatedAt = time.Now().Unix()
	_ = s.db.UpsertCommunityRoom(*roomRec)
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomRec.RoomID)
	}
	for _, peer := range s.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
		if incoming.IsModerator(peer) && !prev.IsModerator(peer) {
			go s.qCatchup(peer, incoming.RoomID)
		}
		if incoming.IsModerator(s.id.PeerID) && !prev.IsModerator(s.id.PeerID) {
			go s.qualityHello(peer, incoming.RoomID)
		}
	}
	for _, banned := range incoming.BannedPeers {
		s.mesh.DisconnectPeer(banned)
		if !slices.Contains(prev.BannedPeers, banned) {
			go s.purgePeerMetadata(banned)
		}
	}
	if newOfferForMe && s.emit != nil {
		s.emit("community:notify", CommunityNotifyEvent{
			Kind:      "room",
			MsgID:     fmt.Sprintf("owner-offer:%s:%d", incoming.RoomID, incoming.PendingTransfer.ManifestVersion),
			RoomID:    incoming.RoomID,
			RoomTitle: incoming.Title,
			PeerID:    senderPeerID,
			Sender:    s.peerDisplayName(senderPeerID),
			MsgKind:   "system",
			Body:      "Владелец предлагает передать вам права владельца комнаты",
			Mentioned: true,
		})
	}
	if s.emit != nil {
		s.emit("community:room:updated", roomRec.RoomID)
	}
}

func (s *CommunityService) emitPeersUpdate() {
	if s.emit != nil {
		s.emit("community:peers:updated", nil)
		s.emit("community:state", s.GetStatus())
	}
}

func (s *CommunityService) nextLamport() uint64 {
	return s.lamport.Add(1)
}

func (s *CommunityService) observeLamport(remote uint64) {
	for {
		cur := s.lamport.Load()
		if remote <= cur {
			return
		}
		if s.lamport.CompareAndSwap(cur, remote) {
			return
		}
	}
}

// CreateRoom creates a new room owned by this user and joins its rendezvous ID.
func (s *CommunityService) CreateRoom(req CreateRoomRequest) (*RoomSummaryDTO, error) {
	if req.Title == "" {
		return nil, errors.New("укажите название комнаты")
	}
	roomID := uuid.NewString()
	rendezvousID := signalproto.DeriveRendezvousID(roomID)
	ownerPubB64 := base64.StdEncoding.EncodeToString(s.id.SignPub)
	var roomKey []byte
	var err error
	if req.IsPublic {
		roomKey = crypto.DerivePublicRoomKey(roomID, ownerPubB64, req.Password)
	} else {
		roomKey, err = crypto.GenerateRoomKey()
		if err != nil {
			return nil, err
		}
	}
	now := time.Now().Unix()
	manifest := &crypto.RoomManifest{
		RoomID:             roomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        ownerPubB64,
		InitialOwnerPubKey: ownerPubB64,
		Title:              req.Title,
		Description:        req.Description,
		Tags:               cleanTags(req.Tags),
		IsPublic:           req.IsPublic,
		Moderators:         []string{},
		BannedPeers:        []string{},
		UpdatedAt:          now,
	}
	manifest.Sign(s.id)
	mJSON, _ := json.Marshal(manifest)

	sigURL := s.cfg.GetSettings().Community.ActiveSignalingURL
	rec := database.CommunityRoomRecord{
		RoomID:          roomID,
		RendezvousID:    rendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        1,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 1,
		IsPublic:        req.IsPublic,
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}

	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(rendezvousID)
		if req.IsPublic {
			s.publishManagedPublicRooms()
		}
	}

	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return &dto, nil
}

// JoinRoomByInvite parses a ducke://room/... link, stores the room, and joins its rendezvous ID.
func (s *CommunityService) JoinRoomByInvite(inviteRaw string) (*RoomSummaryDTO, error) {
	inv, err := crypto.DecodeInvite(inviteRaw)
	if err != nil {
		return nil, err
	}
	roomKey, _ := base64.StdEncoding.DecodeString(inv.RoomKey)
	rendezvousID := signalproto.DeriveRendezvousID(inv.RoomID)
	now := time.Now().Unix()
	title := inv.Title
	if title == "" {
		title = "Комната " + inv.RoomID[:8]
	}
	manifest := &crypto.RoomManifest{
		RoomID:      inv.RoomID,
		Version:     1,
		KeyEpoch:    inv.KeyEpoch,
		OwnerPubKey: inv.OwnerPub,
		Title:       title,
		Tags:        []string{},
		Moderators:  []string{},
		BannedPeers: []string{},
		UpdatedAt:   now,
	}
	mJSON, _ := json.Marshal(manifest)
	sigURL := inv.SignalURL
	if sigURL == "" {
		sigURL = s.cfg.GetSettings().Community.ActiveSignalingURL
	}
	rec := database.CommunityRoomRecord{
		RoomID:          inv.RoomID,
		RendezvousID:    rendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        inv.KeyEpoch,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 0, // Accept first verified manifest from owner/peers
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}

	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(rendezvousID)
	}

	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit("community:room:updated", inv.RoomID)
	}
	return &dto, nil
}

// JoinPublicRoom verifies a signed PublicRoomCard, derives its room key, and joins it.
func (s *CommunityService) JoinPublicRoom(card signalproto.PublicRoomCard, password string) (*RoomSummaryDTO, error) {
	if _, err := signalproto.VerifyPublicRoomCard(card, time.Now()); err != nil {
		return nil, fmt.Errorf("недействительная карточка комнаты: %w", err)
	}
	keySeed := card.KeySeedPubKey
	if keySeed == "" {
		keySeed = card.OwnerPubKey
	}
	roomKey := crypto.DerivePublicRoomKey(card.RoomID, keySeed, password)
	now := time.Now().Unix()
	manifest := &crypto.RoomManifest{
		RoomID:             card.RoomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        card.OwnerPubKey,
		InitialOwnerPubKey: keySeed,
		Title:              card.Title,
		Description:        card.Description,
		Tags:               cleanTags(card.Tags),
		IsPublic:           true,
		Moderators:         []string{},
		BannedPeers:        []string{},
		UpdatedAt:          card.UpdatedAt,
	}
	mJSON, _ := json.Marshal(manifest)
	sigURL := s.cfg.GetSettings().Community.ActiveSignalingURL
	rec := database.CommunityRoomRecord{
		RoomID:          card.RoomID,
		RendezvousID:    card.RendezvousID,
		SignalURL:       sigURL,
		RoomKey:         roomKey,
		KeyEpoch:        1,
		ManifestJSON:    string(mJSON),
		ManifestVersion: 0,
		IsPublic:        true,
		JoinedAt:        now,
		UpdatedAt:       now,
	}
	if err := s.db.UpsertCommunityRoom(rec); err != nil {
		return nil, err
	}
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc != nil {
		_ = sc.JoinRoom(card.RendezvousID)
	}
	dto := s.roomRecordToDTO(rec)
	if s.emit != nil {
		s.emit("community:room:updated", card.RoomID)
	}
	return &dto, nil
}

// GetRoomInviteLink encodes a ducke://room/... link for a joined room.
func (s *CommunityService) GetRoomInviteLink(roomID string) (string, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return "", errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	return crypto.EncodeInvite(crypto.InvitePayload{
		RoomID:    rec.RoomID,
		RoomKey:   base64.StdEncoding.EncodeToString(rec.RoomKey),
		KeyEpoch:  rec.KeyEpoch,
		OwnerPub:  m.OwnerPubKey,
		SignalURL: rec.SignalURL,
		Title:     m.Title,
	})
}

// LeaveRoom unsubscribes from signaling and removes local room data for non-owners.
// Room owners must transfer ownership first, or delete an empty room via DeleteEmptyRoom.
func (s *CommunityService) LeaveRoom(roomID string) error {
	rec, _ := s.db.GetCommunityRoom(roomID)
	if rec != nil {
		var m crypto.RoomManifest
		_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
		if ownerID, err := m.OwnerPeerID(); err == nil && ownerID == s.id.PeerID {
			return errors.New("владелец не может покинуть комнату — передайте права владельца или удалите пустую комнату в разделе «Управление»")
		}
		s.mu.RLock()
		sc := s.signal
		s.mu.RUnlock()
		if sc != nil {
			_ = sc.LeaveRoom(rec.RendezvousID)
		}
		if s.mesh != nil {
			s.mesh.LeaveRoom(rec.RendezvousID)
		}
	}
	if err := s.db.DeleteCommunityRoom(roomID); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// GetRooms returns all joined rooms enriched with live counts and role flags.
func (s *CommunityService) GetRooms() ([]RoomSummaryDTO, error) {
	recs, err := s.db.GetCommunityRooms()
	if err != nil {
		return []RoomSummaryDTO{}, err
	}
	out := make([]RoomSummaryDTO, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.roomRecordToDTO(r))
	}
	return out, nil
}

func (s *CommunityService) roomRecordToDTO(r database.CommunityRoomRecord) RoomSummaryDTO {
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(r.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	online, isLarge := s.mesh.RoomOnlineCount(r.RendezvousID)
	if m.Tags == nil {
		m.Tags = []string{}
	}
	if m.Moderators == nil {
		m.Moderators = []string{}
	}
	if m.BannedPeers == nil {
		m.BannedPeers = []string{}
	}
	notifyMode := r.NotifyMode
	if notifyMode == "" {
		notifyMode = "default"
	}
	return RoomSummaryDTO{
		RoomID:          r.RoomID,
		RendezvousID:    r.RendezvousID,
		SignalURL:       r.SignalURL,
		Title:           m.Title,
		Description:     m.Description,
		Tags:            m.Tags,
		IsPublic:        r.IsPublic,
		KeyEpoch:        r.KeyEpoch,
		OwnerPeerID:     ownerID,
		Moderators:      m.Moderators,
		BannedPeers:     m.BannedPeers,
		OnlineCount:     online,
		UnreadCount:     r.UnreadCount,
		IsOwner:         ownerID == s.id.PeerID,
		IsModerator:     m.IsModerator(s.id.PeerID),
		IsMeshLarge:     isLarge,
		NotifyMode:      notifyMode,
		UpdatedAt:       r.UpdatedAt,
		PendingTransfer: s.buildPendingTransferDTO(&m, time.Now().Unix()),
	}
}

// SetRoomNotifyMode updates the per-room notification preference ("default" | "all" | "mentions" | "muted").
func (s *CommunityService) SetRoomNotifyMode(roomID, mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "default", "all", "mentions", "muted":
	default:
		return errors.New("некорректный режим уведомлений комнаты")
	}
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	if err := s.db.UpdateCommunityRoomNotifyMode(roomID, mode); err != nil {
		return err
	}
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// ReconnectPeer triggers a fresh WebRTC offer/ICE negotiation with peerID.
func (s *CommunityService) ReconnectPeer(peerID string) error {
	if s.mesh == nil {
		return errors.New("сеть сообщества не запущена")
	}
	return s.mesh.ReconnectPeer(peerID)
}

// ReconnectRelayedRoomPeers restarts direct P2P connections for peers currently routed via TURN relay in roomID.
func (s *CommunityService) ReconnectRelayedRoomPeers(roomID string) (int, error) {
	if s.mesh == nil {
		return 0, errors.New("сеть сообщества не запущена")
	}
	rid := ""
	if roomID != "" {
		rec, err := s.db.GetCommunityRoom(roomID)
		if err != nil || rec == nil {
			return 0, errors.New("комната не найдена")
		}
		rid = rec.RendezvousID
	}
	return s.mesh.ReconnectRelayedPeers(rid), nil
}

// DiagnoseNetwork reports VPN adapter detection and direct vs TURN-relayed peer counts.
func (s *CommunityService) DiagnoseNetwork() NetworkDiagnosticsDTO {
	adapters := DetectVPNAdapters()
	if adapters == nil {
		adapters = []string{}
	}
	direct := 0
	relayed := 0
	if s.mesh != nil {
		s.mesh.RefreshConnectionTypes()
		direct = len(s.mesh.DirectConnectedPeers())
		total := s.mesh.ConnectedPeersCount()
		if total > direct {
			relayed = total - direct
		}
	}
	hint := ""
	switch {
	case len(adapters) > 0 && relayed > 0:
		hint = "Обнаружен VPN/TUN-адаптер (" + strings.Join(adapters, ", ") + ") и TURN-релей. Попробуйте отключить VPN или включить UPnP на роутере."
	case len(adapters) > 0:
		hint = "Обнаружен активный VPN/TUN-адаптер: " + strings.Join(adapters, ", ") + ". Он может мешать прямому P2P-соединению."
	case relayed > 0:
		hint = "Часть пиров подключена через TURN-релей (Symmetric NAT). Включите UPnP на роутере или нажмите «Переподключить P2P»."
	}
	return NetworkDiagnosticsDTO{
		HasVPNAdapter: len(adapters) > 0,
		VPNAdapters:   adapters,
		RelayedPeers:  relayed,
		DirectPeers:   direct,
		Hint:          hint,
	}
}

// SetPeerBlocked sets the local DM/chat block state for a peer.
func (s *CommunityService) SetPeerBlocked(peerID string, blocked bool) error {
	if peerID == "" || peerID == s.id.PeerID {
		return errors.New("некорректный peerId")
	}
	if err := s.db.SetCommunityPeerBlocked(peerID, blocked); err != nil {
		return err
	}
	s.emitPeersUpdate()
	return nil
}

// GetBlockedPeers returns locally blocked peers.
func (s *CommunityService) GetBlockedPeers() ([]BannedPeerDTO, error) {
	peers, err := s.db.GetBlockedCommunityPeers()
	if err != nil {
		return []BannedPeerDTO{}, err
	}
	out := make([]BannedPeerDTO, 0, len(peers))
	for _, p := range peers {
		out = append(out, BannedPeerDTO{
			PeerID:     p.PeerID,
			Nickname:   p.Nickname,
			AvatarHash: p.AvatarHash,
		})
	}
	return out, nil
}

// DeleteDMConversation deletes local DM history with peerID and stops seeding DM-scoped files.
func (s *CommunityService) DeleteDMConversation(peerID string) error {
	if peerID == "" {
		return errors.New("некорректный peerId")
	}
	if err := s.db.DeleteCommunityDMConversation(peerID); err != nil {
		return err
	}
	if s.emit != nil {
		s.emit("community:dm:deleted", peerID)
	}
	s.emitPeersUpdate()
	return nil
}

// GetRoomMembers returns online and cached room members with roles and connection types.
func (s *CommunityService) GetRoomMembers(roomID string) ([]RoomMemberDTO, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return []RoomMemberDTO{}, errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()

	roleOf := func(pid string) string {
		if pid == ownerID {
			return "owner"
		}
		if slices.Contains(m.Moderators, pid) {
			return "moderator"
		}
		return "member"
	}

	out := []RoomMemberDTO{{
		PeerID:     s.id.PeerID,
		Nickname:   s.currentNickname(),
		AvatarHash: s.avatarHash,
		Role:       roleOf(s.id.PeerID),
		Online:     true,
		ConnType:   "self",
		IsSelf:     true,
	}}
	for _, pid := range s.mesh.ConnectedRoomPeers(rec.RendezvousID) {
		nick := pid[:6]
		av := ""
		if p, _ := s.db.GetCommunityPeer(pid); p != nil {
			if p.Nickname != "" {
				nick = p.Nickname
			}
			av = p.AvatarHash
		}
		out = append(out, RoomMemberDTO{
			PeerID:     pid,
			Nickname:   nick,
			AvatarHash: av,
			Role:       roleOf(pid),
			Online:     true,
			ConnType:   s.mesh.PeerConnType(pid),
		})
	}
	return out, nil
}

// GetRoomShares returns all shares in a room enriched with live seeder counts.
func (s *CommunityService) GetRoomShares(roomID string) ([]ShareDTO, error) {
	recs, err := s.db.GetRoomShares(roomID)
	if err != nil {
		return []ShareDTO{}, err
	}
	out := make([]ShareDTO, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.shareRecordToDTO(r))
	}
	return out, nil
}

// SetRoomModerator promotes or demotes a moderator (owner only).
func (s *CommunityService) SetRoomModerator(roomID, targetPeerID string, isMod bool) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("назначать модераторов может только владелец комнаты")
	}
	mods := make([]string, 0, len(m.Moderators)+1)
	for _, existing := range m.Moderators {
		if existing != targetPeerID {
			mods = append(mods, existing)
		}
	}
	if isMod {
		mods = append(mods, targetPeerID)
	}
	m.Moderators = mods
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)
	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	_ = s.db.UpsertCommunityRoom(*rec)
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

func (s *CommunityService) sendPairwiseKeyRotation(roomID string, rec *database.CommunityRoomRecord, m *crypto.RoomManifest, newKey []byte) {
	rotPayload, _ := json.Marshal(DMPayload{
		Type:     "key_rotation",
		RoomID:   roomID,
		NewEpoch: m.KeyEpoch,
		NewKey:   base64.StdEncoding.EncodeToString(newKey),
		Manifest: m,
	})
	for _, pid := range s.mesh.ConnectedRoomPeers(rec.RendezvousID) {
		if m.IsBanned(pid) {
			continue
		}
		peer, _ := s.db.GetCommunityPeer(pid)
		if peer == nil || len(peer.BoxPubKey) != 32 {
			continue
		}
		var boxPub [32]byte
		copy(boxPub[:], peer.BoxPubKey)
		if env, err := crypto.EncryptPairwise(s.id, pid, boxPub, uuid.NewString(), time.Now().Unix(), rotPayload); err == nil {
			wire, _ := json.Marshal(WireEnvelopeKind{Type: "pairwise_env", PairEnv: env})
			_ = s.mesh.SendChat(pid, wire)
		}
	}
}

// GetBannedPeers returns the room's banned peers enriched with cached nicknames and avatars.
func (s *CommunityService) GetBannedPeers(roomID string) ([]BannedPeerDTO, error) {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return []BannedPeerDTO{}, errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	out := make([]BannedPeerDTO, 0, len(m.BannedPeers))
	for _, pid := range m.BannedPeers {
		entry := BannedPeerDTO{PeerID: pid}
		if peer, _ := s.db.GetCommunityPeer(pid); peer != nil {
			entry.Nickname = peer.Nickname
			entry.AvatarHash = peer.AvatarHash
		}
		out = append(out, entry)
	}
	return out, nil
}

// UnbanRoomPeer removes targetPeerID from the room's banned list (owner or moderator).
func (s *CommunityService) UnbanRoomPeer(roomID, targetPeerID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if !m.IsModerator(s.id.PeerID) {
		return errors.New("недостаточно прав для разбана участника")
	}
	nextBanned := make([]string, 0, len(m.BannedPeers))
	found := false
	for _, pid := range m.BannedPeers {
		if pid == targetPeerID {
			found = true
			continue
		}
		nextBanned = append(nextBanned, pid)
	}
	if !found {
		return nil
	}
	m.BannedPeers = nextBanned
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// RotateRoomKey generates a new room encryption key epoch and distributes it pairwise (owner only).
func (s *CommunityService) RotateRoomKey(roomID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("обновлять ключ комнаты может только владелец")
	}
	newKey, err := crypto.GenerateRoomKey()
	if err != nil {
		return err
	}
	m.Version++
	m.KeyEpoch++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.RoomKey = newKey
	rec.KeyEpoch = m.KeyEpoch
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}
	s.sendPairwiseKeyRotation(roomID, rec, &m, newKey)
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// BanRoomPeer bans targetPeerID, rotates RoomKey to keyEpoch+1, distributes the new key pairwise, and disconnects the peer.
func (s *CommunityService) BanRoomPeer(roomID, targetPeerID string) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	if !m.IsModerator(s.id.PeerID) {
		return errors.New("недостаточно прав для бана участника")
	}
	ownerID, _ := m.OwnerPeerID()
	if targetPeerID == ownerID || (s.id.PeerID != ownerID && m.IsModerator(targetPeerID)) {
		return errors.New("невозможно забанить владельца или другого модератора")
	}

	if !slices.Contains(m.BannedPeers, targetPeerID) {
		m.BannedPeers = append(m.BannedPeers, targetPeerID)
	}
	newKey, err := crypto.GenerateRoomKey()
	if err != nil {
		return err
	}
	m.Version++
	m.KeyEpoch++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)

	b, _ := json.Marshal(&m)
	rec.RoomKey = newKey
	rec.KeyEpoch = m.KeyEpoch
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.UpdatedAt = m.UpdatedAt
	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if s.transfer != nil {
		s.transfer.InvalidateRoomAuth(roomID)
	}

	// Send pairwise encrypted key rotation to all remaining online non-banned peers.
	s.sendPairwiseKeyRotation(roomID, rec, &m, newKey)

	s.mesh.DisconnectPeer(targetPeerID)
	go s.purgePeerMetadata(targetPeerID)
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// UpdateRoomInfo updates room title, description, tags, and public listing flag (owner only).
func (s *CommunityService) UpdateRoomInfo(roomID, title, description string, tags []string, isPublic bool) error {
	rec, err := s.db.GetCommunityRoom(roomID)
	if err != nil || rec == nil {
		return errors.New("комната не найдена")
	}
	var m crypto.RoomManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &m)
	ownerID, _ := m.OwnerPeerID()
	if s.id.PeerID != ownerID {
		return errors.New("редактировать комнату может только владелец")
	}
	prevIsPublic := m.IsPublic
	trimmedTitle := strings.TrimSpace(title)
	trimmedDesc := strings.TrimSpace(description)
	if trimmedTitle == "" {
		return errors.New("укажите название комнаты")
	}
	if len([]rune(trimmedTitle)) > 80 {
		return errors.New("название комнаты не должно превышать 80 символов")
	}
	if len([]rune(trimmedDesc)) > 400 {
		return errors.New("описание комнаты не должно превышать 400 символов")
	}
	m.Title = trimmedTitle
	m.Description = trimmedDesc
	m.Tags = cleanTags(tags)
	m.IsPublic = isPublic
	m.Version++
	m.UpdatedAt = time.Now().Unix()
	m.Sign(s.id)
	b, _ := json.Marshal(&m)
	rec.ManifestJSON = string(b)
	rec.ManifestVersion = m.Version
	rec.IsPublic = isPublic
	rec.UpdatedAt = m.UpdatedAt

	rotatedToPublic := false
	if !prevIsPublic && isPublic && m.KeyEpoch == 1 {
		rec.RoomKey = crypto.DerivePublicRoomKey(roomID, m.OwnerPubKey, "")
		rotatedToPublic = true
	}

	if err := s.db.UpsertCommunityRoom(*rec); err != nil {
		return err
	}
	if rotatedToPublic {
		s.sendPairwiseKeyRotation(roomID, rec, &m, rec.RoomKey)
	}
	s.mesh.BroadcastCtrl(rec.RendezvousID, CtrlMessage{Type: "manifest_sync", RoomID: roomID, Manifest: &m}, "")
	if isPublic {
		s.publishManagedPublicRooms()
	} else {
		s.mu.RLock()
		sc := s.signal
		s.mu.RUnlock()
		if sc != nil {
			_ = sc.UnpublishPublicRoom(rec.RendezvousID)
		}
	}
	if s.emit != nil {
		s.emit("community:room:updated", roomID)
	}
	return nil
}

// ListPublicRooms queries the active signaling server's ephemeral public directory.
func (s *CommunityService) ListPublicRooms(ctx context.Context, query, tag string) ([]signalproto.PublicRoomCard, error) {
	s.mu.RLock()
	sc := s.signal
	s.mu.RUnlock()
	if sc == nil {
		return nil, errors.New("нет подключения к сигнальному серверу")
	}
	return sc.ListPublicRooms(ctx, query, tag)
}

// Ensure unused fmt import stays clean.
var _ = fmt.Sprintf
