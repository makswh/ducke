package main

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) GetTorrentSources() []config.TorrentSourceConfig {
	return a.cfgManager.GetSettings().TorrentSources
}

type hydraFetchResult struct {
	SourceFile   *database.HydraSourceFile
	SourceName   string
	ETag         string
	LastModified string
	NotModified  bool
}

func (a *App) getSourcesCacheDir() string {
	base := a.appDataDir
	if base == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			base = filepath.Join(dir, "Ducke")
		} else {
			base = "."
		}
	}
	cacheDir := filepath.Join(base, "sources_cache")
	_ = os.MkdirAll(cacheDir, 0755)
	return cacheDir
}

// fetchHydraSource downloads, validates, and parses a JSON source catalog with HTTP compression, caching and streaming
func (a *App) fetchHydraSource(sourceURL string, currentETag, currentLastModified string) (*hydraFetchResult, error) {
	sourceURL = strings.TrimSpace(sourceURL)
	if sourceURL == "" {
		return nil, fmt.Errorf("URL или путь к источнику не может быть пустым")
	}

	isHTTP := strings.HasPrefix(sourceURL, "http://") || strings.HasPrefix(sourceURL, "https://")
	cacheDir := a.getSourcesCacheDir()

	if isHTTP {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(sourceURL)))
		cachePath := filepath.Join(cacheDir, hash+".json")

		client := &http.Client{Timeout: 45 * time.Second}
		req, errReq := http.NewRequest("GET", sourceURL, nil)
		if errReq != nil {
			return nil, fmt.Errorf("ошибка создания запроса: %w", errReq)
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Ducke/1.0")
		req.Header.Set("Accept-Encoding", "gzip, deflate")

		if currentETag != "" {
			req.Header.Set("If-None-Match", currentETag)
		}
		if currentLastModified != "" {
			req.Header.Set("If-Modified-Since", currentLastModified)
		}

		resp, errDo := client.Do(req)
		if errDo != nil {
			// If network request failed, check if we have a cached local copy as fallback
			if _, statErr := os.Stat(cachePath); statErr == nil {
				log.Printf("[Torrent] Network fetch failed (%v), loading from cached fallback: %s", errDo, cachePath)
				return parseSourceFromFile(cachePath, sourceURL, currentETag, currentLastModified)
			}
			return nil, fmt.Errorf("не удалось загрузить источник: %w", errDo)
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusNotModified {
			return &hydraFetchResult{
				NotModified:  true,
				ETag:         currentETag,
				LastModified: currentLastModified,
			}, nil
		}

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("сервер вернул статус %d", resp.StatusCode)
		}

		newETag := resp.Header.Get("ETag")
		newLM := resp.Header.Get("Last-Modified")

		var reader io.Reader = io.LimitReader(resp.Body, 500<<20)
		if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
			gzReader, errGz := gzip.NewReader(reader)
			if errGz != nil {
				return nil, fmt.Errorf("ошибка распаковки gzip: %w", errGz)
			}
			defer gzReader.Close()
			reader = gzReader
		}

		// Stream simultaneously to a temp cache file and json.Decoder
		tmpCachePath := cachePath + fmt.Sprintf(".tmp_%d", time.Now().UnixNano())
		cacheFile, errCreate := os.Create(tmpCachePath)
		var teeReader io.Reader = reader
		if errCreate == nil {
			teeReader = io.TeeReader(reader, cacheFile)
		}

		var hf database.HydraSourceFile
		dec := json.NewDecoder(teeReader)
		if err := dec.Decode(&hf); err != nil {
			if cacheFile != nil {
				cacheFile.Close()
				_ = os.Remove(tmpCachePath)
			}
			return nil, fmt.Errorf("неверный формат источника: %w", err)
		}

		if cacheFile != nil {
			cacheFile.Close()
			_ = os.Rename(tmpCachePath, cachePath)
		}

		if len(hf.Downloads) == 0 {
			return nil, fmt.Errorf("источник не содержит раздач")
		}

		sourceName := strings.TrimSpace(hf.Name)
		if sourceName == "" {
			cleanName := filepath.Base(sourceURL)
			sourceName = strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
			if sourceName == "" {
				sourceName = "Пользовательский источник"
			}
		}

		return &hydraFetchResult{
			SourceFile:   &hf,
			SourceName:   sourceName,
			ETag:         newETag,
			LastModified: newLM,
			NotModified:  false,
		}, nil
	}

	// Local file
	filePath := strings.TrimPrefix(sourceURL, "file:///")
	filePath = strings.TrimPrefix(filePath, "file://")

	return parseSourceFromFile(filePath, sourceURL, currentETag, currentLastModified)
}

