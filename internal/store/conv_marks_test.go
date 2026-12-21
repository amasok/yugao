//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The conversation's marks (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.1): the agents'
// say only, after read_at only, all of them with no read_at; the wait from the user's last
// say or request until an agent says something (a proposal's record does not end it).
func TestConversationMarks(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent, user := actor.AgentMCP("claude"), actor.UserTUI
	put := func(n int, c review.ChangeID, by actor.Actor, kind review.MessageKind) {
		t.Helper()
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertMessage(newMsg(n, c, by, kind)) }); err != nil {
			t.Fatal(err)
		}
	}
	marks := func(c review.ChangeID) review.ConversationMarks {
		t.Helper()
		var m review.ConversationMarks
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			m, err = tx.ConversationMarks(c)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }

	if m := marks(chg1); m != (review.ConversationMarks{}) {
		t.Fatalf("no messages: %+v", m)
	}
	put(1, chg1, user, review.MessageSay)
	if m := marks(chg1); m.Unread != 0 || !m.AwaitingSince.Equal(at(1)) || !m.ReadAt.IsZero() {
		t.Fatalf("after the user's say: %+v", m)
	}
	put(2, chg1, agent, review.MessageSay)
	put(3, chg1, agent, review.MessageDiscarded) // the user's doing, kept as the agent's
	put(4, chg1, agent, review.MessageAccepted)
	put(5, chg1, agent, review.MessageEdited)
	put(6, chg1, agent, review.MessageSay)
	// No row in message_reads: every say of an agent is unread.
	if m := marks(chg1); m.Unread != 2 || !m.AwaitingSince.IsZero() {
		t.Fatalf("after the agent's says: %+v", m)
	}
	// A request waits; a proposal's record does not end the wait.
	put(7, chg1, user, review.MessageRequest)
	put(8, chg1, agent, review.MessageDiscarded)
	if m := marks(chg1); !m.AwaitingSince.Equal(at(7)) {
		t.Fatalf("after the request: %+v", m)
	}
	// Read up to the first say: the second only is unread.
	var moved bool
	if err := s.Update(ctx, func(tx *Tx) error {
		var err error
		moved, err = tx.ReadConversation(chg1, at(2))
		return err
	}); err != nil || !moved {
		t.Fatalf("read: %v %v", moved, err)
	}
	if m := marks(chg1); m.Unread != 1 || !m.ReadAt.Equal(at(2)) {
		t.Fatalf("read up to 2: %+v", m)
	}
	put(9, chg1, agent, review.MessageSay)
	if m := marks(chg1); m.Unread != 2 || !m.AwaitingSince.IsZero() {
		t.Fatalf("the agent answered: %+v", m)
	}
	// Another change's are its own.
	if m := marks(chg2); m != (review.ConversationMarks{}) {
		t.Fatalf("chg2: %+v", m)
	}
}

// The unread are counted up to maxUnreadCounted (a row shows 99+): no more are read.
func TestConversationMarksUnreadBounded(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := 1; i <= maxUnreadCounted+50; i++ {
			if err := tx.InsertMessage(newMsg(i, chg1, actor.AgentMCP("claude"), review.MessageSay)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var m review.ConversationMarks
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		m, err = tx.ConversationMarks(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if m.Unread != maxUnreadCounted {
		t.Errorf("unread = %d, want %d", m.Unread, maxUnreadCounted)
	}
}

// ReadConversation moves forward only, and writes only then: the same time twice moves
// data_version once (11.2), an older time not at all.
func TestReadConversationForwardOnly(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('`+chg1+`','mine','main','feat/x','o','o','o','user',1,'open','T','user:tui','`+fmtTime(t0)+`','`+fmtTime(t0)+`')`)
	w, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	read := func(at time.Time) bool {
		t.Helper()
		var moved bool
		if err := w.Update(bg, func(tx *Tx) error {
			var err error
			moved, err = tx.ReadConversation(chg1, at)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return moved
	}
	dv := func() int64 {
		t.Helper()
		v, err := r.DataVersion(bg)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v0 := dv()
	if !read(t0.Add(time.Minute)) {
		t.Fatal("the first read did not move")
	}
	v1 := dv()
	if v1 == v0 {
		t.Fatal("data_version did not move on the first read")
	}
	if read(t0.Add(time.Minute)) || read(t0) {
		t.Fatal("the same or an older time moved the mark")
	}
	if v2 := dv(); v2 != v1 {
		t.Errorf("data_version moved without a write: %d → %d", v1, v2)
	}
	var got string
	if err := w.db.QueryRow(`SELECT read_at FROM message_reads WHERE change_id = ?`, chg1).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != fmtTime(t0.Add(time.Minute)) {
		t.Errorf("read_at = %s", got)
	}
}

// The cross-repo view reads the marks of one's own changes and of other people's pull
// requests (11.1).
func TestCrossSummaryConversationMarks(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	const theirs = "chg_01J0000000000000000000CCCC"
	at := func(n int) string { return fmtTime(t0.Add(time.Duration(n) * time.Second)) }
	msg := func(n int, chg, by, kind string) string {
		return `INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES ('` + msgID(n) + `','` + chg + `','` + by + `','` + kind + `','b','` + at(n) + `')`
	}
	rawExec(t, c,
		change+`('`+chg1+`','mine','main','feat/x','o','o','o','user',1,'open','T','user:tui','`+at(0)+`','`+at(0)+`')`,
		change+`('`+theirs+`','theirs','main','feat/t','o','o','o','user',1,'open','U','user:tui','`+at(0)+`','`+at(0)+`')`,
		`UPDATE changes SET pr_number = 7 WHERE id = '`+theirs+`'`,
		msg(1, chg1, "agent:mcp:claude", "say"),
		msg(2, chg1, "agent:mcp:claude", "say"),
		msg(3, chg1, "agent:cli", "discarded"),
		msg(4, chg1, "user:tui", "say"),
		`INSERT INTO message_reads (change_id, read_at) VALUES ('`+chg1+`','`+at(1)+`')`,
		msg(5, theirs, "agent:cli", "say"),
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
	if len(s.Changes) != 1 || len(s.TheirsOpen) != 1 {
		t.Fatalf("changes %d theirs %d", len(s.Changes), len(s.TheirsOpen))
	}
	m := s.Changes[0].Marks
	if m.Unread != 1 || !m.AwaitingSince.Equal(t0.Add(4*time.Second)) {
		t.Errorf("mine: %+v", m)
	}
	if tm := s.TheirsOpen[0].Marks; tm.Unread != 1 || !tm.AwaitingSince.IsZero() {
		t.Errorf("theirs: %+v", tm)
	}
}
