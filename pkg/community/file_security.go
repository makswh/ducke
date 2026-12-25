package community

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FileRiskLevel classifies the security risk of a chat file attachment.
type FileRiskLevel string

const (
	FileRiskSafe    FileRiskLevel = "safe"
	FileRiskWarning FileRiskLevel = "warning"
	FileRiskBlocked FileRiskLevel = "blocked"
)

const (
	// MaxImageDimension caps width/height of accepted raster images to prevent decompression bombs.
	MaxImageDimension = 8192
	// MaxImagePixels caps total pixel count (width * height) of accepted raster images.
	MaxImagePixels = 32_000_000
	// fileInspectHeaderBytes is how many leading bytes are inspected for MIME and magic-byte spoofing.
	fileInspectHeaderBytes = 4096
	// maxChatFilenameRunes caps sanitized filenames while keeping the extension intact.
	maxChatFilenameRunes = 180
)

// FileInspection summarizes security validation results for a local or remote chat file.
type FileInspection struct {
	OriginalName string        `json:"originalName"`
	SafeName     string        `json:"safeName"`
	Extension    string        `json:"extension"`
	Size         int64         `json:"size"`
	DetectedMime string        `json:"detectedMime"`
	RiskLevel    FileRiskLevel `json:"riskLevel"`
	RiskReason   string        `json:"riskReason,omitempty"`
	Warnings     []string      `json:"warnings,omitempty"`
	CanSend      bool          `json:"canSend"`
}

var blockedExtensions = map[string]string{
	".bat":         "командный сценарий Windows (.bat)",
	".cmd":         "командный сценарий Windows (.cmd)",
	".ps1":         "скрипт PowerShell (.ps1)",
	".psm1":        "модуль PowerShell (.psm1)",
	".psd1":        "манифест PowerShell (.psd1)",
	".vbs":         "скрипт VBScript (.vbs)",
	".vbe":         "зашифрованный скрипт VBScript (.vbe)",
	".vb":          "скрипт Visual Basic (.vb)",
	".vba":         "скрипт VBA (.vba)",
	".js":          "скрипт JavaScript (.js)",
	".jse":         "зашифрованный скрипт JScript (.jse)",
	".wsf":         "файл сценария Windows (.wsf)",
	".wsh":         "конфигурация Windows Script Host (.wsh)",
	".lnk":         "ярлык Windows (.lnk)",
	".url":         "интернет-ярлык (.url)",
	".scr":         "исполняемая заставка Windows (.scr)",
	".pif":         "файл программной информации (.pif)",
	".com":         "исполняемый файл DOS/Windows (.com)",
	".hta":         "HTML-приложение Windows (.hta)",
	".cpl":         "элемент панели управления (.cpl)",
	".msc":         "консоль управления MMC (.msc)",
	".reg":         "файл реестра Windows (.reg)",
	".inf":         "установочный файл драйвера/системы (.inf)",
	".scf":         "команда оболочки Windows (.scf)",
	".gadget":      "гаджет Windows (.gadget)",
	".msh":         "скрипт Monad Shell (.msh)",
	".msh1":        "скрипт Monad Shell (.msh1)",
	".msh2":        "скрипт Monad Shell (.msh2)",
	".mshxml":      "конфигурация Monad Shell (.mshxml)",
	".application": "ClickOnce-установщик (.application)",
	".desktop":     "ярлык Linux (.desktop)",
	".command":     "командный сценарий macOS (.command)",
	".action":      "действие Automator (.action)",
	".workflow":    "процесс Automator (.workflow)",
	".chm":         "скомпилированная справка Windows (.chm)",
	".jar":         "исполняемый архив Java (.jar)",
	".jnlp":        "файл запуска Java Web Start (.jnlp)",
}

var warningExecutableExtensions = map[string]string{
	".exe":      "Исполняемый файл Windows (.exe) — запускайте только если полностью доверяете отправителю",
	".msi":      "Установщик Windows (.msi) — может вносить системные изменения",
	".msix":     "Пакет приложения Windows (.msix)",
	".dll":      "Системная библиотека (.dll) — может содержать произвольный код",
	".sys":      "Системный драйвер (.sys)",
	".ocx":      "Элемент ActiveX (.ocx)",
	".apk":      "Установочный пакет Android (.apk)",
	".dmg":      "Образ диска macOS (.dmg)",
	".pkg":      "Установщик macOS (.pkg)",
	".deb":      "Пакет Linux (.deb)",
	".rpm":      "Пакет Linux (.rpm)",
	".appimage": "Исполняемый образ Linux (.appimage)",
	".so":       "Разделяемая библиотека Linux (.so)",
	".dylib":    "Динамическая библиотека macOS (.dylib)",
	".bin":      "Двоичный исполняемый файл (.bin)",
	".run":      "Самораспаковывающийся установщик (.run)",
	".sh":       "Сценарий оболочки (.sh) — может выполнять команды в системе",
}

