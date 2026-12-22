//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// What section 3 of the dashboard shows of the talk with the agent (openspec/changes/
// local-canvas design-dash.md 2.1, 2.4, 4.1), from the store as the cross-repo view reads it:
// one change a case, all of them in one store.
func TestCrossSummaryLocalTalk(t *testing.T) {
	t.Parallel()
	const agent, user = "agent:mcp:claude", "user:tui"
	tm := func(n int) string { return fmtTime(t0.Add(time.Duration(n) * time.Second)) }
	at := func(n int) time.Time {
		if n == 0 {
			return time.Time{}
		}
		return t0.Add(time.Duration(n) * time.Second)
	}
	cid := func(i int) string { return fmt.Sprintf("chg_01J%023d", i) }
	tid := func(i, n int) string { return fmt.Sprintf("th_01J%023d", i*100+n) }
	seq := 0
	id := func(p string) string { seq++; return fmt.Sprintf("%s_01J%023d", p, seq) }
	thread := func(i, n int, by, state, path string, line int) []string {
		return []string{
			`INSERT INTO threads (id, change_id, state, path, line, created_by, created_at, updated_at) VALUES ('` + tid(i, n) + `','` + cid(i) +
				`','` + state + `',` + path + `,` + fmt.Sprint(line) + `,'` + by + `','` + tm(n) + `','` + tm(n) + `')`,
			`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at) VALUES ('` + id("cm") + `','` + tid(i, n) +
				`','` + by + `','sent_local','b',1,'` + tm(n) + `','` + tm(n) + `')`}
	}
	say := func(i, n int, by, thread string) string {
		th := "NULL"
		if thread != "" {
			th = "'" + thread + "'"
		}
		return `INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES ('` + id("msg") + `','` + cid(i) +
			`','` + by + `','say','b',` + th + `,'` + tm(n) + `')`
	}
	request := func(i, n int, state string) string {
		return `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at) VALUES ('` +
			id("req") + `','` + cid(i) + `','reply','n','[]','o','` + state + `','user:tui','` + tm(n) + `','` + tm(n) + `')`
	}
	line := func(p string, n int64) review.ThreadPlace {
		return review.ThreadPlace{Kind: review.PlaceLine, Path: p, Line: n}
	}
	whole, req := review.ThreadPlace{Kind: review.PlaceWhole}, review.ThreadPlace{Kind: review.PlaceRequest}

	cases := []struct {
		name            string
		sql             func(i int) []string
		plans, started  int64
		unread, waiting review.ThreadPlace
		since           int
	}{
		{name: "nothing", sql: func(i int) []string { return nil }},
		{name: "an agent's threads not opened, one opened, one resolved", sql: func(i int) []string {
			s := append(thread(i, 1, agent, "open", "'a.go'", 5), thread(i, 2, agent, "open", "'b.go'", 7)...)
			s = append(s, thread(i, 3, agent, "open", "'c.go'", 9)...)
			s = append(s, thread(i, 4, agent, "resolved", "'d.go'", 11)...)
			return append(s, `INSERT INTO thread_marks (thread_id, seen_at) VALUES ('`+tid(i, 3)+`','`+tm(9)+`')`)
		}, started: 2, unread: line("b.go", 7)},
		{name: "a plan, and the thread moved", sql: func(i int) []string {
			s := append(thread(i, 1, user, "open", "'a.go'", 5), say(i, 2, agent, tid(i, 1)),
				`UPDATE threads SET cur_path = 'moved.go', cur_line = 40 WHERE id = '`+tid(i, 1)+`'`)
			return append(s, `INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at) VALUES ('`+
				tid(i, 1)+`','`+cid(i)+`','p','agent:cli',1,'waiting','`+tm(3)+`','`+tm(3)+`')`)
		}, plans: 1, unread: line("moved.go", 40)},
		{name: "the user's thread waits", sql: func(i int) []string {
			return append(thread(i, 1, user, "open", "'a.go'", 5), thread(i, 2, user, "open", "'b.go'", 6)...)
		}, waiting: line("b.go", 6), since: 2},
		{name: "resolved: no wait", sql: func(i int) []string { return thread(i, 1, user, "resolved", "'a.go'", 5) }},
		{name: "a fix linked: no wait", sql: func(i int) []string {
			return append(thread(i, 1, user, "open", "'a.go'", 5), `INSERT INTO fix_links (thread_id, oid, source, linked_by, linked_at) VALUES ('`+
				tid(i, 1)+`','o1','trailer','agent:cli','`+tm(5)+`')`)
		}},
		{name: "an open request waits, though another ended later", sql: func(i int) []string {
			return []string{request(i, 3, "taken"), request(i, 5, "done")}
		}, waiting: req, since: 3},
		{name: "a request done: no wait", sql: func(i int) []string { return []string{request(i, 5, "done")} }},
		{name: "the whole change's talk waits, whatever the agent says on a thread", sql: func(i int) []string {
			return append(thread(i, 1, agent, "resolved", "'a.go'", 5), say(i, 3, user, ""), say(i, 4, agent, tid(i, 1)))
		}, unread: line("a.go", 5), waiting: whole, since: 3},
		{name: "the whole change's talk answered", sql: func(i int) []string {
			return []string{say(i, 3, user, ""), say(i, 4, agent, "")}
		}, unread: whole},
		{name: "a thread gone", sql: func(i int) []string { return []string{say(i, 4, agent, tid(i, 9))} }},
		{name: "another change's thread", sql: func(i int) []string { return []string{say(i, 4, agent, tid(2, 1))} }},
		{name: "no thread's id", sql: func(i int) []string { return []string{say(i, 4, agent, "x' || 'y")} }},
		{name: "a path with controls, too long", sql: func(i int) []string {
			return append(thread(i, 1, agent, "open", "'"+strings.Repeat("d/", 400)+"x.go'", 5),
				`UPDATE threads SET path = 'a' || char(27) || '[2J' || path WHERE id = '`+tid(i, 1)+`'`)
		}, started: 1, unread: review.ThreadPlace{Kind: review.PlaceLine, Line: 5}},
	}
	c := gitDir(t, true)
	for i, tc := range cases {
		rawExec(t, c, append([]string{change + `('` + cid(i+1) + `','mine','main','feat/` + fmt.Sprint(i) + `','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`},
			tc.sql(i+1)...)...)
	}
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]review.CrossChange{}
	for _, ch := range s.Changes {
		got[ch.ID] = ch
	}
	for i, tc := range cases {
		g := got[cid(i+1)]
		if strings.HasPrefix(tc.name, "a path") {
			p := g.UnreadAt.Path
			if n := len([]rune(p)); n == 0 || n > maxCrossText+1 || strings.Contains(p, "\x1b") {
				t.Errorf("%s: %d characters: %q", tc.name, n, p)
			}
			g.UnreadAt.Path = ""
		}
		if g.Plans != tc.plans || g.AgentThreads != tc.started {
			t.Errorf("%s: plans %d, threads %d, want %d, %d", tc.name, g.Plans, g.AgentThreads, tc.plans, tc.started)
		}
		if g.UnreadAt != tc.unread || g.AwaitingAt != tc.waiting || !g.Wait.Since.Equal(at(tc.since)) {
			t.Errorf("%s: unread %+v, waiting %+v since %v, want %+v, %+v, %v", tc.name, g.UnreadAt, g.AwaitingAt, g.Wait.Since,
				tc.unread, tc.waiting, at(tc.since))
		}
	}
}

// A store without a column the places are read from is not read (the view's mark says so),
// as for any of crossColumns.
func TestCrossSummaryWithoutThePlacesColumns(t *testing.T) {
	t.Parallel()
	for _, col := range []string{"cur_path", "cur_line"} {
		c := gitDir(t, true)
		rawExec(t, c, `ALTER TABLE threads RENAME COLUMN `+col+` TO gone_`+col)
		r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
		if err == nil {
			_, err = r.CrossSummary(bg)
			r.Close()
		}
		if err == nil {
			t.Errorf("without %s: read", col)
		}
	}
}
