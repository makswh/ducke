package downloader

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/config"
	_ "gamevault/pkg/downloader/classicfileio"
	"gamevault/pkg/geoip"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/anacrolix/torrent/types/infohash"
	"golang.org/x/time/rate"
)

// DefaultPublicTrackers is a curated list of reliable public BitTorrent trackers shared
// across torrent downloads and tracker scrapes to expand swarm discovery.
var DefaultPublicTrackers = []string{
	"http://bt2.t-ru.org/ann",
	"udp://zer0day.ch:1337/announce",
	"udp://tracker2.dler.org:80/announce",
	"udp://tracker.wildkat.net:6969/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"udp://tracker.qu.ax:6969/announce",
	"udp://tracker.publictracker.xyz:6969/announce",
	"udp://tracker.peerfect.org:6969/announce",
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://tracker.opentrackr.com:6969/announce",
	"udp://tracker.ilibr.org:6969/announce",
	"udp://tracker.gmi.gd:6969/announce",
	"udp://tracker.ducks.party:1984/announce",
	"udp://tracker.dler.org:6969/announce",
	"udp://tracker.corpscorp.online:80/announce",
	"udp://tracker.bittor.pw:1337/announce",
	"udp://tracker.auctor.tv:6969/announce",
	"udp://tracker.0x7c0.com:6969/announce",
	"udp://tracker-udp.gbitt.info:80/announce",
	"udp://tr4ck3r.duckdns.org:6969/announce",
	"udp://torrentclub.online:54123/announce",
	"udp://open.tracker.cl:1337/announce",
	"udp://open.stealth.si:80/announce",
	"udp://open.demonii.com:1337/announce",
	"http://tracker.opentrackr.org:1337/announce",
	"http://open.tracker.cl:1337/announce",
	"udp://tracker.openbittorrent.com:6969/announce",
	"udp://explodie.org:6969/announce",
	"udp://tracker.coppersurfer.tk:6969/announce",
	"udp://tracker.internetwarriors.net:1337/announce",
	"udp://tracker.moeking.me:6969/announce",
	"udp://opentor.net:6969/announce",
	"udp://retracker.lanta-net.ru:2710/announce",
	"udp://tracker.cyberia.is:6969/announce",
	"http://tracker.openbittorrent.com:80/announce",
}

// PublicTier1Trackers wraps DefaultPublicTrackers into tracker tiers for anacrolix/torrent.
var PublicTier1Trackers = buildTrackerTiers(DefaultPublicTrackers)

func buildTrackerTiers(urls []string) [][]string {
	tiers := make([][]string, 0, len(urls))
	for _, u := range urls {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			tiers = append(tiers, []string{trimmed})
		}
	}
	return tiers
}

const (
	defaultTorrentMaxUnverifiedBytes = 96 * 1024 * 1024
	defaultTorrentDialRate           = 30
)

// TorrentEngineOptions configures runtime transport and storage parameters for TorrentEngine.
type TorrentEngineOptions struct {
	EnableUTP    bool
	MaxOpenFiles int
}

// TorrentDiagSnapshot holds point-in-time diagnostic counters for a single active torrent.
type TorrentDiagSnapshot struct {
	TCPPeers            int
	UTPPeers            int
	ActiveTransferPeers int
	ConnectedSeeders    int
	ActivePeers         int
	HalfOpenPeers       int
	WastedChunks        int64
	OpenHandles         int
	UTPEnabled          bool
}

// TorrentEngine encapsulates anacrolix/torrent client lifecycle, storage and rate limiting
type TorrentEngine struct {
	client           *torrent.Client
	rateLimiter      *rate.Limiter
	uploadLimiter    *rate.Limiter
	dlShared         *RateLimiter
	ulShared         *RateLimiter
	countryFilter    *geoip.CountryFilter
	dataDir          string
	enableUTP        bool
	maxOpenFiles     int
	mu               sync.RWMutex
	torrents         map[string]*torrent.Torrent     // downloadID -> Torrent
	infoHashOwners   map[infohash.T]string         // infohash -> owning downloadID
	storages         map[infohash.T]*pooledTorrentStorage
	completionStores sync.Map // downloadID -> storage.PieceCompletion
}

