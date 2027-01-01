package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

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
	if !settings.Community.Configured && cm.settings.Community.Configured && isZeroCommunitySettings(settings.Community) {
		settings.Community = cm.settings.Community
	}
	if !settings.Notifications.Configured && cm.settings.Notifications.Configured {
		settings.Notifications = cm.settings.Notifications
	}
	settings.Sanitize()
	cm.settings = settings
	return cm.save()
}

func isZeroCommunitySettings(c CommunitySettings) bool {
	return !c.Enabled &&
		c.Nickname == "" &&
		len(c.SignalingServers) == 0 &&
		c.ActiveSignalingURL == "" &&
		len(c.CustomSTUNServers) == 0 &&
		!c.AllowTurnFallback &&
		!c.AutoSeedDownloads &&
		c.MaxUploadKBps == 0 &&
		c.MaxActiveSeeding == 0 &&
		c.CatchupHistoryDays == 0 &&
		!c.MuteNotifySound &&
		!c.MuteDesktopNotify &&
		c.CustomVideoPlayerPath == "" &&
		c.PreferredVideoPlayerID == "" &&
		!c.AlwaysExternalForMKV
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
	dir := filepath.Dir(cm.configPath)
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, 0600)
	if err := os.Rename(tmpPath, cm.configPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
