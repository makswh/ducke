package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gamevault/pkg/community"
	"gamevault/pkg/config"
	"gamevault/pkg/downloader"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

const (
	notifyMinInterval     = 1200 * time.Millisecond
	notifyMaxTitleRunes   = 80
	notifyMaxBodyRunes    = 180
	notifyMaxImageBytes   = 5 << 20 // 5 MB max for toast artwork
	notifyMaxDedupEntries = 512
)

var notifyImageHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
}

func truncateNotificationRunes(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", " "))
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// stripNonBMPRunes removes Unicode characters outside the Basic Multilingual Plane (> U+FFFF).
// go-ole@v1.3.0's NewHString passes utf8.RuneCountInString instead of UTF-16 code unit length
// to WindowsCreateString, which truncates toast XML tails whenever surrogate pairs (emojis) appear.
func stripNonBMPRunes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if r > 0xFFFF {
			continue
		}
		if r == ' ' || r == '\t' {
			if b.Len() > 0 && !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func sanitizeNotificationTextForPlatform(s string, maxRunes int, isWindows bool) string {
	if isWindows {
		s = stripNonBMPRunes(s)
	}
	return truncateNotificationRunes(s, maxRunes)
}

// notificationThreadIDForPlatform omits ThreadID on Windows because Wails v3.2.0 emits
// <header id="..." title="..."></header> without the required `arguments` attribute
// (and placed after <visual>), causing Windows to reject the toast and display "Новое уведомление".
func notificationThreadIDForPlatform(threadID string, isWindows bool) string {
	if isWindows {
		return ""
	}
	return strings.TrimSpace(threadID)
}

func prepareNotificationOptionsForPlatform(opts notifications.NotificationOptions, isWindows bool) notifications.NotificationOptions {
	hadBody := strings.TrimSpace(opts.Body) != ""
	opts.Title = sanitizeNotificationTextForPlatform(opts.Title, notifyMaxTitleRunes, isWindows)
	opts.Body = sanitizeNotificationTextForPlatform(opts.Body, notifyMaxBodyRunes, isWindows)
	if opts.Body == "" && hadBody {
		opts.Body = "[эмодзи]"
	}
	if opts.Title == "" {
		opts.Title = "Ducke"
	}
	opts.ThreadID = notificationThreadIDForPlatform(opts.ThreadID, isWindows)
	return opts
}

func (a *App) sendOSNotification(opts notifications.NotificationOptions) error {
	if a.notifications == nil {
		return nil
	}
	return a.notifications.SendNotification(prepareNotificationOptionsForPlatform(opts, runtime.GOOS == "windows"))
}

func formatNotifyBytesRu(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	b := float64(bytes)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1f ГБ", b/gb)
	case b >= mb:
		return fmt.Sprintf("%.1f МБ", b/mb)
	case b >= kb:
		return fmt.Sprintf("%.0f КБ", b/kb)
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}

func (a *App) notificationSettings() config.NotificationSettings {
	if a.cfgManager != nil {
		return a.cfgManager.GetSettings().Notifications
	}
	return config.NotificationSettings{
		Enabled:          true,
		DownloadComplete: true,
		DirectMessages:   true,
		RoomMentions:     true,
		Sound:            true,
		Configured:       true,
	}
}

func (a *App) isMainWindowFocused() bool {
	if a.mainWin == nil {
		return false
	}
	return a.mainWin.IsVisible() && !a.mainWin.IsMinimised() && a.mainWin.IsFocused()
}

func (a *App) isMainWindowVisible() bool {
	if a.mainWin == nil {
		return false
	}
	return a.mainWin.IsVisible() && !a.mainWin.IsMinimised()
}

func (a *App) allowNotificationSend(now time.Time) bool {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	if !a.lastNotifiedAt.IsZero() && now.Sub(a.lastNotifiedAt) < notifyMinInterval {
		return false
	}
	a.lastNotifiedAt = now
	return true
}

func (a *App) markNotifyMsgSent(msgID string) bool {
	msgID = strings.TrimSpace(msgID)
	if msgID == "" {
		return true
	}
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	if a.notifySentSet == nil {
		a.notifySentSet = make(map[string]struct{}, 64)
	}
	if _, exists := a.notifySentSet[msgID]; exists {
		return false
	}
	a.notifySentSet[msgID] = struct{}{}
	a.notifySentOrder = append(a.notifySentOrder, msgID)
	if len(a.notifySentOrder) > notifyMaxDedupEntries {
		drop := a.notifySentOrder[0]
		a.notifySentOrder = a.notifySentOrder[1:]
		delete(a.notifySentSet, drop)
	}
	return true
}

func isSupportedNotifyImageExtForPlatform(ext string, isWindows bool) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg":
		return true
	case ".webp":
		return !isWindows
	default:
		return false
	}
}

