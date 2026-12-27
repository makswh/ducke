package downloader

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/downloader/ddl"
)

var (
	ddlStreamHTTPClientOnce sync.Once
	ddlStreamHTTPClient     *http.Client
)

func getDDLStreamClient() *http.Client {
	ddlStreamHTTPClientOnce.Do(func() {
		// Timeout 0 for streaming downloads while inheriting DoH fallback & connection pooling
		ddlStreamHTTPClient = ddl.NewResilientHTTPClient(0)
	})
	return ddlStreamHTTPClient
}

func isSingleStreamOnlyHoster(hoster string) bool {
	return hoster == ddl.HosterPixelDrain ||
		hoster == ddl.Hoster1fichier ||
		hoster == ddl.HosterGoFile
}

// downloadSingleDDLFile downloads a single resolved direct URL, supporting chunked multi-stream Range or single-stream
func (dm *DownloadManager) downloadSingleDDLFile(
	ctx context.Context,
	task *DownloadTask,
	resolved *ddl.ResolvedItem,
	localPath string,
	bytesBeforePart int64,
) error {
	// Check existing file for clean resume/skip
	if fi, err := os.Stat(localPath); err == nil && resolved.SizeBytes > 0 && fi.Size() == resolved.SizeBytes {
		if _, sErr := os.Stat(stateFilePath(localPath)); os.IsNotExist(sErr) {
			if isValidDownloadedFile(localPath) {
				log.Printf("[Downloader] [%s] File \"%s\" already completely downloaded, skipping",
					task.GameTitle, resolved.Filename)
				task.DownloadedBytes.Store(bytesBeforePart + resolved.SizeBytes)
				return nil
			}
			log.Printf("[Downloader] [%s] File \"%s\" size matches but header is invalid/corrupt, re-downloading...",
				task.GameTitle, resolved.Filename)
			_ = os.Remove(localPath)
		}
	}

	client := getDDLStreamClient()

	// File hosters that limit concurrent connections per IP (PixelDrain, 1fichier, GoFile)
	// strictly use single-stream with opportunistic Range resume without extra probe requests.
	if isSingleStreamOnlyHoster(resolved.Hoster) || resolved.SizeBytes <= 16*1024*1024 {
		return dm.downloadDDLStream(ctx, client, task, resolved, localPath, bytesBeforePart)
	}

	// Probe Range support only when multi-stream segmented download is actually eligible (>16 MB)
	supportsRange := false
	probeCtx, probeCancel := context.WithTimeout(ctx, 5*time.Second)
	probeReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, resolved.DirectURL, nil)
	if err == nil {
		for k, v := range resolved.Headers {
			probeReq.Header.Set(k, v)
		}
		probeReq.Header.Set("Range", "bytes=0-0")
		if probeResp, pErr := client.Do(probeReq); pErr == nil {
			_ = probeResp.Body.Close()
			if probeResp.StatusCode == http.StatusPartialContent {
				supportsRange = true
			}
		}
	}
	probeCancel()

	if supportsRange {
		concurrency := 4
		return dm.downloadDDLSegmented(ctx, client, task, resolved, localPath, concurrency, bytesBeforePart)
	}

	return dm.downloadDDLStream(ctx, client, task, resolved, localPath, bytesBeforePart)
}