func parseSourceFromFile(filePath, sourceURL, currentETag, currentLastModified string) (*hydraFetchResult, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения локального файла: %w", err)
	}
	defer file.Close()

	stat, errStat := file.Stat()
	if errStat == nil {
		fileModTime := stat.ModTime().UTC().Format(http.TimeFormat)
		if currentLastModified != "" && currentLastModified == fileModTime {
			return &hydraFetchResult{
				NotModified:  true,
				LastModified: currentLastModified,
			}, nil
		}
		currentLastModified = fileModTime
	}

	bufReader := bufio.NewReaderSize(file, 64*1024)
	var hf database.HydraSourceFile
	dec := json.NewDecoder(bufReader)
	if err := dec.Decode(&hf); err != nil {
		return nil, fmt.Errorf("неверный формат источника: %w", err)
	}

	if len(hf.Downloads) == 0 {
		return nil, fmt.Errorf("источник не содержит раздач")
	}

	sourceName := strings.TrimSpace(hf.Name)
	if sourceName == "" {
		cleanName := filepath.Base(filePath)
		sourceName = strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
		if sourceName == "" {
			sourceName = "Пользовательский источник"
		}
	}

	return &hydraFetchResult{
		SourceFile:   &hf,
		SourceName:   sourceName,
		LastModified: currentLastModified,
		NotModified:  false,
	}, nil
}

func (a *App) AddTorrentSource(sourceURL string) (*config.TorrentSourceConfig, error) {
	sourceURL = strings.TrimSpace(sourceURL)
	if sourceURL == "" {
		return nil, fmt.Errorf("URL источника не может быть пустым")
	}

	settings := a.cfgManager.GetSettings()
	for _, s := range settings.TorrentSources {
		if strings.EqualFold(strings.TrimSpace(s.URL), sourceURL) {
			return nil, fmt.Errorf("источник с таким URL уже добавлен (\"%s\")", s.Name)
		}
	}

	res, err := a.fetchHydraSource(sourceURL, "", "")
	if err != nil {
		return nil, err
	}

	sourceID := fmt.Sprintf("tsrc_%d", time.Now().UnixNano())

	if err := a.db.UpsertTorrentGames(sourceID, res.SourceName, res.SourceFile.Downloads); err != nil {
		return nil, fmt.Errorf("ошибка сохранения раздач в базу: %w", err)
	}

	srcConfig := config.TorrentSourceConfig{
		ID:           sourceID,
		Name:         res.SourceName,
		URL:          sourceURL,
		Enabled:      true,
		ItemCount:    len(res.SourceFile.Downloads),
		LastSynced:   time.Now().Unix(),
		ETag:         res.ETag,
		LastModified: res.LastModified,
	}

	settings.TorrentSources = append(settings.TorrentSources, srcConfig)
	if err := a.cfgManager.SaveSettings(settings); err != nil {
		return nil, fmt.Errorf("ошибка сохранения настроек: %w", err)
	}

	a.invalidateTorrentCache()

	log.Printf("[Torrent] Added source \"%s\" (%d items) from %s", res.SourceName, len(res.SourceFile.Downloads), sourceURL)

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
		wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
	}

	return &srcConfig, nil
}

