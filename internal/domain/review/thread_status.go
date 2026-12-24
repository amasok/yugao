package review

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// A thread's state as the viewer sees it (openspec/changes/archive/2026-12-17-tui-redesign design-review.md
// 3 章): marks that come together (a new reply, the viewer's turn to answer, …), worked
// out from the rows alone. Pure: no store, no git, no clock.

// ThreadMark is a row of thread_marks: what yugao keeps of a thread for the viewer (the
// zero value when there is none).
type ThreadMark struct {
	ThreadID ThreadID
	// SeenAt is when the user last opened the thread (this computer's clock; zero: never
	// recorded, so the comments' seen decides; on a local thread, the agent's word after
	// the user's last one).
	SeenAt time.Time
	// TouchedOID is the newest commit that changed the thread's lines ("" for none), and
	// TouchedSeen whether the user looked at it since.
	TouchedOID  string
	TouchedSeen bool
	// CheckedOID is the head the commits were checked up to ("" before the first check).
	CheckedOID string
}

// StatusMark is one mark of a thread's state. The values are the CLI's and MCP's (thread
// list --state, list_threads state, the threads' status).
type StatusMark string

const (
	StatusNew       StatusMark = "new"       // ● a reply of someone else's came in since the user last looked
	StatusUnreplied StatusMark = "unreplied" // ! the viewer's turn to answer
	StatusWaiting   StatusMark = "waiting"   // … waiting for the other side's answer
	StatusFixed     StatusMark = "fixed"     // + a commit changed the thread's lines
	StatusResolved  StatusMark = "resolved"  // ✓ resolved
	StatusOthers    StatusMark = "others"    // a thread the viewer has no part in
)

// StatusMarks are the marks in the order they are shown.
var StatusMarks = []StatusMark{StatusNew, StatusUnreplied, StatusWaiting, StatusFixed, StatusResolved, StatusOthers}

// ValidStatusMark reports whether s is one of StatusMarks.
func ValidStatusMark(s string) bool {
	for _, m := range StatusMarks {
		if string(m) == s {
			return true
		}
	}
	return false
}

// Status is a thread's state as the viewer sees it: the marks that hold.
type Status struct {
	New, Unreplied, Waiting, Fixed, Resolved, Others bool
	// FixedSeen: the fix (Fixed) was looked at already (shown grey, not counted).
	FixedSeen bool
	// TouchedOID is the commit Fixed is of ("" when not Fixed).
	TouchedOID string
}

// Has reports whether mark m holds.
func (s Status) Has(m StatusMark) bool {
	switch m {
	case StatusNew:
		return s.New
	case StatusUnreplied:
		return s.Unreplied
	case StatusWaiting:
		return s.Waiting
	case StatusFixed:
		return s.Fixed
	case StatusResolved:
		return s.Resolved
	case StatusOthers:
		return s.Others
	}
	return false
}

// Marks are the marks that hold, in StatusMarks' order (never nil).
func (s Status) Marks() []StatusMark {
	out := []StatusMark{}
	for _, m := range StatusMarks {
		if s.Has(m) {
			out = append(out, m)
		}
	}
	return out
}

// StatusCounts are how many threads have each mark. Fixed counts only the fixes not looked
// at yet.
type StatusCounts struct {
	New, Unreplied, Waiting, Fixed, Resolved, Others int
}

// Add counts s.
func (n *StatusCounts) Add(s Status) {
	if s.New {
		n.New++
	}
	if s.Unreplied {
		n.Unreplied++
	}
	if s.Waiting {
		n.Waiting++
	}
	if s.Fixed && !s.FixedSeen {
		n.Fixed++
	}
	if s.Resolved {
		n.Resolved++
	}
	if s.Others {
		n.Others++
	}
}

// Plus is n and o added.
func (n StatusCounts) Plus(o StatusCounts) StatusCounts {
	return StatusCounts{New: n.New + o.New, Unreplied: n.Unreplied + o.Unreplied, Waiting: n.Waiting + o.Waiting,
		Fixed: n.Fixed + o.Fixed, Resolved: n.Resolved + o.Resolved, Others: n.Others + o.Others}
}

// ThreadStatus is thread th's state as viewer (the pull request's viewer's login; "" when
// not known) sees it, from its comments (oldest first), its mark, and the pull request's
// author (prAuthor, the viewer's login on one's own). A local thread (a change before its
// pull request) maps its state and last word: the agent's last is the user's turn (!), the
// user's is the agent's (…).
func ThreadStatus(th Thread, comments []Comment, mark ThreadMark, viewer, prAuthor string) Status {
	var s Status
	resolved := th.State == ThreadResolved
	s.Resolved = resolved
	if mark.TouchedOID != "" && !resolved {
		s.Fixed, s.FixedSeen, s.TouchedOID = true, mark.TouchedSeen, mark.TouchedOID
	}
	if !th.IsGitHub() {
		if mark.SeenAt.IsZero() {
			// Never opened: a local comment's seen is 1 from the start, so it cannot tell.
			// The agent's word after the user's last one is the new reply.
			s.New = agentAfterUser(comments)
		} else {
			for _, c := range comments {
				if c.State == Draft || !c.Author.IsAgent() {
					continue
				}
				if newSince(c, mark) {
					s.New = true
				}
			}
		}
		if !resolved {
			if last, ok := lastLocal(comments); ok {
				s.Unreplied = last.Author.IsAgent()
				s.Waiting = last.Author.IsUser()
			}
		}
		return s
	}
	involved := isViewer(prAuthor, viewer) || StartedBy(comments, viewer)
	for _, c := range comments {
		if !c.IsGitHub() {
			continue
		}
		if isViewer(LoginOf(c.Author), viewer) {
			involved = true
			continue
		}
		if newSince(c, mark) {
			s.New = true
		}
	}
	s.Others = !involved
	if !resolved && !th.GH.Gone {
		if Awaiting(th, comments, viewer) {
			s.Unreplied = involved
		} else if last, ok := lastWord(comments); ok && isViewer(LoginOf(last.Author), viewer) {
			s.Waiting = true
		}
	}
	return s
}

