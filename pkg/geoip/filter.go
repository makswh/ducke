package geoip

import (
	"context"
	"fmt"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent/iplist"
)

// StatusInfo describes the current GeoIP database and country filter state for UI telemetry.
type StatusInfo struct {
	Loaded           bool     `json:"loaded"`
	IPv4Ranges       int      `json:"ipv4Ranges"`
	IPv6Ranges       int      `json:"ipv6Ranges"`
	CountryCount     int      `json:"countryCount"`
	UpdatedAt        int64    `json:"updatedAt"`
	Source           string   `json:"source"`
	IsCustomUpdated  bool     `json:"isCustomUpdated"`
	IsActive         bool     `json:"isActive"`
	AllowedCountries []string `json:"allowedCountries"`
	BlockedCount     int64    `json:"blockedCount"`
	AllowedCount     int64    `json:"allowedCount"`
}

type filterState struct {
	db              *Database
	isCustomUpdated bool
	active          bool
	allowedCodes    []string
	allowed         map[string]struct{}
}

// CountryFilter implements anacrolix/torrent/iplist.Ranger and strict DialContext filtering
// using an atomic snapshot so peer lookups are lock-free and race-free.
type CountryFilter struct {
	state        atomic.Pointer[filterState]
	blockedCount atomic.Int64
	allowedCount atomic.Int64
}

// NewCountryFilter creates a CountryFilter initialized with db and allowedCodes.
func NewCountryFilter(db *Database, allowedCodes []string, isCustomUpdated bool) *CountryFilter {
	cf := &CountryFilter{}
	cf.storeState(db, allowedCodes, isCustomUpdated)
	return cf
}

func (cf *CountryFilter) storeState(db *Database, allowedCodes []string, isCustomUpdated bool) {
	norm := NormalizeCountryCodes(allowedCodes)
	allowedMap := make(map[string]struct{}, len(norm))
	for _, c := range norm {
		allowedMap[c] = struct{}{}
	}
	cf.state.Store(&filterState{
		db:              db,
		isCustomUpdated: isCustomUpdated,
		active:          len(norm) > 0,
		allowedCodes:    norm,
		allowed:         allowedMap,
	})
}

// SetAllowedCountries atomically updates the allowed country whitelist and resets counters if changed.
func (cf *CountryFilter) SetAllowedCountries(codes []string) {
	norm := NormalizeCountryCodes(codes)
	cur := cf.state.Load()
	var db *Database
	var isCustom bool
	var changed bool
	if cur != nil {
		db = cur.db
		isCustom = cur.isCustomUpdated
		changed = !slices.Equal(cur.allowedCodes, norm)
	} else {
		changed = len(norm) > 0
	}
	cf.storeState(db, norm, isCustom)
	if changed {
		cf.blockedCount.Store(0)
		cf.allowedCount.Store(0)
	}
}

// SetDatabase atomically replaces the active GeoIP database while preserving allowed countries.
func (cf *CountryFilter) SetDatabase(db *Database, isCustomUpdated bool) {
	cur := cf.state.Load()
	var codes []string
	if cur != nil {
		codes = cur.allowedCodes
	}
	cf.storeState(db, codes, isCustomUpdated)
}

// IsActive reports whether strict country filtering is currently enabled.
func (cf *CountryFilter) IsActive() bool {
	if cf == nil {
		return false
	}
	st := cf.state.Load()
	return st != nil && st.active
}

// AllowedCountries returns a copy of the currently configured allowed ISO-2 country codes.
func (cf *CountryFilter) AllowedCountries() []string {
	if cf == nil {
		return []string{}
	}
	st := cf.state.Load()
	if st == nil || len(st.allowedCodes) == 0 {
		return []string{}
	}
	out := make([]string, len(st.allowedCodes))
	copy(out, st.allowedCodes)
	return out
}

// AvailableCountries returns the countries available in the currently loaded database.
func (cf *CountryFilter) AvailableCountries() []CountryInfo {
	var db *Database
	if cf != nil {
		if st := cf.state.Load(); st != nil {
			db = st.db
		}
	}
	return AvailableCountries(db)
}

// LookupCountry resolves the country code of ip using the currently loaded database.
func (cf *CountryFilter) LookupCountry(ip net.IP) string {
	if cf == nil {
		return ""
	}
	st := cf.state.Load()
	if st == nil || st.db == nil {
		return ""
	}
	return st.db.LookupCountry(ip)
}

