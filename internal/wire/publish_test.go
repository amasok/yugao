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
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The making of a pull request end to end (spec pr-publish), on a repository whose origin
// is github.com/octo/hello, pushed to a bare repository in a temporary folder (the
// redirect of gitrepo), with a fake GitHub.
//
// The rules of the use case are tested in internal/app (publish_test.go and the
// publish_*attack_test.go there) on the ports' fakes. What stays here is what the real
// adapters do on the way: the push and the remote-tracking branch (gitrepo), GitHub's
// answers read by ghsync (a branch that moved before the create, a pull request already
// there, a push refused), the token's errors, and the fixture the other tests of wire use.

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
	// clones are the fixture's clones of the bare repository (name → folder), kept with a
	// stage's state and copied with it (pubsnap_test.go).
	clones map[string]string
}

// newPubFixture is a repository whose change feat/x was started, with a fake GitHub and an
// empty bare repository to push to: a copy of one built once (pubsnap_test.go).
func newPubFixture(t *testing.T) *pubFixture {
	t.Helper()
	return pubFrom(t, "new", buildPubFixture)
}

// buildPubFixture builds what newPubFixture copies.
func buildPubFixture(t *testing.T) *pubFixture {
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
	// GitHub has the base (the commits it has are the bare repository's).
	r.Git("push", "-q", bare, "main")
	gitrepo.RedirectRepoForTests(t, r.Dir, originURL, bare)
	f := &pubFixture{repo: r, bare: bare, fake: fakegithub.New(t), stateDir: filepath.Join(t.TempDir(), "yugao")}
	f.pulls = f.fake.ServePulls("octo", "hello")
	f.pulls.Branches(func(head string) bool { _, ok := f.remoteOID(head); return ok })
	f.pulls.Commits(func(oid string) bool {
		return exec.Command("git", "--git-dir", f.bare, "cat-file", "-e", oid+"^{commit}").Run() == nil
	})
	newStore(t, r.Dir)
	f.s = f.open(t)
	c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "二を英語に", Body: "a.go の 2 行目"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	return f
}

// approved is newPubFixture with the change approved (not sent): a copy of one built once
// (pubsnap_test.go).
func approved(t *testing.T) *pubFixture {
	t.Helper()
	return pubFrom(t, "approved", buildApproved)
}

// buildApproved builds what approved copies.
func buildApproved(t *testing.T) *pubFixture {
	t.Helper()
	f := newPubFixture(t)
	f.approve(t)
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
	return app.ApproveInput{Change: p.ChangeID, Repo: string(p.Repo), Head: string(p.Head), Base: string(p.Base), PushURL: string(p.PushURL), BaseOID: p.BaseOID, HeadOID: p.HeadOID, Title: string(p.Title),
		Body: string(p.Body), Draft: p.Draft, ViewerID: p.ViewerID, Viewer: string(p.Viewer), RepoID: p.RepoID, PushRuns: p.PushRunsOf,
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
	return review.Change{State: review.State(sum.State), PRNumber: sum.PRNumber, PRURL: string(sum.PRURL)}
}

func creates(f *pubFixture) int { return len(f.pulls.Creates()) }

// End to end through the real git and the fake GitHub: the commit reaches the remote, the
// local branch tracks it, the pull request's body ends with the marker.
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

// The remote branch moved between the push and the create: the create is held.
func TestPublishBranchMovedAfterPush(t *testing.T) {
	t.Parallel()
	f := approved(t)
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

// A pull request the user made in the browser (no marker): failed, not linked.
func TestPublishExistingPullRequest(t *testing.T) {
	t.Parallel()
	f := approved(t)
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

// gh not logged in: the services Open assembles say so, and the screen does not open.
func TestPrepareNotLoggedIn(t *testing.T) {
	t.Parallel()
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
}
