package notify

import (
	"strings"
	"testing"
	"time"
)

func TestTruncateRunes(t *testing.T) {
	got := truncateRunes("Привет\nмир\r\n"+strings.Repeat("а", 200), 20)
	if len([]rune(got)) != 20 {
		t.Fatalf("expected 20 runes, got %d (%q)", len([]rune(got)), got)
	}
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("expected newlines stripped, got %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis suffix, got %q", got)
	}
}

func TestAllowSendRateLimit(t *testing.T) {
	n := New("DuckeTest", "")
	now := time.Now()
	if !n.allowSend(now) {
		t.Fatal("first notification should be allowed")
	}
	if n.allowSend(now.Add(500 * time.Millisecond)) {
		t.Fatal("second notification inside interval should be throttled")
	}
	if !n.allowSend(now.Add(1500 * time.Millisecond)) {
		t.Fatal("notification after interval should be allowed")
	}
}