// NewTorrentEngine initializes a background BitTorrent client with dynamic speed limiter
// and optional strict GeoIP country filtering.
func NewTorrentEngine(dataDir string, initialSpeedLimitKBps int, filters ...*geoip.CountryFilter) (*TorrentEngine, error) {
	var filter *geoip.CountryFilter
	if len(filters) > 0 && filters[0] != nil {
		filter = filters[0]
	} else {
		filter = geoip.NewCountryFilter(nil, nil, false)
	}
	dlShared := NewSharedRateLimiter(initialSpeedLimitKBps)
	ulShared := NewSharedRateLimiter(0)
	return NewTorrentEngineWithLimiters(dataDir, dlShared, ulShared, filter)
}

// NewTorrentEngineWithLimiters initializes a BitTorrent client sharing global download/upload RateLimiters
// and a unified CountryFilter with the rest of the application using default engine options.
func NewTorrentEngineWithLimiters(dataDir string, dlLimiter, ulLimiter *RateLimiter, filter *geoip.CountryFilter) (*TorrentEngine, error) {
	return NewTorrentEngineWithOptions(dataDir, dlLimiter, ulLimiter, filter, TorrentEngineOptions{
		EnableUTP:    config.DefaultEnableTorrentUTP(),
		MaxOpenFiles: defaultTorrentMaxOpenFiles,
	})
}

