package community

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
	"github.com/gorilla/websocket"
	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/zeebo/blake3"
)

// Minimal in-test signaling hub reusing signalproto directly (avoids importing package main).
type testSignalPeer struct {
	peerID string
	conn   *websocket.Conn
	mu     sync.Mutex
}

func (p *testSignalPeer) send(t string, id string, payload any) {
	b, err := signalproto.EncodeEnvelope(t, id, payload)
	if err != nil {
		return
	}
	p.mu.Lock()
	_ = p.conn.WriteMessage(websocket.TextMessage, b)
	p.mu.Unlock()
}

func startLoopbackSignal(t *testing.T) string {
	t.Helper()
	var mu sync.Mutex
	peers := make(map[string]*testSignalPeer)
	rooms := make(map[string]map[string]struct{})
	publicCards := make(map[string]signalproto.PublicRoomCard)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		nonce, _ := signalproto.GenerateNonce()
		b, _ := signalproto.EncodeEnvelope(signalproto.TypeChallenge, "", signalproto.ChallengePayload{
			Nonce:         nonce,
			ServerVersion: signalproto.ProtocolVersion,
			Timestamp:     time.Now().Unix(),
		})
		_ = conn.WriteMessage(websocket.TextMessage, b)
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env signalproto.Envelope
		if json.Unmarshal(data, &env) != nil || env.Type != signalproto.TypeAuth {
			return
		}
		var auth signalproto.AuthPayload
		_ = json.Unmarshal(env.Payload, &auth)
		pid, err := signalproto.VerifyAuthSignature(nonce, auth, time.Now())
		if err != nil {
			return
		}
		tp := &testSignalPeer{peerID: pid, conn: conn}
		mu.Lock()
		peers[pid] = tp
		mu.Unlock()
		tp.send(signalproto.TypeAuthOK, env.ID, signalproto.AuthOKPayload{PeerID: pid, ServerVersion: "1.0"})

		joined := make(map[string]struct{})
		defer func() {
			mu.Lock()
			if peers[pid] == tp {
				delete(peers, pid)
				for rid := range joined {
					if rm := rooms[rid]; rm != nil {
						delete(rm, pid)
					}
				}
			}
			mu.Unlock()
		}()

		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var in signalproto.Envelope
			if json.Unmarshal(msg, &in) != nil {
				continue
			}
			switch in.Type {
			case signalproto.TypePing:
				tp.send(signalproto.TypePong, in.ID, map[string]int64{"ts": time.Now().UnixMilli()})
			case signalproto.TypePublishPublicRoom:
				var pp signalproto.PublishPublicRoomPayload
				if json.Unmarshal(in.Payload, &pp) == nil {
					if owner, err := signalproto.VerifyPublicRoomCard(pp.Card, time.Now()); err == nil && owner == pid {
						mu.Lock()
						publicCards[pp.Card.RendezvousID] = pp.Card
						mu.Unlock()
					}
				}
			case signalproto.TypeUnpublishPublicRoom:
				var up signalproto.UnpublishPublicRoomPayload
				if json.Unmarshal(in.Payload, &up) == nil {
					mu.Lock()
					delete(publicCards, up.RendezvousID)
					mu.Unlock()
				}
			case signalproto.TypeListPublicRooms:
				mu.Lock()
				list := make([]signalproto.PublicRoomCard, 0, len(publicCards))
				for rid, c := range publicCards {
					c.OnlineCount = len(rooms[rid])
					list = append(list, c)
				}
				mu.Unlock()
				tp.send(signalproto.TypePublicRoomsList, in.ID, signalproto.PublicRoomsListPayload{
					Total: len(list),
					Rooms: list,
				})
			case signalproto.TypeGetICEServers:
				tp.send(signalproto.TypeICEServers, in.ID, signalproto.ICEServersPayload{Servers: []signalproto.ICEServerConfig{}, TTLSec: 3600})
			case signalproto.TypeJoinRoom:
				var jp signalproto.JoinRoomPayload
				_ = json.Unmarshal(in.Payload, &jp)
				_, already := joined[jp.RendezvousID]
				joined[jp.RendezvousID] = struct{}{}
				mu.Lock()
				if rooms[jp.RendezvousID] == nil {
					rooms[jp.RendezvousID] = make(map[string]struct{})
				}
				rooms[jp.RendezvousID][pid] = struct{}{}
				var others []string
				var targets []*testSignalPeer
				for other := range rooms[jp.RendezvousID] {
					if other != pid {
						others = append(others, other)
						if !already {
							if op := peers[other]; op != nil {
								targets = append(targets, op)
							}
						}
					}
				}
				total := len(rooms[jp.RendezvousID])
				mu.Unlock()
				tp.send(signalproto.TypeRoomPeers, in.ID, signalproto.RoomPeersPayload{
					RendezvousID: jp.RendezvousID,
					TotalCount:   total,
					Peers:        others,
					IsFullList:   true,
				})
				if !already {
					for _, op := range targets {
						op.send(signalproto.TypePeerJoined, "", signalproto.PeerPresencePayload{
							RendezvousID: jp.RendezvousID,
							PeerID:       pid,
							TotalCount:   total,
						})
					}
				}
			case signalproto.TypeSignal:
				var sp signalproto.SignalPayload
				_ = json.Unmarshal(in.Payload, &sp)
				sp.FromPeerID = pid
				mu.Lock()
				target := peers[sp.TargetPeerID]
				mu.Unlock()
				if target != nil {
					target.send(signalproto.TypeSignal, "", sp)
				}
			}
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func makeTestService(t *testing.T, name, signalURL string) *CommunityService {
	t.Helper()
	return makeTestServiceAtDir(t, t.TempDir(), name, signalURL)
}

// Opt in to a local virtual LAN on hosts where Windows adapter discovery
// takes longer than ICE negotiation. The default still exercises native UDP.
var testLANs sync.Map

func testLAN(t *testing.T) *vnet.Router {
	t.Helper()
	if r, ok := testLANs.Load(t); ok {
		return r.(*vnet.Router)
	}
	r, err := vnet.NewRouter(&vnet.RouterConfig{CIDR: "10.42.0.0/24", QueueSize: 16384, LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Start(); err != nil {
		t.Fatal(err)
	}
	testLANs.Store(t, r)
	t.Cleanup(func() { testLANs.Delete(t); _ = r.Stop() })
	return r
}

func makeTestServiceAtDir(t *testing.T, dir, name, signalURL string) *CommunityService {
	t.Helper()
	db, err := database.InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cfgMgr, err := config.NewConfigManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := cfgMgr.GetSettings()
	s.Community.Enabled = true
	s.Community.Nickname = name
	s.Community.ActiveSignalingURL = signalURL
	s.Community.SignalingServers = []string{signalURL}
	s.Community.AutoSeedDownloads = true
	s.Community.AllowTurnFallback = false
	s.Community.CustomSTUNServers = []string{}
	_ = cfgMgr.SaveSettings(s)

	svc, err := newCommunityService(dir, db, cfgMgr, nil, nil, testMeshFactory(t))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func testMeshFactory(t *testing.T) func(string, meshCallbacks) *MeshManager {
	t.Helper()
	factory := NewMeshManager
	_, useLAN := testLANs.Load(t)
	if useLAN || os.Getenv("DUCKE_TEST_VNET") == "1" {
		router := testLAN(t)
		factory = func(id string, cb meshCallbacks) *MeshManager {
			n, err := vnet.NewNet(&vnet.NetConfig{})
			if err != nil {
				t.Fatal(err)
			}
			if err = router.AddNet(n); err != nil {
				t.Fatal(err)
			}
			cb.customNet = n
			return NewMeshManager(id, cb)
		}
	}
	return factory
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", desc)
}

func TestSanitizeShareRelPath(t *testing.T) {
	bad := []string{
		"",
		"../secret.txt",
		"a/../../evil.exe",
		"/etc/passwd",
		`C:\Windows\system32\cmd.exe`,
		`sub\file.bin`,
		"CON",
		"folder/COM1.txt",
		"NUL.dat",
		"trailing.",
		"trailing ",
		"null\x00byte",
	}
	for _, p := range bad {
		if _, err := SanitizeShareRelPath(p); err == nil {
			t.Errorf("expected path %q to be rejected", p)
		}
	}
	good := []string{"game.exe", "data/levels/map01.pak", "README.md"}
	for _, p := range good {
		if got, err := SanitizeShareRelPath(p); err != nil || got != p {
			t.Errorf("expected path %q to be accepted, got %q err=%v", p, got, err)
		}
	}
}

func TestCommunityE2E_ChatCatchupDMBanAndSwarm(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "alice & bob connected to signal", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	// 1. Alice creates room & Bob joins via invite link.
	room, err := alice.CreateRoom(CreateRoomRequest{Title: "E2E Room", Description: "Test", Tags: []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	invite, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(invite); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 15*time.Second, "alice & bob WebRTC mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// 2. E2EE room chat from Alice -> Bob.
	if _, err := alice.SendRoomMessage(room.RoomID, "text", "Привет из зашифрованного чата!", "", ""); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives room message", func() bool {
		msgs, _ := bob.db.GetCommunityMessages(room.RoomID, 0, 20)
		return len(msgs) == 1 && msgs[0].Body == "Привет из зашифрованного чата!"
	})

	// 3. Carol joins later -> verify P2P catch-up sync pulls Alice's message.
	carol.Start(ctx)
	defer carol.Stop()
	waitUntil(t, 10*time.Second, "carol connected to signal", func() bool {
		sc, _, _, _ := carol.signal.State()
		return sc == StateConnected
	})
	if _, err := carol.JoinRoomByInvite(invite); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "carol catches up room history", func() bool {
		msgs, _ := carol.db.GetCommunityMessages(room.RoomID, 0, 20)
		return len(msgs) == 1 && msgs[0].Body == "Привет из зашифрованного чата!"
	})

	// 4. DM from Alice to Bob (live) and ACK delivered.
	dm, err := alice.SendDirectMessage(bob.id.PeerID, "text", "Секретное ЛС", "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives DM and alice gets delivered ACK", func() bool {
		dmsB, _ := bob.db.GetCommunityDMs(alice.id.PeerID, 0, 10)
		dmsA, _ := alice.db.GetCommunityDMs(bob.id.PeerID, 0, 10)
		return len(dmsB) == 1 && dmsB[0].Body == "Секретное ЛС" &&
			len(dmsA) == 1 && dmsA[0].MsgID == dm.MsgID && dmsA[0].DeliveryStatus == "delivered"
	})

	// 5. Alice shares a multi-file nested game folder (~1.5 MiB) -> Bob downloads -> verify BLAKE3.
	srcDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcDir, "bin", "data"), 0755)
	payload1 := make([]byte, 900*1024)
	payload2 := make([]byte, 650*1024)
	_, _ = rand.Read(payload1)
	_, _ = rand.Read(payload2)
	_ = os.WriteFile(filepath.Join(srcDir, "game.bin"), payload1, 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "bin", "data", "level.pak"), payload2, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID:      room.RoomID,
		LocalPath:   srcDir,
		Title:       "Test Game",
		Description: "Portable build",
		Version:     "v1.0",
		Tags:        []string{"portable"},
		PostInChat:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives share announcement", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil && s.ManifestHash == shareDTO.ManifestHash
	})

	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob P2P DownloadShare failed: %v", err)
	}
	got1, _ := os.ReadFile(filepath.Join(bobDest, "game.bin"))
	got2, _ := os.ReadFile(filepath.Join(bobDest, "bin", "data", "level.pak"))
	if !bytes.Equal(got1, payload1) || !bytes.Equal(got2, payload2) {
		t.Fatal("downloaded files do not match original bytes")
	}

	// Verify Bob auto-registered as seeder!
	bobShare, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
	if bobShare == nil || !bobShare.IsSeeding {
		t.Fatal("expected bob to auto-seed after download")
	}

	// 6. Alice bans Bob -> keyEpoch increments to 2 -> Carol gets epoch 2, Bob cannot decrypt new messages.
	if err := alice.BanRoomPeer(room.RoomID, bob.id.PeerID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "carol receives key rotation to epoch 2", func() bool {
		r, _ := carol.db.GetCommunityRoom(room.RoomID)
		return r != nil && r.KeyEpoch == 2
	})
	if _, err := alice.SendRoomMessage(room.RoomID, "text", "Только для оставшихся", "", ""); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "carol receives epoch 2 message", func() bool {
		msgs, _ := carol.db.GetCommunityMessages(room.RoomID, 0, 20)
		for _, m := range msgs {
			if m.Body == "Только для оставшихся" {
				return true
			}
		}
		return false
	})
	bobMsgs, _ := bob.db.GetCommunityMessages(room.RoomID, 0, 20)
	for _, m := range bobMsgs {
		if m.Body == "Только для оставшихся" {
			t.Fatal("banned peer Bob must not receive or decrypt epoch 2 message")
		}
	}
}

