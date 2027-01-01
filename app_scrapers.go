package main

import (
	"gamevault/pkg/appevents"
	"fmt"
	"log"
	"strings"

	"gamevault/pkg/config"
	"gamevault/pkg/scrapers"
)

// ScrapersAPI exposes ScrapersAPI RPC methods as a Wails v3 service.
type ScrapersAPI struct {
	app *App
}

func NewScrapersAPI(app *App) *ScrapersAPI {
	return &ScrapersAPI{app: app}
}

func (a *App) initScraperManager() {
	if a.appDataDir == "" {
		return
	}
	a.scraperManager = scrapers.NewManager(a.appDataDir, scrapers.Callbacks{
		OnProgress: func(ev scrapers.RunProgressEvent) {
			a.emitEvent(appevents.ScrapersProgress, ev)
		},
		OnLog: func(line scrapers.LogLine) {
			a.emitEvent(appevents.ScrapersLog, line)
		},
		OnUpdated: func() {
			a.emitEvent(appevents.ScrapersUpdated, nil)
		},
		OnCatalogReady: a.syncScraperOutputToCatalog,
	})
	a.scraperManager.StartScheduler(a.getSyncBaseContext())
}

// syncScraperOutputToCatalog registers or updates a managed TorrentSourceConfig for the scraper output JSON
// and triggers an immediate forced sync into Ducke's SQLite catalog.
func (a *App) syncScraperOutputToCatalog(addonID, sourceID, sourceName, outputPath string) (int, error) {
	if a.cfgManager == nil || a.db == nil {
		return 0, fmt.Errorf("подсистема каталога не инициализирована")
	}

	targetID := ""
	displayName := strings.TrimSpace(sourceName)
	if displayName == "" {
		displayName = addonID + " / " + sourceID
	}

	err := a.cfgManager.MutateTorrentSources(func(sources []config.TorrentSourceConfig) ([]config.TorrentSourceConfig, bool, error) {
		for i := range sources {
			s := &sources[i]
			if s.ManagedByAddon == addonID && s.AddonSourceID == sourceID {
				targetID = s.ID
				changed := false
				if s.URL != outputPath {
					s.URL = outputPath
					changed = true
				}
				if s.Name != displayName {
					s.Name = displayName
					changed = true
				}
				if !s.Enabled {
					s.Enabled = true
					changed = true
				}
				return sources, changed, nil
			}
		}

		targetID = fmt.Sprintf("tsrc_addon_%s_%s", addonID, sourceID)
		sources = append(sources, config.TorrentSourceConfig{
			ID:             targetID,
			Name:           displayName,
			URL:            outputPath,
			Enabled:        true,
			ManagedByAddon: addonID,
			AddonSourceID:  sourceID,
		})
		return sources, true, nil
	})
	if err != nil {
		return 0, fmt.Errorf("не удалось зарегистрировать источник каталога: %w", err)
	}

	item, syncErr := a.SyncTorrentSource(targetID, true)
	if syncErr != nil {
		return 0, syncErr
	}

	count := 0
	if item != nil {
		count = item.Processed
	}
	a.emitEvent(appevents.SettingsUpdated, a.cfgManager.GetSettings())
	log.Printf("[Scrapers] Auto-imported %s/%s (%d items) into catalog source %s", addonID, sourceID, count, targetID)
	return count, nil
}

// GetScraperAddons returns all installed and linked scraper addons.
func (s *ScrapersAPI) GetScraperAddons() []scrapers.AddonView {
	if s.app.scraperManager == nil {
		return []scrapers.AddonView{}
	}
	return s.app.scraperManager.ListAddons()
}

// RefreshScraperAddons rescans the scrapers directory and linked folders.
func (s *ScrapersAPI) RefreshScraperAddons() ([]scrapers.AddonView, error) {
	if s.app.scraperManager == nil {
		return []scrapers.AddonView{}, nil
	}
	if err := s.app.scraperManager.Reload(); err != nil {
		return s.app.scraperManager.ListAddons(), err
	}
	s.app.emitEvent(appevents.ScrapersUpdated, nil)
	return s.app.scraperManager.ListAddons(), nil
}

