package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Database struct {
	writeMu sync.Mutex
	db      *sql.DB

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	matcherMu sync.RWMutex
	matcher   *LibraryMatcher
}

func (d *Database) withWriteLock(fn func() error) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		return fn()
	}, 5)
}

func (d *Database) withWriteTx(fn func(tx *sql.Tx) error) error {
	return withRetry(func() error {
		d.writeMu.Lock()
		defer d.writeMu.Unlock()
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fn(tx); err != nil {
			return err
		}
		return tx.Commit()
	}, 5)
}

// withRetry executes an operation and retries on transient SQLite busy/lock errors with backoff
func withRetry(fn func() error, maxRetries int) error {
	var err error
	for attempt := 0; attempt < maxRetries; attempt++ {
		err = fn()
		if err == nil {
			return nil
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "database is locked") ||
			strings.Contains(errMsg, "database table is locked") ||
			strings.Contains(errMsg, "sqlite_busy") ||
			strings.Contains(errMsg, "sqlite_locked") ||
			strings.Contains(errMsg, "busy") {
			time.Sleep(time.Duration(25*(attempt+1)) * time.Millisecond)
			continue
		}
		return err
	}
	return err
}

func InitDB(appDir string) (*Database, error) {
	if err := os.MkdirAll(appDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}

	dbPath := filepath.Join(appDir, "gamevault.db")
	dsn := fmt.Sprintf("%s?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-8000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(33554432)&_pragma=foreign_keys(1)&_pragma=wal_autocheckpoint(1000)", filepath.ToSlash(dbPath))

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database at %s: %w", dbPath, err)
	}

	// Configure bounded pool so per-connection page caches do not multiply across high-core CPUs
	maxConns := min(4, max(2, runtime.NumCPU()/2))
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)

	// Ensure pragmas are applied to primary connection as well
	if _, err := db.Exec(`
		PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		PRAGMA busy_timeout = 10000;
		PRAGMA cache_size = -8000;
		PRAGMA temp_store = MEMORY;
		PRAGMA mmap_size = 33554432;
		PRAGMA wal_autocheckpoint = 1000;
	`); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to configure sqlite pragma: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	database := &Database{
		db:     db,
		ctx:    ctx,
		cancel: cancel,
	}
	if err := database.migrate(); err != nil {
		cancel()
		database.wg.Wait()
		db.Close()
		return nil, fmt.Errorf("database migration failed: %w", err)
	}
	return database, nil
}

func (d *Database) Close() error {
	if d.cancel != nil {
		d.cancel()
	}
	d.wg.Wait()
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if d.db != nil {
		return d.db.Close()
	}
	return nil
}
