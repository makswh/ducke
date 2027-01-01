package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/time/rate"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/signalproto"
)

// HubConfig controls in-memory hub behavior and limits.
type HubConfig struct {
	MaxPeers        int
	MaxRoomsPerPeer int
	AllowPublicDir  bool
	TrustProxy      bool
	TurnEnabled     bool
	TurnSecret      string
	TurnPublicIP    string
	TurnPort        int
	STUNURLs        []string
	PublicRoomTTL   time.Duration
}

type publicRoomEntry struct {
	card        signalproto.PublicRoomCard
	ownerPeerID string
	expiresAt   time.Time
}

// ClientConn represents one authenticated peer WebSocket session.
type ClientConn struct {
	peerID string
	conn   *websocket.Conn
	send   chan []byte
	done   chan struct{}
	rooms  map[string]struct{}
	hub    *Hub
	closed atomic.Bool
	mu     sync.Mutex
}

func (c *ClientConn) enqueue(frame []byte) bool {
	if c.closed.Load() {
		return false
	}
	select {
	case <-c.done:
		return false
	case c.send <- frame:
		return true
	default:
		// Slow client: drop frame rather than blocking the hub.
		return false
	}
}

func (c *ClientConn) closeConn() {
	if c.closed.CompareAndSwap(false, true) {
		close(c.done)
		_ = c.conn.Close()
	}
}

// Hub manages all in-memory peers, rendezvous rooms, public room directory, and signaling routes.
type Hub struct {
	cfg         HubConfig
	mu          sync.RWMutex
	peers       map[string]*ClientConn
	rooms       map[string]map[string]struct{}
	publicRooms map[string]*publicRoomEntry

	ipLimiter   *KeyedRateLimiter
	peerLimiter *KeyedRateLimiter

	signalsRelayed atomic.Uint64
	authFailures   atomic.Uint64

	upgrader websocket.Upgrader
	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewHub initializes a new stateless in-memory signaling hub.
func NewHub(cfg HubConfig) *Hub {
	if cfg.MaxPeers <= 0 {
		cfg.MaxPeers = 10000
	}
	if cfg.MaxRoomsPerPeer <= 0 {
		cfg.MaxRoomsPerPeer = signalproto.MaxRoomsPerPeer
	}
	if cfg.PublicRoomTTL <= 0 {
		cfg.PublicRoomTTL = signalproto.PublicRoomTTL
	}
	if cfg.TurnPort <= 0 {
		cfg.TurnPort = 3478
	}
	h := &Hub{
		cfg:         cfg,
		peers:       make(map[string]*ClientConn),
		rooms:       make(map[string]map[string]struct{}),
		publicRooms: make(map[string]*publicRoomEntry),
		ipLimiter:   NewKeyedRateLimiter(rate.Limit(5), 20, 5*time.Minute),
		peerLimiter: NewKeyedRateLimiter(rate.Limit(30), 60, 5*time.Minute),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
		stopCh: make(chan struct{}),
	}
	go h.janitor()
	return h
}

func (h *Hub) janitor() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case <-ticker.C:
			h.sweepExpiredPublicRooms()
			h.ipLimiter.Sweep()
			h.peerLimiter.Sweep()
		}
	}
}

// Close shuts down the hub and all active client connections.
func (h *Hub) Close() {
	h.stopOnce.Do(func() {
		close(h.stopCh)
	})
	h.mu.Lock()
	conns := make([]*ClientConn, 0, len(h.peers))
	for _, c := range h.peers {
		conns = append(conns, c)
	}
	h.peers = make(map[string]*ClientConn)
	h.rooms = make(map[string]map[string]struct{})
	h.publicRooms = make(map[string]*publicRoomEntry)
	h.mu.Unlock()
	for _, c := range conns {
		c.closeConn()
	}
}

// Stats returns anonymized health metrics.
func (h *Hub) Stats() signalproto.HealthResponse {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return signalproto.HealthResponse{
		Status:      "ok",
		Version:     signalproto.ProtocolVersion,
		OnlinePeers: len(h.peers),
		ActiveRooms: len(h.rooms),
		PublicRooms: len(h.publicRooms),
		TurnEnabled: h.cfg.TurnEnabled,
	}
}

