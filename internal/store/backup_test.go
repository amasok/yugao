package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// A store of an older version is copied before it is migrated (ADR 0106 の 6), once, to a
// file only the user can read; a new store is not.
func TestBackupBeforeMigration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "yugao.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state,
  title, created_by, created_at, updated_at) VALUES ('chg_1', 'mine', 'main', 'feat/x', 'a', 'b', 'a', 'user', 'open', '題', 'agent:cli', 't', 't')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	copies, _ := filepath.Glob(filepath.Join(dir, BackupDir, "yugao-v1-*.db"))
	if len(copies) != 1 {
		t.Fatalf("copies = %q", copies)
	}
	fi, err := os.Stat(copies[0])
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the copy's mode: %v %v", fi.Mode(), err)
	}
	old, err := sql.Open("sqlite", "file:"+copies[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var v, n int
	if err := old.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
		t.Errorf("the copy's version = %d, %v", v, err)
	}
	if err := old.QueryRow("SELECT count(*) FROM changes").Scan(&n); err != nil || n != 1 {
		t.Errorf("the copy's changes = %d, %v", n, err)
	}

	// Up to date now: no second copy. A new store gets none.
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	openNew(t, filepath.Join(dir, "new.db"))
	all, _ := filepath.Glob(filepath.Join(dir, BackupDir, "*"))
	if len(all) != 1 {
		t.Errorf("copies = %q", all)
	}
}
