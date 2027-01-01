//go:build windows

package updater

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ApplyUpdateAndRestart extracts the downloaded executable and restarts the application safely on Windows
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

	currentExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("не удалось определить путь к текущему исполняемому файлу: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(currentExe); err == nil {
		currentExe = resolved
	}

	installDir := filepath.Dir(currentExe)
	tempExtractedExe := filepath.Join(installDir, "Ducke.exe.new")

	// Extract or copy new binary to tempExtractedExe (fallback to TempDir if installDir is restricted)
	extractErr := prepareWindowsBinary(downloadedFile, tempExtractedExe)
	if extractErr != nil {
		fallbackDir := filepath.Join(u.AppDataDir, "updates")
		_ = os.MkdirAll(fallbackDir, 0755)
		tempExtractedExe = filepath.Join(fallbackDir, "Ducke.exe.new")
		if err := prepareWindowsBinary(downloadedFile, tempExtractedExe); err != nil {
			return err
		}
	}

	// Attempt in-place atomic swap on Windows NTFS (Windows allows renaming a running .exe to .old)
	oldExe := currentExe + ".old"
	_ = os.Remove(oldExe)
	if err := os.Rename(currentExe, oldExe); err == nil {
		if err := moveOrCopyFile(tempExtractedExe, currentExe); err != nil {
			// Rollback if moving new binary into place failed
			_ = os.Rename(oldExe, currentExe)
		} else {
			_ = os.Remove(tempExtractedExe)
		}
	}

	// Create a detached batch script that waits for PID to exit, ensures binary swap if needed,
	// cleans up .old/.new artifacts, and relaunches Ducke.exe.
	// Note: Uses `ping 127.0.0.1 -n 2 >nul` instead of `timeout.exe` because `timeout.exe`
	// fails immediately when stdin is redirected in a headless process (CREATE_NO_WINDOW).
	scriptDir := filepath.Join(u.AppDataDir, "updates")
	if err := os.MkdirAll(scriptDir, 0755); err != nil {
		scriptDir = os.TempDir()
	}
	batchPath := filepath.Join(scriptDir, "ducke_updater.bat")
	pid := os.Getpid()

	for _, p := range []struct {
		name string
		val  string
	}{
		{"tempExtractedExe", tempExtractedExe},
		{"currentExe", currentExe},
		{"oldExe", oldExe},
		{"downloadedFile", downloadedFile},
		{"installDir", installDir},
		{"batchPath", batchPath},
	} {
		if err := validateWindowsBatchPath(p.val); err != nil {
			return fmt.Errorf("недопустимый путь %s для скрипта обновления: %w", p.name, err)
		}
	}

	batchContent := buildWindowsUpdaterBatch(pid, tempExtractedExe, currentExe, oldExe, downloadedFile, installDir)

	if err := os.WriteFile(batchPath, []byte(batchContent), 0755); err != nil {
		return fmt.Errorf("не удалось создать скрипт обновления: %w", err)
	}

	u.mu.Lock()
	prevStatus := u.status
	u.status = UpdateStatus{
		State:      "applying",
		UpdateInfo: u.status.UpdateInfo,
	}
	u.mu.Unlock()

	cmd := exec.Command("cmd.exe")
	cmd.Dir = installDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CmdLine:       fmt.Sprintf(`cmd.exe /D /C ""%s""`, batchPath),
		CreationFlags: 0x08000000 | 0x00000200, // CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP
	}

	if err := cmd.Start(); err != nil {
		u.mu.Lock()
		u.status = prevStatus
		u.mu.Unlock()
		u.setError(fmt.Sprintf("не удалось запустить процесс обновления: %v", err))
		return fmt.Errorf("не удалось запустить процесс обновления: %w", err)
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

func validateWindowsBatchPath(p string) error {
	if p == "" {
		return fmt.Errorf("пустой путь")
	}
	if strings.ContainsAny(p, "\r\n\x00\"") {
		return fmt.Errorf("путь содержит недопустимые символы")
	}
	return nil
}

// escapeBatchQuoted escapes a path intended to be placed inside double quotes
// in a Windows cmd.exe batch script with `enabledelayedexpansion` active.
func escapeBatchQuoted(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "", "\x00", "", `"`, "").Replace(s)
	s = strings.ReplaceAll(s, "%", "%%")
	s = strings.ReplaceAll(s, "!", "^!")
	return s
}

