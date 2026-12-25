package geoip

import (
	"bufio"
	"container/heap"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// IPv4CSVURL is the upstream sapics/ip-location-db IPv4 country CSV mirror on jsDelivr.
	IPv4CSVURL = "https://cdn.jsdelivr.net/npm/@ip-location-db/geo-whois-asn-country/geo-whois-asn-country-ipv4.csv"
	// IPv6CSVURL is the upstream sapics/ip-location-db IPv6 country CSV mirror on jsDelivr.
	IPv6CSVURL = "https://cdn.jsdelivr.net/npm/@ip-location-db/geo-whois-asn-country/geo-whois-asn-country-ipv6.csv"
	// DefaultSourceName identifies the default upstream dataset.
	DefaultSourceName = "sapics/ip-location-db (geo-whois-asn-country)"
)

func isValidCountryCodeBytes(a, b byte) bool {
	return a >= 'A' && a <= 'Z' && b >= 'A' && b <= 'Z'
}

func isSentinelCountryCode(cc string) bool {
	switch cc {
	case "ZZ", "XX", "AP", "EU", "A1", "A2", "O1":
		return true
	default:
		return false
	}
}

func parseCountryCode(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) != 2 || !isValidCountryCodeBytes(s[0], s[1]) || isSentinelCountryCode(s) {
		return "", false
	}
	return s, true
}

// CompileFromCSVs parses IPv4 and IPv6 country CSV streams ("start_ip,end_ip,CC"),
// resolves overlapping ranges (more specific/smaller range wins), coalesces adjacent
// identical-country intervals, and returns a validated Database.
func CompileFromCSVs(v4Reader, v6Reader io.Reader, source string, builtAt int64) (*Database, error) {
	if builtAt <= 0 {
		builtAt = time.Now().Unix()
	}
	if strings.TrimSpace(source) == "" {
		source = DefaultSourceName
	}

	countryToIdx := make(map[string]uint16, 256)
	var countries []string
	internCountry := func(cc string) uint16 {
		if idx, ok := countryToIdx[cc]; ok {
			return idx
		}
		idx := uint16(len(countries))
		countries = append(countries, cc)
		countryToIdx[cc] = idx
		return idx
	}

	var rawV4 []rawV4Interval
	if v4Reader != nil {
		scanner := bufio.NewScanner(v4Reader)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 3 {
				continue
			}
			cc, ok := parseCountryCode(parts[2])
			if !ok {
				continue
			}
			startIP := net.ParseIP(strings.TrimSpace(parts[0]))
			endIP := net.ParseIP(strings.TrimSpace(parts[1]))
			if startIP == nil || endIP == nil {
				continue
			}
			s4 := startIP.To4()
			e4 := endIP.To4()
			if s4 == nil || e4 == nil {
				continue
			}
			sVal := binary.BigEndian.Uint32(s4)
			eVal := binary.BigEndian.Uint32(e4)
			if sVal > eVal {
				continue
			}
			rawV4 = append(rawV4, rawV4Interval{
				start:      sVal,
				end:        eVal,
				countryIdx: internCountry(cc),
				order:      uint32(len(rawV4)),
			})
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("scan ipv4 csv: %w", err)
		}
	}

	var rawV6 []rawV6Interval
	if v6Reader != nil {
		scanner := bufio.NewScanner(v6Reader)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 3 {
				continue
			}
			cc, ok := parseCountryCode(parts[2])
			if !ok {
				continue
			}
			startIP := net.ParseIP(strings.TrimSpace(parts[0]))
			endIP := net.ParseIP(strings.TrimSpace(parts[1]))
			if startIP == nil || endIP == nil {
				continue
			}
			// Ignore IPv4-mapped IPv6 entries inside IPv6 CSV; IPv4 table is authoritative.
			if startIP.To4() != nil || endIP.To4() != nil {
				continue
			}
			s6 := startIP.To16()
			e6 := endIP.To16()
			if s6 == nil || e6 == nil {
				continue
			}
			sHi := binary.BigEndian.Uint64(s6[:8])
			sLo := binary.BigEndian.Uint64(s6[8:])
			eHi := binary.BigEndian.Uint64(e6[:8])
			eLo := binary.BigEndian.Uint64(e6[8:])
			if cmp128(sHi, sLo, eHi, eLo) > 0 {
				continue
			}
			rawV6 = append(rawV6, rawV6Interval{
				startHi:    sHi,
				startLo:    sLo,
				endHi:      eHi,
				endLo:      eLo,
				countryIdx: internCountry(cc),
				order:      uint32(len(rawV6)),
			})
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("scan ipv6 csv: %w", err)
		}
	}

	v4Flat := flattenV4Intervals(rawV4)
	v6Flat := flattenV6Intervals(rawV6)

	// Re-index country table alphabetically for deterministic output.
	sortedCountries := make([]string, len(countries))
	copy(sortedCountries, countries)
	sort.Strings(sortedCountries)

	remap := make([]uint16, len(countries))
	newIndex := make(map[string]uint16, len(sortedCountries))
	countrySet := make(map[string]struct{}, len(sortedCountries))
	for i, cc := range sortedCountries {
		newIndex[cc] = uint16(i)
		countrySet[cc] = struct{}{}
	}
	for oldIdx, cc := range countries {
		remap[oldIdx] = newIndex[cc]
	}
	for i := range v4Flat {
		v4Flat[i].countryIdx = remap[v4Flat[i].countryIdx]
	}
	for i := range v6Flat {
		v6Flat[i].countryIdx = remap[v6Flat[i].countryIdx]
	}

	return &Database{
		countries:  sortedCountries,
		countrySet: countrySet,
		v4:         v4Flat,
		v6:         v6Flat,
		builtAt:    builtAt,
		source:     source,
	}, nil
}

