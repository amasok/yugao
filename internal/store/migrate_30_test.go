package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 30 (#278, openspec/changes/archive/2026-12-23-review-parity design.md 3.5): the drafts keep their
// rows and get no head; a head written comes back, and what is no oid is read as none.
func TestMigration30HeadOfADraft(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 30 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:29])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'C1', 'conversation')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at) VALUES ('rp_1', '` +
			chg1 + `', '` + th1 + `', '全体に良さそう', 'agent:cli', 0, 'draft', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	before := rowsOf(t, s.db, `SELECT * FROM gh_replies`)
	s.Close()

	o.migs = all // (writing a draft needs the columns of now)
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := rowsOf(t, s.db, `SELECT * FROM gh_replies`); len(after) != 1 || after[0] != before[0]+"|head_oid=NULL" {
		t.Fatalf("rows = %v, was %v", after, before)
	}
	read := func() review.GHReply {
		t.Helper()
		var r review.GHReply
		if err := s.View(ctx, func(tx *Tx) (err error) {
			r, _, err = tx.LiveReply(th1)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := read()
	if r.HeadOID != "" || r.Body != "全体に良さそう" {
		t.Errorf("an earlier draft = %+v", r)
	}
	r.HeadOID = oid("d")
	if err := s.Update(ctx, func(tx *Tx) error { return tx.UpdateReply(r) }); err != nil {
		t.Fatal(err)
	}
	if got := read().HeadOID; got != oid("d") {
		t.Errorf("head = %q", got)
	}
	for _, bad := range []string{`'deadbeef'`, `'` + strings.Repeat("Z", 40) + `'`, `12345678`, `x'00ff'`, `'` + strings.Repeat("a", 100000) + `'`, `''`} {
		if _, err := s.db.Exec(`UPDATE gh_replies SET head_oid = ` + bad); err != nil {
			t.Fatal(err)
		}
		if got := read().HeadOID; got != "" {
			t.Errorf("%.20s read as %.20q", bad, got)
		}
	}
	// A new draft is written with its head.
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.DeleteReply("rp_1"); err != nil {
			return err
		}
		r.ID, r.HeadOID = "rp_2", oid("e")
		return tx.InsertReply(r)
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.ID != "rp_2" || got.HeadOID != oid("e") {
		t.Errorf("inserted = %+v", got)
	}
}
