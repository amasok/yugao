package review

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// What each kind of change takes (local-canvas design-ask.md 2 章): before its pull request
// one's own change takes a review, a fix and a request in one line, but no replies.
func TestNewRequestKindsByChange(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	local := Change{ID: "chg_1", Role: RoleMine, State: StateOpen, HeadOID: "h"}
	own := Change{ID: "chg_1", Role: RoleMine, State: StatePublished, PRNumber: 7, HeadOID: "h"}
	theirs := Change{ID: "chg_2", Role: RoleTheirs, State: StateOpen, PRNumber: 9, HeadOID: "h"}
	closed := Change{ID: "chg_3", Role: RoleMine, State: StateClosed, HeadOID: "h"}
	kinds := []RequestKind{RequestReply, RequestFix, RequestReview, RequestAsk}
	for _, tc := range []struct {
		name string
		c    Change
		want [4]error
	}{
		{"before the PR", local, [4]error{ErrRequestNoPR, nil, nil, nil}},
		{"own PR", own, [4]error{nil, nil, ErrRequestKindRole, nil}},
		{"another's PR", theirs, [4]error{ErrRequestKindRole, ErrRequestKindRole, nil, nil}},
		{"closed", closed, [4]error{ErrChangeClosed, ErrChangeClosed, ErrChangeClosed, ErrChangeClosed}},
	} {
		for i, k := range kinds {
			var ths []ThreadID
			if k.TakesThreads() {
				ths = []ThreadID{"th_1"}
			}
			r, err := NewRequest("req_1", tc.c, actor.UserTUI, k, ths, "x", now)
			if !errors.Is(err, tc.want[i]) || (tc.want[i] == nil && err != nil) {
				t.Errorf("%s, %s: %v, want %v", tc.name, k, err, tc.want[i])
			}
			if err == nil && (r.Kind != k || r.State != RequestQueued || len(r.Threads) != len(ths) || r.HeadOID != "h") {
				t.Errorf("%s, %s: %+v", tc.name, k, r)
			}
		}
	}
	// The threads' rules are those of a pull request's.
	if _, err := NewRequest("req_1", local, actor.UserTUI, RequestFix, nil, "", now); !errors.Is(err, ErrRequestNeedsThreads) {
		t.Errorf("a fix with no thread: %v", err)
	}
	if _, err := NewRequest("req_1", local, actor.UserTUI, RequestReview, []ThreadID{"th_1"}, "", now); !errors.Is(err, ErrRequestNoThreads) {
		t.Errorf("a review with a thread: %v", err)
	}
	if _, err := NewRequest("req_1", local, actor.AgentCLI, RequestFix, []ThreadID{"th_1"}, "", now); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent's fix: %v", err)
	}
	if got := i18n.Message(i18n.Ja, ErrRequestNoPR); got != "返信案は PR を出したあとに頼めます" {
		t.Errorf("ErrRequestNoPR = %q", got)
	}
}

// An agent that ended a fix moved on its local threads: one only the user wrote on is open
// again; what the user writes after it waits for the agent. It is no move on a GitHub
// thread, whose fix brings a commit to accept.
func TestTalkStateFinished(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	open := Thread{State: ThreadOpen}
	for _, tc := range []struct {
		name string
		talk ThreadTalk
		want TalkState
	}{
		{"ended after the say", ThreadTalk{UserAt: at(1), FinishedAt: at(2)}, TalkOpen},
		{"said after it ended", ThreadTalk{UserAt: at(3), FinishedAt: at(2)}, TalkAwaitingAgent},
		{"the same time is the user's", ThreadTalk{UserAt: at(2), FinishedAt: at(2)}, TalkAwaitingAgent},
		{"asked again", ThreadTalk{UserAt: at(1), FinishedAt: at(2), Requested: true}, TalkAwaitingAgent},
	} {
		if got := TalkStateOf(open, nil, tc.talk); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	gh := Thread{State: ThreadOpen, Origin: OriginGitHub}
	if !gh.IsGitHub() {
		t.Fatal("not a GitHub thread")
	}
	talk := ThreadTalk{UserAt: at(1), UserSays: 1, FinishedAt: at(2)}
	without := talk
	without.FinishedAt = time.Time{}
	if got, want := AgentStateOf(gh, nil, GHSide{Talk: talk}), AgentStateOf(gh, nil, GHSide{Talk: without}); got != want {
		t.Errorf("a GitHub thread's ended fix moved it: %s, want %s", got, want)
	}
}