type rawV4Interval struct {
	start      uint32
	end        uint32
	countryIdx uint16
	order      uint32
}

type v4Event struct {
	coord uint32
	isEnd uint8 // 0 = start, 1 = end
	idx   uint32
}

type v4HeapItem struct {
	span       uint32
	order      uint32
	idx        uint32
	countryIdx uint16
}

type v4MinHeap []v4HeapItem

func (h v4MinHeap) Len() int { return len(h) }
func (h v4MinHeap) Less(i, j int) bool {
	if h[i].span != h[j].span {
		return h[i].span < h[j].span
	}
	return h[i].order < h[j].order
}
func (h v4MinHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *v4MinHeap) Push(x any)        { *h = append(*h, x.(v4HeapItem)) }
func (h *v4MinHeap) Pop() any          { old := *h; x := old[len(old)-1]; *h = old[:len(old)-1]; return x }

func flattenV4Intervals(intervals []rawV4Interval) []ipv4Range {
	if len(intervals) == 0 {
		return nil
	}

	events := make([]v4Event, 0, len(intervals)*2)
	for i, iv := range intervals {
		events = append(events,
			v4Event{coord: iv.start, isEnd: 0, idx: uint32(i)},
			v4Event{coord: iv.end, isEnd: 1, idx: uint32(i)},
		)
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].coord != events[j].coord {
			return events[i].coord < events[j].coord
		}
		if events[i].isEnd != events[j].isEnd {
			return events[i].isEnd < events[j].isEnd
		}
		return events[i].idx < events[j].idx
	})

	active := make([]bool, len(intervals))
	h := make(v4MinHeap, 0, 16)
	out := make([]ipv4Range, 0, len(intervals))

	emit := func(s, e uint32, cIdx uint16) {
		if s > e {
			return
		}
		if n := len(out); n > 0 && out[n-1].countryIdx == cIdx && out[n-1].end < ^uint32(0) && out[n-1].end+1 == s {
			out[n-1].end = e
			return
		}
		out = append(out, ipv4Range{start: s, end: e, countryIdx: cIdx})
	}

	topActive := func() (uint16, bool) {
		for len(h) > 0 {
			top := h[0]
			if active[top.idx] {
				return top.countryIdx, true
			}
			heap.Pop(&h)
		}
		return 0, false
	}

	var pos uint32
	exhausted := false

	for _, ev := range events {
		if ev.isEnd == 0 {
			if cIdx, ok := topActive(); ok && !exhausted && pos < ev.coord {
				emit(pos, ev.coord-1, cIdx)
			}
			pos = ev.coord
			exhausted = false
			active[ev.idx] = true
			iv := intervals[ev.idx]
			heap.Push(&h, v4HeapItem{
				span:       iv.end - iv.start,
				order:      iv.order,
				idx:        ev.idx,
				countryIdx: iv.countryIdx,
			})
		} else {
			if !exhausted && pos <= ev.coord {
				if cIdx, ok := topActive(); ok {
					emit(pos, ev.coord, cIdx)
				}
				if ev.coord == ^uint32(0) {
					exhausted = true
				} else {
					pos = ev.coord + 1
				}
			}
			active[ev.idx] = false
		}
	}

	return out
}

