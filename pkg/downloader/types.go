package downloader

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// DownloadStatus represents current task state
type DownloadStatus string

const (
	StatusQueued      DownloadStatus = "queued"
	StatusScanning    DownloadStatus = "scanning"
	StatusDownloading DownloadStatus = "downloading"
	StatusExtracting  DownloadStatus = "extracting"
	StatusPaused      DownloadStatus = "paused"
	StatusCompleted   DownloadStatus = "completed"
	StatusFailed      DownloadStatus = "failed"
	StatusCancelled   DownloadStatus = "cancelled"
)

func isActiveDownloadStatus(s DownloadStatus) bool {
	return s == StatusDownloading || s == StatusScanning || s == StatusExtracting
}

// DownloadProgressEvent is payload emitted to frontend
type DownloadProgressEvent struct {
	DownloadID       string         `json:"downloadId"`
	GameID           int64          `json:"gameId"`
	GameTitle        string         `json:"gameTitle"`
	CoverImage       string         `json:"coverImage,omitempty"`
	DownloadedBytes  int64          `json:"downloadedBytes"`
	TotalBytes       int64          `json:"totalBytes"`
	ProgressPercent  float64        `json:"progressPercent"`
	SpeedBytesPerSec int64          `json:"speedBytesPerSec"`
	SpeedDisplay     string         `json:"speedDisplay"`
	ETASSeconds      int64          `json:"etaSeconds"`
	ETADisplay       string         `json:"etaDisplay"`
	Status           DownloadStatus `json:"status"`
	CurrentFile      string         `json:"currentFile"`
	FileIndex        int            `json:"fileIndex"`
	TotalFiles       int            `json:"totalFiles"`
	LocalPath        string         `json:"localPath"`
	ErrorMessage     string         `json:"errorMessage,omitempty"`
	IsTorrent        bool           `json:"isTorrent"`
	MagnetURI        string         `json:"magnetUri,omitempty"`
	TorrentSeeds     int            `json:"torrentSeeds"`
	TorrentPeers     int            `json:"torrentPeers"`
	IsDDL                 bool   `json:"isDdl"`
	DDLHost               string `json:"ddlHost,omitempty"`
	CurrentPart           int    `json:"currentPart,omitempty"`
	TotalParts            int    `json:"totalParts,omitempty"`
	IsP2P                 bool   `json:"isP2p"`
	CommunityRoomID       string `json:"communityRoomId,omitempty"`
	CommunityShareID      string `json:"communityShareId,omitempty"`
	CommunityManifestHash string `json:"communityManifestHash,omitempty"`
	ContentCategory       string `json:"contentCategory,omitempty"`
	P2PSeeds              int    `json:"p2pSeeds"`
	P2PPeers              int    `json:"p2pPeers"`
}

type DownloadTask struct {
	ID              string
	GameID          int64
	GameTitle       string
	CoverImage      string
	RemotePath      string
	LocalPath       string
	IsDirectory     bool
	TotalBytes      int64
	DownloadedBytes atomic.Int64
	Status          DownloadStatus
	ErrorMessage    string

	// Torrent fields
	IsTorrent    bool
	MagnetURI    string
	TorrentSeeds int
	TorrentPeers int

	// DDL fields
	IsDDL        bool
	DDLHost      string
	URIs         []string
	CurrentPart  atomic.Int32
	TotalParts   int

	// Community P2P fields
	IsP2P                 bool
	CommunityRoomID       string
	CommunityShareID      string
	CommunityManifestHash string
	ContentCategory       string
	SelectedFiles         []string
	P2PSeeds              int
	P2PPeers              int
	p2pWireBytes          atomic.Int64

	// Runtime metrics
	speedBytesPerSec  atomic.Int64
	smoothedSpeed     float64
	lastBytes         int64
	lastWireBytes     int64
	lastSampleTime    time.Time
	currentFile       string
	fileIndex         atomic.Int32
	totalFiles        int
	extractPercent    float64
	extractBytes      atomic.Int64
	extractTotalBytes int64

	cancelCtx  context.Context
	cancelFunc context.CancelFunc
	execGen    atomic.Uint64
	deleted    atomic.Bool
	limiter    *RateLimiter
	mu         sync.RWMutex
}

