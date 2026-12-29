//go:build !windows

package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ApplyUpdateAndRestart extracts and replaces the Linux/SteamOS binary or Flatpak bundle atomically, then relaunches
func (u *Updater) ApplyUpdateAndRestart() error {
	u.mu.Lock()
	downloadedFile := u.latestDownloaded
	u.mu.Unlock()

	if downloadedFile == "" {
		return fmt.Errorf("файл обновления не найден, сначала выполните скачивание")
	}
	if _, err := os.Stat(downloadedFile); err != nil {
		return fmt.Errorf("файл обновления недоступен (%s): %w", downloadedFile, err)
	}

	lowerDownload := strings.ToLower(downloadedFile)

	// 1. Flatpak environment (SteamOS / Linux Flatpak sandbox)
	if IsFlatpak() && (strings.HasSuffix(lowerDownload, ".zip") || strings.HasSuffix(lowerDownload, ".flatpak")) {
		return u.applyFlatpakUpdate(downloadedFile)
	}

	// 2. Determine target binary path (handle AppImage FUSE mount vs standard binary)
	currentExe := strings.TrimSpace(os.Getenv("APPIMAGE"))
	if currentExe == "" {
		var err error
		currentExe, err = os.Executable()
		if err != nil {
			return fmt.Errorf("не удалось определить путь к текущему исполняемому файлу: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(currentExe); err == nil {
			currentExe = resolved
		}
	}

	installDir := filepath.Dir(currentExe)
	tempExtractedBinary := filepath.Join(installDir, ".Ducke.new")

	if err := prepareLinuxBinary(downloadedFile, tempExtractedBinary); err != nil {
		// Fallback to user updates directory if installDir is root-owned (e.g. /usr/local/bin)
		fallbackDir := filepath.Join(u.AppDataDir, "updates")
		_ = os.MkdirAll(fallbackDir, 0755)
		tempExtractedBinary = filepath.Join(fallbackDir, "Ducke.new")
		if err2 := prepareLinuxBinary(downloadedFile, tempExtractedBinary); err2 != nil {
			return err2
		}
	}

	_ = os.Chmod(tempExtractedBinary, 0755)

	// Replace executable atomically
	backupPath := currentExe + ".old"
	_ = os.Remove(backupPath)
	_ = os.Rename(currentExe, backupPath)

	if err := moveOrCopyLinux(tempExtractedBinary, currentExe); err != nil {
		// Rollback if normal move/copy failed
		_ = os.Rename(backupPath, currentExe)

		// If permission denied (e.g. installed in /usr/local/bin or /opt), try pkexec
		if os.IsPermission(err) {
			if pkexecPath, pkErr := exec.LookPath("pkexec"); pkErr == nil && pkexecPath != "" {
				pkCmd := exec.Command(pkexecPath, "sh", "-c", `install -m 755 "$1" "$2.new" && mv -f "$2.new" "$2" && rm -f "$1"`, "--", tempExtractedBinary, currentExe)
				if runErr := pkCmd.Run(); runErr != nil {
					return fmt.Errorf("не удалось обновить исполняемый файл (требуются права суперпользователя): %w", err)
				}
			} else {
				return fmt.Errorf("нет прав на запись в %s: %w", installDir, err)
			}
		} else {
			return fmt.Errorf("не удалось обновить исполняемый файл: %w", err)
		}
	}

	_ = os.Chmod(currentExe, 0755)
	_ = os.Remove(backupPath)
	_ = os.Remove(downloadedFile)

	logPath := ""
	if u.AppDataDir != "" {
		logsDir := filepath.Join(u.AppDataDir, "logs")
		if err := os.MkdirAll(logsDir, 0755); err == nil {
			logPath = filepath.Join(logsDir, "relaunch.log")
		}
	}

	u.mu.Lock()
	prevStatus := u.status
	u.status = UpdateStatus{
		State:      "applying",
		UpdateInfo: u.status.UpdateInfo,
	}
	u.mu.Unlock()

	shellBin := "/bin/sh"
	if _, err := os.Stat(shellBin); err != nil {
		shellBin = "sh"
	}

	// Spawn detached relaunch helper in a new session that waits for the old PID
	// to exit cleanly (releasing Wails v3 D-Bus SingleInstance lock) before exec'ing the new binary.
	cmd := exec.Command(shellBin, "-c", buildLinuxRelaunchScript(), "--", strconv.Itoa(os.Getpid()), currentExe, logPath)
	cmd.Dir = installDir
	cmd.Env = cleanLinuxRelaunchEnv(os.Environ())
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		u.mu.Lock()
		u.status = prevStatus
		u.mu.Unlock()
		u.setError(fmt.Sprintf("не удалось запустить обновленное приложение: %v", err))
		return fmt.Errorf("не удалось запустить обновленное приложение: %w", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		if u.BeforeExit != nil {
			u.BeforeExit()
		}
		os.Exit(0)
	}()

	return nil
}

func (u *Updater) applyFlatpakUpdate(downloadedFile string) error {
	updatesDir := filepath.Join(u.AppDataDir, "updates")
	if err := os.MkdirAll(updatesDir, 0755); err != nil {
		return fmt.Errorf("не удалось создать директорию обновлений: %w", err)
	}

	flatpakBundlePath := downloadedFile
	if strings.HasSuffix(strings.ToLower(downloadedFile), ".zip") {
		flatpakBundlePath = filepath.Join(updatesDir, "Ducke.flatpak")
		extracted, err := extractFileFromZipBySuffix(downloadedFile, ".flatpak", flatpakBundlePath)
		if err != nil {
			return fmt.Errorf("ошибка распаковки Flatpak-обновления: %w", err)
		}
		if !extracted {
			return fmt.Errorf("в архиве обновления не найден пакет Ducke.flatpak")
		}
	}

	flatpakID := os.Getenv("FLATPAK_ID")
	if flatpakID == "" {
		flatpakID = "com.ducke.Ducke"
	}

	script := `i=0; while [ "$i" -lt 150 ]; do kill -0 "$4" 2>/dev/null || break; sleep 0.2; i=$((i + 1)); done; sleep 0.3; (flatpak install -y --user --reinstall "$1" || flatpak install -y --reinstall "$1") && rm -f "$1" "$2" && exec flatpak run "$3" </dev/null >/dev/null 2>&1`
	cmd := exec.Command("flatpak-spawn", "--host", "sh", "-c", script, "--", flatpakBundlePath, downloadedFile, flatpakID, strconv.Itoa(os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить обновление Flatpak через flatpak-spawn: %w", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		if u.BeforeExit != nil {
			u.BeforeExit()
		}
		os.Exit(0)
	}()

	return nil
}

func prepareLinuxBinary(downloadedFile, destPath string) error {
	lower := strings.ToLower(downloadedFile)
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		extracted, err := extractBinaryFromTarGz(downloadedFile, destPath)
		if err != nil {
			return fmt.Errorf("ошибка распаковки tar.gz обновления: %w", err)
		}
		if !extracted {
			return fmt.Errorf("в архиве обновления не найден бинарник Ducke")
		}
		return nil
	}
	if strings.HasSuffix(lower, ".zip") {
		extracted, err := extractLinuxBinaryFromZip(downloadedFile, destPath)
		if err != nil {
			return fmt.Errorf("ошибка распаковки zip обновления: %w", err)
		}
		if !extracted {
			return fmt.Errorf("в архиве обновления не найден исполняемый файл Ducke")
		}
		return nil
	}
	if err := copyFile(downloadedFile, destPath); err != nil {
		return fmt.Errorf("не удалось скопировать файл обновления: %w", err)
	}
	return nil
}