// NewTorrentEngineWithOptions initializes a BitTorrent client with explicit transport and storage options.
func NewTorrentEngineWithOptions(dataDir string, dlLimiter, ulLimiter *RateLimiter, filter *geoip.CountryFilter, opts TorrentEngineOptions) (*TorrentEngine, error) {
	if filter == nil {
		filter = geoip.NewCountryFilter(nil, nil, false)
	}
	if dlLimiter == nil {
		dlLimiter = NewSharedRateLimiter(0)
	}
	if ulLimiter == nil {
		ulLimiter = NewSharedRateLimiter(0)
	}
	if opts.MaxOpenFiles <= 0 {
		opts.MaxOpenFiles = defaultTorrentMaxOpenFiles
	}
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		dataDir = config.GetDefaultDownloadPath()
	}
	dataDir = filepath.Clean(dataDir)
	_ = os.MkdirAll(dataDir, 0755)

	engineDir := filepath.Join(dataDir, ".torrent_state")
	_ = os.MkdirAll(engineDir, 0755)

	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = engineDir
	// Avoid opening a global .torrent.bolt.db lock file in engineDir; each task configures
	// its own isolated per-download PieceCompletion store and pooled file storage in AddMagnet.
	cfg.DefaultStorage = newPooledFileStorage(dataDir, storage.NewMapPieceCompletion(), opts.MaxOpenFiles, nil, nil)

	// 1. Swarm Connection Limits & Peer Watermarks
	cfg.EstablishedConnsPerTorrent = 120
	cfg.HalfOpenConnsPerTorrent = 40
	cfg.TotalHalfOpenConns = 120
	cfg.TorrentPeersHighWater = 400
	cfg.TorrentPeersLowWater = 80
	cfg.HandshakesTimeout = 4 * time.Second
	cfg.NominalDialTimeout = 10 * time.Second
	cfg.MinDialTimeout = 2 * time.Second
	cfg.DialRateLimiter = rate.NewLimiter(defaultTorrentDialRate, defaultTorrentDialRate)

	// 2. Multi-core Piece Verification & In-flight Data Buffering
	numWorkers := min(4, max(2, runtime.NumCPU()/2))
	cfg.PieceHashersPerTorrent = numWorkers
	cfg.MaxUnverifiedBytes = defaultTorrentMaxUnverifiedBytes

	// 3. DHT Continuous Discovery & Re-announcing
	cfg.PeriodicallyAnnounceTorrentsToDht = true

	// 4. Shared global Download & Upload Rate Limiters & Transport Policy
	limiter := dlLimiter.Raw()
	cfg.DownloadRateLimiter = limiter
	cfg.UploadRateLimiter = ulLimiter.Raw()
	cfg.NoUpload = false
	cfg.DisableTCP = false
	cfg.DisableUTP = !opts.EnableUTP
	cfg.DropDuplicatePeerIds = true

	// 5. Strict GeoIP Country Filtering across Peer IPs, DHT, WebSeeds & WebTorrent
	cfg.IPBlocklist = filter
	cfg.HTTPDialContext = filter.DialContextFor(geoip.SubsystemTorrent)
	cfg.DisableWebtorrent = true
	cfg.NoDefaultPortForwarding = filter.IsActive()
	cfg.Callbacks.CompletedHandshake = func(pc *torrent.PeerConn, _ infohash.T) {
		if filter.IsAddrBlocked(pc.RemoteAddr) {
			log.Printf("[Torrent] [GeoIP] Closing disallowed peer after handshake: %v", pc.RemoteAddr)
			_ = pc.Close()
		}
	}
	cfg.Callbacks.PeerConnAdded = append(cfg.Callbacks.PeerConnAdded, func(pc *torrent.PeerConn) {
		if filter.IsAddrBlocked(pc.RemoteAddr) {
			log.Printf("[Torrent] [GeoIP] Closing disallowed peer on PeerConnAdded: %v", pc.RemoteAddr)
			// PeerConnAdded runs under Client lock; close asynchronously to prevent lock re-entry.
			go pc.Close()
		}
	})

	client, err := torrent.NewClient(cfg)
	if err != nil {
		log.Printf("[Torrent] Initial listen failed (%v), retrying with dynamic port...", err)
		for attempt := 0; attempt < 3; attempt++ {
			cfg.SetListenAddr(":0")
			client, err = torrent.NewClient(cfg)
			if err == nil {
				break
			}
		}
	}
	if err != nil {
		log.Printf("[Torrent] Failed to initialize anacrolix/torrent client: %v", err)
		return nil, fmt.Errorf("failed to init torrent client: %w", err)
	}

	log.Printf("[Torrent] BitTorrent engine online (DataDir: %s, SpeedLimit: %d KB/s, UploadLimit: %d KB/s, Hashers: %d, MaxConns: %d, MaxUnverified: %d MB, MaxOpenFiles: %d, DialRate: %d/s, uTP: %v, GeoFilterActive: %v)",
		dataDir, dlLimiter.LimitKBps(), ulLimiter.LimitKBps(), cfg.PieceHashersPerTorrent, cfg.EstablishedConnsPerTorrent,
		cfg.MaxUnverifiedBytes/(1024*1024), opts.MaxOpenFiles, defaultTorrentDialRate, opts.EnableUTP, filter.IsActive())

	return &TorrentEngine{
		client:         client,
		rateLimiter:    limiter,
		uploadLimiter:  ulLimiter.Raw(),
		dlShared:       dlLimiter,
		ulShared:       ulLimiter,
		countryFilter:  filter,
		dataDir:        dataDir,
		enableUTP:      opts.EnableUTP,
		maxOpenFiles:   opts.MaxOpenFiles,
		torrents:       make(map[string]*torrent.Torrent),
		infoHashOwners: make(map[infohash.T]string),
		storages:       make(map[infohash.T]*pooledTorrentStorage),
	}, nil
}

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SanitizeFilename strips or replaces characters illegal in Windows and cross-platform
// filenames (< > : " / \ | ? * and ASCII control characters 0-31), trims trailing spaces and dots,
// collapses multiple spaces, and guards against Windows reserved device names (CON, PRN, etc.).
func SanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()

	// Collapse multiple spaces
	fields := strings.Fields(cleaned)
	cleaned = strings.Join(fields, " ")

	// Trim trailing/leading spaces and periods (Windows forbids trailing spaces and dots on path components)
	cleaned = strings.Trim(cleaned, " .")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "unnamed"
	}

	// Check Windows reserved names (both bare e.g. "CON" and with extension e.g. "CON.txt")
	baseUpper := strings.ToUpper(cleaned)
	if dot := strings.IndexByte(baseUpper, '.'); dot >= 0 {
		baseUpper = baseUpper[:dot]
	}
	if _, reserved := windowsReservedNames[baseUpper]; reserved {
		cleaned = "_" + cleaned
	}

	return cleaned
}

