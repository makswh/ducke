package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type LogEntry struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`  // "INFO", "WARN", "ERROR", "DEBUG"
	Source    string `json:"source"` // e.g. "Steam", "Downloader", "Remote", "System", "Frontend"
	Message   string `json:"message"`
}

type Logger struct {
	mu          sync.RWMutex
	entries     []LogEntry
	maxEntries  int
	enabled     atomic.Bool
	nextID      atomic.Int64
	onEntryHook func(entry LogEntry)
	origOutput  io.Writer
	filePath    string
	fileWriter  *os.File
}

var (
	globalLogger *Logger
	once         sync.Once
	datePrefixRe = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?\s+`)
	tagPrefixRe  = regexp.MustCompile(`^\[([a-zA-Z0-9_\-\s]+)\]\s*`)
)

func InitLogger(maxEntries int) *Logger {
	once.Do(func() {
		if maxEntries <= 0 {
			maxEntries = 2000
		}
		globalLogger = &Logger{
			entries:    make([]LogEntry, 0, maxEntries),
			maxEntries: maxEntries,
			origOutput: os.Stdout,
		}
		globalLogger.enabled.Store(true)

		// Hook into standard Go log package
		log.SetOutput(globalLogger)
	})
	return globalLogger
}

func GetLogger() *Logger {
	if globalLogger == nil {
		return InitLogger(2000)
	}
	return globalLogger
}

func (l *Logger) SetEnabled(val bool) {
	l.enabled.Store(val)
}

func (l *Logger) IsEnabled() bool {
	return l.enabled.Load()
}

func (l *Logger) SetHook(hook func(entry LogEntry)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onEntryHook = hook
}

// SetLogFile sets up persistent file logging on disk with immediate synchronization
func (l *Logger) SetLogFile(filePath string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.fileWriter != nil {
		_ = l.fileWriter.Close()
		l.fileWriter = nil
	}

	dir := os.TempDir()
	if lastSlash := strings.LastIndexAny(filePath, "/\\"); lastSlash != -1 {
		dir = filePath[:lastSlash]
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create log directory: %w", err)
	}

	// Rotate if existing log file > 10MB
	if fi, err := os.Stat(filePath); err == nil && fi.Size() > 10*1024*1024 {
		oldPath := filePath + ".old"
		_ = os.Remove(oldPath)
		_ = os.Rename(filePath, oldPath)
	}

	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open log file %s: %w", filePath, err)
	}

	l.filePath = filePath
	l.fileWriter = f

	// Write session start marker
	header := fmt.Sprintf("\n=======================================================\n# Ducke Log Session Started: %s\n=======================================================\n", time.Now().Format("2006-01-02 15:04:05.000"))
	_, _ = f.WriteString(header)
	_ = f.Sync()

	return nil
}

// GetLogFilePath returns the path to the active log file
func (l *Logger) GetLogFilePath() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.filePath
}

// Write implements io.Writer to intercept standard Go log.Printf / log.Println calls
func (l *Logger) Write(p []byte) (n int, err error) {
	msg := strings.TrimSpace(string(p))
	if msg == "" {
		return len(p), nil
	}

	// Always mirror to original stdout
	if l.origOutput != nil {
		_, _ = l.origOutput.Write(p)
	}

	// Remove standard log timestamp if present
	cleanMsg := datePrefixRe.ReplaceAllString(msg, "")

	// Extract source tag e.g. [Steam] or [Downloader]
	source := "System"
	if matches := tagPrefixRe.FindStringSubmatch(cleanMsg); len(matches) > 1 {
		source = strings.TrimSpace(matches[1])
		cleanMsg = strings.TrimSpace(cleanMsg[len(matches[0]):])
	}

	// Detect log level
	level := "INFO"
	lower := strings.ToLower(cleanMsg)
	if strings.Contains(lower, "error") || strings.Contains(lower, "fail") || strings.Contains(lower, "fatal") {
		level = "ERROR"
	} else if strings.Contains(lower, "warn") || strings.Contains(lower, "rejected") {
		level = "WARN"
	} else if strings.Contains(lower, "debug") {
		level = "DEBUG"
	}

	l.AddEntry(level, source, cleanMsg)
	return len(p), nil
}

func (l *Logger) AddEntry(level, source, message string) LogEntry {
	entry := LogEntry{
		ID:        l.nextID.Add(1),
		Timestamp: time.Now().Format("2006-01-02 15:04:05.000"),
		Level:     strings.ToUpper(strings.TrimSpace(level)),
		Source:    strings.TrimSpace(source),
		Message:   strings.TrimSpace(message),
	}
	if entry.Level == "" {
		entry.Level = "INFO"
	}
	if entry.Source == "" {
		entry.Source = "System"
	}

	l.mu.Lock()
	if len(l.entries) >= l.maxEntries {
		// Drop oldest 10% and shift in place so dropped strings are immediately eligible for GC
		dropCount := l.maxEntries / 10
		if dropCount < 1 {
			dropCount = 1
		}
		n := copy(l.entries, l.entries[dropCount:])
		clear(l.entries[n:])
		l.entries = l.entries[:n]
	}
	l.entries = append(l.entries, entry)
	hook := l.onEntryHook

	// Write directly to disk file and sync
	if l.fileWriter != nil {
		line := fmt.Sprintf("[%s] [%-5s] [%-10s] %s\n", entry.Timestamp, entry.Level, entry.Source, entry.Message)
		_, _ = l.fileWriter.WriteString(line)
		_ = l.fileWriter.Sync()
	}
	l.mu.Unlock()

	if hook != nil && l.enabled.Load() {
		hook(entry)
	}

	return entry
}

func (l *Logger) GetEntries() []LogEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()

	result := make([]LogEntry, len(l.entries))
	copy(result, l.entries)
	return result
}

func (l *Logger) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.entries)
	l.entries = l.entries[:0]
}

func (l *Logger) GetFormattedText() string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# Ducke System Logs - Exported at %s\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("# Total Entries: %d\n\n", len(l.entries)))

	for _, entry := range l.entries {
		sb.WriteString(fmt.Sprintf("[%s] [%-5s] [%-10s] %s\n", entry.Timestamp, entry.Level, entry.Source, entry.Message))
	}

	return sb.String()
}

func (l *Logger) ExportToFile(filePath string) error {
	content := l.GetFormattedText()
	return os.WriteFile(filePath, []byte(content), 0644)
}
