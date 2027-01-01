package crypto

import (
	"bytes"
	"testing"

	"github.com/zeebo/blake3"
)

func TestBLAKE3UnificationVector(t *testing.T) {
	got := DerivePublicRoomKey("room-1", "pub-1", "")
	if len(got) != 32 {
		t.Fatalf("expected 32-byte key, got %d", len(got))
	}
	want := blake3.Sum256([]byte("ducke-public-room-key-v1:room-1:pub-1"))
	if !bytes.Equal(got, want[:]) {
		t.Fatalf("DerivePublicRoomKey mismatch:\n got=%x\nwant=%x", got, want[:])
	}
}
