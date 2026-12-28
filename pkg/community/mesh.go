package community

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/geoip"
	"gamevault/pkg/signalproto"
)

func cryptoSign(id *crypto.Identity, msg []byte) []byte {
	return ed25519.Sign(id.SignPriv, msg)
}

type meshCallbacks struct {
	getICEServers     func() []webrtc.ICEServer
	getLocalBundle    func() crypto.PublicBundle
	getJoinedRooms    func() []string // rendezvousIds
	isPeerBannedInAny func(peerID string) bool
	sendSignal        func(p signalproto.SignalPayload) error
	onPeerReady       func(peerID string, bundle crypto.PublicBundle, rooms []string)
	onChatOpen        func(peerID string)
	onPeerClosed      func(peerID string)
	onCtrl            func(peerID string, msg CtrlMessage)
	onChat            func(peerID string, raw []byte)
	onMedia           func(peerID string, raw []byte)
	onSwarm           func(peerID string, raw []byte)
	customNet         transport.Net // optional override for deterministic vnet tests
}

type peerLink struct {
	peerID     string
	purpose    string
	createdAt  time.Time
	pc         *webrtc.PeerConnection
	ctrlDC     *webrtc.DataChannel
	chatDC     *webrtc.DataChannel
	mediaDC    *webrtc.DataChannel
	swarmDC    *webrtc.DataChannel
	ready      atomic.Bool
	relayed    atomic.Bool
	connType   atomic.Value // string
	lastActive atomic.Int64
	rooms      map[string]struct{} // rendezvousIds
	pendingICE []webrtc.ICECandidateInit
	iceSet     atomic.Bool
	handshaked atomic.Bool
	mu         sync.Mutex
	onSwarmLow func()
	swarmLowCh chan struct{}
}

// MeshManager owns all WebRTC PeerConnections, DataChannels, and adaptive gossip state.
type MeshManager struct {
	localID string
	cb      meshCallbacks

	api       *webrtc.API
	udpConn   *net.UDPConn
	udpMux    ice.UDPMux
	localPort int

	mu        sync.RWMutex
	peers     map[string]*peerLink
	roomPeers map[string]map[string]struct{} // rendezvousId -> known peerIds
	roomTotal map[string]int                 // rendezvousId -> total peers reported by server

	seenMu   sync.Mutex
	seenMsgs map[string]time.Time

	countryFilter atomic.Pointer[geoip.CountryFilter]
	closed        atomic.Bool
}

// SetCountryFilter attaches the shared GeoIP filter used to enforce P2P country policy.
func (m *MeshManager) SetCountryFilter(f *geoip.CountryFilter) {
	m.countryFilter.Store(f)
}

// ApplyCountryPolicy disconnects any active WebRTC peer whose selected remote IP violates the active policy.
func (m *MeshManager) ApplyCountryPolicy() int {
	cf := m.countryFilter.Load()
	if cf == nil || !cf.IsActive() {
		return 0
	}
	m.mu.RLock()
	links := make([]*peerLink, 0, len(m.peers))
	for _, pl := range m.peers {
		links = append(links, pl)
	}
	m.mu.RUnlock()

	closed := 0
	for _, pl := range links {
		if m.enforceGeoIPOnPeer(pl, cf) {
			closed++
		}
	}
	return closed
}

func (m *MeshManager) enforceGeoIPOnPeer(pl *peerLink, cf *geoip.CountryFilter) bool {
	if pl == nil || cf == nil || !cf.IsActive() {
		return false
	}
	stats := pl.pc.GetStats()
	remoteCandidates := make(map[string]webrtc.ICECandidateStats)
	var selectedPair *webrtc.ICECandidatePairStats
	for _, s := range stats {
		switch v := s.(type) {
		case webrtc.ICECandidateStats:
			if v.Type == webrtc.StatsTypeRemoteCandidate {
				remoteCandidates[v.ID] = v
			}
		case webrtc.ICECandidatePairStats:
			if v.Nominated && v.State == webrtc.StatsICECandidatePairStateSucceeded {
				cp := v
				selectedPair = &cp
			}
		}
	}
	if selectedPair == nil {
		return false
	}
	rc := remoteCandidates[selectedPair.RemoteCandidateID]
	ip := net.ParseIP(rc.IP)
	if ip == nil || !cf.IsIPBlockedFor(geoip.SubsystemP2P, ip) {
		return false
	}
	log.Printf("[Community/Mesh] [GeoIP] Closing disallowed peer %s (remote=%s)", pl.peerID, rc.IP)
	m.mu.Lock()
	if m.peers[pl.peerID] == pl {
		delete(m.peers, pl.peerID)
	}
	m.mu.Unlock()
	pl.ready.Store(false)
	_ = pl.pc.Close()
	if m.cb.onPeerClosed != nil {
		m.cb.onPeerClosed(pl.peerID)
	}
	return true
}

const (
	swarmBufferLowWater  uint64 = 4 * 1024 * 1024 // 4 MiB: OnBufferedAmountLow trigger
	swarmBufferHighWater uint64 = 8 * 1024 * 1024 // 8 MiB: sender pause watermark
)

// PeerLinkStats exposes selected ICE candidate pair details and RTT for diagnostics.
type PeerLinkStats struct {
	ConnType      string
	Relayed       bool
	LocalType     string
	LocalAddr     string
	LocalPort     int32
	RemoteType    string
	RemoteAddr    string
	RemotePort    int32
	RTTMs         float64
	BytesReceived uint64
	BytesSent     uint64
}

