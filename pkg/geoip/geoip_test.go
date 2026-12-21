package geoip

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestLoadEmbeddedDatabase(t *testing.T) {
	db, err := LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	v4Count, v6Count, countryCount, builtAt, source := db.Stats()
	if v4Count <= 100000 {
		t.Errorf("expected >100000 IPv4 ranges, got %d", v4Count)
	}
	if v6Count <= 50000 {
		t.Errorf("expected >50000 IPv6 ranges, got %d", v6Count)
	}
	if countryCount <= 200 {
		t.Errorf("expected >200 countries, got %d", countryCount)
	}
	if builtAt <= 0 || source == "" {
		t.Errorf("unexpected metadata: builtAt=%d source=%q", builtAt, source)
	}

	cases := []struct {
		ip   string
		want string
	}{
		{"8.8.8.8", "US"},
		{"77.88.55.80", "RU"},
		{"2001:4860:4860::8888", "US"},
		{"2a02:6b8::2:242", "RU"},
		{"::ffff:77.88.55.80", "RU"},
		{"::ffff:8.8.8.8", "US"},
		{"127.0.0.1", ""},
		{"10.0.0.1", ""},
		{"192.168.1.1", ""},
		{"100.64.0.1", ""},
		{"::1", ""},
		{"0.0.0.0", ""},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.ip)
		if got := db.LookupCountry(ip); got != tc.want {
			t.Errorf("LookupCountry(%s) = %q, want %q", tc.ip, got, tc.want)
		}
	}
}

func TestCompileFromCSVs_OverlapFlatteningAndRoundTrip(t *testing.T) {
	v4CSV := strings.Join([]string{
		"# comment",
		"1.0.0.0,1.0.255.255,US",   // enclosing larger range
		"1.0.1.0,1.0.2.255,RU",     // more specific nested range must win
		"1.0.3.0,1.0.3.255,RU",     // adjacent same-country -> coalesced with previous
		"2.0.0.0,2.0.0.255,ZZ",     // sentinel -> rejected
		"3.0.0.0,3.0.0.255,DE",
	}, "\n")

	v6CSV := strings.Join([]string{
		"2001:db8::,2001:db8::ffff:ffff,DE",
		"2001:db8::100,2001:db8::1ff,KZ", // nested smaller range wins
		"2001:db9::,2001:db9::ff,EU",     // sentinel -> rejected
	}, "\n")

	db, err := CompileFromCSVs(strings.NewReader(v4CSV), strings.NewReader(v6CSV), "test-src", 1700000000)
	if err != nil {
		t.Fatalf("CompileFromCSVs failed: %v", err)
	}

	blob, err := EncodeBinary(db)
	if err != nil {
		t.Fatalf("EncodeBinary failed: %v", err)
	}
	decoded, err := DecodeBinary(blob)
	if err != nil {
		t.Fatalf("DecodeBinary failed: %v", err)
	}

	checks := []struct {
		ip   string
		want string
	}{
		{"1.0.0.1", "US"},
		{"1.0.1.50", "RU"},
		{"1.0.3.200", "RU"},
		{"1.0.4.1", "US"},
		{"2.0.0.1", ""},
		{"3.0.0.42", "DE"},
		{"2001:db8::1", "DE"},
		{"2001:db8::150", "KZ"},
		{"2001:db8::250", "DE"},
		{"2001:db9::1", ""},
	}
	for _, tc := range checks {
		ip := net.ParseIP(tc.ip)
		if got := db.LookupCountry(ip); got != tc.want {
			t.Errorf("db.LookupCountry(%s) = %q, want %q", tc.ip, got, tc.want)
		}
		if got := decoded.LookupCountry(ip); got != tc.want {
			t.Errorf("decoded.LookupCountry(%s) = %q, want %q", tc.ip, got, tc.want)
		}
	}
}

func TestCountryFilter_StrictFailClosedAndDialContext(t *testing.T) {
	db, err := LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}

	// 1. Inactive filter allows everything
	cf := NewCountryFilter(db, nil, false)
	if cf.IsActive() {
		t.Fatal("expected inactive filter when no countries selected")
	}
	if cf.IsIPBlocked(net.ParseIP("8.8.8.8")) {
		t.Fatal("expected inactive filter to allow 8.8.8.8")
	}

	// 2. Active filter ["RU"] blocks foreign, private, CGNAT, loopback, unspecified, and nil IPs
	cf.SetAllowedCountries([]string{"ru"})
	if !cf.IsActive() {
		t.Fatal("expected active filter")
	}

	if cf.IsIPBlocked(net.ParseIP("77.88.55.80")) {
		t.Error("expected RU IPv4 77.88.55.80 to be allowed")
	}
	if cf.IsIPBlocked(net.ParseIP("2a02:6b8::2:242")) {
		t.Error("expected RU IPv6 to be allowed")
	}
	if cf.IsIPBlocked(net.ParseIP("::ffff:77.88.55.80")) {
		t.Error("expected IPv4-mapped RU IPv6 to be allowed")
	}

	mustBlock := []string{
		"8.8.8.8",               // US
		"2001:4860:4860::8888",  // US IPv6
		"::ffff:8.8.8.8",        // IPv4-mapped US
		"10.0.0.1",              // RFC1918
		"172.16.0.1",            // RFC1918
		"192.168.1.1",           // RFC1918
		"100.64.0.1",            // CGNAT
		"127.0.0.1",             // loopback
		"::1",                   // IPv6 loopback
		"0.0.0.0",               // unspecified
		"::",                    // IPv6 unspecified
	}
	for _, s := range mustBlock {
		if !cf.IsIPBlocked(net.ParseIP(s)) {
			t.Errorf("expected %s to be BLOCKED when only RU is allowed", s)
		}
	}
	if !cf.IsIPBlocked(nil) {
		t.Error("expected nil IP to be BLOCKED when filter is active")
	}
	if !cf.IsAddrBlocked(nil) {
		t.Error("expected nil net.Addr to be BLOCKED when filter is active")
	}

	// 3. Fail-closed if DB is nil while active
	nilDBFilter := NewCountryFilter(nil, []string{"RU"}, false)
	if !nilDBFilter.IsIPBlocked(net.ParseIP("77.88.55.80")) {
		t.Error("expected active filter with nil DB to fail-closed")
	}

	// 4. DialContext blocks loopback test server (because 127.0.0.1 is unknown/blocked)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	hostPort := strings.TrimPrefix(srv.URL, "http://")
	if _, err := cf.DialContext(context.Background(), "tcp", hostPort); err == nil {
		t.Fatal("expected DialContext to reject blocked IP before connecting")
	}
	// Literal disallowed public IP
	if _, err := cf.DialContext(context.Background(), "tcp", "8.8.8.8:443"); err == nil {
		t.Fatal("expected DialContext to reject disallowed IP 8.8.8.8")
	}

	// 5. Concurrent access safety
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = cf.IsIPBlocked(net.ParseIP("77.88.55.80"))
				_ = cf.IsIPBlocked(net.ParseIP("8.8.8.8"))
				if i%50 == 0 {
					if id%2 == 0 {
						cf.SetAllowedCountries([]string{"RU", "KZ"})
					} else {
						cf.SetAllowedCountries([]string{"DE"})
					}
				}
			}
		}(g)
	}
	wg.Wait()
}
