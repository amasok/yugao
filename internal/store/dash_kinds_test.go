//go:build !windows

package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// What the dashboard counts of a thread of each kind, with everything a talk may have on it
// (#346): an agent's comment not opened, a plan waiting, and the user's say after them.
func TestDashCountsByKind(t *testing.T) {
	t.Parallel()
	const line, whole = `'a.go','RIGHT',3,3`, `NULL,NULL,NULL,NULL`
	const (
		talk     = "talk"     // it waits for the agent, and is one an agent started
		question = "question" // the same, and its plan is not counted
		none     = "none"     // no talk: the plan alone is counted
	)
	for _, tc := range []struct {
		name            string
		theirs          bool
		origin, subject string
		at              string
		question        int
		want            string
	}{
		{"own line", false, "local", "line", line, 0, talk},
		{"own whole", false, "local", "line", whole, 0, talk},
		{"question on one's own", false, "local", "line", line, 1, question},
		{"their line draft", true, "local", "line", line, 0, none},
		{"their whole", true, "local", "line", whole, 0, none},
		{"question", true, "local", "line", line, 1, question},
		{"GitHub line, own", false, "github", "line", line, 0, none},
		{"GitHub line, theirs", true, "github", "line", line, 0, none},
		{"conversation, own", false, "github", "conversation", whole, 0, none},
		{"conversation, theirs", true, "github", "conversation", whole, 0, none},
		{"GitHub marked a question", true, "github", "line", line, 1, none}, // a row rewritten
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := openAgentStore(t)
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := s.db.Exec(q, args...); err != nil {
					t.Fatalf("%v\n%s", err, q)
				}
			}
			at := func(n int) string { return fmtTime(t0.Add(time.Duration(n) * time.Second)) }
			if tc.theirs {
				exec(`UPDATE changes SET role = ? WHERE id = ?`, string(review.RoleTheirs), chg1)
			}
			exec(fmt.Sprintf(`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at, origin, gh_subject, question)
  VALUES (?,?,'open',%s,?,'agent:cli',?,?,?,?,?)`, tc.at), th1, chg1, oid("a"), at(0), at(0), tc.origin, tc.subject, tc.question)
			exec(`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at, origin)
  VALUES ('cm_01J00000000000000000000001',?,'agent:cli','sent_local','b',1,?,?,'local')`, th1, at(1), at(1))
			exec(`INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at)
  VALUES (?,?,'p','agent:cli',1,'waiting',?,?)`, th1, chg1, at(2), at(2))
			exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
  VALUES (?,?,'user:tui','say','b',?,?)`, msgID(1), chg1, th1, at(3))

			for _, state := range []review.ThreadState{review.ThreadOpen, review.ThreadAddressed, review.ThreadResolved} {
				exec(`UPDATE threads SET state = ? WHERE id = ?`, string(state), th1)
				var got review.DashCount
				if err := s.View(ctx, func(tx *Tx) error {
					counts, _, err := dashCounts(ctx, tx.tx, []string{chg1})
					got = counts[chg1]
					return err
				}); err != nil {
					t.Fatal(err)
				}
				want := review.DashCount{Plans: 1, Proposals: 1}
				if tc.want == question {
					want.Plans, want.Proposals = 0, 0
				}
				waits := tc.want != none && state != review.ThreadResolved
				if waits {
					want.AgentThreads, want.AgentThread = 1, th1
					want.WaitingAt, want.WaitingThread = t0.Add(3*time.Second), th1
				}
				if (got.States.Waiting == 1) != waits {
					t.Errorf("%s: states = %+v, waiting for the agent: %v", state, got.States, waits)
				}
				if !got.WaitingAt.Equal(want.WaitingAt) {
					t.Errorf("%s: waiting since %v, want %v", state, got.WaitingAt, want.WaitingAt)
				}
				got.States, got.WaitingAt, want.WaitingAt = review.StatusCounts{}, time.Time{}, time.Time{}
				if got != want {
					t.Errorf("%s: %+v, want %+v", state, got, want)
				}
			}
		})
	}
}
