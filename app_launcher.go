package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"gamevault/pkg/launcher"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) OpenGameFolder(gameID int64) error {
	details, err := a.GetGamePageDetails(gameID)
	if err != nil {
		return err
	}
	if details.LocalPath != "" {
		if fi, err := os.Stat(details.LocalPath); err == nil {
			if fi.IsDir() {
				return a.OpenLocalFolder(details.LocalPath)
			}
			return a.OpenLocalFolder(filepath.Dir(details.LocalPath))
		}
	}
	settings := a.cfgManager.GetSettings()
	return a.OpenLocalFolder(settings.DownloadPath)
}

// LaunchGameByGameID finds the downloaded game and launches its executable
func (a *App) LaunchGameByGameID(gameID int64) error {
	details, err := a.GetGamePageDetails(gameID)
	if err != nil {
		return err
	}
	if details.LocalPath != "" {
		return a.LaunchGame(details.LocalPath)
	}
	return fmt.Errorf("игра еще не установлена")
}

// SetFavoriteLaunchConfig saves a custom executable path and launch arguments for a favorite game
func (a *App) SetFavoriteLaunchConfig(gameID int64, exePath, launchArgs string) error {
	if err := a.db.SetFavoriteLaunchConfig(gameID, exePath, launchArgs); err != nil {
		return err
	}
	a.emitEvent("favorites:updated", nil)
	return nil
}

type FavoriteLaunchConfig struct {
	ExePath    string `json:"exePath"`
	LaunchArgs string `json:"launchArgs"`
}

// GetFavoriteLaunchConfig returns saved custom exe path and launch arguments for a game
func (a *App) GetFavoriteLaunchConfig(gameID int64) (FavoriteLaunchConfig, error) {
	if a.db == nil {
		return FavoriteLaunchConfig{}, fmt.Errorf("database not initialized")
	}
	exePath, launchArgs, err := a.db.GetFavoriteLaunchConfig(gameID)
	if err != nil {
		return FavoriteLaunchConfig{}, err
	}
	return FavoriteLaunchConfig{
		ExePath:    exePath,
		LaunchArgs: launchArgs,
	}, nil
}

// FindGameExecutables scans the game's downloaded directory for possible game executables
func (a *App) FindGameExecutables(gameID int64) ([]string, error) {
	details, err := a.GetGamePageDetails(gameID)
	if err != nil {
		return nil, err
	}
	folderPath := details.LocalPath
	if folderPath == "" {
		return nil, fmt.Errorf("локальная папка игры не найдена")
	}
	return scanFolderExecutables(folderPath)
}

func scanFolderExecutables(folderPath string) ([]string, error) {
	fi, err := os.Stat(folderPath)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		ext := strings.ToLower(filepath.Ext(folderPath))
		if ext == ".exe" || ext == ".bat" || ext == ".cmd" {
			return []string{folderPath}, nil
		}
		return nil, nil
	}

	isExcludedExe := func(name string) bool {
		lower := strings.ToLower(name)
		excludedSubstrings := []string{
			"unins", "setup", "crash", "reporter", "update", "vcredist",
			"dxwebsetup", "directx", "dotnet", "redist", "eula",
			"install", "config", "benchmark", "loader", "patcher",
		}
		for _, s := range excludedSubstrings {
			if strings.Contains(lower, s) {
				return true
			}
		}
		return false
	}

	var candidates []string
	var secondaryCandidates []string

	baseDepth := strings.Count(filepath.Clean(folderPath), string(os.PathSeparator))
	_ = filepath.WalkDir(folderPath, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		currentDepth := strings.Count(filepath.Clean(path), string(os.PathSeparator))
		if d.IsDir() {
			if currentDepth-baseDepth > 3 {
				return filepath.SkipDir
			}
			lowerDir := strings.ToLower(d.Name())
			if lowerDir == "$recycle.bin" || lowerDir == ".git" || lowerDir == "_redist" || lowerDir == "redist" {
				return filepath.SkipDir
			}
			return nil
		}

		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".exe" || ext == ".bat" || ext == ".cmd" {
			if isExcludedExe(d.Name()) {
				secondaryCandidates = append(secondaryCandidates, path)
			} else {
				candidates = append(candidates, path)
			}
		}
		return nil
	})

	if len(candidates) > 0 {
		return candidates, nil
	}
	return secondaryCandidates, nil
}

