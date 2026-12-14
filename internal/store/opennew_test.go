//go:build !windows

package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// OpenNew (openspec/changes/cross-planned design.md 4.2 の 3) makes the store only when
// there is none at all: a yugao.db, a -wal or -shm there is ErrNotNew, and
// nothing in it is opened, migrated or changed.
func TestOpenNew(t *testing.T) {
	t.Parallel()
	c := common(t)
	s, err := OpenNew(context.Background(), foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != Version() {
		t.Errorf("user_version = %d, %v", v, err)
	}
	s.Close()
	if fi, err := os.Lstat(filepath.Join(c, DirName)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("yugao/: %v %v", fi, err)
	}
	if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
		t.Errorf("second: %v", err)
	}
}

// #99 の 1: a yugao/ there without yugao.db, -wal or -shm in it (yugao.db deleted, backups/
// left) is no store (ReadExisting says ErrNoData): the store is made in it, what is there
// is left as it is.
func TestOpenNewInAFolderWithoutAStore(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(t *testing.T, dir string){
		"empty folder": func(*testing.T, string) {},
		"backups left": func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "backups"), 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "backups", "old.db"), "old")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			dir := filepath.Join(c, DirName)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			put(t, dir)
			if _, err := OpenExisting(context.Background(), foundAt(c)); !errors.Is(err, ErrNoData) {
				t.Fatalf("OpenExisting: %v", err)
			}
			s, err := OpenNew(context.Background(), foundAt(c))
			if err != nil {
				t.Fatal(err)
			}
			var v int
			if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != Version() {
				t.Errorf("user_version = %d, %v", v, err)
			}
			s.Close()
			if name == "backups left" {
				if b, err := os.ReadFile(filepath.Join(dir, "backups", "old.db")); err != nil || string(b) != "old" {
					t.Errorf("backups/old.db = %q, %v", b, err)
				}
			}
			if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
				t.Errorf("second: %v", err)
			}
		})
	}
}

func TestOpenNewRefusesWhatIsThere(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(t *testing.T, dir string){
		"db":  func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName), "old") },
		"wal": func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName+"-wal"), "old") },
		"shm": func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName+"-shm"), "old") },
	} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			dir := filepath.Join(c, DirName)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			put(t, dir)
			if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
				t.Fatalf("err = %v", err)
			}
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
				if string(b) != "old" {
					t.Errorf("%s = %q", e.Name(), b)
				}
			}
		})
	}
}

// A store written into the file just made, or renamed over it, before it is migrated
// (between the user's yes and the migration): ErrNotNew, neither migrated nor used.
func TestOpenNewRefusesWhatIsWrittenAfter(t *testing.T) {
	t.Parallel()
	old := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE changes (id TEXT); PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	oldBytes, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	for name, put := range map[string]func(t *testing.T, p string){
		"written": func(t *testing.T, p string) { write(t, p, string(oldBytes)) },
		"renamed": func(t *testing.T, p string) {
			write(t, p+".tmp", string(oldBytes))
			if err := os.Rename(p+".tmp", p); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			o := osOpening()
			o.open = func() { put(t, Path(c)) }
			s, oerr := o.openRepoStore(context.Background(), foundAt(c), true)
			if oerr == nil {
				s.Close()
				t.Fatal("opened")
			}
			if name == "written" && !errors.Is(oerr, ErrNotNew) {
				t.Errorf("err = %v", oerr)
			}
			d, err := sql.Open("sqlite", "file:"+Path(c)+"?mode=ro")
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			var v int
			if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 3 {
				t.Errorf("user_version = %d, %v", v, err)
			}
		})
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
