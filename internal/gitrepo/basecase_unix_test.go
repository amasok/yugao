//go:build unix

package gitrepo

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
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

// Where git does not say whether a bare repository keeps remote-tracking refs, nothing is
// read from one a push left behind, and nothing is fetched or moved.
func TestFailedGitIsNotARefspec(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	old := b.Main.Head()
	b.Git("update-ref", "refs/remotes/origin/main", old) // a push's, never moved again
	b.Main.Write("more.txt", "more\n")
	b.Main.Commit("more")
	b.Feature.Git("merge", "-q", "--ff-only", "main")
	b.Feature.Write("a.txt", "a\n")
	head := b.Feature.Commit("work")
	refs := b.Git("for-each-ref")
	RedirectRepoForTests(t, b.Feature.Dir, ffURL, b.Origin.Dir) // (never GitHub, were it to fetch)

	r := failingGit(t, b.Feature.Dir, "*config*--get-all*remote.origin.fetch*")
	for name, call := range map[string]func() (any, error){
		"MergeBase": func() (any, error) { return r.MergeBase(ctx, "origin", "main", head) },
		"CheckBase": func() (any, error) { return nil, r.CheckBase(ctx, "origin", "main") },
		"Tips":      func() (any, error) { return r.Tips(ctx, "origin", head) },
		"FetchBase": func() (any, error) {
			return nil, r.FetchBase(ctx, outbox.BaseFetchRequest{Remote: "origin", Branch: "main", URL: ffURL, Allowed: ffAllowed, OID: head})
		},
		"FollowPRHead": func() (any, error) {
			return r.FollowPRHead(ctx, outbox.HeadFollowRequest{ChangeID: "ch_1", Remote: "origin", Branch: "feat/x", Base: "main",
				URL: ffURL, Allowed: ffAllowed, LocalOID: head, HeadOID: strings.Repeat("a", 40), BaseOID: old}, nil)
		},
	} {
		var ge *Error
		if got, err := call(); !errors.As(err, &ge) || ge.Exit != 128 {
			t.Errorf("%s = %v, %v, want git's failure", name, got, err)
		}
	}
	if got := b.Git("for-each-ref"); got != refs {
		t.Errorf("refs moved:\n%s\nwere:\n%s", got, refs)
	}
}

// A repository that is not bare is not asked: its refspec has no say.
func TestPlainRepositoryIsNotAskedForARefspec(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	main := r.Head()
	r.Git("update-ref", "refs/remotes/origin/main", main)
	head := r.Feature("work", "a.txt", "a\n")
	if mb, err := failingGit(t, r.Dir, "*config*remote.origin.fetch*").MergeBase(ctx, "origin", "main", head); err != nil || mb != main {
		t.Errorf("MergeBase = %q, %v, want %s", mb, err, main)
	}
}

// Nor is it a base that has no common ancestor with the head, or no branch to compare.
func TestFailedGitIsNotAMissingMergeBase(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	first := r.Head()
	head := r.Feature("work", "a.txt", "a\n")
	r.Git("update-ref", "refs/heads/alone", strings.TrimSpace(r.Git("commit-tree", "-m", "alone", first+"^{tree}")))

	var ge *Error
	var none *review.NoMergeBaseError
	if _, err := failingGit(t, r.Dir, "*merge-base*").MergeBase(ctx, "", "main", head); !errors.As(err, &ge) || ge.Exit != 128 || errors.As(err, &none) {
		t.Errorf("MergeBase with a git that fails = %v, want git's failure", err)
	}
	if _, err := failingGit(t, r.Dir, "*merge-base*").MergeBaseOf(ctx, first, head); !errors.As(err, &ge) || ge.Exit != 128 || errors.As(err, &none) {
		t.Errorf("MergeBaseOf with a git that fails = %v, want git's failure", err)
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.MergeBaseOf(ctx, strings.Repeat("a", 40), head); !errors.As(err, &ge) || ge.Exit != 128 || errors.As(err, &none) {
		t.Errorf("MergeBaseOf a commit not here = %v, want git's failure", err)
	}
	if _, err := repo.MergeBaseOf(ctx, r.OID("alone"), head); !errors.As(err, &none) || !strings.Contains(err.Error(), "共通の祖先がありません") {
		t.Errorf("MergeBaseOf with alone = %v, want there is none", err)
	}
	if _, _, ok, err := failingGit(t, r.Dir, "*rev-parse*refs/heads/main^*").Ahead(ctx, "main", first); !errors.As(err, &ge) || ge.Exit != 128 || ok {
		t.Errorf("Ahead with a git that fails = %v, %v, want git's failure", ok, err)
	}

	// A shallow clone that was not given the commit both have: git says there is none.
	shallow := filepath.Join(t.TempDir(), "shallow")
	r.Git("branch", "-f", "side", first)
	r.Git("checkout", "-q", "side")
	r.Write("b.txt", "b\n")
	r.Commit("side")
	r.Git("clone", "-q", "--depth=1", "--no-single-branch", "file://"+r.Dir, shallow)
	for _, tc := range []struct{ dir, remote, base, words string }{
		{r.Dir, "", "alone", "共通の祖先がありません"},
		{r.Dir, "", "nowhere", "base のブランチ nowhere がありません"},
		{shallow, "origin", "side", "共通の祖先がありません"},
	} {
		repo, err := Open(ctx, osEnv, tc.dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MergeBase(ctx, tc.remote, tc.base, head); !errors.As(err, &none) || !strings.Contains(err.Error(), tc.words) {
			t.Errorf("MergeBase with %s = %v, want there is none", tc.base, err)
		}
	}
}
