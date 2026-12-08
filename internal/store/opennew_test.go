//go:build !windows

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// OpenNew (openspec/changes/cross-planned design.md 4.2 の 3) makes the store only when
// there is none at all: a yugao/ there, a yugao.db, a -wal or -shm is ErrNotNew, and
// nothing in it is opened, migrated or changed.
func TestOpenNew(t *testing.T) {
	c := common(t)
	s, err := OpenNew(context.Background(), c)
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
	if _, err := OpenNew(context.Background(), c); !errors.Is(err, ErrNotNew) {
		t.Errorf("second: %v", err)
	}
}

func TestOpenNewRefusesWhatIsThere(t *testing.T) {
	for name, put := range map[string]func(t *testing.T, dir string){
		"empty folder": func(*testing.T, string) {},
		"db":           func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName), "old") },
		"wal":          func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName+"-wal"), "old") },
		"shm":          func(t *testing.T, dir string) { write(t, filepath.Join(dir, FileName+"-shm"), "old") },
	} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			dir := filepath.Join(c, DirName)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			put(t, dir)
			if _, err := OpenNew(context.Background(), c); !errors.Is(err, ErrNotNew) {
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

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
