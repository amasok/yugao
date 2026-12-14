//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/repopath"
)

// foundAt is the git folder p as the cross-repo view hands it (workspace.FindRepo's, its
// links not resolved: repopath.FoundCommon), "" the zero Common. The store resolves the
// folder above the repository itself, as it did with a plain string before #154 段 c.
func foundAt(p string) repopath.Common {
	c, _ := repopath.FoundCommon(p)
	return c
}

// resolvedAt is the git folder p with its links resolved, as gitrepo hands it
// (repopath.ResolveCommon).
func resolvedAt(t *testing.T, p string) repopath.Common {
	t.Helper()
	c, err := repopath.ResolveCommon(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// nestedGitDir is <real tmp>/above/repo/.git with a store of the current version, and
// the folder above the repository (above).
func nestedGitDir(t *testing.T) (c, above string) {
	t.Helper()
	above = filepath.Join(common(t), "above")
	c = filepath.Join(above, "repo", ".git")
	if err := os.MkdirAll(c, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	return c, above
}

// A common directory gitrepo resolved opens as any other, by all three ways of opening.
func TestResolvedCommonOpens(t *testing.T) {
	t.Parallel()
	c, _ := nestedGitDir(t)
	rc := resolvedAt(t, c)
	ro, err := OpenReadOnly(bg, rc)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	ro.Close()
	s, err := OpenExisting(bg, rc)
	if err != nil {
		t.Fatalf("OpenExisting: %v", err)
	}
	s.Close()
	s, err = OpenMigrateFrom(bg, rc, len(migrations)-1)
	if !errors.Is(err, ErrVersionChanged) {
		if err == nil {
			s.Close()
		}
		t.Fatalf("OpenMigrateFrom from an older version = %v, want ErrVersionChanged", err)
	}
}

// A resolved common directory is not resolved again (Issue #154 段 c): the folder above
// the repository made a link after gitrepo resolved it is found as a swap, where a found
// one (resolved by the store just before opening) follows the link as it did before.
func TestResolvedCommonIsNotResolvedAgain(t *testing.T) {
	t.Parallel()
	c, above := nestedGitDir(t)
	rc := resolvedAt(t, c)
	moved := above + "-moved"
	if err := os.Rename(above, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, above); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenReadOnly(bg, rc); !errors.Is(err, ErrSwapped) {
		t.Errorf("OpenReadOnly(resolved) = %v, want ErrSwapped", err)
	}
	if s, err := OpenExisting(bg, rc); !errors.Is(err, ErrSwapped) {
		if err == nil {
			s.Close()
		}
		t.Errorf("OpenExisting(resolved) = %v, want ErrSwapped", err)
	}
	ro, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatalf("OpenReadOnly(found) = %v, want it opened through the link", err)
	}
	ro.Close()
}

// .git made a link to another repository's for the moment it is opened is found with a
// resolved common directory too (TestOpenedGitFolderIsTheCheckedOne's, by gitrepo's way).
func TestResolvedCommonSwappedGitFolder(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	other := gitDir(t, true)
	otherSum := sum(t, Path(other))
	o := osOpening()
	o.place = func() {
		os.Rename(c, c+".orig")
		os.Symlink(other, c)
	}
	o.still = func() {
		o.still = nil
		os.Remove(c)
		os.Rename(c+".orig", c)
	}
	if _, err := o.openReadOnly(bg, resolvedAt(t, c)); !errors.Is(err, ErrSwapped) {
		t.Fatalf("err = %v, want ErrSwapped", err)
	}
	if sum(t, Path(other)) != otherSum {
		t.Error("the other store changed")
	}
}
