package config

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// FileZillaXML represents the root structure of FileZilla3.xml export
type FileZillaXML struct {
	XMLName xml.Name          `xml:"FileZilla3"`
	Servers []FileZillaServer `xml:"Servers>Server"`
}

// FileZillaServer represents a server entry in FileZilla XML
type FileZillaServer struct {
	Host      string `xml:"Host"`
	Port      int    `xml:"Port"`
	Protocol  int    `xml:"Protocol"` // 0: FTP, 1: SFTP (SSH), 2: FTPS / TLS
	Type      int    `xml:"Type"`
	User      string `xml:"User"`
	Pass      string `xml:"Pass"`
	Encoding  string `xml:"Pass,attr"` // e.g. "base64"
	Logontype int    `xml:"Logontype"`
	Name      string `xml:"Name"`
	RemoteDir string `xml:"RemoteDir"`
	Comments  string `xml:"Comments"`
}

// ServerConfig is our internal representation of a remote game repository
type ServerConfig struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"` // "sftp" or "ftp"
	User      string `json:"user"`
	Password  string `json:"password,omitempty"`
	RemoteDir string `json:"remoteDir"` // e.g. "/public"
	IsActive  bool   `json:"isActive"`
}

// TorrentSourceConfig represents a remote Hydra-style torrent source list
type TorrentSourceConfig struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	Enabled        bool   `json:"enabled"`
	ItemCount      int    `json:"itemCount"`
	LastSynced     int64  `json:"lastSynced"`
	ETag           string `json:"etag,omitempty"`
	LastModified   string `json:"lastModified,omitempty"`
	LastStatus     string `json:"lastStatus,omitempty"` // "ok", "not_modified", "error"
	LastError      string `json:"lastError,omitempty"`
	ManagedByAddon string `json:"managedByAddon,omitempty"`
	AddonSourceID  string `json:"addonSourceId,omitempty"`
}

// CommunitySettings configures the P2P E2EE Community feature.
type CommunitySettings struct {
	Enabled            bool     `json:"enabled"`
	Nickname           string   `json:"nickname"`
	SignalingServers   []string `json:"signalingServers"`
	ActiveSignalingURL string   `json:"activeSignalingUrl"`
	CustomSTUNServers  []string `json:"customStunServers"`
	AllowTurnFallback  bool     `json:"allowTurnFallback"`
	AutoSeedDownloads  bool     `json:"autoSeedDownloads"`
	MaxUploadKBps      int      `json:"maxUploadKBps"`
	MaxActiveSeeding   int      `json:"maxActiveSeeding"`
	CatchupHistoryDays int      `json:"catchupHistoryDays"`
	MuteNotifySound        bool     `json:"muteNotifySound"`
	MuteDesktopNotify      bool     `json:"muteDesktopNotify"`
	CustomVideoPlayerPath  string   `json:"customVideoPlayerPath,omitempty"`
	PreferredVideoPlayerID string   `json:"preferredVideoPlayerId,omitempty"`
	AlwaysExternalForMKV   bool     `json:"alwaysExternalForMkv,omitempty"`
	initialized            bool
}

// NotificationSettings configures native OS notifications and sound alerts.
type NotificationSettings struct {
	Enabled          bool `json:"enabled"`
	DownloadComplete bool `json:"downloadComplete"`
	DirectMessages   bool `json:"directMessages"`
	RoomMentions     bool `json:"roomMentions"`
	RoomAllMessages  bool `json:"roomAllMessages"`
	Sound            bool `json:"sound"`
	OnlyWhenInactive bool `json:"onlyWhenInactive"`
	Configured       bool `json:"configured,omitempty"`
}

// MetadataP2PSettings configures secure automatic P2P exchange of Steam/SGDB metadata, reviews, and image cache.
type MetadataP2PSettings struct {
	Enabled         bool     `json:"enabled"`
	CommunityOnly   bool     `json:"communityOnly"`
	TrustMode       string   `json:"trustMode"` // "all_rooms" | "moderators_only" | "selected_rooms"
	TrustedRoomIDs  []string `json:"trustedRoomIds"`
	PublicQuorum    int      `json:"publicQuorum"`    // default 2, min 2
	ImageCacheMaxMB int      `json:"imageCacheMaxMb"` // default 1024, clamped [128, 10240]
	Configured      bool     `json:"configured,omitempty"`
}

