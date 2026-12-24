package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 16 (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 1 章): thread_marks,
// changes.seen_head_oid and comments.imported_at. The rows before it stay as they were;
// a thread with no unseen comment is taken as seen at the migration; the foreign keys hold.
func TestMigration16MarksAndKeepsTheRows(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 16 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:15])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	insertOldChange(t, s, chg1, "feat/x")
	ts := fmtTime(t0)
	const th2 = "th_01J00000000000000000000002"
	for _, id := range []string{th1, th2} {
		if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin)
  VALUES (?, ?, 'open', 'user:tui', ?, ?, 'github')`, id, chg1, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	// th1 has an unseen comment, th2 only seen ones.
	for _, c := range []struct {
		id, th string
		seen   int
	}{{cm1, th1, 0}, {cm2, th2, 1}} {
		if _, err := s.db.Exec(`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, seen)
  VALUES (?, ?, 'github:alice', 'sent_local', '本文', ?, ?, 'github', ?)`, c.id, c.th, ts, ts, c.seen); err != nil {
			t.Fatal(err)
		}
	}
	rowsOf := func(s *Store) string {
		var out string
		if err := s.db.QueryRow(`SELECT group_concat(id || '|' || thread_id || '|' || author || '|' || body || '|' || seen || '|' || created_at, ';')
  FROM (SELECT * FROM comments ORDER BY id)`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out + "#" + changeRow(t, s, chg1)
	}
	before := rowsOf(s)
	s.Close()

	o.migs = all
	start := time.Now().UTC().Add(-time.Second)
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if after := rowsOf(s); after != before {
		t.Errorf("rows changed:\n%s\n%s", before, after)
	}
	var fk int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&fk); err != nil || fk != 0 {
		t.Errorf("foreign_key_check = %d, %v", fk, err)
	}
	var marks map[review.ThreadID]review.ThreadMark
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		marks, err = tx.ThreadMarks(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := marks[th1]; ok {
		t.Errorf("a thread with an unseen comment got seen_at: %+v", marks[th1])
	}
	m, ok := marks[th2]
	if !ok || m.SeenAt.Before(start) || m.SeenAt.After(time.Now().Add(time.Second)) {
		t.Errorf("th2's mark = %+v, %v (want seen at the migration)", m, ok)
	}
	var imported, seenHead any
	if err := s.db.QueryRow(`SELECT c.imported_at, ch.seen_head_oid FROM comments c, changes ch WHERE c.id = ? AND ch.id = ?`, cm1, chg1).
		Scan(&imported, &seenHead); err != nil || imported != nil || seenHead != nil {
		t.Errorf("new columns = %v, %v, %v (want NULL)", imported, seenHead, err)
	}
}

// The marks are written and read back; a value not of its form is read as none; deleting
// a thread deletes its marks (the foreign key).
func TestThreadMarksPutAndDelete(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	th := review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		if err := tx.PutTouched(th1, oid("c"), oid("d")); err != nil {
			return err
		}
		return tx.PutTouched(th1, "", oid("e")) // keeps touched
	}); err != nil {
		t.Fatal(err)
	}
	read := func() review.ThreadMark {
		t.Helper()
		var m map[review.ThreadID]review.ThreadMark
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			m, err = tx.ThreadMarks(chg1)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return m[th1]
	}
	if m := read(); m.TouchedOID != oid("c") || m.TouchedSeen || m.CheckedOID != oid("e") {
		t.Errorf("mark = %+v", m)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSeen(th1, t0) }); err != nil {
		t.Fatal(err)
	}
	if m := read(); !m.SeenAt.Equal(t0) || !m.TouchedSeen {
		t.Errorf("after PutSeen: %+v", m)
	}
	// A second check that found the same commit (two syncs racing) keeps the look; a new
	// commit is not looked at.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutTouched(th1, oid("c"), oid("f")) }); err != nil {
		t.Fatal(err)
	}
	if m := read(); !m.TouchedSeen || m.CheckedOID != oid("f") {
		t.Errorf("the same touched again: %+v", m)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutTouched(th1, oid("a"), oid("a")) }); err != nil {
		t.Fatal(err)
	}
	if m := read(); m.TouchedSeen || m.TouchedOID != oid("a") {
		t.Errorf("a new touched: %+v", m)
	}
	if _, err := s.db.Exec(`UPDATE thread_marks SET touched_oid = 'not-an-oid', checked_oid = 'x'`); err != nil {
		t.Fatal(err)
	}
	if m := read(); m.TouchedOID != "" || m.CheckedOID != "" {
		t.Errorf("a value not of its form was read: %+v", m)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteThread(th1) }); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM thread_marks`).Scan(&n); err != nil || n != 0 {
		t.Errorf("marks left = %d, %v", n, err)
	}
}
