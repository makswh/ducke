package config

import (
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Sanitize normalizes MetadataP2PSettings and fills safe defaults.
func (m *MetadataP2PSettings) Sanitize() {
	if !m.Configured && !m.Enabled && !m.CommunityOnly && m.TrustMode == "" && m.PublicQuorum == 0 && m.ImageCacheMaxMB == 0 && len(m.TrustedRoomIDs) == 0 {
		*m = defaultMetadataP2PSettings()
		return
	}
	m.Configured = true
	switch strings.ToLower(strings.TrimSpace(m.TrustMode)) {
	case "moderators_only":
		m.TrustMode = "moderators_only"
	case "selected_rooms":
		m.TrustMode = "selected_rooms"
	default:
		m.TrustMode = "all_rooms"
	}
	if m.PublicQuorum < 2 {
		m.PublicQuorum = 2
	} else if m.PublicQuorum > 10 {
		m.PublicQuorum = 10
	}
	if m.ImageCacheMaxMB == 0 {
		m.ImageCacheMaxMB = 1024
	} else if m.ImageCacheMaxMB < 128 {
		m.ImageCacheMaxMB = 128
	} else if m.ImageCacheMaxMB > 10240 {
		m.ImageCacheMaxMB = 10240
	}
	cleanedRooms := make([]string, 0, len(m.TrustedRoomIDs))
	seen := make(map[string]struct{}, len(m.TrustedRoomIDs))
	for _, raw := range m.TrustedRoomIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleanedRooms = append(cleanedRooms, id)
	}
	m.TrustedRoomIDs = cleanedRooms
}


