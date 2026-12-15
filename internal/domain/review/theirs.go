package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// Another person's pull request reviewed here (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md): a change of role theirs, made from a pull request read on GitHub and
// fetched, never from a local branch. Its title, body, code, commit messages and file names
// are the author's and are not trusted (design.md 2 章).

// RoleTheirs is another person's pull request under review.
const RoleTheirs Role = "theirs"

// The bounds of design-theirs.md 4 章.
const (
	// MaxOpenTheirs is the most open theirs changes of one repository.
	MaxOpenTheirs = 50
	// MaxKeepRefs is the most refs/yugao/pr/<n>/keep/<oid> of one change.
	MaxKeepRefs = 50
	// MaxPRCommits is the most commits of a pull request fetched.
	MaxPRCommits = 1000
	// MaxPRPack is the most bytes of the pack a fetch moves to the local repository.
	MaxPRPack = 512 << 20
	// MaxPRNumber is the largest pull request number an agent may give.
	MaxPRNumber = 1_000_000_000
	// MaxPRTitle is the most characters of a pull request's title kept.
	MaxPRTitle = 256
)

var (
	// ErrTheirs is an operation of one's own pull request asked of another person's.
	ErrTheirs = i18n.Errorf(tTheirs)
	// ErrTooManyTheirs is a theirs change past MaxOpenTheirs.
	ErrTooManyTheirs = i18n.Errorf(tTooManyTheirs)
	// ErrOwnPR is a pull request the viewer wrote, asked to be reviewed as another's.
	ErrOwnPR = i18n.Errorf(tOwnPR)
	// ErrPRTooLarge is a pull request past the fetch's bounds.
	ErrPRTooLarge = i18n.Errorf(tPRTooLarge)
	// ErrBadPRNumber is a pull request number that is not 1 to MaxPRNumber.
	ErrBadPRNumber = i18n.Errorf(tBadPRNumber)
)

// ValidPRNumber reports whether n may be a pull request's number.
func ValidPRNumber(n int) bool { return n >= 1 && n <= MaxPRNumber }

// IsTheirs reports whether c is another person's pull request.
func (c *Change) IsTheirs() bool { return c.Role == RoleTheirs }

// CheckOp is nil when op may be done on c: on a theirs change the operations of one's own
// pull request (actor.MineOnly) are refused with ErrTheirs, and on one's own those of
// another person's (actor.TheirsOnly) with ErrNotTheirs. The writer is checked apart
// (actor.Check).
func (c *Change) CheckOp(op actor.Op) error {
	if c.IsTheirs() && actor.MineOnly(op) {
		return ErrTheirs
	}
	if !c.IsTheirs() && actor.TheirsOnly(op) {
		return ErrNotTheirs
	}
	return nil
}

// ErrNotTheirs is the review of another person's pull request asked of one's own.
var ErrNotTheirs = i18n.Errorf(tNotTheirs)

// CloseTheirs closes a theirs change whose pull request was merged or closed on GitHub
// (design-theirs.md 2.2). A change closed already is left as it is (true: closed by now).
func (c *Change) CloseTheirs(now time.Time) bool {
	switch {
	case c.State == StateClosed:
		return true
	case c.IsTheirs() && c.State == StateOpen:
		c.State = StateClosed
		c.ClosedBy = ClosedByGitHub
		c.UpdatedAt = now
		return true
	}
	return false
}

// PRAuthor is a pull request's author as a reading saw it.
type PRAuthor struct {
	Login   string `json:"login"` // "" when not of a login's form (a deleted account)
	Bot     bool   `json:"bot"`
	Insider bool   `json:"insider"` // OWNER, MEMBER or COLLABORATOR
}

// TheirsRead is what a reading of another person's pull request gives besides the sync's:
// the values the fetch and the screens need. Title and Body are the author's (not trusted).
type TheirsRead struct {
	Author          PRAuthor
	ViewerDidAuthor bool
	BaseOID         string
	HeadRef         string // the head branch's name (shown only; never given to git)
	HeadRepo        string // owner/name of the head's repository (a fork's)
	Title           string // at most MaxPRTitle characters
	Body            string // at most MaxImportedBody bytes
	BodyTruncated   bool
	ChangedFiles    int
	Additions       int
	Deletions       int
	Commits         int
}
