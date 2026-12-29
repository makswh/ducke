//go:build windows

package winshell

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy        = 0x0002
	wmApp            = 0x8000
	wmSyncState      = wmApp + 2
	wmShutdown       = wmApp + 3
	wsOverlapped     = 0x00000000
	swShow           = 5
	swRestore        = 9
	trayClassName    = "DuckeTaskbarWorkerClass"
	wailsWindowClass = "WailsWebviewWindow"

	wmSetIcon   = 0x0080
	iconSmall   = 0
	iconBig     = 1
	gclpHIcon   = ^uintptr(13) // GCLP_HICON (-14)
	gclpHIconSm = ^uintptr(33) // GCLP_HICONSM (-34)

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaUseImmersiveDarkMode19 = 19
)

var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")
	dwmapiDLL   = windows.NewLazySystemDLL("dwmapi.dll")

	procRegisterClassExW       = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow          = user32DLL.NewProc("DestroyWindow")
	procDefWindowProcW         = user32DLL.NewProc("DefWindowProcW")
	procGetMessageW            = user32DLL.NewProc("GetMessageW")
	procTranslateMessage       = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW       = user32DLL.NewProc("DispatchMessageW")
	procPostMessageW           = user32DLL.NewProc("PostMessageW")
	procPostQuitMessage        = user32DLL.NewProc("PostQuitMessage")
	procSetForegroundWindow    = user32DLL.NewProc("SetForegroundWindow")
	procShowWindow             = user32DLL.NewProc("ShowWindow")
	procIsIconic               = user32DLL.NewProc("IsIconic")
	procIsWindow               = user32DLL.NewProc("IsWindow")
	procEnumWindows            = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadProcess = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetClassNameW          = user32DLL.NewProc("GetClassNameW")
	procSendMessageW           = user32DLL.NewProc("SendMessageW")
	procSetClassLongPtrW       = user32DLL.NewProc("SetClassLongPtrW")
	procSetClassLongW          = user32DLL.NewProc("SetClassLongW")
	procGetModuleHandleW       = kernel32DLL.NewProc("GetModuleHandleW")
	procDwmSetWindowAttribute  = dwmapiDLL.NewProc("DwmSetWindowAttribute")

	registerOnce     sync.Once
	registerErr      error
	wndProcCallback  uintptr
	enumCallback     uintptr
	controllersByWnd sync.Map // map[uintptr]*Controller

	enumMu     sync.Mutex
	enumTarget *enumWindowSearch
)

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type enumWindowSearch struct {
	pid         uint32
	excludeHwnd uintptr
	exactHwnd   uintptr
	fallback    uintptr
}

// Controller manages Windows taskbar progress (ITaskbarList3) and DWM theme hints.
// System tray is handled natively by Wails v3.2.0 SystemTray so no duplicate icon is created.
type Controller struct {
	title     string
	iconICO   []byte
	callbacks TrayCallbacks

	workerHwnd atomic.Uintptr
	mainHwnd   atomic.Uintptr
	closed     atomic.Bool
	closeOnce  sync.Once
	done       chan struct{}

	taskbar *taskbarList3

	mu                sync.Mutex
	progressState     ProgressState
	progressDone      uint64
	progressTotal     uint64
	hasPendingUpdate  bool
	windowIconsLoaded bool
	bigIcon           uintptr
	bigIconOwned      bool
	smallIcon         uintptr
	smallIconOwned    bool
}

// NewController creates a new Windows shell controller for taskbar progress & window focus helpers.
func NewController(title string, iconICO []byte, callbacks TrayCallbacks) *Controller {
	if title == "" {
		title = "Ducke"
	}
	return &Controller{
		title:     title,
		iconICO:   iconICO,
		callbacks: callbacks,
		done:      make(chan struct{}),
	}
}

func initWindowClass() error {
	registerOnce.Do(func() {
		wndProcCallback = syscall.NewCallback(workerWndProc)
		enumCallback = syscall.NewCallback(enumWindowsProc)

		classNamePtr, err := windows.UTF16PtrFromString(trayClassName)
		if err != nil {
			registerErr = err
			return
		}
		hInst, _, _ := procGetModuleHandleW.Call(0)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProcCallback,
			hInstance:     hInst,
			lpszClassName: classNamePtr,
		}
		atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			registerErr = fmt.Errorf("RegisterClassExW failed: %v", callErr)
		}
	})
	return registerErr
}

// Start launches the dedicated STA/message-loop thread and initializes ITaskbarList3.
func (c *Controller) Start() error {
	if err := initWindowClass(); err != nil {
		return err
	}

	ready := make(chan error, 1)
	go c.runWorker(ready)
	return <-ready
}

