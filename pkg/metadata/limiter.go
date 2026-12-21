package metadata

import (
	"context"
	"math"
	"sync"
	"time"
)

type tokenBucket struct {
	tokens     float64
	capacity   float64
	refillRate float64
	lastRefill time.Time
}

// AdaptiveLimiter manages multi-tiered rate limiting with priority channels and global cooldown.
type AdaptiveLimiter struct {
	mu            sync.Mutex
	cooldownUntil time.Time

	heavy tokenBucket
	fast  tokenBucket
}

// NewAdaptiveLimiter creates rate limiters tuned for Steam API tiers.
func NewAdaptiveLimiter() *AdaptiveLimiter {
	now := time.Now()
	return &AdaptiveLimiter{
		heavy: tokenBucket{
			tokens:     4.0,
			capacity:   4.0,
			refillRate: 2.0,
			lastRefill: now,
		},
		fast: tokenBucket{
			tokens:     12.0,
			capacity:   12.0,
			refillRate: 8.0,
			lastRefill: now,
		},
	}
}

// TriggerCooldown pauses all traffic for duration d when Steam responds with HTTP 429/403.
func (l *AdaptiveLimiter) TriggerCooldown(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	until := time.Now().Add(d)
	if until.After(l.cooldownUntil) {
		l.cooldownUntil = until
		l.heavy.tokens = 0
		l.fast.tokens = 0
	}
}

// InCooldown returns true if currently within a cooldown window.
func (l *AdaptiveLimiter) InCooldown() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().Before(l.cooldownUntil)
}

// CooldownRemaining returns how much cooldown remains, or 0 if inactive.
func (l *AdaptiveLimiter) CooldownRemaining() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := time.Until(l.cooldownUntil)
	if rem < 0 {
		return 0
	}
	return rem
}

func (l *AdaptiveLimiter) takeCtx(ctx context.Context, heavy bool, priority bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		l.mu.Lock()
		now := time.Now()

		// Check cooldown BEFORE granting tokens (even for priority callers).
		if now.Before(l.cooldownUntil) {
			if priority {
				l.mu.Unlock()
				return ErrRateLimited
			}
			wait := l.cooldownUntil.Sub(now)
			l.mu.Unlock()
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
				continue
			}
		}

		b := &l.fast
		if heavy {
			b = &l.heavy
		}

		if priority {
			// Priority caller bypasses background rate spacing once cooldown is clear.
			b.tokens = math.Max(0, b.tokens-1.0)
			l.mu.Unlock()
			return nil
		}

		elapsed := now.Sub(b.lastRefill).Seconds()
		b.tokens = math.Min(b.capacity, b.tokens+elapsed*b.refillRate)
		b.lastRefill = now

		if b.tokens >= 1.0 {
			b.tokens -= 1.0
			l.mu.Unlock()
			return nil
		}

		needed := 1.0 - b.tokens
		sleepDur := time.Duration(needed/b.refillRate*float64(time.Second)) + time.Millisecond
		l.mu.Unlock()

		timer := time.NewTimer(sleepDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// TakeHeavyCtx consumes 1 token for heavy store API requests with context cancellation support.
// When priority is true and a cooldown is active, it fails fast with ErrRateLimited.
func (l *AdaptiveLimiter) TakeHeavyCtx(ctx context.Context, priority bool) error {
	return l.takeCtx(ctx, true, priority)
}

// TakeHeavy consumes 1 token for heavy store API requests (appdetails).
func (l *AdaptiveLimiter) TakeHeavy(priority bool) {
	_ = l.TakeHeavyCtx(context.Background(), priority)
}

// TakeFastCtx consumes 1 token for lightweight suggest/community requests with context cancellation support.
// When priority is true and a cooldown is active, it fails fast with ErrRateLimited.
func (l *AdaptiveLimiter) TakeFastCtx(ctx context.Context, priority bool) error {
	return l.takeCtx(ctx, false, priority)
}

// TakeFast consumes 1 token for lightweight suggest/community requests.
func (l *AdaptiveLimiter) TakeFast(priority bool) {
	_ = l.TakeFastCtx(context.Background(), priority)
}
