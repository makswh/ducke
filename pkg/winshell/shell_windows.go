//go:build windows

package winshell

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmNull           = 0x0000
	wmDestroy        = 0x0002
	wmContextMenu    = 0x007B
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmSyncState      = wmApp + 2
	wmShutdown       = wmApp + 3
	wsOverlapped     = 0x00000000
	swShow           = 5
	swRestore        = 9
	nimAdd           = 0x00000000
	nimModify        = 0x00000001
	nimDelete        = 0x00000002
	nifMessage       = 0x00000001
	nifIcon          = 0x00000002
	nifTip           = 0x00000004
	mfString         = 0x00000000
	mfSeparator      = 0x00000800
	tpmLeftAlign     = 0x0000
	tpmBottomAlign   = 0x0020
	tpmRightButton   = 0x0002
	tpmReturnCmd     = 0x0100
	trayIconUID      = 1
	cmdTrayShow      = 1001
	cmdTrayQuit      = 1002
	trayClassName    = "DuckeTrayWindowClass"
	wailsWindowClass = "wailsWindow"
)

var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	shell32DLL  = windows.NewLazySystemDLL("shell32.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW        = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow           = user32DLL.NewProc("DestroyWindow")
	procDefWindowProcW          = user32DLL.NewProc("DefWindowProcW")
	procGetMessageW             = user32DLL.NewProc("GetMessageW")
	procTranslateMessage        = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW        = user32DLL.NewProc("DispatchMessageW")
	procPostMessageW            = user32DLL.NewProc("PostMessageW")
	procPostQuitMessage         = user32DLL.NewProc("PostQuitMessage")
	procRegisterWindowMessageW  = user32DLL.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu         = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW             = user32DLL.NewProc("AppendMenuW")
	procSetMenuDefaultItem      = user32DLL.NewProc("SetMenuDefaultItem")
	procTrackPopupMenuEx        = user32DLL.NewProc("TrackPopupMenuEx")
	procDestroyMenu             = user32DLL.NewProc("DestroyMenu")
	procGetCursorPos            = user32DLL.NewProc("GetCursorPos")
	procSetForegroundWindow     = user32DLL.NewProc("SetForegroundWindow")
	procShowWindow              = user32DLL.NewProc("ShowWindow")
	procIsIconic                = user32DLL.NewProc("IsIconic")
	procIsWindow                = user32DLL.NewProc("IsWindow")
	procEnumWindows             = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadProcess  = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetClassNameW           = user32DLL.NewProc("GetClassNameW")
	procShellNotifyIconW        = shell32DLL.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW        = kernel32DLL.NewProc("GetModuleHandleW")

	registerOnce     sync.Once
	registerErr      error
	wndProcCallback  uintptr
	enumCallback     uintptr
	wmTaskbarCreated uint32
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

// notifyIconDataW matches Win32 NOTIFYICONDATAW (976 bytes on amd64).
type notifyIconDataW struct {
	cbSize            uint32
	hWnd              uintptr
	uID               uint32
	uFlags            uint32
	uCallbackMessage  uint32
	hIcon             uintptr
	szTip             [128]uint16
	dwState           uint32
	dwStateMask       uint32
	szInfo            [256]uint16
	uVersionOrTimeout uint32
	szInfoTitle       [64]uint16
	dwInfoFlags       uint32
	guidItem          windows.GUID
	hBalloonIcon      uintptr
}

type enumWindowSearch struct {
	pid         uint32
	excludeHwnd uintptr
	exactHwnd   uintptr
	fallback    uintptr
}

// Controller manages the Windows system tray icon and taskbar progress indicator.
type Controller struct {
	title     string
	iconICO   []byte
	callbacks TrayCallbacks

	trayHwnd  atomic.Uintptr
	mainHwnd  atomic.Uintptr
	active    atomic.Bool
	closed    atomic.Bool
	closeOnce sync.Once
	done      chan struct{}

	hIcon     uintptr
	iconOwned bool
	taskbar   *taskbarList3

	mu               sync.Mutex
	tooltip          string
	appliedTooltip   string
	progressState    ProgressState
	progressDone     uint64
	progressTotal    uint64
	hasPendingUpdate bool
}

// NewController creates a new Windows shell controller.
func NewController(title string, iconICO []byte, callbacks TrayCallbacks) *Controller {
	if title == "" {
		title = "Ducke"
	}
	return &Controller{
		title:     title,
		iconICO:   iconICO,
		callbacks: callbacks,
		tooltip:   truncateTooltip(title, 127),
		done:      make(chan struct{}),
	}
}

func initWindowClass() error {
	registerOnce.Do(func() {
		wndProcCallback = syscall.NewCallback(trayWndProc)
		enumCallback = syscall.NewCallback(enumWindowsProc)

		taskbarCreatedStr, err := windows.UTF16PtrFromString("TaskbarCreated")
		if err == nil {
			r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarCreatedStr)))
			wmTaskbarCreated = uint32(r)
		}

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

// Start launches the dedicated STA/message-loop thread, adds the tray icon, and initializes ITaskbarList3.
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

	// Create hidden top-level window (NOT HWND_MESSAGE) so we receive TaskbarCreated broadcasts
	classNamePtr, _ := windows.UTF16PtrFromString(trayClassName)
	winTitlePtr, _ := windows.UTF16PtrFromString(c.title + " Tray")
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

	c.trayHwnd.Store(hwnd)
	controllersByWnd.Store(hwnd, c)
	defer controllersByWnd.Delete(hwnd)
	defer c.trayHwnd.Store(0)

	c.hIcon, c.iconOwned = loadTrayIcon(c.iconICO)
	defer func() {
		if c.iconOwned && c.hIcon != 0 {
			destroyOwnedIcon(c.hIcon)
			c.hIcon = 0
			c.iconOwned = false
		}
	}()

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

	if ok := c.addTrayIcon(); !ok {
		_, _, _ = procDestroyWindow.Call(hwnd)
		ready <- fmt.Errorf("Shell_NotifyIconW(NIM_ADD) failed")
		return
	}

	c.active.Store(true)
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

	c.active.Store(false)
}