func (c *Controller) runWorker(ready chan<- error) {
	defer close(c.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Initialize COM STA for ITaskbarList3
	hrCo, _, _ := procCoInitializeEx.Call(0, coinitApartmentThread)
	coInitialized := hrCo == 0 || hrCo == 1 // S_OK or S_FALSE
	if coInitialized {
		defer procCoUninitialize.Call()
	}

	classNamePtr, _ := windows.UTF16PtrFromString(trayClassName)
	winTitlePtr, _ := windows.UTF16PtrFromString(c.title + " Taskbar Worker")
	hInst, _, _ := procGetModuleHandleW.Call(0)

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(winTitlePtr)),
		wsOverlapped,
		0, 0, 0, 0,
		0, 0,
		hInst,
		0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("CreateWindowExW failed: %v", createErr)
		return
	}

	c.workerHwnd.Store(hwnd)
	controllersByWnd.Store(hwnd, c)
	defer controllersByWnd.Delete(hwnd)
	defer c.workerHwnd.Store(0)

	if tl, err := newTaskbarList3(); err != nil {
		log.Printf("[WinShell] Warning: taskbar progress unavailable: %v", err)
	} else {
		c.taskbar = tl
		defer func() {
			if c.taskbar != nil {
				c.taskbar.Release()
				c.taskbar = nil
			}
		}()
	}

	ready <- nil

	// Sync any state queued before Start finished
	c.applyStateOnWorker()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (c *Controller) applyStateOnWorker() {
	c.mu.Lock()
	state := c.progressState
	done := c.progressDone
	total := c.progressTotal
	c.hasPendingUpdate = false
	c.mu.Unlock()

	if c.taskbar != nil {
		hwnd := c.resolveMainWindow()
		if hwnd != 0 {
			c.taskbar.SetProgress(hwnd, state, done, total)
		}
	}
}

func workerWndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	raw, ok := controllersByWnd.Load(hwnd)
	if !ok {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wparam, lparam)
		return ret
	}
	c := raw.(*Controller)

	switch message {
	case wmSyncState:
		c.applyStateOnWorker()
		return 0

	case wmShutdown:
		if c.taskbar != nil {
			if mainWnd := c.resolveMainWindow(); mainWnd != 0 {
				c.taskbar.SetProgress(mainWnd, ProgressNone, 0, 0)
			}
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wparam, lparam)
	return ret
}

func enumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	search := enumTarget
	if search == nil || hwnd == search.excludeHwnd {
		return 1
	}

	var pid uint32
	_, _, _ = procGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != search.pid {
		return 1
	}

	var classBuf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&classBuf[0])), uintptr(len(classBuf)))
	className := ""
	if n > 0 {
		className = windows.UTF16ToString(classBuf[:n])
	}
	if className == wailsWindowClass || className == "wailsWindow" {
		search.exactHwnd = hwnd
		return 0
	}
	if search.fallback == 0 && className != trayClassName {
		search.fallback = hwnd
	}
	return 1
}

func (c *Controller) resolveMainWindow() uintptr {
	cached := c.mainHwnd.Load()
	if cached != 0 {
		isValid, _, _ := procIsWindow.Call(cached)
		if isValid != 0 {
			return cached
		}
		c.mainHwnd.Store(0)
	}

	hwnd := findMainWindowHWND(c.workerHwnd.Load())
	if hwnd != 0 {
		c.mainHwnd.Store(hwnd)
	}
	return hwnd
}

func findMainWindowHWND(excludeHwnd uintptr) uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()

	search := enumWindowSearch{
		pid:         uint32(os.Getpid()),
		excludeHwnd: excludeHwnd,
	}
	enumTarget = &search
	defer func() { enumTarget = nil }()

	_, _, _ = procEnumWindows.Call(enumCallback, 0)
	if search.exactHwnd != 0 {
		return search.exactHwnd
	}
	return search.fallback
}

func (c *Controller) postSync() {
	hwnd := c.workerHwnd.Load()
	if hwnd != 0 && !c.closed.Load() {
		_, _, _ = procPostMessageW.Call(hwnd, wmSyncState, 0, 0)
	}
}

// IsTrayActive always returns false because Wails v3 native SystemTray owns the tray icon.
func (c *Controller) IsTrayActive() bool {
	return false
}

func (c *Controller) ensureWindowIconsLocked() {
	if c.windowIconsLoaded {
		return
	}
	c.windowIconsLoaded = true
	c.bigIcon, c.bigIconOwned = loadWindowIcon(c.iconICO, smCxIcon, smCyIcon, 32)
	c.smallIcon, c.smallIconOwned = loadWindowIcon(c.iconICO, smCxSmIcon, smCySmIcon, 16)
}