func torrentFilePath(opts storage.FilePathMakerOpts) string {
	var parts []string
	if opts.Info != nil && opts.Info.BestName() != metainfo.NoName && strings.TrimSpace(opts.Info.BestName()) != "" {
		parts = append(parts, TorrentRootName(opts.Info.BestName()))
	} else if opts.File == nil || len(opts.File.BestPath()) == 0 {
		parts = append(parts, "unnamed")
	}
	if opts.File != nil {
		for _, comp := range opts.File.BestPath() {
			parts = append(parts, SanitizeFilename(comp))
		}
	}
	if len(parts) == 0 {
		return "unnamed"
	}
	return filepath.Join(parts...)
}

// TorrentRootName resolves the sanitized root file or directory name used by both
// anacrolix storage FilePathMaker and DownloadManager LocalPath calculation.
func TorrentRootName(bestName string) string {
	trimmed := strings.TrimSpace(bestName)
	if trimmed == "" || trimmed == metainfo.NoName {
		return "unnamed"
	}
	return SanitizeFilename(trimmed)
}

func mergeTrackerTiers(existing [][]string, extra [][]string) [][]string {
	seen := make(map[string]bool)
	merged := make([][]string, 0, len(existing)+len(extra))
	for _, tier := range existing {
		var cleanTier []string
		for _, tr := range tier {
			norm := strings.ToLower(strings.TrimSpace(tr))
			if norm != "" && !seen[norm] {
				seen[norm] = true
				cleanTier = append(cleanTier, strings.TrimSpace(tr))
			}
		}
		if len(cleanTier) > 0 {
			merged = append(merged, cleanTier)
		}
	}
	for _, tier := range extra {
		var cleanTier []string
		for _, tr := range tier {
			norm := strings.ToLower(strings.TrimSpace(tr))
			if norm != "" && !seen[norm] {
				seen[norm] = true
				cleanTier = append(cleanTier, strings.TrimSpace(tr))
			}
		}
		if len(cleanTier) > 0 {
			merged = append(merged, cleanTier)
		}
	}
	return merged
}

var storageRetryBackoffs = []time.Duration{
	50 * time.Millisecond,
	150 * time.Millisecond,
	300 * time.Millisecond,
}

type retryWritePiece struct {
	storage.PieceImpl
	isTransient func(error) bool
	backoffs    []time.Duration
}

type retryWritePieceWriterTo struct {
	retryWritePiece
	wt io.WriterTo
}

func (p retryWritePieceWriterTo) WriteTo(w io.Writer) (int64, error) {
	return p.wt.WriteTo(w)
}

func wrapRetryWritePiece(p storage.PieceImpl, isTransient func(error) bool, backoffs []time.Duration) storage.PieceImpl {
	if p == nil {
		return nil
	}
	wrapped := retryWritePiece{
		PieceImpl:   p,
		isTransient: isTransient,
		backoffs:    backoffs,
	}
	if wt, ok := p.(io.WriterTo); ok {
		return retryWritePieceWriterTo{
			retryWritePiece: wrapped,
			wt:              wt,
		}
	}
	return wrapped
}

func (p retryWritePiece) WriteAt(b []byte, off int64) (int, error) {
	n, err := p.PieceImpl.WriteAt(b, off)
	if err == nil || p.isTransient == nil || !p.isTransient(err) {
		return n, err
	}
	for _, wait := range p.backoffs {
		time.Sleep(wait)
		n, err = p.PieceImpl.WriteAt(b, off)
		if err == nil || !p.isTransient(err) {
			return n, err
		}
	}
	return n, err
}