func TestCommunityE2E_SignalTestAndDisconnectState(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	res := TestSignalingServer(ctx, alice.Identity(), wsURL)
	if !res.OK || res.Version != signalproto.ProtocolVersion {
		t.Fatalf("expected TestSignalingServer OK, got %+v", res)
	}

	// Bad URL reports OK=false cleanly.
	bad := TestSignalingServer(ctx, alice.Identity(), "ws://127.0.0.1:1/ws")
	if bad.OK || bad.Error == "" {
		t.Fatalf("expected failed test result for unreachable server, got %+v", bad)
	}

	alice.Start(ctx)
	waitUntil(t, 5*time.Second, "alice connected", func() bool {
		st, _, _, _ := alice.signal.State()
		return st == StateConnected
	})
	alice.Stop()
	if st := alice.GetStatus().State; st != string(StateDisconnected) {
		t.Fatalf("expected disconnected after Stop, got %s", st)
	}
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	_, _ = rand.Read(img.Pix)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestCommunityE2E_OfflineDMOutboxAndMediaTransfer(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bobDir := t.TempDir()
	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestServiceAtDir(t, bobDir, "Bob", wsURL)

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Media & Outbox"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// 1. E2EE Image Transfer (valid PNG) over WebRTC media DataChannel.
	imgBytes := makeTestPNG(t, 256, 256)
	imgPath := filepath.Join(t.TempDir(), "test.png")
	_ = os.WriteFile(imgPath, imgBytes, 0644)

	imgMsg, err := alice.SendRoomImage(room.RoomID, imgPath, "Скриншот")
	if err != nil {
		t.Fatal(err)
	}
	var att struct {
		Hash string `json:"hash"`
	}
	_ = json.Unmarshal([]byte(imgMsg.AttachmentJSON), &att)

	waitUntil(t, 10*time.Second, "bob receives image message", func() bool {
		msgs, _ := bob.db.GetCommunityMessages(room.RoomID, 0, 10)
		return len(msgs) == 1 && msgs[0].Kind == "image"
	})
	fetched, err := bob.FetchMedia(att.Hash, 8*time.Second)
	if err != nil {
		t.Fatalf("bob FetchMedia failed: %v", err)
	}
	if !bytes.Equal(fetched, imgBytes) {
		t.Fatal("fetched media bytes do not match original")
	}

	// 2. Offline DM Outbox: disconnect Bob, send DM, reconnect fresh Bob instance on same dir.
	bobPeerID := bob.id.PeerID
	bob.Stop()
	waitUntil(t, 5*time.Second, "alice sees bob disconnected", func() bool {
		return !alice.mesh.IsPeerConnected(bobPeerID)
	})

	dm, err := alice.SendDirectMessage(bobPeerID, "text", "Оффлайн-привет!", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if dm.DeliveryStatus != "pending" {
		t.Fatalf("expected initial offline DM status 'pending', got %q", dm.DeliveryStatus)
	}

	bob2 := makeTestServiceAtDir(t, bobDir, "Bob", wsURL)
	bob2.Start(ctx)
	defer bob2.Stop()

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		dmsB, _ := bob2.db.GetCommunityDMs(alice.id.PeerID, 0, 10)
		dmsA, _ := alice.db.GetCommunityDMs(bobPeerID, 0, 10)
		if len(dmsB) == 1 && dmsB[0].Body == "Оффлайн-привет!" &&
			len(dmsA) == 1 && dmsA[0].MsgID == dm.MsgID && dmsA[0].DeliveryStatus == "delivered" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	dmsB, _ := bob2.db.GetCommunityDMs(alice.id.PeerID, 0, 10)
	dmsA, _ := alice.db.GetCommunityDMs(bobPeerID, 0, 10)
	stB, _, _, _ := bob2.signal.State()
	bRooms, _ := bob2.GetRooms()
	t.Fatalf("offline DM failed: bob2Sig=%s bob2Rooms=%d aConn=%v b2Conn=%v dmsB=%+v dmsA=%+v aLessB=%v",
		stB, len(bRooms), alice.mesh.IsPeerConnected(bobPeerID), bob2.mesh.IsPeerConnected(alice.id.PeerID),
		dmsB, dmsA, alice.id.PeerID < bobPeerID)
}

func TestCommunityE2E_RelayTurnBlocksFilesAndMedia(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Relay Guard"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// Cache a valid media image on Alice, scope it to the room, and share a folder.
	blob := makeTestPNG(t, 64, 64)
	mediaHash, err := alice.StoreLocalMedia(blob, MaxMediaImageBytes)
	if err != nil {
		t.Fatal(err)
	}
	alice.recordMediaScope(mediaHash, false, room.RoomID, "")
	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "a.bin"), bytes.Repeat([]byte("G"), 80000), 0644)
	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Blocked Share",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob gets share announce", func() bool {
		s, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		return s != nil
	})

	// Simulate TURN relay on both sides.
	alice.mesh.mu.RLock()
	aLink := alice.mesh.peers[bob.id.PeerID]
	alice.mesh.mu.RUnlock()
	bob.mesh.mu.RLock()
	bLink := bob.mesh.peers[alice.id.PeerID]
	bob.mesh.mu.RUnlock()
	aLink.relayed.Store(true)
	bLink.relayed.Store(true)

	// Media fetch must NOT succeed over relayed connection.
	if _, err := bob.FetchMedia(mediaHash, 1*time.Second); err == nil {
		t.Fatal("expected FetchMedia to be blocked over TURN relay")
	}

	// File download must NOT transfer over relayed connection and must report direct-P2P note.
	dlCtx, dlCancel := context.WithTimeout(ctx, 2*time.Second)
	defer dlCancel()
	var sawBlockedNote bool
	var mu sync.Mutex
	err = bob.TransferEngine().DownloadShare(dlCtx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, t.TempDir(), nil, func(upd downloader.P2PProgressUpdate) {
		if strings.Contains(upd.StatusNote, "запрещена") {
			mu.Lock()
			sawBlockedNote = true
			mu.Unlock()
		}
	})
	if err == nil {
		t.Fatal("expected DownloadShare to refuse transfer over TURN relay")
	}
	mu.Lock()
	gotNote := sawBlockedNote
	mu.Unlock()
	if !gotNote {
		t.Fatal("expected status note explaining relay transfer is forbidden")
	}
}

