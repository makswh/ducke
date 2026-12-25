package downloader

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

const (
	unlimitedBurstBytes = 16 * 1024 * 1024 // 16 MB
	maxWaitChunkBytes   = 64 * 1024        // 64 KB chunks for smooth pacing & fast dynamic limit updates
)

// RateLimiter wraps a golang.org/x/time/rate.Limiter so one token bucket can be physically shared
// across anacrolix/torrent, DDL HTTP streams, FTP/SFTP transfers, and Community P2P data channels.
type RateLimiter struct {
	mu        sync.Mutex
	limiter   *rate.Limiter
	limitKBps atomic.Int64
	burst     atomic.Int64
}

func computeLimiterParams(kbps int) (rate.Limit, int) {
	if kbps <= 0 {
		return rate.Inf, unlimitedBurstBytes
	}
	rateBytes := kbps * 1024
	burst := rateBytes * 2
	if burst < 4*1024*1024 {
		burst = 4 * 1024 * 1024
	}
	if kbps <= 1024 {
		// Keep small limits responsive in tests & low-bandwidth caps.
		burst = rateBytes
	}
	if burst < 1 {
		burst = 1
	}
	return rate.Limit(rateBytes), burst
}

// NewRateLimiter creates a limiter with speed limit in KB/s. Returns nil if kbps <= 0 (unlimited).
func NewRateLimiter(kbps int) *RateLimiter {
	if kbps <= 0 {
		return nil
	}
	return NewSharedRateLimiter(kbps)
}

// NewSharedRateLimiter always returns a non-nil RateLimiter suitable for sharing across engines
// and updating dynamically between unlimited (0) and any positive KB/s limit at runtime.
func NewSharedRateLimiter(kbps int) *RateLimiter {
	if kbps < 0 {
		kbps = 0
	}
	lim, burst := computeLimiterParams(kbps)
	r := &RateLimiter{
		limiter: rate.NewLimiter(lim, burst),
	}
	r.limitKBps.Store(int64(kbps))
	r.burst.Store(int64(burst))
	return r
}

// Raw returns the underlying *rate.Limiter for direct integration with anacrolix/torrent.
func (r *RateLimiter) Raw() *rate.Limiter {
	if r == nil {
		return nil
	}
	return r.limiter
}

// LimitKBps returns the active limit in KB/s (0 = unlimited).
func (r *RateLimiter) LimitKBps() int {
	if r == nil {
		return 0
	}
	return int(r.limitKBps.Load())
}

// SetLimit updates the transfer rate dynamically in KB/s (0 = unlimited).
func (r *RateLimiter) SetLimit(kbps int) {
	if r == nil {
		return
	}
	if kbps < 0 {
		kbps = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if kbps == 0 {
		r.limitKBps.Store(0)
		r.limiter.SetLimit(rate.Inf)
		r.limiter.SetBurst(unlimitedBurstBytes)
		r.burst.Store(unlimitedBurstBytes)
		return
	}

	rateBytes := kbps * 1024
	burst := rateBytes * 2
	if burst < 4*1024*1024 {
		burst = 4 * 1024 * 1024
	}
	r.limitKBps.Store(int64(kbps))
	r.limiter.SetLimit(rate.Limit(rateBytes))
	r.limiter.SetBurst(burst)
	r.burst.Store(int64(burst))
}

// Wait blocks until the requested number of bytes can be transferred or ctx is cancelled.
// It chunks large requests and polls short intervals so live SetLimit changes take effect quickly.
func (r *RateLimiter) Wait(ctx context.Context, bytes int64) error {
	if r == nil || bytes <= 0 || r.limitKBps.Load() <= 0 {
		return nil
	}

	remaining := bytes
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.limitKBps.Load() <= 0 {
			return nil
		}

		maxChunk := r.burst.Load()
		if maxChunk > maxWaitChunkBytes {
			maxChunk = maxWaitChunkBytes
		}
		if maxChunk <= 0 {
			maxChunk = 1
		}
		chunk := remaining
		if chunk > maxChunk {
			chunk = maxChunk
		}

		res := r.limiter.ReserveN(time.Now(), int(chunk))
		if !res.OK() {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		delay := res.Delay()
		if delay <= 0 {
			remaining -= chunk
			continue
		}
		// If the delay is small, sleep directly and consume the reservation.
		if delay <= 50*time.Millisecond {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				res.Cancel()
				return ctx.Err()
			case <-timer.C:
				remaining -= chunk
			}
			continue
		}
		// For longer delays, cancel reservation and wait briefly so SetLimit(0) or cancellation responds within 50ms.
		res.Cancel()
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
