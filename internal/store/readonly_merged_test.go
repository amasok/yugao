//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The dashboard's merged changes (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5 章).

const cleanupRow = `INSERT INTO merge_cleanups (change_id, approval_id, step, state, reason, updated_at) VALUES `

func mergedChange(id string, n int, at time.Time) []string {
	ts := fmtTime(at)
	return []string{
		change + fmt.Sprintf(`('%s','mine','main','feat/x','o','o','o','user',1,'closed','題 %d','agent:cli','%s','%s')`, id, n, ts, ts),
		fmt.Sprintf(`UPDATE changes SET pr_number = %d WHERE id = '%s'`, n, id),
		fmt.Sprintf(`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('%s',%d,'PR_%d','MERGED',0,'o','main',NULL,NULL,NULL,'[]','{}','[]','U','me',1,'%s','%s','')`, id, n, n, ts, ts),
	}
}

func outboxRow(id, change, approval, kind, state, payload string, at time.Time) string {
	return fmt.Sprintf(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('%s','%s','%s','merge_pr',%d,'%s','%s','d','user:tui','x','U','me','%s','%s','%s')`,
		id, change, approval, len(id), kind, payload, state, fmtTime(at), fmtTime(at))
}

func mergedID(n int) string { return fmt.Sprintf("chg_01J0000000000000000%07d", n) }

const mergedPayload = `{"owner":"o","name":"r","number":1,"branch":"feat/x","base_branch":"main","cleanup":{"worktree":{"path":"/src/feat-x","branch":"feat/x"},"branch":"feat/x"}}`

func TestCrossSummaryMerged(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC().Truncate(time.Second)
	var stmts []string
	add := func(s ...string) { stmts = append(stmts, s...) }
	add(mergedChange(mergedID(1), 1, now)...)
	add(outboxRow("ob1", mergedID(1), "apr_1", "merge_pr", "done", mergedPayload, now.Add(-time.Hour)),
		outboxRow("ob22", mergedID(1), "apr_1", "delete_branch", "failed", "{}", now),
		cleanupRow+`('`+mergedID(1)+`','apr_1','worktree','kept','dirty','x')`)
	// Closed with its pull request not merged, and another person's merged: neither.
	add(mergedChange(mergedID(2), 2, now)...)
	add(`UPDATE pr_snapshots SET state = 'CLOSED' WHERE change_id = '` + mergedID(2) + `'`)
	add(mergedChange(mergedID(3), 3, now)...)
	add(`UPDATE changes SET role = 'theirs' WHERE id = '` + mergedID(3) + `'`)
	rawExec(t, c, stmts...)
	s := attackSummary(t, c)
	if len(s.Merged) != 1 {
		t.Fatalf("merged = %+v", s.Merged)
	}
	m := s.Merged[0]
	if m.ID != mergedID(1) || m.PRNumber != 1 || !m.MergedAt.Equal(now.Add(-time.Hour)) || m.GHBranch != "failed" || len(m.Steps) != 1 ||
		m.Steps[0].Reason != review.KeptDirty || m.Named != (review.MergedNames{Worktree: "/src/feat-x", Branch: "feat/x"}) {
		t.Errorf("merged = %+v", m)
	}
}

// One left long ago is read past the newest; those with nothing left are not.
func TestCrossSummaryMergedOlderLeft(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	var stmts []string
	n := review.MaxCrossMerged + 3
	for i := 1; i <= n; i++ {
		stmts = append(stmts, mergedChange(mergedID(i), i, now.Add(time.Duration(i-n)*time.Hour))...)
	}
	stmts = append(stmts, cleanupRow+`('`+mergedID(1)+`','apr_1','worktree','kept','dirty','x'), ('`+mergedID(2)+`','apr_1','worktree','done',NULL,'x'),
  ('`+mergedID(3)+`','apr_1','base','kept','base_dirty','x')`)
	rawExec(t, c, stmts...)
	s := attackSummary(t, c)
	if len(s.Merged) != review.MaxCrossMerged+1 || s.Merged[0].ID != mergedID(n) || s.Merged[review.MaxCrossMerged].ID != mergedID(1) {
		t.Errorf("%d merged, first %s", len(s.Merged), s.Merged[0].ID)
	}
}

// A payload that does not read, is too large, names a path no approval may, or is of
// another approval than the steps names nothing.
func TestCrossSummaryMergedPayloads(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ payload, approval string }{
		"broken":           {`{"cleanup":`, "apr_1"},
		"too large":        {strings.Replace(mergedPayload, `"number":1`, `"number":1,"x":"`+strings.Repeat("a", 65536)+`"`, 1), "apr_1"},
		"a relative path":  {strings.Replace(mergedPayload, "/src/feat-x", "../x", 1), "apr_1"},
		"another approval": {mergedPayload, "apr_2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := gitDir(t, true)
			now := time.Now().UTC()
			rawExec(t, c, append(mergedChange(mergedID(1), 1, now), outboxRow("ob1", mergedID(1), "apr_1", "merge_pr", "done", tc.payload, now),
				cleanupRow+`('`+mergedID(1)+`','`+tc.approval+`','worktree','kept','dirty','x')`)...)
			s := attackSummary(t, c)
			if len(s.Merged) != 1 || s.Merged[0].Named != (review.MergedNames{}) {
				t.Errorf("merged = %+v", s.Merged)
			}
		})
	}
}
