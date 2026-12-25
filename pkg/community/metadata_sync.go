package community

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/metadata"
)

const (
	metaBatchMaxItems       = 25
	metaHaveMaxItems        = 200
	metaChunkBytes          = 16 * 1024
	maxMetaBatchBytes       = 2 * 1024 * 1024
	maxMetaBatchChunks      = (maxMetaBatchBytes / metaChunkBytes) + 4
	metaWaitTTL             = 10 * time.Second
	metaDefaultLookupWait   = 2500 * time.Millisecond
	maxMetaInflightReqs     = 128
	maxSteamImgInflightReqs = 64
)

// MetadataP2PStats exposes live counters for P2P metadata/cache exchange.
type MetadataP2PStats struct {
	MetaReceived     int64 `json:"metaReceived"`
	MappingsReceived int64 `json:"mappingsReceived"`
	ReviewsReceived  int64 `json:"reviewsReceived"`
	ImagesReceived   int64 `json:"imagesReceived"`
	ItemsServed      int64 `json:"itemsServed"`
	BytesReceived    int64 `json:"bytesReceived"`
	BytesServed      int64 `json:"bytesServed"`
	QuorumPending    int   `json:"quorumPending"`
	RejectedInvalid  int64 `json:"rejectedInvalid"`
}

type metaHavePayload struct {
	AppIDs        []int    `json:"appIds,omitempty"`
	CanonicalKeys []string `json:"canonicalKeys,omitempty"`
}

type metaBatchPayload struct {
	Metadata []database.SteamMetadata        `json:"metadata,omitempty"`
	Mappings []database.MetadataTitleMapping `json:"mappings,omitempty"`
}

type metaReviewsReqPayload struct {
	AppID    int    `json:"appId"`
	Language string `json:"language"`
	Cursor   string `json:"cursor"`
}

type metaChunkAssembly struct {
	chunks      [][]byte
	totalChunks int
	received    int
	totalBytes  int
	createdAt   time.Time
}

type steamImgAssembly struct {
	chunks      [][]byte
	totalChunks int
	received    int
	totalBytes  int
	mimeType    string
	contentHash string
	urlKey      string
	createdAt   time.Time
}

type metaResult struct {
	meta *database.SteamMetadata
	prov database.MetadataProvenance
}

type mappingResult struct {
	appID int
	prov  database.MetadataProvenance
}

type reviewsResult struct {
	resp *metadata.SteamReviewsResponse
	prov database.MetadataProvenance
}

type steamImgResult struct {
	data []byte
	mime string
	prov database.MetadataProvenance
}

type metaSyncRequest struct {
	createdAt time.Time
	peerIDs   map[string]struct{}
	kind      string // "have" | "batch" | "reviews"
	appID     int
	canonKey  string
	lang      string
	cursor    string
	metaCh    chan metaResult
	mapCh     chan mappingResult
	revCh     chan reviewsResult
}

type steamImgWaiter struct {
	createdAt time.Time
	peerIDs   map[string]struct{}
	urlKey    string
	appID     int
	kind      string
	resCh     chan steamImgResult
}

type metadataSyncState struct {
	quorum          *QuorumCollector
	rateLimiter     *metaRateLimiter
	imageCache      *metadata.SteamImageCache
	downloadLimiter atomic.Pointer[downloader.RateLimiter]
	uploadLimiter   atomic.Pointer[downloader.RateLimiter]
	onUpdated       func(appIDs []int)

	mu            sync.Mutex
	activeReqs    map[string]*metaSyncRequest
	chunkAsm      map[string]*metaChunkAssembly
	imgWaiters    map[string]*steamImgWaiter
	imgAsm        map[string]*steamImgAssembly

	metaReceived     atomic.Int64
	mappingsReceived atomic.Int64
	reviewsReceived  atomic.Int64
	imagesReceived   atomic.Int64
	itemsServed      atomic.Int64
	bytesReceived    atomic.Int64
	bytesServed      atomic.Int64
	rejectedInvalid  atomic.Int64
}

func newMetadataSyncState() metadataSyncState {
	return metadataSyncState{
		quorum:      newQuorumCollector(),
		rateLimiter: newMetaRateLimiter(),
		activeReqs:  make(map[string]*metaSyncRequest),
		chunkAsm:    make(map[string]*metaChunkAssembly),
		imgWaiters:  make(map[string]*steamImgWaiter),
		imgAsm:      make(map[string]*steamImgAssembly),
	}
}

// SetSteamImageCache attaches the local LRU image cache for serving and storing P2P images.
func (s *CommunityService) SetSteamImageCache(c *metadata.SteamImageCache) {
	s.metaSync.mu.Lock()
	s.metaSync.imageCache = c
	s.metaSync.mu.Unlock()
}

// SetDownloadLimiter attaches the global shared download RateLimiter.
func (s *CommunityService) SetDownloadLimiter(limiter *downloader.RateLimiter) {
	s.metaSync.downloadLimiter.Store(limiter)
}

// SetMetadataUpdateHook registers a callback invoked when P2P metadata is committed or purged.
func (s *CommunityService) SetMetadataUpdateHook(fn func(appIDs []int)) {
	s.metaSync.mu.Lock()
	s.metaSync.onUpdated = fn
	s.metaSync.mu.Unlock()
}

