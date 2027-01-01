package community

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/geoip"
	"gamevault/pkg/signalproto"
	"github.com/gorilla/websocket"
)

type signalCallbacks struct {
	onStateChange func(state ConnectionState, errMsg string)
	onRoomPeers   func(p signalproto.RoomPeersPayload)
	onPeerJoined  func(p signalproto.PeerPresencePayload)
	onPeerLeft    func(p signalproto.PeerPresencePayload)
	onSignal      func(p signalproto.SignalPayload)
	onConnected   func()
}

type signalSession struct {
	conn     *websocket.Conn
	sendCh   chan []byte
	stopCh   chan struct{}
	stopOnce sync.Once
}

func (s *signalSession) stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
}

// SignalClient manages the resilient WSS session to a Ducke signaling server.
type SignalClient struct {
	id      *crypto.Identity
	url     string
	cb      signalCallbacks
	session *signalSession
	connMu  sync.Mutex

	state       atomic.Value // ConnectionState
	lastErr     atomic.Value // string
	turnEnabled atomic.Bool
	publicDir   atomic.Bool

	iceMu      sync.RWMutex
	iceServers []signalproto.ICEServerConfig
	iceExpiry  time.Time

	roomsMu      sync.RWMutex
	rooms        map[string]struct{}
	sessionRooms map[string]struct{}

	pendingMu sync.Mutex
	pending   map[string]chan signalproto.Envelope
	reqSeq    atomic.Uint64

	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	countryFilter atomic.Pointer[geoip.CountryFilter]
}

// SetCountryFilter attaches a GeoIP filter applied to signaling WSS connections when strict mode is enabled.
func (sc *SignalClient) SetCountryFilter(f *geoip.CountryFilter) {
	sc.countryFilter.Store(f)
}

// NewSignalClient constructs a SignalClient (call Start to connect).
func NewSignalClient(id *crypto.Identity, serverURL string, cb signalCallbacks) *SignalClient {
	sc := &SignalClient{
		id:           id,
		url:          serverURL,
		cb:           cb,
		rooms:        make(map[string]struct{}),
		sessionRooms: make(map[string]struct{}),
		pending:      make(map[string]chan signalproto.Envelope),
	}
	sc.state.Store(StateDisconnected)
	sc.lastErr.Store("")
	return sc
}

// Start begins the background reconnect loop.
func (sc *SignalClient) Start(parentCtx context.Context) {
	sc.ctx, sc.cancel = context.WithCancel(parentCtx)
	if sc.url == "" {
		return
	}
	sc.wg.Add(1)
	go sc.runLoop()
}

// Stop disconnects and halts reconnection.
func (sc *SignalClient) Stop() {
	if sc.cancel != nil {
		sc.cancel()
	}
	sc.connMu.Lock()
	sess := sc.session
	sc.connMu.Unlock()
	if sess != nil {
		sess.stop()
		_ = sess.conn.Close()
	}
	sc.wg.Wait()
	sc.setState(StateDisconnected, "")
}

// State returns current connection state and metadata.
func (sc *SignalClient) State() (ConnectionState, string, bool, bool) {
	st, _ := sc.state.Load().(ConnectionState)
	le, _ := sc.lastErr.Load().(string)
	return st, le, sc.turnEnabled.Load(), sc.publicDir.Load()
}

// URL returns the configured signaling server URL.
func (sc *SignalClient) URL() string {
	return sc.url
}

func (sc *SignalClient) setState(st ConnectionState, errMsg string) {
	sc.state.Store(st)
	sc.lastErr.Store(errMsg)
	if sc.cb.onStateChange != nil {
		sc.cb.onStateChange(st, errMsg)
	}
}