func TestCommunityE2E_MultiPeerSwarmAndPauseResume(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	carol.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	defer carol.Stop()

	waitUntil(t, 10*time.Second, "all signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		sc, _, _, _ := carol.signal.State()
		return sa == StateConnected && sb == StateConnected && sc == StateConnected
	})

	room, _ := alice.CreateRoom(CreateRoomRequest{Title: "Swarm Resume"})
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	_, _ = bob.JoinRoomByInvite(inv)
	_, _ = carol.JoinRoomByInvite(inv)
	waitUntil(t, 15*time.Second, "full 3-peer mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) &&
			alice.mesh.IsPeerConnected(carol.id.PeerID) &&
			bob.mesh.IsPeerConnected(carol.id.PeerID)
	})

	// 2.2 MiB across 2 nested files (5 pieces of 512 KiB).
	srcDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcDir, "sub"), 0755)
	f1 := make([]byte, 1200*1024)
	f2 := make([]byte, 1050*1024)
	_, _ = rand.Read(f1)
	_, _ = rand.Read(f2)
	_ = os.WriteFile(filepath.Join(srcDir, "main.dat"), f1, 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "sub", "pack.bin"), f2, 0644)

	shareDTO, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
		RoomID: room.RoomID, LocalPath: srcDir, Title: "Swarm Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob & carol get share", func() bool {
		sb, _ := bob.db.GetCommunityShare(shareDTO.ShareID)
		sc, _ := carol.db.GetCommunityShare(shareDTO.ShareID)
		return sb != nil && sc != nil
	})

	// Bob downloads 100% and auto-seeds.
	bobDest := t.TempDir()
	if err := bob.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, bobDest, nil, nil); err != nil {
		t.Fatalf("bob swarm download failed: %v", err)
	}

	// Pre-populate Carol with pieces 0 and 1 + valid .ducke.p2p.state (simulating resume after pause/restart).
	aliceShare, _ := alice.db.GetCommunityShare(shareDTO.ShareID)
	var fullManifest SharedFolderManifest
	_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &fullManifest)

	carolDest := t.TempDir()
	for i := 0; i < 2; i++ {
		pData, err := readLogicalPiece(srcDir, &fullManifest, i)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeLogicalPiece(carolDest, &fullManifest, i, pData); err != nil {
			t.Fatal(err)
		}
	}
	completed := make([]byte, fullManifest.PieceCount)
	completed[0] = 1
	completed[1] = 1
	stBytes, _ := json.Marshal(p2pDownloadState{
		ManifestHash: fullManifest.ManifestHash,
		TotalBytes:   fullManifest.TotalBytes,
		PieceCount:   fullManifest.PieceCount,
		Completed:    completed,
	})
	_ = os.WriteFile(filepath.Join(carolDest, stateFileName), stBytes, 0644)

	// Carol resumes from swarm (both Alice and Bob seeding).
	if err := carol.TransferEngine().DownloadShare(ctx, room.RoomID, shareDTO.ShareID, shareDTO.ManifestHash, carolDest, nil, nil); err != nil {
		t.Fatalf("carol resumed swarm download failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carolDest, stateFileName)); !os.IsNotExist(err) {
		t.Fatal("expected .ducke.p2p.state removed after completion")
	}
	if err := VerifyFolderMatchesManifest(carolDest, &fullManifest); err != nil {
		t.Fatalf("VerifyFolderMatchesManifest failed: %v", err)
	}
	// Ensure blake3 import stays exercised if refactored.
	_ = blake3.Sum256
}

