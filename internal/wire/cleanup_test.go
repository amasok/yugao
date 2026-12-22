package wire

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3 章)
// through the real git, the store, the registration and the fake GitHub.

// treeFixture is a mergeable change whose branch is open in a worktree of its own, in the
// folder the registration keeps them in; the main work tree is on main.
type treeFixture struct {
	*pubFixture
	tree *gitfixture.Repo
	busy bool   // another TUI has the worktree open
	made string // the merge's commit on GitHub's main
}

func cleanableTree(t *testing.T, register bool) *treeFixture {
	t.Helper()
	f := &treeFixture{pubFixture: mergeable(t)}
	f.repo.Git("checkout", "-q", "main")
	f.made = strings.TrimSpace(f.repo.Git("commit-tree", "-p", "main", "-p", "feat/x", "-m", "merge", "feat/x^{tree}"))
	f.repo.Git("push", "-q", f.bare, f.made+":refs/heads/main")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeCommit = f.made })
	dir := filepath.Join(realDir(t, f.repo.Dir), ".worktrees", "feat-x")
	f.repo.Git("worktree", "add", "-q", dir, "feat/x")
	gitrepo.RedirectRepoForTests(t, dir, originURL, f.bare)
	f.tree = gitfixture.At(t, dir)
	if register {
		cs := f.openHere(t, f.repo.Dir, f.s)
		key := cs.HereKey()
		if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: key, Name: "hello", GitHub: "octo/hello", Path: key}}); err != nil {
			t.Fatal(err)
		}
		if err := cs.Here.SetRepoWorktrees(ctx, user, key, []string{".worktrees"}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// openIn is the TUI's services opened in dir.
func (f *treeFixture) openIn(t *testing.T, dir string) *Services {
	t.Helper()
	g := *f.pubFixture
	at := *f.repo
	at.Dir = dir
	g.repo = &at
	g.opts = append(g.opts[:len(g.opts):len(g.opts)], WithCleanup(CleanupSetup{OpenAt: func(context.Context, string) bool { return f.busy }}))
	return g.open(t)
}

// merge approves the merge on s with every step chosen that may be, and sends it.
func (f *treeFixture) merge(t *testing.T, s *Services) {
	t.Helper()
	pv, err := s.Publish.PrepareMerge(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Cleanup, err = s.Cleanup.Prepare(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	for i := range 4 { // the worktree, the branch, GitHub's, and main
		if !pv.Cleanup.Chosen(i) {
			t.Fatalf("plan = %+v", pv.Cleanup.Items)
		}
	}
	if _, err := s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if n := len(f.pulls.Deletions()); n != 0 {
		t.Fatalf("%d deletions before the merge", n)
	}
	if r, err := s.Publish.Send(ctx); err != nil || len(r.Merged) != 1 || len(r.Branches) != 1 {
		t.Fatalf("send = %+v, %v", r, err)
	}
	if d := f.pulls.Deletions(); len(d) != 1 || d[0].Ref != "refs/heads/feat/x" || d[0].BeforeOID != pv.HeadOID {
		t.Fatalf("deletions = %+v", d)
	}
}

// left is what of the change's worktree and branch is still there.
func (f *treeFixture) left(t *testing.T) string {
	t.Helper()
	out := ""
	if _, err := os.Lstat(f.tree.Dir); err == nil {
		out += "worktree "
	}
	if osexec.Command("git", "-C", f.repo.Dir, "rev-parse", "-q", "--verify", "refs/heads/feat/x").Run() == nil {
		out += "branch"
	}
	return out
}

func run(t *testing.T, s *Services) readmodel.CleanupResult {
	t.Helper()
	r, err := s.Cleanup.Run(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The TUI in the worktree merges: nothing is removed while it is there; once it has gone to
// the main work tree, the worktree and the branch go. GitHub's branch went right after the
// merge, and main moved to its commit.
func TestCleanupFromTheWorktree(t *testing.T) {
	t.Parallel()
	f := cleanableTree(t, true)
	s := f.openIn(t, f.tree.Dir)
	if s.Top() != realDir(t, f.tree.Dir) || s.Elsewhere() != realDir(t, f.repo.Dir) {
		t.Fatalf("top %q, elsewhere %q", s.Top(), s.Elsewhere())
	}
	f.merge(t, s)
	if r := run(t, s); !r.Move || f.left(t) != "worktree branch" || f.repo.OID("main") != f.made {
		t.Fatalf("still in it: %+v, left %q", r, f.left(t))
	}
	main := f.openIn(t, s.Elsewhere())
	s.Cleanup.Left()
	r := run(t, s)
	if r.Move || r.Left || len(r.Changes) != 1 || f.left(t) != "" {
		t.Fatalf("result %+v, left %q", r, f.left(t))
	}
	for _, d := range r.Changes[0].Steps {
		if d.State != review.CleanupDone {
			t.Errorf("step %+v", d)
		}
	}
	if b, err := os.ReadFile(filepath.Join(f.repo.Dir, "a.go")); err != nil || string(b) != f.repo.Git("show", f.made+":a.go") {
		t.Errorf("the main work tree: %q, %v", b, err)
	}
	// Done once: another run, in another process, has nothing.
	if r := run(t, main); len(r.Changes) != 0 || r.Left || r.Move {
		t.Errorf("again: %+v", r)
	}
}

// The process stopped after the merge was sent: the next TUI, elsewhere, reads GitHub and
// goes on.
func TestCleanupGoesOnInTheNextTUI(t *testing.T) {
	t.Parallel()
	f := cleanableTree(t, true)
	s := f.openIn(t, f.tree.Dir)
	f.merge(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if r := run(t, f.openIn(t, f.repo.Dir)); len(r.Changes) != 1 || f.left(t) != "" {
		t.Errorf("result %+v, left %q", r, f.left(t))
	}
}

// What happened between the approval and the cleanup keeps the worktree, and its branch.
func TestCleanupKeepsWhatChangedSince(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, f *treeFixture){
		"another TUI opened it": func(_ *testing.T, f *treeFixture) { f.busy = true },
		"a file not tracked":    func(_ *testing.T, f *treeFixture) { f.tree.Write("notes.md", "x\n") },
		"a change":              func(_ *testing.T, f *treeFixture) { f.tree.Write("a.go", "changed\n") },
		"a commit": func(_ *testing.T, f *treeFixture) {
			f.tree.Write("b.go", "new\n")
			f.tree.Commit("more")
		},
		"locked": func(_ *testing.T, f *treeFixture) { f.repo.Git("worktree", "lock", f.tree.Dir) },
		"taken out of the registration": func(t *testing.T, f *treeFixture) {
			cs := f.openHere(t, f.repo.Dir, f.s)
			if err := cs.Here.SetRepoWorktrees(ctx, user, cs.HereKey(), []string{"elsewhere"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := cleanableTree(t, true)
			s := f.openIn(t, f.repo.Dir)
			f.merge(t, s)
			change(t, f)
			if r := run(t, s); f.left(t) != "worktree branch" {
				t.Errorf("removed: %+v, left %q", r, f.left(t))
			}
		})
	}
}

// A worktree not in a folder the registration keeps them in is not offered.
func TestCleanupNotRegistered(t *testing.T) {
	t.Parallel()
	f := cleanableTree(t, false)
	s := f.openIn(t, f.repo.Dir)
	pv, err := s.Publish.PrepareMerge(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Cleanup.Prepare(ctx, user, pv)
	if err != nil || p.Chosen(0) || p.Chosen(1) || p.Items[0].Why == "" { // (the branch goes with it only)
		t.Errorf("plan = %+v, %v", p, err)
	}
}

// Only the TUI that asks for it has the cleanup: not the agents' services.
func TestCleanupTheTUIOnly(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	if f.s.Cleanup != nil {
		t.Error("services opened with no WithCleanup have it")
	}
	f.opts = append(f.opts, WithCleanup(CleanupSetup{OpenAt: func(context.Context, string) bool { return false }}))
	if f.openMCP(t).Cleanup != nil {
		t.Error("the MCP server's services have it")
	}
}

// Where the TUI goes from a worktree of a bare repository: its folder, whose dashboard opens.
func TestElsewhereOfABareRepository(t *testing.T) {
	t.Parallel()
	for _, form := range []int{gitfixture.FormDotGit, gitfixture.FormDotBare, gitfixture.FormNameGit} {
		b := gitfixture.NewBare(t, form)
		s, err := Open(ctx, b.Feature.Dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		if s.Elsewhere() != b.Dir {
			t.Errorf("form %d: %q, want %q", form, s.Elsewhere(), b.Dir)
		}
		if place, err := LocateTUI(ctx, s.Elsewhere(), WithEnv(tenv(t))); err != nil || !place.Cross || place.Bare == "" {
			t.Errorf("form %d: %+v, %v", form, place, err)
		}
		s.Close()
	}
}
