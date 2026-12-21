package geoip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
)

const (
	binaryMagic   = "DUCKGEO1"
	binaryVersion = uint32(1)
)

func add128(aHi, aLo, bHi, bLo uint64) (hi, lo uint64, carry uint64) {
	var c uint64
	lo, c = bits.Add64(aLo, bLo, 0)
	hi, carry = bits.Add64(aHi, bHi, c)
	return hi, lo, carry
}

func sub128(aHi, aLo, bHi, bLo uint64) (hi, lo uint64, borrow uint64) {
	var b uint64
	lo, b = bits.Sub64(aLo, bLo, 0)
	hi, borrow = bits.Sub64(aHi, bHi, b)
	return hi, lo, borrow
}

// EncodeBinary serializes db into a compact gzip-compressed binary representation.
func EncodeBinary(db *Database) ([]byte, error) {
	if db == nil {
		return nil, errors.New("nil geoip database")
	}
	if len(db.countries) > 65535 {
		return nil, fmt.Errorf("too many countries: %d", len(db.countries))
	}

	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	bw := bufio.NewWriterSize(gw, 64*1024)

	var scratch [binary.MaxVarintLen64]byte
	writeUvarint := func(v uint64) error {
		n := binary.PutUvarint(scratch[:], v)
		_, wErr := bw.Write(scratch[:n])
		return wErr
	}

	// Header
	if _, err := bw.WriteString(binaryMagic); err != nil {
		return nil, err
	}
	if err := binary.Write(bw, binary.LittleEndian, binaryVersion); err != nil {
		return nil, err
	}
	if err := binary.Write(bw, binary.LittleEndian, db.builtAt); err != nil {
		return nil, err
	}

	srcBytes := []byte(db.source)
	if err := writeUvarint(uint64(len(srcBytes))); err != nil {
		return nil, err
	}
	if _, err := bw.Write(srcBytes); err != nil {
		return nil, err
	}

	// Country table
	if err := binary.Write(bw, binary.LittleEndian, uint16(len(db.countries))); err != nil {
		return nil, err
	}
	for _, cc := range db.countries {
		if len(cc) != 2 {
			return nil, fmt.Errorf("invalid country code %q", cc)
		}
		if _, err := bw.WriteString(cc); err != nil {
			return nil, err
		}
	}

	// IPv4 ranges (delta-encoded)
	if err := writeUvarint(uint64(len(db.v4))); err != nil {
		return nil, err
	}
	var prevEnd4 uint32
	for i, r := range db.v4 {
		if r.start > r.end {
			return nil, fmt.Errorf("unsorted ipv4 range at %d", i)
		}
		if i > 0 && r.start <= prevEnd4 {
			return nil, fmt.Errorf("overlapping ipv4 range at %d", i)
		}
		if int(r.countryIdx) >= len(db.countries) {
			return nil, fmt.Errorf("invalid ipv4 country index at %d", i)
		}
		gap := r.start - prevEnd4
		span := r.end - r.start
		if err := writeUvarint(uint64(gap)); err != nil {
			return nil, err
		}
		if err := writeUvarint(uint64(span)); err != nil {
			return nil, err
		}
		if err := writeUvarint(uint64(r.countryIdx)); err != nil {
			return nil, err
		}
		prevEnd4 = r.end
	}

	// IPv6 ranges (128-bit delta-encoded)
	if err := writeUvarint(uint64(len(db.v6))); err != nil {
		return nil, err
	}
	var prevEnd6Hi, prevEnd6Lo uint64
	for i, r := range db.v6 {
		if cmp128(r.startHi, r.startLo, r.endHi, r.endLo) > 0 {
			return nil, fmt.Errorf("unsorted ipv6 range at %d", i)
		}
		if i > 0 && cmp128(r.startHi, r.startLo, prevEnd6Hi, prevEnd6Lo) <= 0 {
			return nil, fmt.Errorf("overlapping ipv6 range at %d", i)
		}
		if int(r.countryIdx) >= len(db.countries) {
			return nil, fmt.Errorf("invalid ipv6 country index at %d", i)
		}
		gapHi, gapLo, borrow := sub128(r.startHi, r.startLo, prevEnd6Hi, prevEnd6Lo)
		if borrow != 0 {
			return nil, fmt.Errorf("negative ipv6 delta at %d", i)
		}
		spanHi, spanLo, borrow2 := sub128(r.endHi, r.endLo, r.startHi, r.startLo)
		if borrow2 != 0 {
			return nil, fmt.Errorf("negative ipv6 span at %d", i)
		}
		if err := writeUvarint(gapHi); err != nil {
			return nil, err
		}
		if err := writeUvarint(gapLo); err != nil {
			return nil, err
		}
		if err := writeUvarint(spanHi); err != nil {
			return nil, err
		}
		if err := writeUvarint(spanLo); err != nil {
			return nil, err
		}
		if err := writeUvarint(uint64(r.countryIdx)); err != nil {
			return nil, err
		}
		prevEnd6Hi, prevEnd6Lo = r.endHi, r.endLo
	}

	if err := bw.Flush(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodeBinary parses a gzip-compressed binary GeoIP database and verifies structural invariants.
func DecodeBinary(gzData []byte) (*Database, error) {
	if len(gzData) == 0 {
		return nil, errors.New("empty geoip binary data")
	}

	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("gzip open failed: %w", err)
	}
	defer gr.Close()

	br := bufio.NewReaderSize(gr, 64*1024)

	magic := make([]byte, len(binaryMagic))
	if _, err := io.ReadFull(br, magic); err != nil {
		return nil, fmt.Errorf("read magic: %w", err)
	}
	if string(magic) != binaryMagic {
		return nil, fmt.Errorf("invalid geoip magic %q", string(magic))
	}

	var version uint32
	if err := binary.Read(br, binary.LittleEndian, &version); err != nil {
		return nil, fmt.Errorf("read version: %w", err)
	}
	if version != binaryVersion {
		return nil, fmt.Errorf("unsupported geoip version %d", version)
	}

	var builtAt int64
	if err := binary.Read(br, binary.LittleEndian, &builtAt); err != nil {
		return nil, fmt.Errorf("read builtAt: %w", err)
	}

	srcLen, err := binary.ReadUvarint(br)
	if err != nil {
		return nil, fmt.Errorf("read source len: %w", err)
	}
	if srcLen > 4096 {
		return nil, fmt.Errorf("invalid source len: %d", srcLen)
	}
	srcBuf := make([]byte, srcLen)
	if _, err := io.ReadFull(br, srcBuf); err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}

	var countryCount uint16
	if err := binary.Read(br, binary.LittleEndian, &countryCount); err != nil {
		return nil, fmt.Errorf("read country count: %w", err)
	}
	if countryCount > 1024 {
		return nil, fmt.Errorf("unreasonable country count: %d", countryCount)
	}

	countries := make([]string, countryCount)
	countrySet := make(map[string]struct{}, countryCount)
	var ccBuf [2]byte
	for i := 0; i < int(countryCount); i++ {
		if _, err := io.ReadFull(br, ccBuf[:]); err != nil {
			return nil, fmt.Errorf("read country %d: %w", i, err)
		}
		if !isValidCountryCodeBytes(ccBuf[0], ccBuf[1]) {
			return nil, fmt.Errorf("invalid country code %q", string(ccBuf[:]))
		}
		cc := string(ccBuf[:])
		countries[i] = cc
		countrySet[cc] = struct{}{}
	}

	v4Count, err := binary.ReadUvarint(br)
	if err != nil {
		return nil, fmt.Errorf("read v4 count: %w", err)
	}
	if v4Count > 5_000_000 {
		return nil, fmt.Errorf("unreasonable v4 count: %d", v4Count)
	}
	v4 := make([]ipv4Range, v4Count)
	var prevEnd4 uint32
	for i := uint64(0); i < v4Count; i++ {
		gap, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v4 gap %d: %w", i, err)
		}
		span, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v4 span %d: %w", i, err)
		}
		cIdx, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v4 country %d: %w", i, err)
		}
		if cIdx >= uint64(countryCount) {
			return nil, fmt.Errorf("v4 country index out of bounds at %d", i)
		}
		if i > 0 && gap == 0 {
			return nil, fmt.Errorf("v4 overlapping range at %d", i)
		}
		if gap > uint64(^uint32(0)-prevEnd4) {
			return nil, fmt.Errorf("v4 start overflow at %d", i)
		}
		start := prevEnd4 + uint32(gap)
		if span > uint64(^uint32(0)-start) {
			return nil, fmt.Errorf("v4 end overflow at %d", i)
		}
		end := start + uint32(span)
		v4[i] = ipv4Range{start: start, end: end, countryIdx: uint16(cIdx)}
		prevEnd4 = end
	}

	v6Count, err := binary.ReadUvarint(br)
	if err != nil {
		return nil, fmt.Errorf("read v6 count: %w", err)
	}
	if v6Count > 5_000_000 {
		return nil, fmt.Errorf("unreasonable v6 count: %d", v6Count)
	}
	v6 := make([]ipv6Range, v6Count)
	var prevEnd6Hi, prevEnd6Lo uint64
	for i := uint64(0); i < v6Count; i++ {
		gapHi, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v6 gapHi %d: %w", i, err)
		}
		gapLo, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v6 gapLo %d: %w", i, err)
		}
		spanHi, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v6 spanHi %d: %w", i, err)
		}
		spanLo, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v6 spanLo %d: %w", i, err)
		}
		cIdx, err := binary.ReadUvarint(br)
		if err != nil {
			return nil, fmt.Errorf("read v6 country %d: %w", i, err)
		}
		if cIdx >= uint64(countryCount) {
			return nil, fmt.Errorf("v6 country index out of bounds at %d", i)
		}
		if i > 0 && gapHi == 0 && gapLo == 0 {
			return nil, fmt.Errorf("v6 overlapping range at %d", i)
		}
		startHi, startLo, carry1 := add128(prevEnd6Hi, prevEnd6Lo, gapHi, gapLo)
		if carry1 != 0 {
			return nil, fmt.Errorf("v6 start overflow at %d", i)
		}
		endHi, endLo, carry2 := add128(startHi, startLo, spanHi, spanLo)
		if carry2 != 0 {
			return nil, fmt.Errorf("v6 end overflow at %d", i)
		}
		v6[i] = ipv6Range{
			startHi:    startHi,
			startLo:    startLo,
			endHi:      endHi,
			endLo:      endLo,
			countryIdx: uint16(cIdx),
		}
		prevEnd6Hi, prevEnd6Lo = endHi, endLo
	}

	return &Database{
		countries:  countries,
		countrySet: countrySet,
		v4:         v4,
		v6:         v6,
		builtAt:    builtAt,
		source:     string(srcBuf),
	}, nil
}