// ServeWS upgrades HTTP to WebSocket, authenticates the peer, and runs read/write loops.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	ip := h.extractClientIP(r)
	if !h.ipLimiter.Allow(ip) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
		return
	}

	h.mu.RLock()
	full := len(h.peers) >= h.cfg.MaxPeers
	h.mu.RUnlock()
	if full {
		http.Error(w, "server capacity reached", http.StatusServiceUnavailable)
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	peerID, err := performHandshake(conn, h.cfg.TurnEnabled, h.cfg.AllowPublicDir)
	if err != nil {
		h.authFailures.Add(1)
		_ = conn.Close()
		return
	}

	client := &ClientConn{
		peerID: peerID,
		conn:   conn,
		send:   make(chan []byte, 128),
		done:   make(chan struct{}),
		rooms:  make(map[string]struct{}),
		hub:    h,
	}

	// Register peer (replacing any stale previous session for the same PeerID).
	h.mu.Lock()
	old := h.peers[peerID]
	h.peers[peerID] = client
	h.mu.Unlock()
	if old != nil {
		h.unregisterClient(old, false)
		old.closeConn()
	}

	go client.writeLoop()
	client.readLoop()
}

func (c *ClientConn) writeLoop() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.closeConn()
	}()
	for {
		select {
		case <-c.done:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
			return
		case msg := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *ClientConn) readLoop() {
	defer func() {
		c.hub.unregisterClient(c, true)
		c.closeConn()
	}()

	c.conn.SetReadLimit(signalproto.MaxFrameBytes)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})
	c.conn.SetPingHandler(func(appData string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		_ = c.conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(writeWait))
		return nil
	})

	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			if errors.Is(err, websocket.ErrReadLimit) || websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
				sendErrorDirect(c.conn, "", signalproto.ErrPayloadTooLarge, "frame exceeds 64 KiB limit")
			}
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))

		if !c.hub.peerLimiter.Allow(c.peerID) {
			c.sendError("", signalproto.ErrRateLimited, "too many signaling messages")
			continue
		}

		var env signalproto.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			c.sendError("", signalproto.ErrBadRequest, "invalid JSON envelope")
			continue
		}
		c.hub.handleMessage(c, env)
	}
}

func (c *ClientConn) sendEnvelope(msgType, id string, payload any) {
	frame, err := signalproto.EncodeEnvelope(msgType, id, payload)
	if err != nil {
		return
	}
	c.enqueue(frame)
}

func (c *ClientConn) sendError(id, code, message string) {
	c.sendEnvelope(signalproto.TypeError, id, signalproto.ErrorPayload{
		Code:    code,
		Message: message,
	})
}

func (h *Hub) unregisterClient(c *ClientConn, deleteFromPeers bool) {
	c.mu.Lock()
	joined := make([]string, 0, len(c.rooms))
	for rid := range c.rooms {
		joined = append(joined, rid)
	}
	c.rooms = make(map[string]struct{})
	c.mu.Unlock()

	type leaveNotification struct {
		rid        string
		totalCount int
		targets    []*ClientConn
	}
	var notifications []leaveNotification

	h.mu.Lock()
	isCurrent := h.peers[c.peerID] == c
	if deleteFromPeers && isCurrent {
		delete(h.peers, c.peerID)
		h.peerLimiter.Remove(c.peerID)
	}
	if !isCurrent && deleteFromPeers {
		// Replaced by a newer session; do not remove the newer session's room memberships.
		h.mu.Unlock()
		return
	}
	for _, rid := range joined {
		members := h.rooms[rid]
		if members == nil {
			continue
		}
		delete(members, c.peerID)
		if len(members) == 0 {
			delete(h.rooms, rid)
			continue
		}
		if len(members) <= signalproto.FullMeshThreshold {
			targets := make([]*ClientConn, 0, len(members))
			for pid := range members {
				if p := h.peers[pid]; p != nil {
					targets = append(targets, p)
				}
			}
			notifications = append(notifications, leaveNotification{
				rid:        rid,
				totalCount: len(members),
				targets:    targets,
			})
		}
	}
	h.mu.Unlock()

	for _, n := range notifications {
		frame, err := signalproto.EncodeEnvelope(signalproto.TypePeerLeft, "", signalproto.PeerPresencePayload{
			RendezvousID: n.rid,
			PeerID:       c.peerID,
			TotalCount:   n.totalCount,
		})
		if err != nil {
			continue
		}
		for _, t := range n.targets {
			t.enqueue(frame)
		}
	}
}

