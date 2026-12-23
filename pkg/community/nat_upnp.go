package community

import (
	"context"
	"log"
	"sync"
	"time"

	anacrolixlog "github.com/anacrolix/log"
	"github.com/anacrolix/upnp"
)

type mappedPort struct {
	dev  upnp.Device
	port int
}

// natMapper maintains best-effort UPnP IGD UDP port mappings for the shared WebRTC ICE mux port.
type natMapper struct {
	cancel context.CancelFunc

	mu       sync.Mutex
	mappings []mappedPort
	closed   bool
}

func startUPnPMapper(parentCtx context.Context, localUDPPort int) *natMapper {
	if localUDPPort <= 0 || parentCtx == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(parentCtx)
	nm := &natMapper{cancel: cancel}
	go nm.run(ctx, localUDPPort)
	return nm
}

func (nm *natMapper) run(ctx context.Context, port int) {
	nm.mapAll(ctx, port)

	ticker := time.NewTicker(20 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nm.mapAll(ctx, port)
		}
	}
}

func (nm *natMapper) mapAll(ctx context.Context, port int) {
	if ctx.Err() != nil {
		return
	}
	logger := anacrolixlog.NewLogger("community-upnp")
	logger.SetHandlers(anacrolixlog.DiscardHandler)

	devices := upnp.Discover(0, 3*time.Second, logger)
	if len(devices) == 0 || ctx.Err() != nil {
		return
	}

	var active []mappedPort
	for _, dev := range devices {
		if ctx.Err() != nil {
			break
		}
		extPort, err := dev.AddPortMapping(upnp.UDP, port, port, "Ducke Community P2P", 30*time.Minute)
		if err != nil {
			continue
		}
		active = append(active, mappedPort{dev: dev, port: extPort})
		if extIP, ipErr := dev.GetExternalIPAddress(); ipErr == nil && extIP != nil {
			log.Printf("[Community/NAT] UPnP UDP mapped %s:%d -> local :%d", extIP.String(), extPort, port)
		} else {
			log.Printf("[Community/NAT] UPnP UDP mapped external :%d -> local :%d", extPort, port)
		}
	}

	nm.mu.Lock()
	if nm.closed {
		nm.mu.Unlock()
		for _, m := range active {
			_ = m.dev.DeletePortMapping(upnp.UDP, m.port)
		}
		return
	}
	nm.mappings = active
	nm.mu.Unlock()
}

func (nm *natMapper) Close() {
	if nm == nil {
		return
	}
	nm.cancel()
	nm.mu.Lock()
	if nm.closed {
		nm.mu.Unlock()
		return
	}
	nm.closed = true
	active := nm.mappings
	nm.mappings = nil
	nm.mu.Unlock()

	for _, m := range active {
		_ = m.dev.DeletePortMapping(upnp.UDP, m.port)
	}
}