func isSupportedNotifyImageExt(ext string) bool {
	return isSupportedNotifyImageExtForPlatform(ext, runtime.GOOS == "windows")
}

func detectNotifyImageExt(data []byte) string {
	ct := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(ct, "image/png"):
		return ".png"
	case strings.HasPrefix(ct, "image/jpeg"):
		return ".jpg"
	case strings.HasPrefix(ct, "image/webp"):
		if runtime.GOOS == "windows" {
			return ""
		}
		return ".webp"
	default:
		return ""
	}
}

func normalizeNotifyImageURL(raw string) string {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(u), "http://") {
		u = "https://" + u[len("http://"):]
	}
	// Match frontend mediaUtils: switch deprecated Fastly Steam mirror to Akamai
	if strings.Contains(u, "cdn.fastly.steamstatic.com") {
		u = strings.ReplaceAll(u, "cdn.fastly.steamstatic.com", "cdn.akamai.steamstatic.com")
	}
	return u
}

func (a *App) resolveNotificationImagePath(rawSrc string) string {
	src := strings.TrimSpace(rawSrc)
	if src == "" {
		return ""
	}

	lower := strings.ToLower(src)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		if !isSupportedNotifyImageExt(filepath.Ext(src)) {
			return ""
		}
		abs, err := filepath.Abs(src)
		if err != nil {
			return ""
		}
		fi, err := os.Stat(abs)
		if err != nil || fi.IsDir() || fi.Size() == 0 {
			return ""
		}
		return abs
	}

	imgURL := normalizeNotifyImageURL(src)
	if a.steamImageCache != nil {
		if cachedPath, err := a.steamImageCache.GetCachedFilePath(context.Background(), imgURL, 0, "header"); err == nil && cachedPath != "" {
			return cachedPath
		}
		if a.cfgManager != nil && a.cfgManager.GetSettings().MetadataP2P.CommunityOnly {
			return ""
		}
	}
	if a.appDataDir == "" {
		return ""
	}
	cacheDir := filepath.Join(a.appDataDir, "cache", "notify-images")
	sum := sha256.Sum256([]byte(imgURL))
	hash := hex.EncodeToString(sum[:16])

	for _, ext := range []string{".jpg", ".png", ".webp"} {
		if !isSupportedNotifyImageExt(ext) {
			continue
		}
		candidate := filepath.Join(cacheDir, hash+ext)
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() && fi.Size() > 0 {
			return candidate
		}
	}

	req, err := http.NewRequest(http.MethodGet, imgURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Ducke/"+AppVersion)

	resp, err := notifyImageHTTPClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, notifyMaxImageBytes+1))
	if err != nil || len(data) == 0 || len(data) > notifyMaxImageBytes {
		return ""
	}
	ext := detectNotifyImageExt(data)
	if ext == "" {
		return ""
	}

	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return ""
	}
	finalPath := filepath.Join(cacheDir, hash+ext)
	tmpPath := finalPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return ""
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return ""
	}
	return finalPath
}

