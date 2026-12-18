package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The group a confirmation screen waits in, for the TUI's band (#213, design-ui.md 1.4):
// its screen's item waiting, then changed once its contents change; none once excluded,
// nor for a screen of another kind; the rationale in its visible form.
func TestGroupsScreenGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "req-7")
	g := f.groups()
	sg, err := g.ScreenGroup(ctx, f.change, readmodel.ScreenEdit)
	if err != nil || sg == nil {
		t.Fatalf("screen group = %+v, %v", sg, err)
	}
	if sg.ID != out.GroupID || sg.Label != "req-7" || sg.State != string(review.GroupWaiting) ||
		sg.Rationale != "why⟨U+202E⟩" || len(sg.Items) != 1 {
		t.Errorf("screen group = %+v", sg)
	}
	if sg, err := g.ScreenGroup(ctx, f.change, readmodel.ScreenMerge); err != nil || sg != nil {
		t.Errorf("another kind: %+v, %v", sg, err)
	}
	if sg, err := g.ScreenGroup(ctx, f.change, "nope"); err != nil || sg != nil {
		t.Errorf("a kind not of the groups: %+v, %v", sg, err)
	}
	f.propose(t, pubAgent, ptr("newer title"), nil)
	if sg, _ := g.ScreenGroup(ctx, f.change, readmodel.ScreenEdit); sg == nil || sg.State != string(review.GroupChanged) {
		t.Errorf("changed: %+v", sg)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	// Excluded, the screen waits in no group (design-ui.md 4.2, as approval show): it is
	// approved alone.
	if sg, err := g.ScreenGroup(ctx, f.change, readmodel.ScreenEdit); err != nil || sg != nil {
		t.Errorf("excluded: %+v, %v", sg, err)
	}
}

// ListedGroups are the list's groups with their items' states, as approval list judges
// them (the dashboard's, design-ui.md 1.1).
func TestListedGroups(t *testing.T) {
	t.Parallel()
	cands := review.ApprovalCandidates{Groups: []review.ApprovalGroupCandidate{{ID: "grp_abcdefghijklmnopqrst",
		CreatedBy: "agent:mcp:claude", Reason: "一行目\n二行目", Items: []review.ApprovalGroupItemCandidate{
			{N: 1, ChangeID: "chg_a", Kind: readmodel.ScreenEdit, Label: "req-7", HeadOID: "h1", ChangeHeadOID: "h1",
				ChangeState: string(review.StatePublished), ChangeRole: string(review.RoleMine)},
			{N: 2, ChangeID: "chg_b", Kind: readmodel.ScreenEdit, HeadOID: "h1", ChangeHeadOID: "h2",
				ChangeState: string(review.StatePublished), ChangeRole: string(review.RoleMine)},
			{N: 3, ChangeID: "chg_c", Kind: readmodel.ScreenEdit, Excluded: true},
		}}, {ID: "grp_bbcdefghijklmnopqrst", CreatedBy: "user:tui", Items: []review.ApprovalGroupItemCandidate{
		{N: 1, ChangeID: "chg_d", Kind: readmodel.ScreenEdit, HeadOID: "h", ChangeHeadOID: "h",
			ChangeState: string(review.StatePublished), ChangeRole: string(review.RoleMine)}}}}}
	gs, err := ListedGroups("acme/app", cands)
	if err != nil || len(gs) != 1 {
		t.Fatalf("groups = %+v, %v", gs, err)
	}
	g := gs[0]
	if g.Summary.Scope != "acme/app" || g.Summary.ReasonLine != "一行目" || g.Summary.Waiting != 1 || g.Summary.Excluded != 1 {
		t.Errorf("summary = %+v", g.Summary)
	}
	var states []string
	for _, it := range g.Items {
		states = append(states, it.State)
	}
	if len(states) != 3 || states[0] != "waiting" || states[1] != "changed" || states[2] != "excluded" || g.Items[0].Group != "req-7" {
		t.Errorf("items = %+v", g.Items)
	}
}
