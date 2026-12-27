//go:build windows

package classicfileio

import "os"

func init() {
	// anacrolix/torrent/storage selects mmapFileIo in its package init() unless
	// TORRENT_STORAGE_DEFAULT_FILE_IO is already set. On Windows, mmapFileIo calls
	// CreateFileMapping on every torrent file (failing with ERROR_FILE_INVALID under
	// AV/external volume activity and leaking mappings until exit). Force classicFileIo.
	if _, ok := os.LookupEnv("TORRENT_STORAGE_DEFAULT_FILE_IO"); !ok {
		_ = os.Setenv("TORRENT_STORAGE_DEFAULT_FILE_IO", "classic")
	}
}