func setClassIcon(hwnd, index, hIcon uintptr) {
	if procSetClassLongPtrW.Find() == nil {
		_, _, _ = procSetClassLongPtrW.Call(hwnd, index, hIcon)
	} else {
		_, _, _ = procSetClassLongW.Call(hwnd, index, hIcon)
	}
}

// ApplyWindowIcon explicitly sets both ICON_BIG/ICON_SMALL and GCLP_HICON/GCLP_HICONSM
// on the main window HWND so Windows taskbar, Alt+Tab, and previews never fall back to IDI_APPLICATION.
func (c *Controller) ApplyWindowIcon(hwnd uintptr) {
	if hwnd == 0 {
		hwnd = c.resolveMainWindow()
	}
	if hwnd == 0 {
		return
	}

	c.mu.Lock()
	c.ensureWindowIconsLocked()
	big := c.bigIcon
	small := c.smallIcon
	c.mu.Unlock()

	if big != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
		setClassIcon(hwnd, gclpHIcon, big)
	}
	if small != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
		setClassIcon(hwnd, gclpHIconSm, small)
	}
}

// SetMainWindowHWND records the exact main window HWND (from Wails v3 NativeWindow()) and syncs state.
func (c *Controller) SetMainWindowHWND(hwnd uintptr) {
	if hwnd != 0 {
		c.mainHwnd.Store(hwnd)
		c.ApplyWindowIcon(hwnd)
		c.postSync()
	}
}

// BindMainWindow refreshes the cached main window HWND and applies pending taskbar state.
func (c *Controller) BindMainWindow() {
	if c.mainHwnd.Load() == 0 {
		c.resolveMainWindow()
	}
	c.postSync()
}

// BringMainWindowToFront restores (without un-maximizing) and focuses the main application window.
func (c *Controller) BringMainWindowToFront() {
	hwnd := c.resolveMainWindow()
	if hwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	c.postSync()
}

// SetTooltip is a no-op; Wails v3 native SystemTray manages the tray tooltip.
func (c *Controller) SetTooltip(_ string) {}

// SetTaskbarProgress updates the Windows taskbar progress indicator state and value.
func (c *Controller) SetTaskbarProgress(state ProgressState, completed, total uint64) {
	c.mu.Lock()
	if c.progressState == state && c.progressDone == completed && c.progressTotal == total {
		c.mu.Unlock()
		return
	}
	c.progressState = state
	c.progressDone = completed
	c.progressTotal = total
	c.hasPendingUpdate = true
	c.mu.Unlock()
	c.postSync()
}

// SetWindowTheme applies Windows DWM immersive dark mode attribute for the given theme ("dark", "light", "system").
func (c *Controller) SetWindowTheme(hwnd uintptr, mode string) {
	if hwnd == 0 {
		hwnd = c.resolveMainWindow()
	}
	if hwnd == 0 {
		return
	}
	var useDark uint32
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		useDark = 0
	case "system":
		useDark = detectSystemDarkMode()
	default:
		useDark = 1
	}
	if procDwmSetWindowAttribute.Find() == nil {
		hr, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&useDark)), unsafe.Sizeof(useDark))
		if int32(hr) < 0 {
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode19, uintptr(unsafe.Pointer(&useDark)), unsafe.Sizeof(useDark))
		}
	}
}

func detectSystemDarkMode() uint32 {
	var key windows.Handle
	path, err := windows.UTF16PtrFromString(`SOFTWARE\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err != nil {
		return 1
	}
	if err := windows.RegOpenKeyEx(windows.HKEY_CURRENT_USER, path, 0, windows.KEY_QUERY_VALUE, &key); err != nil {
		return 1
	}
	defer windows.RegCloseKey(key)

	valName, err := windows.UTF16PtrFromString("AppsUseLightTheme")
	if err != nil {
		return 1
	}
	var valType uint32
	var valData uint32
	valSize := uint32(unsafe.Sizeof(valData))
	if err := windows.RegQueryValueEx(key, valName, nil, &valType, (*byte)(unsafe.Pointer(&valData)), &valSize); err != nil {
		return 1
	}
	if valData == 1 {
		return 0 // Light
	}
	return 1 // Dark
}

// Close clears taskbar progress and stops the worker thread.
func (c *Controller) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		if hwnd := c.workerHwnd.Load(); hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmShutdown, 0, 0)
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
			}
		}
		c.mu.Lock()
		if c.bigIconOwned {
			destroyOwnedIcon(c.bigIcon)
		}
		if c.smallIconOwned {
			destroyOwnedIcon(c.smallIcon)
		}
		c.bigIcon = 0
		c.bigIconOwned = false
		c.smallIcon = 0
		c.smallIconOwned = false
		c.windowIconsLoaded = false
		c.mu.Unlock()
	})
}
