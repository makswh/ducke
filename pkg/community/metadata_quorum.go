package community

import (
	"encoding/json"
	"slices"
	"sync"
	"time"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
)

const (
	maxQuorumEntries      = 2000
	quorumEntryTTL        = 15 * time.Minute
	maxMetaReqsPerMin     = 60
	maxSteamImgReqsPerMin = 120
)

type peerTrustInfo struct {
	Eligible    bool
	Source      string // "p2p_mod" | "p2p_member"
	TrustRank   int    // database.TrustRankP2PMod (60) | database.TrustRankP2PMember (30)
	NeedsQuorum bool
	RoomID      string
}

// evaluatePeerTrust computes the highest metadata trust level for peerID across eligible shared rooms.
func (s *CommunityService) evaluatePeerTrust(peerID string) peerTrustInfo {
	if s == nil || s.db == nil || peerID == "" || (s.id != nil && peerID == s.id.PeerID) {
		return peerTrustInfo{}
	}
	cfg := s.cfg.GetSettings().MetadataP2P
	if !cfg.Enabled {
		return peerTrustInfo{}
	}

	rooms, err := s.db.GetCommunityRooms()
	if err != nil || len(rooms) == 0 {
		return peerTrustInfo{}
	}

	var best peerTrustInfo
	for _, r := range rooms {
		if s.mesh != nil && !s.mesh.IsPeerInRendezvous(peerID, r.RendezvousID) {
			continue
		}
		var m crypto.RoomManifest
		if json.Unmarshal([]byte(r.ManifestJSON), &m) != nil {
			continue
		}
		if m.IsBanned(peerID) {
			continue
		}

		// Apply trust mode scope
		switch cfg.TrustMode {
		case "selected_rooms":
			if !slices.Contains(cfg.TrustedRoomIDs, r.RoomID) {
				continue
			}
		case "moderators_only":
			if !m.IsModerator(peerID) {
				continue
			}
		}

		isMod := m.IsModerator(peerID)
		var cand peerTrustInfo
		if isMod {
			cand = peerTrustInfo{
				Eligible:    true,
				Source:      "p2p_mod",
				TrustRank:   database.TrustRankP2PMod,
				NeedsQuorum: false,
				RoomID:      r.RoomID,
			}
		} else if !r.IsPublic {
			cand = peerTrustInfo{
				Eligible:    true,
				Source:      "p2p_member",
				TrustRank:   database.TrustRankP2PMember,
				NeedsQuorum: false,
				RoomID:      r.RoomID,
			}
		} else {
			cand = peerTrustInfo{
				Eligible:    true,
				Source:      "p2p_member",
				TrustRank:   database.TrustRankP2PMember,
				NeedsQuorum: true,
				RoomID:      r.RoomID,
			}
		}

		if !best.Eligible ||
			cand.TrustRank > best.TrustRank ||
			(cand.TrustRank == best.TrustRank && best.NeedsQuorum && !cand.NeedsQuorum) {
			best = cand
		}
	}
	return best
}

type quorumBucket struct {
	createdAt time.Time
	votes     map[string]map[string]struct{} // fingerprint -> set of peerIDs
	payloads  map[string]any                 // fingerprint -> sanitized payload
}

// QuorumCollector accumulates peer votes per item key until a required number of distinct peers agree on a fingerprint.
type QuorumCollector struct {
	mu      sync.Mutex
	entries map[string]*quorumBucket
}

func newQuorumCollector() *QuorumCollector {
	return &QuorumCollector{
		entries: make(map[string]*quorumBucket),
	}
}

func (q *QuorumCollector) evictLocked(now time.Time) {
	for k, b := range q.entries {
		if now.Sub(b.createdAt) > quorumEntryTTL {
			delete(q.entries, k)
		}
	}
	if len(q.entries) >= maxQuorumEntries {
		removed := 0
		target := maxQuorumEntries / 5
		if target < 1 {
			target = 1
		}
		for k := range q.entries {
			delete(q.entries, k)
			removed++
			if removed >= target {
				break
			}
		}
	}
}

