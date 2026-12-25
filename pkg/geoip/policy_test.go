package geoip

import (
	"context"
	"net"
	"testing"
)

func TestCountryFilter_AllowLANAndSubsystemCounters(t *testing.T) {
	db, err := LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	cf := NewCountryFilter(db, []string{"RU"}, false)

	// Default NewCountryFilter keeps fail-closed LAN behavior for backward compatibility
	if !cf.IsIPBlockedFor(SubsystemFTP, net.ParseIP("192.168.1.10")) {
		t.Fatal("expected LAN blocked when allowLAN=false")
	}
	if !cf.IsIPBlockedFor(SubsystemP2P, net.ParseIP("10.0.0.5")) {
		t.Fatal("expected private IP blocked when allowLAN=false")
	}

	// Enable allowLAN -> private/loopback/link-local permitted, foreign still blocked
	cf.SetPolicy([]string{"RU"}, true, false)
	for _, lanIP := range []string{"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.20", "::1"} {
		if cf.IsIPBlockedFor(SubsystemFTP, net.ParseIP(lanIP)) {
			t.Errorf("expected LAN IP %s allowed when allowLAN=true", lanIP)
		}
	}
	if cf.IsIPBlockedFor(SubsystemTorrent, net.ParseIP("77.88.55.80")) {
		t.Error("expected RU IP allowed")
	}
	if !cf.IsIPBlockedFor(SubsystemDDL, net.ParseIP("8.8.8.8")) {
		t.Error("expected US IP blocked for DDL")
	}
	if !cf.IsIPBlockedFor(SubsystemCatalog, net.ParseIP("8.8.8.8")) {
		t.Error("expected US IP blocked for Catalog")
	}
	if !cf.IsIPBlockedFor(SubsystemP2P, net.ParseIP("8.8.8.8")) {
		t.Error("expected US IP blocked for P2P")
	}

	st := cf.Status()
	if !st.AllowLAN || st.StrictMode {
		t.Fatalf("unexpected policy flags: allowLAN=%v strict=%v", st.AllowLAN, st.StrictMode)
	}
	if st.BlockedBySubsystem[string(SubsystemDDL)] != 1 ||
		st.BlockedBySubsystem[string(SubsystemCatalog)] != 1 ||
		st.BlockedBySubsystem[string(SubsystemP2P)] != 1 {
		t.Fatalf("unexpected subsystem counters: %+v", st.BlockedBySubsystem)
	}
	if st.BlockedCount != 3 {
		t.Fatalf("expected total BlockedCount=3, got %d", st.BlockedCount)
	}
}

func TestCountryFilter_StrictModeServiceDial(t *testing.T) {
	db, err := LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	cf := NewCountryFilter(db, []string{"RU"}, false)
	cf.SetPolicy([]string{"RU"}, true, true)

	if !cf.IsStrictMode() {
		t.Fatal("expected strict mode enabled")
	}
	// In strict mode, ServiceDialContext must block foreign IP literals without opening a socket.
	_, err = cf.ServiceDialContext()(context.Background(), "tcp", "8.8.8.8:443")
	if err == nil {
		t.Fatal("expected ServiceDialContext to block foreign IP in strict mode")
	}
	if got := cf.Status().BlockedBySubsystem[string(SubsystemService)]; got != 1 {
		t.Fatalf("expected service blocked counter = 1, got %d", got)
	}
}