func (sc *SignalClient) runLoop() {
	defer sc.wg.Done()
	backoff := time.Second
	for {
		if sc.ctx.Err() != nil {
			return
		}
		sc.setState(StateConnecting, "")
		err := sc.connectAndServe(func() {
			backoff = time.Second
		})
		if sc.ctx.Err() != nil {
			return
		}
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
			log.Printf("[Community/Signal] disconnected from %s: %v (retry in %v)", sc.url, err, backoff)
		}
		sc.setState(StateDisconnected, errMsg)
		select {
		case <-sc.ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 15*time.Second {
			backoff = 15 * time.Second
		}
	}
}

func (sc *SignalClient) connectAndServe(onAuthenticated func()) error {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	if cf := sc.countryFilter.Load(); cf != nil && cf.IsActive() && cf.IsStrictMode() {
		dialer.NetDialContext = cf.ServiceDialContext()
	}
	conn, _, err := dialer.DialContext(sc.ctx, sc.url, nil)
	if err != nil {
		return err
	}
	var sess *signalSession
	defer func() {
		if sess != nil {
			sess.stop()
		}
		_ = conn.Close()
		sc.connMu.Lock()
		if sess != nil && sc.session == sess {
			sc.session = nil
		}
		sc.connMu.Unlock()
		sc.roomsMu.Lock()
		sc.sessionRooms = make(map[string]struct{})
		sc.roomsMu.Unlock()
		sc.failAllPending()
	}()

	conn.SetReadLimit(signalproto.MaxFrameBytes)

	// 1. Read challenge
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("read challenge: %w", err)
	}
	var env signalproto.Envelope
	if err := json.Unmarshal(data, &env); err != nil || env.Type != signalproto.TypeChallenge {
		return errors.New("server did not send challenge")
	}
	var ch signalproto.ChallengePayload
	if err := json.Unmarshal(env.Payload, &ch); err != nil {
		return err
	}

	// 2. Send Ed25519 auth
	authOK, err := performClientAuth(conn, sc.id, ch.Nonce)
	if err != nil {
		return err
	}
	sc.turnEnabled.Store(authOK.TurnEnabled)
	sc.publicDir.Store(authOK.PublicDir)

	sess = &signalSession{
		conn:   conn,
		sendCh: make(chan []byte, 128),
		stopCh: make(chan struct{}),
	}
	sc.connMu.Lock()
	sc.session = sess
	sc.connMu.Unlock()

	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-sc.ctx.Done():
				return
			case <-sess.stopCh:
				return
			case msg := <-sess.sendCh:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					_ = conn.Close()
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	sc.roomsMu.Lock()
	sc.sessionRooms = make(map[string]struct{})
	sc.roomsMu.Unlock()
	sc.setState(StateConnected, "")
	if onAuthenticated != nil {
		onAuthenticated()
	}

	// Refresh ICE servers, rejoin remembered rooms once, then invoke onConnected.
	go func() {
		_, _ = sc.FetchICEServers(sc.ctx)
		sc.roomsMu.RLock()
		rids := make([]string, 0, len(sc.rooms))
		for rid := range sc.rooms {
			rids = append(rids, rid)
		}
		sc.roomsMu.RUnlock()
		for _, rid := range rids {
			_ = sc.JoinRoom(rid)
		}
		if sc.cb.onConnected != nil {
			sc.cb.onConnected()
		}
	}()

	_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		return nil
	})
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		_ = conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(5*time.Second))
		return nil
	})

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			sess.stop()
			<-writeDone
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		var incoming signalproto.Envelope
		if err := json.Unmarshal(msgBytes, &incoming); err != nil {
			continue
		}
		sc.dispatch(incoming)
	}
}