// SelectGameExeFile opens a file dialog filtered to executable files and returns the chosen path
func (a *App) SelectGameExeFile(defaultDir string) string {
	opts := wailsRuntime.OpenDialogOptions{
		Title: "Выберите исполняемый файл игры",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Исполняемые файлы (*.exe, *.bat, *.cmd)", Pattern: "*.exe;*.bat;*.cmd"},
			{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
		},
	}
	defaultDir = strings.TrimSpace(defaultDir)
	if defaultDir != "" {
		if fi, err := os.Stat(defaultDir); err == nil {
			if fi.IsDir() {
				opts.DefaultDirectory = defaultDir
			} else {
				opts.DefaultDirectory = filepath.Dir(defaultDir)
			}
		}
	}
	path, err := wailsRuntime.OpenFileDialog(a.ctx, opts)
	if err != nil {
		return ""
	}
	return path
}

// LaunchGameWithCustomConfig launches a game using a custom exe path from favorites,
// falling back to the standard install-path detection if none is set.
func (a *App) LaunchGameWithCustomConfig(gameID int64) error {
	exePath, launchArgs, err := a.db.GetFavoriteLaunchConfig(gameID)
	if err == nil && exePath != "" {
		return launcher.LaunchExecutable(exePath, launchArgs)
	}
	return a.LaunchGameByGameID(gameID)
}

func (a *App) OpenLocalFolder(folderPath string) error {
	folderPath = strings.TrimSpace(folderPath)
	if folderPath == "" {
		return fmt.Errorf("path is empty")
	}

	cleanPath := filepath.Clean(filepath.FromSlash(folderPath))

	// Resolve the most accurate existing path on disk
	resolvedPath := cleanPath
	isFile := false

	fi, err := os.Stat(cleanPath)
	if err == nil {
		if !fi.IsDir() {
			isFile = true
		}
	} else {
		// Path does not exist directly. Look in parent directory for matching folder
		parentDir := filepath.Dir(cleanPath)
		found := false
		if entries, rErr := os.ReadDir(parentDir); rErr == nil {
			baseName := strings.ToLower(filepath.Base(cleanPath))
			for _, entry := range entries {
				entryLower := strings.ToLower(entry.Name())
				if strings.Contains(entryLower, baseName) || strings.Contains(baseName, entryLower) {
					candidate := filepath.Join(parentDir, entry.Name())
					if cFi, cErr := os.Stat(candidate); cErr == nil {
						resolvedPath = candidate
						if !cFi.IsDir() {
							isFile = true
						}
						found = true
						break
					}
				}
			}
		}

		if !found {
			// Fallback: If parent directory exists, open parent directory (e.g. user's downloads folder)
			if pFi, pErr := os.Stat(parentDir); pErr == nil && pFi.IsDir() {
				resolvedPath = parentDir
			} else if a.cfgManager != nil {
				// Fallback to configured download path
				cfgPath := a.cfgManager.GetSettings().DownloadPath
				if cFi, cErr := os.Stat(cfgPath); cErr == nil && cFi.IsDir() {
					resolvedPath = cfgPath
				} else {
					return fmt.Errorf("папка не найдена: %s", cleanPath)
				}
			} else {
				return fmt.Errorf("папка не найдена: %s", cleanPath)
			}
		}
	}

	switch runtime.GOOS {
	case "windows":
		if isFile {
			return exec.Command("explorer", "/select,", resolvedPath).Start()
		}
		return exec.Command("explorer", resolvedPath).Start()
	case "darwin":
		if isFile {
			return exec.Command("open", "-R", resolvedPath).Start()
		}
		return exec.Command("open", resolvedPath).Start()
	default: // linux, steamOS
		target := resolvedPath
		if isFile {
			target = filepath.Dir(resolvedPath)
		}
		return exec.Command("xdg-open", target).Start()
	}
}

// LaunchGame attempts to launch the downloaded game executable or opens its folder
func (a *App) LaunchGame(folderOrFilePath string) error {
	if folderOrFilePath == "" {
		return fmt.Errorf("path is empty")
	}

	fi, err := os.Stat(folderOrFilePath)
	if err != nil {
		return err
	}

	// If it's directly an executable or script
	if !fi.IsDir() {
		ext := strings.ToLower(filepath.Ext(folderOrFilePath))
		if ext == ".exe" || ext == ".bat" || ext == ".cmd" {
			return launcher.LaunchExecutable(folderOrFilePath, "")
		}
		return a.OpenLocalFolder(filepath.Dir(folderOrFilePath))
	}

	// If it's a directory, search for executables using shared recursive scanner
	candidates, err := scanFolderExecutables(folderOrFilePath)
	if err == nil && len(candidates) == 1 {
		return launcher.LaunchExecutable(candidates[0], "")
	}

	// Fallback to opening folder in explorer
	return a.OpenLocalFolder(folderOrFilePath)
}