// NewMeshManager constructs a MeshManager.
func NewMeshManager(localPeerID string, cb meshCallbacks) *MeshManager {
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(15*time.Second, 35*time.Second, 3*time.Second)
	se.SetICEUseCandidateCheckPriority(true)
	se.SetSrflxAcceptanceMinWait(200 * time.Millisecond)
	se.SetPrflxAcceptanceMinWait(200 * time.Millisecond)
	se.SetRelayAcceptanceMinWait(1 * time.Second)
	se.SetDTLSReplayProtectionWindow(8192)
	se.SetSCTPMaxReceiveBufferSize(8 * 1024 * 1024)
	se.SetSCTPMaxMessageSize(256 * 1024)
	se.SetSCTPRTOMin(150 * time.Millisecond)
	se.SetSCTPRTOMax(2 * time.Second)
	se.SetSCTPMinCwnd(1024 * 1024)
	se.SetSCTPFastRtxWnd(1024 * 1024)
	se.SetSCTPCwndCAStep(256 * 1024)
	se.EnableSCTPZeroChecksum(true)

	var udpConn *net.UDPConn
	var udpMux ice.UDPMux
	var localPort int
	if cb.customNet != nil {
		se.SetNet(cb.customNet)
		// Exercise the same shared ICE socket on a virtual test network.
		if conn, err := cb.customNet.ListenPacket("udp4", "0.0.0.0:0"); err == nil {
			if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
				localPort = addr.Port
			}
			udpMux = ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: conn, Net: cb.customNet})
			se.SetICEUDPMux(udpMux)
			se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
		}
	} else if conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0}); err == nil {
		_ = conn.SetReadBuffer(4 * 1024 * 1024)
		_ = conn.SetWriteBuffer(4 * 1024 * 1024)
		udpConn = conn
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			localPort = addr.Port
		}
		udpMux = webrtc.NewICEUDPMux(nil, conn)
		se.SetICEUDPMux(udpMux)
		se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	} else {
		log.Printf("[Community/Mesh] failed to bind shared UDP mux socket: %v", err)
	}

	return &MeshManager{
		localID:   localPeerID,
		cb:        cb,
		api:       webrtc.NewAPI(webrtc.WithSettingEngine(se)),
		udpConn:   udpConn,
		udpMux:    udpMux,
		localPort: localPort,
		peers:     make(map[string]*peerLink),
		roomPeers: make(map[string]map[string]struct{}),
		roomTotal: make(map[string]int),
		seenMsgs:  make(map[string]time.Time),
	}
}

// LocalUDPPort returns the shared UDP mux port used for all WebRTC ICE traffic (0 if unavailable).
func (m *MeshManager) LocalUDPPort() int {
	return m.localPort
}

// Close terminates all active WebRTC peer connections.
func (m *MeshManager) Close() {
	m.closed.Store(true)
	m.mu.Lock()
	links := make([]*peerLink, 0, len(m.peers))
	for _, pl := range m.peers {
		links = append(links, pl)
	}
	m.peers = make(map[string]*peerLink)
	m.mu.Unlock()
	for _, pl := range links {
		_ = pl.pc.Close()
	}
	if m.udpMux != nil {
		_ = m.udpMux.Close()
	}
	if m.udpConn != nil {
		_ = m.udpConn.Close()
	}
}

// MarkSeen returns true if msgID has not been seen recently (and records it).
func (m *MeshManager) MarkSeen(msgID string) bool {
	if msgID == "" {
		return true
	}
	now := time.Now()
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	if len(m.seenMsgs) > 50000 {
		cutoff := now.Add(-10 * time.Minute)
		for k, ts := range m.seenMsgs {
			if ts.Before(cutoff) {
				delete(m.seenMsgs, k)
			}
		}
	}
	if _, exists := m.seenMsgs[msgID]; exists {
		return false
	}
	m.seenMsgs[msgID] = now
	return true
}

func isLinkHealthy(pl *peerLink) bool {
	if pl == nil || !pl.ready.Load() {
		return false
	}
	st := pl.pc.ConnectionState()
	if st == webrtc.PeerConnectionStateDisconnected ||
		st == webrtc.PeerConnectionStateFailed ||
		st == webrtc.PeerConnectionStateClosed {
		return false
	}
	pl.mu.Lock()
	ctrl := pl.ctrlDC
	chat := pl.chatDC
	pl.mu.Unlock()
	if ctrl == nil || ctrl.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	if chat == nil || chat.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	return true
}

// Reconcile checks room peers and re-establishes any missing or stale WebRTC links.
func (m *MeshManager) Reconcile() {
	if m.closed.Load() {
		return
	}
	type target struct {
		rid string
		pid string
	}
	var toConnect []target
	var toClose []*peerLink
	var closedIDs []string

	m.mu.Lock()
	for rid, set := range m.roomPeers {
		for pid := range set {
			if pid == m.localID {
				continue
			}
			if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(pid) {
				continue
			}
			pl := m.peers[pid]
			if pl == nil {
				toConnect = append(toConnect, target{rid: rid, pid: pid})
				continue
			}
			if !isLinkHealthy(pl) {
				st := pl.pc.ConnectionState()
				age := time.Since(pl.createdAt)
				var resetAfter time.Duration
				switch st {
				case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
					resetAfter = 4 * time.Second
				case webrtc.PeerConnectionStateDisconnected:
					resetAfter = 12 * time.Second
				default:
					// Give slow STUN/ICE/answer round-trips (e.g. >10s over VPN) time to complete
					// instead of thrashing the PeerConnection every 8s.
					resetAfter = 30 * time.Second
				}
				if age >= resetAfter {
					delete(m.peers, pid)
					wasReady := pl.ready.Swap(false)
					log.Printf("[Community/Mesh] Reconcile resetting unhealthy peer %s (conn=%s ice=%s ready=%v handshaked=%v age=%s threshold=%s)",
						pid, st, pl.pc.ICEConnectionState(), wasReady, pl.handshaked.Load(), age.Round(time.Millisecond), resetAfter)
					toClose = append(toClose, pl)
					if wasReady {
						closedIDs = append(closedIDs, pid)
					}
					toConnect = append(toConnect, target{rid: rid, pid: pid})
				}
			}
		}
	}
	m.mu.Unlock()

	for _, pl := range toClose {
		go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(pl.pc)
	}
	if m.cb.onPeerClosed != nil {
		for _, pid := range closedIDs {
			m.cb.onPeerClosed(pid)
		}
	}
	seen := make(map[string]struct{}, len(toConnect))
	for _, t := range toConnect {
		if _, dup := seen[t.pid]; dup {
			continue
		}
		seen[t.pid] = struct{}{}
		m.ensurePeerConnection(t.pid, t.rid, signalproto.PurposeMesh)
	}
}

