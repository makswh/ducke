package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gamevault/pkg/config"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func makeNotifyTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 102, G: 192, B: 244, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestTruncateNotificationRunes(t *testing.T) {
	got := truncateNotificationRunes("Привет\nмир\r\n"+strings.Repeat("а", 200), 20)
	if len([]rune(got)) != 20 {
		t.Fatalf("expected 20 runes, got %d (%q)", len([]rune(got)), got)
	}
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("expected newlines stripped, got %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis suffix, got %q", got)
	}

	if got := truncateNotificationRunes("  короткий текст  ", 80); got != "короткий текст" {
		t.Fatalf("expected trimmed text, got %q", got)
	}
}

func TestAllowNotificationSendRateLimit(t *testing.T) {
	a := NewApp()
	now := time.Now()
	if !a.allowNotificationSend(now) {
		t.Fatal("first notification should be allowed")
	}
	if a.allowNotificationSend(now.Add(500 * time.Millisecond)) {
		t.Fatal("second notification inside interval should be throttled")
	}
	if !a.allowNotificationSend(now.Add(1500 * time.Millisecond)) {
		t.Fatal("notification after interval should be allowed")
	}
}

func TestMarkNotifyMsgSentDedup(t *testing.T) {
	a := NewApp()
	if !a.markNotifyMsgSent("msg-1") {
		t.Fatal("first occurrence should be allowed")
	}
	if a.markNotifyMsgSent("msg-1") {
		t.Fatal("duplicate msgID should be rejected")
	}
	if !a.markNotifyMsgSent("msg-2") {
		t.Fatal("distinct msgID should be allowed")
	}
	if !a.markNotifyMsgSent("") {
		t.Fatal("empty msgID should not be suppressed")
	}
}

func TestResolveNotificationImagePath(t *testing.T) {
	tmp := t.TempDir()
	a := NewApp()
	a.appDataDir = tmp

	pngBytes := makeNotifyTestPNG(t)

	// 1. Local PNG file
	localPath := filepath.Join(tmp, "cover.png")
	if err := os.WriteFile(localPath, pngBytes, 0644); err != nil {
		t.Fatalf("write local png: %v", err)
	}
	gotLocal := a.resolveNotificationImagePath(localPath)
	if gotLocal != localPath {
		t.Fatalf("expected local path %q, got %q", localPath, gotLocal)
	}

	// 2. Unsupported local extension rejected
	badExtPath := filepath.Join(tmp, "script.exe")
	if err := os.WriteFile(badExtPath, pngBytes, 0644); err != nil {
		t.Fatalf("write bad ext: %v", err)
	}
	if got := a.resolveNotificationImagePath(badExtPath); got != "" {
		t.Fatalf("expected unsupported extension rejected, got %q", got)
	}

	// 3. HTTP PNG downloaded and cached
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/cover.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>not an image</html>"))
	}))
	defer srv.Close()

	// Note: normalizeNotifyImageURL converts http:// -> https://; test with direct cache check + non-image test
	// Wait: use local file & directly verify non-http path; skip https downgrade for httptest by using TLS server.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/cover.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>not an image</html>"))
	}))
	defer tlsSrv.Close()

	oldClient := notifyImageHTTPClient
	notifyImageHTTPClient = tlsSrv.Client()
	defer func() { notifyImageHTTPClient = oldClient }()

	cached := a.resolveNotificationImagePath(tlsSrv.URL + "/cover.png")
	if cached == "" || !strings.HasSuffix(cached, ".png") {
		t.Fatalf("expected cached .png path, got %q", cached)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}
	cached2 := a.resolveNotificationImagePath(tlsSrv.URL + "/cover.png")
	if cached2 != cached || hits.Load() != 1 {
		t.Fatalf("expected cache hit without extra request, got path=%q hits=%d", cached2, hits.Load())
	}
	if got := a.resolveNotificationImagePath(tlsSrv.URL + "/not-image.png"); got != "" {
		t.Fatalf("expected non-image payload rejected, got %q", got)
	}
}

