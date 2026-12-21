package scrapers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var (
	idRegex         = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)
	settingKeyRegex = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
)

// SafeJoinInside joins relPath onto baseDir and guarantees the resulting path stays strictly inside baseDir.
func SafeJoinInside(baseDir, relPath string) (string, error) {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		return "", fmt.Errorf("пустой путь")
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", fmt.Errorf("недопустимый символ в пути %q", relPath)
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("абсолютный путь запрещён: %q", relPath)
	}
	// Reject Windows drive-letter prefixes like C:foo on any OS
	if len(rel) >= 2 && rel[1] == ':' {
		return "", fmt.Errorf("путь с указанием диска запрещён: %q", relPath)
	}

	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absBase = filepath.Clean(absBase)

	cleaned := filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))
	joined := filepath.Clean(filepath.Join(absBase, cleaned))

	relCheck, err := filepath.Rel(absBase, joined)
	if err != nil {
		return "", fmt.Errorf("ошибка проверки пути %q: %w", relPath, err)
	}
	if relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("путь %q выходит за пределы каталога", relPath)
	}
	return joined, nil
}

// selectPlatformEntry returns the entry path and key name for the current OS (falling back to default).
func selectPlatformEntry(entry PlatformEntry) (pathStr string, platformKey string) {
	switch runtime.GOOS {
	case "windows":
		if strings.TrimSpace(entry.Windows) != "" {
			return strings.TrimSpace(entry.Windows), "windows"
		}
	case "linux":
		if strings.TrimSpace(entry.Linux) != "" {
			return strings.TrimSpace(entry.Linux), "linux"
		}
	case "darwin":
		if strings.TrimSpace(entry.Darwin) != "" {
			return strings.TrimSpace(entry.Darwin), "darwin"
		}
	}
	if strings.TrimSpace(entry.Default) != "" {
		return strings.TrimSpace(entry.Default), "default"
	}
	return "", ""
}

// LoadManifest reads, parses, and validates `<dir>/manifest.json`.
func LoadManifest(dir string) (*Manifest, error) {
	manifestPath := filepath.Join(dir, "manifest.json")
	f, err := os.Open(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть manifest.json: %w", err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения manifest.json: %w", err)
	}
	if len(data) > MaxManifestBytes {
		return nil, fmt.Errorf("manifest.json превышает допустимый размер (%d МБ)", MaxManifestBytes>>20)
	}
	// Strip UTF-8 BOM if present
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("неверный JSON в manifest.json: %w", err)
	}
	if err := ValidateManifest(&m, dir); err != nil {
		return nil, err
	}
	return &m, nil
}

func validateSettings(fields []SettingField, scope string) error {
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		if !settingKeyRegex.MatchString(f.Key) {
			return fmt.Errorf("некорректный ключ настройки %q (%s)", f.Key, scope)
		}
		if _, dup := seen[f.Key]; dup {
			return fmt.Errorf("дублирующийся ключ настройки %q (%s)", f.Key, scope)
		}
		seen[f.Key] = struct{}{}
		switch f.Type {
		case "string", "secret", "number", "boolean", "select":
		default:
			return fmt.Errorf("неподдерживаемый тип настройки %q для %q", f.Type, f.Key)
		}
		if f.Type == "select" && len(f.Options) == 0 {
			return fmt.Errorf("настройка select %q должна содержать options", f.Key)
		}
		if strings.TrimSpace(f.Label) == "" {
			return fmt.Errorf("пустой label для настройки %q", f.Key)
		}
	}
	return nil
}

