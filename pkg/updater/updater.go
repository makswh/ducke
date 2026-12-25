package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/geoip"
)

const (
	DefaultGitHubRepo = "makswh/ducke"
	DefaultTimeout    = 30 * time.Second
)

// GitHubRelease represents relevant fields from GitHub releases API endpoints
type GitHubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt time.Time     `json:"published_at"`
	HTMLURL     string        `json:"html_url"`
	Assets      []GitHubAsset `json:"assets"`
}

type GitHubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	ContentType        string `json:"content_type"`
}

// ProgressCallback is invoked as chunks of update file arrive
type ProgressCallback func(p UpdateProgress)

// Updater manages checking, downloading, and applying updates
type Updater struct {
	Repo           string
	CurrentVersion string
	AppDataDir     string
	APIBaseURL     string
	HTTPClient     *http.Client
	DownloadClient *http.Client
	BeforeExit     func()
	countryFilter  *geoip.CountryFilter

	mu               sync.Mutex
	status           UpdateStatus
	latestDownloaded string // Path to downloaded asset
	cancelDownload   context.CancelFunc
}

// IsFlatpak returns true when the application is running inside a Flatpak sandbox on Linux/SteamOS.
func IsFlatpak() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("FLATPAK_ID") != "" {
		return true
	}
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return true
	}
	return false
}

// NewUpdater initializes updater instance
func NewUpdater(repo, currentVersion, appDataDir string) *Updater {
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	u := &Updater{
		Repo:           repo,
		CurrentVersion: currentVersion,
		AppDataDir:     appDataDir,
		APIBaseURL:     "https://api.github.com",
		HTTPClient: &http.Client{
			Timeout: DefaultTimeout,
		},
		DownloadClient: &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 30 * time.Second,
				TLSHandshakeTimeout:   15 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		},
		status: UpdateStatus{
			State: "idle",
		},
	}
	go u.cleanupStaleArtifacts()
	return u
}

// SetCountryFilter attaches a GeoIP filter to updater check and download HTTP transports.
func (u *Updater) SetCountryFilter(f *geoip.CountryFilter) {
	u.mu.Lock()
	u.countryFilter = f
	u.mu.Unlock()
	if f == nil {
		return
	}
	dialCtx := f.DialContextFor(geoip.SubsystemCatalog)
	if u.HTTPClient != nil {
		if tr, ok := u.HTTPClient.Transport.(*http.Transport); ok && tr != nil {
			tr.DialContext = dialCtx
			tr.CloseIdleConnections()
		} else {
			u.HTTPClient.Transport = &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				DialContext:         dialCtx,
				TLSHandshakeTimeout: 15 * time.Second,
				IdleConnTimeout:     60 * time.Second,
			}
		}
	}
	if u.DownloadClient != nil {
		if tr, ok := u.DownloadClient.Transport.(*http.Transport); ok && tr != nil {
			tr.DialContext = dialCtx
			tr.CloseIdleConnections()
		}
	}
}

// CloseIdleConnections closes pooled HTTP connections after a GeoIP policy change.
func (u *Updater) CloseIdleConnections() {
	if u.HTTPClient != nil {
		u.HTTPClient.CloseIdleConnections()
	}
	if u.DownloadClient != nil {
		u.DownloadClient.CloseIdleConnections()
	}
}

func (u *Updater) cleanupStaleArtifacts() {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		_ = os.Remove(exe + ".old")
		_ = os.Remove(exe + ".new")
		_ = os.Remove(filepath.Join(dir, "Ducke.exe.old"))
		_ = os.Remove(filepath.Join(dir, "Ducke.exe.new"))
		_ = os.Remove(filepath.Join(dir, "Ducke.old"))
		_ = os.Remove(filepath.Join(dir, "Ducke.new"))
		_ = os.Remove(filepath.Join(dir, ".Ducke.new"))
		_ = os.Remove(filepath.Join(dir, "ducke_updater.bat"))
	}
}

// GetStatus returns the current status
func (u *Updater) GetStatus() UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

