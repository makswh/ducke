package main

import (
	"gamevault/pkg/appevents"
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/collections"
	"gamevault/pkg/community"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/downloader/ddl"
	"gamevault/pkg/geoip"
	"gamevault/pkg/logger"
	"gamevault/pkg/metadata"
	"gamevault/pkg/remote"
	"gamevault/pkg/scrapers"
	"gamevault/pkg/steam"
	"gamevault/pkg/updater"
	"gamevault/pkg/winshell"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// AppVersion is the single source of truth for application version
const AppVersion = "1.4.5"

// App struct
type App struct {
	ctx                context.Context
	db                 *database.Database
	cfgManager         *config.ConfigManager
	steamService       *metadata.SteamService
	steamImageCache    *metadata.SteamImageCache
	steamManager       *steam.Manager
	downloader         *downloader.DownloadManager
	community          *community.CommunityService
	collectionsService *collections.StopGameService
	updater            *updater.Updater
	scraperManager     *scrapers.Manager
	countryFilter      *geoip.CountryFilter

	catalogMu            sync.Mutex
	catalogCache         []database.GameEntity
	catalogCacheValid    bool
	lastScannedServerSig string

	torrentMu           sync.RWMutex
	torrentCache        []database.GameEntity
	torrentCacheByID    map[int64]int
	torrentCacheByAppID map[int][]int
	torrentCacheValid   bool

	queryIndexMu      sync.RWMutex
	queryIndexVersion atomic.Uint64
	queryIndexes      map[string]*catalogScopeIndex

	enrichmentInFlight sync.Map
	dominantColorCache sync.Map
	dominantColorCount atomic.Int32
	appDataDir         string

	syncMu         sync.Mutex
	syncCond       *sync.Cond
	syncInFlight   bool
	lastSyncReport *SourceSyncReport
	sourceSyncHTTP *http.Client
	syncHTTPOnce   sync.Once
	syncCtx        context.Context
	syncCancel     context.CancelFunc

	trayIconICO  []byte
	appIconPNG   []byte
	winShell     *winshell.Controller
	forceQuit    atomic.Bool
	shutdownOnce sync.Once
	shutdownDone atomic.Bool

	notifications      *notifications.NotificationService
	notifyMu           sync.Mutex
	lastNotifiedAt     time.Time
	notifySeq          atomic.Uint64
	notifySentOrder    []string
	notifySentSet      map[string]struct{}
	downloadLastStatus sync.Map

	wailsApp       *application.App
	mainWin        *application.WebviewWindow
	sysTray        *application.SystemTray
	trayMenu       *application.Menu
	trayStatusItem    *application.MenuItem
	trayPauseAllItem  *application.MenuItem
	trayResumeAllItem *application.MenuItem
	trayMu            sync.Mutex
	lastTrayText      string
	lastTrayCanPause  bool
	lastTrayCanResume bool

	bgWG sync.WaitGroup
}

// baseContext returns the root cancellable application context, falling back to context.Background() in unit tests.
func (a *App) baseContext() context.Context {
	if a != nil {
		if a.syncCtx != nil {
			return a.syncCtx
		}
		if a.ctx != nil {
			return a.ctx
		}
	}
	return context.Background()
}

// spawnBackground runs a tracked background task with panic recovery and root cancellation context.
func (a *App) spawnBackground(name string, fn func(ctx context.Context)) {
	ctx := a.baseContext()
	a.bgWG.Add(1)
	go func() {
		defer a.bgWG.Done()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[System] Recovered from panic in %s: %v", name, r)
			}
		}()
		fn(ctx)
	}()
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{}
}

func (a *App) emitEvent(eventName string, optionalData ...any) {
	if a.wailsApp == nil || a.shutdownDone.Load() {
		return
	}
	a.wailsApp.Event.Emit(eventName, optionalData...)
}

type fileFilter struct {
	DisplayName string
	Pattern     string
}

