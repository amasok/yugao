package store

import (
	"path/filepath"
	"reflect"
	"testing"
)

// Migration 17 (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 2 章) gives the drafts there
// memo 0 and keeps every other column; the column takes 0 and 1 only, and a reply's memo is
// read and written back.
func TestMigration17Memo(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 17 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:16])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, pr_number,
  pr_node_id, pr_url, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` +
			oid("b") + `', '` + oid("a") + `', 'user', 'published', '題', 1, 'PR_1', 'https://github.com/octocat/hello/pull/1',
  'agent:cli', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_1', 'line')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp_1', '` + chg1 + `', '` + th1 + `', '下書き', 'user:tui', 1, 'draft', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	before := rowsOf(t, s.db, `SELECT * FROM gh_replies ORDER BY id`)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := rowsOf(t, s.db, `SELECT * FROM gh_replies ORDER BY id`)
	if want := []string{before[0] + "|memo=0|accepted_at=NULL|request_id=NULL|version=1|head_oid=NULL"}; !reflect.DeepEqual(after, want) {
		t.Errorf("replies = %v, want %v", after, want)
	}
	if _, err := s.db.Exec(`UPDATE gh_replies SET memo = 2 WHERE id = 'rp_1'`); err == nil {
		t.Error("memo 2 was taken")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		r, ok, err := tx.Reply("rp_1")
		if err != nil || !ok || r.Memo || !r.Picked {
			t.Fatalf("reply = %+v, %v, %v", r, ok, err)
		}
		r.Memo, r.Picked = true, false
		return tx.UpdateReply(r)
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		r, _, err := tx.Reply("rp_1")
		if err != nil || !r.Memo || r.Picked {
			t.Errorf("reply after = %+v, %v", r, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
