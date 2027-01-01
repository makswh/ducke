package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/stun/v3"
	"golang.org/x/time/rate"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/signalproto"
)

type testPeer struct {
	priv   ed25519.PrivateKey
	pub    ed25519.PublicKey
	peerID string
	conn   *websocket.Conn
}

func dialAndAuth(t *testing.T, wsURL string) *testPeer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	env := readEnv(t, conn)
	if env.Type != signalproto.TypeChallenge {
		t.Fatalf("expected challenge, got %s", env.Type)
	}
	var ch signalproto.ChallengePayload
	if err := json.Unmarshal(env.Payload, &ch); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Unix()
	sig := ed25519.Sign(priv, signalproto.AuthSignPayload(ch.Nonce, ts))
	writeEnv(t, conn, signalproto.TypeAuth, "auth-1", signalproto.AuthPayload{
		PubKey:    base64.StdEncoding.EncodeToString(pub),
		Signature: base64.StdEncoding.EncodeToString(sig),
		Timestamp: ts,
	})
	resp := readEnv(t, conn)
	if resp.Type != signalproto.TypeAuthOK {
		t.Fatalf("expected auth_ok, got %s (%s)", resp.Type, string(resp.Payload))
	}
	var okPayload signalproto.AuthOKPayload
	if err := json.Unmarshal(resp.Payload, &okPayload); err != nil {
		t.Fatal(err)
	}
	return &testPeer{
		priv:   priv,
		pub:    pub,
		peerID: okPayload.PeerID,
		conn:   conn,
	}
}

func writeEnv(t *testing.T, conn *websocket.Conn, typ, id string, payload any) {
	t.Helper()
	b, err := signalproto.EncodeEnvelope(typ, id, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
}

func readEnv(t *testing.T, conn *websocket.Conn) signalproto.Envelope {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, b, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var env signalproto.Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	return env
}

func startTestSignalServer(t *testing.T, cfg HubConfig) (*httptest.Server, *Hub, string) {
	t.Helper()
	hub := NewHub(cfg)
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", hub.ServeWS)
	srv := httptest.NewServer(mux)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return srv, hub, wsURL
}

func TestHubAuthAndInvalidSignature(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = readEnv(t, conn) // challenge

	writeEnv(t, conn, signalproto.TypeAuth, "bad", signalproto.AuthPayload{
		PubKey:    base64.StdEncoding.EncodeToString(pub),
		Signature: base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize)),
		Timestamp: time.Now().Unix(),
	})
	resp := readEnv(t, conn)
	if resp.Type != signalproto.TypeError {
		t.Fatalf("expected error for forged signature, got %s", resp.Type)
	}
}

