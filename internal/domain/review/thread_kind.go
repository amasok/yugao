package review

// ThreadKind is what a thread of a change is for: the one place that tells the kinds apart
// (#346). A new kind is added to Kind and to each switch below; look too at what still reads
// the thread's fields: shownEmpty (who sees an empty one), IsOwnLineThread and app's
// draftReachable.
type ThreadKind string

const (
	// ThreadNotOf is a thread of another change: none of the kinds, so that nothing is
	// allowed on it by its kind.
	ThreadNotOf ThreadKind = ""
	// ThreadOwn is a local thread of one's own change (of a published pull request too): a
	// talk with the agent.
	ThreadOwn ThreadKind = "own"
	// ThreadLineDraft is a local line thread of another person's pull request: its draft goes
	// to GitHub as a line comment of the review.
	ThreadLineDraft ThreadKind = "line_draft"
	// ThreadTheirsNote is a local thread of another person's pull request on no line: neither
	// a talk nor a draft's.
	ThreadTheirsNote ThreadKind = "theirs_note"
	// ThreadQuestion is a thread made to ask the agent (Thread.Question): a talk only, which
	// takes no draft or plan and is never sent.
	ThreadQuestion ThreadKind = "question"
	// ThreadGitHub is a review thread copied from GitHub.
	ThreadGitHub ThreadKind = "github"
	// ThreadConversation is the pull request's conversation, copied from GitHub.
	ThreadConversation ThreadKind = "conversation"
)

// Kind is t's kind as a thread of change c. A GitHub thread is never a question: the store
// reads the mark on none.
func (t Thread) Kind(c Change) ThreadKind {
	switch {
	case t.ChangeID != c.ID:
		return ThreadNotOf
	case t.IsGitHub() && t.GH.Subject == SubjectConversation:
		return ThreadConversation
	case t.IsGitHub():
		return ThreadGitHub
	case t.Question:
		return ThreadQuestion
	case !c.IsTheirs():
		return ThreadOwn
	case t.Anchor != nil:
		return ThreadLineDraft
	default:
		return ThreadTheirsNote
	}
}

// IsTalk reports whether a thread of kind k is a talk with the agent (ThreadTalk.Local).
func (k ThreadKind) IsTalk() bool {
	switch k {
	case ThreadOwn, ThreadQuestion:
		return true
	case ThreadNotOf, ThreadLineDraft, ThreadTheirsNote, ThreadGitHub, ThreadConversation:
	}
	return false
}

// OfKind is t, as the store read it, for a thread of kind k: Local set, and without a plan's
// times on a question. Whoever reads Local or a plan's times of the store's talks passes them through it.
func (t ThreadTalk) OfKind(k ThreadKind) ThreadTalk {
	t.Local = k.IsTalk()
	if k == ThreadQuestion {
		t = t.WithoutPlan()
	}
	return t
}
