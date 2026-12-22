package community

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
)

func TestCommunityLiveServer_FullSuite(t *testing.T) {
	wsURL := os.Getenv("DUCKE_LIVE_SIGNAL_URL")
	if wsURL == "" {
		t.Skip("set DUCKE_LIVE_SIGNAL_URL=ws://127.0.0.1:8080/ws to run live signaling tests")
	}

	rootT := t
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	alice := makeTestService(t, "LiveAlice", wsURL)
	bob := makeTestService(t, "LiveBob", wsURL)
	carolDir := t.TempDir()
	carol := makeTestServiceAtDir(t, carolDir, "LiveCarol", wsURL)

	bobDM := downloader.NewDownloadManager(bob.db, bob.cfg, func(downloader.DownloadProgressEvent) {})
	defer bobDM.Shutdown()
	bobDM.SetP2PEngine(bob.TransferEngine())

	var createdRoomIDs []string
	var activeCarol *CommunityService

	t.Cleanup(func() {
		for _, rid := range createdRoomIDs {
			_ = alice.LeaveRoom(rid)
			_ = bob.LeaveRoom(rid)
			if activeCarol != nil {
				_ = activeCarol.LeaveRoom(rid)
			}
		}
		time.Sleep(150 * time.Millisecond)
		if activeCarol != nil {
			activeCarol.Stop()
		}
		bob.Stop()
		alice.Stop()
	})

	// 1. Live server auth & ping test.
	t.Run("01_HealthAndSignalAuth", func(t *testing.T) {
		res := TestSignalingServer(ctx, alice.Identity(), wsURL)
		if !res.OK {
			t.Fatalf("TestSignalingServer failed: %+v", res)
		}
		if res.Version != signalproto.ProtocolVersion {
			t.Fatalf("expected protocol version %s, got %s", signalproto.ProtocolVersion, res.Version)
		}
		t.Logf("live signal OK: url=%s version=%s latency=%dms turn=%v publicDir=%v",
			res.URL, res.Version, res.LatencyMs, res.TurnEnabled, res.PublicDir)
	})

	alice.Start(ctx)
	bob.Start(ctx)
	waitUntil(t, 10*time.Second, "alice & bob connected to live signal server", func() bool {
		sa, _, _, _ := alice.signal.State()
		sb, _, _, _ := bob.signal.State()
		return sa == StateConnected && sb == StateConnected
	})

	var privRoom *RoomSummaryDTO
	var privInvite string

	// 2. Private room, invite join, direct WebRTC connection, chat + reply + 200 KiB E2EE image.
	t.Run("02_PrivateRoomMeshChatAndImage", func(t *testing.T) {
		var err error
		privRoom, err = alice.CreateRoom(CreateRoomRequest{
			Title:       "Live Test Private",
			Description: "Temporary E2E room",
			Tags:        []string{"livetest"},
		})
		if err != nil {
			t.Fatal(err)
		}
		createdRoomIDs = append(createdRoomIDs, privRoom.RoomID)

		privInvite, err = alice.GetRoomInviteLink(privRoom.RoomID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bob.JoinRoomByInvite(privInvite); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 15*time.Second, "alice & bob direct WebRTC mesh via live server", func() bool {
			return alice.mesh.IsPeerConnected(bob.id.PeerID) && bob.mesh.IsPeerConnected(alice.id.PeerID)
		})

		connType := alice.mesh.PeerConnType(bob.id.PeerID)
		if connType == "relay-turn" || connType == "offline" {
			t.Fatalf("expected direct P2P connection, got %s", connType)
		}
		t.Logf("WebRTC peer connection type: %s", connType)

		msg1, err := alice.SendRoomMessage(privRoom.RoomID, "text", "Привет через реальный сервер!", "", "")
		if err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "bob receives text message", func() bool {
			msgs, _ := bob.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
			return len(msgs) == 1 && msgs[0].Body == "Привет через реальный сервер!"
		})

		if _, err := bob.SendRoomMessage(privRoom.RoomID, "text", "Ответ на сообщение", msg1.MsgID, ""); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "alice receives reply message", func() bool {
			msgs, _ := alice.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
			return len(msgs) == 2 && msgs[1].ReplyToMsgID == msg1.MsgID
		})

		imgBytes := make([]byte, 200*1024)
		_, _ = rand.Read(imgBytes)
		imgPath := filepath.Join(t.TempDir(), "live_img.bin")
		_ = os.WriteFile(imgPath, imgBytes, 0644)

		imgMsg, err := alice.SendRoomImage(privRoom.RoomID, imgPath, "Картинка 200КБ")
		if err != nil {
			t.Fatal(err)
		}
		var att struct {
			Hash string `json:"hash"`
		}
		_ = json.Unmarshal([]byte(imgMsg.AttachmentJSON), &att)

		waitUntil(t, 10*time.Second, "bob receives image message", func() bool {
			msgs, _ := bob.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
			return len(msgs) == 3 && msgs[2].Kind == "image"
		})
		fetched, err := bob.FetchMedia(att.Hash, 10*time.Second)
		if err != nil {
			t.Fatalf("bob FetchMedia failed: %v", err)
		}
		if !bytes.Equal(fetched, imgBytes) {
			t.Fatal("fetched image bytes mismatch")
		}
		t.Logf("200 KiB E2EE image transferred and verified via WebRTC media channel")
	})

	// 3. Catch-up sync for late-joining Carol + live DM + offline DM outbox delivery on reconnect.
	t.Run("03_CatchupSyncAndOfflineDMOutbox", func(t *testing.T) {
		activeCarol = carol
		carol.Start(ctx)
		waitUntil(t, 10*time.Second, "carol connected to live signal server", func() bool {
			sc, _, _, _ := carol.signal.State()
			return sc == StateConnected
		})
		if _, err := carol.JoinRoomByInvite(privInvite); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 15*time.Second, "carol catches up 3 prior room messages", func() bool {
			msgs, _ := carol.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
			return len(msgs) == 3
		})

		// Live DM + delivered ACK.
		liveDM, err := alice.SendDirectMessage(carol.id.PeerID, "text", "Живое ЛС", "", "")
		if err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "carol receives live DM and alice gets delivered ACK", func() bool {
			dmsC, _ := carol.db.GetCommunityDMs(alice.id.PeerID, 0, 10)
			dmsA, _ := alice.db.GetCommunityDMs(carol.id.PeerID, 0, 10)
			return len(dmsC) == 1 && dmsC[0].Body == "Живое ЛС" &&
				len(dmsA) == 1 && dmsA[0].MsgID == liveDM.MsgID && dmsA[0].DeliveryStatus == "delivered"
		})

		// Offline DM outbox: stop Carol (and close its DB cleanly like an app restart), send DM, start Carol2.
		carolPeerID := carol.id.PeerID
		carol.Stop()
		_ = carol.db.Close()
		activeCarol = nil
		waitUntil(t, 5*time.Second, "alice detects carol offline", func() bool {
			return !alice.mesh.IsPeerConnected(carolPeerID)
		})

		offDM, err := alice.SendDirectMessage(carolPeerID, "text", "Оффлайн ЛС после реконнекта", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if offDM.DeliveryStatus != "pending" {
			t.Fatalf("expected offline DM pending, got %s", offDM.DeliveryStatus)
		}

		carol2 := makeTestServiceAtDir(rootT, carolDir, "LiveCarol", wsURL)
		activeCarol = carol2
		carol2.Start(ctx)
		waitUntil(t, 15*time.Second, "carol2 receives offline DM automatically", func() bool {
			dmsC, _ := carol2.db.GetCommunityDMs(alice.id.PeerID, 0, 10)
			dmsA, _ := alice.db.GetCommunityDMs(carolPeerID, 0, 10)
			foundC := false
			for _, d := range dmsC {
				if d.MsgID == offDM.MsgID && d.Body == "Оффлайн ЛС после реконнекта" {
					foundC = true
				}
			}
			foundAck := false
			for _, d := range dmsA {
				if d.MsgID == offDM.MsgID && d.DeliveryStatus == "delivered" {
					foundAck = true
				}
			}
			return foundC && foundAck
		})
		t.Logf("catch-up sync + live DM + offline DM outbox delivery verified")
	})

	// 4. Public room directory publish, search on real server, 1-click join, and chat.
	t.Run("04_PublicRoomDirectoryAnd1ClickJoin", func(t *testing.T) {
		uniqueTag := "lvtst99"
		pubRoom, err := alice.CreateRoom(CreateRoomRequest{
			Title:       "Live Public Smoke",
			Description: "Автотест публичного каталога",
			Tags:        []string{uniqueTag},
			IsPublic:    true,
		})
		if err != nil {
			t.Fatal(err)
		}
		createdRoomIDs = append(createdRoomIDs, pubRoom.RoomID)

		var foundCard *signalproto.PublicRoomCard
		deadline04 := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline04) {
			cards, err := bob.ListPublicRooms(ctx, "Public Smoke", uniqueTag)
			if err == nil {
				for i := range cards {
					if cards[i].RoomID == pubRoom.RoomID {
						c := cards[i]
						foundCard = &c
						break
					}
				}
			}
			if foundCard != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if foundCard == nil {
			t.Fatalf("public room %s not visible via live server directory", pubRoom.RoomID)
		}
		if _, err := bob.JoinPublicRoom(*foundCard, ""); err != nil {
			t.Fatalf("bob JoinPublicRoom failed: %v", err)
		}
		waitUntil(t, 5*time.Second, "alice sees bob joined public room", func() bool {
			for _, pid := range alice.mesh.ConnectedRoomPeers(pubRoom.RendezvousID) {
				if pid == bob.id.PeerID {
					return true
				}
			}
			return false
		})
		if _, err := alice.SendRoomMessage(pubRoom.RoomID, "text", "Привет из публичной комнаты", "", ""); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "bob receives public room message", func() bool {
			msgs, _ := bob.db.GetCommunityMessages(pubRoom.RoomID, 0, 10)
			return len(msgs) == 1 && msgs[0].Body == "Привет из публичной комнаты"
		})
		t.Logf("public room directory search & 1-click join verified")
	})

	// 5. Folder sharing (Cyrillic + 0-byte + custom cover), search, real DownloadManager, and seeder handoff.
	t.Run("05_ShareSearchDownloadManagerAndSeederHandoff", func(t *testing.T) {
		srcDir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(srcDir, "Моды"), 0755)
		_ = os.WriteFile(filepath.Join(srcDir, "empty.flag"), []byte{}, 0644)
		_ = os.WriteFile(filepath.Join(srcDir, "Моды", "Описание.txt"), []byte("Проверка живого сервера"), 0644)
		bin := make([]byte, 1600*1024)
		_, _ = rand.Read(bin)
		_ = os.WriteFile(filepath.Join(srcDir, "game_data.bin"), bin, 0644)

		covBytes := bytes.Repeat([]byte("LIVECOV"), 300)
		covPath := filepath.Join(t.TempDir(), "cover.png")
		_ = os.WriteFile(covPath, covBytes, 0644)

		sh, err := alice.IndexAndPublishFolder(ctx, CreateShareRequest{
			RoomID:          privRoom.RoomID,
			LocalPath:       srcDir,
			Title:           "Живая Тест Игра",
			Description:     "Репак с русскими субтитрами",
			Version:         "v3.2",
			Tags:            []string{"portable", "coop"},
			CustomCoverPath: covPath,
			PostInChat:      true,
		})
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			sb, _ := bob.db.GetCommunityShare(sh.ShareID)
			sc, _ := activeCarol.db.GetCommunityShare(sh.ShareID)
			if sb != nil && sc != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		sbCheck, _ := bob.db.GetCommunityShare(sh.ShareID)
		scCheck, _ := activeCarol.db.GetCommunityShare(sh.ShareID)
		if sbCheck == nil || scCheck == nil {
			sendErr := alice.mesh.SendCtrl(activeCarol.id.PeerID, CtrlMessage{Type: "share_list_req", RoomID: privRoom.RoomID})
			cRoom, cErr := activeCarol.db.GetCommunityRoom(privRoom.RoomID)
			cRooms, _ := activeCarol.db.GetCommunityRooms()
			cHasA := activeCarol.mesh.IsPeerConnected(alice.id.PeerID)
			t.Fatalf("share announce missing: bobHas=%v carolHas=%v aConnB=%v aConnC=%v cConnA=%v bConnC=%v carolHasRoom=%v cErr=%v cRoomsLen=%d privRoom=%s sendErr=%v aRoomPeers=%v",
				sbCheck != nil, scCheck != nil,
				alice.mesh.IsPeerConnected(bob.id.PeerID),
				alice.mesh.IsPeerConnected(activeCarol.id.PeerID),
				cHasA,
				bob.mesh.IsPeerConnected(activeCarol.id.PeerID),
				cRoom != nil,
				cErr,
				len(cRooms),
				privRoom.RoomID,
				sendErr,
				alice.mesh.ConnectedRoomPeers(privRoom.RendezvousID))
		}

		found, err := bob.SearchRoomShares(privRoom.RoomID, "субтитрами", "COOP")
		if err != nil || len(found) != 1 || found[0].ShareID != sh.ShareID {
			t.Fatalf("bob SearchRoomShares mismatch: len=%d err=%v", len(found), err)
		}

		gotCov, err := bob.FetchMedia(sh.CustomCoverHash, 8*time.Second)
		if err != nil || !bytes.Equal(gotCov, covBytes) {
			t.Fatalf("bob FetchMedia cover failed: err=%v", err)
		}

		taskID, err := bobDM.StartP2PDownload(downloader.P2PDownloadRequest{
			RoomID:       privRoom.RoomID,
			ShareID:      sh.ShareID,
			ManifestHash: sh.ManifestHash,
			Title:        sh.Title,
			TotalBytes:   sh.TotalBytes,
			FileCount:    sh.FileCount,
			DestDir:      t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 20*time.Second, "bob real DownloadManager completes P2P download", func() bool {
			r, _ := bob.db.GetDownloadRecord(taskID)
			return r != nil && r.Status == string(downloader.StatusCompleted)
		})
		bobRec, _ := bob.db.GetDownloadRecord(taskID)
		aliceShare, _ := alice.db.GetCommunityShare(sh.ShareID)
		var fullManifest SharedFolderManifest
		_ = json.Unmarshal([]byte(aliceShare.ManifestJSON), &fullManifest)
		if err := VerifyFolderMatchesManifest(bobRec.LocalPath, &fullManifest); err != nil {
			t.Fatalf("bob downloaded folder verification failed: %v", err)
		}

		// Author Alice stops seeding -> Carol downloads solely from Bob.
		alice.TransferEngine().UnregisterLocalSeeder(sh.ManifestHash)
		_ = alice.db.SetShareSeeding(sh.ShareID, false, "")

		carolDest := t.TempDir()
		waitUntil(t, 10*time.Second, "carol connected directly to bob", func() bool {
			return activeCarol.mesh.IsPeerConnected(bob.id.PeerID)
		})
		if err := activeCarol.TransferEngine().DownloadShare(ctx, privRoom.RoomID, sh.ShareID, sh.ManifestHash, carolDest, nil, nil); err != nil {
			t.Fatalf("carol seeder-handoff download from bob failed: %v", err)
		}
		if err := VerifyFolderMatchesManifest(carolDest, &fullManifest); err != nil {
			t.Fatalf("carol folder verification failed: %v", err)
		}
		t.Logf("share search + custom cover + DownloadManager E2E + seeder handoff verified")
	})

	// 6. Moderator promotion + ban with KeyEpoch rotation.
	t.Run("06_ModerationAndBanKeyRotation", func(t *testing.T) {
		if err := alice.SetRoomModerator(privRoom.RoomID, bob.id.PeerID, true); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "bob sees moderator role", func() bool {
			rooms, _ := bob.GetRooms()
			for _, r := range rooms {
				if r.RoomID == privRoom.RoomID && r.IsModerator {
					return true
				}
			}
			return false
		})
		if err := bob.BanRoomPeer(privRoom.RoomID, activeCarol.id.PeerID); err != nil {
			t.Fatalf("bob ban carol failed: %v", err)
		}
		waitUntil(t, 10*time.Second, "alice rotates to key epoch 2", func() bool {
			r, _ := alice.db.GetCommunityRoom(privRoom.RoomID)
			return r != nil && r.KeyEpoch == 2
		})
		if _, err := bob.SendRoomMessage(privRoom.RoomID, "text", "Секрет эпохи 2", "", ""); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 10*time.Second, "alice receives epoch 2 message", func() bool {
			msgs, _ := alice.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
			for _, m := range msgs {
				if m.Body == "Секрет эпохи 2" {
					return true
				}
			}
			return false
		})
		carolMsgs, _ := activeCarol.db.GetCommunityMessages(privRoom.RoomID, 0, 20)
		for _, m := range carolMsgs {
			if m.Body == "Секрет эпохи 2" {
				t.Fatal("banned carol must not decrypt epoch 2 message")
			}
		}
		t.Logf("moderator ban & keyEpoch rotation verified")
	})
}