// GetMetadataP2PStats returns a snapshot of P2P metadata/cache exchange counters.
func (s *CommunityService) GetMetadataP2PStats() MetadataP2PStats {
	return MetadataP2PStats{
		MetaReceived:     s.metaSync.metaReceived.Load(),
		MappingsReceived: s.metaSync.mappingsReceived.Load(),
		ReviewsReceived:  s.metaSync.reviewsReceived.Load(),
		ImagesReceived:   s.metaSync.imagesReceived.Load(),
		ItemsServed:      s.metaSync.itemsServed.Load(),
		BytesReceived:    s.metaSync.bytesReceived.Load(),
		BytesServed:      s.metaSync.bytesServed.Load(),
		QuorumPending:    s.metaSync.quorum.PendingCount(),
		RejectedInvalid:  s.metaSync.rejectedInvalid.Load(),
	}
}

// IsP2PEnabled implements metadata.P2PMetadataProvider.
func (s *CommunityService) IsP2PEnabled() bool {
	if s == nil || s.cfg == nil {
		return false
	}
	st := s.cfg.GetSettings()
	return st.Community.Enabled && st.MetadataP2P.Enabled
}

// IsCommunityOnly implements metadata.P2PMetadataProvider.
func (s *CommunityService) IsCommunityOnly() bool {
	if s == nil || s.cfg == nil {
		return false
	}
	return s.cfg.GetSettings().MetadataP2P.CommunityOnly
}

func gzipCompressJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gzipDecompressLimited(data []byte, maxBytes int64) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	return io.ReadAll(io.LimitReader(gr, maxBytes+1))
}

func (s *CommunityService) waitUploadLimit(n int) {
	if n <= 0 {
		return
	}
	if l := s.metaSync.uploadLimiter.Load(); l != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = l.Wait(ctx, int64(n))
		cancel()
	}
}

func (s *CommunityService) waitDownloadLimit(n int) {
	if n <= 0 {
		return
	}
	if l := s.metaSync.downloadLimiter.Load(); l != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = l.Wait(ctx, int64(n))
		cancel()
	}
}

func (s *CommunityService) notifyMetadataUpdated(appIDs []int) {
	s.metaSync.mu.Lock()
	cb := s.metaSync.onUpdated
	s.metaSync.mu.Unlock()
	if cb != nil {
		cb(appIDs)
	}
}

func (s *CommunityService) cleanupStaleMetaReqsLocked(now time.Time) {
	for id, req := range s.metaSync.activeReqs {
		if now.Sub(req.createdAt) > metaWaitTTL {
			delete(s.metaSync.activeReqs, id)
		}
	}
	for k, asm := range s.metaSync.chunkAsm {
		if now.Sub(asm.createdAt) > metaWaitTTL {
			delete(s.metaSync.chunkAsm, k)
		}
	}
	for id, w := range s.metaSync.imgWaiters {
		if now.Sub(w.createdAt) > metaWaitTTL {
			delete(s.metaSync.imgWaiters, id)
		}
	}
	for k, asm := range s.metaSync.imgAsm {
		if now.Sub(asm.createdAt) > metaWaitTTL {
			delete(s.metaSync.imgAsm, k)
		}
	}
}

func (s *CommunityService) selectLookupTargets() ([]string, bool) {
	imm, quo := s.eligibleOnlineMetadataPeers()
	if len(imm) > 0 {
		if len(imm) > 2 {
			rand.Shuffle(len(imm), func(i, j int) { imm[i], imm[j] = imm[j], imm[i] })
			imm = imm[:2]
		}
		return imm, false
	}
	if len(quo) > 0 {
		if len(quo) > 4 {
			rand.Shuffle(len(quo), func(i, j int) { quo[i], quo[j] = quo[j], quo[i] })
			quo = quo[:4]
		}
		return quo, true
	}
	return nil, false
}

// scheduleBackgroundMetadataSync kicks off a jittered hybrid sync against a newly ready peer.
func (s *CommunityService) scheduleBackgroundMetadataSync(peerID string) {
	if !s.IsP2PEnabled() {
		return
	}
	jitter := time.Duration(1500+rand.Intn(2000)) * time.Millisecond
	go func() {
		timer := time.NewTimer(jitter)
		defer timer.Stop()
		if s.ctx != nil {
			select {
			case <-s.ctx.Done():
				return
			case <-timer.C:
			}
		} else {
			<-timer.C
		}
		s.runMetadataHaveSync(peerID)
	}()
}

// TriggerMetadataSync triggers an immediate hybrid sync pass across all eligible connected peers.
func (s *CommunityService) TriggerMetadataSync() {
	if !s.IsP2PEnabled() {
		return
	}
	imm, quo := s.eligibleOnlineMetadataPeers()
	all := append(imm, quo...)
	for _, peerID := range all {
		go s.runMetadataHaveSync(peerID)
	}
}

