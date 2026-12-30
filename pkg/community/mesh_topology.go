package community

import (
	"errors"
	"log"
	"time"

	"gamevault/pkg/signalproto"
	"github.com/pion/webrtc/v4"
)

type linkToClose struct {
	pl     *peerLink
	notify bool
}

type peerRoomEvent struct {
	peerID       string
	rendezvousID string
}

// LeaveRoom removes rendezvousID from local topology state and closes mesh-only peers
// that no longer share any room with us.
func (m *MeshManager) LeaveRoom(rendezvousID string) {
	if rendezvousID == "" {
		return
	}
	var closing []linkToClose

	m.mu.Lock()
	delete(m.roomPeers, rendezvousID)
	delete(m.roomTotal, rendezvousID)
	delete(m.roomIsLarge, rendezvousID)
	delete(m.lastRefresh, rendezvousID)

	for pid, pl := range m.peers {
		pl.mu.Lock()
		delete(pl.rooms, rendezvousID)
		remRooms := len(pl.rooms)
		pl.mu.Unlock()

		if pl.purpose != signalproto.PurposeMesh || remRooms > 0 {
			continue
		}
		if m.isPeerInAnyRoomLocked(pid) {
			continue
		}
		wasCurrent, wasReady := m.detachLinkLocked(pid, pl)
		closing = append(closing, linkToClose{pl: pl, notify: wasCurrent && wasReady})
	}
	m.mu.Unlock()

	for _, c := range closing {
		m.closeLinkAsync(c.pl, c.notify)
	}
}

func (m *MeshManager) isPeerInAnyRoomLocked(peerID string) bool {
	for _, set := range m.roomPeers {
		if _, ok := set[peerID]; ok {
			return true
		}
	}
	return false
}

// resetThresholdForState returns how long an unhealthy PeerConnection is tolerated before reset.
func resetThresholdForState(st webrtc.PeerConnectionState) time.Duration {
	switch st {
	case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
		return 4 * time.Second
	case webrtc.PeerConnectionStateDisconnected:
		return 12 * time.Second
	default:
		// Give slow STUN/ICE/answer round-trips (e.g. >10s over VPN) time to complete
		// instead of thrashing the PeerConnection every 8s.
		return 30 * time.Second
	}
}

