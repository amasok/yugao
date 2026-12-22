package readmodel

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// A merged change is a row for a day after the open ones, and what its cleanup left is one
// more row, the last, for as long as it is there (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 5 章).
func TestDashRowsMerged(t *testing.T) {
	t.Parallel()
	now := time.Now()
	row := func(id string, at time.Time, gone bool, state review.CleanupState) MergedRow {
		return MergedRowOf("api", review.CrossMerged{
			CrossChange: review.CrossChange{ID: id, State: "closed", PRNumber: 3, UpdatedAt: at}, MergedAt: at,
			Steps: []review.CleanupRow{{ChangeID: review.ChangeID(id), ApprovalID: "apr_1", Step: review.CleanupWorktree, State: state, Reason: review.KeptDirty}},
		}, map[review.CleanupStep]bool{review.CleanupWorktree: gone})
	}
	kept := row("chg_1", now.Add(-time.Hour), false, review.CleanupKept)
	if !kept.Recent(now) || len(kept.Left(now)) != 1 {
		t.Fatalf("kept = %+v", kept)
	}
	if old := row("chg_1", now.Add(-review.MergedShown), false, review.CleanupKept); old.Recent(now) || len(old.Left(now)) != 1 {
		t.Errorf("a day later: %+v", old)
	}
	if gone := row("chg_1", now, true, review.CleanupKept); len(gone.Left(now)) != 0 {
		t.Errorf("gone by hand: %+v", gone)
	}

	open := CrossRowOf("api", review.CrossChange{ID: "chg_0", State: "published", Turn: "user", PRNumber: 2, UpdatedAt: now.Add(-48 * time.Hour)})
	cr := CrossRepo{Name: "api", Status: CrossOK, Rows: []CrossRow{open}, Merged: []MergedRow{kept}}
	for _, alt := range []bool{false, true} {
		rows := DashRows([]CrossRepo{cr}, nil, nil, nil)[DashMine]
		SortDash(rows, DashMine, alt)
		if len(rows) != 3 || rows[0].Closed || !rows[1].Closed || rows[1].Kind == DashLeft || rows[2].Kind != DashLeft {
			t.Fatalf("alt %v: %+v", alt, rows)
		}
		if rows[1].ID() == rows[2].ID() {
			t.Errorf("both rows are %q", rows[1].ID())
		}
	}
}

// The store's words that are none of the steps', states' or reasons' are not shown.
func TestMergedRowOfChecks(t *testing.T) {
	t.Parallel()
	m := MergedRowOf("api", review.CrossMerged{
		CrossChange: review.CrossChange{ID: "chg_1"}, GHBranch: "\x1b[2Jfailed",
		Steps: []review.CleanupRow{{ChangeID: "chg_1", ApprovalID: "apr_1", Step: "rm", State: review.CleanupKept, Reason: "x"}},
	}, nil)
	if m.GHBranch != "" || len(m.Steps) != 0 || strings.Contains(string(m.State), "\x1b") {
		t.Errorf("row = %+v", m)
	}
}