func (s *CommunityService) runMetadataHaveSync(peerID string) {
	if s == nil || s.db == nil || s.mesh == nil || !s.IsP2PEnabled() {
		return
	}
	if !s.evaluatePeerTrust(peerID).Eligible {
		return
	}
	appIDs, keys, err := s.db.GetMissingMetadataTargets(metaHaveMaxItems)
	if err != nil || (len(appIDs) == 0 && len(keys) == 0) {
		return
	}
	gz, err := gzipCompressJSON(metaHavePayload{AppIDs: appIDs, CanonicalKeys: keys})
	if err != nil || len(gz) > metaChunkBytes*4 {
		return
	}
	reqID := uuid.NewString()
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.activeReqs) >= maxMetaInflightReqs {
		s.metaSync.mu.Unlock()
		return
	}
	s.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs:   map[string]struct{}{peerID: {}},
		kind:      "have",
	}
	s.metaSync.mu.Unlock()

	_ = s.mesh.SendCtrl(peerID, CtrlMessage{
		Type:        "meta_have_req",
		MetaReqID:   reqID,
		MetaPayload: gz,
		Compressed:  true,
	})
}

func (s *CommunityService) sendMetaBatchChunks(peerID, msgType, reqID string, raw []byte) {
	if len(raw) == 0 || len(raw) > maxMetaBatchBytes {
		return
	}
	totalChunks := (len(raw) + metaChunkBytes - 1) / metaChunkBytes
	for i := 0; i < totalChunks; i++ {
		start := i * metaChunkBytes
		end := start + metaChunkBytes
		if end > len(raw) {
			end = len(raw)
		}
		chunk := raw[start:end]
		s.waitUploadLimit(len(chunk))
		for wait := 0; wait < 100 && s.mesh.CtrlBufferedAmount(peerID) > 512*1024; wait++ {
			time.Sleep(15 * time.Millisecond)
		}
		if err := s.mesh.SendCtrl(peerID, CtrlMessage{
			Type:            msgType,
			MetaReqID:       reqID,
			MetaChunkIndex:  i,
			MetaTotalChunks: totalChunks,
			MetaPayload:     chunk,
			Compressed:      true,
		}); err != nil {
			return
		}
		s.metaSync.bytesServed.Add(int64(len(chunk)))
	}
}

func (s *CommunityService) handleMetaHaveReq(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() || msg.MetaReqID == "" || !s.metaSync.rateLimiter.AllowMeta(peerID) {
		return
	}
	if !s.evaluatePeerTrust(peerID).Eligible {
		return
	}
	raw, err := gzipDecompressLimited(msg.MetaPayload, 64*1024)
	if err != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	var req metaHavePayload
	if json.Unmarshal(raw, &req) != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	if len(req.AppIDs) > metaHaveMaxItems {
		req.AppIDs = req.AppIDs[:metaHaveMaxItems]
	}
	if len(req.CanonicalKeys) > metaHaveMaxItems {
		req.CanonicalKeys = req.CanonicalKeys[:metaHaveMaxItems]
	}
	haveIDs, haveKeys, err := s.db.GetAvailableMetadataMatches(req.AppIDs, req.CanonicalKeys)
	if err != nil || (len(haveIDs) == 0 && len(haveKeys) == 0) {
		return
	}
	gz, err := gzipCompressJSON(metaHavePayload{AppIDs: haveIDs, CanonicalKeys: haveKeys})
	if err != nil || len(gz) > metaChunkBytes*4 {
		return
	}
	_ = s.mesh.SendCtrl(peerID, CtrlMessage{
		Type:        "meta_have_resp",
		MetaReqID:   msg.MetaReqID,
		MetaPayload: gz,
		Compressed:  true,
	})
}

func (s *CommunityService) handleMetaHaveResp(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() || msg.MetaReqID == "" {
		return
	}
	s.metaSync.mu.Lock()
	req := s.metaSync.activeReqs[msg.MetaReqID]
	if req == nil || req.kind != "have" {
		s.metaSync.mu.Unlock()
		return
	}
	if _, ok := req.peerIDs[peerID]; !ok {
		s.metaSync.mu.Unlock()
		return
	}
	delete(s.metaSync.activeReqs, msg.MetaReqID)
	s.metaSync.mu.Unlock()

	raw, err := gzipDecompressLimited(msg.MetaPayload, 64*1024)
	if err != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	var resp metaHavePayload
	if json.Unmarshal(raw, &resp) != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	if len(resp.AppIDs) == 0 && len(resp.CanonicalKeys) == 0 {
		return
	}
	if len(resp.AppIDs) > metaBatchMaxItems {
		resp.AppIDs = resp.AppIDs[:metaBatchMaxItems]
	}
	if len(resp.CanonicalKeys) > metaBatchMaxItems {
		resp.CanonicalKeys = resp.CanonicalKeys[:metaBatchMaxItems]
	}
	s.requestMetaBatch(peerID, resp.AppIDs, resp.CanonicalKeys)
}

func (s *CommunityService) requestMetaBatch(peerID string, appIDs []int, keys []string) {
	gz, err := gzipCompressJSON(metaHavePayload{AppIDs: appIDs, CanonicalKeys: keys})
	if err != nil {
		return
	}
	reqID := uuid.NewString()
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.activeReqs) >= maxMetaInflightReqs {
		s.metaSync.mu.Unlock()
		return
	}
	s.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs:   map[string]struct{}{peerID: {}},
		kind:      "batch",
	}
	s.metaSync.mu.Unlock()

	_ = s.mesh.SendCtrl(peerID, CtrlMessage{
		Type:        "meta_batch_req",
		MetaReqID:   reqID,
		MetaPayload: gz,
		Compressed:  true,
	})
}

