package scrapers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/geoip"
)

// Callbacks connects the scraper Manager with Ducke's Wails event emitter and catalog importer.
type Callbacks struct {
	OnProgress     func(ev RunProgressEvent)
	OnLog          func(line LogLine)
	OnUpdated      func()
	OnCatalogReady func(addonID, sourceID, sourceName, outputPath string) (itemCount int, err error)
}

type loadedAddon struct {
	manifest *Manifest
	dir      string
	isLinked bool
}

// Manager discovers, configures, schedules, and executes external scraper addons.
type Manager struct {
	appDataDir  string
	scrapersDir string
	dataRootDir string
	statePath   string
	cb            Callbacks
	countryFilter *geoip.CountryFilter

	mu     sync.Mutex
	state  PersistedState
	addons map[string]*loadedAddon

	runMu        sync.Mutex
	activeCancel context.CancelFunc
	activeRun    RunProgressEvent

	logMu sync.Mutex
	logs  []LogLine

	schedCancel context.CancelFunc
	schedWG     sync.WaitGroup
}

// SetCountryFilter attaches the shared GeoIP filter used when downloading scraper addons.
func (m *Manager) SetCountryFilter(f *geoip.CountryFilter) {
	m.mu.Lock()
	m.countryFilter = f
	m.mu.Unlock()
}

// NewManager creates a Manager rooted at appDataDir and loads persisted state and discovered addons.
func NewManager(appDataDir string, cb Callbacks) *Manager {
	scrapersDir := filepath.Join(appDataDir, "scrapers")
	dataRootDir := filepath.Join(appDataDir, "scrapers_data")
	_ = os.MkdirAll(scrapersDir, 0755)
	_ = os.MkdirAll(dataRootDir, 0755)

	m := &Manager{
		appDataDir:  appDataDir,
		scrapersDir: scrapersDir,
		dataRootDir: dataRootDir,
		statePath:   filepath.Join(appDataDir, "scrapers_state.json"),
		cb:          cb,
		state: PersistedState{
			Version: CurrentSchemaVersion,
			Addons:  make(map[string]*AddonUserState),
		},
		addons: make(map[string]*loadedAddon),
		logs:   make([]LogLine, 0, MaxLogLines),
	}
	m.loadState()
	_ = m.Reload()
	return m
}

func (m *Manager) ScrapersDir() string {
	return m.scrapersDir
}

func (m *Manager) DataDir(addonID string) string {
	return filepath.Join(m.dataRootDir, addonID)
}

func (m *Manager) loadState() {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	var st PersistedState
	if err := json.Unmarshal(data, &st); err != nil {
		log.Printf("[Scrapers] Failed to parse %s: %v", m.statePath, err)
		return
	}
	if st.Addons == nil {
		st.Addons = make(map[string]*AddonUserState)
	}
	m.state = st
}

func (m *Manager) saveStateLocked() error {
	if m.state.Addons == nil {
		m.state.Addons = make(map[string]*AddonUserState)
	}
	m.state.Version = CurrentSchemaVersion
	data, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp_%d", m.statePath, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, m.statePath)
}

func (m *Manager) ensureAddonStateLocked(addonID string) *AddonUserState {
	if m.state.Addons == nil {
		m.state.Addons = make(map[string]*AddonUserState)
	}
	st, ok := m.state.Addons[addonID]
	if !ok || st == nil {
		st = &AddonUserState{
			Enabled:       true,
			ScheduleMode:  "manual",
			ScheduleHours: DefaultScheduleHours,
			Settings:      make(map[string]interface{}),
			Sources:       make(map[string]*SourceUserState),
		}
		m.state.Addons[addonID] = st
	}
	if st.ScheduleMode == "" {
		st.ScheduleMode = "manual"
	}
	if st.ScheduleHours <= 0 {
		st.ScheduleHours = DefaultScheduleHours
	}
	if st.Settings == nil {
		st.Settings = make(map[string]interface{})
	}
	if st.Sources == nil {
		st.Sources = make(map[string]*SourceUserState)
	}
	return st
}

