//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The dashboard's counts (dashCounts) are read from a store a sandbox may have rewritten:
// duplicate rows, dropped unique indexes, values of the wrong type, ids that are not ids.
// None of these may fail the reading, stall it, or make a count outside the store's rows.

const attackTS = "2026-01-01T00:00:00Z"

func attackThread(id, chg string) string {
	return `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin) VALUES ('` + id + `','` + chg +
		`','open','agent:cli','` + attackTS + `','` + attackTS + `','github')`
}

func attackSummary(t *testing.T, c string) review.CrossSummary {
	t.Helper()
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatalf("CrossSummary: %v", err)
	}
	return s
}

// With the unique indexes dropped, a second draft of a thread and a comment of the same
// GitHub node twice are rows like the others: the reading does not fail, one thread is one
// thread, and no count is negative or past the rows there are.
func TestDashCountsDroppedUniqueIndexes(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	thA, thB := "th_01J0000000000000000000000A", "th_01J0000000000000000000000B"
	rawExec(t, c,
		`DROP INDEX IF EXISTS gh_replies_live`, `DROP INDEX IF EXISTS comments_gh`, `DROP INDEX IF EXISTS threads_gh`,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		attackThread(thA, chg1), attackThread(thB, chg1),
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('rp_1','`+chg1+`','`+thA+`','b','user:tui',1,0,'draft','x','x'),
         ('rp_2','`+chg1+`','`+thA+`','b','user:tui',1,0,'draft','x','x'),
         ('rp_3','`+chg1+`','`+thB+`','b','agent:cli',0,0,'draft','x','x'),
         ('rp_4','`+chg1+`','`+thB+`','b','agent:cli',0,0,'draft','x','x')`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at, gh_node_id)
  VALUES ('cm_01J0000000000000000000000A1','`+thA+`','agent:cli','sent_local','b',1,'x','x','N1'),
         ('cm_01J0000000000000000000000A2','`+thA+`','agent:cli','sent_local','b',1,'x','x','N1')`,
	)
	s := attackSummary(t, c)
	if len(s.Changes) != 1 {
		t.Fatalf("changes = %+v", s.Changes)
	}
	ch := s.Changes[0]
	if n := statesSum(ch.States); n < 0 || n > 2*6 {
		t.Errorf("states = %+v", ch.States)
	}
	if ch.Drafts < 0 || ch.Drafts > 2 || ch.Proposals < 0 || ch.Proposals > 2 {
		t.Errorf("drafts, proposals = %d, %d: not of the 4 rows", ch.Drafts, ch.Proposals)
	}
	if ch.Drafts+ch.Proposals != 4 {
		t.Errorf("drafts %d + proposals %d: each draft row is one or the other", ch.Drafts, ch.Proposals)
	}
}

// Values of the wrong type (a memo of text, a picked of a blob, a written_by of an
// integer, a thread's gh_gone of text, dates of integers) do not fail the reading: the
// check constraints are switched off by the writer, the counts are the reader's.
func TestDashCountsWrongTypes(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	thA, thB, thC := "th_01J0000000000000000000000A", "th_01J0000000000000000000000B", "th_01J0000000000000000000000C"
	rawExec(t, c,
		`PRAGMA ignore_check_constraints = 1`,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		attackThread(thA, chg1), attackThread(thB, chg1), attackThread(thC, chg1),
		`UPDATE threads SET gh_gone = 'zz' WHERE id = '`+thB+`'`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('rp_1','`+chg1+`','`+thA+`','b',5,x'ff','yes','draft',7,7)`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('rp_2','`+chg1+`','`+thB+`',x'00ff','user:tui',1.5,2,'draft',7,7)`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  VALUES ('cm_01J0000000000000000000000A1','`+thC+`',x'ff','draft',x'00','x',3,3)`,
		`INSERT INTO thread_marks (thread_id, seen_at, touched_oid, touched_seen) VALUES ('`+thC+`', 5, 5, 'x')`,
	)
	s := attackSummary(t, c)
	if len(s.Changes) != 1 {
		t.Fatalf("changes = %+v", s.Changes)
	}
	ch := s.Changes[0]
	if s.DashMany {
		t.Errorf("many for 3 threads")
	}
	if ch.Drafts < 0 || ch.Proposals < 0 || ch.Drafts+ch.Proposals > 3 {
		t.Errorf("drafts, proposals = %d, %d", ch.Drafts, ch.Proposals)
	}
}

// A change or a thread whose id is not an id is not counted, and does not take the others
// down with it.
func TestDashCountsBadIDs(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	good := "th_01J0000000000000000000000A"
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		change+`('chg_bad','mine','main','feat/b','o','o','o','user',1,'published','B','agent:cli','x','2026-01-03T00:00:00Z')`,
		change+`('`+strings.Repeat("c", 5000)+`','mine','main','feat/c','o','o','o','user',1,'published','C','agent:cli','x','2026-01-04T00:00:00Z')`,
		attackThread(good, chg1), attackThread("th_bad", chg1), attackThread("th_x''; DROP TABLE threads;--", chg1),
		attackThread("th_01J0000000000000000000000B", "chg_bad"),
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('rp_1','`+chg1+`','th_bad','b','user:tui',1,0,'draft','x','x'),
         ('rp_2','`+chg1+`','`+good+`','b','user:tui',1,0,'draft','x','x')`,
	)
	s := attackSummary(t, c)
	var found bool
	for _, ch := range s.Changes {
		if ch.ID == chg1 {
			found = true
			if ch.Drafts != 1 {
				t.Errorf("the good change: drafts %d, want 1", ch.Drafts)
			}
			continue
		}
		if statesSum(ch.States) != 0 || ch.Drafts != 0 || ch.Proposals != 0 {
			t.Errorf("change %.20q is counted: %+v", ch.ID, ch)
		}
	}
	if !found {
		t.Errorf("the good change is not read: %+v", s.Changes)
	}
}

