package community

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

// One signed bitmap per seeder, recipient and 4096-piece window. Replays
// cannot enlarge coverage, even when two peers serve the same piece.
const receiptWindow = 4096

type deliveryReceipt struct {
	Room, Share, Hash, To string
	From                  []byte
	Window                int
	Bits                  []byte
	Revision              int64
	Signature             []byte
}

func qJSON(v any) string          { b, _ := json.Marshal(v); return string(b) }
func qKey(parts ...string) string { return qJSON(parts) }
func (r deliveryReceipt) bytes() []byte {
	r.Signature = nil
	return []byte("ducke/receipt/1\n" + qJSON(r))
}
func (r deliveryReceipt) key() string {
	return qKey(r.Share, r.Hash, r.To, signalproto.DerivePeerID(r.From), fmt.Sprint(r.Window))
}
func (r deliveryReceipt) valid() bool {
	return len(r.From) == ed25519.PublicKeySize && r.To != signalproto.DerivePeerID(r.From) && r.Revision > 0 && r.Revision <= receiptWindow && r.Window >= 0 && r.Window < 1<<18 && len(r.Bits) == receiptWindow/8 && ed25519.Verify(r.From, r.bytes(), r.Signature)
}
func (r *deliveryReceipt) add(id *crypto.Identity, i int) bool {
	if i < 0 || i/receiptWindow != r.Window {
		return false
	}
	if r.Bits == nil {
		r.Bits = make([]byte, receiptWindow/8)
	}
	p, mask := (i%receiptWindow)/8, byte(1<<(i%8))
	if r.Bits[p]&mask != 0 {
		return false
	}
	r.Bits[p] |= mask
	r.Revision++
	r.From = id.SignPub
	r.Signature = ed25519.Sign(id.SignPriv, r.bytes())
	return true
}

type qualityState struct {
	qWrite     sync.Mutex
	qCounts    map[string]int
	qTransfer  sync.Mutex
	qSync      sync.Mutex
	qRefresh   map[string]bool
	qFragments map[string]*qualityFragment
}

func (s *CommunityService) delivered(peer string, m *SharedFolderManifest, i int) {
	if m == nil || m.RoomID == "" || i < 0 || i >= m.PieceCount {
		return
	}
	s.qTransfer.Lock()
	defer s.qTransfer.Unlock()
	r := deliveryReceipt{Room: m.RoomID, Share: m.ShareID, Hash: m.ManifestHash, To: peer, From: s.id.SignPub, Window: i / receiptWindow}
	key := r.key()
	if raw := s.db.QualityItem(s.id.PeerID, m.RoomID, "sent", key); raw != "" {
		if json.Unmarshal([]byte(raw), &r) != nil || !r.valid() {
			return
		}
	}
	if r.add(s.id, i) {
		if _, err := s.db.SaveQuality(s.id.PeerID, database.QualityRow{Room: m.RoomID, Kind: "sent", Key: key, Revision: r.Revision, Payload: qJSON(r)}); err != nil {
			return
		}
	}
	s.qSend(peer, m.RoomID, qualityPacket{Receipt: &r})
}
func (s *CommunityService) acceptReceipt(peer, room string, r deliveryReceipt) {
	if r.Room != room || r.To != s.id.PeerID || !r.valid() || signalproto.DerivePeerID(r.From) != peer {
		return
	}
	rec, _ := s.db.GetCommunityShare(r.Share)
	if rec == nil || rec.RoomID != room || rec.ManifestHash != r.Hash {
		return
	}
	changed, _ := s.db.SaveQuality(r.To, database.QualityRow{Room: room, Kind: "receipt", Key: r.key(), Revision: r.Revision, Payload: qJSON(r)})
	if changed && s.emit != nil && s.db.QualityItem(r.To, room, "verified", qKey(r.Share, r.Hash)) != "" {
		s.emit("community:quality:updated", room)
	}
}
func (s *CommunityService) verifiedDownload(m *SharedFolderManifest) error {
	// A manual source change can leave most of the receipts in the first
	// room. Reuse verified bytes only for publications we actually used.
	others, err := s.db.GetSharesByManifestHash(m.ManifestHash)
	if err != nil {
		return err
	}
	for _, rec := range others {
		if rec.ShareID == m.ShareID {
			continue
		}
		var prior SharedFolderManifest
		if json.Unmarshal([]byte(rec.ManifestJSON), &prior) != nil || prior.ManifestHash != m.ManifestHash || prior.TotalBytes != m.TotalBytes || prior.ShareID != rec.ShareID || prior.RoomID != rec.RoomID {
			continue
		}
		rows, err := s.db.QualityRows(s.id.PeerID, prior.RoomID, "receipt")
		if err != nil {
			return err
		}
		for _, row := range rows {
			var proof deliveryReceipt
			if json.Unmarshal([]byte(row.Payload), &proof) != nil || proof.Share != prior.ShareID || proof.Hash != m.ManifestHash || proof.To != s.id.PeerID || !proof.valid() {
				continue
			}
			prior.Files = m.Files
			prior.PieceHashes = m.PieceHashes
			if VerifyShareManifest(&prior, true) == nil {
				if _, err = s.db.SaveQuality(s.id.PeerID, database.QualityRow{Room: prior.RoomID, Kind: "verified", Key: qKey(prior.ShareID, prior.ManifestHash), Revision: 1, Payload: qJSON(prior)}); err != nil {
					return err
				}
			}
			break
		}
	}
	_, err = s.db.SaveQuality(s.id.PeerID, database.QualityRow{Room: m.RoomID, Kind: "verified", Key: qKey(m.ShareID, m.ManifestHash), Revision: 1, Payload: qJSON(m)})
	if err == nil && s.emit != nil {
		s.emit("community:quality:updated", m.RoomID)
	}
	return err
}