func defaultMetadataP2PSettings() MetadataP2PSettings {
	return MetadataP2PSettings{
		Enabled:         true,
		CommunityOnly:   false,
		TrustMode:       "all_rooms",
		TrustedRoomIDs:  []string{},
		PublicQuorum:    2,
		ImageCacheMaxMB: 1024,
		Configured:      true,
	}
}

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

// AppSettings contains global user preferences
type AppSettings struct {
	DownloadPath            string                `json:"downloadPath"`
	MaxConcurrentFiles      int                   `json:"maxConcurrentFiles"`
	MaxSpeedKBps            int                   `json:"maxSpeedKBps"`       // 0 = unlimited, shared across all downloads
	MaxUploadSpeedKBps      int                   `json:"maxUploadSpeedKBps"` // 0 = unlimited, shared across Torrents + P2P
	Theme                   string                `json:"theme"`              // "dark", "light", or "system"
	AccentColor             string                `json:"accentColor"`        // preset ID or "#rrggbb"
	SteamDeckMode           bool                  `json:"steamDeckMode"`
	SteamApiKey             string                `json:"steamApiKey"`         // Optional Steam Web API key
	EnableLogs              bool                  `json:"enableLogs"`          // Toggle system diagnostics logging
	AutoExtractArchives     bool                  `json:"autoExtractArchives"` // Auto extract archives after download
	EnableTorrentUTP        bool                  `json:"enableTorrentUtp"`    // Enable uTP transport (defaults false on !cgo/Windows)
	TorrentUTPConfigured    bool                  `json:"torrentUtpConfigured,omitempty"`
	AutoCheckUpdates        bool                  `json:"autoCheckUpdates"` // Auto check for updates on startup
	ActiveServer            *ServerConfig         `json:"activeServer,omitempty"`
	SavedServers            []ServerConfig        `json:"savedServers"`
	TorrentSources          []TorrentSourceConfig `json:"torrentSources"`
	TorrentAllowedCountries []string              `json:"torrentAllowedCountries"`
	CountryAllowLAN         bool                  `json:"countryAllowLan"`
	CountryStrictMode       bool                  `json:"countryStrictMode"`
	CountryPolicyConfigured bool                  `json:"countryPolicyConfigured,omitempty"`
	Community               CommunitySettings     `json:"community"`
	Notifications           NotificationSettings  `json:"notifications"`
	MetadataP2P             MetadataP2PSettings   `json:"metadataP2p"`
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
	if !c.initialized && c.CatchupHistoryDays == 0 && len(c.SignalingServers) == 0 && c.ActiveSignalingURL == "" && c.MaxActiveSeeding == 0 {
		c.Enabled = true
		c.AllowTurnFallback = true
		c.AutoSeedDownloads = true
		c.MaxActiveSeeding = 5
		c.CatchupHistoryDays = 7
	}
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

type ConfigManager struct {
	mu         sync.RWMutex
	configPath string
	settings   AppSettings
}

func NewConfigManager(appDir string) (*ConfigManager, error) {
	if err := os.MkdirAll(appDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create config dir: %w", err)
	}

	cfgPath := filepath.Join(appDir, "config.json")
	cm := &ConfigManager{
		configPath: cfgPath,
		settings: AppSettings{
			DownloadPath:            GetDefaultDownloadPath(),
			MaxConcurrentFiles:      4,
			MaxSpeedKBps:            0,
			MaxUploadSpeedKBps:      0,
			Theme:                   "dark",
			AccentColor:             "steam",
			SteamDeckMode:           IsSteamDeckEnvironment(),
			AutoExtractArchives:     true,
			EnableTorrentUTP:        DefaultEnableTorrentUTP(),
			TorrentUTPConfigured:    true,
			AutoCheckUpdates:        true,
			SavedServers:            make([]ServerConfig, 0),
			TorrentAllowedCountries: make([]string, 0),
			CountryAllowLAN:         true,
			CountryStrictMode:       false,
			CountryPolicyConfigured: true,
			MetadataP2P:             defaultMetadataP2PSettings(),
		},
	}

	if err := cm.load(); err != nil {
		cm.settings.Sanitize()
		_ = cm.save()
	} else {
		oldJSON, _ := json.Marshal(cm.settings)
		cm.settings.Sanitize()
		newJSON, _ := json.Marshal(cm.settings)
		if string(oldJSON) != string(newJSON) {
			_ = cm.save()
		}
	}

	return cm, nil
}

// AppDir returns the configuration/data directory path.
func (cm *ConfigManager) AppDir() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return filepath.Dir(cm.configPath)
}

