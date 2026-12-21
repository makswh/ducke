package scrapers

import (
	"encoding/json"
	"fmt"
)

const (
	CurrentSchemaVersion = 1
	ProtocolVersion      = 1
	MaxLogLines          = 500
	MaxLineBytes         = 1 << 20 // 1 MiB per stdout/stderr line
	DefaultTimeoutSec    = 1800    // 30 minutes
	DefaultScheduleHours = 6
	MaxManifestBytes     = 2 << 20 // 2 MiB
	MaxZipFiles          = 2000
	MaxZipExtractBytes   = 500 << 20 // 500 MiB
	MaxZipDownloadBytes  = 200 << 20 // 200 MiB
)

// Manifest is the declarative descriptor (`manifest.json` v1) for an external scraper addon.
type Manifest struct {
	SchemaVersion int            `json:"schemaVersion"`
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Version       string         `json:"version"`
	Author        string         `json:"author,omitempty"`
	Description   string         `json:"description,omitempty"`
	Homepage      string         `json:"homepage,omitempty"`
	Runtime       RuntimeConfig  `json:"runtime"`
	Settings      []SettingField `json:"settings,omitempty"`
	Sources       []SourceSpec   `json:"sources"`
}

// RuntimeConfig defines how the addon subprocess is launched.
type RuntimeConfig struct {
	Type       string            `json:"type"` // "binary", "node", "python"
	Entry      PlatformEntry     `json:"entry"`
	Workdir    string            `json:"workdir,omitempty"` // "{{data_dir}}" (default) or "{{addon_dir}}"
	TimeoutSec int               `json:"timeoutSec,omitempty"`
	Args       []ArgTemplate     `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	SHA256     map[string]string `json:"sha256,omitempty"` // optional platform checksum map
}

// PlatformEntry declares per-OS entrypoints relative to the addon directory.
type PlatformEntry struct {
	Default string `json:"default,omitempty"`
	Windows string `json:"windows,omitempty"`
	Linux   string `json:"linux,omitempty"`
	Darwin  string `json:"darwin,omitempty"`
}

// ArgTemplate represents either a single literal argument string or a conditional argument block.
type ArgTemplate struct {
	Literal string   `json:"-"`
	When    string   `json:"when,omitempty"`
	Args    []string `json:"args,omitempty"`
}

// UnmarshalJSON parses either a plain JSON string or {"when": "...", "args": [...]}.
func (a *ArgTemplate) UnmarshalJSON(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		a.Literal = s
		a.When = ""
		a.Args = nil
		return nil
	}
	if data[0] == '{' {
		type alias struct {
			When string   `json:"when"`
			Args []string `json:"args"`
		}
		var obj alias
		if err := json.Unmarshal(data, &obj); err != nil {
			return err
		}
		a.Literal = ""
		a.When = obj.When
		a.Args = obj.Args
		return nil
	}
	return fmt.Errorf("invalid arg template: %s", string(data))
}

// MarshalJSON writes either a plain JSON string or {"when": "...", "args": [...]}.
func (a ArgTemplate) MarshalJSON() ([]byte, error) {
	if a.When == "" && len(a.Args) == 0 {
		return json.Marshal(a.Literal)
	}
	type alias struct {
		When string   `json:"when,omitempty"`
		Args []string `json:"args,omitempty"`
	}
	return json.Marshal(alias{When: a.When, Args: a.Args})
}

// SelectOption defines an item for a "select" setting field.
type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SettingField describes a dynamic configuration control rendered in Ducke's UI.
type SettingField struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Description string         `json:"description,omitempty"`
	Type        string         `json:"type"` // "string", "secret", "number", "boolean", "select"
	Default     interface{}    `json:"default,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
	Required    bool           `json:"required,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
}

// SourceSpec defines a single scrapeable source exposed by an addon.
type SourceSpec struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Description      string         `json:"description,omitempty"`
	OutputFile       string         `json:"outputFile,omitempty"`
	SupportsUpdate   *bool          `json:"supportsUpdate,omitempty"`
	SupportsFull     *bool          `json:"supportsFull,omitempty"`
	EnabledByDefault *bool          `json:"enabledByDefault,omitempty"`
	Args             []ArgTemplate  `json:"args,omitempty"`
	Settings         []SettingField `json:"settings,omitempty"`
}

// PersistedState is stored in `<appDataDir>/scrapers_state.json`.
type PersistedState struct {
	Version int                        `json:"version"`
	Addons  map[string]*AddonUserState `json:"addons"`
}

// AddonUserState holds user configuration, schedule, and source states for one addon.
type AddonUserState struct {
	Enabled       bool                        `json:"enabled"`
	ExternalDir   string                      `json:"externalDir,omitempty"`
	ScheduleMode  string                      `json:"scheduleMode"` // "manual", "startup", "interval"
	ScheduleHours int                         `json:"scheduleHours"`
	Settings      map[string]interface{}      `json:"settings,omitempty"`
	Sources       map[string]*SourceUserState `json:"sources,omitempty"`
}

// SourceUserState holds user settings and execution history for one source inside an addon.
type SourceUserState struct {
	Enabled        bool                   `json:"enabled"`
	Settings       map[string]interface{} `json:"settings,omitempty"`
	LastRun        int64                  `json:"lastRun"`
	LastMode       string                 `json:"lastMode,omitempty"`
	LastStatus     string                 `json:"lastStatus,omitempty"` // "ok", "error", "stopped"
	LastError      string                 `json:"lastError,omitempty"`
	LastItemCount  int                    `json:"lastItemCount"`
	LastDurationMs int64                  `json:"lastDurationMs"`
}

// AddonView is the merged DTO exposed to the frontend via Wails.
type AddonView struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Version          string                 `json:"version"`
	Author           string                 `json:"author,omitempty"`
	Description      string                 `json:"description,omitempty"`
	Homepage         string                 `json:"homepage,omitempty"`
	Dir              string                 `json:"dir"`
	IsLinked         bool                   `json:"isLinked"`
	RuntimeType      string                 `json:"runtimeType"`
	RuntimeAvailable bool                   `json:"runtimeAvailable"`
	RuntimeError     string                 `json:"runtimeError,omitempty"`
	Enabled          bool                   `json:"enabled"`
	ScheduleMode     string                 `json:"scheduleMode"`
	ScheduleHours    int                    `json:"scheduleHours"`
	SettingsSchema   []SettingField         `json:"settingsSchema,omitempty"`
	Settings         map[string]interface{} `json:"settings,omitempty"`
	Sources          []SourceView           `json:"sources"`
}

// SourceView is the merged per-source DTO exposed to the frontend via Wails.
type SourceView struct {
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	Description    string                 `json:"description,omitempty"`
	OutputFile     string                 `json:"outputFile"`
	SupportsUpdate bool                   `json:"supportsUpdate"`
	SupportsFull   bool                   `json:"supportsFull"`
	Enabled        bool                   `json:"enabled"`
	SettingsSchema []SettingField         `json:"settingsSchema,omitempty"`
	Settings       map[string]interface{} `json:"settings,omitempty"`
	LastRun        int64                  `json:"lastRun"`
	LastMode       string                 `json:"lastMode,omitempty"`
	LastStatus     string                 `json:"lastStatus,omitempty"`
	LastError      string                 `json:"lastError,omitempty"`
	LastItemCount  int                    `json:"lastItemCount"`
	LastDurationMs int64                  `json:"lastDurationMs"`
}

// RunProgressEvent is emitted to the frontend while a scraper source is executing.
type RunProgressEvent struct {
	Active     bool   `json:"active"`
	AddonID    string `json:"addonId,omitempty"`
	AddonName  string `json:"addonName,omitempty"`
	SourceID   string `json:"sourceId,omitempty"`
	SourceName string `json:"sourceName,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Stage      string `json:"stage,omitempty"`
	Current    int    `json:"current"`
	Total      int    `json:"total"`
	Message    string `json:"message,omitempty"`
	Error      string `json:"error,omitempty"`
}

