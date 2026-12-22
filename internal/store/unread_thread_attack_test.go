//go:build !windows

package store

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Past maxUnreadCounted the newest words are counted, never more than the whole; rows that
// are broken (the .git directory is anyone's) do not fail the read.
func TestUnreadByThreadLimitAndBrokenRowsAttack(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent := actor.AgentMCP("claude")
	th := func(n int) review.ThreadID {
		return review.ThreadID(fmt.Sprintf("th_%026d", n))
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := 1; i <= 3*maxUnreadCounted; i++ {
			m := newMsg(i, chg1, agent, review.MessageSay)
			m.ThreadID = th(1)
			if i > 2*maxUnreadCounted+40 {
				m.ThreadID = th(2)
			}
			if err := tx.InsertMessage(m); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read := func() (map[review.ThreadID]int, int64) {
		t.Helper()
		var by map[review.ThreadID]int
		var all int64
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			if by, err = tx.UnreadByThread(chg1); err != nil {
				return err
			}
			m, err := tx.ConversationMarks(chg1)
			all = m.Unread
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return by, all
	}
	by, all := read()
	if by[th(1)] != 40 || by[th(2)] != 60 || all != maxUnreadCounted {
		t.Errorf("past the limit: %v, %d in all", by, all)
	}

	// Newer rows of no form: a thread that is a blob or junk, a time that is not text.
	for i, bad := range []struct{ thread, at any }{
		{[]byte{0xff, 0x00}, "2999-01-01T00:00:00Z"},
		{"th_\x1b[31m", "2999-01-01T00:00:01Z"},
		{int64(7), "2999-01-01T00:00:02Z"},
		{string(th(3)), []byte("2999-01-01T00:00:03Z")},
	} {
		if _, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES (?,?,?,?,?,?,?)`,
			msgID(900000+i), chg1, "agent:mcp:claude", "say", "b", bad.thread, bad.at); err != nil {
			t.Fatal(err)
		}
	}
	by, all = read()
	sum := 0
	for id, n := range by {
		sum += n
		if id != th(1) && id != th(2) {
			t.Errorf("a thread of no form: %q", id)
		}
	}
	if int64(sum) > all {
		t.Errorf("%d by thread, %d in all", sum, all)
	}
	// read_at that is not text: everything is unread, as ConversationMarks has it.
	if _, err := s.db.Exec(`INSERT INTO message_reads (change_id, read_at) VALUES (?, 12345)`, chg1); err != nil {
		t.Fatal(err)
	}
	if by, _ := read(); by[th(2)] == 0 {
		t.Errorf("a broken read_at: %v", by)
	}
}
