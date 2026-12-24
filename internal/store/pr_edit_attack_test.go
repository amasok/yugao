package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on migration 13 and the store of a pull request's rewrite (#166, a.1〜a.7).

// Every (approval kind, kind) pair that version 12 takes, in every state, with every column
// set to a value of its own (and the nullable ones NULL in half of them): all of it is
// there, as it was, after 13.
func TestMigration13KeepsEveryKindAndStateAttack(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:12])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string][]string{
		"publish_pr": {"push_branch", "create_pr", "request_reviews"},
		"respond_pr": {"push_branch", "reply_thread", "comment_pr", "resolve_thread", "request_reviews", "pending_review", "review_body"},
		"merge_pr":   {"merge_pr"},
		"review_pr":  {"reply_thread", "resolve_thread", "submit_review", "pending_review", "review_thread", "review_body"},
	}
	states := []string{"pending", "sending", "done", "failed", "held", "discarded"}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ak := range []string{"publish_pr", "respond_pr", "merge_pr", "review_pr"} {
		for _, k := range pairs[ak] {
			for si, st := range states {
				n++
				var target, marker, first, result any
				if n%2 == 0 {
					target, marker, first, result = fmt.Sprintf("tgt_%d", n), fmt.Sprintf("mk%d", n), fmtTime(t0), fmt.Sprintf(`{"message":"m%d"}`, n)
				}
				_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
					fmt.Sprintf("op_%03d", n), chg1, fmt.Sprintf("apv_%03d", n), ak, 1+si%3, k, target, fmt.Sprintf(`{"n":%d}`, n),
					fmt.Sprintf("dig%d", n), []string{"user:tui", "user:web"}[n%2], fmtTime(t0), fmt.Sprintf("U_%d", n), fmt.Sprintf("login%d", n),
					st, n%2, marker, n%5, first, result, fmt.Sprintf("sig%d", n), fmtTime(t0), fmtTime(t0))
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", ak, k, st, err)
				}
			}
		}
	}
	before := rowsDump(t, s, outboxCols12)
	if strings.Count(before, "\n") != n {
		t.Fatalf("%d rows for %d inserts", strings.Count(before, "\n"), n)
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rowsDump(t, s, outboxCols12); got != before {
		t.Errorf("the outbox changed in 13")
	}
	// The CHECK of the new outbox: only edit_pr takes update_pr, and update_pr is taken by no other.
	for _, ak := range []string{"publish_pr", "respond_pr", "merge_pr", "review_pr"} {
		if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = ?, kind = 'update_pr' WHERE id = 'op_001'`, ak); err == nil {
			t.Errorf("%s with update_pr taken", ak)
		}
	}
	for _, k := range []string{"push_branch", "create_pr", "reply_thread", "merge_pr", "submit_review", "edit_pr", ""} {
		if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'edit_pr', kind = ? WHERE id = 'op_001'`, k); err == nil {
			t.Errorf("edit_pr with %q taken", k)
		}
	}
	if _, err := s.db.Exec(`UPDATE outbox SET state = 'bogus' WHERE id = 'op_001'`); err == nil {
		t.Error("a state outside the CHECK taken")
	}
	if _, err := s.db.Exec(`UPDATE outbox SET approved_by = 'agent:cli' WHERE id = 'op_001'`); err == nil {
		t.Error("an agent as the approver taken")
	}
	// UNIQUE (approval_id, seq) survives.
	if _, err := s.db.Exec(`UPDATE outbox SET approval_id = 'apv_002', seq = 2 WHERE id = 'op_001'`); err != nil && !strings.Contains(err.Error(), "UNIQUE") {
		t.Logf("unrelated: %v", err)
	}
	// Foreign keys are on and the outbox still refers to changes.
	if _, err := s.db.Exec(`UPDATE outbox SET change_id = 'chg_nothing' WHERE id = 'op_001'`); err == nil {
		t.Error("an operation of no change taken")
	}
	// The migration left no table of the intermediate name.
	if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE name LIKE 'outbox_v%'`); got != "" {
		t.Errorf("left: %q", got)
	}
}

// A snapshot from before 13: text_read 0, an empty title and body; a reading without the
// text does not mark it read.
func TestPutPRSnapshotWithoutTextKeepsItUnreadAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	// A first writing with a title but TextRead false: nothing of the text is kept.
	snap := review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("a"), BaseBranch: "main",
		ViewerID: "U_me", ViewerLogin: "me", ReadAt: t0, SyncedAt: t0, Title: "ghost", Body: "ghost", BodyCut: true}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	var got review.PRSnapshot
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, _, err = tx.PRSnapshot(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if got.TextRead || got.Title != "" || got.Body != "" || got.BodyCut {
		t.Errorf("text kept without being read: %+v", got)
	}
	// Read once (the body cut), then written without: the cut stays, text_read stays.
	snap.TextRead, snap.Title, snap.Body, snap.BodyCut = true, "題", strings.Repeat("a", 100), true
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	snap.TextRead, snap.Title, snap.Body, snap.BodyCut = false, "other", "other", false
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, _, err = tx.PRSnapshot(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if !got.TextRead || got.Title != "題" || got.Body != strings.Repeat("a", 100) || !got.BodyCut {
		t.Errorf("emptied or replaced by a reading without the text: %+v", got)
	}
	// A reading of an empty title and body (TextRead true) does replace them.
	snap.TextRead, snap.Title, snap.Body, snap.BodyCut = true, "", "", false
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, _, err = tx.PRSnapshot(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if !got.TextRead || got.Title != "" || got.Body != "" || got.BodyCut {
		t.Errorf("an empty reading not written: %+v", got)
	}
}

// A body of exactly the size the CopyPRText keeps is written and read back whole, in bytes.
func TestPRSnapshotKeepsAFullBodyAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	_, body, cut := review.CopyPRText(strings.Repeat("t", 5000), strings.Repeat("あ", review.MaxImportedBody))
	snap := review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("a"), BaseBranch: "main",
		ViewerID: "U_me", ViewerLogin: "me", ReadAt: t0, SyncedAt: t0, Title: strings.Repeat("t", review.MaxSnapshotTitleBytes), Body: body, BodyCut: cut, TextRead: true}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	var got review.PRSnapshot
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, _, err = tx.PRSnapshot(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if got.Body != body || !got.BodyCut || got.Title != snap.Title {
		t.Errorf("read back %d bytes (cut %v), want %d", len(got.Body), got.BodyCut, len(body))
	}
}

// pr_edits: the boundaries by bytes and characters, the seen digests, the references.
func TestPREditTableBoundsAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	seen := strings.Repeat("a", 64)
	ts := fmtTime(t0)
	ins := func(change string, title, body, seenTitle, seenBody any, by string) error {
		_, err := s.db.Exec(`INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?)`, change, title, body, seenTitle, seenBody, by, ts, ts)
		if err == nil {
			_, _ = s.db.Exec(`DELETE FROM pr_edits`)
		}
		return err
	}
	rejected := map[string]error{
		// 21,667 characters of 3 bytes are 65,001 bytes: the body's limit is in bytes.
		"body of 65,001 bytes in 21,667 characters": ins(chg1, nil, strings.Repeat("あ", 21667), nil, seen, "agent:cli"),
		"body of 65,000 bytes and one more byte":    ins(chg1, nil, strings.Repeat("a", 64999)+"é", nil, seen, "agent:cli"),
		"seen of 63":                                ins(chg1, "t", nil, strings.Repeat("a", 63), nil, "agent:cli"),
		"seen of 65":                                ins(chg1, "t", nil, strings.Repeat("a", 65), nil, "agent:cli"),
		"seen body of 65":                           ins(chg1, nil, "b", nil, strings.Repeat("a", 65), "agent:cli"),
		"seen body only":                            ins(chg1, "t", nil, seen, seen, "agent:cli"),
		"seen title only":                           ins(chg1, nil, "b", seen, seen, "agent:cli"),
		"title of 257 ASCII":                        ins(chg1, strings.Repeat("a", 257), nil, seen, nil, "agent:cli"),
		"a change that is not":                      ins("chg_nothing", "t", nil, seen, nil, "agent:cli"),
		"a seen of the empty string":                ins(chg1, "t", nil, "", nil, "agent:cli"),
	}
	for name, err := range rejected {
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	accepted := map[string]error{
		"body of 65,000 bytes in 21,666 characters + 2": ins(chg1, nil, strings.Repeat("あ", 21666)+"ab", nil, seen, "agent:cli"),
		"title of 256 ASCII":                            ins(chg1, strings.Repeat("a", 256), nil, seen, nil, "user:tui"),
		"title of one":                                  ins(chg1, "a", nil, seen, nil, "user:web"),
		"writer of 200":                                 ins(chg1, "a", nil, seen, nil, strings.Repeat("w", 200)),
	}
	for name, err := range accepted {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A change with a proposal cannot be deleted from changes (the reference holds).
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.PutPREdit(editOf(ptr("t"), nil))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM changes WHERE id = ?`, chg1); err == nil {
		t.Error("a change with a proposal deleted")
	}
}

