package store

import (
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
// once, every open succeeds, and every copy is of the old version and private.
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
			s, err := Open(ctx, path)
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

// A backups folder that is a link, or a file, stops the migration: the store stays as it
// was (version 1) and nothing is written through the link.
func TestAttackBackupFolderIsNotAFolder(t *testing.T) {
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

// A store that is opened read-only-ly up to date, or newer, gets no copy.
func TestAttackNoCopyWhenUpToDate(t *testing.T) {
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
