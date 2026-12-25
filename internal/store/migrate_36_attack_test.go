package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// Migration 36 failing part way (a row the new table refuses, so the copy stops after the
// new table is made): the store stays at 35 with every row and no half made table, and
// migrates once the row is as it should be.
func TestAttackMigration36FailsAndRunsAgain(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(35, path)
	if err != nil {
		t.Fatal(err)
	}
	s.db.SetMaxOpenConns(1) // (the PRAGMA is one connection's)
	for _, q := range []string{
		`PRAGMA ignore_check_constraints = 1`,
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at)
  VALUES ('apv_1', 'a', 'b', 'c', 'd', 'e', '` + fmtTime(t0) + `')`,
		`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at,
  kind) VALUES ('apv_2', 'a', 'b', 'c', 'd', 'e', '` + fmtTime(t0) + `', 'other')`,
		`PRAGMA ignore_check_constraints = 0`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const all = `SELECT * FROM web_approvals ORDER BY approval_id`
	before := rowsDump(t, s, all)
	s.Close()

	if s, err = openAt(36, path); err == nil {
		s.Close()
		t.Fatal("migrated with a row the new table refuses")
	}
	if s, err = openAt(35, path); err != nil {
		t.Fatalf("the store after the failure: %v", err)
	}
	if after := rowsDump(t, s, all); after != before {
		t.Errorf("rows = %s, were %s", after, before)
	}
	if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE name LIKE 'web_approvals%'`); strings.Contains(got, "v2") {
		t.Errorf("tables left: %s", got)
	}
	if _, err := s.db.Exec(`DELETE FROM web_approvals WHERE approval_id = 'apv_2'`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = openAt(36, path); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
	defer s.Close()
	if got := rowsDump(t, s, all); !strings.Contains(got, "apv_1") || strings.Contains(got, "apv_2") {
		t.Errorf("rows = %s", got)
	}
}