// CheckForUpdates queries GitHub API for recent releases and picks the newest installable release for this OS/arch.
func (u *Updater) CheckForUpdates(ctx context.Context) (*UpdateInfo, error) {
	u.mu.Lock()
	u.status = UpdateStatus{State: "checking"}
	u.mu.Unlock()

	baseURL := strings.TrimRight(u.APIBaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	apiURL := fmt.Sprintf("%s/repos/%s/releases?per_page=10", baseURL, u.Repo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		u.setError(err.Error())
		return nil, err
	}

	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", fmt.Sprintf("Ducke-App/%s (%s; %s)", u.CurrentVersion, runtime.GOOS, runtime.GOARCH))

	resp, err := u.HTTPClient.Do(req)
	if err != nil {
		u.setError(fmt.Sprintf("Ошибка связи с GitHub: %v", err))
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		u.mu.Lock()
		u.status = UpdateStatus{State: "up_to_date"}
		u.mu.Unlock()
		return &UpdateInfo{
			CurrentVersion: u.CurrentVersion,
			HasUpdate:      false,
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("GitHub API вернул статус %d", resp.StatusCode)
		u.setError(err.Error())
		return nil, err
	}

	var releases []GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		u.setError(fmt.Sprintf("Не удалось разобрать ответ GitHub: %v", err))
		return nil, err
	}

	var bestInstallable *GitHubRelease
	var bestInstallableAsset *GitHubAsset
	var newestOverall *GitHubRelease

	for i := range releases {
		rel := &releases[i]
		if rel.Draft || rel.Prerelease || strings.TrimSpace(rel.TagName) == "" {
			continue
		}
		if newestOverall == nil || CompareVersions(rel.TagName, newestOverall.TagName) > 0 {
			newestOverall = rel
		}
		if !IsNewerVersion(u.CurrentVersion, rel.TagName) {
			continue
		}
		if asset := u.findMatchingAsset(rel.Assets); asset != nil {
			if bestInstallable == nil || CompareVersions(rel.TagName, bestInstallable.TagName) > 0 {
				bestInstallable = rel
				bestInstallableAsset = asset
			}
		}
	}

	var info *UpdateInfo
	if bestInstallable != nil && bestInstallableAsset != nil {
		info = &UpdateInfo{
			CurrentVersion: u.CurrentVersion,
			LatestVersion:  bestInstallable.TagName,
			HasUpdate:      true,
			AssetMissing:   false,
			ReleaseName:    bestInstallable.Name,
			ReleaseNotes:   bestInstallable.Body,
			ReleaseDate:    bestInstallable.PublishedAt,
			ReleaseURL:     bestInstallable.HTMLURL,
			DownloadURL:    bestInstallableAsset.BrowserDownloadURL,
			AssetName:      bestInstallableAsset.Name,
			AssetSize:      bestInstallableAsset.Size,
		}
		u.mu.Lock()
		u.status = UpdateStatus{
			State:      "available",
			UpdateInfo: info,
		}
		u.mu.Unlock()
		return info, nil
	}

	if newestOverall != nil && IsNewerVersion(u.CurrentVersion, newestOverall.TagName) {
		info = &UpdateInfo{
			CurrentVersion: u.CurrentVersion,
			LatestVersion:  newestOverall.TagName,
			HasUpdate:      false,
			AssetMissing:   true,
			ReleaseName:    newestOverall.Name,
			ReleaseNotes:   newestOverall.Body,
			ReleaseDate:    newestOverall.PublishedAt,
			ReleaseURL:     newestOverall.HTMLURL,
		}
	} else {
		info = &UpdateInfo{
			CurrentVersion: u.CurrentVersion,
			HasUpdate:      false,
		}
		if newestOverall != nil {
			info.LatestVersion = newestOverall.TagName
			info.ReleaseURL = newestOverall.HTMLURL
		}
	}

	u.mu.Lock()
	u.status = UpdateStatus{
		State:      "up_to_date",
		UpdateInfo: info,
	}
	u.mu.Unlock()

	return info, nil
}

// findMatchingAsset selects binary/archive suited for this operating system
func (u *Updater) findMatchingAsset(assets []GitHubAsset) *GitHubAsset {
	return u.findMatchingAssetForEnv(assets, runtime.GOOS, runtime.GOARCH, IsFlatpak(), os.Getenv("APPIMAGE") != "")
}

func (u *Updater) findMatchingAssetForEnv(assets []GitHubAsset, osName, archName string, isFlatpak, isAppImage bool) *GitHubAsset {
	if len(assets) == 0 {
		return nil
	}

	if osName == "windows" {
		// 1. Prefer Windows + arch
		for i := range assets {
			lower := strings.ToLower(assets[i].Name)
			if strings.Contains(lower, "windows") && (strings.Contains(lower, archName) || strings.Contains(lower, "x64")) {
				return &assets[i]
			}
		}
		// 2. Any asset with "windows" or "win"
		for i := range assets {
			lower := strings.ToLower(assets[i].Name)
			if strings.Contains(lower, "windows") || strings.Contains(lower, "-win-") || strings.Contains(lower, "_win_") {
				return &assets[i]
			}
		}
		// 3. Fallback: .exe or .zip that is not for Linux/SteamDeck/macOS
		for i := range assets {
			lower := strings.ToLower(assets[i].Name)
			if strings.Contains(lower, "linux") || strings.Contains(lower, "steamdeck") || strings.Contains(lower, "flatpak") || strings.Contains(lower, "darwin") || strings.Contains(lower, "macos") {
				continue
			}
			if strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".zip") {
				return &assets[i]
			}
		}
		return nil
	}

	// Linux / SteamOS
	if isFlatpak {
		for i := range assets {
			lower := strings.ToLower(assets[i].Name)
			if strings.Contains(lower, "steamdeck") || strings.Contains(lower, "flatpak") || strings.HasSuffix(lower, ".flatpak") {
				return &assets[i]
			}
		}
	}

	if isAppImage {
		for i := range assets {
			lower := strings.ToLower(assets[i].Name)
			if strings.HasSuffix(lower, ".appimage") {
				return &assets[i]
			}
		}
	}

	// 1. Prefer Linux + arch (excluding SteamDeck Flatpak zip for native binary installs)
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "steamdeck") || strings.Contains(lower, "windows") {
			continue
		}
		if strings.Contains(lower, osName) && (strings.Contains(lower, archName) || strings.Contains(lower, "x64")) {
			return &assets[i]
		}
	}

	// 2. Any Linux asset
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "steamdeck") || strings.Contains(lower, "windows") {
			continue
		}
		if strings.Contains(lower, osName) {
			return &assets[i]
		}
	}

	// 3. Fallback for Linux: .tar.gz, .tgz, .appimage, or extensionless binary
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "windows") || strings.HasSuffix(lower, ".exe") {
			continue
		}
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".appimage") || !strings.Contains(lower, ".") {
			return &assets[i]
		}
	}

	return nil
}

