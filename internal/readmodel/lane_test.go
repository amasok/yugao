package readmodel

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The list narrowed to a lane (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 5.2): the
// items of the lane exactly and the groups of it; the repositories' counts before.
func TestApprovalListInLane(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	item := func(id string, lane review.Lane) ApprovalItem {
		return ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: id, Kind: ScreenRespond, Summary: "s",
			CreatedBy: "agent:cli", CreatedAt: now, Lane: lane})
	}
	items := []ApprovalItem{item("chg_a", "prj-a"), item("chg_b", "prj-b"), item("chg_c", ""), item("chg_d", "PRJ-A"),
		item("chg_e", "-x")}
	if items[4].Lane != "" {
		t.Fatalf("a lane not of its form shown: %q", items[4].Lane)
	}
	g := func(id string, lane review.Lane) ApprovalGroupSummary {
		s, ok := ApprovalGroupSummaryOf(ApprovalGroupIn{Scope: "acme/api", ID: id, CreatedBy: "agent:cli", CreatedAt: now,
			States: []review.GroupItemState{review.GroupWaiting}, Lane: lane})
		if !ok {
			t.Fatalf("group %s not listed", id)
		}
		return s
	}
	groups := []ApprovalGroupSummary{g("grp_aaaaaaaaaaaaaaaaaaaa", "prj-a"), g("grp_bbbbbbbbbbbbbbbbbbbb", "prj-b")}
	repos := []ApprovalListRepo{{Scope: "acme/api", Status: CrossOK, Approvals: 5}}

	l := ApprovalListInLane(2, "prj-a", StatusRepo, now, "", items, repos, 0, groups, 0)
	if len(l.Approvals) != 1 || l.Approvals[0].ChangeID != "chg_a" || l.Approvals[0].Lane != "prj-a" {
		t.Errorf("items = %+v", l.Approvals)
	}
	if len(l.Groups) != 1 || l.Groups[0].Lane != "prj-a" {
		t.Errorf("groups = %+v", l.Groups)
	}
	if l.Repos[0].Approvals != 5 {
		t.Errorf("repo's approvals = %d, want the count before", l.Repos[0].Approvals)
	}
	all := ApprovalListInLane(2, "", StatusRepo, now, "", items, repos, 0, groups, 0)
	if len(all.Approvals) != 5 || len(all.Groups) != 2 {
		t.Errorf("not narrowed: %d items, %d groups", len(all.Approvals), len(all.Groups))
	}
}