func (h *Hub) handleMessage(c *ClientConn, env signalproto.Envelope) {
	switch env.Type {
	case signalproto.TypePing:
		c.sendEnvelope(signalproto.TypePong, env.ID, map[string]int64{"ts": time.Now().UnixMilli()})
	case signalproto.TypeJoinRoom:
		var p signalproto.JoinRoomPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			c.sendError(env.ID, signalproto.ErrBadRequest, "invalid join_room payload")
			return
		}
		h.handleJoinRoom(c, env.ID, p)
	case signalproto.TypeLeaveRoom:
		var p signalproto.LeaveRoomPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			c.sendError(env.ID, signalproto.ErrBadRequest, "invalid leave_room payload")
			return
		}
		h.handleLeaveRoom(c, env.ID, p)
	case signalproto.TypeSignal:
		var p signalproto.SignalPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			c.sendError(env.ID, signalproto.ErrBadRequest, "invalid signal payload")
			return
		}
		h.handleSignal(c, env.ID, p)
	case signalproto.TypePublishPublicRoom:
		var p signalproto.PublishPublicRoomPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			c.sendError(env.ID, signalproto.ErrBadRequest, "invalid publish_public_room payload")
			return
		}
		h.handlePublishPublicRoom(c, env.ID, p)
	case signalproto.TypeUnpublishPublicRoom:
		var p signalproto.UnpublishPublicRoomPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			c.sendError(env.ID, signalproto.ErrBadRequest, "invalid unpublish_public_room payload")
			return
		}
		h.handleUnpublishPublicRoom(c, env.ID, p)
	case signalproto.TypeListPublicRooms:
		var p signalproto.ListPublicRoomsPayload
		if len(env.Payload) > 0 {
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				c.sendError(env.ID, signalproto.ErrBadRequest, "invalid list_public_rooms payload")
				return
			}
		}
		h.handleListPublicRooms(c, env.ID, p)
	case signalproto.TypeGetICEServers:
		h.handleGetICEServers(c, env.ID)
	default:
		c.sendError(env.ID, signalproto.ErrBadRequest, "unknown message type: "+env.Type)
	}
}

func (h *Hub) handleJoinRoom(c *ClientConn, reqID string, p signalproto.JoinRoomPayload) {
	if !signalproto.IsValidRendezvousID(p.RendezvousID) {
		c.sendError(reqID, signalproto.ErrBadRequest, "rendezvousId must be 64 lowercase hex chars")
		return
	}

	c.mu.Lock()
	_, already := c.rooms[p.RendezvousID]
	if !already && len(c.rooms) >= h.cfg.MaxRoomsPerPeer {
		c.mu.Unlock()
		c.sendError(reqID, signalproto.ErrRoomLimitExceeded, "room limit exceeded")
		return
	}
	c.rooms[p.RendezvousID] = struct{}{}
	c.mu.Unlock()

	var notifyTargets []*ClientConn
	var peers []string
	var totalCount int
	var isFullList bool

	h.mu.Lock()
	members := h.rooms[p.RendezvousID]
	if members == nil {
		members = make(map[string]struct{})
		h.rooms[p.RendezvousID] = members
	}
	members[c.peerID] = struct{}{}
	totalCount = len(members)
	peers, isFullList = selectNeighborsLocked(members, c.peerID)

	if !already && totalCount <= signalproto.FullMeshThreshold {
		notifyTargets = make([]*ClientConn, 0, totalCount)
		for pid := range members {
			if pid == c.peerID {
				continue
			}
			if peer := h.peers[pid]; peer != nil {
				notifyTargets = append(notifyTargets, peer)
			}
		}
	}
	h.mu.Unlock()

	c.sendEnvelope(signalproto.TypeRoomPeers, reqID, signalproto.RoomPeersPayload{
		RendezvousID: p.RendezvousID,
		TotalCount:   totalCount,
		Peers:        peers,
		IsFullList:   isFullList,
	})

	if len(notifyTargets) > 0 {
		frame, err := signalproto.EncodeEnvelope(signalproto.TypePeerJoined, "", signalproto.PeerPresencePayload{
			RendezvousID: p.RendezvousID,
			PeerID:       c.peerID,
			TotalCount:   totalCount,
		})
		if err == nil {
			for _, t := range notifyTargets {
				t.enqueue(frame)
			}
		}
	}
}

