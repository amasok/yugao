//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/repopath"
)

// Attacks on a resolved repopath.Common (Issue #154 段 c): its links are not resolved
// again before the store opens, so anything made a link between the check and the
// opening must still be refused, whichever way the store is opened.

// layout is <real tmp>/above/repo/.git with a store, as nestedGitDir, and a second one
// (other) of the same shape elsewhere whose store must stay untouched.
type layout struct {
	c, above           string
	otherC, otherAbove string
	otherSum           [32]byte
}

func newLayout(t *testing.T) layout {
	t.Helper()
	c, above := nestedGitDir(t)
	oc, oabove := nestedGitDir(t)
	return layout{c: c, above: above, otherC: oc, otherAbove: oabove, otherSum: sum(t, Path(oc))}
}

func (l layout) otherUntouched(t *testing.T) {
	t.Helper()
	if sum(t, Path(l.otherC)) != l.otherSum {
		t.Error("the other store changed")
	}
}

// swaps are the replacements an attacker can make between the checks and the opening.
var swaps = map[string]func(t *testing.T, l layout){
	"folder above the repository": func(t *testing.T, l layout) {
		if err := os.Rename(l.above, l.above+".orig"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(l.otherAbove, l.above); err != nil {
			t.Fatal(err)
		}
	},
	"repository folder": func(t *testing.T, l layout) {
		r := filepath.Dir(l.c)
		if err := os.Rename(r, r+".orig"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(l.otherC), r); err != nil {
			t.Fatal(err)
		}
	},
	".git": func(t *testing.T, l layout) {
		if err := os.Rename(l.c, l.c+".orig"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(l.otherC, l.c); err != nil {
			t.Fatal(err)
		}
	},
	"yugao/": func(t *testing.T, l layout) {
		d := filepath.Join(l.c, DirName)
		if err := os.Rename(d, d+".orig"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(l.otherC, DirName), d); err != nil {
			t.Fatal(err)
		}
	},
	"yugao.db": func(t *testing.T, l layout) {
		p := Path(l.c)
		if err := os.Rename(p, p+".orig"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(Path(l.otherC), p); err != nil {
			t.Fatal(err)
		}
	},
}

// A resolved common directory is refused, by every way of opening an existing store, when
// something on its way is made a link after the checks.
func TestAttackResolvedSwapExisting(t *testing.T) {
	t.Parallel()
	doors := map[string]func(o *opening, rc repopath.Common) error{
		"openReadOnly": func(o *opening, rc repopath.Common) error {
			r, err := o.openReadOnly(bg, rc)
			if err == nil {
				// The connection is made lazily: reading it is where a swap shows.
				_, err = r.Version(bg)
				r.Close()
			}
			return err
		},
		"openExisting": func(o *opening, rc repopath.Common) error {
			s, err := o.openExisting(bg, rc)
			if err == nil {
				s.Close()
			}
			return err
		},
		"openMigrateFrom": func(o *opening, rc repopath.Common) error {
			s, err := o.openMigrateFrom(bg, rc, len(migrations)-1)
			if err == nil {
				s.Close()
			}
			return err
		},
	}
	for sname, swap := range swaps {
		for dname, door := range doors {
			t.Run(sname+"/"+dname, func(t *testing.T) {
				t.Parallel()
				l := newLayout(t)
				o := osOpening()
				o.place = func() { swap(t, l) }
				if err := door(o, resolvedAt(t, l.c)); err == nil {
					t.Fatal("opened through a swapped path")
				}
				l.otherUntouched(t)
			})
		}
	}
}

// The same swaps for OpenInRepo and OpenNew, between the checks and SQLite's opening.
func TestAttackResolvedSwapInRepo(t *testing.T) {
	t.Parallel()
	for sname, swap := range swaps {
		for _, fresh := range []bool{false, true} {
			name := sname + "/OpenInRepo"
			if fresh {
				name = sname + "/OpenNew"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				l := newLayout(t)
				if fresh {
					// OpenNew wants no store yet.
					if err := os.RemoveAll(filepath.Join(l.c, DirName)); err != nil {
						t.Fatal(err)
					}
				}
				o := osOpening()
				o.open = func() { swap(t, l) }
				s, err := o.openRepoStore(bg, resolvedAt(t, l.c), fresh)
				if err == nil {
					s.Close()
					t.Fatal("opened through a swapped path")
				}
				l.otherUntouched(t)
			})
		}
	}
}

// The zero Common (no directory) is refused by every door, not opened as ".".
func TestAttackZeroCommonRefused(t *testing.T) {
	t.Parallel()
	var z repopath.Common
	if s, err := OpenExisting(bg, z); err == nil {
		s.Close()
		t.Error("OpenExisting(zero)")
	}
	if r, err := OpenReadOnly(bg, z); err == nil {
		r.Close()
		t.Error("OpenReadOnly(zero)")
	}
	if s, err := OpenMigrateFrom(bg, z, 0); err == nil {
		s.Close()
		t.Error("OpenMigrateFrom(zero)")
	}
	if s, err := OpenInRepo(bg, z); err == nil {
		s.Close()
		t.Error("OpenInRepo(zero)")
	}
	if s, err := OpenNew(bg, z); err == nil {
		s.Close()
		t.Error("OpenNew(zero)")
	}
}

// A found Common keeps the old behaviour: the folder above the repository made a link is
// followed (resolved by the store just before opening), where a resolved one is ErrSwapped.
func TestAttackFoundFollowsUpperLinkResolvedDoesNot(t *testing.T) {
	t.Parallel()
	c, above := nestedGitDir(t)
	moved := above + "-moved"
	if err := os.Rename(above, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, above); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenExisting(bg, resolvedAt(t, filepath.Join(moved, "repo", ".git"))); err != nil {
		t.Fatalf("resolved at the real place = %v, want it opened", err)
	}
	ro, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatalf("found through the link = %v", err)
	}
	ro.Close()
	// The path above, as the resolved Common of the old name, is the swap.
	if _, err := OpenReadOnly(bg, resolvedAt(t, filepath.Join(moved, "repo", ".git"))); errors.Is(err, ErrSwapped) {
		t.Error("a resolved common at the real place refused as swapped")
	}
}