// NewestNew is the latest written of the comments that make GitHub thread th new to viewer
// (ThreadStatus's New): ok is false when none does, or th is not GitHub's.
func NewestNew(th Thread, comments []Comment, mark ThreadMark, viewer string) (newest Comment, ok bool) {
	if !th.IsGitHub() {
		return Comment{}, false
	}
	for _, c := range comments {
		if !c.IsGitHub() || isViewer(LoginOf(c.Author), viewer) || !newSince(c, mark) {
			continue
		}
		if !ok || c.CreatedAt.After(newest.CreatedAt) {
			newest, ok = c, true
		}
	}
	return newest, ok
}

// newSince reports whether comment c came in after the user last looked at its thread:
// by the time it was copied here (imported_at, this computer's clock; a local comment's
// own time) against mark's seen_at, and by its seen when either is not known (a row
// copied before imported_at was kept, or a thread never opened).
func newSince(c Comment, mark ThreadMark) bool {
	at := c.ImportedAt
	if at.IsZero() && !c.IsGitHub() {
		at = c.UpdatedAt
	}
	if mark.SeenAt.IsZero() || at.IsZero() {
		return !c.Seen
	}
	return at.After(mark.SeenAt)
}

// agentAfterUser reports whether a local thread has a comment of the agent's written
// after the user's last one (any of the agent's when the user wrote none; the same time
// is not after). Drafts are not words.
func agentAfterUser(comments []Comment) bool {
	var userAt time.Time
	for _, c := range comments {
		if c.State != Draft && c.Author.IsUser() {
			if at := writtenAt(c); at.After(userAt) {
				userAt = at
			}
		}
	}
	for _, c := range comments {
		if c.State != Draft && c.Author.IsAgent() && writtenAt(c).After(userAt) {
			return true
		}
	}
	return false
}

// writtenAt is when local comment c was sent: Send writes UpdatedAt, and a sent comment
// is not edited (only a draft is), so it is the send time, as newSince uses. CreatedAt
// would be when a draft was started, before the agent's word it answers.
func writtenAt(c Comment) time.Time { return c.UpdatedAt }

// lastLocal is a local thread's last comment sent (a draft of the user's is not a word yet).
func lastLocal(comments []Comment) (Comment, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		if comments[i].State != Draft {
			return comments[i], true
		}
	}
	return Comment{}, false
}

// lastWord is a GitHub thread's last comment that counts as a word, as Awaiting reads it
// (an empty review body or an approval does not).
func lastWord(comments []Comment) (Comment, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if !c.IsGitHub() || silentReview(c) {
			continue
		}
		return c, true
	}
	return Comment{}, false
}

// ThreadRole is the part of who wrote: the pull request's author, the viewer, another
// reviewer, a bot (GitHub's __typename), or an agent (a local comment's).
type ThreadRole string

const (
	RoleAuthor   ThreadRole = "author"
	RoleYou      ThreadRole = "you"
	RoleReviewer ThreadRole = "reviewer"
	RoleBot      ThreadRole = "bot"
	RoleAgent    ThreadRole = "agent"
)

// RoleOf is the part of writer a (of GitHub's __typename authorType) for viewer, on a pull
// request of prAuthor. The viewer comes first: on one's own pull request the author is the
// viewer.
func RoleOf(a actor.Actor, authorType, viewer, prAuthor string) ThreadRole {
	switch {
	case a.IsUser():
		return RoleYou
	case a.IsAgent():
		return RoleAgent
	case authorType == "Bot":
		return RoleBot
	}
	login := LoginOf(a)
	switch {
	case isViewer(login, viewer):
		return RoleYou
	case login != "" && prAuthor != "" && strings.EqualFold(login, prAuthor):
		return RoleAuthor
	}
	return RoleReviewer
}

// ThreadRoleOf is the part of who started thread th: its first GitHub comment's writer
// (StartedBy's), else the one who made it.
func ThreadRoleOf(th Thread, comments []Comment, viewer, prAuthor string) ThreadRole {
	var first *Comment
	for i := range comments {
		c := &comments[i]
		if c.IsGitHub() && (first == nil || c.CreatedAt.Before(first.CreatedAt)) {
			first = c
		}
	}
	if first != nil {
		return RoleOf(first.Author, first.GH.AuthorType, viewer, prAuthor)
	}
	return RoleOf(th.CreatedBy, "", viewer, prAuthor)
}
