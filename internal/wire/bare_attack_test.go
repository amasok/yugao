package wire

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The three things that run git on the repository's own worktree list and refs, in a
// worktree of a bare repository (form 1: P/.git is bare): the fast-forward (ADR 0110),
// the making of a pull request, and the fetch of another person's (design-bare.md
// 4.3, 5 章). `git worktree list` of a bare repository starts with the bare pair
// (no branch), which the fast-forward must skip.

type bareGH struct {
	b      *gitfixture.Bare
	remote string // the bare repository standing for GitHub's
	fake   *fakegithub.Server
	pulls  *fakegithub.Pulls
}

func newBareGH(t *testing.T) *bareGH {
	t.Helper()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	g := &bareGH{b: b, remote: filepath.Join(t.TempDir(), "remote.git"), fake: fakegithub.New(t)}
	gitRun(t, "", "init", "-q", "--bare", g.remote)
	b.Git("remote", "set-url", "origin", originURL)
	gitRun(t, b.Main.Dir, "push", "-q", g.remote, "main")
	for _, d := range []string{b.Main.Dir, b.Feature.Dir} {
		gitrepo.RedirectRepoForTests(t, d, originURL, g.remote)
	}
	g.pulls = g.fake.ServePulls("octo", "hello")
	g.pulls.Branches(func(head string) bool {
		return gitErr(g.remote, "rev-parse", "-q", "--verify", "refs/heads/"+head) == nil
	})
	g.pulls.Commits(func(oid string) bool { return gitErr(g.remote, "cat-file", "-e", oid+"^{commit}") == nil })
	return g
}

func gitErr(dir string, args ...string) error {
	return osexec.Command("git", append([]string{"-C", dir}, args...)...).Run()
}