// HandleRoomPeers updates the room membership view and initiates connections to assigned neighbors.
func (m *MeshManager) HandleRoomPeers(p signalproto.RoomPeersPayload) {
	var staleLinks []*peerLink
	m.mu.Lock()
	m.roomTotal[p.RendezvousID] = p.TotalCount
	set := make(map[string]struct{}, len(p.Peers))
	for _, pid := range p.Peers {
		if pid != m.localID {
			set[pid] = struct{}{}
			if existing := m.peers[pid]; existing != nil && !isLinkHealthy(existing) {
				st := existing.pc.ConnectionState()
				if existing.ready.Load() || time.Since(existing.createdAt) >= 2*time.Second ||
					st == webrtc.PeerConnectionStateDisconnected ||
					st == webrtc.PeerConnectionStateFailed ||
					st == webrtc.PeerConnectionStateClosed {
					delete(m.peers, pid)
					existing.ready.Store(false)
					staleLinks = append(staleLinks, existing)
				}
			}
		}
	}
	m.roomPeers[p.RendezvousID] = set
	m.mu.Unlock()

	for _, stale := range staleLinks {
		go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(stale.pc)
	}

	for _, pid := range p.Peers {
		if pid == m.localID {
			continue
		}
		if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(pid) {
			continue
		}
		m.ensurePeerConnection(pid, p.RendezvousID, signalproto.PurposeMesh)
	}
}

// HandlePeerJoined registers a newly joined peer in a small/medium room.
func (m *MeshManager) HandlePeerJoined(p signalproto.PeerPresencePayload) {
	if p.PeerID == m.localID {
		return
	}
	m.mu.Lock()
	m.roomTotal[p.RendezvousID] = p.TotalCount
	if m.roomPeers[p.RendezvousID] == nil {
		m.roomPeers[p.RendezvousID] = make(map[string]struct{})
	}
	m.roomPeers[p.RendezvousID][p.PeerID] = struct{}{}
	stale := m.peers[p.PeerID]
	if stale != nil && !stale.ready.Load() {
		if stale.purpose == signalproto.PurposeDM || time.Since(stale.createdAt) >= 2*time.Second {
			// Remote peer just rejoined: discard any stale unanswered/offline PeerConnection.
			delete(m.peers, p.PeerID)
		} else {
			if p.RendezvousID != "" {
				stale.mu.Lock()
				stale.rooms[p.RendezvousID] = struct{}{}
				stale.mu.Unlock()
			}
			stale = nil
		}
	} else {
		stale = nil
	}
	m.mu.Unlock()
	if stale != nil {
		go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(stale.pc)
	}

	m.ensurePeerConnection(p.PeerID, p.RendezvousID, signalproto.PurposeMesh)
}

// HandlePeerLeft removes a departed peer from a room's membership set.
func (m *MeshManager) HandlePeerLeft(p signalproto.PeerPresencePayload) {
	m.mu.Lock()
	m.roomTotal[p.RendezvousID] = p.TotalCount
	if set := m.roomPeers[p.RendezvousID]; set != nil {
		delete(set, p.PeerID)
	}
	pl := m.peers[p.PeerID]
	stillNeeded := false
	for _, set := range m.roomPeers {
		if _, ok := set[p.PeerID]; ok {
			stillNeeded = true
			break
		}
	}
	if !stillNeeded && pl != nil {
		delete(m.peers, p.PeerID)
	}
	m.mu.Unlock()

	if !stillNeeded && pl != nil {
		go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(pl.pc)
		if m.cb.onPeerClosed != nil {
			m.cb.onPeerClosed(p.PeerID)
		}
	}
}

// DisconnectPeer forcefully closes a connection (e.g. immediately after ban).
func (m *MeshManager) DisconnectPeer(peerID string) {
	m.mu.Lock()
	pl := m.peers[peerID]
	delete(m.peers, peerID)
	for _, set := range m.roomPeers {
		delete(set, peerID)
	}
	m.mu.Unlock()
	if pl != nil {
		_ = pl.pc.Close()
		if m.cb.onPeerClosed != nil {
			m.cb.onPeerClosed(peerID)
		}
	}
}

// EnsureDirectConnection establishes a direct on-demand WebRTC connection (for DM or Swarm).
func (m *MeshManager) EnsureDirectConnection(peerID, rendezvousID, purpose string) error {
	if peerID == "" || peerID == m.localID {
		return errors.New("invalid peerId")
	}
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl != nil && pl.ready.Load() {
		return nil
	}
	m.getOrCreateLink(peerID, rendezvousID, purpose, true)
	return nil
}

