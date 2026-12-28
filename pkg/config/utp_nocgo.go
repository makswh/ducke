//go:build !cgo

package config

// DefaultEnableTorrentUTP disables uTP by default in !cgo builds (Windows) where
// anacrolix/torrent falls back to the pure-Go uTP stack that suffers from throughput stalls.
func DefaultEnableTorrentUTP() bool {
	return false
}