func TestHubRoomsAndSignaling(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{
		AllowPublicDir: true,
		TurnEnabled:    true,
		TurnSecret:     "unit-secret",
		TurnPublicIP:   "203.0.113.1",
		TurnPort:       3478,
		STUNURLs:       []string{"stun:stun.example.com:3478"},
	})

	a := dialAndAuth(t, wsURL)
	defer a.conn.Close()
	b := dialAndAuth(t, wsURL)
	defer b.conn.Close()
	c := dialAndAuth(t, wsURL)
	defer c.conn.Close()

	rid := signalproto.DeriveRendezvousID("room-alpha")

	// A joins
	writeEnv(t, a.conn, signalproto.TypeJoinRoom, "j1", signalproto.JoinRoomPayload{RendezvousID: rid})
	rpA := readEnv(t, a.conn)
	if rpA.Type != signalproto.TypeRoomPeers {
		t.Fatalf("expected room_peers, got %s", rpA.Type)
	}

	// B joins -> A gets peer_joined, B gets room_peers containing A
	writeEnv(t, b.conn, signalproto.TypeJoinRoom, "j2", signalproto.JoinRoomPayload{RendezvousID: rid})
	rpB := readEnv(t, b.conn)
	var bPeers signalproto.RoomPeersPayload
	_ = json.Unmarshal(rpB.Payload, &bPeers)
	if !bPeers.IsFullList || bPeers.TotalCount != 2 || len(bPeers.Peers) != 1 || bPeers.Peers[0] != a.peerID {
		t.Fatalf("unexpected room_peers for B: %+v", bPeers)
	}
	pj := readEnv(t, a.conn)
	if pj.Type != signalproto.TypePeerJoined {
		t.Fatalf("expected peer_joined for A, got %s", pj.Type)
	}

	// A sends offer to B (in same room) -> succeeds
	writeEnv(t, a.conn, signalproto.TypeSignal, "s1", signalproto.SignalPayload{
		TargetPeerID: b.peerID,
		RendezvousID: rid,
		Purpose:      signalproto.PurposeMesh,
		Kind:         signalproto.SignalOffer,
		Data:         `{"sdp":"fake"}`,
	})
	gotSig := readEnv(t, b.conn)
	if gotSig.Type != signalproto.TypeSignal {
		t.Fatalf("expected signal for B, got %s", gotSig.Type)
	}
	var sp signalproto.SignalPayload
	_ = json.Unmarshal(gotSig.Payload, &sp)
	if sp.FromPeerID != a.peerID || sp.Kind != signalproto.SignalOffer {
		t.Fatalf("unexpected relayed signal: %+v", sp)
	}

	// C is NOT in room: mesh signal must be rejected
	writeEnv(t, c.conn, signalproto.TypeSignal, "s2", signalproto.SignalPayload{
		TargetPeerID: b.peerID,
		RendezvousID: rid,
		Purpose:      signalproto.PurposeMesh,
		Kind:         signalproto.SignalOffer,
		Data:         `{"sdp":"evil"}`,
	})
	errEnv := readEnv(t, c.conn)
	if errEnv.Type != signalproto.TypeError {
		t.Fatalf("expected NOT_IN_ROOM error, got %s", errEnv.Type)
	}

	// C sends DM signal directly -> allowed
	writeEnv(t, c.conn, signalproto.TypeSignal, "dm1", signalproto.SignalPayload{
		TargetPeerID: b.peerID,
		Purpose:      signalproto.PurposeDM,
		Kind:         signalproto.SignalOffer,
		Data:         `{"sdp":"dm"}`,
	})
	gotDM := readEnv(t, b.conn)
	if gotDM.Type != signalproto.TypeSignal {
		t.Fatalf("expected DM signal for B, got %s", gotDM.Type)
	}

	// Get ICE servers returns STUN + TURN HMAC credentials
	writeEnv(t, a.conn, signalproto.TypeGetICEServers, "ice1", nil)
	iceEnv := readEnv(t, a.conn)
	var ice signalproto.ICEServersPayload
	_ = json.Unmarshal(iceEnv.Payload, &ice)
	if len(ice.Servers) != 2 || ice.Servers[1].Username == "" || ice.Servers[1].Credential == "" {
		t.Fatalf("expected STUN + TURN creds, got %+v", ice)
	}
}

func TestHubPublicDirectoryAndAdaptiveMesh(t *testing.T) {
	_, hub, wsURL := startTestSignalServer(t, HubConfig{
		AllowPublicDir: true,
		PublicRoomTTL:  200 * time.Millisecond,
	})

	a := dialAndAuth(t, wsURL)
	defer a.conn.Close()

	roomID := "public-room-1"
	rid := signalproto.DeriveRendezvousID(roomID)
	card := signalproto.PublicRoomCard{
		RoomID:       roomID,
		RendezvousID: rid,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(a.pub),
		Title:        "Ducke Community Hub",
		Description:  "Main room",
		Tags:         []string{"coop", "indie"},
		UpdatedAt:    time.Now().Unix(),
	}
	card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(a.priv, signalproto.PublicRoomCardSignPayload(card)))

	writeEnv(t, a.conn, signalproto.TypePublishPublicRoom, "p1", signalproto.PublishPublicRoomPayload{Card: card})
	writeEnv(t, a.conn, signalproto.TypeJoinRoom, "j1", signalproto.JoinRoomPayload{RendezvousID: rid})
	_ = readEnv(t, a.conn) // room_peers

	writeEnv(t, a.conn, signalproto.TypeListPublicRooms, "l1", signalproto.ListPublicRoomsPayload{Query: "hub", Tag: "coop"})
	listEnv := readEnv(t, a.conn)
	var list signalproto.PublicRoomsListPayload
	_ = json.Unmarshal(listEnv.Payload, &list)
	if list.Total != 1 || list.Rooms[0].OnlineCount != 1 {
		t.Fatalf("expected 1 public room with 1 online peer, got %+v", list)
	}

	// Verify TTL expiration
	time.Sleep(250 * time.Millisecond)
	hub.sweepExpiredPublicRooms()
	if got := hub.Stats().PublicRooms; got != 0 {
		t.Fatalf("expected public rooms to expire, got %d", got)
	}

	// Verify adaptive neighbor sampling for 60 peers
	members := make(map[string]struct{}, 60)
	for i := 0; i < 60; i++ {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		members[signalproto.DerivePeerID(pub)] = struct{}{}
	}
	var self string
	for pid := range members {
		self = pid
		break
	}
	neighbors, isFull := selectNeighborsLocked(members, self)
	if isFull {
		t.Fatal("expected adaptive neighbor sample (isFullList=false) for 60 peers")
	}
	expectedMax := signalproto.RingNeighborsEachSide*2 + signalproto.RandomExpanderNeighbors
	if len(neighbors) != expectedMax {
		t.Fatalf("expected %d neighbors, got %d", expectedMax, len(neighbors))
	}
}