func (s *CommunityService) handleMetaBatchReq(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() || msg.MetaReqID == "" || !s.metaSync.rateLimiter.AllowMeta(peerID) {
		return
	}
	if !s.evaluatePeerTrust(peerID).Eligible {
		return
	}
	raw, err := gzipDecompressLimited(msg.MetaPayload, 32*1024)
	if err != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	var req metaHavePayload
	if json.Unmarshal(raw, &req) != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	if len(req.AppIDs) > metaBatchMaxItems {
		req.AppIDs = req.AppIDs[:metaBatchMaxItems]
	}
	if len(req.CanonicalKeys) > metaBatchMaxItems {
		req.CanonicalKeys = req.CanonicalKeys[:metaBatchMaxItems]
	}
	metas, mappings, err := s.db.GetSteamMetadataBatch(req.AppIDs, req.CanonicalKeys)
	if err != nil || (len(metas) == 0 && len(mappings) == 0) {
		return
	}
	gz, err := gzipCompressJSON(metaBatchPayload{Metadata: metas, Mappings: mappings})
	if err != nil || len(gz) > maxMetaBatchBytes {
		return
	}
	s.metaSync.itemsServed.Add(int64(len(metas) + len(mappings)))
	go s.sendMetaBatchChunks(peerID, "meta_batch_chunk", msg.MetaReqID, gz)
}

func (s *CommunityService) assembleMetaChunk(peerID string, msg CtrlMessage) ([]byte, *metaSyncRequest, bool) {
	if msg.MetaReqID == "" || msg.MetaTotalChunks <= 0 || msg.MetaTotalChunks > maxMetaBatchChunks {
		return nil, nil, false
	}
	if msg.MetaChunkIndex < 0 || msg.MetaChunkIndex >= msg.MetaTotalChunks {
		return nil, nil, false
	}
	if len(msg.MetaPayload) == 0 || len(msg.MetaPayload) > metaChunkBytes {
		return nil, nil, false
	}

	s.metaSync.mu.Lock()
	defer s.metaSync.mu.Unlock()
	now := time.Now()
	s.cleanupStaleMetaReqsLocked(now)

	req := s.metaSync.activeReqs[msg.MetaReqID]
	if req == nil {
		return nil, nil, false
	}
	if _, ok := req.peerIDs[peerID]; !ok {
		return nil, nil, false
	}

	asmKey := msg.MetaReqID + ":" + peerID
	asm := s.metaSync.chunkAsm[asmKey]
	if asm == nil {
		asm = &metaChunkAssembly{
			chunks:      make([][]byte, msg.MetaTotalChunks),
			totalChunks: msg.MetaTotalChunks,
			createdAt:   now,
		}
		s.metaSync.chunkAsm[asmKey] = asm
	}
	if asm.totalChunks != msg.MetaTotalChunks {
		delete(s.metaSync.chunkAsm, asmKey)
		return nil, nil, false
	}
	if asm.chunks[msg.MetaChunkIndex] == nil {
		if asm.totalBytes+len(msg.MetaPayload) > maxMetaBatchBytes {
			delete(s.metaSync.chunkAsm, asmKey)
			return nil, nil, false
		}
		cp := make([]byte, len(msg.MetaPayload))
		copy(cp, msg.MetaPayload)
		asm.chunks[msg.MetaChunkIndex] = cp
		asm.received++
		asm.totalBytes += len(cp)
	}
	if asm.received < asm.totalChunks {
		return nil, req, false
	}
	out := make([]byte, 0, asm.totalBytes)
	for _, c := range asm.chunks {
		out = append(out, c...)
	}
	delete(s.metaSync.chunkAsm, asmKey)
	return out, req, true
}