func (g *bareGH) open(t *testing.T, dir string, opts ...Option) *Services {
	t.Helper()
	opts = append(opts, WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(g.fake.URL+"/graphql"), github.WithHTTPClient(g.fake.Client()))
	}), WithWriteGap(time.Millisecond))
	s, err := Open(ctx, dir, append([]Option{WithEnv(tenv(t))}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// A bare repository whose core.bare is written false (or a worktree's gitfile pointing at
// another repository's worktrees/<id>) is not opened as a repository of its own: checkOwnTree
// refuses it and no store is made in the bare repository from there.
func TestWireRefusesCoreBareFalseGitDir(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	b.Git("config", "core.bare", "false")
	for _, dir := range []string{b.Common, filepath.Join(b.Common, "refs")} {
		if s, err := Open(ctx, dir, WithEnv(tenv(t))); err == nil {
			s.Close()
			t.Errorf("Open(%s) opened with core.bare=false", dir)
		}
		if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); err == nil {
			t.Errorf("OpenStatus(%s) opened with core.bare=false", dir)
		}
	}
	if _, err := os.Lstat(filepath.Join(b.Common, "yugao")); err == nil {
		t.Error("G/yugao was made")
	}
}

// A worktree whose gitfile names another repository's bare worktrees/<id> is refused by
// checkOwnTree (the work tree does not belong to that repository: worktrees/<id>/gitdir
// does not point back), and no store is made in either bare repository.
func TestWireRefusesForeignWorktreeGitfile(t *testing.T) {
	t.Parallel()
	a := gitfixture.NewBare(t, gitfixture.FormDotGit)
	other := gitfixture.NewBare(t, gitfixture.FormDotBare)
	// a.Feature's .git now names other's worktrees/main (its gitdir file names other.Main).
	gitfile := filepath.Join(a.Feature.Dir, ".git")
	target := filepath.Join(other.Common, "worktrees", "main")
	if err := os.WriteFile(gitfile, []byte("gitdir: "+target+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []func() error{
		func() error {
			s, err := Open(ctx, a.Feature.Dir, WithEnv(tenv(t)))
			closeIf(s, err)
			return err
		},
		func() error {
			_, err := OpenStatus(ctx, a.Feature.Dir, WithEnv(tenv(t)))
			return err
		},
		func() error {
			s, err := OpenMCP(ctx, a.Feature.Dir, WithEnv(tenv(t)))
			closeIf(s, err)
			return err
		},
		func() error {
			_, err := OpenApproval(ctx, a.Feature.Dir, WithEnv(tenv(t)))
			return err
		},
	} {
		if err := f(); err == nil {
			t.Error("a worktree with a foreign gitfile opened")
		}
	}
	for _, g := range []string{a.Common, other.Common} {
		if _, err := os.Lstat(filepath.Join(g, "yugao")); err == nil {
			t.Errorf("a store was made in %s", g)
		}
	}
}

func closeIf(s interface{ Close() error }, err error) {
	if err == nil {
		s.Close()
	}
}

// A bare clone (git clone --bare, ghq get --bare) has no refs/remotes/origin/*, and git
// fetch does not make them (no refspec). design-bare.md 4.3 says the publish is "同じ" in
// a worktree of it, but Prepare asks for the base's remote-tracking ref and tells the
// user to "git fetch", which cannot help: a dead end. (design 4.4 reads the base from the
// local branch for the review only.)
func TestBareWorktreePublishWithoutTrackingRefs(t *testing.T) {
	t.Parallel()
	g := newBareGH(t)
	b := g.b
	b.Feature.Write("a.go", "feature\n")
	b.Feature.Commit("feature work")
	s := g.open(t, b.Feature.Dir)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "T", Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish.Prepare(ctx, user, string(c.ID), false); err != nil {
		t.Fatalf("Prepare in a bare clone without remote-tracking refs: %v", err)
	}
}

func TestBareWorktreePublishFastForwardAndFetchPR(t *testing.T) {
	t.Parallel()
	g := newBareGH(t)
	b := g.b
	// The publish needs the base's remote-tracking ref; a bare clone has none (see
	// TestBareWorktreePublishWithoutTrackingRefs), so this test gives it one.
	b.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	b.Git("update-ref", "refs/remotes/origin/main", b.Main.OID("main"))
	b.Feature.Write("a.go", "feature\n")
	b.Feature.Commit("feature work")
	head := b.Feature.OID("feat/x")

	// Publish: the branch is pushed from the bare repository, the PR made.
	s := g.open(t, b.Feature.Dir, WithPRLinks(fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}}))
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "T", Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Publish.Prepare(ctx, user, string(c.ID), false)
	if err != nil {
		t.Fatal(err)
	}
	if p.HeadOID != head || p.Repo != "octo/hello" || len(p.Commits) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	if _, err := s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	res, err := s.Publish.Send(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.PRNumber != 1 || res.Sent != 2 {
		t.Fatalf("send = %+v", res)
	}
	if got := gitRun(t, g.remote, "rev-parse", "refs/heads/feat/x"); got != head {
		t.Errorf("remote feat/x = %s, want %s", got, head)
	}
	if n := len(g.pulls.Creates()); n != 1 {
		t.Errorf("creates = %d", n)
	}

	// Fast-forward: GitHub's branch got a commit; the bare pair of `worktree list` is
	// skipped and the worktree on feat/x is the one that moves.
	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, "", "clone", "-q", "-b", "feat/x", g.remote, other)
	if err := os.WriteFile(filepath.Join(other, "b.go"), []byte("suggested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, other, "add", "b.go")
	gitRun(t, other, "commit", "-q", "-m", "Apply suggestions")
	gitRun(t, other, "push", "-q", "origin", "feat/x")
	remote := gitRun(t, other, "rev-parse", "HEAD")
	ff := &ffWire{pubFixture: &pubFixture{fake: g.fake}}
	ff.local, ff.remote = head, remote
	ff.answerHead(t, "OPEN", remote, []string{head, remote})
	pv, err := s.FastForward.PrepareFastForward(ctx, user, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if pv.Guide != nil {
		t.Fatalf("guide = %+v", pv.Guide)
	}
	if !pv.CheckedOut || string(pv.Worktree) != b.Feature.Dir {
		t.Errorf("checked out %v at %q, want %q", pv.CheckedOut, pv.Worktree, b.Feature.Dir)
	}
	r, err := s.FastForward.RunFastForward(ctx, user, pv)
	if err != nil || !r.Done {
		t.Fatalf("run = %+v, %v", r, err)
	}
	if got := b.Feature.OID("feat/x"); got != remote {
		t.Errorf("feat/x = %s, want %s", got, remote)
	}
	if _, err := os.Stat(filepath.Join(b.Feature.Dir, "b.go")); err != nil {
		t.Errorf("the work tree did not move: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.Main.Dir, "b.go")); err == nil {
		t.Error("the other worktree moved")
	}

	// FetchPR: another person's PR #2 (from a fork), into the bare repository's refs.
	fork := filepath.Join(t.TempDir(), "fork")
	gitRun(t, "", "clone", "-q", "-b", "main", g.remote, fork)
	gitRun(t, fork, "config", "user.email", "octocat@example.invalid")
	gitRun(t, fork, "config", "user.name", "octocat")
	gitRun(t, fork, "checkout", "-q", "-b", "fix")
	if err := os.WriteFile(filepath.Join(fork, "c.go"), []byte("parser\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, fork, "add", "c.go")
	gitRun(t, fork, "commit", "-q", "-m", "Fix parser")
	gitRun(t, fork, "push", "-q", "-f", g.remote, "HEAD:refs/pull/2/head")
	theirs := gitRun(t, fork, "rev-parse", "HEAD")
	g.pulls.Add(fakegithub.PR{Number: 2, Head: "fix", Base: "main", Title: "Fix parser", Body: "x",
		AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
	mainOID := b.Main.OID("main")
	g.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = theirs, mainOID, "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
	tc, _, err := s.Sync.StartTheirs(ctx, user, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tc.HeadOID != theirs {
		t.Errorf("head = %s, want %s", tc.HeadOID, theirs)
	}
	if got := strings.TrimSpace(b.Git("rev-parse", "refs/yugao/pr/2/head")); got != theirs {
		t.Errorf("refs/yugao/pr/2/head = %s, want %s", got, theirs)
	}
	if b.Feature.OID("feat/x") != remote || b.Main.OID("main") != mainOID {
		t.Error("a branch moved")
	}
	if _, err := os.Stat(filepath.Join(b.Feature.Dir, "c.go")); err == nil {
		t.Error("the author's file is in a work tree")
	}
}
