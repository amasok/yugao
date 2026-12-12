package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func oldStore(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations[:1]); err != nil {
		t.Fatal(err)
	}
	db.Close()
}

// Several processes (here, several opens) move an old store at once: it ends up migrated
// once, every open succeeds, and every copy is of the old version and private. They wait
// for the one that migrates as long as the test runs (heldBusy), whatever the load.
func TestAttackBackupConcurrentOpens(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "yugao.db")
	oldStore(t, path)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := heldBusy(t).openPath(ctx, path)
			errs[i] = err
			if err == nil {
				s.Close()
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Errorf("open: %v", err)
		}
	}
	copies, _ := filepath.Glob(filepath.Join(dir, BackupDir, "*"))
	if len(copies) == 0 {
		t.Fatal("no copy")
	}
	for _, c := range copies {
		fi, err := os.Stat(c)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", c, fi.Mode(), err)
		}
		db, err := sql.Open("sqlite", "file:"+c+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		var v int
		if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
			t.Errorf("%s: version %d, %v", c, v, err)
		}
		db.Close()
	}
	if fi, err := os.Stat(filepath.Join(dir, BackupDir)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder: %v %v", fi, err)
	}
}

// The migrations from one version to the last are applied as a whole (#86): a store is
// never left (nor seen by another process, which would copy it) between two of them. Here
// the last migration fails after the one before it succeeded: the store stays at its old
// version, and the open that migrates it next copies that version.
func TestAttackMigrationNeverStopsHalfway(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "yugao.db")
	oldStore(t, path)
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	broken := append(append([]string{}, migrations[:2]...), "THIS IS NOT SQL")
	var copied []int
	before := func(_ context.Context, v int) error { copied = append(copied, v); return nil }
	if err := migrateWith(ctx, db, broken, before); err == nil {
		t.Fatal("the broken migration did not fail")
	}
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
		t.Errorf("after a failed migration: version %d, %v (want 1)", v, err)
	}
	if err := migrateWith(ctx, db, migrations, before); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if len(copied) != 2 || copied[0] != 1 || copied[1] != 1 {
		t.Errorf("copied versions = %v, want [1 1]", copied)
	}
}

// A backups folder that is a link, or a file, stops the migration: the store stays as it
// was (version 1) and nothing is written through the link.
func TestAttackBackupFolderIsNotAFolder(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"symlink", "file"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "yugao.db")
			oldStore(t, path)
			elsewhere := t.TempDir()
			bk := filepath.Join(dir, BackupDir)
			if kind == "symlink" {
				if err := os.Symlink(elsewhere, bk); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(bk, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if s, err := Open(ctx, path); err == nil {
				s.Close()
				t.Fatal("opened and migrated")
			}
			if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
				t.Errorf("written through the link: %v", left)
			}
			db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var v int
			if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
				t.Errorf("the store moved on: version %d, %v", v, err)
			}
		})
	}
}

// backups/ replaced by a link after it was looked at (from a sandbox, at any moment): the
// copy is still written into the folder that was opened, and nothing through the link.
func TestAttackBackupFolderSwappedForALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "yugao.db")
	oldStore(t, path)
	elsewhere := t.TempDir()
	bk := filepath.Join(dir, BackupDir)
	o := osOpening()
	o.backup = func() {
		if err := os.Rename(bk, bk+".old"); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(elsewhere, bk); err != nil {
			t.Error(err)
		}
	}
	if s, err := o.openPath(ctx, path); err == nil {
		s.Close()
	}
	if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
		t.Errorf("written through the link: %v", left)
	}
	if copies, _ := filepath.Glob(filepath.Join(bk+".old", "yugao-v1-*.db")); len(copies) != 1 {
		t.Errorf("copies in the folder opened: %v", copies)
	}
}

// A store that is opened read-only-ly up to date, or newer, gets no copy.
func TestAttackNoCopyWhenUpToDate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "yugao.db")
	s := openNew(t, path)
	s.Close()
	for i := 0; i < 3; i++ {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	if _, err := os.Stat(filepath.Join(dir, BackupDir)); err == nil {
		t.Error("a backups folder for a store that needed no migration")
	}
}