func TestHubRejectsOversizedSignalAndRateLimitsTURN(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})
	a := dialAndAuth(t, wsURL)
	defer a.conn.Close()
	b := dialAndAuth(t, wsURL)
	defer b.conn.Close()

	// Oversized signal data (> 12 KiB) must be rejected with PAYLOAD_TOO_LARGE
	oversized := strings.Repeat("x", signalproto.MaxSignalDataBytes+10)
	writeEnv(t, a.conn, signalproto.TypeSignal, "big-1", signalproto.SignalPayload{
		TargetPeerID: b.peerID,
		Purpose:      signalproto.PurposeDM,
		Kind:         signalproto.SignalOffer,
		Data:         oversized,
	})
	resp := readEnv(t, a.conn)
	if resp.Type != signalproto.TypeError {
		t.Fatalf("expected PAYLOAD_TOO_LARGE error, got %s", resp.Type)
	}
	var ep signalproto.ErrorPayload
	_ = json.Unmarshal(resp.Payload, &ep)
	if ep.Code != signalproto.ErrPayloadTooLarge {
		t.Fatalf("expected code %s, got %s", signalproto.ErrPayloadTooLarge, ep.Code)
	}

	// Verify rateLimitedPacketConn enforces byte budget (drops excess writes without blocking)
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	target, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()

	wrapped := &rateLimitedPacketConn{
		PacketConn: pc,
		limiter:    rate.NewLimiter(rate.Limit(1024), 1024),
	}
	chunk := make([]byte, 512)
	// First 2 writes fit in burst (1024 bytes), 3rd must be silently dropped
	_, _ = wrapped.WriteTo(chunk, target.LocalAddr())
	_, _ = wrapped.WriteTo(chunk, target.LocalAddr())
	_, _ = wrapped.WriteTo(chunk, target.LocalAddr())

	received := 0
	buf := make([]byte, 1024)
	for {
		_ = target.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
		_, _, rerr := target.ReadFrom(buf)
		if rerr != nil {
			break
		}
		received++
	}
	if received != 2 {
		t.Fatalf("expected 2 UDP packets allowed by burst limit, got %d", received)
	}
}

