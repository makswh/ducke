//go:build windows

package community

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	shell32DLL         = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW  = shell32DLL.NewProc("ShellExecuteW")
)

const swShowNormal = 1

// openURLWithOSDefault opens a pre-validated loopback stream URL using ShellExecuteW
// directly, never invoking cmd.exe or any shell interpreter.
func openURLWithOSDefault(rawURL string) error {
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	urlPtr, err := syscall.UTF16PtrFromString(rawURL)
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(urlPtr)),
		0,
		0,
		uintptr(swShowNormal),
	)
	// Per Win32 docs, ShellExecuteW returns a value > 32 on success.
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("не удалось открыть поток в системном плеере (%d): %w", ret, callErr)
		}
		return fmt.Errorf("не удалось открыть поток в системном плеере (%d)", ret)
	}
	return nil
}