// Reconcile checks room peers, sweeps idle/stale non-room links, prunes expired caches,
// and re-establishes any missing or stalled WebRTC links.
func (m *MeshManager) Reconcile() {
	if m.closed.Load() {
		return
	}
	m.pruneEarlyICE()
	m.PruneSeen(seenDefaultMaxAge)

	type target struct {
		rid        string
		pid        string
		forceOffer bool
	}
	var toConnect []target
	var closing []linkToClose
	now := time.Now()
	seenRoomPeers := make(map[string]struct{})

	m.mu.Lock()
	for rid, set := range m.roomPeers {
		isLarge := m.roomIsLarge[rid]
		for pid := range set {
			if pid == m.localID {
				continue
			}
			seenRoomPeers[pid] = struct{}{}
			if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(pid) {
				continue
			}
			pl := m.peers[pid]
			if pl == nil {
				toConnect = append(toConnect, target{rid: rid, pid: pid, forceOffer: isLarge})
				continue
			}
			if pl.pc == nil {
				continue
			}
			if !isLinkHealthy(pl) {
				st := pl.pc.ConnectionState()
				age := now.Sub(pl.createdAt)
				resetAfter := resetThresholdForState(st)
				if age >= resetAfter {
					hadLocalOffer := pl.pc.LocalDescription() != nil
					wasCurrent, wasReady := m.detachLinkLocked(pid, pl)
					log.Printf("[Community/Mesh] Reconcile resetting unhealthy peer %s (conn=%s ice=%s ready=%v handshaked=%v age=%s threshold=%s)",
						pid, st, pl.pc.ICEConnectionState(), wasReady, pl.handshaked.Load(), age.Round(time.Millisecond), resetAfter)
					closing = append(closing, linkToClose{pl: pl, notify: wasCurrent && wasReady})
					// Recover passively-waiting peers that never received an offer from a remote peer.
					toConnect = append(toConnect, target{rid: rid, pid: pid, forceOffer: isLarge || !hadLocalOffer})
				}
			}
		}
	}

	// Sweep orphan or long-idle non-room links (e.g. DM / Swarm connections).
	for pid, pl := range m.peers {
		if _, inRoom := seenRoomPeers[pid]; inRoom || pl.pc == nil {
			continue
		}
		if !isLinkHealthy(pl) {
			st := pl.pc.ConnectionState()
			age := now.Sub(pl.createdAt)
			if age >= resetThresholdForState(st) {
				wasCurrent, wasReady := m.detachLinkLocked(pid, pl)
				closing = append(closing, linkToClose{pl: pl, notify: wasCurrent && wasReady})
			}
			continue
		}
		lastAct := pl.lastActive.Load()
		if lastAct > 0 && now.Sub(time.Unix(lastAct, 0)) >= idleDirectLinkTTL {
			wasCurrent, wasReady := m.detachLinkLocked(pid, pl)
			closing = append(closing, linkToClose{pl: pl, notify: wasCurrent && wasReady})
		}
	}
	m.mu.Unlock()

	for _, c := range closing {
		m.closeLinkAsync(c.pl, c.notify)
	}
	seen := make(map[string]struct{}, len(toConnect))
	for _, t := range toConnect {
		if _, dup := seen[t.pid]; dup {
			continue
		}
		seen[t.pid] = struct{}{}
		if t.forceOffer {
			m.getOrCreateLink(t.pid, t.rid, signalproto.PurposeMesh, true)
		} else {
			m.ensurePeerConnection(t.pid, t.rid, signalproto.PurposeMesh)
		}
	}
}

// RoomsNeedingRefresh returns large-room rendezvous IDs whose connected neighbor count
// dropped below minPeers and whose refresh cooldown has elapsed.
func (m *MeshManager) RoomsNeedingRefresh(minPeers int, cooldown time.Duration) []string {
	if minPeers <= 0 {
		minPeers = 6
	}
	now := time.Now()
	var out []string
	m.mu.Lock()
	for rid, total := range m.roomTotal {
		if total <= signalproto.FullMeshThreshold {
			continue
		}
		if cooldown > 0 {
			if last, ok := m.lastRefresh[rid]; ok && now.Sub(last) < cooldown {
				continue
			}
		}
		connected := 0
		for _, pl := range m.peers {
			if !pl.ready.Load() {
				continue
			}
			pl.mu.Lock()
			_, in := pl.rooms[rid]
			pl.mu.Unlock()
			if in {
				connected++
			}
		}
		if connected < minPeers {
			m.lastRefresh[rid] = now
			out = append(out, rid)
		}
	}
	m.mu.Unlock()
	return out
}