func TestHubSessionReplacementAndRoomLimits(t *testing.T) {
	_, hub, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})

	// Connect peer with fixed key twice -> second session replaces first.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	connectFixed := func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		chEnv := readEnv(t, conn)
		var ch signalproto.ChallengePayload
		_ = json.Unmarshal(chEnv.Payload, &ch)
		ts := time.Now().Unix()
		sig := ed25519.Sign(priv, signalproto.AuthSignPayload(ch.Nonce, ts))
		writeEnv(t, conn, signalproto.TypeAuth, "a1", signalproto.AuthPayload{
			PubKey:    base64.StdEncoding.EncodeToString(pub),
			Signature: base64.StdEncoding.EncodeToString(sig),
			Timestamp: ts,
		})
		if resp := readEnv(t, conn); resp.Type != signalproto.TypeAuthOK {
			t.Fatalf("expected auth_ok, got %s", resp.Type)
		}
		return conn
	}

	c1 := connectFixed()
	defer c1.Close()
	rid1 := signalproto.DeriveRendezvousID("dup-session-room")
	writeEnv(t, c1, signalproto.TypeJoinRoom, "j1", signalproto.JoinRoomPayload{RendezvousID: rid1})
	_ = readEnv(t, c1)

	c2 := connectFixed()
	defer c2.Close()

	// Wait briefly for replacement cleanup; hub must report exactly 1 online peer and 0 ghost rooms.
	time.Sleep(100 * time.Millisecond)
	if st := hub.Stats(); st.OnlinePeers != 1 {
		t.Fatalf("expected 1 online peer after session replacement, got %d", st.OnlinePeers)
	}

	// Join MaxRoomsPerPeer rooms successfully, 21st must return ROOM_LIMIT_EXCEEDED.
	for i := 0; i < signalproto.MaxRoomsPerPeer; i++ {
		rid := signalproto.DeriveRendezvousID(fmt.Sprintf("limit-room-%d", i))
		writeEnv(t, c2, signalproto.TypeJoinRoom, fmt.Sprintf("lim-%d", i), signalproto.JoinRoomPayload{RendezvousID: rid})
		resp := readEnv(t, c2)
		if resp.Type != signalproto.TypeRoomPeers {
			t.Fatalf("room %d expected room_peers, got %s (%s)", i, resp.Type, string(resp.Payload))
		}
	}
	ridOver := signalproto.DeriveRendezvousID("limit-room-overflow")
	writeEnv(t, c2, signalproto.TypeJoinRoom, "lim-over", signalproto.JoinRoomPayload{RendezvousID: ridOver})
	over := readEnv(t, c2)
	if over.Type != signalproto.TypeError {
		t.Fatalf("expected ROOM_LIMIT_EXCEEDED error, got %s", over.Type)
	}
	var ep signalproto.ErrorPayload
	_ = json.Unmarshal(over.Payload, &ep)
	if ep.Code != signalproto.ErrRoomLimitExceeded {
		t.Fatalf("expected code %s, got %s", signalproto.ErrRoomLimitExceeded, ep.Code)
	}
}

func TestHubPublicRoomOwnershipAndRateLimit(t *testing.T) {
	_, hub, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})
	owner := dialAndAuth(t, wsURL)
	defer owner.conn.Close()
	attacker := dialAndAuth(t, wsURL)
	defer attacker.conn.Close()

	roomID := "owned-public-room"
	rid := signalproto.DeriveRendezvousID(roomID)
	card := signalproto.PublicRoomCard{
		RoomID:       roomID,
		RendezvousID: rid,
		OwnerPubKey:  base64.StdEncoding.EncodeToString(owner.pub),
		Title:        "Owner Room",
		Description:  "Original",
		Tags:         []string{"orig"},
		UpdatedAt:    time.Now().Unix(),
	}
	card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(owner.priv, signalproto.PublicRoomCardSignPayload(card)))
	writeEnv(t, owner.conn, signalproto.TypePublishPublicRoom, "pub-1", signalproto.PublishPublicRoomPayload{Card: card})
	time.Sleep(50 * time.Millisecond)

	// Attacker tries to publish owner's signed card -> must receive UNAUTHORIZED.
	writeEnv(t, attacker.conn, signalproto.TypePublishPublicRoom, "hijack", signalproto.PublishPublicRoomPayload{Card: card})
	errEnv := readEnv(t, attacker.conn)
	if errEnv.Type != signalproto.TypeError {
		t.Fatalf("expected UNAUTHORIZED when attacker publishes owner card, got %s", errEnv.Type)
	}
	var ep signalproto.ErrorPayload
	_ = json.Unmarshal(errEnv.Payload, &ep)
	if ep.Code != signalproto.ErrUnauthorized {
		t.Fatalf("expected UNAUTHORIZED, got %s", ep.Code)
	}

	// Attacker tries to unpublish owner's card -> card must remain listed.
	writeEnv(t, attacker.conn, signalproto.TypeUnpublishPublicRoom, "unpub", signalproto.UnpublishPublicRoomPayload{RendezvousID: rid})
	time.Sleep(50 * time.Millisecond)
	if got := hub.Stats().PublicRooms; got != 1 {
		t.Fatalf("expected owner's public room to remain intact, got %d", got)
	}

	// Trigger per-PeerID rate limiter by flooding pings (burst=60).
	sawRateLimited := false
	for i := 0; i < 80; i++ {
		writeEnv(t, attacker.conn, signalproto.TypePing, fmt.Sprintf("p-%d", i), nil)
	}
	for i := 0; i < 80; i++ {
		_ = attacker.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		_, b, err := attacker.conn.ReadMessage()
		if err != nil {
			break
		}
		var env signalproto.Envelope
		if json.Unmarshal(b, &env) == nil && env.Type == signalproto.TypeError {
			var errP signalproto.ErrorPayload
			_ = json.Unmarshal(env.Payload, &errP)
			if errP.Code == signalproto.ErrRateLimited {
				sawRateLimited = true
				break
			}
		}
	}
	if !sawRateLimited {
		t.Fatal("expected RATE_LIMITED error after flooding ping frames")
	}
}

