package community

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var loopbackStreamPathRe = regexp.MustCompile(`^/stream/[0-9a-f]{32}/[A-Za-z0-9._-]+$`)

func validateLoopbackStreamURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 512 {
		return "", errors.New("некорректный адрес потока")
	}
	if strings.ContainsAny(s, "&|;<>`$()\"'\\%^!\r\n\t\x00 ") {
		return "", errors.New("адрес потока содержит недопустимые символы")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("некорректный адрес потока")
	}
	if u.Scheme != "http" || u.User != nil || u.Hostname() != "127.0.0.1" {
		return "", errors.New("разрешён запуск только локального потока 127.0.0.1")
	}
	portStr := u.Port()
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("некорректный порт локального потока")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("недопустимые параметры локального потока")
	}
	if !loopbackStreamPathRe.MatchString(u.Path) {
		return "", errors.New("недопустимый путь локального потока")
	}
	return u.String(), nil
}

func sanitizePlayerTitle(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if isSpoofControlRune(r) || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	clean = strings.TrimLeft(clean, "-")
	clean = strings.TrimSpace(clean)
	if utf8.RuneCountInString(clean) > 120 {
		rs := []rune(clean)
		clean = string(rs[:120])
	}
	return clean
}

// ExternalPlayerDTO describes a detected external video player on the host OS.
type ExternalPlayerDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
}

type playerSpec struct {
	id       string
	name     string
	bins     []string
	winPaths []string
}

func hostPlayerSpecs() []playerSpec {
	if runtime.GOOS == "windows" {
		localApp := os.Getenv("LOCALAPPDATA")
		return []playerSpec{
			{
				id:   "mpv",
				name: "MPV",
				bins: []string{"mpv.exe", "mpv"},
				winPaths: []string{
					filepath.Join(localApp, "Programs", "mpv", "mpv.exe"),
					`C:\Program Files\mpv\mpv.exe`,
					`C:\Program Files (x86)\mpv\mpv.exe`,
					`C:\mpv\mpv.exe`,
				},
			},
			{
				id:   "vlc",
				name: "VLC",
				bins: []string{"vlc.exe", "vlc"},
				winPaths: []string{
					`C:\Program Files\VideoLAN\VLC\vlc.exe`,
					`C:\Program Files (x86)\VideoLAN\VLC\vlc.exe`,
				},
			},
			{
				id:   "potplayer",
				name: "PotPlayer",
				bins: []string{"PotPlayerMini64.exe", "PotPlayerMini.exe"},
				winPaths: []string{
					`C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe`,
					`C:\Program Files (x86)\DAUM\PotPlayer\PotPlayerMini.exe`,
				},
			},
			{
				id:   "mpc-hc",
				name: "MPC-HC",
				bins: []string{"mpc-hc64.exe", "mpc-hc.exe"},
				winPaths: []string{
					`C:\Program Files\MPC-HC\mpc-hc64.exe`,
					`C:\Program Files (x86)\MPC-HC\mpc-hc.exe`,
					`C:\Program Files (x86)\K-Lite Codec Pack\MPC-HC64\mpc-hc64.exe`,
				},
			},
		}
	}
	return []playerSpec{
		{id: "mpv", name: "MPV", bins: []string{"mpv"}},
		{id: "vlc", name: "VLC", bins: []string{"vlc"}},
		{id: "celluloid", name: "Celluloid", bins: []string{"celluloid"}},
		{id: "haruna", name: "Haruna", bins: []string{"haruna"}},
		{id: "totem", name: "Videos", bins: []string{"totem"}},
	}
}