func (a *App) resolveDownloadNotificationImage(ev downloader.DownloadProgressEvent) string {
	var candidates []string
	if a.db != nil && ev.GameID > 0 {
		if game, err := a.db.GetGameByID(ev.GameID); err == nil && game != nil {
			// Prefer landscape banner artwork for Windows Hero Toast & D-Bus image-path
			if game.HeaderImage != "" {
				candidates = append(candidates, game.HeaderImage)
			}
			if game.BackgroundImage != "" {
				candidates = append(candidates, game.BackgroundImage)
			}
			if game.CapsuleImage != "" {
				candidates = append(candidates, game.CapsuleImage)
			}
		}
	}
	if ev.CoverImage != "" {
		candidates = append(candidates, ev.CoverImage)
	}
	for _, c := range candidates {
		if p := a.resolveNotificationImagePath(c); p != "" {
			return p
		}
	}
	return ""
}

func (a *App) handleDownloadProgressForNotify(ev downloader.DownloadProgressEvent) {
	if ev.DownloadID == "" {
		return
	}
	prevRaw, hadPrev := a.downloadLastStatus.LoadOrStore(ev.DownloadID, ev.Status)
	if hadPrev {
		prevStatus := prevRaw.(downloader.DownloadStatus)
		if prevStatus == ev.Status {
			return
		}
		a.downloadLastStatus.Store(ev.DownloadID, ev.Status)
		if ev.Status != downloader.StatusCompleted || prevStatus == downloader.StatusCompleted {
			return
		}
	} else {
		// Ignore initial snapshot events that are already completed
		if ev.Status == downloader.StatusCompleted {
			return
		}
		return
	}

	if a.notifications == nil {
		return
	}
	cfg := a.notificationSettings()
	if !cfg.Enabled || !cfg.DownloadComplete {
		return
	}
	if cfg.OnlyWhenInactive && a.isMainWindowFocused() {
		return
	}

	go func(evt downloader.DownloadProgressEvent, soundEnabled bool) {
		body := truncateNotificationRunes(evt.GameTitle, 110)
		if sizeStr := formatNotifyBytesRu(evt.TotalBytes); sizeStr != "" {
			body = truncateNotificationRunes(fmt.Sprintf("%s · %s", body, sizeStr), notifyMaxBodyRunes)
		} else if body != "" {
			body = truncateNotificationRunes(body+" · Готово к запуску", notifyMaxBodyRunes)
		} else {
			body = "Файлы успешно загружены."
		}

		opts := notifications.NotificationOptions{
			ID:       fmt.Sprintf("ducke-dl-%d", a.notifySeq.Add(1)),
			Title:    "Загрузка завершена",
			Body:     body,
			ThreadID: "Загрузки",
			Data: map[string]interface{}{
				"kind":       "download",
				"gameId":     evt.GameID,
				"downloadId": evt.DownloadID,
			},
		}
		if !soundEnabled {
			opts.Sound = &notifications.NotificationSound{Silent: true}
		}
		if imgPath := a.resolveDownloadNotificationImage(evt); imgPath != "" {
			opts.Attachments = []notifications.NotificationAttachment{
				{
					ID:   "cover",
					Path: imgPath,
					Type: "hero",
				},
			}
		}
		if err := a.sendOSNotification(opts); err != nil {
			log.Printf("[Notify] Failed to send download complete notification: %v", err)
		}
	}(ev, cfg.Sound)
}

func (a *App) sendDesktopNotification(title, body string, immediate bool) error {
	if a.notifications == nil {
		return nil
	}
	t := truncateNotificationRunes(title, notifyMaxTitleRunes)
	b := truncateNotificationRunes(body, notifyMaxBodyRunes)
	if t == "" && b == "" {
		return nil
	}
	if immediate {
		a.notifyMu.Lock()
		a.lastNotifiedAt = time.Now()
		a.notifyMu.Unlock()
	} else if !a.allowNotificationSend(time.Now()) {
		return nil
	}
	opts := notifications.NotificationOptions{
		ID:       fmt.Sprintf("ducke-notif-%d", a.notifySeq.Add(1)),
		Title:    t,
		Body:     b,
		ThreadID: "Ducke",
	}
	if !a.notificationSettings().Sound {
		opts.Sound = &notifications.NotificationSound{Silent: true}
	}
	return a.sendOSNotification(opts)
}

