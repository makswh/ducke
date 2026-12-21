package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/database"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SourceSyncItemReport summarizes the sync result for a single JSON source.
type SourceSyncItemReport struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	Status     string `json:"status"` // "ok", "not_modified", "error"
	Processed  int    `json:"processed"`
	Added      int    `json:"added"`
	Updated    int    `json:"updated"`
	Unchanged  int    `json:"unchanged"`
	Removed    int    `json:"removed"`
	Conflict   int    `json:"conflict"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// SourceSyncReport summarizes a sync run across one or more sources.
type SourceSyncReport struct {
	TotalSources int                    `json:"totalSources"`
	Succeeded    int                    `json:"succeeded"`
	NotModified  int                    `json:"notModified"`
	Failed       int                    `json:"failed"`
	DataChanged  bool                   `json:"dataChanged"`
	Items        []SourceSyncItemReport `json:"items"`
}

// SourceSyncProgressEvent is emitted to the frontend while sources are syncing.
type SourceSyncProgressEvent struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	Stage      string `json:"stage"` // "fetching", "parsing", "pruning", "done", "not_modified", "error"
	Processed  int    `json:"processed"`
	Added      int    `json:"added"`
	Updated    int    `json:"updated"`
	Removed    int    `json:"removed"`
	Error      string `json:"error,omitempty"`
	DoneCount  int    `json:"doneCount"`
	TotalCount int    `json:"totalCount"`
}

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

// fetchHydraSource downloads, validates, and parses a JSON source catalog using the streaming reader.
func (a *App) fetchHydraSource(sourceURL string, currentETag, currentLastModified string) (*hydraFetchResult, error) {
	var downloads []database.HydraDownloadItem
	res, err := a.fetchAndStreamHydraSource(
		a.getSyncBaseContext(),
		sourceURL,
		currentETag,
		currentLastModified,
		false,
		func(batch []database.HydraDownloadItem) error {
			downloads = append(downloads, batch...)
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	if res.NotModified {
		return &hydraFetchResult{
			NotModified:  true,
			ETag:         res.ETag,
			LastModified: res.LastModified,
		}, nil
	}
	return &hydraFetchResult{
		SourceFile: &database.HydraSourceFile{
			Name:      res.SourceName,
			Downloads: downloads,
		},
		SourceName:   res.SourceName,
		ETag:         res.ETag,
		LastModified: res.LastModified,
		NotModified:  false,
	}, nil
}

func (a *App) AddTorrentSource(sourceURL string) (*config.TorrentSourceConfig, error) {
	sourceURL = normalizeSourceURL(sourceURL)
	if sourceURL == "" {
		return nil, fmt.Errorf("URL источника не может быть пустым")
	}

	settings := a.cfgManager.GetSettings()
	activeIDs := make(map[string]struct{}, len(settings.TorrentSources))
	for _, s := range settings.TorrentSources {
		activeIDs[s.ID] = struct{}{}
		if normalizeSourceURL(s.URL) == sourceURL {
			return nil, fmt.Errorf("источник с таким URL уже добавлен (\"%s\")", s.Name)
		}
	}

	sourceID := fmt.Sprintf("tsrc_%d", time.Now().UnixNano())
	provisionalName := fallbackSourceNameFromRef(sourceURL)
	steamIdx := a.db.BuildSteamTitleIndex()
	seenIDs := make(map[int64]struct{})
	var totalStats database.SourceSyncStats

	res, err := a.fetchAndStreamHydraSource(
		a.getSyncBaseContext(),
		sourceURL,
		"",
		"",
		true,
		func(batch []database.HydraDownloadItem) error {
			st, batchErr := a.db.UpsertTorrentGamesBatch(sourceID, provisionalName, batch, steamIdx, activeIDs, seenIDs)
			if batchErr != nil {
				return fmt.Errorf("ошибка сохранения раздач в базу: %w", batchErr)
			}
			totalStats.Processed += st.Processed
			totalStats.Added += st.Added
			totalStats.Updated += st.Updated
			totalStats.Unchanged += st.Unchanged
			totalStats.SkippedConflict += st.SkippedConflict
			return nil
		},
	)
	if err != nil {
		if totalStats.Added > 0 {
			_ = a.db.DeleteTorrentGamesBySource(sourceID, provisionalName)
		}
		return nil, err
	}

	if _, _, finErr := a.db.FinalizeSourceSync(sourceID, res.SourceName, seenIDs, false); finErr != nil {
		log.Printf("[Torrent] Warning finalizing new source %s: %v", sourceID, finErr)
	}

	srcConfig := config.TorrentSourceConfig{
		ID:           sourceID,
		Name:         res.SourceName,
		URL:          sourceURL,
		Enabled:      true,
		ItemCount:    res.TotalItems,
		LastSynced:   time.Now().Unix(),
		ETag:         res.ETag,
		LastModified: res.LastModified,
		LastStatus:   "ok",
		LastError:    "",
	}

	err = a.cfgManager.MutateTorrentSources(func(sources []config.TorrentSourceConfig) ([]config.TorrentSourceConfig, bool, error) {
		for _, s := range sources {
			if normalizeSourceURL(s.URL) == sourceURL {
				return sources, false, fmt.Errorf("источник с таким URL уже добавлен (\"%s\")", s.Name)
			}
		}
		return append(sources, srcConfig), true, nil
	})
	if err != nil {
		_ = a.db.DeleteTorrentGamesBySource(sourceID, res.SourceName)
		return nil, fmt.Errorf("ошибка сохранения настроек: %w", err)
	}

	if totalStats.Added > 0 || totalStats.Updated > 0 {
		a.db.InvalidateLibraryMatcher()
		a.invalidateTorrentCache()
	}

	log.Printf("[Torrent] Added source \"%s\" (%d items, +%d/~%d/conflict=%d) from %s",
		res.SourceName, res.TotalItems, totalStats.Added, totalStats.Updated, totalStats.SkippedConflict, sourceURL)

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
	var removedSource *config.TorrentSourceConfig
	var validIDs []string

	err := a.cfgManager.MutateTorrentSources(func(sources []config.TorrentSourceConfig) ([]config.TorrentSourceConfig, bool, error) {
		newSources := make([]config.TorrentSourceConfig, 0, len(sources))
		for _, s := range sources {
			if s.ID != id {
				newSources = append(newSources, s)
				validIDs = append(validIDs, s.ID)
			} else {
				cp := s
				removedSource = &cp
			}
		}
		if removedSource == nil {
			return sources, false, nil
		}
		return newSources, true, nil
	})
	if err != nil {
		return err
	}

	sourceName := ""
	if removedSource != nil {
		sourceName = removedSource.Name
		a.removeSourceCacheFile(removedSource.URL)
	}

	if err := a.db.DeleteTorrentGamesBySource(id, sourceName); err != nil {
		log.Printf("[Torrent] Error pruning games for source %s: %v", id, err)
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
	err := a.cfgManager.UpdateTorrentSources(func(sources []config.TorrentSourceConfig) bool {
		for i := range sources {
			if sources[i].ID == id {
				if sources[i].Enabled == enabled {
					return false
				}
				sources[i].Enabled = enabled
				return true
			}
		}
		return false
	})
	if err != nil {
		return err
	}

	a.invalidateTorrentCache()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
		wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
	}
	return nil
}

type sourceSyncOutcome struct {
	report       SourceSyncItemReport
	newName      string
	newItemCount int
	newETag      string
	newLM        string
	lastSynced   int64
	hasNewMeta   bool
	dataChanged  bool
}

func (a *App) syncSingleSourceInternal(
	src config.TorrentSourceConfig,
	force bool,
	dbCount int,
	steamIdx *database.SteamTitleIndex,
	activeIDs map[string]struct{},
	doneCounter *int32,
	totalCount int,
) sourceSyncOutcome {
	start := time.Now()
	out := sourceSyncOutcome{
		report: SourceSyncItemReport{
			SourceID:   src.ID,
			SourceName: src.Name,
		},
	}

	emitProgress := func(stage string, processed, added, updated, removed int, errMsg string) {
		if a.ctx == nil {
			return
		}
		done := int(atomic.LoadInt32(doneCounter))
		wailsRuntime.EventsEmit(a.ctx, "torrents:sync-progress", SourceSyncProgressEvent{
			SourceID:   src.ID,
			SourceName: src.Name,
			Stage:      stage,
			Processed:  processed,
			Added:      added,
			Updated:    updated,
			Removed:    removed,
			Error:      errMsg,
			DoneCount:  done,
			TotalCount: totalCount,
		})
	}

	emitProgress("fetching", 0, 0, 0, 0, "")

	bypassCache := force || dbCount == 0
	seenIDs := make(map[int64]struct{})
	var aggStats database.SourceSyncStats

	res, err := a.fetchAndStreamHydraSource(
		a.getSyncBaseContext(),
		src.URL,
		src.ETag,
		src.LastModified,
		bypassCache,
		func(batch []database.HydraDownloadItem) error {
			st, bErr := a.db.UpsertTorrentGamesBatch(src.ID, src.Name, batch, steamIdx, activeIDs, seenIDs)
			if bErr != nil {
				return fmt.Errorf("ошибка записи в БД: %w", bErr)
			}
			aggStats.Processed += st.Processed
			aggStats.Added += st.Added
			aggStats.Updated += st.Updated
			aggStats.Unchanged += st.Unchanged
			aggStats.SkippedConflict += st.SkippedConflict
			emitProgress("parsing", aggStats.Processed, aggStats.Added, aggStats.Updated, 0, "")
			return nil
		},
	)

	nowUnix := time.Now().Unix()
	out.lastSynced = nowUnix
	out.hasNewMeta = true

	if err != nil {
		out.report.Status = "error"
		out.report.Error = err.Error()
		out.report.Processed = aggStats.Processed
		out.report.Added = aggStats.Added
		out.report.Updated = aggStats.Updated
		out.report.Unchanged = aggStats.Unchanged
		out.report.Conflict = aggStats.SkippedConflict
		out.report.DurationMs = time.Since(start).Milliseconds()
		out.dataChanged = aggStats.Added > 0 || aggStats.Updated > 0
		atomic.AddInt32(doneCounter, 1)
		emitProgress("error", aggStats.Processed, aggStats.Added, aggStats.Updated, 0, err.Error())
		log.Printf("[Torrent] Sync error for %s (%s): %v", src.Name, src.URL, err)
		return out
	}

	if res.NotModified {
		out.report.Status = "not_modified"
		out.report.DurationMs = time.Since(start).Milliseconds()
		atomic.AddInt32(doneCounter, 1)
		emitProgress("not_modified", 0, 0, 0, 0, "")
		log.Printf("[Torrent] Source \"%s\" up to date (304 Not Modified)", src.Name)
		return out
	}

	emitProgress("pruning", aggStats.Processed, aggStats.Added, aggStats.Updated, 0, "")
	// Safety guard: never prune when reading from an offline fallback cache that may be stale.
	pruneStale := !res.FromFallback
	removed, nameUpdated, finErr := a.db.FinalizeSourceSync(src.ID, res.SourceName, seenIDs, pruneStale)
	if finErr != nil {
		log.Printf("[Torrent] Finalize warning for %s: %v", src.Name, finErr)
	}

	out.newName = res.SourceName
	out.newItemCount = res.TotalItems
	out.newETag = res.ETag
	out.newLM = res.LastModified
	out.report.SourceName = res.SourceName
	out.report.Status = "ok"
	out.report.Processed = aggStats.Processed
	out.report.Added = aggStats.Added
	out.report.Updated = aggStats.Updated
	out.report.Unchanged = aggStats.Unchanged
	out.report.Removed = removed
	out.report.Conflict = aggStats.SkippedConflict
	out.report.DurationMs = time.Since(start).Milliseconds()
	out.dataChanged = aggStats.Added > 0 || aggStats.Updated > 0 || removed > 0 || nameUpdated

	atomic.AddInt32(doneCounter, 1)
	emitProgress("done", aggStats.Processed, aggStats.Added, aggStats.Updated, removed, "")
	log.Printf("[Torrent] Synced source \"%s\": total=%d (+%d/~%d/−%d/unchanged=%d/conflict=%d) in %dms",
		res.SourceName, res.TotalItems, aggStats.Added, aggStats.Updated, removed, aggStats.Unchanged, aggStats.SkippedConflict, out.report.DurationMs)
	return out
}

func (a *App) applySyncOutcomes(outcomes []sourceSyncOutcome) (metaChanged bool) {
	if len(outcomes) == 0 {
		return false
	}
	byID := make(map[string]sourceSyncOutcome, len(outcomes))
	for _, o := range outcomes {
		byID[o.report.SourceID] = o
	}

	_ = a.cfgManager.UpdateTorrentSources(func(sources []config.TorrentSourceConfig) bool {
		changed := false
		for i := range sources {
			src := &sources[i]
			o, ok := byID[src.ID]
			if !ok {
				continue
			}
			switch o.report.Status {
			case "error":
				if src.LastStatus != "error" || src.LastError != o.report.Error {
					src.LastStatus = "error"
					src.LastError = o.report.Error
					changed = true
				}
			case "not_modified":
				src.LastSynced = o.lastSynced
				src.LastStatus = "not_modified"
				src.LastError = ""
				changed = true
			case "ok":
				src.Name = o.newName
				src.ItemCount = o.newItemCount
				src.LastSynced = o.lastSynced
				src.ETag = o.newETag
				src.LastModified = o.newLM
				src.LastStatus = "ok"
				src.LastError = ""
				changed = true
			}
		}
		metaChanged = changed
		return changed
	})
	return metaChanged
}

func (a *App) runSyncSources(targets []config.TorrentSourceConfig, force bool) *SourceSyncReport {
	report := &SourceSyncReport{
		TotalSources: len(targets),
		Items:        make([]SourceSyncItemReport, 0, len(targets)),
	}
	if len(targets) == 0 {
		return report
	}

	a.cleanupStaleSourceTempFiles()

	allSources := a.cfgManager.GetSettings().TorrentSources
	activeIDs := make(map[string]struct{}, len(allSources))
	for _, s := range allSources {
		activeIDs[s.ID] = struct{}{}
	}

	dbCounts, _ := a.db.GetTorrentGamesCountsBySource()
	steamIdx := a.db.BuildSteamTitleIndex()

	outcomes := make([]sourceSyncOutcome, len(targets))
	var wg sync.WaitGroup
	var doneCounter int32
	sem := make(chan struct{}, 4)

	for i, src := range targets {
		wg.Add(1)
		go func(idx int, s config.TorrentSourceConfig) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			outcomes[idx] = a.syncSingleSourceInternal(s, force, dbCounts[s.ID], steamIdx, activeIDs, &doneCounter, len(targets))
		}(i, src)
	}
	wg.Wait()

	for _, o := range outcomes {
		report.Items = append(report.Items, o.report)
		switch o.report.Status {
		case "ok":
			report.Succeeded++
		case "not_modified":
			report.NotModified++
		case "error":
			report.Failed++
		}
		if o.dataChanged {
			report.DataChanged = true
		}
	}

	metaChanged := a.applySyncOutcomes(outcomes)

	if report.DataChanged {
		a.db.InvalidateLibraryMatcher()
		a.invalidateTorrentCache()
	}

	if a.ctx != nil {
		if metaChanged || report.DataChanged {
			wailsRuntime.EventsEmit(a.ctx, "settings:updated", a.cfgManager.GetSettings())
		}
		if report.DataChanged {
			wailsRuntime.EventsEmit(a.ctx, "torrents:updated", nil)
		}
	}

	return report
}

// SyncTorrentSourcesDetailed syncs all enabled JSON sources with singleflight coalescing.
// When force is true, conditional HTTP ETag/Last-Modified and file ModTime checks are bypassed.
func (a *App) SyncTorrentSourcesDetailed(force bool) (*SourceSyncReport, error) {
	a.syncMu.Lock()
	if a.syncCond == nil {
		a.syncCond = sync.NewCond(&a.syncMu)
	}
	if a.syncInFlight && !force {
		for a.syncInFlight {
			a.syncCond.Wait()
		}
		rep := a.lastSyncReport
		a.syncMu.Unlock()
		if rep != nil {
			return rep, nil
		}
		return &SourceSyncReport{Items: []SourceSyncItemReport{}}, nil
	}
	for a.syncInFlight {
		a.syncCond.Wait()
	}
	a.syncInFlight = true
	a.syncMu.Unlock()

	var report *SourceSyncReport
	defer func() {
		a.syncMu.Lock()
		a.lastSyncReport = report
		a.syncInFlight = false
		a.syncCond.Broadcast()
		a.syncMu.Unlock()
	}()

	settings := a.cfgManager.GetSettings()
	targets := make([]config.TorrentSourceConfig, 0, len(settings.TorrentSources))
	for _, src := range settings.TorrentSources {
		if src.Enabled && strings.TrimSpace(src.URL) != "" {
			targets = append(targets, src)
		}
	}

	report = a.runSyncSources(targets, force)
	return report, nil
}

// SyncTorrentSource syncs a single configured source by ID.
func (a *App) SyncTorrentSource(id string, force bool) (*SourceSyncItemReport, error) {
	a.syncMu.Lock()
	if a.syncCond == nil {
		a.syncCond = sync.NewCond(&a.syncMu)
	}
	for a.syncInFlight {
		a.syncCond.Wait()
	}
	a.syncInFlight = true
	a.syncMu.Unlock()

	defer func() {
		a.syncMu.Lock()
		a.syncInFlight = false
		a.syncCond.Broadcast()
		a.syncMu.Unlock()
	}()

	settings := a.cfgManager.GetSettings()
	var target *config.TorrentSourceConfig
	for i := range settings.TorrentSources {
		if settings.TorrentSources[i].ID == id {
			cp := settings.TorrentSources[i]
			target = &cp
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("источник %q не найден", id)
	}

	report := a.runSyncSources([]config.TorrentSourceConfig{*target}, force)
	if len(report.Items) == 0 {
		return nil, fmt.Errorf("нет результата синхронизации для %q", id)
	}
	item := report.Items[0]
	if item.Status == "error" {
		return &item, fmt.Errorf("%s", item.Error)
	}
	return &item, nil
}

// SyncTorrentSources is the backwards-compatible sync entry point.
// Returns an error only when all enabled sources failed to sync.
func (a *App) SyncTorrentSources() error {
	report, err := a.SyncTorrentSourcesDetailed(false)
	if err != nil {
		return err
	}
	if report != nil && report.TotalSources > 0 && report.Failed == report.TotalSources {
		return fmt.Errorf("не удалось синхронизировать ни один источник (%d из %d с ошибкой)", report.Failed, report.TotalSources)
	}
	return nil
}
