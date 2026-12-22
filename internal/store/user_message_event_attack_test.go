package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the events of #263 in the store: a row of user_message or plan_accepted written
// over from outside is not read, and migration 28 on stores of odd shapes.

// Rows a sandbox may write past the CHECKs: only the one of its fields is read, so no text
// put in message (or beside it) reaches a reader.
func TestAttackMessageEventRowsTampered(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	db := s.db
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	const at = "2026-01-01T00:00:00Z"
	add := func(kind string, message, by, request, approval any, count int) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, `INSERT INTO events (at, kind, change_id, message, by, request, approval, count)
  VALUES (?,?,?,?,?,?,?,?)`, at, kind, chg1, message, by, request, approval, count); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"user_message", "plan_accepted"} {
		for _, m := range []any{
			nil, "", "msg_token is xxx", "msg_" + strings.Repeat("A", 200), msgA + " token is xxx", msgA + "\n", msgA + "\x1b[2J",
			msgA + "\x00xxx", []byte("msg_xxx"), "th_01J00000000000000000000001", strings.ToLower(msgA), 42,
		} {
			add(kind, m, "user", nil, nil, 0)
		}
		add(kind, msgA, "agent", nil, nil, 0)
		add(kind, msgA, "user:tui xxx", nil, nil, 0)
		add(kind, msgA, "user", "xxx", nil, 0)
		add(kind, msgA, "user", nil, "publish_pr", 0)
		add(kind, msgA, "user", nil, nil, 1)
	}
	// message beside another kind's fields.
	add("thread_handed", msgA, "user", nil, nil, 1)
	add("thread_handed", "token is xxx", "user", nil, nil, 1)
	add("user_message", msgA, "user", nil, nil, 0) // the one good row

	var got []Event
	if err := s.View(context.Background(), func(tx *Tx) error {
		var err error
		got, _, err = tx.Events(0, MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// SQLite's substr stops at a NUL, so msgA with a NUL and more is read as msgA alone: two
	// such rows and the good one. What matters is that no text put there comes through.
	if len(got) == 0 || got[len(got)-1].Message != msgA {
		t.Fatalf("the good row: %+v", got)
	}
	for _, e := range got {
		if e.Kind != review.EventUserMessage && e.Kind != review.EventPlanAccepted || e.Message != msgA || !review.ValidEvent(e) {
			t.Errorf("read: %+v", e)
		}
	}
	if len(got) != 3 {
		t.Errorf("%d rows read: %+v", len(got), got)
	}
}

// openAt opens the store at path with the first n migrations.
func openAt(t *testing.T, all []string, n int, path string) (*Store, error) {
	t.Helper()
	migrations = all[:n]
	return Open(ctx, path)
}

// A store of 27 that never had an event: the first of the new version is seq 1, and the epoch
// stays.
func TestAttackMigration28NeverHadEvents(t *testing.T) {
	all := migrations
	withMigrations(t, all[:27])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(t, all, 27, path)
	if err != nil {
		t.Fatal(err)
	}
	const metaQ = `SELECT * FROM event_meta`
	meta := rowsDump(t, s, metaQ)
	s.Close()
	if s, err = openAt(t, all, 28, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rowsDump(t, s, metaQ); got != meta {
		t.Errorf("event_meta %q, want %q", got, meta)
	}
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, message, by) VALUES ('x','user_message',?,?,'user')`, chg1, msgA); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT seq FROM events`); got != "seq=1|\n" {
		t.Errorf("first seq %q", got)
	}
}

// A migration 28 that fails half way (a row the new table refuses, or a table in the way)
// leaves the store at 27 with its events, its next seq and its epoch.
func TestAttackMigration28FailsKeepsStore(t *testing.T) {
	for name, spoil := range map[string]string{
		"a row the new table refuses": `PRAGMA ignore_check_constraints = ON;
  INSERT INTO events (at, kind, change_id, by) VALUES ('x','nonsense','` + chg1 + `','user')`,
		"events_v3 is there": `CREATE TABLE events_v3 (x)`,
	} {
		t.Run(name, func(t *testing.T) {
			all := migrations
			withMigrations(t, all[:27])
			path := filepath.Join(t.TempDir(), "s.db")
			s, err := openAt(t, all, 27, path)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := s.db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := conn.ExecContext(ctx, `INSERT INTO events (at, kind, change_id, count, by)
  VALUES ('2026-01-01T00:00:00Z','thread_handed','`+chg1+`',2,'user')`); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.ExecContext(ctx, spoil); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = OFF`); err != nil {
				t.Fatal(err)
			}
			conn.Close()
			qs := []string{
				`SELECT * FROM events ORDER BY seq`, `SELECT * FROM event_meta`,
				`SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`,
				`SELECT name, sql FROM sqlite_master WHERE name LIKE 'events%' ORDER BY name`,
			}
			var before []string
			for _, q := range qs {
				before = append(before, rowsDump(t, s, q))
			}
			s.Close()

			if s2, err := openAt(t, all, 28, path); err == nil {
				s2.Close()
				t.Fatal("migrated")
			}
			if s, err = openAt(t, all, 27, path); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if v := userVersion(t, s); v != 27 {
				t.Errorf("user_version %d", v)
			}
			for i, q := range qs {
				if got := rowsDump(t, s, q); got != before[i] {
					t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
				}
			}
		})
	}
}

// A cursor of the old version reads on through Events after the migration: the rows after it,
// and nothing twice; one at the last seq gets only what is added since.
func TestAttackMigration28CursorReadsOn(t *testing.T) {
	all := migrations
	withMigrations(t, all[:27])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(t, all, 27, path)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, count, by)
  VALUES ('2026-01-01T00:00:00Z','thread_handed',?,1,'user')`, chg1); err != nil {
			t.Fatal(err)
		}
	}
	// The top two are gone (the next seq is still past them).
	if _, err := s.db.Exec(`DELETE FROM events WHERE seq > 3`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = openAt(t, all, 28, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := func(seq int64) (seqs []int64) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			es, _, err := tx.Events(seq, MaxEventsRead)
			for _, e := range es {
				seqs = append(seqs, e.Seq)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return seqs
	}
	if got := after(1); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("after 1: %v", got)
	}
	if got := after(5); len(got) != 0 {
		t.Errorf("after 5: %v", got)
	}
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, message, by)
  VALUES ('2026-01-01T00:00:00Z','user_message',?,?,'user')`, chg1, msgA); err != nil {
		t.Fatal(err)
	}
	if got := after(5); len(got) != 1 || got[0] != 6 {
		t.Errorf("after 5, one added: %v", got)
	}
}