// The threads of the changes read are counted together: 2,500 and 2,501 of two changes are
// many, 2,500 and 2,500 are not.
func TestDashCountsManyAcrossChanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b int
		many bool
	}{{2500, 2500, false}, {2500, 2501, true}} {
		t.Run(fmt.Sprint(tc.a, "+", tc.b), func(t *testing.T) {
			t.Parallel()
			c := gitDir(t, true)
			ins := func(chg string, n int, p string) string {
				return fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < %d)
INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) SELECT printf('th_01J%s%%022d', i), '%s', 'open', 'agent:cli', 'x', 'x' FROM n`, n, p, chg)
			}
			rawExec(t, c,
				change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
				change+`('`+chg2+`','mine','main','feat/b','o','o','o','user',1,'open','B','agent:cli','x','2026-01-01T00:00:00Z')`,
				ins(chg1, tc.a, "A"), ins(chg2, tc.b, "B"),
				`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT 'cm_'||id, id, 'user:tui', 'draft', 'b', 1, 'x', 'x' FROM threads`)
			s := attackSummary(t, c)
			if s.DashMany != tc.many {
				t.Errorf("DashMany = %v, want %v", s.DashMany, tc.many)
			}
			for _, ch := range s.Changes {
				if tc.many && (statesSum(ch.States) != 0 || ch.Drafts != 0) {
					t.Errorf("counted though many: %+v", ch)
				}
				if !tc.many && ch.Drafts == 0 {
					t.Errorf("not counted: %+v", ch)
				}
			}
		})
	}
}

// One thread with more comments than the rows the reading takes is many, not a long
// reading: a store of 200,001 comments on 1 thread does not fill the memory.
func TestDashCountsManyComments(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	th := "th_01J0000000000000000000000A"
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		attackThread(th, chg1),
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 200001)
INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT printf('cm_01J%023d', i), '`+th+`', 'agent:cli', 'sent_local', 'b', 1, 'x', 'x' FROM n`,
	)
	s := attackSummary(t, c)
	if !s.DashMany {
		t.Errorf("DashMany = false for 200,001 comments of a thread")
	}
}

// A store with the reply and comment indexes dropped and many of both does not make the
// reading outlast its deadline (the counts are correlated queries per row): it ends in
// about CrossTimeout, with the counts or ErrTimeout, never hung.
func TestDashCountsDoesNotStall(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		`DROP INDEX IF EXISTS gh_replies_live`, `DROP INDEX IF EXISTS gh_replies_change`, `DROP INDEX IF EXISTS comments_gh`,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 5000)
INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) SELECT printf('th_01J%023d', i), '`+chg1+`', 'open', 'agent:cli', 'x', 'x' FROM n`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT 'cm_'||id||'a', id, 'agent:cli', 'sent_local', 'b', 1, 'x', 'x' FROM threads`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT 'cm_'||id||'b', id, 'user:tui', 'sent_local', 'b', 1, 'x', 'x' FROM threads`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 150000)
INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  SELECT 'rp_'||i, '`+chg1+`', printf('th_01J%023d', 1 + i % 5000), 'b', 'agent:cli', 0, 0, 'posted', 'x', 'x' FROM n`,
	)
	start := time.Now()
	r, err := osOpening().openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, err = r.CrossSummary(bg)
	if d := time.Since(start); d > CrossTimeout+5*time.Second {
		t.Errorf("the reading took %v (err %v), want about %v", d, err, CrossTimeout)
	}
}

func statesSum(n review.StatusCounts) int {
	return n.New + n.Unreplied + n.Waiting + n.Fixed + n.Resolved + n.Others
}

// A memo is neither a draft nor a proposal, whoever wrote it and however it was picked;
// a draft of a person is a draft whether picked or not; an agent's picked is a draft and
// not a proposal; a state that is not 'draft' (any case) counts for nothing.
func TestDashCountsMemoAndStates(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	var stmts []string
	stmts = append(stmts, change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`)
	type rp struct {
		by            string
		picked, memo  int
		state         string
		draft, propos int64
	}
	cases := []rp{
		{"user:tui", 0, 1, "draft", 0, 0},
		{"user:tui", 1, 1, "draft", 0, 0},
		{"agent:cli", 1, 1, "draft", 0, 0},
		{"agent:cli", 0, 1, "draft", 0, 0},
		{"user:tui", 0, 0, "draft", 1, 0},
		{"user:web", 0, 0, "draft", 1, 0},
		{"agent:cli", 1, 0, "draft", 1, 0},
		{"agent:mcp:x", 0, 0, "draft", 0, 1},
		{"USER:tui", 0, 0, "draft", 0, 1},
		{"", 0, 0, "draft", 0, 1},
		{"user:tui", 0, 0, "posted", 0, 0},
		{"agent:cli", 0, 0, "posted", 0, 0},
	}
	var wantD, wantP int64
	for i, k := range cases {
		th := fmt.Sprintf("th_01J%023d", i+1)
		stmts = append(stmts, attackThread(th, chg1), fmt.Sprintf(`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('rp_%d','%s','%s','b','%s',%d,%d,'%s','x','x')`, i, chg1, th, k.by, k.picked, k.memo, k.state))
		wantD, wantP = wantD+k.draft, wantP+k.propos
	}
	rawExec(t, c, stmts...)
	ch := attackSummary(t, c).Changes
	if len(ch) != 1 || ch[0].Drafts != wantD || ch[0].Proposals != wantP {
		t.Errorf("drafts, proposals = %+v, want %d, %d", ch, wantD, wantP)
	}
}
