package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The entry points' side of rewriting a pull request (#166, openspec/changes/archive/2026-12-15-pr-edit tasks
// c.1〜c.3): get_review's pr and pr_edit, update_description's result, and the store's stage
// of the rewrite's screen shared by approval show and the list.

// get_review shows one's own pull request's title and body as copied (the body without the
// marker, counted) and the proposal; update_description's result has the proposal and what
// is next, and nothing once it is discarded.
func TestDetailAndDescribeShowTheProposal(t *testing.T) {
	t.Parallel()
	f := editable(t)
	ctx := context.Background()
	d, err := f.query.Detail(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil || !d.PR.External || d.PR.Body.String() != review.CanonBody(f.ghBody()) || d.PR.Markers != 1 || d.PREdit != nil {
		t.Fatalf("pr = %+v, pr_edit = %+v", d.PR, d.PREdit)
	}
	body := f.proposeAdding(t, pubAgent, "Refs: x")
	d, err = f.query.Detail(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if e := d.PREdit; e == nil || !e.SetBody || e.Body.String() != body || e.SetTitle || e.Author != "agent:cli" ||
		e.AuthorKind != "agent" || e.Stale {
		t.Fatalf("pr_edit = %+v", d.PREdit)
	}
	res, err := f.query.Describe(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if res.Edit == nil || res.NextAction == "" || !strings.Contains(res.NextAction, "E") {
		t.Fatalf("describe = %+v", res)
	}
	if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err != nil {
		t.Fatal(err)
	}
	if res, err = f.query.Describe(ctx, pubAgent, f.change); err != nil || res.Edit != nil || res.NextAction != "" {
		t.Fatalf("describe after discard = %+v, %v", res, err)
	}
}

// The store's stage of the rewrite's screen (design-ui.md 3・4 章): listed only with a
// proposal or a rewrite held or failed, every reason given.
func TestGatesOfTheRewrite(t *testing.T) {
	t.Parallel()
	synced := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	open := prSeen{synced: true, state: review.PROpen, headOID: "h", syncedAt: synced}
	c := review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, Turn: review.TurnAgent, HeadOID: "h"}
	stuck := func(kind outbox.ApprovalKind, st outbox.State) opsState {
		return opsStateOf([]outbox.Op{{ApprovalID: "apv_" + string(kind), ApprovalKind: kind, State: st}})
	}
	edit := func(gs []gate) *gate {
		for i := range gs {
			if gs[i].kind == readmodel.ScreenEdit {
				return &gs[i]
			}
		}
		return nil
	}
	if g := edit(gatesOf(c, opsState{}, open, editSeen{}, linkSeen{})); g != nil {
		t.Errorf("no proposal: %+v", g)
	}
	if g := edit(gatesOf(c, opsState{}, open, editSeen{has: true}, linkSeen{})); g == nil || g.err != nil || !g.asOf.Equal(synced) {
		t.Errorf("a proposal: %+v", g)
	}
	if g := edit(gatesOf(c, stuck(outbox.ApprovalEdit, outbox.Held), open, editSeen{}, linkSeen{})); g == nil || g.err != nil {
		t.Errorf("a rewrite held: %+v", g)
	}
	g := edit(gatesOf(c, stuck(outbox.ApprovalRespond, outbox.Pending), open, editSeen{has: true, staleBody: true, bodyCut: true}, linkSeen{}))
	var be *EditBlockedError
	if g == nil || !errors.As(g.err, &be) || len(be.Reasons) != 3 {
		t.Fatalf("blocked: %+v", g)
	}
	if g := edit(gatesOf(c, stuck(outbox.ApprovalEdit, outbox.Sending), open, editSeen{has: true}, linkSeen{})); g == nil ||
		!errors.As(g.err, &be) || !errors.Is(be.why[0], review.ErrEditSending) {
		t.Errorf("sending: %+v", g)
	}
	if g := edit(gatesOf(c, opsState{}, prSeen{synced: true, state: review.PRClosed}, editSeen{has: true}, linkSeen{})); g == nil ||
		!errors.Is(g.err, ErrPRNotOpen) {
		t.Errorf("closed: %+v", g)
	}
	// A rewrite held stops the screen to respond whatever "again" says (design.md 4.5).
	for _, g := range gatesOf(c, stuck(outbox.ApprovalEdit, outbox.Held), open, editSeen{}, linkSeen{}) {
		if g.kind == readmodel.ScreenRespond && !errors.Is(g.err, ErrUnfinished) && !errors.Is(g.err, ErrAgentTurnRespond) {
			t.Errorf("respond = %v", g.err)
		}
	}
}

// The list's counts make the same state: a rewrite held is "again" for the rewrite only,
// and an unfinished rewrite keeps the screen to respond closed (tasks c.3).
func TestCandidateOpsByKind(t *testing.T) {
	t.Parallel()
	s := candidateOps(review.ApprovalCandidate{EditStuck: 1, Unfinished: 1})
	if !againOf(s, outbox.ApprovalEdit) || againOf(s, outbox.ApprovalRespond) {
		t.Errorf("edit held: again edit %v, respond %v", againOf(s, outbox.ApprovalEdit), againOf(s, outbox.ApprovalRespond))
	}
	c := review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, Turn: review.TurnUser}
	if err := canRespond(c, s, true); !errors.Is(err, ErrUnfinished) {
		t.Errorf("respond with a rewrite held = %v", err)
	}
	s = candidateOps(review.ApprovalCandidate{OtherStuck: 2, Unfinished: 2})
	if againOf(s, outbox.ApprovalEdit) || !againOf(s, outbox.ApprovalRespond) {
		t.Error("other held")
	}
	if again, others, sending := editOps(s); again || !others || sending {
		t.Errorf("editOps = %v %v %v", again, others, sending)
	}
	s = candidateOps(review.ApprovalCandidate{EditOnTheWay: 1, Unfinished: 1, Blocking: true})
	if _, _, sending := editOps(s); !sending || !s.blocking || !s.unfinished() {
		t.Errorf("edit on the way = %+v", s)
	}
}

// The list shows a proposal on one's own published change whatever its turn, by the
// proposal's writer and time; version 1 hides it (design-ui.md 4 章).
func TestApprovalListShowsTheRewrite(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour)
	cd := review.ApprovalCandidate{ID: "chg_01J00000000000000000000AA1", Role: "mine", State: "published", Turn: "agent", Title: "T",
		CreatedBy: "agent:cli", CreatedAt: now.Add(-48 * time.Hour), PRSynced: true, PRState: review.PROpen, PRSyncedAt: now,
		HasEdit: true, EditBy: "agent:mcp:x", EditAt: at}
	l := NewApprovalList(readmodel.StatusRepo, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: review.ApprovalCandidates{Changes: []review.ApprovalCandidate{cd}}}}}}}, SystemClock{})
	got, err := l.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 2 || len(got.Approvals) != 1 {
		t.Fatalf("approvals = %+v", got.Approvals)
	}
	it := got.Approvals[0]
	if it.Kind != readmodel.ScreenEdit || !it.Opens || it.CreatedBy != "agent:mcp:x" || !it.CreatedAt.Equal(at) {
		t.Errorf("item = %+v", it)
	}
	v1, err := l.ListAt(context.Background(), "", 1, "")
	if err != nil || v1.SchemaVersion != 1 || len(v1.Approvals) != 0 || v1.Hidden != 1 {
		t.Errorf("v1 = %+v, %v", v1, err)
	}
	if _, err := l.ListAt(context.Background(), "", 3, ""); err == nil {
		t.Error("version 3 is read")
	}
	cd.EditStaleBody = true
	l = NewApprovalList(readmodel.StatusRepo, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: review.ApprovalCandidates{Changes: []review.ApprovalCandidate{cd}}}}}}}, SystemClock{})
	got, _ = l.List(context.Background(), "")
	if len(got.Approvals) != 1 || got.Approvals[0].Opens || got.Approvals[0].State != readmodel.ApprovalBlocked {
		t.Errorf("stale = %+v", got.Approvals)
	}
}
