package scrapers

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gamevault/pkg/geoip"
)

// InstallFromZip extracts, validates, and installs a scraper addon archive into `<appDataDir>/scrapers/<id>/`.
func (m *Manager) InstallFromZip(zipPath string) (*AddonView, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть zip-архив: %w", err)
	}
	defer zr.Close()

	if len(zr.File) == 0 {
		return nil, fmt.Errorf("архив пуст")
	}
	if len(zr.File) > MaxZipFiles {
		return nil, fmt.Errorf("в архиве слишком много файлов (%d > %d)", len(zr.File), MaxZipFiles)
	}

	if err := os.MkdirAll(m.scrapersDir, 0755); err != nil {
		return nil, fmt.Errorf("не удалось создать каталог модулей: %w", err)
	}

	stagingDir := filepath.Join(m.scrapersDir, fmt.Sprintf(".staging_%d", time.Now().UnixNano()))
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return nil, fmt.Errorf("не удалось создать временный каталог: %w", err)
	}
	defer func() { _ = os.RemoveAll(stagingDir) }()

	var totalWritten int64
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if name == "" || name == "." || name == "./" {
			continue
		}
		targetPath, err := SafeJoinInside(stagingDir, name)
		if err != nil {
			return nil, fmt.Errorf("небезопасный путь в архиве (%s): %w", f.Name, err)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return nil, fmt.Errorf("ошибка создания каталога %s: %w", f.Name, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return nil, fmt.Errorf("ошибка создания родительского каталога для %s: %w", f.Name, err)
		}

		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("ошибка чтения файла %s из архива: %w", f.Name, err)
		}

		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode().Perm()|0644)
		if err != nil {
			_ = rc.Close()
			return nil, fmt.Errorf("ошибка записи файла %s: %w", f.Name, err)
		}

		remain := MaxZipExtractBytes - totalWritten
		if remain < 0 {
			_ = out.Close()
			_ = rc.Close()
			return nil, fmt.Errorf("превышен лимит распаковки архива (%d МБ)", MaxZipExtractBytes>>20)
		}

		written, copyErr := io.Copy(out, io.LimitReader(rc, remain+1))
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("ошибка распаковки %s: %w", f.Name, copyErr)
		}
		if closeOutErr != nil {
			return nil, fmt.Errorf("ошибка закрытия %s: %w", f.Name, closeOutErr)
		}
		totalWritten += written
		if totalWritten > MaxZipExtractBytes {
			return nil, fmt.Errorf("превышен лимит распаковки архива (%d МБ)", MaxZipExtractBytes>>20)
		}
	}

	addonRoot, err := findExtractedAddonRoot(stagingDir)
	if err != nil {
		return nil, err
	}

	manifest, err := LoadManifest(addonRoot)
	if err != nil {
		return nil, fmt.Errorf("ошибка валидации манифеста: %w", err)
	}

	destDir := filepath.Join(m.scrapersDir, manifest.ID)
	backupDir := ""
	if _, statErr := os.Stat(destDir); statErr == nil {
		backupDir = filepath.Join(m.scrapersDir, fmt.Sprintf(".backup_%s_%d", manifest.ID, time.Now().UnixNano()))
		if err := os.Rename(destDir, backupDir); err != nil {
			return nil, fmt.Errorf("не удалось обновить существующий модуль %q: %w", manifest.ID, err)
		}
	}

	if err := os.Rename(addonRoot, destDir); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, destDir)
		}
		return nil, fmt.Errorf("не удалось переместить модуль в %s: %w", destDir, err)
	}
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}

	// Ensure executable bit on Unix for declared binary entrypoints
	if runtime.GOOS != "windows" && manifest.Runtime.Type == "binary" {
		for _, rel := range []string{manifest.Runtime.Entry.Linux, manifest.Runtime.Entry.Darwin, manifest.Runtime.Entry.Default} {
			if strings.TrimSpace(rel) == "" {
				continue
			}
			if full, err := SafeJoinInside(destDir, rel); err == nil {
				_ = os.Chmod(full, 0755)
			}
		}
	}

	// Clear ExternalDir if this addon was previously linked
	m.mu.Lock()
	st := m.ensureAddonStateLocked(manifest.ID)
	st.ExternalDir = ""
	st.Enabled = true
	_ = m.saveStateLocked()
	m.mu.Unlock()

	if err := m.Reload(); err != nil {
		return nil, err
	}
	m.emitUpdated()

	view, ok := m.GetAddon(manifest.ID)
	if !ok {
		return nil, fmt.Errorf("модуль %q установлен, но не найден при перечитывании", manifest.ID)
	}
	return view, nil
}

