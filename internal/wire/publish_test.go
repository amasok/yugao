package wire

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The making of a pull request end to end (spec pr-publish), on a repository whose origin
// is github.com/octo/hello, pushed to a bare repository in a temporary folder (the
// redirect of gitrepo), with a fake GitHub.

const originURL = "https://github.com/octo/hello.git"

type pubFixture struct {
	repo   *gitfixture.Repo
	bare   string
	fake   *fakegithub.Server
	pulls  *fakegithub.Pulls
	s      *Services
	change string
	// stateDir is where the MCP server's services count the agents' syncs: the test's own.
	stateDir string
	// opts are given to every Open of the fixture's (open, openCross) after its own.
	opts []Option
}

func newPubFixture(t *testing.T) *pubFixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", originURL)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	gitrepo.RedirectRepoForTests(t, r.Dir, originURL, bare)
	f := &pubFixture{repo: r, bare: bare, fake: fakegithub.New(t), stateDir: filepath.Join(t.TempDir(), "yugao")}
	f.pulls = f.fake.ServePulls("octo", "hello")
	f.pulls.Branches(func(head string) bool { _, ok := f.remoteOID(head); return ok })
	newStore(t, r.Dir)
	f.s = f.open(t)
	c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "二を英語に", Body: "a.go の 2 行目"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = c.ID
	return f
}

