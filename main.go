package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	_ "gamevault/pkg/downloader/classicfileio"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

//go:embed build/windows/icon.ico
var trayIconICO []byte

func main() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(75)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(512 << 20)
	}

	// Create an instance of the app structure
	app := NewApp()
	app.trayIconICO = trayIconICO
	app.appIconPNG = icon

	// Configure WebView2: disable unnecessary Edge/Chromium features while keeping
	// GPU hardware acceleration on by default (opt-out via --disable-gpu or DUCKE_DISABLE_GPU=1).
	webView2Cfg := buildWebView2Config(os.Args[1:], os.Getenv)

	assetHandler := NewAssetHandler(app)
	notifSvc := notifications.New()
	app.notifications = notifSvc
	notifSvc.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			return
		}
		app.ShowFromTray()
		if len(result.Response.UserInfo) > 0 {
			app.emitEvent("notification:clicked", result.Response.UserInfo)
		}
	})

	appIcon := icon
	if runtime.GOOS == "windows" && len(trayIconICO) > 0 {
		appIcon = trayIconICO
	}

	wailsApp := application.New(application.Options{
		Name:        "Ducke",
		Description: "Ducke Game Launcher",
		Icon:        appIcon,
		Services: []application.Service{
			application.NewService(app),
			application.NewService(notifSvc),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.ducke.app",
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				app.ShowFromTray()
			},
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: assetHandler.Middleware(),
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed:          true,
			AllowSingleSignOnUsingOSPrimaryAccount: false,
			DisabledFeatures:                       webView2Cfg.DisabledFeatures,
			AdditionalBrowserArgs:                  webView2Cfg.AdditionalBrowserArgs,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
			ProgramName:                   "Ducke",
			ApplicationID:                 "com.ducke.Ducke",
		},
	})
	app.wailsApp = wailsApp

	// Main frameless application window
	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Ducke",
		Width:            1280,
		Height:           800,
		MinWidth:         1024,
		MinHeight:        640,
		Frameless:        true,
		Hidden:           true,
		EnableFileDrop:     true,
		ZoomControlEnabled: false,
		BackgroundColour:   application.NewRGBA(7, 8, 10, 255), // #07080a
		Windows: application.WindowsWindow{
			DisableIcon:             false,
			Theme:                   application.Dark,
			EnableSwipeGestures:     false,
			GeneralAutofillEnabled:  false,
			PasswordAutosaveEnabled: false,
		},
		Linux: application.LinuxWindow{
			Icon:                icon,
			WindowIsTranslucent: false,
			WebviewGpuPolicy:    application.WebviewGpuPolicyAlways,
		},
	})
	app.mainWin = mainWin

	// Close-to-tray interception (RegisterHook runs before Wails default WindowClosing handler so e.Cancel() works)
	mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		app.beforeClose(e)
	})

	// Bridge OS file drops to frontend listeners
	mainWin.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		if ctx := e.Context(); ctx != nil {
			if files := ctx.DroppedFiles(); len(files) > 0 {
				wailsApp.Event.Emit("wails:file-drop", files)
			}
		}
	})

	// Initial center, theme, show, and delayed catalog/settings sync once webview runtime is ready
	var readyOnce sync.Once
	mainWin.OnWindowEvent(events.Common.WindowRuntimeReady, func(_ *application.WindowEvent) {
		readyOnce.Do(func() {
			mainWin.Center()
			if app.cfgManager != nil {
				app.applyWindowTheme(app.cfgManager.GetSettings().Theme)
			}
			if app.winShell != nil {
				app.winShell.SetMainWindowHWND(uintptr(mainWin.NativeWindow()))
			}
			mainWin.Show()
			app.onWindowReady()
			go func() {
				if app.ctx != nil {
					select {
					case <-app.ctx.Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
				} else {
					time.Sleep(100 * time.Millisecond)
				}
				if app.cfgManager != nil {
					app.emitEvent("settings:updated", app.cfgManager.GetSettings())
				}
				app.emitEvent("torrents:updated", nil)
			}()
		})
	})

	// Native Wails v3 cross-platform SystemTray (replaces custom Win32 Shell_NotifyIconW tray)
	sysTray := wailsApp.SystemTray.New()
	if runtime.GOOS == "windows" && len(trayIconICO) > 0 {
		sysTray.SetIcon(trayIconICO)
	} else {
		sysTray.SetIcon(icon)
	}
	sysTray.SetTooltip("Ducke")

	trayMenu := wailsApp.NewMenu()
	statusItem := trayMenu.Add("Ducke")
	statusItem.SetEnabled(false)
	trayMenu.AddSeparator()
	trayMenu.Add("Открыть Ducke").OnClick(func(_ *application.Context) {
		app.ShowFromTray()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Выход").OnClick(func(_ *application.Context) {
		app.QuitApp()
	})
	sysTray.SetMenu(trayMenu)
	sysTray.OnClick(func() {
		app.ShowFromTray()
	})
	sysTray.OnDoubleClick(func() {
		app.ShowFromTray()
	})

	app.sysTray = sysTray
	app.trayMenu = trayMenu
	app.trayStatusItem = statusItem

	if err := wailsApp.Run(); err != nil {
		log.Printf("[System] Wails runtime exited with error: %v", err)
		os.Exit(1)
	}
}
