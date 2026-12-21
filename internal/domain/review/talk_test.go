package review

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// A local thread's four states (openspec/changes/review-layout design-local.md 6.1), the
// first row that holds: resolved; a request names it; the user moved last (the same time is
// the user's); open. A draft is no move; marking it addressed and linking a fix are the
// agent's.
func TestTalkStateOf(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	agent := actor.AgentMCP("claude")
	cm := func(by actor.Actor, state CommentState, n int) Comment {
		return Comment{Author: by, State: state, CreatedAt: at(n), UpdatedAt: at(n)}
	}
	open := Thread{State: ThreadOpen}
	cases := []struct {
		name string
		th   Thread
		cms  []Comment
		talk ThreadTalk
		want TalkState
	}{
		{"nothing", open, nil, ThreadTalk{}, TalkOpen},
		{"the user said", open, nil, ThreadTalk{UserAt: at(1), UserSays: 1}, TalkAwaitingAgent},
		{"the agent answered", open, nil, ThreadTalk{UserAt: at(1), AgentAt: at(2)}, TalkOpen},
		{"the user wrote again", open, nil, ThreadTalk{UserAt: at(3), AgentAt: at(2)}, TalkAwaitingAgent},
		{"the same time is the user's", open, nil, ThreadTalk{UserAt: at(2), AgentAt: at(2)}, TalkAwaitingAgent},
		{"resolved comes first", Thread{State: ThreadResolved}, nil, ThreadTalk{UserAt: at(3), Requested: true}, TalkResolved},
		{"a request names it", open, nil, ThreadTalk{UserAt: at(1), AgentAt: at(5), Requested: true}, TalkAwaitingAgent},
		{"the user's comment sent", open, []Comment{cm(agent, SentLocal, 1), cm(actor.UserTUI, SentLocal, 2)}, ThreadTalk{}, TalkAwaitingAgent},
		{"a draft is no move", open, []Comment{cm(agent, SentLocal, 1), cm(actor.UserTUI, Draft, 2)}, ThreadTalk{}, TalkOpen},
		{"the agent's comment after the say", open, []Comment{cm(agent, SentLocal, 3)}, ThreadTalk{UserAt: at(2)}, TalkOpen},
		{"a fix linked after the say", open, nil, ThreadTalk{UserAt: at(2), FixedAt: at(3)}, TalkOpen},
		{"a fix linked before the say", open, nil, ThreadTalk{UserAt: at(4), FixedAt: at(3)}, TalkAwaitingAgent},
		{"marked addressed after the say", Thread{State: ThreadAddressed, UpdatedAt: at(3)}, nil, ThreadTalk{UserAt: at(2)}, TalkOpen},
		{"a say after it was addressed", Thread{State: ThreadAddressed, UpdatedAt: at(3)}, nil, ThreadTalk{UserAt: at(4)}, TalkAwaitingAgent},
	}
	for _, c := range cases {
		if got := TalkStateOf(c.th, c.cms, c.talk); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// A local talk thread's marks and needs_agent come from its talk: waiting while the agent's
// answer is awaited, never the user's turn (!); a thread of another person's pull request
// (not Local) keeps the rules of its comments.
func TestStatusWithTalk(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	agent := actor.AgentMCP("claude")
	th := Thread{State: ThreadOpen}
	agentLast := []Comment{{Author: actor.UserTUI, State: SentLocal, UpdatedAt: t0}, {Author: agent, State: SentLocal, UpdatedAt: t0.Add(time.Minute)}}

	talk := ThreadTalk{Local: true}
	if s := StatusWithTalk(th, agentLast, ThreadMark{}, "", "", talk); s.Unreplied || s.Waiting || !s.New {
		t.Errorf("the agent answered: %+v", s)
	}
	if NeedsAgent(th, agentLast, GHSide{Talk: talk}) {
		t.Error("the agent answered: needs the agent")
	}
	// The user says something after it: a say counts as the comments do.
	talk.UserAt, talk.UserSays = t0.Add(2*time.Minute), 1
	if s := StatusWithTalk(th, agentLast, ThreadMark{}, "", "", talk); !s.Waiting || s.Unreplied || s.New {
		t.Errorf("the user said: %+v", s)
	}
	if !NeedsAgent(th, agentLast, GHSide{Talk: talk}) {
		t.Error("the user said: does not need the agent")
	}
	// The agent's say after it is the new word.
	talk.AgentAt = t0.Add(3 * time.Minute)
	if s := StatusWithTalk(th, agentLast, ThreadMark{}, "", "", talk); s.Waiting || !s.New {
		t.Errorf("the agent said: %+v", s)
	}
	// Seen since: not new.
	if s := StatusWithTalk(th, agentLast, ThreadMark{SeenAt: t0.Add(4 * time.Minute)}, "", "", talk); s.New {
		t.Errorf("seen since: %+v", s)
	}
	// Not a talk (another person's pull request's local thread): the comments' rules.
	if s := StatusWithTalk(th, agentLast, ThreadMark{}, "", "", ThreadTalk{UserAt: talk.UserAt}); !s.Unreplied {
		t.Errorf("not a talk: %+v", s)
	}
	if got := (Status{Waiting: true}).Marks(); !slices.Equal(got, []StatusMark{StatusWaiting}) {
		t.Errorf("marks = %v", got)
	}
}

// IsTalkThread: a local thread of one's own change (published too), not GitHub's nor one of
// another person's pull request.
func TestIsTalkThread(t *testing.T) {
	t.Parallel()
	mine := Change{ID: "chg_1", State: StatePublished}
	theirs := Change{ID: "chg_1", Role: RoleTheirs}
	local := Thread{ChangeID: "chg_1"}
	gh := Thread{ChangeID: "chg_1", Origin: OriginGitHub}
	if !local.IsTalkThread(mine) || gh.IsTalkThread(mine) || local.IsTalkThread(theirs) {
		t.Error("IsTalkThread")
	}
	if (Thread{ChangeID: "chg_2"}).IsTalkThread(mine) {
		t.Error("another change's thread")
	}
}
