package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/metadata"
)

func TestAppLifecycle_BaseContextAndBackgroundDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	app := NewApp()
	app.ctx = ctx
	app.syncCtx = ctx
	app.syncCancel = cancel

	var cancelled atomic.Bool
	var finished atomic.Bool

	app.spawnBackground("test-worker", func(bgCtx context.Context) {
		<-bgCtx.Done()
		cancelled.Store(true)
		time.Sleep(15 * time.Millisecond)
		finished.Store(true)
	})

	// Panic inside background task must be recovered without crashing the process.
	app.spawnBackground("test-panic-worker", func(_ context.Context) {
		panic("boom")
	})

	app.shutdown(ctx)

	if !cancelled.Load() {
		t.Fatal("expected background worker context to be cancelled on shutdown")
	}
	if !finished.Load() {
		t.Fatal("expected shutdown to drain tracked background worker before returning")
	}
}

func TestSteamService_BaseContextPropagation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	svc := metadata.NewSteamService(nil)
	svc.SetBaseContext(ctx)

	cancel()
	// Attempting a search with a cancelled root context should fail fast with context.Canceled.
	if _, err := svc.SearchSteamCandidates("Witcher"); err == nil {
		t.Fatal("expected error from SteamService after root context cancellation")
	}
}