func TestCommunityE2E_PublicRoomJoinAndModeratorBan(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	carol.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	defer carol.Stop()

	waitUntil(t, 10*time.Second, "all signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		sc, _, _, _ := carol.signal.State()
		return sa == StateConnected && sb == StateConnected && sc == StateConnected
	})

	// Alice creates open public room and publishes it to the directory.
	pubRoom, err := alice.CreateRoom(CreateRoomRequest{
		Title: "Open Hub", Description: "Public room", Tags: []string{"coop"}, IsPublic: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, "public room visible in directory", func() bool {
		cards, err := bob.ListPublicRooms(ctx, "", "")
		return err == nil && len(cards) == 1 && cards[0].RoomID == pubRoom.RoomID
	})
	cards, _ := bob.ListPublicRooms(ctx, "", "")
	if _, err := bob.JoinPublicRoom(cards[0], ""); err != nil {
		t.Fatalf("bob JoinPublicRoom failed: %v", err)
	}
	if _, err := carol.JoinPublicRoom(cards[0], ""); err != nil {
		t.Fatalf("carol JoinPublicRoom failed: %v", err)
	}
	waitUntil(t, 15*time.Second, "3-peer public room mesh ready", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) &&
			alice.mesh.IsPeerConnected(carol.id.PeerID) &&
			bob.mesh.IsPeerConnected(carol.id.PeerID)
	})

	// Verify open public room chat works without invite link.
	_, _ = alice.SendRoomMessage(pubRoom.RoomID, "text", "Добро пожаловать!", "", "")
	waitUntil(t, 10*time.Second, "bob & carol receive public room message", func() bool {
		mb, _ := bob.db.GetCommunityMessages(pubRoom.RoomID, 0, 10)
		mc, _ := carol.db.GetCommunityMessages(pubRoom.RoomID, 0, 10)
		return len(mb) == 1 && len(mc) == 1
	})

	// Alice promotes Bob to moderator; Bob waits for manifest_sync, then bans Carol!
	if err := alice.SetRoomModerator(pubRoom.RoomID, bob.id.PeerID, true); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees moderator role", func() bool {
		rooms, _ := bob.GetRooms()
		for _, r := range rooms {
			if r.RoomID == pubRoom.RoomID && r.IsModerator {
				return true
			}
		}
		return false
	})
	if err := bob.BanRoomPeer(pubRoom.RoomID, carol.id.PeerID); err != nil {
		t.Fatalf("moderator Bob ban failed: %v", err)
	}
	waitUntil(t, 10*time.Second, "alice rotates to epoch 2", func() bool {
		r, _ := alice.db.GetCommunityRoom(pubRoom.RoomID)
		return r != nil && r.KeyEpoch == 2
	})
	_, _ = bob.SendRoomMessage(pubRoom.RoomID, "text", "После бана", "", "")
	waitUntil(t, 10*time.Second, "alice receives epoch 2 message from mod Bob", func() bool {
		msgs, _ := alice.db.GetCommunityMessages(pubRoom.RoomID, 0, 20)
		for _, m := range msgs {
			if m.Body == "После бана" {
				return true
			}
		}
		return false
	})
	carolMsgs, _ := carol.db.GetCommunityMessages(pubRoom.RoomID, 0, 20)
	for _, m := range carolMsgs {
		if m.Body == "После бана" {
			t.Fatal("banned peer Carol must not decrypt epoch 2 message")
		}
	}
}

