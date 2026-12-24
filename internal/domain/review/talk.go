package review

import "time"

// A local thread as a talk with the agent (openspec/changes/archive/2026-12-22-review-layout design-local.md
// 3・6 章): on one's own change, every word the user writes on a thread not of GitHub is said
// to the agent (agent_messages, kind say, thread_id), and the thread's state is one of four
// worked out from who moved last. Pure: no store, no git, no clock.

// TalkState is a local thread's state as the user sees it (design-local.md 6.1).
type TalkState string

const (
	// TalkResolved: the thread is resolved.
	TalkResolved TalkState = "resolved"
	// TalkAwaitingAgent: the user moved last (or asked the agent about it): the agent's
	// answer is awaited.
	TalkAwaitingAgent TalkState = "awaiting_agent"
	// TalkPlanWaiting: a plan of the agent's waits to be accepted.
	TalkPlanWaiting TalkState = "plan_waiting"
	// TalkOpen: none of the others (open or addressed).
	TalkOpen TalkState = "open"
)

// ThreadTalk is what a thread's talk with the agent reads besides its comments. The store
// fills the times and counts; OfKind sets Local (the store has no row for a thread nothing
// was said on, so that it cannot).
type ThreadTalk struct {
	// Local: the thread is a local thread of one's own change, or a question only one
	// (ThreadKind.IsTalk). The others keep the rules of their comments.
	Local bool
	// UserAt and AgentAt are when the user and an agent last said something on the
	// thread (zero: never), and UserSays and AgentSays how many times.
	UserAt, AgentAt     time.Time
	UserSays, AgentSays int
	// First is the user's first say on the thread (nil: none): what a thread made by a say
	// is about.
	First *Message
	// Requested: an open request (reply or fix, queued or taken) names the thread. Taken: an
	// agent took one of them and has not ended it (openspec/changes/archive/2026-12-23-pr-followup
	// design-respond.md 3.6).
	Requested, Taken bool
	// FixedAt is when the latest fix commit was linked to the thread (zero: none).
	FixedAt time.Time
	// FinishedAt is when an agent last ended a fix that names the thread (done, failed or
	// withdrawn, not canceled by the user; zero: none): an agent's move on a local thread, so
	// that one nothing was fixed on does not read as awaited (local-canvas design-ask.md 4.4).
	FinishedAt time.Time
	// PlanWaitingAt is when the thread's plan waiting for the user was last put or
	// rewritten (zero: no plan waits): an agent's move. PlanAcceptedAt is when its plan
	// was accepted (zero: none accepted): the user's move (design-local.md 6.1).
	PlanWaitingAt, PlanAcceptedAt time.Time
	// ProposedAt is when an agent last wrote a proposal on the thread, a reply or a plan
	// (zero: none), whatever became of it since: taking, editing, sending or throwing it
	// away does not move it. Only GHAskedAt reads it: the states of the talk are of the
	// proposals there are.
	ProposedAt time.Time
}

// WithoutPlan is t with no plan's times: a question only thread takes none
// (Thread.Question), and what an older yugao put is not read.
func (t ThreadTalk) WithoutPlan() ThreadTalk {
	t.PlanWaitingAt, t.PlanAcceptedAt = time.Time{}, time.Time{}
	return t
}

// Says is how many times the user and the agents said something on the thread.
func (t ThreadTalk) Says() int { return t.UserSays + t.AgentSays }

// IsTalkThread reports whether t is a local thread of change c in the talk's sense: on
// one's own change, not GitHub's (the memos' threads of a published pull request too), or a
// question only thread of another person's pull request (Question). Another local line
// thread of theirs is a draft's, not a talk.
func (t Thread) IsTalkThread(c Change) bool { return t.Kind(c).IsTalk() }

// TalkStateOf is local thread th's state (design-local.md 6.1), from its comments (all of
// them) and its talk, the first that holds: resolved; awaiting the agent when a request
// names it or when the user moved last (the same time counts as the user's, so that the
// user never misses that the agent is to answer); a plan waiting when one waits; open
// otherwise. The user's moves are its says, its comments sent and accepting the plan; the
// agents' their says, their comments sent, a plan put or rewritten, a fix linked, a fix
// request ended and marking it addressed (the thread's last change while addressed).
// Throwing a plan away is no one's move.
func TalkStateOf(th Thread, comments []Comment, t ThreadTalk) TalkState {
	if th.State == ThreadResolved {
		return TalkResolved
	}
	if t.Requested {
		return TalkAwaitingAgent
	}
	userAt, agentAt := talkMoves(th, comments, t)
	if !userAt.IsZero() && !userAt.Before(agentAt) {
		return TalkAwaitingAgent
	}
	if !t.PlanWaitingAt.IsZero() {
		return TalkPlanWaiting
	}
	return TalkOpen
}

// TalkWaitingSince is the user's last move on local thread th when it awaits the agent
// (TalkStateOf), else zero. It is zero too for one awaiting only a request that names it,
// with no move of the user's.
func TalkWaitingSince(th Thread, comments []Comment, t ThreadTalk) time.Time {
	if TalkStateOf(th, comments, t) != TalkAwaitingAgent {
		return time.Time{}
	}
	userAt, _ := talkMoves(th, comments, t)
	return userAt
}

