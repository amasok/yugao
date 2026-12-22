package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"modernc.org/sqlite"

	"github.com/amasok/yugao/internal/i18n"
	sqlite3 "modernc.org/sqlite/lib"
)

// The send lock (aggregates.md, the outbox's 7): only one process sends the outbox at a
// time, and it may hold the lock for minutes (a push), so it cannot be the store's write
// lock, which every writer waits for. It is an exclusive transaction on a small SQLite
// file of its own next to the store: SQLite's file locks work on every system the store
// does, and the system lets go of them when the process ends, so a process that died
// sending never keeps the others from sending.

// LockFile is the send lock's file, next to the store.
const LockFile = "send.lock"

// ErrSendLocked is another process (or another sender of this one) sending.
var ErrSendLocked = i18n.Errorf(tSendLocked)

// sendMus keep two senders of one process apart before they reach the file: one mutex per
// lock file (path → *sync.Mutex), so that the senders of different stores (the tests'
// repositories running at once) do not keep each other waiting.
var sendMus sync.Map

// LockSend takes the send lock without waiting: ErrSendLocked when someone holds it. The
// returned func lets go of it.
func (s *Store) LockSend(ctx context.Context) (func(), error) {
	return s.lockNamed(ctx, LockFile, &sendMus, ErrSendLocked)
}

// WebLockFile is the lock of `yugao web`, next to the store: one Web server a repository
// (openspec/changes/archive/2026-12-07-web-approval design.md 1 章).
const WebLockFile = "web.lock"

// ErrWebLocked is another `yugao web` running on the repository.
var ErrWebLocked = i18n.Errorf(tWebLocked)

// webMus are sendMus for the Web lock.
var webMus sync.Map

// LockWeb takes the Web server's lock without waiting: ErrWebLocked when another holds
// it. The returned func lets go of it; the system lets go of it when the process ends.
func (s *Store) LockWeb(ctx context.Context) (func(), error) {
	return s.lockNamed(ctx, WebLockFile, &webMus, ErrWebLocked)
}

// lockNamed takes the lock of file name next to the store without waiting: busy when
// someone holds it.
func (s *Store) lockNamed(ctx context.Context, name string, mus *sync.Map, busy error) (func(), error) {
	path := filepath.Join(filepath.Dir(s.path), name)
	// One store by two names (a link to its folder) is one mutex: keyed by the folder's
	// real path.
	key := filepath.Dir(path)
	if real, err := filepath.EvalSymlinks(key); err == nil {
		key = real
	}
	m, _ := mus.LoadOrStore(key, &sync.Mutex{})
	sendMu := m.(*sync.Mutex)
	if !sendMu.TryLock() {
		return nil, busy
	}
	unlock, err := lockFile(ctx, path)
	if err != nil {
		sendMu.Unlock()
		if errors.Is(err, ErrSendLocked) {
			err = busy
		}
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			unlock()
			sendMu.Unlock()
		})
	}, nil
}

func lockFile(ctx context.Context, path string) (func(), error) {
	unlock, junk, err := tryLockFile(ctx, path)
	if err == nil || junk == nil {
		return unlock, err
	}
	// Not a database (junk left by a crash, or written by anyone who can write .git): it
	// is put aside and made again, once, unless it was replaced meanwhile (by a process
	// that did the same and holds the new one).
	if fi, lerr := os.Lstat(path); lerr == nil && os.SameFile(fi, junk) {
		if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return nil, err
		}
	}
	unlock, _, err = tryLockFile(ctx, path)
	return unlock, err
}

// tryLockFile takes the lock on the file at path. When the file is not a database, junk
// is the file it was.
func tryLockFile(ctx context.Context, path string) (unlock func(), junk fs.FileInfo, err error) {
	// The folder was checked when the store was opened; the file must be a plain file of
	// its own (not a link somewhere else), and stay the one checked.
	fi, err := os.Lstat(path)
	if err == nil && !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a plain file", path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|noFollow, 0o600)
	if err != nil {
		return nil, nil, err
	}
	opened, err := f.Stat()
	f.Close()
	if err != nil {
		return nil, nil, err
	}
	if fi != nil && !os.SameFile(fi, opened) {
		return nil, nil, fmt.Errorf("%s was replaced while it was opened", path)
	}
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=busy_timeout(0)&_txlock=exclusive"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if err := ctx.Err(); err != nil {
		db.Close()
		return nil, nil, err
	}
	// Not ctx: the transaction would end with it, on its own time, so the lock would go while
	// its holder, told to stop, still records what it sent, or stay a little after unlock. It
	// does not wait (busy_timeout).
	tx, err := db.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		db.Close()
		var se *sqlite.Error
		switch {
		case isBusy(err):
			return nil, nil, ErrSendLocked
		case errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_NOTADB:
			return nil, opened, err
		}
		return nil, nil, err
	}
	return func() {
		tx.Rollback()
		db.Close()
	}, nil, nil
}
