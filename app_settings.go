package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/geoip"
	"gamevault/pkg/logger"
	"gamevault/pkg/remote"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) GetSettings() config.AppSettings {
	return a.cfgManager.GetSettings()
}

func (a *App) SaveSettings(settings config.AppSettings) error {
	oldSettings := a.cfgManager.GetSettings()
	if err := a.cfgManager.SaveSettings(settings); err != nil {
		return err
	}
	newSettings := a.cfgManager.GetSettings()

	// If speed limit changed, dynamically update active download tasks
	if oldSettings.MaxSpeedKBps != newSettings.MaxSpeedKBps && a.downloader != nil {
		a.downloader.UpdateSpeedLimit(newSettings.MaxSpeedKBps)
	}

	// If torrent country filter changed, apply live to active and future peer connections
	if !slices.Equal(oldSettings.TorrentAllowedCountries, newSettings.TorrentAllowedCountries) && a.downloader != nil {
		a.downloader.UpdateTorrentCountries(newSettings.TorrentAllowedCountries)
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
		a.emitEvent("torrents:updated", nil)
	}

	// Hot-reload community P2P settings (signaling URL, upload speed limit, enable toggle)
	if a.community != nil {
		a.community.ApplySettings(newSettings.Community)
	}

	// Sync native window theme when theme setting changes
	if oldSettings.Theme != newSettings.Theme {
		a.applyWindowTheme(newSettings.Theme)
	}

	a.emitEvent("settings:updated", newSettings)
	return nil
}

func (a *App) applyWindowTheme(theme string) {
	if a.ctx == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "light":
		wailsRuntime.WindowSetLightTheme(a.ctx)
		wailsRuntime.WindowSetBackgroundColour(a.ctx, 243, 245, 248, 255)
	case "system":
		wailsRuntime.WindowSetSystemDefaultTheme(a.ctx)
	default:
		wailsRuntime.WindowSetDarkTheme(a.ctx)
		wailsRuntime.WindowSetBackgroundColour(a.ctx, 7, 8, 10, 255)
	}
}

// UpdateSpeedLimit adjusts speed limit dynamically in config and active downloader
func (a *App) UpdateSpeedLimit(kbps int) error {
	settings := a.cfgManager.GetSettings()
	settings.MaxSpeedKBps = kbps
	return a.SaveSettings(settings)
}

// UpdateTorrentCountries updates the allowed torrent countries whitelist and enforces it immediately.
func (a *App) UpdateTorrentCountries(codes []string) error {
	settings := a.cfgManager.GetSettings()
	if codes == nil {
		codes = []string{}
	}
	settings.TorrentAllowedCountries = codes
	return a.SaveSettings(settings)
}

// GetAvailableCountries returns all countries supported by the active GeoIP database.
func (a *App) GetAvailableCountries() []geoip.CountryInfo {
	if a.downloader == nil {
		return geoip.AvailableCountries(nil)
	}
	return a.downloader.GetAvailableCountries()
}

// GetGeoIPStatus returns the current GeoIP database metadata and country filter counters.
func (a *App) GetGeoIPStatus() geoip.StatusInfo {
	if a.downloader == nil {
		return geoip.StatusInfo{AllowedCountries: []string{}}
	}
	return a.downloader.GetGeoIPStatus()
}

// UpdateGeoIPDatabase downloads the latest GeoIP country database and applies it live.
func (a *App) UpdateGeoIPDatabase() (geoip.StatusInfo, error) {
	if a.downloader == nil {
		return geoip.StatusInfo{AllowedCountries: []string{}}, fmt.Errorf("download manager not initialized")
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 90*time.Second)
	defer cancel()
	return a.downloader.UpdateGeoIPDatabase(ctx)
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
	a.emitEvent("settings:updated", settings)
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
	a.emitEvent("settings:updated", settings)
	return nil
}

// DeleteServer removes a server from saved list
func (a *App) DeleteServer(serverID string) error {
	if err := a.cfgManager.DeleteServer(serverID); err != nil {
		return err
	}
	a.invalidateCatalogCache()
	settings := a.cfgManager.GetSettings()
	a.emitEvent("settings:updated", settings)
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
	filePath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Выберите XML файл FileZilla",
		Filters: []wailsRuntime.FileFilter{
			{
				DisplayName: "XML Files (*.xml)",
				Pattern:     "*.xml",
			},
			{
				DisplayName: "All Files (*.*)",
				Pattern:     "*.*",
			},
		},
	})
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
	selected, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Game Download Folder",
	})
	return selected, err
}

// OpenURL opens the specified URL in the system default browser
func (a *App) OpenURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("empty URL")
	}
	wailsRuntime.BrowserOpenURL(a.ctx, rawURL)
	return nil
}
