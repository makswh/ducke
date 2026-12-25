//go:build !windows

package community

import "os"

// WriteMarkOfTheWeb ensures downloaded files do not carry executable permission bits on POSIX systems.
func WriteMarkOfTheWeb(filePath string) error {
	if filePath == "" {
		return nil
	}
	_ = os.Chmod(filePath, 0644)
	return nil
}
