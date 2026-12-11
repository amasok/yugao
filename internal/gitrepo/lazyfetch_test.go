package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// lazyClone is a blob:none partial clone of a repository with commits c1 and c2 (the clone
// has their commits and trees, not their blobs) and c3, made after the clone (the clone
// does not have it at all). mark is a file that the clone's settings, set by the caller,
// make a fetch from the promisor remote create.
type lazyClone struct {
	dst, mark  string
	c1, c2, c3 string
}

func newLazyClone(t *testing.T) *lazyClone {
	t.Helper()
	src := gitfixture.New(t)
	src.Write("a.txt", "one\n")
	c1 := src.Commit("a")
	src.Write("a.txt", "two\n")
	c2 := src.Commit("b")
	src.Git("config", "uploadpack.allowFilter", "true")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "clone")
	src.Git("clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+src.Dir, dst)
	src.Write("a.txt", "three\n")
	c3 := src.Commit("c")
	return &lazyClone{dst: dst, mark: filepath.Join(dir, "fetched"), c1: c1, c2: c2, c3: c3}
}

func (l *lazyClone) fetched() bool {
	_, err := os.Lstat(l.mark)
	return err == nil
}

// The reads (a diff, the log, merge-bases, a file, a commit's lookup) never fetch what a
// partial clone left out, whatever git's version: the promisor remote's transport (its
// upload-pack, its ssh command, a remote helper) is not run. With git before 2.44,
// GIT_NO_LAZY_FETCH does nothing; GIT_ALLOW_PROTOCOL=none still stops the fetch.
func TestReadsDoNotFetchInPartialClone(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T, l *lazyClone)
	}{
		{"upload-pack", func(t *testing.T, l *lazyClone) {
			gitfixture.At(t, l.dst).Git("config", "remote.origin.uploadpack", "touch '"+l.mark+"'; git-upload-pack")
		}},
		{"ssh", func(t *testing.T, l *lazyClone) {
			g := gitfixture.At(t, l.dst)
			g.Git("config", "remote.origin.url", "ssh://example.invalid/repo.git")
			g.Git("config", "core.sshCommand", "touch '"+l.mark+"'; false")
		}},
		{"remote helper", func(t *testing.T, l *lazyClone) {
			bin := t.TempDir()
			script := "#!/bin/sh\ntouch '" + l.mark + "'\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "git-remote-yugaotest"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			gitfixture.At(t, l.dst).Git("config", "remote.origin.url", "yugaotest::x")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLazyClone(t)
			c.set(t, l)
			// The process's environment does not turn the protection off.
			t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh:yugaotest")
			t.Setenv("GIT_NO_LAZY_FETCH", "0")
			repo, err := Open(ctx, osEnv, l.dst)
			if err != nil {
				t.Fatal(err)
			}
			check := func(what string, err error) {
				t.Helper()
				if l.fetched() {
					t.Fatalf("%s ran the promisor remote's command (err %v)", what, err)
				}
			}
			_, err = repo.Diff(ctx, l.c1, l.c2)
			check("Diff", err)
			if !errors.Is(err, ErrNotFetched) || !strings.Contains(err.Error(), "取ってきて") {
				t.Errorf("Diff of missing blobs = %v; want ErrNotFetched", err)
			}
			_, err = repo.File(ctx, l.c2, "a.txt", 100)
			check("File", err)
			if !errors.Is(err, ErrNotFetched) {
				t.Errorf("File of a missing blob = %v; want ErrNotFetched", err)
			}
			_, err = repo.FileSize(ctx, l.c2, "a.txt")
			check("FileSize", err)
			_, err = repo.Log(ctx, l.c1, l.c3)
			check("Log", err)
			_, err = repo.Commits(ctx, l.c1, l.c3)
			check("Commits", err)
			_, err = repo.MergeBase(ctx, "origin", "main", l.c3)
			check("MergeBase", err)
			_, err = repo.MergeBaseOf(ctx, l.c2, l.c3)
			check("MergeBaseOf", err)
			_, err = repo.IsAncestor(ctx, l.c1, l.c3)
			check("IsAncestor", err)
			_, err = repo.HasCommit(ctx, l.c3)
			check("HasCommit", err)
			_, err = repo.ResolveCommit(ctx, l.c3)
			check("ResolveCommit", err)
			_, err = repo.Subjects(ctx, []string{l.c3})
			check("Subjects", err)
			// What the clone has is still read.
			if ok, err := repo.HasCommit(ctx, l.c2); !ok || err != nil {
				t.Errorf("HasCommit(c2) = %v, %v", ok, err)
			}
			if log, err := repo.Log(ctx, l.c1, l.c2); err != nil || len(log) != 1 {
				t.Errorf("Log(c1..c2) = %+v, %v", log, err)
			}

			// The settings do run with a git that may fetch: the test sees a fetch.
			os.Unsetenv("GIT_ALLOW_PROTOCOL")
			os.Unsetenv("GIT_NO_LAZY_FETCH")
			gitfixture.At(t, l.dst).TryGit("cat-file", "-p", l.c2+":a.txt")
			if !l.fetched() {
				t.Fatal("a plain git did not run the promisor remote's command: the test proves nothing")
			}
		})
	}
}

// In a repository that is not a partial clone, a failing read is not said to need a fetch.
func TestMissingObjectOutsidePartialCloneIsNotNotFetched(t *testing.T) {
	r := gitfixture.New(t)
	oid := r.Head()
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.File(ctx, oid, "missing.txt", 100)
	if err == nil || errors.Is(err, ErrNotFetched) {
		t.Errorf("File of a missing path = %v", err)
	}
}
