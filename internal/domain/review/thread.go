package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
)

// ThreadState is a thread's state.
type ThreadState string

const (
	ThreadOpen      ThreadState = "open"
	ThreadAddressed ThreadState = "addressed" // the agent says it is dealt with
	ThreadResolved  ThreadState = "resolved"  // the user settled it
)

// Position is where a line thread points now, on the change's head.
type Position struct {
	Path      string
	StartLine int
	Line      int
}

// Thread is a thread of comments on a change: on lines (Anchor), about its title or body
// (About) or on the whole change (both nil).
type Thread struct {
	ID       ThreadID
	ChangeID ChangeID
	State    ThreadState
	Anchor   *anchor.Anchor // the original position; nil for a thread on the whole change
	BaseOID  string         // the merge-base the anchor was made against
	Current  *Position      // where it points now (nil when outdated or on the whole change)
	Outdated bool
	// About is where a local thread about the pull request's title or body points (#253): nil
	// for every other thread. It has no Anchor, so that nothing sent to GitHub takes it.
	About     *BodyPlace
	CreatedBy actor.Actor
	CreatedAt time.Time
	UpdatedAt time.Time
	// Origin is where the thread comes from: local (made in yugao) or github (a review
	// thread, or the PR's conversation, copied by the sync). "" is local.
	Origin Origin
	// GH is what a GitHub thread has besides a local one (zero for a local thread).
	GH GHThread
	// ResolveOnSend: the user chose to resolve the GitHub thread when the replies are sent
	// (design.md 4.4, the user's only).
	ResolveOnSend bool
	// Hold is the user's choice of handing the GitHub thread to the agent (design.md 4.2).
	// "" is HoldAuto.
	Hold Hold
	// Question: the thread was made to ask the agent about a line of another person's pull
	// request (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.2): a talk only, which takes no draft
	// or plan and is never sent to GitHub. Set when it is made, never changed after.
	Question bool
}

// IsGitHub reports whether the thread was copied from GitHub.
func (t Thread) IsGitHub() bool { return t.Origin == OriginGitHub }

var (
	ErrAlreadyResolved = i18n.Errorf(tAlreadyResolved)
	ErrAlreadyOpen     = i18n.Errorf(tAlreadyOpen)
	// ErrResolveGitHub is why a GitHub thread is not resolved or opened here: GitHub owns
	// it (design.md 4.1).
	ErrResolveGitHub = i18n.Errorf(tResolveGitHub)
)

// Resolve settles the thread (the user's). A GitHub thread is resolved by sending.
func (t *Thread) Resolve(now time.Time) error {
	if t.IsGitHub() {
		return ErrResolveGitHub
	}
	if t.State == ThreadResolved {
		return ErrAlreadyResolved
	}
	t.State = ThreadResolved
	t.UpdatedAt = now
	return nil
}

// Reopen opens an addressed or resolved thread again (the user's).
func (t *Thread) Reopen(now time.Time) error {
	if t.IsGitHub() {
		return ErrResolveGitHub
	}
	if t.State == ThreadOpen {
		return ErrAlreadyOpen
	}
	t.State = ThreadOpen
	t.UpdatedAt = now
	return nil
}

// ReopenForUserReply opens the thread again when a reply of the user's is handed to the
// agent: the user did not accept that it was dealt with. It reports whether it changed.
func (t *Thread) ReopenForUserReply(now time.Time) bool {
	if t.State == ThreadOpen {
		return false
	}
	t.State = ThreadOpen
	t.UpdatedAt = now
	return true
}

// CommentState is a comment's state.
type CommentState string

const (
	// Draft is a comment of the user's not handed to the agent yet. Only its writer sees it.
	Draft CommentState = "draft"
	// SentLocal is a comment the agent may read (handed off, or written by the agent).
	SentLocal CommentState = "sent_local"
)