// downloadDDLSegmented executes multi-connection parallel chunk download using WriteAt
func (dm *DownloadManager) downloadDDLSegmented(
	ctx context.Context,
	client *http.Client,
	task *DownloadTask,
	resolved *ddl.ResolvedItem,
	localPath string,
	concurrency int,
	bytesBeforePart int64,
) error {
	totalBytes := resolved.SizeBytes

	// 1. Load or initialize segment state
	state, err := loadSegmentState(localPath, totalBytes, resolved.DirectURL, concurrency)
	if err != nil || state == nil {
		outFile, cErr := os.OpenFile(localPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0644)
		if cErr != nil {
			return fmt.Errorf("failed to create target file: %w", cErr)
		}
		if tErr := outFile.Truncate(totalBytes); tErr != nil {
			log.Printf("[Downloader] WARN: [%s] File pre-allocation failed: %v", task.GameTitle, tErr)
		}
		_ = outFile.Close()

		segSize := totalBytes / int64(concurrency)
		segments := make([]segmentInfo, concurrency)
		for i := 0; i < concurrency; i++ {
			sStart := int64(i) * segSize
			sEnd := int64(i+1) * segSize
			if i == concurrency-1 {
				sEnd = totalBytes
			}
			segments[i] = segmentInfo{
				Index:        i,
				StartOffset:  sStart,
				EndOffset:    sEnd,
				CurrentBytes: 0,
			}
		}

		state = &segmentedDownloadState{
			TotalBytes: totalBytes,
			RemotePath: resolved.DirectURL,
			Segments:   segments,
		}
		_ = saveSegmentState(localPath, state)
	}

	destFile, err := os.OpenFile(localPath, os.O_RDWR, 0644)
	if err != nil {
		return fmt.Errorf("failed to open target file for writing: %w", err)
	}
	defer destFile.Close()

	// Lock-free atomic progress per segment synchronized cleanly for state snapshots
	segProgress := make([]atomic.Int64, len(state.Segments))
	var partDownloaded atomic.Int64
	var initialDownloaded int64
	for i := range state.Segments {
		segProgress[i].Store(state.Segments[i].CurrentBytes)
		initialDownloaded += state.Segments[i].CurrentBytes
	}
	partDownloaded.Store(initialDownloaded)
	if initialDownloaded > 0 {
		task.DownloadedBytes.Store(bytesBeforePart + initialDownloaded)
		log.Printf("[Downloader] [%s] Resuming DDL segmented transfer (%d streams): %s / %s",
			task.GameTitle, concurrency, FormatBytes(initialDownloaded), FormatBytes(totalBytes))
	}

	var wg sync.WaitGroup
	var workerErr error
	var errOnce sync.Once
	var stateMu sync.Mutex
	segCtx, segCancel := context.WithCancel(ctx)
	defer segCancel()
	setWorkerErr := func(e error) {
		errOnce.Do(func() {
			workerErr = e
			segCancel()
		})
	}

	flushSegmentState := func() {
		stateMu.Lock()
		for i := range state.Segments {
			state.Segments[i].CurrentBytes = segProgress[i].Load()
		}
		_ = saveSegmentState(localPath, state)
		stateMu.Unlock()
	}

	// Periodic state saver
	stopStateTicker := make(chan struct{})
	defer close(stopStateTicker)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopStateTicker:
				return
			case <-ticker.C:
				flushSegmentState()
			}
		}
	}()

	for i := range state.Segments {
		seg := state.Segments[i]
		already := segProgress[i].Load()
		if already >= (seg.EndOffset - seg.StartOffset) {
			continue // Segment already finished
		}

		wg.Add(1)
		go func(idx int, startOffset, endOffset, initialSegBytes int64) {
			defer wg.Done()

			segWritten := initialSegBytes
			currentOffset := startOffset + segWritten
			reqEnd := endOffset - 1

			req, rErr := http.NewRequestWithContext(segCtx, http.MethodGet, resolved.DirectURL, nil)
			if rErr != nil {
				setWorkerErr(rErr)
				return
			}
			for k, v := range resolved.Headers {
				req.Header.Set(k, v)
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", currentOffset, reqEnd))

			resp, dErr := client.Do(req)
			if dErr != nil {
				if segCtx.Err() == nil {
					setWorkerErr(dErr)
				}
				return
			}
			defer resp.Body.Close()

			// Strict 206 Partial Content required so multi-stream workers never overwrite wrong offsets with 200 OK
			if resp.StatusCode != http.StatusPartialContent {
				setWorkerErr(fmt.Errorf("server returned status %d for range %d-%d (expected 206)", resp.StatusCode, currentOffset, reqEnd))
				return
			}

			bufPtr := GetChunkBuffer()
			defer PutChunkBuffer(bufPtr)
			buf := *bufPtr

			for {
				select {
				case <-segCtx.Done():
					return
				default:
				}

				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					// Guard against error payload returned inside chunk
					if idx == 0 && segWritten == 0 {
						trimmed := bytes.TrimSpace(buf[:n])
						if isErrorPayloadPrefix(trimmed) {
							setWorkerErr(fmt.Errorf("server error response: %s", formatErrorPayloadSnippet(trimmed)))
							return
						}
					}

					if task.limiter != nil {
						if wErr := task.limiter.Wait(segCtx, int64(n)); wErr != nil {
							return
						}
					}

					// Clamp read size so a misbehaving server cannot overshoot segment boundary
					remaining := endOffset - currentOffset
					if int64(n) > remaining {
						n = int(remaining)
					}
					if n > 0 {
						if _, wErr := destFile.WriteAt(buf[:n], currentOffset); wErr != nil {
							setWorkerErr(wErr)
							return
						}
						currentOffset += int64(n)
						segWritten += int64(n)
						segProgress[idx].Store(segWritten)
						totalPartNow := partDownloaded.Add(int64(n))
						task.DownloadedBytes.Store(bytesBeforePart + totalPartNow)
					}
					if currentOffset >= endOffset {
						break
					}
				}

				if readErr != nil {
					if readErr == io.EOF {
						expectedSegBytes := endOffset - startOffset
						if segWritten < expectedSegBytes {
							setWorkerErr(fmt.Errorf("segment %d stream prematurely ended: received %d of %d bytes: %w",
								idx, segWritten, expectedSegBytes, io.ErrUnexpectedEOF))
						}
						break
					}
					if segCtx.Err() == nil {
						setWorkerErr(readErr)
					}
					return
				}
			}
		}(seg.Index, seg.StartOffset, seg.EndOffset, already)
	}

	wg.Wait()
	flushSegmentState()

	var totalDownloaded int64
	for i := range state.Segments {
		totalDownloaded += state.Segments[i].CurrentBytes
	}
	if totalDownloaded < totalBytes && workerErr == nil {
		workerErr = fmt.Errorf("segmented transfer incomplete: downloaded %d of %d bytes", totalDownloaded, totalBytes)
	}

	_ = destFile.Sync()

	if workerErr != nil {
		return workerErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Clean up state file on successful completion
	removeSegmentState(localPath)
	return nil
}

