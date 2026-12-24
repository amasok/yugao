package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// rowsOf is every row of query as strings, to compare a table before and after a migration.
func rowsOf(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		var parts []string
		for i, v := range vals {
			if v.Valid {
				parts = append(parts, cols[i]+"="+v.String)
			} else {
				parts = append(parts, cols[i]+"=NULL")
			}
		}
		out = append(out, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Migration 6 copies every outbox row as it is, lets ('publish_pr','request_reviews') in,
// still refuses ('merge_pr','request_reviews'), and gives a change '[]' proposals.
func TestAttackMigration6KeepsOutbox(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 6 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:5])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title,
  created_by, created_at, updated_at) VALUES (?, 'mine', 'main', 'feat/x', ?, ?, ?, 'user', 'open', '題', 'agent:cli', ?, ?)`,
		chg1, oid("a"), oid("b"), oid("a"), ts, ts); err != nil {
		t.Fatal(err)
	}
	type row struct {
		id, akind, kind, target, payload, state, marker, result, sig string
		seq, verify, attempts                                        int
		first                                                        any
	}
	rs := []row{
		{"op_p1", "publish_pr", "push_branch", "", `{"a":1}`, "done", "", `{"r":1}`, "sig1", 1, 0, 2, ts},
		{"op_p2", "publish_pr", "create_pr", "tgt", `{"b":"本文\u0000"}`, "failed", "mk", "", "sig2", 2, 1, 5, nil},
		{"op_r1", "respond_pr", "reply_thread", "thr", `{"c":2}`, "held", "mk2", `{"x":"y"}`, "", 1, 1, 0, ts},
		{"op_r2", "respond_pr", "request_reviews", "", `{"d":3}`, "pending", "", "", "sg", 2, 0, 0, nil},
		{"op_m1", "merge_pr", "merge_pr", "", `{"e":4}`, "sending", "", "", "sg3", 1, 0, 1, ts},
	}
	for i, r := range rs {
		var target, marker, result any
		if r.target != "" {
			target = r.target
		}
		if r.marker != "" {
			marker = r.marker
		}
		if r.result != "" {
			result = r.result
		}
		apv := "apv_" + r.akind
		if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?,?, 'user:tui', ?, 'U_me', 'me', ?,?,?,?,?,?,?, ?, ?)`,
			r.id, chg1, apv, r.akind, r.seq, r.kind, target, r.payload, fmt.Sprintf("dg%d", i), ts, r.state, r.verify, marker,
			r.attempts, r.first, result, r.sig, ts, ts); err != nil {
			t.Fatalf("%s: %v", r.id, err)
		}
	}
	before := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`)
	idx := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if len(before) != len(rs) {
		t.Fatalf("%d rows", len(before))
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	without25(t, s)
	after := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("rows changed:\n%v\n%v", before, after)
	}
	if got := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`); !reflect.DeepEqual(idx, got) {
		t.Errorf("indexes = %v, was %v", got, idx)
	}
	var def string
	if err := s.db.QueryRow(`SELECT proposed_reviewers FROM changes WHERE id = ?`, chg1).Scan(&def); err != nil || def != "[]" {
		t.Errorf("proposed_reviewers = %q, %v", def, err)
	}
	if v := userVersion(t, s); v != len(all) {
		t.Errorf("version = %d", v)
	}
	ins := func(id, apk, kind string, seq int) error {
		_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, '{}', 'd', 'user:tui', ?, 'U', 'u', 'pending', ?, ?)`,
			id, chg1, "apv_new_"+id, apk, seq, kind, ts, ts, ts)
		return err
	}
	if err := ins("n1", "publish_pr", "request_reviews", 3); err != nil {
		t.Errorf("publish_pr request_reviews: %v", err)
	}
	for _, c := range [][2]string{{"merge_pr", "request_reviews"}, {"publish_pr", "reply_thread"}, {"publish_pr", "merge_pr"}, {"respond_pr", "create_pr"}, {"x", "request_reviews"}} {
		if err := ins("bad"+c[0]+c[1], c[0], c[1], 1); err == nil {
			t.Errorf("(%s, %s) accepted", c[0], c[1])
		}
	}
	// The new column is NOT NULL.
	if _, err := s.db.Exec(`UPDATE changes SET proposed_reviewers = NULL`); err == nil {
		t.Error("NULL proposals accepted")
	}
}

func setProposed(t *testing.T, s *Store, raw string) {
	t.Helper()
	if _, err := s.db.Exec(`UPDATE changes SET proposed_reviewers = ? WHERE id = ?`, raw, chg1); err != nil {
		t.Fatal(err)
	}
}

func proposed(t *testing.T, s *Store) ([]string, bool) {
	t.Helper()
	var names []string
	var unread bool
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		names, unread, err = tx.ProposedReviewers(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return names, unread
}

func TestAttackProposedReviewers(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	if n, un := proposed(t, s); len(n) != 0 || un {
		t.Errorf("new change: %v %v", n, un)
	}
	set := func(names []string) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.SetProposedReviewers(chg1, names, t0) })
	}
	if err := set([]string{"alice", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	if n, un := proposed(t, s); !reflect.DeepEqual(n, []string{"alice", "octo/core"}) || un {
		t.Errorf("%v %v", n, un)
	}
	if err := set(nil); err != nil {
		t.Fatal(err)
	}
	var raw string
	s.db.QueryRow(`SELECT proposed_reviewers FROM changes WHERE id = ?`, chg1).Scan(&raw)
	if raw != "[]" {
		t.Errorf("nil is stored as %q", raw)
	}
	// A missing change.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetProposedReviewers("chg_none", []string{"a"}, t0) }); err == nil {
		t.Error("a missing change accepted")
	}
	if err := s.View(ctx, func(tx *Tx) error { _, _, err := tx.ProposedReviewers("chg_none"); return err }); err == nil {
		t.Error("a missing change read")
	}
	// Too big to write: 4 KiB.
	var big []string
	for i := 0; i < 400; i++ {
		big = append(big, "user"+strings.Repeat("x", 20))
	}
	if err := set(big); err == nil {
		t.Error("over 4 KiB written")
	}

	// The edge of what is written: `["` + n + `"]` is n+4 bytes; 4096 goes in, 4097 does not.
	if err := set([]string{strings.Repeat("a", 4092)}); err != nil {
		t.Errorf("4096 bytes refused: %v", err)
	}
	if err := set([]string{strings.Repeat("a", 4093)}); err == nil {
		t.Error("4097 bytes written")
	}

	// What is read from a DB written by anyone.
	exact := `["` + strings.Repeat("a", 4096-4) + `"]`
	if len(exact) != 4096 {
		t.Fatal(len(exact))
	}
	setProposed(t, s, exact)
	if n, un := proposed(t, s); un || len(n) != 1 {
		t.Errorf("4096 bytes: %d %v", len(n), un)
	}
	setProposed(t, s, `["`+strings.Repeat("a", 4096-3)+`"]`)
	if n, un := proposed(t, s); !un || n != nil {
		t.Errorf("4097 bytes: %v %v", n, un)
	}
	for _, v := range []string{`not json`, `{"a":1}`, `[1,2]`, `["a",2]`, `"alice"`, `["a"`} {
		setProposed(t, s, v)
		if n, un := proposed(t, s); !un || n != nil {
			t.Errorf("%q: %v %v", v, n, un)
		}
	}
	setProposed(t, s, ``)
	if n, un := proposed(t, s); un || n != nil {
		t.Errorf("empty: %v %v", n, un)
	}
	// Control characters are taken out as everything read is.
	setProposed(t, s, `["a\u001b[31mb"]`)
	if n, _ := proposed(t, s); len(n) == 1 && strings.ContainsRune(n[0], 0x1b) {
		t.Errorf("not terminal-safe: %q", n)
	}
}

func requestApproval(t *testing.T, s *Store, users []outbox.Reviewer, teams []outbox.TeamReviewer) []outbox.Op {
	t.Helper()
	ops, err := outbox.NewApproval(outbox.Approval{ChangeID: chg1, ApprovalID: "apv_r", PushID: "op_r1", CreateID: "op_r2", RequestID: "op_r3",
		Token: "abcdefghijABCDEFGHIJ01", By: actor.UserTUI, At: t0, Remote: "origin", RepoID: "R_1", Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Values: outbox.Fingerprint{Owner: "octo", Name: "hello", PushURL: "git@github.com:octo/hello.git", BaseBranch: "main",
			BaseOID: oid("b"), HeadBranch: "feat/x", HeadOID: oid("a"), Title: "題", Body: "本文", ViewerID: "U_me"},
		Users: users, Teams: teams})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return ops
}

func readOp(t *testing.T, s *Store, id string) outbox.Op {
	t.Helper()
	var o outbox.Op
	if err := s.View(ctx, func(tx *Tx) error { var err error; o, err = tx.Op(id); return err }); err != nil {
		t.Fatal(err)
	}
	return o
}

func update(t *testing.T, s *Store, o outbox.Op, st outbox.State) {
	t.Helper()
	o.State = st
	o.UpdatedAt = t0
	if err := s.Update(ctx, func(tx *Tx) error { return tx.UpdateOp(o) }); err != nil {
		t.Fatal(err)
	}
}

// The request round-trips (and verifies as it was signed) through the store, with the
// approval kind "" or publish_pr alike.
func TestAttackRequestOpRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops := requestApproval(t, s, []outbox.Reviewer{{ID: "U_a", Login: "alice"}}, []outbox.TeamReviewer{{ID: "T_1", Slug: "octo/core"}})
	if len(ops) != 3 {
		t.Fatalf("%d ops", len(ops))
	}
	got := readOp(t, s, "op_r3")
	if got.Kind != outbox.KindRequest || got.Request == nil || got.Respond != nil || got.Create != nil {
		t.Fatalf("op = %+v", got)
	}
	if !reflect.DeepEqual(got.Request, ops[2].Request) {
		t.Errorf("payload = %+v, was %+v", got.Request, ops[2].Request)
	}
	if string(outbox.SignedMessage(got)) != string(outbox.SignedMessage(ops[2])) {
		t.Error("the signed message differs after the round trip")
	}
	// Whatever the stored approval kind says, the same bytes (design.md 4.3).
	a, b := got, got
	a.ApprovalKind, b.ApprovalKind = "", outbox.ApprovalPublish
	if string(outbox.SignedMessage(a)) != string(outbox.SignedMessage(b)) {
		t.Error("kind \"\" and publish_pr differ")
	}
	// The push and the create read back as before.
	for _, id := range []string{"op_r1", "op_r2"} {
		o := readOp(t, s, id)
		if o.Request != nil {
			t.Errorf("%s has a request", id)
		}
	}
	// The CHECK: a request of another approval kind is refused.
	bad := ops[2]
	bad.ID, bad.ApprovalID, bad.ApprovalKind = "op_bad", "apv_bad", outbox.ApprovalMerge
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(bad) }); err == nil {
		t.Error("a merge_pr request inserted")
	}
}

func TestAttackProposalsUsedOnce(t *testing.T) {
	t.Parallel()
	type tc struct {
		name     string
		stored   string
		users    []outbox.Reviewer
		teams    []outbox.TeamReviewer
		to       outbox.State
		wantGone bool
	}
	alice := []outbox.Reviewer{{ID: "U_a", Login: "Alice"}}
	for _, c := range []tc{
		{"asked and done", `["alice","bob"]`, alice, nil, outbox.Done, true},
		{"normalised: @ and case", `["@ALICE "]`, alice, nil, outbox.Done, true},
		{"a team", `["Octo/Core"]`, nil, []outbox.TeamReviewer{{ID: "T_1", Slug: "octo/core"}}, outbox.Done, true},
		{"one of several asked", `["zed","bob"]`, []outbox.Reviewer{{ID: "U_b", Login: "bob"}, {ID: "U_c", Login: "carol"}}, nil, outbox.Done, true},
		{"not asked", `["bob","octo/core"]`, alice, nil, outbox.Done, false},
		{"a team of the user's name", `["octo/alice"]`, alice, nil, outbox.Done, false},
		{"not done: sending", `["alice"]`, alice, nil, outbox.Sending, false},
		{"not done: failed", `["alice"]`, alice, nil, outbox.Failed, false},
		{"not done: held", `["alice"]`, alice, nil, outbox.Held, false},
		{"not done: discarded", `["alice"]`, alice, nil, outbox.Discarded, false},
		{"none stored", `[]`, alice, nil, outbox.Done, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
			ops := requestApproval(t, s, c.users, c.teams)
			setProposed(t, s, c.stored)
			update(t, s, ops[2], c.to)
			n, _ := proposed(t, s)
			if c.wantGone && len(n) != 0 {
				t.Errorf("proposals = %v, want none", n)
			}
			if !c.wantGone {
				var raw string
				s.db.QueryRow(`SELECT proposed_reviewers FROM changes WHERE id = ?`, chg1).Scan(&raw)
				if raw != c.stored {
					t.Errorf("proposals = %q, want %q", raw, c.stored)
				}
			}
		})
	}
}

// The push's and the create's becoming done never use the proposals; a request already
// done does not empty what the agent proposed after it.
func TestAttackProposalsOnlyTheFirstDone(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops := requestApproval(t, s, []outbox.Reviewer{{ID: "U_a", Login: "alice"}}, nil)
	setProposed(t, s, `["alice"]`)
	update(t, s, ops[0], outbox.Done)
	update(t, s, ops[1], outbox.Done)
	if n, _ := proposed(t, s); !reflect.DeepEqual(n, []string{"alice"}) {
		t.Errorf("the push or the create used them: %v", n)
	}
	update(t, s, ops[2], outbox.Done)
	if n, _ := proposed(t, s); len(n) != 0 {
		t.Errorf("not used: %v", n)
	}
	// The agent proposes again; a later update of the already done request leaves it.
	setProposed(t, s, `["alice"]`)
	done := readOp(t, s, "op_r3")
	update(t, s, done, outbox.Done)
	if n, _ := proposed(t, s); !reflect.DeepEqual(n, []string{"alice"}) {
		t.Errorf("an already done request used them again: %v", n)
	}
	// A request is not another change's: the other change keeps its own.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg2, "feat/y")) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE changes SET proposed_reviewers = '["alice"]' WHERE id = ?`, chg2); err != nil {
		t.Fatal(err)
	}
	setProposed(t, s, `["alice"]`)
	update(t, s, readOp(t, s, "op_r3"), outbox.Failed)
	update(t, s, readOp(t, s, "op_r3"), outbox.Done)
	var raw string
	s.db.QueryRow(`SELECT proposed_reviewers FROM changes WHERE id = ?`, chg2).Scan(&raw)
	if raw != `["alice"]` {
		t.Errorf("another change's proposals = %q", raw)
	}
}

// A request of an approval to respond uses the proposals too (design.md 2.2).
func TestAttackRespondRequestUsesProposals(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops, err := outbox.NewRespondApproval(outbox.RespondApproval{ChangeID: chg1, ApprovalID: "apv_x", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, PushID: "op_p",
		Whole: outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", PushURL: "u", Remote: "origin", Branch: "feat/x",
			HeadOID: oid("a"), GitHubOID: oid("b")},
		Ops: []outbox.RespondOp{{Kind: outbox.KindRequest, ID: "op_rq", Teams: []outbox.TeamReviewer{{ID: "T_1", Slug: "octo/core"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	setProposed(t, s, `["octo/core","x"]`)
	update(t, s, readOp(t, s, "op_rq"), outbox.Done)
	if n, _ := proposed(t, s); len(n) != 0 {
		t.Errorf("proposals = %v", n)
	}
}
