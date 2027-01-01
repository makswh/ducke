package config

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ParseFileZillaXML parses raw XML from a FileZilla 3.x configuration or export
func ParseFileZillaXML(xmlData []byte) ([]ServerConfig, error) {
	var fz FileZillaXML
	if err := xml.Unmarshal(xmlData, &fz); err != nil {
		// Try parsing if root element is different or nested under <RecentServers>
		type AltFileZillaXML struct {
			Servers []FileZillaServer `xml:"*"`
		}
		var alt AltFileZillaXML
		if err2 := xml.Unmarshal(xmlData, &alt); err2 != nil {
			return nil, fmt.Errorf("failed to parse FileZilla XML: %w", err)
		}
		fz.Servers = alt.Servers
	}

	var configs []ServerConfig
	for i, s := range fz.Servers {
		if s.Host == "" {
			continue
		}

		// Decode Base64 password if encoded or check base64 format
		plainPassword := DecodePassword(s.Pass)

		// Protocol mapping: 1 is SFTP in FileZilla, 0 is standard FTP
		protocol := "ftp"
		port := s.Port
		if s.Protocol == 1 || port == 2022 || port == 22 {
			protocol = "sftp"
			if port == 0 {
				port = 2022
			}
		} else {
			if port == 0 {
				port = 21
			}
		}

		remoteDir := CleanFileZillaRemoteDir(s.RemoteDir)

		name := s.Name
		if name == "" {
			name = fmt.Sprintf("%s (%s:%d)", s.Host, protocol, port)
		}

		configs = append(configs, ServerConfig{
			ID:        fmt.Sprintf("server_%d", i+1),
			Name:      name,
			Host:      s.Host,
			Port:      port,
			Protocol:  protocol,
			User:      s.User,
			Password:  plainPassword,
			RemoteDir: remoteDir,
			IsActive:  i == 0,
		})
	}

	if len(configs) == 0 {
		return nil, fmt.Errorf("no valid servers found in XML")
	}

	return configs, nil
}

// DecodePassword attempts base64 decode if applicable, else returns string as is
func DecodePassword(pass string) string {
	pass = strings.TrimSpace(pass)
	if pass == "" {
		return ""
	}

	// Try base64 standard decode
	decoded, err := base64.StdEncoding.DecodeString(pass)
	if err == nil && len(decoded) > 0 {
		return string(decoded)
	}

	return pass
}

// CleanFileZillaRemoteDir properly converts FileZilla's internal directory format
func CleanFileZillaRemoteDir(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/0" || raw == "0" || raw == "1 0" || raw == "0 0" {
		return "/"
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	parts := strings.Fields(raw)
	if len(parts) < 3 {
		return "/"
	}

	var segments []string
	for i := 3; i < len(parts); i += 2 {
		seg := strings.TrimSpace(parts[i])
		if seg != "" && seg != "0" {
			segments = append(segments, seg)
		}
	}

	if len(segments) == 0 {
		return "/"
	}
	return "/" + strings.Join(segments, "/")
}

// GetDefaultDownloadPath resolves the optimal game storage directory for the target platform
func GetDefaultDownloadPath() string {
	if runtime.GOOS == "windows" {
		return "C:\\Ducke"
	}

	// 1. Check if SteamOS / Steam Deck MicroSD card is mounted
	microSDs := []string{
		"/run/media/mmcblk0p1",
		"/run/media/deck",
		"/media/mmcblk0p1",
		"/run/host/run/media/mmcblk0p1",
		"/var/run/host/run/media/mmcblk0p1",
	}
	for _, p := range microSDs {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			if p == "/run/media/deck" {
				if entries, rErr := os.ReadDir(p); rErr == nil {
					for _, e := range entries {
						if e.IsDir() {
							return filepath.Join(p, e.Name(), "Games", "Ducke")
						}
					}
				}
			} else {
				return filepath.Join(p, "Games", "Ducke")
			}
		}
	}

	// 2. Standard SteamOS / Linux Games directory (Lutris, Heroic, Steam convention)
	home := os.Getenv("HOME")
	if home == "" {
		if userHome, err := os.UserHomeDir(); err == nil {
			home = userHome
		}
	}
	if home == "" && IsSteamDeckEnvironment() {
		home = "/home/deck"
	}
	if home != "" {
		return filepath.Join(home, "Games", "Ducke")
	}

	return "/home/deck/Games/Ducke"
}

// IsSteamDeckEnvironment detects if running on Steam Deck / SteamOS (direct or containerized)
func IsSteamDeckEnvironment() bool {
	// 1. Check direct and Flatpak host os-release
	osReleasePaths := []string{
		"/etc/os-release",
		"/run/host/etc/os-release",
		"/var/run/host/etc/os-release",
	}
	for _, p := range osReleasePaths {
		if data, err := os.ReadFile(p); err == nil {
			content := strings.ToLower(string(data))
			if strings.Contains(content, "steamos") || strings.Contains(content, "valve") {
				return true
			}
		}
	}

	// 2. Check environment variables
	if os.Getenv("SteamDeck") == "1" || os.Getenv("STEAM_DECK") == "1" {
		return true
	}

	// 3. Check DMI product name (Jupiter = LCD Deck, Galileo = OLED Deck)
	dmiPaths := []string{
		"/sys/devices/virtual/dmi/id/product_name",
		"/run/host/sys/devices/virtual/dmi/id/product_name",
		"/var/run/host/sys/devices/virtual/dmi/id/product_name",
	}
	for _, p := range dmiPaths {
		if data, err := os.ReadFile(p); err == nil {
			prod := strings.ToLower(string(data))
			if strings.Contains(prod, "jupiter") || strings.Contains(prod, "galileo") {
				return true
			}
		}
	}

	// 4. Check user "deck" or /home/deck
	if fi, err := os.Stat("/home/deck"); err == nil && fi.IsDir() {
		return true
	}

	return false
}