func (cm *ConfigManager) GetSettings() AppSettings {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	cp := cm.settings
	if cm.settings.TorrentSources != nil {
		cp.TorrentSources = make([]TorrentSourceConfig, len(cm.settings.TorrentSources))
		copy(cp.TorrentSources, cm.settings.TorrentSources)
	}
	if cm.settings.SavedServers != nil {
		cp.SavedServers = make([]ServerConfig, len(cm.settings.SavedServers))
		copy(cp.SavedServers, cm.settings.SavedServers)
	}
	if cm.settings.TorrentAllowedCountries != nil {
		cp.TorrentAllowedCountries = make([]string, len(cm.settings.TorrentAllowedCountries))
		copy(cp.TorrentAllowedCountries, cm.settings.TorrentAllowedCountries)
	}
	if cm.settings.MetadataP2P.TrustedRoomIDs != nil {
		cp.MetadataP2P.TrustedRoomIDs = make([]string, len(cm.settings.MetadataP2P.TrustedRoomIDs))
		copy(cp.MetadataP2P.TrustedRoomIDs, cm.settings.MetadataP2P.TrustedRoomIDs)
	}
	if cm.settings.ActiveServer != nil {
		act := *cm.settings.ActiveServer
		cp.ActiveServer = &act
	}
	return cp
}

func (cm *ConfigManager) SaveSettings(settings AppSettings) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	// Prevent accidental wipeout of torrent sources or allowed countries only if caller omitted the field (nil)
	if settings.TorrentSources == nil && len(cm.settings.TorrentSources) > 0 {
		settings.TorrentSources = cm.settings.TorrentSources
	}
	if settings.TorrentAllowedCountries == nil && len(cm.settings.TorrentAllowedCountries) > 0 {
		settings.TorrentAllowedCountries = cm.settings.TorrentAllowedCountries
	}
	if !settings.CountryPolicyConfigured && cm.settings.CountryPolicyConfigured {
		settings.CountryAllowLAN = cm.settings.CountryAllowLAN
		settings.CountryStrictMode = cm.settings.CountryStrictMode
		settings.CountryPolicyConfigured = true
	}
	if !settings.MetadataP2P.Configured && cm.settings.MetadataP2P.Configured {
		settings.MetadataP2P = cm.settings.MetadataP2P
	}
	settings.Sanitize()
	cm.settings = settings
	return cm.save()
}

// UpdateMetadataP2PSettings normalizes and persists P2P metadata/cache exchange settings.
func (cm *ConfigManager) UpdateMetadataP2PSettings(cfg MetadataP2PSettings) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cfg.Configured = true
	cfg.Sanitize()
	cm.settings.MetadataP2P = cfg
	cm.settings.Sanitize()
	return cm.save()
}

// SetTorrentAllowedCountries replaces and persists the allowed torrent countries whitelist.
func (cm *ConfigManager) SetTorrentAllowedCountries(codes []string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if codes == nil {
		codes = make([]string, 0)
	}
	cm.settings.TorrentAllowedCountries = codes
	cm.settings.Sanitize()
	return cm.save()
}

// SetCountryPolicy atomically updates the allowed countries list, LAN allowance, and strict mode flag.
func (cm *ConfigManager) SetCountryPolicy(codes []string, allowLAN, strictMode bool) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if codes == nil {
		codes = make([]string, 0)
	}
	cm.settings.TorrentAllowedCountries = codes
	cm.settings.CountryAllowLAN = allowLAN
	cm.settings.CountryStrictMode = strictMode
	cm.settings.CountryPolicyConfigured = true
	cm.settings.Sanitize()
	return cm.save()
}

// SetTorrentSources replaces and persists the torrent sources list
func (cm *ConfigManager) SetTorrentSources(sources []TorrentSourceConfig) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if sources == nil {
		sources = make([]TorrentSourceConfig, 0)
	}
	cm.settings.TorrentSources = sources
	cm.settings.Sanitize()
	return cm.save()
}

// UpdateTorrentSources atomically updates torrent sources without overwriting unrelated settings.
func (cm *ConfigManager) UpdateTorrentSources(fn func(sources []TorrentSourceConfig) bool) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	next := make([]TorrentSourceConfig, len(cm.settings.TorrentSources))
	copy(next, cm.settings.TorrentSources)
	if !fn(next) {
		return nil
	}
	cm.settings.TorrentSources = next
	cm.settings.Sanitize()
	return cm.save()
}

