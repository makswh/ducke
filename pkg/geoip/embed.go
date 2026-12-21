package geoip

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed data/geoip.bin.gz
var embeddedGeoIPData []byte

// LoadEmbeddedDatabase decodes the built-in GeoIP database compiled into the binary.
func LoadEmbeddedDatabase() (*Database, error) {
	return DecodeBinary(embeddedGeoIPData)
}

// LoadDatabase loads the freshest valid GeoIP database from either the user's
// <appDataDir>/geoip/geoip.bin.gz or the embedded database.
func LoadDatabase(appDataDir string) (db *Database, isCustom bool, err error) {
	embeddedDB, embErr := LoadEmbeddedDatabase()

	if strings.TrimSpace(appDataDir) != "" {
		diskPath := filepath.Join(appDataDir, "geoip", "geoip.bin.gz")
		if raw, readErr := os.ReadFile(diskPath); readErr == nil {
			if diskDB, decErr := DecodeBinary(raw); decErr == nil {
				if embeddedDB == nil || diskDB.builtAt >= embeddedDB.builtAt {
					return diskDB, true, nil
				}
			}
		}
	}

	if embeddedDB != nil {
		return embeddedDB, false, nil
	}
	return nil, false, fmt.Errorf("failed to load embedded geoip database: %w", embErr)
}
