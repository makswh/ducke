package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	Digest             string `json:"digest,omitempty"`
}

// ProgressCallback is invoked as chunks of update file arrive
type ProgressCallback func(p UpdateProgress)

// Updater manages checking, downloading, and applying updates
type Updater struct {
	Repo           string
	CurrentVersion string
	AppDataDir     string
	APIBaseURL     string
	RawBaseURL     string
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
		RawBaseURL:     "https://raw.githubusercontent.com",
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
		expectedSHA := u.resolveAssetSHA256(ctx, bestInstallable.Assets, bestInstallableAsset)
		info = &UpdateInfo{
			CurrentVersion: u.CurrentVersion,
			LatestVersion:  bestInstallable.TagName,
			HasUpdate:      true,
			AssetMissing:   false,
			ReleaseName:    bestInstallable.Name,
			ReleaseNotes:   u.resolveReleaseNotes(ctx, bestInstallable),
			ReleaseDate:    bestInstallable.PublishedAt,
			ReleaseURL:     bestInstallable.HTMLURL,
			DownloadURL:    bestInstallableAsset.BrowserDownloadURL,
			AssetName:      bestInstallableAsset.Name,
			AssetSize:      bestInstallableAsset.Size,
			AssetSHA256:    expectedSHA,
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
			ReleaseNotes:   u.resolveReleaseNotes(ctx, newestOverall),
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

// cleanReleaseNotes removes auto-generated GitHub "Full Changelog" boilerplate lines
// and normalizes line endings and consecutive blank lines.
func cleanReleaseNotes(body string) string {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(rawLines))
	prevBlank := true
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		low := strings.ToLower(trimmed)
		if strings.HasPrefix(low, "**full changelog**: http") || strings.HasPrefix(low, "full changelog: http") {
			continue
		}
		if trimmed == "" {
			if prevBlank {
				continue
			}
			out = append(out, "")
			prevBlank = true
			continue
		}
		out = append(out, line)
		prevBlank = false
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// extractChangelogSection returns the body of the "## [version]" or "## version" section in CHANGELOG.md.
func extractChangelogSection(markdown, versionTag string) string {
	ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(versionTag), "v"), "V")
	if ver == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	verLower := strings.ToLower(ver)
	var out []string
	collecting := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !collecting {
			if !strings.HasPrefix(trimmed, "## ") {
				continue
			}
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			heading = strings.TrimPrefix(heading, "[")
			heading = strings.TrimPrefix(heading, "v")
			heading = strings.TrimPrefix(heading, "V")
			hLower := strings.ToLower(heading)
			if strings.HasPrefix(hLower, verLower) {
				rest := hLower[len(verLower):]
				if rest == "" || strings.HasPrefix(rest, "]") || strings.HasPrefix(rest, " ") ||
					strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "—") {
					collecting = true
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			break
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (u *Updater) resolveReleaseNotes(ctx context.Context, rel *GitHubRelease) string {
	if rel == nil {
		return ""
	}
	if cleaned := cleanReleaseNotes(rel.Body); cleaned != "" {
		return cleaned
	}
	// Avoid hitting raw.githubusercontent.com when APIBaseURL was overridden to a mock test server.
	if u.APIBaseURL != "" && u.APIBaseURL != "https://api.github.com" &&
		(u.RawBaseURL == "" || u.RawBaseURL == "https://raw.githubusercontent.com") {
		return strings.TrimSpace(rel.Body)
	}
	rawBase := strings.TrimRight(u.RawBaseURL, "/")
	if rawBase == "" || u.Repo == "" || strings.TrimSpace(rel.TagName) == "" {
		return strings.TrimSpace(rel.Body)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	url := fmt.Sprintf("%s/%s/%s/CHANGELOG.md", rawBase, u.Repo, rel.TagName)
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, url, nil)
	if err != nil {
		return strings.TrimSpace(rel.Body)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("Ducke-App/%s (%s; %s)", u.CurrentVersion, runtime.GOOS, runtime.GOARCH))
	client := u.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return strings.TrimSpace(rel.Body)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return strings.TrimSpace(rel.Body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return strings.TrimSpace(rel.Body)
	}
	if section := extractChangelogSection(string(data), rel.TagName); section != "" {
		return section
	}
	return strings.TrimSpace(rel.Body)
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

	// 1. Prefer Linux + arch (excluding SteamDeck Flatpak zip, Windows, and AppImage for native binary installs)
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "steamdeck") || strings.Contains(lower, "windows") || strings.HasSuffix(lower, ".flatpak") {
			continue
		}
		if !isAppImage && strings.HasSuffix(lower, ".appimage") {
			continue
		}
		if strings.Contains(lower, osName) && (strings.Contains(lower, archName) || strings.Contains(lower, "x64")) {
			return &assets[i]
		}
	}

	// 2. Any Linux asset (excluding AppImage for native binary installs)
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "steamdeck") || strings.Contains(lower, "windows") || strings.HasSuffix(lower, ".flatpak") {
			continue
		}
		if !isAppImage && strings.HasSuffix(lower, ".appimage") {
			continue
		}
		if strings.Contains(lower, osName) {
			return &assets[i]
		}
	}

	// 3. Fallback for Linux: .tar.gz, .tgz, extensionless binary, then .appimage
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.Contains(lower, "windows") || strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".flatpak") {
			continue
		}
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || !strings.Contains(lower, ".") {
			return &assets[i]
		}
	}
	for i := range assets {
		lower := strings.ToLower(assets[i].Name)
		if strings.HasSuffix(lower, ".appimage") {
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
	hasher := sha256.New()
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
			_, _ = hasher.Write(buf[:n])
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

	if expected := parseSHA256Hex(info.AssetSHA256); expected != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actual, expected) {
			_ = os.Remove(tempPath)
			err := fmt.Errorf("ошибка проверки SHA-256 обновления: ожидалось %s, получено %s", expected, actual)
			u.setError(err.Error())
			return "", err
		}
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

func parseSHA256Hex(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "sha256:")
	if len(s) != 64 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return s
}