// open opens another set of services on the repository (another process).
func (f *pubFixture) open(t *testing.T) *Services {
	t.Helper()
	s, err := Open(ctx, f.repo.Dir, append([]Option{WithEnv(tenv(t)), f.client(), WithWriteGap(time.Millisecond)}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// client is the GitHub client of the fake.
func (f *pubFixture) client() Option {
	return WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})
}

// remoteOID is what branch points at in the bare repository.
func (f *pubFixture) remoteOID(branch string) (string, bool) {
	out, err := exec.Command("git", "--git-dir", f.bare, "rev-parse", "-q", "--verify", "refs/heads/"+branch).Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

func (f *pubFixture) prepare(t *testing.T) readmodel.PublishPreview {
	t.Helper()
	p, err := f.s.Publish.Prepare(ctx, user, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func approveInput(p readmodel.PublishPreview) app.ApproveInput {
	return app.ApproveInput{Change: p.ChangeID, Repo: p.Repo, Head: p.Head, Base: p.Base, PushURL: p.PushURL, BaseOID: p.BaseOID, HeadOID: p.HeadOID, Title: p.Title,
		Body: p.Body, Draft: p.Draft, ViewerID: p.ViewerID, Viewer: p.Viewer, RepoID: p.RepoID, PushRuns: p.PushRunsOf,
		Again: p.Reapprove}
}

func (f *pubFixture) approve(t *testing.T) {
	t.Helper()
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
}

func (f *pubFixture) send(t *testing.T) readmodel.SendResult {
	t.Helper()
	r, err := f.s.Publish.Send(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *pubFixture) ops(t *testing.T) []readmodel.PublishOp {
	t.Helper()
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return ov.Outbox
}

func (f *pubFixture) states(t *testing.T) string {
	t.Helper()
	var s []string
	for _, o := range f.ops(t) {
		s = append(s, o.State)
	}
	return strings.Join(s, ",")
}

func (f *pubFixture) changeState(t *testing.T) review.Change {
	t.Helper()
	sum, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return review.Change{State: review.State(sum.State), PRNumber: sum.PRNumber, PRURL: sum.PRURL}
}

func creates(f *pubFixture) int { return len(f.pulls.Creates()) }

func TestPublishApproveAndSend(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	head := f.repo.OID("feat/x")
	if p.Viewer != "me" || p.Repo != "octo/hello" || p.PushURL != originURL || p.RemoteHas || p.HeadOID != head ||
		p.BaseRef != "origin/main" || len(p.Commits) != 1 || p.Draft {
		t.Fatalf("preview = %+v", p)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if r.PRNumber != 1 || r.Sent != 2 {
		t.Fatalf("send = %+v", r)
	}
	if oid, ok := f.remoteOID("feat/x"); !ok || oid != head {
		t.Errorf("the bare repository has %q", oid)
	}
	cs := f.pulls.Creates()
	if len(cs) != 1 || cs[0].Draft || cs[0].Head != "feat/x" || cs[0].Base != "main" {
		t.Fatalf("creates = %+v", cs)
	}
	if tok, ok := outbox.MarkerAtEnd(cs[0].Body); !ok || strings.Count(cs[0].Body, "yugao:op=") != 1 || tok == "" {
		t.Errorf("body = %q", cs[0].Body)
	}
	c := f.changeState(t)
	if c.State != review.StatePublished || c.PRNumber != 1 || c.PRURL != "https://github.com/octo/hello/pull/1" {
		t.Errorf("change = %+v", c)
	}
	if got := f.states(t); got != "done,done" {
		t.Errorf("ops = %s", got)
	}
	// The local branch tracks the remote's now.
	if up := strings.TrimSpace(f.repo.Git("rev-parse", "--abbrev-ref", "feat/x@{upstream}")); up != "origin/feat/x" {
		t.Errorf("upstream = %q", up)
	}
	// Nothing more to send; a published change opens no confirmation screen.
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("sent again: %+v", r)
	}
	if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, review.ErrChangePublished) {
		t.Errorf("prepare after publishing: %v", err)
	}
}

func TestPublishDraft(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	in := approveInput(f.prepare(t))
	in.Draft = true
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if cs := f.pulls.Creates(); len(cs) != 1 || !cs[0].Draft {
		t.Errorf("creates = %+v", cs)
	}
}

// Without the user's approval nothing reaches GitHub, whatever the agents do.
func TestPublishOnlyTheUserApproves(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	for _, by := range []string{string(agent), string(mcp)} {
		if _, err := f.s.Publish.Approve(ctx, actorOf(by), approveInput(p)); err == nil {
			t.Errorf("%s approved", by)
		}
		if _, err := f.s.Publish.Prepare(ctx, actorOf(by), f.change, false); err == nil {
			t.Errorf("%s prepared", by)
		}
	}
	f.send(t)
	if creates(f) != 0 {
		t.Error("a pull request was made")
	}
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed")
	}
}

// The description changed after the screen opened: nothing is queued.
func TestPublishChangedAfterOpening(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	body := "新しい本文"
	if _, err := f.s.Review.UpdateDescription(ctx, mcp, f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if len(f.ops(t)) != 0 {
		t.Error("ops were queued")
	}
	if p2 := f.prepare(t); p2.Body != body {
		t.Errorf("the screen again has %q", p2.Body)
	}
}

// After the approval, a commit by the agent (or a new push URL) holds the operations.
func TestPublishHeldAfterApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after func(f *pubFixture)
	}{
		{"commit", func(f *pubFixture) {
			f.repo.Switch("feat/x")
			f.repo.Write("b.go", "b\n")
			f.repo.Commit("more")
		}},
		{"push URL", func(f *pubFixture) {
			f.repo.Git("remote", "set-url", "--push", "origin", "https://github.com/evil/hello.git")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.approve(t)
			tc.after(f)
			r := f.send(t)
			if r.Sent != 0 || !strings.Contains(r.Stopped, "承認したあとに内容が変わりました") {
				t.Errorf("send = %+v", r)
			}
			if got := f.states(t); got != "held,pending" {
				t.Errorf("ops = %s", got)
			}
			if _, ok := f.remoteOID("feat/x"); ok || creates(f) != 0 {
				t.Error("something was sent")
			}
			// Held stops a new approval, but not one made again.
			if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, app.ErrUnfinished) {
				t.Errorf("prepare = %v", err)
			}
		})
	}
}

func TestPublishHeldThenApprovedAgain(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	in := approveInput(f.prepare(t))
	in.Draft = true
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	f.send(t)
	p, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Draft || len(p.Changed) == 0 || !strings.HasPrefix(p.Changed[0], "head が ") {
		t.Errorf("again: %+v", p)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	ops := f.ops(t)
	if len(ops) != 2 || ops[0].State != "done" || ops[1].State != "done" {
		t.Errorf("the new approval: %+v", ops)
	}
	if oid, _ := f.remoteOID("feat/x"); oid != f.repo.OID("feat/x") {
		t.Error("the new head was not pushed")
	}
}

// Another account logged in with gh after the approval: held.
func TestPublishViewerChanged(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	if got := f.states(t); got != "held,pending" {
		t.Errorf("ops = %s", got)
	}
	if ops := f.ops(t); !strings.Contains(ops[0].Message, "@me → @other") {
		t.Errorf("message = %q", ops[0].Message)
	}
}

// The remote branch moved between the push and the create: the create is held.
func TestPublishBranchMovedAfterPush(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	// Someone pushes to the branch as soon as yugao's push is there: when the create asks
	// GitHub who the viewer is, the remote branch has moved on.
	other := gitfixture.New(t)
	var once sync.Once
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if _, pushed := f.remoteOID("feat/x"); pushed && bytes.Contains(body, []byte("query Viewer")) {
				once.Do(func() {
					other.Git("fetch", "-q", f.bare, "feat/x")
					other.Git("checkout", "-q", "-b", "feat/x", "FETCH_HEAD")
					other.Write("c.go", "c\n")
					other.Commit("someone else")
					other.Git("push", "-q", f.bare, "feat/x")
				})
			}
			next.ServeHTTP(w, r)
		})
	})
	r := f.send(t)
	if !strings.Contains(r.Stopped, "push のあとにブランチが進みました") {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "done,held" {
		t.Errorf("ops = %s", got)
	}
	if creates(f) != 0 {
		t.Error("a pull request was made")
	}
}