func (sc *SignalClient) dispatch(env signalproto.Envelope) {
	if env.ID != "" {
		sc.pendingMu.Lock()
		ch, ok := sc.pending[env.ID]
		if ok {
			delete(sc.pending, env.ID)
		}
		sc.pendingMu.Unlock()
		if ok {
			ch <- env
			close(ch)
			// Also deliver room_peers to callback so mesh updates seamlessly.
			if env.Type != signalproto.TypeRoomPeers {
				return
			}
		}
	}

	switch env.Type {
	case signalproto.TypeRoomPeers:
		var p signalproto.RoomPeersPayload
		if json.Unmarshal(env.Payload, &p) == nil && sc.cb.onRoomPeers != nil {
			sc.cb.onRoomPeers(p)
		}
	case signalproto.TypePeerJoined:
		var p signalproto.PeerPresencePayload
		if json.Unmarshal(env.Payload, &p) == nil && sc.cb.onPeerJoined != nil {
			sc.cb.onPeerJoined(p)
		}
	case signalproto.TypePeerLeft:
		var p signalproto.PeerPresencePayload
		if json.Unmarshal(env.Payload, &p) == nil && sc.cb.onPeerLeft != nil {
			sc.cb.onPeerLeft(p)
		}
	case signalproto.TypeSignal:
		var p signalproto.SignalPayload
		if json.Unmarshal(env.Payload, &p) == nil && sc.cb.onSignal != nil {
			sc.cb.onSignal(p)
		}
	case signalproto.TypeError:
		var ep signalproto.ErrorPayload
		if json.Unmarshal(env.Payload, &ep) == nil {
			log.Printf("[Community/Signal] server error: %s: %s", ep.Code, ep.Message)
		}
	case signalproto.TypeICEServers:
		var p signalproto.ICEServersPayload
		if json.Unmarshal(env.Payload, &p) == nil {
			sc.iceMu.Lock()
			sc.iceServers = p.Servers
			ttl := time.Duration(p.TTLSec) * time.Second
			if ttl <= 0 {
				ttl = time.Hour
			}
			sc.iceExpiry = time.Now().Add(ttl - time.Minute)
			sc.iceMu.Unlock()
		}
	}
}

func (sc *SignalClient) send(msgType, id string, payload any) error {
	frame, err := signalproto.EncodeEnvelope(msgType, id, payload)
	if err != nil {
		return err
	}
	sc.connMu.Lock()
	sess := sc.session
	sc.connMu.Unlock()
	if sess == nil {
		return errors.New("not connected to signaling server")
	}
	select {
	case <-sess.stopCh:
		return errors.New("not connected to signaling server")
	case sess.sendCh <- frame:
		return nil
	default:
		return errors.New("signaling send buffer full")
	}
}

func (sc *SignalClient) request(ctx context.Context, msgType string, payload any) (signalproto.Envelope, error) {
	id := fmt.Sprintf("r-%d", sc.reqSeq.Add(1))
	ch := make(chan signalproto.Envelope, 1)
	sc.pendingMu.Lock()
	sc.pending[id] = ch
	sc.pendingMu.Unlock()

	if err := sc.send(msgType, id, payload); err != nil {
		sc.pendingMu.Lock()
		delete(sc.pending, id)
		sc.pendingMu.Unlock()
		return signalproto.Envelope{}, err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return signalproto.Envelope{}, errors.New("signaling connection closed")
		}
		if resp.Type == signalproto.TypeError {
			var ep signalproto.ErrorPayload
			_ = json.Unmarshal(resp.Payload, &ep)
			return resp, fmt.Errorf("%s: %s", ep.Code, ep.Message)
		}
		return resp, nil
	case <-ctx.Done():
		sc.pendingMu.Lock()
		delete(sc.pending, id)
		sc.pendingMu.Unlock()
		return signalproto.Envelope{}, ctx.Err()
	}
}

func (sc *SignalClient) failAllPending() {
	sc.pendingMu.Lock()
	for id, ch := range sc.pending {
		delete(sc.pending, id)
		close(ch)
	}
	sc.pendingMu.Unlock()
}