var warningArchiveExtensions = map[string]string{
	".zip":  "Архив (.zip) — внутри могут находиться исполняемые файлы, проверьте содержимое перед запуском",
	".rar":  "Архив (.rar) — проверьте содержимое перед запуском",
	".7z":   "Архив (.7z) — проверьте содержимое перед запуском",
	".tar":  "Архив (.tar) — проверьте содержимое перед запуском",
	".gz":   "Сжатый архив (.gz) — проверьте содержимое перед запуском",
	".tgz":  "Сжатый архив (.tgz) — проверьте содержимое перед запуском",
	".bz2":  "Сжатый архив (.bz2) — проверьте содержимое перед запуском",
	".xz":   "Сжатый архив (.xz) — проверьте содержимое перед запуском",
	".zst":  "Сжатый архив (.zst) — проверьте содержимое перед запуском",
	".iso":  "Образ диска (.iso) — проверяйте содержимое после монтирования",
	".img":  "Образ диска (.img) — проверяйте содержимое после монтирования",
	".vhd":  "Виртуальный диск (.vhd)",
	".vhdx": "Виртуальный диск (.vhdx)",
	".cab":  "Архив Cabinet (.cab)",
}

var warningMacroExtensions = map[string]string{
	".docm": "Документ Word с макросами (.docm) — не включайте макросы без полной уверенности",
	".xlsm": "Таблица Excel с макросами (.xlsm) — не включайте макросы без полной уверенности",
	".pptm": "Презентация PowerPoint с макросами (.pptm) — не включайте макросы без полной уверенности",
	".dotm": "Шаблон Word с макросами (.dotm)",
	".xltm": "Шаблон Excel с макросами (.xltm)",
}

var benignLeadingExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".bmp": true,
	".pdf": true, ".txt": true, ".md": true, ".doc": true, ".docx": true,
	".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".mp3": true, ".wav": true, ".flac": true, ".ogg": true,
	".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".webm": true,
	".sav": true, ".cfg": true, ".ini": true, ".json": true, ".xml": true, ".csv": true,
}

var doubleExtDangerousFinal = map[string]bool{
	".exe": true, ".msi": true, ".msix": true, ".dll": true, ".scr": true,
	".bat": true, ".cmd": true, ".ps1": true, ".vbs": true, ".vbe": true,
	".js": true, ".jse": true, ".lnk": true, ".url": true, ".com": true,
	".pif": true, ".hta": true, ".cpl": true, ".reg": true, ".jar": true,
	".sh": true, ".appimage": true, ".run": true, ".sys": true, ".ocx": true,
}

var peAllowedExtensions = map[string]bool{
	".exe": true, ".dll": true, ".sys": true, ".ocx": true,
	".efi": true, ".drv": true, ".mui": true, ".pyd": true,
}

var elfMachOAllowedExtensions = map[string]bool{
	".so": true, ".dylib": true, ".elf": true, ".bin": true,
	".run": true, ".appimage": true, ".pkg": true, ".deb": true, ".rpm": true, "": true,
}

var shebangAllowedExtensions = map[string]bool{
	".sh": true, ".py": true, ".rb": true, ".pl": true, ".run": true,
}

func isSpoofControlRune(r rune) bool {
	if r < 0x20 || r == 0x7F {
		return true
	}
	switch {
	case r >= 0x202A && r <= 0x202E: // LRE, RLE, PDF, LRO, RLO
		return true
	case r >= 0x2066 && r <= 0x2069: // LRI, RLI, FSI, PDI
		return true
	case r == 0x200E || r == 0x200F || r == 0x061C || r == 0xFEFF:
		return true
	}
	return false
}

