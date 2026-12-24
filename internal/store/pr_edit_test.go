package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 13 (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 2 章): pr_edits, the title and
// body of pr_snapshots, and the outbox made again with ('edit_pr','update_pr').

// rowsDump is every row query gives, each column formatted, one line a row.
func rowsDump(t *testing.T, s *Store, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		for i, v := range vals {
			if bs, ok := v.([]byte); ok {
				v = string(bs)
			}
			fmt.Fprintf(&b, "%s=%v|", cols[i], v)
		}
		b.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The outbox's columns of a store of version 12 (all of them).
const outboxCols12 = `SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at FROM outbox ORDER BY id`

// The pr_snapshots' columns of a store of version 12 (a test writing a row by its values
// names them: migration 13 adds more).
const snapshotCols12Names = `change_id, number, node_id, state, is_draft, head_oid, base_branch, review_decision, mergeable, merge_state,
  merge_methods, checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at, author`

const snapshotCols12 = `SELECT ` + snapshotCols12Names + ` FROM pr_snapshots ORDER BY change_id`

func TestMigration13KeepsTheOutboxAndSnapshots(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 13 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:12])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// Operations of every column set (a result, a marker, a target, verify, first sent).
	merge, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: chg1, ApprovalID: "apv_1", ID: "op_1", By: actor.UserWeb, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Merge: outbox.MergePayload{Owner: "octo", Name: "hello", Number: 1,
			PRNodeID: "PR_1", Method: outbox.MethodMerge, HeadOID: oid("a")}})
	if err != nil {
		t.Fatal(err)
	}
	m := merge[0]
	m.State, m.Verify, m.Marker, m.Attempts, m.FirstSentAt, m.Signature = outbox.Held, true, "tok", 2, t0, "sig"
	m.Result = outbox.Result{Message: "held", Number: 1}
	ts := fmtTime(t0)
	err = s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertOp(m)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, created_at, updated_at)
  VALUES ('op_2', ?, 'apv_2', 'respond_pr', 1, 'reply_thread', 'thr_1', '{}', 'd', 'user:tui', ?, 'U_me', 'me', 'done', ?, ?)`,
		chg1, ts, ts, ts); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO pr_snapshots (change_id, number, node_id, state, is_draft, head_oid, base_branch, merge_methods,
  checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at)
  VALUES (?, 1, 'PR_1', 'OPEN', 0, ?, 'main', '[]', '{}', '[]', 'U_me', 'me', 1, ?, ?)`, chg1, oid("a"), ts, ts); err != nil {
		t.Fatal(err)
	}
	// An edit_pr operation is refused before 13.
	if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'edit_pr', kind = 'update_pr' WHERE id = 'op_2'`); err == nil {
		t.Fatal("edit_pr taken before migration 13")
	}
	ops, snaps := rowsDump(t, s, outboxCols12), rowsDump(t, s, snapshotCols12)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	without25(t, s)
	if userVersion(t, s) != len(all) {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, outboxCols12); got != ops {
		t.Errorf("the outbox changed:\n%s\n%s", ops, got)
	}
	if got := rowsDump(t, s, snapshotCols12); got != snaps {
		t.Errorf("the snapshots changed:\n%s\n%s", snaps, got)
	}
	var snap review.PRSnapshot
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error { snap, ok, err = tx.PRSnapshot(chg1); return err }); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if snap.TextRead || snap.Title != "" || snap.Body != "" || snap.BodyCut {
		t.Errorf("a snapshot from before 13: %+v", snap)
	}
	// The indexes are made again.
	if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'outbox' AND name LIKE 'outbox_%' ORDER BY name`); got != "name=outbox_change|\nname=outbox_target|\n" {
		t.Errorf("indexes: %q", got)
	}
	// The operations read back as before, and an edit_pr operation is taken now.
	var got outbox.Op
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if string(outbox.SignedMessage(got)) != string(outbox.SignedMessage(m)) {
		t.Errorf("the merge reads back otherwise:\n%s\n%s", outbox.SignedMessage(got), outbox.SignedMessage(m))
	}
	if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'edit_pr', kind = 'update_pr' WHERE id = 'op_2'`); err != nil {
		t.Errorf("edit_pr refused after 13: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'edit_pr', kind = 'merge_pr' WHERE id = 'op_2'`); err == nil {
		t.Error("edit_pr with merge_pr taken")
	}
}

