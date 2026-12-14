//go:build !windows

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Attacks on OpenNew in a yugao/ there already (#99 の 1).

func mkYugao(t *testing.T, c string, mode os.FileMode) string {
	t.Helper()
	dir := filepath.Join(c, DirName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A yugao/ that is not a folder to make a store in is ErrNotNew, and nothing is made in it.
func TestOpenNewExistingAttackBadFolder(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, c string) string{
		"open to the group": func(t *testing.T, c string) string { return mkYugao(t, c, 0o770) },
		"open to others":    func(t *testing.T, c string) string { return mkYugao(t, c, 0o707) },
		"a file": func(t *testing.T, c string) string {
			p := filepath.Join(c, DirName)
			write(t, p, "x")
			return p
		},
		"a link to a folder": func(t *testing.T, c string) string {
			to := t.TempDir()
			if err := os.Symlink(to, filepath.Join(c, DirName)); err != nil {
				t.Fatal(err)
			}
			return to
		},
	}
	for name, put := range cases {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			p := put(t, c)
			_, err := OpenNew(context.Background(), foundAt(c))
			if !errors.Is(err, ErrNotNew) {
				t.Fatalf("err = %v, want ErrNotNew", err)
			}
			if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
				if es, _ := os.ReadDir(p); len(es) != 0 {
					t.Errorf("something was made in %s: %v", p, es)
				}
			}
		})
	}
}

// yugao.db, -wal and -shm that are links (even dangling), folders or fifos count as there.
func TestOpenNewExistingAttackOddEntries(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		for name, put := range map[string]func(t *testing.T, p string){
			"dangling link": func(t *testing.T, p string) {
				if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), p); err != nil {
					t.Fatal(err)
				}
			},
			"folder": func(t *testing.T, p string) {
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
			},
			"empty file": func(t *testing.T, p string) { write(t, p, "") },
		} {
			t.Run(name+suffix, func(t *testing.T) {
				c := common(t)
				dir := mkYugao(t, c, 0o700)
				p := filepath.Join(dir, FileName+suffix)
				put(t, p)
				before, _ := os.Lstat(p)
				_, err := OpenNew(context.Background(), foundAt(c))
				if !errors.Is(err, ErrNotNew) {
					t.Fatalf("err = %v, want ErrNotNew", err)
				}
				after, err := os.Lstat(p)
				if err != nil || !os.SameFile(before, after) {
					t.Errorf("%s was changed: %v", p, err)
				}
				for _, other := range []string{"", "-wal", "-shm"} {
					if other == suffix {
						continue
					}
					if _, err := os.Lstat(filepath.Join(dir, FileName+other)); err == nil {
						t.Errorf("%s was made beside it", FileName+other)
					}
				}
			})
		}
	}
}

// Many at once in a yugao/ that is there, with backups/ in it: exactly one makes the store,
// the others are ErrNotNew, and backups/ is left as it is.
func TestOpenNewExistingAttackRace(t *testing.T) {
	c := common(t)
	dir := mkYugao(t, c, 0o700)
	b := filepath.Join(dir, "backups")
	if err := os.Mkdir(b, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(b, "keep.db"), "keep")
	const n = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, notNew := 0, 0
	var other []error
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenNew(context.Background(), foundAt(c))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
				s.Close()
			case errors.Is(err, ErrNotNew):
				notNew++
			default:
				other = append(other, err)
			}
		}()
	}
	wg.Wait()
	if won != 1 || notNew != n-1 {
		t.Errorf("won = %d, not new = %d, other = %v", won, notNew, other)
	}
	es, _ := os.ReadDir(b)
	if len(es) != 1 {
		t.Errorf("backups/ = %v", es)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "keep.db")); string(got) != "keep" {
		t.Errorf("keep.db = %q", got)
	}
}

// A store that is there is not migrated, moved or backed up by OpenNew.
func TestOpenNewExistingAttackLeavesStore(t *testing.T) {
	t.Parallel()
	c := common(t)
	s, err := OpenInRepo(context.Background(), foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	dir := filepath.Join(c, DirName)
	before := listing(t, dir)
	if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
		t.Fatalf("err = %v", err)
	}
	if after := listing(t, dir); after != before {
		t.Errorf("folder changed:\n%s\n%s", before, after)
	}
}

func listing(t *testing.T, dir string) string {
	t.Helper()
	var out string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out += p + " " + fi.Mode().String() + " " + fi.ModTime().String() + "\n"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