// SanitizeChatFilename removes path components, control chars, BiDi/RTL overrides,
// Windows forbidden chars, trailing dots/spaces, and reserved Windows device names.
func SanitizeChatFilename(raw string) string {
	normalized := strings.ReplaceAll(raw, "\\", "/")
	// Strip control and BiDi override runes before taking base name so separators can't hide.
	var clean strings.Builder
	clean.Grow(len(normalized))
	for _, r := range normalized {
		if isSpoofControlRune(r) || r == 0 {
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		clean.WriteRune(r)
	}
	base := path.Base(strings.TrimSpace(clean.String()))
	if base == "" || base == "." || base == "/" || base == ".." {
		return "file"
	}

	var out strings.Builder
	out.Grow(len(base))
	for _, r := range base {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			out.WriteByte('_')
		default:
			out.WriteRune(r)
		}
	}

	name := strings.TrimSpace(out.String())
	name = strings.TrimRight(name, ". ")
	if name == "" || name == "." || name == ".." {
		return "file"
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	stemTrimmed := strings.TrimRight(stem, ". ")
	if windowsReservedNames[strings.ToUpper(stemTrimmed)] {
		name = "_" + name
	}

	if utf8.RuneCountInString(name) > maxChatFilenameRunes {
		extRunes := []rune(ext)
		if len(extRunes) > 32 {
			extRunes = extRunes[:32]
		}
		stemLimit := maxChatFilenameRunes - len(extRunes)
		if stemLimit < 1 {
			stemLimit = 1
		}
		stemRunes := []rune(strings.TrimSuffix(name, ext))
		if len(stemRunes) > stemLimit {
			stemRunes = stemRunes[:stemLimit]
		}
		name = strings.TrimRight(string(stemRunes), ". ") + string(extRunes)
		if name == "" {
			return "file"
		}
	}
	return name
}

// ClassifyChatFilename evaluates risk level strictly from sanitized filename and extensions.
func ClassifyChatFilename(rawName string) (safeName, ext string, risk FileRiskLevel, reason string) {
	safeName = SanitizeChatFilename(rawName)
	ext = strings.ToLower(filepath.Ext(safeName))

	// 1. Check hard-blocked extensions immediately.
	if desc, blocked := blockedExtensions[ext]; blocked {
		return safeName, ext, FileRiskBlocked, "Заблокированный тип файла: " + desc
	}

	// 2. Check double-extension deception (e.g. photo.jpg.exe, readme.txt.msi).
	stem := strings.TrimSuffix(safeName, filepath.Ext(safeName))
	if doubleExtDangerousFinal[ext] && strings.Contains(stem, ".") {
		prevExt := strings.ToLower(filepath.Ext(stem))
		if benignLeadingExtensions[prevExt] {
			return safeName, ext, FileRiskBlocked, "Обнаружена маскировка двойным расширением (" + prevExt + ext + ")"
		}
	}

	// 3. Check warning-tier extensions requiring explicit confirmation before download.
	if desc, warn := warningExecutableExtensions[ext]; warn {
		return safeName, ext, FileRiskWarning, desc
	}
	if desc, warn := warningMacroExtensions[ext]; warn {
		return safeName, ext, FileRiskWarning, desc
	}
	if desc, warn := warningArchiveExtensions[ext]; warn {
		return safeName, ext, FileRiskWarning, desc
	}

	return safeName, ext, FileRiskSafe, ""
}

func isMachOMagic(h []byte) bool {
	if len(h) < 4 {
		return false
	}
	b0, b1, b2, b3 := h[0], h[1], h[2], h[3]
	if (b0 == 0xFE && b1 == 0xED && b2 == 0xFA && (b3 == 0xCE || b3 == 0xCF)) ||
		((b0 == 0xCE || b0 == 0xCF) && b1 == 0xFA && b2 == 0xED && b3 == 0xFE) {
		return true
	}
	// Fat Mach-O / Java class share 0xCAFEBABE; only flag if not .class/.jar (already blocked for .jar).
	if b0 == 0xCA && b1 == 0xFE && b2 == 0xBA && b3 == 0xBE {
		return true
	}
	return false
}

func isWindowsLNKMagic(h []byte) bool {
	lnkHeader := []byte{0x4C, 0x00, 0x00, 0x00, 0x01, 0x14, 0x02, 0x00}
	return len(h) >= len(lnkHeader) && bytes.Equal(h[:len(lnkHeader)], lnkHeader)
}

// InspectMagicBytes detects executable/shortcut content masquerading under a mismatched extension.
func InspectMagicBytes(fileName string, header []byte) (FileRiskLevel, string) {
	if len(header) < 2 {
		return FileRiskSafe, ""
	}
	safeName := SanitizeChatFilename(fileName)
	ext := strings.ToLower(filepath.Ext(safeName))

	if isWindowsLNKMagic(header) {
		return FileRiskBlocked, "Содержимое файла является ярлыком Windows (.lnk), не соответствует расширению"
	}
	if header[0] == 'M' && header[1] == 'Z' {
		if !peAllowedExtensions[ext] {
			return FileRiskBlocked, "Содержимое файла не соответствует расширению (обнаружен исполняемый файл Windows PE/MZ)"
		}
		return FileRiskWarning, "Исполняемый файл Windows (PE/MZ)"
	}
	if len(header) >= 4 && header[0] == 0x7F && header[1] == 'E' && header[2] == 'L' && header[3] == 'F' {
		if !elfMachOAllowedExtensions[ext] {
			return FileRiskBlocked, "Содержимое файла не соответствует расширению (обнаружен исполняемый файл ELF)"
		}
		return FileRiskWarning, "Исполняемый файл Linux (ELF)"
	}
	if isMachOMagic(header) {
		if !elfMachOAllowedExtensions[ext] {
			return FileRiskBlocked, "Содержимое файла не соответствует расширению (обнаружен исполняемый файл Mach-O)"
		}
		return FileRiskWarning, "Исполняемый файл macOS (Mach-O)"
	}
	if header[0] == '#' && header[1] == '!' {
		if !shebangAllowedExtensions[ext] {
			return FileRiskBlocked, "Содержимое файла не соответствует расширению (обнаружен исполняемый скрипт)"
		}
		return FileRiskWarning, "Исполняемый сценарий (#!)"
	}
	return FileRiskSafe, ""
}

// InspectLocalFile validates a local file for safe chat sending without reading it fully into RAM.
func InspectLocalFile(filePath string) (FileInspection, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return FileInspection{}, err
	}
	if info.IsDir() {
		return FileInspection{}, errors.New("нельзя отправить папку как файл — используйте вкладку «Каталог»")
	}
	if !info.Mode().IsRegular() {
		return FileInspection{}, errors.New("можно отправлять только обычные файлы")
	}
	if info.Size() <= 0 {
		return FileInspection{}, errors.New("нельзя отправить пустой файл")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return FileInspection{}, err
	}
	defer f.Close()

	header := make([]byte, fileInspectHeaderBytes)
	n, err := io.ReadFull(f, header)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return FileInspection{}, err
	}
	header = header[:n]

	origName := filepath.Base(filePath)
	safeName, ext, risk, reason := ClassifyChatFilename(origName)
	magicRisk, magicReason := InspectMagicBytes(safeName, header)

	var warnings []string
	if risk == FileRiskWarning && reason != "" {
		warnings = append(warnings, reason)
	}
	if magicRisk == FileRiskBlocked {
		risk = FileRiskBlocked
		reason = magicReason
		warnings = nil
	} else if magicRisk == FileRiskWarning && risk == FileRiskSafe {
		risk = FileRiskWarning
		reason = magicReason
		warnings = append(warnings, magicReason)
	}

	detectedMime := http.DetectContentType(header)
	if detectedMime == "" {
		detectedMime = "application/octet-stream"
	}

	return FileInspection{
		OriginalName: origName,
		SafeName:     safeName,
		Extension:    ext,
		Size:         info.Size(),
		DetectedMime: detectedMime,
		RiskLevel:    risk,
		RiskReason:   reason,
		Warnings:     warnings,
		CanSend:      risk != FileRiskBlocked,
	}, nil
}