func editOf(title, body *string) review.PREdit {
	e := review.PREdit{ChangeID: chg1, Title: title, Body: body, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}
	if title != nil {
		e.SeenTitle = strings.Repeat("a", 64)
	}
	if body != nil {
		e.SeenBody = strings.Repeat("b", 64)
	}
	return e
}

func ptr(s string) *string { return &s }

func TestPREditRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	read := func() (review.PREdit, bool) {
		t.Helper()
		var e review.PREdit
		var ok bool
		var err error
		if err := s.View(ctx, func(tx *Tx) error { e, ok, err = tx.PREdit(chg1); return err }); err != nil {
			t.Fatal(err)
		}
		return e, ok
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	if _, ok := read(); ok {
		t.Fatal("a proposal before any")
	}
	e := editOf(nil, ptr("本文\n\n- 足した行"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(e) }); err != nil {
		t.Fatal(err)
	}
	got, ok := read()
	if !ok || got.Title != nil || got.Body == nil || *got.Body != *e.Body || got.SeenTitle != "" || got.SeenBody != e.SeenBody ||
		got.CreatedBy != actor.AgentCLI || !got.CreatedAt.Equal(t0) || !got.UpdatedAt.Equal(t0) || got.ChangeID != chg1 {
		t.Fatalf("read back: %+v", got)
	}
	// Replaced: the title only now, by the user, later; created_at stays.
	e2 := editOf(ptr("新しい題"), nil)
	e2.CreatedBy, e2.CreatedAt, e2.UpdatedAt = actor.UserTUI, t0.Add(1e9), t0.Add(2e9)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(e2) }); err != nil {
		t.Fatal(err)
	}
	got, _ = read()
	if got.Body != nil || got.Title == nil || *got.Title != "新しい題" || got.SeenBody != "" || got.CreatedBy != actor.UserTUI ||
		!got.CreatedAt.Equal(t0) || !got.UpdatedAt.Equal(t0.Add(2e9)) {
		t.Errorf("replaced: %+v", got)
	}
	// An empty title is a title (not NULL) only when given: an empty proposal is refused.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(editOf(nil, nil)) }); err == nil {
		t.Error("a proposal of nothing was written")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeletePREdit(chg1) }); err != nil {
		t.Fatal(err)
	}
	if _, ok := read(); ok {
		t.Error("deleted, still there")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeletePREdit(chg1) }); err != nil {
		t.Errorf("deleting none: %v", err)
	}
	// An empty body is a body (it empties GitHub's).
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPREdit(editOf(nil, ptr(""))) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := read(); got.Body == nil || *got.Body != "" {
		t.Errorf("empty body: %+v", got)
	}
}

