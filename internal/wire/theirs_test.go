package wire

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Another person's pull request end to end (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md 5 章 app・MCP): started from its number, fetched into
// refs/yugao/pr/<n>/ through the redirected GitHub, followed when its author pushes, and
// done with when it closes. Nothing is written to GitHub.

type theirsFixture struct {
	*pubFixture
	other string // a clone where the author makes their commits
	head  string // the pull request's head
}

// newTheirs is a repository whose GitHub has pull request #2 by octocat (refs/pull/2/head),
// from a fork.
func newTheirs(t *testing.T) *theirsFixture {
	t.Helper()
	f := newPubFixture(t)
	gitRun(t, f.repo.Dir, "push", "-q", f.bare, "main")
	w := &theirsFixture{pubFixture: f, other: filepath.Join(t.TempDir(), "other")}
	gitRun(t, "", "clone", "-q", "-b", "main", f.bare, w.other)
	gitRun(t, w.other, "config", "user.email", "octocat@example.invalid")
	gitRun(t, w.other, "config", "user.name", "octocat")
	gitRun(t, w.other, "checkout", "-q", "-b", "fix")
	w.head = w.commit(t, "b.go", "parser\n", "Fix parser")
	f.pulls.Add(fakegithub.PR{Number: 2, Head: "fix", Base: "main", Title: "Fix parser", Body: "直しました <!-- 秘密 -->",
		AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
	w.answer(t, w.head)
	return w
}

// commit makes a commit of the author's and puts it at refs/pull/2/head on GitHub.
func (w *theirsFixture) commit(t *testing.T, file, text, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.other, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, w.other, "add", file)
	gitRun(t, w.other, "commit", "-q", "-m", msg)
	gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
	return gitRun(t, w.other, "rev-parse", "HEAD")
}

// answer makes GitHub say the pull request's head is head.
func (w *theirsFixture) answer(t *testing.T, head string) {
	t.Helper()
	base := w.repo.OID("main")
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = head, base, "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
}

func (w *theirsFixture) ref(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", w.repo.Dir, "rev-parse", "-q", "--verify", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (w *theirsFixture) start(t *testing.T) review.Change {
	t.Helper()
	c, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func noMutation(t *testing.T, fake *fakegithub.Server) {
	t.Helper()
	for _, q := range fake.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") {
			t.Errorf("a mutation reached GitHub: %s", q.Operation)
		}
	}
}

func TestStartTheirsFetchesWithoutCheckingOut(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	headBefore, branchBefore := w.ref(t, "HEAD"), w.ref(t, "refs/heads/feat/x")
	c := w.start(t)
	if c.Role != review.RoleTheirs || c.HeadOID != w.head || c.PRNumber != 2 || c.Title != "Fix parser" {
		t.Fatalf("change = %+v", c)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != w.head {
		t.Errorf("refs/yugao/pr/2/head = %q, want %q", got, w.head)
	}
	if got := w.ref(t, "refs/yugao/pr/2/base"); got != w.repo.OID("main") {
		t.Errorf("base ref = %q", got)
	}
	if w.ref(t, "HEAD") != headBefore || w.ref(t, "refs/heads/feat/x") != branchBefore || w.ref(t, "refs/heads/fix") != "" {
		t.Error("the branches or HEAD moved")
	}
	if _, err := os.Stat(filepath.Join(w.repo.Dir, "b.go")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the author's file is in the work tree: %v", err)
	}
	noMutation(t, w.fake)

	// Again: the same change, and pr:2 names it.
	again := w.start(t)
	if again.ID != c.ID {
		t.Errorf("again = %s, want %s", again.ID, c.ID)
	}
	d, err := w.s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Role != "theirs" || !d.External || d.PR == nil || !d.PR.External || d.PR.Author == nil ||
		d.PR.Author.Login != "octocat" || !d.PR.HiddenHTML || len(d.Files) != 1 {
		t.Errorf("detail = %+v pr %+v", d.ChangeSummary, d.PR)
	}
	// One's own PR's operations are refused.
	if _, err := w.s.Review.UpdateDescription(ctx, agent, "pr:2", ptrTo("x"), nil); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("update_description = %v", err)
	}
	if _, err := w.s.Review.ProposeReviewers(ctx, agent, "pr:2", []string{"alice"}); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("propose_reviewers = %v", err)
	}
	if _, err := w.s.Publish.Prepare(ctx, user, c.ID, false); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("publish = %v", err)
	}
}

func ptrTo(s string) *string { return &s }

func TestStartTheirsRefusesTheViewersOwnPR(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.pulls.Add(fakegithub.PR{Number: 3, Head: "mine", Base: "main", Title: "mine"})
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID, r.BaseOID = w.head, w.repo.OID("main") })
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, 3, nil); !errors.Is(err, review.ErrOwnPR) {
		t.Fatalf("own PR = %v", err)
	}
	if w.ref(t, "refs/yugao/pr/3/head") != "" {
		t.Error("the own PR was fetched")
	}
}