func (m *MeshManager) ensurePeerConnection(remotePeerID, rendezvousID, purpose string) {
	if m.closed.Load() || remotePeerID == m.localID {
		return
	}
	// Deterministic glare prevention: only the lexicographically smaller PeerID creates the offer.
	shouldOffer := m.localID < remotePeerID
	m.getOrCreateLink(remotePeerID, rendezvousID, purpose, shouldOffer)
}

func (m *MeshManager) getOrCreateLink(remotePeerID, rendezvousID, purpose string, initiateOffer bool) *peerLink {
	m.mu.Lock()
	if existing := m.peers[remotePeerID]; existing != nil {
		if rendezvousID != "" {
			existing.mu.Lock()
			existing.rooms[rendezvousID] = struct{}{}
			existing.mu.Unlock()
		}
		m.mu.Unlock()
		return existing
	}

	iceServers := []webrtc.ICEServer{{URLs: []string{"stun:stun.l.google.com:19302"}}}
	if m.cb.getICEServers != nil {
		if custom := m.cb.getICEServers(); len(custom) > 0 {
			iceServers = custom
		}
	}
	if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
		iceServers = filterICEServersByGeoIP(cf, iceServers)
	}
	pc, err := m.api.NewPeerConnection(webrtc.Configuration{ICEServers: iceServers})
	if err != nil {
		m.mu.Unlock()
		log.Printf("[Community/Mesh] failed to create PeerConnection for %s: %v", remotePeerID, err)
		return nil
	}

	pl := &peerLink{
		peerID:     remotePeerID,
		purpose:    purpose,
		createdAt:  time.Now(),
		pc:         pc,
		rooms:      make(map[string]struct{}),
		swarmLowCh: make(chan struct{}, 1),
	}
	if rendezvousID != "" {
		pl.rooms[rendezvousID] = struct{}{}
	}
	pl.connType.Store("connecting")
	pl.lastActive.Store(time.Now().Unix())
	m.peers[remotePeerID] = pl
	m.mu.Unlock()

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		m.mu.RLock()
		current := m.peers[remotePeerID] == pl
		m.mu.RUnlock()
		if !current {
			return
		}
		b, err := json.Marshal(c.ToJSON())
		if err != nil {
			return
		}
		_ = m.cb.sendSignal(signalproto.SignalPayload{
			TargetPeerID: remotePeerID,
			RendezvousID: rendezvousID,
			Purpose:      purpose,
			Kind:         signalproto.SignalICE,
			Data:         string(b),
		})
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if state == webrtc.ICEConnectionStateConnected || state == webrtc.ICEConnectionStateCompleted {
			m.updateConnectionType(pl)
		}
	})

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateConnected:
			log.Printf("[Community/Mesh] peer %s connection state: connected (ice=%s)", remotePeerID, pc.ICEConnectionState())
			m.updateConnectionType(pl)
			if pl.handshaked.Load() {
				pl.mu.Lock()
				ctrl := pl.ctrlDC
				pl.mu.Unlock()
				if ctrl != nil && ctrl.ReadyState() == webrtc.DataChannelStateOpen {
					pl.ready.Store(true)
				}
			}
			go func() {
				time.Sleep(1500 * time.Millisecond)
				m.mu.RLock()
				current := m.peers[remotePeerID] == pl
				m.mu.RUnlock()
				if current && pl.pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
					m.updateConnectionType(pl)
				}
			}()
		case webrtc.PeerConnectionStateDisconnected:
			log.Printf("[Community/Mesh] peer %s connection state: disconnected (ice=%s)", remotePeerID, pc.ICEConnectionState())
			if pl.ready.Swap(false) && m.cb.onPeerClosed != nil {
				m.cb.onPeerClosed(remotePeerID)
			}
			go func() {
				time.Sleep(10 * time.Second)
				m.mu.Lock()
				stillSame := m.peers[remotePeerID] == pl
				stillDisc := pl.pc.ConnectionState() == webrtc.PeerConnectionStateDisconnected
				if stillSame && stillDisc {
					delete(m.peers, remotePeerID)
				}
				m.mu.Unlock()
				if stillSame && stillDisc {
					pl.ready.Store(false)
					_ = pl.pc.Close()
					if m.cb.onPeerClosed != nil {
						m.cb.onPeerClosed(remotePeerID)
					}
				}
			}()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			if state == webrtc.PeerConnectionStateFailed {
				log.Printf("[Community/Mesh] peer %s connection failed (ice=%s)", remotePeerID, pc.ICEConnectionState())
			}
			m.mu.Lock()
			if m.peers[remotePeerID] == pl {
				delete(m.peers, remotePeerID)
			}
			m.mu.Unlock()
			pl.ready.Store(false)
			if m.cb.onPeerClosed != nil {
				m.cb.onPeerClosed(remotePeerID)
			}
		}
	})

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		m.attachDataChannel(pl, dc)
	})

	if initiateOffer {
		for _, name := range []string{ChannelCtrl, ChannelChat, ChannelMedia, ChannelSwarm} {
			var dcInit *webrtc.DataChannelInit
			if name == ChannelSwarm {
				ordered := false
				dcInit = &webrtc.DataChannelInit{Ordered: &ordered}
			}
			dc, err := pc.CreateDataChannel(name, dcInit)
			if err != nil {
				log.Printf("[Community/Mesh] failed to create channel %s: %v", name, err)
				continue
			}
			m.attachDataChannel(pl, dc)
		}
		offer, err := pc.CreateOffer(nil)
		if err != nil {
			log.Printf("[Community/Mesh] CreateOffer failed for %s: %v", remotePeerID, err)
			return pl
		}
		if err := pc.SetLocalDescription(offer); err != nil {
			log.Printf("[Community/Mesh] SetLocalDescription failed for %s: %v", remotePeerID, err)
			return pl
		}
		m.mu.RLock()
		current := m.peers[remotePeerID] == pl
		m.mu.RUnlock()
		if !current {
			return pl
		}
		b, _ := json.Marshal(offer)
		if err := m.cb.sendSignal(signalproto.SignalPayload{
			TargetPeerID: remotePeerID,
			RendezvousID: rendezvousID,
			Purpose:      purpose,
			Kind:         signalproto.SignalOffer,
			Data:         string(b),
		}); err != nil {
			log.Printf("[Community/Mesh] sendSignal(offer) failed for %s: %v", remotePeerID, err)
		} else {
			log.Printf("[Community/Mesh] sent offer to %s (purpose=%s, bytes=%d)", remotePeerID, purpose, len(b))
		}
	}

	return pl
}

