package downloader

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gamevault/pkg/geoip"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
)

func TestTorrentEngine_LifecycleAndTrackers(t *testing.T) {
	tempDir := t.TempDir()

	engine, err := NewTorrentEngine(tempDir, 0)
	if err != nil {
		t.Fatalf("failed to create torrent engine: %v", err)
	}
	defer engine.Close()

	// Verify public tier 1 trackers are populated
	if len(PublicTier1Trackers) == 0 {
		t.Fatal("expected PublicTier1Trackers to have entries")
	}

	// Test adding a magnet URI (Ubuntu mini ISO magnet for valid hash parsing)
	testMagnet := "magnet:?xt=urn:btih:3b245504cf5f11bbdbe1201cea6a6bf45a0b7758&dn=Ubuntu"
	torrentHandle, err := engine.AddMagnet("test-dl-1", testMagnet, tempDir)
	if err != nil {
		t.Fatalf("failed to add magnet: %v", err)
	}
	if torrentHandle == nil {
		t.Fatal("expected non-nil torrent handle")
	}

	// Verify handle retrieval
	gotHandle, ok := engine.GetTorrent("test-dl-1")
	if !ok || gotHandle != torrentHandle {
		t.Fatal("expected to retrieve the same torrent handle by ID")
	}

	// Test speed limit adjustments and burst scaling
	engine.SetSpeedLimit(5000) // 5 MB/s
	if engine.rateLimiter.Limit() != 5000*1024 {
		t.Errorf("expected limit to be 5000 KB/s, got %v", engine.rateLimiter.Limit())
	}
	// Burst should be at least 4MB or 5000*1024*2 (approx 10MB)
	expectedBurst := 5000 * 1024 * 2
	if engine.rateLimiter.Burst() != expectedBurst {
		t.Errorf("expected burst %d, got %d", expectedBurst, engine.rateLimiter.Burst())
	}

	engine.SetSpeedLimit(0) // Unlimited
	if engine.rateLimiter.Burst() != 16*1024*1024 {
		t.Errorf("expected unlimited burst 16MB, got %d", engine.rateLimiter.Burst())
	}

	// Cleanup
	engine.DropTorrent("test-dl-1")
	if _, ok := engine.GetTorrent("test-dl-1"); ok {
		t.Fatal("expected torrent to be dropped from engine map")
	}
}

func TestUpdateTaskMetrics_WithWireDelta(t *testing.T) {
	task := &DownloadTask{
		ID:        "torrent-test-metrics",
		IsTorrent: true,
		Status:    StatusDownloading,
	}

	now := time.Now()

	// 1. Initial tick with 0 delta (first sample)
	UpdateTaskMetrics(task, now, 0)
	if task.speedBytesPerSec.Load() != 0 {
		t.Fatalf("expected 0 initial speed, got %d", task.speedBytesPerSec.Load())
	}

	// 2. Second tick with 5 MB wire delta
	const fiveMB = 5 * 1024 * 1024
	now = now.Add(1 * time.Second)
	UpdateTaskMetrics(task, now, fiveMB)

	// Since previous speed was 0, first non-zero instant speed initializes smoothedSpeed
	if task.speedBytesPerSec.Load() != fiveMB {
		t.Fatalf("expected initial smoothed speed %d, got %d", fiveMB, task.speedBytesPerSec.Load())
	}

	// 3. Third tick with another 5 MB wire delta
	now = now.Add(1 * time.Second)
	UpdateTaskMetrics(task, now, fiveMB)
	if task.speedBytesPerSec.Load() != fiveMB {
		t.Fatalf("expected consistent smoothed speed %d, got %d", fiveMB, task.speedBytesPerSec.Load())
	}

	// 4. Fourth tick with a piece verification gap (0 bytes completed, but continuous wire transfer of 4 MB)
	const fourMB = 4 * 1024 * 1024
	now = now.Add(1 * time.Second)
	UpdateTaskMetrics(task, now, fourMB)

	// EMA: (0.35 * 4MB) + (0.65 * 5MB) = 1.4MB + 3.25MB = 4.65MB
	calculatedFloat := 0.35*float64(fourMB) + 0.65*float64(fiveMB)
	expectedSpeed := int64(calculatedFloat)
	if task.speedBytesPerSec.Load() != expectedSpeed {
		t.Fatalf("expected EMA smoothed speed %d, got %d", expectedSpeed, task.speedBytesPerSec.Load())
	}
}

