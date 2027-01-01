package community

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/signalproto"
	"github.com/pion/webrtc/v4"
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

func TestMesh_MultiRoomJoinTriggersSyncAndLeaveCleansRoom(t *testing.T) {
	var joinedEvents []string
	var closedCount atomic.Int32
	m := NewMeshManager("local-peer", meshCallbacks{
		onPeerJoinedRoom: func(peerID, rid string) {
			joinedEvents = append(joinedEvents, peerID+":"+rid)
		},
		onPeerClosed: func(peerID string) {
			closedCount.Add(1)
		},
		sendSignal: func(p signalproto.SignalPayload) error { return nil },
	})
	defer m.Close()

	const ridA = "room-a"
	const ridB = "room-b"
	const peerID = "peer-z"

	pl := &peerLink{
		peerID:    peerID,
		purpose:   signalproto.PurposeMesh,
		createdAt: time.Now(),
		rooms:     map[string]struct{}{ridA: {}},
	}
	pl.ready.Store(true)
	m.mu.Lock()
	m.peers[peerID] = pl
	m.roomPeers[ridA] = map[string]struct{}{peerID: {}}
	m.roomTotal[ridA] = 2
	m.mu.Unlock()

	// Peer joins second room -> onPeerJoinedRoom fires once
	m.HandlePeerJoined(signalproto.PeerPresencePayload{
		RendezvousID: ridB,
		PeerID:       peerID,
		TotalCount:   2,
	})
	m.HandlePeerJoined(signalproto.PeerPresencePayload{
		RendezvousID: ridB,
		PeerID:       peerID,
		TotalCount:   2,
	})
	if len(joinedEvents) != 1 || joinedEvents[0] != peerID+":"+ridB {
		t.Fatalf("expected exactly one join event for %s:%s, got %v", peerID, ridB, joinedEvents)
	}
	if !m.IsPeerInRendezvous(peerID, ridA) || !m.IsPeerInRendezvous(peerID, ridB) {
		t.Fatal("expected peer present in both rooms")
	}

	// Peer leaves Room A -> must be removed from pl.rooms[ridA] while staying connected for Room B
	m.HandlePeerLeft(signalproto.PeerPresencePayload{
		RendezvousID: ridA,
		PeerID:       peerID,
		TotalCount:   1,
	})
	if m.IsPeerInRendezvous(peerID, ridA) {
		t.Fatal("peer must no longer be in ridA after HandlePeerLeft")
	}
	if !m.IsPeerInRendezvous(peerID, ridB) {
		t.Fatal("peer must remain in ridB after leaving ridA")
	}
	if closedCount.Load() != 0 {
		t.Fatalf("expected 0 onPeerClosed calls while still in ridB, got %d", closedCount.Load())
	}

	// Local client leaves Room B -> cleans room state and closes mesh-only peer once
	m.LeaveRoom(ridB)
	if m.IsPeerConnected(peerID) {
		t.Fatal("expected mesh-only peer disconnected after LeaveRoom(ridB)")
	}
	if closedCount.Load() != 1 {
		t.Fatalf("expected 1 onPeerClosed call after LeaveRoom(ridB), got %d", closedCount.Load())
	}
	m.mu.RLock()
	_, hasRoomB := m.roomPeers[ridB]
	_, hasTotalB := m.roomTotal[ridB]
	m.mu.RUnlock()
	if hasRoomB || hasTotalB {
		t.Fatal("expected roomPeers and roomTotal cleaned up for ridB")
	}
}

func TestMesh_SupersededLinkCloseDoesNotNotifyOnPeerClosed(t *testing.T) {
	var closedCount atomic.Int32
	m := NewMeshManager("local-a", meshCallbacks{
		onPeerClosed: func(peerID string) {
			closedCount.Add(1)
		},
		sendSignal: func(p signalproto.SignalPayload) error { return nil },
	})
	defer m.Close()

	const remote = "remote-z"
	oldPC, err := m.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	oldLink := &peerLink{
		peerID:    remote,
		purpose:   signalproto.PurposeMesh,
		createdAt: time.Now(),
		pc:        oldPC,
		rooms:     map[string]struct{}{"r1": {}},
	}
	oldLink.ready.Store(true)

	newPC, err := m.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	newLink := &peerLink{
		peerID:    remote,
		purpose:   signalproto.PurposeMesh,
		createdAt: time.Now(),
		pc:        newPC,
		rooms:     map[string]struct{}{"r1": {}},
	}
	newLink.ready.Store(true)

	// Simulate oldLink being superseded by newLink while oldPC is still closing
	m.mu.Lock()
	m.peers[remote] = oldLink
	m.detachLinkLocked(remote, oldLink)
	m.peers[remote] = newLink
	m.mu.Unlock()

	m.closeLinkAsync(oldLink, false)
	time.Sleep(50 * time.Millisecond)

	if closedCount.Load() != 0 {
		t.Fatalf("closing superseded link must not invoke onPeerClosed, got %d", closedCount.Load())
	}
	m.mu.RLock()
	active := m.peers[remote]
	m.mu.RUnlock()
	if active != newLink || !newLink.ready.Load() {
		t.Fatal("active replacement link must remain intact")
	}
}

