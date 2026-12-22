package ghsync

import (
	"context"
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Who resolved a thread is read for a resolved one only, and only a login that is one
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4.3).
func TestImporterResolvedBy(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	thread := func(resolved bool, by string) fakegithub.Thread {
		return fakegithub.Thread{Path: "a.go", Line: 1, Resolved: resolved, ResolvedBy: by, Comments: []fakegithub.Comment{{Author: "rev", Body: "x"}}}
	}
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{thread(true, "octocat"), thread(true, ""), thread(false, "octocat"), thread(true, "a\x1b[2Jb"),
			thread(true, "github:me x")}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	var by []string
	for _, th := range got.Threads {
		by = append(by, th.ResolvedBy)
	}
	if s := fmt.Sprintf("%q", by); s != `["octocat" "" "" "" ""]` {
		t.Errorf("resolved by %s", s)
	}
}

// The checks that succeeded are counted, past the most named too; a neutral or skipped one
// is neither.
func TestImporterCountsThePassedChecks(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.ChecksState = "FAILURE"
		r.Checks = []fakegithub.Check{
			{Name: "lint", Status: "COMPLETED", Conclusion: "FAILURE"},
			{Name: "test", Status: "COMPLETED", Conclusion: "SUCCESS"},
			{Name: "docs", Status: "COMPLETED", Conclusion: "SKIPPED"},
			{Name: "info", Status: "COMPLETED", Conclusion: "NEUTRAL"},
			{Name: "e2e", Status: "IN_PROGRESS"},
			{Context: "ci/ok", State: "SUCCESS"}, {Context: "ci/wait", State: "PENDING"},
		}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Snapshot.Checks; c.Passed != 2 || len(c.Items) != 3 {
		t.Errorf("checks = %+v", c)
	}
}
