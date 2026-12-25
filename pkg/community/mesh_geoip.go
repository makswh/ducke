package community

import (
	"net"
	"net/url"
	"strings"

	"github.com/pion/webrtc/v4"
	"gamevault/pkg/geoip"
)

// extractCandidateIP parses the IP literal from an ICE candidate attribute string
// (e.g. "candidate:1 1 udp 2122260223 192.168.1.5 54321 typ host").
func extractCandidateIP(cand string) net.IP {
	s := strings.TrimSpace(cand)
	s = strings.TrimPrefix(s, "a=")
	fields := strings.Fields(s)
	if len(fields) < 5 || !strings.HasPrefix(strings.ToLower(fields[0]), "candidate:") {
		return nil
	}
	return net.ParseIP(fields[4])
}

// isICECandidateAllowed checks whether an incoming ICE candidate passes the GeoIP country filter.
// mDNS (.local) hostnames without an IP literal are only allowed when LAN traffic is permitted.
func isICECandidateAllowed(cf *geoip.CountryFilter, cand string) bool {
	if cf == nil || !cf.IsActive() {
		return true
	}
	s := strings.TrimSpace(cand)
	s = strings.TrimPrefix(s, "a=")
	fields := strings.Fields(s)
	if len(fields) < 5 || !strings.HasPrefix(strings.ToLower(fields[0]), "candidate:") {
		return true
	}
	host := fields[4]
	if ip := net.ParseIP(host); ip != nil {
		return !cf.IsIPBlockedFor(geoip.SubsystemP2P, ip)
	}
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		return cf.AllowLAN()
	}
	return cf.IsHostAllowedFor(geoip.SubsystemP2P, host)
}

// filterSDPByGeoIP strips disallowed ICE candidate lines from an incoming SDP offer/answer.
func filterSDPByGeoIP(cf *geoip.CountryFilter, sdp string) string {
	if cf == nil || !cf.IsActive() || sdp == "" {
		return sdp
	}
	sep := "\r\n"
	if !strings.Contains(sdp, "\r\n") {
		sep = "\n"
	}
	lines := strings.Split(sdp, sep)
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "a=candidate:") {
			if !isICECandidateAllowed(cf, line) {
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, sep)
}

func extractICEHost(rawURL string) (scheme, host string) {
	// ICE URLs look like "stun:host:port" or "turn:host:port?transport=udp"
	u := strings.TrimSpace(rawURL)
	idx := strings.IndexByte(u, ':')
	if idx <= 0 {
		return "", ""
	}
	scheme = strings.ToLower(u[:idx])
	rest := u[idx+1:]
	if q := strings.IndexByte(rest, '?'); q >= 0 {
		rest = rest[:q]
	}
	rest = strings.TrimPrefix(rest, "//")
	if h, _, err := net.SplitHostPort(rest); err == nil {
		return scheme, h
	}
	if parsed, err := url.Parse(u); err == nil && parsed.Hostname() != "" {
		return scheme, parsed.Hostname()
	}
	return scheme, strings.Trim(rest, "[]")
}

// filterICEServersByGeoIP removes TURN servers outside allowed countries when country filtering is active,
// and also removes STUN servers outside allowed countries when strictMode is enabled.
func filterICEServersByGeoIP(cf *geoip.CountryFilter, servers []webrtc.ICEServer) []webrtc.ICEServer {
	if cf == nil || !cf.IsActive() || len(servers) == 0 {
		return servers
	}
	strict := cf.IsStrictMode()
	out := make([]webrtc.ICEServer, 0, len(servers))
	for _, srv := range servers {
		var kept []string
		for _, raw := range srv.URLs {
			scheme, host := extractICEHost(raw)
			isTurn := strings.HasPrefix(scheme, "turn")
			isStun := strings.HasPrefix(scheme, "stun")
			if isTurn || (strict && isStun) {
				if host == "" || !cf.IsHostAllowedFor(geoip.SubsystemP2P, host) {
					continue
				}
			}
			kept = append(kept, raw)
		}
		if len(kept) > 0 {
			cp := srv
			cp.URLs = kept
			out = append(out, cp)
		}
	}
	return out
}
