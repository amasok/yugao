package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// baseRepo is main, feat/low over it (with origin's copies) and feat/top over that, checked
// out.
func baseRepo(t *testing.T) *gitfixture.Repo {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/low", "low.go", "low\n")
	r.Branch("feat/top")
	r.Write("top.go", "top\n")
	r.Commit("top 1")
	t.Chdir(r.Dir)
	return r
}

// What names a commit without being a branch is no base, though a remote's HEAD and refs
// git would resolve it from are there; nothing is written.
func TestAttackCLISetBaseNotABranch(t *testing.T) {
	r := baseRepo(t)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Git("update-ref", "refs/remotes/origin/feat/low", r.OID("feat/low"))
	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	r.Git("tag", "v1", "feat/low")
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "top")
	for _, base := range []string{"HEAD", "@", "@{-1}", "@{u}", "refs/heads/feat/low", "heads/feat/low", "origin/feat/low",
		"refs/remotes/origin/feat/low", "v1", "refs/tags/v1", r.OID("feat/low"), r.OID("feat/low")[:8], "feat/low~0", "feat/low^",
		"feat/low^{commit}", "feat/low:a.go", "-", "-q", "--end-of-options", "feat/low..main", "../low", "feat/low ", "feat/low\n",
		"feat/\x1b[2Jlow", "feat/\u202elow", "FETCH_HEAD", "ORIG_HEAD"} {
		out, err := cliText("review", "base", "--set="+base)
		if err == nil {
			t.Errorf("%q was taken: %s", base, out)
		}
		if strings.ContainsAny(out, "\x1b\u202e") {
			t.Errorf("%q: raw in %q", base, out)
		}
	}
	s, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sum, err := s.Query.Summary(context.Background(), actor.UserTUI, started.Change.ID)
	if err != nil || sum.Base != "main" || sum.BaseOID != started.Change.BaseOID {
		t.Errorf("after the refusals: %+v, %v", sum, err)
	}
}

// A branch whose name hides its direction is neither a candidate nor shown raw.
func TestAttackCLIBaseCandidateWithHiddenName(t *testing.T) {
	r := baseRepo(t)
	evil := "feat/\u202ewol"
	r.Git("branch", evil, "feat/low")
	r.Git("worktree", "add", "-q", filepath.Join(t.TempDir(), "e"), evil)
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "top")
	if c := started.BaseCandidates; len(c) != 0 {
		t.Errorf("candidates: %+v", c)
	}
	if _, err := cliText("review", "base", "--set", evil); err == nil {
		t.Error("taken")
	}
}

// A merge in the head's history: each candidate counts the commits git counts, the side
// branch too, and set to it the merge base is the side's.
func TestAttackCLIBaseCandidatesOverAMerge(t *testing.T) {
	r := baseRepo(t)
	r.Git("checkout", "-q", "-b", "feat/side", "main")
	r.Write("side.go", "s\n")
	r.Commit("side 1")
	r.Git("checkout", "-q", "feat/top")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "feat/side")
	for i, b := range []string{"feat/low", "feat/side"} {
		r.Git("worktree", "add", "-q", filepath.Join(t.TempDir(), "w"+string(rune('0'+i))), b)
	}
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "top")
	got := map[string]int{}
	for _, c := range started.BaseCandidates {
		got[c.Branch.String()] = c.Commits
	}
	for _, b := range []string{"feat/low", "feat/side"} {
		want := strings.TrimSpace(r.Git("rev-list", "--count", b+"..feat/top"))
		if n, ok := got[b]; !ok || strings.TrimSpace(want) != itoaTest(n) {
			t.Errorf("%s: %d (told %v), git counts %s", b, n, ok, want)
		}
	}
	var set readmodel.SetBaseResult
	cliJSON(t, "", &set, "review", "base", "--set", "feat/side")
	if set.Change.BaseOID != r.OID("feat/side") {
		t.Errorf("base oid %s", set.Change.BaseOID)
	}
}

func itoaTest(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoaTest(n/10) + itoaTest(n%10)
}

// With no default branch here the start on a given base succeeds, with no candidates.
func TestAttackCLIStartWithNoDefaultBranch(t *testing.T) {
	r := baseRepo(t)
	r.Git("branch", "-m", "main", "trunk")
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "top", "--base", "feat/low")
	if started.Change.Base != "feat/low" || len(started.BaseCandidates) != 0 {
		t.Errorf("%+v", started)
	}
}