func TestMesh_StrayAnswerAndEarlyICE(t *testing.T) {
	m := NewMeshManager("local-z", meshCallbacks{
		sendSignal: func(p signalproto.SignalPayload) error { return nil },
	})
	defer m.Close()

	// 1. Stray SignalAnswer with no existing link must NOT create an orphan peerLink.
	m.HandleSignal(signalproto.SignalPayload{
		FromPeerID: "stranger-1",
		Purpose:    signalproto.PurposeMesh,
		Kind:       signalproto.SignalAnswer,
		Data:       `{"type":"answer","sdp":"v=0"}`,
	})
	m.mu.RLock()
	_, exists := m.peers["stranger-1"]
	m.mu.RUnlock()
	if exists {
		t.Fatal("stray SignalAnswer must not create orphan peerLink")
	}

	// 2. Early ICE candidates arriving before offer must be buffered (capped at earlyICEMaxPerPeer) without creating a PeerConnection.
	candJSON, _ := json.Marshal(webrtc.ICECandidateInit{Candidate: "candidate:1 1 udp 2122260223 127.0.0.1 12345 typ host"})
	for i := 0; i < earlyICEMaxPerPeer+5; i++ {
		m.HandleSignal(signalproto.SignalPayload{
			FromPeerID: "peer-early",
			Purpose:    signalproto.PurposeMesh,
			Kind:       signalproto.SignalICE,
			Data:       string(candJSON),
		})
	}
	m.mu.RLock()
	_, earlyCreated := m.peers["peer-early"]
	m.mu.RUnlock()
	if earlyCreated {
		t.Fatal("early SignalICE must not create orphan peerLink")
	}
	drained := m.drainEarlyICE("peer-early")
	if len(drained) != earlyICEMaxPerPeer {
		t.Fatalf("expected %d buffered early ICE candidates, got %d", earlyICEMaxPerPeer, len(drained))
	}

	// 3. Concurrent bufferEarlyICE and ReconnectPeer/clearEarlyICE must never race or panic.
	done := make(chan struct{})
	go func() {
		defer close(done)
		cand := webrtc.ICECandidateInit{Candidate: "candidate:1 1 udp 2122260223 127.0.0.1 12345 typ host"}
		for i := 0; i < 100; i++ {
			m.bufferEarlyICE("peer-race", cand)
		}
	}()
	for i := 0; i < 50; i++ {
		m.clearEarlyICE("peer-race")
	}
	<-done
}

func TestMesh_LargeRoomProactiveOfferAndRefresh(t *testing.T) {
	var offers int
	m := NewMeshManager("zzz-local", meshCallbacks{
		sendSignal: func(p signalproto.SignalPayload) error {
			if p.Kind == signalproto.SignalOffer {
				offers++
			}
			return nil
		},
	})
	defer m.Close()

	// Even though localID > remoteID, partial mesh (IsFullList: false) must proactively offer.
	m.HandleRoomPeers(signalproto.RoomPeersPayload{
		RendezvousID: "big-room",
		TotalCount:   signalproto.FullMeshThreshold + 10,
		Peers:        []string{"aaa-remote"},
		IsFullList:   false,
	})
	if offers == 0 {
		t.Fatal("expected proactive offer in large room partial mesh even when localID > remoteID")
	}

	// Refresh check returns big-room once, then respects cooldown.
	due := m.RoomsNeedingRefresh(6, time.Minute)
	if len(due) != 1 || due[0] != "big-room" {
		t.Fatalf("expected [big-room] needing refresh, got %v", due)
	}
	if again := m.RoomsNeedingRefresh(6, time.Minute); len(again) != 0 {
		t.Fatalf("expected cooldown to suppress immediate refresh, got %v", again)
	}
}

func TestMesh_ReconcileSweepsIdleDMAndPrunesSeen(t *testing.T) {
	m := NewMeshManager("local-peer", meshCallbacks{
		sendSignal: func(p signalproto.SignalPayload) error { return nil },
	})
	defer m.Close()

	pc, err := m.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	pl := &peerLink{
		peerID:    "dm-idle",
		purpose:   signalproto.PurposeDM,
		createdAt: time.Now().Add(-20 * time.Minute),
		pc:        pc,
		rooms:     make(map[string]struct{}),
	}
	pl.lastActive.Store(time.Now().Add(-20 * time.Minute).Unix())
	pl.ready.Store(true)

	m.mu.Lock()
	m.peers["dm-idle"] = pl
	m.mu.Unlock()

	m.seenMu.Lock()
	m.seenMsgs["old-msg"] = time.Now().Add(-15 * time.Minute)
	m.seenMsgs["fresh-msg"] = time.Now()
	m.seenMu.Unlock()

	m.Reconcile()

	m.mu.RLock()
	_, stillPresent := m.peers["dm-idle"]
	m.mu.RUnlock()
	if stillPresent {
		t.Fatal("expected idle non-room link swept by Reconcile")
	}
	if m.IsSeen("old-msg") {
		t.Fatal("expected old-msg pruned from seenMsgs")
	}
	if !m.IsSeen("fresh-msg") {
		t.Fatal("expected fresh-msg retained in seenMsgs")
	}
}