func TestCommunityE2E_TestSignalDoesNotKickLiveAndReconnectHealsMesh(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Heal Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "initial mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	// 1. TestSignalingServer must use an ephemeral PeerID and never kick Alice's active session.
	res := TestSignalingServer(ctx, alice.id, wsURL)
	if !res.OK {
		t.Fatalf("TestSignalingServer failed: %s", res.Error)
	}
	time.Sleep(250 * time.Millisecond)
	if st, _, _, _ := alice.signal.State(); st != StateConnected {
		t.Fatalf("expected Alice signaling session to stay connected after Test, got %s", st)
	}
	if !alice.mesh.IsPeerConnected(bob.id.PeerID) {
		t.Fatal("expected Alice<->Bob WebRTC link to stay connected after TestSignalingServer")
	}

	// 2. Simulate abrupt WebRTC drop while signaling remains alive -> Reconcile() heals the link.
	alice.mesh.mu.RLock()
	pl := alice.mesh.peers[bob.id.PeerID]
	alice.mesh.mu.RUnlock()
	if pl == nil {
		t.Fatal("missing peerLink for Bob")
	}
	_ = pl.pc.Close()
	waitUntil(t, 5*time.Second, "mesh notices closed pc", func() bool {
		return !alice.mesh.IsPeerConnected(bob.id.PeerID)
	})

	alice.mesh.Reconcile()
	bob.mesh.Reconcile()
	waitUntil(t, 15*time.Second, "mesh healed after reconcile", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	if _, err := alice.SendRoomMessage(room.RoomID, "text", "После восстановления", "", ""); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob receives post-heal message", func() bool {
		msgs, _ := bob.db.GetCommunityMessages(room.RoomID, 0, 10)
		for _, m := range msgs {
			if m.Body == "После восстановления" {
				return true
			}
		}
		return false
	})
}

