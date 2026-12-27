package downloader

import (
	"fmt"
	"os"
	"path/filepath"
)

type StorageDriveInfo struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Path       string `json:"path"`
	Type       string `json:"type"` // "internal", "sdcard", "removable", "network"
	FreeBytes  int64  `json:"freeBytes"`
	TotalBytes int64  `json:"totalBytes"`
	UsedBytes  int64  `json:"usedBytes"`
	DuckeBytes int64  `json:"duckeBytes"`
	FreeGB     string `json:"freeGB"`
	TotalGB    string `json:"totalGB"`
	UsedGB     string `json:"usedGB"`
	DuckeGB    string `json:"duckeGB"`
	IsDefault  bool   `json:"isDefault"`
}

func formatSizeGB(bytes int64) string {
	if bytes <= 0 {
		return "0 ГБ"
	}
	gb := float64(bytes) / (1024 * 1024 * 1024)
	if gb >= 10 {
		return fmt.Sprintf("%.0f ГБ", gb)
	}
	if gb >= 1 {
		return fmt.Sprintf("%.1f ГБ", gb)
	}
	mb := float64(bytes) / (1024 * 1024)
	return fmt.Sprintf("%.0f МБ", mb)
}

func computeFolderSize(clean string) int64 {
	var size int64
	var count int
	_ = filepath.Walk(clean, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info != nil && !info.IsDir() {
			size += info.Size()
			count++
			if count > 30000 {
				return filepath.SkipDir
			}
		}
		return nil
	})
	return size
}