func TestNotificationSettingsDefaults(t *testing.T) {
	var s config.AppSettings
	s.Sanitize()
	if !s.Notifications.Configured {
		t.Fatal("expected Notifications.Configured = true")
	}
	if !s.Notifications.Enabled || !s.Notifications.DownloadComplete || !s.Notifications.DirectMessages || !s.Notifications.RoomMentions || !s.Notifications.Sound {
		t.Fatalf("unexpected defaults: %+v", s.Notifications)
	}
	if s.Notifications.RoomAllMessages || s.Notifications.OnlyWhenInactive {
		t.Fatalf("expected RoomAllMessages and OnlyWhenInactive false by default: %+v", s.Notifications)
	}

	// Legacy community mute flags should be inherited on first migration
	var legacy config.AppSettings
	legacy.Community.MuteDesktopNotify = true
	legacy.Community.MuteNotifySound = true
	legacy.Sanitize()
	if legacy.Notifications.Enabled || legacy.Notifications.Sound {
		t.Fatalf("expected legacy mute flags inherited: %+v", legacy.Notifications)
	}
}

func TestPrepareNotificationOptionsThreadIDByPlatform(t *testing.T) {
	opts := notifications.NotificationOptions{
		ID:       "n1",
		Title:    "Загрузка завершена",
		Body:     "Game · 10 ГБ",
		ThreadID: "Загрузки",
	}

	winOpts := prepareNotificationOptionsForPlatform(opts, true)
	if winOpts.ThreadID != "" {
		t.Fatalf("expected empty ThreadID on Windows, got %q", winOpts.ThreadID)
	}

	linuxOpts := prepareNotificationOptionsForPlatform(opts, false)
	if linuxOpts.ThreadID != "Загрузки" {
		t.Fatalf("expected ThreadID preserved on non-Windows, got %q", linuxOpts.ThreadID)
	}
}

func TestPrepareNotificationOptionsWindowsSanitizesSurrogatePairs(t *testing.T) {
	opts := notifications.NotificationOptions{
		ID:    "n2",
		Title: "Игрок 🎮 · Сообщество",
		Body:  "Привет 🔥 мир…",
	}

	winOpts := prepareNotificationOptionsForPlatform(opts, true)
	if winOpts.Title != "Игрок · Сообщество" {
		t.Fatalf("unexpected sanitized Windows title: %q", winOpts.Title)
	}
	if winOpts.Body != "Привет мир…" {
		t.Fatalf("unexpected sanitized Windows body: %q", winOpts.Body)
	}

	emojiOnly := prepareNotificationOptionsForPlatform(notifications.NotificationOptions{
		ID:    "n3",
		Title: "Чат",
		Body:  "🔥🔥",
	}, true)
	if emojiOnly.Body != "[эмодзи]" {
		t.Fatalf("expected emoji-only body fallback on Windows, got %q", emojiOnly.Body)
	}

	nonWinOpts := prepareNotificationOptionsForPlatform(opts, false)
	if nonWinOpts.Title != "Игрок 🎮 · Сообщество" || nonWinOpts.Body != "Привет 🔥 мир…" {
		t.Fatalf("expected non-Windows to preserve emojis, got title=%q body=%q", nonWinOpts.Title, nonWinOpts.Body)
	}
}

func TestPrepareNotificationOptionsFallbackTitle(t *testing.T) {
	opts := prepareNotificationOptionsForPlatform(notifications.NotificationOptions{
		ID:    "n4",
		Title: "   ",
		Body:  "Сообщение",
	}, true)
	if opts.Title != "Ducke" {
		t.Fatalf("expected fallback title %q, got %q", "Ducke", opts.Title)
	}
	if opts.Body != "Сообщение" {
		t.Fatalf("expected body preserved, got %q", opts.Body)
	}
}

func TestSupportedNotifyImageExtForPlatform(t *testing.T) {
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".PNG"} {
		if !isSupportedNotifyImageExtForPlatform(ext, true) {
			t.Fatalf("expected %s allowed on Windows", ext)
		}
		if !isSupportedNotifyImageExtForPlatform(ext, false) {
			t.Fatalf("expected %s allowed on non-Windows", ext)
		}
	}
	if isSupportedNotifyImageExtForPlatform(".webp", true) {
		t.Fatal("expected .webp rejected on Windows")
	}
	if !isSupportedNotifyImageExtForPlatform(".webp", false) {
		t.Fatal("expected .webp allowed on non-Windows")
	}
}
