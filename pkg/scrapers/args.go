package scrapers

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var templateVarRegex = regexp.MustCompile(`\{\{([a-zA-Z0-9_.-]+)\}\}`)

// MergeSettings merges schema defaults, addon-level user values, and source-level overrides.
// Also returns all non-empty secret values for log redaction.
func MergeSettings(
	addonSchema, sourceSchema []SettingField,
	addonVals, sourceVals map[string]interface{},
) (merged map[string]interface{}, secretValues []string) {
	merged = make(map[string]interface{})
	secretKeys := make(map[string]struct{})

	for _, f := range addonSchema {
		if f.Default != nil {
			merged[f.Key] = f.Default
		}
		if f.Type == "secret" {
			secretKeys[f.Key] = struct{}{}
		}
	}
	for _, f := range sourceSchema {
		if f.Default != nil {
			merged[f.Key] = f.Default
		}
		if f.Type == "secret" {
			secretKeys[f.Key] = struct{}{}
		}
	}
	for k, v := range addonVals {
		if v != nil {
			merged[k] = v
		}
	}
	for k, v := range sourceVals {
		if v != nil {
			merged[k] = v
		}
	}

	seenSecrets := make(map[string]struct{})
	for k := range secretKeys {
		if val, ok := merged[k]; ok {
			s := strings.TrimSpace(stringifyConfigValue(val))
			if s != "" {
				if _, dup := seenSecrets[s]; !dup {
					seenSecrets[s] = struct{}{}
					secretValues = append(secretValues, s)
				}
			}
		}
	}
	return merged, secretValues
}

func stringifyConfigValue(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return stringifyConfigValue(float64(t))
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return t.String()
	default:
		return fmt.Sprintf("%v", t)
	}
}

func isTruthyConfigValue(v interface{}) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.TrimSpace(t) != ""
	case float64:
		return t != 0
	case float32:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case json.Number:
		f, err := t.Float64()
		return err == nil && f != 0
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", t)) != ""
	}
}

// EvaluateWhen evaluates a conditional expression for ArgTemplate blocks.
// Supported forms: "mode==update", "mode==full", "mode!=update", "mode!=full", "cfg.<key>", "!cfg.<key>".
func EvaluateWhen(expr string, mode string, cfg map[string]interface{}) bool {
	e := strings.TrimSpace(expr)
	if e == "" {
		return true
	}
	switch e {
	case "mode==update":
		return mode == "update"
	case "mode==full":
		return mode == "full"
	case "mode!=update":
		return mode != "update"
	case "mode!=full":
		return mode != "full"
	}
	if strings.HasPrefix(e, "!cfg.") {
		key := strings.TrimPrefix(e, "!cfg.")
		return !isTruthyConfigValue(cfg[key])
	}
	if strings.HasPrefix(e, "cfg.") {
		key := strings.TrimPrefix(e, "cfg.")
		return isTruthyConfigValue(cfg[key])
	}
	return false
}

func expandTemplateString(tpl string, vars map[string]string, cfg map[string]interface{}) string {
	if !strings.Contains(tpl, "{{") {
		return tpl
	}
	return templateVarRegex.ReplaceAllStringFunc(tpl, func(match string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}")
		if strings.HasPrefix(name, "cfg.") {
			key := strings.TrimPrefix(name, "cfg.")
			return stringifyConfigValue(cfg[key])
		}
		if val, ok := vars[name]; ok {
			return val
		}
		return match
	})
}

// BuildCommandArgs expands string and conditional ArgTemplate items into a final exec argv slice.
func BuildCommandArgs(templates []ArgTemplate, vars map[string]string, mode string, cfg map[string]interface{}) []string {
	out := make([]string, 0, len(templates))
	for _, tpl := range templates {
		if tpl.When == "" && len(tpl.Args) == 0 {
			out = append(out, expandTemplateString(tpl.Literal, vars, cfg))
			continue
		}
		if !EvaluateWhen(tpl.When, mode, cfg) {
			continue
		}
		for _, a := range tpl.Args {
			out = append(out, expandTemplateString(a, vars, cfg))
		}
	}
	return out
}

// BuildCommandEnv constructs the environment slice including standard DUCKE_* protocol variables.
func BuildCommandEnv(
	baseEnv []string,
	extra map[string]string,
	addonID, sourceID, mode, outputPath, dataDir, addonDir string,
	cfg map[string]interface{},
) []string {
	vars := map[string]string{
		"addon_id":  addonID,
		"source_id": sourceID,
		"mode":      mode,
		"output":    outputPath,
		"data_dir":  dataDir,
		"addon_dir": addonDir,
	}

	cfgJSON := "{}"
	if b, err := json.Marshal(cfg); err == nil && len(b) > 0 {
		cfgJSON = string(b)
	}

	env := make([]string, 0, len(baseEnv)+len(extra)+10)
	env = append(env, baseEnv...)
	for k, v := range extra {
		if strings.TrimSpace(k) == "" {
			continue
		}
		env = append(env, k+"="+expandTemplateString(v, vars, cfg))
	}
	env = append(env,
		fmt.Sprintf("DUCKE_PROTOCOL_VERSION=%d", ProtocolVersion),
		"DUCKE_ADDON_ID="+addonID,
		"DUCKE_SOURCE_ID="+sourceID,
		"DUCKE_MODE="+mode,
		"DUCKE_OUTPUT_PATH="+outputPath,
		"DUCKE_DATA_DIR="+dataDir,
		"DUCKE_ADDON_DIR="+addonDir,
		"DUCKE_CONFIG_JSON="+cfgJSON,
	)
	return env
}

// RedactSecrets masks all non-empty secret values in a log or error line.
func RedactSecrets(line string, secrets []string) string {
	if line == "" || len(secrets) == 0 {
		return line
	}
	res := line
	for _, s := range secrets {
		if s == "" {
			continue
		}
		res = strings.ReplaceAll(res, s, "***")
	}
	return res
}