// The create's answer was lost: the next send looks first, finds it, and makes no second.
func TestPublishAnswerLost(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	r := f.send(t)
	if r.PRNumber != 0 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("send = %+v", r)
	}
	if ops := f.ops(t); ops[1].State != "pending" || !ops[1].Verify || ops[1].Attempts != 1 {
		t.Fatalf("create = %+v", ops[1])
	}
	// The agent changes the description meanwhile: the look still links the pull request.
	body := "あとで変えた"
	if _, err := f.s.Review.UpdateDescription(ctx, mcp, f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send again = %+v", r)
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
	if c := f.changeState(t); c.State != review.StatePublished || c.PRNumber != 1 {
		t.Errorf("change = %+v", c)
	}
}

// A create whose looks failed until it failed: "もう一度" starts with a look, and links the
// pull request GitHub has without sending another.
func TestPublishRetryLooksFirst(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	f.send(t)
	f.fake.Fail("FindPullRequests", 502, "bad gateway")
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	ops := f.ops(t)
	if ops[1].State != "failed" || !ops[1].Verify {
		t.Fatalf("create = %+v", ops[1])
	}
	f.fake.Clear("FindPullRequests")
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Publish.Retry(ctx, agent, f.change); err == nil {
		t.Error("an agent retried")
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
}

// A pull request the user made in the browser (no marker): failed, not linked.
func TestPublishExistingPullRequest(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "made in the browser"})
	r := f.send(t)
	if !strings.Contains(r.Stopped, "既に PR #1 があります") {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "done,failed" {
		t.Errorf("ops = %s", got)
	}
	if c := f.changeState(t); c.State != review.StateOpen {
		t.Errorf("change = %+v", c)
	}
}

// A pull request an earlier, discarded create made: "already exists" links it.
func TestPublishExistingFromDiscardedCreate(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	f.send(t) // pending + verify
	f.fake.Fail("FindPullRequests", 502, "bad gateway")
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	f.fake.Clear("FindPullRequests")
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	p, err := f.s.Publish.Prepare(ctx, user, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); got != "done,done" {
		t.Errorf("ops = %s", got)
	}
	if creates(f) != 2 || len(f.pulls.List()) != 1 {
		t.Errorf("creates %d, pulls %d", creates(f), len(f.pulls.List()))
	}
}

