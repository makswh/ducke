package main

import (
	"embed"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

//go:embed build/windows/icon.ico
var trayIconICO []byte

func main() {
	// Create an instance of the app structure
	app := NewApp()
	app.trayIconICO = trayIconICO
	app.appIconPNG = icon

	// Enable WebView2 GPU hardware acceleration by default for smooth 60fps animations and hardware video decoding.
	// Can be disabled via --disable-gpu flag or DUCKE_DISABLE_GPU=1 environment variable if troubleshooting virtual display drivers.
	disableGPU := false
	for _, arg := range os.Args {
		if arg == "--disable-gpu" {
			disableGPU = true
			break
		}
		if arg == "--enable-gpu" {
			disableGPU = false
			break
		}
	}
	if os.Getenv("DUCKE_DISABLE_GPU") == "1" {
		disableGPU = true
	}

	var browserArgs []string
	if disableGPU {
		browserArgs = append(browserArgs, "--disable-gpu")
	}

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

	wailsApp := application.New(application.Options{
		Name:        "Ducke",
		Description: "Ducke Game Launcher",
		Icon:        icon,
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
			DisableQuitOnLastWindowClosed: true,
			AdditionalBrowserArgs:         browserArgs,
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
		EnableFileDrop:   true,
		BackgroundColour: application.NewRGBA(7, 8, 10, 255), // #07080a
		Windows: application.WindowsWindow{
			DisableIcon: false,
			Theme:       application.Dark,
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
			mainWin.Show()
			app.onWindowReady()
			go func() {
				time.Sleep(100 * time.Millisecond)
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
		println("Error:", err.Error())
	}
}
