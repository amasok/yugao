//go:build !windows

package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 16 and the marks, attacked (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 1 章).

// Which threads get seen_at at the migration: exactly those with no comment of seen = 0
// (a thread with no comment at all included); and the other rows are not touched, a
// second opening does not give the rest one.
func TestAttackMigration16SeenAtRules(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:15])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	insertOldChange(t, s, chg1, "feat/x")
	ts := fmtTime(t0)
	ids := map[string]string{
		"empty": "th_01J00000000000000000000A01", "allSeen": "th_01J00000000000000000000A02",
		"oneUnseen": "th_01J00000000000000000000A03", "mixed": "th_01J00000000000000000000A04",
		"agentUnseen": "th_01J00000000000000000000A05", "userDraftUnseen": "th_01J00000000000000000000A06",
	}
	for _, id := range ids {
		if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin)
  VALUES (?, ?, 'open', 'user:tui', ?, ?, 'local')`, id, chg1, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	add := func(th, author, state string, seen int) {
		n++
		if _, err := s.db.Exec(`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, seen)
  VALUES (?, ?, ?, ?, 'b', ?, ?, ?)`, "cm_01J0000000000000000000"+strings.Repeat("0", 2)+string(rune('A'+n)), th, author, state, ts, ts, seen); err != nil {
			t.Fatal(err)
		}
	}
	add(ids["allSeen"], "agent:cli", "sent_local", 1)
	add(ids["allSeen"], "user:tui", "sent_local", 1)
	add(ids["oneUnseen"], "agent:cli", "sent_local", 0)
	add(ids["mixed"], "agent:cli", "sent_local", 1)
	add(ids["mixed"], "agent:cli", "sent_local", 0)
	add(ids["agentUnseen"], "agent:mcp:x", "sent_local", 0)
	add(ids["userDraftUnseen"], "user:tui", "draft", 0)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	want := map[string]bool{"empty": true, "allSeen": true, "oneUnseen": false, "mixed": false, "agentUnseen": false, "userDraftUnseen": false}
	for name, id := range ids {
		var at *string
		var rows int
		if err := s.db.QueryRow(`SELECT count(*), max(seen_at) FROM thread_marks WHERE thread_id = ?`, id).Scan(&rows, &at); err != nil {
			t.Fatal(err)
		}
		if got := rows == 1; got != want[name] {
			t.Errorf("%s: thread_marks rows = %d, want seen_at set: %v", name, rows, want[name])
		}
		if rows == 1 {
			if at == nil || parseTime(*at).IsZero() || parseTime(*at).After(time.Now().Add(time.Minute)) || parseTime(*at).Before(time.Now().Add(-time.Minute)) {
				t.Errorf("%s: seen_at = %v", name, at)
			}
			var oidv, ts any
			if err := s.db.QueryRow(`SELECT touched_oid, touched_seen FROM thread_marks WHERE thread_id = ?`, id).Scan(&oidv, &ts); err != nil || oidv != nil || ts.(int64) != 0 {
				t.Errorf("%s: touched = %v %v %v", name, oidv, ts, err)
			}
		}
	}
	s.Close()
	s, err = o.openPath(ctx, path) // a second opening runs nothing
	if err != nil {
		t.Fatal(err)
	}
	var total int
	if err := s.db.QueryRow(`SELECT count(*) FROM thread_marks`).Scan(&total); err != nil || total != 2 {
		t.Errorf("marks after reopening = %d, %v", total, err)
	}
	s.Close()
}

// The marks of a store written from the sandbox: a value of the wrong type or form is read
// as none and never makes the read fail (it would stop every list of the change).
func TestAttackThreadMarksWrongTypes(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		return tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: "user:tui", CreatedAt: t0, UpdatedAt: t0})
	}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{`'yes'`, `'1'`, `x'00'`, `1.5`, `-1`, `9223372036854775807`, `NULL`} {
		for _, col := range []string{"touched_seen"} {
			if _, err := s.db.Exec(`DELETE FROM thread_marks`); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`INSERT INTO thread_marks (thread_id, touched_oid) VALUES (?, ?)`, th1, strings.Repeat("a", 40)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE thread_marks SET ` + col + ` = ` + v); err != nil {
				// a NOT NULL refusal is fine.
				continue
			}
			err := s.View(ctx, func(tx *Tx) error {
				_, err := tx.ThreadMarks(chg1)
				return err
			})
			if err != nil {
				t.Errorf("%s = %s: ThreadMarks failed: %v", col, v, err)
			}
		}
	}
}

