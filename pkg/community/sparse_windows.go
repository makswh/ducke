//go:build windows

package community

import (
	"os"
	"syscall"
)

const fsctlSetSparse = 0x000900C4

// markFileSparse marks a newly created or existing file as sparse on NTFS/ReFS.
// Returns true on success; returns false on filesystems that do not support sparse files (e.g. exFAT, FAT32).
func markFileSparse(f *os.File) bool {
	if f == nil {
		return false
	}
	var bytesReturned uint32
	err := syscall.DeviceIoControl(
		syscall.Handle(f.Fd()),
		fsctlSetSparse,
		nil,
		0,
		nil,
		0,
		&bytesReturned,
		nil,
	)
	return err == nil
}