// downloadDDLStream handles single-stream direct download with opportunistic Range resume support
func (dm *DownloadManager) downloadDDLStream(
	ctx context.Context,
	client *http.Client,
	task *DownloadTask,
	resolved *ddl.ResolvedItem,
	localPath string,
	bytesBeforePart int64,
) error {
	var startOffset int64
	if fi, err := os.Stat(localPath); err == nil && fi.Size() > 0 {
		if resolved.SizeBytes <= 0 || fi.Size() < resolved.SizeBytes {
			// Verify existing portion is not corrupted JSON/HTML error before attempting Range resume
			if isValidPartialDownload(localPath) {
				startOffset = fi.Size()
			} else {
				_ = os.Remove(localPath)
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved.DirectURL, nil)
	if err != nil {
		return err
	}
	for k, v := range resolved.Headers {
		req.Header.Set(k, v)
	}
	if startOffset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", startOffset))
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Handle 416 Range Not Satisfiable (e.g. local file size already >= server size or invalid range)
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && startOffset > 0 {
		if resolved.SizeBytes > 0 && startOffset >= resolved.SizeBytes && isValidDownloadedFile(localPath) {
			task.DownloadedBytes.Store(bytesBeforePart + resolved.SizeBytes)
			return nil
		}
		_ = os.Remove(localPath)
		return fmt.Errorf("server rejected resume range at offset %d (HTTP 416)", startOffset)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("server returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodySnippet)))
	}

	var flags int
	if startOffset > 0 && resp.StatusCode == http.StatusPartialContent {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		task.DownloadedBytes.Store(bytesBeforePart + startOffset)
	} else {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		startOffset = 0
	}

	outFile, err := os.OpenFile(localPath, flags, 0644)
	if err != nil {
		return err
	}
	defer outFile.Close()

	bufPtr := GetChunkBuffer()
	defer PutChunkBuffer(bufPtr)
	buf := *bufPtr

	currentBytesWritten := startOffset
	checkedHeader := false

	for {
		select {
		case <-ctx.Done():
			_ = outFile.Sync()
			return ctx.Err()
		default:
		}

		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if !checkedHeader && startOffset == 0 {
				checkedHeader = true
				trimmed := bytes.TrimSpace(buf[:n])
				if isErrorPayloadPrefix(trimmed) {
					_ = outFile.Close()
					_ = os.Remove(localPath)
					return fmt.Errorf("server error response: %s", formatErrorPayloadSnippet(trimmed))
				}
			}

			if task.limiter != nil {
				if wErr := task.limiter.Wait(ctx, int64(n)); wErr != nil {
					_ = outFile.Sync()
					return wErr
				}
			}

			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				return wErr
			}

			currentBytesWritten += int64(n)
			task.DownloadedBytes.Store(bytesBeforePart + currentBytesWritten)
		}

		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return readErr
		}
	}

	_ = outFile.Sync()

	// Verify total size if expected size was provided
	if resolved.SizeBytes > 0 && currentBytesWritten < resolved.SizeBytes {
		return fmt.Errorf("download prematurely ended: received %d of %d bytes: %w",
			currentBytesWritten, resolved.SizeBytes, io.ErrUnexpectedEOF)
	}

	return nil
}