// Sanitize cleans and normalizes all settings, ensuring valid defaults
func (s *AppSettings) Sanitize() {
	if s.DownloadPath == "" {
		s.DownloadPath = GetDefaultDownloadPath()
	} else {
		s.DownloadPath = filepath.Clean(s.DownloadPath)
		// 1. If DownloadPath exists on disk as a regular FILE (e.g. /home/deck/Downloads/Ducke executable binary),
		// it cannot be used as a folder. Migrate immediately to safe Games directory.
		if fi, err := os.Stat(s.DownloadPath); err == nil && !fi.IsDir() {
			newPath := GetDefaultDownloadPath()
			log.Printf("[Config] DownloadPath \"%s\" is a regular file, not a directory! Migrating to \"%s\"", s.DownloadPath, newPath)
			s.DownloadPath = newPath
		} else if runtime.GOOS != "windows" && strings.HasSuffix(filepath.ToSlash(s.DownloadPath), "/Downloads/Ducke") {
			// 2. On Linux / SteamOS, avoid ~/Downloads/Ducke because of inevitable collisions with the downloaded Ducke binary.
			newPath := GetDefaultDownloadPath()
			log.Printf("[Config] Migrating Linux download path from \"%s\" to \"%s\" to prevent binary file collision", s.DownloadPath, newPath)
			s.DownloadPath = newPath
		}

		// 3. If DownloadPath is a drive root (e.g. "C:\", "D:\", "F:\") or Unix root ("/", "/home"),
		// never allow downloading directly into disk root. Append "Ducke" subfolder.
		vol := filepath.VolumeName(s.DownloadPath)
		cleanSlash := filepath.ToSlash(s.DownloadPath)
		if runtime.GOOS == "windows" {
			// Check for drive letter roots like "D:", "D:.", "D:\", "D:/"
			if len(s.DownloadPath) >= 2 && s.DownloadPath[1] == ':' {
				letter := strings.ToUpper(string(s.DownloadPath[0]))
				rest := s.DownloadPath[2:]
				if rest == "" || rest == "." || rest == "\\" || rest == "/" {
					newPath := letter + ":\\Ducke"
					log.Printf("[Config] DownloadPath \"%s\" is a drive root. Normalizing to \"%s\"", s.DownloadPath, newPath)
					s.DownloadPath = newPath
				}
			} else if s.DownloadPath == vol || s.DownloadPath == vol+"\\" || s.DownloadPath == vol+"/" || len(s.DownloadPath) <= 3 {
				newPath := filepath.Join(s.DownloadPath, "Ducke")
				log.Printf("[Config] DownloadPath \"%s\" is a drive root. Normalizing to \"%s\"", s.DownloadPath, newPath)
				s.DownloadPath = newPath
			}
		} else {
			if cleanSlash == "/" || cleanSlash == "/home" {
				newPath := GetDefaultDownloadPath()
				log.Printf("[Config] DownloadPath \"%s\" is a system root. Normalizing to \"%s\"", s.DownloadPath, newPath)
				s.DownloadPath = newPath
			}
		}

		// Ensure download directory exists
		if err := os.MkdirAll(s.DownloadPath, 0755); err != nil {
			log.Printf("[Config] Warning: could not create download directory \"%s\": %v", s.DownloadPath, err)
		}
	}

	if s.MaxConcurrentFiles < 1 {
		s.MaxConcurrentFiles = 4
	} else if s.MaxConcurrentFiles > 8 {
		s.MaxConcurrentFiles = 8
	}

	if s.MaxSpeedKBps < 0 {
		s.MaxSpeedKBps = 0
	}
	if s.MaxUploadSpeedKBps < 0 {
		s.MaxUploadSpeedKBps = 0
	}
	if !s.TorrentUTPConfigured {
		s.EnableTorrentUTP = DefaultEnableTorrentUTP()
		s.TorrentUTPConfigured = true
	}

	s.Theme = strings.ToLower(strings.TrimSpace(s.Theme))
	if s.Theme != "light" && s.Theme != "system" {
		s.Theme = "dark"
	}
	s.AccentColor = sanitizeAccentColor(s.AccentColor)

	// Sanitize saved servers (filter out empty hosts)
	validServers := make([]ServerConfig, 0, len(s.SavedServers))
	for i := range s.SavedServers {
		srv := SanitizeServerConfig(s.SavedServers[i])
		if srv.Host == "" {
			continue
		}
		if srv.ID == "" {
			srv.ID = fmt.Sprintf("srv_%d", len(validServers)+1)
		}
		validServers = append(validServers, srv)
	}
	s.SavedServers = validServers

	// Keep ActiveServer and SavedServers in sync
	if s.ActiveServer != nil {
		cleaned := SanitizeServerConfig(*s.ActiveServer)
		s.ActiveServer = &cleaned
		if s.ActiveServer.Host == "" {
			if len(s.SavedServers) > 0 {
				act := s.SavedServers[0]
				s.ActiveServer = &act
			} else {
				s.ActiveServer = nil
			}
		} else {
			if s.ActiveServer.ID == "" {
				s.ActiveServer.ID = "srv_1"
			}
			s.ActiveServer.IsActive = true

			// Find in SavedServers or add
			found := false
			for i := range s.SavedServers {
				if s.SavedServers[i].ID == s.ActiveServer.ID {
					s.SavedServers[i] = *s.ActiveServer
					s.SavedServers[i].IsActive = true
					found = true
				} else {
					s.SavedServers[i].IsActive = false
				}
			}
			if !found {
				s.SavedServers = append(s.SavedServers, *s.ActiveServer)
			}
		}
	} else if len(s.SavedServers) > 0 {
		// Pick active or first
		activeIdx := 0
		for i, srv := range s.SavedServers {
			if srv.IsActive {
				activeIdx = i
				break
			}
		}
		for i := range s.SavedServers {
			s.SavedServers[i].IsActive = (i == activeIdx)
		}
		act := s.SavedServers[activeIdx]
		s.ActiveServer = &act
	}

	// Sanitize torrent sources
	if s.TorrentSources == nil {
		s.TorrentSources = make([]TorrentSourceConfig, 0)
	}
	for i := range s.TorrentSources {
		src := &s.TorrentSources[i]
		if src.ID == "" {
			src.ID = fmt.Sprintf("tsrc_%d", i+1)
		}
		src.Name = strings.TrimSpace(src.Name)
		src.URL = strings.TrimSpace(src.URL)
		if src.Name == "" && src.URL != "" {
			src.Name = src.URL
		}
	}

	// Sanitize allowed countries for torrent downloads
	s.TorrentAllowedCountries = sanitizeCountryCodes(s.TorrentAllowedCountries)

	// Sanitize community P2P settings with safe defaults on first boot
	s.Community.Sanitize()

	// Initialize global country policy & migrate legacy community upload limit once
	if !s.CountryPolicyConfigured {
		s.CountryAllowLAN = true
		s.CountryStrictMode = false
		if s.MaxUploadSpeedKBps == 0 && s.Community.MaxUploadKBps > 0 {
			s.MaxUploadSpeedKBps = s.Community.MaxUploadKBps
		}
		s.CountryPolicyConfigured = true
	}

	// Initialize unified notification settings defaults (inheriting legacy community mute flags once)
	if !s.Notifications.Configured {
		s.Notifications = NotificationSettings{
			Enabled:          !s.Community.MuteDesktopNotify,
			DownloadComplete: true,
			DirectMessages:   true,
			RoomMentions:     true,
			RoomAllMessages:  false,
			Sound:            !s.Community.MuteNotifySound,
			OnlyWhenInactive: false,
			Configured:       true,
		}
	}

	s.MetadataP2P.Sanitize()
}

