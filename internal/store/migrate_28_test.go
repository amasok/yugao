package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// Migration 28 (#263, openspec/changes/archive/2026-12-22-user-message-event design.md 4 章): events made
// again with user_message, plan_accepted and message. The rows, their seq, the next one and
// the epoch stay (a cursor kept before reads on), and a message not of its form is refused.
func TestMigration28KeepsEvents(t *testing.T) {
	const cols = `seq, at, kind, change_id, approval, reason, request, request_kind, count, by`
	for name, c := range map[string]struct {
		del       string // what of the 5 rows was deleted before
		seq, next string
	}{
		"kept":            {"", "5", "6"},
		"top seq deleted": {"DELETE FROM events WHERE seq = 5", "5", "6"},
		"all deleted":     {"DELETE FROM events", "5", "6"},
	} {
		t.Run(name, func(t *testing.T) {
			all := migrations
			if len(all) < 28 {
				t.Fatalf("%d migrations", len(all))
			}
			withMigrations(t, all[:27])
			path := filepath.Join(t.TempDir(), "s.db")
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, approval, reason, request, request_kind, count, by) VALUES
  ('2026-01-01T00:00:00Z','thread_handed','` + chg1 + `',NULL,NULL,NULL,NULL,2,'user'),
  ('2026-01-02T00:00:00Z','approval_queued','` + chg1 + `','edit_pr',NULL,NULL,NULL,0,'agent'),
  ('2026-01-03T00:00:00Z','approval_failed','` + chg2 + `','merge_pr','held',NULL,NULL,0,'user'),
  ('2026-01-04T00:00:00Z','approval_sent','` + chg1 + `','respond_pr',NULL,NULL,NULL,3,'user'),
  ('2026-01-05T00:00:00Z','agent_request','` + chg1 + `',NULL,NULL,'` + reqA + `','ask',0,'user')`); err != nil {
				t.Fatal(err)
			}
			if c.del != "" {
				if _, err := s.db.Exec(c.del); err != nil {
					t.Fatal(err)
				}
			}
			const evQ, metaQ = `SELECT ` + cols + ` FROM events ORDER BY seq`, `SELECT * FROM event_meta`
			evs, meta := rowsDump(t, s, evQ), rowsDump(t, s, metaQ)
			s.Close()

			migrations = all[:28]
			if s, err = Open(ctx, path); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if v := userVersion(t, s); v != 28 {
				t.Fatalf("user_version = %d", v)
			}
			if got := rowsDump(t, s, evQ); got != evs {
				t.Errorf("events:\n%s\nwant\n%s", got, evs)
			}
			if got := rowsDump(t, s, metaQ); got != meta {
				t.Errorf("event_meta: %q, want %q", got, meta)
			}
			if got := rowsDump(t, s, `SELECT count(message) AS n FROM events`); got != "n=0|\n" {
				t.Errorf("messages of the rows before: %q", got)
			}
			if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "name=events|seq="+c.seq+"|\n" {
				t.Errorf("sqlite_sequence: %q", got)
			}
			for _, bad := range []string{"token is xxx", "req_01J0000000000000000000000A", "msg_" + strings.Repeat("a", 61)} {
				if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, message, by) VALUES ('x','user_message',?,?,'user')`, chg1, bad); err == nil || !strings.Contains(err.Error(), "CHECK") {
					t.Errorf("message %q: %v", bad, err)
				}
			}
			if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, message, by) VALUES ('x','plan_accepted',?,?,'user')`, chg1, msgA); err != nil {
				t.Fatal(err)
			}
			if got := rowsDump(t, s, `SELECT max(seq) AS hi FROM events`); got != "hi="+c.next+"|\n" {
				t.Errorf("next seq: %q, want %s", got, c.next)
			}
		})
	}
}
