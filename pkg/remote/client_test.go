package remote

import (
	"bufio"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/config"
)

func TestNewRemoteClient_FTPSReturnsFTPClient(t *testing.T) {
	c := NewRemoteClient("ftps")
	if _, ok := c.(*FTPClient); !ok {
		t.Fatalf("expected *FTPClient for ftps, got %T", c)
	}
	cUpper := NewRemoteClient("FTPS")
	if _, ok := cUpper.(*FTPClient); !ok {
		t.Fatalf("expected *FTPClient for FTPS, got %T", cUpper)
	}
}

func TestFTPS_NeverFallsBackToPlaintextFTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var sawPlainCreds atomic.Bool
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				_, _ = c.Write([]byte("220 Mock Plaintext FTP Ready\r\n"))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					line := strings.ToUpper(strings.TrimSpace(sc.Text()))
					if strings.HasPrefix(line, "USER ") || strings.HasPrefix(line, "PASS ") {
						sawPlainCreds.Store(true)
						_, _ = c.Write([]byte("230 Login OK\r\n"))
					} else if strings.HasPrefix(line, "AUTH ") {
						_, _ = c.Write([]byte("500 AUTH not supported\r\n"))
					} else {
						_, _ = c.Write([]byte("502 Not implemented\r\n"))
					}
				}
			}(conn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	cfg := config.ServerConfig{
		Host:     host,
		Port:     port,
		Protocol: "ftps",
		User:     "secretuser",
		Password: "secretpassword",
	}

	client := NewRemoteClient("ftps")
	if err := client.Connect(cfg); err == nil {
		_ = client.Close()
		t.Fatal("expected FTPS connect to plaintext server to fail, but it succeeded")
	}
	if sawPlainCreds.Load() {
		t.Fatal("FTPS downgraded to plaintext FTP and sent USER/PASS in the clear")
	}

	proto, err := TestServerConnection(cfg)
	if err == nil || strings.EqualFold(proto, "ftp") {
		t.Fatalf("expected TestServerConnection(ftps) to fail without downgrading to ftp, got proto=%q err=%v", proto, err)
	}
	if sawPlainCreds.Load() {
		t.Fatal("TestServerConnection(ftps) downgraded to plaintext FTP and sent credentials in the clear")
	}
}
