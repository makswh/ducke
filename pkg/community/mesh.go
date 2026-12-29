package community

import (
	"crypto/ed25519"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/geoip"
	"gamevault/pkg/signalproto"
	"github.com/pion/ice/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"
)

const (
	swarmBufferLowWater  uint64 = 4 * 1024 * 1024 // 4 MiB: OnBufferedAmountLow trigger
	swarmBufferHighWater uint64 = 8 * 1024 * 1024 // 8 MiB: sender pause watermark

	earlyICEMaxPerPeer = 16
	earlyICETTL        = 10 * time.Second
	seenDefaultMaxAge  = 10 * time.Minute
	seenPruneThreshold = 50000
	idleDirectLinkTTL  = 15 * time.Minute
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
	onPeerJoinedRoom  func(peerID, rendezvousID string)
	onConnTypeChanged func(peerID, connType string)
	onChatOpen        func(peerID string)
	onPeerClosed      func(peerID string)
	onCtrl            func(peerID string, msg CtrlMessage)
	onChat            func(peerID string, raw []byte)
	onMedia           func(peerID string, raw []byte)
	onSwarm           func(peerID string, raw []byte)
	customNet         transport.Net // optional override for deterministic vnet tests
}

type earlyICEBucket struct {
	cands     []webrtc.ICECandidateInit
	updatedAt time.Time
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
	sigMu      sync.Mutex // serializes SDP/ICE operations on pc
	closedOnce sync.Once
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

	mu          sync.RWMutex
	peers       map[string]*peerLink
	roomPeers   map[string]map[string]struct{} // rendezvousId -> known peerIds
	roomTotal   map[string]int                 // rendezvousId -> total peers reported by server
	roomIsLarge map[string]bool                // rendezvousId -> partial mesh (> FullMeshThreshold)
	lastRefresh map[string]time.Time           // rendezvousId -> last neighbor refresh attempt

	earlyICEMu sync.Mutex
	earlyICE   map[string]*earlyICEBucket

	seenMu   sync.Mutex
	seenMsgs map[string]time.Time

	countryFilter atomic.Pointer[geoip.CountryFilter]
	closed        atomic.Bool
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
		localID:     localPeerID,
		cb:          cb,
		api:         webrtc.NewAPI(webrtc.WithSettingEngine(se)),
		udpConn:     udpConn,
		udpMux:      udpMux,
		localPort:   localPort,
		peers:       make(map[string]*peerLink),
		roomPeers:   make(map[string]map[string]struct{}),
		roomTotal:   make(map[string]int),
		roomIsLarge: make(map[string]bool),
		lastRefresh: make(map[string]time.Time),
		earlyICE:    make(map[string]*earlyICEBucket),
		seenMsgs:    make(map[string]time.Time),
	}
}

// LocalUDPPort returns the shared UDP mux port used for all WebRTC ICE traffic (0 if unavailable).
func (m *MeshManager) LocalUDPPort() int {
	return m.localPort
}

// detachLinkLocked removes pl from m.peers only if it is still the active entry for peerID.
// It always clears pl.ready and returns whether pl was current and whether it had been ready.
func (m *MeshManager) detachLinkLocked(peerID string, pl *peerLink) (wasCurrent, wasReady bool) {
	if pl == nil {
		return false, false
	}
	wasCurrent = m.peers[peerID] == pl
	if wasCurrent {
		delete(m.peers, peerID)
	}
	wasReady = pl.ready.Swap(false)
	return wasCurrent, wasReady
}

// closeLinkAsync closes pl.pc at most once and invokes onPeerClosed at most once when notify is true.
func (m *MeshManager) closeLinkAsync(pl *peerLink, notify bool) {
	if pl == nil {
		return
	}
	pl.closedOnce.Do(func() {
		if pl.pc != nil {
			go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(pl.pc)
		}
		if notify && m.cb.onPeerClosed != nil {
			m.cb.onPeerClosed(pl.peerID)
		}
	})
}

// Close terminates all active WebRTC peer connections and clears transient state.
func (m *MeshManager) Close() {
	m.closed.Store(true)
	m.mu.Lock()
	links := make([]*peerLink, 0, len(m.peers))
	for _, pl := range m.peers {
		pl.ready.Store(false)
		links = append(links, pl)
	}
	m.peers = make(map[string]*peerLink)
	m.roomPeers = make(map[string]map[string]struct{})
	m.roomTotal = make(map[string]int)
	m.roomIsLarge = make(map[string]bool)
	m.lastRefresh = make(map[string]time.Time)
	m.mu.Unlock()

	m.earlyICEMu.Lock()
	clear(m.earlyICE)
	m.earlyICEMu.Unlock()

	for _, pl := range links {
		pl.closedOnce.Do(func() {
			if pl.pc != nil {
				_ = pl.pc.Close()
			}
		})
	}
	if m.udpMux != nil {
		_ = m.udpMux.Close()
	}
	if m.udpConn != nil {
		_ = m.udpConn.Close()
	}
}

// IsSeen reports whether msgID has already been recorded recently without inserting it.
func (m *MeshManager) IsSeen(msgID string) bool {
	if msgID == "" {
		return false
	}
	m.seenMu.Lock()
	_, exists := m.seenMsgs[msgID]
	m.seenMu.Unlock()
	return exists
}

// MarkSeen returns true if msgID has not been seen recently (and records it).
func (m *MeshManager) MarkSeen(msgID string) bool {
	if msgID == "" {
		return true
	}
	now := time.Now()
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	if len(m.seenMsgs) > seenPruneThreshold {
		cutoff := now.Add(-seenDefaultMaxAge)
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

// PruneSeen removes seenMsgs entries older than maxAge.
func (m *MeshManager) PruneSeen(maxAge time.Duration) {
	if maxAge <= 0 {
		maxAge = seenDefaultMaxAge
	}
	cutoff := time.Now().Add(-maxAge)
	m.seenMu.Lock()
	for k, ts := range m.seenMsgs {
		if ts.Before(cutoff) {
			delete(m.seenMsgs, k)
		}
	}
	m.seenMu.Unlock()
}

func isLinkHealthy(pl *peerLink) bool {
	if pl == nil || pl.pc == nil || !pl.ready.Load() {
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
