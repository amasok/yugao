package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// Migration 26 (#243・#246, openspec/changes/archive/2026-12-22-agent-watch design.md 6 章): agent_requests and
// events made again with ask in their kinds, and message_reads.

// store25 is a store at migration 25 (the migrations after it not this test's) with a
// change, two requests, three events (the last deleted when dropTop) and messages.
func store25(t *testing.T, dropTop bool) (*Store, string) {
	t.Helper()
	all := migrations
	if len(all) < 26 {
		t.Fatalf("%d migrations", len(all))
	}
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	ts1, ts2, ts3 := "2026-01-01T00:00:00.000000000Z", "2026-01-02T00:00:00.000000000Z", "2026-01-03T00:00:00.000000000Z"
	for _, q := range []string{
		`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, taken_by, taken_at, worktree,
  result_oid, result_note, created_by, created_at, updated_at, accepted_oid, pushed_oid)
  VALUES ('req_01J0000000000000000000000A','` + chg1 + `','fix','n','["th_1"]','o','done','agent:cli','` + ts1 + `','/w',
  'r','rn','user:tui','` + ts1 + `','` + ts2 + `','acc','push')`,
		`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000B','` + chg1 + `','review','','[]','o','queued','user:tui','` + ts1 + `','` + ts1 + `')`,
		`INSERT INTO events (at, kind, change_id, count, by) VALUES ('` + ts1 + `','thread_handed','` + chg1 + `',2,'user')`,
		`INSERT INTO events (at, kind, change_id, request, request_kind, count, by)
  VALUES ('` + ts1 + `','agent_request','` + chg1 + `','req_01J0000000000000000000000A','fix',1,'user')`,
		`INSERT INTO events (at, kind, change_id, approval, reason, by) VALUES ('` + ts1 + `','approval_failed','` + chg1 + `','merge_pr','held','agent')`,
		`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('msg_1','` + chg1 + `','user:tui','a','` + ts1 + `')`,
		`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('msg_2','` + chg1 + `','agent:cli','b','` + ts3 + `')`,
		`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('msg_3','` + chg1 + `','user:tui','c','` + ts2 + `')`,
		`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('msg_4','` + chg2 + `','user:tui','d','` + ts1 + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	if dropTop {
		if _, err := s.db.Exec(`DELETE FROM events WHERE seq = 3`); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	return s, path
}

// The rows of both tables, their seq and the next one, the epoch and the indexes stay;
// ask goes in and another kind does not; message_reads holds each change's last message.
func TestMigration26KeepsRows(t *testing.T) {
	t.Parallel()
	for _, dropTop := range []bool{false, true} {
		t.Run(map[bool]string{false: "kept", true: "top seq deleted"}[dropTop], func(t *testing.T) {
			all := migrations
			_, path := store25(t, dropTop)
			s, err := under(all[:25]).openPath(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			const reqQ = `SELECT * FROM agent_requests ORDER BY id`
			const evQ = `SELECT * FROM events ORDER BY seq`
			const metaQ = `SELECT * FROM event_meta`
			reqs, evs, meta := rowsDump(t, s, reqQ), rowsDump(t, s, evQ), rowsDump(t, s, metaQ)
			seq := rowsDump(t, s, `SELECT seq FROM sqlite_sequence WHERE name = 'events'`)
			s.Close()

			s, err = under(all[:26]).openPath(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if userVersion(t, s) != 26 {
				t.Fatalf("user_version = %d", userVersion(t, s))
			}
			for _, c := range []struct{ q, want string }{{reqQ, reqs}, {evQ, evs}, {metaQ, meta}} {
				if got := rowsDump(t, s, c.q); got != c.want {
					t.Errorf("%s:\n%s\nwant\n%s", c.q, got, c.want)
				}
			}
			if seq != "seq=3|\n" {
				t.Fatalf("seq before = %q", seq)
			}
			if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "name=events|seq=3|\n" {
				t.Errorf("sqlite_sequence: %q", got)
			}
			if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'agent_requests' AND sql IS NOT NULL`); got != "name=agent_requests_change|\n" {
				t.Errorf("indexes: %q", got)
			}
			// The next seq is 4, never one used before.
			if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, request, request_kind, count, by)
  VALUES ('x','agent_request','` + chg1 + `','req_01J0000000000000000000000C','ask',0,'user')`); err != nil {
				t.Fatal(err)
			}
			if got := rowsDump(t, s, `SELECT max(seq) AS hi FROM events`); got != "hi=4|\n" {
				t.Errorf("next seq: %q", got)
			}
			if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000C','` + chg2 + `','ask','x','[]','o','queued','user:tui','t','t')`); err != nil {
				t.Errorf("ask: %v", err)
			}
			if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000D','` + chg2 + `','other','x','[]','o','queued','user:tui','t','t')`); err == nil || !strings.Contains(err.Error(), "CHECK") {
				t.Errorf("another kind: %v", err)
			}
			if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, request, request_kind, count, by)
  VALUES ('x','agent_request','` + chg1 + `','req_01J0000000000000000000000D','other',0,'user')`); err == nil || !strings.Contains(err.Error(), "CHECK") {
				t.Errorf("another event kind: %v", err)
			}
			want := "change_id=" + chg1 + "|read_at=2026-01-03T00:00:00.000000000Z|\nchange_id=" + chg2 + "|read_at=2026-01-01T00:00:00.000000000Z|\n"
			if got := rowsDump(t, s, `SELECT * FROM message_reads ORDER BY change_id`); got != want {
				t.Errorf("message_reads:\n%s\nwant\n%s", got, want)
			}
			if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
				t.Errorf("foreign_key_check: %q", got)
			}
		})
	}
}
