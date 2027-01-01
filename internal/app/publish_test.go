package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// Making a pull request (spec pr-publish) on the ports' fakes and the real store: a
// repository whose origin is github.com/octo/hello, with feat/x a commit on main. What the
// adapters themselves check (a push that is not a fast-forward, a branch that moved between
// the push and the create, GitHub's own refusals) is given as their answer here; wire's
// tests send it through the real git and a fake GitHub.

var (
	pubUser  = actor.UserTUI
	pubAgent = actor.AgentCLI
	pubMCP   = actor.AgentMCP("claude-code")
)

// pubServices are the use cases of one process.
type pubServices struct {
	review  *Review
	query   *Query
	publish *Publish
}

type pubFix struct {
	st     *store.Store
	git    *fakeGit
	remote *fakeRemote
	clock  *fakeClock
	signer *fakeSigner
	lock   *fakeLock
	pubServices
	change string
}

func newPubFix(t *testing.T) *pubFix {
	t.Helper()
	g := newGit()
	base := g.commit("main", "base")
	g.setTracking("origin/main", base)
	g.setBranch("feat/x", base)
	g.commit("feat/x", "two in English")
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	f := &pubFix{st: openStore(t), git: g, remote: newRemote(clock), clock: clock, signer: &fakeSigner{}, lock: &fakeLock{}}
	f.remote.branches["main"] = base // GitHub's base is the remote-tracking one
	f.remote.addCommit(base)
	f.pubServices = f.on(f.st)
	c, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: "feat/x", Title: "二を英語に", Body: "a.go の 2 行目"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	return f
}

