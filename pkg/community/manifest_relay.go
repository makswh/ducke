package community

import (
	"errors"
	"sync"
	"time"
)

type manifestChunkAssembly struct {
	chunks     [][]byte
	received   int
	totalBytes int
	compressed bool
	createdAt  time.Time
}

// manifestRelay owns concurrent send deduplication and chunked manifest reassembly
// for a single protocol domain (e.g. room shares or chat files).
type manifestRelay struct {
	sendMu  sync.Mutex
	sending map[string]time.Time

	asmMu      sync.Mutex
	assemblies map[string]*manifestChunkAssembly
}

func newManifestRelay() *manifestRelay {
	return &manifestRelay{
		sending:    make(map[string]time.Time),
		assemblies: make(map[string]*manifestChunkAssembly),
	}
}

// TryAcquireSend reserves key for ttl. Returns false if an active send exists.
func (r *manifestRelay) TryAcquireSend(key string, ttl time.Duration) bool {
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	if r.sending == nil {
		r.sending = make(map[string]time.Time)
	}
	if startedAt, active := r.sending[key]; active && time.Since(startedAt) < ttl {
		return false
	}
	r.sending[key] = time.Now()
	return true
}

// ReleaseSend releases a previously acquired send reservation.
func (r *manifestRelay) ReleaseSend(key string) {
	r.sendMu.Lock()
	delete(r.sending, key)
	r.sendMu.Unlock()
}

// AddChunk records a manifest chunk and returns the joined payload once all chunks arrive.
// added is true if this chunk index was newly inserted (not a duplicate).
func (r *manifestRelay) AddChunk(
	key string,
	total, idx int,
	chunk []byte,
	compressed bool,
	maxBytes int,
	maxAge time.Duration,
) (assembled []byte, wasCompressed bool, added bool, complete bool, err error) {
	if total <= 0 || idx < 0 || idx >= total {
		return nil, false, false, false, errors.New("chunk index out of bounds")
	}
	now := time.Now()

	r.asmMu.Lock()
	defer r.asmMu.Unlock()
	if r.assemblies == nil {
		r.assemblies = make(map[string]*manifestChunkAssembly)
	}
	if maxAge > 0 {
		for k, a := range r.assemblies {
			if now.Sub(a.createdAt) > maxAge {
				delete(r.assemblies, k)
			}
		}
	}
	asm := r.assemblies[key]
	if asm == nil || len(asm.chunks) != total {
		asm = &manifestChunkAssembly{
			chunks:     make([][]byte, total),
			compressed: compressed,
			createdAt:  now,
		}
		r.assemblies[key] = asm
	}
	if asm.chunks[idx] == nil {
		if maxBytes > 0 && asm.totalBytes+len(chunk) > maxBytes {
			delete(r.assemblies, key)
			return nil, false, false, false, errors.New("manifest assembly exceeded size limit")
		}
		cp := make([]byte, len(chunk))
		copy(cp, chunk)
		asm.chunks[idx] = cp
		asm.received++
		asm.totalBytes += len(cp)
		added = true
	}
	if asm.received < total {
		return nil, asm.compressed, added, false, nil
	}
	joined := make([]byte, 0, asm.totalBytes)
	for _, c := range asm.chunks {
		joined = append(joined, c...)
	}
	wasCompressed = asm.compressed
	delete(r.assemblies, key)
	return joined, wasCompressed, added, true, nil
}
