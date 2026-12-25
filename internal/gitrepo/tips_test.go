package gitrepo

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Tips lists the branches in a commit's history, the ones checked out marked, with the
// remote's as last fetched (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章).
func TestTips(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a", "a\n")
	r.Commit("base")
	r.Feature("feat/low", "low", "low\n")
	r.Branch("feat/top")
	r.Write("top", "top\n")
	top := r.Commit("top")
	r.Git("branch", "side", "main")
	r.Git("worktree", "add", "-q", filepath.Join(t.TempDir(), "side"), "side")
	r.Git("checkout", "-q", "-b", "apart", "main")
	r.Write("apart", "x\n")
	r.Commit("apart")
	r.Git("update-ref", "refs/remotes/origin/feat/low", r.OID("feat/low"))
	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/feat/low")
	r.Git("update-ref", "refs/remotes/other/feat/low", r.OID("feat/low"))
	r.Git("tag", "v1", "feat/low")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	list := func(remote string) string {
		tips, err := repo.Tips(ctx, remote, top)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range tips {
			if x.OID != r.OID("refs/heads/"+x.Name) {
				t.Errorf("%s at %s", x.Name, x.OID)
			}
			out = append(out, fmt.Sprintf("%s:%v", x.Name, x.Worktree))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if got := list("origin"); got != "feat/low:false feat/low:false feat/top:false main:false side:true" {
		t.Errorf("tips: %s", got)
	}
	// A remote's name git would read as an option or a pattern: the local ones only.
	for _, remote := range []string{"", "--all", "*"} {
		if got := list(remote); got != "feat/low:false feat/top:false main:false side:true" {
			t.Errorf("tips of remote %q: %s", remote, got)
		}
	}
	for _, bad := range []string{"", "HEAD", "--all", top[:7]} {
		if _, err := repo.Tips(ctx, "origin", bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}
