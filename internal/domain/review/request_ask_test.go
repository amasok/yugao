package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// A request in one line (ask, #243; openspec/changes/archive/2026-12-22-agent-watch design-ask.md 5.1): any
// open change, before a pull request too, one's own or another person's; no threads; a
// note of 1 byte to 2 KiB.
func TestNewRequestAsk(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	mine := Change{ID: "chg_1", Role: RoleMine, State: StateOpen, HeadOID: "h"}
	pr := mine
	pr.State, pr.PRNumber = StatePublished, 7
	theirs := Change{ID: "chg_2", Role: RoleTheirs, State: StateOpen, PRNumber: 9, HeadOID: "h"}
	for name, c := range map[string]Change{"before a PR": mine, "own PR": pr, "another's PR": theirs} {
		r, err := NewRequest("req_1", c, actor.UserTUI, RequestAsk, nil, "短くして", now)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if r.Kind != RequestAsk || r.State != RequestQueued || len(r.Threads) != 0 || r.Note != "短くして" || r.HeadOID != "h" {
			t.Errorf("%s: %+v", name, r)
		}
	}
	for _, tc := range []struct {
		name    string
		c       Change
		by      actor.Actor
		threads []ThreadID
		note    string
		want    error
	}{
		{"empty note", mine, actor.UserTUI, nil, "", ErrRequestAskNote},
		{"blank note", mine, actor.UserTUI, nil, " \n\t", ErrRequestAskNote},
		{"threads", pr, actor.UserTUI, []ThreadID{"th_1"}, "x", ErrRequestAskThreads},
		{"too long", mine, actor.UserTUI, nil, strings.Repeat("a", MaxRequestNoteBytes+1), ErrRequestNote},
		{"not UTF-8", mine, actor.UserTUI, nil, "\xff", ErrRequestNote},
		{"an agent", mine, actor.AgentCLI, nil, "x", actor.ErrUserOnly},
		{"closed", Change{ID: "chg_3", Role: RoleMine, State: StateClosed}, actor.UserTUI, nil, "x", ErrChangeClosed},
	} {
		if _, err := NewRequest("req_1", tc.c, tc.by, RequestAsk, tc.threads, tc.note, now); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	if _, err := NewRequest("req_1", mine, actor.UserTUI, RequestAsk, nil, strings.Repeat("a", MaxRequestNoteBytes), now); err != nil {
		t.Errorf("2 KiB: %v", err)
	}
	// Replies still need a pull request (the other kinds: request_local_test.go).
	if _, err := NewRequest("req_1", mine, actor.UserTUI, RequestReply, []ThreadID{"th_1"}, "", now); !errors.Is(err, ErrRequestNoPR) {
		t.Errorf("reply before a PR: %v", err)
	}
	// One open ask a change: a second is refused.
	open := []Request{{Kind: RequestAsk, State: RequestTaken}}
	if err := CheckOpenRequests(open, RequestAsk); !errors.Is(err, ErrRequestKindOpen) {
		t.Errorf("second ask: %v", err)
	}
	if !ValidRequestKind(RequestAsk) || ValidRequestKind("other") || RequestAsk.TakesThreads() || !RequestFix.TakesThreads() {
		t.Error("kinds")
	}
	if !ValidEvent(Event{Kind: EventAgentRequest, ChangeID: "chg_1", Request: "req_01J0000000000000000000000A",
		RequestKind: RequestAsk, By: EventByUser}) {
		t.Error("an event of ask")
	}
}
