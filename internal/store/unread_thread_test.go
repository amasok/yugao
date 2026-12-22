//go:build !windows

package store

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The unread by thread are the words ConversationMarks counts, each on its thread
// (openspec/changes/local-canvas design-review.md 2.3): the agents' only, after read_at only,
// this change's only, none for the talk of the whole change.
func TestUnreadByThread(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent := actor.AgentMCP("claude")
	th := func(n int) review.ThreadID {
		id, err := review.ParseThreadID(fmt.Sprintf("th_%026d", n))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	put := func(n int, c review.ChangeID, by actor.Actor, kind review.MessageKind, on review.ThreadID) {
		t.Helper()
		m := newMsg(n, c, by, kind)
		m.ThreadID = on
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertMessage(m) }); err != nil {
			t.Fatal(err)
		}
	}
	want := func(name string, w map[review.ThreadID]int, all int64) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			got, err := tx.UnreadByThread(chg1)
			if err != nil {
				return err
			}
			if !maps.Equal(got, w) {
				t.Errorf("%s: %v, want %v", name, got, w)
			}
			m, err := tx.ConversationMarks(chg1)
			if m.Unread != all {
				t.Errorf("%s: %d in all, want %d", name, m.Unread, all)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	want("nothing", map[review.ThreadID]int{}, 0)
	put(1, chg1, agent, review.MessageSay, th(1))
	put(2, chg1, agent, review.MessageSay, th(2))
	put(3, chg1, actor.UserTUI, review.MessageSay, th(2))
	put(4, chg1, agent, review.MessageDiscarded, th(2))
	put(5, chg1, agent, review.MessageSay, "")
	put(6, chg2, agent, review.MessageSay, th(1))
	put(7, chg1, agent, review.MessageSay, th(2))
	want("all", map[review.ThreadID]int{th(1): 1, th(2): 2}, 4)
	if err := s.Update(ctx, func(tx *Tx) error {
		_, err := tx.ReadConversation(chg1, t0.Add(2*time.Second))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want("read up to 2", map[review.ThreadID]int{th(2): 1}, 2)
}
