package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The tests of a pull request whose base GitHub changed (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章・6 章の初めの 2 項目).

// moveBase is GitHub changing pull request n's base to base.
func (f *sendFix) moveBase(n int, base string) {
	f.hub.edit(n, func(p *hubPR) { p.base = base })
}

// baseMoved is what the change's summary says of its base.
func (f *sendFix) baseMoved(t *testing.T, id string) *readmodel.BaseMoved {
	t.Helper()
	sum, err := f.query.Summary(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return sum.BaseMoved
}

// allDiscardedForBase checks that every operation of the outbox not done was thrown away,
// with why, and none is left unfinished.
func (f *sendFix) allDiscardedForBase(t *testing.T) {
	t.Helper()
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state IN ('pending', 'sending', 'held', 'failed')`); n != 0 {
		t.Errorf("%d operations left unfinished: %s", n, f.rows(t))
	}
	n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`)
	why := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded' AND json_extract(result, '$.message') LIKE '%base が変わりました%'`)
	if n == 0 || why != n {
		t.Errorf("%d discarded, %d of them with why: %s", n, why, f.rows(t))
	}
}

// GitHub changed the base: the sync goes on and says so, the screens do not open, the
// change is closed with its pull request open, and the same branch is started again on the
// new base.
func TestBaseMovedSyncGoesOnAndTheChangeIsClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	if bm := f.baseMoved(t, f.change); bm != nil {
		t.Fatalf("moved before GitHub changed it: %+v", bm)
	}
	if err := f.review.Close(ctx, pubUser, f.change); !errors.Is(err, review.ErrPROpen) {
		t.Fatalf("closed with the pull request open: %v", err)
	}
	f.moveBase(1, "release")
	res := f.syncPR(t)
	if res.BaseMoved == nil || res.BaseMoved.From != "main" || res.BaseMoved.To != "release" || res.PR == nil {
		t.Fatalf("sync = %+v (base moved %+v)", res, res.BaseMoved)
	}
	if bm := f.baseMoved(t, f.change); bm == nil || bm.From != "main" || bm.To != "release" {
		t.Fatalf("summary's base moved = %+v", bm)
	}
	if got := f.query1(t, `SELECT base_branch FROM changes`); got != "main" {
		t.Errorf("the change's base was rewritten: %q", got)
	}
	if _, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("prepare respond: %v", err)
	}
	if _, err := f.publish.PrepareMerge(ctx, pubUser, f.change); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("prepare merge: %v", err)
	}
	f.proposeAdding(t, pubAgent, "Refs: https://example.com/1")
	if _, err := f.publish.PrepareEdit(ctx, pubUser, f.change); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("prepare edit: %v", err)
	}
	if len(f.hub.writesOf()) != 0 {
		t.Fatalf("GitHub got %s", f.hub.opsOf())
	}
	// Out: closed with the pull request open, and started again on the new base.
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatalf("close: %v", err)
	}
	f.git.setBranch("release", f.git.oid("main"))
	c, _, err := f.sync.StartFromPR(ctx, pubUser, review.OpenPR{NodeID: "PR_1", Number: 1, Title: "again", Head: "feat/x", Base: "release", ByViewer: true})
	if err != nil {
		t.Fatalf("start again: %v", err)
	}
	if c.BaseBranch != "release" || c.State != review.StatePublished || string(c.ID) == f.change {
		t.Errorf("started again = %+v", c)
	}
	if bm := f.baseMoved(t, string(c.ID)); bm != nil {
		t.Errorf("the change started on the new base says its base moved: %+v", bm)
	}
}

// The base put back on GitHub: the next sync finds nothing moved, and the screens open.
func TestBaseMovedBackIsAsBefore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	f.moveBase(1, "release")
	f.syncPR(t)
	if _, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); !errors.Is(err, review.ErrBaseMoved) {
		t.Fatalf("prepare respond: %v", err)
	}
	f.moveBase(1, "main")
	if res := f.syncPR(t); res.BaseMoved != nil {
		t.Fatalf("sync = %+v", res.BaseMoved)
	}
	if bm := f.baseMoved(t, f.change); bm != nil {
		t.Fatalf("summary's base moved = %+v", bm)
	}
	if err := f.review.Close(ctx, pubUser, f.change); !errors.Is(err, review.ErrPROpen) {
		t.Errorf("closed with the pull request open: %v", err)
	}
	f.approveRespond(t, false)
	if res := f.send(t); len(res.Responded) == 0 || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.rows(t))
	}
}