func (a *App) handleBackgroundCommunityNotify(evt community.CommunityNotifyEvent) {
	// Deliver directly from Go when the window is hidden/minimized in tray (where WebView may be suspended).
	if a.isMainWindowVisible() {
		return
	}
	title := ""
	switch evt.Kind {
	case "dm":
		sender := evt.Sender
		if sender == "" {
			sender = "Участник"
		}
		title = sender + " · Личное сообщение"
	default:
		sender := evt.Sender
		if sender == "" {
			sender = "Участник"
		}
		roomTitle := evt.RoomTitle
		if roomTitle == "" {
			roomTitle = "Комната"
		}
		if evt.Mentioned {
			title = fmt.Sprintf("%s упомянул вас · %s", sender, roomTitle)
		} else {
			title = fmt.Sprintf("%s · %s", sender, roomTitle)
		}
	}
	_ = a.ShowCommunityMessageNotification(evt.MsgID, evt.Kind, evt.RoomID, evt.PeerID, title, evt.Body, evt.Mentioned)
}

// ShowCommunityMessageNotification displays a policy-checked, deduplicated native OS notification
// for a community DM, room mention, or room message.
func (a *App) ShowCommunityMessageNotification(msgID, kind, roomID, peerID, title, body string, mentioned bool) error {
	if a.notifications == nil {
		return nil
	}
	cfg := a.notificationSettings()
	if !cfg.Enabled {
		return nil
	}
	if cfg.OnlyWhenInactive && a.isMainWindowFocused() {
		return nil
	}
	switch kind {
	case "dm":
		if !cfg.DirectMessages {
			return nil
		}
	case "room":
		notifyMode := "default"
		if a.db != nil && roomID != "" {
			if rec, err := a.db.GetCommunityRoom(roomID); err == nil && rec != nil && rec.NotifyMode != "" {
				notifyMode = rec.NotifyMode
			}
		}
		switch notifyMode {
		case "muted":
			return nil
		case "mentions":
			if !mentioned {
				return nil
			}
		case "all":
			// allowed regardless of roomAllMessages
		default:
			if !((mentioned && cfg.RoomMentions) || cfg.RoomAllMessages) {
				return nil
			}
		}
	default:
		return nil
	}

	if !a.markNotifyMsgSent(msgID) {
		return nil
	}
	t := truncateNotificationRunes(title, notifyMaxTitleRunes)
	b := truncateNotificationRunes(body, notifyMaxBodyRunes)
	if t == "" && b == "" {
		return nil
	}
	if !a.allowNotificationSend(time.Now()) {
		return nil
	}
	opts := notifications.NotificationOptions{
		ID:       fmt.Sprintf("ducke-notif-%d", a.notifySeq.Add(1)),
		Title:    t,
		Body:     b,
		ThreadID: "Сообщество",
		Data: map[string]interface{}{
			"kind":   kind,
			"roomId": roomID,
			"peerId": peerID,
		},
	}
	if !cfg.Sound {
		opts.Sound = &notifications.NotificationSound{Silent: true}
	}
	go func() {
		if err := a.sendOSNotification(opts); err != nil {
			log.Printf("[Notify] Failed to send community notification: %v", err)
		}
	}()
	return nil
}

// ShowCommunityNotification displays a rate-limited native OS notification (legacy signature kept for compatibility).
func (a *App) ShowCommunityNotification(title, body string) error {
	return a.ShowCommunityMessageNotification("", "dm", "", "", title, body, false)
}

// TestNotification immediately triggers a native OS test notification.
func (a *App) TestNotification() error {
	if a.notifications == nil {
		return errors.New("уведомления не инициализированы")
	}
	return a.sendDesktopNotification("Проверка уведомлений", "Системные уведомления Ducke работают.", true)
}

// TestCommunityNotification immediately triggers a native OS test notification.
func (a *App) TestCommunityNotification() error {
	return a.TestNotification()
}
