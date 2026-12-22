//go:build windows

package winshell

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	clsctxInprocServer    = 0x1
	coinitApartmentThread = 0x2

	tbpfNoProgress    = 0x0
	tbpfIndeterminate = 0x1
	tbpfNormal        = 0x2
	tbpfError         = 0x4
	tbpfPaused        = 0x8
)

var (
	ole32DLL             = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance = ole32DLL.NewProc("CoCreateInstance")

	// {56FDF344-FD6D-11D0-958A-006097C9A090}
	clsidTaskbarList = windows.GUID{
		Data1: 0x56fdf344,
		Data2: 0xfd6d,
		Data3: 0x11d0,
		Data4: [8]byte{0x95, 0x8a, 0x00, 0x60, 0x97, 0xc9, 0xa0, 0x90},
	}

	// {EA1AFB91-9E28-4B86-90E9-9E9F8A5EEFAF}
	iidITaskbarList3 = windows.GUID{
		Data1: 0xea1afb91,
		Data2: 0x9e28,
		Data3: 0x4b86,
		Data4: [8]byte{0x90, 0xe9, 0x9e, 0x9f, 0x8a, 0x5e, 0xef, 0xaf},
	}
)

type iTaskbarList3Vtbl struct {
	QueryInterface       uintptr
	AddRef               uintptr
	Release              uintptr
	HrInit               uintptr
	AddTab               uintptr
	DeleteTab            uintptr
	ActivateTab          uintptr
	SetActiveAlt         uintptr
	MarkFullscreenWindow uintptr
	SetProgressValue     uintptr
	SetProgressState     uintptr
}

type iTaskbarList3COM struct {
	vtbl *iTaskbarList3Vtbl
}

type taskbarList3 struct {
	com *iTaskbarList3COM
}

func newTaskbarList3() (*taskbarList3, error) {
	var ptr *iTaskbarList3COM
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidTaskbarList)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidITaskbarList3)),
		uintptr(unsafe.Pointer(&ptr)),
	)
	if int32(hr) < 0 || ptr == nil || ptr.vtbl == nil {
		return nil, fmt.Errorf("CoCreateInstance(ITaskbarList3) failed: HRESULT 0x%08x", uint32(hr))
	}

	tl := &taskbarList3{com: ptr}
	hrInit, _, _ := syscall.SyscallN(tl.com.vtbl.HrInit, uintptr(unsafe.Pointer(tl.com)))
	if int32(hrInit) < 0 {
		tl.Release()
		return nil, fmt.Errorf("ITaskbarList3.HrInit failed: HRESULT 0x%08x", uint32(hrInit))
	}
	return tl, nil
}

func (tl *taskbarList3) SetProgress(hwnd uintptr, state ProgressState, completed, total uint64) {
	if tl == nil || tl.com == nil || tl.com.vtbl == nil || hwnd == 0 {
		return
	}

	var flag uintptr
	switch state {
	case ProgressNone:
		flag = tbpfNoProgress
	case ProgressIndeterminate:
		flag = tbpfIndeterminate
	case ProgressNormal:
		flag = tbpfNormal
	case ProgressError:
		flag = tbpfError
	case ProgressPaused:
		flag = tbpfPaused
	default:
		flag = tbpfNoProgress
	}

	_, _, _ = syscall.SyscallN(
		tl.com.vtbl.SetProgressState,
		uintptr(unsafe.Pointer(tl.com)),
		hwnd,
		flag,
	)

	if state == ProgressNormal || state == ProgressPaused || state == ProgressError {
		if total == 0 {
			total = 100
		}
		if completed > total {
			completed = total
		}
		if unsafe.Sizeof(uintptr(0)) == 4 {
			_, _, _ = syscall.SyscallN(
				tl.com.vtbl.SetProgressValue,
				uintptr(unsafe.Pointer(tl.com)),
				hwnd,
				uintptr(uint32(completed)),
				uintptr(uint32(completed>>32)),
				uintptr(uint32(total)),
				uintptr(uint32(total>>32)),
			)
		} else {
			_, _, _ = syscall.SyscallN(
				tl.com.vtbl.SetProgressValue,
				uintptr(unsafe.Pointer(tl.com)),
				hwnd,
				uintptr(completed),
				uintptr(total),
			)
		}
	}
}

func (tl *taskbarList3) Release() {
	if tl == nil || tl.com == nil || tl.com.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(tl.com.vtbl.Release, uintptr(unsafe.Pointer(tl.com)))
	tl.com = nil
}
