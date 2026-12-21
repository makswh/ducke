package geoip

import (
	"encoding/binary"
	"net"
)

type ipv4Range struct {
	start      uint32
	end        uint32
	countryIdx uint16
}

type ipv6Range struct {
	startHi    uint64
	startLo    uint64
	endHi      uint64
	endLo      uint64
	countryIdx uint16
}

// Database holds sorted, strictly disjoint IPv4 and IPv6 country allocation ranges.
type Database struct {
	countries  []string
	countrySet map[string]struct{}
	v4         []ipv4Range
	v6         []ipv6Range
	builtAt    int64
	source     string
}

// isPublicRoutableIP returns false for loopback, private (RFC 1918/4193), CGNAT (RFC 6598),
// link-local, multicast, unspecified, or reserved IP ranges.
func isPublicRoutableIP(ip net.IP) bool {
	if len(ip) == 0 {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if !v4.IsGlobalUnicast() || v4.IsPrivate() {
			return false
		}
		// 0.0.0.0/8 ("this" network) and 240.0.0.0/4 (reserved)
		if v4[0] == 0 || v4[0] >= 240 {
			return false
		}
		// 100.64.0.0/10 (CGNAT)
		if v4[0] == 100 && (v4[1]&0xC0) == 64 {
			return false
		}
		// 198.18.0.0/15 (benchmarking)
		if v4[0] == 198 && (v4[1]&0xFE) == 18 {
			return false
		}
		return true
	}
	v6 := ip.To16()
	if v6 == nil {
		return false
	}
	return v6.IsGlobalUnicast() && !v6.IsPrivate()
}

// LookupCountry resolves the ISO 3166-1 alpha-2 country code for ip, or "" if unknown/unallocated.
// Both 4-byte IPv4 and 16-byte IPv4-mapped IPv6 (::ffff:a.b.c.d) addresses are normalized to IPv4.
// Non-public/private/reserved IPs always return "".
func (db *Database) LookupCountry(ip net.IP) string {
	if db == nil || !isPublicRoutableIP(ip) {
		return ""
	}

	if v4 := ip.To4(); v4 != nil {
		addr := binary.BigEndian.Uint32(v4)
		return db.lookupV4(addr)
	}

	if v6 := ip.To16(); v6 != nil {
		hi := binary.BigEndian.Uint64(v6[:8])
		lo := binary.BigEndian.Uint64(v6[8:])
		return db.lookupV6(hi, lo)
	}

	return ""
}

func (db *Database) lookupV4(addr uint32) string {
	lo, hi := 0, len(db.v4)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		r := db.v4[mid]
		if addr < r.start {
			hi = mid - 1
		} else if addr > r.end {
			lo = mid + 1
		} else {
			if int(r.countryIdx) < len(db.countries) {
				return db.countries[r.countryIdx]
			}
			return ""
		}
	}
	return ""
}

func cmp128(aHi, aLo, bHi, bLo uint64) int {
	if aHi < bHi {
		return -1
	}
	if aHi > bHi {
		return 1
	}
	if aLo < bLo {
		return -1
	}
	if aLo > bLo {
		return 1
	}
	return 0
}

func (db *Database) lookupV6(hiAddr, loAddr uint64) string {
	lo, hi := 0, len(db.v6)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		r := db.v6[mid]
		if hiAddr < r.startHi || (hiAddr == r.startHi && loAddr < r.startLo) {
			hi = mid - 1
		} else if hiAddr > r.endHi || (hiAddr == r.endHi && loAddr > r.endLo) {
			lo = mid + 1
		} else {
			if int(r.countryIdx) < len(db.countries) {
				return db.countries[r.countryIdx]
			}
			return ""
		}
	}
	return ""
}

// Stats returns summary metadata about the loaded database.
func (db *Database) Stats() (v4Count, v6Count, countryCount int, builtAt int64, source string) {
	if db == nil {
		return 0, 0, 0, 0, ""
	}
	return len(db.v4), len(db.v6), len(db.countries), db.builtAt, db.source
}

// HasCountry reports whether the given country code exists in the database.
func (db *Database) HasCountry(code string) bool {
	if db == nil || len(db.countrySet) == 0 {
		return false
	}
	_, ok := db.countrySet[code]
	return ok
}
