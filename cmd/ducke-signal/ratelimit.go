package main

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type limiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// KeyedRateLimiter manages per-key token-bucket rate limiters with automatic cleanup.
type KeyedRateLimiter struct {
	mu      sync.Mutex
	rate    rate.Limit
	burst   int
	entries map[string]*limiterEntry
	ttl     time.Duration
}

// NewKeyedRateLimiter creates a rate limiter enforcing r events/sec with burst b per key.
func NewKeyedRateLimiter(r rate.Limit, b int, ttl time.Duration) *KeyedRateLimiter {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &KeyedRateLimiter{
		rate:    r,
		burst:   b,
		entries: make(map[string]*limiterEntry),
		ttl:     ttl,
	}
}

// Allow reports whether key is allowed to perform an action right now.
func (rl *KeyedRateLimiter) Allow(key string) bool {
	if key == "" {
		return true
	}
	now := time.Now()
	rl.mu.Lock()
	e, ok := rl.entries[key]
	if !ok {
		e = &limiterEntry{
			limiter:  rate.NewLimiter(rl.rate, rl.burst),
			lastSeen: now,
		}
		rl.entries[key] = e
	} else {
		e.lastSeen = now
	}
	allowed := e.limiter.AllowN(now, 1)
	rl.mu.Unlock()
	return allowed
}

// Remove deletes a key immediately (e.g. on peer disconnect).
func (rl *KeyedRateLimiter) Remove(key string) {
	rl.mu.Lock()
	delete(rl.entries, key)
	rl.mu.Unlock()
}

// Sweep removes entries older than ttl.
func (rl *KeyedRateLimiter) Sweep() {
	cutoff := time.Now().Add(-rl.ttl)
	rl.mu.Lock()
	for k, e := range rl.entries {
		if e.lastSeen.Before(cutoff) {
			delete(rl.entries, k)
		}
	}
	rl.mu.Unlock()
}