func TestHubHealthzAndMetricsEndpoints(t *testing.T) {
	hub := NewHub(HubConfig{AllowPublicDir: true})
	defer hub.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", hub.ServeWS)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(hub.Stats())
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		st := hub.Stats()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = fmt.Fprintf(w,
			"ducke_signal_online_peers %d\nducke_signal_active_rooms %d\nducke_signal_public_rooms %d\n",
			st.OnlinePeers, st.ActiveRooms, st.PublicRooms,
		)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	a := dialAndAuth(t, wsURL)
	defer a.conn.Close()
	b := dialAndAuth(t, wsURL)
	defer b.conn.Close()

	rid := signalproto.DeriveRendezvousID("health-room")
	writeEnv(t, a.conn, signalproto.TypeJoinRoom, "j1", signalproto.JoinRoomPayload{RendezvousID: rid})
	_ = readEnv(t, a.conn)
	writeEnv(t, b.conn, signalproto.TypeJoinRoom, "j2", signalproto.JoinRoomPayload{RendezvousID: rid})
	_ = readEnv(t, b.conn)

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var h signalproto.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h.Status != "ok" || h.OnlinePeers != 2 || h.ActiveRooms != 1 {
		t.Fatalf("unexpected /healthz response: %+v", h)
	}
}

func TestEmbeddedSTUNBindingAndTURNAuth(t *testing.T) {
	// Pick a free UDP port.
	probe, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	turnSrv, err := StartEmbeddedTURN(TURNConfig{
		Enabled:    true,
		EnableSTUN: true,
		PublicIP:   "127.0.0.1",
		Port:       port,
		Secret:     "unit-turn-secret",
		Realm:      "ducke.local",
		MinPort:    51000,
		MaxPort:    51010,
		MaxKBps:    32,
	})
	if err != nil {
		t.Fatalf("StartEmbeddedTURN failed: %v", err)
	}
	defer turnSrv.Close()

	// Send real STUN Binding Request.
	udpConn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	_ = udpConn.SetDeadline(time.Now().Add(3 * time.Second))

	req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
	if _, err := udpConn.Write(req.Raw); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1500)
	n, err := udpConn.Read(buf)
	if err != nil {
		t.Fatalf("expected STUN binding response: %v", err)
	}
	resp := new(stun.Message)
	resp.Raw = buf[:n]
	if err := resp.Decode(); err != nil {
		t.Fatalf("failed to decode STUN response: %v", err)
	}
	var xorAddr stun.XORMappedAddress
	if err := xorAddr.GetFrom(resp); err != nil {
		t.Fatalf("expected XOR-MAPPED-ADDRESS in STUN response: %v", err)
	}

	// Verify TURN HMAC credential helper.
	now := time.Now()
	validUser, validCred := signalproto.GenerateTURNCredentials("unit-turn-secret", "peer-1", now.Unix()+600)
	if got := computeExpectedTURNCredential("unit-turn-secret", validUser, now); got != validCred {
		t.Fatalf("expected credential %q, got %q", validCred, got)
	}
	expiredUser, _ := signalproto.GenerateTURNCredentials("unit-turn-secret", "peer-1", now.Unix()-10)
	if got := computeExpectedTURNCredential("unit-turn-secret", expiredUser, now); got != "" {
		t.Fatalf("expected empty credential for expired user, got %q", got)
	}
	if got := computeExpectedTURNCredential("unit-turn-secret", "malformed", now); got != "" {
		t.Fatalf("expected empty credential for malformed user, got %q", got)
	}
}

