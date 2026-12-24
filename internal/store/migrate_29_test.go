package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 29 (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 7 章): outbox made again
// with delete_branch, events with merged, and merge_cleanups. Every row and column stays,
// the marks of the revocations and the indexes too, and a cursor kept before reads on.
func TestMigration29KeepsOutboxAndEvents(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 29 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:28])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	const opIn = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled) VALUES `
	for _, q := range []string{
		opIn + `('op_1','` + chg1 + `','apv_1','publish_pr',1,'push_branch',NULL,'{"a":1}','d1','user:tui','t1','U','me','done',1,'mk',2,'t2','{"number":3}','s1','t3','t4',1)`,
		opIn + `('op_2','` + chg1 + `','apv_2','merge_pr',1,'merge_pr',NULL,'{"b":2}','d2','user:web','t1','U','me','done',0,NULL,0,NULL,NULL,'s2','t3','t4',0)`,
		opIn + `('op_3','` + chg2 + `','apv_3','respond_pr',2,'reply_thread','th_1','{}','d3','user:tui','t1','U','me','held',0,NULL,1,NULL,NULL,'s3','t3','t4',0)`,
		`INSERT INTO events (at, kind, change_id, approval, count, by) VALUES ('2026-01-01T00:00:00Z','approval_sent','` + chg1 + `','merge_pr',1,'user')`,
		`INSERT INTO events (at, kind, change_id, message, by) VALUES ('2026-01-02T00:00:00Z','user_message','` + chg1 + `','` + msgA + `','user')`,
		`INSERT INTO events (at, kind, change_id, message, by) VALUES ('2026-01-03T00:00:00Z','plan_accepted','` + chg2 + `','` + msgA + `','user')`,
		`INSERT INTO events (at, kind, change_id, count, by) VALUES ('2026-01-04T00:00:00Z','thread_handed','` + chg2 + `',1,'user')`,
		`DELETE FROM events WHERE seq = 4`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	queries := []string{`SELECT * FROM outbox ORDER BY id`, `SELECT * FROM events ORDER BY seq`, `SELECT * FROM event_meta`,
		`SELECT seq FROM sqlite_sequence WHERE name = 'events'`,
		`SELECT name, replace(sql, '"', '') AS sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'outbox' AND sql IS NOT NULL ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	if !strings.Contains(before[4], "outbox_unsettled") || !strings.Contains(before[0], "revoke_settled=1") {
		t.Fatalf("the store before has not what is to be kept: %q %q", before[4], before[0])
	}
	s.Close()

	o.migs = all[:29]
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != 29 {
		t.Fatalf("user_version = %d", v)
	}
	for i, q := range queries {
		if got := rowsDump(t, s, q); got != before[i] {
			t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
		}
	}
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, by) VALUES ('x','merged','` + chg1 + `','user')`); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT max(seq) AS hi FROM events`); got != "hi=5|\n" {
		t.Errorf("next seq: %q", got)
	}
	if _, err := s.db.Exec(opIn + `('op_4','` + chg1 + `','apv_2','merge_pr',2,'delete_branch',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`); err != nil {
		t.Errorf("delete_branch of merge_pr: %v", err)
	}
	if _, err := s.db.Exec(opIn + `('op_5','` + chg1 + `','apv_3','respond_pr',3,'delete_branch',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`); err == nil {
		t.Error("delete_branch of respond_pr taken")
	}
	for _, bad := range []string{`'sweep','pending',NULL`, `'worktree','gone',NULL`, `'worktree','kept','/some/path'`} {
		if _, err := s.db.Exec(`INSERT INTO merge_cleanups (change_id, approval_id, step, state, reason, updated_at) VALUES ('` + chg1 + `','apv_2',` + bad + `,'t')`); err == nil {
			t.Errorf("merge_cleanups took %s", bad)
		}
	}
}

// A step is one process's: taken once until its lease ends, and ended only by its taker.
func TestCleanupTakenByOne(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	defer s.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	row := review.CleanupRow{ChangeID: chg1, ApprovalID: "apv_1", Step: review.CleanupWorktree, State: review.CleanupPending, UpdatedAt: now}
	take := func(owner string, at time.Time) (ok bool) {
		t.Helper()
		if err := s.Update(ctx, func(tx *Tx) (err error) {
			ok, err = tx.TakeCleanup(chg1, "apv_1", review.CleanupWorktree, owner, at, at.Add(review.CleanupLease))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	end := func(owner string, st review.CleanupState, why review.CleanupReason) (ok bool) {
		t.Helper()
		if err := s.Update(ctx, func(tx *Tx) (err error) {
			r := row
			r.State, r.Reason = st, why
			ok, err = tx.EndCleanup(r, owner)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		b := row
		b.Step = review.CleanupBranch
		if err := tx.PutCleanup(b); err != nil {
			return err
		}
		return tx.PutCleanup(row)
	}); err != nil {
		t.Fatal(err)
	}
	if !take("a", now) || take("b", now.Add(time.Minute)) {
		t.Fatal("not taken once")
	}
	if end("b", review.CleanupDone, "") {
		t.Error("ended by another")
	}
	if !take("b", now.Add(review.CleanupLease)) {
		t.Error("not taken past its lease")
	}
	if end("a", review.CleanupDone, "") {
		t.Error("ended by the one whose lease ended")
	}
	if !end("b", review.CleanupKept, review.KeptDirty) || take("a", now.Add(time.Hour)) {
		t.Error("kept, then taken again")
	}
	if err := s.View(ctx, func(tx *Tx) error {
		rs, err := tx.Cleanups(chg1)
		if err != nil {
			return err
		}
		if len(rs) != 2 || rs[0].Step != review.CleanupWorktree || rs[0].Reason != review.KeptDirty || rs[1].State != review.CleanupPending {
			t.Errorf("rows = %+v", rs)
		}
		todo, err := tx.CleanupsToDo()
		if err == nil && (len(todo) != 1 || todo[0].Step != review.CleanupBranch) {
			t.Errorf("to do = %+v", todo)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