func (p retryWritePiece) MarkComplete() error {
	err := p.PieceImpl.MarkComplete()
	if err == nil || p.isTransient == nil || !p.isTransient(err) {
		return err
	}
	for _, wait := range p.backoffs {
		time.Sleep(wait)
		err = p.PieceImpl.MarkComplete()
		if err == nil || !p.isTransient(err) {
			return err
		}
	}
	return err
}

// AddMagnet creates or re-attaches a magnet torrent with custom target storage directory.
// Uses a persistent PieceCompletion store so downloads can resume across app restarts.
func (te *TorrentEngine) AddMagnet(downloadID string, magnetURI string, destDir string) (*torrent.Torrent, error) {
	magnetURI = strings.TrimSpace(magnetURI)
	if magnetURI == "" {
		return nil, fmt.Errorf("empty magnet URI")
	}

	// Parse and validate magnet URI before creating state directories or opening BoltDB
	spec, err := torrent.TorrentSpecFromMagnetUri(magnetURI)
	if err != nil {
		return nil, fmt.Errorf("invalid magnet URI: %w", err)
	}

	// Filter hardcoded magnet peer addresses (&x.pe=) against active GeoIP policy
	if te.countryFilter != nil && te.countryFilter.IsActive() && len(spec.PeerAddrs) > 0 {
		filtered := make([]string, 0, len(spec.PeerAddrs))
		for _, rawAddr := range spec.PeerAddrs {
			host, _, splitErr := net.SplitHostPort(rawAddr)
			if splitErr != nil {
				host = rawAddr
			}
			ip := net.ParseIP(host)
			if ip != nil && !te.countryFilter.IsIPBlocked(ip) {
				filtered = append(filtered, rawAddr)
			}
		}
		spec.PeerAddrs = filtered
	}

	te.mu.Lock()
	defer te.mu.Unlock()

	if te.client == nil {
		return nil, fmt.Errorf("torrent client is closed or uninitialized")
	}

	if existing, ok := te.torrents[downloadID]; ok && existing != nil {
		return existing, nil
	}

	// Reject colliding active downloads sharing the exact same InfoHash to protect storage isolation
	if !spec.InfoHash.IsZero() {
		if ownerID, busy := te.infoHashOwners[spec.InfoHash]; busy && ownerID != downloadID {
			if ownerTorrent, stillActive := te.torrents[ownerID]; stillActive && ownerTorrent != nil {
				return nil, fmt.Errorf("торрент с этим хешем уже активен в задаче %s", ownerID)
			}
			delete(te.infoHashOwners, spec.InfoHash)
		}
		// If an orphaned handle with this InfoHash remained inside anacrolix client, drop it
		// so AddTorrentSpec honors the fresh destDir and PieceCompletion storage options.
		if orphan, existsInClient := te.client.Torrent(spec.InfoHash); existsInClient && orphan != nil {
			orphan.Drop()
		}
	}

	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		destDir = te.dataDir
	}
	destDir = filepath.Clean(destDir)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create download dir %s: %w", destDir, err)
	}

	// Per-download state directory: stores persistent piece-completion DB across sessions
	stateDir := te.stateDir(downloadID)
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		log.Printf("[Torrent] [%s] Failed to create state dir %s: %v", downloadID, stateDir, err)
	}

	completion, err := storage.NewDefaultPieceCompletionForDir(stateDir)
	if err != nil {
		log.Printf("[Torrent] [%s] Failed to open piece-completion DB, falling back to in-memory: %v", downloadID, err)
		completion = storage.NewMapPieceCompletion()
	}
	te.completionStores.Store(downloadID, completion)

	spec.Trackers = mergeTrackerTiers(spec.Trackers, PublicTier1Trackers)
	spec.Storage = newPooledFileStorage(
		destDir,
		completion,
		te.maxOpenFiles,
		func(ih metainfo.Hash, ts *pooledTorrentStorage) {
			te.mu.Lock()
			if te.storages == nil {
				te.storages = make(map[infohash.T]*pooledTorrentStorage)
			}
			te.storages[ih] = ts
			te.mu.Unlock()
		},
		func(ih metainfo.Hash, ts *pooledTorrentStorage) {
			te.mu.Lock()
			if cur, ok := te.storages[ih]; ok && cur == ts {
				delete(te.storages, ih)
			}
			te.mu.Unlock()
		},
	)

	t, isNew, err := te.client.AddTorrentSpec(spec)
	if err != nil {
		completion.Close()
		te.completionStores.Delete(downloadID)
		return nil, fmt.Errorf("failed to add torrent spec: %w", err)
	}
	if !isNew {
		// Safety guard: another copy existed in client with different storage; close unused handle
		// and re-register merged trackers.
		completion.Close()
		te.completionStores.Delete(downloadID)
		t.AddTrackers(spec.Trackers)
	}

	t.SetMaxEstablishedConns(120)
	t.AllowDataUpload()
	t.AllowDataDownload()

	te.torrents[downloadID] = t
	if !spec.InfoHash.IsZero() {
		te.infoHashOwners[spec.InfoHash] = downloadID
	} else {
		te.infoHashOwners[t.InfoHash()] = downloadID
	}
	return t, nil
}