func (h *Hub) handleLeaveRoom(c *ClientConn, reqID string, p signalproto.LeaveRoomPayload) {
	if !signalproto.IsValidRendezvousID(p.RendezvousID) {
		c.sendError(reqID, signalproto.ErrBadRequest, "invalid rendezvousId")
		return
	}

	c.mu.Lock()
	_, joined := c.rooms[p.RendezvousID]
	delete(c.rooms, p.RendezvousID)
	c.mu.Unlock()
	if !joined {
		return
	}

	var targets []*ClientConn
	var totalCount int
	h.mu.Lock()
	members := h.rooms[p.RendezvousID]
	if members != nil {
		delete(members, c.peerID)
		totalCount = len(members)
		if totalCount == 0 {
			delete(h.rooms, p.RendezvousID)
		} else if totalCount <= signalproto.FullMeshThreshold {
			for pid := range members {
				if peer := h.peers[pid]; peer != nil {
					targets = append(targets, peer)
				}
			}
		}
	}
	h.mu.Unlock()

	if len(targets) > 0 {
		frame, err := signalproto.EncodeEnvelope(signalproto.TypePeerLeft, "", signalproto.PeerPresencePayload{
			RendezvousID: p.RendezvousID,
			PeerID:       c.peerID,
			TotalCount:   totalCount,
		})
		if err == nil {
			for _, t := range targets {
				t.enqueue(frame)
			}
		}
	}
}

func (h *Hub) handleSignal(c *ClientConn, reqID string, p signalproto.SignalPayload) {
	if p.TargetPeerID == "" || p.TargetPeerID == c.peerID {
		c.sendError(reqID, signalproto.ErrBadRequest, "invalid targetPeerId")
		return
	}
	if p.Kind != signalproto.SignalOffer && p.Kind != signalproto.SignalAnswer && p.Kind != signalproto.SignalICE {
		c.sendError(reqID, signalproto.ErrBadRequest, "invalid signal kind")
		return
	}
	if p.Purpose == "" {
		p.Purpose = signalproto.PurposeMesh
	}
	if p.Purpose != signalproto.PurposeMesh && p.Purpose != signalproto.PurposeDM && p.Purpose != signalproto.PurposeSwarm {
		c.sendError(reqID, signalproto.ErrBadRequest, "invalid signal purpose")
		return
	}
	if len(p.Data) > signalproto.MaxSignalDataBytes {
		c.sendError(reqID, signalproto.ErrPayloadTooLarge, "signal payload exceeds 12 KiB limit")
		return
	}

	h.mu.RLock()
	target := h.peers[p.TargetPeerID]
	if target == nil {
		h.mu.RUnlock()
		c.sendError(reqID, signalproto.ErrPeerOffline, "target peer is offline")
		return
	}
	if p.Purpose == signalproto.PurposeMesh || p.Purpose == signalproto.PurposeSwarm {
		members := h.rooms[p.RendezvousID]
		if members == nil {
			h.mu.RUnlock()
			c.sendError(reqID, signalproto.ErrNotInRoom, "room not found or not joined")
			return
		}
		_, senderIn := members[c.peerID]
		_, targetIn := members[p.TargetPeerID]
		if !senderIn || !targetIn {
			h.mu.RUnlock()
			c.sendError(reqID, signalproto.ErrNotInRoom, "both peers must be in the room")
			return
		}
	}
	h.mu.RUnlock()

	p.FromPeerID = c.peerID
	frame, err := signalproto.EncodeEnvelope(signalproto.TypeSignal, "", p)
	if err != nil {
		c.sendError(reqID, signalproto.ErrBadRequest, "failed to encode signal")
		return
	}
	if target.enqueue(frame) {
		h.signalsRelayed.Add(1)
	}
}