func formatErrorPayloadSnippet(trimmed []byte) string {
	const maxLen = 256
	collapsed := strings.Join(strings.Fields(string(trimmed)), " ")
	if len(collapsed) <= maxLen {
		return collapsed
	}
	return collapsed[:maxLen] + "…"
}

func isErrorPayloadPrefix(trimmed []byte) bool {
	return bytes.HasPrefix(trimmed, []byte(`{"success":false`)) ||
		bytes.HasPrefix(trimmed, []byte(`{"error":`)) ||
		bytes.HasPrefix(trimmed, []byte(`<!DOCTYPE`)) ||
		bytes.HasPrefix(trimmed, []byte(`<html`))
}

func isValidDownloadedFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	buf := make([]byte, 64)
	n, err := f.Read(buf)
	if n < 4 {
		return false
	}

	trimmed := bytes.TrimSpace(buf[:n])
	// Reject JSON / HTML error responses
	if bytes.HasPrefix(trimmed, []byte(`{"`)) || bytes.HasPrefix(trimmed, []byte(`<!DOCTYPE`)) || bytes.HasPrefix(trimmed, []byte(`<html`)) {
		return false
	}

	// Format-specific signature checks
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".rar":
		// RAR 4.x or 5.x header: "Rar!\x1a\x07\x00" or "Rar!\x1a\x07\x01\x00"
		return bytes.HasPrefix(buf[:n], []byte("Rar!"))
	case ".zip":
		// ZIP header: "PK\x03\x04"
		return bytes.HasPrefix(buf[:n], []byte("PK\x03\x04"))
	case ".7z":
		// 7z header: 0x37 0x7A 0xBC 0xAF 0x27 0x1C
		return bytes.HasPrefix(buf[:n], []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C})
	}

	return true
}

func isValidPartialDownload(path string) bool {
	return isValidDownloadedFile(path)
}
