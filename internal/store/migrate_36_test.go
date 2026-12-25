package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Migration 36 (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章): web_approvals is
// made again for align_base in its kind's CHECK. Every row there keeps every value (the
// passkey's results, the kinds, the fingerprints), the table keeps its rules, and the new
// kind is taken only after it.
func TestMigration36WebApprovalsKept(t *testing.T) {
	t.Parallel()
	if len(migrations) < 36 {
		t.Fatalf("%d migrations", len(migrations))
	}
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(35, path)
	if err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("ab", 32)
	at := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at)
  VALUES ('apv_1', 'Y3JlZA', 'WyJ4Il0', 'e30', 'YXV0aA', 'c2ln', '` + at + `')`,
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at,
  kind, fingerprint) VALUES ('apv_2', 'Y3JlZDI', 'WyJ5Il0', 'eyJhIjoxfQ', 'YXV0aDI', 'c2lnMg', '` + at + `', 'link_pr', '` + fp + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const all = `SELECT approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at,
  kind, fingerprint FROM web_approvals ORDER BY approval_id`
	before := rowsDump(t, s, all)
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data,
  signature, created_at, kind, fingerprint) VALUES ('apv_3', 'x', 'x', 'x', 'x', 'x', '` + at + `', 'align_base', '` + fp + `')`); err == nil {
		t.Fatal("the store before 36 took align_base")
	}
	s.Close()

	if s, err = openAt(36, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := rowsDump(t, s, all); after != before || strings.Count(after, "apv_") != 2 {
		t.Errorf("the rows changed:\n%s\nwere:\n%s", after, before)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE 'web_approvals%'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d tables named web_approvals…, %v (the one made again only)", n, err)
	}
	w := outbox.WebApproval{ApprovalID: "apv_3", Kind: outbox.WebKindAlignBase, Fingerprint: fp, CredentialID: "Y3JlZA",
		ChallengeInput: "WyJ4Il0", ClientDataJSON: "e30", AuthenticatorData: "YXV0aA", Signature: "c2ln", CreatedAt: t0}
	put := func(w outbox.WebApproval) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.InsertWebApproval(w) })
	}
	if err := put(w); err != nil {
		t.Fatalf("align_base: %v", err)
	}
	// The rules stay: one row an approval, a fingerprint for the kind, no other kind.
	if err := put(w); err == nil {
		t.Error("a second record of one approval was taken")
	}
	w.ApprovalID, w.Fingerprint = "apv_4", ""
	if err := put(w); err == nil {
		t.Error("align_base without a fingerprint was taken")
	}
	for _, q := range []string{
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at,
  kind) VALUES ('apv_5', 'x', 'x', 'x', 'x', 'x', '` + at + `', 'other')`,
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at,
  fingerprint) VALUES ('apv_6', 'x', 'x', 'x', 'x', 'x', '` + at + `', 'short')`,
		`INSERT INTO web_approvals (approval_id, challenge_input, client_data_json, authenticator_data, signature, created_at)
  VALUES ('apv_7', 'x', 'x', 'x', 'x', '` + at + `')`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("taken: %s", q)
		}
	}
	if got := rowsDump(t, s, `SELECT kind FROM web_approvals WHERE approval_id = 'apv_1'`); !strings.Contains(got, "outbox") {
		t.Errorf("the kind of a row before 14's column = %q", got)
	}
}
