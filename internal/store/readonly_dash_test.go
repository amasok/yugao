//go:build !windows

package store

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The dashboard's counts of a change (tui-redesign design-dashboard.md 6 章, stage 7a.1):
// drafts are the user's reply drafts (and an agent's taken), not the local memos, and the
// local comments not handed off; proposals are the agent's replies not taken; a posted
// reply is neither. They come with the cross-repo reading, of the store only.
func TestCrossSummaryDashCounts(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	ts := "2026-01-01T00:00:00Z"
	th := func(id, chg, origin string) string {
		return `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin) VALUES ('` + id + `','` + chg +
			`','open','agent:cli','` + ts + `','` + ts + `','` + origin + `')`
	}
	reply := func(id, thread, by string, picked, memo int, state string) string {
		return fmt.Sprintf(`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES ('%s','%s','%s','b','%s',%d,%d,'%s','%s','%s')`, id, chg1, thread, by, picked, memo, state, ts, ts)
	}
	comment := func(id, thread, author, state string) string {
		return `INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at) VALUES ('` + id + `','` + thread +
			`','` + author + `','` + state + `','b',1,'` + ts + `','` + ts + `')`
	}
	plan := func(thread, chg, state string) string {
		return `INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at) VALUES ('` +
			thread + `','` + chg + `','p','agent:cli',1,'` + state + `','` + ts + `','` + ts + `')`
	}
	thA, thB, thC, thD, thE := "th_01J0000000000000000000000A", "th_01J0000000000000000000000B", "th_01J0000000000000000000000C",
		"th_01J0000000000000000000000D", "th_01J0000000000000000000000E"
	thF := "th_01J0000000000000000000000F"
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		change+`('`+chg2+`','mine','main','feat/b','o','o','o','user',1,'open','B','agent:cli','x','2026-01-01T00:00:00Z')`,
		th(thA, chg1, "github"), th(thB, chg1, "github"), th(thC, chg1, "github"), th(thD, chg1, "github"), th(thE, chg1, "github"),
		reply("rp_A", thA, "user:tui", 1, 0, "draft"),    // the user's draft
		reply("rp_B", thB, "user:tui", 0, 1, "draft"),    // a local memo: neither
		reply("rp_C", thC, "agent:cli", 0, 0, "draft"),   // the agent's proposal
		reply("rp_D", thD, "agent:cli", 1, 0, "draft"),   // the agent's, taken: a draft
		reply("rp_E", thE, "user:tui", 1, 0, "posted"),   // sent: neither
		reply("rp_E2", thE, "agent:cli", 0, 1, "posted"), // sent: neither
		th(thF, chg2, "local"),
		comment("cm_01J0000000000000000000000F1", thF, "agent:cli", "sent_local"),
		comment("cm_01J0000000000000000000000F2", thF, "user:tui", "draft"),      // the user's, not handed off: a draft
		comment("cm_01J0000000000000000000000F3", thF, "agent:cli", "draft"),     // the agent's: not the user's draft
		comment("cm_01J0000000000000000000000F4", thF, "user:tui", "sent_local"), // handed off
		// The plans (review-layout design-thread.md 4 章): one waiting is the agent's
		// proposal, one accepted is neither.
		plan(thF, chg2, "waiting"), plan(thA, chg1, "accepted"),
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
	if s.DashMany || len(s.Changes) != 2 {
		t.Fatalf("summary = %+v", s)
	}
	got := map[string][2]int64{}
	for _, ch := range s.Changes {
		got[ch.ID] = [2]int64{ch.Drafts, ch.Proposals}
	}
	if got[chg1] != [2]int64{2, 1} {
		t.Errorf("published change: drafts, proposals = %v, want [2 1]", got[chg1])
	}
	if got[chg2] != [2]int64{1, 1} {
		t.Errorf("local change: drafts, proposals = %v, want [1 1] (its plan waiting)", got[chg2])
	}
}

// Past review.MaxDashThreads threads in the changes read, nothing is counted and the
// summary says so (多数); at it, the counts are made.
func TestCrossSummaryDashMany(t *testing.T) {
	t.Parallel()
	for _, n := range []int{review.MaxDashThreads, review.MaxDashThreads + 1} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			c := gitDir(t, true)
			rawExec(t, c,
				change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
				fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < %d)
INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) SELECT printf('th_01J%%023d', i), '%s', 'open', 'agent:cli', 'x', 'x' FROM n`, n, chg1),
				`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT 'cm_'||id, id, 'user:tui', 'draft', 'b', 1, 'x', 'x' FROM threads`,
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
			many := n > review.MaxDashThreads
			if s.DashMany != many {
				t.Errorf("DashMany = %v, want %v", s.DashMany, many)
			}
			want := int64(n)
			if many {
				want = 0
			}
			if len(s.Changes) != 1 || s.Changes[0].Drafts != want {
				t.Errorf("drafts = %+v, want %d", s.Changes, want)
			}
		})
	}
}