// Comment is one comment of a thread.
type Comment struct {
	ID        CommentID
	ThreadID  ThreadID
	Author    actor.Actor
	State     CommentState
	Body      string
	Round     int // the round it was handed off in (an agent's: written in); 0 for a draft
	CreatedAt time.Time
	UpdatedAt time.Time
	// Origin is local (written in yugao) or github (copied by the sync). "" is local.
	Origin Origin
	// GH is what a GitHub comment has besides a local one (zero for a local comment).
	GH GHComment
	// Seen: the user saw it (false for a GitHub comment that came in or was edited since).
	Seen bool
	// AgentVisible: the agent's entry points may show it (design.md 4.3). A GitHub comment
	// comes in hidden and is shown once the user hands its thread off.
	AgentVisible bool
	// ImportedAt is when the sync copied the comment here, or copied its edit (this
	// computer's clock; zero for a local comment and a row copied before it was kept).
	ImportedAt time.Time
}

// IsGitHub reports whether the comment was copied from GitHub.
func (c Comment) IsGitHub() bool { return c.Origin == OriginGitHub }

var (
	ErrNotDraft     = i18n.Errorf(tNotDraft)
	ErrNotYourDraft = i18n.Errorf(tNotYourDraft)
)

// NewComment makes a comment by `by`: the user's is a draft until handed off, an agent's is
// sent at once in the change's current round.
func NewComment(id CommentID, threadID ThreadID, by actor.Actor, body string, round int, now time.Time) (Comment, error) {
	if err := ValidateCommentBody(body); err != nil {
		return Comment{}, err
	}
	c := Comment{ID: id, ThreadID: threadID, Author: by, Body: body, CreatedAt: now, UpdatedAt: now}
	if by.IsUser() {
		c.State = Draft
	} else {
		c.State = SentLocal
		c.Round = round
	}
	return c, nil
}

// CheckDraftOf is nil when `by` may edit or delete c: it is a draft and theirs.
func (c *Comment) CheckDraftOf(by actor.Actor) error {
	if c.State != Draft {
		return ErrNotDraft
	}
	if c.Author != by {
		return ErrNotYourDraft
	}
	return nil
}

// Edit sets the body of a draft of by's.
func (c *Comment) Edit(by actor.Actor, body string, now time.Time) error {
	if err := c.CheckDraftOf(by); err != nil {
		return err
	}
	if err := ValidateCommentBody(body); err != nil {
		return err
	}
	c.Body = body
	c.UpdatedAt = now
	return nil
}

// Send hands a draft to the agent in round.
func (c *Comment) Send(round int, now time.Time) {
	c.State = SentLocal
	c.Round = round
	c.UpdatedAt = now
}

// VisibleTo reports whether viewer may read c: a sent comment, or the viewer's own draft.
// An agent never reads the user's drafts, nor a GitHub comment the user has not handed to
// it (design.md 4.3: what another person wrote on GitHub reaches the agent only through
// the user).
func (c *Comment) VisibleTo(viewer actor.Actor) bool {
	if c.IsGitHub() && !viewer.IsUser() && !c.AgentVisible {
		return false
	}
	return c.State == SentLocal || c.Author == viewer
}

// NeedsAgent reports whether the thread waits for the agent. A local talk thread
// (side.Talk.Local): its TalkStateOf is TalkAwaitingAgent (the says count, design-local.md
// 6.2). Another local thread: it is open and its last sent comment is the user's. A GitHub
// thread: NeedsAgentGH with side. comments are the thread's, oldest first.
func NeedsAgent(t Thread, comments []Comment, side GHSide) bool {
	if t.IsGitHub() {
		return NeedsAgentGH(t, comments, side)
	}
	if side.Talk.Local {
		return TalkStateOf(t, comments, side.Talk) == TalkAwaitingAgent
	}
	if t.State != ThreadOpen {
		return false
	}
	for i := len(comments) - 1; i >= 0; i-- {
		if comments[i].State == SentLocal {
			return comments[i].Author.IsUser()
		}
	}
	return false
}
