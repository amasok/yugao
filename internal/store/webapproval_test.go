package store

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// Migration 11 (openspec/changes/archive/2026-12-07-web-approval design.md 2 章): the outbox keeps its rows
// whole and takes approved_by 'user:web' besides 'user:tui', nothing else; web_approvals
// exists for the browser's passkey results.
func TestMigration11TakesUserWebAndKeepsTheOutbox(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 11 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:10])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	insertOp := func(s *Store, id, approval, by string) error {
		_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature,
  created_at, updated_at) VALUES (?, ?, ?, 'respond_pr', 1, 'reply_thread', 'th_x', '{"a":1}', 'dg', ?, ?, 'U_me', 'me',
  'failed', 1, 'mk', 2, ?, 'r', 'sig', ?, ?)`, id, chg1, approval, by, ts, ts, ts, ts)
		return err
	}
	insertOldChange(t, s, chg1, "feat/x")
	if err := insertOp(s, "op_old", "apv_old", "user:tui"); err != nil {
		t.Fatal(err)
	}
	if err := insertOp(s, "op_web0", "apv_web0", "user:web"); err == nil {
		t.Fatal("before migration 11, user:web was taken")
	}
	const cols = `id || '|' || change_id || '|' || approval_id || '|' || approval_kind || '|' || seq || '|' || kind || '|' ||
  target || '|' || payload || '|' || digest || '|' || approved_by || '|' || approved_at || '|' || viewer_id || '|' ||
  viewer_login || '|' || state || '|' || verify || '|' || marker || '|' || attempts || '|' || first_sent_at || '|' ||
  result || '|' || signature || '|' || created_at || '|' || updated_at`
	var before string
	if err := s.db.QueryRow(`SELECT ` + cols + ` FROM outbox WHERE id = 'op_old'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var after string
	if err := s.db.QueryRow(`SELECT ` + cols + ` FROM outbox WHERE id = 'op_old'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("the row changed:\n%s\n%s", before, after)
	}
	if err := insertOp(s, "op_web", "apv_web", "user:web"); err != nil {
		t.Errorf("user:web: %v", err)
	}
	for _, by := range []string{"agent:cli", "agent:mcp:x", "github:me", "user:cli", "user:web ", "", "USER:WEB"} {
		if err := insertOp(s, "op_bad", "apv_bad", by); err == nil {
			t.Errorf("approved_by %q taken", by)
			_, _ = s.db.Exec(`DELETE FROM outbox WHERE id = 'op_bad'`)
		}
	}
	// The kinds of an approval are kept as before.
	if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, signature, created_at, updated_at) VALUES ('op_k', ?, 'apv_k',
  'merge_pr', 1, 'create_pr', '{}', 'd', 'user:web', ?, 'U_me', 'me', 'pending', 's', ?, ?)`, chg1, ts, ts, ts); err == nil {
		t.Error("a create_pr of a merge approval was taken")
	}
	var n int
	for _, idx := range []string{"outbox_change", "outbox_target"} {
		if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&n); err != nil || n != 1 {
			t.Errorf("index %s: %d %v", idx, n, err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES ('apv_web', 'Y3JlZA', 'WyJ4Il0', 'e30', 'YXV0aA', 'c2ln', ?)`, ts); err != nil {
		t.Fatalf("web_approvals: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES ('apv_web', 'x', 'x', 'x', 'x', 'x', ?)`, ts); err == nil {
		t.Error("a second record of one approval was taken")
	}
	if userVersion(t, s) != len(all) {
		t.Errorf("user_version = %d", userVersion(t, s))
	}
}

// An approval by user:web is written and read back with its writer, and signs the same.
func TestWebApprovedOpRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: chg1, ApprovalID: "apv_1", ID: "op_1", By: actor.UserWeb, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Merge: outbox.MergePayload{Owner: "octo", Name: "hello", Number: 1,
			PRNodeID: "PR_1", Method: outbox.MethodMerge, HeadOID: oid("a")}})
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
	if got.ApprovedBy != actor.UserWeb || string(outbox.SignedMessage(got)) != string(outbox.SignedMessage(ops[0])) {
		t.Errorf("got %q\n%s\n%s", got.ApprovedBy, outbox.SignedMessage(got), outbox.SignedMessage(ops[0]))
	}
}

// The challenge v2's record (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.3) goes in the
// TEXT column as it is, with no migration: base64url of the JSON array
// ["yugao-web-approval-record/v2", <T, base64url>, <P_s, base64url>], read back byte for byte.
func TestWebApprovalKeepsTheV2Record(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	enc := base64.RawURLEncoding.EncodeToString
	whole := `["yugao-web-approval/v2","bm9uY2U",["` + strings.Repeat("ab", 32) + `","` + strings.Repeat("cd", 32) + `"]]`
	part := `["yugao-web-approval-part/v2","cGFydA","octo/hello",[["chg_1","merge","` + strings.Repeat("e", 64) + `"]]]`
	rec, err := json.Marshal([]string{"yugao-web-approval-record/v2", enc([]byte(whole)), enc([]byte(part))})
	if err != nil {
		t.Fatal(err)
	}
	w := outbox.WebApproval{ApprovalID: "apv_v2", CredentialID: "Y3JlZA", ChallengeInput: enc(rec), ClientDataJSON: "e30",
		AuthenticatorData: "YXV0aA", Signature: "c2ln", CreatedAt: t0}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertWebApproval(w) }); err != nil {
		t.Fatal(err)
	}
	var got outbox.WebApproval
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error { got, ok, err = tx.WebApproval("apv_v2"); return err }); err != nil || !ok {
		t.Fatalf("read: %v %v", ok, err)
	}
	if got.ChallengeInput != w.ChallengeInput {
		t.Errorf("challenge_input = %q, want %q", got.ChallengeInput, w.ChallengeInput)
	}
	var typ string
	if err := s.db.QueryRow(`SELECT type FROM pragma_table_info('web_approvals') WHERE name = 'challenge_input'`).Scan(&typ); err != nil ||
		typ != "TEXT" {
		t.Errorf("challenge_input's type = %q %v", typ, err)
	}
}
