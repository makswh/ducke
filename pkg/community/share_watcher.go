package community

import (
	"gamevault/pkg/appevents"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gamevault/pkg/database"
)

type localShareHealth int

const (
	shareHealthOK localShareHealth = iota
	shareHealthDriveOffline
	shareHealthMissing
)

// isVolumeAvailable reports whether the underlying drive or mount point for localPath is mounted.
// This avoids treating disconnected external drives/USBs as permanently deleted shared folders.
func isVolumeAvailable(localPath string) bool {
	if localPath == "" {
		return true
	}
	if runtime.GOOS == "windows" {
		vol := filepath.VolumeName(localPath)
		if vol == "" {
			return true
		}
		target := vol
		if !strings.HasPrefix(vol, `\\`) {
			target = vol + `\`
		}
		_, err := os.Stat(target)
		return err == nil
	}

	clean := filepath.Clean(localPath)
	prefixes := []struct {
		prefix string
		depth  int // number of segments after prefix forming the mount root
	}{
		{prefix: "/mnt/", depth: 1},
		{prefix: "/Volumes/", depth: 1},
		{prefix: "/run/media/", depth: 2},
		{prefix: "/media/", depth: 2},
	}
	for _, p := range prefixes {
		if !strings.HasPrefix(clean, p.prefix) {
			continue
		}
		rest := strings.TrimPrefix(clean, p.prefix)
		parts := strings.Split(rest, "/")
		if len(parts) == 0 || parts[0] == "" {
			return true
		}
		depth := p.depth
		if len(parts) < depth {
			depth = len(parts)
		}
		mountRoot := p.prefix + strings.Join(parts[:depth], "/")
		if _, err := os.Stat(mountRoot); err != nil {
			return false
		}
		if len(parts) > depth {
			entries, err := os.ReadDir(mountRoot)
			if err != nil || len(entries) == 0 {
				return false
			}
		}
		return true
	}
	return true
}

func sampleFileIndices(n int) []int {
	if n <= 0 {
		return nil
	}
	if n <= 64 {
		idx := make([]int, n)
		for i := 0; i < n; i++ {
			idx[i] = i
		}
		return idx
	}
	seen := make(map[int]struct{}, 64)
	out := make([]int, 0, 64)
	add := func(i int) {
		if i < 0 || i >= n {
			return
		}
		if _, ok := seen[i]; ok {
			return
		}
		seen[i] = struct{}{}
		out = append(out, i)
	}
	for i := 0; i < 16; i++ {
		add(i)
	}
	for i := n - 16; i < n; i++ {
		add(i)
	}
	midStart := 16
	midSpan := n - 32
	if midSpan > 0 {
		for k := 0; k < 32; k++ {
			pos := midStart + (k*midSpan)/32
			add(pos)
		}
	}
	return out
}

// checkLocalShareHealth inspects localPath and sampled manifest files via os.Stat only
// (never opening directory watch handles, so Windows Explorer can freely rename/delete folders).
func (s *CommunityService) checkLocalShareHealth(localPath string, manifest *SharedFolderManifest) localShareHealth {
	if localPath == "" {
		return shareHealthMissing
	}
	volFn := s.volumeCheckFn
	if volFn == nil {
		volFn = isVolumeAvailable
	}

	info, err := os.Stat(localPath)
	if err != nil {
		if !volFn(localPath) {
			return shareHealthDriveOffline
		}
		return shareHealthMissing
	}
	if !info.IsDir() {
		return shareHealthMissing
	}

	if manifest != nil && len(manifest.Files) > 0 {
		for _, i := range sampleFileIndices(len(manifest.Files)) {
			fe := manifest.Files[i]
			fp := filepath.Join(localPath, filepath.FromSlash(fe.RelPath))
			fi, ferr := os.Stat(fp)
			if ferr != nil || !fi.Mode().IsRegular() || fi.Size() != fe.Size {
				if !volFn(localPath) {
					return shareHealthDriveOffline
				}
				return shareHealthMissing
			}
		}
	}
	return shareHealthOK
}

type shareHealthState struct {
	mu             sync.Mutex
	missingStrikes map[string]int
	drivePaused    map[string]bool
}

func newShareHealthState() *shareHealthState {
	return &shareHealthState{
		missingStrikes: make(map[string]int),
		drivePaused:    make(map[string]bool),
	}
}

func (h *shareHealthState) IsDrivePaused(shareID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.drivePaused[shareID]
}

func (h *shareHealthState) SetDrivePaused(shareID string, paused bool) (wasPaused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	wasPaused = h.drivePaused[shareID]
	if paused {
		if h.drivePaused == nil {
			h.drivePaused = make(map[string]bool)
		}
		h.drivePaused[shareID] = true
	} else {
		delete(h.drivePaused, shareID)
	}
	return wasPaused
}

func (h *shareHealthState) SetDrivePausedAndResetStrikes(shareID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drivePaused == nil {
		h.drivePaused = make(map[string]bool)
	}
	h.drivePaused[shareID] = true
	delete(h.missingStrikes, shareID)
}

func (h *shareHealthState) Clear(shareID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.missingStrikes, shareID)
	delete(h.drivePaused, shareID)
}

func (h *shareHealthState) IncrementMissingStrike(shareID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.missingStrikes == nil {
		h.missingStrikes = make(map[string]int)
	}
	h.missingStrikes[shareID]++
	return h.missingStrikes[shareID]
}

func (h *shareHealthState) ResetStrikes(shareID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.missingStrikes, shareID)
}

func (h *shareHealthState) SetMissingStrike(shareID string, count int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.missingStrikes == nil {
		h.missingStrikes = make(map[string]int)
	}
	h.missingStrikes[shareID] = count
}

func (h *shareHealthState) MarkOK(shareID string) (wasPaused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.missingStrikes, shareID)
	wasPaused = h.drivePaused[shareID]
	if wasPaused {
		delete(h.drivePaused, shareID)
	}
	return wasPaused
}

func (h *shareHealthState) ConsumeMissingStrike(shareID string, immediate bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.missingStrikes == nil {
		h.missingStrikes = make(map[string]int)
	}
	h.missingStrikes[shareID]++
	if immediate || h.missingStrikes[shareID] >= 2 {
		delete(h.missingStrikes, shareID)
		return true
	}
	return false
}

func (s *CommunityService) shareHealthState() *shareHealthState {
	if s.shareHealth == nil {
		s.shareHealth = newShareHealthState()
	}
	return s.shareHealth
}

func (s *CommunityService) isShareDrivePaused(shareID string) bool {
	return s.shareHealthState().IsDrivePaused(shareID)
}

func (s *CommunityService) clearShareHealthState(shareID string) {
	s.shareHealthState().Clear(shareID)
}

func (s *CommunityService) shareHealthLoop() {
	interval := s.shareHealthInterval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.CheckLocalSharesHealth(false)
		}
	}
}

// CheckLocalSharesHealth checks all locally stored shares without holding open directory handles.
// When immediate is false, missing folders require 2 consecutive misses before removal/unseeding.
func (s *CommunityService) CheckLocalSharesHealth(immediate bool) {
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return
	}
	for _, r := range rooms {
		shares, err := s.db.GetRoomShares(r.RoomID)
		if err != nil {
			continue
		}
		for _, rec := range shares {
			if rec.LocalPath == "" {
				continue
			}
			var manifest SharedFolderManifest
			haveManifest := json.Unmarshal([]byte(rec.ManifestJSON), &manifest) == nil
			var mPtr *SharedFolderManifest
			if haveManifest {
				mPtr = &manifest
			}
			switch s.checkLocalShareHealth(rec.LocalPath, mPtr) {
			case shareHealthOK:
				if s.shareHealthState().MarkOK(rec.ShareID) {
					s.handleDriveReturned(rec, mPtr)
				}
			case shareHealthDriveOffline:
				s.shareHealthState().ResetStrikes(rec.ShareID)
				s.handleDriveOffline(rec, mPtr)
			case shareHealthMissing:
				if s.shareHealthState().ConsumeMissingStrike(rec.ShareID, immediate) {
					s.handleMissingLocalShare(rec, mPtr)
				}
			}
		}
	}
}

// VerifySingleShareNow performs an immediate health check for shareID (e.g. after ENOENT in servePiece).
func (s *CommunityService) VerifySingleShareNow(shareID string) {
	rec, err := s.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.LocalPath == "" {
		return
	}
	var manifest SharedFolderManifest
	var mPtr *SharedFolderManifest
	if json.Unmarshal([]byte(rec.ManifestJSON), &manifest) == nil {
		mPtr = &manifest
	}
	switch s.checkLocalShareHealth(rec.LocalPath, mPtr) {
	case shareHealthDriveOffline:
		s.shareHealthState().ResetStrikes(rec.ShareID)
		s.handleDriveOffline(*rec, mPtr)
	case shareHealthMissing:
		s.handleMissingLocalShare(*rec, mPtr)
	}
}

func (s *CommunityService) unregisterLocalSeederIfUnused(manifestHash, excludeShareID string) {
	if s.transfer == nil || manifestHash == "" {
		return
	}
	shares, err := s.db.GetSharesByManifestHash(manifestHash)
	if err == nil {
		for _, other := range shares {
			if other.ShareID == excludeShareID {
				continue
			}
			if other.IsSeeding && other.LocalPath != "" && !s.isShareDrivePaused(other.ShareID) {
				return
			}
		}
	}
	s.transfer.UnregisterLocalSeeder(manifestHash)
}

func (s *CommunityService) clearRemoteSeedersIfUnused(manifestHash string) {
	if s.transfer == nil || manifestHash == "" {
		return
	}
	shares, err := s.db.GetSharesByManifestHash(manifestHash)
	if err == nil && len(shares) > 0 {
		return
	}
	s.transfer.ClearRemoteSeeders(manifestHash)
}

func (s *CommunityService) handleDriveOffline(rec database.CommunityShareRecord, manifest *SharedFolderManifest) {
	if s.shareHealthState().SetDrivePaused(rec.ShareID, true) {
		return
	}
	s.unregisterLocalSeederIfUnused(rec.ManifestHash, rec.ShareID)
	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil && manifest != nil {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    false,
		}, "")
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
}

func (s *CommunityService) handleDriveReturned(rec database.CommunityShareRecord, manifest *SharedFolderManifest) {
	if rec.IsSeeding && manifest != nil && len(manifest.PieceHashes) == manifest.PieceCount && s.transfer != nil {
		s.transfer.RegisterLocalSeeder(manifest, rec.LocalPath)
		if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil {
			compactJSON, _ := json.Marshal(manifest.CompactCopy())
			s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
				Type:         "share_announce",
				RoomID:       rec.RoomID,
				ShareID:      rec.ShareID,
				ManifestHash: rec.ManifestHash,
				ShareJSON:    compactJSON,
				IsSeeding:    true,
			}, "")
			for _, pid := range s.mesh.ConnectedRoomPeers(roomRec.RendezvousID) {
				s.transfer.SendHaveNotification(pid, rec.ManifestHash, manifest.PieceCount)
			}
		}
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
}

func (s *CommunityService) handleMissingLocalShare(rec database.CommunityShareRecord, manifest *SharedFolderManifest) {
	s.clearShareHealthState(rec.ShareID)
	if rec.OwnerPeerID == s.id.PeerID {
		hasOtherSeeders := s.transfer != nil && s.transfer.HasOtherOnlineSeeders(rec.ManifestHash)
		if !hasOtherSeeders {
			_ = s.DeleteSharedFolder(rec.RoomID, rec.ShareID)
			return
		}
	}

	s.unregisterLocalSeederIfUnused(rec.ManifestHash, rec.ShareID)
	_ = s.db.ClearShareLocalPath(rec.ShareID)
	if roomRec, _ := s.db.GetCommunityRoom(rec.RoomID); roomRec != nil && manifest != nil {
		compactJSON, _ := json.Marshal(manifest.CompactCopy())
		s.mesh.BroadcastCtrl(roomRec.RendezvousID, CtrlMessage{
			Type:         "share_announce",
			RoomID:       rec.RoomID,
			ShareID:      rec.ShareID,
			ManifestHash: rec.ManifestHash,
			ShareJSON:    compactJSON,
			IsSeeding:    false,
		}, "")
	}
	if s.emit != nil {
		s.emit(appevents.CommunitySharesUpdated, rec.RoomID)
	}
}