type rawV6Interval struct {
	startHi, startLo uint64
	endHi, endLo     uint64
	countryIdx       uint16
	order            uint32
}

type v6Event struct {
	hi, lo uint64
	isEnd  uint8
	idx    uint32
}

type v6HeapItem struct {
	spanHi, spanLo uint64
	order          uint32
	idx            uint32
	countryIdx     uint16
}

type v6MinHeap []v6HeapItem

func (h v6MinHeap) Len() int { return len(h) }
func (h v6MinHeap) Less(i, j int) bool {
	if c := cmp128(h[i].spanHi, h[i].spanLo, h[j].spanHi, h[j].spanLo); c != 0 {
		return c < 0
	}
	return h[i].order < h[j].order
}
func (h v6MinHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *v6MinHeap) Push(x any)    { *h = append(*h, x.(v6HeapItem)) }
func (h *v6MinHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

func dec128(hi, lo uint64) (uint64, uint64) {
	if lo > 0 {
		return hi, lo - 1
	}
	return hi - 1, ^uint64(0)
}

func inc128(hi, lo uint64) (uint64, uint64, bool) {
	if lo < ^uint64(0) {
		return hi, lo + 1, true
	}
	if hi < ^uint64(0) {
		return hi + 1, 0, true
	}
	return hi, lo, false
}

func flattenV6Intervals(intervals []rawV6Interval) []ipv6Range {
	if len(intervals) == 0 {
		return nil
	}

	events := make([]v6Event, 0, len(intervals)*2)
	for i, iv := range intervals {
		events = append(events,
			v6Event{hi: iv.startHi, lo: iv.startLo, isEnd: 0, idx: uint32(i)},
			v6Event{hi: iv.endHi, lo: iv.endLo, isEnd: 1, idx: uint32(i)},
		)
	}
	sort.Slice(events, func(i, j int) bool {
		if c := cmp128(events[i].hi, events[i].lo, events[j].hi, events[j].lo); c != 0 {
			return c < 0
		}
		if events[i].isEnd != events[j].isEnd {
			return events[i].isEnd < events[j].isEnd
		}
		return events[i].idx < events[j].idx
	})

	active := make([]bool, len(intervals))
	h := make(v6MinHeap, 0, 16)
	out := make([]ipv6Range, 0, len(intervals))

	emit := func(sHi, sLo, eHi, eLo uint64, cIdx uint16) {
		if cmp128(sHi, sLo, eHi, eLo) > 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].countryIdx == cIdx {
			nextHi, nextLo, ok := inc128(out[n-1].endHi, out[n-1].endLo)
			if ok && nextHi == sHi && nextLo == sLo {
				out[n-1].endHi = eHi
				out[n-1].endLo = eLo
				return
			}
		}
		out = append(out, ipv6Range{
			startHi:    sHi,
			startLo:    sLo,
			endHi:      eHi,
			endLo:      eLo,
			countryIdx: cIdx,
		})
	}

	topActive := func() (uint16, bool) {
		for len(h) > 0 {
			top := h[0]
			if active[top.idx] {
				return top.countryIdx, true
			}
			heap.Pop(&h)
		}
		return 0, false
	}

	var posHi, posLo uint64
	exhausted := false

	for _, ev := range events {
		if ev.isEnd == 0 {
			if cIdx, ok := topActive(); ok && !exhausted && cmp128(posHi, posLo, ev.hi, ev.lo) < 0 {
				eHi, eLo := dec128(ev.hi, ev.lo)
				emit(posHi, posLo, eHi, eLo, cIdx)
			}
			posHi, posLo = ev.hi, ev.lo
			exhausted = false
			active[ev.idx] = true
			iv := intervals[ev.idx]
			spanHi, spanLo, _ := sub128(iv.endHi, iv.endLo, iv.startHi, iv.startLo)
			heap.Push(&h, v6HeapItem{
				spanHi:     spanHi,
				spanLo:     spanLo,
				order:      iv.order,
				idx:        ev.idx,
				countryIdx: iv.countryIdx,
			})
		} else {
			if !exhausted && cmp128(posHi, posLo, ev.hi, ev.lo) <= 0 {
				if cIdx, ok := topActive(); ok {
					emit(posHi, posLo, ev.hi, ev.lo, cIdx)
				}
				nextHi, nextLo, ok := inc128(ev.hi, ev.lo)
				if !ok {
					exhausted = true
				} else {
					posHi, posLo = nextHi, nextLo
				}
			}
			active[ev.idx] = false
		}
	}

	return out
}