func (s *CommunityService) handleMetaBatchChunk(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() {
		return
	}
	trust := s.evaluatePeerTrust(peerID)
	if !trust.Eligible {
		return
	}
	s.waitDownloadLimit(len(msg.MetaPayload))
	s.metaSync.bytesReceived.Add(int64(len(msg.MetaPayload)))

	full, req, done := s.assembleMetaChunk(peerID, msg)
	if !done || req == nil || req.kind != "batch" {
		return
	}
	raw, err := gzipDecompressLimited(full, maxMetaBatchBytes*2)
	if err != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	var batch metaBatchPayload
	if json.Unmarshal(raw, &batch) != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}

	prov := database.MetadataProvenance{
		Source:    trust.Source,
		PeerID:    peerID,
		RoomID:    trust.RoomID,
		TrustRank: trust.TrustRank,
	}
	quorumNeed := s.metadataQuorumThreshold()
	updatedAppIDs := make([]int, 0, len(batch.Metadata))

	for i := range batch.Metadata {
		clean, sanErr := metadata.ValidateAndSanitizeP2PMetadata(&batch.Metadata[i])
		if sanErr != nil {
			s.metaSync.rejectedInvalid.Add(1)
			continue
		}
		var accepted *database.SteamMetadata
		if trust.NeedsQuorum {
			fp := metadata.FingerprintMetadata(clean)
			key := "meta:" + itoa(clean.AppID)
			if ok, payload := s.metaSync.quorum.Vote(key, fp, peerID, clean, quorumNeed); ok {
				if m, castOK := payload.(*database.SteamMetadata); castOK {
					accepted = m
				}
			}
		} else {
			accepted = clean
		}
		if accepted != nil {
			if applied, err := s.db.UpsertSteamMetadataWithTrust(*accepted, prov); err == nil && applied {
				s.metaSync.metaReceived.Add(1)
				updatedAppIDs = append(updatedAppIDs, accepted.AppID)
				if s.steamService != nil {
					s.steamService.RecordP2PItem(0, accepted.Title, accepted.AppID, "Получено из сообщества")
				}
			}
			if req.metaCh != nil && accepted.AppID == req.appID {
				select {
				case req.metaCh <- metaResult{meta: accepted, prov: prov}:
				default:
				}
			}
		}
	}

	for _, mpIn := range batch.Mappings {
		mp, ok := metadata.ValidateAndSanitizeP2PMapping(mpIn)
		if !ok {
			s.metaSync.rejectedInvalid.Add(1)
			continue
		}
		var accepted *database.MetadataTitleMapping
		if trust.NeedsQuorum {
			fp := metadata.FingerprintMapping(mp.CanonicalKey, mp.AppID)
			key := "map:" + mp.CanonicalKey
			if reached, payload := s.metaSync.quorum.Vote(key, fp, peerID, &mp, quorumNeed); reached {
				if m, castOK := payload.(*database.MetadataTitleMapping); castOK {
					accepted = m
				}
			}
		} else {
			mpCopy := mp
			accepted = &mpCopy
		}
		if accepted != nil {
			if applied, err := s.db.UpsertTitleMappingWithTrust(*accepted, prov); err == nil && applied {
				s.metaSync.mappingsReceived.Add(1)
				_, _ = s.db.LinkUnsyncedGamesByMapping(*accepted)
				updatedAppIDs = append(updatedAppIDs, accepted.AppID)
			}
			if req.mapCh != nil && (strings.EqualFold(accepted.CanonicalKey, req.canonKey) || req.canonKey == "") {
				select {
				case req.mapCh <- mappingResult{appID: accepted.AppID, prov: prov}:
				default:
				}
			}
		}
	}

	if len(updatedAppIDs) > 0 {
		s.notifyMetadataUpdated(updatedAppIDs)
	}
}

func (s *CommunityService) handleMetaReviewsReq(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() || msg.MetaReqID == "" || !s.metaSync.rateLimiter.AllowMeta(peerID) {
		return
	}
	if !s.evaluatePeerTrust(peerID).Eligible {
		return
	}
	var req metaReviewsReqPayload
	if json.Unmarshal(msg.MetaPayload, &req) != nil || req.AppID <= 0 {
		return
	}
	lang := strings.ToLower(strings.TrimSpace(req.Language))
	if lang == "" {
		lang = "russian"
	}
	cursor := strings.TrimSpace(req.Cursor)
	if cursor == "" {
		cursor = "*"
	}
	cacheKey := itoa(req.AppID) + ":" + lang + ":" + cursor
	rawJSON, ok := s.db.GetSteamReviewsCache(cacheKey, 7*24*3600)
	if !ok || rawJSON == "" {
		return
	}
	var resp metadata.SteamReviewsResponse
	if json.Unmarshal([]byte(rawJSON), &resp) != nil {
		return
	}
	gz, err := gzipCompressJSON(&resp)
	if err != nil || len(gz) > maxMetaBatchBytes {
		return
	}
	s.metaSync.itemsServed.Add(1)
	go s.sendMetaBatchChunks(peerID, "meta_reviews_resp", msg.MetaReqID, gz)
}

func (s *CommunityService) handleMetaReviewsResp(peerID string, msg CtrlMessage) {
	if !s.IsP2PEnabled() {
		return
	}
	trust := s.evaluatePeerTrust(peerID)
	if !trust.Eligible {
		return
	}
	s.waitDownloadLimit(len(msg.MetaPayload))
	s.metaSync.bytesReceived.Add(int64(len(msg.MetaPayload)))

	full, req, done := s.assembleMetaChunk(peerID, msg)
	if !done || req == nil || req.kind != "reviews" {
		return
	}
	raw, err := gzipDecompressLimited(full, maxMetaBatchBytes)
	if err != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	var parsed metadata.SteamReviewsResponse
	if json.Unmarshal(raw, &parsed) != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	clean, sanErr := metadata.ValidateAndSanitizeP2PReviews(&parsed)
	if sanErr != nil {
		s.metaSync.rejectedInvalid.Add(1)
		return
	}
	prov := database.MetadataProvenance{
		Source:    trust.Source,
		PeerID:    peerID,
		RoomID:    trust.RoomID,
		TrustRank: trust.TrustRank,
	}
	var accepted *metadata.SteamReviewsResponse
	if trust.NeedsQuorum {
		fp := metadata.FingerprintReviews(req.appID, req.lang, req.cursor, clean)
		key := "rev:" + itoa(req.appID) + ":" + req.lang + ":" + req.cursor
		if ok, payload := s.metaSync.quorum.Vote(key, fp, peerID, clean, s.metadataQuorumThreshold()); ok {
			if r, castOK := payload.(*metadata.SteamReviewsResponse); castOK {
				accepted = r
			}
		}
	} else {
		accepted = clean
	}
	if accepted != nil {
		s.metaSync.reviewsReceived.Add(1)
		if req.revCh != nil {
			select {
			case req.revCh <- reviewsResult{resp: accepted, prov: prov}:
			default:
			}
		}
	}
}