func (c *Controller) makeNotifyIconData(flags uint32, tip string) notifyIconDataW {
	nid := notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             c.trayHwnd.Load(),
		uID:              trayIconUID,
		uFlags:           flags,
		uCallbackMessage: wmTrayCallback,
		hIcon:            c.hIcon,
	}
	if flags&nifTip != 0 {
		copyTooltip(&nid.szTip, tip)
	}
	return nid
}

func copyTooltip(dst *[128]uint16, s string) {
	if encoded, err := windows.UTF16FromString(truncateTooltip(s, 127)); err == nil {
		copy(dst[:], encoded)
	}
}

func (c *Controller) addTrayIcon() bool {
	c.mu.Lock()
	tip := c.tooltip
	c.appliedTooltip = tip
	c.mu.Unlock()

	nid := c.makeNotifyIconData(nifMessage|nifIcon|nifTip, tip)
	ret, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	return ret != 0
}

func (c *Controller) removeTrayIcon() {
	nid := c.makeNotifyIconData(0, "")
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (c *Controller) updateTrayTooltip(tip string) {
	nid := c.makeNotifyIconData(nifTip, tip)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (c *Controller) applyStateOnWorker() {
	c.mu.Lock()
	tip := c.tooltip
	tipChanged := tip != c.appliedTooltip
	if tipChanged {
		c.appliedTooltip = tip
	}
	state := c.progressState
	done := c.progressDone
	total := c.progressTotal
	c.hasPendingUpdate = false
	c.mu.Unlock()

	if tipChanged && c.active.Load() {
		c.updateTrayTooltip(tip)
	}

	if c.taskbar != nil {
		hwnd := c.resolveMainWindow()
		if hwnd != 0 {
			c.taskbar.SetProgress(hwnd, state, done, total)
		}
	}
}

func (c *Controller) showContextMenu() {
	hwnd := c.trayHwnd.Load()
	if hwnd == 0 {
		return
	}

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	openLabel, _ := windows.UTF16PtrFromString("Открыть Ducke")
	quitLabel, _ := windows.UTF16PtrFromString("Выход")

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, cmdTrayShow, uintptr(unsafe.Pointer(openLabel)))
	_, _, _ = procSetMenuDefaultItem.Call(hMenu, cmdTrayShow, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, cmdTrayQuit, uintptr(unsafe.Pointer(quitLabel)))

	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightButton|tpmBottomAlign|tpmLeftAlign|tpmReturnCmd,
		uintptr(pt.x),
		uintptr(pt.y),
		hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)

	switch cmd {
	case cmdTrayShow:
		if c.callbacks.OnShow != nil {
			go c.callbacks.OnShow()
		}
	case cmdTrayQuit:
		if c.callbacks.OnQuit != nil {
			go c.callbacks.OnQuit()
		}
	}
}

func trayWndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	raw, ok := controllersByWnd.Load(hwnd)
	if !ok {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wparam, lparam)
		return ret
	}
	c := raw.(*Controller)

	if wmTaskbarCreated != 0 && message == wmTaskbarCreated {
		if c.addTrayIcon() {
			c.active.Store(true)
			c.applyStateOnWorker()
		}
		return 0
	}

	switch message {
	case wmTrayCallback:
		event := uint32(lparam & 0xFFFF)
		switch event {
		case wmLButtonUp, wmLButtonDblClk:
			if c.callbacks.OnShow != nil {
				go c.callbacks.OnShow()
			}
		case wmRButtonUp, wmContextMenu:
			c.showContextMenu()
		}
		return 0

	case wmSyncState:
		c.applyStateOnWorker()
		return 0

	case wmShutdown:
		if c.taskbar != nil {
			if mainWnd := c.resolveMainWindow(); mainWnd != 0 {
				c.taskbar.SetProgress(mainWnd, ProgressNone, 0, 0)
			}
		}
		c.active.Store(false)
		c.removeTrayIcon()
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
	if className == wailsWindowClass {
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

	hwnd := findMainWindowHWND(c.trayHwnd.Load())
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
	hwnd := c.trayHwnd.Load()
	if hwnd != 0 && !c.closed.Load() {
		_, _, _ = procPostMessageW.Call(hwnd, wmSyncState, 0, 0)
	}
}

// IsTrayActive reports whether the system tray icon was successfully created.
func (c *Controller) IsTrayActive() bool {
	return c.active.Load() && !c.closed.Load()
}

// BindMainWindow refreshes the cached main window HWND and applies pending shell state.
func (c *Controller) BindMainWindow() {
	c.mainHwnd.Store(0)
	c.resolveMainWindow()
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

// SetTooltip updates the tray icon tooltip text.
func (c *Controller) SetTooltip(text string) {
	tip := truncateTooltip(text, 127)
	c.mu.Lock()
	if c.tooltip == tip {
		c.mu.Unlock()
		return
	}
	c.tooltip = tip
	c.hasPendingUpdate = true
	c.mu.Unlock()
	c.postSync()
}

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

// Close removes the tray icon, clears taskbar progress, and stops the worker thread.
func (c *Controller) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		if hwnd := c.trayHwnd.Load(); hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmShutdown, 0, 0)
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
			}
		}
	})
}
