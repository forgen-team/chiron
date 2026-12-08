// Package store is chiron's SQLite persistence (pure-Go modernc.org/sqlite,
// no CGO). Timestamps are TEXT in UTC "2006-01-02T15:04:05.000Z" so they sort
// lexicographically; ids are generated in Go.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// ErrNotFound is returned when the requested row does not exist.
var ErrNotFound = errors.New("not found")

// TimeLayout is the stored timestamp format.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// SQLiteStore is one SQLite file.
type SQLiteStore struct {
	db *sql.DB
	// now is the clock for created_at/updated_at and the confidence cache (tests pin it).
	now func() time.Time
}

// SetClock replaces the clock (tests).
func (s *SQLiteStore) SetClock(now func() time.Time) { s.now = now }

// Open opens (creating if needed) the database file at path with WAL,
// foreign keys and a busy timeout. A single connection serialises access:
// the app has one user and short queries. The data folder and the file are
// owner-only (plain SQLite + file permissions): a data folder that already
// exists is narrowed to 0700 too, since the WAL files next to the database
// hold the same data.
func Open(path string) (*SQLiteStore, error) {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
		if err := privateDir(dir); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(0)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = db.Close()
		return nil, fmt.Errorf("chmod %s: %w", path, err)
	}
	return &SQLiteStore{db: db, now: time.Now}, nil
}

// privateDir sets dir to 0700 unless it is a folder chiron does not own (the
// working directory, the root or the home folder itself).
func privateDir(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	if dir == "." || abs == filepath.Dir(abs) || abs == home || abs == wd {
		return nil
	}
	if err := os.Chmod(abs, 0o700); err != nil {
		return fmt.Errorf("chmod data dir %s: %w", abs, err)
	}
	return nil
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

func (s *SQLiteStore) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// DB exposes the handle for tests and migrations.
func (s *SQLiteStore) DB() *sql.DB { return s.db }
