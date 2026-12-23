package review

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
)

// A local thread's four states (openspec/changes/archive/2026-12-22-review-layout design-local.md 6.1), the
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

// When the user's word on a GitHub thread waits for an agent (openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 3.6): until an agent says something, writes a proposal or links a fix.
// Accepting and asking with a request are no words.
func TestGHAskedAt(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	agent := actor.AgentMCP("claude")
	gh := Thread{Origin: OriginGitHub, State: ThreadOpen}
	reply := func(st ReplyState, by actor.Actor, updated, accepted time.Time) *GHReply {
		return &GHReply{State: st, WrittenBy: by, UpdatedAt: updated, AcceptedAt: accepted}
	}
	var none time.Time
	cases := []struct {
		name string
		th   Thread
		side GHSide
		want time.Time
	}{
		{"nothing said", gh, GHSide{}, none},
		{"asked", gh, GHSide{Talk: ThreadTalk{UserAt: at(1)}}, at(1)},
		{"addressed on GitHub, asked", Thread{Origin: OriginGitHub, State: ThreadAddressed}, GHSide{Talk: ThreadTalk{UserAt: at(1)}}, at(1)},
		{"resolved", Thread{Origin: OriginGitHub, State: ThreadResolved}, GHSide{Talk: ThreadTalk{UserAt: at(1)}}, none},
		{"a local thread", Thread{State: ThreadOpen}, GHSide{Talk: ThreadTalk{UserAt: at(1)}}, none},
		{"answered", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), AgentAt: at(2)}}, none},
		{"asked again", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), AgentAt: at(2)}}, at(3)},
		{"the same time is the user's", gh, GHSide{Talk: ThreadTalk{UserAt: at(2), AgentAt: at(2)}}, at(2)},
		{"a fix linked", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), FixedAt: at(2)}}, none},
		{"a request alone", gh, GHSide{Talk: ThreadTalk{Requested: true}}, none},
		{"a plan put", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), PlanWaitingAt: at(2)}}, none},
		{"a plan put before the word", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), PlanWaitingAt: at(2)},
			Plan: &ThreadPlan{WrittenBy: agent, UpdatedAt: at(2)}}, at(3)},
		{"the plan accepted", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), PlanAcceptedAt: at(3)},
			Plan: &ThreadPlan{WrittenBy: agent, UpdatedAt: at(2), AcceptedAt: at(3)}}, none},
		{"a word before the plan's acceptance", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), PlanAcceptedAt: at(4)},
			Plan: &ThreadPlan{WrittenBy: agent, UpdatedAt: at(2), AcceptedAt: at(4)}}, at(3)},
		{"the plan edited and accepted", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), ProposedAt: at(2)},
			Plan: &ThreadPlan{WrittenBy: actor.UserTUI, UpdatedAt: at(3), AcceptedAt: at(3)}}, none},
		// (#274: taking a proposal of before the word does not answer it)
		{"a word before the plan's edit", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), ProposedAt: at(2)},
			Plan: &ThreadPlan{WrittenBy: actor.UserTUI, UpdatedAt: at(4), AcceptedAt: at(4)}}, at(3)},
		{"a word before the reply's acceptance", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), ProposedAt: at(2)},
			Reply: reply(ReplyDraft, agent, at(4), at(4))}, at(3)},
		{"a reply accepted", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), ProposedAt: at(2)},
			Reply: reply(ReplyDraft, agent, at(3), at(3))}, none},
		{"a reply proposed", gh, GHSide{Talk: ThreadTalk{UserAt: at(1)}, Reply: reply(ReplyDraft, agent, at(2), none)}, none},
		{"a word after the reply proposed", gh, GHSide{Talk: ThreadTalk{UserAt: at(3)}, Reply: reply(ReplyDraft, agent, at(2), none)}, at(3)},
		{"the user's own draft", gh, GHSide{Talk: ThreadTalk{UserAt: at(1)}, Reply: reply(ReplyDraft, actor.UserTUI, at(2), none)}, at(1)},
		{"a proposal sent or thrown away since", gh, GHSide{Talk: ThreadTalk{UserAt: at(1), ProposedAt: at(2)}}, none},
		{"a word after the proposal thrown away", gh, GHSide{Talk: ThreadTalk{UserAt: at(3), ProposedAt: at(2)}}, at(3)},
	}
	for _, c := range cases {
		if got := GHAskedAt(c.th, c.side); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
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

// A plan put or rewritten is the agent's new word in the marks (the 6a hole): never opened,
// it is new after the user's last move; opened, it is new when put since. Accepting it is
// the user's move.
func TestStatusWithTalkPlan(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	th := Thread{State: ThreadOpen}
	talk := ThreadTalk{Local: true, UserAt: t0, UserSays: 1, PlanWaitingAt: t0.Add(time.Minute)}
	if s := StatusWithTalk(th, nil, ThreadMark{}, "", "", talk); !s.New || s.Waiting {
		t.Errorf("a plan after the say, never opened: %+v", s)
	}
	if s := StatusWithTalk(th, nil, ThreadMark{SeenAt: t0.Add(30 * time.Second)}, "", "", talk); !s.New {
		t.Errorf("a plan put since it was opened: %+v", s)
	}
	if s := StatusWithTalk(th, nil, ThreadMark{SeenAt: t0.Add(2 * time.Minute)}, "", "", talk); s.New {
		t.Errorf("a plan seen: %+v", s)
	}
	accepted := ThreadTalk{Local: true, AgentAt: t0, PlanAcceptedAt: t0.Add(time.Minute)}
	if s := StatusWithTalk(th, nil, ThreadMark{}, "", "", accepted); s.New || !s.Waiting {
		t.Errorf("a plan accepted after the agent's word: %+v", s)
	}
}

// The agent tab's state of every thread (design-agent.md 1.2): a GitHub thread's reply
// proposal waiting is a proposal waiting and the agent's move, accepted the user's move; its
// GitHub comments are no moves; resolved on GitHub is resolved. A local thread's is
// TalkStateOf with its reply proposal (a memo's) counted the same.
func TestAgentStateOf(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	gh := Thread{State: ThreadOpen, Origin: OriginGitHub}
	agent := actor.AgentMCP("claude")
	waiting := &GHReply{State: ReplyDraft, WrittenBy: agent, UpdatedAt: at(2)}
	accepted := &GHReply{State: ReplyDraft, WrittenBy: agent, UpdatedAt: at(2), AcceptedAt: at(3)}
	ghComment := []Comment{{Author: actor.Actor("github:octocat"), State: CommentState("github"), CreatedAt: at(9), UpdatedAt: at(9)}}
	cases := []struct {
		name string
		th   Thread
		cms  []Comment
		side GHSide
		want TalkState
	}{
		{"nothing", gh, ghComment, GHSide{}, TalkOpen},
		{"a reply proposal waiting", gh, ghComment, GHSide{Reply: waiting}, TalkPlanWaiting},
		{"asked after the proposal", gh, nil, GHSide{Reply: waiting, Talk: ThreadTalk{UserAt: at(4)}}, TalkAwaitingAgent},
		{"the proposal after the question", gh, nil, GHSide{Reply: waiting, Talk: ThreadTalk{UserAt: at(1)}}, TalkPlanWaiting},
		{"the proposal accepted", gh, nil, GHSide{Reply: accepted, Talk: ThreadTalk{AgentAt: at(1)}}, TalkAwaitingAgent},
		{"the proposal edited and accepted", gh, nil, GHSide{Reply: &GHReply{State: ReplyDraft, WrittenBy: actor.UserTUI, UpdatedAt: at(3),
			AcceptedAt: at(3)}, Talk: ThreadTalk{AgentAt: at(1)}}, TalkAwaitingAgent},
		{"the user's own reply draft is no move", gh, nil, GHSide{Reply: &GHReply{State: ReplyDraft, WrittenBy: actor.UserTUI, UpdatedAt: at(3)},
			Talk: ThreadTalk{AgentAt: at(1)}}, TalkOpen},
		{"a plan waiting besides", gh, nil, GHSide{Talk: ThreadTalk{PlanWaitingAt: at(1)}}, TalkPlanWaiting},
		{"the agent answered the question", gh, nil, GHSide{Talk: ThreadTalk{UserAt: at(1), AgentAt: at(2)}}, TalkOpen},
		{"resolved on GitHub", Thread{State: ThreadResolved, Origin: OriginGitHub}, nil, GHSide{Reply: waiting}, TalkResolved},
		{"a sync or a hold after the question is no move", Thread{State: ThreadAddressed, Origin: OriginGitHub, UpdatedAt: at(8)}, nil,
			GHSide{Reply: waiting, Talk: ThreadTalk{UserAt: at(4)}}, TalkAwaitingAgent},
		{"a sync or a hold after accepting is no move", Thread{State: ThreadAddressed, Origin: OriginGitHub, UpdatedAt: at(8)}, nil,
			GHSide{Reply: accepted}, TalkAwaitingAgent},
		{"a reply sent is not a proposal", gh, nil, GHSide{Reply: &GHReply{State: ReplyPosted, WrittenBy: agent, UpdatedAt: at(2)}}, TalkOpen},
	}
	for _, c := range cases {
		if got := AgentStateOf(c.th, c.cms, c.side); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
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

// A question only thread is a talk on another person's pull request and takes no line draft;
// a line thread there without the mark is the other way round (openspec/changes/chrome-ask
// design.md 3.2).
func TestQuestionThread(t *testing.T) {
	t.Parallel()
	theirs := Change{ID: "chg_1", Role: RoleTheirs, State: StateOpen}
	line := &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 1, Line: 1}
	asked := Thread{ChangeID: "chg_1", State: ThreadOpen, Anchor: line, Question: true}
	if !asked.IsTalkThread(theirs) || asked.IsLineDraftThread(theirs) {
		t.Error("a question is not a talk, or takes a draft")
	}
	if err := asked.CheckDraftable(theirs); err == nil {
		t.Error("a draft on a question")
	}
	if asked.IsTalkThread(Change{ID: "chg_2", Role: RoleTheirs}) {
		t.Error("another change's question")
	}
	draft := asked
	draft.Question = false
	if draft.IsTalkThread(theirs) || !draft.IsLineDraftThread(theirs) || draft.CheckDraftable(theirs) != nil {
		t.Error("a line draft's thread")
	}
	at := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	talk := ThreadTalk{UserAt: at, UserSays: 1, PlanWaitingAt: at.Add(time.Hour), PlanAcceptedAt: at.Add(time.Hour), ProposedAt: at}
	if got := talk.WithoutPlan(); !got.PlanWaitingAt.IsZero() || !got.PlanAcceptedAt.IsZero() || got.UserAt != at || got.UserSays != 1 {
		t.Errorf("without a plan = %+v", got)
	}
}

// A message is on the left when its thread's line is, and says so only with a line.
func TestMessageOnSideOf(t *testing.T) {
	t.Parallel()
	left := Thread{Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Left, StartLine: 9, Line: 9}}
	right := Thread{Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 9, Line: 9}}
	for name, tc := range map[string]struct {
		m    Message
		th   Thread
		want bool
	}{
		"left":        {Message{Path: "a.go", Line: 9}, left, true},
		"right":       {Message{Path: "a.go", Line: 9}, right, false},
		"no line":     {Message{}, left, false},
		"on no lines": {Message{Path: "a.go", Line: 9}, Thread{}, false},
	} {
		if tc.m.OnSideOf(tc.th); tc.m.Left != tc.want {
			t.Errorf("%s: left = %v", name, tc.m.Left)
		}
	}
}
