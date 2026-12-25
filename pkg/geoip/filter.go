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

// Subsystem identifies which network component triggered a GeoIP check.
type Subsystem string

const (
	SubsystemTorrent Subsystem = "torrent"
	SubsystemDDL     Subsystem = "ddl"
	SubsystemFTP     Subsystem = "ftp"
	SubsystemP2P     Subsystem = "p2p"
	SubsystemCatalog Subsystem = "catalog"
	SubsystemService Subsystem = "service"
)

// StatusInfo describes the current GeoIP database and country filter state for UI telemetry.
type StatusInfo struct {
	Loaded             bool              `json:"loaded"`
	IPv4Ranges         int               `json:"ipv4Ranges"`
	IPv6Ranges         int               `json:"ipv6Ranges"`
	CountryCount       int               `json:"countryCount"`
	UpdatedAt          int64             `json:"updatedAt"`
	Source             string            `json:"source"`
	IsCustomUpdated    bool              `json:"isCustomUpdated"`
	IsActive           bool              `json:"isActive"`
	AllowLAN           bool              `json:"allowLan"`
	StrictMode         bool              `json:"strictMode"`
	AllowedCountries   []string          `json:"allowedCountries"`
	BlockedCount       int64             `json:"blockedCount"`
	AllowedCount       int64             `json:"allowedCount"`
	BlockedBySubsystem map[string]uint64 `json:"blockedBySubsystem"`
}

type filterState struct {
	db              *Database
	isCustomUpdated bool
	active          bool
	allowLAN        bool
	strictMode      bool
	allowedCodes    []string
	allowed         map[string]struct{}
}

// CountryFilter implements anacrolix/torrent/iplist.Ranger and strict DialContext filtering
// using an atomic snapshot so peer lookups are lock-free and race-free.
type CountryFilter struct {
	state          atomic.Pointer[filterState]
	blockedCount   atomic.Int64
	allowedCount   atomic.Int64
	blockedTorrent atomic.Uint64
	blockedDDL     atomic.Uint64
	blockedFTP     atomic.Uint64
	blockedP2P     atomic.Uint64
	blockedCatalog atomic.Uint64
	blockedService atomic.Uint64
}

func isPrivateOrLAN(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func (cf *CountryFilter) recordBlocked(subsystem Subsystem) {
	cf.blockedCount.Add(1)
	switch subsystem {
	case SubsystemTorrent:
		cf.blockedTorrent.Add(1)
	case SubsystemDDL:
		cf.blockedDDL.Add(1)
	case SubsystemFTP:
		cf.blockedFTP.Add(1)
	case SubsystemP2P:
		cf.blockedP2P.Add(1)
	case SubsystemCatalog:
		cf.blockedCatalog.Add(1)
	case SubsystemService:
		cf.blockedService.Add(1)
	}
}

func (cf *CountryFilter) resetCounters() {
	cf.blockedCount.Store(0)
	cf.allowedCount.Store(0)
	cf.blockedTorrent.Store(0)
	cf.blockedDDL.Store(0)
	cf.blockedFTP.Store(0)
	cf.blockedP2P.Store(0)
	cf.blockedCatalog.Store(0)
	cf.blockedService.Store(0)
}

// NewCountryFilter creates a CountryFilter initialized with db and allowedCodes.
// By default allowLAN=false and strictMode=false (fail-closed) unless updated via SetPolicy.
func NewCountryFilter(db *Database, allowedCodes []string, isCustomUpdated bool) *CountryFilter {
	cf := &CountryFilter{}
	cf.storeState(db, allowedCodes, isCustomUpdated, false, false)
	return cf
}

func (cf *CountryFilter) storeState(db *Database, allowedCodes []string, isCustomUpdated, allowLAN, strictMode bool) {
	norm := NormalizeCountryCodes(allowedCodes)
	allowedMap := make(map[string]struct{}, len(norm))
	for _, c := range norm {
		allowedMap[c] = struct{}{}
	}
	cf.state.Store(&filterState{
		db:              db,
		isCustomUpdated: isCustomUpdated,
		active:          len(norm) > 0,
		allowLAN:        allowLAN,
		strictMode:      strictMode,
		allowedCodes:    norm,
		allowed:         allowedMap,
	})
}

// SetPolicy atomically updates the allowed country whitelist, LAN allowance, and strict mode flag.
func (cf *CountryFilter) SetPolicy(codes []string, allowLAN, strictMode bool) {
	norm := NormalizeCountryCodes(codes)
	cur := cf.state.Load()
	var db *Database
	var isCustom bool
	var changed bool
	if cur != nil {
		db = cur.db
		isCustom = cur.isCustomUpdated
		changed = !slices.Equal(cur.allowedCodes, norm) || cur.allowLAN != allowLAN || cur.strictMode != strictMode
	} else {
		changed = len(norm) > 0 || allowLAN || strictMode
	}
	cf.storeState(db, norm, isCustom, allowLAN, strictMode)
	if changed {
		cf.resetCounters()
	}
}

// SetAllowedCountries atomically updates the allowed country whitelist while preserving LAN/strict flags.
func (cf *CountryFilter) SetAllowedCountries(codes []string) {
	cur := cf.state.Load()
	allowLAN := false
	strictMode := false
	if cur != nil {
		allowLAN = cur.allowLAN
		strictMode = cur.strictMode
	}
	cf.SetPolicy(codes, allowLAN, strictMode)
}

// SetDatabase atomically replaces the active GeoIP database while preserving policy flags.
func (cf *CountryFilter) SetDatabase(db *Database, isCustomUpdated bool) {
	cur := cf.state.Load()
	var codes []string
	allowLAN := false
	strictMode := false
	if cur != nil {
		codes = cur.allowedCodes
		allowLAN = cur.allowLAN
		strictMode = cur.strictMode
	}
	cf.storeState(db, codes, isCustomUpdated, allowLAN, strictMode)
}

// AllowLAN reports whether private/loopback/link-local addresses bypass country blocking.
func (cf *CountryFilter) AllowLAN() bool {
	if cf == nil {
		return false
	}
	st := cf.state.Load()
	return st != nil && st.allowLAN
}

// IsStrictMode reports whether lightweight service traffic should also be country-filtered.
func (cf *CountryFilter) IsStrictMode() bool {
	if cf == nil {
		return false
	}
	st := cf.state.Load()
	return st != nil && st.strictMode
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
		AllowLAN:         st.allowLAN,
		StrictMode:       st.strictMode,
		AllowedCountries: allowedCopy,
		BlockedCount:     cf.blockedCount.Load(),
		AllowedCount:     cf.allowedCount.Load(),
		BlockedBySubsystem: map[string]uint64{
			string(SubsystemTorrent): cf.blockedTorrent.Load(),
			string(SubsystemDDL):     cf.blockedDDL.Load(),
			string(SubsystemFTP):     cf.blockedFTP.Load(),
			string(SubsystemP2P):     cf.blockedP2P.Load(),
			string(SubsystemCatalog): cf.blockedCatalog.Load(),
			string(SubsystemService): cf.blockedService.Load(),
		},
	}
	if st.db != nil {
		info.IPv4Ranges, info.IPv6Ranges, info.CountryCount, info.UpdatedAt, info.Source = st.db.Stats()
	}
	return info
}