func (s *CommunityService) handleIncomingSteamImage(fromPeerID string, frame MediaFrame) {
	switch frame.Type {
	case "steam_img_req":
		if !s.IsP2PEnabled() || frame.ReqID == "" || frame.URLKey == "" {
			return
		}
		// Strictly block images over TURN relay connections (direct P2P only).
		if s.mesh.IsRelayed(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "direct_p2p_required"})
			return
		}
		if !s.metaSync.rateLimiter.AllowImage(fromPeerID) {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "rate_limited"})
			return
		}
		if !s.evaluatePeerTrust(fromPeerID).Eligible {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "unauthorized"})
			return
		}
		s.metaSync.mu.Lock()
		ic := s.metaSync.imageCache
		s.metaSync.mu.Unlock()
		if ic == nil {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "unavailable"})
			return
		}
		data, mime, hash, err := ic.ReadLocalByURL(frame.URLKey)
		if err != nil || len(data) == 0 {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "not_found"})
			return
		}
		if cleaned, cleanMime, sanErr := metadata.SanitizeSafeImageBytes(data, metadata.MaxScreenshotCacheBytes); sanErr == nil {
			data = cleaned
			mime = cleanMime
		} else {
			_ = s.mesh.SendMedia(fromPeerID, MediaFrame{Type: "steam_img_err", ReqID: frame.ReqID, URLKey: frame.URLKey, Error: "invalid_media"})
			return
		}
		s.metaSync.itemsServed.Add(1)
		go func(dstPeer, reqID, urlKey, mime, hash string, payload []byte) {
			totalChunks := (len(payload) + MediaChunkBytes - 1) / MediaChunkBytes
			for i := 0; i < totalChunks; i++ {
				start := i * MediaChunkBytes
				end := start + MediaChunkBytes
				if end > len(payload) {
					end = len(payload)
				}
				chunk := payload[start:end]
				s.waitUploadLimit(len(chunk))
				for wait := 0; wait < 150 && s.mesh.MediaBufferedAmount(dstPeer) > 1024*1024; wait++ {
					time.Sleep(15 * time.Millisecond)
				}
				if err := s.mesh.SendMedia(dstPeer, MediaFrame{
					Type:        "steam_img_chunk",
					ReqID:       reqID,
					URLKey:      urlKey,
					MimeType:    mime,
					ContentHash: hash,
					TotalSize:   len(payload),
					ChunkIndex:  i,
					TotalChunk:  totalChunks,
					Data:        chunk,
				}); err != nil {
					return
				}
				s.metaSync.bytesServed.Add(int64(len(chunk)))
			}
		}(fromPeerID, frame.ReqID, frame.URLKey, mime, hash, data)

	case "steam_img_chunk":
		if !s.IsP2PEnabled() || frame.ReqID == "" {
			return
		}
		trust := s.evaluatePeerTrust(fromPeerID)
		if !trust.Eligible {
			return
		}
		if frame.TotalChunk <= 0 || frame.TotalChunk > maxMediaChunks || frame.TotalSize <= 0 || frame.TotalSize > MaxMediaImageBytes {
			return
		}
		if frame.ChunkIndex < 0 || frame.ChunkIndex >= frame.TotalChunk || len(frame.Data) == 0 || len(frame.Data) > MediaChunkBytes {
			return
		}
		s.waitDownloadLimit(len(frame.Data))
		s.metaSync.bytesReceived.Add(int64(len(frame.Data)))

		now := time.Now()
		s.metaSync.mu.Lock()
		s.cleanupStaleMetaReqsLocked(now)
		w := s.metaSync.imgWaiters[frame.ReqID]
		if w == nil {
			s.metaSync.mu.Unlock()
			return
		}
		if _, ok := w.peerIDs[fromPeerID]; !ok {
			s.metaSync.mu.Unlock()
			return
		}
		asmKey := frame.ReqID + ":" + fromPeerID
		asm := s.metaSync.imgAsm[asmKey]
		if asm == nil {
			asm = &steamImgAssembly{
				chunks:      make([][]byte, frame.TotalChunk),
				totalChunks: frame.TotalChunk,
				mimeType:    frame.MimeType,
				contentHash: frame.ContentHash,
				urlKey:      w.urlKey,
				createdAt:   now,
			}
			s.metaSync.imgAsm[asmKey] = asm
		}
		if asm.totalChunks != frame.TotalChunk {
			delete(s.metaSync.imgAsm, asmKey)
			s.metaSync.mu.Unlock()
			return
		}
		var completed []byte
		if asm.chunks[frame.ChunkIndex] == nil {
			if asm.totalBytes+len(frame.Data) > MaxMediaImageBytes {
				delete(s.metaSync.imgAsm, asmKey)
				s.metaSync.mu.Unlock()
				return
			}
			cp := make([]byte, len(frame.Data))
			copy(cp, frame.Data)
			asm.chunks[frame.ChunkIndex] = cp
			asm.received++
			asm.totalBytes += len(cp)
			if asm.received == asm.totalChunks {
				completed = make([]byte, 0, asm.totalBytes)
				for _, c := range asm.chunks {
					completed = append(completed, c...)
				}
				delete(s.metaSync.imgAsm, asmKey)
			}
		}
		s.metaSync.mu.Unlock()

		if len(completed) == 0 {
			return
		}
		cleaned, cleanMime, sanErr := metadata.SanitizeSafeImageBytes(completed, metadata.MaxScreenshotCacheBytes)
		if sanErr != nil {
			s.metaSync.rejectedInvalid.Add(1)
			return
		}
		sum := blake3.Sum256(cleaned)
		digest := hex.EncodeToString(sum[:])

		prov := database.MetadataProvenance{
			Source:    trust.Source,
			PeerID:    fromPeerID,
			RoomID:    trust.RoomID,
			TrustRank: trust.TrustRank,
		}
		var accepted []byte
		if trust.NeedsQuorum {
			key := "img:" + w.urlKey
			if ok, payload := s.metaSync.quorum.Vote(key, digest, fromPeerID, cleaned, s.metadataQuorumThreshold()); ok {
				if b, castOK := payload.([]byte); castOK {
					accepted = b
				}
			}
		} else {
			accepted = cleaned
		}
		if len(accepted) > 0 {
			s.metaSync.imagesReceived.Add(1)
			select {
			case w.resCh <- steamImgResult{data: accepted, mime: cleanMime, prov: prov}:
			default:
			}
		}
	}
}

