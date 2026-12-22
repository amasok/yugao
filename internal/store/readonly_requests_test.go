//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The requests to the agents come with the cross-repo reading (tui-redesign stage 10b,
// design-agent.md 4 章: the dashboard's section 4), the newest first, each with its change's
// number and title and how many of the agent's proposals tied to it wait for the user (not
// one taken, not the user's, not a memo, not one of another request).
func TestCrossSummaryRequests(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	ts := "2026-01-01T00:00:00Z"
	th := func(id string) string {
		return `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin) VALUES ('` + id + `','` + chg1 +
			`','open','agent:cli','` + ts + `','` + ts + `','github')`
	}
	reply := func(id, thread, by, req string, picked, memo int) string {
		return fmt.Sprintf(`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at, request_id)
  VALUES ('%s','%s','%s','b','%s',%d,%d,'draft','%s','%s','%s')`, id, chg1, thread, by, picked, memo, ts, ts, req)
	}
	req := func(id, state, note string) string {
		return `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('` + id + `','` + chg1 + `','reply','` + note + `','["a","b"]','o','` + state + `','user:tui','` + ts + `','2026-01-02T00:00:00Z')`
	}
	rq1, rq2 := "req_01J0000000000000000000000A", "req_01J0000000000000000000000B"
	thA, thB, thC, thD, thE := "th_01J0000000000000000000000A", "th_01J0000000000000000000000B", "th_01J0000000000000000000000C",
		"th_01J0000000000000000000000D", "th_01J0000000000000000000000E"
	long := strings.Repeat("あ", 400)
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'published','A title','agent:cli','x','2026-01-02T00:00:00Z')`,
		`UPDATE changes SET pr_number = 61 WHERE id = '`+chg1+`'`,
		req(rq1, "done", long), req(rq2, "taken", ""),
		th(thA), th(thB), th(thC), th(thD), th(thE),
		reply("rp_A", thA, "agent:cli", rq1, 0, 0), // waiting: counted
		reply("rp_B", thB, "agent:cli", rq1, 1, 0), // taken by the user: not waiting
		reply("rp_C", thC, "user:tui", rq1, 0, 0),  // the user's: not a proposal
		reply("rp_D", thD, "agent:cli", rq2, 0, 0), // of the other request
		reply("rp_E", thE, "agent:cli", rq1, 0, 1), // a memo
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
	if len(s.Requests) != 2 {
		t.Fatalf("requests = %+v, want 2", s.Requests)
	}
	newest, older := s.Requests[0], s.Requests[1]
	if newest.ID != rq2 || older.ID != rq1 {
		t.Fatalf("order = %s, %s: want the newest first", newest.ID, older.ID)
	}
	if older.Waiting != 1 || newest.Waiting != 1 {
		t.Errorf("waiting = %d (done), %d (taken), want 1 and 1", older.Waiting, newest.Waiting)
	}
	if older.PRNumber != 61 || older.Title != "A title" || older.Kind != "reply" || older.State != "done" || older.Threads != 2 {
		t.Errorf("request = %+v", older)
	}
	if n := len([]rune(older.Note)); n != review.MaxCrossText {
		t.Errorf("note of %d characters, want it cut to %d in the SQL", n, review.MaxCrossText)
	}
	if older.CreatedBy != "user:tui" {
		t.Errorf("made by %q", older.CreatedBy)
	}
	if older.UpdatedAt.IsZero() || older.CreatedAt.IsZero() {
		t.Errorf("times not read: %+v", older)
	}
}