func TestCommunityE2E_ProfileNicknameUpdatePropagatesLive(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)

	var evMu sync.Mutex
	var alicePeersUpdated, bobPeersUpdated int
	alice.emit = func(eventName string, data ...any) {
		if eventName == "community:peers:updated" {
			evMu.Lock()
			alicePeersUpdated++
			evMu.Unlock()
		}
	}
	bob.emit = func(eventName string, data ...any) {
		if eventName == "community:peers:updated" {
			evMu.Lock()
			bobPeersUpdated++
			evMu.Unlock()
		}
	}

	alice.Start(ctx)
	bob.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()

	waitUntil(t, 10*time.Second, "signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{Title: "Nick Sync Room"})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := alice.GetRoomInviteLink(room.RoomID)
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
	})

	evMu.Lock()
	aliceBefore := alicePeersUpdated
	bobBefore := bobPeersUpdated
	evMu.Unlock()

	if err := alice.UpdateProfile("TestikLive", ""); err != nil {
		t.Fatalf("alice UpdateProfile failed: %v", err)
	}

	// Alice must immediately emit peers update and show the new self nickname in GetRoomMembers.
	evMu.Lock()
	aliceAfter := alicePeersUpdated
	evMu.Unlock()
	if aliceAfter <= aliceBefore {
		t.Fatalf("expected alice to emit community:peers:updated on UpdateProfile (before=%d after=%d)", aliceBefore, aliceAfter)
	}
	aMembers, err := alice.GetRoomMembers(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	foundSelf := false
	for _, m := range aMembers {
		if m.IsSelf {
			foundSelf = true
			if m.Nickname != "TestikLive" {
				t.Fatalf("expected alice self nickname 'TestikLive', got %q", m.Nickname)
			}
		}
	}
	if !foundSelf {
		t.Fatal("alice self member not found in GetRoomMembers")
	}

	// Bob must receive the signed profile_update over the live ctrl channel without reconnecting.
	waitUntil(t, 10*time.Second, "bob sees Alice renamed to TestikLive", func() bool {
		bMembers, err := bob.GetRoomMembers(room.RoomID)
		if err != nil {
			return false
		}
		for _, m := range bMembers {
			if m.PeerID == alice.id.PeerID && m.Nickname == "TestikLive" {
				return true
			}
		}
		return false
	})

	peerRec, err := bob.db.GetCommunityPeer(alice.id.PeerID)
	if err != nil || peerRec == nil || peerRec.Nickname != "TestikLive" {
		t.Fatalf("expected bob DB peer record nickname 'TestikLive', got %+v (err=%v)", peerRec, err)
	}

	evMu.Lock()
	bobAfter := bobPeersUpdated
	evMu.Unlock()
	if bobAfter <= bobBefore {
		t.Fatalf("expected bob to emit community:peers:updated on profile_update (before=%d after=%d)", bobBefore, bobAfter)
	}
}