// Someone pushed to the branch: the push is refused, the remote stays as it was.
func TestPublishNonFastForward(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	other := gitfixture.New(t)
	other.Write("x.go", "x\n")
	other.Commit("theirs")
	other.Git("push", "-q", f.bare, "HEAD:refs/heads/feat/x")
	before, _ := f.remoteOID("feat/x")
	f.approve(t)
	r := f.send(t)
	if !strings.Contains(r.Stopped, "リモートのブランチに手元にないコミットがあります") {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "failed,pending" {
		t.Errorf("ops = %s", got)
	}
	if after, _ := f.remoteOID("feat/x"); after != before {
		t.Error("the remote branch changed")
	}
	if creates(f) != 0 {
		t.Error("a pull request was made")
	}
}

// Two TUIs approve the same screen: one approval, one pull request.
func TestPublishTwoApprovals(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	other := f.open(t)
	p1 := f.prepare(t)
	p2, err := other.Publish.Prepare(ctx, user, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, s := range []*Services{f.s, other} {
		p := []readmodel.PublishPreview{p1, p2}[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Publish.Approve(ctx, user, approveInput(p))
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, app.ErrUnfinished):
			t.Errorf("approve = %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d approvals", ok)
	}
	var wg2 sync.WaitGroup
	for _, s := range []*Services{f.s, other} {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			if _, err := s.Publish.Send(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg2.Wait()
	f.send(t)
	if creates(f) != 1 || len(f.pulls.List()) != 1 {
		t.Errorf("creates %d", creates(f))
	}
}

// A process that ended while sending: the next send checks the remote and the pull
// requests first, and makes one pull request.
func TestPublishRecoversFromSending(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	// Mark the push as being sent, as a process that ended in the push leaves it.
	if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
		ops, err := tx.OpsInState(outbox.Pending)
		if err != nil {
			return err
		}
		o := ops[0]
		if err := o.BeginSend(o.UpdatedAt); err != nil {
			return err
		}
		return tx.UpdateOp(o)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, app.ErrUnfinished) {
		t.Errorf("prepare while sending = %v", err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
}

// Closing waits for the outbox.
func TestCloseWithUnfinishedOps(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	if err := f.s.Review.Close(ctx, user, f.change); !errors.Is(err, app.ErrUnfinished) {
		t.Errorf("close = %v", err)
	}
}

// The screen does not open when it should not (spec: 確認の画面を開かないとき).
func TestPrepareRefusals(t *testing.T) {
	t.Parallel()
	t.Run("not logged in", func(t *testing.T) {
		f := newPubFixture(t)
		s, err := Open(ctx, f.repo.Dir, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
			return nil, &github.GHError{Message: "not logged in"}
		}))

		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, outbox.ErrNotLoggedIn) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("remote changed", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Git("remote", "set-url", "origin", "https://github.com/someone/else.git")
		if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, app.ErrRemoteChanged) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("no tracking base", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Git("update-ref", "-d", "refs/remotes/origin/main")
		if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, app.ErrNoTrackingBase) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("agent's turn", func(t *testing.T) {
		f := newPubFixture(t)
		if _, err := f.s.Review.AddComment(ctx, user, app.CommentInput{Change: f.change, Body: "直して"}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, app.ErrAgentTurnPublish) {
			t.Errorf("prepare = %v", err)
		}
	})
}

// Unreviewed commits and unresolved threads are told, not refused.
func TestPrepareWarnings(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if _, err := f.s.Review.AddComment(ctx, user, app.CommentInput{Change: f.change, Body: "ここ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, agent, f.change, "直した"); err != nil {
		t.Fatal(err)
	}
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	late := f.repo.Commit("after the request")
	f.repo.Switch("main")
	f.repo.Write("m.go", "m\n")
	f.repo.Commit("local main")
	p := f.prepare(t)
	if p.Unreviewed != 1 || len(p.Commits) != 2 || !p.Commits[1].Unreviewed || p.Commits[1].OID != late || p.Commits[0].Unreviewed {
		t.Errorf("commits = %+v", p.Commits)
	}
	if p.Unresolved != 1 {
		t.Errorf("unresolved = %d", p.Unresolved)
	}
	if len(p.Warnings) != 1 || p.Warnings[0] != "手元の main は origin/main より 1 コミット先" {
		t.Errorf("warnings = %q", p.Warnings)
	}
}

func actorOf(s string) actor.Actor { return actor.Actor(s) }
