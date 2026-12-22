package notify

import (
	"strings"
	"sync"
	"time"
)

const (
	defaultMinInterval = 1200 * time.Millisecond
	maxTitleRunes      = 80
	maxBodyRunes       = 180
)

// Notifier dispatches native OS notifications on Windows and Linux with rate-limiting.
type Notifier struct {
	appName     string
	iconPath    string
	minInterval time.Duration

	mu       sync.Mutex
	lastSent time.Time
}

// New creates a Notifier for the given application name and optional absolute icon path.
func New(appName, iconPath string) *Notifier {
	if strings.TrimSpace(appName) == "" {
		appName = "Ducke"
	}
	return &Notifier{
		appName:     appName,
		iconPath:    iconPath,
		minInterval: defaultMinInterval,
	}
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", " "))
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func (n *Notifier) allowSend(now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.lastSent.IsZero() && now.Sub(n.lastSent) < n.minInterval {
		return false
	}
	n.lastSent = now
	return true
}

// Send delivers a rate-limited native OS notification synchronously.
func (n *Notifier) Send(title, body string) error {
	if n == nil {
		return nil
	}
	t := truncateRunes(title, maxTitleRunes)
	b := truncateRunes(body, maxBodyRunes)
	if t == "" && b == "" {
		return nil
	}
	if !n.allowSend(time.Now()) {
		return nil
	}
	return pushOSNotification(n.appName, n.iconPath, t, b)
}

// SendAsync delivers a rate-limited native OS notification without blocking the caller.
func (n *Notifier) SendAsync(title, body string) {
	if n == nil {
		return
	}
	t := truncateRunes(title, maxTitleRunes)
	b := truncateRunes(body, maxBodyRunes)
	if t == "" && b == "" {
		return
	}
	if !n.allowSend(time.Now()) {
		return
	}
	go func() {
		_ = pushOSNotification(n.appName, n.iconPath, t, b)
	}()
}

// SendImmediate delivers a native OS notification bypassing the rate limiter (e.g. test button).
func (n *Notifier) SendImmediate(title, body string) error {
	if n == nil {
		return nil
	}
	t := truncateRunes(title, maxTitleRunes)
	b := truncateRunes(body, maxBodyRunes)
	if t == "" && b == "" {
		return nil
	}
	n.mu.Lock()
	n.lastSent = time.Now()
	n.mu.Unlock()
	return pushOSNotification(n.appName, n.iconPath, t, b)
}