func (h *Hub) handlePublishPublicRoom(c *ClientConn, reqID string, p signalproto.PublishPublicRoomPayload) {
	if !h.cfg.AllowPublicDir {
		c.sendError(reqID, signalproto.ErrPublicDirDisabled, "public directory disabled on this server")
		return
	}
	now := time.Now()
	ownerPeerID, signerPeerID, err := signalproto.VerifyPublicRoomCardWithSigner(p.Card, now)
	if err != nil {
		c.sendError(reqID, signalproto.ErrInvalidSignature, err.Error())
		return
	}
	if signerPeerID != c.peerID {
		c.sendError(reqID, signalproto.ErrUnauthorized, "card must be signed by the publishing peer")
		return
	}
	if p.Card.PublisherPubKey == "" {
		if ownerPeerID != c.peerID {
			c.sendError(reqID, signalproto.ErrUnauthorized, "only the room owner can publish or refresh this card")
			return
		}
	} else {
		// Moderator heartbeat on behalf of an offline owner: the signed manifest must prove moderator rights.
		var m crypto.RoomManifest
		if p.ManifestJSON == "" || len(p.ManifestJSON) > 48*1024 || json.Unmarshal([]byte(p.ManifestJSON), &m) != nil {
			c.sendError(reqID, signalproto.ErrBadRequest, "moderator publish requires a valid manifest")
			return
		}
		if err := m.VerifyStandalone(); err != nil {
			c.sendError(reqID, signalproto.ErrInvalidSignature, "invalid room manifest: "+err.Error())
			return
		}
		if m.RoomID != p.Card.RoomID || m.OwnerPubKey != p.Card.OwnerPubKey || !m.IsPublic || !m.IsModerator(c.peerID) || m.IsBanned(c.peerID) {
			c.sendError(reqID, signalproto.ErrUnauthorized, "peer is not a moderator of this public room")
			return
		}
		if m.EffectiveInitialOwnerPubKey() != effectiveKeySeed(p.Card) {
			c.sendError(reqID, signalproto.ErrUnauthorized, "key seed does not match manifest")
			return
		}
	}

	h.mu.Lock()
	h.publicRooms[p.Card.RendezvousID] = &publicRoomEntry{
		card:        p.Card,
		ownerPeerID: ownerPeerID,
		expiresAt:   now.Add(h.cfg.PublicRoomTTL),
	}
	h.mu.Unlock()
}

func effectiveKeySeed(card signalproto.PublicRoomCard) string {
	if card.KeySeedPubKey != "" {
		return card.KeySeedPubKey
	}
	return card.OwnerPubKey
}

func (h *Hub) handleUnpublishPublicRoom(c *ClientConn, reqID string, p signalproto.UnpublishPublicRoomPayload) {
	h.mu.Lock()
	entry := h.publicRooms[p.RendezvousID]
	if entry != nil && entry.ownerPeerID == c.peerID {
		delete(h.publicRooms, p.RendezvousID)
	}
	h.mu.Unlock()
}

func (h *Hub) handleListPublicRooms(c *ClientConn, reqID string, p signalproto.ListPublicRoomsPayload) {
	if !h.cfg.AllowPublicDir {
		c.sendError(reqID, signalproto.ErrPublicDirDisabled, "public directory disabled on this server")
		return
	}
	query := strings.ToLower(strings.TrimSpace(p.Query))
	tag := strings.ToLower(strings.TrimSpace(p.Tag))
	limit := p.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := p.Offset
	if offset < 0 {
		offset = 0
	}

	now := time.Now()
	h.mu.RLock()
	matched := make([]signalproto.PublicRoomCard, 0, len(h.publicRooms))
	for rid, entry := range h.publicRooms {
		if now.After(entry.expiresAt) {
			continue
		}
		card := entry.card
		if members := h.rooms[rid]; members != nil {
			card.OnlineCount = len(members)
		} else {
			card.OnlineCount = 0
		}
		if query != "" {
			haystack := strings.ToLower(card.Title + " " + card.Description)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		if tag != "" {
			found := false
			for _, t := range card.Tags {
				if strings.ToLower(t) == tag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		matched = append(matched, card)
	}
	h.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].OnlineCount != matched[j].OnlineCount {
			return matched[i].OnlineCount > matched[j].OnlineCount
		}
		return matched[i].UpdatedAt > matched[j].UpdatedAt
	})

	total := len(matched)
	if offset >= total {
		matched = []signalproto.PublicRoomCard{}
	} else {
		end := offset + limit
		if end > total {
			end = total
		}
		matched = matched[offset:end]
	}

	c.sendEnvelope(signalproto.TypePublicRoomsList, reqID, signalproto.PublicRoomsListPayload{
		Total: total,
		Rooms: matched,
	})
}