func (m *MeshManager) attachDataChannel(pl *peerLink, dc *webrtc.DataChannel) {
	label := dc.Label()
	pl.mu.Lock()
	switch label {
	case ChannelCtrl:
		pl.ctrlDC = dc
	case ChannelChat:
		pl.chatDC = dc
	case ChannelMedia:
		pl.mediaDC = dc
	case ChannelSwarm:
		pl.swarmDC = dc
		dc.SetBufferedAmountLowThreshold(swarmBufferLowWater)
		dc.OnBufferedAmountLow(func() {
			if pl.swarmLowCh != nil {
				select {
				case pl.swarmLowCh <- struct{}{}:
				default:
				}
			}
			pl.mu.Lock()
			cb := pl.onSwarmLow
			pl.mu.Unlock()
			if cb != nil {
				cb()
			}
		})
	}
	pl.mu.Unlock()

	dc.OnOpen(func() {
		pl.lastActive.Store(time.Now().Unix())
		if label == ChannelCtrl {
			m.sendHandshake(pl)
		} else if label == ChannelChat && pl.ready.Load() && m.cb.onChatOpen != nil {
			go m.cb.onChatOpen(pl.peerID)
		}
	})

	if label == ChannelCtrl {
		dc.OnClose(func() {
			m.mu.RLock()
			isCurrent := m.peers[pl.peerID] == pl
			m.mu.RUnlock()
			if pl.ready.Swap(false) && isCurrent && m.cb.onPeerClosed != nil {
				m.cb.onPeerClosed(pl.peerID)
			}
		})
	} else if label == ChannelSwarm {
		dc.OnClose(func() {
			if pl.swarmLowCh != nil {
				select {
				case pl.swarmLowCh <- struct{}{}:
				default:
				}
			}
		})
	}

	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		pl.lastActive.Store(time.Now().Unix())
		switch label {
		case ChannelCtrl:
			var cm CtrlMessage
			if json.Unmarshal(msg.Data, &cm) != nil {
				return
			}
			if cm.Type == "handshake" && cm.Bundle != nil {
				if _, _, err := cm.Bundle.Verify(); err != nil || cm.Bundle.PeerID != pl.peerID {
					log.Printf("[Community/Mesh] rejected invalid handshake from %s: %v", pl.peerID, err)
					m.DisconnectPeer(pl.peerID)
					return
				}
				pl.mu.Lock()
				for _, rid := range cm.Rooms {
					pl.rooms[rid] = struct{}{}
				}
				pl.mu.Unlock()
				pl.handshaked.Store(true)
				pl.ready.Store(true)
				log.Printf("[Community/Mesh] peer %s handshake complete (rooms=%d)", pl.peerID, len(cm.Rooms))
				m.updateConnectionType(pl)
				if m.cb.onPeerReady != nil {
					m.cb.onPeerReady(pl.peerID, *cm.Bundle, cm.Rooms)
				}
				return
			}
			if m.cb.onCtrl != nil {
				m.cb.onCtrl(pl.peerID, cm)
			}
		case ChannelChat:
			if m.cb.onChat != nil {
				m.cb.onChat(pl.peerID, msg.Data)
			}
		case ChannelMedia:
			if m.cb.onMedia != nil {
				m.cb.onMedia(pl.peerID, msg.Data)
			}
		case ChannelSwarm:
			if m.cb.onSwarm != nil {
				m.cb.onSwarm(pl.peerID, msg.Data)
			}
		}
	})
}

func (m *MeshManager) sendHandshake(pl *peerLink) {
	if m.cb.getLocalBundle == nil {
		return
	}
	bundle := m.cb.getLocalBundle()
	var rooms []string
	if m.cb.getJoinedRooms != nil {
		rooms = m.cb.getJoinedRooms()
	}
	_ = m.SendCtrl(pl.peerID, CtrlMessage{
		Type:   "handshake",
		Bundle: &bundle,
		Rooms:  rooms,
	})
}

