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
// from a fork. A copy of one built once (pubsnap_test.go).
func newTheirs(t *testing.T) *theirsFixture {
	t.Helper()
	f, head := pubFromWith(t, "theirs", buildTheirs)
	return &theirsFixture{pubFixture: f, other: f.clones["other"], head: head}
}

// buildTheirs builds what newTheirs copies: the fixture (with its clone "other") and the
// pull request's head.
func buildTheirs(t *testing.T) (*pubFixture, string) {
	t.Helper()
	f := newPubFixture(t)
	gitRun(t, f.repo.Dir, "push", "-q", f.bare, "main")
	w := &theirsFixture{pubFixture: f, other: filepath.Join(t.TempDir(), "other")}
	f.clones = map[string]string{"other": w.other}
	gitRun(t, "", "clone", "-q", "-b", "main", f.bare, w.other)
	gitRun(t, w.other, "config", "user.email", "octocat@example.invalid")
	gitRun(t, w.other, "config", "user.name", "octocat")
	gitRun(t, w.other, "checkout", "-q", "-b", "fix")
	w.head = w.commit(t, "b.go", "parser\n", "Fix parser")
	f.pulls.Add(fakegithub.PR{Number: 2, Head: "fix", Base: "main", Title: "Fix parser", Body: "直しました <!-- 秘密 -->",
		AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
	w.answer(t, w.head)
	return f, w.head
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
	c, _, err := w.s.Sync.StartTheirs(ctx, user, "", 2, nil)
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

	// What GitHub said reaches the overview through the Importer and the store: the author,
	// the hidden HTML of the body, the files of git's diff.
	d, err := w.s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Role != "theirs" || !d.External || d.PR == nil || !d.PR.External || d.PR.Author == nil ||
		d.PR.Author.Login != "octocat" || !d.PR.HiddenHTML || len(d.Files) != 1 {
		t.Errorf("detail = %+v pr %+v", d.ChangeSummary, d.PR)
	}
}

// The viewer's own pull request (ghsync reads viewerDidAuthor) is not started.
func TestStartTheirsRefusesTheViewersOwnPR(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.pulls.Add(fakegithub.PR{Number: 3, Head: "mine", Base: "main", Title: "mine"})
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID, r.BaseOID = w.head, w.repo.OID("main") })
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, "", 3, nil); !errors.Is(err, review.ErrOwnPR) {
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
	if _, err := w.s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "ここ", Path: "b.go", Side: "RIGHT",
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
	cur, err := w.s.Query.Summary(ctx, user, string(c.ID))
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
	res, err = w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.s.Query.Summary(ctx, user, string(c.ID)); got.State != "closed" || !res.Closed {
		t.Logf("res = %+v", res)
		t.Errorf("state = %s", got.State)
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Errorf("refs left: %s", out)
	}
}

// The MCP server assembled by wire, with the registration of folders.toml, starts another
// person's pull request.
func TestMCPStartsTheirsAndTheCLIDoesNot(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.start(t) // the TUI made the key
	if err := w.s.Review.Close(ctx, user, "pr:2"); err != nil {
		t.Fatal(err)
	}
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	c, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Role != review.RoleTheirs || c.HeadOID != w.head {
		t.Errorf("change = %+v", c)
	}
	// A confirmation is the user's only.
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, &app.TheirsConfirm{}); err == nil {
		t.Error("an agent's confirmation was taken")
	}
	noMutation(t, w.fake)
}