// stateDir returns the per-download piece-completion state directory path.
func (te *TorrentEngine) stateDir(downloadID string) string {
	return filepath.Join(te.dataDir, ".torrent_state", SanitizeFilename(downloadID))
}

// GetTorrent returns an existing torrent handle by downloadID
func (te *TorrentEngine) GetTorrent(downloadID string) (*torrent.Torrent, bool) {
	te.mu.RLock()
	defer te.mu.RUnlock()
	t, ok := te.torrents[downloadID]
	return t, ok
}

// PauseTorrent suspends peer chunk downloads and uploads and flushes dirty pooled handles to disk.
func (te *TorrentEngine) PauseTorrent(downloadID string) {
	te.mu.RLock()
	t, ok := te.torrents[downloadID]
	var st *pooledTorrentStorage
	if ok && t != nil {
		st = te.storages[t.InfoHash()]
	}
	te.mu.RUnlock()
	if ok && t != nil {
		t.DisallowDataDownload()
		t.DisallowDataUpload()
	}
	if st != nil {
		if err := st.Sync(); err != nil {
			log.Printf("[Torrent] [%s] Warning syncing pooled handles on pause: %v", downloadID, err)
		}
	}
}

// ResumeTorrent permits peer chunk downloads and uploads
func (te *TorrentEngine) ResumeTorrent(downloadID string) {
	te.mu.RLock()
	t, ok := te.torrents[downloadID]
	te.mu.RUnlock()
	if ok && t != nil {
		t.AllowDataUpload()
		t.AllowDataDownload()
		// DownloadAll panics inside anacrolix/torrent if metadata hasn't resolved yet;
		// executeTorrentDownload calls DownloadAll once GotInfo completes.
		if t.Info() != nil {
			t.DownloadAll()
			if t.Stats().ConnectedSeeders == 0 {
				t.AddTrackers(PublicTier1Trackers)
			}
		}
	}
}

// DropTorrent releases torrent handle from the client but preserves piece-completion state on disk
// so the download can resume from where it left off.
func (te *TorrentEngine) DropTorrent(downloadID string) {
	te.mu.Lock()
	t, ok := te.torrents[downloadID]
	var st *pooledTorrentStorage
	var toDrop *torrent.Torrent
	if ok && t != nil {
		ih := t.InfoHash()
		st = te.storages[ih]
		delete(te.storages, ih)
		toDrop = t
		delete(te.torrents, downloadID)
		if te.infoHashOwners[ih] == downloadID {
			delete(te.infoHashOwners, ih)
		}
	}
	// Clear any remaining infoHash ownership entries for this downloadID
	for ih, owner := range te.infoHashOwners {
		if owner == downloadID {
			if st == nil {
				st = te.storages[ih]
			}
			delete(te.storages, ih)
			delete(te.infoHashOwners, ih)
		}
	}
	te.mu.Unlock()

	if toDrop != nil {
		toDrop.Drop()
	}
	if st != nil {
		_ = st.Close()
	}

	// Close the completion DB handle (state files stay on disk for resume)
	te.closeCompletion(downloadID)
}