// ReadFileBounded reads up to maxBytes of a regular file without loading arbitrarily large files into RAM.
func ReadFileBounded(filePath string, maxBytes int) ([]byte, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return nil, errors.New("выбранный путь не является обычным файлом")
	}
	if info.Size() == 0 {
		return nil, errors.New("пустой файл")
	}
	if info.Size() > int64(maxBytes) {
		return nil, fmt.Errorf("файл превышает лимит (%d КБ)", maxBytes/1024)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("пустой файл")
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("файл превышает лимит (%d КБ)", maxBytes/1024)
	}
	return data, nil
}

// parseWebPDimensions parses VP8, VP8L, and VP8X chunk headers to obtain WebP dimensions safely.
func parseWebPDimensions(data []byte) (int, int, error) {
	if len(data) < 20 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, errors.New("некорректный WebP")
	}
	chunkType := string(data[12:16])
	switch chunkType {
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, errors.New("обрезанный заголовок VP8X")
		}
		w := 1 + int(data[24]) + int(data[25])<<8 + int(data[26])<<16
		h := 1 + int(data[27]) + int(data[28])<<8 + int(data[29])<<16
		return w, h, nil
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2F {
			return 0, 0, errors.New("некорректный заголовок VP8L")
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3FFF) + 1
		h := int((bits>>14)&0x3FFF) + 1
		return w, h, nil
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9D || data[24] != 0x01 || data[25] != 0x2A {
			return 0, 0, errors.New("некорректный заголовок VP8")
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3FFF)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3FFF)
		return w, h, nil
	}
	return 0, 0, errors.New("неподдерживаемый подформат WebP")
}

