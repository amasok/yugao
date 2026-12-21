package review

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// TalkStateOf's edges: a writer of no known kind moves nothing, an agent's draft is no
// answer, zero times, a tie with an addressed mark, and the first row (resolved) wins over a
// request. NeedsAgent and StatusWithTalk follow it.
func TestAttackTalkStateOfEdges(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	agent := actor.AgentMCP("claude")
	cm := func(by actor.Actor, st CommentState, n int) Comment {
		return Comment{Author: by, State: st, CreatedAt: at(n), UpdatedAt: at(n)}
	}
	open := Thread{State: ThreadOpen}
	cases := []struct {
		name string
		th   Thread
		cms  []Comment
		talk ThreadTalk
		want TalkState
	}{
		{"an agent's draft is no answer", open, nil, ThreadTalk{UserAt: at(1)}, TalkAwaitingAgent},
		{"an agent's draft after the say", open, []Comment{cm(agent, Draft, 5)}, ThreadTalk{UserAt: at(1)}, TalkAwaitingAgent},
		{"a stranger's comment is no answer", open, []Comment{cm(actor.Actor("github:octocat"), SentLocal, 5)}, ThreadTalk{UserAt: at(1)}, TalkAwaitingAgent},
		{"a stranger's comment is no say of the user", open, []Comment{cm(actor.Actor("github:octocat"), SentLocal, 5)}, ThreadTalk{}, TalkOpen},
		{"zero times", open, nil, ThreadTalk{UserSays: 1}, TalkOpen},
		{"addressed at the user's time", Thread{State: ThreadAddressed, UpdatedAt: at(2)}, nil, ThreadTalk{UserAt: at(2)}, TalkAwaitingAgent},
		{"addressed, the user's say before", Thread{State: ThreadAddressed, UpdatedAt: at(3)}, nil, ThreadTalk{UserAt: at(2)}, TalkOpen},
		{"addressed with a zero update time", Thread{State: ThreadAddressed}, nil, ThreadTalk{UserAt: at(2)}, TalkAwaitingAgent},
		{"open thread's update time is no agent move", Thread{State: ThreadOpen, UpdatedAt: at(9)}, nil, ThreadTalk{UserAt: at(2)}, TalkAwaitingAgent},
		{"resolved with a request", Thread{State: ThreadResolved}, nil, ThreadTalk{Requested: true}, TalkResolved},
		{"a request alone", open, nil, ThreadTalk{Requested: true}, TalkAwaitingAgent},
		{"the agent's say at the user's comment time", open, []Comment{cm(actor.UserTUI, SentLocal, 2)}, ThreadTalk{AgentAt: at(2)}, TalkAwaitingAgent},
		{"the agent's say after the user's comment", open, []Comment{cm(actor.UserTUI, SentLocal, 2)}, ThreadTalk{AgentAt: at(3)}, TalkOpen},
		{"a fix at the say's time", open, nil, ThreadTalk{UserAt: at(2), FixedAt: at(2)}, TalkAwaitingAgent},
	}
	for _, c := range cases {
		if got := TalkStateOf(c.th, c.cms, c.talk); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		local := c.talk
		local.Local = true
		if got := NeedsAgent(c.th, c.cms, GHSide{Talk: local}); got != (c.want == TalkAwaitingAgent) {
			t.Errorf("%s: NeedsAgent %v for %s", c.name, got, c.want)
		}
		s := StatusWithTalk(c.th, c.cms, ThreadMark{}, "", "", local)
		if s.Waiting != (c.want == TalkAwaitingAgent) || s.Resolved != (c.want == TalkResolved) || s.Unreplied {
			t.Errorf("%s: status %+v for %s", c.name, s, c.want)
		}
		// Not a talk: the state of the talk never reaches a thread that is not local.
		if c.talk.UserAt.IsZero() {
			continue
		}
		if s := StatusWithTalk(c.th, c.cms, ThreadMark{}, "", "", c.talk); s.Waiting && c.want != TalkAwaitingAgent && !c.talk.Requested {
			t.Errorf("%s: a not-local thread read as a talk: %+v", c.name, s)
		}
	}
	// A GitHub thread is never a talk, whatever Local says.
	gh := Thread{State: ThreadOpen, Origin: OriginGitHub}
	if s := StatusWithTalk(gh, nil, ThreadMark{}, "", "", ThreadTalk{Local: true, UserAt: at(1)}); s.Waiting {
		t.Errorf("a GitHub thread read as a talk: %+v", s)
	}
}
