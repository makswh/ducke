package downloader

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ExtractProgress describes live archive extraction progress for UI telemetry.
type ExtractProgress struct {
	Percent        float64
	BytesExtracted int64
	TotalBytes     int64
	CurrentFile    string
	FileIndex      int
	TotalFiles     int
}

var (
	extractPercentRe  = regexp.MustCompile(`\b(\d{1,3})%`)
	archiveVolumeExtR = regexp.MustCompile(`^\.(?:\d{3}|r\d{2}|z\d{2})$`)
)

// isPathWithinDir reports whether targetPath resolves inside baseDir without traversal
// (including sibling prefix bypasses such as ../destEvil/file).
func isPathWithinDir(baseDir, targetPath string) bool {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func isSupportedArchive(filePath string) bool {
	base := strings.ToLower(filepath.Base(filePath))
	ext := strings.ToLower(filepath.Ext(filePath))
	return ext == ".zip" || ext == ".rar" || ext == ".7z" || ext == ".001" ||
		strings.Contains(base, ".part1.rar") ||
		strings.Contains(base, ".part01.rar") ||
		strings.Contains(base, ".part001.rar")
}

func isArchiveOrVolumeFile(filePath string) bool {
	if isSupportedArchive(filePath) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	return archiveVolumeExtR.MatchString(ext)
}

// selectPrimaryArchive picks the starting archive file from a list of downloaded files.
// Multi-part RAR first volumes take priority over other archive entries.
func selectPrimaryArchive(paths []string) string {
	for _, p := range paths {
		lower := strings.ToLower(filepath.Base(p))
		if strings.Contains(lower, ".part1.rar") || strings.Contains(lower, ".part01.rar") || strings.Contains(lower, ".part001.rar") {
			return p
		}
	}
	for _, p := range paths {
		if isSupportedArchive(p) {
			return p
		}
	}
	return ""
}

// findExtractableArchiveInPath detects whether localPath is a standalone archive or a directory
// containing ONLY archive/volume files (so normal installed game directories are never touched).
func findExtractableArchiveInPath(localPath string) (archivePath string, destDir string) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", ""
	}
	if !info.IsDir() {
		if !isSupportedArchive(localPath) {
			return "", ""
		}
		base := filepath.Base(localPath)
		ext := filepath.Ext(base)
		if ext != "" && len(base) > len(ext) {
			return localPath, filepath.Join(filepath.Dir(localPath), strings.TrimSuffix(base, ext))
		}
		return localPath, filepath.Dir(localPath)
	}

	entries, err := os.ReadDir(localPath)
	if err != nil || len(entries) == 0 {
		return "", ""
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			return "", ""
		}
		full := filepath.Join(localPath, e.Name())
		if !isArchiveOrVolumeFile(full) {
			return "", ""
		}
		files = append(files, full)
	}
	primary := selectPrimaryArchive(files)
	if primary == "" {
		return "", ""
	}
	return primary, localPath
}

// ExtractArchive attempts to extract a downloaded archive (.zip, .rar, .7z).
func ExtractArchive(firstFilePath string, destDir string) error {
	return ExtractArchiveWithProgress(context.Background(), firstFilePath, destDir, nil)
}