// The screens' store stage (the list of approvals) refuses the same way, before GitHub is
// asked.
func TestBaseMovedGates(t *testing.T) {
	t.Parallel()
	c := review.Change{Role: review.RoleMine, State: review.StatePublished, Turn: review.TurnUser, BaseBranch: "main"}
	open := prSeen{synced: true, state: review.PROpen, base: "main"}
	if err := prOpen(c, open); err != nil {
		t.Errorf("same base: %v", err)
	}
	open.base = ""
	if err := prOpen(c, open); err != nil {
		t.Errorf("a snapshot without a base: %v", err)
	}
	open.base = "release"
	if err := prOpen(c, open); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("base moved: %v", err)
	}
	for name, err := range map[string]error{
		"respond": respondGate(c, opsState{}, false, open),
		"merge":   mergeGate(c, open),
		"edit":    editGate(c, opsState{}, open),
	} {
		if !errors.Is(err, review.ErrBaseMoved) {
			t.Errorf("%s gate: %v", name, err)
		}
	}
}

// After the approval, and after the last sync, GitHub changed the base: the push, the
// reply, the resolve and the review request are not sent, and all are thrown away with why
// (not held: the change could not be closed). Then the change is closed.
func TestBaseMovedAfterApprovalRespondNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, fix := fixed(t)
	f.approveRespond(t, false)
	before, _ := f.remote.remoteOID("feat/x")
	f.moveBase(1, "release")
	res := f.send(t)
	if !strings.Contains(res.Stopped, "base が変わりました") || len(res.Responded) != 0 {
		t.Fatalf("send = %+v (%s)", res, f.rows(t))
	}
	if got, _ := f.remote.remoteOID("feat/x"); got != before || got == fix {
		t.Errorf("pushed: remote = %s (before %s, the fix %s)", got, before, fix)
	}
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("GitHub got %s", got)
	}
	f.allDiscardedForBase(t)
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded' AND approval_kind = 'respond_pr'`); n < 4 {
		t.Errorf("%d operations of the approval thrown away, want the push, the reply, the resolve and the request: %s", n, f.rows(t))
	}
	// A second send sends nothing either.
	if again := f.send(t); again.Sent != 0 || f.hub.opsOf() != "" {
		t.Errorf("a second send = %+v, GitHub got %s", again, f.hub.opsOf())
	}
	f.syncPR(t)
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// The same of a rewrite of the title and body.
func TestBaseMovedAfterApprovalEditNotSent(t *testing.T) {
	t.Parallel()
	f := editable(t)
	body := f.ghBody()
	f.proposeAdding(t, pubAgent, "Refs: https://example.com/1")
	f.approveEdit(t)
	f.moveBase(1, "release")
	if res := f.send(t); !strings.Contains(res.Stopped, "base が変わりました") {
		t.Fatalf("send = %+v (%s)", res, f.rows(t))
	}
	if f.updates() != 0 || f.ghBody() != body {
		t.Errorf("rewritten: %d updates, body %q", f.updates(), f.ghBody())
	}
	f.allDiscardedForBase(t)
	f.syncPR(t)
	if err := f.review.Close(context.Background(), pubUser, f.change); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// A rewrite GitHub has already is done, whatever the base is now: what reached is never
// thrown away.
func TestBaseMovedEditAlreadyThereIsDone(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "Refs: https://example.com/1")
	pv := f.approveEdit(t)
	f.setGH(f.ghTitle(), pv.AfterBody.String())
	f.moveBase(1, "release")
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'update_pr'`); got != "done" {
		t.Errorf("the rewrite GitHub has = %s (%s)", got, f.rows(t))
	}
	if f.updates() != 0 {
		t.Errorf("%d updates", f.updates())
	}
}

// The same of a review of another person's pull request: the base moved after the approval
// keeps the review from being sent, and before it keeps the screen from opening.
func TestBaseMovedTheirsReviewNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	w.moveBase(2, "release")
	if res := w.send(t); !strings.Contains(res.Stopped, "base が変わりました") {
		t.Fatalf("send = %+v (%s)", res, w.rows(t))
	}
	if ws := w.hub.reviewWrites(); len(ws) != 0 {
		t.Fatalf("GitHub got %+v", ws)
	}
	w.allDiscardedForBase(t)

	// Synced: the change says so, and the screen does not open.
	w.reopen(t)
	res, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.BaseMoved == nil || res.BaseMoved.To != "release" {
		t.Errorf("sync's base moved = %+v", res.BaseMoved)
	}
	if bm := w.baseMoved(t, id); bm == nil || bm.From != "main" || bm.To != "release" {
		t.Errorf("summary's base moved = %+v", bm)
	}
	if _, err := w.publish.PrepareReview(ctx, pubUser, id, false); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("prepare review: %v", err)
	}
	if err := w.review.Close(ctx, pubUser, id); err != nil {
		t.Errorf("close: %v", err)
	}
}

// A base GitHub's reading does not give is no base to compare with before the screen (the
// store's copy, to say it early), and never a reason to send: the send, which reads GitHub
// again, does not send to a pull request whose base it cannot name.
func TestBaseMovedUnreadBaseIsNotSent(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.moveBase(1, "")
	f.send(t)
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("GitHub got %s", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond_pr' AND state = 'done'`); n != 0 {
		t.Errorf("%d operations done: %s", n, f.rows(t))
	}
}