func (h *Hub) handleGetICEServers(c *ClientConn, reqID string) {
	servers := make([]signalproto.ICEServerConfig, 0, 2)
	if len(h.cfg.STUNURLs) > 0 {
		servers = append(servers, signalproto.ICEServerConfig{
			URLs: h.cfg.STUNURLs,
		})
	} else if h.cfg.TurnPublicIP != "" {
		servers = append(servers, signalproto.ICEServerConfig{
			URLs: []string{fmt.Sprintf("stun:%s:%d", h.cfg.TurnPublicIP, h.cfg.TurnPort)},
		})
	}

	ttlSec := int(signalproto.DefaultTURNTTL.Seconds())
	if h.cfg.TurnEnabled && h.cfg.TurnSecret != "" && h.cfg.TurnPublicIP != "" {
		exp := time.Now().Add(signalproto.DefaultTURNTTL).Unix()
		user, cred := signalproto.GenerateTURNCredentials(h.cfg.TurnSecret, c.peerID, exp)
		servers = append(servers, signalproto.ICEServerConfig{
			URLs: []string{
				fmt.Sprintf("turn:%s:%d?transport=udp", h.cfg.TurnPublicIP, h.cfg.TurnPort),
			},
			Username:   user,
			Credential: cred,
		})
	}

	c.sendEnvelope(signalproto.TypeICEServers, reqID, signalproto.ICEServersPayload{
		Servers: servers,
		TTLSec:  ttlSec,
	})
}

func (h *Hub) sweepExpiredPublicRooms() {
	now := time.Now()
	h.mu.Lock()
	for rid, entry := range h.publicRooms {
		if now.After(entry.expiresAt) {
			delete(h.publicRooms, rid)
		}
	}
	h.mu.Unlock()
}

// selectNeighborsLocked implements the normative Ducke neighbor selection algorithm:
// - totalPeers <= 40: return all peers except self (Full Mesh).
// - totalPeers > 40: sort lexicographically, pick ±4 ring neighbors + up to 16 random expanders.
func selectNeighborsLocked(members map[string]struct{}, selfPeerID string) ([]string, bool) {
	total := len(members)
	if total <= 1 {
		return []string{}, true
	}

	if total <= signalproto.FullMeshThreshold {
		peers := make([]string, 0, total-1)
		for pid := range members {
			if pid != selfPeerID {
				peers = append(peers, pid)
			}
		}
		sort.Strings(peers)
		return peers, true
	}

	sorted := make([]string, 0, total)
	for pid := range members {
		sorted = append(sorted, pid)
	}
	sort.Strings(sorted)

	selfIdx := sort.SearchStrings(sorted, selfPeerID)
	selected := make(map[string]struct{}, signalproto.RingNeighborsEachSide*2+signalproto.RandomExpanderNeighbors)

	// Deterministic ring neighbors (±4 modulo N).
	for offset := 1; offset <= signalproto.RingNeighborsEachSide; offset++ {
		next := sorted[(selfIdx+offset)%total]
		prev := sorted[(selfIdx-offset+total)%total]
		if next != selfPeerID {
			selected[next] = struct{}{}
		}
		if prev != selfPeerID {
			selected[prev] = struct{}{}
		}
	}

	// Build remaining pool for random expanders.
	remaining := make([]string, 0, total-len(selected)-1)
	for _, pid := range sorted {
		if pid == selfPeerID {
			continue
		}
		if _, ok := selected[pid]; !ok {
			remaining = append(remaining, pid)
		}
	}
	rand.Shuffle(len(remaining), func(i, j int) {
		remaining[i], remaining[j] = remaining[j], remaining[i]
	})
	limit := signalproto.RandomExpanderNeighbors
	if limit > len(remaining) {
		limit = len(remaining)
	}
	for i := 0; i < limit; i++ {
		selected[remaining[i]] = struct{}{}
	}

	out := make([]string, 0, len(selected))
	for pid := range selected {
		out = append(out, pid)
	}
	sort.Strings(out)
	return out, false
}

func isTrustedProxyIP(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func (h *Hub) extractClientIP(r *http.Request) string {
	remoteIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteIP = host
	}
	if h.cfg.TrustProxy && isTrustedProxyIP(remoteIP) {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			candidate := strings.TrimSpace(parts[0])
			if parsed := net.ParseIP(candidate); parsed != nil {
				return parsed.String()
			}
		}
	}
	return remoteIP
}
