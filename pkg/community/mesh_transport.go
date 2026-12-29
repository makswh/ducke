package community

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"gamevault/pkg/signalproto"
	"github.com/pion/webrtc/v4"
)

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
				if pl.handshaked.Load() {
					return
				}
				if _, _, err := cm.Bundle.Verify(); err != nil || cm.Bundle.PeerID != pl.peerID {
					log.Printf("[Community/Mesh] rejected invalid handshake from %s: %v", pl.peerID, err)
					m.DisconnectPeer(pl.peerID)
					return
				}
				var allowedRooms map[string]struct{}
				if m.cb.getJoinedRooms != nil {
					jr := m.cb.getJoinedRooms()
					allowedRooms = make(map[string]struct{}, len(jr))
					for _, r := range jr {
						allowedRooms[r] = struct{}{}
					}
				}
				pl.mu.Lock()
				limit := len(cm.Rooms)
				if limit > 256 {
					limit = 256
				}
				acceptedRooms := make([]string, 0, limit)
				for _, rid := range cm.Rooms[:limit] {
					if !signalproto.IsValidRendezvousID(rid) {
						continue
					}
					if allowedRooms != nil {
						if _, ok := allowedRooms[rid]; !ok {
							continue
						}
					}
					pl.rooms[rid] = struct{}{}
					acceptedRooms = append(acceptedRooms, rid)
				}
				pl.mu.Unlock()
				pl.handshaked.Store(true)
				pl.ready.Store(true)
				log.Printf("[Community/Mesh] peer %s handshake complete (rooms=%d)", pl.peerID, len(acceptedRooms))
				m.updateConnectionType(pl)
				if m.cb.onPeerReady != nil {
					m.cb.onPeerReady(pl.peerID, *cm.Bundle, acceptedRooms)
				}
				return
			}
			if !pl.handshaked.Load() {
				return
			}
			if m.cb.onCtrl != nil {
				m.cb.onCtrl(pl.peerID, cm)
			}
		case ChannelChat:
			if !pl.handshaked.Load() {
				return
			}
			if m.cb.onChat != nil {
				m.cb.onChat(pl.peerID, msg.Data)
			}
		case ChannelMedia:
			if !pl.handshaked.Load() {
				return
			}
			if m.cb.onMedia != nil {
				m.cb.onMedia(pl.peerID, msg.Data)
			}
		case ChannelSwarm:
			if !pl.handshaked.Load() {
				return
			}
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

// IsPeerConnected reports whether a peer's ctrl channel completed handshake.
func (m *MeshManager) IsPeerConnected(peerID string) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	return pl != nil && pl.ready.Load()
}

// IsPeerDirectConnected reports whether peerID is ready and connected directly (not via TURN).
func (m *MeshManager) IsPeerDirectConnected(peerID string) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	return pl != nil && pl.ready.Load() && !pl.relayed.Load()
}

// DirectConnectedPeers returns all ready peer IDs connected directly (not via TURN).
func (m *MeshManager) DirectConnectedPeers() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.peers))
	for pid, pl := range m.peers {
		if pl.ready.Load() && !pl.relayed.Load() {
			out = append(out, pid)
		}
	}
	return out
}

// IsRelayed reports whether traffic to peerID traverses a TURN relay.
func (m *MeshManager) IsRelayed(peerID string) bool {
	m.mu.RLock()
	pl := m.peers[peerID]
	m.mu.RUnlock()
	return pl != nil && pl.relayed.Load()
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
