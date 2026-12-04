// Package store is the local SQLite database that every entry point (TUI, CLI, MCP) reads
// from. This is its skeleton: opening the file and applying the migrations in schema.go.
// The tables come with the features that need them.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Store is an open local database.
type Store struct {
	db   *sql.DB
	path string // the database file

	dvMu   sync.Mutex
	dvConn *sql.Conn // the connection DataVersion reads on (data_version is per connection)
}

// ErrNewerSchema reports that the local store uses a newer schema version than this build supports.
// The message says what to do: this build is older than the one that wrote the store.
var ErrNewerSchema = errors.New("ローカルのストアが、この yugao より新しい版で作られています。yugao を最新の版に更新してください")

// Open opens (creating if needed) the database at path with 0600 permissions and migrates
// it.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	return openFile(ctx, path)
}

// openFile opens the database file at path (which exists) and migrates it.
func openFile(ctx context.Context, path string) (*Store, error) {
	// _txlock=immediate: a transaction begun for writing takes the write lock at BEGIN,
	// waiting for it under busy_timeout. Begun deferred, it would take the lock only at its
	// first write, and when another connection (another process: TUI, MCP server, CLI) had
	// written since it began, SQLite would fail that write at once as busy, without
	// waiting. Reads outside a transaction never take the write lock; a read-only
	// transaction should be begun with sql.TxOptions{ReadOnly: true}, which the driver
	// begins deferred, so that it neither waits for writers nor holds them up.
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(" + strconv.Itoa(int(busyTimeout/time.Millisecond)) + ")&_pragma=foreign_keys(1)&_txlock=immediate"
	db := sql.OpenDB(safeConnector{dsn: dsn, drv: &sqlite.Driver{}})
	s := &Store{db: db, path: path}
	if err := s.migrateRetry(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	s.dvMu.Lock()
	if s.dvConn != nil {
		s.dvConn.Close()
		s.dvConn = nil
	}
	s.dvMu.Unlock()
	return s.db.Close()
}

// Path is the database file.
func (s *Store) Path() string { return s.path }

// busyTimeout is the busy_timeout set in Open's DSN.
const busyTimeout = 5 * time.Second

// isBusy reports whether err is SQLite's "database is locked" (SQLITE_BUSY and its
// extended codes).
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY
}

// migrateRetry migrates, trying again while it fails as busy, for at most about
// busyTimeout in all: each try waits for the write lock only for the time that is left
// (see migrateWithin), so the last try's wait does not add another busyTimeout to it.
// When several processes open a new file at the same moment, setting journal_mode=WAL on
// a connection can fail as busy without waiting for busy_timeout. migrate is safe to run
// again: it reads the version under the write lock.
func (s *Store) migrateRetry(ctx context.Context) error {
	return retryBusy(ctx, busyTimeout, s.migrateWithin)
}

// retryBusy calls try until it does not fail as busy, or budget has passed since the
// first call. try is given how long it may wait for a lock (never past the budget). Once
// ctx is done it stops, returning ctx's error with the last busy error, so that a
// cancellation is not reported as busy alone.
func retryBusy(ctx context.Context, budget time.Duration, try func(ctx context.Context, wait time.Duration) error) error {
	deadline := time.Now().Add(budget)
	for {
		err := try(ctx, max(time.Until(deadline), 0))
		if !isBusy(err) {
			return err
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%w (last try: %w)", ctx.Err(), err)
		}
		if !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last try: %w)", ctx.Err(), err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// migrateWithin migrates on one connection whose busy_timeout is wait, then sets it back
// to busyTimeout before the connection goes back to the pool (or discards the connection
// if that fails, so that no pooled connection keeps the shorter wait).
func (s *Store) migrateWithin(ctx context.Context, wait time.Duration) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	setWait := func(ctx context.Context, d time.Duration) error {
		_, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = "+strconv.FormatInt(d.Milliseconds(), 10))
		return err
	}
	if err := setWait(ctx, wait); err != nil {
		return err
	}
	defer func() {
		if setWait(context.Background(), busyTimeout) != nil {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return migrateWith(ctx, conn, migrations, s.backup)
}

// BackupDir is the folder of the copies taken before a migration, next to the store.
const BackupDir = "backups"

// backup copies the store (VACUUM INTO, on another connection: a read, which the write
// lock the migration holds does not stop) to backups/ before a migration moves a store
// of version to a newer one (ADR 0106 の 6): a migration cannot be undone, and an older
// yugao refuses the newer store. The copy is a file only the user can read.
func (s *Store) backup(ctx context.Context, version int) error {
	dir := filepath.Join(filepath.Dir(s.path), BackupDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	// VACUUM INTO writes into a file that is not there or empty: made first (CreateTemp
	// makes it 0600 under a name of its own), so that the copy is never readable by others.
	f, err := os.CreateTemp(dir, fmt.Sprintf("yugao-v%d-%s-*.db", version, time.Now().UTC().Format("20060102T150405Z")))
	if err != nil {
		return fmt.Errorf("the copy before migrating: %w", err)
	}
	name := f.Name()
	f.Close()
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", name); err != nil {
		os.Remove(name)
		return fmt.Errorf("the copy before migrating: %w", err)
	}
	return nil
}

// migrator is what migrate needs of a *sql.DB or *sql.Conn.
type migrator interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func checkSchemaVersion(v int, migs []string) error {
	if v > len(migs) {
		return fmt.Errorf("%w (db=%d, supported=%d)", ErrNewerSchema, v, len(migs))
	}
	if v < 0 {
		return fmt.Errorf("invalid schema version %d", v)
	}
	return nil
}

// migrate applies migs from the version the database records (PRAGMA user_version), one
// transaction per migration.
func migrate(ctx context.Context, db migrator, migs []string) error {
	return migrateWith(ctx, db, migs, nil)
}

// migrateWith is migrate calling before (when not nil), under the write lock, once before
// the first migration it applies to a store that has data (version above 0).
func migrateWith(ctx context.Context, db migrator, migs []string, before func(ctx context.Context, version int) error) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := checkSchemaVersion(version, migs); err != nil {
		return err
	}
	if version == len(migs) {
		return nil // up to date: no need for the write lock
	}
	for {
		// The version is read under the write lock: another process opening the same file
		// at the same time may have applied the migration while this one waited for it.
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var i int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&i); err != nil {
			tx.Rollback()
			return err
		}
		if err := checkSchemaVersion(i, migs); err != nil {
			tx.Rollback()
			return err
		}
		if i == len(migs) {
			return tx.Rollback()
		}
		if before != nil && i > 0 {
			// Under the write lock: only the process that migrates copies, and the copy is
			// of the version it migrates from.
			err := before(ctx, i)
			before = nil
			if err != nil {
				tx.Rollback()
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, migs[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
}

// tx runs fn in a write transaction. It holds the write lock from the start (see Open), so
// other writers wait for it: keep fn short, with no network calls in it.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