// DownloadAndCompile fetches the latest upstream IPv4 and IPv6 country CSV files,
// compiles them into a validated Database, and encodes the compressed binary blob.
func DownloadAndCompile(ctx context.Context) (*Database, []byte, error) {
	return DownloadAndCompileWithClient(ctx, nil)
}

// DownloadAndCompileWithClient fetches upstream GeoIP CSV files using client (or a default client if nil).
func DownloadAndCompileWithClient(ctx context.Context, client *http.Client) (*Database, []byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
	}

	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}

	fetchStream := func(url string) (io.ReadCloser, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Ducke-GeoIP/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
		}
		return resp.Body, nil
	}

	v4Body, err := fetchStream(IPv4CSVURL)
	if err != nil {
		return nil, nil, fmt.Errorf("download ipv4 geoip csv: %w", err)
	}
	defer v4Body.Close()

	v6Body, err := fetchStream(IPv6CSVURL)
	if err != nil {
		return nil, nil, fmt.Errorf("download ipv6 geoip csv: %w", err)
	}
	defer v6Body.Close()

	db, err := CompileFromCSVs(v4Body, v6Body, DefaultSourceName, time.Now().Unix())
	if err != nil {
		return nil, nil, err
	}
	if len(db.v4) < 10000 || len(db.v6) < 1000 {
		return nil, nil, fmt.Errorf("compiled database suspiciously small (v4=%d, v6=%d)", len(db.v4), len(db.v6))
	}

	blob, err := EncodeBinary(db)
	if err != nil {
		return nil, nil, fmt.Errorf("encode compiled database: %w", err)
	}
	return db, blob, nil
}

// UpdateDatabaseOnDisk downloads the latest GeoIP database, compiles it, and writes it
// atomically to <appDataDir>/geoip/geoip.bin.gz.
func UpdateDatabaseOnDisk(ctx context.Context, appDataDir string) (*Database, error) {
	return UpdateDatabaseOnDiskWithClient(ctx, appDataDir, nil)
}

// UpdateDatabaseOnDiskWithClient downloads using client (or default if nil) and persists the GeoIP database.
func UpdateDatabaseOnDiskWithClient(ctx context.Context, appDataDir string, client *http.Client) (*Database, error) {
	if strings.TrimSpace(appDataDir) == "" {
		return nil, errors.New("empty appDataDir")
	}
	db, blob, err := DownloadAndCompileWithClient(ctx, client)
	if err != nil {
		return nil, err
	}

	geoDir := filepath.Join(appDataDir, "geoip")
	if err := os.MkdirAll(geoDir, 0755); err != nil {
		return nil, fmt.Errorf("create geoip dir: %w", err)
	}

	targetPath := filepath.Join(geoDir, "geoip.bin.gz")
	tmpPath := targetPath + ".tmp"
	if err := os.WriteFile(tmpPath, blob, 0644); err != nil {
		return nil, fmt.Errorf("write temp geoip file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("commit geoip file: %w", err)
	}
	return db, nil
}
