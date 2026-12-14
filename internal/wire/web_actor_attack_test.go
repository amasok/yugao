package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// user:web (openspec/changes/archive/2026-12-07-web-approval design.md 2 章), through the real wiring: it opens
// every confirmation screen (Prepare*, with the reading of the head again and the sync
// inside) but its Approve* are refused until the passkey's check (a later stage); nothing
// reaches the outbox or GitHub, and the TUI's user approves the same preview as before.

const web = actor.UserWeb

func mutations(f *pubFixture) int {
	n := 0
	for _, q := range f.fake.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") {
			n++
		}
	}
	return n
}

func TestWebPreparesPublishButCannotApprove(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatalf("prepare as web: %v", err)
	}
	if want := f.prepare(t); pv.HeadOID != want.HeadOID || pv.BaseOID != want.BaseOID || pv.Title != want.Title || pv.Repo != want.Repo {
		t.Errorf("web's preview %+v differs from the TUI's %+v", pv, want)
	}
	before := mutations(f)
	if _, err := f.s.Publish.Approve(ctx, web, approveInput(pv)); !errors.Is(err, app.ErrWebApproveNeedsProof) {
		t.Fatalf("approve as web = %v", err)
	}
	if len(f.ops(t)) != 0 {
		t.Errorf("ops were stacked: %s", f.states(t))
	}
	f.send(t)
	if creates(f) != 0 || mutations(f) != before {
		t.Error("something reached GitHub")
	}
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed")
	}
	// The TUI's user approves the preview the browser's opened.
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(pv)); err != nil {
		t.Fatalf("tui approve: %v", err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Errorf("send = %+v", r)
	}
}

func TestWebPreparesMergeButCannotApprove(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	pv, err := f.s.Publish.PrepareMerge(ctx, web, f.change)
	if err != nil {
		t.Fatalf("prepare merge as web: %v", err)
	}
	if want := f.prepareMerge(t); pv.HeadOID != want.HeadOID || pv.Method != want.Method {
		t.Errorf("web's preview %+v differs from the TUI's %+v", pv, want)
	}
	n, m := len(f.ops(t)), mutations(f)
	if _, err := f.s.Publish.ApproveMerge(ctx, web, pv); !errors.Is(err, app.ErrWebApproveNeedsProof) {
		t.Fatalf("approve merge as web = %v", err)
	}
	if len(f.ops(t)) != n {
		t.Errorf("ops were stacked: %s", f.states(t))
	}
	f.send(t)
	if len(f.pulls.Merges()) != 0 || mutations(f) != m {
		t.Error("a merge reached GitHub")
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatalf("tui approve: %v", err)
	}
	if f.send(t); len(f.pulls.Merges()) != 1 {
		t.Errorf("merges = %d", len(f.pulls.Merges()))
	}
}

func TestWebPreparesRespondButCannotApprove(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	pv, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
	if err != nil {
		t.Fatalf("prepare respond as web: %v", err)
	}
	if want := f.prepareRespond(t); pv.LocalOID != want.LocalOID || len(pv.Replies) != len(want.Replies) || pv.Push != want.Push {
		t.Errorf("web's preview differs: %+v vs %+v", pv, want)
	}
	n, m := len(f.ops(t)), mutations(f)
	if _, err := f.s.Publish.ApproveRespond(ctx, web, pv); !errors.Is(err, app.ErrWebApproveNeedsProof) {
		t.Fatalf("approve respond as web = %v", err)
	}
	if len(f.ops(t)) != n {
		t.Errorf("ops were stacked: %s", f.states(t))
	}
	f.send(t)
	if mutations(f) != m || len(f.pulls.Writes()) != 0 {
		t.Errorf("writes reached GitHub: %s", writeOps(f.pulls.Writes()))
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatalf("tui approve: %v", err)
	}
	if f.send(t); len(f.pulls.Writes()) == 0 {
		t.Error("the TUI's approval sent nothing")
	}
}

func TestWebPreparesReviewButCannotApprove(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
	if err != nil {
		t.Fatalf("prepare review as web: %v", err)
	}
	if want := w.prepareReview(t, id); len(pv.Lines) != len(want.Lines) {
		t.Errorf("web's preview differs: %+v vs %+v", pv, want)
	}
	pv.Lines[0].Selected = true
	n := len(w.reviewOps(t, id))
	if _, err := w.s.Publish.ApproveReview(ctx, web, pv); !errors.Is(err, app.ErrWebApproveNeedsProof) {
		t.Fatalf("approve review as web = %v", err)
	}
	if len(w.reviewOps(t, id)) != n {
		t.Error("ops were stacked")
	}
	w.send(t)
	if len(w.pulls.ReviewWrites()) != 0 {
		t.Errorf("sent: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("tui approve: %v", err)
	}
	if w.send(t); len(w.pulls.ReviewWrites()) == 0 {
		t.Error("the TUI's approval sent nothing")
	}
}

// ReadForSend (the sync inside the confirmation screen) is allowed to user:web; the
// refused ones around it stay refused through the real wiring, and the refusals leave no
// trace (no sync, no GitHub query).
func TestWebReadForSendAndRefusedSyncs(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	if _, _, err := f.s.Sync.ReadForSend(ctx, user, review.ChangeID(f.change)); err != nil {
		t.Fatalf("ReadForSend as tui: %v", err)
	}
	if _, _, err := f.s.Sync.ReadForSend(ctx, web, review.ChangeID(f.change)); err != nil {
		t.Fatalf("ReadForSend as web: %v", err)
	}
	q := len(f.fake.Queries())
	if _, err := f.s.Sync.SyncPR(ctx, web, f.change, app.SyncOptions{Force: true}); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("SyncPR = %v", err)
	}
	if _, err := f.s.Review.Refresh(ctx, web, f.change); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("Refresh = %v", err)
	}
	if err := f.s.Publish.Retry(ctx, web, f.change); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("Retry = %v", err)
	}
	if err := f.s.Publish.Discard(ctx, web, f.change); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("Discard = %v", err)
	}
	if got := len(f.fake.Queries()); got != q {
		t.Errorf("%d GitHub queries by refused calls", got-q)
	}
	// Forged actors that look like the web's are no user at all.
	for _, a := range []actor.Actor{"user:web ", "User:Web", "user:web:x", "user:", "agent:user:web"} {
		if _, err := f.s.Publish.PrepareMerge(ctx, a, f.change); err == nil {
			t.Errorf("%q opened a screen", a)
		}
	}
}

// The agents and the TUI's user are as they were: an agent still cannot open a screen nor
// approve, the TUI approves and sends.
func TestWebLeavesAgentsAndTUI(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	for _, a := range []actor.Actor{agent, mcp} {
		if _, err := f.s.Publish.Prepare(ctx, a, f.change, false); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s prepared: %v", a, err)
		}
		if _, err := f.s.Publish.Approve(ctx, a, approveInput(p)); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s approved: %v", a, err)
		}
	}
	f.approve(t)
	if r := f.send(t); r.PRNumber != 1 {
		t.Errorf("send = %+v", r)
	}
}