// HandleSignal processes incoming WebRTC offer/answer/ICE from the signaling server.
func (m *MeshManager) HandleSignal(p signalproto.SignalPayload) {
	if m.closed.Load() || p.FromPeerID == "" || p.FromPeerID == m.localID {
		return
	}
	if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(p.FromPeerID) {
		return
	}

	if p.Kind == signalproto.SignalOffer {
		var toClose *peerLink
		m.mu.Lock()
		existing := m.peers[p.FromPeerID]
		if existing != nil {
			hasLocal := existing.pc.LocalDescription() != nil
			if hasLocal && m.localID < p.FromPeerID && !existing.ready.Load() && time.Since(existing.createdAt) < 2*time.Second {
				// Deterministic glare guard: smaller PeerID wins simultaneous fresh offer.
				m.mu.Unlock()
				return
			}
			if existing.iceSet.Load() || existing.ready.Load() || hasLocal || existing.pc.ConnectionState() != webrtc.PeerConnectionStateNew {
				delete(m.peers, p.FromPeerID)
				existing.ready.Store(false)
				toClose = existing
			}
		}
		m.mu.Unlock()
		if toClose != nil {
			go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(toClose.pc)
		}
	}

	pl := m.getOrCreateLink(p.FromPeerID, p.RendezvousID, p.Purpose, false)
	if pl == nil {
		return
	}

	switch p.Kind {
	case signalproto.SignalOffer:
		log.Printf("[Community/Mesh] received %s from %s (purpose=%s, bytes=%d)", p.Kind, p.FromPeerID, p.Purpose, len(p.Data))
		var offer webrtc.SessionDescription
		if json.Unmarshal([]byte(p.Data), &offer) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
			offer.SDP = filterSDPByGeoIP(cf, offer.SDP)
		}
		if err := pl.pc.SetRemoteDescription(offer); err != nil {
			log.Printf("[Community/Mesh] SetRemoteDescription(offer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		m.mu.Lock()
		if m.peers[p.FromPeerID] == pl {
			pl.createdAt = time.Now()
		}
		m.mu.Unlock()
		pl.iceSet.Store(true)
		m.flushPendingICE(pl)
		answer, err := pl.pc.CreateAnswer(nil)
		if err != nil {
			log.Printf("[Community/Mesh] CreateAnswer failed for %s: %v", p.FromPeerID, err)
			return
		}
		if err := pl.pc.SetLocalDescription(answer); err != nil {
			log.Printf("[Community/Mesh] SetLocalDescription(answer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		b, _ := json.Marshal(answer)
		if err := m.cb.sendSignal(signalproto.SignalPayload{
			TargetPeerID: p.FromPeerID,
			RendezvousID: p.RendezvousID,
			Purpose:      p.Purpose,
			Kind:         signalproto.SignalAnswer,
			Data:         string(b),
		}); err != nil {
			log.Printf("[Community/Mesh] sendSignal(answer) failed for %s: %v", p.FromPeerID, err)
		} else {
			log.Printf("[Community/Mesh] sent answer to %s (purpose=%s, bytes=%d)", p.FromPeerID, p.Purpose, len(b))
		}
	case signalproto.SignalAnswer:
		log.Printf("[Community/Mesh] received %s from %s (purpose=%s, bytes=%d)", p.Kind, p.FromPeerID, p.Purpose, len(p.Data))
		var answer webrtc.SessionDescription
		if json.Unmarshal([]byte(p.Data), &answer) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
			answer.SDP = filterSDPByGeoIP(cf, answer.SDP)
		}
		if err := pl.pc.SetRemoteDescription(answer); err != nil {
			log.Printf("[Community/Mesh] SetRemoteDescription(answer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		m.mu.Lock()
		if m.peers[p.FromPeerID] == pl {
			pl.createdAt = time.Now()
		}
		m.mu.Unlock()
		pl.iceSet.Store(true)
		m.flushPendingICE(pl)
	case signalproto.SignalICE:
		var cand webrtc.ICECandidateInit
		if json.Unmarshal([]byte(p.Data), &cand) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() && !isICECandidateAllowed(cf, cand.Candidate) {
			log.Printf("[Community/Mesh] [GeoIP] Dropped disallowed ICE candidate from %s: %s", p.FromPeerID, cand.Candidate)
			return
		}
		if pl.iceSet.Load() {
			_ = pl.pc.AddICECandidate(cand)
		} else {
			pl.mu.Lock()
			pl.pendingICE = append(pl.pendingICE, cand)
			pl.mu.Unlock()
		}
	}
}

func (m *MeshManager) flushPendingICE(pl *peerLink) {
	pl.mu.Lock()
	pending := pl.pendingICE
	pl.pendingICE = nil
	pl.mu.Unlock()
	for _, c := range pending {
		_ = pl.pc.AddICECandidate(c)
	}
}

func (m *MeshManager) updateConnectionType(pl *peerLink) {
	stats := pl.pc.GetStats()
	localCandidates := make(map[string]webrtc.ICECandidateStats)
	remoteCandidates := make(map[string]webrtc.ICECandidateStats)
	var selectedPair *webrtc.ICECandidatePairStats
	for _, s := range stats {
		switch v := s.(type) {
		case webrtc.ICECandidateStats:
			if v.Type == webrtc.StatsTypeLocalCandidate {
				localCandidates[v.ID] = v
			} else if v.Type == webrtc.StatsTypeRemoteCandidate {
				remoteCandidates[v.ID] = v
			}
		case webrtc.ICECandidatePairStats:
			if v.Nominated && v.State == webrtc.StatsICECandidatePairStateSucceeded {
				cp := v
				selectedPair = &cp
			}
		}
	}
	if selectedPair == nil {
		return
	}
	lc := localCandidates[selectedPair.LocalCandidateID]
	rc := remoteCandidates[selectedPair.RemoteCandidateID]
	if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
		if ip := net.ParseIP(rc.IP); ip != nil && cf.IsIPBlockedFor(geoip.SubsystemP2P, ip) {
			log.Printf("[Community/Mesh] [GeoIP] Closing disallowed peer %s after ICE selection (remote=%s)", pl.peerID, rc.IP)
			m.mu.Lock()
			if m.peers[pl.peerID] == pl {
				delete(m.peers, pl.peerID)
			}
			m.mu.Unlock()
			pl.ready.Store(false)
			_ = pl.pc.Close()
			if m.cb.onPeerClosed != nil {
				m.cb.onPeerClosed(pl.peerID)
			}
			return
		}
	}
	var nextType string
	var isRelayed bool
	if lc.CandidateType == webrtc.ICECandidateTypeRelay || rc.CandidateType == webrtc.ICECandidateTypeRelay {
		isRelayed = true
		nextType = "relay-turn"
	} else if lc.CandidateType == webrtc.ICECandidateTypeSrflx || rc.CandidateType == webrtc.ICECandidateTypeSrflx ||
		lc.CandidateType == webrtc.ICECandidateTypePrflx || rc.CandidateType == webrtc.ICECandidateTypePrflx {
		isRelayed = false
		nextType = "direct-stun"
	} else {
		isRelayed = false
		nextType = "direct-lan"
	}
	prevType, _ := pl.connType.Load().(string)
	pl.relayed.Store(isRelayed)
	pl.connType.Store(nextType)
	if prevType != nextType {
		log.Printf("[Community/Mesh] peer %s connection type: %s local=%s(%s:%d) remote=%s(%s:%d) rtt=%.1fms",
			pl.peerID, nextType,
			lc.CandidateType, lc.IP, lc.Port,
			rc.CandidateType, rc.IP, rc.Port,
			selectedPair.CurrentRoundTripTime*1000.0)
	}
}

// PeerStats returns ICE candidate pair and RTT diagnostics for peerID.
func (m *MeshManager) PeerStats(peerID string) PeerLinkStats {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return PeerLinkStats{ConnType: "offline"}
	}
	out := PeerLinkStats{
		ConnType: m.PeerConnType(peerID),
		Relayed:  pl.relayed.Load(),
	}
	stats := pl.pc.GetStats()
	localCandidates := make(map[string]webrtc.ICECandidateStats)
	remoteCandidates := make(map[string]webrtc.ICECandidateStats)
	var selectedPair *webrtc.ICECandidatePairStats
	for _, s := range stats {
		switch v := s.(type) {
		case webrtc.ICECandidateStats:
			if v.Type == webrtc.StatsTypeLocalCandidate {
				localCandidates[v.ID] = v
			} else if v.Type == webrtc.StatsTypeRemoteCandidate {
				remoteCandidates[v.ID] = v
			}
		case webrtc.ICECandidatePairStats:
			if v.Nominated && v.State == webrtc.StatsICECandidatePairStateSucceeded {
				cp := v
				selectedPair = &cp
			}
		}
	}
	if selectedPair != nil {
		lc := localCandidates[selectedPair.LocalCandidateID]
		rc := remoteCandidates[selectedPair.RemoteCandidateID]
		out.LocalType = lc.CandidateType.String()
		out.LocalAddr = lc.IP
		out.LocalPort = lc.Port
		out.RemoteType = rc.CandidateType.String()
		out.RemoteAddr = rc.IP
		out.RemotePort = rc.Port
		out.RTTMs = selectedPair.CurrentRoundTripTime * 1000.0
		out.BytesReceived = selectedPair.BytesReceived
		out.BytesSent = selectedPair.BytesSent
	}
	return out
}

// RefreshConnectionTypes re-queries WebRTC ICE stats for ready peers whose connection type is not yet resolved.
func (m *MeshManager) RefreshConnectionTypes() {
	m.mu.RLock()
	links := make([]*peerLink, 0, len(m.peers))
	for _, pl := range m.peers {
		if pl.ready.Load() {
			if ct, _ := pl.connType.Load().(string); ct == "" || ct == "connecting" {
				links = append(links, pl)
			}
		}
	}
	m.mu.RUnlock()
	for _, pl := range links {
		m.updateConnectionType(pl)
	}
}

// IsPeerConnected reports whether a peer's ctrl channel completed handshake.
func (m *MeshManager) IsPeerConnected(peerID string) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	return pl != nil && pl.ready.Load()
}

// IsRelayed reports whether traffic to peerID traverses a TURN relay.
func (m *MeshManager) IsRelayed(peerID string) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	return pl != nil && pl.relayed.Load()
}

