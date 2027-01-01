package main

import (
	"gamevault/pkg/appevents"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/downloader/ddl"
	"gamevault/pkg/geoip"
	"gamevault/pkg/logger"
	"gamevault/pkg/remote"
)

func (a *App) GetSettings() config.AppSettings {
	return a.cfgManager.GetSettings()
}

func (a *App) SaveSettings(settings config.AppSettings) error {
	oldSettings := a.cfgManager.GetSettings()

	// Preserve existing NotificationSettings if caller omitted them (e.g. older partial payload)
	if !settings.Notifications.Configured && oldSettings.Notifications.Configured {
		settings.Notifications = oldSettings.Notifications
	}
	// Keep NotificationSettings and legacy Community mute flags mutually synchronized
	if settings.Notifications.Enabled != oldSettings.Notifications.Enabled {
		settings.Community.MuteDesktopNotify = !settings.Notifications.Enabled
	} else if settings.Community.MuteDesktopNotify != oldSettings.Community.MuteDesktopNotify {
		settings.Notifications.Enabled = !settings.Community.MuteDesktopNotify
	}
	if settings.Notifications.Sound != oldSettings.Notifications.Sound {
		settings.Community.MuteNotifySound = !settings.Notifications.Sound
	} else if settings.Community.MuteNotifySound != oldSettings.Community.MuteNotifySound {
		settings.Notifications.Sound = !settings.Community.MuteNotifySound
	}

	// Keep global MaxUploadSpeedKBps and Community.MaxUploadKBps mutually synchronized
	if settings.MaxUploadSpeedKBps != oldSettings.MaxUploadSpeedKBps {
		settings.Community.MaxUploadKBps = settings.MaxUploadSpeedKBps
	} else if settings.Community.MaxUploadKBps != oldSettings.Community.MaxUploadKBps {
		settings.MaxUploadSpeedKBps = settings.Community.MaxUploadKBps
	}

	// Preserve existing country policy flags if caller omitted CountryPolicyConfigured
	if !settings.CountryPolicyConfigured && oldSettings.CountryPolicyConfigured {
		settings.CountryAllowLAN = oldSettings.CountryAllowLAN
		settings.CountryStrictMode = oldSettings.CountryStrictMode
		settings.CountryPolicyConfigured = true
	}
	if !settings.MetadataP2P.Configured && oldSettings.MetadataP2P.Configured {
		settings.MetadataP2P = oldSettings.MetadataP2P
	}
	if !settings.TorrentUTPConfigured && oldSettings.TorrentUTPConfigured {
		settings.EnableTorrentUTP = oldSettings.EnableTorrentUTP
		settings.TorrentUTPConfigured = true
	}

	if err := a.cfgManager.SaveSettings(settings); err != nil {
		return err
	}
	newSettings := a.cfgManager.GetSettings()

	// Apply shared global download & upload speed limits live
	if oldSettings.MaxSpeedKBps != newSettings.MaxSpeedKBps && a.downloader != nil {
		a.downloader.UpdateSpeedLimit(newSettings.MaxSpeedKBps)
	}
	if oldSettings.MaxUploadSpeedKBps != newSettings.MaxUploadSpeedKBps && a.downloader != nil {
		a.downloader.UpdateUploadSpeedLimit(newSettings.MaxUploadSpeedKBps)
	}
	if oldSettings.MetadataP2P.ImageCacheMaxMB != newSettings.MetadataP2P.ImageCacheMaxMB && a.steamImageCache != nil {
		a.steamImageCache.SetMaxSizeMB(newSettings.MetadataP2P.ImageCacheMaxMB)
	}
	if oldSettings.EnableTorrentUTP != newSettings.EnableTorrentUTP && a.downloader != nil {
		a.downloader.ApplyTorrentUTPSetting(newSettings.EnableTorrentUTP)
	}

	// Apply app-wide GeoIP country policy live across all subsystems (except Steam)
	policyChanged := !slices.Equal(oldSettings.TorrentAllowedCountries, newSettings.TorrentAllowedCountries) ||
		oldSettings.CountryAllowLAN != newSettings.CountryAllowLAN ||
		oldSettings.CountryStrictMode != newSettings.CountryStrictMode
	if policyChanged {
		a.applyCountryPolicy(newSettings)
	}

	// Update logger state if logging setting changed
	if oldSettings.EnableLogs != newSettings.EnableLogs {
		logger.GetLogger().SetEnabled(newSettings.EnableLogs)
		if newSettings.EnableLogs {
			log.Println("[System] Diagnostics logging enabled by user")
		} else {
			log.Println("[System] Diagnostics logging disabled by user")
		}
	}

	// Invalidate catalog cache if active server changed
	if oldSettings.ActiveServer != nil && newSettings.ActiveServer != nil {
		if oldSettings.ActiveServer.ID != newSettings.ActiveServer.ID ||
			oldSettings.ActiveServer.Host != newSettings.ActiveServer.Host ||
			oldSettings.ActiveServer.Protocol != newSettings.ActiveServer.Protocol ||
			oldSettings.ActiveServer.Port != newSettings.ActiveServer.Port ||
			oldSettings.ActiveServer.RemoteDir != newSettings.ActiveServer.RemoteDir {
			a.invalidateCatalogCache()
		}
	} else if (oldSettings.ActiveServer == nil) != (newSettings.ActiveServer == nil) {
		a.invalidateCatalogCache()
	}

	// Invalidate torrent catalog cache and prune games if torrent sources were modified
	torrentSourcesChanged := len(oldSettings.TorrentSources) != len(newSettings.TorrentSources)
	if !torrentSourcesChanged {
		for i := range oldSettings.TorrentSources {
			if oldSettings.TorrentSources[i].ID != newSettings.TorrentSources[i].ID ||
				oldSettings.TorrentSources[i].Enabled != newSettings.TorrentSources[i].Enabled ||
				oldSettings.TorrentSources[i].URL != newSettings.TorrentSources[i].URL {
				torrentSourcesChanged = true
				break
			}
		}
	}
	if torrentSourcesChanged {
		validIDs := make([]string, 0, len(newSettings.TorrentSources))
		for _, s := range newSettings.TorrentSources {
			validIDs = append(validIDs, s.ID)
		}
		if err := a.db.PruneOrphanTorrentGames(validIDs); err != nil {
			log.Printf("[Torrent] Error pruning orphan torrent games in SaveSettings: %v", err)
		}
		a.invalidateTorrentCache()
		a.emitEvent(appevents.TorrentsUpdated, nil)
	}

	// Hot-reload community P2P settings (signaling URL, upload speed limit, enable toggle)
	if a.community != nil {
		a.community.ApplySettings(newSettings.Community)
	}

	// Sync native window theme when theme setting changes
	if oldSettings.Theme != newSettings.Theme {
		a.applyWindowTheme(newSettings.Theme)
	}

	a.emitEvent(appevents.SettingsUpdated, newSettings)
	return nil
}