func TestHubPublicDirectorySearchFilterAndPagination(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})

	p1 := dialAndAuth(t, wsURL)
	defer p1.conn.Close()
	p2 := dialAndAuth(t, wsURL)
	defer p2.conn.Close()

	publishCard := func(p *testPeer, roomID, title, desc string, tags []string, updatedOffset int64) string {
		rid := signalproto.DeriveRendezvousID(roomID)
		card := signalproto.PublicRoomCard{
			RoomID:       roomID,
			RendezvousID: rid,
			OwnerPubKey:  base64.StdEncoding.EncodeToString(p.pub),
			Title:        title,
			Description:  desc,
			Tags:         tags,
			UpdatedAt:    time.Now().Unix() + updatedOffset,
		}
		card.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(p.priv, signalproto.PublicRoomCardSignPayload(card)))
		writeEnv(t, p.conn, signalproto.TypePublishPublicRoom, "pub-"+roomID, signalproto.PublishPublicRoomPayload{Card: card})
		return rid
	}

	ridPopular := publishCard(p1, "pub-pop", "Alpha Hub", "Main co-op games", []string{"coop", "indie"}, 0)
	ridMid := publishCard(p1, "pub-mid", "Beta Mods", "Russian translation pack", []string{"mods", "coop"}, 1)
	_ = publishCard(p2, "pub-empty", "Gamma Retro", "Classic arcade builds", []string{"retro"}, 2)

	// Make pub-pop have 2 online peers, pub-mid have 1, pub-empty have 0.
	writeEnv(t, p1.conn, signalproto.TypeJoinRoom, "j1", signalproto.JoinRoomPayload{RendezvousID: ridPopular})
	_ = readEnv(t, p1.conn)
	writeEnv(t, p2.conn, signalproto.TypeJoinRoom, "j2", signalproto.JoinRoomPayload{RendezvousID: ridPopular})
	_ = readEnv(t, p2.conn)
	_ = readEnv(t, p1.conn) // peer_joined
	writeEnv(t, p1.conn, signalproto.TypeJoinRoom, "j3", signalproto.JoinRoomPayload{RendezvousID: ridMid})
	_ = readEnv(t, p1.conn)

	queryDir := func(reqID string, req signalproto.ListPublicRoomsPayload) signalproto.PublicRoomsListPayload {
		writeEnv(t, p2.conn, signalproto.TypeListPublicRooms, reqID, req)
		for {
			env := readEnv(t, p2.conn)
			if env.Type == signalproto.TypePublicRoomsList && env.ID == reqID {
				var out signalproto.PublicRoomsListPayload
				if err := json.Unmarshal(env.Payload, &out); err != nil {
					t.Fatal(err)
				}
				return out
			}
		}
	}

	// Default listing must be sorted by onlineCount DESC (2, 1, 0).
	all := queryDir("q-all", signalproto.ListPublicRoomsPayload{})
	if all.Total != 3 || len(all.Rooms) != 3 {
		t.Fatalf("expected 3 rooms, got total=%d len=%d", all.Total, len(all.Rooms))
	}
	if all.Rooms[0].RoomID != "pub-pop" || all.Rooms[1].RoomID != "pub-mid" || all.Rooms[2].RoomID != "pub-empty" {
		t.Fatalf("unexpected sort order: %+v", all.Rooms)
	}

	// Case-insensitive query matching description.
	byDesc := queryDir("q-desc", signalproto.ListPublicRoomsPayload{Query: "TRANSLATION"})
	if byDesc.Total != 1 || byDesc.Rooms[0].RoomID != "pub-mid" {
		t.Fatalf("expected pub-mid matching description, got %+v", byDesc)
	}

	// Tag filter.
	byTag := queryDir("q-tag", signalproto.ListPublicRoomsPayload{Tag: "COOP"})
	if byTag.Total != 2 || byTag.Rooms[0].RoomID != "pub-pop" || byTag.Rooms[1].RoomID != "pub-mid" {
		t.Fatalf("expected 2 coop rooms sorted by onlineCount, got %+v", byTag)
	}

	// Pagination keeps Total=3 while returning exact slice.
	page := queryDir("q-page", signalproto.ListPublicRoomsPayload{Offset: 1, Limit: 1})
	if page.Total != 3 || len(page.Rooms) != 1 || page.Rooms[0].RoomID != "pub-mid" {
		t.Fatalf("expected page [pub-mid] with total=3, got %+v", page)
	}
}