func resolvePlayerBinary(spec playerSpec) string {
	for _, bin := range spec.bins {
		if p, err := exec.LookPath(bin); err == nil && p != "" {
			return p
		}
	}
	for _, cand := range spec.winPaths {
		if cand == "" {
			continue
		}
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

// DetectExternalVideoPlayers returns installed external video players plus the OS default handler.
func DetectExternalVideoPlayers() []ExternalPlayerDTO {
	return DetectExternalVideoPlayersWithCustom("")
}

// DetectExternalVideoPlayersWithCustom prepends a user-specified executable path if valid.
func DetectExternalVideoPlayersWithCustom(customPath string) []ExternalPlayerDTO {
	out := make([]ExternalPlayerDTO, 0, 5)
	cleanCustom := strings.TrimSpace(customPath)
	if cleanCustom != "" {
		cleanCustom = filepath.Clean(cleanCustom)
		if info, err := os.Stat(cleanCustom); err == nil && !info.IsDir() {
			base := filepath.Base(cleanCustom)
			ext := filepath.Ext(base)
			label := strings.TrimSuffix(base, ext)
			if label == "" {
				label = base
			}
			out = append(out, ExternalPlayerDTO{
				ID:   "custom",
				Name: label + " (свой)",
				Path: cleanCustom,
			})
		}
	}
	for _, spec := range hostPlayerSpecs() {
		if bin := resolvePlayerBinary(spec); bin != "" {
			out = append(out, ExternalPlayerDTO{
				ID:   spec.id,
				Name: spec.name,
				Path: bin,
			})
		}
	}
	out = append(out, ExternalPlayerDTO{
		ID:   "system",
		Name: "Системный плеер",
	})
	return out
}

// OpenInExternalPlayer launches a loopback stream URL in the requested external video player.
func OpenInExternalPlayer(playerID, streamURL, title string) error {
	return OpenInExternalPlayerWithCustom(playerID, streamURL, title, "")
}

// OpenInExternalPlayerWithCustom launches a loopback stream URL in a detected, system, or custom player binary.
func OpenInExternalPlayerWithCustom(playerID, streamURL, title, customPath string) error {
	cleanURL, err := validateLoopbackStreamURL(streamURL)
	if err != nil {
		return err
	}

	id := strings.ToLower(strings.TrimSpace(playerID))
	cleanTitle := sanitizePlayerTitle(title)

	if id == "" || id == "system" {
		return openURLWithOSDefault(cleanURL)
	}

	if id == "custom" {
		cleanCustom := strings.TrimSpace(customPath)
		if cleanCustom == "" {
			return errors.New("путь к пользовательскому плееру не задан")
		}
		cleanCustom = filepath.Clean(cleanCustom)
		info, err := os.Stat(cleanCustom)
		if err != nil || info.IsDir() {
			return errors.New("файл пользовательского плеера не найден")
		}
		base := strings.ToLower(filepath.Base(cleanCustom))
		var args []string
		switch {
		case strings.Contains(base, "mpv"):
			if cleanTitle != "" {
				args = append(args, "--force-media-title="+cleanTitle)
			}
			args = append(args, "--", cleanURL)
		case strings.Contains(base, "vlc"):
			if cleanTitle != "" {
				args = append(args, "--meta-title="+cleanTitle)
			}
			args = append(args, "--", cleanURL)
		default:
			args = append(args, cleanURL)
		}
		return exec.Command(cleanCustom, args...).Start()
	}

	var matched *playerSpec
	for _, spec := range hostPlayerSpecs() {
		if spec.id == id {
			cp := spec
			matched = &cp
			break
		}
	}
	if matched == nil {
		return errors.New("неизвестный видеоплеер")
	}
	bin := resolvePlayerBinary(*matched)
	if bin == "" {
		return errors.New("плеер не найден на компьютере")
	}

	var args []string
	switch matched.id {
	case "mpv":
		if cleanTitle != "" {
			args = append(args, "--force-media-title="+cleanTitle)
		}
		args = append(args, "--", cleanURL)
	case "vlc":
		if cleanTitle != "" {
			args = append(args, "--meta-title="+cleanTitle)
		}
		args = append(args, "--", cleanURL)
	default:
		args = append(args, cleanURL)
	}
	return exec.Command(bin, args...).Start()
}