func (m *Manager) ensureSourceStateLocked(addonState *AddonUserState, spec SourceSpec) *SourceUserState {
	if addonState.Sources == nil {
		addonState.Sources = make(map[string]*SourceUserState)
	}
	st, ok := addonState.Sources[spec.ID]
	if !ok || st == nil {
		st = &SourceUserState{
			Enabled:  boolDefault(spec.EnabledByDefault, true),
			Settings: make(map[string]interface{}),
		}
		addonState.Sources[spec.ID] = st
	}
	if st.Settings == nil {
		st.Settings = make(map[string]interface{})
	}
	return st
}

// Reload scans `<appDataDir>/scrapers/` and all linked ExternalDir entries for valid manifests.
func (m *Manager) Reload() error {
	discovered := make(map[string]*loadedAddon)

	// 1. Managed subdirectories in `<appDataDir>/scrapers/`
	if entries, err := os.ReadDir(m.scrapersDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(m.scrapersDir, e.Name())
			manifest, err := LoadManifest(dir)
			if err != nil {
				log.Printf("[Scrapers] Skipping invalid addon in %s: %v", dir, err)
				continue
			}
			discovered[manifest.ID] = &loadedAddon{
				manifest: manifest,
				dir:      dir,
				isLinked: false,
			}
		}
	}

	// 2. Linked external directories (override or supplement managed ones)
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, st := range m.state.Addons {
		if st == nil || strings.TrimSpace(st.ExternalDir) == "" {
			continue
		}
		manifest, err := LoadManifest(st.ExternalDir)
		if err != nil {
			log.Printf("[Scrapers] Skipping invalid linked addon %q (%s): %v", id, st.ExternalDir, err)
			continue
		}
		discovered[manifest.ID] = &loadedAddon{
			manifest: manifest,
			dir:      st.ExternalDir,
			isLinked: true,
		}
	}

	// Ensure state entries exist for every discovered addon & source
	for id, la := range discovered {
		st := m.ensureAddonStateLocked(id)
		for _, spec := range la.manifest.Sources {
			m.ensureSourceStateLocked(st, spec)
		}
	}

	m.addons = discovered
	return nil
}

func (m *Manager) buildAddonViewLocked(la *loadedAddon) AddonView {
	st := m.ensureAddonStateLocked(la.manifest.ID)
	_, _, exeErr := ResolveExecutable(la.manifest, la.dir)

	addonSettingsCopy := make(map[string]interface{}, len(st.Settings))
	for _, f := range la.manifest.Settings {
		if f.Default != nil {
			addonSettingsCopy[f.Key] = f.Default
		}
	}
	for k, v := range st.Settings {
		addonSettingsCopy[k] = v
	}

	sources := make([]SourceView, 0, len(la.manifest.Sources))
	for _, spec := range la.manifest.Sources {
		sst := m.ensureSourceStateLocked(st, spec)
		srcSettingsCopy := make(map[string]interface{}, len(sst.Settings))
		for _, f := range spec.Settings {
			if f.Default != nil {
				srcSettingsCopy[f.Key] = f.Default
			}
		}
		for k, v := range sst.Settings {
			srcSettingsCopy[k] = v
		}
		sources = append(sources, SourceView{
			ID:             spec.ID,
			Name:           spec.Name,
			Description:    spec.Description,
			OutputFile:     sourceOutputFileName(spec),
			SupportsUpdate: boolDefault(spec.SupportsUpdate, true),
			SupportsFull:   boolDefault(spec.SupportsFull, true),
			Enabled:        sst.Enabled,
			SettingsSchema: spec.Settings,
			Settings:       srcSettingsCopy,
			LastRun:        sst.LastRun,
			LastMode:       sst.LastMode,
			LastStatus:     sst.LastStatus,
			LastError:      sst.LastError,
			LastItemCount:  sst.LastItemCount,
			LastDurationMs: sst.LastDurationMs,
		})
	}

	view := AddonView{
		ID:               la.manifest.ID,
		Name:             la.manifest.Name,
		Version:          la.manifest.Version,
		Author:           la.manifest.Author,
		Description:      la.manifest.Description,
		Homepage:         la.manifest.Homepage,
		Dir:              la.dir,
		IsLinked:         la.isLinked,
		RuntimeType:      la.manifest.Runtime.Type,
		RuntimeAvailable: exeErr == nil,
		Enabled:          st.Enabled,
		ScheduleMode:     st.ScheduleMode,
		ScheduleHours:    st.ScheduleHours,
		SettingsSchema:   la.manifest.Settings,
		Settings:         addonSettingsCopy,
		Sources:          sources,
	}
	if exeErr != nil {
		view.RuntimeError = exeErr.Error()
	}
	return view
}