// MutateTorrentSources atomically transforms and persists the torrent sources list without lost updates.
func (cm *ConfigManager) MutateTorrentSources(fn func(sources []TorrentSourceConfig) ([]TorrentSourceConfig, bool, error)) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	base := make([]TorrentSourceConfig, len(cm.settings.TorrentSources))
	copy(base, cm.settings.TorrentSources)
	updated, changed, err := fn(base)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if updated == nil {
		updated = make([]TorrentSourceConfig, 0)
	}
	cm.settings.TorrentSources = updated
	cm.settings.Sanitize()
	return cm.save()
}

// SetActiveServer switches active server by ID
func (cm *ConfigManager) SetActiveServer(serverID string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	found := false
	for i := range cm.settings.SavedServers {
		if cm.settings.SavedServers[i].ID == serverID {
			cm.settings.SavedServers[i].IsActive = true
			act := cm.settings.SavedServers[i]
			cm.settings.ActiveServer = &act
			found = true
		} else {
			cm.settings.SavedServers[i].IsActive = false
		}
	}

	if !found {
		return fmt.Errorf("server with ID %q not found", serverID)
	}

	return cm.save()
}

// UpsertServer adds or updates a server entry in SavedServers
func (cm *ConfigManager) UpsertServer(srv ServerConfig) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if srv.ID == "" {
		srv.ID = fmt.Sprintf("srv_%d", len(cm.settings.SavedServers)+1)
	}

	srv.RemoteDir = cleanRemotePath(srv.RemoteDir)
	found := false
	for i := range cm.settings.SavedServers {
		if cm.settings.SavedServers[i].ID == srv.ID {
			cm.settings.SavedServers[i] = srv
			found = true
			if srv.IsActive || (cm.settings.ActiveServer != nil && cm.settings.ActiveServer.ID == srv.ID) {
				act := srv
				act.IsActive = true
				cm.settings.ActiveServer = &act
			}
			break
		}
	}

	if !found {
		if len(cm.settings.SavedServers) == 0 || srv.IsActive {
			srv.IsActive = true
			act := srv
			cm.settings.ActiveServer = &act
		}
		cm.settings.SavedServers = append(cm.settings.SavedServers, srv)
	}

	cm.settings.Sanitize()
	return cm.save()
}

// DeleteServer removes a server from SavedServers
func (cm *ConfigManager) DeleteServer(serverID string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	newServers := make([]ServerConfig, 0, len(cm.settings.SavedServers))
	for _, s := range cm.settings.SavedServers {
		if s.ID != serverID {
			newServers = append(newServers, s)
		}
	}

	cm.settings.SavedServers = newServers
	if cm.settings.ActiveServer != nil && cm.settings.ActiveServer.ID == serverID {
		cm.settings.ActiveServer = nil
		if len(newServers) > 0 {
			newServers[0].IsActive = true
			act := newServers[0]
			cm.settings.ActiveServer = &act
		}
	}

	cm.settings.Sanitize()
	return cm.save()
}

func (cm *ConfigManager) load() error {
	data, err := os.ReadFile(cm.configPath)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &cm.settings)
}

func (cm *ConfigManager) save() error {
	data, err := json.MarshalIndent(cm.settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cm.configPath, data, 0644)
}

// ParseFileZillaXML parses raw XML from a FileZilla 3.x configuration or export
func ParseFileZillaXML(xmlData []byte) ([]ServerConfig, error) {
	var fz FileZillaXML
	if err := xml.Unmarshal(xmlData, &fz); err != nil {
		// Try parsing if root element is different or nested under <RecentServers>
		type AltFileZillaXML struct {
			Servers []FileZillaServer `xml:"*"`
		}
		var alt AltFileZillaXML
		if err2 := xml.Unmarshal(xmlData, &alt); err2 != nil {
			return nil, fmt.Errorf("failed to parse FileZilla XML: %w", err)
		}
		fz.Servers = alt.Servers
	}

	var configs []ServerConfig
	for i, s := range fz.Servers {
		if s.Host == "" {
			continue
		}

		// Decode Base64 password if encoded or check base64 format
		plainPassword := DecodePassword(s.Pass)

		// Protocol mapping: 1 is SFTP in FileZilla, 0 is standard FTP
		protocol := "ftp"
		port := s.Port
		if s.Protocol == 1 || port == 2022 || port == 22 {
			protocol = "sftp"
			if port == 0 {
				port = 2022
			}
		} else {
			if port == 0 {
				port = 21
			}
		}

		remoteDir := CleanFileZillaRemoteDir(s.RemoteDir)

		name := s.Name
		if name == "" {
			name = fmt.Sprintf("%s (%s:%d)", s.Host, protocol, port)
		}

		configs = append(configs, ServerConfig{
			ID:        fmt.Sprintf("server_%d", i+1),
			Name:      name,
			Host:      s.Host,
			Port:      port,
			Protocol:  protocol,
			User:      s.User,
			Password:  plainPassword,
			RemoteDir: remoteDir,
			IsActive:  i == 0,
		})
	}

	if len(configs) == 0 {
		return nil, fmt.Errorf("no valid servers found in XML")
	}

	return configs, nil
}