// ExtractArchiveWithProgress extracts a downloaded archive while reporting live progress via onProgress.
func ExtractArchiveWithProgress(ctx context.Context, firstFilePath string, destDir string, onProgress func(ExtractProgress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ext := strings.ToLower(filepath.Ext(firstFilePath))
	log.Printf("[Extractor] Starting extraction for %s into %s", firstFilePath, destDir)

	if ext == ".zip" {
		return extractZipWithProgress(ctx, firstFilePath, destDir, onProgress)
	}
	if isSupportedArchive(firstFilePath) {
		return extractExternalArchiveWithProgress(ctx, firstFilePath, destDir, onProgress)
	}
	return fmt.Errorf("unsupported archive format for %s", firstFilePath)
}

func extractZipWithProgress(ctx context.Context, zipPath string, destDir string, onProgress func(ExtractProgress)) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("failed to open zip: %w", err)
	}
	defer r.Close()

	var totalFiles int
	var totalBytes int64
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		targetPath := filepath.Join(destDir, f.Name)
		if !isPathWithinDir(destDir, targetPath) {
			continue
		}
		totalFiles++
		totalBytes += int64(f.UncompressedSize64)
	}

	bufPtr := GetChunkBuffer()
	defer PutChunkBuffer(bufPtr)
	buf := *bufPtr

	var extractedBytes int64
	var fileIndex int
	lastEmit := time.Time{}

	emit := func(currentFile string, force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if !force && !lastEmit.IsZero() && now.Sub(lastEmit) < 100*time.Millisecond {
			return
		}
		lastEmit = now
		pct := 0.0
		if totalBytes > 0 {
			pct = (float64(extractedBytes) / float64(totalBytes)) * 100
		} else if totalFiles > 0 {
			pct = (float64(fileIndex) / float64(totalFiles)) * 100
		}
		if pct > 100 {
			pct = 100
		}
		onProgress(ExtractProgress{
			Percent:        pct,
			BytesExtracted: extractedBytes,
			TotalBytes:     totalBytes,
			CurrentFile:    currentFile,
			FileIndex:      fileIndex,
			TotalFiles:     totalFiles,
		})
	}

	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		targetPath := filepath.Join(destDir, f.Name)
		// Guard against ZipSlip vulnerability (including sibling directory prefix bypasses)
		if !isPathWithinDir(destDir, targetPath) {
			continue
		}

		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(targetPath, f.Mode())
			continue
		}

		fileIndex++
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}

		outFile, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			_ = outFile.Close()
			return err
		}

		currentName := filepath.Base(f.Name)
		emit(currentName, true)

		var copyErr error
		for {
			if err := ctx.Err(); err != nil {
				copyErr = err
				break
			}
			n, readErr := rc.Read(buf)
			if n > 0 {
				if _, wErr := outFile.Write(buf[:n]); wErr != nil {
					copyErr = wErr
					break
				}
				extractedBytes += int64(n)
				emit(currentName, false)
			}
			if readErr != nil {
				if readErr != io.EOF {
					copyErr = readErr
				}
				break
			}
		}

		closeErr := outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}

	if onProgress != nil {
		onProgress(ExtractProgress{
			Percent:        100,
			BytesExtracted: totalBytes,
			TotalBytes:     totalBytes,
			CurrentFile:    filepath.Base(zipPath),
			FileIndex:      totalFiles,
			TotalFiles:     totalFiles,
		})
	}
	return nil
}

// findExtractorBinary searches for 7z or unrar executable and returns (path, kind).
func findExtractorBinary() (string, string) {
	candidates := []struct {
		name string
		kind string
	}{
		{"7z", "7z"},
		{"7za", "7z"},
		{"unrar", "unrar"},
		{"rar", "unrar"},
	}
	for _, c := range candidates {
		if path, err := exec.LookPath(c.name); err == nil {
			return path, c.kind
		}
	}

	if runtime.GOOS == "windows" {
		winCandidates := []struct {
			path string
			kind string
		}{
			{`C:\Program Files\7-Zip\7z.exe`, "7z"},
			{`C:\Program Files (x86)\7-Zip\7z.exe`, "7z"},
			{`C:\Program Files\WinRAR\UnRAR.exe`, "unrar"},
			{`C:\Program Files\WinRAR\WinRAR.exe`, "winrar"},
		}
		for _, wc := range winCandidates {
			if _, err := os.Stat(wc.path); err == nil {
				return wc.path, wc.kind
			}
		}
	}

	return "", ""
}

func buildExtractorArgs(kind, archivePath, destDir string) []string {
	destWithSep := destDir
	if !strings.HasSuffix(destWithSep, string(filepath.Separator)) {
		destWithSep += string(filepath.Separator)
	}
	switch kind {
	case "unrar":
		return []string{"x", "-y", "-o+", archivePath, destWithSep}
	case "winrar":
		return []string{"x", "-ibck", "-y", "-o+", archivePath, destWithSep}
	default: // 7z
		return []string{"x", "-y", "-bsp1", fmt.Sprintf("-o%s", destDir), archivePath}
	}
}

func scanCRLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func parseExternalExtractLine(line string) (pct float64, hasPct bool, filename string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return 0, false, ""
	}
	if m := extractPercentRe.FindStringSubmatch(trimmed); len(m) >= 2 {
		if v, err := strconv.Atoi(m[1]); err == nil {
			if v < 0 {
				v = 0
			} else if v > 100 {
				v = 100
			}
			pct = float64(v)
			hasPct = true
		}
	}
	// 7-Zip progress line format: " 42% - path/to/file.bin" or " 42% 12 - path/to/file.bin"
	if idx := strings.Index(trimmed, " - "); idx >= 0 && idx+3 < len(trimmed) {
		cand := strings.TrimSpace(trimmed[idx+3:])
		if cand != "" {
			filename = filepath.Base(cand)
		}
	} else if strings.HasPrefix(trimmed, "Extracting  ") {
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Extracting  "))
		// Strip trailing percentage / OK tokens from UnRAR output
		if m := extractPercentRe.FindStringIndex(rest); m != nil {
			rest = strings.TrimSpace(rest[:m[0]])
		}
		rest = strings.TrimSpace(strings.TrimSuffix(rest, "OK"))
		if rest != "" {
			filename = filepath.Base(rest)
		}
	}
	return pct, hasPct, filename
}

func extractExternalArchiveWithProgress(ctx context.Context, archivePath string, destDir string, onProgress func(ExtractProgress)) error {
	bin, kind := findExtractorBinary()
	if bin == "" {
		log.Printf("[Extractor] No 7-Zip or UnRAR binary found on system. Archive left as is: %s", archivePath)
		return nil
	}

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}

	// Wait for file handle release (prevent Windows sharing violation with AV scanners / disk flushes)
	for attempt := 0; attempt < 10; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, err := os.OpenFile(archivePath, os.O_RDONLY, 0)
		if err == nil {
			_ = f.Close()
			break
		}
		if !sleepWithContext(ctx, 300*time.Millisecond) {
			return ctx.Err()
		}
	}

	args := buildExtractorArgs(kind, archivePath, destDir)

	var lastOutput string
	var lastErr error
	for retry := 1; retry <= 3; retry++ {
		cmd := exec.CommandContext(ctx, bin, args...)
		stdout, pipeErr := cmd.StdoutPipe()
		if pipeErr != nil {
			return pipeErr
		}
		cmd.Stderr = cmd.Stdout

		if err := cmd.Start(); err != nil {
			return fmt.Errorf("failed to start extractor (%s): %w", bin, err)
		}

		var outBuf strings.Builder
		var lastPct float64
		currentFile := filepath.Base(archivePath)
		lastEmit := time.Time{}

		scanner := bufio.NewScanner(stdout)
		scanner.Split(scanCRLF)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if outBuf.Len() < 8192 {
				outBuf.WriteString(line)
				outBuf.WriteByte('\n')
			}
			pct, hasPct, fname := parseExternalExtractLine(line)
			if fname != "" {
				currentFile = fname
			}
			if hasPct {
				lastPct = pct
			}
			if onProgress != nil && (hasPct || fname != "") {
				now := time.Now()
				if lastEmit.IsZero() || now.Sub(lastEmit) >= 120*time.Millisecond || lastPct >= 100 {
					lastEmit = now
					onProgress(ExtractProgress{
						Percent:     lastPct,
						CurrentFile: currentFile,
					})
				}
			}
		}

		lastErr = cmd.Wait()
		lastOutput = outBuf.String()
		if lastErr == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lowerOut := strings.ToLower(lastOutput)
		if strings.Contains(lastOutput, "занят другим процессом") ||
			strings.Contains(lowerOut, "used by another process") ||
			strings.Contains(lowerOut, "sharing violation") {
			log.Printf("[Extractor] Archive %s temporarily locked by another process (attempt %d/3), retrying...", archivePath, retry)
			if !sleepWithContext(ctx, 1*time.Second) {
				return ctx.Err()
			}
			continue
		}
		break
	}

	if lastErr != nil {
		log.Printf("[Extractor] Extraction command (%s) returned error: %v, output: %s", bin, lastErr, lastOutput)
		return fmt.Errorf("archive extraction failed: %w", lastErr)
	}

	if onProgress != nil {
		onProgress(ExtractProgress{
			Percent:     100,
			CurrentFile: filepath.Base(archivePath),
		})
	}
	log.Printf("[Extractor] Successfully extracted %s", archivePath)
	return nil
}