// TriggerSteamOSKeyboard calls steam://open/keyboard on SteamOS
func (a *App) TriggerSteamOSKeyboard() {
	if runtime.GOOS == "linux" {
		_ = exec.Command("xdg-open", "steam://open/keyboard").Start()
	}
}

// IsLinuxSystem returns true if running on Linux or SteamOS
func (a *App) IsLinuxSystem() bool {
	return runtime.GOOS == "linux"
}

// FindLinuxInstaller searches for a .run file in the downloaded game directory or file
func (a *App) FindLinuxInstaller(folderOrFilePath string) string {
	if runtime.GOOS != "linux" || folderOrFilePath == "" {
		return ""
	}

	fi, err := os.Stat(folderOrFilePath)
	if err != nil {
		return ""
	}

	// 1. Directly a .run file
	if !fi.IsDir() {
		if strings.EqualFold(filepath.Ext(folderOrFilePath), ".run") {
			return folderOrFilePath
		}
		return ""
	}

	// 2. Directory: search root entries first
	entries, err := os.ReadDir(folderOrFilePath)
	if err != nil {
		return ""
	}

	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".run") {
			return filepath.Join(folderOrFilePath, e.Name())
		}
	}

	// 3. Search 1 subdirectory level deep (common when games are inside a subfolder)
	for _, e := range entries {
		if e.IsDir() {
			subPath := filepath.Join(folderOrFilePath, e.Name())
			if subEntries, sErr := os.ReadDir(subPath); sErr == nil {
				for _, subE := range subEntries {
					if !subE.IsDir() && strings.EqualFold(filepath.Ext(subE.Name()), ".run") {
						return filepath.Join(subPath, subE.Name())
					}
				}
			}
		}
	}

	return ""
}

// LaunchLinuxInstaller makes the .run file executable and launches it inside Konsole/terminal or directly
func (a *App) LaunchLinuxInstaller(installerPath string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("linux installer execution is only supported on Linux/SteamOS")
	}

	if installerPath == "" {
		return fmt.Errorf("installer path is empty")
	}

	fi, err := os.Stat(installerPath)
	if err != nil {
		return fmt.Errorf("installer file not found: %w", err)
	}
	if fi.IsDir() {
		return fmt.Errorf("installer path is a directory, not a file")
	}

	// Ensure executable permissions (chmod +x)
	_ = os.Chmod(installerPath, 0755)

	installerDir := filepath.Dir(installerPath)
	log.Printf("[Installer] Launching Linux installer: %s (dir: %s)", installerPath, installerDir)

	// Check if running inside Flatpak sandbox
	isFlatpak := os.Getenv("FLATPAK_ID") != ""
	if !isFlatpak {
		if _, err := os.Stat("/.flatpak-info"); err == nil {
			isFlatpak = true
		}
	}

	// Bash script: ensures executable, checks for available terminal on SteamOS/Linux (Konsole, xterm, gnome-terminal)
	script := `chmod +x "$0" && if command -v konsole >/dev/null 2>&1; then konsole --workdir "$(dirname "$0")" -e "$0"; elif command -v gnome-terminal >/dev/null 2>&1; then gnome-terminal --working-directory="$(dirname "$0")" -- "$0"; elif command -v xterm >/dev/null 2>&1; then xterm -hold -e "$0"; else "$0"; fi`

	var cmd *exec.Cmd
	if isFlatpak {
		// Inside Flatpak: spawn process on the host OS
		cmd = exec.Command("flatpak-spawn", "--host", "bash", "-c", script, installerPath)
	} else {
		// Running natively on Linux
		cmd = exec.Command("bash", "-c", script, installerPath)
		cmd.Dir = installerDir
	}

	if err := cmd.Start(); err != nil {
		log.Printf("[Installer] Failed to spawn terminal: %v, falling back to direct execution", err)
		fallbackCmd := exec.Command(installerPath)
		fallbackCmd.Dir = installerDir
		return fallbackCmd.Start()
	}

	log.Printf("[Installer] Installer successfully launched for %s", filepath.Base(installerPath))
	return nil
}