// Status returns a consistent snapshot of the GeoIP database and filter counters.
func (cf *CountryFilter) Status() StatusInfo {
	if cf == nil {
		return StatusInfo{AllowedCountries: []string{}}
	}
	st := cf.state.Load()
	if st == nil {
		return StatusInfo{AllowedCountries: []string{}}
	}
	allowedCopy := make([]string, len(st.allowedCodes))
	copy(allowedCopy, st.allowedCodes)

	info := StatusInfo{
		Loaded:           st.db != nil,
		IsCustomUpdated:  st.isCustomUpdated,
		IsActive:         st.active,
		AllowedCountries: allowedCopy,
		BlockedCount:     cf.blockedCount.Load(),
		AllowedCount:     cf.allowedCount.Load(),
	}
	if st.db != nil {
		info.IPv4Ranges, info.IPv6Ranges, info.CountryCount, info.UpdatedAt, info.Source = st.db.Stats()
	}
	return info
}

// Lookup implements iplist.Ranger.
// In anacrolix/torrent, returning ok=true BLOCKS the IP, and ok=false ALLOWS it.
// When active, this enforces fail-closed semantics: unknown, private, loopback, or
// unallocated IPs are blocked alongside IPs from non-selected countries.
func (cf *CountryFilter) Lookup(ip net.IP) (iplist.Range, bool) {
	if cf == nil {
		return iplist.Range{}, false
	}
	st := cf.state.Load()
	if st == nil || !st.active {
		return iplist.Range{}, false
	}
	if st.db == nil {
		cf.blockedCount.Add(1)
		return iplist.Range{First: ip, Last: ip, Description: "geoip db unavailable"}, true
	}
	cc := st.db.LookupCountry(ip)
	if cc == "" {
		cf.blockedCount.Add(1)
		return iplist.Range{First: ip, Last: ip, Description: "unknown/unallocated IP blocked"}, true
	}
	if _, ok := st.allowed[cc]; !ok {
		cf.blockedCount.Add(1)
		return iplist.Range{First: ip, Last: ip, Description: "country " + cc + " blocked"}, true
	}
	cf.allowedCount.Add(1)
	return iplist.Range{}, false
}

// NumRanges implements iplist.Ranger.
func (cf *CountryFilter) NumRanges() int {
	if cf == nil {
		return 0
	}
	st := cf.state.Load()
	if st == nil || !st.active {
		return 0
	}
	if st.db == nil {
		return 1
	}
	return len(st.db.v4) + len(st.db.v6)
}

// IsIPBlocked reports whether ip should be blocked under the current filter policy.
func (cf *CountryFilter) IsIPBlocked(ip net.IP) bool {
	_, blocked := cf.Lookup(ip)
	return blocked
}

// IsAddrBlocked extracts the IP from addr (net.Addr, torrent.PeerRemoteAddr, or fmt.Stringer)
// and checks whether it is blocked.
// Fails closed (returns true) if the filter is active and addr has no extractable IP.
func (cf *CountryFilter) IsAddrBlocked(addr any) bool {
	if !cf.IsActive() {
		return false
	}
	ip := ExtractIPFromAddr(addr)
	if ip == nil {
		cf.blockedCount.Add(1)
		return true
	}
	return cf.IsIPBlocked(ip)
}

// ExtractIPFromAddr extracts a net.IP from net.Addr, torrent.PeerRemoteAddr, or string/Stringer values.
func ExtractIPFromAddr(addr any) net.IP {
	if addr == nil {
		return nil
	}
	switch v := addr.(type) {
	case *net.TCPAddr:
		if v == nil {
			return nil
		}
		return v.IP
	case *net.UDPAddr:
		if v == nil {
			return nil
		}
		return v.IP
	case *net.IPAddr:
		if v == nil {
			return nil
		}
		return v.IP
	case string:
		if host, _, err := net.SplitHostPort(v); err == nil {
			return net.ParseIP(host)
		}
		return net.ParseIP(v)
	case interface{ String() string }:
		raw := v.String()
		if host, _, err := net.SplitHostPort(raw); err == nil {
			return net.ParseIP(host)
		}
		return net.ParseIP(raw)
	}
	return nil
}

// DialContext provides a country-filtered net.Dialer.DialContext suitable for WebSeeds
// and HTTP torrent metainfo sources. When filtering is active, DNS resolution is performed
// upfront and only verified allowed IP literals are dialed (preventing DNS rebinding).
func (cf *CountryFilter) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if !cf.IsActive() {
		return dialer.DialContext(ctx, network, addr)
	}

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("geoip filter: invalid target address %q: %w", addr, err)
	}

	if ip := net.ParseIP(host); ip != nil {
		if cf.IsIPBlocked(ip) {
			return nil, fmt.Errorf("geoip filter: blocked connection to %s (country not allowed)", ip.String())
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}

	resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("geoip filter: dns lookup failed for %s: %w", host, err)
	}

	var allowedIPs []net.IP
	for _, r := range resolved {
		if !cf.IsIPBlocked(r.IP) {
			allowedIPs = append(allowedIPs, r.IP)
		}
	}
	if len(allowedIPs) == 0 {
		return nil, fmt.Errorf("geoip filter: all resolved IPs for %s belong to blocked countries", host)
	}

	var lastErr error
	for _, ip := range allowedIPs {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}