// ListAddons returns all discovered scraper addons sorted by name.
func (m *Manager) ListAddons() []AddonView {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AddonView, 0, len(m.addons))
	for _, la := range m.addons {
		out = append(out, m.buildAddonViewLocked(la))
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// GetAddon returns a single addon view by ID.
func (m *Manager) GetAddon(id string) (*AddonView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	la, ok := m.addons[id]
	if !ok {
		return nil, false
	}
	v := m.buildAddonViewLocked(la)
	return &v, true
}

// SetAddonEnabled toggles whether an addon participates in scheduling and runs.
func (m *Manager) SetAddonEnabled(addonID string, enabled bool) error {
	m.mu.Lock()
	if _, ok := m.addons[addonID]; !ok {
		m.mu.Unlock()
		return fmt.Errorf("модуль %q не найден", addonID)
	}
	st := m.ensureAddonStateLocked(addonID)
	st.Enabled = enabled
	err := m.saveStateLocked()
	m.mu.Unlock()
	if err == nil {
		m.emitUpdated()
	}
	return err
}

// UpdateConfig persists schedule, addon-level settings, and per-source toggles/settings.
func (m *Manager) UpdateConfig(req ConfigUpdate) error {
	m.mu.Lock()
	la, ok := m.addons[req.AddonID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("модуль %q не найден", req.AddonID)
	}
	st := m.ensureAddonStateLocked(req.AddonID)
	switch req.ScheduleMode {
	case "manual", "startup", "interval":
		st.ScheduleMode = req.ScheduleMode
	case "":
	default:
		m.mu.Unlock()
		return fmt.Errorf("некорректный режим расписания: %q", req.ScheduleMode)
	}
	if req.ScheduleHours > 0 {
		if req.ScheduleHours > 720 {
			req.ScheduleHours = 720
		}
		st.ScheduleHours = req.ScheduleHours
	}
	if req.AddonSettings != nil {
		for k, v := range req.AddonSettings {
			st.Settings[k] = v
		}
	}
	for _, spec := range la.manifest.Sources {
		sst := m.ensureSourceStateLocked(st, spec)
		if req.SourceEnabled != nil {
			if en, exists := req.SourceEnabled[spec.ID]; exists {
				sst.Enabled = en
			}
		}
		if req.SourceSettings != nil {
			if vals, exists := req.SourceSettings[spec.ID]; exists {
				for k, v := range vals {
					sst.Settings[k] = v
				}
			}
		}
	}
	err := m.saveStateLocked()
	m.mu.Unlock()
	if err == nil {
		m.emitUpdated()
	}
	return err
}

// RemoveAddon unregisters an addon. Managed addons have their directory removed; linked external folders are NEVER deleted.
func (m *Manager) RemoveAddon(addonID string) (wasLinked bool, err error) {
	m.runMu.Lock()
	if m.activeRun.Active && m.activeRun.AddonID == addonID && m.activeCancel != nil {
		m.activeCancel()
	}
	m.runMu.Unlock()

	m.mu.Lock()
	la, ok := m.addons[addonID]
	st := m.state.Addons[addonID]
	if ok {
		wasLinked = la.isLinked
	} else if st != nil && st.ExternalDir != "" {
		wasLinked = true
	}

	if !wasLinked {
		managedDir := filepath.Join(m.scrapersDir, addonID)
		if rmErr := os.RemoveAll(managedDir); rmErr != nil && !os.IsNotExist(rmErr) {
			m.mu.Unlock()
			return false, fmt.Errorf("не удалось удалить каталог модуля: %w", rmErr)
		}
	}

	delete(m.addons, addonID)
	delete(m.state.Addons, addonID)
	err = m.saveStateLocked()
	m.mu.Unlock()

	if err == nil {
		m.emitUpdated()
	}
	return wasLinked, err
}

func (m *Manager) GetLogs() []LogLine {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	out := make([]LogLine, len(m.logs))
	copy(out, m.logs)
	return out
}

func (m *Manager) ClearLogs() {
	m.logMu.Lock()
	m.logs = m.logs[:0]
	m.logMu.Unlock()
}

func (m *Manager) appendLog(addonID, sourceID, stream, level, message string, secrets []string) {
	redacted := RedactSecrets(message, secrets)
	line := LogLine{
		Timestamp: time.Now().Unix(),
		AddonID:   addonID,
		SourceID:  sourceID,
		Stream:    stream,
		Level:     level,
		Message:   redacted,
	}
	m.logMu.Lock()
	if len(m.logs) >= MaxLogLines {
		copy(m.logs, m.logs[1:])
		m.logs[len(m.logs)-1] = line
	} else {
		m.logs = append(m.logs, line)
	}
	m.logMu.Unlock()

	if m.cb.OnLog != nil {
		m.cb.OnLog(line)
	}
}

func (m *Manager) emitProgress(ev RunProgressEvent) {
	if m.cb.OnProgress != nil {
		m.cb.OnProgress(ev)
	}
}

func (m *Manager) emitUpdated() {
	if m.cb.OnUpdated != nil {
		m.cb.OnUpdated()
	}
}

func (m *Manager) GetActiveRun() RunProgressEvent {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.activeRun
}

// StopCurrentRun cancels any currently executing scraper subprocess tree.
func (m *Manager) StopCurrentRun() bool {
	m.runMu.Lock()
	cancel := m.activeCancel
	addonID := m.activeRun.AddonID
	sourceID := m.activeRun.SourceID
	m.runMu.Unlock()
	if cancel == nil {
		return false
	}
	m.appendLog(addonID, sourceID, "system", "warn", "Остановка задачи по запросу пользователя...", nil)
	cancel()
	return true
}

// RunSourceAsync starts a single source run in the background.
func (m *Manager) RunSourceAsync(addonID, sourceID, mode string) error {
	m.runMu.Lock()
	if m.activeRun.Active {
		m.runMu.Unlock()
		return fmt.Errorf("другая задача скрапинга уже выполняется (%s / %s)", m.activeRun.AddonName, m.activeRun.SourceName)
	}
	m.runMu.Unlock()

	go func() {
		_ = m.RunSourceSync(context.Background(), addonID, sourceID, mode)
	}()
	return nil
}

// RunAddonAllAsync sequentially runs all enabled sources of an addon in the background.
func (m *Manager) RunAddonAllAsync(addonID, mode string) error {
	m.runMu.Lock()
	if m.activeRun.Active {
		m.runMu.Unlock()
		return fmt.Errorf("другая задача скрапинга уже выполняется (%s / %s)", m.activeRun.AddonName, m.activeRun.SourceName)
	}
	m.runMu.Unlock()

	view, ok := m.GetAddon(addonID)
	if !ok {
		return fmt.Errorf("модуль %q не найден", addonID)
	}

	var targets []string
	for _, s := range view.Sources {
		if s.Enabled {
			targets = append(targets, s.ID)
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("в модуле %q нет включённых источников", view.Name)
	}

	go func() {
		for _, sid := range targets {
			if err := m.RunSourceSync(context.Background(), addonID, sid, mode); err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
			}
		}
	}()
	return nil
}

// RunSourceSync executes one scraper source synchronously, streams logs/NDJSON events, and imports its output JSON.
func (m *Manager) RunSourceSync(parentCtx context.Context, addonID, sourceID, mode string) error {
	if mode != "full" {
		mode = "update"
	}

	m.mu.Lock()
	la, ok := m.addons[addonID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("модуль %q не найден", addonID)
	}
	var spec *SourceSpec
	for i := range la.manifest.Sources {
		if la.manifest.Sources[i].ID == sourceID {
			cp := la.manifest.Sources[i]
			spec = &cp
			break
		}
	}
	if spec == nil {
		m.mu.Unlock()
		return fmt.Errorf("источник %q не найден в модуле %q", sourceID, addonID)
	}
	manifest := la.manifest
	addonDir := la.dir
	st := m.ensureAddonStateLocked(addonID)
	sst := m.ensureSourceStateLocked(st, *spec)
	mergedCfg, secrets := MergeSettings(manifest.Settings, spec.Settings, st.Settings, sst.Settings)
	m.mu.Unlock()

	if mode == "update" && !boolDefault(spec.SupportsUpdate, true) {
		mode = "full"
	}
	if mode == "full" && !boolDefault(spec.SupportsFull, true) {
		mode = "update"
	}

	exePath, preArgs, err := ResolveExecutable(manifest, addonDir)
	if err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, 0)
		return err
	}

	dataDir := m.DataDir(addonID)
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, 0)
		return err
	}
	outputPath, err := SafeJoinInside(dataDir, sourceOutputFileName(*spec))
	if err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, 0)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, 0)
		return err
	}

	timeoutSec := manifest.Runtime.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = DefaultTimeoutSec
	}
	runCtx, cancel := context.WithTimeout(parentCtx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	m.runMu.Lock()
	if m.activeRun.Active {
		m.runMu.Unlock()
		return fmt.Errorf("другая задача скрапинга уже выполняется")
	}
	m.activeCancel = cancel
	m.activeRun = RunProgressEvent{
		Active:     true,
		AddonID:    addonID,
		AddonName:  manifest.Name,
		SourceID:   sourceID,
		SourceName: spec.Name,
		Mode:       mode,
		Stage:      "starting",
		Message:    "Запуск процесса...",
	}
	startEv := m.activeRun
	m.runMu.Unlock()

	defer func() {
		m.runMu.Lock()
		m.activeCancel = nil
		m.activeRun = RunProgressEvent{Active: false}
		m.runMu.Unlock()
		m.emitProgress(RunProgressEvent{Active: false, AddonID: addonID, SourceID: sourceID})
	}()

	m.emitProgress(startEv)
	startTime := time.Now()
	m.appendLog(addonID, sourceID, "system", "info",
		fmt.Sprintf("=== Старт: %s / %s (%s) ===", manifest.Name, spec.Name, mode), secrets)

	vars := map[string]string{
		"addon_id":  addonID,
		"source_id": sourceID,
		"mode":      mode,
		"output":    outputPath,
		"data_dir":  dataDir,
		"addon_dir": addonDir,
	}
	argTemplates := manifest.Runtime.Args
	if len(spec.Args) > 0 {
		argTemplates = spec.Args
	}
	argv := make([]string, 0, len(preArgs)+len(argTemplates))
	argv = append(argv, preArgs...)
	argv = append(argv, BuildCommandArgs(argTemplates, vars, mode, mergedCfg)...)

	cmd := exec.CommandContext(runCtx, exePath, argv...)
	cmd.Dir = dataDir
	if strings.TrimSpace(manifest.Runtime.Workdir) == "{{addon_dir}}" {
		cmd.Dir = addonDir
	}
	cmd.Env = BuildCommandEnv(os.Environ(), manifest.Runtime.Env, addonID, sourceID, mode, outputPath, dataDir, addonDir, mergedCfg)
	configureCmdProcess(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, time.Since(startTime).Milliseconds())
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.recordSourceOutcome(addonID, sourceID, mode, "error", err.Error(), 0, time.Since(startTime).Milliseconds())
		return err
	}

	if err := cmd.Start(); err != nil {
		errMsg := RedactSecrets(err.Error(), secrets)
		m.appendLog(addonID, sourceID, "system", "error", fmt.Sprintf("Не удалось запустить процесс: %s", errMsg), secrets)
		m.recordSourceOutcome(addonID, sourceID, mode, "error", errMsg, 0, time.Since(startTime).Milliseconds())
		return err
	}

	// Watch context cancellation to kill the full subprocess tree reliably
	watchDone := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			killProcessTree(cmd)
		case <-watchDone:
		}
	}()

	var (
		resultMu            sync.Mutex
		overrideOutput      string
		reportedItems       int
		reportedLastError   string
		lastLogProgressEmit time.Time
		pipeWG              sync.WaitGroup
	)

	updateActiveMessageFromLog := func(msg string) {
		redacted := RedactSecrets(msg, secrets)
		if redacted == "" {
			return
		}
		var snap RunProgressEvent
		shouldEmit := false
		now := time.Now()
		m.runMu.Lock()
		if m.activeRun.Active && m.activeRun.Stage != "importing" {
			if m.activeRun.Stage == "starting" {
				m.activeRun.Stage = "running"
			}
			m.activeRun.Message = redacted
			if lastLogProgressEmit.IsZero() || now.Sub(lastLogProgressEmit) >= 120*time.Millisecond {
				lastLogProgressEmit = now
				snap = m.activeRun
				shouldEmit = true
			}
		}
		m.runMu.Unlock()
		if shouldEmit {
			m.emitProgress(snap)
		}
	}

	readStream := func(r io.Reader, streamName string) {
		defer pipeWG.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), MaxLineBytes)
		for sc.Scan() {
			rawLine := sc.Text()
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" {
				continue
			}
			if streamName == "stdout" && strings.HasPrefix(trimmed, `{"type":`) {
				var ev AddonEvent
				if json.Unmarshal([]byte(trimmed), &ev) == nil && ev.Type != "" {
					switch ev.Type {
					case "progress":
						m.runMu.Lock()
						m.activeRun.Stage = ev.Stage
						m.activeRun.Current = ev.Current
						m.activeRun.Total = ev.Total
						m.activeRun.Message = RedactSecrets(ev.Message, secrets)
						snap := m.activeRun
						m.runMu.Unlock()
						m.emitProgress(snap)
					case "log":
						lvl := strings.ToLower(strings.TrimSpace(ev.Level))
						if lvl != "warn" && lvl != "error" {
							lvl = "info"
						}
						m.appendLog(addonID, sourceID, "stdout", lvl, ev.Message, secrets)
						updateActiveMessageFromLog(ev.Message)
					case "result":
						resultMu.Lock()
						if ev.Items > 0 {
							reportedItems = ev.Items
						}
						if strings.TrimSpace(ev.Output) != "" {
							if safeOut, safeErr := SafeJoinInside(dataDir, ev.Output); safeErr == nil {
								overrideOutput = safeOut
							}
						}
						resultMu.Unlock()
					case "error":
						msg := RedactSecrets(ev.Message, secrets)
						resultMu.Lock()
						reportedLastError = msg
						resultMu.Unlock()
						m.appendLog(addonID, sourceID, "stdout", "error", msg, secrets)
					}
					continue
				}
			}
			lvl := "info"
			if streamName == "stderr" {
				lvl = "warn"
			}
			m.appendLog(addonID, sourceID, streamName, lvl, rawLine, secrets)
			updateActiveMessageFromLog(rawLine)
		}
	}

	pipeWG.Add(2)
	go readStream(stdout, "stdout")
	go readStream(stderr, "stderr")
	pipeWG.Wait()

	waitErr := cmd.Wait()
	close(watchDone)
	durationMs := time.Since(startTime).Milliseconds()

	if errors.Is(runCtx.Err(), context.Canceled) || errors.Is(parentCtx.Err(), context.Canceled) {
		m.appendLog(addonID, sourceID, "system", "warn", "=== Остановлено ===", secrets)
		m.recordSourceOutcome(addonID, sourceID, mode, "stopped", "остановлено пользователем", 0, durationMs)
		return context.Canceled
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		errMsg := fmt.Sprintf("превышен таймаут (%d с)", timeoutSec)
		m.appendLog(addonID, sourceID, "system", "error", "=== "+errMsg+" ===", secrets)
		m.recordSourceOutcome(addonID, sourceID, mode, "error", errMsg, 0, durationMs)
		return errors.New(errMsg)
	}
	if waitErr != nil {
		resultMu.Lock()
		errMsg := reportedLastError
		resultMu.Unlock()
		if errMsg == "" {
			errMsg = fmt.Sprintf("процесс завершился с ошибкой: %v", waitErr)
		}
		errMsg = RedactSecrets(errMsg, secrets)
		m.appendLog(addonID, sourceID, "system", "error", "=== Ошибка: "+errMsg+" ===", secrets)
		m.recordSourceOutcome(addonID, sourceID, mode, "error", errMsg, 0, durationMs)
		return errors.New(errMsg)
	}

	finalOutput := outputPath
	resultMu.Lock()
	if overrideOutput != "" {
		finalOutput = overrideOutput
	}
	itemCount := reportedItems
	resultMu.Unlock()

	info, statErr := os.Stat(finalOutput)
	if statErr != nil || info.Size() == 0 {
		errMsg := fmt.Sprintf("выходной JSON не создан или пуст: %s", filepath.Base(finalOutput))
		m.appendLog(addonID, sourceID, "system", "error", "=== "+errMsg+" ===", secrets)
		m.recordSourceOutcome(addonID, sourceID, mode, "error", errMsg, 0, durationMs)
		return errors.New(errMsg)
	}

	// Auto-import output Hydra JSON into Ducke's catalog
	if m.cb.OnCatalogReady != nil {
		m.runMu.Lock()
		m.activeRun.Stage = "importing"
		m.activeRun.Message = "Импорт в каталог Ducke..."
		snap := m.activeRun
		m.runMu.Unlock()
		m.emitProgress(snap)

		importedCount, importErr := m.cb.OnCatalogReady(addonID, sourceID, spec.Name, finalOutput)
		if importErr != nil {
			errMsg := RedactSecrets(fmt.Sprintf("ошибка импорта в каталог: %v", importErr), secrets)
			m.appendLog(addonID, sourceID, "system", "error", "=== "+errMsg+" ===", secrets)
			m.recordSourceOutcome(addonID, sourceID, mode, "error", errMsg, itemCount, durationMs)
			return importErr
		}
		if importedCount > 0 {
			itemCount = importedCount
		}
	}

	m.appendLog(addonID, sourceID, "system", "info",
		fmt.Sprintf("=== Готово: %s / %s (%d записей, %d мс) ===", manifest.Name, spec.Name, itemCount, durationMs), secrets)
	m.recordSourceOutcome(addonID, sourceID, mode, "ok", "", itemCount, durationMs)
	return nil
}

func (m *Manager) recordSourceOutcome(addonID, sourceID, mode, status, errMsg string, itemCount int, durationMs int64) {
	m.mu.Lock()
	st := m.ensureAddonStateLocked(addonID)
	sst, ok := st.Sources[sourceID]
	if !ok || sst == nil {
		sst = &SourceUserState{Enabled: true, Settings: make(map[string]interface{})}
		st.Sources[sourceID] = sst
	}
	sst.LastRun = time.Now().Unix()
	sst.LastMode = mode
	sst.LastStatus = status
	sst.LastError = errMsg
	if itemCount > 0 || status == "ok" {
		sst.LastItemCount = itemCount
	}
	sst.LastDurationMs = durationMs
	_ = m.saveStateLocked()
	m.mu.Unlock()
	m.emitUpdated()
}

// Shutdown stops the scheduler and terminates any running scraper process tree.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	sc := m.schedCancel
	m.mu.Unlock()
	if sc != nil {
		sc()
	}
	m.StopCurrentRun()
	done := make(chan struct{})
	go func() {
		m.schedWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