// resetTransferTelemetry clears transient speed and peer counters (caller must hold t.mu).
func (t *DownloadTask) resetTransferTelemetryLocked() {
	t.speedBytesPerSec.Store(0)
	t.smoothedSpeed = 0
	t.lastWireBytes = 0
	t.TorrentSeeds = 0
	t.TorrentPeers = 0
	t.P2PSeeds = 0
	t.P2PPeers = 0
	t.p2pWireBytes.Store(0)
	t.extractPercent = 0
	t.extractTotalBytes = 0
	t.extractBytes.Store(0)
}

// SetSpeedLimit dynamically updates speed limit for this task
func (t *DownloadTask) SetSpeedLimit(kbps int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.limiter != nil {
		t.limiter.SetLimit(kbps)
	} else if kbps > 0 {
		t.limiter = NewRateLimiter(kbps)
	}
}

// ToEvent generates a point-in-time snapshot event without holding the lock afterwards.
func (t *DownloadTask) ToEvent() DownloadProgressEvent {
	t.mu.RLock()
	defer t.mu.RUnlock()

	currentDownloaded := t.DownloadedBytes.Load()
	totalBytes := t.TotalBytes
	var pct float64 = 0
	if t.Status == StatusExtracting {
		if t.extractTotalBytes > 0 {
			totalBytes = t.extractTotalBytes
			currentDownloaded = t.extractBytes.Load()
			if currentDownloaded > totalBytes {
				currentDownloaded = totalBytes
			}
		}
		pct = t.extractPercent
		if pct <= 0 && t.extractTotalBytes > 0 && currentDownloaded > 0 {
			pct = (float64(currentDownloaded) / float64(t.extractTotalBytes)) * 100
		}
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
	} else {
		if totalBytes > 0 {
			pct = (float64(currentDownloaded) / float64(totalBytes)) * 100
			if pct > 100 {
				pct = 100
			}
		}
		if t.Status == StatusCompleted {
			pct = 100.0
			if totalBytes > 0 {
				currentDownloaded = totalBytes
			}
		}
	}

	speed := t.speedBytesPerSec.Load()
	var etaSec int64 = 0
	if speed > 0 && totalBytes > currentDownloaded {
		etaSec = (totalBytes - currentDownloaded) / speed
	}

	return DownloadProgressEvent{
		DownloadID:       t.ID,
		GameID:           t.GameID,
		GameTitle:        t.GameTitle,
		CoverImage:       t.CoverImage,
		DownloadedBytes:  currentDownloaded,
		TotalBytes:       totalBytes,
		ProgressPercent:  pct,
		SpeedBytesPerSec: speed,
		SpeedDisplay:     FormatSpeed(speed),
		ETASSeconds:      etaSec,
		ETADisplay:       FormatETA(etaSec),
		Status:           t.Status,
		CurrentFile:      t.currentFile,
		FileIndex:        int(t.fileIndex.Load()),
		TotalFiles:       t.totalFiles,
		LocalPath:        t.LocalPath,
		ErrorMessage:     t.ErrorMessage,
		IsTorrent:        t.IsTorrent,
		MagnetURI:        t.MagnetURI,
		TorrentSeeds:     t.TorrentSeeds,
		TorrentPeers:     t.TorrentPeers,
		IsDDL:                 t.IsDDL,
		DDLHost:               t.DDLHost,
		CurrentPart:           int(t.CurrentPart.Load()),
		TotalParts:            t.TotalParts,
		IsP2P:                 t.IsP2P,
		CommunityRoomID:       t.CommunityRoomID,
		CommunityShareID:      t.CommunityShareID,
		CommunityManifestHash: t.CommunityManifestHash,
		ContentCategory:       t.ContentCategory,
		P2PSeeds:              t.P2PSeeds,
		P2PPeers:              t.P2PPeers,
	}
}