func TestSanitizeFilename(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "[DL] Assassin's Creed Black Flag Resynced [P] [RUS + ENG + 11 / ENG + 7] (2026, Action) (1 0 6 + 10 DLC)",
			expected: "[DL] Assassin's Creed Black Flag Resynced [P] [RUS + ENG + 11 ENG + 7] (2026, Action) (1 0 6 + 10 DLC)",
		},
		{
			input:    "Cyberpunk 2077: Phantom Liberty",
			expected: "Cyberpunk 2077 Phantom Liberty",
		},
		{
			input:    "Folder With Trailing Space ",
			expected: "Folder With Trailing Space",
		},
		{
			input:    "Folder With Trailing Dot...",
			expected: "Folder With Trailing Dot",
		},
		{
			input:    "CON",
			expected: "_CON",
		},
		{
			input:    "con.txt",
			expected: "_con.txt",
		},
		{
			input:    "AUX.tar.gz",
			expected: "_AUX.tar.gz",
		},
		{
			input:    "COM1",
			expected: "_COM1",
		},
		{
			input:    "",
			expected: "unnamed",
		},
		{
			input:    "   ...   ",
			expected: "unnamed",
		},
		{
			input:    "Foo/Bar\\Baz:Qux*Quux?Corge<Grault>Garply|Waldo",
			expected: "Foo Bar Baz Qux Quux Corge Grault Garply Waldo",
		},
	}

	for _, tt := range tests {
		got := SanitizeFilename(tt.input)
		if got != tt.expected {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestTorrentRootName(t *testing.T) {
	if got := TorrentRootName(""); got != "unnamed" {
		t.Errorf("TorrentRootName(\"\") = %q, want unnamed", got)
	}
	if got := TorrentRootName(metainfo.NoName); got != "unnamed" {
		t.Errorf("TorrentRootName(NoName) = %q, want unnamed", got)
	}
	if got := TorrentRootName("Cyberpunk: 2077"); got != "Cyberpunk 2077" {
		t.Errorf("TorrentRootName(\"Cyberpunk: 2077\") = %q", got)
	}
}

func TestTorrentEngine_InvalidMagnetDuplicateHashAndCleanup(t *testing.T) {
	tempDir := t.TempDir()
	engine, err := NewTorrentEngine(tempDir, 0)
	if err != nil {
		t.Fatalf("failed to create engine: %v", err)
	}
	defer engine.Close()

	// 1. Invalid magnet must fail BEFORE creating a state directory
	if _, err := engine.AddMagnet("bad-task", "not-a-magnet", tempDir); err == nil {
		t.Fatal("expected invalid magnet error")
	}
	if _, statErr := os.Stat(engine.stateDir("bad-task")); !os.IsNotExist(statErr) {
		t.Fatal("expected no state dir created for invalid magnet")
	}

	// 2. Duplicate InfoHash collision across active tasks must be rejected cleanly
	magnetA := "magnet:?xt=urn:btih:3b245504cf5f11bbdbe1201cea6a6bf45a0b7758&dn=UbuntuA"
	magnetB := "magnet:?xt=urn:btih:3b245504cf5f11bbdbe1201cea6a6bf45a0b7758&dn=UbuntuB&tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce"
	if _, err := engine.AddMagnet("task-a", magnetA, filepath.Join(tempDir, "dirA")); err != nil {
		t.Fatalf("AddMagnet task-a failed: %v", err)
	}
	if _, err := engine.AddMagnet("task-b", magnetB, filepath.Join(tempDir, "dirB")); err == nil {
		t.Fatal("expected error adding second active task with duplicate infohash")
	}

	// Pause and resume must not panic and should keep handle valid
	engine.PauseTorrent("task-a")
	engine.ResumeTorrent("task-a")

	// Orphan state dir cleanup
	orphanDir := engine.stateDir("orphan-old-id")
	if err := os.MkdirAll(orphanDir, 0755); err != nil {
		t.Fatalf("mkdir orphan failed: %v", err)
	}
	removed := engine.CleanupOrphanStates(map[string]bool{"task-a": true})
	if removed != 1 {
		t.Fatalf("expected 1 orphan state removed, got %d", removed)
	}
	if _, err := os.Stat(orphanDir); !os.IsNotExist(err) {
		t.Fatal("expected orphan state dir to be deleted")
	}

	// PurgeState releases handle and removes task-a state directory; re-adding same magnet then succeeds
	engine.PurgeState("task-a")
	if _, ok := engine.GetTorrent("task-a"); ok {
		t.Fatal("expected task-a handle to be dropped")
	}
	if _, err := os.Stat(engine.stateDir("task-a")); !os.IsNotExist(err) {
		t.Fatal("expected task-a state dir to be purged")
	}
	if _, err := engine.AddMagnet("task-b", magnetB, filepath.Join(tempDir, "dirB")); err != nil {
		t.Fatalf("expected re-adding after PurgeState to succeed, got: %v", err)
	}
}

func TestTorrentEngine_CountryFilterBlocksDisallowedPeers(t *testing.T) {
	db, err := geoip.LoadEmbeddedDatabase()
	if err != nil {
		t.Fatalf("LoadEmbeddedDatabase failed: %v", err)
	}
	filter := geoip.NewCountryFilter(db, []string{"RU"}, false)

	tempDir := t.TempDir()
	engine, err := NewTorrentEngine(tempDir, 0, filter)
	if err != nil {
		t.Fatalf("NewTorrentEngine failed: %v", err)
	}
	defer engine.Close()

	// Magnet with one RU peer, one US peer, and one hostname peer in &x.pe=
	magnet := "magnet:?xt=urn:btih:3b245504cf5f11bbdbe1201cea6a6bf45a0b7758&dn=GeoTest" +
		"&x.pe=77.88.55.80%3A6881" +
		"&x.pe=8.8.8.8%3A6881" +
		"&x.pe=evil.example.com%3A6881"

	th, err := engine.AddMagnet("geo-dl-1", magnet, tempDir)
	if err != nil {
		t.Fatalf("AddMagnet failed: %v", err)
	}

	// Trying to add a disallowed US peer directly must be rejected (added == 0)
	addedDisallowed := th.AddPeers([]torrent.PeerInfo{
		{Addr: &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 51413}},
		{Addr: &net.TCPAddr{IP: net.ParseIP("192.168.1.50"), Port: 51413}},
	})
	if addedDisallowed != 0 {
		t.Fatalf("expected 0 disallowed peers added, got %d", addedDisallowed)
	}

	// Verify KnownSwarm contains no US or private peers
	for _, p := range th.KnownSwarm() {
		if filter.IsAddrBlocked(p.Addr) {
			t.Fatalf("KnownSwarm unexpectedly contains blocked peer: %v", p.Addr)
		}
	}

	// Switching filter dynamically to [] disables blocking and allows previously blocked IP
	engine.ApplyCountryFilter([]string{})
	if filter.IsActive() {
		t.Fatal("expected filter to be inactive after clearing")
	}
	addedAfterClear := th.AddPeers([]torrent.PeerInfo{
		{Addr: &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 51413}},
	})
	if addedAfterClear != 1 {
		t.Fatalf("expected 1 peer added after clearing country filter, got %d", addedAfterClear)
	}

	// Re-enabling strict filter
	engine.ApplyCountryFilter([]string{"KZ"})
	if !filter.IsActive() {
		t.Fatal("expected filter to be active for KZ")
	}
	if !filter.IsIPBlocked(net.ParseIP("77.88.55.80")) {
		t.Fatal("expected RU IP to be blocked when only KZ is allowed")
	}
}

