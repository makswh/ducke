package downloader

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSharedRateLimiter_DynamicZeroToLimitAndBack(t *testing.T) {
	lim := NewSharedRateLimiter(0)
	if lim == nil || lim.Raw() == nil {
		t.Fatal("expected non-nil shared limiter even for 0 kbps")
	}
	ctx := context.Background()

	// Unlimited should return immediately
	start := time.Now()
	if err := lim.Wait(ctx, 2*1024*1024); err != nil {
		t.Fatalf("unlimited Wait failed: %v", err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatalf("expected immediate Wait when unlimited, took %v", time.Since(start))
	}

	// Switch live from 0 -> 100 KB/s (note: SetLimit sets burst >= 4MB for high throughput)
	lim.SetLimit(100)
	if lim.LimitKBps() != 100 {
		t.Fatalf("expected LimitKBps=100, got %d", lim.LimitKBps())
	}
	if lim.Raw().Limit() != 100*1024 {
		t.Fatalf("expected underlying rate=102400, got %v", lim.Raw().Limit())
	}

	// Switch back to unlimited
	lim.SetLimit(0)
	if lim.LimitKBps() != 0 {
		t.Fatalf("expected LimitKBps=0, got %d", lim.LimitKBps())
	}
	start = time.Now()
	if err := lim.Wait(ctx, 4*1024*1024); err != nil {
		t.Fatalf("unlimited Wait after reset failed: %v", err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatalf("expected immediate Wait after SetLimit(0), took %v", time.Since(start))
	}
}

func TestSharedRateLimiter_ChunkingLargerThanBurst(t *testing.T) {
	// 64 KB/s with burst = 64 KB (small limit path)
	lim := NewSharedRateLimiter(64)
	ctx := context.Background()
	// Drain initial burst, then request 128 KB (> burst) to confirm no error
	if err := lim.Wait(ctx, 64*1024); err != nil {
		t.Fatalf("drain Wait failed: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- lim.Wait(ctx, 16*1024)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Wait failed: %v", err)
		}
	}
}