// PurgeState drops the torrent and deletes the piece-completion state directory from disk.
// Safe to call both on cancellation/deletion and after completion (to release file/DB handles).
func (te *TorrentEngine) PurgeState(downloadID string) {
	te.DropTorrent(downloadID)
	stateDir := te.stateDir(downloadID)
	if err := os.RemoveAll(stateDir); err != nil {
		log.Printf("[Torrent] [%s] Failed to remove state dir %s: %v", downloadID, stateDir, err)
	}
}

// CleanupOrphanStates removes leftover per-download .torrent_state directories whose download IDs
// are no longer in the active/paused task set.
func (te *TorrentEngine) CleanupOrphanStates(keepIDs map[string]bool) int {
	root := filepath.Join(te.dataDir, ".torrent_state")
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	sanitizedKeep := make(map[string]bool, len(keepIDs))
	for id := range keepIDs {
		sanitizedKeep[SanitizeFilename(id)] = true
	}

	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if !sanitizedKeep[entry.Name()] {
			if err := os.RemoveAll(filepath.Join(root, entry.Name())); err == nil {
				removed++
			}
		}
	}
	if removed > 0 {
		log.Printf("[Torrent] Cleaned up %d orphaned .torrent_state director(y/ies)", removed)
	}
	return removed
}

// SetSpeedLimit dynamically adjusts the global download rate limiter
func (te *TorrentEngine) SetSpeedLimit(kbps int) {
	if te.dlShared != nil {
		te.dlShared.SetLimit(kbps)
	} else if te.rateLimiter != nil {
		lim, burst := computeLimiterParams(kbps)
		te.rateLimiter.SetLimit(lim)
		te.rateLimiter.SetBurst(burst)
	}
	if kbps <= 0 {
		log.Printf("[Torrent] Download speed limit set to unlimited (Burst: 16 MB)")
	} else {
		log.Printf("[Torrent] Download speed limit set to %d KB/s", kbps)
	}
}

// SetUploadSpeedLimit dynamically adjusts the global upload rate limiter
func (te *TorrentEngine) SetUploadSpeedLimit(kbps int) {
	if te.ulShared != nil {
		te.ulShared.SetLimit(kbps)
	}
	if kbps <= 0 {
		log.Printf("[Torrent] Upload speed limit set to unlimited")
	} else {
		log.Printf("[Torrent] Upload speed limit set to %d KB/s", kbps)
	}
}

