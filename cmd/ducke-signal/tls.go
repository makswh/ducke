package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

const defaultCertCheckInterval = 30 * time.Second

type certReloader struct {
	certPath      string
	keyPath       string
	checkInterval time.Duration

	mu        sync.RWMutex
	cert      *tls.Certificate
	certMod   time.Time
	keyMod    time.Time
	lastCheck time.Time
}

// NewCertReloader eagerly loads the TLS key pair from disk and reloads it
// automatically whenever either file's modification time changes.
func NewCertReloader(certPath, keyPath string) (*certReloader, error) {
	cs, err := os.Stat(certPath)
	if err != nil {
		return nil, fmt.Errorf("stat tls cert %q: %w", certPath, err)
	}
	ks, err := os.Stat(keyPath)
	if err != nil {
		return nil, fmt.Errorf("stat tls key %q: %w", keyPath, err)
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load tls key pair: %w", err)
	}
	return &certReloader{
		certPath:      certPath,
		keyPath:       keyPath,
		checkInterval: defaultCertCheckInterval,
		cert:          &pair,
		certMod:       cs.ModTime(),
		keyMod:        ks.ModTime(),
		lastCheck:     time.Now(),
	}, nil
}

// GetCertificate satisfies tls.Config.GetCertificate and transparently picks up
// renewed certificates from disk without dropping existing connections.
func (r *certReloader) GetCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.RLock()
	if time.Since(r.lastCheck) < r.checkInterval {
		c := r.cert
		r.mu.RUnlock()
		return c, nil
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if time.Since(r.lastCheck) < r.checkInterval {
		return r.cert, nil
	}
	r.lastCheck = time.Now()

	cs, err := os.Stat(r.certPath)
	if err != nil {
		log.Printf("[ducke-signal] warning: failed to stat tls cert %q: %v", r.certPath, err)
		return r.cert, nil
	}
	ks, err := os.Stat(r.keyPath)
	if err != nil {
		log.Printf("[ducke-signal] warning: failed to stat tls key %q: %v", r.keyPath, err)
		return r.cert, nil
	}

	if cs.ModTime().Equal(r.certMod) && ks.ModTime().Equal(r.keyMod) {
		return r.cert, nil
	}

	pair, err := tls.LoadX509KeyPair(r.certPath, r.keyPath)
	if err != nil {
		log.Printf("[ducke-signal] warning: failed to reload TLS certificate from disk: %v", err)
		return r.cert, nil
	}

	r.cert = &pair
	r.certMod = cs.ModTime()
	r.keyMod = ks.ModTime()
	log.Printf("[ducke-signal] reloaded TLS certificate from disk")
	return r.cert, nil
}
