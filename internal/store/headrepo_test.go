package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 12 (#42 の 5): changes take head_repo, the head's repository of another
// person's pull request from a fork; the rows before it keep everything and have ''.

func headRepoColumn(t *testing.T, s *Store) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('changes') WHERE name = 'head_repo'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestMigration12AddsHeadRepoAndKeepsTheChanges(t *testing.T) {
	all := migrations
	if len(all) < 12 {
		t.Fatalf("%d migrations", len(all))
	}
	withMigrations(t, all[:11])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if headRepoColumn(t, s) {
		t.Fatal("head_repo before migration 12")
	}
	// Written as a build of version 11 writes it (no head_repo).
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round,
  state, title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at)
  VALUES (?, 'theirs', 'main', 'fix', ?, ?, ?, 'user', 0, 'open', '題', '', 2, 'PR_x', 'https://github.com/octo/hello/pull/2',
  'user:tui', ?, ?)`, chg1, oid("a"), oid("b"), oid("a"), ts, ts); err != nil {
		t.Fatal(err)
	}
	before := changeRow(t, s, chg1)
	s.Close()

	migrations = all
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) || !headRepoColumn(t, s) {
		t.Fatalf("user_version = %d, column %v", userVersion(t, s), headRepoColumn(t, s))
	}
	after, err := readChange(s, chg1)
	if err != nil {
		t.Fatal(err)
	}
	if got := changeRow(t, s, chg1); got != before {
		t.Errorf("the row changed:\n%s\n%s", before, got)
	}
	if after.HeadRepo != "" || after.HeadLabel() != "fix" || after.HeadBranch != "fix" || after.PRNumber != 2 {
		t.Errorf("the change read: %+v", after)
	}
	// A fork's is written and read back, and shown as owner:branch.
	c := sampleChange(chg2, "feat/y")
	c.Role, c.PRNumber, c.HeadRepo, c.PRLinkSig = review.RoleTheirs, 3, "alice/hello", "sig"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertTheirs(c) }); err != nil {
		t.Fatal(err)
	}
	got, err := readChange(s, chg2)
	if err != nil || got.HeadRepo != "alice/hello" || got.HeadLabel() != "alice:feat/y" {
		t.Errorf("fork = %q %q, %v", got.HeadRepo, got.HeadLabel(), err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetHeadRepo(chg1, "bob/hello") }); err != nil {
		t.Fatal(err)
	}
	if got, _ := readChange(s, chg1); got.HeadLabel() != "bob:fix" {
		t.Errorf("after SetHeadRepo: %q", got.HeadLabel())
	}
	// Too long a value is refused by the table.
	if _, err := s.db.Exec(`UPDATE changes SET head_repo = ? WHERE id = ?`, strings.Repeat("a", 201), chg1); err == nil {
		t.Error("a head_repo of 201 bytes was taken")
	}
}

// One's own change is never given a head repository.
func TestSetHeadRepoOnlyOfTheirs(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetHeadRepo(chg1, "alice/hello") }); err == nil {
		t.Error("SetHeadRepo of one's own change succeeded")
	}
}

// An older yugao (version 11) refuses the store of version 12.
func TestMigration12StoreRefusedByAnOlderBuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	s := openNew(t, path)
	s.Close()
	withMigrations(t, migrations[:11])
	if s, err := Open(ctx, path); !errors.Is(err, ErrNewerSchema) {
		if err == nil {
			s.Close()
		}
		t.Fatalf("err = %v, want ErrNewerSchema", err)
	}
}

// Migration 12 failing on the cross view's way leaves the store at version 11 as it was,
// with a copy made before it.
func TestMigration12FailureLeavesVersion11(t *testing.T) {
	all := migrations
	withMigrations(t, all[:11])
	c := gitDir(t, false)
	s, err := OpenInRepo(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	insertOldChange(t, s, chg1, "feat/x")
	before := changeRow(t, s, chg1)
	s.Close()
	os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	// 12 runs, then a step after it fails: 12 is undone with it.
	migrations = append(append([]string{}, all...), "CREATE TABLE broken (")
	_, err = OpenMigrateFrom(ctx, c, 11)
	var me *MigrateError
	if !errors.As(err, &me) || me.Reached != 11 || me.Step != len(all)+1 {
		t.Fatalf("err = %#v", err)
	}
	migrations = all[:11]
	s, err = OpenInRepo(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != 11 || headRepoColumn(t, s) {
		t.Errorf("user_version = %d, column %v", userVersion(t, s), headRepoColumn(t, s))
	}
	if got := changeRow(t, s, chg1); got != before {
		t.Errorf("the row changed:\n%s\n%s", before, got)
	}
	if ents, _ := os.ReadDir(filepath.Join(c, DirName, BackupDir)); len(ents) == 0 {
		t.Error("no copy was made before migrating")
	}
}

// insertOldChange writes sampleChange(id, head) with the columns of a store before 12
// (this build's InsertChange writes head_repo too).
func insertOldChange(t *testing.T, s *Store, id, head string) {
	t.Helper()
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round,
  state, title, body, created_by, created_at, updated_at)
  VALUES (?, 'mine', 'main', ?, ?, ?, ?, 'user', 0, 'open', '題', '', 'agent:cli', ?, ?)`,
		id, head, oid("a"), oid("b"), oid("a"), ts, ts); err != nil {
		t.Fatal(err)
	}
}

// changeRow is the columns a store of version 11 has of change id, joined.
func changeRow(t *testing.T, s *Store, id string) string {
	t.Helper()
	var out string
	if err := s.db.QueryRow(`SELECT id || '|' || role || '|' || base_branch || '|' || head_branch || '|' || start_oid || '|' ||
  base_oid || '|' || head_oid || '|' || turn || '|' || round || '|' || state || '|' || title || '|' || body || '|' ||
  ifnull(pr_number, '-') || '|' || ifnull(pr_node_id, '-') || '|' || ifnull(pr_url, '-') || '|' || created_by || '|' || created_at || '|' || updated_at
  FROM changes WHERE id = ?`, id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func readChange(s *Store, id string) (review.Change, error) {
	var c review.Change
	err := s.View(ctx, func(tx *Tx) error {
		var err error
		c, err = tx.Change(id)
		return err
	})
	return c, err
}
