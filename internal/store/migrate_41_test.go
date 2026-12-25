package store

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

const opIn41 = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled) VALUES `

// Migration 41 (#368, openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.2): outbox made again
// with the state waiting and request_ref, and outbox_layers. Every row and column stays as it
// was written (the bytes of the payloads, the fingerprints and the signatures among them),
// and so do the indexes and the other rules.
func TestMigration41KeepsOutbox(t *testing.T) {
	t.Parallel()
	if len(migrations) < 41 {
		t.Fatalf("%d migrations", len(migrations))
	}
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(40, path)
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
	// One of every approval's kind and of every state, with what each column may hold.
	for _, row := range []string{
		`('op_1','` + chg1 + `','apv_1','publish_pr',1,'push_branch',NULL,'{"a":"\u003cb\u003e 前"}','d1','user:tui','t1','U','me','done',1,'mk',2,'t2','{"number":3}','s1','t3','t4',1)`,
		`('op_2','` + chg1 + `','apv_1','publish_pr',2,'create_pr',NULL,'{"b":2}','d2','user:tui','t1','U','me','done',0,'mk2',0,NULL,NULL,'s2','t3','t4',1)`,
		`('op_3','` + chg1 + `','apv_1','publish_pr',3,'request_reviews',NULL,'{}','d3','user:tui','t1','U','me','discarded',0,NULL,0,NULL,NULL,'s3','t3','t4',0)`,
		`('op_4','` + chg1 + `','apv_2','merge_pr',1,'merge_pr',NULL,'{"number":3,"cleanup":{"gh_branch":true}}','d4','user:web','t1','U','me','done',0,NULL,0,NULL,NULL,'s4','t3','t4',0)`,
		`('op_5','` + chg1 + `','apv_2','merge_pr',2,'delete_branch',NULL,'{}','d5','user:web','t1','U','me','failed',0,NULL,5,NULL,'{"message":"no"}','s5','t3','t4',0)`,
		`('op_6','` + chg2 + `','apv_3','respond_pr',2,'reply_thread','th_1','{}','d6','user:tui','t1','U','me','held',0,NULL,1,NULL,NULL,'s6','t3','t4',0)`,
		`('op_7','` + chg2 + `','apv_4','review_pr',1,'submit_review',NULL,'{}','d7','user:tui','t1','U','me','pending',0,NULL,0,NULL,NULL,'s7','t3','t4',0)`,
		`('op_8','` + chg2 + `','apv_5','edit_pr',1,'update_pr',NULL,'{"after_body":"a\nb"}','d8','user:tui','t1','U','me','sending',1,NULL,1,'t2',NULL,'','t3','t4',0)`,
		`('op_9','` + chg2 + `','apv_6','artifact_pr',1,'put_artifact',NULL,'{"after_body":"# 結果"}','d9','user:tui','t1','U','me','pending',0,NULL,0,NULL,NULL,'s9','t3','t4',0)`,
	} {
		if _, err := s.db.Exec(opIn41 + row); err != nil {
			t.Fatalf("%v\n%s", err, row)
		}
	}
	const cols = `id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled`
	queries := []string{`SELECT ` + cols + ` FROM outbox ORDER BY id`,
		`SELECT hex(payload) || '/' || hex(digest) || '/' || hex(signature) || '/' || typeof(payload) AS bytes FROM outbox ORDER BY id`,
		`SELECT name, replace(sql, '"', '') AS sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'outbox' AND sql IS NOT NULL ORDER BY name`,
		`SELECT name, sql FROM sqlite_master WHERE name NOT LIKE 'outbox%' AND tbl_name NOT LIKE 'outbox%' ORDER BY name`}
	signed := func() (out []string) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			ops, err := tx.ops(`ORDER BY id`)
			for _, o := range ops {
				out = append(out, string(outbox.SignedMessage(o))+o.Signature+o.Digest+string(o.State))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	msgs := signed()
	if strings.Count(before[0], "\n") != 9 || len(msgs) != 9 || strings.Count(before[2], "\n") != 3 {
		t.Fatalf("the store before has not what is to be kept:\n%s\n%s", before[0], before[2])
	}
	s.Close()

	if s, err = openAt(41, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != 41 {
		t.Fatalf("user_version = %d", v)
	}
	for i, q := range queries {
		if got := rowsDump(t, s, q); got != before[i] {
			t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
		}
	}
	if got := signed(); !slices.Equal(got, msgs) {
		t.Errorf("the operations read otherwise:\n%q\nwere\n%q", got, msgs)
	}
	if got := rowsDump(t, s, `SELECT (SELECT count(*) FROM outbox WHERE request_ref IS NOT NULL) AS r, (SELECT count(*) FROM outbox_layers) AS l`); got != "r=0|l=0|\n" {
		t.Errorf("new values: %q", got)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM pragma_foreign_key_check`); got != "n=0|\n" {
		t.Errorf("foreign keys: %q", got)
	}
	if _, err := s.db.Exec(`UPDATE outbox SET state = 'waiting', request_ref = '0a1b2c3d-0000-4000-8000-000000000001' WHERE id = 'op_4'`); err != nil {
		t.Errorf("waiting: %v", err)
	}
	for name, q := range map[string]string{
		"a state not known":             `UPDATE outbox SET state = 'gone' WHERE id = 'op_1'`,
		"a reference too long":          `UPDATE outbox SET request_ref = '` + strings.Repeat("a", 65) + `' WHERE id = 'op_1'`,
		"an empty reference":            `UPDATE outbox SET request_ref = '' WHERE id = 'op_1'`,
		"an approver not known":         `UPDATE outbox SET approved_by = 'agent:cli' WHERE id = 'op_1'`,
		"an artifact by the browser":    `UPDATE outbox SET approved_by = 'user:web' WHERE id = 'op_9'`,
		"a kind of another approval":    `UPDATE outbox SET kind = 'merge_pr' WHERE id = 'op_1'`,
		"a second operation of one seq": `UPDATE outbox SET seq = 1 WHERE id = 'op_2'`,
		"a layer of no change":          `INSERT INTO outbox_layers VALUES ('op_4', 'chg_none', 1)`,
		"a layer out of its place":      `INSERT INTO outbox_layers VALUES ('op_4', '` + chg1 + `', 0)`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// A row the new table refuses, or a table in the way, leaves the store at 40 as it was.
func TestMigration41FailsKeepsStore(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]string{
		"a row it refuses":       `PRAGMA ignore_check_constraints = ON; UPDATE outbox SET state = 'nonsense'; PRAGMA ignore_check_constraints = OFF`,
		"outbox_v10 is there":    `CREATE TABLE outbox_v10 (x)`,
		"outbox_layers is there": `CREATE TABLE outbox_layers (x)`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "s.db")
			s, err := openAt(40, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{opIn41 + `('op_1','` + chg1 + `','apv_1','merge_pr',1,'merge_pr',NULL,'{}','d','user:tui','t','U','me','done',0,NULL,0,NULL,NULL,'s','t','t',0)`, spoil} {
				if _, err := s.db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			queries := []string{`SELECT * FROM outbox`, `SELECT name, sql FROM sqlite_master ORDER BY name`}
			before := []string{rowsDump(t, s, queries[0]), rowsDump(t, s, queries[1])}
			s.Close()
			if s, err = openAt(41, path); err == nil {
				s.Close()
				t.Fatal("the migration passed")
			}
			if s, err = openAt(40, path); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			for i, q := range queries {
				if got := rowsDump(t, s, q); got != before[i] || userVersion(t, s) != 40 {
					t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
				}
			}
		})
	}
}