// PeerConnType returns "direct-lan", "direct-stun", "relay-turn", "connecting", or "offline".
func (m *MeshManager) PeerConnType(peerID string) string {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return "offline"
	}
	if ct, ok := pl.connType.Load().(string); ok && ct != "" {
		return ct
	}
	return "connecting"
}

// ConnectedPeersCount returns the total number of handshaked peers.
func (m *MeshManager) ConnectedPeersCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, pl := range m.peers {
		if pl.ready.Load() {
			n++
		}
	}
	return n
}

// RoomOnlineCount returns the server-reported online count (or locally connected count fallback).
func (m *MeshManager) RoomOnlineCount(rendezvousID string) (total int, isLarge bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t := m.roomTotal[rendezvousID]
	if t == 0 {
		t = 1
		for _, pl := range m.peers {
			if pl.ready.Load() {
				pl.mu.Lock()
				_, in := pl.rooms[rendezvousID]
				pl.mu.Unlock()
				if in {
					t++
				}
			}
		}
	}
	return t, t > signalproto.FullMeshThreshold
}

// ConnectedRoomPeers returns PeerIDs currently connected and participating in rendezvousID.
func (m *MeshManager) ConnectedRoomPeers(rendezvousID string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0)
	for pid, pl := range m.peers {
		if !pl.ready.Load() {
			continue
		}
		pl.mu.Lock()
		_, in := pl.rooms[rendezvousID]
		pl.mu.Unlock()
		if in {
			out = append(out, pid)
		}
	}
	return out
}

