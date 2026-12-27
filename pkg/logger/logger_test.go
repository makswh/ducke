package logger

import "testing"

func TestLoggerRingEvictionClearsDroppedEntries(t *testing.T) {
	l := &Logger{
		entries:    make([]LogEntry, 0, 10),
		maxEntries: 10,
	}
	l.enabled.Store(true)

	for i := 0; i < 12; i++ {
		l.AddEntry("INFO", "Test", "msg")
	}
	entries := l.GetEntries()
	if len(entries) != 10 {
		t.Fatalf("expected 10 entries after wrap, got %d", len(entries))
	}
	if entries[0].ID != 3 || entries[len(entries)-1].ID != 12 {
		t.Fatalf("unexpected entry ID range: first=%d last=%d", entries[0].ID, entries[len(entries)-1].ID)
	}

	l.Clear()
	if len(l.GetEntries()) != 0 {
		t.Fatal("expected empty log entries after Clear")
	}
}
