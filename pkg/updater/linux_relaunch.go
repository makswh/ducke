package updater

import "strings"

var appImageDropVars = map[string]bool{
	"APPIMAGE":                    true,
	"APPDIR":                      true,
	"OWD":                         true,
	"ARGV0":                       true,
	"WEBKIT_EXEC_PATH":            true,
	"WEBKIT_INJECTED_BUNDLE_PATH": true,
	"GTK_PATH":                    true,
	"GDK_PIXBUF_MODULE_FILE":      true,
	"GDK_PIXBUF_MODULEDIR":        true,
	"GSETTINGS_SCHEMA_DIR":        true,
	"GIO_MODULE_DIR":              true,
	"GTK_IM_MODULE_FILE":          true,
	"GTK_DATA_PREFIX":             true,
	"QT_PLUGIN_PATH":              true,
	"PYTHONHOME":                  true,
}

var appImagePathListVars = map[string]bool{
	"LD_LIBRARY_PATH": true,
	"PATH":            true,
	"XDG_DATA_DIRS":   true,
	"GI_TYPELIB_PATH": true,
	"LD_PRELOAD":      true,
}

// cleanLinuxRelaunchEnv strips AppImage FUSE mount variables so a relaunched
// binary or updated AppImage never inherits stale /tmp/.mount_* paths.
func cleanLinuxRelaunchEnv(env []string) []string {
	var hasAppImage bool
	var appDir string
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		switch key {
		case "APPIMAGE":
			hasAppImage = true
		case "APPDIR":
			hasAppImage = true
			appDir = strings.TrimRight(val, "/")
		}
	}
	if !hasAppImage {
		out := make([]string, len(env))
		copy(out, env)
		return out
	}

	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if appImageDropVars[key] {
			continue
		}
		if appDir != "" && appImagePathListVars[key] {
			parts := strings.Split(val, ":")
			kept := make([]string, 0, len(parts))
			prefix := appDir + "/"
			for _, p := range parts {
				if p == "" {
					continue
				}
				if p == appDir || strings.HasPrefix(p, prefix) {
					continue
				}
				kept = append(kept, p)
			}
			if len(kept) == 0 {
				continue
			}
			out = append(out, key+"="+strings.Join(kept, ":"))
			continue
		}
		out = append(out, entry)
	}
	return out
}

// buildLinuxRelaunchScript returns a POSIX sh script that waits for the old PID
// to exit (releasing Wails v3's D-Bus SingleInstance lock) before exec'ing the
// updated binary directly in its own session.
func buildLinuxRelaunchScript() string {
	return `old_pid="$1"
target="$2"
log_file="$3"
i=0
while [ "$i" -lt 150 ]; do
  kill -0 "$old_pid" 2>/dev/null || break
  sleep 0.2
  i=$((i + 1))
done
sleep 0.3
if [ -n "$log_file" ]; then
  exec "$target" </dev/null >"$log_file" 2>&1
else
  exec "$target" </dev/null >/dev/null 2>&1
fi
`
}
