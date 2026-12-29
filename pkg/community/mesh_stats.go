package community

import (
	"log"
	"net"

	"gamevault/pkg/geoip"
	"github.com/pion/webrtc/v4"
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

// extractSelectedICEPair returns the nominated, succeeded ICE candidate pair and its endpoints.
func extractSelectedICEPair(pc *webrtc.PeerConnection) (local, remote webrtc.ICECandidateStats, pair webrtc.ICECandidatePairStats, ok bool) {
	if pc == nil {
		return local, remote, pair, false
	}
	stats := pc.GetStats()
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
		return local, remote, pair, false
	}
	return localCandidates[selectedPair.LocalCandidateID], remoteCandidates[selectedPair.RemoteCandidateID], *selectedPair, true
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
	_, rc, _, ok := extractSelectedICEPair(pl.pc)
	if !ok {
		return false
	}
	ip := net.ParseIP(rc.IP)
	if ip == nil || !cf.IsIPBlockedFor(geoip.SubsystemP2P, ip) {
		return false
	}
	log.Printf("[Community/Mesh] [GeoIP] Closing disallowed peer %s (remote=%s)", pl.peerID, rc.IP)
	m.mu.Lock()
	wasCurrent, wasReady := m.detachLinkLocked(pl.peerID, pl)
	m.mu.Unlock()
	m.closeLinkAsync(pl, wasCurrent && wasReady)
	return true
}

func (m *MeshManager) updateConnectionType(pl *peerLink) {
	lc, rc, selectedPair, ok := extractSelectedICEPair(pl.pc)
	if !ok {
		return
	}
	if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
		if ip := net.ParseIP(rc.IP); ip != nil && cf.IsIPBlockedFor(geoip.SubsystemP2P, ip) {
			log.Printf("[Community/Mesh] [GeoIP] Closing disallowed peer %s after ICE selection (remote=%s)", pl.peerID, rc.IP)
			m.mu.Lock()
			wasCurrent, wasReady := m.detachLinkLocked(pl.peerID, pl)
			m.mu.Unlock()
			m.closeLinkAsync(pl, wasCurrent && wasReady)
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
		if m.cb.onConnTypeChanged != nil {
			m.cb.onConnTypeChanged(pl.peerID, nextType)
		}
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
	if lc, rc, selectedPair, ok := extractSelectedICEPair(pl.pc); ok {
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
