package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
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
var ErrSendLocked = errors.New("別のプロセスが送っています")

// sendMu keeps two senders of one process apart before they reach the file.
var sendMu sync.Mutex

// LockSend takes the send lock without waiting: ErrSendLocked when someone holds it. The
// returned func lets go of it.
func (s *Store) LockSend(ctx context.Context) (func(), error) {
	if !sendMu.TryLock() {
		return nil, ErrSendLocked
	}
	path := filepath.Join(filepath.Dir(s.path), LockFile)
	unlock, err := lockFile(ctx, path)
	if err != nil {
		sendMu.Unlock()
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
	// The folder was checked when the store was opened; the file must be a plain file of
	// its own (not a link somewhere else).
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file", path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=busy_timeout(0)&_txlock=exclusive"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		db.Close()
		if isBusy(err) {
			return nil, ErrSendLocked
		}
		return nil, err
	}
	return func() {
		tx.Rollback()
		db.Close()
	}, nil
}
