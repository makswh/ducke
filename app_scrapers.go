package main

import (
	"fmt"
	"log"
	"strings"

	"gamevault/pkg/config"
	"gamevault/pkg/scrapers"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) initScraperManager() {
	if a.appDataDir == "" {
		return
	}
	a.scraperManager = scrapers.NewManager(a.appDataDir, scrapers.Callbacks{
		OnProgress: func(ev scrapers.RunProgressEvent) {
			a.emitEvent("scrapers:progress", ev)
		},
		OnLog: func(line scrapers.LogLine) {
			a.emitEvent("scrapers:log", line)
		},
		OnUpdated: func() {
			a.emitEvent("scrapers:updated", nil)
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
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
	}
	log.Printf("[Scrapers] Auto-imported %s/%s (%d items) into catalog source %s", addonID, sourceID, count, targetID)
	return count, nil
}

// GetScraperAddons returns all installed and linked scraper addons.
func (a *App) GetScraperAddons() []scrapers.AddonView {
	if a.scraperManager == nil {
		return []scrapers.AddonView{}
	}
	return a.scraperManager.ListAddons()
}

// RefreshScraperAddons rescans the scrapers directory and linked folders.
func (a *App) RefreshScraperAddons() ([]scrapers.AddonView, error) {
	if a.scraperManager == nil {
		return []scrapers.AddonView{}, nil
	}
	if err := a.scraperManager.Reload(); err != nil {
		return a.scraperManager.ListAddons(), err
	}
	a.emitEvent("scrapers:updated", nil)
	return a.scraperManager.ListAddons(), nil
}

// InstallScraperFromZip opens a file dialog to choose a scraper addon .zip archive and installs it.
func (a *App) InstallScraperFromZip() (*scrapers.AddonView, error) {
	if a.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	zipPath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Выберите архив модуля-скрапера (.zip)",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "ZIP Archives (*.zip)", Pattern: "*.zip"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || zipPath == "" {
		return nil, err
	}
	return a.scraperManager.InstallFromZip(zipPath)
}

// InstallScraperFromFolder opens a directory dialog to link a local addon folder containing manifest.json.
func (a *App) InstallScraperFromFolder() (*scrapers.AddonView, error) {
	if a.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	dirPath, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Выберите папку модуля-скрапера (с manifest.json)",
	})
	if err != nil || dirPath == "" {
		return nil, err
	}
	return a.scraperManager.InstallFromFolder(dirPath)
}

// InstallScraperFromURL downloads and installs a scraper addon .zip archive from an HTTP/HTTPS URL.
func (a *App) InstallScraperFromURL(zipURL string) (*scrapers.AddonView, error) {
	if a.scraperManager == nil {
		return nil, fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.scraperManager.InstallFromURL(a.getSyncBaseContext(), zipURL)
}

// RemoveScraperAddon removes a scraper addon and optionally deletes its managed catalog sources and games.
func (a *App) RemoveScraperAddon(addonID string, deleteCatalogData bool) error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	if _, err := a.scraperManager.RemoveAddon(addonID); err != nil {
		return err
	}

	if deleteCatalogData && a.cfgManager != nil {
		var toRemove []string
		for _, s := range a.cfgManager.GetSettings().TorrentSources {
			if s.ManagedByAddon == addonID {
				toRemove = append(toRemove, s.ID)
			}
		}
		for _, srcID := range toRemove {
			if err := a.RemoveTorrentSource(srcID); err != nil {
				log.Printf("[Scrapers] Error removing managed source %s for addon %s: %v", srcID, addonID, err)
			}
		}
	}
	return nil
}

// SetScraperAddonEnabled toggles an addon's enabled state.
func (a *App) SetScraperAddonEnabled(addonID string, enabled bool) error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.scraperManager.SetAddonEnabled(addonID, enabled)
}

// UpdateScraperAddonConfig updates schedule, addon-level settings, and source toggles/settings.
func (a *App) UpdateScraperAddonConfig(req scrapers.ConfigUpdate) error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.scraperManager.UpdateConfig(req)
}

// RunScraperSource starts scraping a single source in the background.
func (a *App) RunScraperSource(addonID, sourceID, mode string) error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.scraperManager.RunSourceAsync(addonID, sourceID, mode)
}

// RunScraperAddonAll sequentially runs all enabled sources of an addon in the background.
func (a *App) RunScraperAddonAll(addonID, mode string) error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.scraperManager.RunAddonAllAsync(addonID, mode)
}

// StopScraperRun stops the currently running scraper subprocess tree.
func (a *App) StopScraperRun() bool {
	if a.scraperManager == nil {
		return false
	}
	return a.scraperManager.StopCurrentRun()
}

// GetScraperLogs returns buffered log lines from recent scraper executions.
func (a *App) GetScraperLogs() []scrapers.LogLine {
	if a.scraperManager == nil {
		return []scrapers.LogLine{}
	}
	return a.scraperManager.GetLogs()
}

// ClearScraperLogs clears the in-memory scraper log buffer.
func (a *App) ClearScraperLogs() {
	if a.scraperManager != nil {
		a.scraperManager.ClearLogs()
	}
}

// GetScraperActiveRun returns the current active scraper run progress snapshot.
func (a *App) GetScraperActiveRun() scrapers.RunProgressEvent {
	if a.scraperManager == nil {
		return scrapers.RunProgressEvent{}
	}
	return a.scraperManager.GetActiveRun()
}

// OpenScrapersFolder opens the managed scrapers directory in the OS file manager.
func (a *App) OpenScrapersFolder() error {
	if a.scraperManager == nil {
		return fmt.Errorf("менеджер модулей не инициализирован")
	}
	return a.OpenLocalFolder(a.scraperManager.ScrapersDir())
}