// open is another process: the store's file opened again, and use cases on it with the
// same repository, keys, send lock and GitHub.
func (f *pubFix) open(t *testing.T) pubServices {
	t.Helper()
	s, err := store.Open(context.Background(), f.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return f.on(s)
}

// on are the use cases on s, assembled as wire assembles the TUI's.
func (f *pubFix) on(s *store.Store) pubServices {
	st := testStore{s}
	links := fakeLinks{}
	rv, q := New(st, f.git, f.clock, links)
	p := NewPublish(st, f.git, f.clock, f.remote, f.remote, f.lock, f.signer).WithLinkSigner(links)
	return pubServices{review: rv, query: q, publish: p}
}

func (f *pubFix) prepare(t *testing.T) readmodel.PublishPreview {
	t.Helper()
	p, err := f.publish.Prepare(context.Background(), pubUser, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pubApproveInput(p readmodel.PublishPreview) ApproveInput {
	return ApproveInput{Change: p.ChangeID, Repo: string(p.Repo), Head: string(p.Head), Base: string(p.Base), PushURL: string(p.PushURL), BaseOID: p.BaseOID, HeadOID: p.HeadOID, Title: string(p.Title),
		Body: string(p.Body), Draft: p.Draft, ViewerID: p.ViewerID, Viewer: string(p.Viewer), RepoID: p.RepoID, PushRuns: p.PushRunsOf,
		Again: p.Reapprove}
}

func (f *pubFix) approve(t *testing.T) {
	t.Helper()
	if _, err := f.publish.Approve(context.Background(), pubUser, pubApproveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
}

func (f *pubFix) send(t *testing.T) readmodel.SendResult {
	t.Helper()
	r, err := f.publish.Send(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *pubFix) ops(t *testing.T) []readmodel.PublishOp {
	t.Helper()
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return ov.Outbox
}

func (f *pubFix) states(t *testing.T) string {
	t.Helper()
	var s []string
	for _, o := range f.ops(t) {
		s = append(s, o.State)
	}
	return strings.Join(s, ",")
}

func (f *pubFix) changeState(t *testing.T) review.Change {
	t.Helper()
	sum, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return review.Change{State: review.State(sum.State), PRNumber: sum.PRNumber, PRURL: string(sum.PRURL)}
}

// exec writes the store's rows as whoever can write the file would (not through the use
// cases).
func (f *pubFix) exec(t *testing.T, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// commitOnHead is a commit the agent makes on feat/x.
func (f *pubFix) commitOnHead(subject string) string { return f.git.commit("feat/x", subject) }

func (f *pubFix) remotePushed(branch string) bool {
	_, ok := f.remote.remoteOID(branch)
	return ok
}

// The answers of ghsync the tests give (its own words, as the user reads them).
const (
	saidUnsure = "送れたか分からないので確かめています"
	saidMoved  = "push のあとにブランチが進みました"
)

// makeOnce answers the first create as fn says, and leaves the next ones to the fake.
func (f *pubFix) makeOnce(fn func(o outbox.Op) outbox.Report) {
	var once sync.Once
	f.remote.on("Create", func(o outbox.Op) (outbox.Report, bool) {
		var r outbox.Report
		first := false
		once.Do(func() { r, first = fn(o), true })
		return r, first
	})
}

// loseCreateAnswer makes the first create make its pull request and lose the answer, as a
// connection cut after the create does (ghsync: Unsure).
func (f *pubFix) loseCreateAnswer() {
	f.makeOnce(func(o outbox.Op) outbox.Report {
		f.remote.addPull(fakePull{head: o.Create.Head, base: o.Create.Base, marker: o.Marker, authorID: o.Viewer.ID, open: true})
		return outbox.Report{Outcome: outbox.Unsure, Message: saidUnsure}
	})
}

// failLooks makes the looks for a create fail (a 502) until cleared.
func (f *pubFix) failLooks() {
	f.remote.setFind(func(outbox.Op, []string, time.Time) (outbox.Lookup, bool) {
		return outbox.Lookup{Failed: &outbox.Report{Outcome: outbox.Retryable, Message: "bad gateway"}}, true
	})
}

func TestPublishApproveAndSend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	p := f.prepare(t)
	head := f.git.oid("feat/x")
	if p.Viewer != "me" || p.Repo != "octo/hello" || p.PushURL != testPushURL || p.RemoteHas || p.HeadOID != head ||
		p.BaseRef != "origin/main" || len(p.Commits) != 1 || p.Draft || p.RepoID != "R_1" {
		t.Fatalf("preview = %+v", p)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(p)); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if r.PRNumber != 1 || r.Sent != 2 {
		t.Fatalf("send = %+v", r)
	}
	if ps := f.remote.pushed(); len(ps) != 1 || ps[0].OID != head || ps[0].Branch != "feat/x" || ps[0].Remote != "origin" || ps[0].PushURL != testPushURL {
		t.Errorf("pushes = %+v", ps)
	}
	cs := f.remote.createOps()
	if len(cs) != 1 || cs[0].Create.Draft || cs[0].Create.Head != "feat/x" || cs[0].Create.Base != "main" || cs[0].Create.HeadOID != head ||
		cs[0].Create.RepoID != "R_1" || cs[0].Marker == "" {
		t.Fatalf("creates = %+v", cs)
	}
	c := f.changeState(t)
	if c.State != review.StatePublished || c.PRNumber != 1 || c.PRURL != "https://github.com/octo/hello/pull/1" {
		t.Errorf("change = %+v", c)
	}
	if got := f.states(t); got != "done,done" {
		t.Errorf("ops = %s", got)
	}
	// The approval is through: none of it is to be sent again.
	if revoked, _ := f.signer.Revoked(cs[0].ApprovalID); !revoked {
		t.Error("the approval was not revoked")
	}
	// Nothing more to send; a published change opens no confirmation screen.
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("sent again: %+v", r)
	}
	if _, err := f.publish.Prepare(ctx, pubUser, f.change, false); !errors.Is(err, review.ErrChangePublished) {
		t.Errorf("prepare after publishing: %v", err)
	}
}

func TestPublishDraft(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.Draft = true
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if cs := f.remote.createOps(); len(cs) != 1 || !cs[0].Create.Draft {
		t.Errorf("creates = %+v", cs)
	}
}

// Without the user's approval nothing reaches GitHub, whatever the agents do.
func TestPublishOnlyTheUserApproves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	p := f.prepare(t)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.publish.Approve(ctx, by, pubApproveInput(p)); err == nil {
			t.Errorf("%s approved", by)
		}
		if _, err := f.publish.Prepare(ctx, by, f.change, false); err == nil {
			t.Errorf("%s prepared", by)
		}
	}
	f.send(t)
	if f.remote.writes() != 0 || len(f.ops(t)) != 0 {
		t.Errorf("writes %d, ops %d", f.remote.writes(), len(f.ops(t)))
	}
}

// The description changed after the screen opened: nothing is queued.
func TestPublishChangedAfterOpening(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	p := f.prepare(t)
	body := "新しい本文"
	if _, err := f.review.UpdateDescription(ctx, pubMCP, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(p)); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if len(f.ops(t)) != 0 {
		t.Error("ops were queued")
	}
	if p2 := f.prepare(t); string(p2.Body) != body {
		t.Errorf("the screen again has %q", p2.Body)
	}
}

// After the approval, a commit by the agent (or a push URL that is not the repository's)
// holds the operations.
func TestPublishHeldAfterApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after func(f *pubFix)
	}{
		{"commit", func(f *pubFix) { f.commitOnHead("more") }},
		// gitrepo.PushURL refuses a push URL that is not github.com/octo/hello.
		{"push URL", func(f *pubFix) {
			f.git.setPushURL("", errors.New("https://github.com/evil/hello.git is not github.com/octo/hello"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			tc.after(f)
			r := f.send(t)
			if r.Sent != 0 || !strings.Contains(r.Stopped, "承認したあとに内容が変わりました") {
				t.Errorf("send = %+v", r)
			}
			if got := f.states(t); got != "held,held" {
				t.Errorf("ops = %s", got)
			}
			if f.remote.writes() != 0 {
				t.Error("something was sent")
			}
			// Held stops a new approval, but not one made again.
			if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, ErrUnfinished) {
				t.Errorf("prepare = %v", err)
			}
		})
	}
}

// The objects the approval shows and sends are checked against their ids (ADR 0100): a
// forged one refuses the screen, and, found after the approval, holds the send.
func TestPublishObjectsChecked(t *testing.T) {
	t.Parallel()
	forged := errors.New("an object does not match its id")
	t.Run("screen", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		p := f.prepare(t)
		f.git.mu.Lock()
		checked := f.git.checked
		f.git.mu.Unlock()
		if len(checked) == 0 || checked[0][0] != p.BaseOID || checked[0][1] != p.HeadOID {
			t.Errorf("checked = %v, want the tracking base and the head of the screen", checked)
		}
		f.git.mu.Lock()
		f.git.checkErr = forged
		f.git.mu.Unlock()
		if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, forged) {
			t.Errorf("prepare = %v, want the check's error", err)
		}
	})
	t.Run("send", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.approve(t)
		f.git.mu.Lock()
		f.git.checkErr = forged
		f.git.mu.Unlock()
		r := f.send(t)
		if r.Sent != 0 {
			t.Errorf("send = %+v", r)
		}
		if got := f.states(t); got != "held,held" {
			t.Errorf("ops = %s", got)
		}
		if f.remote.writes() != 0 {
			t.Error("something was sent")
		}
	})
}

func TestPublishHeldThenApprovedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.Draft = true
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	head := f.commitOnHead("more")
	f.send(t)
	p, err := f.publish.Prepare(ctx, pubUser, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Draft || len(p.Changed) == 0 || !strings.HasPrefix(p.Changed[0].String(), "head が ") {
		t.Errorf("again: %+v", p)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(p)); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	ops := f.ops(t)
	if len(ops) != 2 || ops[0].State != "done" || ops[1].State != "done" {
		t.Errorf("the new approval: %+v", ops)
	}
	if oid, _ := f.remote.remoteOID("feat/x"); oid != head {
		t.Error("the new head was not pushed")
	}
}

// Another account logged in with gh after the approval: held.
func TestPublishViewerChanged(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.remote.setViewer("U_other", "other")
	f.send(t)
	if got := f.states(t); got != "held,held" {
		t.Errorf("ops = %s", got)
	}
	if ops := f.ops(t); !strings.Contains(string(ops[0].Message), "@me → @other") {
		t.Errorf("message = %q", ops[0].Message)
	}
	if f.remote.writes() != 0 {
		t.Error("something was sent")
	}
}

// The remote branch moved (or went) between the push and the create (ghsync: Moved): the
// create is held, no pull request is made.
func TestPublishCreateHeldWhenTheBranchMoved(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.makeOnce(func(outbox.Op) outbox.Report {
		return outbox.Report{Outcome: outbox.Moved, Message: saidMoved + " (リモートは 1234567)"}
	})
	r := f.send(t)
	if !strings.Contains(r.Stopped, saidMoved) {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "done,held" {
		t.Errorf("ops = %s", got)
	}
	if f.remote.pullCount() != 0 || f.changeState(t).State != review.StateOpen {
		t.Error("a pull request was made")
	}
}

// The create's answer was lost: the next send looks first, finds it, and makes no second.
func TestPublishAnswerLost(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.loseCreateAnswer()
	r := f.send(t)
	if r.PRNumber != 0 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("send = %+v", r)
	}
	if ops := f.ops(t); ops[1].State != "pending" || !ops[1].Verify || ops[1].Attempts != 1 {
		t.Fatalf("create = %+v", ops[1])
	}
	// The agent changes the description meanwhile: the look still links the pull request.
	body := "あとで変えた"
	if _, err := f.review.UpdateDescription(context.Background(), pubMCP, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 || !r.PRFound {
		t.Fatalf("send again = %+v", r)
	}
	if n := f.remote.called("Create"); n != 1 || f.remote.pullCount() != 1 {
		t.Errorf("creates = %d, pulls %d", n, f.remote.pullCount())
	}
	if c := f.changeState(t); c.State != review.StatePublished || c.PRNumber != 1 {
		t.Errorf("change = %+v", c)
	}
}

// A create whose looks failed until it failed: "もう一度" starts with a look, and links the
// pull request GitHub has without sending another. Only the user retries.
func TestPublishRetryLooksFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.approve(t)
	f.loseCreateAnswer()
	f.send(t)
	f.failLooks()
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	ops := f.ops(t)
	if ops[1].State != "failed" || !ops[1].Verify {
		t.Fatalf("create = %+v", ops[1])
	}
	f.remote.setFind(nil)
	if err := f.publish.Retry(ctx, pubAgent, f.change); err == nil {
		t.Error("an agent retried")
	}
	if err := f.publish.Retry(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if n := f.remote.called("Create"); n != 1 {
		t.Errorf("creates = %d", n)
	}
}

// A create GitHub refuses (ghsync: a pull request of the branch the user made in the
// browser): failed, the change not linked.
func TestPublishCreateRefused(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.makeOnce(func(outbox.Op) outbox.Report {
		return outbox.Report{Outcome: outbox.Refused, Message: "既に PR #1 があります"}
	})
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

// A pull request an earlier, discarded create made: the new create is given the discarded
// one's marker too, so that "already exists" links it.
func TestPublishExistingFromDiscardedCreate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.approve(t)
	f.loseCreateAnswer()
	f.send(t) // pending + verify
	f.failLooks()
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	f.remote.setFind(nil)
	if err := f.publish.Discard(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	p, err := f.publish.Prepare(ctx, pubUser, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(p)); err != nil {
		t.Fatal(err)
	}
	// GitHub says the pull request exists: ghsync looks for it among the markers Publish
	// gave the create.
	f.remote.on("Create", func(o outbox.Op) (outbox.Report, bool) {
		lk := f.remote.Find(ctx, trusted(t, o), f.remote.lastTokens(), time.Time{})
		if lk.Found == nil {
			return outbox.Report{Outcome: outbox.Refused, Message: "exists"}, true
		}
		return outbox.Report{Outcome: outbox.Sent, Result: *lk.Found, Found: true}, true
	})
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); got != "done,done" {
		t.Errorf("ops = %s", got)
	}
	if f.remote.called("Create") != 2 || f.remote.pullCount() != 1 {
		t.Errorf("creates %d, pulls %d", f.remote.called("Create"), f.remote.pullCount())
	}
}

// The push is refused (ghsync: not a fast-forward): failed, nothing created.
func TestPublishPushRefused(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "リモートのブランチに手元にないコミットがあります"}, true
	})
	r := f.send(t)
	if !strings.Contains(r.Stopped, "リモートのブランチに手元にないコミットがあります") {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "failed,held" {
		t.Errorf("ops = %s", got)
	}
	if f.remotePushed("feat/x") || f.remote.called("Create") != 0 {
		t.Error("something was sent")
	}
}