func (a *App) openFileDialog(title, defaultDir string, filters ...fileFilter) (string, error) {
	if a.wailsApp == nil {
		return "", fmt.Errorf("application not initialized")
	}
	dlg := a.wailsApp.Dialog.OpenFile().SetTitle(title).CanChooseFiles(true).CanChooseDirectories(false)
	if a.mainWin != nil {
		dlg.AttachToWindow(a.mainWin)
	}
	if defaultDir != "" {
		dlg.SetDirectory(defaultDir)
	}
	for _, f := range filters {
		dlg.AddFilter(f.DisplayName, f.Pattern)
	}
	return dlg.PromptForSingleSelection()
}

func (a *App) openDirectoryDialog(title string) (string, error) {
	if a.wailsApp == nil {
		return "", fmt.Errorf("application not initialized")
	}
	dlg := a.wailsApp.Dialog.OpenFile().SetTitle(title).CanChooseFiles(false).CanChooseDirectories(true)
	if a.mainWin != nil {
		dlg.AttachToWindow(a.mainWin)
	}
	return dlg.PromptForSingleSelection()
}

func (a *App) saveFileDialog(title, defaultFilename string, filters ...fileFilter) (string, error) {
	if a.wailsApp == nil {
		return "", fmt.Errorf("application not initialized")
	}
	appFilters := make([]application.FileFilter, 0, len(filters))
	for _, f := range filters {
		appFilters = append(appFilters, application.FileFilter{
			DisplayName: f.DisplayName,
			Pattern:     f.Pattern,
		})
	}
	opts := &application.SaveFileDialogOptions{
		Title:    title,
		Filename: defaultFilename,
		Filters:  appFilters,
	}
	if a.mainWin != nil {
		opts.Window = a.mainWin
	}
	return a.wailsApp.Dialog.SaveFileWithOptions(opts).PromptForSingleSelection()
}

// SetWindowTheme updates the native window DWM theme ("dark", "light", or "system").
func (a *App) SetWindowTheme(mode string) {
	if a.winShell != nil {
		var hwnd uintptr
		if a.mainWin != nil {
			hwnd = uintptr(a.mainWin.NativeWindow())
		}
		a.winShell.SetWindowTheme(hwnd, mode)
	}
}

// SetWindowBackgroundColour updates the native window background color.
func (a *App) SetWindowBackgroundColour(r, g, b, alpha uint8) {
	if a.mainWin != nil {
		a.mainWin.SetBackgroundColour(application.NewRGBA(r, g, b, alpha))
	}
}

// ServiceStartup implements application.ServiceStartup for Wails v3.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.startup(ctx)
	return nil
}

