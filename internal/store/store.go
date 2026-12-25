// Package store is the local SQLite database that every entry point (TUI, CLI, MCP) reads
// from, and writes to: one a repository, <git's common directory>/yugao/yugao.db.
//
// This file opens it and applies the migrations of schema.go (appended to only), after a copy
// to backups/. location.go checks the place first: its kind, owner and mode (ADR 0106).
// Every TEXT read goes through termsafe (termsafe_driver.go). sendlock.go is send.lock, so
// that one process sends at a time. readonly*.go open a store only to read; existing.go opens
// one already there without making or migrating it (OpenExisting), or migrates it from the
// version the user was shown (OpenMigrateFrom). The other files are the tables'.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"

	"github.com/amasok/yugao/internal/i18n"
	sqlite3 "modernc.org/sqlite/lib"
)

// Store is an open local database.
type Store struct {
	db   *sql.DB
	path string // the database file
	// guard: every write transaction first checks the schema has no views or triggers
	// (a store opened by OpenExisting, which a sandbox can write: existing.go).
	guard bool
	// fresh: the file was just made by OpenNew, and is migrated only while it is empty.
	fresh bool
	// o is what opened the store (its tests' hooks run in migrateFrom and backupNamed).
	o *opening
	// copied is the name, in backups/, of the copy migrateFrom took ("" none).
	copied string

	dvMu   sync.Mutex
	dvConn *sql.Conn // the connection DataVersion reads on (data_version is per connection)
}

// ErrNewerSchema reports that the local store uses a newer schema version than this build supports.
// The message says what to do: this build is older than the one that wrote the store.
var ErrNewerSchema = i18n.Errorf(tNewerSchema)

// Open opens (creating if needed) the database at path with 0600 permissions and migrates
// it.
func Open(ctx context.Context, path string) (*Store, error) {
	return osOpening().openPath(ctx, path)
}

func (o *opening) openPath(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	return o.openFileAs(ctx, path, nil, false)
}

// openFileAs opens the database file at path (which exists) and migrates it. check, when
// set, is run on every connection as it is made (safeConnector). fresh (OpenNew) migrates
// the file only when it is still empty (migrateNew), else it is ErrNotNew.
func (o *opening) openFileAs(ctx context.Context, path string, check func(context.Context, sqliteConn) error, fresh bool) (*Store, error) {
	// _txlock=immediate: a transaction begun for writing takes the write lock at BEGIN,
	// waiting for it under busy_timeout. Begun deferred, it would take the lock only at its
	// first write, and when another connection (another process: TUI, MCP server, CLI) had
	// written since it began, SQLite would fail that write at once as busy, without
	// waiting. Reads outside a transaction never take the write lock; a read-only
	// transaction should be begun with sql.TxOptions{ReadOnly: true}, which the driver
	// begins deferred, so that it neither waits for writers nor holds them up.
	//
	// mode=rw: the file is not made (it exists), and journal_mode=WAL, which writes, is set
	// by migrateWithin on a connection check has passed, not in the DSN: the DSN's PRAGMAs
	// run while the driver opens the file, before check, so a yugao.db made a link for the
	// moment it is opened would have its target made or written (#27).
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?mode=rw&_pragma=busy_timeout(" + strconv.Itoa(int(o.busyWait()/time.Millisecond)) + ")&_pragma=foreign_keys(1)&_txlock=immediate"
	db := sql.OpenDB(safeConnector{dsn: dsn, drv: &sqlite.Driver{}, check: check})
	s := &Store{db: db, path: path, fresh: fresh, o: o}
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

// busyTimeout is the busy_timeout set in Open's DSN (opening.busyWait: a test may set
// another).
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
	return retryBusy(ctx, s.o.busyWait(), s.migrateWithin)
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
		if setWait(context.Background(), s.o.busyWait()) != nil {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	// WAL is kept in the file, so setting it once here (on a checked connection) holds for
	// every connection after; it can fail as busy when several processes open a new file.
	if _, err := conn.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	if s.fresh {
		return migrateNew(ctx, conn, s.o.migrations())
	}
	return migrateWith(ctx, conn, s.o.migrations(), s.backup)
}

// migrateNew applies every migration to the store OpenNew just made, under the write lock
// and only when the store is still empty (user_version 0, nothing in sqlite_master, a
// -wal put beside it already read in): one written, renamed or given a -wal after it was
// made (between the user's yes and here) is ErrNotNew, and is neither migrated nor used.
func migrateNew(ctx context.Context, conn *sql.Conn, migs []string) error {
	if anyFKOff(migs) {
		restore, err := foreignKeysOff(ctx, conn)
		if err != nil {
			return err
		}
		defer restore()
	}
	tx, err := conn.BeginTx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version, objects int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&objects); err != nil {
		return err
	}
	if version != 0 || objects != 0 {
		return ErrNotNew
	}
	for i, m := range migs {
		if _, err := tx.ExecContext(ctx, m); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if isFKOff(m) {
			if err := fkCheck(ctx, tx); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migs))); err != nil {
		return err
	}
	return tx.Commit()
}

// BackupDir is the folder of the copies taken before a migration, next to the store.
const BackupDir = "backups"

