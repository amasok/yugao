package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 18 (stage 9): an agent's draft the user had put in what to send, or made a memo,
// is accepted then (its updated_at); the others are not, whoever wrote them or in whatever
// state; the user's own never.
func TestMigration18AcceptsPickedAgentDraftsAttack(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 18 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:17])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	created, updated := fmtTime(t0), fmtTime(t0.Add(time.Hour))
	n := 0
	put := func(by string, picked, memo int, state string) string {
		n++
		id := review.PrefixReply + msgID(n)[len(review.PrefixMessage):]
		th := review.PrefixThread + msgID(n)[len(review.PrefixMessage):]
		// one live draft per thread: each reply has a thread of its own
		if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject)
  VALUES (?,?,'open','github:rev',?,?,'github',?, 'line')`, th, chg1, created, created, "PRRT_"+th); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, memo, state, created_at, updated_at)
  VALUES (?,?,?,'b',?,?,?,?,?,?)`, id, chg1, th, by, picked, memo, state, created, updated); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return id
	}
	want := map[string]bool{
		put("agent:mcp:claude", 1, 0, "draft"): true,  // picked by the user
		put("agent:cli", 0, 1, "draft"):        true,  // memo
		put("agent:mcp:claude", 0, 0, "draft"): false, // waiting still
		put("user:tui", 1, 0, "draft"):         false, // the user's own
		put("user:tui", 0, 1, "draft"):         false,
		put("agent:cli", 1, 0, "posted"):       true, // what was sent was taken (its updated_at)
		put("USERX:tui", 1, 0, "draft"):        true, // not a user's writer (substr 5 is "USERX")
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, taken := range want {
		var at *string
		if err := s.db.QueryRow(`SELECT accepted_at FROM gh_replies WHERE id = ?`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		switch {
		case taken && (at == nil || *at != updated):
			t.Errorf("%s: accepted_at = %v, want %s", id, at, updated)
		case !taken && at != nil:
			t.Errorf("%s: accepted_at = %s, want none", id, *at)
		}
	}
	// And read back through the store: accepted, not a proposal waiting.
	if err := s.View(ctx, func(tx *Tx) error {
		for id, taken := range want {
			r, ok, err := tx.Reply(id)
			if err != nil || !ok {
				t.Fatalf("%s: %v %v", id, ok, err)
			}
			if taken == r.AcceptedAt.IsZero() {
				t.Errorf("%s: AcceptedAt %v, taken %v", id, r.AcceptedAt, taken)
			}
			if taken && r.State == review.ReplyDraft && r.ProposalState() == review.ProposalWaiting {
				t.Errorf("%s: still waiting", id)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A second open changes nothing.
	s.Close()
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != len(all) {
		t.Errorf("user_version = %d", v)
	}
}

func openAgentStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/y"))
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func msgID(n int) string {
	const digits = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	b := []byte(strings.Repeat("0", 26))
	for i := 25; i >= 0 && n > 0; i-- {
		b[i] = digits[n%32]
		n /= 32
	}
	return review.PrefixMessage + string(b)
}

func newMsg(n int, c review.ChangeID, by actor.Actor, kind review.MessageKind) review.Message {
	return review.Message{ID: msgID(n), ChangeID: c, Author: by, Kind: kind, Body: "b", CreatedAt: t0.Add(time.Duration(n) * time.Second)}
}

// 2,000 a change: the agents' oldest "say" goes, in the order said, never another change's,
// and never one by a user, a discarded or edited proposal or a request; the order of the
// rest is kept.
func TestInsertMessageEvictionAttack(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent, user := actor.AgentMCP("claude"), actor.UserTUI
	err := s.Update(ctx, func(tx *Tx) error {
		n := 0
		next := func() int { n++; return n }
		// chg2 has a full conversation of its own: untouched by chg1's.
		for i := 0; i < review.MaxMessagesPerChange; i++ {
			if err := tx.InsertMessage(newMsg(100000+i, chg2, agent, review.MessageSay)); err != nil {
				return err
			}
		}
		// chg1: a user say, a discarded proposal, then agent says up to the limit.
		if err := tx.InsertMessage(newMsg(next(), chg1, user, review.MessageSay)); err != nil {
			return err
		}
		if err := tx.InsertMessage(newMsg(next(), chg1, agent, review.MessageDiscarded)); err != nil {
			return err
		}
		for i := 0; i < review.MaxMessagesPerChange-2; i++ {
			if err := tx.InsertMessage(newMsg(next(), chg1, agent, review.MessageSay)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Three more: the first three agent says go.
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := 0; i < 3; i++ {
			if err := tx.InsertMessage(newMsg(50000+i, chg1, agent, review.MessageSay)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		ms, err := tx.Messages(chg1, "")
		if err != nil {
			return err
		}
		if len(ms) != review.MaxMessagesPerChange {
			t.Errorf("chg1 keeps %d", len(ms))
		}
		if ms[0].Author != user || ms[1].Kind != review.MessageDiscarded {
			t.Errorf("the user's and the discarded one went: %+v %+v", ms[0], ms[1])
		}
		// ids 1 and 2 are the user's and the discarded; 3, 4 and 5 were the first says: gone.
		if ms[2].ID != msgID(6) {
			t.Errorf("the oldest agent say left is %s", ms[2].ID)
		}
		if last := ms[len(ms)-1]; last.ID != msgID(50002) {
			t.Errorf("last = %s", last.ID)
		}
		other, err := tx.Messages(chg2, "")
		if err != nil {
			return err
		}
		if len(other) != review.MaxMessagesPerChange || other[0].ID != msgID(100000) {
			t.Errorf("chg2 touched: %d first %s", len(other), other[0].ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Past the limit with none an agent said: refused, and the transaction leaves what was there.
func TestInsertMessageRefusedWhenFullOfKeptAttack(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	err := s.Update(ctx, func(tx *Tx) error {
		for i := 0; i < review.MaxMessagesPerChange; i++ {
			kind := []review.MessageKind{review.MessageDiscarded, review.MessageEdited, review.MessageRequest, review.MessageSay}[i%4]
			by := actor.AgentMCP("c")
			if kind == review.MessageSay {
				by = actor.UserAuto // not an agent's
			}
			if err := tx.InsertMessage(newMsg(i+1, chg1, by, kind)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{actor.AgentMCP("c"), actor.UserTUI} {
		err := s.Update(ctx, func(tx *Tx) error { return tx.InsertMessage(newMsg(9000, chg1, by, review.MessageSay)) })
		if err != review.ErrTooManyMessages {
			t.Errorf("%s past 2,000 kept ones: %v", by, err)
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM agent_messages WHERE change_id = ?`, chg1).Scan(&n); err != nil || n != review.MaxMessagesPerChange {
		t.Errorf("%d rows: %v", n, err)
	}
}

// The table's own limits hold for what bypasses the use cases: a body of 0 or 64 KiB + 1
// bytes, a kind that is none, a change that is not there.
func TestAgentMessagesTableChecksAttack(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	ins := func(id, chg, kind, body string) error {
		_, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES (?,?,?,?,?,?)`,
			id, chg, "agent:cli", kind, body, "2031-05-05T12:00:00Z")
		return err
	}
	if err := ins(msgID(1), chg1, "say", ""); err == nil {
		t.Error("an empty body")
	}
	if err := ins(msgID(2), chg1, "say", strings.Repeat("a", 65537)); err == nil {
		t.Error("a body of 65537 bytes")
	}
	if err := ins(msgID(3), chg1, "say", strings.Repeat("あ", 21846)); err == nil {
		t.Error("21846 3-byte characters (65538 bytes)")
	}
	if err := ins(msgID(4), chg1, "shout", "x"); err == nil {
		t.Error("a kind that is none")
	}
	if err := ins(msgID(5), chg1, "say", strings.Repeat("a", 65536)); err != nil {
		t.Errorf("65536 bytes: %v", err)
	}
	if err := ins(msgID(6), "chg_nothere00000000000000000", "say", "x"); err == nil {
		t.Error("a change that is not there")
	}
}

// What anyone who can write the file puts in a row is read as far as it can be trusted: a
// row of another change or of an id that is none is left out, a line that is no positive
// integer is none, a thread id that is none is dropped, and a line without a path is none.
func TestMessagesRowTrustAttack(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	ins := func(id, chg string, path, line, thread any) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, path, line, thread_id, created_at)
  VALUES (?,?,'agent:cli','say','b',?,?,?,'2031-05-05T12:00:00Z')`, id, chg, path, line, thread); err != nil {
			t.Fatal(err)
		}
	}
	ins(msgID(1), chg1, "a.go", 5, nil)
	ins(msgID(2), chg1, "a.go", -4, nil)
	ins(msgID(3), chg1, "a.go", "7", nil) // text, not an integer
	ins(msgID(4), chg1, "a.go", 2.5, nil) // real
	ins(msgID(5), chg1, nil, 9, nil)      // a line without a path
	ins(msgID(6), chg1, "a.go", 3, "not-a-thread")
	ins("x", chg1, nil, nil, nil) // an id that is none
	ins("msg_short", chg1, nil, nil, nil)
	ins(msgID(8), chg2, "a.go", 1, nil) // another change
	var got []review.Message
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.Messages(chg1, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("%d messages: %+v", len(got), got)
	}
	lines := []int{5, 0, 7, 0, 0, 3} // "7" becomes 7 by the column's integer affinity
	for i, m := range got {
		if m.Line != lines[i] {
			t.Errorf("message %d: line %d, want %d", i+1, m.Line, lines[i])
		}
		if m.ChangeID != chg1 {
			t.Errorf("message %d of %s", i+1, m.ChangeID)
		}
	}
	if got[5].ThreadID != "" {
		t.Errorf("a thread id that is none kept: %q", got[5].ThreadID)
	}
	// after a message of another change's id is none.
	if err := s.View(ctx, func(tx *Tx) error {
		if _, err := tx.Messages(chg1, msgID(8)); err != review.ErrNoMessage {
			t.Errorf("after another change's id: %v", err)
		}
		if _, err := tx.Messages(chg1, "x'; DROP TABLE agent_messages; --"); err != review.ErrNoMessage {
			t.Errorf("after an injected id: %v", err)
		}
		// The positions a wait reads from (design-wait.md 2.4): the last of an id that
		// reads (not the rows of no id after it), the change's own only.
		if _, err := tx.MessageRow(chg1, msgID(8)); err != review.ErrNoMessage {
			t.Errorf("the row of another change's id: %v", err)
		}
		all := func(actor.Actor, review.ThreadID) bool { return true }
		last, id, err := tx.LastMessageRow(chg1, all)
		if err != nil || id != msgID(6) || last <= 0 {
			t.Errorf("last of chg1: %d %q %v", last, id, err)
		}
		// A writer not shown: the position stays the last, the id names none.
		if r, id, err := tx.LastMessageRow(chg1, func(actor.Actor, review.ThreadID) bool { return false }); err != nil || id != "" || r != last {
			t.Errorf("none shown: %d %q %v", r, id, err)
		}
		if r, id, err := tx.LastMessageRow("chg_none", all); err != nil || id != "" || r != 0 {
			t.Errorf("last of none: %d %q %v", r, id, err)
		}
		r4, err := tx.MessageRow(chg1, msgID(4))
		if err != nil {
			t.Fatal(err)
		}
		ms, err := tx.MessagesAfterRow(chg1, r4)
		if err != nil || len(ms) != 2 || ms[0].ID != msgID(5) || ms[1].ID != msgID(6) {
			t.Errorf("after the row of 4: %+v %v", ms, err)
		}
		if all, err := tx.MessagesAfterRow(chg1, 0); err != nil || len(all) != 6 {
			t.Errorf("after 0: %d %v", len(all), err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM agent_messages`).Scan(&n); err != nil || n != 9 {
		t.Errorf("table: %d %v", n, err)
	}
}
