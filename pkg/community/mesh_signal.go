package community

import (
	"encoding/json"
	"errors"
	"log"
	"time"

	"gamevault/pkg/signalproto"
	"github.com/pion/webrtc/v4"
)

func (m *MeshManager) bufferEarlyICE(peerID string, cand webrtc.ICECandidateInit) {
	now := time.Now()
	m.earlyICEMu.Lock()
	defer m.earlyICEMu.Unlock()
	if m.earlyICE == nil {
		m.earlyICE = make(map[string]*earlyICEBucket)
	}
	for k, b := range m.earlyICE {
		if now.Sub(b.updatedAt) > earlyICETTL {
			delete(m.earlyICE, k)
		}
	}
	b := m.earlyICE[peerID]
	if b == nil {
		b = &earlyICEBucket{
			cands:     make([]webrtc.ICECandidateInit, 0, 4),
			updatedAt: now,
		}
		m.earlyICE[peerID] = b
	}
	if len(b.cands) < earlyICEMaxPerPeer {
		b.cands = append(b.cands, cand)
		b.updatedAt = now
	}
}

func (m *MeshManager) drainEarlyICE(peerID string) []webrtc.ICECandidateInit {
	now := time.Now()
	m.earlyICEMu.Lock()
	b := m.earlyICE[peerID]
	delete(m.earlyICE, peerID)
	m.earlyICEMu.Unlock()
	if b == nil || now.Sub(b.updatedAt) > earlyICETTL {
		return nil
	}
	return b.cands
}

func (m *MeshManager) pruneEarlyICE() {
	now := time.Now()
	m.earlyICEMu.Lock()
	for k, b := range m.earlyICE {
		if now.Sub(b.updatedAt) > earlyICETTL {
			delete(m.earlyICE, k)
		}
	}
	m.earlyICEMu.Unlock()
}

