//go:build !windows

package community

import (
	"os/exec"
	"runtime"
)

func openURLWithOSDefault(rawURL string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", rawURL).Start()
	}
	return exec.Command("xdg-open", rawURL).Start()
}
