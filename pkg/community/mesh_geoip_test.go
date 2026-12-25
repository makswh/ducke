package community

import (
	"strings"
	"testing"

	"github.com/pion/webrtc/v4"
	"gamevault/pkg/geoip"
)

func TestMeshGeoIP_CandidateAndSDPFiltering(t *testing.T) {
	db, err := geoip.LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	cf := geoip.NewCountryFilter(db, []string{"RU"}, false)
	cf.SetPolicy([]string{"RU"}, true, false)

	ruCand := "candidate:1 1 udp 2122260223 77.88.55.80 54321 typ srflx"
	usCand := "candidate:2 1 udp 2122260223 8.8.8.8 54321 typ srflx"
	lanCand := "candidate:3 1 udp 2122260223 192.168.1.5 54321 typ host"

	if !isICECandidateAllowed(cf, ruCand) {
		t.Error("expected RU candidate allowed")
	}
	if isICECandidateAllowed(cf, usCand) {
		t.Error("expected US candidate blocked")
	}
	if !isICECandidateAllowed(cf, lanCand) {
		t.Error("expected LAN candidate allowed when allowLAN=true")
	}

	sdp := strings.Join([]string{
		"v=0",
		"a=" + ruCand,
		"a=" + usCand,
		"a=" + lanCand,
	}, "\r\n")
	filtered := filterSDPByGeoIP(cf, sdp)
	if !strings.Contains(filtered, "77.88.55.80") {
		t.Error("expected RU candidate retained in SDP")
	}
	if !strings.Contains(filtered, "192.168.1.5") {
		t.Error("expected LAN candidate retained in SDP")
	}
	if strings.Contains(filtered, "8.8.8.8") {
		t.Error("expected US candidate stripped from SDP")
	}

	// Disable LAN -> LAN candidate must be blocked too
	cf.SetPolicy([]string{"RU"}, false, false)
	if isICECandidateAllowed(cf, lanCand) {
		t.Error("expected LAN candidate blocked when allowLAN=false")
	}
}

func TestMeshGeoIP_ICEServerFiltering(t *testing.T) {
	db, err := geoip.LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	cf := geoip.NewCountryFilter(db, []string{"RU"}, false)
	cf.SetPolicy([]string{"RU"}, true, false)

	servers := []webrtc.ICEServer{
		{URLs: []string{"stun:8.8.8.8:19302"}},
		{URLs: []string{"turn:8.8.8.8:3478?transport=udp"}},
		{URLs: []string{"turn:77.88.55.80:3478?transport=udp"}},
	}

	// Normal mode: STUN kept, foreign TURN dropped, RU TURN kept
	normal := filterICEServersByGeoIP(cf, servers)
	if len(normal) != 2 {
		t.Fatalf("expected 2 servers in normal mode (STUN + RU TURN), got %+v", normal)
	}

	// Strict mode: foreign STUN dropped too, only RU TURN remains
	cf.SetPolicy([]string{"RU"}, true, true)
	strict := filterICEServersByGeoIP(cf, servers)
	if len(strict) != 1 || strict[0].URLs[0] != "turn:77.88.55.80:3478?transport=udp" {
		t.Fatalf("expected only RU TURN in strict mode, got %+v", strict)
	}
}