func TestTheirsFollowsAPushAndClosesWithThePR(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	// A local thread on the first head.
	if _, err := w.s.Review.AddComment(ctx, user, app.CommentInput{Change: c.ID, Body: "ここ", Path: "b.go", Side: "RIGHT",
		StartLine: 1, Line: 1}); err != nil {
		t.Fatal(err)
	}
	first := w.head
	next := w.commit(t, "b.go", "parser\nfixed\n", "Address review")
	w.answer(t, next)
	res, err := w.s.Sync.SyncPR(ctx, user, "pr:2", app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) > 0 {
		t.Logf("warnings: %v", res.Warnings)
	}
	cur, err := w.s.Query.Summary(ctx, user, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != next || w.ref(t, "refs/yugao/pr/2/head") != next {
		t.Fatalf("head = %s (ref %s), want %s", cur.HeadOID, w.ref(t, "refs/yugao/pr/2/head"), next)
	}
	if w.ref(t, "refs/yugao/pr/2/keep/"+first) != first {
		t.Error("the first head is not kept")
	}
	noMutation(t, w.fake)

	w.pulls.SetState(2, "CLOSED")
	// GitHub's time is known to the second (the Date header): a reading in the same
	// second as the last may be taken for an older one.
	time.Sleep(1100 * time.Millisecond)
	res, err = w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.s.Query.Summary(ctx, user, c.ID); got.State != "closed" || !res.Closed {
		t.Logf("res = %+v", res)
		t.Errorf("state = %s", got.State)
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Errorf("refs left: %s", out)
	}
}

func TestTheirsLinkRewrittenIsNotSynced(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	db := w.rawDB(t)
	// The role rewritten to mine (and published, as a synced one of one's own is): its v2
	// signature does not check out as a v1 one.
	if _, err := db.Exec(`UPDATE changes SET role = 'mine', state = 'published' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); !errors.Is(err, review.ErrLinkUnverified) {
		t.Errorf("theirs made mine = %v", err)
	}
	if _, err := w.s.Publish.PrepareRespond(ctx, user, c.ID, false); err == nil {
		t.Error("the response screen opened on a rewritten link")
	}
	if _, err := w.s.Publish.PrepareMerge(ctx, user, c.ID); err == nil {
		t.Error("the merge screen opened on a rewritten link")
	}

	// The other way: one's own published change made theirs (and open).
	w.approve(t)
	w.send(t)
	if _, err := db.Exec(`UPDATE changes SET role = 'theirs', state = 'open' WHERE id = ?`, w.change); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Sync.SyncPR(ctx, user, w.change, app.SyncOptions{Force: true}); !errors.Is(err, review.ErrLinkUnverified) {
		t.Errorf("mine made theirs = %v", err)
	}
}

// The pull request read of another repository than the one confirmed (the store's
// repo_meta rewritten from a sandbox) is not fetched nor signed.
func TestStartTheirsOfAnotherRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	if _, _, err := w.s.Sync.StartTheirsOf(ctx, user, 2, "attacker/evil", nil); !errors.Is(err, app.ErrRepoMismatch) {
		t.Fatalf("other repository = %v", err)
	}
	if w.ref(t, "refs/yugao/pr/2/head") != "" {
		t.Error("fetched")
	}
	for _, q := range w.fake.Queries() {
		if strings.Contains(q.Query, "pullRequest(") && q.Variables["number"] != nil {
			t.Errorf("read GitHub: %s", q.Operation)
		}
	}
	c, _, err := w.s.Sync.StartTheirsOf(ctx, user, 2, "OCTO/hello", nil)
	if err != nil || c.Role != review.RoleTheirs {
		t.Fatalf("same repository = %+v, %v", c, err)
	}
	// The head the change reads is kept apart from refs/yugao/pr/2/head, which a later
	// fetch moves before the change does.
	if w.ref(t, "refs/yugao/pr/2/keep/"+c.HeadOID) != c.HeadOID {
		t.Error("the change's head is not kept")
	}
}

func TestMCPStartsTheirsAndTheCLIDoesNot(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.start(t) // the TUI made the key
	if err := w.s.Review.Close(ctx, user, "pr:2"); err != nil {
		t.Fatal(err)
	}
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	c, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Role != review.RoleTheirs || c.HeadOID != w.head {
		t.Errorf("change = %+v", c)
	}
	// A confirmation is the user's only.
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, &app.TheirsConfirm{}); err == nil {
		t.Error("an agent's confirmation was taken")
	}
	noMutation(t, w.fake)
}
