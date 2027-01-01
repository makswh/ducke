package config

import (
	"encoding/xml"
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
	Configured             bool     `json:"configured,omitempty"`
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
