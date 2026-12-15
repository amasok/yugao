//go:build !windows

package store

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The open changes of other people's pull requests as the cross-repo view reads them for
// screen 2 and 新しい push (cross-repo-first tasks 1.1), from a store written as a sandbox
// could: the title cut, the snapshot's head beside the change's, the newest first.
func TestCrossSummaryTheirsOpen(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	oidA, oidB := strings.Repeat("a", 40), strings.Repeat("b", 40)
	row := func(tail, state, n, title, head, updated string) []string {
		return []string{
			change + `('` + id(tail) + `','theirs','main','b` + tail + `','o','o','` + head + `','user',0,'` + state + `','` + title + `','agent:cli','x','` + updated + `')`,
			`UPDATE changes SET pr_number = ` + n + ` WHERE id = '` + id(tail) + `'`,
		}
	}
	snap := func(tail, n, state, head string) string {
		return `INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + id(tail) + `',` + n + `,'PR_1','` + state + `',0,'` + head + `','main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}','[]','U','me',1,'x','x','')`
	}
	long := strings.Repeat("あ", 300)
	var stmts []string
	stmts = append(stmts, row("T1", "open", "11", "Fix\x1b[31m parser", oidA, "2026-01-03T00:00:00Z")...)
	stmts = append(stmts, row("T2", "open", "12", long, oidA, "2026-01-02T00:00:00Z")...)
	stmts = append(stmts, row("T3", "closed", "13", "closed", oidA, "2026-01-04T00:00:00Z")...)
	stmts = append(stmts, row("T4", "open", "14", "no snapshot", oidA, "2026-01-01T00:00:00Z")...)
	stmts = append(stmts,
		snap("T1", "11", "OPEN", oidB), // GitHub has a newer head
		snap("T2", "12", "OPEN", oidA), // the same head
	)
	rawExec(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.TheirsOpen) != 3 {
		t.Fatalf("TheirsOpen = %+v", s.TheirsOpen)
	}
	want := []int64{11, 12, 14}
	for i, n := range want {
		if s.TheirsOpen[i].Number != n {
			t.Errorf("TheirsOpen[%d] = #%d, want #%d (newest first)", i, s.TheirsOpen[i].Number, n)
		}
	}
	t1, t2, t4 := s.TheirsOpen[0], s.TheirsOpen[1], s.TheirsOpen[2]
	if t1.ID != id("T1") || t1.Turn != "user" || t1.Head != oidA || t1.PRState != review.PROpen || t1.PRHead != oidB {
		t.Errorf("T1 = %+v", t1)
	}
	if !review.FetchNeeded(t1.PRState, t1.PRHead, t1.Head) || review.FetchNeeded(t2.PRState, t2.PRHead, t2.Head) {
		t.Errorf("FetchNeeded T1 = true, T2 = false wanted: %+v %+v", t1, t2)
	}
	if n := len([]rune(t2.Title)); n != maxCrossText {
		t.Errorf("T2's title is %d characters, want %d", n, maxCrossText)
	}
	if t4.PRState != "" || t4.PRHead != "" {
		t.Errorf("T4 without a snapshot = %+v", t4)
	}
}

// A number twice (the unique index dropped from a sandbox) keeps the newest in both
// Theirs and TheirsOpen.
func TestCrossSummaryTheirsSameNumber(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	row := func(tail, updated string) []string {
		return []string{
			change + `('` + id(tail) + `','theirs','main','b` + tail + `','o','o','o','user',0,'open','t','agent:cli','x','` + updated + `')`,
			`UPDATE changes SET pr_number = 7 WHERE id = '` + id(tail) + `'`,
		}
	}
	stmts := []string{`DROP INDEX changes_live_pr`}
	stmts = append(stmts, row("T1", "2026-01-01T00:00:00Z")...)
	stmts = append(stmts, row("T2", "2026-01-02T00:00:00Z")...)
	rawExec(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.TheirsOpen) != 1 || s.TheirsOpen[0].ID != id("T2") || s.Theirs[7] != id("T2") {
		t.Errorf("Theirs = %v, TheirsOpen = %+v, want the newest (T2) in both", s.Theirs, s.TheirsOpen)
	}
}
