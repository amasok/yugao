package app

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The fixes linked after a plan was accepted (openspec/changes/archive/2026-12-22-review-layout design-thread.md
// 4.3 and 8 章 段 7).

// planOn has the agent put plan on f's thread and, with accept, the user accept it.
func (f *refFix) planOn(t *testing.T, plan string, accept bool) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.review.DraftReplyFor(ctx, pubAgent, string(f.th.ID), "", plan, ""); err != nil {
		t.Fatal(err)
	}
	if !accept {
		return
	}
	p := f.thread(t, string(f.th.ID)).Plan
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", string(f.th.ID), p.Version); err != nil {
		t.Fatal(err)
	}
}

func oidsOf(fcs []readmodel.FixCommit) string {
	s := ""
	for _, f := range fcs {
		s += f.OID + ":" + f.Subject.String() + " "
	}
	return s
}

// Only the fixes linked after accepted_at are the plan's, by the trailer and by
// mark_addressed, in every reading (thread show, list_threads, list_drafts, the overview); the
// thread's fix_commits have them all. A plan waiting has none, and neither has one put after
// the accepted one was thrown away.
func TestPlanFixes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	id := string(f.th.ID)
	before := f.fix("fix: before", id)
	f.refresh(t)
	f.planOn(t, "期限のないものを最後に", false)
	waiting := f.fix("fix: while waiting", id)
	f.refresh(t)
	if p := f.thread(t, id).Plan; p == nil || len(p.Fixes) != 0 {
		t.Fatalf("a waiting plan's fixes: %+v", p)
	}
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); err != nil {
		t.Fatal(err)
	}
	trailer := f.fix("fix: after", id)
	f.refresh(t)
	explicit := f.fix("fix: explicit")
	if _, err := f.review.MarkAddressed(ctx, pubAgent, id, []string{explicit}, ""); err != nil {
		t.Fatal(err)
	}
	want := trailer + ":fix: after " + explicit + ":fix: explicit "
	all := before + ":fix: before " + waiting + ":fix: while waiting " + want
	check := func(what string, th readmodel.Thread, want, all string) {
		t.Helper()
		if th.Plan == nil || oidsOf(th.Plan.Fixes) != want {
			t.Errorf("%s: the plan's fixes = %+v, want %s", what, th.Plan, want)
		}
		if got := oidsOf(th.FixCommits); got != all {
			t.Errorf("%s: fix commits = %s, want %s", what, got, all)
		}
		if got := oidsOf(th.OtherFixes()); got+want != all {
			t.Errorf("%s: the other fixes = %s", what, got)
		}
	}
	for _, by := range []actor.Actor{pubUser, pubAgent} {
		th, err := f.query.Thread(ctx, by, id)
		if err != nil {
			t.Fatal(err)
		}
		check("thread", th, want, all)
		ths, err := f.query.Threads(ctx, by, string(f.c.ID), ThreadFilter{State: "all"})
		if err != nil || len(ths) != 1 {
			t.Fatalf("threads = %+v %v", ths, err)
		}
		check("threads", ths[0], want, all)
		ds, err := f.query.Drafts(ctx, by, string(f.c.ID))
		if err != nil || len(ds.Drafts) != 1 {
			t.Fatalf("drafts = %+v %v", ds, err)
		}
		if d := ds.Drafts[0]; oidsOf(d.Fixes) != want || d.AcceptedAt == nil || !d.AcceptedAt.Equal(*th.Plan.AcceptedAt) {
			t.Errorf("draft = %+v", d)
		}
	}
	ov, err := f.query.Overview(ctx, pubUser, string(f.c.ID))
	if err != nil || len(ov.Threads) != 1 {
		t.Fatalf("overview = %+v %v", ov, err)
	}
	if p := ov.Threads[0].Plan; p == nil || len(p.Fixes) != 2 || p.Fixes[0].OID != trailer || p.Fixes[1].OID != explicit {
		t.Errorf("the overview's plan = %+v", p)
	}

	// Thrown away and put again: the fixes are the thread's alone.
	if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, 1); err != nil {
		t.Fatal(err)
	}
	f.planOn(t, "別の案", true)
	check("the next plan", f.thread(t, id), "", all)
}

// A fix linked at the very time the plan was accepted is not after it.
func TestPlanFixesSameTime(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	id := string(f.th.ID)
	f.planOn(t, "案", false)
	f.clock.add(time.Second)
	f.clock.mu.Lock()
	f.clock.tick = 0
	f.clock.mu.Unlock()
	if _, err := acceptPlanV(f.review, context.Background(), pubUser, "", id, 1); err != nil {
		t.Fatal(err)
	}
	f.fix("fix: at once", id)
	f.refresh(t)
	if th := f.thread(t, id); len(th.Plan.Fixes) != 0 || len(th.FixCommits) != 1 {
		t.Errorf("fixes %+v of %+v", th.Plan.Fixes, th.FixCommits)
	}
}