// The table refuses what the domain never writes (design-ui.md 8 章).
func TestPREditTableChecks(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	seen := strings.Repeat("a", 64)
	ts := fmtTime(t0)
	ins := func(title, body, seenTitle, seenBody any, by string) error {
		_, err := s.db.Exec(`INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?)`, chg1, title, body, seenTitle, seenBody, by, ts, ts)
		if err == nil {
			_, _ = s.db.Exec(`DELETE FROM pr_edits`)
		}
		return err
	}
	for name, err := range map[string]error{
		"title of 257":       ins(strings.Repeat("題", 257), nil, seen, nil, "agent:cli"),
		"empty title":        ins("", nil, seen, nil, "agent:cli"),
		"body of 65,001":     ins(nil, strings.Repeat("a", 65001), nil, seen, "agent:cli"),
		"both null":          ins(nil, nil, nil, nil, "agent:cli"),
		"title without seen": ins("題", nil, nil, nil, "agent:cli"),
		"body without seen":  ins(nil, "b", nil, nil, "agent:cli"),
		"seen without title": ins(nil, "b", seen, seen, "agent:cli"),
		"seen not 64":        ins("題", nil, "abc", nil, "agent:cli"),
		"no writer":          ins("題", nil, seen, nil, ""),
		"writer of 201":      ins("題", nil, seen, nil, strings.Repeat("a", 201)),
		"of no change at all": func() error {
			_, err := s.db.Exec(`INSERT INTO pr_edits (change_id, title, seen_title, created_by, created_at, updated_at) VALUES ('chg_none', '題', ?, 'agent:cli', ?, ?)`, seen, ts, ts)
			return err
		}(),
	} {
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	for name, err := range map[string]error{
		"title of 256":   ins(strings.Repeat("題", 256), nil, seen, nil, "agent:cli"),
		"body of 65,000": ins(nil, strings.Repeat("a", 65000), nil, seen, "agent:cli"),
		"empty body":     ins(nil, "", nil, seen, "agent:cli"),
		"both":           ins("題", "b", seen, seen, "user:tui"),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The snapshot's title and body are written and read back; a snapshot written without
// them (TextRead false) leaves those written.
func TestPRSnapshotTextRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	snap := review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("a"), BaseBranch: "main",
		ViewerID: "U_me", ViewerLogin: "me", ReadAt: t0, SyncedAt: t0,
		Title: "題", Body: "本文\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->", BodyCut: true, TextRead: true}
	read := func() review.PRSnapshot {
		t.Helper()
		var got review.PRSnapshot
		var ok bool
		var err error
		if err := s.View(ctx, func(tx *Tx) error { got, ok, err = tx.PRSnapshot(chg1); return err }); err != nil || !ok {
			t.Fatal(ok, err)
		}
		return got
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(snap) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Title != snap.Title || got.Body != snap.Body || !got.BodyCut || !got.TextRead {
		t.Fatalf("read back: %+v", got)
	}
	old := snap
	old.Title, old.Body, old.BodyCut, old.TextRead, old.IsDraft = "", "", false, false, true
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(old) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Title != snap.Title || got.Body != snap.Body || !got.BodyCut || !got.TextRead || !got.IsDraft {
		t.Errorf("a snapshot without the text emptied it: %+v", got)
	}
	next := snap
	next.Title, next.Body, next.BodyCut = "次の題", "", false
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutPRSnapshot(next) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Title != "次の題" || got.Body != "" || got.BodyCut || !got.TextRead {
		t.Errorf("a new reading: %+v", got)
	}
}

// An edit_pr operation is written and read back (its payload through termsafe), and signs
// the same.
func TestEditOpRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	p := outbox.EditPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", SetBody: true,
		BeforeBody: "前\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->", AfterBody: "後\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->",
		ProposedBy: "agent:cli"}
	ops, err := outbox.NewEditApproval(outbox.EditApproval{ChangeID: chg1, ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Edit: p})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertOp(ops[0])
	})
	if err != nil {
		t.Fatal(err)
	}
	var got outbox.Op
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if got.Edit == nil || *got.Edit != p || got.Merge != nil || got.Respond != nil {
		t.Fatalf("read back: %+v", got)
	}
	if string(outbox.SignedMessage(got)) != string(outbox.SignedMessage(ops[0])) {
		t.Errorf("signs otherwise:\n%s\n%s", outbox.SignedMessage(got), outbox.SignedMessage(ops[0]))
	}
	// Control characters written into the payload are taken out when read.
	if _, err := s.db.Exec(`UPDATE outbox SET payload = ? WHERE id = 'op_1'`,
		`{"owner":"octo","name":"hello","number":1,"pr_node_id":"PR_1","set_body":true,"after_body":"a\u001b[31mb","proposed_by":"agent:cli"}`); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(got.Edit.AfterBody, 0x1b) {
		t.Errorf("an escape read back: %q", got.Edit.AfterBody)
	}
	// An edit_pr operation without its payload is not written.
	bad := ops[0]
	bad.ID, bad.Edit = "op_2", nil
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(bad) }); err == nil {
		t.Error("an edit without its payload was written")
	}
	var nf error
	_ = s.View(ctx, func(tx *Tx) error { _, nf = tx.Op("op_2"); return nil })
	if !errors.Is(nf, review.ErrNotFound) {
		t.Errorf("op_2: %v", nf)
	}
}