func (a *App) applyWindowTheme(theme string) {
	mode := strings.ToLower(strings.TrimSpace(theme))
	switch mode {
	case "light":
		a.SetWindowTheme("light")
		a.SetWindowBackgroundColour(242, 244, 247, 255)
	case "system":
		a.SetWindowTheme("system")
	default:
		a.SetWindowTheme("dark")
		a.SetWindowBackgroundColour(7, 8, 10, 255)
	}
}

// UpdateSpeedLimit adjusts global download speed limit dynamically across all download types
func (a *App) UpdateSpeedLimit(kbps int) error {
	settings := a.cfgManager.GetSettings()
	settings.MaxSpeedKBps = kbps
	return a.SaveSettings(settings)
}

// UpdateUploadSpeedLimit adjusts global upload speed limit dynamically (Torrents + Community P2P)
func (a *App) UpdateUploadSpeedLimit(kbps int) error {
	settings := a.cfgManager.GetSettings()
	settings.MaxUploadSpeedKBps = kbps
	settings.Community.MaxUploadKBps = kbps
	return a.SaveSettings(settings)
}

func (a *App) applyCountryPolicy(s config.AppSettings) {
	if a.countryFilter != nil {
		a.countryFilter.SetPolicy(s.TorrentAllowedCountries, s.CountryAllowLAN, s.CountryStrictMode)
	}
	if a.downloader != nil {
		a.downloader.ApplyCountryPolicy()
	}
	if a.community != nil {
		a.community.ApplyCountryPolicy()
	}
	ddl.CloseIdleConnections()
	a.closeSourceHTTPIdle()
	if a.collectionsService != nil {
		a.collectionsService.CloseIdleConnections()
	}
	if a.updater != nil {
		a.updater.CloseIdleConnections()
	}
}

