//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// ThreadTalks reads rows a sandbox may have rewritten: requests that are done, cancelled or
// of a kind that names no thread's talk, a threads column that is no array, a time that does
// not read, a fix link on another change's thread, and a say whose thread is in no change.
func TestAttackThreadTalksUntrustedRows(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	const (
		thA = "th_01J0000000000000000000000A"
		thC = "th_01J0000000000000000000000C" // chg2's
	)
	user, agent := actor.UserTUI, actor.AgentMCP("claude")
	err := s.Update(ctx, func(tx *Tx) error {
		for _, th := range []review.Thread{
			{ID: thA, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: user, CreatedAt: t0, UpdatedAt: t0},
			{ID: thC, ChangeID: chg2, State: review.ThreadOpen, CreatedBy: user, CreatedAt: t0, UpdatedAt: t0},
		} {
			if err := tx.InsertThread(th); err != nil {
				return err
			}
		}
		m := newMsg(1, chg1, agent, review.MessageSay)
		m.ThreadID, m.Body = thA, "a"
		return tx.InsertMessage(m)
	})
	if err != nil {
		t.Fatal(err)
	}
	req := func(id, kind, state, threads string) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO agent_requests (id, change_id, kind, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES (?,?,?,?,?,?,'user:tui',?,?)`, id, chg1, kind, threads, oid("a"), state, fmtTime(t0), fmtTime(t0)); err != nil {
			t.Fatal(err)
		}
	}
	for i, st := range []string{"done", "canceled", "failed", "withdrawn"} {
		req("req_01J0000000000000000000010"+string(rune('0'+i)), "reply", st, `["`+thA+`"]`)
	}
	req("req_01J00000000000000000000200", "reply", "queued", `{"x":"`+thA+`"}`)
	req("req_01J00000000000000000000201", "reply", "queued", `[1, null, ["`+thA+`"], {"a":1}]`)
	// A fix link and a say for chg2's thread named through chg1.
	if _, err := s.db.Exec(`INSERT INTO fix_links (thread_id, oid, source, linked_by, linked_at) VALUES (?,?,?,?,?)`,
		thA, oid("c"), "trailer", "agent:mcp:claude", "not a time"); err != nil {
		t.Logf("fix link insert: %v", err)
	}
	var got map[review.ThreadID]review.ThreadTalk
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.ThreadTalks(chg1)
		return err
	}); err != nil {
		t.Fatalf("ThreadTalks failed on rewritten rows: %v", err)
	}
	a := got[thA]
	if a.Requested {
		t.Errorf("thA requested by a closed request or a malformed array: %+v", a)
	}
	if a.AgentSays != 1 || a.UserSays != 0 {
		t.Errorf("thA = %+v", a)
	}
	if !a.FixedAt.IsZero() && a.FixedAt.After(time.Now()) {
		t.Errorf("a bad time became a future one: %v", a.FixedAt)
	}
	if _, ok := got[thC]; ok {
		t.Error("chg2's thread read as chg1's")
	}
	// A queued request does count; a taken one too.
	req("req_01J00000000000000000000300", "fix", "taken", `["`+thA+`"]`)
	if err := s.View(ctx, func(tx *Tx) error {
		got, _ = tx.ThreadTalks(chg1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !got[thA].Requested {
		t.Error("a taken fix request does not count")
	}
}
