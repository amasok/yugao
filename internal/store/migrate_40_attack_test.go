package store

import (
	"path/filepath"
	"testing"
)

// Migration 40 makes outbox and events again. The edges: a store that never had an event,
// one whose events were all deleted, and a migration that fails half way.

const eventIn = `INSERT INTO events (at, kind, change_id, message, by) VALUES ('x','user_message',?,?,'user')`

func TestAttackMigration40EventsSequence(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		events int // written before 40, all deleted
		want   string
	}{
		"never had an event": {0, "seq=1|\n"},
		"all deleted":        {3, "seq=4|\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "s.db")
			s, err := openAt(39, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
				t.Fatal(err)
			}
			for range tc.events {
				if _, err := s.db.Exec(eventIn, chg1, msgA); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.db.Exec(`DELETE FROM events`); err != nil {
				t.Fatal(err)
			}
			const metaQ = `SELECT * FROM event_meta`
			meta := rowsDump(t, s, metaQ)
			s.Close()
			if s, err = openAt(40, path); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if got := rowsDump(t, s, metaQ); got != meta {
				t.Errorf("event_meta %q, want %q", got, meta)
			}
			if _, err := s.db.Exec(eventIn, chg1, msgA); err != nil {
				t.Fatal(err)
			}
			if got := rowsDump(t, s, `SELECT seq FROM events`); got != tc.want {
				t.Errorf("seq %q, want %q", got, tc.want)
			}
			if got := rowsDump(t, s, `SELECT count(*) AS n FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "n=1|\n" {
				t.Errorf("sqlite_sequence has %q rows of events", got)
			}
		})
	}
}

// A row the new table refuses, or a table in the way, leaves the store at 39 with every
// row, its indexes and no half-made table.
func TestAttackMigration40FailsKeepsStore(t *testing.T) {
	t.Parallel()
	const row = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('op_1','` + chg1 + `','apv_1','merge_pr',1,'merge_pr','{}','d','user:tui','t','U','me','done','t','t')`
	for name, spoil := range map[string]string{
		"a row the new outbox refuses": `PRAGMA ignore_check_constraints = ON; UPDATE outbox SET state = 'nonsense'; PRAGMA ignore_check_constraints = OFF`,
		"a row the new events refuses": `PRAGMA ignore_check_constraints = ON; UPDATE events SET kind = 'nonsense'; PRAGMA ignore_check_constraints = OFF`,
		"events_v5 is there":           `CREATE TABLE events_v5 (x)`,
		"outbox_v9 is there":           `CREATE TABLE outbox_v9 (x)`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "s.db")
			s, err := openAt(39, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(row); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(eventIn, chg1, msgA); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(spoil); err != nil {
				t.Fatal(err)
			}
			queries := []string{`SELECT * FROM outbox`, `SELECT * FROM events`,
				`SELECT seq FROM sqlite_sequence WHERE name = 'events'`,
				`SELECT name, sql FROM sqlite_master ORDER BY name`}
			var before []string
			for _, q := range queries {
				before = append(before, rowsDump(t, s, q))
			}
			s.Close()
			if s, err = openAt(40, path); err == nil {
				s.Close()
				t.Fatal("the migration passed")
			}
			if s, err = openAt(39, path); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if v := userVersion(t, s); v != 39 {
				t.Errorf("user_version = %d", v)
			}
			for i, q := range queries {
				if got := rowsDump(t, s, q); got != before[i] {
					t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
				}
			}
		})
	}
}