// UpdateTorrentCountries updates the allowed countries whitelist (preserving LAN/strict flags) and enforces it live.
func (a *App) UpdateTorrentCountries(codes []string) error {
	settings := a.cfgManager.GetSettings()
	if codes == nil {
		codes = []string{}
	}
	settings.TorrentAllowedCountries = codes
	return a.SaveSettings(settings)
}

// UpdateCountryPolicy updates allowed countries, LAN allowance, and strict mode atomically and enforces them live.
func (a *App) UpdateCountryPolicy(codes []string, allowLAN, strictMode bool) error {
	settings := a.cfgManager.GetSettings()
	if codes == nil {
		codes = []string{}
	}
	settings.TorrentAllowedCountries = codes
	settings.CountryAllowLAN = allowLAN
	settings.CountryStrictMode = strictMode
	settings.CountryPolicyConfigured = true
	return a.SaveSettings(settings)
}

// GetAvailableCountries returns all countries supported by the active GeoIP database.
func (a *App) GetAvailableCountries() []geoip.CountryInfo {
	if a.countryFilter != nil {
		return a.countryFilter.AvailableCountries()
	}
	if a.downloader != nil {
		return a.downloader.GetAvailableCountries()
	}
	return geoip.AvailableCountries(nil)
}

// GetGeoIPStatus returns the current GeoIP database metadata and app-wide country filter counters.
func (a *App) GetGeoIPStatus() geoip.StatusInfo {
	if a.countryFilter != nil {
		return a.countryFilter.Status()
	}
	if a.downloader != nil {
		return a.downloader.GetGeoIPStatus()
	}
	return geoip.StatusInfo{AllowedCountries: []string{}, BlockedBySubsystem: map[string]uint64{}}
}

// UpdateGeoIPDatabase downloads the latest GeoIP country database and applies it live across all subsystems.
func (a *App) UpdateGeoIPDatabase() (geoip.StatusInfo, error) {
	if a.cfgManager == nil {
		return a.GetGeoIPStatus(), fmt.Errorf("config manager unavailable")
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 90*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 60 * time.Second}
	if a.countryFilter != nil {
		client.Transport = &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         a.countryFilter.ServiceDialContext(),
			TLSHandshakeTimeout: 15 * time.Second,
			IdleConnTimeout:     60 * time.Second,
		}
	}
	newDB, err := geoip.UpdateDatabaseOnDiskWithClient(ctx, a.cfgManager.AppDir(), client)
	if err != nil {
		return a.GetGeoIPStatus(), err
	}
	if a.countryFilter != nil {
		a.countryFilter.SetDatabase(newDB, true)
	}
	if a.downloader != nil {
		a.downloader.ApplyCountryPolicy()
	}
	if a.community != nil {
		a.community.ApplyCountryPolicy()
	}
	v4, v6, cc, _, _ := newDB.Stats()
	log.Printf("[GeoIP] Database updated successfully (IPv4 ranges: %d, IPv6 ranges: %d, Countries: %d)", v4, v6, cc)
	return a.GetGeoIPStatus(), nil
}

// UpdateDownloadPath updates default game download directory and emits settings:updated
func (a *App) UpdateDownloadPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		path = config.GetDefaultDownloadPath()
	}
	settings := a.cfgManager.GetSettings()
	settings.DownloadPath = path
	settings.Sanitize()
	return a.SaveSettings(settings)
}

// SetActiveServer switches active server by ID
func (a *App) SetActiveServer(serverID string) error {
	if err := a.cfgManager.SetActiveServer(serverID); err != nil {
		return err
	}
	a.invalidateCatalogCache()
	settings := a.cfgManager.GetSettings()
	a.emitEvent(appevents.SettingsUpdated, settings)
	return nil
}