// DecodePassword attempts base64 decode if applicable, else returns string as is
func DecodePassword(pass string) string {
	pass = strings.TrimSpace(pass)
	if pass == "" {
		return ""
	}

	// Try base64 standard decode
	decoded, err := base64.StdEncoding.DecodeString(pass)
	if err == nil && len(decoded) > 0 {
		return string(decoded)
	}

	return pass
}

// CleanFileZillaRemoteDir properly converts FileZilla's internal directory format
func CleanFileZillaRemoteDir(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/0" || raw == "0" || raw == "1 0" || raw == "0 0" {
		return "/"
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	parts := strings.Fields(raw)
	if len(parts) < 3 {
		return "/"
	}

	var segments []string
	for i := 3; i < len(parts); i += 2 {
		seg := strings.TrimSpace(parts[i])
		if seg != "" && seg != "0" {
			segments = append(segments, seg)
		}
	}

	if len(segments) == 0 {
		return "/"
	}
	return "/" + strings.Join(segments, "/")
}

// GetDefaultDownloadPath resolves the optimal game storage directory for the target platform
func GetDefaultDownloadPath() string {
	if runtime.GOOS == "windows" {
		return "C:\\Ducke"
	}

	// 1. Check if SteamOS / Steam Deck MicroSD card is mounted
	microSDs := []string{
		"/run/media/mmcblk0p1",
		"/run/media/deck",
		"/media/mmcblk0p1",
		"/run/host/run/media/mmcblk0p1",
		"/var/run/host/run/media/mmcblk0p1",
	}
	for _, p := range microSDs {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			if p == "/run/media/deck" {
				if entries, rErr := os.ReadDir(p); rErr == nil {
					for _, e := range entries {
						if e.IsDir() {
							return filepath.Join(p, e.Name(), "Games", "Ducke")
						}
					}
				}
			} else {
				return filepath.Join(p, "Games", "Ducke")
			}
		}
	}

	// 2. Standard SteamOS / Linux Games directory (Lutris, Heroic, Steam convention)
	home := os.Getenv("HOME")
	if home == "" {
		if userHome, err := os.UserHomeDir(); err == nil {
			home = userHome
		}
	}
	if home == "" && IsSteamDeckEnvironment() {
		home = "/home/deck"
	}
	if home != "" {
		return filepath.Join(home, "Games", "Ducke")
	}

	return "/home/deck/Games/Ducke"
}

// IsSteamDeckEnvironment detects if running on Steam Deck / SteamOS (direct or containerized)
func IsSteamDeckEnvironment() bool {
	// 1. Check direct and Flatpak host os-release
	osReleasePaths := []string{
		"/etc/os-release",
		"/run/host/etc/os-release",
		"/var/run/host/etc/os-release",
	}
	for _, p := range osReleasePaths {
		if data, err := os.ReadFile(p); err == nil {
			content := strings.ToLower(string(data))
			if strings.Contains(content, "steamos") || strings.Contains(content, "valve") {
				return true
			}
		}
	}

	// 2. Check environment variables
	if os.Getenv("SteamDeck") == "1" || os.Getenv("STEAM_DECK") == "1" {
		return true
	}

	// 3. Check DMI product name (Jupiter = LCD Deck, Galileo = OLED Deck)
	dmiPaths := []string{
		"/sys/devices/virtual/dmi/id/product_name",
		"/run/host/sys/devices/virtual/dmi/id/product_name",
		"/var/run/host/sys/devices/virtual/dmi/id/product_name",
	}
	for _, p := range dmiPaths {
		if data, err := os.ReadFile(p); err == nil {
			prod := strings.ToLower(string(data))
			if strings.Contains(prod, "jupiter") || strings.Contains(prod, "galileo") {
				return true
			}
		}
	}

	// 4. Check user "deck" or /home/deck
	if fi, err := os.Stat("/home/deck"); err == nil && fi.IsDir() {
		return true
	}

	return false
}