// JoinRoom subscribes to a rendezvous ID (and remembers it across reconnects).
func (sc *SignalClient) JoinRoom(rendezvousID string) error {
	sc.roomsMu.Lock()
	sc.rooms[rendezvousID] = struct{}{}
	if _, sent := sc.sessionRooms[rendezvousID]; sent {
		sc.roomsMu.Unlock()
		return nil
	}
	sc.sessionRooms[rendezvousID] = struct{}{}
	sc.roomsMu.Unlock()
	if err := sc.send(signalproto.TypeJoinRoom, "", signalproto.JoinRoomPayload{RendezvousID: rendezvousID}); err != nil {
		sc.roomsMu.Lock()
		delete(sc.sessionRooms, rendezvousID)
		sc.roomsMu.Unlock()
		return err
	}
	return nil
}

// RefreshRoomPeers re-sends join_room to refresh neighbor sampling in large rooms (> 40 peers).
func (sc *SignalClient) RefreshRoomPeers(rendezvousID string) error {
	sc.roomsMu.RLock()
	_, joined := sc.rooms[rendezvousID]
	sc.roomsMu.RUnlock()
	if !joined {
		return errors.New("room not joined")
	}
	return sc.send(signalproto.TypeJoinRoom, "", signalproto.JoinRoomPayload{RendezvousID: rendezvousID})
}

// ICEExpiringSoon reports whether cached ICE/TURN credentials are missing or expire within d.
func (sc *SignalClient) ICEExpiringSoon(within time.Duration) bool {
	sc.iceMu.RLock()
	exp := sc.iceExpiry
	sc.iceMu.RUnlock()
	if exp.IsZero() {
		return true
	}
	return time.Now().Add(within).After(exp)
}

// LeaveRoom unsubscribes from a rendezvous ID.
func (sc *SignalClient) LeaveRoom(rendezvousID string) error {
	sc.roomsMu.Lock()
	delete(sc.rooms, rendezvousID)
	delete(sc.sessionRooms, rendezvousID)
	sc.roomsMu.Unlock()
	return sc.send(signalproto.TypeLeaveRoom, "", signalproto.LeaveRoomPayload{RendezvousID: rendezvousID})
}

// SendSignal relays a WebRTC SDP/ICE message through the signaling server.
func (sc *SignalClient) SendSignal(p signalproto.SignalPayload) error {
	return sc.send(signalproto.TypeSignal, "", p)
}

// PublishPublicRoom publishes/refreshes a signed public room card.
func (sc *SignalClient) PublishPublicRoom(card signalproto.PublicRoomCard) error {
	return sc.send(signalproto.TypePublishPublicRoom, "", signalproto.PublishPublicRoomPayload{Card: card})
}

// PublishPublicRoomWithManifest lets a moderator refresh a public card for an offline owner.
func (sc *SignalClient) PublishPublicRoomWithManifest(card signalproto.PublicRoomCard, manifestJSON string) error {
	return sc.send(signalproto.TypePublishPublicRoom, "", signalproto.PublishPublicRoomPayload{Card: card, ManifestJSON: manifestJSON})
}

// UnpublishPublicRoom removes an owned public room card.
func (sc *SignalClient) UnpublishPublicRoom(rendezvousID string) error {
	return sc.send(signalproto.TypeUnpublishPublicRoom, "", signalproto.UnpublishPublicRoomPayload{RendezvousID: rendezvousID})
}

// ListPublicRooms queries the ephemeral public room directory.
func (sc *SignalClient) ListPublicRooms(ctx context.Context, query, tag string) ([]signalproto.PublicRoomCard, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	resp, err := sc.request(cctx, signalproto.TypeListPublicRooms, signalproto.ListPublicRoomsPayload{
		Query: query,
		Tag:   tag,
		Limit: 50,
	})
	if err != nil {
		return nil, err
	}
	var out signalproto.PublicRoomsListPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return nil, err
	}
	return out.Rooms, nil
}

// FetchICEServers requests STUN/TURN config from the server and caches it.
func (sc *SignalClient) FetchICEServers(ctx context.Context) ([]signalproto.ICEServerConfig, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	resp, err := sc.request(cctx, signalproto.TypeGetICEServers, nil)
	if err != nil {
		return nil, err
	}
	var p signalproto.ICEServerConfig
	_ = p
	var out signalproto.ICEServersPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return nil, err
	}
	sc.iceMu.Lock()
	sc.iceServers = out.Servers
	ttl := time.Duration(out.TTLSec) * time.Second
	if ttl <= 0 {
		ttl = time.Hour
	}
	sc.iceExpiry = time.Now().Add(ttl - time.Minute)
	sc.iceMu.Unlock()
	return out.Servers, nil
}