// The cross-repo reading (CrossSummary) of a store with broken marks, comments and
// threads: no error, and counts that stay below the number of threads.
func TestAttackCrossStatesBrokenRows(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	id := "chg_01M942345S9R3877DVM4VNZBAA"
	th := func(n string) string { return "th_01J0000000000000000000" + n }
	stmts := []string{
		change + `('` + id + `','mine','main','feat/a','o','o','o','agent',0,'open','t','agent:cli','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	}
	for _, n := range []string{"B001", "B002", "B003", "B004"} {
		stmts = append(stmts, `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_subject)
  VALUES ('`+th(n)+`','`+id+`','open','user:tui','x','x','github','line')`)
	}
	stmts = append(stmts,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, seen, imported_at, gh_author_type)
  VALUES ('cm_01J0000000000000000000C001','`+th("B001")+`','github:'||char(27)||'[2J','sent_local','b','x','x','github',0,'garbage','User'),
         ('cm_01J0000000000000000000C002','`+th("B002")+`','github:bob','sent_local',randomblob(3000),'x','x','github',0,NULL,'User'),
         ('cm_01J0000000000000000000C003','`+th("B003")+`','github:bob','sent_local','b','x','x','github','yes',x'ff','Bot'),
         ('cm_01J0000000000000000000C004','`+th("B004")+`','github:bob','sent_local','b','x','x','github',0,'x','User')`,
		`INSERT INTO thread_marks (thread_id, seen_at, touched_oid, touched_seen, checked_oid)
  VALUES ('`+th("B001")+`', randomblob(50), 'zz', 'maybe', 5), ('`+th("B002")+`', 7, char(27), x'00', NULL),
         ('`+th("B003")+`', 'x', '`+strings.Repeat("a", 40)+`', 1, 'y'), ('th_nothing', 'x', NULL, 0, NULL)`,
	)
	rawExec(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatalf("CrossSummary: %v", err)
	}
	st := s.Changes[0].States
	for name, n := range map[string]int{"new": st.New, "unreplied": st.Unreplied, "waiting": st.Waiting, "fixed": st.Fixed, "resolved": st.Resolved, "others": st.Others} {
		if n < 0 || n > 4 {
			t.Errorf("%s = %d for 4 threads", name, n)
		}
	}
}

// The count of a thread that an agent was not handed. The cross-repo reading is the
// user's dashboard (the TUI's rows) as much as status / get_status's, and gives numbers
// only, as it does for "awaiting" (design.md 6 章): a GitHub thread whose comments are not
// agent_visible is counted as the user sees it. Its comments' bodies are never read here.
func TestAttackCrossStatesCountUnhandedThreads(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	id := "chg_01M942345S9R3877DVM4VNZBBB"
	rawExec(t, c,
		change+`('`+id+`','mine','main','feat/a','o','o','o','agent',0,'published','t','agent:cli','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_subject)
  VALUES ('th_01J0000000000000000000D001','`+id+`','open','github:bob','x','x','github','line')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, seen, agent_visible, gh_author_type)
  VALUES ('cm_01J0000000000000000000D001','th_01J0000000000000000000D001','github:bob','sent_local','b','x','x','github',0,0,'User')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if st := s.Changes[0].States; st != (review.StatusCounts{New: 1, Others: 1}) {
		t.Errorf("a thread not handed to the agent: %+v, want counted as the user sees it", st)
	}
}
