//go:build windows

package community

import (
	"log"
	"os"
)

// WriteMarkOfTheWeb writes the Windows Zone.Identifier alternate data stream (Internet Zone = 3)
// so Windows Defender SmartScreen and Explorer warn the user before executing downloaded files.
func WriteMarkOfTheWeb(filePath string) error {
	if filePath == "" {
		return nil
	}
	adsPath := filePath + ":Zone.Identifier"
	content := []byte("[ZoneTransfer]\r\nZoneId=3\r\n")
	if err := os.WriteFile(adsPath, content, 0600); err != nil {
		// Non-NTFS filesystems (FAT32/exFAT) do not support ADS — log and keep the downloaded file.
		log.Printf("[Community/Security] Zone.Identifier not written for %s: %v", filePath, err)
	}
	return nil
}
