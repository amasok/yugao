package review

import "github.com/amasok/yugao/internal/domain/actor"

// Who may read a thread and its comments: the one place of the rule (#346).

// Viewer is who reads: one writer (ViewerOf), or the agents whoever they are (EveryAgent).
type Viewer struct {
	by     actor.Actor
	agents bool
}

// ViewerOf is the writer by, reading.
func ViewerOf(by actor.Actor) Viewer { return Viewer{by: by} }

// EveryAgent is every agent, whoever it is: for a reading with no writer (approval show,
// openspec/changes/archive/2026-12-07-approval-show design.md 4.1). No agent's own drafts are
// told apart: a draft of any agent's counts as read.
func EveryAgent() Viewer { return Viewer{agents: true} }

func (v Viewer) isUser() bool { return !v.agents && v.by.IsUser() }

// wrote reports whether c is the viewer's own.
func (v Viewer) wrote(c *Comment) bool {
	if v.agents {
		return c.Author.IsAgent()
	}
	return c.Author == v.by
}

// VisibleTo reports whether viewer may read c: a sent comment, or the viewer's own draft.
// An agent never reads the user's drafts, nor a GitHub comment the user has not handed to
// it (design.md 4.3: what another person wrote on GitHub reaches the agent only through
// the user).
func (c *Comment) VisibleTo(viewer actor.Actor) bool { return c.shownTo(ViewerOf(viewer)) }

func (c *Comment) shownTo(v Viewer) bool {
	if c.IsGitHub() && !v.isUser() && !c.AgentVisible {
		return false
	}
	return c.State == SentLocal || v.wrote(c)
}

// ReachedBy reports whether v reaches thread t, of comments (all of the thread's) and talk
// (ThreadTalk.OfKind; design-local.md 4 章): one of its comments is v's to read (an agent:
// one sent; the user: its drafts too), or it is a local talk thread the user said something
// on (the user: anything said on it). The one rule of every agent's way into a thread
// (reply, mark_addressed, the drafts, the origin's code, the thread's diff). With a zero
// talk it is the comments' part alone: what is reached so is reached with any talk.
func (t Thread) ReachedBy(v Viewer, comments []Comment, talk ThreadTalk) bool {
	for i := range comments {
		if comments[i].shownTo(v) {
			return true
		}
	}
	if !talk.Local || t.IsGitHub() {
		return false
	}
	return talk.UserSays > 0 || v.isUser() && talk.Says() > 0
}

// VisibleTo reports whether a reading shows thread t to v: v reaches it (ReachedBy), or
// every viewer reads it (shownEmpty).
func (t Thread) VisibleTo(v Viewer, comments []Comment, talk ThreadTalk) bool {
	return t.ReachedBy(v, comments, talk) || t.shownEmpty(comments)
}

// shownEmpty reports whether t is a thread with no comment that every viewer reads: a local
// line thread, a line draft's (openspec/changes/archive/2026-12-06-review-others design-review.md
// 1 章: its draft is shown as a GitHub thread's is), or the conversation with nothing in it
// yet, made on another person's pull request for the review's body (#41). A question only
// thread is neither: it is read by what was said on it (ReachedBy).
func (t Thread) shownEmpty(comments []Comment) bool {
	if len(comments) != 0 || t.Question {
		return false
	}
	if t.IsGitHub() {
		return t.GH.Subject == SubjectConversation
	}
	return t.Anchor != nil
}
