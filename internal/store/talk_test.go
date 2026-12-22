//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The threads' talks (openspec/changes/archive/2026-12-22-review-layout design-local.md 6 章): the says on each
// thread counted by the writer's kind with the last times and the user's first say; an
// open request (reply or fix, queued or taken) that names a thread; the last fix linked. A
// row that names a thread of another change, a writer of no known kind and a record that
// is no say count for nothing.
func TestThreadTalks(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	const (
		thA     = "th_01J0000000000000000000000A"
		thB     = "th_01J0000000000000000000000B"
		thOther = "th_01J0000000000000000000000C" // chg2's
	)
	agent, user := actor.AgentMCP("claude"), actor.UserTUI
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }
	say := func(n int, c review.ChangeID, by actor.Actor, kind review.MessageKind, th review.ThreadID) review.Message {
		m := newMsg(n, c, by, kind)
		m.ThreadID, m.Body = th, "say "+string(rune('a'+n))
		return m
	}
	err := s.Update(ctx, func(tx *Tx) error {
		for _, th := range []review.Thread{
			{ID: thA, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: user, CreatedAt: t0, UpdatedAt: t0},
			{ID: thB, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: user, CreatedAt: t0, UpdatedAt: t0},
			{ID: thOther, ChangeID: chg2, State: review.ThreadOpen, CreatedBy: user, CreatedAt: t0, UpdatedAt: t0},
		} {
			if err := tx.InsertThread(th); err != nil {
				return err
			}
		}
		for _, m := range []review.Message{
			say(1, chg1, user, review.MessageSay, thA),
			say(2, chg1, agent, review.MessageSay, thA),
			say(3, chg1, user, review.MessageSay, thA),
			say(4, chg1, agent, review.MessageDiscarded, thA),      // a record: no say
			say(5, chg1, user, review.MessageSay, thOther),         // chg2's thread named from chg1: nothing
			say(6, chg1, user, review.MessageSay, ""),              // the change's conversation: no thread's
			say(7, chg1, "github:octocat", review.MessageSay, thB), // no writer of a known kind
			say(8, chg2, agent, review.MessageSay, thOther),
		} {
			if err := tx.InsertMessage(m); err != nil {
				return err
			}
		}
		return tx.InsertFixLink(review.FixLink{ThreadID: thB, OID: oid("c"), Source: review.LinkTrailer, LinkedBy: agent, LinkedAt: at(9)})
	})
	if err != nil {
		t.Fatal(err)
	}
	// The writer of a say is not trusted either: a row written past the domain's check.
	if _, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
  VALUES (?,?,?,?,?,?,?)`, msgID(10), chg1, "nobody", "say", "b", thB, fmtTime(at(10))); err != nil {
		t.Fatal(err)
	}
	// Requests: an open fix naming thB and thOther (of another change), a done reply naming thA.
	req := func(id, kind, state, threads string) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES (?,?,?,?,?,?,'user:tui',?,?)`, id, chg1, kind, threads, oid("a"), state, fmtTime(t0), fmtTime(t0)); err != nil {
			t.Fatal(err)
		}
	}
	req("req_01J00000000000000000000001", "fix", "queued", `["`+thB+`","`+thOther+`"]`)
	req("req_01J00000000000000000000002", "reply", "done", `["`+thA+`"]`)
	req("req_01J00000000000000000000003", "fix", "taken", `not json`)

	talks := func(c review.ChangeID) map[review.ThreadID]review.ThreadTalk {
		t.Helper()
		var out map[review.ThreadID]review.ThreadTalk
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			out, err = tx.ThreadTalks(c)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := talks(chg1)
	a := got[thA]
	if a.UserSays != 2 || a.AgentSays != 1 || !a.UserAt.Equal(at(3)) || !a.AgentAt.Equal(at(2)) || a.Requested {
		t.Errorf("thA = %+v", a)
	}
	if a.First == nil || a.First.ID != msgID(1) || a.First.ThreadID != thA || !a.First.Author.IsUser() {
		t.Errorf("thA's first say = %+v", a.First)
	}
	b := got[thB]
	if b.Says() != 0 || b.First != nil || !b.Requested || !b.FixedAt.Equal(at(9)) {
		t.Errorf("thB = %+v", b)
	}
	// Queued, no agent has it yet; taken, one works on it.
	if b.Taken {
		t.Errorf("a queued request counted as taken: %+v", b)
	}
	setState := func(state string) review.ThreadTalk {
		t.Helper()
		if _, err := s.db.Exec(`UPDATE agent_requests SET state = ? WHERE id = 'req_01J00000000000000000000001'`, state); err != nil {
			t.Fatal(err)
		}
		return talks(chg1)[thB]
	}
	if x := setState("taken"); !x.Requested || !x.Taken {
		t.Errorf("a request taken: %+v", x)
	}
	if x := setState("queued"); !x.Requested || x.Taken {
		t.Errorf("queued again: %+v", x)
	}
	if _, ok := got[thOther]; ok {
		t.Errorf("chg2's thread read as chg1's: %+v", got[thOther])
	}
	// The fixes an agent ended are its last move; the user's cancel, and a reply, are none.
	if !a.FinishedAt.IsZero() || !b.FinishedAt.IsZero() {
		t.Errorf("ended: thA %v, thB %v", a.FinishedAt, b.FinishedAt)
	}
	ended := func(n int, state string) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES (?,?,'fix',?,?,?,'user:tui',?,?)`, "req_01J0000000000000000000001"+string(rune('A'+n)), chg1, `["`+thA+`"]`, oid("a"), state, fmtTime(t0), fmtTime(at(n))); err != nil {
			t.Fatal(err)
		}
	}
	for n, state := range []string{"canceled", "done", "failed", "withdrawn", "canceled"} {
		ended(n, state)
		want := at(min(n, 3))
		if n == 0 {
			want = time.Time{}
		}
		if got := talks(chg1)[thA]; !got.FinishedAt.Equal(want) || got.Requested {
			t.Errorf("after %s: %+v, want finished at %v", state, got, want)
		}
	}
	other := talks(chg2)[thOther]
	if other.UserSays != 0 || other.AgentSays != 1 || other.Requested {
		t.Errorf("chg2's thread = %+v", other)
	}

	// The agents' proposals that may be no more: the versions kept, those edited and the
	// replies taken; not the user's texts, nor another change's.
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	proposed := func(when string, th review.ThreadID, want time.Time) {
		t.Helper()
		if got := talks(chg1)[th]; !got.ProposedAt.Equal(want) {
			t.Errorf("%s: proposed at %v, want %v", when, got.ProposedAt, want)
		}
	}
	const version = `INSERT INTO proposal_versions (thread_id, kind, version, body, written_by, created_at) VALUES (?,?,?,'b',?,?)`
	proposed("none", thA, time.Time{})
	exec(version, thA, "plan", 1, string(user), fmtTime(at(9)))
	proposed("the user's version", thA, time.Time{})
	exec(version, thA, "plan", 2, string(agent), fmtTime(at(4)))
	exec(version, thA, "reply", 1, string(agent), fmtTime(at(3)))
	exec(version, thOther, "plan", 1, string(agent), fmtTime(at(9)))
	proposed("versions kept", thA, at(4))
	if _, ok := talks(chg1)[thOther]; ok {
		t.Error("chg2's version read as chg1's")
	}
	const message = `INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES (?,?,?,?,'b',?,?)`
	exec(message, msgID(20), chg1, string(agent), "discarded", thA, fmtTime(at(9)))
	proposed("a record of one thrown away, whose version tells when", thA, at(4))
	exec(message, msgID(21), chg1, string(agent), "edited", thA, fmtTime(at(5)))
	proposed("edited", thA, at(5))
	const reply = `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, state, created_at, updated_at, accepted_at) VALUES (?,?,?,'b',?,?,?,?,?)`
	exec(reply, "rp_1", chg1, thA, string(user), "posted", fmtTime(at(9)), fmtTime(at(9)), nil)
	proposed("the user's reply sent", thA, at(5))
	exec(reply, "rp_2", chg1, thA, string(agent), "posted", fmtTime(at(6)), fmtTime(at(9)), fmtTime(at(7)))
	proposed("the agent's reply sent", thA, at(7))
}

// The dashboard counts a local thread of one's own change by its talk, as the screens do
// (review.StatusWithTalk): a thread with only a say of the user's waits for the agent; one
// whose last word is the agent's is not the user's turn (no "unreplied").
func TestDashCountsTalk(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	thSay, thAgent := "th_01J0000000000000000000000A", "th_01J0000000000000000000000B"
	local := func(id string) string {
		return `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin) VALUES ('` + id + `','` + chg1 +
			`','open','user:tui','` + attackTS + `','` + attackTS + `','local')`
	}
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','x','2026-01-02T00:00:00Z')`,
		local(thSay), local(thAgent),
		`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES ('`+msgID(1)+`','`+chg1+
			`','user:tui','say','見て','`+thSay+`','2026-01-01T00:00:01.000000000Z')`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at) VALUES ('cm_01J0000000000000000000000B1','`+
			thAgent+`','agent:cli','sent_local','b',1,'`+attackTS+`','`+attackTS+`')`,
	)
	s := attackSummary(t, c)
	if len(s.Changes) != 1 {
		t.Fatalf("summary = %+v", s)
	}
	if st := s.Changes[0].States; st.Waiting != 1 || st.Unreplied != 0 {
		t.Errorf("states = %+v", st)
	}
}