// UpsertServer creates or updates a server entry
func (a *App) UpsertServer(srv config.ServerConfig) error {
	srv = config.SanitizeServerConfig(srv)
	if err := a.cfgManager.UpsertServer(srv); err != nil {
		return err
	}
	a.invalidateCatalogCache()
	settings := a.cfgManager.GetSettings()
	a.emitEvent(appevents.SettingsUpdated, settings)
	return nil
}

// DeleteServer removes a server from saved list
func (a *App) DeleteServer(serverID string) error {
	if err := a.cfgManager.DeleteServer(serverID); err != nil {
		return err
	}
	a.invalidateCatalogCache()
	settings := a.cfgManager.GetSettings()
	a.emitEvent(appevents.SettingsUpdated, settings)
	return nil
}

// OpenConfigFolder opens the Ducke configuration/data directory in native explorer
func (a *App) OpenConfigFolder() error {
	path := a.appDataDir
	if path == "" {
		appDir, _ := os.UserConfigDir()
		path = filepath.Join(appDir, "Ducke")
	}
	return a.OpenLocalFolder(path)
}

func (a *App) ImportFileZillaXML(xmlContent string) ([]config.ServerConfig, error) {
	servers, err := config.ParseFileZillaXML([]byte(xmlContent))
	if err != nil {
		return nil, err
	}

	settings := a.cfgManager.GetSettings()
	settings.SavedServers = servers
	if len(servers) > 0 {
		settings.ActiveServer = &servers[0]
	}
	_ = a.SaveSettings(settings)

	return servers, nil
}

// ImportFileZillaFile opens native file dialog to select FileZilla XML and imports it
func (a *App) ImportFileZillaFile() ([]config.ServerConfig, error) {
	filePath, err := a.openFileDialog(
		"Выберите XML файл FileZilla",
		"",
		fileFilter{DisplayName: "XML Files (*.xml)", Pattern: "*.xml"},
		fileFilter{DisplayName: "All Files (*.*)", Pattern: "*.*"},
	)
	if err != nil || filePath == "" {
		return nil, err
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	return a.ImportFileZillaXML(string(content))
}

type ConnectionTestResult struct {
	Success      bool   `json:"success"`
	ProtocolUsed string `json:"protocolUsed"`
	ErrorMessage string `json:"errorMessage"`
	CleanedHost  string `json:"cleanedHost,omitempty"`
	CleanedDir   string `json:"cleanedDir,omitempty"`
	CleanedPort  int    `json:"cleanedPort,omitempty"`
}

func (a *App) TestConnection(cfg config.ServerConfig) ConnectionTestResult {
	cfg = config.SanitizeServerConfig(cfg)
	log.Printf("[Remote] Testing %s connection to %s:%d (user: \"%s\")...",
		strings.ToUpper(cfg.Protocol), cfg.Host, cfg.Port, cfg.User)
	protocol, err := remote.TestServerConnection(cfg)
	if err != nil {
		log.Printf("[Remote] ERROR: Connection test failed: %v", err)
		return ConnectionTestResult{
			Success:      false,
			ErrorMessage: err.Error(),
			CleanedHost:  cfg.Host,
			CleanedDir:   cfg.RemoteDir,
			CleanedPort:  cfg.Port,
		}
	}
	log.Printf("[Remote] Connection test successful via %s", strings.ToUpper(protocol))
	return ConnectionTestResult{
		Success:      true,
		ProtocolUsed: protocol,
		CleanedHost:  cfg.Host,
		CleanedDir:   cfg.RemoteDir,
		CleanedPort:  cfg.Port,
	}
}

// SelectDirectory opens native file explorer dialog to select a folder
func (a *App) SelectDirectory() (string, error) {
	return a.openDirectoryDialog("Select Game Download Folder")
}

// OpenURL opens the specified URL in the system default browser
func (a *App) OpenURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("empty URL")
	}
	if a.wailsApp == nil {
		return fmt.Errorf("application not initialized")
	}
	return a.wailsApp.Browser.OpenURL(rawURL)
}
