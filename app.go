package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/collections"
	"gamevault/pkg/community"
	"gamevault/pkg/config"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/logger"
	"gamevault/pkg/metadata"
	"gamevault/pkg/notify"
	"gamevault/pkg/scrapers"
	"gamevault/pkg/steam"
	"gamevault/pkg/updater"
	"gamevault/pkg/winshell"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// AppVersion is the single source of truth for application version
const AppVersion = "1.3.3"

// App struct
type App struct {
	ctx                context.Context
	db                 *database.Database
	cfgManager         *config.ConfigManager
	steamService       *metadata.SteamService
	steamManager       *steam.Manager
	downloader         *downloader.DownloadManager
	community          *community.CommunityService
	collectionsService *collections.StopGameService
	updater            *updater.Updater
	scraperManager     *scrapers.Manager

	catalogMu            sync.Mutex
	catalogCache         []database.GameEntity
	catalogCacheValid    bool
	lastScannedServerSig string

	torrentMu           sync.RWMutex
	torrentCache        []database.GameEntity
	torrentCacheByID    map[int64]int
	torrentCacheByAppID map[int][]int
	torrentCacheValid   bool

	enrichmentInFlight sync.Map
	dominantColorCache sync.Map
	appDataDir         string

	syncMu         sync.Mutex
	syncCond       *sync.Cond
	syncInFlight   bool
	lastSyncReport *SourceSyncReport
	sourceSyncHTTP *http.Client
	syncHTTPOnce   sync.Once
	syncCtx        context.Context
	syncCancel     context.CancelFunc

	trayIconICO []byte
	appIconPNG  []byte
	notifier    *notify.Notifier
	winShell    *winshell.Controller
	forceQuit   atomic.Bool
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{}
}

func (a *App) emitEvent(eventName string, optionalData ...interface{}) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, eventName, optionalData...)
	}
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

	appLogger := logger.InitLogger(3000)
	appLogger.SetHook(func(entry logger.LogEntry) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "log:entry", entry)
		}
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
	a.db = db
	log.Printf("[System] SQLite database ready (took %v)", time.Since(dbStart))

	a.steamService = metadata.NewSteamService(db)
	a.collectionsService = collections.NewStopGameService(db)
	a.steamManager = steam.NewManager()
	a.updater = updater.NewUpdater("makswh/ducke", AppVersion, appDataDir)
	a.updater.BeforeExit = func() {
		a.forceQuit.Store(true)
		a.shutdown(a.ctx)
	}

	// Initialize native OS notifications (Windows Toast / Linux D-Bus + notify-send)
	iconPath := ""
	if len(a.appIconPNG) > 0 {
		p := filepath.Join(appDataDir, "appicon.png")
		if _, statErr := os.Stat(p); os.IsNotExist(statErr) {
			_ = os.WriteFile(p, a.appIconPNG, 0644)
		}
		if _, statErr := os.Stat(p); statErr == nil {
			iconPath = p
		}
	}
	a.notifier = notify.New("Ducke", iconPath)

	// Initialize Windows system tray icon and taskbar progress integration
	a.winShell = winshell.NewController("Ducke", a.trayIconICO, winshell.TrayCallbacks{
		OnShow: a.ShowFromTray,
		OnQuit: a.QuitApp,
	})
	if err := a.winShell.Start(); err != nil {
		log.Printf("[System] Warning: failed to start Windows shell integration (tray/taskbar): %v", err)
	}

	// Initialize downloader and stream progress via Wails Events + Windows taskbar progress
	a.downloader = downloader.NewDownloadManager(db, cfgMgr, func(event downloader.DownloadProgressEvent) {
		a.emitEvent("download:progress", event)
		a.syncTaskbarProgress()
	}, func() {
		a.emitEvent("downloads:updated", nil)
		a.syncTaskbarProgress()
	})

	// Initialize external scraper addons manager & background scheduler
	a.initScraperManager()

	// Initialize Community P2P service and attach its swarm engine to DownloadManager
	if commSvc, err := community.NewCommunityService(appDataDir, db, cfgMgr, a.steamService, a.emitEvent); err != nil {
		log.Printf("[Community] Warning: failed to initialize community service: %v", err)
	} else {
		a.community = commSvc
		a.downloader.SetP2PEngine(commSvc.TransferEngine())
		commSvc.Start(ctx)
		a.emitEvent("community:state", commSvc.GetStatus())
		a.emitEvent("community:ready", nil)
		log.Printf("[Community] P2P service ready (peerId=%s)", commSvc.Identity().PeerID)
	}

	// Background check for updates after interface finishes initial load (if enabled in settings)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Updater] Recovered from panic in updater goroutine: %v", r)
			}
		}()
		time.Sleep(3 * time.Second)
		if a.cfgManager == nil || !a.cfgManager.GetSettings().AutoCheckUpdates {
			log.Printf("[Updater] Startup update check disabled in settings")
			return
		}
		if a.updater != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			info, err := a.updater.CheckForUpdates(ctx)
			if err == nil && info != nil && info.HasUpdate && info.DownloadURL != "" {
				log.Printf("[Updater] New version available: %s (current: %s)", info.LatestVersion, info.CurrentVersion)
				a.emitEvent("update:available", info)
			}
		}
	}()

	// Pre-warm torrent catalog cache into memory in background immediately
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Torrent] Recovered from panic in pre-warming goroutine: %v", r)
			}
		}()
		log.Printf("[Torrent] Starting background catalog pre-warming...")
		pwStart := time.Now()
		a.torrentMu.Lock()
		err := a.ensureTorrentCacheLocked(false)
		count := len(a.torrentCache)
		a.torrentMu.Unlock()
		log.Printf("[Torrent] Background catalog pre-warming finished (games=%d, err=%v, took %v)", count, err, time.Since(pwStart))
		a.emitEvent("torrents:updated", nil)
	}()

	// Start background enrichment without blocking SQLite startup queries
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[System] Recovered from panic in background enrichment starter: %v", r)
			}
		}()
		time.Sleep(6000 * time.Millisecond) // Give frontend quiet time to fetch initial catalog
		log.Printf("[System] Starting background enrichment worker...")
		a.triggerBackgroundEnrichment()
	}()

	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "downloads:updated", nil)
	}
}