// DownloadUpdate downloads the release asset file to temporary updates directory
func (u *Updater) DownloadUpdate(ctx context.Context, onProgress ProgressCallback) (string, error) {
	u.mu.Lock()
	if u.status.State == "downloading" || u.status.State == "applying" {
		u.mu.Unlock()
		return "", fmt.Errorf("обновление уже выполняется")
	}
	info := u.status.UpdateInfo
	if info == nil || info.DownloadURL == "" {
		u.status = UpdateStatus{
			State:        "error",
			ErrorMessage: "нет ссылки для загрузки обновления",
			UpdateInfo:   info,
		}
		u.mu.Unlock()
		return "", fmt.Errorf("нет ссылки для загрузки обновления")
	}

	ctx, cancel := context.WithCancel(ctx)
	u.cancelDownload = cancel
	u.status = UpdateStatus{
		State:      "downloading",
		UpdateInfo: info,
	}
	u.mu.Unlock()

	updatesDir := filepath.Join(u.AppDataDir, "updates")
	if err := os.MkdirAll(updatesDir, 0755); err != nil {
		u.setError(err.Error())
		return "", err
	}

	fileName := info.AssetName
	if fileName == "" {
		fileName = filepath.Base(info.DownloadURL)
		if fileName == "" || fileName == "/" || fileName == "." {
			if runtime.GOOS == "windows" {
				fileName = "Ducke_update.exe"
			} else {
				fileName = "Ducke_update"
			}
		}
	}

	destPath := filepath.Join(updatesDir, fileName)
	tempPath := destPath + ".tmp"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		u.setError(err.Error())
		return "", err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("Ducke-App/%s", u.CurrentVersion))

	dlClient := u.DownloadClient
	if dlClient == nil {
		dlClient = u.HTTPClient
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		u.setError(fmt.Sprintf("Ошибка скачивания: %v", err))
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("сервер вернул статус %d при загрузке", resp.StatusCode)
		u.setError(err.Error())
		return "", err
	}

	totalBytes := resp.ContentLength
	if totalBytes <= 0 {
		totalBytes = info.AssetSize
	}

	out, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		u.setError(err.Error())
		return "", err
	}
	defer out.Close()

	var downloaded int64
	buf := make([]byte, 64*1024) // 64KB chunk
	startTime := time.Now()
	lastReportTime := time.Now()
	var lastDownloaded int64

	for {
		select {
		case <-ctx.Done():
			_ = out.Close()
			_ = os.Remove(tempPath)
			u.setError("Загрузка отменена")
			return "", ctx.Err()
		default:
		}

		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				_ = os.Remove(tempPath)
				u.setError(wErr.Error())
				return "", wErr
			}
			downloaded += int64(n)

			now := time.Now()
			if now.Sub(lastReportTime) >= 150*time.Millisecond || rErr != nil {
				deltaSec := now.Sub(lastReportTime).Seconds()
				var speed int64
				if deltaSec > 0 {
					speed = int64(float64(downloaded-lastDownloaded) / deltaSec)
				}
				lastReportTime = now
				lastDownloaded = downloaded

				var pct float64
				if totalBytes > 0 {
					pct = (float64(downloaded) / float64(totalBytes)) * 100
					if pct > 100 {
						pct = 100
					}
				}

				if onProgress != nil {
					onProgress(UpdateProgress{
						DownloadedBytes:  downloaded,
						TotalBytes:       totalBytes,
						Percent:          pct,
						SpeedBytesPerSec: speed,
						Done:             false,
					})
				}
			}
		}

		if rErr != nil {
			if rErr == io.EOF {
				break
			}
			_ = out.Close()
			_ = os.Remove(tempPath)
			u.setError(rErr.Error())
			return "", rErr
		}
	}

	_ = out.Sync()
	if err := out.Close(); err != nil {
		u.setError(err.Error())
		return "", err
	}

	if downloaded == 0 || (totalBytes > 0 && downloaded < totalBytes) {
		_ = os.Remove(tempPath)
		err := fmt.Errorf("файл обновления скачан не полностью (%d из %d байт)", downloaded, totalBytes)
		u.setError(err.Error())
		return "", err
	}

	// Atomically move .tmp to destPath
	_ = os.Remove(destPath)
	if err := os.Rename(tempPath, destPath); err != nil {
		u.setError(err.Error())
		return "", err
	}

	u.mu.Lock()
	u.latestDownloaded = destPath
	u.status = UpdateStatus{
		State:      "ready_to_install",
		UpdateInfo: info,
	}
	u.mu.Unlock()

	if onProgress != nil {
		totalDuration := time.Since(startTime).Seconds()
		var avgSpeed int64
		if totalDuration > 0 {
			avgSpeed = int64(float64(downloaded) / totalDuration)
		}
		onProgress(UpdateProgress{
			DownloadedBytes:  downloaded,
			TotalBytes:       downloaded,
			Percent:          100.0,
			SpeedBytesPerSec: avgSpeed,
			Done:             true,
		})
	}

	return destPath, nil
}

func (u *Updater) setError(msg string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.status = UpdateStatus{
		State:        "error",
		ErrorMessage: msg,
		UpdateInfo:   u.status.UpdateInfo,
	}
}