// LogLine represents a single redacted log entry emitted by a scraper run.
type LogLine struct {
	Timestamp int64  `json:"timestamp"`
	AddonID   string `json:"addonId"`
	SourceID  string `json:"sourceId"`
	Stream    string `json:"stream"` // "stdout", "stderr", "system"
	Level     string `json:"level"`  // "info", "warn", "error"
	Message   string `json:"message"`
}

// AddonEvent represents an optional structured NDJSON event written by a scraper to stdout.
type AddonEvent struct {
	Type    string `json:"type"` // "progress", "log", "result", "error"
	Stage   string `json:"stage,omitempty"`
	Current int    `json:"current,omitempty"`
	Total   int    `json:"total,omitempty"`
	Level   string `json:"level,omitempty"`
	Message string `json:"message,omitempty"`
	Items   int    `json:"items,omitempty"`
	Output  string `json:"output,omitempty"`
}

// ConfigUpdate carries user edits to an addon's schedule, settings, and per-source flags/settings.
type ConfigUpdate struct {
	AddonID        string                            `json:"addonId"`
	ScheduleMode   string                            `json:"scheduleMode"`
	ScheduleHours  int                               `json:"scheduleHours"`
	AddonSettings  map[string]interface{}            `json:"addonSettings,omitempty"`
	SourceSettings map[string]map[string]interface{} `json:"sourceSettings,omitempty"`
	SourceEnabled  map[string]bool                   `json:"sourceEnabled,omitempty"`
}

func boolDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}