// Two TUIs approve the same screen: one approval, one pull request.
func TestPublishTwoApprovals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	other := f.open(t)
	p1 := f.prepare(t)
	p2, err := other.publish.Prepare(ctx, pubUser, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, s := range []pubServices{f.pubServices, other} {
		p := []readmodel.PublishPreview{p1, p2}[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.publish.Approve(ctx, pubUser, pubApproveInput(p))
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrUnfinished):
			t.Errorf("approve = %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d approvals", ok)
	}
	var wg2 sync.WaitGroup
	for _, s := range []pubServices{f.pubServices, other} {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			if _, err := s.publish.Send(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg2.Wait()
	f.send(t)
	if f.remote.called("Create") != 1 || f.remote.pullCount() != 1 {
		t.Errorf("creates %d", f.remote.called("Create"))
	}
}

// beginFirst marks the first pending operation as being sent, as a process that ended
// while sending it leaves it.
func (f *pubFix) beginFirst(t *testing.T) {
	t.Helper()
	if err := f.st.Update(context.Background(), func(tx *store.Tx) error {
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
}

// A process that ended while sending: the next send checks the remote and the pull
// requests first, and makes one pull request.
func TestPublishRecoversFromSending(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.beginFirst(t)
	if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("prepare while sending = %v", err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if f.remote.called("Create") != 1 {
		t.Errorf("creates = %d", f.remote.called("Create"))
	}
}

// Closing waits for the outbox.
func TestCloseWithUnfinishedOps(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	if err := f.review.Close(context.Background(), pubUser, f.change); !errors.Is(err, ErrUnfinished) {
		t.Errorf("close = %v", err)
	}
}

// The screen does not open when it should not (spec: 確認の画面を開かないとき).
func TestPrepareRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("not logged in", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.remote.viewerErr = outbox.ErrNotLoggedIn
		if _, err := f.publish.Prepare(ctx, pubUser, f.change, false); !errors.Is(err, outbox.ErrNotLoggedIn) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("remote changed", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.git.setPushURL("", errors.New("https://github.com/someone/else.git is not github.com/octo/hello"))
		if _, err := f.publish.Prepare(ctx, pubUser, f.change, false); !errors.Is(err, ErrRemoteChanged) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("no tracking base", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.git.setTracking("origin/main", "")
		if _, err := f.publish.Prepare(ctx, pubUser, f.change, false); !errors.Is(err, ErrNoTrackingBase) {
			t.Errorf("prepare = %v", err)
		}
	})
	t.Run("agent's turn", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "直して"}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.publish.Prepare(ctx, pubUser, f.change, false); !errors.Is(err, ErrAgentTurnPublish) {
			t.Errorf("prepare = %v", err)
		}
	})
}

// Unreviewed commits and unresolved threads are told, not refused.
func TestPrepareWarnings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "ここ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.RequestReview(ctx, pubAgent, "", f.change, "直した"); err != nil {
		t.Fatal(err)
	}
	late := f.commitOnHead("after the request")
	f.git.commit("main", "local main")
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

// A git that could not compare the local base is told, in the same words each time (the
// browser compares the screen with the one made before), and the screen opens.
func TestPrepareWarnsWhenTheBaseIsNotCompared(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.git.commit("main", "local main")
	for _, why := range []string{"signal: killed", "exit status 128"} {
		f.git.mu.Lock()
		f.git.aheadErr = errors.New(why)
		f.git.mu.Unlock()
		if p := f.prepare(t); len(p.Warnings) != 1 || p.Warnings[0] != "手元の main を origin/main と比べられませんでした" {
			t.Errorf("%s: warnings = %q", why, p.Warnings)
		}
	}
}
