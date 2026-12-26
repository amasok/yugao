package store

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 46 (#432, openspec/changes/archive/2026-12-26-diff-reading design-seen.md 4 章): the table file_seen,
// empty, and no other table changed.
func TestMigration46AddsFileSeen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(45, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	queries := []string{`SELECT * FROM changes`,
		`SELECT name, sql FROM sqlite_master WHERE tbl_name <> 'file_seen' ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	s.Close()
	if s, err = openAt(46, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if after := rowsDump(t, s, q); after != before[i] {
			t.Errorf("%s:\n%s\nwas\n%s", q, after, before[i])
		}
	}
	if v := userVersion(t, s); v != 46 {
		t.Errorf("user_version = %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM file_seen`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// A mark is one a file of a change: put again it is replaced, and taken off it is gone.
func TestSeenFiles(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	k1, k2, d1, d2 := [32]byte{1}, [32]byte{2}, [32]byte{0xff, 0xfe}, [32]byte{}
	if err := s.Update(ctx, func(tx *Tx) error {
		for i, id := range []string{chg1, chg2} {
			if err := tx.InsertChange(sampleChange(id, []string{"feat/a", "feat/b"}[i])); err != nil {
				return err
			}
		}
		for _, p := range []struct {
			id   review.ChangeID
			k, d [32]byte
		}{{chg1, k1, d1}, {chg1, k2, d1}, {chg1, k2, d2}, {chg2, k1, d2}} {
			if err := tx.PutSeenFile(p.id, p.k, p.d); err != nil {
				return err
			}
		}
		got, err := tx.SeenFiles(chg1)
		if err != nil || len(got) != 2 || got[k1] != d1 || got[k2] != d2 {
			t.Errorf("read = %v %v", got, err)
		}
		if err := tx.DeleteSeenFile(chg1, k1); err != nil {
			return err
		}
		if err := tx.DeleteSeenFile(chg1, k1); err != nil {
			t.Errorf("taken off twice: %v", err)
		}
		if got, err = tx.SeenFiles(chg1); err != nil || len(got) != 1 {
			t.Errorf("taken off = %v %v", got, err)
		}
		if got, err = tx.SeenFiles(chg2); err != nil || got[k1] != d2 {
			t.Errorf("another change's = %v %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A row not of its form (a file someone else wrote) is read as none, and a table of too many
// is read up to the limit.
func TestSeenFilesOfAnotherForm(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`PRAGMA ignore_check_constraints = ON`,
		`INSERT INTO file_seen VALUES ('` + chg1 + `', x'01', zeroblob(32)), ('` + chg1 + `', zeroblob(32), x'01'),
  ('` + chg1 + `', '01234567890123456789012345678901', zeroblob(32)), ('` + chg1 + `', randomblob(32), '01234567890123456789012345678901'),
  ('` + chg1 + `', randomblob(32), zeroblob(32))`,
		`PRAGMA ignore_check_constraints = OFF`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	conn.Close()
	read := func() (n int) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			got, err := tx.SeenFiles(chg1)
			n = len(got)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := read(); n != 1 {
		t.Errorf("%d rows read, want the one of its form", n)
	}
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
  INSERT INTO file_seen SELECT ?, randomblob(32), zeroblob(32) FROM n`, review.MaxSeenFiles+5, chg1); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != review.MaxSeenFiles {
		t.Errorf("%d rows read, want at most %d", n, review.MaxSeenFiles)
	}
}
