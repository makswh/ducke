package scrapers

import (
	"context"
	"log"
	"time"
)

// StartScheduler launches a background loop supporting "startup" and "interval" addon schedules.
func (m *Manager) StartScheduler(parentCtx context.Context) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	m.mu.Lock()
	if m.schedCancel != nil {
		m.schedCancel()
	}
	m.schedCancel = cancel
	m.mu.Unlock()

	m.schedWG.Add(1)
	go func() {
		defer m.schedWG.Done()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Scrapers] Recovered from panic in scheduler: %v", r)
			}
		}()

		// Give app startup and UI rendering priority
		startTimer := time.NewTimer(15 * time.Second)
		select {
		case <-ctx.Done():
			startTimer.Stop()
			return
		case <-startTimer.C:
		}

		// 1. Startup pass for addons configured with ScheduleMode == "startup"
		m.runScheduledPass(ctx, true)

		// 2. Periodic interval checks
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.runScheduledPass(ctx, false)
			}
		}
	}()
}

func (m *Manager) runScheduledPass(ctx context.Context, startupPass bool) {
	addons := m.ListAddons()
	now := time.Now()

	for _, addon := range addons {
		if ctx.Err() != nil {
			return
		}
		if !addon.Enabled || !addon.RuntimeAvailable {
			continue
		}
		if startupPass && addon.ScheduleMode != "startup" {
			continue
		}
		if !startupPass && addon.ScheduleMode != "interval" {
			continue
		}

		hours := addon.ScheduleHours
		if hours <= 0 {
			hours = DefaultScheduleHours
		}
		interval := time.Duration(hours) * time.Hour

		for _, src := range addon.Sources {
			if ctx.Err() != nil {
				return
			}
			if !src.Enabled {
				continue
			}
			if !startupPass && src.LastRun > 0 {
				if now.Sub(time.Unix(src.LastRun, 0)) < interval {
					continue
				}
			}
			// Skip gracefully if a manual run is already active
			if m.GetActiveRun().Active {
				return
			}
			mode := "update"
			if !src.SupportsUpdate && src.SupportsFull {
				mode = "full"
			}
			_ = m.RunSourceSync(ctx, addon.ID, src.ID, mode)
		}
	}
}
