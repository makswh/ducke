package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func generateSelfSignedCertPEM(t *testing.T, serial int64) ([]byte, []byte) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}

func TestCertReloader(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "privkey.pem")

	cert1, key1 := generateSelfSignedCertPEM(t, 1)
	if err := os.WriteFile(certPath, cert1, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, key1, 0600); err != nil {
		t.Fatal(err)
	}

	reloader, err := NewCertReloader(certPath, keyPath)
	if err != nil {
		t.Fatalf("NewCertReloader: %v", err)
	}

	assertSerial := func(want int64) {
		t.Helper()
		c, err := reloader.GetCertificate(nil)
		if err != nil {
			t.Fatalf("GetCertificate error: %v", err)
		}
		leaf, err := x509.ParseCertificate(c.Certificate[0])
		if err != nil {
			t.Fatalf("parse leaf: %v", err)
		}
		if leaf.SerialNumber.Cmp(big.NewInt(want)) != 0 {
			t.Fatalf("got serial %s, want %d", leaf.SerialNumber.String(), want)
		}
	}

	// Initial load returns serial 1.
	assertSerial(1)

	// Overwrite with serial 2 and bump mtime by +2s.
	cert2, key2 := generateSelfSignedCertPEM(t, 2)
	if err := os.WriteFile(certPath, cert2, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, key2, 0600); err != nil {
		t.Fatal(err)
	}
	t2 := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(certPath, t2, t2); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(keyPath, t2, t2); err != nil {
		t.Fatal(err)
	}
	reloader.checkInterval = 0
	assertSerial(2)

	// Overwrite cert with invalid PEM and bump mtime by +4s: keep serving serial 2.
	if err := os.WriteFile(certPath, []byte("not a valid pem"), 0600); err != nil {
		t.Fatal(err)
	}
	t4 := time.Now().Add(4 * time.Second)
	if err := os.Chtimes(certPath, t4, t4); err != nil {
		t.Fatal(err)
	}
	assertSerial(2)
}