// Sanitize normalizes CommunitySettings and fills defaults when unset.
func (c *CommunitySettings) Sanitize() {
	if !c.Configured && !c.initialized && c.CatchupHistoryDays == 0 && len(c.SignalingServers) == 0 && c.ActiveSignalingURL == "" && c.MaxActiveSeeding == 0 {
		c.Enabled = true
		c.AllowTurnFallback = true
		c.AutoSeedDownloads = true
		c.MaxActiveSeeding = 5
		c.CatchupHistoryDays = 7
	}
	c.Configured = true
	c.initialized = true

	c.Nickname = strings.TrimSpace(c.Nickname)
	if len([]rune(c.Nickname)) > 32 {
		c.Nickname = string([]rune(c.Nickname)[:32])
	}

	cleanedURLs := make([]string, 0, len(c.SignalingServers))
	seen := make(map[string]struct{})
	for _, raw := range c.SignalingServers {
		u := strings.TrimSpace(raw)
		if u == "" || (!strings.HasPrefix(u, "ws://") && !strings.HasPrefix(u, "wss://")) {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		cleanedURLs = append(cleanedURLs, u)
	}
	c.SignalingServers = cleanedURLs
	c.ActiveSignalingURL = strings.TrimSpace(c.ActiveSignalingURL)
	if c.ActiveSignalingURL != "" && !strings.HasPrefix(c.ActiveSignalingURL, "ws://") && !strings.HasPrefix(c.ActiveSignalingURL, "wss://") {
		c.ActiveSignalingURL = ""
	}
	if c.ActiveSignalingURL == "" && len(c.SignalingServers) > 0 {
		c.ActiveSignalingURL = c.SignalingServers[0]
	} else if c.ActiveSignalingURL != "" {
		if _, ok := seen[c.ActiveSignalingURL]; !ok {
			c.SignalingServers = append([]string{c.ActiveSignalingURL}, c.SignalingServers...)
		}
	}

	if c.CustomSTUNServers == nil {
		c.CustomSTUNServers = []string{}
	}
	if c.MaxUploadKBps < 0 {
		c.MaxUploadKBps = 0
	}
	if c.MaxActiveSeeding < 1 {
		c.MaxActiveSeeding = 5
	} else if c.MaxActiveSeeding > 50 {
		c.MaxActiveSeeding = 50
	}
	if c.CatchupHistoryDays < 1 {
		c.CatchupHistoryDays = 7
	} else if c.CatchupHistoryDays > 90 {
		c.CatchupHistoryDays = 90
	}
	c.CustomVideoPlayerPath = strings.TrimSpace(c.CustomVideoPlayerPath)
	if c.CustomVideoPlayerPath != "" {
		c.CustomVideoPlayerPath = filepath.Clean(c.CustomVideoPlayerPath)
	}
	c.PreferredVideoPlayerID = strings.ToLower(strings.TrimSpace(c.PreferredVideoPlayerID))
}

func sanitizeAccentColor(raw string) string {
	val := strings.ToLower(strings.TrimSpace(raw))
	switch val {
	case "steam", "cobalt", "emerald", "teal", "amber", "rose", "violet", "slate":
		return val
	}
	if len(val) == 7 && val[0] == '#' {
		valid := true
		for i := 1; i < 7; i++ {
			c := val[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				valid = false
				break
			}
		}
		if valid {
			return val
		}
	}
	return "steam"
}

func sanitizeCountryCodes(codes []string) []string {
	if len(codes) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(codes))
	out := make([]string, 0, len(codes))
	for _, raw := range codes {
		c := strings.ToUpper(strings.TrimSpace(raw))
		if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
			continue
		}
		switch c {
		case "ZZ", "XX", "AP", "EU", "A1", "A2", "O1":
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func cleanRemotePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/0" || p == "0" || p == "1 0" || p == "0 0" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	// Strip trailing slashes unless root
	for len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// SanitizeServerConfig cleans and normalizes a ServerConfig.
// It parses URLs/schemes, extracts ports, credentials, and paths from Host,
// and configures defaults for anonymous FTP access.
func SanitizeServerConfig(srv ServerConfig) ServerConfig {
	raw := strings.TrimSpace(srv.Host)
	if raw == "" {
		return srv
	}

	lower := strings.ToLower(raw)
	// 1. Parse and strip scheme
	if strings.HasPrefix(lower, "ftp://") {
		srv.Protocol = "ftp"
		raw = raw[6:]
	} else if strings.HasPrefix(lower, "ftps://") {
		srv.Protocol = "ftps"
		raw = raw[7:]
	} else if strings.HasPrefix(lower, "sftp://") {
		srv.Protocol = "sftp"
		raw = raw[7:]
	} else if strings.HasPrefix(lower, "http://") {
		raw = raw[7:]
	} else if strings.HasPrefix(lower, "https://") {
		raw = raw[8:]
	}

	// 2. Extract path (e.g. host.com/pub/games or host.com\pub\games)
	var extractedPath string
	firstSlash := -1
	for i, r := range raw {
		if r == '/' || r == '\\' {
			firstSlash = i
			break
		}
	}
	if firstSlash != -1 {
		extractedPath = raw[firstSlash:]
		raw = raw[:firstSlash]
	}

	// 3. Extract credentials user:pass@host
	if atIdx := strings.LastIndex(raw, "@"); atIdx != -1 {
		creds := raw[:atIdx]
		raw = raw[atIdx+1:]
		if srv.User == "" {
			if colonIdx := strings.Index(creds, ":"); colonIdx != -1 {
				srv.User = creds[:colonIdx]
				if srv.Password == "" {
					srv.Password = creds[colonIdx+1:]
				}
			} else {
				srv.User = creds
			}
		}
	}

	// 4. Extract port (e.g. host:21)
	if strings.Contains(raw, ":") {
		h, p, err := net.SplitHostPort(raw)
		if err == nil {
			raw = h
			if parsedPort, err := strconv.Atoi(p); err == nil && parsedPort > 0 {
				srv.Port = parsedPort
			}
		} else {
			parts := strings.Split(raw, ":")
			if len(parts) == 2 {
				raw = parts[0]
				if parsedPort, err := strconv.Atoi(parts[1]); err == nil && parsedPort > 0 {
					srv.Port = parsedPort
				}
			}
		}
	}

	srv.Host = strings.Trim(strings.TrimSpace(raw), "/\\")

	// 5. Apply extracted path to RemoteDir if RemoteDir is root or default
	extractedPath = strings.TrimSpace(extractedPath)
	if extractedPath != "" {
		normalized := strings.ReplaceAll(extractedPath, "\\", "/")
		if !strings.HasPrefix(normalized, "/") {
			normalized = "/" + normalized
		}
		if len(normalized) > 1 && strings.HasSuffix(normalized, "/") {
			normalized = strings.TrimSuffix(normalized, "/")
		}
		if srv.RemoteDir == "" || srv.RemoteDir == "/" || srv.RemoteDir == "." || srv.RemoteDir == "0" || srv.RemoteDir == "/0" {
			srv.RemoteDir = normalized
		}
	}

	srv.RemoteDir = cleanRemotePath(srv.RemoteDir)

	// 6. Normalize protocol
	srv.Protocol = strings.ToLower(strings.TrimSpace(srv.Protocol))
	if strings.HasPrefix(strings.ToLower(srv.Host), "ftp.") {
		if srv.Protocol == "sftp" || srv.Protocol == "" {
			srv.Protocol = "ftp"
			srv.Port = 21
		}
	}
	if srv.Protocol != "ftp" && srv.Protocol != "ftps" && srv.Protocol != "sftp" {
		if srv.Port == 21 {
			srv.Protocol = "ftp"
		} else if srv.Port == 990 {
			srv.Protocol = "ftps"
		} else {
			srv.Protocol = "sftp"
		}
	}

	// 7. Normalize port
	if srv.Port <= 0 {
		if srv.Protocol == "ftp" {
			srv.Port = 21
		} else if srv.Protocol == "ftps" {
			srv.Port = 990
		} else {
			srv.Port = 2022
		}
	}

	// 8. Anonymous defaults
	srv.User = strings.TrimSpace(srv.User)
	if srv.Protocol == "ftp" || srv.Protocol == "ftps" {
		if strings.EqualFold(srv.User, "anonymous") || srv.User == "" {
			srv.User = "anonymous"
			if strings.TrimSpace(srv.Password) == "" {
				srv.Password = "anonymous@"
			}
		}
	}

	srv.Name = strings.TrimSpace(srv.Name)
	if srv.Name == "" {
		srv.Name = srv.Host
	}

	return srv
}
