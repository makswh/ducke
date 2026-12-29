//go:build !windows

package community

import "os"

// markFileSparse reports true on POSIX filesystems, which create sparse holes natively on WriteAt.
func markFileSparse(f *os.File) bool {
	return f != nil
}