// HandleRoomPeers updates the room membership view and initiates connections to assigned neighbors.
func (m *MeshManager) HandleRoomPeers(p signalproto.RoomPeersPayload) {
	var closing []linkToClose
	var joinedRoomEvents []peerRoomEvent

	m.mu.Lock()
	prevSet := m.roomPeers[p.RendezvousID]
	m.roomTotal[p.RendezvousID] = p.TotalCount
	m.roomIsLarge[p.RendezvousID] = !p.IsFullList
	set := make(map[string]struct{}, len(p.Peers))
	for _, pid := range p.Peers {
		if pid == m.localID {
			continue
		}
		set[pid] = struct{}{}
		existing := m.peers[pid]
		if existing == nil {
			continue
		}
		if isLinkHealthy(existing) {
			if p.RendezvousID != "" {
				existing.mu.Lock()
				_, had := existing.rooms[p.RendezvousID]
				if !had {
					existing.rooms[p.RendezvousID] = struct{}{}
				}
				existing.mu.Unlock()
				if !had {
					joinedRoomEvents = append(joinedRoomEvents, peerRoomEvent{peerID: pid, rendezvousID: p.RendezvousID})
				}
			}
			continue
		}
		if existing.pc == nil {
			continue
		}
		st := existing.pc.ConnectionState()
		if existing.ready.Load() || time.Since(existing.createdAt) >= 2*time.Second ||
			st == webrtc.PeerConnectionStateDisconnected ||
			st == webrtc.PeerConnectionStateFailed ||
			st == webrtc.PeerConnectionStateClosed {
			wasCurrent, wasReady := m.detachLinkLocked(pid, existing)
			closing = append(closing, linkToClose{pl: existing, notify: wasCurrent && wasReady})
		}
	}
	m.roomPeers[p.RendezvousID] = set

	// In full-mesh snapshots, remove departed peers from this room's membership.
	if p.IsFullList && len(prevSet) > 0 {
		for pid := range prevSet {
			if _, stillPresent := set[pid]; stillPresent {
				continue
			}
			pl := m.peers[pid]
			if pl == nil {
				continue
			}
			pl.mu.Lock()
			delete(pl.rooms, p.RendezvousID)
			remRooms := len(pl.rooms)
			pl.mu.Unlock()
			if pl.purpose == signalproto.PurposeMesh && remRooms == 0 && !m.isPeerInAnyRoomLocked(pid) {
				wasCurrent, wasReady := m.detachLinkLocked(pid, pl)
				closing = append(closing, linkToClose{pl: pl, notify: wasCurrent && wasReady})
			}
		}
	}
	m.mu.Unlock()

	for _, c := range closing {
		m.closeLinkAsync(c.pl, c.notify)
	}
	if m.cb.onPeerJoinedRoom != nil {
		for _, ev := range joinedRoomEvents {
			m.cb.onPeerJoinedRoom(ev.peerID, ev.rendezvousID)
		}
	}

	proactiveOffer := !p.IsFullList
	for _, pid := range p.Peers {
		if pid == m.localID {
			continue
		}
		if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(pid) {
			continue
		}
		if proactiveOffer {
			m.getOrCreateLink(pid, p.RendezvousID, signalproto.PurposeMesh, true)
		} else {
			m.ensurePeerConnection(pid, p.RendezvousID, signalproto.PurposeMesh)
		}
	}
}

// HandlePeerJoined registers a newly joined peer in a small/medium room.
func (m *MeshManager) HandlePeerJoined(p signalproto.PeerPresencePayload) {
	if p.PeerID == m.localID {
		return
	}
	if m.cb.isPeerBannedInAny != nil && m.cb.isPeerBannedInAny(p.PeerID) {
		return
	}
	var stale *peerLink
	var joinedNewRoom bool

	m.mu.Lock()
	m.roomTotal[p.RendezvousID] = p.TotalCount
	if m.roomPeers[p.RendezvousID] == nil {
		m.roomPeers[p.RendezvousID] = make(map[string]struct{})
	}
	m.roomPeers[p.RendezvousID][p.PeerID] = struct{}{}
	existing := m.peers[p.PeerID]
	if existing != nil && existing.ready.Load() {
		if p.RendezvousID != "" {
			existing.mu.Lock()
			_, had := existing.rooms[p.RendezvousID]
			if !had {
				existing.rooms[p.RendezvousID] = struct{}{}
				joinedNewRoom = true
			}
			existing.mu.Unlock()
		}
	} else if existing != nil && !existing.ready.Load() {
		if existing.purpose == signalproto.PurposeDM || time.Since(existing.createdAt) >= 2*time.Second {
			// Remote peer just rejoined: discard any stale unanswered/offline PeerConnection.
			m.detachLinkLocked(p.PeerID, existing)
			stale = existing
		} else if p.RendezvousID != "" {
			existing.mu.Lock()
			existing.rooms[p.RendezvousID] = struct{}{}
			existing.mu.Unlock()
		}
	}
	m.mu.Unlock()

	if stale != nil {
		m.closeLinkAsync(stale, false)
	}
	if joinedNewRoom && m.cb.onPeerJoinedRoom != nil {
		m.cb.onPeerJoinedRoom(p.PeerID, p.RendezvousID)
	}

	m.ensurePeerConnection(p.PeerID, p.RendezvousID, signalproto.PurposeMesh)
}