// ValidateSafeImageBytes strictly allows safe raster images (PNG, JPEG, GIF, WebP)
// and rejects image decompression bombs based on header dimensions.
func ValidateSafeImageBytes(data []byte) (string, error) {
	if len(data) < 8 {
		return "", errors.New("файл не является изображением")
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", fmt.Errorf("неподдерживаемый или небезопасный тип изображения (%s)", mime)
	}

	var w, h int
	var err error
	if mime == "image/webp" {
		w, h, err = parseWebPDimensions(data)
	} else {
		var cfg image.Config
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
		w, h = cfg.Width, cfg.Height
	}
	if err != nil {
		return "", fmt.Errorf("повреждённый заголовок изображения: %w", err)
	}
	if w <= 0 || h <= 0 || w > MaxImageDimension || h > MaxImageDimension || int64(w)*int64(h) > MaxImagePixels {
		return "", fmt.Errorf("недопустимые размеры изображения (%dx%d)", w, h)
	}
	return mime, nil
}

// stripJPEGMetadata removes APP1..APP15 (EXIF/GPS/XMP/IPTC/ICC) and COM segments without re-encoding.
func stripJPEGMetadata(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, 0xFF, 0xD8)
	i := 2
	for i < len(data) {
		if data[i] != 0xFF {
			return data
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		// SOS (Start of Scan) or EOI: copy rest of stream verbatim
		if marker == 0xDA || marker == 0xD9 {
			out = append(out, 0xFF, marker)
			out = append(out, data[i:]...)
			return out
		}
		// Standalone markers without length
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			out = append(out, 0xFF, marker)
			continue
		}
		if i+2 > len(data) {
			return data
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			return data
		}
		// Drop APP1..APP15 (EXIF/GPS/XMP/IPTC) and COM (comment), keep APP0 (JFIF) and all decoding segments.
		if (marker >= 0xE1 && marker <= 0xEF) || marker == 0xFE {
			i += segLen
			continue
		}
		out = append(out, 0xFF, marker)
		out = append(out, data[i:i+segLen]...)
		i += segLen
	}
	return out
}

// stripPNGMetadata removes ancillary metadata chunks (eXIf, tEXt, zTXt, iTXt, tIME) losslessly.
func stripPNGMetadata(data []byte) []byte {
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
	if len(data) < 8 || !bytes.Equal(data[:8], pngSig) {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, pngSig...)
	i := 8
	for i+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[i : i+4]))
		chunkType := string(data[i+4 : i+8])
		total := 12 + length
		if length < 0 || i+total > len(data) {
			return data
		}
		switch chunkType {
		case "eXIf", "tEXt", "zTXt", "iTXt", "tIME":
			// Drop metadata chunks (GPS, software tags, comments, timestamps)
		default:
			out = append(out, data[i:i+total]...)
		}
		i += total
		if chunkType == "IEND" {
			break
		}
	}
	return out
}

// stripWebPMetadata removes EXIF and XMP RIFF chunks and clears corresponding VP8X flags.
func stripWebPMetadata(data []byte) []byte {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return data
	}
	out := make([]byte, 12, len(data))
	copy(out[:12], data[:12])
	i := 12
	for i+8 <= len(data) {
		chunkID := string(data[i : i+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		padded := chunkSize
		if padded%2 == 1 {
			padded++
		}
		total := 8 + padded
		if chunkSize < 0 || i+total > len(data) {
			return data
		}
		if chunkID == "EXIF" || chunkID == "XMP " {
			i += total
			continue
		}
		chunkCopy := make([]byte, total)
		copy(chunkCopy, data[i:i+total])
		if chunkID == "VP8X" && len(chunkCopy) >= 12 {
			// Clear EXIF (bit 3 = 0x08) and XMP (bit 2 = 0x04) metadata flags in VP8X header.
			chunkCopy[8] &^= 0x08 | 0x04
		}
		out = append(out, chunkCopy...)
		i += total
	}
	if len(out) >= 12 {
		binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	}
	return out
}

// SanitizeImageForSend validates raster image bytes and strips EXIF/GPS/XMP/IPTC metadata losslessly.
func SanitizeImageForSend(data []byte) ([]byte, string, error) {
	mime, err := ValidateSafeImageBytes(data)
	if err != nil {
		return nil, "", err
	}
	var cleaned []byte
	switch mime {
	case "image/jpeg":
		cleaned = stripJPEGMetadata(data)
	case "image/png":
		cleaned = stripPNGMetadata(data)
	case "image/webp":
		cleaned = stripWebPMetadata(data)
	default:
		cleaned = data
	}
	if cleanedMime, err := ValidateSafeImageBytes(cleaned); err == nil {
		return cleaned, cleanedMime, nil
	}
	return data, mime, nil
}