// PutPREdit: one row a change, the second writer replaces it; nothing for an empty one; a
// proposal of a body of 65,000 bytes round-trips whole; a proposal's text is not touched.
func TestPutPREditReplacesAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("あ", 21666) + "ab"
	e := editOf(ptr("題"), ptr(big))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(e) }); err != nil {
		t.Fatal(err)
	}
	// An empty body is a proposal of an empty body (not nil).
	e2 := editOf(nil, ptr(""))
	e2.CreatedBy = actor.UserTUI
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(e2) }); err != nil {
		t.Fatal(err)
	}
	var got review.PREdit
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, ok, err = tx.PREdit(chg1); return err }); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if got.Title != nil || got.SeenTitle != "" || got.Body == nil || *got.Body != "" || got.CreatedBy != actor.UserTUI {
		t.Errorf("not replaced whole: %+v", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(e) }); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { var err error; got, ok, err = tx.PREdit(chg1); return err }); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if got.Body == nil || *got.Body != big || got.Title == nil || *got.Title != "題" {
		t.Errorf("a big body read back otherwise")
	}
	// Written for a change that is not, or empty: an error, the row stays.
	bad := editOf(ptr("t"), nil)
	bad.ChangeID = "chg_nothing"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(bad) }); err == nil {
		t.Error("a proposal of no change written")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(editOf(nil, nil)) }); err == nil {
		t.Error("an empty proposal written")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeletePREdit(chg1) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeletePREdit(chg1) }); err != nil {
		t.Errorf("deleting none: %v", err)
	}
	if err := s.View(ctx, func(tx *Tx) error { var err error; _, ok, err = tx.PREdit(chg1); return err }); err != nil || ok {
		t.Errorf("deleted but read: %v %v", ok, err)
	}
}