func (m *MeshManager) clearEarlyICE(peerID string) {
	if peerID == "" {
		return
	}
	m.earlyICEMu.Lock()
	delete(m.earlyICE, peerID)
	m.earlyICEMu.Unlock()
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
			m.mu.RLock()
			isCurrent := m.peers[remotePeerID] == pl
			m.mu.RUnlock()
			if isCurrent && pl.ready.Swap(false) && m.cb.onPeerClosed != nil {
				m.cb.onPeerClosed(remotePeerID)
			}
			go func() {
				time.Sleep(10 * time.Second)
				m.mu.Lock()
				stillSame := m.peers[remotePeerID] == pl
				stillDisc := pl.pc.ConnectionState() == webrtc.PeerConnectionStateDisconnected
				var wasReady bool
				if stillSame && stillDisc {
					_, wasReady = m.detachLinkLocked(remotePeerID, pl)
				}
				m.mu.Unlock()
				if stillSame && stillDisc {
					m.closeLinkAsync(pl, wasReady)
				}
			}()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			if state == webrtc.PeerConnectionStateFailed {
				log.Printf("[Community/Mesh] peer %s connection failed (ice=%s)", remotePeerID, pc.ICEConnectionState())
			}
			m.mu.Lock()
			wasCurrent, wasReady := m.detachLinkLocked(remotePeerID, pl)
			m.mu.Unlock()
			if wasCurrent && wasReady {
				m.closeLinkAsync(pl, true)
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
		pl.sigMu.Lock()
		offer, err := pc.CreateOffer(nil)
		if err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] CreateOffer failed for %s: %v", remotePeerID, err)
			m.mu.Lock()
			m.detachLinkLocked(remotePeerID, pl)
			m.mu.Unlock()
			m.closeLinkAsync(pl, false)
			return nil
		}
		if err := pc.SetLocalDescription(offer); err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] SetLocalDescription failed for %s: %v", remotePeerID, err)
			m.mu.Lock()
			m.detachLinkLocked(remotePeerID, pl)
			m.mu.Unlock()
			m.closeLinkAsync(pl, false)
			return nil
		}
		pl.sigMu.Unlock()

		m.mu.RLock()
		current := m.peers[remotePeerID] == pl
		m.mu.RUnlock()
		if !current {
			m.closeLinkAsync(pl, false)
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

// HandleSignal processes incoming WebRTC offer/answer/ICE from the signaling server.
func (m *MeshManager) HandleSignal(p signalproto.SignalPayload) {
	if m.closed.Load() || p.FromPeerID == "" || p.FromPeerID == m.localID {
		return
	}
	if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(p.FromPeerID) {
		return
	}

	switch p.Kind {
	case signalproto.SignalAnswer:
		m.mu.RLock()
		pl := m.peers[p.FromPeerID]
		m.mu.RUnlock()
		if pl == nil || pl.pc == nil || pl.pc.LocalDescription() == nil {
			return
		}
		log.Printf("[Community/Mesh] received %s from %s (purpose=%s, bytes=%d)", p.Kind, p.FromPeerID, p.Purpose, len(p.Data))
		var answer webrtc.SessionDescription
		if json.Unmarshal([]byte(p.Data), &answer) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
			answer.SDP = filterSDPByGeoIP(cf, answer.SDP)
		}
		pl.sigMu.Lock()
		if err := pl.pc.SetRemoteDescription(answer); err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] SetRemoteDescription(answer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		m.mu.Lock()
		if m.peers[p.FromPeerID] == pl {
			pl.createdAt = time.Now()
		}
		m.mu.Unlock()
		pl.iceSet.Store(true)
		m.flushPendingICELocked(pl)
		pl.sigMu.Unlock()
		return

	case signalproto.SignalICE:
		var cand webrtc.ICECandidateInit
		if json.Unmarshal([]byte(p.Data), &cand) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() && !isICECandidateAllowed(cf, cand.Candidate) {
			log.Printf("[Community/Mesh] [GeoIP] Dropped disallowed ICE candidate from %s: %s", p.FromPeerID, cand.Candidate)
			return
		}
		m.mu.RLock()
		pl := m.peers[p.FromPeerID]
		m.mu.RUnlock()
		if pl == nil || pl.pc == nil {
			m.bufferEarlyICE(p.FromPeerID, cand)
			return
		}
		if pl.iceSet.Load() {
			pl.sigMu.Lock()
			_ = pl.pc.AddICECandidate(cand)
			pl.sigMu.Unlock()
		} else {
			pl.mu.Lock()
			if len(pl.pendingICE) < 64 {
				pl.pendingICE = append(pl.pendingICE, cand)
			}
			pl.mu.Unlock()
		}
		return

	case signalproto.SignalOffer:
		var toClose *peerLink
		m.mu.Lock()
		existing := m.peers[p.FromPeerID]
		if existing != nil && existing.pc != nil {
			hasLocal := existing.pc.LocalDescription() != nil
			if hasLocal && m.localID < p.FromPeerID && !existing.ready.Load() && time.Since(existing.createdAt) < 2*time.Second {
				// Deterministic glare guard: smaller PeerID wins simultaneous fresh offer.
				m.mu.Unlock()
				return
			}
			if existing.iceSet.Load() || existing.ready.Load() || hasLocal || existing.pc.ConnectionState() != webrtc.PeerConnectionStateNew {
				m.detachLinkLocked(p.FromPeerID, existing)
				toClose = existing
			}
		}
		m.mu.Unlock()
		if toClose != nil {
			m.closeLinkAsync(toClose, false)
		}

		pl := m.getOrCreateLink(p.FromPeerID, p.RendezvousID, p.Purpose, false)
		if pl == nil || pl.pc == nil {
			return
		}
		if early := m.drainEarlyICE(p.FromPeerID); len(early) > 0 {
			pl.mu.Lock()
			for _, c := range early {
				if len(pl.pendingICE) < 64 {
					pl.pendingICE = append(pl.pendingICE, c)
				}
			}
			pl.mu.Unlock()
		}

		log.Printf("[Community/Mesh] received %s from %s (purpose=%s, bytes=%d)", p.Kind, p.FromPeerID, p.Purpose, len(p.Data))
		var offer webrtc.SessionDescription
		if json.Unmarshal([]byte(p.Data), &offer) != nil {
			return
		}
		if cf := m.countryFilter.Load(); cf != nil && cf.IsActive() {
			offer.SDP = filterSDPByGeoIP(cf, offer.SDP)
		}
		pl.sigMu.Lock()
		if err := pl.pc.SetRemoteDescription(offer); err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] SetRemoteDescription(offer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		m.mu.Lock()
		if m.peers[p.FromPeerID] == pl {
			pl.createdAt = time.Now()
		}
		m.mu.Unlock()
		pl.iceSet.Store(true)
		m.flushPendingICELocked(pl)
		answer, err := pl.pc.CreateAnswer(nil)
		if err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] CreateAnswer failed for %s: %v", p.FromPeerID, err)
			return
		}
		if err := pl.pc.SetLocalDescription(answer); err != nil {
			pl.sigMu.Unlock()
			log.Printf("[Community/Mesh] SetLocalDescription(answer) failed for %s: %v", p.FromPeerID, err)
			return
		}
		pl.sigMu.Unlock()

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
	}
}

// flushPendingICELocked adds queued ICE candidates; caller must hold pl.sigMu.
func (m *MeshManager) flushPendingICELocked(pl *peerLink) {
	pl.mu.Lock()
	pending := pl.pendingICE
	pl.pendingICE = nil
	pl.mu.Unlock()
	for _, c := range pending {
		_ = pl.pc.AddICECandidate(c)
	}
}