// talkMoves are the times of the user's and the agents' last moves on local thread th, as
// TalkStateOf tells them (zero: none).
func talkMoves(th Thread, comments []Comment, t ThreadTalk) (userAt, agentAt time.Time) {
	userAt, agentAt = t.UserAt, t.AgentAt
	for _, c := range comments {
		if c.State != SentLocal {
			continue // a draft is not a word yet
		}
		at := writtenAt(c)
		switch {
		case c.Author.IsUser() && at.After(userAt):
			userAt = at
		case c.Author.IsAgent() && at.After(agentAt):
			agentAt = at
		}
	}
	if t.PlanAcceptedAt.After(userAt) {
		userAt = t.PlanAcceptedAt
	}
	for _, at := range []time.Time{t.FixedAt, t.FinishedAt, t.PlanWaitingAt} {
		if at.After(agentAt) {
			agentAt = at
		}
	}
	if th.State == ThreadAddressed && th.UpdatedAt.After(agentAt) {
		agentAt = th.UpdatedAt
	}
	return userAt, agentAt
}

// talkStatus is a local talk thread's state as the marks show it: resolved, waiting (the
// agent's answer is awaited), a fix and a new word of the agent's; never the user's turn
// (!): a local thread has no turn of its own (design-local.md 6.1).
func talkStatus(th Thread, comments []Comment, mark ThreadMark, t ThreadTalk) Status {
	var s Status
	st := TalkStateOf(th, comments, t)
	s.Resolved = st == TalkResolved
	s.Waiting = st == TalkAwaitingAgent
	if mark.TouchedOID != "" && !s.Resolved {
		s.Fixed, s.FixedSeen, s.TouchedOID = true, mark.TouchedSeen, mark.TouchedOID
	}
	if mark.SeenAt.IsZero() {
		// Never opened: the agent's word (or plan put) after the user's last one is the new
		// one.
		userAt, agentAt := later(t.UserAt, t.PlanAcceptedAt), later(t.AgentAt, t.PlanWaitingAt)
		for _, c := range comments {
			if c.State == Draft {
				continue
			}
			switch at := writtenAt(c); {
			case c.Author.IsUser() && at.After(userAt):
				userAt = at
			case c.Author.IsAgent() && at.After(agentAt):
				agentAt = at
			}
		}
		s.New = agentAt.After(userAt)
	} else {
		for _, c := range comments {
			if c.State != Draft && c.Author.IsAgent() && newSince(c, mark) {
				s.New = true
			}
		}
		// A word said or a plan put or rewritten since it was opened.
		if t.AgentAt.After(mark.SeenAt) || t.PlanWaitingAt.After(mark.SeenAt) {
			s.New = true
		}
	}
	return s
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// GHAskedAt is when the user last said something on GitHub thread th that no agent has
// answered yet, else zero (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.6): its state on
// GitHub is told apart. Narrower than AgentStateOf's awaiting: accepting a proposal and a
// request are no words, so that a reply accepted, which waits for the user to send it, does
// not read as awaited. The agents' answers are their words, a proposal put or rewritten and a
// fix linked; the same time counts as the user's (as TalkStateOf). A proposal answers what
// was said before it was written, never what was said before the user took it (#274); one
// taken, sent or thrown away since did answer (ThreadTalk.ProposedAt).
func GHAskedAt(th Thread, side GHSide) time.Time {
	t := side.Talk
	if !th.IsGitHub() || th.State == ThreadResolved || t.UserAt.IsZero() {
		return time.Time{}
	}
	agentAt := later(later(t.AgentAt, t.FixedAt), later(t.PlanWaitingAt, t.ProposedAt))
	if p := side.Plan; p != nil && p.WrittenBy.IsAgent() {
		agentAt = later(agentAt, p.UpdatedAt) // (accepting it does not move it)
	}
	if r := side.Reply; r != nil && r.ProposalState() == ProposalWaiting {
		agentAt = later(agentAt, r.UpdatedAt)
	}
	if t.UserAt.Before(agentAt) {
		return time.Time{}
	}
	return t.UserAt
}

// AgentStateOf is thread th's state in the agent tab (openspec/changes/archive/2026-12-22-review-layout
// design-agent.md 1.2): TalkStateOf for every thread, a GitHub thread's and another
// person's pull request's too, its reply proposal counted as its plan is (waiting: the
// agent's move and a proposal waiting; accepted: the user's move). A GitHub thread's
// comments are no moves (the replies to GitHub are not the talk).
func AgentStateOf(th Thread, comments []Comment, side GHSide) TalkState {
	t := side.Talk
	if r := side.Reply; r != nil && r.State == ReplyDraft {
		switch {
		case r.ProposalState() == ProposalWaiting:
			t.PlanWaitingAt = later(t.PlanWaitingAt, r.UpdatedAt)
			if t.PlanWaitingAt.IsZero() {
				t.PlanWaitingAt = time.Unix(0, 1) // (a time not read: still a proposal waiting)
			}
		case !r.AcceptedAt.IsZero():
			// Accepted as it was or edited (the user's text now): the user's move.
			t.PlanAcceptedAt = later(t.PlanAcceptedAt, r.AcceptedAt)
		}
	}
	if th.IsGitHub() {
		comments = nil // (resolved on GitHub: its state, SyncState)
		// A fix of a pull request brings a commit to accept or a word: ending it is no move,
		// and its time is moved by accepting and pushing it too.
		t.FinishedAt = time.Time{}
		if th.State == ThreadAddressed {
			// Its last change is no agent's move: each sync writes it, and so do the user's
			// hold and pick to resolve. The agent's moves are its words, proposals and fixes.
			th.State = ThreadOpen
		}
	}
	return TalkStateOf(th, comments, t)
}