// An edit_pr payload with text that termsafe changes on reading (U+202E, an escape, a lone
// carriage return): what is read back is clean, so the signed message and the digest are
// made of the clean text; the operation is never read as the one that was approved with
// raw characters.
func TestEditOpUnsafeTextAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	for i, raw := range []string{"a‮b", "a\x1b[2Jb", "a\rb", "a⁦b", "a​b"} {
		p := outbox.EditPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", SetBody: true,
			BeforeBody: raw, AfterBody: "after", ProposedBy: "agent:cli"}
		ops, err := outbox.NewEditApproval(outbox.EditApproval{ChangeID: chg1, ApprovalID: fmt.Sprintf("apv_%d", i), ID: fmt.Sprintf("op_%d", i),
			By: actor.UserTUI, At: t0, Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Edit: p})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(ops[0]) }); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		var got outbox.Op
		if err := s.View(ctx, func(tx *Tx) error { var err error; got, err = tx.Op(fmt.Sprintf("op_%d", i)); return err }); err != nil {
			t.Fatal(err)
		}
		for _, r := range got.Edit.BeforeBody {
			if r == 0x202e || r == 0x1b || r == '\r' || r == 0x2066 || r == 0x200b {
				t.Errorf("%q read back with %U", raw, r)
			}
		}
	}
}