// LookupMetadata implements metadata.P2PMetadataProvider.
func (s *CommunityService) LookupMetadata(ctx context.Context, appID int) (*database.SteamMetadata, database.MetadataProvenance, bool) {
	if !s.IsP2PEnabled() || appID == 0 || s.mesh == nil {
		return nil, database.MetadataProvenance{}, false
	}
	targets, _ := s.selectLookupTargets()
	if len(targets) == 0 {
		return nil, database.MetadataProvenance{}, false
	}
	gz, err := gzipCompressJSON(metaHavePayload{AppIDs: []int{appID}})
	if err != nil {
		return nil, database.MetadataProvenance{}, false
	}
	reqID := uuid.NewString()
	ch := make(chan metaResult, 1)
	peerSet := make(map[string]struct{}, len(targets))
	for _, p := range targets {
		peerSet[p] = struct{}{}
	}
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.activeReqs) >= maxMetaInflightReqs {
		s.metaSync.mu.Unlock()
		return nil, database.MetadataProvenance{}, false
	}
	s.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs:   peerSet,
		kind:      "batch",
		appID:     appID,
		metaCh:    ch,
	}
	s.metaSync.mu.Unlock()
	defer func() {
		s.metaSync.mu.Lock()
		delete(s.metaSync.activeReqs, reqID)
		s.metaSync.mu.Unlock()
	}()

	for _, p := range targets {
		_ = s.mesh.SendCtrl(p, CtrlMessage{
			Type:        "meta_batch_req",
			MetaReqID:   reqID,
			MetaPayload: gz,
			Compressed:  true,
		})
	}
	select {
	case res := <-ch:
		return res.meta, res.prov, res.meta != nil
	case <-ctx.Done():
		return nil, database.MetadataProvenance{}, false
	case <-time.After(metaDefaultLookupWait):
		return nil, database.MetadataProvenance{}, false
	}
}

// LookupTitleMapping implements metadata.P2PMetadataProvider.
func (s *CommunityService) LookupTitleMapping(ctx context.Context, canonicalKey, searchTitle string) (int, database.MetadataProvenance, bool) {
	ck := strings.ToLower(strings.TrimSpace(canonicalKey))
	if !s.IsP2PEnabled() || ck == "" || s.mesh == nil {
		return 0, database.MetadataProvenance{}, false
	}
	targets, _ := s.selectLookupTargets()
	if len(targets) == 0 {
		return 0, database.MetadataProvenance{}, false
	}
	gz, err := gzipCompressJSON(metaHavePayload{CanonicalKeys: []string{ck}})
	if err != nil {
		return 0, database.MetadataProvenance{}, false
	}
	reqID := uuid.NewString()
	ch := make(chan mappingResult, 1)
	peerSet := make(map[string]struct{}, len(targets))
	for _, p := range targets {
		peerSet[p] = struct{}{}
	}
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.activeReqs) >= maxMetaInflightReqs {
		s.metaSync.mu.Unlock()
		return 0, database.MetadataProvenance{}, false
	}
	s.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs:   peerSet,
		kind:      "batch",
		canonKey:  ck,
		mapCh:     ch,
	}
	s.metaSync.mu.Unlock()
	defer func() {
		s.metaSync.mu.Lock()
		delete(s.metaSync.activeReqs, reqID)
		s.metaSync.mu.Unlock()
	}()

	for _, p := range targets {
		_ = s.mesh.SendCtrl(p, CtrlMessage{
			Type:        "meta_batch_req",
			MetaReqID:   reqID,
			MetaPayload: gz,
			Compressed:  true,
		})
	}
	select {
	case res := <-ch:
		return res.appID, res.prov, res.appID != 0
	case <-ctx.Done():
		return 0, database.MetadataProvenance{}, false
	case <-time.After(metaDefaultLookupWait):
		return 0, database.MetadataProvenance{}, false
	}
}