// Close gracefully terminates all active torrents and closes the engine
func (te *TorrentEngine) Close() error {
	te.mu.Lock()
	for id := range te.torrents {
		delete(te.torrents, id)
	}
	for ih := range te.infoHashOwners {
		delete(te.infoHashOwners, ih)
	}
	storagesToClose := make([]*pooledTorrentStorage, 0, len(te.storages))
	for ih, st := range te.storages {
		delete(te.storages, ih)
		if st != nil {
			storagesToClose = append(storagesToClose, st)
		}
	}
	client := te.client
	te.client = nil
	te.mu.Unlock()

	// Let pending piece checks and writes finish while their stores are open.
	var errs []error
	if client != nil {
		errs = client.Close()
	}

	for _, st := range storagesToClose {
		if err := st.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	te.completionStores.Range(func(key, val any) bool {
		if c, ok := val.(storage.PieceCompletion); ok {
			if err := c.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		te.completionStores.Delete(key)
		return true
	})

	if len(errs) > 0 {
		return fmt.Errorf("errors closing torrent client: %v", errs)
	}
	return nil
}

// CountryFilter returns the engine's GeoIP CountryFilter instance.
func (te *TorrentEngine) CountryFilter() *geoip.CountryFilter {
	return te.countryFilter
}

// ApplyCountryFilter updates the allowed country whitelist and immediately disconnects
// any existing peer connections that violate the new policy.
func (te *TorrentEngine) ApplyCountryFilter(codes []string) int {
	if te == nil || te.countryFilter == nil {
		return 0
	}
	te.countryFilter.SetAllowedCountries(codes)
	closed := te.EnforceCountryFilterOnActivePeers()
	if te.countryFilter.IsActive() {
		log.Printf("[Torrent] [GeoIP] Country filter enabled: %v (disconnected %d disallowed peer(s))",
			te.countryFilter.AllowedCountries(), closed)
	} else {
		log.Printf("[Torrent] [GeoIP] Country filter disabled (all countries allowed)")
	}
	return closed
}

// EnforceCountryFilterOnActivePeers iterates active torrents and closes any connected peers
// whose remote IP is blocked by the current CountryFilter.
func (te *TorrentEngine) EnforceCountryFilterOnActivePeers() int {
	if te == nil || te.countryFilter == nil || !te.countryFilter.IsActive() {
		return 0
	}

	te.mu.RLock()
	activeTorrents := make([]*torrent.Torrent, 0, len(te.torrents))
	for _, t := range te.torrents {
		if t != nil {
			activeTorrents = append(activeTorrents, t)
		}
	}
	te.mu.RUnlock()

	closed := 0
	for _, t := range activeTorrents {
		for _, pc := range t.PeerConns() {
			if te.countryFilter.IsAddrBlocked(pc.RemoteAddr) {
				_ = pc.Close()
				closed++
			}
		}
	}
	return closed
}

// UTPEnabled reports whether uTP transport is enabled on this engine instance.
func (te *TorrentEngine) UTPEnabled() bool {
	if te == nil {
		return false
	}
	return te.enableUTP
}

// ActiveTorrentCount returns the number of torrents currently attached to this engine.
func (te *TorrentEngine) ActiveTorrentCount() int {
	if te == nil {
		return 0
	}
	te.mu.RLock()
	defer te.mu.RUnlock()
	return len(te.torrents)
}

// OpenHandleCount returns the number of open pooled file handles for a given download ID.
func (te *TorrentEngine) OpenHandleCount(downloadID string) int {
	if te == nil {
		return 0
	}
	te.mu.RLock()
	t, ok := te.torrents[downloadID]
	var st *pooledTorrentStorage
	if ok && t != nil {
		st = te.storages[t.InfoHash()]
	}
	te.mu.RUnlock()
	if st == nil {
		return 0
	}
	return st.OpenHandleCount()
}

// CollectTorrentDiagnostics gathers a compact runtime snapshot for periodic diagnostics logging.
func (te *TorrentEngine) CollectTorrentDiagnostics(downloadID string) (TorrentDiagSnapshot, bool) {
	if te == nil {
		return TorrentDiagSnapshot{}, false
	}
	te.mu.RLock()
	t, ok := te.torrents[downloadID]
	var st *pooledTorrentStorage
	if ok && t != nil {
		st = te.storages[t.InfoHash()]
	}
	te.mu.RUnlock()
	if !ok || t == nil {
		return TorrentDiagSnapshot{}, false
	}

	stats := t.Stats()
	snap := TorrentDiagSnapshot{
		ConnectedSeeders: stats.ConnectedSeeders,
		ActivePeers:      stats.ActivePeers,
		HalfOpenPeers:    stats.HalfOpenPeers,
		WastedChunks:     stats.ChunksReadWasted.Int64(),
		UTPEnabled:       te.enableUTP,
	}
	if st != nil {
		snap.OpenHandles = st.OpenHandleCount()
	}
	for _, pc := range t.PeerConns() {
		netName := strings.ToLower(pc.Network)
		if strings.Contains(netName, "udp") || strings.Contains(netName, "utp") {
			snap.UTPPeers++
		} else {
			snap.TCPPeers++
		}
		if pc.Stats().DownloadRate > 0 {
			snap.ActiveTransferPeers++
		}
	}
	return snap, true
}

// closeCompletion closes the PieceCompletion handle for a single download ID.
func (te *TorrentEngine) closeCompletion(downloadID string) {
	if val, ok := te.completionStores.LoadAndDelete(downloadID); ok {
		if c, ok := val.(storage.PieceCompletion); ok {
			_ = c.Close()
		}
	}
}