// HandlePeerLeft removes a departed peer from a room's membership set.
func (m *MeshManager) HandlePeerLeft(p signalproto.PeerPresencePayload) {
	var closing *peerLink
	var notify bool

	m.mu.Lock()
	m.roomTotal[p.RendezvousID] = p.TotalCount
	if set := m.roomPeers[p.RendezvousID]; set != nil {
		delete(set, p.PeerID)
	}
	pl := m.peers[p.PeerID]
	if pl != nil && p.RendezvousID != "" {
		pl.mu.Lock()
		delete(pl.rooms, p.RendezvousID)
		pl.mu.Unlock()
	}
	stillNeeded := m.isPeerInAnyRoomLocked(p.PeerID)
	if !stillNeeded && pl != nil {
		wasCurrent, wasReady := m.detachLinkLocked(p.PeerID, pl)
		closing = pl
		notify = wasCurrent && wasReady
	}
	m.mu.Unlock()

	if closing != nil {
		m.closeLinkAsync(closing, notify)
	}
}

// DisconnectPeer forcefully closes a connection (e.g. immediately after ban).
func (m *MeshManager) DisconnectPeer(peerID string) {
	m.mu.Lock()
	pl := m.peers[peerID]
	var wasCurrent, wasReady bool
	if pl != nil {
		wasCurrent, wasReady = m.detachLinkLocked(peerID, pl)
	}
	for _, set := range m.roomPeers {
		delete(set, peerID)
	}
	m.mu.Unlock()
	if pl != nil {
		m.closeLinkAsync(pl, wasCurrent && wasReady)
	}
}

// ReconnectPeer tears down any existing WebRTC connection to peerID and initiates a fresh offer.
func (m *MeshManager) ReconnectPeer(peerID string) error {
	if peerID == "" || peerID == m.localID {
		return errors.New("некорректный peerId")
	}
	if m.closed.Load() {
		return errors.New("сеть сообщества остановлена")
	}
	var primaryRid string
	purpose := signalproto.PurposeDM
	var closing *peerLink
	var notify bool

	m.mu.Lock()
	for rid, set := range m.roomPeers {
		if _, ok := set[peerID]; ok {
			primaryRid = rid
			purpose = signalproto.PurposeMesh
			break
		}
	}
	pl := m.peers[peerID]
	if pl != nil {
		if primaryRid == "" {
			pl.mu.Lock()
			for rid := range pl.rooms {
				primaryRid = rid
				purpose = signalproto.PurposeMesh
				break
			}
			pl.mu.Unlock()
		}
		wasCurrent, wasReady := m.detachLinkLocked(peerID, pl)
		closing = pl
		notify = wasCurrent && wasReady
	}
	delete(m.earlyICE, peerID)
	m.mu.Unlock()

	if closing != nil {
		m.closeLinkAsync(closing, notify)
	}
	m.getOrCreateLink(peerID, primaryRid, purpose, true)
	return nil
}

// ReconnectRelayedPeers triggers a fresh direct P2P handshake for all relayed peers in rendezvousID (or all rooms if empty).
func (m *MeshManager) ReconnectRelayedPeers(rendezvousID string) int {
	var targets []string
	m.mu.RLock()
	for pid, pl := range m.peers {
		if !pl.ready.Load() || !pl.relayed.Load() {
			continue
		}
		if rendezvousID != "" {
			pl.mu.Lock()
			_, inRoom := pl.rooms[rendezvousID]
			pl.mu.Unlock()
			if !inRoom {
				continue
			}
		}
		targets = append(targets, pid)
	}
	m.mu.RUnlock()
	count := 0
	for _, pid := range targets {
		if m.ReconnectPeer(pid) == nil {
			count++
		}
	}
	return count
}