// LookupReviews implements metadata.P2PMetadataProvider.
func (s *CommunityService) LookupReviews(ctx context.Context, appID int, lang, cursor string) (*metadata.SteamReviewsResponse, database.MetadataProvenance, bool) {
	if !s.IsP2PEnabled() || appID <= 0 || s.mesh == nil {
		return nil, database.MetadataProvenance{}, false
	}
	targets, _ := s.selectLookupTargets()
	if len(targets) == 0 {
		return nil, database.MetadataProvenance{}, false
	}
	payload, err := json.Marshal(metaReviewsReqPayload{AppID: appID, Language: lang, Cursor: cursor})
	if err != nil {
		return nil, database.MetadataProvenance{}, false
	}
	reqID := uuid.NewString()
	ch := make(chan reviewsResult, 1)
	peerSet := make(map[string]struct{}, len(targets))
	for _, p := range targets {
		peerSet[p] = struct{}{}
	}
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.activeReqs) >= maxMetaInflightReqs {
		s.metaSync.mu.Unlock()
		return nil, database.MetadataProvenance{}, false
	}
	s.metaSync.activeReqs[reqID] = &metaSyncRequest{
		createdAt: time.Now(),
		peerIDs:   peerSet,
		kind:      "reviews",
		appID:     appID,
		lang:      lang,
		cursor:    cursor,
		revCh:     ch,
	}
	s.metaSync.mu.Unlock()
	defer func() {
		s.metaSync.mu.Lock()
		delete(s.metaSync.activeReqs, reqID)
		s.metaSync.mu.Unlock()
	}()

	for _, p := range targets {
		_ = s.mesh.SendCtrl(p, CtrlMessage{
			Type:        "meta_reviews_req",
			MetaReqID:   reqID,
			MetaPayload: payload,
		})
	}
	select {
	case res := <-ch:
		return res.resp, res.prov, res.resp != nil
	case <-ctx.Done():
		return nil, database.MetadataProvenance{}, false
	case <-time.After(metaDefaultLookupWait):
		return nil, database.MetadataProvenance{}, false
	}
}

// LookupImage implements metadata.P2PMetadataProvider over direct P2P (never TURN).
func (s *CommunityService) LookupImage(ctx context.Context, urlKey string, appID int, kind string) ([]byte, string, database.MetadataProvenance, bool) {
	if !s.IsP2PEnabled() || urlKey == "" || s.mesh == nil {
		return nil, "", database.MetadataProvenance{}, false
	}
	targets, _ := s.selectLookupTargets()
	directTargets := make([]string, 0, len(targets))
	for _, p := range targets {
		if !s.mesh.IsRelayed(p) {
			directTargets = append(directTargets, p)
		}
	}
	if len(directTargets) == 0 {
		return nil, "", database.MetadataProvenance{}, false
	}
	reqID := uuid.NewString()
	ch := make(chan steamImgResult, 1)
	peerSet := make(map[string]struct{}, len(directTargets))
	for _, p := range directTargets {
		peerSet[p] = struct{}{}
	}
	s.metaSync.mu.Lock()
	s.cleanupStaleMetaReqsLocked(time.Now())
	if len(s.metaSync.imgWaiters) >= maxSteamImgInflightReqs {
		s.metaSync.mu.Unlock()
		return nil, "", database.MetadataProvenance{}, false
	}
	s.metaSync.imgWaiters[reqID] = &steamImgWaiter{
		createdAt: time.Now(),
		peerIDs:   peerSet,
		urlKey:    urlKey,
		appID:     appID,
		kind:      kind,
		resCh:     ch,
	}
	s.metaSync.mu.Unlock()
	defer func() {
		s.metaSync.mu.Lock()
		delete(s.metaSync.imgWaiters, reqID)
		s.metaSync.mu.Unlock()
	}()

	for _, p := range directTargets {
		_ = s.mesh.SendMedia(p, MediaFrame{
			Type:      "steam_img_req",
			ReqID:     reqID,
			URLKey:    urlKey,
			AppID:     appID,
			AssetKind: kind,
		})
	}
	select {
	case res := <-ch:
		return res.data, res.mime, res.prov, len(res.data) > 0
	case <-ctx.Done():
		return nil, "", database.MetadataProvenance{}, false
	case <-time.After(metaDefaultLookupWait):
		return nil, "", database.MetadataProvenance{}, false
	}
}

// purgePeerMetadata atomically removes all metadata, mappings, reviews, and images attributed to a banned peer.
func (s *CommunityService) purgePeerMetadata(peerID string) {
	if s == nil || peerID == "" {
		return
	}
	s.metaSync.quorum.PurgePeer(peerID)
	if s.db == nil {
		return
	}
	report, err := s.db.PurgeMetadataByPeer(peerID)
	if err != nil {
		log.Printf("[Community/MetaP2P] Failed to purge metadata for banned peer %s: %v", peerID, err)
		return
	}
	if len(report.OrphanedHashes) > 0 {
		s.metaSync.mu.Lock()
		ic := s.metaSync.imageCache
		s.metaSync.mu.Unlock()
		if ic != nil {
			ic.DeleteOrphanedHashes(report.OrphanedHashes)
		}
	}
	if report.MetadataDeleted > 0 || report.MappingsDeleted > 0 || report.ReviewsDeleted > 0 || report.ImagesDeleted > 0 {
		log.Printf("[Community/MetaP2P] Rolled back banned peer %s (meta=%d, map=%d, rev=%d, img=%d, gamesReset=%d)",
			peerID, report.MetadataDeleted, report.MappingsDeleted, report.ReviewsDeleted, report.ImagesDeleted, report.GamesReset)
		if s.steamService != nil {
			s.steamService.ClearMemoryCache()
		}
		s.notifyMetadataUpdated(nil)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