// InstallScraperFromZip opens a file dialog to choose a scraper addon .zip archive and installs it.
func (s *ScrapersAPI) InstallScraperFromZip() (*scrapers.AddonView, error) {
	if s.app.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	zipPath, err := s.app.openFileDialog(
		"Выберите архив модуля-скрапера (.zip)",
		"",
		fileFilter{DisplayName: "ZIP Archives (*.zip)", Pattern: "*.zip"},
		fileFilter{DisplayName: "All Files (*.*)", Pattern: "*.*"},
	)
	if err != nil || zipPath == "" {
		return nil, err
	}
	return s.app.scraperManager.InstallFromZip(zipPath)
}

// InstallScraperFromFolder opens a directory dialog to link a local addon folder containing manifest.json.
func (s *ScrapersAPI) InstallScraperFromFolder() (*scrapers.AddonView, error) {
	if s.app.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	dirPath, err := s.app.openDirectoryDialog("Выберите папку модуля-скрапера (с manifest.json)")
	if err != nil || dirPath == "" {
		return nil, err
	}
	return s.app.scraperManager.InstallFromFolder(dirPath)
}

// InstallScraperFromURL downloads and installs a scraper addon .zip archive from an HTTP/HTTPS URL.
func (s *ScrapersAPI) InstallScraperFromURL(zipURL string) (*scrapers.AddonView, error) {
	if s.app.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.scraperManager.InstallFromURL(s.app.getSyncBaseContext(), zipURL)
}

// RemoveScraperAddon removes a scraper addon and optionally deletes its managed catalog sources and games.
func (s *ScrapersAPI) RemoveScraperAddon(addonID string, deleteCatalogData bool) error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	if _, err := s.app.scraperManager.RemoveAddon(addonID); err != nil {
		return err
	}

	if deleteCatalogData && s.app.cfgManager != nil {
		var toRemove []string
		for _, s := range s.app.cfgManager.GetSettings().TorrentSources {
			if s.ManagedByAddon == addonID {
				toRemove = append(toRemove, s.ID)
			}
		}
		for _, srcID := range toRemove {
			if err := s.app.RemoveTorrentSource(srcID); err != nil {
				log.Printf("[Scrapers] Error removing managed source %s for addon %s: %v", srcID, addonID, err)
			}
		}
	}
	return nil
}

// SetScraperAddonEnabled toggles an addon's enabled state.
func (s *ScrapersAPI) SetScraperAddonEnabled(addonID string, enabled bool) error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.scraperManager.SetAddonEnabled(addonID, enabled)
}

// UpdateScraperAddonConfig updates schedule, addon-level settings, and source toggles/settings.
func (s *ScrapersAPI) UpdateScraperAddonConfig(req scrapers.ConfigUpdate) error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.scraperManager.UpdateConfig(req)
}

// RunScraperSource starts scraping a single source in the background.
func (s *ScrapersAPI) RunScraperSource(addonID, sourceID, mode string) error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.scraperManager.RunSourceAsync(addonID, sourceID, mode)
}

// RunScraperAddonAll sequentially runs all enabled sources of an addon in the background.
func (s *ScrapersAPI) RunScraperAddonAll(addonID, mode string) error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.scraperManager.RunAddonAllAsync(addonID, mode)
}

// StopScraperRun stops the currently running scraper subprocess tree.
func (s *ScrapersAPI) StopScraperRun() bool {
	if s.app.scraperManager == nil {
		return false
	}
	return s.app.scraperManager.StopCurrentRun()
}

// GetScraperLogs returns buffered log lines from recent scraper executions.
func (s *ScrapersAPI) GetScraperLogs() []scrapers.LogLine {
	if s.app.scraperManager == nil {
		return []scrapers.LogLine{}
	}
	return s.app.scraperManager.GetLogs()
}

// ClearScraperLogs clears the in-memory scraper log buffer.
func (s *ScrapersAPI) ClearScraperLogs() {
	if s.app.scraperManager != nil {
		s.app.scraperManager.ClearLogs()
	}
}

// GetScraperActiveRun returns the current active scraper run progress snapshot.
func (s *ScrapersAPI) GetScraperActiveRun() scrapers.RunProgressEvent {
	if s.app.scraperManager == nil {
		return scrapers.RunProgressEvent{}
	}
	return s.app.scraperManager.GetActiveRun()
}

// OpenScrapersFolder opens the managed scrapers directory in the OS file manager.
func (s *ScrapersAPI) OpenScrapersFolder() error {
	if s.app.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return s.app.OpenLocalFolder(s.app.scraperManager.ScrapersDir())
}

