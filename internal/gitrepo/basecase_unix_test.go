//go:build unix

package gitrepo

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// failingGit is the repository at dir with a git that fails for the calls whose arguments
// match the shell pattern.
func failingGit(t *testing.T, dir, pattern string) *Repo {
	t.Helper()
	bin := t.TempDir()
	testenv.WriteScript(t, filepath.Join(bin, "git"),
		"#!/bin/sh\ncase \"$*\" in "+pattern+") echo 'fatal: failed' >&2; exit 128;; esac\nexec '"+filepath.Join(realGitDir(t), "git")+"' \"$@\"\n")
	repo, err := Open(ctx, mapEnv(t, map[string]string{"PATH": bin + ":/usr/bin:/bin"}), dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

// A git that fails is not taken for a branch that is not there: neither BranchOID says so,
// nor does MergeBase read the local branch instead of the remote's.
func TestFailedGitIsNotAMissingBranch(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Git("update-ref", "refs/remotes/origin/main", r.Head())
	head := r.Feature("work", "a.txt", "a\n")

	var none *review.NoBranchError
	if _, err := failingGit(t, r.Dir, "*rev-parse*refs/heads/work^*").BranchOID(ctx, "work"); err == nil || errors.As(err, &none) {
		t.Errorf("BranchOID with a git that fails = %v", err)
	}
	if mb, err := failingGit(t, r.Dir, "*rev-parse*refs/remotes/origin/main^*").MergeBase(ctx, "origin", "main", head); err == nil {
		t.Errorf("MergeBase read %s though the remote's branch could not be read", mb)
	}
	if err := failingGit(t, r.Dir, "*check-ref-format*").CheckBranch(ctx, "work"); err == nil || errors.Is(err, ErrBadBranch) {
		t.Errorf("CheckBranch with a git that fails = %v", err)
	}
	// Settings git cannot read stop --branch alone.
	if err := failingGit(t, r.Dir, "*check-ref-format*--branch*").CheckBranch(ctx, "work"); err == nil || errors.Is(err, ErrBadBranch) {
		t.Errorf("CheckBranch with a --branch that fails = %v", err)
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.BranchOID(ctx, "nope"); !errors.As(err, &none) || none.Name != "nope" {
		t.Errorf("BranchOID of a missing branch = %v", err)
	}
}

// Nor for a remote-tracking ref that is not there, also where git does not say whether a
// bare repository's branches are read in its place.
func TestFailedGitIsNotAMissingTrackingRef(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Git("update-ref", "refs/remotes/origin/main", r.Head())
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	for _, tc := range []struct{ dir, pattern string }{
		{r.Dir, "*rev-parse*refs/remotes/origin/main^*"},
		{b.Feature.Dir, "*rev-parse*refs/heads/main^*"},
		{b.Feature.Dir, "*config*remote.origin.fetch*"},
	} {
		oid, ok, err := failingGit(t, tc.dir, tc.pattern).TrackingOID(ctx, "origin", "main")
		var ge *Error
		if !errors.As(err, &ge) || ge.Exit != 128 || ok || oid != "" {
			t.Errorf("%s: TrackingOID = %q, %v, %v, want git's failure", tc.pattern, oid, ok, err)
		}
	}
}
