package wire

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What is left of a pull request put in a stack, beside what else the change has to send
// (openspec/changes/archive/2026-12-26-stack-add-one design.md 5 章).

const leftSays = "feat/y の GitHub の stack に入れる所が残っています"

// fixOn commits a fix to layer n's branch, which its pull request does not have.
func (f *layersFixture) fixOn(t *testing.T, n int) {
	t.Helper()
	branch := []string{"feat/x", "feat/y", "feat/z"}[n-1]
	f.repo.Git("checkout", "-q", branch)
	f.repo.Write("fix.txt", "b\n")
	f.repo.Commit("fix")
	f.repo.Git("checkout", "-q", "main")
	if _, err := f.s.Review.Refresh(ctx, user, f.ids[n-1]); err != nil {
		t.Fatal(err)
	}
}

// The pull request is made and its review request stopped: the names not asked are on the
// list and on the overview, as giving up what is left gives them up too.
func TestSendListStackLeftUnasked(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.knows("octocat")
	f.pulls.Collaborators("octocat")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.ids[1], []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	f.yes(t, f.listOf(t, 2))
	f.fake.Fail("RequestReviews", 502, "boom")
	for range 10 {
		if f.send(t); f.opOf(t, 2).State == "failed" || f.opOf(t, 2).State == "held" {
			break
		}
	}
	r := stackRow(f.listOf(t, 2))
	if r == nil || r.Op == nil || !r.Op.Stuck() || len(r.Op.Stack.Unasked) != 1 || r.Op.Stack.Unasked[0] != "octocat" {
		t.Fatalf("row = %+v, op %+v", r, f.opOf(t, 2))
	}
	if o := f.opOf(t, 2); len(o.Unasked) != 1 || o.Unasked[0] != "octocat" {
		t.Errorf("on the overview: %+v", o)
	}
	if n, err := f.s.Publish.StopSending(ctx, user, f.ids[1], r.Op.ID); err != nil || n != 1 {
		t.Fatalf("x: %d, %v", n, err)
	}
	if o := f.opOf(t, 2); len(o.Unasked) != 0 {
		t.Errorf("given up: %+v", o)
	}

	// Asked already, only the stack is left.
	g := onStack(t)
	g.knows("octocat")
	g.pulls.Collaborators("octocat")
	if _, err := g.s.Review.ProposeReviewers(ctx, agent, g.ids[1], []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	g.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	g.yes(t, g.listOf(t, 2))
	g.send(t)
	if r := stackRow(g.listOf(t, 2)); r == nil || r.Op == nil || len(r.Op.Stack.Unasked) != 0 {
		t.Errorf("asked: %+v", r)
	}
}

// One y approves an answer and sends the stack left again: both are of that y, on their way
// and done, and x on what waits takes both.
func TestSendProgressStackAgain(t *testing.T) {
	t.Parallel()
	again := func(t *testing.T) (*layersFixture, readmodel.SendProgress) {
		t.Helper()
		f := stackRefused(t)
		f.fixOn(t, 2)
		l := f.listOf(t, 2)
		if len(l.Screens()) != 1 || len(l.StackLeft()) != 1 {
			t.Fatalf("rows = %+v", l.Rows)
		}
		if l.Respond == nil || l.Respond.Reapprove {
			t.Errorf("the answer approves again what is left: %+v", l.Respond)
		}
		f.yes(t, l)
		p, err := f.s.Publish.SendProgress(ctx, user, f.ids[1])
		if err != nil {
			t.Fatal(err)
		}
		return f, p
	}
	check := func(t *testing.T, p readmodel.SendProgress, state string) {
		t.Helper()
		i := slices.IndexFunc(p.Ops, func(o readmodel.SendOp) bool { return o.Kind == readmodel.SendRowStack })
		if len(p.Ops) < 2 || i < 0 || p.Ops[i].State != state {
			t.Fatalf("%s: %+v", state, p.Ops)
		}
		for _, o := range p.Ops {
			if o.Earlier {
				t.Errorf("%s: of an earlier y: %+v", state, o)
			}
		}
	}
	f, p := again(t)
	check(t, p, "pending")
	if res := f.send(t); res.Stopped != "" || res.InStack != 2 {
		t.Fatalf("send = %+v", res)
	}
	p, err := f.s.Publish.SendProgress(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	check(t, p, "done")

	g, p := again(t)
	i := slices.IndexFunc(p.Ops, func(o readmodel.SendOp) bool { return o.Kind != readmodel.SendRowStack })
	if i < 0 {
		t.Fatalf("ops = %+v", p.Ops)
	}
	waits := 0
	for _, o := range p.Ops {
		if o.State == "pending" {
			waits++
		}
	}
	if n, err := g.s.Publish.StopSending(ctx, user, g.ids[1], p.Ops[i].ID); err != nil || n != waits {
		t.Fatalf("x: %d of %d, %v", n, waits, err)
	}
	if n := g.count(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`); n != 0 {
		t.Errorf("%d go still", n)
	}
}

// The stack sent again by itself is a y of its own: an answer that failed before is of an
// earlier one, and x on the stack leaves it.
func TestSendProgressStackAgainAlone(t *testing.T) {
	t.Parallel()
	f := stackRefused(t)
	f.fixOn(t, 2)
	f.listOf(t, 2) // (GitHub knows the head)
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.ids[1], false)
	if err != nil {
		t.Fatal(err)
	}
	f.refusePush(t, "feat/y")
	if _, err := f.s.approveScreen(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	op := stackRow(f.listOf(t, 2)).Op.ID
	if err := f.s.Publish.RetryStack(ctx, user, f.ids[1], op); err != nil {
		t.Fatal(err)
	}
	p, err := f.s.Publish.SendProgress(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, o := range p.Ops {
		if o.State == "failed" {
			failed++
		}
		if o.Earlier != (o.State == "failed") {
			t.Errorf("op = %+v", o)
		}
	}
	if failed == 0 {
		t.Fatalf("no answer failed: %+v", p.Ops)
	}
	if n, err := f.s.Publish.StopSending(ctx, user, f.ids[1], op); err != nil || n != 1 {
		t.Errorf("x: %d, %v", n, err)
	}
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE state = 'failed'`); n != failed {
		t.Errorf("%d failed are left, not %d", n, failed)
	}
}

// An answer that failed is approved again beside what is left of the stack: the reviewers it
// asks are its own, not picked again from the publishing.
func TestStackLeftReviewersNotOfAnswer(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.knows("octocat")
	f.pulls.Collaborators("octocat")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.ids[1], []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	f.yes(t, f.listOf(t, 2))
	f.fake.Fail("RequestReviews", 502, "boom") // (not asked yet, or it could not be picked at all)
	for range 10 {
		if f.send(t); f.opOf(t, 2).State == "failed" || f.opOf(t, 2).State == "held" {
			break
		}
	}
	f.fixOn(t, 2)
	f.listOf(t, 2) // (GitHub knows the head)
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.ids[1], false)
	if err != nil {
		t.Fatal(err)
	}
	for i := range pv.Reviewers {
		pv.Reviewers[i].Selected = false // (the user took it out)
	}
	f.refusePush(t, "feat/y")
	if _, err := f.s.approveScreen(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	f.allowPush(t)
	pv, err = f.s.Publish.PrepareRespond(ctx, user, f.ids[1], true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range pv.Reviewers {
		if r.Selected {
			t.Errorf("picked: %+v", r)
		}
	}
}

// GitHub's branch went ahead: F, which brings it here, waits for what is left of a stack, and
// the screen to respond says what to press first.
func TestStackLeftAndGitHubAhead(t *testing.T) {
	t.Parallel()
	f := stackRefused(t)
	f.repo.Git("checkout", "-q", "-b", "theirs", "feat/y")
	f.repo.Write("theirs.txt", "c\n")
	f.repo.Commit("theirs")
	f.repo.Git("push", "-q", f.bare, "theirs:feat/y")
	f.repo.Git("checkout", "-q", "main")
	for _, pr := range f.pulls.List() {
		if pr.Head == "feat/y" {
			f.pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("theirs") })
		}
	}
	_, err := f.s.Publish.PrepareRespond(ctx, user, f.ids[1], false)
	if !errors.Is(err, app.ErrGitHubAhead) {
		t.Fatalf("respond: %v", err)
	}
	if s := i18n.Message(i18n.Ja, err); !strings.Contains(s, leftSays) {
		t.Errorf("says %q", s)
	}
	l, err := f.s.Publish.SendList(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if s := i18n.Message(i18n.Ja, l.Why); !errors.Is(l.Why, app.ErrGitHubAhead) || !strings.Contains(s, leftSays) {
		t.Errorf("the list says %q", s)
	}
}

// The approval to publish of a version before the stacks (publish_pr), found in the store:
// it makes its pull request, and is put in no stack, whatever an agent proposes since.
func TestPublishPRFromBefore(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		f := onStack(t)
		l := f.listOf(t, 2)
		stackRow(l).Picked = false // (the operation that version made)
		f.yes(t, l)
		if n := f.count(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'publish_pr' AND state = 'pending'`); n == 0 {
			t.Fatal("no publish_pr waits")
		}
		f.s = f.open(t)
		f.ask(t, 2, "add")
		if fails {
			f.refusePush(t, "feat/y")
			f.send(t)
			f.allowPush(t)
			if len(f.pulls.Creates()) != 1 {
				t.Fatalf("made %s", f.made())
			}
			f.retry(t, 2)
		}
		if res := f.send(t); res.Stopped != "" || res.PRNumber == 0 {
			t.Errorf("failed first %v: send = %+v", fails, res)
		}
		if len(f.hub.Asks()) != 0 || len(f.pulls.Creates()) != 2 {
			t.Errorf("failed first %v: made %s, asked %+v", fails, f.made(), f.hub.Asks())
		}
		if r := stackRow(f.listOf(t, 2)); r != nil {
			t.Errorf("failed first %v: row %+v", fails, r)
		}
	}
}

// Closing a layer, and merging the stack on a screen from before, are refused while something
// is left of putting it in, and say where that is settled.
func TestStackLeftKeepsCloseAndStackMerge(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	f.approveLayers(t, 2, nil)
	f.send(t)
	for n := 1; n <= 2; n++ {
		err := f.s.Review.Close(ctx, user, f.ids[n-1])
		if !errors.Is(err, app.ErrUnfinished) || !strings.Contains(i18n.Message(i18n.Ja, err), leftSays) {
			t.Errorf("close layer %d: %v", n, err)
		}
	}

	g := &stackFixture{pubFixture: f.pubFixture, ids: f.ids[:2]}
	for i, b := range [][2]string{{"feat/x", "main"}, {"feat/y", "feat/x"}} {
		g.ready(i+1, b[0], b[1])
		f.pulls.SetStack(i+1, &fakegithub.Stack{Number: stackNo, Size: 2, Position: i + 1, Base: "main"})
	}
	for _, id := range g.ids {
		if _, err := f.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	// (the screen is of when nothing was left)
	g.rewrite(t, `UPDATE outbox SET state = 'done' WHERE kind = 'publish_stack'`)
	pv := g.screen(t, 2)
	g.rewrite(t, `UPDATE outbox SET state = 'failed' WHERE kind = 'publish_stack'`)
	if _, err := g.s.Publish.ApproveMerge(ctx, user, pv); err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), leftSays) {
		t.Errorf("merge: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE kind = 'merge_pr'`); n != 0 {
		t.Errorf("%d merges queued", n)
	}
}
