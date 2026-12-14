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

// Attacks on OpenNew (openspec/changes/cross-planned design.md 4.2 の 3).

// Many at once: exactly one makes the store, the others are ErrNotNew.
func TestOpenNewAttackRace(t *testing.T) {
	c := common(t)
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
}

// yugao/ a link (to a folder with a store, or to nowhere): ErrNotNew, nothing made or
// written through it.
func TestOpenNewAttackLinkedFolder(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]func(t *testing.T) string{
		"folder":   func(t *testing.T) string { return t.TempDir() },
		"dangling": func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone") },
	} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			to := target(t)
			if err := os.Symlink(to, filepath.Join(c, DirName)); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
				t.Fatalf("err = %v", err)
			}
			if ents, _ := os.ReadDir(to); len(ents) != 0 {
				t.Errorf("written through the link: %v", ents)
			}
		})
	}
}

// yugao.db a link (dangling too), or a folder, in a yugao/ that is there: ErrNotNew, the
// target not made.
func TestOpenNewAttackLinkedDB(t *testing.T) {
	t.Parallel()
	c := common(t)
	dir := filepath.Join(c, DirName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "gone.db")
	if err := os.Symlink(to, filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenNew(context.Background(), foundAt(c)); !errors.Is(err, ErrNotNew) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the link's target was made: %v", err)
	}
}

// The common directory itself a link: refused as OpenInRepo refuses it, nothing made.
func TestOpenNewAttackLinkedCommon(t *testing.T) {
	t.Parallel()
	real := common(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenNew(context.Background(), foundAt(link)); err == nil {
		s.Close()
		t.Fatal("opened through a link")
	}
	if _, err := os.Lstat(filepath.Join(real, DirName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("yugao/ was made through the link: %v", err)
	}
}
