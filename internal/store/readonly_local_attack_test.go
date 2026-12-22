//go:build !windows

package store

import (
	"database/sql"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
)

const (
	atkChange = "chg_01J00000000000000000000001"
	atkThread = "th_01J00000000000000000000101"
)

func atkSeed(extra ...string) []string {
	return append([]string{
		change + `('` + atkChange + `','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		`INSERT INTO threads (id, change_id, state, path, line, created_by, created_at, updated_at) VALUES ('` + atkThread + `','` + atkChange +
			`','open','a.go',3,'agent:mcp:claude','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at) VALUES ('cm_01J00000000000000000000001','` +
			atkThread + `','agent:mcp:claude','sent_local','b',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES ('msg_01J00000000000000000000001','` +
			atkChange + `','agent:cli','say','b','` + atkThread + `','2026-01-01T00:00:01Z')`,
		`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at) VALUES ('req_01J00000000000000000000001','` +
			atkChange + `','reply','n','[]','o','queued','user:tui','2026-01-01T00:00:02Z','2026-01-01T00:00:02Z')`,
	}, extra...)
}

// tryRawExec runs one statement, returning what the schema refuses.
func tryRawExec(t *testing.T, c, stmt string) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+Path(c))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(stmt)
	return err
}

func atkSummary(t *testing.T, sqls []string) review.CrossSummary {
	t.Helper()
	c := gitDir(t, true)
	if len(sqls) > 0 {
		rawExec(t, c, sqls...)
	}
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatalf("the cross-repo reading failed: %v", err)
	}
	return s
}

// A broken value in any column the talk with the agent is read from must not make the whole
// reading of the store fail, and what is read stays bounded.
func TestCrossSummaryBrokenTalkRows(t *testing.T) {
	t.Parallel()
	values := map[string]string{
		"null":         "NULL",
		"an integer":   "9223372036854775807",
		"negative":     "-9223372036854775808",
		"a real":       "1e308",
		"a blob":       "x'ff00fe'",
		"invalid utf8": "CAST(x'" + strings.Repeat("80", 4000) + "' AS TEXT)",
		"long":         "'" + strings.Repeat("z", 100000) + "'",
		"controls":     "'a' || char(27) || '[2J' || char(10) || char(8238)",
		"empty":        "''",
	}
	columns := map[string][]string{
		"threads":        {"path", "line", "cur_path", "cur_line", "created_by", "state", "updated_at", "id"},
		"agent_messages": {"thread_id", "created_at", "author", "kind"},
		"agent_requests": {"created_at", "state", "change_id"},
		"comments":       {"author", "created_at", "state"},
		"thread_marks":   {"seen_at"},
	}
	for table, cols := range columns {
		for _, col := range cols {
			for name, v := range values {
				t.Run(table+"."+col+"/"+name, func(t *testing.T) {
					t.Parallel()
					sqls := atkSeed(`INSERT INTO thread_marks (thread_id) VALUES ('` + atkThread + `')`)
					c := gitDir(t, true)
					rawExec(t, c, sqls...)
					// (a row the schema refuses cannot be in a store: nothing to read then)
					if err := tryRawExec(t, c, `UPDATE OR IGNORE `+table+` SET `+col+` = `+v); err != nil {
						return
					}
					r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
					if err != nil {
						t.Fatal(err)
					}
					defer r.Close()
					s, err := r.CrossSummary(bg)
					if err != nil {
						t.Fatalf("the reading failed: %v", err)
					}
					for _, ch := range s.Changes {
						for _, p := range []review.ThreadPlace{ch.UnreadAt, ch.AwaitingAt} {
							if n := utf8.RuneCountInString(p.Path); n > maxCrossText+1 {
								t.Errorf("a path of %d characters", n)
							}
							if p.Line < 0 {
								t.Errorf("line %d", p.Line)
							}
						}
					}
				})
			}
		}
	}
}

func TestCrossSummaryTalkOfNoChange(t *testing.T) {
	t.Parallel()
	if s := atkSummary(t, nil); len(s.Changes) != 0 {
		t.Errorf("changes %+v", s.Changes)
	}
}

// The same time on both sides of the talk on no thread counts as answered; a say on a
// thread of the same time does not change that.
func TestCrossSummaryWholeTalkSameTime(t *testing.T) {
	t.Parallel()
	msg := func(id, by string) string {
		return `INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES ('` + id + `','` + atkChange + `','` + by +
			`','say','b','2026-01-01T00:00:05Z')`
	}
	for name, order := range map[string][]string{
		"user first":  {msg("msg_01J00000000000000000000007", "user:tui"), msg("msg_01J00000000000000000000008", "agent:cli")},
		"agent first": {msg("msg_01J00000000000000000000007", "agent:cli"), msg("msg_01J00000000000000000000008", "user:tui")},
	} {
		s := atkSummary(t, atkSeed(order...))
		if w := s.Changes[0].Wait; w.On == review.PlaceWhole {
			t.Errorf("%s: waits on the whole change: %+v", name, w)
		}
	}
}
