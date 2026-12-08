//go:build !windows

package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The paths read from a worktree's files are looked at only when spelt as the repository's
// own (a UNC path or autofs's /net/<host> would make a connection to another machine), and
// the errors of the system carry no path.

// watchStats records the paths sameAs and sameAsL look at, and looks at none under /net/.
func watchStats(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	oldS, oldL := statPath, lstatPath
	t.Cleanup(func() { statPath, lstatPath = oldS, oldL })
	watch := func(look func(string) (fs.FileInfo, error)) func(string) (fs.FileInfo, error) {
		return func(p string) (fs.FileInfo, error) {
			mu.Lock()
			seen = append(seen, p)
			mu.Unlock()
			if strings.HasPrefix(p, "/net/") {
				return nil, fs.ErrNotExist
			}
			return look(p)
		}
	}
	statPath, lstatPath = watch(os.Stat), watch(os.Lstat)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

func TestWorktreesPathElsewhereIsNotLookedAt(t *testing.T) {
	for _, tc := range []struct {
		name string
		// write rewrites a file of the worktree wt (record rec) to spell a path under alt,
		// a link to the folder it names (made by link).
		link  func(x *wtFixture, wt string) string
		write func(t *testing.T, x *wtFixture, wt, rec, alt string)
	}{
		{"gitfile", func(x *wtFixture, _ string) string { return x.git }, func(t *testing.T, _ *wtFixture, wt, _, alt string) {
			mustWrite(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(alt, "worktrees", "a")+"\n")
		}},
		{"commondir", func(x *wtFixture, _ string) string { return x.git }, func(t *testing.T, _ *wtFixture, _, rec, alt string) {
			mustWrite(t, filepath.Join(rec, "commondir"), alt+"\n")
		}},
		{"gitdir", func(_ *wtFixture, wt string) string { return wt }, func(t *testing.T, _ *wtFixture, _, rec, alt string) {
			mustWrite(t, filepath.Join(rec, "gitdir"), filepath.Join(alt, ".git")+"\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newWT(t)
			wt := x.add(t, "a", "alpha")
			if got := branches(x.scan(t)); got != ".worktrees/a=alpha" {
				t.Fatalf("before: %q", got)
			}
			rec := filepath.Join(x.git, "worktrees", "a")
			alt := filepath.Join(t.TempDir(), "alt")
			if err := os.Symlink(tc.link(x, wt), alt); err != nil {
				t.Fatal(err)
			}
			tc.write(t, x, wt, rec, alt)
			seen := watchStats(t)
			if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
				t.Errorf("a path spelt elsewhere (a link to the right folder) was believed: %+v", w)
			}
			for _, p := range seen() {
				if strings.HasPrefix(p, alt) {
					t.Errorf("%s was looked at", p)
				}
			}
		})
	}
}

// Paths of another machine (autofs's /net/<host>) in each file are never looked at.
func TestWorktreesNetPathIsNotLookedAt(t *testing.T) {
	const host = "/net/yugao-test-host/x"
	for _, tc := range []struct {
		name  string
		write func(t *testing.T, wt, rec string)
	}{
		{"gitfile", func(t *testing.T, wt, _ string) {
			mustWrite(t, filepath.Join(wt, ".git"), "gitdir: "+host+"/.git/worktrees/a\n")
		}},
		{"commondir", func(t *testing.T, _, rec string) { mustWrite(t, filepath.Join(rec, "commondir"), host+"/.git\n") }},
		{"gitdir", func(t *testing.T, _, rec string) { mustWrite(t, filepath.Join(rec, "gitdir"), host+"/a/.git\n") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newWT(t)
			wt := x.add(t, "a", "alpha")
			tc.write(t, wt, filepath.Join(x.git, "worktrees", "a"))
			seen := watchStats(t)
			if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
				t.Errorf("w = %+v", w)
			}
			for _, p := range seen() {
				if strings.HasPrefix(p, "/net/") {
					t.Errorf("%s was looked at", p)
				}
			}
		})
	}
}

// A place that may not be read: the error is a fixed sentence, with no path in it.
func TestWorktreesErrorHasNoPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	x := newWT(t)
	x.add(t, "a", "alpha")
	if err := os.Chmod(x.wts, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(x.wts, 0o755) })
	_, err := x.f.Worktrees("repo", ".worktrees")
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "/") || strings.Contains(err.Error(), x.base) {
		t.Errorf("the error carries a path: %q", err)
	}
	var re *RepoError
	if !errors.As(err, &re) {
		t.Errorf("err = %T %v, want a *RepoError", err, err)
	}
}

func TestValidBranchUnicodeSpaces(t *testing.T) {
	for _, s := range []string{"a b", "a　b", "a b", "a b", "a\u0085b", "a b"} {
		if ValidBranch(s) {
			t.Errorf("ValidBranch(%q) = true", s)
		}
	}
}
