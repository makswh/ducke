package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"gamevault/pkg/logger"
	"gamevault/pkg/updater"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// GetAppInfo returns application name and version from project configuration
func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Name:    "Ducke",
		Version: AppVersion,
	}
}

// ==========================================
// Auto-Updater Methods
// ==========================================

// CheckForUpdates initiates manual check for updates from GitHub releases
func (a *App) CheckForUpdates() (*updater.UpdateInfo, error) {
	if a.updater == nil {
		return nil, fmt.Errorf("updater service not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return a.updater.CheckForUpdates(ctx)
}

// StartUpdateDownload begins downloading the new release asset
func (a *App) StartUpdateDownload() error {
	if a.updater == nil {
		return fmt.Errorf("updater service not initialized")
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Updater] Recovered from panic in download goroutine: %v", r)
			}
		}()
		ctx := context.Background()
		_, err := a.updater.DownloadUpdate(ctx, func(p updater.UpdateProgress) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "update:progress", p)
			}
		})
		if err != nil && a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "update:error", err.Error())
		}
	}()
	return nil
}

// ApplyUpdateAndRestart extracts the downloaded update and relaunches the application
func (a *App) ApplyUpdateAndRestart() error {
	if a.updater == nil {
		return fmt.Errorf("updater service not initialized")
	}
	return a.updater.ApplyUpdateAndRestart()
}

// StartAutoUpdate downloads the latest installable update, applies it, and restarts the application.
func (a *App) StartAutoUpdate() error {
	if a.updater == nil {
		return fmt.Errorf("updater service not initialized")
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Updater] Recovered from panic in auto-update goroutine: %v", r)
				if a.ctx != nil {
					wailsRuntime.EventsEmit(a.ctx, "update:error", fmt.Sprintf("Внутренняя ошибка обновления: %v", r))
				}
			}
		}()

		st := a.updater.GetStatus()
		if st.UpdateInfo == nil || !st.UpdateInfo.HasUpdate || st.UpdateInfo.DownloadURL == "" {
			checkCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			info, err := a.updater.CheckForUpdates(checkCtx)
			cancel()
			if err != nil {
				if a.ctx != nil {
					wailsRuntime.EventsEmit(a.ctx, "update:error", err.Error())
				}
				return
			}
			if info == nil || !info.HasUpdate || info.DownloadURL == "" {
				if a.ctx != nil {
					wailsRuntime.EventsEmit(a.ctx, "update:error", "Обновление для этой ОС недоступно для скачивания")
				}
				return
			}
		}

		_, err := a.updater.DownloadUpdate(context.Background(), func(p updater.UpdateProgress) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "update:progress", p)
			}
		})
		if err != nil {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "update:error", err.Error())
			}
			return
		}

		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "update:applying", true)
		}
		if err := a.updater.ApplyUpdateAndRestart(); err != nil {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "update:error", err.Error())
			}
		}
	}()
	return nil
}

// GetUpdateStatus returns current updater status
func (a *App) GetUpdateStatus() updater.UpdateStatus {
	if a.updater == nil {
		return updater.UpdateStatus{State: "idle"}
	}
	return a.updater.GetStatus()
}

// ==========================================
// Diagnostics & Logging Methods
// ==========================================

// GetLogs returns all captured in-memory log entries
func (a *App) GetLogs() []logger.LogEntry {
	return logger.GetLogger().GetEntries()
}

// ClearLogs clears the current in-memory log buffer
func (a *App) ClearLogs() {
	logger.GetLogger().Clear()
	log.Println("[System] Log buffer cleared by user")
}

// LogMessage allows frontend to record logs
func (a *App) LogMessage(level, source, message string) {
	logger.GetLogger().AddEntry(level, source, message)
}

// GetLogsText returns formatted plain text of all logs
func (a *App) GetLogsText() string {
	return logger.GetLogger().GetFormattedText()
}

// ExportLogs saves the logs to a file via save dialog or specified path
func (a *App) ExportLogs(targetPath string) (string, error) {
	if targetPath == "" {
		defaultFilename := fmt.Sprintf("ducke_logs_%s.txt", time.Now().Format("20060102_150405"))
		chosenPath, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
			DefaultFilename: defaultFilename,
			Title:           "Экспорт журнала логов",
			Filters: []wailsRuntime.FileFilter{
				{DisplayName: "Текстовые файлы (*.txt)", Pattern: "*.txt"},
				{DisplayName: "Логи (*.log)", Pattern: "*.log"},
				{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
			},
		})
		if err != nil || chosenPath == "" {
			return "", err
		}
		targetPath = chosenPath
	}

	err := logger.GetLogger().ExportToFile(targetPath)
	if err != nil {
		return "", err
	}
	log.Printf("[System] Successfully exported logs to %s", targetPath)
	return targetPath, nil
}
