package community

import (
	"bytes"
	"testing"
	"time"
)

func TestManifestRelay_SendDedupAndRelease(t *testing.T) {
	r := newManifestRelay()
	if !r.TryAcquireSend("peer1:share1", 20*time.Second) {
		t.Fatal("first TryAcquireSend should succeed")
	}
	if r.TryAcquireSend("peer1:share1", 20*time.Second) {
		t.Fatal("duplicate TryAcquireSend within TTL should fail")
	}
	r.ReleaseSend("peer1:share1")
	if !r.TryAcquireSend("peer1:share1", 20*time.Second) {
		t.Fatal("TryAcquireSend after ReleaseSend should succeed")
	}
}

func TestManifestRelay_AddChunkOutOfOrderAndLimits(t *testing.T) {
	r := newManifestRelay()

	// Out-of-order reassembly: chunk 1 arrives before chunk 0.
	if _, _, added, complete, err := r.AddChunk("k1", 2, 1, []byte("world"), true, 1024, time.Minute); err != nil || !added || complete {
		t.Fatalf("unexpected chunk 1 result: added=%v complete=%v err=%v", added, complete, err)
	}
	// Duplicate chunk 1 should not be re-added.
	if _, _, added, complete, err := r.AddChunk("k1", 2, 1, []byte("world"), true, 1024, time.Minute); err != nil || added || complete {
		t.Fatalf("unexpected duplicate chunk 1 result: added=%v complete=%v err=%v", added, complete, err)
	}
	// Chunk 0 completes assembly.
	joined, compressed, added, complete, err := r.AddChunk("k1", 2, 0, []byte("hello "), true, 1024, time.Minute)
	if err != nil || !added || !complete || !compressed {
		t.Fatalf("unexpected chunk 0 result: added=%v complete=%v compressed=%v err=%v", added, complete, compressed, err)
	}
	if !bytes.Equal(joined, []byte("hello world")) {
		t.Fatalf("expected 'hello world', got %q", string(joined))
	}

	// Oversized chunk rejected.
	if _, _, _, _, err := r.AddChunk("k2", 2, 0, []byte("123456"), false, 5, time.Minute); err == nil {
		t.Fatal("expected size limit error")
	}

	// Bounds check.
	if _, _, _, _, err := r.AddChunk("k3", 2, 2, []byte("x"), false, 1024, time.Minute); err == nil {
		t.Fatal("expected out-of-bounds error")
	}
}

func TestShareHealthState(t *testing.T) {
	h := newShareHealthState()

	if h.IsDrivePaused("s1") {
		t.Fatal("expected not paused initially")
	}
	if h.SetDrivePaused("s1", true) {
		t.Fatal("expected previous paused state to be false")
	}
	if !h.IsDrivePaused("s1") {
		t.Fatal("expected paused after SetDrivePaused(true)")
	}
	if !h.MarkOK("s1") {
		t.Fatal("expected MarkOK to report wasPaused=true")
	}
	if h.IsDrivePaused("s1") {
		t.Fatal("expected not paused after MarkOK")
	}

	if h.ConsumeMissingStrike("s1", false) {
		t.Fatal("first non-immediate missing strike should not trigger")
	}
	if !h.ConsumeMissingStrike("s1", false) {
		t.Fatal("second non-immediate missing strike should trigger")
	}
	if !h.ConsumeMissingStrike("s1", true) {
		t.Fatal("immediate missing strike should trigger on first hit")
	}
}