func parseChecksumFile(content, targetAssetName string) string {
	targetLower := strings.ToLower(strings.TrimSpace(targetAssetName))
	if targetLower == "" {
		return ""
	}
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := parseSHA256Hex(fields[0])
		if hash == "" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		name = filepath.Base(name)
		if strings.EqualFold(name, targetLower) {
			return hash
		}
	}
	return ""
}

func findChecksumAssets(assets []GitHubAsset, targetAssetName string) []*GitHubAsset {
	var exact, generic []*GitHubAsset
	targetLower := strings.ToLower(targetAssetName)
	for i := range assets {
		a := &assets[i]
		if a.BrowserDownloadURL == "" {
			continue
		}
		lower := strings.ToLower(a.Name)
		isChecksum := strings.Contains(lower, "sha256") || strings.Contains(lower, "checksum")
		if !isChecksum {
			continue
		}
		if lower == targetLower+".sha256" || strings.Contains(lower, strings.TrimSuffix(targetLower, filepath.Ext(targetLower))) {
			exact = append(exact, a)
		} else {
			generic = append(generic, a)
		}
	}
	return append(exact, generic...)
}

func (u *Updater) resolveAssetSHA256(ctx context.Context, assets []GitHubAsset, target *GitHubAsset) string {
	if target == nil {
		return ""
	}
	if h := parseSHA256Hex(target.Digest); h != "" {
		return h
	}
	candidates := findChecksumAssets(assets, target.Name)
	if len(candidates) == 0 {
		return ""
	}
	client := u.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	for _, cand := range candidates {
		fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, cand.BrowserDownloadURL, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", fmt.Sprintf("Ducke-App/%s (%s; %s)", u.CurrentVersion, runtime.GOOS, runtime.GOARCH))
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			cancel()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		_ = resp.Body.Close()
		cancel()
		if err != nil {
			continue
		}
		if h := parseChecksumFile(string(data), target.Name); h != "" {
			return h
		}
	}
	return ""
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
