# Ducke Signaling Server Specification (Protocol v1.0)

This document is a **language-agnostic, self-contained specification** for building a signaling server compatible with Ducke Community P2P clients in any language (Go, Rust, TypeScript/Node.js, Python, C#, Elixir, etc.).

The reference Go implementation lives in `cmd/ducke-signal` and `pkg/signalproto`.

---

## 1. Role & Privacy Invariants

A Ducke signaling server performs **only**:
1. Ed25519 identity authentication (`challenge` → `auth`).
2. Ephemeral room rendezvous using opaque `rendezvousId = BLAKE3("ducke-rendezvous-v1:" || roomId)` hashes.
3. Transparent forwarding of WebRTC SDP/ICE messages (`offer`, `answer`, `ice`) between online peers.
4. Optional ephemeral public room directory (TTL 60s, signed by room owner).
5. Issuing STUN URLs and optional RFC 8489 ephemeral HMAC-SHA1 TURN credentials.

**Strict invariants (MUST hold in every implementation):**
- **Zero persistence**: No database required; all state lives in memory. Clients automatically reconnect with exponential backoff (1s → 30s).
- **Zero file/media traffic (Budget-VPS invariant)**: Game files, shared folder chunks, images, avatars, and covers **never** pass through WSS or TURN. STUN-only is the default (~100 bytes per binding). If optional TURN is enabled for double Symmetric NAT text chat/DM fallback, each relay allocation is strictly rate-capped (default `32 KB/s` per allocation via `--turn-max-kbps`).
- **Zero plaintext access**: Chat messages, DMs, images, room keys, and shared folder data are end-to-end encrypted between peers.
- **No private room leaks**: For private rooms, clients only transmit `rendezvousId` (a 64-char hex BLAKE3 digest). The server MUST NOT log private `roomId`s, IP addresses coupled with message contents, or SDP payloads.

---

## 2. Transport & HTTP Endpoints

| Endpoint | Method | Purpose |
| :--- | :--- | :--- |
| `/ws` | `GET` (WebSocket / WSS) | Signaling session. UTF-8 JSON text frames only. |
| `/healthz` | `GET` | Anonymized JSON health check. |
| `/metrics` | `GET` (optional) | Prometheus text metrics. |

### WebSocket Parameters
- **Max incoming frame size**: `16384` bytes (`16 KiB`). Close or reply with `PAYLOAD_TOO_LARGE` if exceeded.
- **Max `signal.payload.data` size**: `12288` bytes (`12 KiB`). Prevents tunneling files or media through signaling.
- **Keepalive**: Server sends WebSocket `Ping` every `30s`; read deadline `75s` (reset on `Pong` or any valid incoming message).
- **Handshake timeout**: Client MUST complete `auth` within `15s` of upgrade, otherwise close the socket.
- **Write timeout**: `10s`.

### `GET /healthz` Response (`200 OK`, `application/json`)
```json
{
  "status": "ok",
  "version": "1.0",
  "onlinePeers": 42,
  "activeRooms": 7,
  "publicRooms": 3,
  "turnEnabled": false
}
```

---

## 3. Cryptographic Primitives & Normative Test Vectors

All base64 values use **RFC 4648 standard Base64 with padding (`+`, `/`, `=`)**.
All hex values are **lowercase**.
All hashes use **BLAKE3-256** (32-byte digest output).
All signatures use **Ed25519**.

### 3.1 `PeerID` Derivation
```text
digest = BLAKE3("ducke-peer-v1:" || raw_32byte_ed25519_public_key)
peerId = Base58Bitcoin(digest[0..19])   // first 20 bytes
```

### 3.2 `rendezvousId` Derivation
```text
rendezvousId = LowercaseHex(BLAKE3("ducke-rendezvous-v1:" || UTF8(roomId)))   // 64 chars
```
Validation rule: regex `^[0-9a-f]{64}$`.

### 3.3 Authentication Signing Payload
When a client connects, the server generates `nonce` = 32 cryptographically random bytes encoded in Base64, sends it in `challenge`, and verifies:
```text
message = UTF8("ducke-signal-auth-v1\n" + nonceBase64 + "\n" + Decimal(timestampUnixSeconds))
valid   = Ed25519.Verify(pubKey32, message, signature64) && abs(serverNowUnix - timestampUnixSeconds) <= 60
```

### 3.4 `PublicRoomCard` Signing Payload
```text
message = UTF8(
  "ducke-public-room-v1\n" +
  roomId + "\n" +
  rendezvousId + "\n" +
  title + "\n" +
  description + "\n" +
  Join(",", tags) + "\n" +
  ("true" if requiresPassword else "false") + "\n" +
  Decimal(updatedAtUnixSeconds)
)
valid = Ed25519.Verify(ownerPubKey32, message, signature64)
     && rendezvousId == DeriveRendezvousID(roomId)
     && abs(serverNowUnix - updatedAtUnixSeconds) <= 300
     && DerivePeerID(ownerPubKey32) == authenticatedClientPeerId
```
Field constraints:
- `roomId`: non-empty, max 128 bytes
- `title`: non-empty, max 80 Unicode code points
- `description`: max 400 Unicode code points
- `tags`: max 8 items, each max 24 code points, must not contain `,` or `\n`

### 3.5 Ephemeral TURN Credentials (RFC 8489 / `coturn` / `pion/turn`)
```text
expiryUnix = serverNowUnix + 21600   // 6 hours
username   = Decimal(expiryUnix) + ":" + peerId
credential = Base64Std(HMAC-SHA1(key=UTF8(turnSecret), data=UTF8(username)))
```
Any external `coturn` configured with `--use-auth-secret --static-auth-secret=<turnSecret>` accepts these credentials directly with zero extra integration.

### 3.6 Verified Test Vectors (Cross-Language Conformance)

These exact values are generated and asserted by `pkg/signalproto/protocol_test.go`:

| Field | Value |
| :--- | :--- |
| Ed25519 Seed (hex) | `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f` |
| `pubKey` (base64) | `A6EHv/POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg=` |
| `peerId` | `cBvDY6XbeiqRfSB5nHticpNV7x6` |
| `roomId` | `ducke-test-room-001` |
| `rendezvousId` | `34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d` |
| `nonce` (base64) | `AQIDBAUGBwgJCgsMDQ4PEBESEpeYmZqbnJ2enwAAAwQ=` |
| `timestamp` | `1766390400` |
| `authSig` (base64) | `KYPBjwGQL95S8qcALTbkve37R1D4FO/YXK1GRRSkXtYJ4yAbkYy+cvUNcltcYlahp2E32qLDzWVwOQuqiD9zCQ==` |
| Public Card | `title="Indie Night"`, `description="Co-op builds and testing"`, `tags=["indie","coop"]`, `requiresPassword=false`, `updatedAt=1766390400` |
| `cardSig` (base64) | `EKXw6WD0H/UIXtqiV8d0Lm8t8SUdf/DzTTePOPhGMSk7RD8vGF0Qi4QnJ9qCSXiCd85QopGbwSn/bwb7dBbECA==` |
| TURN Secret | `test-turn-secret` |
| TURN Expiry | `1766412000` (`1766390400 + 21600`) |
| `turnUser` | `1766412000:cBvDY6XbeiqRfSB5nHticpNV7x6` |
| `turnCred` (base64) | `KMT6Zd0l3a1HcHhRO6lbG8rUjy8=` |

---

## 4. Wire Envelope & Error Codes

Every message in both directions is wrapped in:
```json
{
  "type": "message_type",
  "id": "optional-correlation-id",
  "payload": {}
}
```
When responding to a client request that contains `id`, the server MUST echo the same `id` on the response (`auth_ok`, `room_peers`, `public_rooms_list`, `ice_servers`, `pong`, or `error`).

### Standard Error Payload
```json
{
  "type": "error",
  "id": "req-1",
  "payload": {
    "code": "INVALID_SIGNATURE",
    "message": "Ed25519 signature verification failed"
  }
}
```

| Error Code | Meaning |
| :--- | :--- |
| `UNAUTHORIZED` | Auth required, wrong initial message type, or caller is not room owner |
| `INVALID_SIGNATURE` | Ed25519 signature invalid, timestamp skewed, or `rendezvousId` mismatch |
| `RATE_LIMITED` | Per-PeerID message limit exceeded |
| `PAYLOAD_TOO_LARGE` | Frame exceeded `16384` bytes or `signal.payload.data` exceeded `12288` bytes |
| `PEER_OFFLINE` | Signal target is not currently connected |
| `NOT_IN_ROOM` | `mesh`/`swarm` signal attempted when sender or target is not in `rendezvousId` |
| `ROOM_LIMIT_EXCEEDED` | Peer attempted to join more than 20 concurrent rooms |
| `BAD_REQUEST` | Malformed JSON, unknown `type`, or invalid field format |
| `PUBLIC_DIR_DISABLED` | Public directory endpoints called while disabled by server config |

---

## 5. Session Flow

```mermaid
sequenceDiagram
    participant A as Client A
    participant S as Signaling Server
    participant B as Client B

    A->>S: WS Upgrade /ws
    S->>A: challenge {nonce, serverVersion, timestamp}
    A->>S: auth {pubKey, signature, timestamp}
    S->>A: auth_ok {peerId, serverVersion, turnEnabled, publicDir}

    A->>S: get_ice_servers
    S->>A: ice_servers {servers, ttlSec}

    A->>S: join_room {rendezvousId}
    S->>A: room_peers {rendezvousId, totalCount: 1, peers: [], isFullList: true}

    B->>S: join_room {rendezvousId}
    S->>B: room_peers {rendezvousId, totalCount: 2, peers: [A], isFullList: true}
    S->>A: peer_joined {rendezvousId, peerId: B, totalCount: 2}

    A->>S: signal {targetPeerId: B, rendezvousId, purpose: "mesh", kind: "offer", data}
    S->>B: signal {fromPeerId: A, targetPeerId: B, rendezvousId, purpose: "mesh", kind: "offer", data}
    B->>S: signal {targetPeerId: A, rendezvousId, purpose: "mesh", kind: "answer", data}
    S->>A: signal {fromPeerId: B, ...}
    Note over A,B: Direct WebRTC DataChannels (DTLS + App E2EE) established
```

---

## 6. Complete Message Reference

### 6.1 `challenge` (Server → Client)
```json
{
  "type": "challenge",
  "payload": {
    "nonce": "AQIDBAUGBwgJCgsMDQ4PEBESEpeYmZqbnJ2enwAAAwQ=",
    "serverVersion": "1.0",
    "timestamp": 1766390400
  }
}
```

### 6.2 `auth` (Client → Server)
```json
{
  "type": "auth",
  "id": "auth-1",
  "payload": {
    "pubKey": "A6EHv/POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg=",
    "signature": "KYPBjwGQL95S8qcALTbkve37R1D4FO/YXK1GRRSkXtYJ4yAbkYy+cvUNcltcYlahp2E32qLDzWVwOQuqiD9zCQ==",
    "timestamp": 1766390400
  }
}
```
If the same `peerId` already has an active connection, close the old connection and unregister it from all rooms before/while replacing it with the new session.

### 6.3 `auth_ok` (Server → Client)
```json
{
  "type": "auth_ok",
  "id": "auth-1",
  "payload": {
    "peerId": "cBvDY6XbeiqRfSB5nHticpNV7x6",
    "serverVersion": "1.0",
    "turnEnabled": true,
    "publicDir": true
  }
}
```

### 6.4 `join_room` (Client → Server) & `room_peers` (Server → Client)
```json
{
  "type": "join_room",
  "id": "j1",
  "payload": { "rendezvousId": "34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d" }
}
```
Response:
```json
{
  "type": "room_peers",
  "id": "j1",
  "payload": {
    "rendezvousId": "34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d",
    "totalCount": 2,
    "peers": ["cBvDY6XbeiqRfSB5nHticpNV7x6"],
    "isFullList": true
  }
}
```

### 6.5 `leave_room` (Client → Server)
```json
{
  "type": "leave_room",
  "payload": { "rendezvousId": "34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d" }
}
```

### 6.6 `peer_joined` & `peer_left` (Server → Client)
Broadcast to remaining peers **only when `totalCount <= 40`** (avoids O(N²) broadcast storms in large rooms):
```json
{
  "type": "peer_joined",
  "payload": {
    "rendezvousId": "34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d",
    "peerId": "cBvDY6XbeiqRfSB5nHticpNV7x6",
    "totalCount": 2
  }
}
```

### 6.7 `signal` (Bidirectional Relay)
- Client sends:
```json
{
  "type": "signal",
  "id": "sig-1",
  "payload": {
    "targetPeerId": "9X...",
    "rendezvousId": "34812165e101001e8187b84eaec62e486cf98f1546a59b08b7b7812b6dd24e4d",
    "purpose": "mesh",
    "kind": "offer",
    "data": "{\"type\":\"offer\",\"sdp\":\"v=0...\"}"
  }
}
```
- Valid `kind`: `"offer"`, `"answer"`, `"ice"`.
- Valid `purpose`: `"mesh"` (default), `"swarm"`, `"dm"`.
- Routing rules:
  - If `targetPeerId` is offline → reply `PEER_OFFLINE`.
  - If `purpose` is `"mesh"` or `"swarm"` → verify **both** sender and target are currently joined to `rendezvousId`, otherwise reply `NOT_IN_ROOM`.
  - If `purpose` is `"dm"` → forward directly without requiring a shared room.
- Server overwrites `fromPeerId` with the authenticated sender's `peerId` and forwards to target.

### 6.8 Public Room Directory
- `publish_public_room`: Validates card signature & ownership, stores in memory with `expiresAt = now + 60s`. Clients refresh every ~30s as a heartbeat.
- `unpublish_public_room`: `{ "rendezvousId": "..." }` — deletes entry only if caller is `ownerPeerId`.
- `list_public_rooms`: `{ "query": "", "tag": "", "offset": 0, "limit": 50 }` → server replies `public_rooms_list` sorted by `onlineCount DESC, updatedAt DESC` with live `onlineCount = len(rooms[rendezvousId])`.

### 6.9 `get_ice_servers` & `ice_servers`
Request: `{ "type": "get_ice_servers", "id": "ice-1" }`
Response:
```json
{
  "type": "ice_servers",
  "id": "ice-1",
  "payload": {
    "servers": [
      { "urls": ["stun:stun.l.google.com:19302"] },
      {
        "urls": ["turn:203.0.113.10:3478?transport=udp"],
        "username": "1766412000:cBvDY6XbeiqRfSB5nHticpNV7x6",
        "credential": "KMT6Zd0l3a1HcHhRO6lbG8rUjy8="
      }
    ],
    "ttlSec": 21600
  }
}
```

### 6.10 Application-level `ping` / `pong`
Client may send `{ "type": "ping", "id": "p1" }` (e.g., to measure signaling latency in Settings); server replies `{ "type": "pong", "id": "p1", "payload": { "ts": 1766390400123 } }`.

---

## 7. Adaptive Neighbor Selection Algorithm

When a peer sends `join_room` for a room with `N` total members (including self):

1. If `N <= 1`: return `peers = []`, `isFullList = true`.
2. If `N <= 40` (**Full Mesh**): return all `N - 1` other peer IDs sorted lexicographically, `isFullList = true`.
3. If `N > 40` (**Adaptive Gossip Mesh**):
   - Sort all `N` peer IDs lexicographically (standard byte/ASCII order).
   - Find `selfIdx`, the index of the joining peer.
   - Select up to **8 deterministic ring neighbors**: `(selfIdx ± 1, ±2, ±3, ±4) mod N`.
   - From all remaining peers, shuffle uniformly and pick up to **16 random expander neighbors**.
   - Return the union (sorted), `isFullList = false`.

This guarantees both graph connectivity (ring) and logarithmic diameter $O(\log N)$ for gossip broadcasts at 100–500+ concurrent peers.

---

## 8. Recommended In-Memory Data Model & Rate Limits

```text
peers       : Map<peerId, Connection>
rooms       : Map<rendezvousId, Set<peerId>>
publicRooms : Map<rendezvousId, { card, ownerPeerId, expiresAt }>
```

Recommended limits:
- New WebSocket connections per IP: `5 req/s`, burst `20`.
- Authenticated messages per `peerId`: `30 msg/s`, burst `60`.
- Max concurrent rooms per `peerId`: `20`.
- Max concurrent peers per server instance: configurable (default `10000`).
- Public room sweep interval: every `15s` (delete entries where `now > expiresAt`).

---

## 9. Conformance Checklist

To verify a custom signaling server implementation against Ducke clients:
- [ ] All test vectors in Section 3.6 match byte-for-byte.
- [ ] Forged `Ed25519` auth signature returns `error` (`INVALID_SIGNATURE`) and closes socket.
- [ ] Auth timestamp skewed by > 60s is rejected.
- [ ] `join_room` with invalid/uppercase `rendezvousId` returns `BAD_REQUEST`.
- [ ] `room_peers` returns `isFullList: true` for ≤ 40 peers and ≤ 24 sampled neighbors (`isFullList: false`) for > 40 peers.
- [ ] `signal` with `purpose: "mesh"` or `"swarm"` is rejected with `NOT_IN_ROOM` if either peer is missing from the room.
- [ ] `signal` with `purpose: "dm"` succeeds for any two online peers regardless of rooms.
- [ ] Server always overwrites `fromPeerId` using the authenticated session identity.
- [ ] `publish_public_room` rejects cards signed by a different key than the authenticated peer.
- [ ] `get_ice_servers` returns valid STUN URLs (and RFC 8489 HMAC-SHA1 TURN credentials when enabled).
- [ ] `ping` returns `pong` echoing `id`.
- [ ] `GET /healthz` returns `200 OK` with JSON counters and zero PII.