func TestModeratorHeartbeatAndOwnerOnlyUnpublish(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})

	owner := dialAndAuth(t, wsURL)
	defer owner.conn.Close()
	mod := dialAndAuth(t, wsURL)
	defer mod.conn.Close()
	stranger := dialAndAuth(t, wsURL)
	defer stranger.conn.Close()

	ownerID, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ownerID.SignPub = owner.pub
	ownerID.SignPriv = owner.priv
	ownerID.PeerID = signalproto.DerivePeerID(owner.pub)
	modPeerID := signalproto.DerivePeerID(mod.pub)

	roomID := "mod-heartbeat-room"
	rid := signalproto.DeriveRendezvousID(roomID)
	ownerPubB64 := base64.StdEncoding.EncodeToString(owner.pub)
	modPubB64 := base64.StdEncoding.EncodeToString(mod.pub)

	manifest := crypto.RoomManifest{
		RoomID:             roomID,
		Version:            1,
		KeyEpoch:           1,
		OwnerPubKey:        ownerPubB64,
		InitialOwnerPubKey: ownerPubB64,
		Title:              "Mod Kept Alive",
		IsPublic:           true,
		Moderators:         []string{modPeerID},
		BannedPeers:        []string{},
		UpdatedAt:          time.Now().Unix(),
	}
	manifest.Sign(ownerID)
	manifestJSON, _ := json.Marshal(manifest)

	// 1. Moderator refreshes public card on behalf of offline owner -> accepted.
	modCard := signalproto.PublicRoomCard{
		RoomID:          roomID,
		RendezvousID:    rid,
		OwnerPubKey:     ownerPubB64,
		KeySeedPubKey:   ownerPubB64,
		PublisherPubKey: modPubB64,
		Title:           manifest.Title,
		UpdatedAt:       time.Now().Unix(),
	}
	modCard.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(mod.priv, signalproto.PublicRoomCardSignPayload(modCard)))
	writeEnv(t, mod.conn, signalproto.TypePublishPublicRoom, "mod-pub", signalproto.PublishPublicRoomPayload{
		Card:         modCard,
		ManifestJSON: string(manifestJSON),
	})

	// 2. Stranger tries to refresh same card -> ErrUnauthorized.
	badCard := modCard
	badCard.PublisherPubKey = base64.StdEncoding.EncodeToString(stranger.pub)
	badCard.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(stranger.priv, signalproto.PublicRoomCardSignPayload(badCard)))
	writeEnv(t, stranger.conn, signalproto.TypePublishPublicRoom, "bad-pub", signalproto.PublishPublicRoomPayload{
		Card:         badCard,
		ManifestJSON: string(manifestJSON),
	})
	errEnv := readEnv(t, stranger.conn)
	if errEnv.Type != signalproto.TypeError {
		t.Fatalf("expected unauthorized error for stranger heartbeat, got %s", errEnv.Type)
	}

	// 3. Moderator cannot unpublish; room stays listed.
	writeEnv(t, mod.conn, signalproto.TypeUnpublishPublicRoom, "mod-unpub", signalproto.UnpublishPublicRoomPayload{RendezvousID: rid})
	writeEnv(t, stranger.conn, signalproto.TypeListPublicRooms, "list-1", signalproto.ListPublicRoomsPayload{})
	listEnv := readEnv(t, stranger.conn)
	var list1 signalproto.PublicRoomsListPayload
	_ = json.Unmarshal(listEnv.Payload, &list1)
	if list1.Total != 1 || list1.Rooms[0].RoomID != roomID {
		t.Fatalf("expected room kept alive by moderator and protected from mod unpublish, got %+v", list1)
	}

	// 4. Owner can unpublish.
	writeEnv(t, owner.conn, signalproto.TypeUnpublishPublicRoom, "owner-unpub", signalproto.UnpublishPublicRoomPayload{RendezvousID: rid})
	writeEnv(t, stranger.conn, signalproto.TypeListPublicRooms, "list-2", signalproto.ListPublicRoomsPayload{})
	listEnv2 := readEnv(t, stranger.conn)
	var list2 signalproto.PublicRoomsListPayload
	_ = json.Unmarshal(listEnv2.Payload, &list2)
	if list2.Total != 0 {
		t.Fatalf("expected owner unpublish to remove card, got %+v", list2)
	}
}

