package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// dumpOutbox is every column of every row of the outbox, by id, as text (NULL as "<nil>").
func dumpOutbox(t *testing.T, s *Store) map[string]string {
	t.Helper()
	rows, err := s.db.Query(`SELECT * FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := map[string]string{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for i, v := range vals {
			fmt.Fprintf(&b, "%s=%T:%v|", cols[i], v, v)
		}
		out[fmt.Sprint(vals[0])] = b.String()
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func indexSQL(t *testing.T, s *Store) map[string]string {
	t.Helper()
	rows, err := s.db.Query(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'outbox' AND sql IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var n, q string
		if err := rows.Scan(&n, &q); err != nil {
			t.Fatal(err)
		}
		m[n] = q
	}
	return m
}

// A version-10 store with a row of every approval_kind and every state (NULLs and not),
// two changes and a UNIQUE'd approval of several ops, moves to 11 with every value, the
// indexes (the partial one too) and the foreign key to changes kept.
func TestMigration11KeepsEveryKindAndState(t *testing.T) {
	all := migrations
	withMigrations(t, all[:10])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, id := range []string{chg1, chg2} {
		br := "feat/" + id[len(id)-4:]
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(id, br)) }); err != nil {
			t.Fatal(err)
		}
	}
	type row struct{ kind, op, state string }
	rowsOf := map[string][]row{
		"publish_pr": {{"push_branch", "", "done"}, {"create_pr", "", "pending"}, {"request_reviews", "", "held"}},
		"respond_pr": {{"reply_thread", "th_1", "failed"}, {"comment_pr", "", "sending"}, {"resolve_thread", "th_1", "discarded"},
			{"review_body", "", "pending"}, {"pending_review", "", "done"}, {"request_reviews", "", "done"}, {"push_branch", "", "done"}},
		"merge_pr":  {{"merge_pr", "", "sending"}},
		"review_pr": {{"submit_review", "", "pending"}, {"review_thread", "th_2", "pending"}, {"reply_thread", "th_3", "held"}},
	}
	n := 0
	for kind, rs := range rowsOf {
		for i, r := range rs {
			n++
			chg := chg1
			if n%2 == 0 {
				chg = chg2
			}
			var target any
			if r.op != "" {
				target = r.op
			}
			var first, marker, result any
			if r.state != "pending" {
				first, marker, result = ts, "mk"+r.kind, `{"r":"ü\n'"}`
			}
			_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'dg', 'user:tui', ?, 'U', 'me', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				fmt.Sprintf("op_%02d", n), chg, "apv_"+kind+chg[len(chg)-1:], kind, i+1, r.kind, target, `{"k":"`+kind+`","u":"日本語 'q' \"d\""}`,
				ts, r.state, n%2, marker, n, first, result, fmt.Sprintf("sig%02d==", n), ts, ts)
			if err != nil {
				t.Fatalf("%s/%s: %v", kind, r.kind, err)
			}
		}
	}
	before, idxBefore := dumpOutbox(t, s), indexSQL(t, s)
	if len(before) != n || len(idxBefore) != 2 {
		t.Fatalf("setup: %d rows, %v", len(before), idxBefore)
	}
	s.Close()

	migrations = all
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := dumpOutbox(t, s)
	if len(after) != len(before) {
		t.Fatalf("%d rows before, %d after", len(before), len(after))
	}
	for id, b := range before {
		if after[id] != b {
			t.Errorf("row %s changed:\n%s\n%s", id, b, after[id])
		}
	}
	idxAfter := indexSQL(t, s)
	for name, q := range idxBefore {
		if idxAfter[name] != q {
			t.Errorf("index %s: %q -> %q", name, q, idxAfter[name])
		}
	}
	if !strings.Contains(idxAfter["outbox_target"], "WHERE target IS NOT NULL") {
		t.Errorf("the partial index lost its WHERE: %q", idxAfter["outbox_target"])
	}
	// The foreign key to changes holds, the table is not left over, and the check finds nothing.
	rows, err := s.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Error("foreign_key_check finds a row")
	}
	rows.Close()
	var cnt int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'outbox_v6'`).Scan(&cnt); err != nil || cnt != 0 {
		t.Errorf("outbox_v6 left: %d %v", cnt, err)
	}
	if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('op_fk', 'chg_nope', 'a', 1, 'push_branch', '{}', 'd', 'user:web',
  ?, 'U', 'me', 'pending', ?, ?)`, ts, ts, ts); err == nil {
		t.Error("an op of no change was taken (foreign key lost)")
	}
	// UNIQUE (approval_id, seq) and the state CHECK are kept.
	var mergeApv, mergeChg string
	if err := s.db.QueryRow(`SELECT approval_id, change_id FROM outbox WHERE approval_kind = 'merge_pr'`).Scan(&mergeApv, &mergeChg); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, created_at, updated_at) VALUES ('op_dup', ?, ?, 'merge_pr', 1, 'merge_pr',
  '{}', 'd', 'user:web', ?, 'U', 'me', 'pending', ?, ?)`, mergeChg, mergeApv, ts, ts, ts); err == nil {
		t.Error("a second (approval_id, seq) was taken")
	}
	if _, err := s.db.Exec(`UPDATE outbox SET state = 'bogus' WHERE id = 'op_01'`); err == nil {
		t.Error("an unknown state was taken")
	}
	if _, err := s.db.Exec(`UPDATE outbox SET approved_by = 'user:web' WHERE id = 'op_01'`); err != nil {
		t.Errorf("user:web on an old row: %v", err)
	}
	// Deleting a change that has ops is still refused.
	if _, err := s.db.Exec(`DELETE FROM changes WHERE id = ?`, chg1); err == nil {
		t.Error("a change with ops was deleted")
	}
}

// Every kind of approval signed with user:web round-trips through the store with the same
// signed message, and the writer is part of what is signed: the same operation approved by
// user:tui signs differently, so a row flipped between the two no longer verifies.
func TestWebApprovalsSignedMessageCarriesTheWriter(t *testing.T) {
	mk := func(by actor.Actor) outbox.Op {
		ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: chg1, ApprovalID: "apv_1", ID: "op_1", By: by, At: t0,
			Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Merge: outbox.MergePayload{Owner: "octo", Name: "hello", Number: 1,
				PRNodeID: "PR_1", Method: outbox.MethodMerge, HeadOID: oid("a")}})
		if err != nil {
			t.Fatal(err)
		}
		return ops[0]
	}
	w, u := mk(actor.UserWeb), mk(actor.UserTUI)
	if string(outbox.SignedMessage(w)) == string(outbox.SignedMessage(u)) {
		t.Error("the signed message does not carry the writer")
	}
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w.Signature = "c2lnbmVk"
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertOp(w)
	})
	if err != nil {
		t.Fatal(err)
	}
	var got outbox.Op
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if got.Signature != w.Signature || got.ApprovedBy != actor.UserWeb {
		t.Errorf("got %q %q", got.Signature, got.ApprovedBy)
	}
	// Flipped by hand to the TUI's, the row's message is no longer the signed one.
	if _, err := s.db.Exec(`UPDATE outbox SET approved_by = 'user:tui' WHERE id = 'op_1'`); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if string(outbox.SignedMessage(got)) == string(outbox.SignedMessage(w)) {
		t.Error("flipping approved_by leaves the signed message as it was")
	}
}