func findExtractedAddonRoot(stagingDir string) (string, error) {
	if _, err := os.Stat(filepath.Join(stagingDir, "manifest.json")); err == nil {
		return stagingDir, nil
	}
	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		return "", err
	}
	var dirs []os.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e)
		} else if !strings.HasPrefix(e.Name(), ".") {
			// Unexpected stray file without root manifest.json
			return "", fmt.Errorf("в корне архива не найден manifest.json")
		}
	}
	if len(dirs) == 1 {
		candidate := filepath.Join(stagingDir, dirs[0].Name())
		if _, err := os.Stat(filepath.Join(candidate, "manifest.json")); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("в архиве не найден manifest.json")
}

// InstallFromURL downloads a .zip archive from an HTTP/HTTPS URL and installs it via InstallFromZip.
func (m *Manager) InstallFromURL(ctx context.Context, rawURL string) (*AddonView, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("URL не может быть пустым")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("допустимы только http:// и https:// ссылки")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, trimmed, nil)
	if err != nil {
		return nil, fmt.Errorf("ошибка создания запроса: %w", err)
	}
	req.Header.Set("User-Agent", "Ducke/1.0")

	client := &http.Client{Timeout: 2 * time.Minute}
	m.mu.Lock()
	cf := m.countryFilter
	m.mu.Unlock()
	if cf != nil {
		client.Transport = &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         cf.DialContextFor(geoip.SubsystemCatalog),
			TLSHandshakeTimeout: 15 * time.Second,
			IdleConnTimeout:     60 * time.Second,
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать архив: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("сервер вернул HTTP %d", resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp("", "ducke_addon_*.zip")
	if err != nil {
		return nil, fmt.Errorf("ошибка создания временного файла: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	written, err := io.Copy(tmpFile, io.LimitReader(resp.Body, MaxZipDownloadBytes+1))
	closeErr := tmpFile.Close()
	if err != nil {
		return nil, fmt.Errorf("ошибка сохранения архива: %w", err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("ошибка закрытия временного файла: %w", closeErr)
	}
	if written > MaxZipDownloadBytes {
		return nil, fmt.Errorf("размер архива превышает лимит (%d МБ)", MaxZipDownloadBytes>>20)
	}

	return m.InstallFromZip(tmpPath)
}

// InstallFromFolder validates and links an existing local addon directory without copying its files.
func (m *Manager) InstallFromFolder(dirPath string) (*AddonView, error) {
	cleaned := strings.TrimSpace(dirPath)
	if cleaned == "" {
		return nil, fmt.Errorf("путь к папке не может быть пустым")
	}
	absDir, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("некорректный путь: %w", err)
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("указанный путь не является каталогом: %s", absDir)
	}

	manifest, err := LoadManifest(absDir)
	if err != nil {
		return nil, fmt.Errorf("ошибка валидации manifest.json: %w", err)
	}

	m.mu.Lock()
	st := m.ensureAddonStateLocked(manifest.ID)
	st.ExternalDir = absDir
	st.Enabled = true
	if err := m.saveStateLocked(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()

	if err := m.Reload(); err != nil {
		return nil, err
	}
	m.emitUpdated()

	view, ok := m.GetAddon(manifest.ID)
	if !ok {
		return nil, fmt.Errorf("не удалось зарегистрировать модуль %q", manifest.ID)
	}
	return view, nil
}
