//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// ReadOnly.ApprovalCandidates reads the rewrite's proposal and its unfinished operations
// by kind (openspec/changes/archive/2026-12-15-pr-edit tasks c.3): the proposal's writer and time, whether
// GitHub's copy moved since it was made, and edit_pr apart from the others.
func TestApprovalCandidatesReadsTheRewrite(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return fmtTime(now.Add(d)) }
	snap := func(id, title, body string, read int) string {
		return `INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + id + `',7,'PR_1','OPEN',0,'g','main',NULL,NULL,NULL,'[]',
  '{"state":"SUCCESS","items":[]}','[]','U','me',1,'` + at(-time.Minute) + `','` + at(-time.Minute) + `','');
UPDATE pr_snapshots SET title = '` + title + `', body = '` + body + `', text_read = ` + string(rune('0'+read)) + ` WHERE change_id = '` + id + `'`
	}
	seenT, seenB := review.TextDigest("T"), review.TextDigest("old")
	rawExec(t, c,
		// c1: a body proposal on the copy it was made on; a rewrite held, a publish pending.
		change+`('`+apC1+`','mine','main','feat/a','o','o','g','agent',1,'published','A','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		snap(apC1, "T", "old", 1),
		`INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at) VALUES
  ('`+apC1+`', NULL, 'new', NULL, '`+seenB+`', 'agent:mcp:x', '`+at(-time.Hour)+`', '`+at(-30*time.Minute)+`')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','`+apC1+`','a1','edit_pr',1,'update_pr','{}','d','user:tui','x','U','me','held','1','1'),
  ('o2','`+apC1+`','a2','respond_pr',1,'reply_thread','{}','d','user:tui','x','U','me','pending','2','2')`,
		// c2: the title proposed on a title GitHub changed since; the body on a copy not read.
		change+`('`+apC2+`','mine','main','feat/b','o','o','g','agent',1,'published','B','agent:cli','`+at(-2*time.Hour)+`','`+at(0)+`')`,
		snap(apC2, "moved", "old", 1),
		`INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at) VALUES
  ('`+apC2+`', 'T2', NULL, '`+seenT+`', NULL, 'agent:cli', '`+at(-time.Hour)+`', '`+at(-time.Hour)+`')`,
		change+`('`+apC3+`','mine','main','feat/c','o','o','g','agent',1,'published','C','agent:cli','`+at(-3*time.Hour)+`','`+at(0)+`')`,
		snap(apC3, "T", "old", 0),
		`INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at) VALUES
  ('`+apC3+`', NULL, 'new', NULL, '`+seenB+`', 'agent:cli', '`+at(-time.Hour)+`', '`+at(-time.Hour)+`')`,
	)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]review.ApprovalCandidate{}
	for _, ch := range got.Changes {
		by[ch.ID] = ch
	}
	a := by[apC1]
	if !a.HasEdit || a.EditBy != "agent:mcp:x" || a.EditAt.IsZero() || a.EditStaleTitle || a.EditStaleBody ||
		a.EditStuck != 1 || a.EditOnTheWay != 0 || a.OtherOnTheWay != 1 || a.OtherStuck != 0 {
		t.Errorf("c1 = %+v", a)
	}
	if b := by[apC2]; !b.HasEdit || !b.EditStaleTitle || b.EditStaleBody {
		t.Errorf("c2 = %+v", b)
	}
	if d := by[apC3]; !d.HasEdit || !d.EditStaleBody {
		t.Errorf("c3 (copy not read) = %+v", d)
	}
}