// stackOp is an approved merge of the changes chg1 (the bottom) and chg2.
func stackOp(t *testing.T) outbox.Op {
	t.Helper()
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: chg2, ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Merge: outbox.MergePayload{Owner: "Octo", Name: "Hello", Number: 2, PRNodeID: "PR_2", Branch: "feat/b", HeadOID: strings.Repeat("b", 40),
			BaseBranch: "main", BaseRepo: "Octo/Hello", Method: outbox.MethodSquash, Stack: 40, Layers: []outbox.MergeLayer{
				{Number: 1, PRNodeID: "PR_1", Branch: "feat/a", HeadOID: strings.Repeat("a", 40), ChangeID: chg1},
				{Number: 2, PRNodeID: "PR_2", Branch: "feat/b", HeadOID: strings.Repeat("b", 40), ChangeID: chg2}}}})
	if err != nil {
		t.Fatal(err)
	}
	ops[0].Signature = "sig"
	return ops[0]
}

func opsOf(t *testing.T, s *Store, id string) []outbox.Op {
	t.Helper()
	var got []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.OpsOfChange(review.ChangeID(id))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

// The merge of a stack is read from every change it merges, with what GitHub gave for it,
// and from no other: rows its payload does not say bind no change to it.
func TestStackOpIsOfEveryLayer(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) (*Store, outbox.Op) {
		s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
		o := stackOp(t)
		if err := s.Update(ctx, func(tx *Tx) error {
			for id, branch := range map[string]string{chg1: "feat/a", chg2: "feat/b", chg3: "feat/c"} {
				if err := tx.InsertChange(sampleChange(id, branch)); err != nil {
					return err
				}
			}
			return tx.InsertOp(o)
		}); err != nil {
			t.Fatal(err)
		}
		return s, o
	}
	s, o := open(t)
	const ref = "0a1b2c3d-0000-4000-8000-000000000001"
	if err := s.Update(ctx, func(tx *Tx) error {
		x := o
		if err := x.Wait(ref, "", t0); err != nil {
			return err
		}
		return tx.UpdateOp(x)
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{chg1, chg2} {
		got := opsOf(t, s, id)
		if len(got) != 1 || got[0].ID != "op_1" || got[0].ChangeID != chg2 || got[0].State != outbox.Waiting || got[0].RequestRef != ref ||
			!outbox.LayersMatch(got[0]) || string(outbox.SignedMessage(got[0])) != string(outbox.SignedMessage(o)) {
			t.Errorf("of %s: %+v", id, got)
		}
	}
	if got := opsOf(t, s, chg3); len(got) != 0 {
		t.Errorf("of another change: %+v", got)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		got, err := tx.Op("op_1")
		if err != nil || got.RequestRef != ref || !outbox.LayersMatch(got) {
			t.Errorf("Op: %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		sql string
		of1 int // the operations chg1 is read to have
	}{
		"one more change": {`INSERT INTO outbox_layers VALUES ('op_1', '` + chg3 + `', 3)`, 0},
		"another change":  {`UPDATE outbox_layers SET change_id = '` + chg3 + `' WHERE position = 1`, 0},
		"a row gone":      {`DELETE FROM outbox_layers WHERE position = 2`, 0},
	} {
		s, _ := open(t)
		if _, err := s.db.Exec(tt.sql); err != nil {
			t.Fatal(err)
		}
		if got := opsOf(t, s, chg3); len(got) != 0 {
			t.Errorf("%s: bound to a change it is not of: %+v", name, got)
		}
		if got := opsOf(t, s, chg1); len(got) != tt.of1 {
			t.Errorf("%s: of the layer: %+v", name, got)
		}
		// Its own change keeps it, and sees it is not what was signed.
		if got := opsOf(t, s, chg2); len(got) != 1 || outbox.LayersMatch(got[0]) {
			t.Errorf("%s: of its own change: %+v", name, got)
		}
	}
	// A layer's row of an operation of one change is none either.
	one, o1 := open(t)
	o1.ID, o1.ApprovalID, o1.Merge = "op_2", "apv_2", &outbox.MergePayload{Number: 2}
	if err := one.Update(ctx, func(tx *Tx) error { return tx.InsertOp(o1) }); err != nil {
		t.Fatal(err)
	}
	if _, err := one.db.Exec(`INSERT INTO outbox_layers VALUES ('op_2', '` + chg3 + `', 1)`); err != nil {
		t.Fatal(err)
	}
	if got := opsOf(t, one, chg3); len(got) != 0 {
		t.Errorf("an operation of one change is another's: %+v", got)
	}
}