func (cf *CountryFilter) lookupFor(subsystem Subsystem, ip net.IP) (iplist.Range, bool) {
	if cf == nil {
		return iplist.Range{}, false
	}
	st := cf.state.Load()
	if st == nil || !st.active {
		return iplist.Range{}, false
	}
	if st.allowLAN && isPrivateOrLAN(ip) {
		cf.allowedCount.Add(1)
		return iplist.Range{}, false
	}
	if st.db == nil {
		cf.recordBlocked(subsystem)
		return iplist.Range{First: ip, Last: ip, Description: "geoip db unavailable"}, true
	}
	cc := st.db.LookupCountry(ip)
	if cc == "" {
		cf.recordBlocked(subsystem)
		return iplist.Range{First: ip, Last: ip, Description: "unknown/unallocated IP blocked"}, true
	}
	if _, ok := st.allowed[cc]; !ok {
		cf.recordBlocked(subsystem)
		return iplist.Range{First: ip, Last: ip, Description: "country " + cc + " blocked"}, true
	}
	cf.allowedCount.Add(1)
	return iplist.Range{}, false
}

// Lookup implements iplist.Ranger (used by anacrolix/torrent).
// In anacrolix/torrent, returning ok=true BLOCKS the IP, and ok=false ALLOWS it.
func (cf *CountryFilter) Lookup(ip net.IP) (iplist.Range, bool) {
	return cf.lookupFor(SubsystemTorrent, ip)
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
	_, blocked := cf.lookupFor(SubsystemTorrent, ip)
	return blocked
}

// IsIPBlockedFor reports whether ip should be blocked for the given subsystem and updates its counter.
func (cf *CountryFilter) IsIPBlockedFor(subsystem Subsystem, ip net.IP) bool {
	_, blocked := cf.lookupFor(subsystem, ip)
	return blocked
}

// IsHostAllowedFor resolves host (or parses an IP literal) and reports whether at least one IP is permitted.
func (cf *CountryFilter) IsHostAllowedFor(subsystem Subsystem, host string) bool {
	if !cf.IsActive() {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !cf.IsIPBlockedFor(subsystem, ip)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(resolved) == 0 {
		return false
	}
	for _, r := range resolved {
		if !cf.IsIPBlockedFor(subsystem, r.IP) {
			return true
		}
	}
	return false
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
// and HTTP torrent metainfo sources.
func (cf *CountryFilter) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return cf.DialContextFor(SubsystemTorrent)(ctx, network, addr)
}

// DialContextFor returns a country-filtered DialContext tagged to a specific subsystem.
// When filtering is active, DNS resolution is performed upfront and only verified allowed IP
// literals are dialed (preventing DNS rebinding).
func (cf *CountryFilter) DialContextFor(subsystem Subsystem) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		if !cf.IsActive() {
			return dialer.DialContext(ctx, network, addr)
		}

		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("geoip filter (%s): invalid target address %q: %w", subsystem, addr, err)
		}

		if ip := net.ParseIP(host); ip != nil {
			if cf.IsIPBlockedFor(subsystem, ip) {
				return nil, fmt.Errorf("geoip filter (%s): blocked connection to %s (country not allowed)", subsystem, ip.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("geoip filter (%s): dns lookup failed for %s: %w", subsystem, host, err)
		}

		var allowedIPs []net.IP
		for _, r := range resolved {
			if !cf.IsIPBlockedFor(subsystem, r.IP) {
				allowedIPs = append(allowedIPs, r.IP)
			}
		}
		if len(allowedIPs) == 0 {
			return nil, fmt.Errorf("geoip filter (%s): all resolved IPs for %s belong to blocked countries", subsystem, host)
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
}

// ServiceDialContext dials directly unless both country filtering and strict mode are enabled.
func (cf *CountryFilter) ServiceDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !cf.IsActive() || !cf.IsStrictMode() {
			dialer := &net.Dialer{
				Timeout:   15 * time.Second,
				KeepAlive: 30 * time.Second,
			}
			return dialer.DialContext(ctx, network, addr)
		}
		return cf.DialContextFor(SubsystemService)(ctx, network, addr)
	}
}