type byteSpan struct{ start, end int64 }

func unionSize(spans []byteSpan) int64 {
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var end, total int64
	for _, p := range spans {
		if p.end > end {
			total += p.end - max(p.start, end)
			end = p.end
		}
	}
	return total
}
func enough(n, total int64) bool { return total > 0 && n >= total-total/5 }
func proofCoverage(m *SharedFolderManifest, who string, proof []deliveryReceipt, history map[string]*SharedFolderManifest) int64 {
	if m == nil || m.TotalBytes <= 0 || m.PieceSize <= 0 {
		return 0
	}
	var spans []byteSpan
	seen := map[string]bool{}
	mappings := map[string][]byteSpan{}
	for _, r := range proof {
		if r.Room != m.RoomID || r.Share != m.ShareID || r.To != who || !r.valid() || seen[r.key()] {
			continue
		}
		seen[r.key()] = true
		src := m
		if r.Hash != m.ManifestHash {
			src = history[r.Hash]
			if src == nil || src.RoomID != m.RoomID || src.ShareID != m.ShareID || src.OwnerPeerID != m.OwnerPeerID || src.UpdatedAt > m.UpdatedAt || src.PieceSize <= 0 {
				continue
			}
			if _, ok := mappings[r.Hash]; !ok {
				// A file can move in the manifest. Match each occurrence once, never
				// multiply one receipt across repeated copies of the same file.
				byFile := map[string][]int64{}
				var pos int64
				for _, f := range m.Files {
					k := fmt.Sprint(f.Size, ":", f.BLAKE3)
					byFile[k] = append(byFile[k], pos)
					pos += f.Size
				}
				var parts []byteSpan
				for _, f := range src.Files {
					k := fmt.Sprint(f.Size, ":", f.BLAKE3)
					offset := int64(-1)
					if a := byFile[k]; len(a) > 0 && strings.TrimSpace(f.BLAKE3) != "" {
						offset = a[0]
						byFile[k] = a[1:]
					}
					parts = append(parts, byteSpan{offset, f.Size})
				}
				mappings[r.Hash] = parts
			}
		}
		for j, b := range r.Bits {
			if b == 0 {
				continue
			}
			for k := 0; k < 8; k++ {
				if b&(1<<k) == 0 {
					continue
				}
				idx := r.Window*receiptWindow + j*8 + k
				if idx >= src.PieceCount {
					continue
				}
				start := int64(idx) * src.PieceSize
				end := min(src.TotalBytes, start+src.PieceSize)
				if start < 0 || start >= end {
					continue
				}
				if src == m {
					spans = append(spans, byteSpan{start, end})
					continue
				}
				var pos int64
				for _, f := range mappings[r.Hash] {
					if pos >= end {
						break
					}
					if f.start >= 0 && pos+f.end > start {
						spans = append(spans, byteSpan{f.start + max(int64(0), start-pos), f.start + min(f.end, end-pos)})
					}
					pos += f.end
				}
			}
		}
	}
	return unionSize(spans)
}