// ValidateManifest validates schema version, identifiers, paths, runtime config, and source specs.
func ValidateManifest(m *Manifest, dir string) error {
	if m == nil {
		return fmt.Errorf("пустой манифест")
	}
	if m.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("неподдерживаемая schemaVersion: %d (ожидается %d)", m.SchemaVersion, CurrentSchemaVersion)
	}
	m.ID = strings.TrimSpace(m.ID)
	if !idRegex.MatchString(m.ID) {
		return fmt.Errorf("некорректный id модуля %q (допустимы a-z, 0-9, -, _, длина 2..48)", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("поле name не может быть пустым")
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("поле version не может быть пустым")
	}

	switch m.Runtime.Type {
	case "binary", "node", "python":
	default:
		return fmt.Errorf("неподдерживаемый runtime.type %q (допустимы binary, node, python)", m.Runtime.Type)
	}

	declaredEntries := []struct {
		name string
		val  string
	}{
		{"default", m.Runtime.Entry.Default},
		{"windows", m.Runtime.Entry.Windows},
		{"linux", m.Runtime.Entry.Linux},
		{"darwin", m.Runtime.Entry.Darwin},
	}
	hasAnyEntry := false
	for _, e := range declaredEntries {
		v := strings.TrimSpace(e.val)
		if v == "" {
			continue
		}
		hasAnyEntry = true
		if _, err := SafeJoinInside(dir, v); err != nil {
			return fmt.Errorf("некорректный runtime.entry.%s: %w", e.name, err)
		}
	}
	if !hasAnyEntry {
		return fmt.Errorf("не задана ни одна точка входа в runtime.entry")
	}

	if wd := strings.TrimSpace(m.Runtime.Workdir); wd != "" && wd != "{{data_dir}}" && wd != "{{addon_dir}}" {
		return fmt.Errorf("некорректный runtime.workdir %q (допустимы {{data_dir}} и {{addon_dir}})", wd)
	}

	if err := validateSettings(m.Settings, "addon"); err != nil {
		return err
	}

	if len(m.Sources) == 0 {
		return fmt.Errorf("модуль должен объявлять хотя бы один источник в sources")
	}
	seenSources := make(map[string]struct{}, len(m.Sources))
	for _, s := range m.Sources {
		sid := strings.TrimSpace(s.ID)
		if !idRegex.MatchString(sid) {
			return fmt.Errorf("некорректный id источника %q", s.ID)
		}
		if _, dup := seenSources[sid]; dup {
			return fmt.Errorf("дублирующийся id источника %q", sid)
		}
		seenSources[sid] = struct{}{}
		if strings.TrimSpace(s.Name) == "" {
			return fmt.Errorf("пустое имя источника %q", sid)
		}
		if strings.TrimSpace(s.OutputFile) != "" {
			if _, err := SafeJoinInside(dir, s.OutputFile); err != nil {
				return fmt.Errorf("некорректный outputFile %q для источника %q: %w", s.OutputFile, sid, err)
			}
		}
		if err := validateSettings(s.Settings, "source:"+sid); err != nil {
			return err
		}
	}

	// Verify optional checksum for current platform entrypoint if present
	if entryRel, platformKey := selectPlatformEntry(m.Runtime.Entry); entryRel != "" && dir != "" {
		if wantHash := strings.TrimSpace(m.Runtime.SHA256[platformKey]); wantHash != "" {
			fullPath, err := SafeJoinInside(dir, entryRel)
			if err != nil {
				return err
			}
			if _, statErr := os.Stat(fullPath); statErr == nil {
				gotHash, err := fileSHA256(fullPath)
				if err != nil {
					return fmt.Errorf("ошибка вычисления sha256 для %q: %w", entryRel, err)
				}
				if !strings.EqualFold(gotHash, wantHash) {
					return fmt.Errorf("контрольная сумма sha256 не совпадает для %q (ожидалось %s, получено %s)", entryRel, wantHash, gotHash)
				}
			}
		}
	}

	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ResolveExecutable resolves the command path and leading script arguments for the current OS.
func ResolveExecutable(m *Manifest, addonDir string) (exePath string, preArgs []string, err error) {
	entryRel, _ := selectPlatformEntry(m.Runtime.Entry)
	if entryRel == "" {
		return "", nil, fmt.Errorf("не задана точка входа для ОС %s", runtime.GOOS)
	}
	entryFull, err := SafeJoinInside(addonDir, entryRel)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(entryFull)
	if err != nil {
		return "", nil, fmt.Errorf("файл точки входа не найден: %s", entryRel)
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("точка входа указывает на каталог: %s", entryRel)
	}

	switch m.Runtime.Type {
	case "binary":
		return entryFull, nil, nil
	case "node":
		nodeBin, lookErr := exec.LookPath("node")
		if lookErr != nil {
			return "", nil, fmt.Errorf("не найден Node.js в PATH (требуется для runtime.type=node)")
		}
		return nodeBin, []string{entryFull}, nil
	case "python":
		pyBin, lookErr := exec.LookPath("python3")
		if lookErr != nil {
			pyBin, lookErr = exec.LookPath("python")
			if lookErr != nil {
				return "", nil, fmt.Errorf("не найден Python (python3/python) в PATH")
			}
		}
		return pyBin, []string{entryFull}, nil
	default:
		return "", nil, fmt.Errorf("неподдерживаемый runtime.type: %q", m.Runtime.Type)
	}
}

func sourceOutputFileName(s SourceSpec) string {
	if strings.TrimSpace(s.OutputFile) != "" {
		return strings.TrimSpace(s.OutputFile)
	}
	return s.ID + ".json"
}
