package main

import (
	"fmt"
	"net"
	"time"

	"github.com/pion/turn/v4"
	"golang.org/x/time/rate"
	"gamevault/pkg/signalproto"
)

// TURNConfig configures the embedded STUN/TURN server.
type TURNConfig struct {
	Enabled      bool
	EnableSTUN   bool
	PublicIP     string
	Port         int
	Secret       string
	Realm        string
	MinPort      uint16
	MaxPort      uint16
	MaxKBps      int // per-allocation relay cap (default 32 KB/s, text-only fallback)
	ExternalSTUN []string
}

type rateLimitedPacketConn struct {
	net.PacketConn
	limiter *rate.Limiter
}

func (c *rateLimitedPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	if c.limiter != nil && !c.limiter.AllowN(time.Now(), len(p)) {
		// Drop excess relay packets to strictly protect limited VPS bandwidth.
		return len(p), nil
	}
	return c.PacketConn.WriteTo(p, addr)
}

type rateLimitedRelayGenerator struct {
	inner   turn.RelayAddressGenerator
	maxKBps int
}

func (g *rateLimitedRelayGenerator) Validate() error {
	return g.inner.Validate()
}

func (g *rateLimitedRelayGenerator) AllocatePacketConn(network string, requestedPort int) (net.PacketConn, net.Addr, error) {
	conn, addr, err := g.inner.AllocatePacketConn(network, requestedPort)
	if err != nil {
		return nil, nil, err
	}
	if g.maxKBps > 0 {
		bps := g.maxKBps * 1024
		conn = &rateLimitedPacketConn{
			PacketConn: conn,
			limiter:    rate.NewLimiter(rate.Limit(bps), bps*2),
		}
	}
	return conn, addr, nil
}

func (g *rateLimitedRelayGenerator) AllocateConn(network string, requestedPort int) (net.Conn, net.Addr, error) {
	return g.inner.AllocateConn(network, requestedPort)
}

// EmbeddedTURN wraps pion/turn/v4 for STUN-only or STUN+TURN operation.
type EmbeddedTURN struct {
	server *turn.Server
	cfg    TURNConfig
}

// StartEmbeddedTURN starts an in-process STUN/TURN server when enabled.
func StartEmbeddedTURN(cfg TURNConfig) (*EmbeddedTURN, error) {
	if !cfg.Enabled && !cfg.EnableSTUN {
		return nil, nil
	}
	if cfg.Port <= 0 {
		cfg.Port = 3478
	}
	if cfg.Realm == "" {
		cfg.Realm = "ducke.local"
	}
	if cfg.MinPort == 0 {
		cfg.MinPort = 49152
	}
	if cfg.MaxPort == 0 || cfg.MaxPort < cfg.MinPort {
		cfg.MaxPort = 50152
	}

	udpListener, err := net.ListenPacket("udp4", fmt.Sprintf("0.0.0.0:%d", cfg.Port))
	if err != nil {
		return nil, fmt.Errorf("listen udp4 :%d: %w", cfg.Port, err)
	}

	var packetConfigs []turn.PacketConnConfig
	if cfg.Enabled {
		if cfg.PublicIP == "" {
			_ = udpListener.Close()
			return nil, fmt.Errorf("public-ip is required when TURN is enabled")
		}
		if cfg.Secret == "" {
			_ = udpListener.Close()
			return nil, fmt.Errorf("turn-secret is required when TURN is enabled")
		}
		pubIP := net.ParseIP(cfg.PublicIP)
		if pubIP == nil {
			_ = udpListener.Close()
			return nil, fmt.Errorf("invalid public-ip: %s", cfg.PublicIP)
		}
		maxKBps := cfg.MaxKBps
		if maxKBps <= 0 {
			maxKBps = 32
		}
		relayGen := &rateLimitedRelayGenerator{
			inner: &turn.RelayAddressGeneratorPortRange{
				RelayAddress: pubIP,
				Address:      "0.0.0.0",
				MinPort:      cfg.MinPort,
				MaxPort:      cfg.MaxPort,
			},
			maxKBps: maxKBps,
		}
		packetConfigs = append(packetConfigs, turn.PacketConnConfig{
			PacketConn:            udpListener,
			RelayAddressGenerator: relayGen,
		})
	} else {
		// STUN-only mode: still bind listener with a loopback-disabled relay generator
		// that rejects allocations because auth handler always returns false when !cfg.Enabled.
		relayGen := &turn.RelayAddressGeneratorStatic{
			RelayAddress: net.ParseIP("127.0.0.1"),
			Address:      "127.0.0.1",
		}
		packetConfigs = append(packetConfigs, turn.PacketConnConfig{
			PacketConn:            udpListener,
			RelayAddressGenerator: relayGen,
		})
	}

	authHandler := func(username, realm string, srcAddr net.Addr) ([]byte, bool) {
		if !cfg.Enabled || cfg.Secret == "" {
			return nil, false
		}
		// Extract expiry check and derive HMAC-SHA1 password dynamically using RFC 8489 rest semantics.
		// pion/turn expects the raw MD5(username:realm:password) key.
		cred := computeExpectedTURNCredential(cfg.Secret, username, time.Now())
		if cred == "" {
			return nil, false
		}
		return turn.GenerateAuthKey(username, realm, cred), true
	}

	srv, err := turn.NewServer(turn.ServerConfig{
		Realm:             cfg.Realm,
		AuthHandler:       authHandler,
		PacketConnConfigs: packetConfigs,
	})
	if err != nil {
		_ = udpListener.Close()
		return nil, fmt.Errorf("start pion/turn server: %w", err)
	}

	return &EmbeddedTURN{
		server: srv,
		cfg:    cfg,
	}, nil
}

func computeExpectedTURNCredential(secret, username string, now time.Time) string {
	// Parse expiry prefix "<unix_expiry>:<peerId>"
	colon := -1
	for i := 0; i < len(username); i++ {
		if username[i] == ':' {
			colon = i
			break
		}
	}
	if colon <= 0 {
		return ""
	}
	var exp int64
	if _, err := fmt.Sscanf(username[:colon], "%d", &exp); err != nil {
		return ""
	}
	if now.Unix() > exp {
		return ""
	}
	_, cred := signalproto.GenerateTURNCredentials(secret, username[colon+1:], exp)
	return cred
}

// Close shuts down the embedded STUN/TURN server.
func (t *EmbeddedTURN) Close() error {
	if t == nil || t.server == nil {
		return nil
	}
	return t.server.Close()
}