func (a *App) triggerBackgroundEnrichment() {
	if a.steamService == nil {
		return
	}
	a.steamService.StartBackgroundEnrichment(
		func(gameID int64, appID int) {
			if game, err := a.db.GetGameByID(gameID); err == nil && game != nil {
				a.updateAllCachedGameItems(game)
				if a.ctx != nil {
					wailsRuntime.EventsEmit(a.ctx, "game:enriched", game)
					if game.IconURL != "" {
						wailsRuntime.EventsEmit(a.ctx, "game:icon-updated", map[string]interface{}{
							"gameId":  gameID,
							"appId":   appID,
							"iconUrl": game.IconURL,
						})
					}
				}
			}
		},
		func(progress metadata.MetadataProgress) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "metadata:progress", progress)
			}
		},
	)
}

func (a *App) onWindowReady() {
	if a.winShell != nil {
		a.winShell.BindMainWindow()
		a.syncTaskbarProgress()
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.forceQuit.Load() {
		return false
	}
	if a.winShell != nil && a.winShell.IsTrayActive() {
		wailsRuntime.WindowHide(ctx)
		return true
	}
	return false
}

// ShowFromTray restores and focuses the main application window from the system tray.
func (a *App) ShowFromTray() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowShow(a.ctx)
	if wailsRuntime.WindowIsMinimised(a.ctx) {
		wailsRuntime.WindowUnminimise(a.ctx)
	}
	if a.winShell != nil {
		a.winShell.BringMainWindowToFront()
		a.syncTaskbarProgress()
		time.AfterFunc(150*time.Millisecond, a.syncTaskbarProgress)
	}
}

// QuitApp bypasses close-to-tray and exits the application cleanly.
func (a *App) QuitApp() {
	a.forceQuit.Store(true)
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

func computeDownloadShellProgress(tasks []downloader.DownloadProgressEvent) (winshell.ProgressState, uint64, uint64, string) {
	var downloadingCount int
	var totalBytes, downloadedBytes int64
	var maxPct float64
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

	if hasPending {
		return winshell.ProgressIndeterminate, 0, 0, "Ducke — Подготовка загрузки..."
	}

	return winshell.ProgressNone, 0, 0, "Ducke"
}

func (a *App) syncTaskbarProgress() {
	if a.winShell == nil || a.downloader == nil {
		return
	}
	state, completed, total, tooltip := computeDownloadShellProgress(a.downloader.GetTasks())
	a.winShell.SetTaskbarProgress(state, completed, total)
	a.winShell.SetTooltip(tooltip)
}

func (a *App) shutdown(ctx context.Context) {
	if a.winShell != nil {
		a.winShell.Close()
	}
	if a.scraperManager != nil {
		a.scraperManager.Shutdown()
	}
	if a.syncCancel != nil {
		a.syncCancel()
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
	if a.db != nil {
		_ = a.db.Close()
	}
}
