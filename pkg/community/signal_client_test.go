package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/signalproto"
	"github.com/gorilla/websocket"
)

func TestSignalClient_ConcurrentSendOnDisconnect_NoPanic(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		nonce, _ := signalproto.GenerateNonce()
		chFrame, _ := signalproto.EncodeEnvelope(signalproto.TypeChallenge, "", signalproto.ChallengePayload{
			Nonce:         nonce,
			ServerVersion: signalproto.ProtocolVersion,
			Timestamp:     time.Now().Unix(),
		})
		_ = conn.WriteMessage(websocket.TextMessage, chFrame)

		_, authBytes, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env signalproto.Envelope
		if json.Unmarshal(authBytes, &env) != nil {
			return
		}
		okFrame, _ := signalproto.EncodeEnvelope(signalproto.TypeAuthOK, env.ID, signalproto.AuthOKPayload{
			PeerID:        "test-peer",
			ServerVersion: signalproto.ProtocolVersion,
		})
		_ = conn.WriteMessage(websocket.TextMessage, okFrame)

		// Briefly stay open then forcibly close to trigger disconnect races.
		time.Sleep(15 * time.Millisecond)
	}))
	defer srv.Close()

	id, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	sc := NewSignalClient(id, wsURL, signalCallbacks{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sc.Start(ctx)
	defer sc.Stop()

	var wg sync.WaitGroup
	stopSend := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopSend:
					return
				default:
					_ = sc.send(signalproto.TypePing, "", map[string]int64{"ts": time.Now().UnixMilli()})
				}
			}
		}()
	}

	time.Sleep(150 * time.Millisecond)
	close(stopSend)
	wg.Wait()
}
