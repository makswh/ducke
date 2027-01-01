package database

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConcurrentSQLiteWritesWithRetry(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	if err := db.UpsertCommunityRoom(CommunityRoomRecord{
		RoomID:          "room-stress",
		RendezvousID:    "rv-stress",
		SignalURL:       "wss://sig.test/ws",
		RoomKey:         []byte("01234567890123456789012345678901"),
		KeyEpoch:        1,
		ManifestJSON:    "{}",
		ManifestVersion: 1,
		JoinedAt:        now,
		UpdatedAt:       now,
	}); err != nil {
		t.Fatal(err)
	}

	const workers = 6
	const opsPerWorker = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*opsPerWorker*4)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < opsPerWorker; i++ {
				gid := int64(id*100 + i + 1)
				dlID := fmt.Sprintf("dl-%d-%d", id, i)
				if err := db.SetFavorite(gid, "planned"); err != nil {
					errCh <- fmt.Errorf("SetFavorite: %w", err)
				}
				if err := db.SaveDownloadRecord(DownloadRecord{
					ID:        dlID,
					GameID:    gid,
					GameTitle: fmt.Sprintf("Game %d", gid),
					Status:    "completed",
				}); err != nil {
					errCh <- fmt.Errorf("SaveDownloadRecord: %w", err)
				}
				if err := db.DeleteDownloadRecord(dlID); err != nil {
					errCh <- fmt.Errorf("DeleteDownloadRecord: %w", err)
				}
				if err := db.IncrementCommunityRoomUnread("room-stress"); err != nil {
					errCh <- fmt.Errorf("IncrementCommunityRoomUnread: %w", err)
				}
				if err := db.MarkDMRead("peer-stress"); err != nil {
					errCh <- fmt.Errorf("MarkDMRead: %w", err)
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)

	for e := range errCh {
		t.Errorf("concurrent write failed: %v", e)
	}

	room, err := db.GetCommunityRoom("room-stress")
	if err != nil || room == nil {
		t.Fatalf("read room failed: %v", err)
	}
	expected := workers * opsPerWorker
	if room.UnreadCount != expected {
		t.Fatalf("expected unread_count=%d, got %d", expected, room.UnreadCount)
	}
}

func TestBeginImmediateWriteTxContention(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	dbPath := filepath.ToSlash(filepath.Join(dir, "gamevault.db"))
	other, err := sql.Open("sqlite", dbPath+"?_txlock=immediate&_pragma=busy_timeout(2000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO favorites (game_id, status) VALUES (99999, 'planned')`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- db.withWriteTx(func(wtx *sql.Tx) error {
			_, err := wtx.Exec(`INSERT INTO favorites (game_id, status) VALUES (100000, 'playing')`)
			return err
		})
	}()

	time.Sleep(80 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatalf("expected withWriteTx to succeed after contention cleared, got: %v", err)
	}
}