// SendCtrl sends a control JSON message to peerID.
func (m *MeshManager) SendCtrl(peerID string, msg CtrlMessage) error {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return errors.New("peer not connected")
	}
	pl.mu.Lock()
	dc := pl.ctrlDC
	pl.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("ctrl channel not open")
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return dc.SendText(string(b))
}

// BroadcastCtrl sends a control message to all connected peers in rendezvousID.
func (m *MeshManager) BroadcastCtrl(rendezvousID string, msg CtrlMessage, excludePeerID string) {
	for _, pid := range m.ConnectedRoomPeers(rendezvousID) {
		if pid == excludePeerID {
			continue
		}
		_ = m.SendCtrl(pid, msg)
	}
}

// BroadcastCtrlAll sends a control message to all currently ready connected peers.
func (m *MeshManager) BroadcastCtrlAll(msg CtrlMessage) {
	m.mu.RLock()
	peers := make([]string, 0, len(m.peers))
	for pid, pl := range m.peers {
		if pl.ready.Load() {
			peers = append(peers, pid)
		}
	}
	m.mu.RUnlock()
	for _, pid := range peers {
		_ = m.SendCtrl(pid, msg)
	}
}

// SendChat sends raw bytes over the "chat" DataChannel.
func (m *MeshManager) SendChat(peerID string, raw []byte) error {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return errors.New("peer not connected")
	}
	pl.mu.Lock()
	dc := pl.chatDC
	pl.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("chat channel not open")
	}
	return dc.Send(raw)
}

// BroadcastChat sends raw bytes to all connected peers in rendezvousID (for Full Mesh / Gossip).
func (m *MeshManager) BroadcastChat(rendezvousID string, raw []byte, excludePeerID string) {
	for _, pid := range m.ConnectedRoomPeers(rendezvousID) {
		if pid == excludePeerID {
			continue
		}
		_ = m.SendChat(pid, raw)
	}
}

// SendMedia sends a MediaFrame over the "media" DataChannel.
func (m *MeshManager) SendMedia(peerID string, frame MediaFrame) error {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return errors.New("peer not connected")
	}
	pl.mu.Lock()
	dc := pl.mediaDC
	pl.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("media channel not open")
	}
	b, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return dc.Send(b)
}

// SendSwarm sends binary chunk-protocol bytes over the "swarm" DataChannel.
func (m *MeshManager) SendSwarm(peerID string, raw []byte) error {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return errors.New("peer not connected")
	}
	pl.mu.Lock()
	dc := pl.swarmDC
	pl.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("swarm channel not open")
	}
	return dc.Send(raw)
}

// CtrlBufferedAmount reports pending buffered bytes on peer's ctrl DataChannel.
func (m *MeshManager) CtrlBufferedAmount(peerID string) uint64 {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return 0
	}
	pl.mu.Lock()
	dc := pl.ctrlDC
	pl.mu.Unlock()
	if dc == nil {
		return 0
	}
	return dc.BufferedAmount()
}

// MediaBufferedAmount reports pending buffered bytes on peer's media DataChannel.
func (m *MeshManager) MediaBufferedAmount(peerID string) uint64 {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return 0
	}
	pl.mu.Lock()
	dc := pl.mediaDC
	pl.mu.Unlock()
	if dc == nil {
		return 0
	}
	return dc.BufferedAmount()
}

// IsPeerInRendezvous reports whether peerID is connected and announced membership in rendezvousID.
func (m *MeshManager) IsPeerInRendezvous(peerID, rendezvousID string) bool {
	if peerID == "" || rendezvousID == "" {
		return false
	}
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil || !pl.ready.Load() {
		return false
	}
	pl.mu.Lock()
	_, in := pl.rooms[rendezvousID]
	pl.mu.Unlock()
	return in
}

// SwarmBufferedAmount reports pending buffered bytes on peer's swarm DataChannel.
func (m *MeshManager) SwarmBufferedAmount(peerID string) uint64 {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return 0
	}
	pl.mu.Lock()
	dc := pl.swarmDC
	pl.mu.Unlock()
	if dc == nil {
		return 0
	}
	return dc.BufferedAmount()
}

// WaitSwarmBufferLow blocks when peer's swarm DataChannel buffer exceeds maxBuffered,
// waiting until it drains to min(maxBuffered, dc.BufferedAmountLowThreshold()) so
// OnBufferedAmountLow wakes immediately without hitting a polling dead-zone.
func (m *MeshManager) WaitSwarmBufferLow(ctx context.Context, peerID string, maxBuffered uint64) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	if pl == nil {
		return false
	}
	pl.mu.Lock()
	dc := pl.swarmDC
	lowCh := pl.swarmLowCh
	pl.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	lastAmount := dc.BufferedAmount()
	if lastAmount <= maxBuffered {
		return true
	}

	targetLow := dc.BufferedAmountLowThreshold()
	if targetLow == 0 || targetLow > maxBuffered {
		targetLow = maxBuffered
	}

	lastProgress := time.Now()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-lowCh:
		case <-ticker.C:
		}
		if dc.ReadyState() != webrtc.DataChannelStateOpen {
			return false
		}
		cur := dc.BufferedAmount()
		if cur <= targetLow {
			return true
		}
		if cur < lastAmount {
			lastAmount = cur
			lastProgress = time.Now()
		} else if time.Since(lastProgress) >= 25*time.Second {
			log.Printf("[Community/Mesh] swarm buffer stalled for peer %s (buffered=%d)", peerID, cur)
			return false
		}
	}
}
