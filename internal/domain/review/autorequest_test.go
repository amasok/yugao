package review

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// What actor.UserAuto may make: a request of replies with no note on one's own open pull
// request, and the message that records a request (#257, openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 2.3).
func TestAutoRequestDomain(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	mine := Change{ID: "ch_x", State: StatePublished, PRNumber: 1}
	ths := []ThreadID{"th_x"}
	r, err := NewAutoRequest("req_x", mine, actor.UserAuto, ths, now)
	if err != nil || r.Kind != RequestReply || r.Note != "" || r.CreatedBy != actor.UserAuto || r.State != RequestQueued {
		t.Fatalf("request = %+v, %v", r, err)
	}
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb, actor.AgentCLI, actor.AgentMCP("x"), "github:rev", ""} {
		if _, err := NewAutoRequest("req_x", mine, by, ths, now); !errors.Is(err, actor.ErrAutoOnly) {
			t.Errorf("%q asked by itself: %v", by, err)
		}
	}
	// Not the user's own way, which takes a note and any kind.
	if _, err := NewRequest("req_x", mine, actor.UserAuto, RequestFix, ths, "push it", now); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("NewRequest by user:auto: %v", err)
	}
	theirs, closed, noPR := mine, mine, mine
	theirs.Role, closed.State, noPR.PRNumber = RoleTheirs, StateClosed, 0
	for name, c := range map[string]Change{"theirs": theirs, "closed": closed, "no pull request": noPR} {
		if _, err := NewAutoRequest("req_x", c, actor.UserAuto, ths, now); err == nil {
			t.Errorf("asked on %s", name)
		}
	}
	if _, err := NewAutoRequest("req_x", mine, actor.UserAuto, nil, now); !errors.Is(err, ErrRequestNeedsThreads) {
		t.Errorf("no threads: %v", err)
	}

	m, err := NewMessage("msg_x", mine.ID, actor.UserAuto, MessageRequest, "@reply", now)
	if err != nil || m.Removable() {
		t.Errorf("message = %+v, %v (removable %v)", m, err, m.Removable())
	}
	for _, k := range []MessageKind{MessageSay, MessageAccepted, MessageEdited, MessageDiscarded} {
		if _, err := NewMessage("msg_x", mine.ID, actor.UserAuto, k, "x", now); !errors.Is(err, actor.ErrUnknownActor) {
			t.Errorf("%s by user:auto: %v", k, err)
		}
	}
	if (Message{Kind: MessageSay, Author: actor.UserAuto}).Removable() {
		t.Error("user:auto's goes as an agent's")
	}
	if by, ok := EventByOf(actor.UserAuto); !ok || by != EventByUser {
		t.Errorf("event by %q, %v", by, ok)
	}
}
