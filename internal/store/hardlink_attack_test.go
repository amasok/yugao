//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #63: yugao.db, -wal and -shm with a second name are refused by every opener, with the
// reason "ハードリンクです" on the right file, and what the other name points at is not
// written.

type opener struct {
	name string
	open func(c string) error
}

func openers() []opener {
	return []opener{
		{"OpenInRepo", func(c string) error {
			s, err := OpenInRepo(bg, foundAt(c))
			if err == nil {
				s.Close()
			}
			return err
		}},
		{"OpenExisting", func(c string) error {
			s, err := OpenExisting(bg, foundAt(c))
			if err == nil {
				s.Close()
			}
			return err
		}},
		{"OpenMigrateFrom", func(c string) error {
			s, err := OpenMigrateFrom(bg, foundAt(c), 0)
			if err == nil {
				s.Close()
			}
			return err
		}},
		{"OpenReadOnly", func(c string) error {
			r, err := OpenReadOnly(bg, foundAt(c))
			if err == nil {
				r.Close()
			}
			return err
		}},
	}
}

func TestAttackHardLinkRefusedByEveryOpener(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FileName, FileName + "-wal", FileName + "-shm"} {
		for _, o := range openers() {
			t.Run(o.name+"/"+name, func(t *testing.T) {
				c := gitDir(t, true)
				p := filepath.Join(c, DirName, name)
				if name != FileName {
					if err := os.WriteFile(p, nil, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				other := filepath.Join(t.TempDir(), "elsewhere")
				if err := os.Link(p, other); err != nil {
					t.Fatal(err)
				}
				dbBefore, otherBefore := sum(t, Path(c)), sum(t, other)
				err := o.open(c)
				if err == nil {
					t.Fatal("opened with a hard link")
				}
				if o.name == "OpenInRepo" {
					// OpenInRepo reports plain errors (not PlaceError), as for its other checks.
					if !strings.Contains(err.Error(), "ハードリンク") || !strings.Contains(err.Error(), name) {
						t.Errorf("error = %v", err)
					}
				} else {
					var pe *PlaceError
					if !errors.As(err, &pe) {
						t.Fatalf("error %T %v, want *PlaceError", err, err)
					}
					if pe.Why != "ハードリンクです" || !strings.HasSuffix(pe.Path, name) {
						t.Errorf("PlaceError = %+v", pe)
					}
				}
				if sum(t, other) != otherBefore {
					t.Error("the other name's file changed")
				}
				if name == FileName && sum(t, Path(c)) != dbBefore {
					t.Error("the store changed")
				}
			})
		}
	}
}

// OpenInRepo (which makes and mends) refuses a hard link as well, for all three files,
// and does not write through it.
func TestAttackHardLinkOpenInRepoNoWrite(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FileName, FileName + "-wal", FileName + "-shm"} {
		t.Run(name, func(t *testing.T) {
			c := gitDir(t, true)
			p := filepath.Join(c, DirName, name)
			if name != FileName {
				os.WriteFile(p, nil, 0o600)
			}
			other := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.Link(p, other); err != nil {
				t.Fatal(err)
			}
			before := sum(t, other)
			if s, err := OpenInRepo(bg, foundAt(c)); err == nil {
				s.Close()
				t.Fatal("opened")
			}
			if sum(t, other) != before {
				t.Error("linked file changed")
			}
		})
	}
}

// Ordinary stores still open: one never linked, a fresh one, a copy storefile made, and
// one whose second name has been removed again.
func TestHardLinkOrdinaryStoresStillOpen(t *testing.T) {
	t.Parallel()
	t.Run("plain", func(t *testing.T) {
		c := gitDir(t, true)
		for _, o := range openers() {
			if o.name == "OpenMigrateFrom" {
				continue // the store is current: ErrVersionChanged is its answer
			}
			if err := o.open(c); err != nil {
				t.Errorf("%s: %v", o.name, err)
			}
		}
	})
	t.Run("fresh", func(t *testing.T) {
		c := gitDir(t, false)
		if err := openers()[0].open(c); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("storefile copy", func(t *testing.T) {
		c := gitDir(t, false)
		if err := os.Mkdir(filepath.Join(c, DirName), 0o700); err != nil {
			t.Fatal(err)
		}
		newFile(t, Path(c))
		if err := os.Chmod(Path(c), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, o := range openers() {
			if o.name == "OpenMigrateFrom" {
				continue
			}
			if err := o.open(c); err != nil {
				t.Errorf("%s: %v", o.name, err)
			}
		}
	})
	t.Run("link removed again", func(t *testing.T) {
		c := gitDir(t, true)
		other := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.Link(Path(c), other); err != nil {
			t.Fatal(err)
		}
		if err := openers()[1].open(c); err == nil {
			t.Fatal("opened while linked")
		}
		os.Remove(other)
		if err := openers()[1].open(c); err != nil {
			t.Errorf("after removing the link: %v", err)
		}
	})
}
