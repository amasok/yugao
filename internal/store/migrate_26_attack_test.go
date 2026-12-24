package store

import (
	"strings"
	"testing"
)

// Migration 26's edges (#243): no events left, none ever, the longest notes, and the reads
// of the conversation.

// migrate26 opens path with the migrations up to 26.
func migrate26(t *testing.T, all []string, path string) *Store {
	t.Helper()
	s, err := under(all[:26]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if v := userVersion(t, s); v != 26 {
		t.Fatalf("user_version = %d", v)
	}
	return s
}

// sqlite_sequence has events' next seq only while the events table is empty: the next event
// is 4, not 1, and there is one row for events (not events_v2); the epoch stays.
func TestMigration26EmptyEventsKeepNextSeq(t *testing.T) {
	t.Parallel()
	all := migrations
	_, path := store25(t, false)
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	epoch := rowsDump(t, s, `SELECT * FROM event_meta`)
	if _, err := s.db.Exec(`DELETE FROM events`); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name = 'events'`); got != "name=events|seq=3|\n" {
		t.Fatalf("before: %q", got)
	}
	s.Close()

	s = migrate26(t, all, path)
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM events`); got != "n=0|\n" {
		t.Fatalf("events: %q", got)
	}
	if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "name=events|seq=3|\n" {
		t.Errorf("sqlite_sequence: %q", got)
	}
	if got := rowsDump(t, s, `SELECT * FROM event_meta`); got != epoch {
		t.Errorf("event_meta: %q, want %q", got, epoch)
	}
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, count, by) VALUES ('x','thread_handed','` + chg1 + `',1,'user')`); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT seq FROM events`); got != "seq=4|\n" {
		t.Errorf("next seq: %q", got)
	}
	if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "name=events|seq=4|\n" {
		t.Errorf("sqlite_sequence after: %q", got)
	}
}

// A store that never had an event: no sqlite_sequence row of events, and the first event is 1
// with one row only after it.
func TestMigration26NoEventsEver(t *testing.T) {
	t.Parallel()
	all := migrations
	path := t.TempDir() + "/s.db"
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT name FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "" {
		t.Fatalf("before: %q", got)
	}
	s.Close()
	s = migrate26(t, all, path)
	// SQLite may write a row of seq 0 for the copy; never a row for events_v2 or a seq above 0.
	if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "" && got != "name=events|seq=0|\n" {
		t.Errorf("sqlite_sequence appeared: %q", got)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM message_reads`); got != "n=0|\n" {
		t.Errorf("message_reads: %q", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, count, by) VALUES ('x','thread_handed','` + chg1 + `',1,'user')`); err != nil {
			t.Fatal(err)
		}
	}
	if got := rowsDump(t, s, `SELECT group_concat(seq) AS s FROM events`); got != "s=1,2|\n" {
		t.Errorf("seqs: %q", got)
	}
	if got := rowsDump(t, s, `SELECT name, seq FROM sqlite_sequence WHERE name LIKE 'events%'`); got != "name=events|seq=2|\n" {
		t.Errorf("sqlite_sequence: %q", got)
	}
}

// Rows at the edges of their CHECKs are copied as they are: a note of 2048 bytes in 3-byte
// letters, a result of 4096 bytes, NULLs kept NULL, the threads' JSON as written.
func TestMigration26CopiesTheEdges(t *testing.T) {
	t.Parallel()
	all := migrations
	_, path := store25(t, false)
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	note := strings.Repeat("あ", 682) + "ab" // 2048 bytes
	res := strings.Repeat("x", 4096)
	if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, result_note, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000E',?,'reply',?,'["th_1","th_2"]','o','failed',?,'user:tui','t','t')`, chg2, note, res); err != nil {
		t.Fatal(err)
	}
	const q = `SELECT id, kind, length(CAST(note AS BLOB)) AS nb, note, threads, taken_by IS NULL AS tn, worktree IS NULL AS wn,
  result_oid IS NULL AS rn, length(result_note) AS rl, accepted_oid IS NULL AS an FROM agent_requests ORDER BY id`
	before := rowsDump(t, s, q)
	s.Close()
	s = migrate26(t, all, path)
	if got := rowsDump(t, s, q); got != before {
		t.Errorf("rows changed:\n%s\nwant\n%s", got, before)
	}
	if !strings.Contains(before, "nb=2048|") || !strings.Contains(before, "rl=4096|") {
		t.Fatalf("the edges were not in the rows: %s", before)
	}
	// The new CHECKs still hold at the edges.
	if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000F',?,'ask',?,'[]','o','queued','user:tui','t','t')`, chg2, note+"b"); err == nil {
		t.Error("a note of 2049 bytes")
	}
	if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000F',?,'ask',?,'[]','o','queued','agent:cli','t','t')`, chg2, "x"); err == nil {
		t.Error("an agent as the asker")
	}
	if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_01J0000000000000000000000F','chg_nothere','ask','x','[]','o','queued','user:tui','t','t')`); err == nil {
		t.Error("a request of a change that is not there (foreign key)")
	}
	if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE name LIKE '%\_v2' ESCAPE '\'`); got != "" {
		t.Errorf("a _v2 table is left: %q", got)
	}
}

