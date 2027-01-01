package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func envString(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "yes"
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return def
}

func main() {
	listenAddr := flag.String("listen", envString("SIGNAL_LISTEN", ":8080"), "HTTP/WebSocket listen address")
	tlsCert := flag.String("tls-cert", envString("SIGNAL_TLS_CERT", ""), "Path to TLS certificate PEM file (enables native HTTPS/WSS)")
	tlsKey := flag.String("tls-key", envString("SIGNAL_TLS_KEY", ""), "Path to TLS private key PEM file (enables native HTTPS/WSS)")
	publicIP := flag.String("public-ip", envString("SIGNAL_PUBLIC_IP", ""), "Public IPv4 address for STUN/TURN")
	enableSTUN := flag.Bool("enable-stun", envBool("SIGNAL_ENABLE_STUN", true), "Enable embedded STUN server")
	enableTURN := flag.Bool("enable-turn", envBool("SIGNAL_ENABLE_TURN", false), "Enable embedded TURN relay server")
	turnPort := flag.Int("turn-port", envInt("SIGNAL_TURN_PORT", 3478), "UDP port for embedded STUN/TURN")
	turnSecret := flag.String("turn-secret", envString("SIGNAL_TURN_SECRET", ""), "Shared HMAC secret for ephemeral TURN credentials")
	turnRealm := flag.String("turn-realm", envString("SIGNAL_TURN_REALM", "ducke.local"), "TURN realm")
	turnMinPort := flag.Int("turn-min-port", envInt("SIGNAL_TURN_MIN_PORT", 49152), "TURN relay UDP min port")
	turnMaxPort := flag.Int("turn-max-port", envInt("SIGNAL_TURN_MAX_PORT", 50152), "TURN relay UDP max port")
	turnMaxKBps := flag.Int("turn-max-kbps", envInt("SIGNAL_TURN_MAX_KBPS", 32), "Per-allocation TURN relay limit in KB/s (protects budget VPS bandwidth)")
	maxPeers := flag.Int("max-peers", envInt("SIGNAL_MAX_PEERS", 10000), "Maximum concurrent online peers")
	allowPublicDir := flag.Bool("allow-public-dir", envBool("SIGNAL_ALLOW_PUBLIC_DIR", true), "Enable ephemeral public room directory")
	trustProxy := flag.Bool("trust-proxy", envBool("SIGNAL_TRUST_PROXY", false), "Trust X-Forwarded-For from loopback/private reverse proxy")
	stunURLsRaw := flag.String("stun-urls", envString("SIGNAL_STUN_URLS", "stun:stun.l.google.com:19302,stun:stun1.l.google.com:19302"), "Comma-separated STUN URLs advertised to clients")
	flag.Parse()

	if (*tlsCert != "") != (*tlsKey != "") {
		log.Fatalf("[ducke-signal] both --tls-cert and --tls-key must be set together")
	}

	var tlsCfg *tls.Config
	if *tlsCert != "" && *tlsKey != "" {
		reloader, err := NewCertReloader(*tlsCert, *tlsKey)
		if err != nil {
			log.Fatalf("[ducke-signal] failed to initialize TLS reloader: %v", err)
		}
		tlsCfg = &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: reloader.GetCertificate,
		}
	}

	var stunURLs []string
	for _, s := range strings.Split(*stunURLsRaw, ",") {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			stunURLs = append(stunURLs, trimmed)
		}
	}

	turnSrv, err := StartEmbeddedTURN(TURNConfig{
		Enabled:      *enableTURN,
		EnableSTUN:   *enableSTUN && (*enableTURN || *publicIP != ""),
		PublicIP:     *publicIP,
		Port:         *turnPort,
		Secret:       *turnSecret,
		Realm:        *turnRealm,
		MinPort:      uint16(*turnMinPort),
		MaxPort:      uint16(*turnMaxPort),
		MaxKBps:      *turnMaxKBps,
		ExternalSTUN: stunURLs,
	})
	if err != nil {
		log.Fatalf("[ducke-signal] failed to start STUN/TURN: %v", err)
	}
	if turnSrv != nil {
		log.Printf("[ducke-signal] embedded STUN/TURN listening on udp/%d (turn=%v, publicIP=%s)", *turnPort, *enableTURN, *publicIP)
	}

	hub := NewHub(HubConfig{
		MaxPeers:       *maxPeers,
		AllowPublicDir: *allowPublicDir,
		TrustProxy:     *trustProxy,
		TurnEnabled:    *enableTURN,
		TurnSecret:     *turnSecret,
		TurnPublicIP:   *publicIP,
		TurnPort:       *turnPort,
		STUNURLs:       stunURLs,
	})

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
			"ducke_signal_online_peers %d\nducke_signal_active_rooms %d\nducke_signal_public_rooms %d\nducke_signal_signals_relayed_total %d\nducke_signal_auth_failures_total %d\n",
			st.OnlinePeers, st.ActiveRooms, st.PublicRooms, hub.signalsRelayed.Load(), hub.authFailures.Load(),
		)
	})

	httpSrv := &http.Server{
		Addr:              *listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         tlsCfg,
	}

	go func() {
		if httpSrv.TLSConfig != nil {
			log.Printf("[ducke-signal] listening on %s with TLS (publicDir=%v, maxPeers=%d)", *listenAddr, *allowPublicDir, *maxPeers)
			if err := httpSrv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
				log.Fatalf("[ducke-signal] HTTP/TLS server error: %v", err)
			}
			return
		}
		log.Printf("[ducke-signal] listening on %s (publicDir=%v, maxPeers=%d)", *listenAddr, *allowPublicDir, *maxPeers)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[ducke-signal] HTTP server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Printf("[ducke-signal] shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	hub.Close()
	if turnSrv != nil {
		_ = turnSrv.Close()
	}
}