// Vote registers peerID's vote for fingerprint on key. Returns (true, acceptedPayload) once required distinct peers agree.
func (q *QuorumCollector) Vote(key, fingerprint, peerID string, payload any, required int) (bool, any) {
	if key == "" || fingerprint == "" || peerID == "" {
		return false, nil
	}
	if required < 2 {
		required = 2
	}
	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	q.evictLocked(now)
	b := q.entries[key]
	if b == nil {
		b = &quorumBucket{
			createdAt: now,
			votes:     make(map[string]map[string]struct{}),
			payloads:  make(map[string]any),
		}
		q.entries[key] = b
	}
	// Ensure a peer cannot vote for multiple conflicting fingerprints on the same key.
	for fp, voters := range b.votes {
		if fp != fingerprint {
			delete(voters, peerID)
			if len(voters) == 0 {
				delete(b.votes, fp)
				delete(b.payloads, fp)
			}
		}
	}
	voters := b.votes[fingerprint]
	if voters == nil {
		voters = make(map[string]struct{})
		b.votes[fingerprint] = voters
	}
	voters[peerID] = struct{}{}
	if _, exists := b.payloads[fingerprint]; !exists && payload != nil {
		b.payloads[fingerprint] = payload
	}
	if len(voters) >= required {
		accepted := b.payloads[fingerprint]
		delete(q.entries, key)
		return true, accepted
	}
	return false, nil
}

// PurgePeer removes all pending quorum votes submitted by a banned peer.
func (q *QuorumCollector) PurgePeer(peerID string) {
	if peerID == "" {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for key, b := range q.entries {
		for fp, voters := range b.votes {
			delete(voters, peerID)
			if len(voters) == 0 {
				delete(b.votes, fp)
				delete(b.payloads, fp)
			}
		}
		if len(b.votes) == 0 {
			delete(q.entries, key)
		}
	}
}

// PendingCount returns the number of items awaiting public-room quorum confirmation.
func (q *QuorumCollector) PendingCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.entries)
}

type metaRateLimiter struct {
	mu       sync.Mutex
	metaReqs map[string][]time.Time
	imgReqs  map[string][]time.Time
}

func newMetaRateLimiter() *metaRateLimiter {
	return &metaRateLimiter{
		metaReqs: make(map[string][]time.Time),
		imgReqs:  make(map[string][]time.Time),
	}
}

func allowSliding(m map[string][]time.Time, peerID string, limit int) bool {
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	hist := m[peerID]
	kept := hist[:0]
	for _, ts := range hist {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		m[peerID] = kept
		return false
	}
	kept = append(kept, now)
	m[peerID] = kept
	return true
}

func (r *metaRateLimiter) AllowMeta(peerID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return allowSliding(r.metaReqs, peerID, maxMetaReqsPerMin)
}

func (r *metaRateLimiter) AllowImage(peerID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return allowSliding(r.imgReqs, peerID, maxSteamImgReqsPerMin)
}

func (s *CommunityService) metadataQuorumThreshold() int {
	if s == nil || s.cfg == nil {
		return 2
	}
	q := s.cfg.GetSettings().MetadataP2P.PublicQuorum
	if q < 2 {
		return 2
	}
	return q
}

func (s *CommunityService) eligibleOnlineMetadataPeers() (immediate []string, quorumOnly []string) {
	if s == nil || s.db == nil || s.mesh == nil {
		return nil, nil
	}
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return nil, nil
	}
	seen := make(map[string]struct{})
	for _, r := range rooms {
		for _, peerID := range s.mesh.ConnectedRoomPeers(r.RendezvousID) {
			if _, ok := seen[peerID]; ok {
				continue
			}
			seen[peerID] = struct{}{}
			trust := s.evaluatePeerTrust(peerID)
			if !trust.Eligible {
				continue
			}
			if trust.NeedsQuorum {
				quorumOnly = append(quorumOnly, peerID)
			} else {
				immediate = append(immediate, peerID)
			}
		}
	}
	return immediate, quorumOnly
}

// OnlineEligibleMetadataPeers returns count of currently connected peers eligible for metadata exchange.
func (s *CommunityService) OnlineEligibleMetadataPeers() int {
	imm, quo := s.eligibleOnlineMetadataPeers()
	return len(imm) + len(quo)
}

// Helper for tests to check policy evaluation.
func _() {
	var _ config.MetadataP2PSettings
}
