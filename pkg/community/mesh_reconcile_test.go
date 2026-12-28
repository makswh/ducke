package community

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"gamevault/pkg/signalproto"
)

func TestMeshReconcile_RespectsHandshakeWindowAndResetsFailed(t *testing.T) {
	var sentSignals int
	m := NewMeshManager("local-peer", meshCallbacks{
		sendSignal: func(p signalproto.SignalPayload) error {
			sentSignals++
			return nil
		},
	})
	defer m.Close()

	const rid = "room-rid-1"
	const remote = "remote-peer-z" // remote > local so local initiates offer

	pc, err := m.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	pl := &peerLink{
		peerID:    remote,
		purpose:   signalproto.PurposeMesh,
		createdAt: time.Now().Add(-15 * time.Second), // 15s old: past old 8s threshold, inside new 30s threshold
		pc:        pc,
		rooms:     map[string]struct{}{rid: {}},
	}

	m.mu.Lock()
	m.roomPeers[rid] = map[string]struct{}{remote: {}}
	m.peers[remote] = pl
	m.mu.Unlock()

	// 1. Fresh New/Connecting peer aged 15s MUST NOT be reset (remote peer may take ~11s to answer).
	m.Reconcile()
	m.mu.RLock()
	kept := m.peers[remote] == pl
	m.mu.RUnlock()
	if !kept {
		t.Fatal("expected Reconcile to keep PeerConnection in New state at age 15s (< 30s)")
	}
	if sentSignals != 0 {
		t.Fatalf("expected 0 replacement offers at age 15s, got %d", sentSignals)
	}

	// 2. Peer aged 35s (> 30s) in New state MUST be reset and re-offered.
	m.mu.Lock()
	pl.createdAt = time.Now().Add(-35 * time.Second)
	m.mu.Unlock()
	m.Reconcile()
	m.mu.RLock()
	replaced := m.peers[remote] != pl
	m.mu.RUnlock()
	if !replaced {
		t.Fatal("expected Reconcile to replace stalled New PeerConnection at age 35s (>= 30s)")
	}
	if sentSignals == 0 {
		t.Fatal("expected replacement offer to be sent after resetting stalled peer")
	}

	// 3. Closed peer aged 5s (>= 4s) MUST be reset promptly.
	pcClosed, err := m.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection closed: %v", err)
	}
	_ = pcClosed.Close()
	plClosed := &peerLink{
		peerID:    remote,
		purpose:   signalproto.PurposeMesh,
		createdAt: time.Now().Add(-5 * time.Second),
		pc:        pcClosed,
		rooms:     map[string]struct{}{rid: {}},
	}
	prevSignals := sentSignals
	m.mu.Lock()
	m.peers[remote] = plClosed
	m.mu.Unlock()
	m.Reconcile()
	m.mu.RLock()
	closedReplaced := m.peers[remote] != plClosed
	m.mu.RUnlock()
	if !closedReplaced {
		t.Fatal("expected Reconcile to replace closed PeerConnection at age 5s (>= 4s)")
	}
	if sentSignals <= prevSignals {
		t.Fatal("expected Reconcile to send a new offer after replacing closed peer")
	}
}

func TestHasSTUNServer(t *testing.T) {
	if hasSTUNServer(nil) {
		t.Fatal("expected false for nil servers")
	}
	turnOnly := []webrtc.ICEServer{{URLs: []string{"turn:212.113.98.240:3478?transport=udp"}}}
	if hasSTUNServer(turnOnly) {
		t.Fatal("expected false when only TURN server is present")
	}
	withSTUN := []webrtc.ICEServer{
		{URLs: []string{"stun:212.113.98.240:3478", "stun:stun.l.google.com:19302"}},
		{URLs: []string{"turn:212.113.98.240:3478?transport=udp"}},
	}
	if !hasSTUNServer(withSTUN) {
		t.Fatal("expected true when STUN server is already present")
	}
}