func moveOrCopyLinux(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	_ = os.Remove(src)
	return nil
}

func extractBinaryFromTarGz(tarPath, destPath string) (bool, error) {
	f, err := os.Open(tarPath)
	if err != nil {
		return false, err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return false, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false, err
		}

		if header.Typeflag == tar.TypeReg {
			base := filepath.Base(header.Name)
			if strings.EqualFold(base, "ducke") || strings.EqualFold(base, "ducke.bin") || strings.HasSuffix(strings.ToLower(base), ".appimage") {
				out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
				if err != nil {
					return false, err
				}

				if _, err := io.Copy(out, tr); err != nil {
					_ = out.Close()
					_ = os.Remove(destPath)
					return false, err
				}
				_ = out.Sync()
				if err := out.Close(); err != nil {
					_ = os.Remove(destPath)
					return false, err
				}
				return true, nil
			}
		}
	}

	return false, nil
}

func extractFileFromZipBySuffix(zipPath, suffix, destPath string) (bool, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return false, err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(f.Name), strings.ToLower(suffix)) {
			rc, err := f.Open()
			if err != nil {
				return false, err
			}
			defer rc.Close()

			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				return false, err
			}
			if _, err := io.Copy(out, rc); err != nil {
				_ = out.Close()
				_ = os.Remove(destPath)
				return false, err
			}
			_ = out.Sync()
			if err := out.Close(); err != nil {
				_ = os.Remove(destPath)
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func extractLinuxBinaryFromZip(zipPath, destPath string) (bool, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return false, err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if strings.EqualFold(base, "ducke") || strings.EqualFold(base, "ducke.bin") || strings.HasSuffix(strings.ToLower(base), ".appimage") {
			rc, err := f.Open()
			if err != nil {
				return false, err
			}
			defer rc.Close()

			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				return false, err
			}
			if _, err := io.Copy(out, rc); err != nil {
				_ = out.Close()
				_ = os.Remove(destPath)
				return false, err
			}
			_ = out.Sync()
			if err := out.Close(); err != nil {
				_ = os.Remove(destPath)
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	_ = out.Sync()
	return out.Close()
}
