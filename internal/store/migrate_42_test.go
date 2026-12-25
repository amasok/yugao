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

// Migration 42 (#368, openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.2): outbox made again
// with the kinds publish_stack. Every row and column stays as it was written (the bytes of
// the payloads, the fingerprints, the signatures, what a waiting merge was asked as), and so
// do outbox_layers, the indexes and the other rules.
func TestMigration42KeepsOutbox(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(41, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		for id, branch := range map[string]string{chg1: "feat/a", chg2: "feat/b"} {
			if err := tx.InsertChange(sampleChange(id, branch)); err != nil {
				return err
			}
		}
		o := stackOp(t)
		if err := tx.InsertOp(o); err != nil {
			return err
		}
		if err := o.Wait("0a1b2c3d-0000-4000-8000-000000000001", "", t0); err != nil {
			return err
		}
		return tx.UpdateOp(o)
	}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{
		`('op_2','` + chg1 + `','apv_2','publish_pr',1,'push_branch',NULL,'{"a":"\u003cb\u003e 前"}','d1','user:tui','t1','U','me','done',1,'mk',2,'t2','{"number":3}','s1','t3','t4',1)`,
		`('op_3','` + chg1 + `','apv_2','publish_pr',2,'create_pr',NULL,'{"b":2}','d2','user:web','t1','U','me','failed',1,'mk2',5,'t2',NULL,'s2','t3','t4',0)`,
		`('op_4','` + chg2 + `','apv_3','respond_pr',2,'reply_thread','th_1','{}','d6','user:tui','t1','U','me','held',0,NULL,1,NULL,NULL,'s6','t3','t4',0)`,
		`('op_5','` + chg2 + `','apv_4','artifact_pr',1,'put_artifact',NULL,'{}','d9','user:tui','t1','U','me','pending',0,NULL,0,NULL,NULL,'s9','t3','t4',0)`,
	} {
		if _, err := s.db.Exec(opIn41 + row); err != nil {
			t.Fatalf("%v\n%s", err, row)
		}
	}
	queries := []string{`SELECT * FROM outbox ORDER BY id`,
		`SELECT hex(payload) || '/' || hex(digest) || '/' || hex(signature) || '/' || typeof(payload) AS bytes FROM outbox ORDER BY id`,
		`SELECT * FROM outbox_layers ORDER BY op_id, position`,
		`SELECT name, replace(sql, '"', '') AS sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'outbox' AND sql IS NOT NULL ORDER BY name`,
		`SELECT name, sql FROM sqlite_master WHERE name <> 'outbox' AND tbl_name <> 'outbox' ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	if strings.Count(before[0], "\n") != 5 || strings.Count(before[2], "\n") != 2 || strings.Count(before[3], "\n") != 3 {
		t.Fatalf("the store before has not what is to be kept:\n%s", strings.Join(before, "\n"))
	}
	s.Close()

	if s, err = openAt(42, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if got := rowsDump(t, s, q); got != before[i] {
			t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM pragma_foreign_key_check`); got != "n=0|\n" || userVersion(t, s) != 42 {
		t.Errorf("foreign keys: %q, version %d", got, userVersion(t, s))
	}
	for name, q := range map[string]string{
		"a kind of another approval":            `UPDATE outbox SET kind = 'publish_stack' WHERE id = 'op_2'`,
		"another kind in it":                    `UPDATE outbox SET approval_kind = 'publish_stack' WHERE id = 'op_2'`,
		"an approver not known":                 `UPDATE outbox SET approved_by = 'agent:cli' WHERE id = 'op_1'`,
		"an artifact by the browser":            `UPDATE outbox SET approved_by = 'user:web' WHERE id = 'op_5'`,
		"a state not known":                     `UPDATE outbox SET state = 'gone' WHERE id = 'op_1'`,
		"a second operation of an approval's 1": `UPDATE outbox SET approval_id = 'apv_1' WHERE id = 'op_2'`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	for _, by := range []string{"user:tui", "user:web"} {
		if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'publish_stack', kind = 'publish_stack', approved_by = '` + by + `' WHERE id = 'op_1'`); err != nil {
			t.Errorf("publish_stack by %s: %v", by, err)
		}
	}
}

// publishStackOp is an approved making of the pull requests of chg1 (the bottom) and chg2.
func publishStackOp(t *testing.T) outbox.Op {
	t.Helper()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ops, err := outbox.NewPublishStackApproval(outbox.PublishStackApproval{ApprovalID: "apv_1", ID: "op_1", Token: strings.Repeat("t", outbox.TokenLen),
		By: actor.UserTUI, At: t0, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Stack: outbox.PublishStackPayload{Owner: "Octo", Name: "Hello", RepoID: "R_1", Remote: "origin", PushURL: "https://github.com/Octo/Hello.git",
			Stack: true, Layers: []outbox.PublishLayer{
				{ChangeID: chg1, Base: "main", BaseOID: strings.Repeat("0", 40), Head: "feat/a", HeadOID: a, Title: "A",
					Users: []outbox.Reviewer{{ID: "U_a", Login: "Alice"}}},
				{ChangeID: chg2, Base: "feat/a", BaseOID: a, Head: "feat/b", HeadOID: b, Title: "B"}}}})
	if err != nil {
		t.Fatal(err)
	}
	ops[0].Signature = "sig"
	return ops[0]
}

// The making of several pull requests is read from every change it is of, as it was signed,
// with how far it went; rows its payload does not say bind no change to it.
func TestPublishStackOpIsOfEveryLayer(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	o := publishStackOp(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		for id, branch := range map[string]string{chg1: "feat/a", chg2: "feat/b", chg3: "feat/c"} {
			if err := tx.InsertChange(sampleChange(id, branch)); err != nil {
				return err
			}
		}
		if err := tx.InsertOp(o); err != nil {
			return err
		}
		o.LayerThrough(1, t0)
		return tx.UpdateOp(o)
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{chg1, chg2} {
		got := opsOf(t, s, id)
		if len(got) != 1 || got[0].ChangeID != chg2 || got[0].Result.Through != 1 || !outbox.LayersMatch(got[0]) ||
			string(outbox.SignedMessage(got[0])) != string(outbox.SignedMessage(o)) {
			t.Errorf("of %s: %+v", id, got)
		}
	}
	if got := opsOf(t, s, chg3); len(got) != 0 {
		t.Errorf("of another change: %+v", got)
	}
	if _, err := s.db.Exec(`INSERT INTO outbox_layers VALUES ('op_1', '` + chg3 + `', 3)`); err != nil {
		t.Fatal(err)
	}
	if got := opsOf(t, s, chg3); len(got) != 0 {
		t.Errorf("a row written from elsewhere bound a change: %+v", got)
	}
}

// UseProposals empties the proposals of a layer when one of them was asked.
func TestUseProposals(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	var left [2][]string
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		if err := tx.SetProposedReviewers(review.ChangeID(chg1), []string{"Alice", "bob"}, t0); err != nil {
			return err
		}
		for i, asked := range [][]string{{"carol"}, {"alice"}} {
			if err := tx.UseProposals(review.ChangeID(chg1), asked); err != nil {
				return err
			}
			var err error
			if left[i], _, err = tx.ProposedReviewers(review.ChangeID(chg1)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(left[0], []string{"Alice", "bob"}) || len(left[1]) != 0 {
		t.Errorf("proposals left = %q", left)
	}
}