func buildWindowsUpdaterBatch(pid int, tempExtractedExe, currentExe, oldExe, downloadedFile, installDir string) string {
	tempEsc := escapeBatchQuoted(tempExtractedExe)
	curEsc := escapeBatchQuoted(currentExe)
	oldEsc := escapeBatchQuoted(oldExe)
	dlEsc := escapeBatchQuoted(downloadedFile)
	dirEsc := escapeBatchQuoted(installDir)
	return fmt.Sprintf(`@echo off
setlocal enabledelayedexpansion
chcp 65001 >nul
set /a TRIES=0
:WAIT_PID
tasklist /FI "PID eq %d" 2>NUL | findstr /R /C:"\<%d\>" >NUL
if not errorlevel 1 (
    set /a TRIES+=1
    if !TRIES! lss 30 (
        ping 127.0.0.1 -n 2 >nul
        goto WAIT_PID
    )
)

ping 127.0.0.1 -n 2 >nul

if not exist "%s" goto AFTER_MOVE
set /a MOVETRIES=0
:RETRY_MOVE
move /Y "%s" "%s" >nul 2>&1
if errorlevel 1 (
    copy /Y /B "%s" "%s" >nul 2>&1
    if not errorlevel 1 del /F /Q "%s" >nul 2>&1
)
if exist "%s" (
    set /a MOVETRIES+=1
    if !MOVETRIES! lss 10 (
        ping 127.0.0.1 -n 2 >nul
        goto RETRY_MOVE
    )
)
:AFTER_MOVE

if exist "%s" del /F /Q "%s" >nul 2>&1
if exist "%s" del /F /Q "%s" >nul 2>&1

start "" /D "%s" "%s"
(goto) 2>nul & del /F /Q "%%~f0"
`,
		pid, pid,
		tempEsc,
		tempEsc, curEsc,
		tempEsc, curEsc, tempEsc,
		tempEsc,
		oldEsc, oldEsc,
		dlEsc, dlEsc,
		dirEsc, curEsc,
	)
}

func prepareWindowsBinary(downloadedFile, destExePath string) error {
	if strings.HasSuffix(strings.ToLower(downloadedFile), ".zip") {
		extracted, err := extractExeFromZip(downloadedFile, destExePath)
		if err != nil {
			return fmt.Errorf("ошибка распаковки zip обновления: %w", err)
		}
		if !extracted {
			return fmt.Errorf("в архиве обновления не найден файл .exe")
		}
		return nil
	}
	if err := copyFile(downloadedFile, destExePath); err != nil {
		return fmt.Errorf("не удалось подготовить новый исполняемый файл: %w", err)
	}
	return nil
}

func moveOrCopyFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	_ = os.Remove(src)
	return nil
}

func extractExeFromZip(zipPath, destExePath string) (bool, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return false, err
	}
	defer r.Close()

	var targetFile *zip.File
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		lower := strings.ToLower(filepath.Base(f.Name))
		if strings.HasSuffix(lower, ".exe") {
			targetFile = f
			if strings.Contains(lower, "ducke") {
				break
			}
		}
	}

	if targetFile == nil {
		return false, nil
	}

	rc, err := targetFile.Open()
	if err != nil {
		return false, err
	}
	defer rc.Close()

	out, err := os.OpenFile(destExePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return false, err
	}

	if _, err := io.Copy(out, rc); err != nil {
		_ = out.Close()
		_ = os.Remove(destExePath)
		return false, err
	}
	_ = out.Sync()
	if err := out.Close(); err != nil {
		_ = os.Remove(destExePath)
		return false, err
	}
	return true, nil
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