func TestCommunityE2E_ModerationUnbanKeyRotateAndMessageDelete(t *testing.T) {
	wsURL := startLoopbackSignal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "Alice", wsURL)
	bob := makeTestService(t, "Bob", wsURL)
	carol := makeTestService(t, "Carol", wsURL)
	alice.Start(ctx)
	bob.Start(ctx)
	carol.Start(ctx)
	defer alice.Stop()
	defer bob.Stop()
	defer carol.Stop()

	waitUntil(t, 10*time.Second, "all signal connected", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		sc, _, _, _ := carol.signal.State()
		return sa == StateConnected && sb == StateConnected && sc == StateConnected
	})

	room, err := alice.CreateRoom(CreateRoomRequest{
		Title: "Moderation Room", Description: "Test", Tags: []string{"mod"}, IsPublic: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := alice.GetRoomInviteLink(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := carol.JoinRoomByInvite(inv); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 15*time.Second, "3-peer mesh connected", func() bool {
		return alice.mesh.IsPeerConnected(bob.id.PeerID) &&
			alice.mesh.IsPeerConnected(carol.id.PeerID) &&
			bob.mesh.IsPeerConnected(carol.id.PeerID)
	})

	// Alice promotes Bob to moderator.
	if err := alice.SetRoomModerator(room.RoomID, bob.id.PeerID, true); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "bob sees moderator role", func() bool {
		rooms, _ := bob.GetRooms()
		for _, r := range rooms {
			if r.RoomID == room.RoomID && r.IsModerator {
				return true
			}
		}
		return false
	})

	// Send one message from Alice (owner) and one from Carol (member).
	aliceMsg, err := alice.SendRoomMessage(room.RoomID, "text", "Owner message", "", "")
	if err != nil {
		t.Fatal(err)
	}
	carolMsg, err := carol.SendRoomMessage(room.RoomID, "text", "Member message", "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "all peers received both messages", func() bool {
		ma, _ := alice.db.GetCommunityMessage(room.RoomID, carolMsg.MsgID)
		mb1, _ := bob.db.GetCommunityMessage(room.RoomID, aliceMsg.MsgID)
		mb2, _ := bob.db.GetCommunityMessage(room.RoomID, carolMsg.MsgID)
		return ma != nil && mb1 != nil && mb2 != nil
	})

	// Moderator Bob must NOT be able to delete owner Alice's message.
	if err := bob.DeleteRoomMessage(room.RoomID, aliceMsg.MsgID); err == nil {
		t.Fatal("expected moderator to be rejected when deleting owner message")
	}

	// Moderator Bob deletes Carol's message -> propagates P2P to Alice and Carol.
	if err := bob.DeleteRoomMessage(room.RoomID, carolMsg.MsgID); err != nil {
		t.Fatalf("bob failed to delete member message: %v", err)
	}
	waitUntil(t, 10*time.Second, "carol message deleted on alice and carol", func() bool {
		ma, _ := alice.db.GetCommunityMessage(room.RoomID, carolMsg.MsgID)
		mc, _ := carol.db.GetCommunityMessage(room.RoomID, carolMsg.MsgID)
		return ma == nil && mc == nil
	})

	// Owner Alice deletes her own message -> propagates P2P to Bob.
	if err := alice.DeleteRoomMessage(room.RoomID, aliceMsg.MsgID); err != nil {
		t.Fatalf("alice failed to delete own message: %v", err)
	}
	waitUntil(t, 10*time.Second, "alice message deleted on bob", func() bool {
		mb, _ := bob.db.GetCommunityMessage(room.RoomID, aliceMsg.MsgID)
		return mb == nil
	})

	// Moderator Bob must NOT be able to rotate the room key.
	if err := bob.RotateRoomKey(room.RoomID); err == nil {
		t.Fatal("expected moderator to be rejected when rotating room key")
	}

	// Moderator Bob bans Carol, verifies banned list, then unbans Carol.
	if err := bob.BanRoomPeer(room.RoomID, carol.id.PeerID); err != nil {
		t.Fatalf("bob BanRoomPeer failed: %v", err)
	}
	banned, err := bob.GetBannedPeers(room.RoomID)
	if err != nil || len(banned) != 1 || banned[0].PeerID != carol.id.PeerID {
		t.Fatalf("expected carol in banned list, got %+v (err=%v)", banned, err)
	}
	// The initial ban list is also empty. Wait for the actual key and
	// signed revision before allowing the next moderation operation.
	waitForRevision := func() {
		want, err := bob.db.GetCommunityRoom(room.RoomID)
		if err != nil || want == nil {
			t.Fatal("missing moderator room")
		}
		waitUntil(t, 10*time.Second, "owner receives moderator revision", func() bool {
			got, _ := alice.db.GetCommunityRoom(room.RoomID)
			return got != nil && got.ManifestVersion == want.ManifestVersion && got.KeyEpoch == want.KeyEpoch && bytes.Equal(got.RoomKey, want.RoomKey)
		})
	}
	waitForRevision()
	if err := bob.UnbanRoomPeer(room.RoomID, carol.id.PeerID); err != nil {
		t.Fatalf("bob UnbanRoomPeer failed: %v", err)
	}
	bannedAfter, err := bob.GetBannedPeers(room.RoomID)
	if err != nil || len(bannedAfter) != 0 {
		t.Fatalf("expected empty banned list after unban, got %+v (err=%v)", bannedAfter, err)
	}
	waitForRevision()
	waitUntil(t, 10*time.Second, "alice receives unban manifest sync", func() bool {
		b, _ := alice.GetBannedPeers(room.RoomID)
		return len(b) == 0
	})

	// Owner Alice rotates room key -> Bob receives new KeyEpoch.
	recBefore, _ := alice.db.GetCommunityRoom(room.RoomID)
	if err := alice.RotateRoomKey(room.RoomID); err != nil {
		t.Fatalf("alice RotateRoomKey failed: %v", err)
	}
	expectedEpoch := recBefore.KeyEpoch + 1
	waitUntil(t, 10*time.Second, "bob receives rotated key epoch", func() bool {
		r, _ := bob.db.GetCommunityRoom(room.RoomID)
		return r != nil && r.KeyEpoch == expectedEpoch
	})
}
