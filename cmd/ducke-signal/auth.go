package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
	"gamevault/pkg/signalproto"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 75 * time.Second
	pingPeriod     = 30 * time.Second
	authTimeout    = 15 * time.Second
)

// performHandshake executes the Ed25519 challenge-response handshake over a newly upgraded WS connection.
func performHandshake(conn *websocket.Conn, turnEnabled, publicDir bool) (peerID string, err error) {
	nonce, err := signalproto.GenerateNonce()
	if err != nil {
		return "", err
	}

	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	chFrame, err := signalproto.EncodeEnvelope(signalproto.TypeChallenge, "", signalproto.ChallengePayload{
		Nonce:         nonce,
		ServerVersion: signalproto.ProtocolVersion,
		Timestamp:     time.Now().Unix(),
	})
	if err != nil {
		return "", err
	}
	if err := conn.WriteMessage(websocket.TextMessage, chFrame); err != nil {
		return "", err
	}

	_ = conn.SetReadDeadline(time.Now().Add(authTimeout))
	conn.SetReadLimit(signalproto.MaxFrameBytes)

	_, data, err := conn.ReadMessage()
	if err != nil {
		return "", fmt.Errorf("read auth frame: %w", err)
	}

	var env signalproto.Envelope
	if err := json.Unmarshal(data, &env); err != nil || env.Type != signalproto.TypeAuth {
		sendErrorDirect(conn, "", signalproto.ErrUnauthorized, "expected auth message")
		return "", fmt.Errorf("expected auth message")
	}

	var authPayload signalproto.AuthPayload
	if err := json.Unmarshal(env.Payload, &authPayload); err != nil {
		sendErrorDirect(conn, env.ID, signalproto.ErrBadRequest, "invalid auth payload")
		return "", fmt.Errorf("invalid auth payload: %w", err)
	}

	derivedPeerID, err := signalproto.VerifyAuthSignature(nonce, authPayload, time.Now())
	if err != nil {
		sendErrorDirect(conn, env.ID, signalproto.ErrInvalidSignature, err.Error())
		return "", fmt.Errorf("auth verification failed: %w", err)
	}

	okFrame, err := signalproto.EncodeEnvelope(signalproto.TypeAuthOK, env.ID, signalproto.AuthOKPayload{
		PeerID:        derivedPeerID,
		ServerVersion: signalproto.ProtocolVersion,
		TurnEnabled:   turnEnabled,
		PublicDir:     publicDir,
	})
	if err != nil {
		return "", err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	if err := conn.WriteMessage(websocket.TextMessage, okFrame); err != nil {
		return "", err
	}

	return derivedPeerID, nil
}

func sendErrorDirect(conn *websocket.Conn, id, code, msg string) {
	frame, err := signalproto.EncodeEnvelope(signalproto.TypeError, id, signalproto.ErrorPayload{
		Code:    code,
		Message: msg,
	})
	if err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	_ = conn.WriteMessage(websocket.TextMessage, frame)
}