// ImportTorrentSourceFile opens native file dialog to select a JSON source catalog and imports it
func (a *App) ImportTorrentSourceFile() (*config.TorrentSourceConfig, error) {
	filePath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Выберите JSON-каталог источников",
		Filters: []wailsRuntime.FileFilter{
			{
				DisplayName: "JSON Files (*.json)",
				Pattern:     "*.json",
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

	return a.AddTorrentSource(filePath)
}

func (a *App) RemoveTorrentSource(id string) error {
	settings := a.cfgManager.GetSettings()
	var removedSource *config.TorrentSourceConfig
	newSources := make([]config.TorrentSourceConfig, 0, len(settings.TorrentSources))
	for _, s := range settings.TorrentSources {
		if s.ID != id {
			newSources = append(newSources, s)
		} else {
			removedSource = &s
		}
	}
	settings.TorrentSources = newSources
	if err := a.cfgManager.SetTorrentSources(newSources); err != nil {
		return err
	}

	sourceName := ""
	if removedSource != nil {
		sourceName = removedSource.Name
	}

	if err := a.db.DeleteTorrentGamesBySource(id, sourceName); err != nil {
		log.Printf("[Torrent] Error pruning games for source %s: %v", id, err)
	}

	validIDs := make([]string, 0, len(newSources))
	for _, s := range newSources {
		validIDs = append(validIDs, s.ID)
	}
	if err := a.db.PruneOrphanTorrentGames(validIDs); err != nil {
		log.Printf("[Torrent] Error pruning orphan torrent games: %v", err)
	}

	a.invalidateTorrentCache()

	log.Printf("[Torrent] Removed source %s", id)

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
		wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
	}
	return nil
}

func (a *App) ToggleTorrentSource(id string, enabled bool) error {
	settings := a.cfgManager.GetSettings()
	for i := range settings.TorrentSources {
		if settings.TorrentSources[i].ID == id {
			settings.TorrentSources[i].Enabled = enabled
			break
		}
	}
	if err := a.cfgManager.SaveSettings(settings); err != nil {
		return err
	}

	a.invalidateTorrentCache()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
		wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
	}
	return nil
}

func (a *App) SyncTorrentSources() error {
	settings := a.cfgManager.GetSettings()
	if len(settings.TorrentSources) == 0 {
		return nil
	}

	type syncItemResult struct {
		index int
		res   *hydraFetchResult
		err   error
	}

	enabledIndices := make([]int, 0, len(settings.TorrentSources))
	for i := range settings.TorrentSources {
		src := &settings.TorrentSources[i]
		if src.Enabled && strings.TrimSpace(src.URL) != "" {
			enabledIndices = append(enabledIndices, i)
		}
	}

	if len(enabledIndices) == 0 {
		return nil
	}

	resultsChan := make(chan syncItemResult, len(enabledIndices))
	var wg sync.WaitGroup

	// Fetch enabled sources concurrently with bounded concurrency
	sem := make(chan struct{}, 4)
	for _, idx := range enabledIndices {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			src := settings.TorrentSources[i]
			res, err := a.fetchHydraSource(src.URL, src.ETag, src.LastModified)
			resultsChan <- syncItemResult{index: i, res: res, err: err}
		}(idx)
	}

	wg.Wait()
	close(resultsChan)

	updated := false
	for r := range resultsChan {
		src := &settings.TorrentSources[r.index]
		if r.err != nil {
			log.Printf("[Torrent] Sync error for %s (%s): %v", src.Name, src.URL, r.err)
			continue
		}

		if r.res.NotModified {
			src.LastSynced = time.Now().Unix()
			updated = true
			log.Printf("[Torrent] Source \"%s\" up to date (304 Not Modified)", src.Name)
			continue
		}

		if err := a.db.UpsertTorrentGames(src.ID, r.res.SourceName, r.res.SourceFile.Downloads); err != nil {
			log.Printf("[Torrent] Sync database error for %s: %v", src.Name, err)
			continue
		}

		src.Name = r.res.SourceName
		src.ItemCount = len(r.res.SourceFile.Downloads)
		src.LastSynced = time.Now().Unix()
		src.ETag = r.res.ETag
		src.LastModified = r.res.LastModified
		updated = true
		log.Printf("[Torrent] Synced source \"%s\": %d items", src.Name, src.ItemCount)
	}

	if updated {
		a.invalidateTorrentCache()
		_ = a.cfgManager.SaveSettings(settings)
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
			wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
		}
	}

	return nil
}
