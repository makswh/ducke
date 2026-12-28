//go:build cgo

package config

// DefaultEnableTorrentUTP enables uTP by default when CGO is available (native libutp).
func DefaultEnableTorrentUTP() bool {
	return true
}