// ServiceShutdown implements application.ServiceShutdown for Wails v3.
func (a *App) ServiceShutdown() error {
	a.shutdown(a.ctx)
	return nil
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.syncCtx, a.syncCancel = context.WithCancel(ctx)

	// User data directory: AppData on Windows, ~/.config on Linux
	appDir, err := os.UserConfigDir()
	if err != nil {
		appDir = "."
	}
	appDataDir := filepath.Join(appDir, "Ducke")
	oldDir := filepath.Join(appDir, "GameVault")

	// Seamless migration from legacy GameVault folder if Ducke does not exist yet
	if _, err := os.Stat(appDataDir); os.IsNotExist(err) {
		if _, errOld := os.Stat(oldDir); errOld == nil {
			if renameErr := os.Rename(oldDir, appDataDir); renameErr != nil {
				appDataDir = oldDir
			}
		}
	}
	a.appDataDir = appDataDir

	appLogger := logger.InitLogger(1000)
	appLogger.SetHook(func(entry logger.LogEntry) {
		a.emitEvent(appevents.LogEntry, entry)
	})

	// Setup persistent file logging in %APPDATA%/Ducke/logs/ducke.log immediately
	logDir := filepath.Join(appDataDir, "logs")
	_ = os.MkdirAll(logDir, 0755)
	logFile := filepath.Join(logDir, "ducke.log")
	if err := appLogger.SetLogFile(logFile); err != nil {
		log.Printf("[System] Failed to initialize file logger at %s: %v", logFile, err)
	}

	cfgMgr, err := config.NewConfigManager(appDataDir)
	if err != nil {
		log.Fatalf("failed to init config manager: %v", err)
	}
	a.cfgManager = cfgMgr

	appLogger.SetEnabled(cfgMgr.GetSettings().EnableLogs)
	log.Printf("[System] ===========================================")
	log.Printf("[System] Ducke v%s starting up", AppVersion)
	log.Printf("[System] AppData: %s", appDataDir)
	log.Printf("[System] LogFile: %s", logFile)
	log.Printf("[System] Runtime: %s %s (%d CPUs)", runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	log.Printf("[System] Settings: LogsEnabled=%v, TorrentSources=%d", cfgMgr.GetSettings().EnableLogs, len(cfgMgr.GetSettings().TorrentSources))
	for _, src := range cfgMgr.GetSettings().TorrentSources {
		log.Printf("[System] -> Source: \"%s\" (enabled=%v, items=%d, url=%s)", src.Name, src.Enabled, src.ItemCount, src.URL)
	}
	log.Printf("[System] ===========================================")

	dbStart := time.Now()
	db, err := database.InitDB(appDataDir)
	if err != nil {
		log.Fatalf("failed to init database: %v", err)
	}
	if err := community.ApplyPendingProfile(appDataDir, db); err != nil {
		log.Fatalf("Cannot restore community profile: %v", err)
	}
	a.db = db
	log.Printf("[System] SQLite database ready (took %v)", time.Since(dbStart))

	a.steamService = metadata.NewSteamService(db)
	a.steamService.SetBaseContext(a.syncCtx)
	a.collectionsService = collections.NewStopGameService(db)
	a.steamManager = steam.NewManager()
	a.updater = updater.NewUpdater("makswh/ducke", AppVersion, appDataDir)
	a.updater.BeforeExit = func() {
		a.forceQuit.Store(true)
		a.shutdown(a.ctx)
	}

	// Initialize single app-wide GeoIP CountryFilter (applies everywhere except Steam services)
	initSettings := cfgMgr.GetSettings()
	geoDB, isCustomGeo, geoErr := geoip.LoadDatabase(appDataDir)
	if geoErr != nil {
		log.Printf("[GeoIP] Warning: failed to load GeoIP database: %v", geoErr)
	} else {
		v4, v6, cc, _, _ := geoDB.Stats()
		log.Printf("[GeoIP] Database loaded (IPv4 ranges: %d, IPv6 ranges: %d, Countries: %d, Custom: %v)",
			v4, v6, cc, isCustomGeo)
	}
	a.countryFilter = geoip.NewCountryFilter(geoDB, initSettings.TorrentAllowedCountries, isCustomGeo)
	a.countryFilter.SetPolicy(initSettings.TorrentAllowedCountries, initSettings.CountryAllowLAN, initSettings.CountryStrictMode)

	remote.SetCountryFilter(a.countryFilter)
	ddl.SetCountryFilter(a.countryFilter)
	a.collectionsService.SetCountryFilter(a.countryFilter)
	a.updater.SetCountryFilter(a.countryFilter)

	// Initialize Windows taskbar progress integration (system tray is managed natively by Wails v3)
	a.winShell = winshell.NewController("Ducke", a.trayIconICO, winshell.TrayCallbacks{
		OnShow: a.ShowFromTray,
		OnQuit: a.QuitApp,
	})
	if err := a.winShell.Start(); err != nil {
		log.Printf("[System] Warning: failed to start Windows shell integration (tray/taskbar): %v", err)
	}

	// Initialize downloader and stream progress via Wails Events + Windows taskbar progress + completion notifications
	a.downloader = downloader.NewDownloadManagerWithFilter(db, cfgMgr, a.countryFilter, func(event downloader.DownloadProgressEvent) {
		a.emitEvent(appevents.DownloadProgress, event)
		a.syncTaskbarProgress()
		a.handleDownloadProgressForNotify(event)
	}, func() {
		a.emitEvent(appevents.DownloadsUpdated, nil)
		a.syncTaskbarProgress()
	})

	// Initialize external scraper addons manager & background scheduler
	a.initScraperManager()
	if a.scraperManager != nil {
		a.scraperManager.SetCountryFilter(a.countryFilter)
	}

	// Initialize content-addressed local LRU cache for Steam/SGDB images (available even without Community)
	a.steamImageCache = metadata.NewSteamImageCache(appDataDir, db, initSettings.MetadataP2P.ImageCacheMaxMB)
	if dl := a.downloader.DownloadLimiter(); dl != nil {
		a.steamImageCache.SetDownloadLimiter(dl)
	}
	a.steamService.SetImageCache(a.steamImageCache)

	// Initialize Community P2P service and attach its swarm engine + shared upload limiter to DownloadManager
	commEmit := func(eventName string, data ...any) {
		a.emitEvent(eventName, data...)
		if eventName == "community:notify" && len(data) > 0 {
			if evt, ok := data[0].(community.CommunityNotifyEvent); ok {
				a.handleBackgroundCommunityNotify(evt)
			}
		}
	}
	if commSvc, err := community.NewCommunityService(appDataDir, db, cfgMgr, a.steamService, commEmit); err != nil {
		log.Printf("[Community] Warning: failed to initialize community service: %v", err)
	} else {
		a.community = commSvc
		a.community.SetCountryFilter(a.countryFilter)
		if ul := a.downloader.UploadLimiter(); ul != nil {
			a.community.SetUploadLimiter(ul)
		}
		if dl := a.downloader.DownloadLimiter(); dl != nil {
			a.community.SetDownloadLimiter(dl)
		}
		a.steamImageCache.SetP2PProvider(a.community)
		a.steamService.SetP2PProvider(a.community)
		a.community.SetSteamImageCache(a.steamImageCache)
		a.community.SetMetadataUpdateHook(func(appIDs []int) {
			a.invalidateTorrentCache()
			a.invalidateCatalogCache()
			a.emitEvent(appevents.MetadataP2PUpdated, appIDs)
		})
		a.downloader.SetP2PEngine(commSvc.TransferEngine())
		commSvc.Start(ctx)
		a.emitEvent(appevents.CommunityState, commSvc.GetStatus())
		a.emitEvent(appevents.CommunityReady, nil)
		log.Printf("[Community] P2P service ready (peerId=%s)", commSvc.Identity().PeerID)
	}

	// Background check for updates after interface finishes initial load (if enabled in settings)
	a.spawnBackground("updater startup check", func(bgCtx context.Context) {
		select {
		case <-bgCtx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		if a.cfgManager == nil || !a.cfgManager.GetSettings().AutoCheckUpdates {
			log.Printf("[Updater] Startup update check disabled in settings")
			return
		}
		if a.updater != nil {
			checkCtx, cancel := context.WithTimeout(bgCtx, 25*time.Second)
			defer cancel()
			info, err := a.updater.CheckForUpdates(checkCtx)
			if err == nil && info != nil && info.HasUpdate && info.DownloadURL != "" {
				log.Printf("[Updater] New version available: %s (current: %s)", info.LatestVersion, info.CurrentVersion)
				a.emitEvent(appevents.UpdateAvailable, info)
			}
		}
	})

	// Pre-warm torrent catalog cache into memory in background immediately
	a.spawnBackground("torrent catalog pre-warm", func(_ context.Context) {
		log.Printf("[Torrent] Starting background catalog pre-warming...")
		pwStart := time.Now()
		a.torrentMu.Lock()
		didSync, err := a.ensureTorrentCacheLocked(false)
		count := len(a.torrentCache)
		a.torrentMu.Unlock()
		log.Printf("[Torrent] Background catalog pre-warming finished (games=%d, synced=%v, err=%v, took %v)", count, didSync, err, time.Since(pwStart))
		if didSync {
			a.emitEvent(appevents.TorrentsUpdated, nil)
		}
	})

	// Start background enrichment without blocking SQLite startup queries
	a.spawnBackground("background enrichment starter", func(bgCtx context.Context) {
		select {
		case <-bgCtx.Done():
			return
		case <-time.After(6 * time.Second): // Give frontend quiet time to fetch initial catalog
		}
		log.Printf("[System] Starting background enrichment worker...")
		a.triggerBackgroundEnrichment()
	})

	a.emitEvent(appevents.DownloadsUpdated, nil)
}

func (a *App) triggerBackgroundEnrichment() {
	if a.steamService == nil {
		return
	}
	a.steamService.StartBackgroundEnrichment(
		func(gameID int64, appID int) {
			if game, err := a.db.GetGameByID(gameID); err == nil && game != nil {
				a.updateAllCachedGameItems(game)
				a.emitEvent(appevents.GameEnriched, game)
				if game.IconURL != "" {
					a.emitEvent(appevents.GameIconUpdated, map[string]interface{}{
						"gameId":  gameID,
						"appId":   appID,
						"iconUrl": game.IconURL,
					})
				}
			}
		},
		func(progress metadata.MetadataProgress) {
			a.emitEvent(appevents.MetadataProgress, progress)
		},
	)
}

func (a *App) onWindowReady() {
	if a.winShell != nil {
		if a.mainWin != nil {
			a.winShell.SetMainWindowHWND(uintptr(a.mainWin.NativeWindow()))
		}
		a.winShell.BindMainWindow()
		a.syncTaskbarProgress()
	}
}

func (a *App) releaseIdleMemory() {
	if a.db != nil {
		a.db.InvalidateLibraryMatcher()
	}
	debug.FreeOSMemory()
}

func (a *App) beforeClose(e *application.WindowEvent) {
	if a.forceQuit.Load() {
		return
	}
	if a.sysTray != nil && a.mainWin != nil {
		a.mainWin.Hide()
		e.Cancel()
		go a.releaseIdleMemory()
	}
}

// ShowFromTray restores and focuses the main application window from the system tray.
func (a *App) ShowFromTray() {
	if a.mainWin == nil {
		return
	}
	a.mainWin.Show()
	if a.mainWin.IsMinimised() {
		a.mainWin.UnMinimise()
	}
	a.mainWin.Focus()
	if a.winShell != nil {
		if a.mainWin != nil {
			a.winShell.ApplyWindowIcon(uintptr(a.mainWin.NativeWindow()))
		}
		a.winShell.BringMainWindowToFront()
		a.syncTaskbarProgress()
		time.AfterFunc(150*time.Millisecond, a.syncTaskbarProgress)
	}
}

// QuitApp bypasses close-to-tray and exits the application cleanly.
func (a *App) QuitApp() {
	a.forceQuit.Store(true)
	if a.wailsApp != nil {
		a.wailsApp.Quit()
	}
}

func (a *App) triggerTrayAction(action, tab string) {
	a.ShowFromTray()
	a.emitEvent(appevents.TrayAction, map[string]string{
		"action": action,
		"tab":    tab,
	})
}

func (a *App) openDownloadsFolderFromTray() {
	path := ""
	if a.cfgManager != nil {
		path = a.cfgManager.GetSettings().DownloadPath
	}
	if path != "" {
		go func() {
			_ = a.OpenLocalFolder(path)
		}()
	}
}

func (a *App) pauseAllFromTray() {
	if a.downloader != nil {
		a.downloader.PauseAll()
		go a.syncTaskbarProgress()
	}
}

func (a *App) resumeAllFromTray() {
	if a.downloader != nil {
		a.downloader.ResumeAll()
		go a.syncTaskbarProgress()
	}
}

func computeDownloadTrayFlags(tasks []downloader.DownloadProgressEvent) (canPause bool, canResume bool) {
	for _, t := range tasks {
		switch t.Status {
		case downloader.StatusDownloading, downloader.StatusScanning, downloader.StatusQueued:
			canPause = true
		case downloader.StatusPaused:
			canResume = true
		}
	}
	return canPause, canResume
}

func computeDownloadShellProgress(tasks []downloader.DownloadProgressEvent) (winshell.ProgressState, uint64, uint64, string) {
	var downloadingCount, extractingCount int
	var totalBytes, downloadedBytes int64
	var maxPct, extractPct float64
	var hasPending bool

	for _, t := range tasks {
		switch t.Status {
		case downloader.StatusDownloading:
			downloadingCount++
			if t.TotalBytes > 0 {
				totalBytes += t.TotalBytes
				dl := t.DownloadedBytes
				if dl < 0 {
					dl = 0
				}
				if dl > t.TotalBytes {
					dl = t.TotalBytes
				}
				downloadedBytes += dl
			}
			if t.ProgressPercent > maxPct {
				maxPct = t.ProgressPercent
			}
		case downloader.StatusExtracting:
			extractingCount++
			if t.ProgressPercent > extractPct {
				extractPct = t.ProgressPercent
			}
		case downloader.StatusScanning, downloader.StatusQueued:
			hasPending = true
		}
	}

	if downloadingCount > 0 {
		if totalBytes > 0 {
			pct := (float64(downloadedBytes) / float64(totalBytes)) * 100
			if pct < 0 {
				pct = 0
			} else if pct > 100 {
				pct = 100
			}
			completed := uint64(math.Round(pct * 100))
			return winshell.ProgressNormal, completed, 10000, fmt.Sprintf("Ducke — Загрузка %.0f%%", pct)
		}
		if maxPct > 0 {
			pct := maxPct
			if pct > 100 {
				pct = 100
			}
			completed := uint64(math.Round(pct * 100))
			return winshell.ProgressNormal, completed, 10000, fmt.Sprintf("Ducke — Загрузка %.0f%%", pct)
		}
		return winshell.ProgressIndeterminate, 0, 0, "Ducke — Подготовка загрузки..."
	}

	if extractingCount > 0 {
		if extractPct > 0 {
			pct := extractPct
			if pct > 100 {
				pct = 100
			}
			completed := uint64(math.Round(pct * 100))
			return winshell.ProgressNormal, completed, 10000, fmt.Sprintf("Ducke — Распаковка %.0f%%", pct)
		}
		return winshell.ProgressIndeterminate, 0, 0, "Ducke — Распаковка..."
	}

	if hasPending {
		return winshell.ProgressIndeterminate, 0, 0, "Ducke — Подготовка загрузки..."
	}

	return winshell.ProgressNone, 0, 0, "Ducke"
}

func (a *App) syncTaskbarProgress() {
	if a.downloader == nil {
		return
	}
	tasks := a.downloader.GetTasks()
	state, completed, total, tooltip := computeDownloadShellProgress(tasks)
	canPause, canResume := computeDownloadTrayFlags(tasks)
	if a.winShell != nil {
		a.winShell.SetTaskbarProgress(state, completed, total)
	}
	a.trayMu.Lock()
	textChanged := tooltip != a.lastTrayText
	flagsChanged := canPause != a.lastTrayCanPause || canResume != a.lastTrayCanResume
	if textChanged {
		a.lastTrayText = tooltip
	}
	if flagsChanged {
		a.lastTrayCanPause = canPause
		a.lastTrayCanResume = canResume
	}
	sysTray := a.sysTray
	statusItem := a.trayStatusItem
	pauseAllItem := a.trayPauseAllItem
	resumeAllItem := a.trayResumeAllItem
	trayMenu := a.trayMenu
	a.trayMu.Unlock()

	if textChanged && sysTray != nil {
		sysTray.SetTooltip(tooltip)
	}
	if (textChanged || flagsChanged) && trayMenu != nil {
		if textChanged && statusItem != nil {
			statusItem.SetLabel(tooltip)
		}
		if flagsChanged && pauseAllItem != nil {
			pauseAllItem.SetEnabled(canPause)
		}
		if flagsChanged && resumeAllItem != nil {
			resumeAllItem.SetEnabled(canResume)
		}
		trayMenu.Update()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.shutdownOnce.Do(func() {
		a.shutdownDone.Store(true)
		if a.syncCancel != nil {
			a.syncCancel()
		}
		if a.winShell != nil {
			a.winShell.Close()
		}
		if a.scraperManager != nil {
			a.scraperManager.Shutdown()
		}
		if a.steamService != nil {
			a.steamService.StopBackgroundEnrichment()
		}
		if a.community != nil {
			a.community.Stop()
		}
		if a.downloader != nil {
			a.downloader.Shutdown()
		}
		drainDone := make(chan struct{})
		go func() {
			a.bgWG.Wait()
			close(drainDone)
		}()
		select {
		case <-drainDone:
		case <-time.After(2 * time.Second):
			log.Printf("[System] Timed out waiting for background goroutines during shutdown")
		}
		if a.db != nil {
			_ = a.db.Close()
		}
	})
}