// backup copies the store (VACUUM INTO, on another connection: a read, which the write
// lock the migration holds does not stop) to backups/ before a migration moves a store
// of version to a newer one (ADR 0106 の 6): a migration cannot be undone, and an older
// yugao refuses the newer store. The copy is a file only the user can read.
//
// The folder next to the store can be written from a sandbox (design.md 7.5), which could
// put a link in place of backups/ at any moment: the copy is made in a private folder
// outside the repository, and written into backups/ through the folder opened once (and
// found to be the folder, not a link), never by its path again.
func (s *Store) backup(ctx context.Context, version int) error {
	_, err := s.backupNamed(ctx, version)
	return err
}

// backupNamed is backup, giving the name of the copy in backups/.
func (s *Store) backupNamed(ctx context.Context, version int) (_ string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w: %w", ErrBackup, err)
		}
	}()
	dir, err := openBackupDir(filepath.Dir(s.path))
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if s.o != nil && s.o.backup != nil {
		s.o.backup()
	}

	tmp, err := os.MkdirTemp("", "yugao-backup-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "copy.db")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", copyPath); err != nil {
		return "", err
	}
	src, err := os.Open(copyPath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	name := fmt.Sprintf("yugao-v%d-%s-%s.db", version, time.Now().UTC().Format("20060102T150405Z"), hex.EncodeToString(rnd[:]))
	dst, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		dir.Remove(name)
		return "", err
	}
	return name, nil
}

// openBackupDir opens the folder backups/ of storeDir (made 0700 if it is not there), and
// only a folder: not a link, nor anything put in its place between looking and opening.
func openBackupDir(storeDir string) (*os.Root, error) {
	root, err := os.OpenRoot(storeDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.Mkdir(BackupDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	fi, err := root.Lstat(BackupDir)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", filepath.Join(storeDir, BackupDir))
	}
	dir, err := root.OpenRoot(BackupDir)
	if err != nil {
		return nil, err
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(fi, opened) {
		dir.Close()
		return nil, fmt.Errorf("%s changed while it was opened", filepath.Join(storeDir, BackupDir))
	}
	return dir, nil
}

// migrator is what migrate needs of a *sql.DB or *sql.Conn.
type migrator interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// isFKOff reports whether migration m runs with the foreign keys off (schema.go's fkOff).
func isFKOff(m string) bool { return strings.HasPrefix(m, fkOff) }

func anyFKOff(migs []string) bool {
	for _, m := range migs {
		if isFKOff(m) {
			return true
		}
	}
	return false
}

// foreignKeysOff turns the foreign keys off on conn (outside any transaction: SQLite
// ignores the pragma inside one) and checks they are off. restore turns them on again, and
// makes the pool discard conn when that fails: no pooled connection keeps them off.
func foreignKeysOff(ctx context.Context, conn *sql.Conn) (restore func(), err error) {
	restore = func() {
		var on int
		_, err := conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")
		if err == nil {
			err = conn.QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&on)
		}
		if err != nil || on != 1 {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		restore()
		return nil, err
	}
	var on int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&on); err != nil {
		restore()
		return nil, err
	}
	if on != 0 {
		restore()
		return nil, errors.New("store: the foreign keys did not turn off for the migration")
	}
	return restore, nil
}

// fkCheck is an error when PRAGMA foreign_key_check finds a row that refers to nothing.
func fkCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("a foreign key refers to nothing after the migration")
	}
	return rows.Err()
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

// migrate applies migs from the version the database records (PRAGMA user_version), all
// in one transaction: another process opening the same file meanwhile never sees (nor
// copies) a store between two migrations, and a failing migration leaves the store as it
// was (#86). The cross view's way of migrating (OpenMigrateFrom's migrateFrom) keeps the
// same promise.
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
	if anyFKOff(migs[version:]) {
		// The foreign keys are turned off on one connection, outside a transaction (where
		// SQLite ignores the pragma), and on again before the connection is handed back.
		conn, ok := db.(*sql.Conn)
		if !ok {
			d, ok := db.(*sql.DB)
			if !ok {
				return errors.New("store: a migration with the foreign keys off needs one connection")
			}
			c, err := d.Conn(ctx)
			if err != nil {
				return err
			}
			defer c.Close()
			return migrateWith(ctx, c, migs, before)
		}
		restore, err := foreignKeysOff(ctx, conn)
		if err != nil {
			return err
		}
		defer restore()
	}
	// The version is read under the write lock: another process opening the same file at
	// the same time may have migrated it while this one waited for the lock. The lock is
	// held until every migration is applied (one transaction), so the store is only ever
	// seen at the version it had or at the last one.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var from int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&from); err != nil {
		return err
	}
	if err := checkSchemaVersion(from, migs); err != nil {
		return err
	}
	if from == len(migs) {
		return nil
	}
	if before != nil && from > 0 {
		// Under the write lock: only the process that migrates copies, and the copy is of
		// the version it migrates from.
		if err := before(ctx, from); err != nil {
			return err
		}
	}
	for i := from; i < len(migs); i++ {
		if _, err := tx.ExecContext(ctx, migs[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if isFKOff(migs[i]) {
			if err := fkCheck(ctx, tx); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migs))); err != nil {
		return err
	}
	return tx.Commit()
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