// CachedICEServers returns cached STUN/TURN configs if still valid.
func (sc *SignalClient) CachedICEServers() []signalproto.ICEServerConfig {
	sc.iceMu.RLock()
	defer sc.iceMu.RUnlock()
	if time.Now().After(sc.iceExpiry) {
		return nil
	}
	cp := make([]signalproto.ICEServerConfig, len(sc.iceServers))
	copy(cp, sc.iceServers)
	return cp
}

func performClientAuth(conn *websocket.Conn, id *crypto.Identity, nonce string) (signalproto.AuthOKPayload, error) {
	ts := time.Now().Unix()
	msg := signalproto.AuthSignPayload(nonce, ts)
	sig := cryptoSign(id, msg)
	frame, err := signalproto.EncodeEnvelope(signalproto.TypeAuth, "auth-init", signalproto.AuthPayload{
		PubKey:    base64.StdEncoding.EncodeToString(id.SignPub),
		Signature: base64.StdEncoding.EncodeToString(sig),
		Timestamp: ts,
	})
	if err != nil {
		return signalproto.AuthOKPayload{}, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
		return signalproto.AuthOKPayload{}, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, respBytes, err := conn.ReadMessage()
	if err != nil {
		return signalproto.AuthOKPayload{}, err
	}
	var env signalproto.Envelope
	if err := json.Unmarshal(respBytes, &env); err != nil {
		return signalproto.AuthOKPayload{}, err
	}
	if env.Type == signalproto.TypeError {
		var ep signalproto.ErrorPayload
		_ = json.Unmarshal(env.Payload, &ep)
		return signalproto.AuthOKPayload{}, fmt.Errorf("auth failed: %s: %s", ep.Code, ep.Message)
	}
	if env.Type != signalproto.TypeAuthOK {
		return signalproto.AuthOKPayload{}, fmt.Errorf("unexpected auth response: %s", env.Type)
	}
	var okPayload signalproto.AuthOKPayload
	if err := json.Unmarshal(env.Payload, &okPayload); err != nil {
		return signalproto.AuthOKPayload{}, err
	}
	return okPayload, nil
}

// TestSignalingServer dials a server URL using an ephemeral keypair (so it never kicks an active session),
// authenticates, measures RTT, and disconnects.
func TestSignalingServer(ctx context.Context, _ *crypto.Identity, serverURL string) SignalTestResult {
	res := SignalTestResult{URL: serverURL}
	t0 := time.Now()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	ephemeralID := &crypto.Identity{
		SignPub:  pub,
		SignPriv: priv,
		PeerID:   signalproto.DerivePeerID(pub),
	}
	dialer := websocket.Dialer{HandshakeTimeout: 8 * time.Second}
	conn, _, err := dialer.DialContext(ctx, serverURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer conn.Close()
	conn.SetReadLimit(signalproto.MaxFrameBytes)

	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	_, chBytes, err := conn.ReadMessage()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	var env signalproto.Envelope
	if err := json.Unmarshal(chBytes, &env); err != nil || env.Type != signalproto.TypeChallenge {
		res.Error = "Сервер не отправил challenge"
		return res
	}
	var ch signalproto.ChallengePayload
	_ = json.Unmarshal(env.Payload, &ch)

	okPayload, err := performClientAuth(conn, ephemeralID, ch.Nonce)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK = true
	res.LatencyMs = time.Since(t0).Milliseconds()
	res.TurnEnabled = okPayload.TurnEnabled
	res.PublicDir = okPayload.PublicDir
	res.Version = okPayload.ServerVersion
	return res
}