// message_reads: only the changes with a message, the latest by the time (not by the id or
// the order written), and the table refers to changes.
func TestMigration26ReadsAreTheLastMessage(t *testing.T) {
	t.Parallel()
	all := migrations
	_, path := store25(t, false)
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg3, "feat/c")) }); err != nil {
		t.Fatal(err)
	}
	// Written last, but the oldest: the max stays msg_2's.
	if _, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('msg_9','` + chg1 + `','user:tui','z','2025-01-01T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = migrate26(t, all, path)
	want := "change_id=" + chg1 + "|read_at=2026-01-03T00:00:00.000000000Z|\nchange_id=" + chg2 + "|read_at=2026-01-01T00:00:00.000000000Z|\n"
	if got := rowsDump(t, s, `SELECT * FROM message_reads ORDER BY change_id`); got != want {
		t.Errorf("message_reads:\n%s\nwant\n%s", got, want)
	}
	if _, err := s.db.Exec(`INSERT INTO message_reads (change_id, read_at) VALUES ('chg_nothere','t')`); err == nil {
		t.Error("a read of a change that is not there")
	}
	if _, err := s.db.Exec(`INSERT INTO message_reads (change_id, read_at) VALUES ('` + chg3 + `','')`); err == nil {
		t.Error("an empty read_at")
	}
	if _, err := s.db.Exec(`INSERT INTO message_reads (change_id, read_at) VALUES ('` + chg3 + `','` + strings.Repeat("x", 41) + `')`); err == nil {
		t.Error("a read_at of 41 characters")
	}
	if _, err := s.db.Exec(`INSERT INTO message_reads (change_id, read_at) VALUES ('` + chg1 + `','x')`); err == nil {
		t.Error("a second read of a change")
	}
}

// A created_at that message_reads' CHECK refuses (a .git rewritten by hand: empty, over 40
// characters, not text) is skipped, not a rolled back migration that leaves the store
// unopenable: a change with only such messages gets no read, and the others' max ignores it.
func TestMigration26SkipsBadMessageTimes(t *testing.T) {
	t.Parallel()
	all := migrations
	_, path := store25(t, false)
	s, err := under(all[:25]).openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg3, "feat/c")) }); err != nil {
		t.Fatal(err)
	}
	for i, at := range []string{`''`, `'` + strings.Repeat("z", 41) + `'`, `X'7A7A'`} {
		id := []string{"msg_a", "msg_b", "msg_c"}[i]
		chg := chg3
		if i == 1 {
			chg = chg1 // greater than chg1's real times: the max must not take it
		}
		if _, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, body, created_at) VALUES ('` + id + `','` + chg + `','user:tui','z',` + at + `)`); err != nil {
			t.Skipf("agent_messages refuses created_at %s itself: %v", at, err)
		}
	}
	s.Close()
	s = migrate26(t, all, path)
	want := "change_id=" + chg1 + "|read_at=2026-01-03T00:00:00.000000000Z|\nchange_id=" + chg2 + "|read_at=2026-01-01T00:00:00.000000000Z|\n"
	if got := rowsDump(t, s, `SELECT * FROM message_reads ORDER BY change_id`); got != want {
		t.Errorf("message_reads:\n%s\nwant\n%s", got, want)
	}
}
