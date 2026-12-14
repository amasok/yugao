//go:build !windows

package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// ReadOnly.ApprovalCandidates (openspec/changes/archive/2026-12-14-approval-list design.md 3 章, tasks.md a.4s).

const (
	apC1 = "chg_01J00000000000000000000AP1"
	apC2 = "chg_01J00000000000000000000AP2"
	apC3 = "chg_01J00000000000000000000AP3"
	apC4 = "chg_01J00000000000000000000AP4"
)

func TestApprovalCandidatesReadsTheLiveChanges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return fmtTime(now.Add(d)) }
	rawExec(t, c,
		`INSERT OR REPLACE INTO repo_meta (id, owner, name, remote, updated_at) VALUES (1, 'acme', 'api', 'origin', 'x')`,
		// c1: open, made an hour ago, no round open.
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','user',1,'open','A','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		// c2: published, made two hours ago but handed off a minute ago; its title empty.
		change+`('`+apC2+`','mine','main','feat/b','o','o','h2','user',1,'published','','agent:mcp:x','`+at(-2*time.Hour)+`','`+at(0)+`')`,
		`UPDATE changes SET body = 'first line
second line' WHERE id = '`+apC2+`'`,
		`INSERT INTO rounds (change_id, number, handed_off_at, handed_off_oid) VALUES ('`+apC2+`',1,'`+at(-time.Minute)+`','o')`,
		// c3: closed, never read.
		change+`('`+apC3+`','mine','main','feat/c','o','o','o','user',1,'closed','C','agent:cli','`+at(-3*time.Hour)+`','`+at(0)+`')`,
		// c4: another person's, open.
		change+`('`+apC4+`','theirs','main','feat/d','o','o','h4','user',0,'open','D','user:tui','`+at(-30*time.Minute)+`','`+at(0)+`')`,
		`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('`+apC2+`',7,'PR_1','OPEN',0,'g2','main',NULL,NULL,NULL,'[]',
  '{"state":"SUCCESS","items":[]}','[]','U','me',1,'`+at(-2*time.Minute)+`','`+at(-2*time.Minute)+`','')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','`+apC1+`','a1','publish_pr',1,'push_branch','{}','d','user:tui','x','U','me','pending','1','1'),
  ('o2','`+apC1+`','a1','publish_pr',2,'create_pr','{}','d','user:tui','x','U','me','held','1','1'),
  ('o3','`+apC2+`','a2','respond_pr',1,'push_branch','{}','d','user:tui','x','U','me','done','1','1'),
  ('o4','`+apC2+`','a2','respond_pr',2,'reply_thread','{}','d','user:tui','x','U','me','pending','1','1'),
  ('o5','`+apC2+`','a3','merge_pr',1,'merge_pr','{}','d','user:tui','x','U','me','failed','2','2')`,
	)
	before := sum(t, Path(c))
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	if got.Owner != "acme" || got.Name != "api" || got.More != 0 {
		t.Fatalf("got = %+v", got)
	}
	// The longest waiting first: c1 (an hour), c4 (half an hour), c2 (handed off a minute ago).
	ids := []string{}
	for _, ch := range got.Changes {
		ids = append(ids, ch.ID)
	}
	if strings.Join(ids, ",") != apC1+","+apC4+","+apC2 {
		t.Fatalf("order = %v", ids)
	}
	a, d, b := got.Changes[0], got.Changes[1], got.Changes[2]
	// c1: its first operation is pending and next: it blocks.
	if a.Role != "mine" || a.State != "open" || a.HeadOID != "h1" || a.Title != "A" || !a.Blocking || a.Unfinished != 2 ||
		a.ApprovalKind != "publish_pr" || a.OpsPending != 1 || a.OpsHeld != 1 || strings.Join(a.LatestStates, ",") != "pending,held" ||
		a.PRSynced || !a.HandedOffAt.IsZero() {
		t.Errorf("c1 = %+v", a)
	}
	if d.Role != "theirs" || d.HeadOID != "h4" || d.CreatedBy != "user:tui" {
		t.Errorf("c4 = %+v", d)
	}
	// c2: the latest approval is a3's failed merge; a2's pending reply is next in a2: blocks.
	if b.Title != "first line" || b.CreatedBy != "agent:mcp:x" || b.HandedOffAt.IsZero() || !b.PRSynced || b.PRState != "OPEN" ||
		b.PRHeadOID != "g2" || b.PRSyncedAt.IsZero() || b.ApprovalKind != "merge_pr" || b.OpsFailed != 1 || !b.Blocking ||
		b.Unfinished != 2 || strings.Join(b.LatestStates, ",") != "failed" {
		t.Errorf("c2 = %+v", b)
	}
	if sum(t, Path(c)) != before {
		t.Error("yugao.db changed")
	}
}

// Only held and failed operations do not block, and a done one before a pending one
// does not hide it.
func TestApprovalCandidatesBlocking(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	rawExec(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','user',1,'open','A','agent:cli','`+now+`','`+now+`')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','`+apC1+`','a1','publish_pr',1,'push_branch','{}','d','user:tui','x','U','me','held','1','1'),
  ('o2','`+apC1+`','a1','publish_pr',2,'create_pr','{}','d','user:tui','x','U','me','pending','1','1')`,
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
	if len(got.Changes) != 1 || got.Changes[0].Blocking || got.Changes[0].Unfinished != 2 {
		t.Errorf("got = %+v", got.Changes)
	}
}

// Beyond max, the rest are counted; a change id not of its form is ErrShape.
func TestApprovalCandidatesBoundsAndShape(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	rawExec(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h','user',1,'open','A','agent:cli','`+now+`','`+now+`')`,
		change+`('`+apC2+`','mine','main','feat/b','o','o','h','user',1,'open','B','agent:cli','`+now+`','`+now+`')`,
		change+`('`+apC4+`','theirs','main','feat/d','o','o','h','user',1,'open','D','agent:cli','`+now+`','`+now+`')`,
	)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.ApprovalCandidates(bg, 2)
	r.Close()
	if err != nil || len(got.Changes) != 2 || got.More != 1 {
		t.Fatalf("got = %+v, %v", got, err)
	}
	rawExec(t, c, `UPDATE changes SET id = 'not an id' WHERE id = '`+apC2+`'`)
	r, err = OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.ApprovalCandidates(bg, 200); !errors.Is(err, ErrShape) {
		t.Errorf("err = %v, want ErrShape", err)
	}
}

// A body of 1 MiB is not read whole: the title stands in, cut.
func TestApprovalCandidatesLongBody(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	rawExec(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h','user',1,'open','','agent:cli','`+now+`','`+now+`')`,
		`UPDATE changes SET body = printf('%.*c', 1048000, 'x') WHERE id = '`+apC1+`'`,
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
	if len(got.Changes) != 1 || len([]rune(got.Changes[0].Title)) > maxCrossText {
		t.Errorf("got = %d changes, title %d", len(got.Changes), len(got.Changes[0].Title))
	}
}