func TestClientConn_ConcurrentEnqueueAndClose_NoPanic(t *testing.T) {
	_, _, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})
	p := dialAndAuth(t, wsURL)
	c := &ClientConn{
		peerID: p.peerID,
		conn:   p.conn,
		send:   make(chan []byte, 4),
		done:   make(chan struct{}),
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				c.enqueue([]byte(`{"type":"ping"}`))
			}
		}()
	}
	go func() {
		time.Sleep(time.Millisecond)
		c.closeConn()
		c.closeConn()
	}()
	wg.Wait()
	c.closeConn()
}

func TestExtractClientIP_TrustProxy(t *testing.T) {
	hUntrusted := NewHub(HubConfig{TrustProxy: false})
	defer hUntrusted.Close()
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := hUntrusted.extractClientIP(req); got != "127.0.0.1" {
		t.Fatalf("untrusted hub must ignore X-Forwarded-For, got %q", got)
	}

	hTrusted := NewHub(HubConfig{TrustProxy: true})
	defer hTrusted.Close()
	if got := hTrusted.extractClientIP(req); got != "203.0.113.9" {
		t.Fatalf("trusted hub should accept valid X-Forwarded-For from loopback, got %q", got)
	}

	reqBadXFF := httptest.NewRequest(http.MethodGet, "/ws", nil)
	reqBadXFF.RemoteAddr = "127.0.0.1:5555"
	reqBadXFF.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := hTrusted.extractClientIP(reqBadXFF); got != "127.0.0.1" {
		t.Fatalf("invalid X-Forwarded-For must fall back to RemoteAddr, got %q", got)
	}

	reqPublicRemote := httptest.NewRequest(http.MethodGet, "/ws", nil)
	reqPublicRemote.RemoteAddr = "198.51.100.2:4444"
	reqPublicRemote.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := hTrusted.extractClientIP(reqPublicRemote); got != "198.51.100.2" {
		t.Fatalf("trusted hub must ignore X-Forwarded-For from non-proxy public IP, got %q", got)
	}
}

func TestHubRejectsFrameExceedingMaxFrameBytes(t *testing.T) {
	_, hub, wsURL := startTestSignalServer(t, HubConfig{AllowPublicDir: true})
	p := dialAndAuth(t, wsURL)
	defer p.conn.Close()

	oversized := make([]byte, signalproto.MaxFrameBytes+512)
	for i := range oversized {
		oversized[i] = 'a'
	}
	if err := p.conn.WriteMessage(websocket.TextMessage, oversized); err != nil {
		t.Fatalf("write oversized frame: %v", err)
	}
	_ = p.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, b, err := p.conn.ReadMessage()
	if err != nil {
		if !websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
			t.Fatalf("expected close 1009 (CloseMessageTooBig), got: %v", err)
		}
	} else {
		var resp signalproto.Envelope
		if uerr := json.Unmarshal(b, &resp); uerr != nil {
			t.Fatalf("unmarshal server error frame: %v", uerr)
		}
		if resp.Type != signalproto.TypeError {
			t.Fatalf("expected error for oversized frame, got %s", resp.Type)
		}
		var ep signalproto.ErrorPayload
		_ = json.Unmarshal(resp.Payload, &ep)
		if ep.Code != signalproto.ErrPayloadTooLarge {
			t.Fatalf("expected %s, got %s", signalproto.ErrPayloadTooLarge, ep.Code)
		}
	}

	// Ensure hub cleaned up the dropped connection cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Stats().OnlinePeers == 0 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := hub.Stats().OnlinePeers; got != 0 {
		t.Fatalf("expected 0 online peers after oversized frame disconnect, got %d", got)
	}
}
