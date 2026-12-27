//go:build !windows

package downloader

func isTransientStorageWriteErr(err error) bool {
	return false
}
