// Package review holds the rules of a local review (docs/design/aggregates.md): a change
// (a branch under review) with its turn and rounds, and its threads with their comments.
//
// The functions here decide; they read no files, run no git and make no ids. The use
// cases (internal/app) load the values, call them inside one transaction and save what
// they changed.
package review

import (
	"regexp"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// Role is whose change it is: "mine" (a branch of one's own), or "theirs" (another
// person's pull request, theirs.go).
type Role string

const RoleMine Role = "mine"

// Turn is who acts next on a change.
type Turn string

const (
	TurnUser  Turn = "user"
	TurnAgent Turn = "agent"
)

// State is a change's state.
type State string

const (
	StateOpen      State = "open"
	StatePublished State = "published" // a pull request was made
	StateClosed    State = "closed"
)

// RepoMeta is the repository the store belongs to (one row, written once, ADR 0106).
type RepoMeta struct {
	Owner, Name string // GitHub's, read from the remote's URL ("" when it is not GitHub)
	Remote      string // the remote pushed to ("" when the repository has none)
	UpdatedAt   time.Time
}

// Repo is "owner/name" ("" when not known).
func (m RepoMeta) Repo() string {
	if m.Owner == "" || m.Name == "" {
		return ""
	}
	return m.Owner + "/" + m.Name
}

// Change is a branch under local review.
type Change struct {
	ID         ChangeID
	Role       Role
	BaseBranch string
	HeadBranch string
	// HeadRepo is the head's repository ("owner/name") of another person's pull request
	// from a fork (ForkHead), "" when the head is in the pull request's repository or not
	// known. It is shown only (HeadLabel): never in the signed link nor compared with GitHub.
	HeadRepo string
	StartOID string // the head when the review started
	BaseOID  string // the merge-base of the base and the head
	HeadOID  string
	// UnderOID is the head of the layer under this one (stack.go) that was last seen in
	// this change's history ("" for none, and for a change older than the column): what a
	// refresh writes, and what tells that the change is to be stacked again.
	UnderOID string
	// UnderRewritten: the lower layer's history had UnderOID no more when a refresh last
	// looked (it was rebased or amended), which tells StaleLowerRewritten from
	// StaleLowerAdded without asking git on reading.
	UnderRewritten bool
	// Stack is GitHub's stack the pull request was in when last synced (zero: none).
	Stack       StackRef
	ReviewedOID string // the head the user saw when last handing off ("" before the first)
	Turn        Turn
	Round       int
	State       State
	Title       string
	Body        string
	PRNumber    int
	PRNodeID    string
	PRURL       string
	// PRLinkSig is the signature of the link to the pull request (PRLink), made with the
	// key only the host has when the user linked it ("" when never signed).
	PRLinkSig string
	// ClosedBy is who closed the change: the user's writer, or ClosedByGitHub when the sync
	// copied a merge ("" while it is open, and for a change closed before it was kept).
	ClosedBy string
	// Refs are the references outside the change (prj, asagao; refs.go).
	Refs Refs
	// Lane is the lane of the last call that made the change wait for the user's approval
	// (#221, design.md 4.2): a mark only, never in what is approved. Only SetChangeLane
	// writes it.
	Lane      Lane
	CreatedBy actor.Actor
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Commit is one commit of a change.
type Commit struct {
	OID     string
	Subject string
	// At is when it was committed (zero: not known). It is shown only: no approval's
	// fingerprint has it.
	At time.Time
}

var (
	ErrUserTurn         = i18n.Errorf(tUserTurn)
	ErrAgentTurn        = i18n.Errorf(tAgentTurn)
	ErrNothingToHandOff = i18n.Errorf(tNothingToHandOff)
	ErrChangeClosed     = i18n.Errorf(tChangeClosed)
	ErrChangePublished  = i18n.Errorf(tChangePublished)
	// ErrDescriptionPublished is why a published change's description is not changed (the
	// pull request's body is not updated, design.md 4.1).
	ErrDescriptionPublished = i18n.Errorf(tDescriptionPublished)
	// ErrPRNotOpen is why a published change whose pull request is closed takes no local
	// round trip (design.md 4.1).
	ErrPRNotOpen = i18n.Errorf(tPRNotOpen)
	// ErrPROpen is why a published change whose pull request is open is not closed.
	ErrPROpen      = i18n.Errorf(tPROpen)
	ErrSameBranch  = i18n.Errorf(tSameBranch)
	ErrNoCommits   = i18n.Errorf(tNoCommits)
	ErrNoOpenRound = i18n.Errorf(tNoOpenRound)
	// ErrNotFound is what the store returns for a row that is not there.
	ErrNotFound = i18n.Errorf(tNotFound)
	// ErrChangeExists is why a second live change of the same head branch is refused.
	ErrChangeExists = i18n.Errorf(tChangeExists)
	// ErrBadBranch is why a branch name that is not safe to use is refused.
	ErrBadBranch = i18n.Errorf(tBadBranch)
)

// NoBranchError is that the repository has no branch Name. A git that failed or was
// stopped is another error: it says nothing of the branch.
type NoBranchError struct{ Name string }

func (e *NoBranchError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NoBranchError) Localize(l i18n.Lang) string { return tNoBranch.F(l, e.Name) }

// LogCause is e for a log, without the branch's name (it may be a layer's below).
func (e *NoBranchError) LogCause() string { return "the branch is not here" }

// NoMergeBaseError is that a head and a base have no merge-base: Why is that the base's
// branch is not here, or that they have no common ancestor. A git that failed is another
// error, as for NoBranchError.
type NoMergeBaseError struct{ Why error }

func (e *NoMergeBaseError) Error() string { return e.Why.Error() }
func (e *NoMergeBaseError) Unwrap() error { return e.Why }

// Localize writes the error in l.
func (e *NoMergeBaseError) Localize(l i18n.Lang) string { return i18n.Message(l, e.Why) }

// LogCause is e for a log, without the base's name.
func (e *NoMergeBaseError) LogCause() string {
	return "no merge-base: the base's branch is not here, or has no common ancestor with the head"
}

// ClosedByGitHub is the closer of a change whose pull request was merged on GitHub (the
// sync copied GitHub's state; no one's "close").
const ClosedByGitHub = "github"

// CheckWritable is nil when the change's threads may still change: it is open, or published
// (the round trip after the pull request, design.md 4.1: the use cases check that its pull
// request is open with CheckPROpen). A closed change keeps its threads as they were.
func (c *Change) CheckWritable() error {
	switch c.State {
	case StateOpen, StatePublished:
		return nil
	}
	return ErrChangeClosed
}

// CheckPROpen is nil when a published change's pull request is open (prState is the last
// sync's state, "" before the first: taken as open). An open change has none to check.
func (c *Change) CheckPROpen(prState string) error {
	if c.State == StatePublished && prState != "" && prState != PROpen {
		return ErrPRNotOpen
	}
	return nil
}

// CheckLocal is CheckWritable and CheckPROpen: the local round trip may go on.
func (c *Change) CheckLocal(prState string) error {
	if err := c.CheckWritable(); err != nil {
		return err
	}
	return c.CheckPROpen(prState)
}

// CheckDescribable is nil when the change's title and description may change: only while
// it is open (a published change's pull request body is not updated).
func (c *Change) CheckDescribable() error {
	if c.IsTheirs() {
		return ErrTheirs // the pull request's title and body are GitHub's
	}
	switch c.State {
	case StateOpen:
		return nil
	case StatePublished:
		return ErrDescriptionPublished
	}
	return ErrChangeClosed
}

// CheckClosable is nil when the user may close the change (design.md 4.1): an open one; a
// published one when its pull request is not open on GitHub (prState CLOSED or MERGED), or
// when its link to the pull request does not check out (linkOK false: a pull request
// merged before the link was signed cannot be linked again, so it could never be read), or
// when GitHub changed its base (baseMoved, RemoteBase: nothing is sent for it any more, and
// the same branch is started again on the new base; #367).
func (c *Change) CheckClosable(prState string, linkOK, baseMoved bool) error {
	switch c.State {
	case StateOpen:
		return nil
	case StatePublished:
		if linkOK && !baseMoved && (prState == "" || prState == PROpen) {
			return ErrPROpen
		}
		return nil
	}
	return ErrChangeClosed
}

// HandOff passes the turn to the agent (aggregates.md, the change's 4): the turn must be
// the user's and there must be something to pass (hasWork: a draft, or a thread that
// needs the agent). The head the user saw becomes the reviewed head and a new round
// starts, which is returned for the caller to save with the drafts it sends.
func (c *Change) HandOff(hasWork bool, now time.Time) (Round, error) {
	if err := c.CheckWritable(); err != nil {
		return Round{}, err
	}
	if c.Turn != TurnUser {
		return Round{}, ErrAgentTurn
	}
	if !hasWork {
		return Round{}, ErrNothingToHandOff
	}
	c.ReviewedOID = c.HeadOID
	c.Round++
	c.Turn = TurnAgent
	c.UpdatedAt = now
	return Round{ChangeID: c.ID, Number: c.Round, HandedOffAt: now, HandedOffOID: c.HeadOID}, nil
}

// RequestReview gives the turn back to the user, closing the open round r with the head
// as it is now and the agent's summary.
func (c *Change) RequestReview(r *Round, message string, now time.Time) error {
	if err := c.CheckWritable(); err != nil {
		return err
	}
	if c.Turn != TurnAgent {
		return ErrUserTurn
	}
	if r == nil || r.Closed() {
		return ErrNoOpenRound
	}
	if err := ValidateMessage(message); err != nil {
		return err
	}
	r.RequestedAt = now
	r.RequestedOID = c.HeadOID
	r.Message = message
	r.ClosedBy = ClosedByRequest
	c.Turn = TurnUser
	c.UpdatedAt = now
	return nil
}

// ReturnsTurn reports whether the turn comes back by itself once nothing awaits the agent:
// of one's own change before its pull request, on the agent's turn.
func (c *Change) ReturnsTurn() bool {
	return c.State == StateOpen && !c.IsTheirs() && c.Turn == TurnAgent
}

// ReturnTurn gives the turn back to the user when it comes back by itself (ReturnsTurn) and
// waiting, how many local threads await the agent, is 0: the open round r closes as Returned.
// It reports whether it did. The reviewed head and the round's number stay.
func (c *Change) ReturnTurn(r *Round, waiting int, now time.Time) bool {
	if !c.ReturnsTurn() || waiting > 0 || r == nil || r.Closed() {
		return false
	}
	r.ClosedBy = ClosedByRequest
	c.Turn = TurnUser
	c.UpdatedAt = now
	return true
}

// AddRequest writes on round r, which came back by itself (Returned), the agent's request
// that came after: the head as it is now and the summary, once. The turn does not move.
func (c *Change) AddRequest(r *Round, message string, now time.Time) error {
	if err := c.CheckWritable(); err != nil {
		return err
	}
	if c.State != StateOpen || c.IsTheirs() || r == nil || !r.Returned() {
		return ErrUserTurn
	}
	if err := ValidateMessage(message); err != nil {
		return err
	}
	r.RequestedAt = now
	r.RequestedOID = c.HeadOID
	r.Message = message
	c.UpdatedAt = now
	return nil
}

// TakeBack takes the turn back from the agent (when it stopped), closing the open round r
// as taken back.
func (c *Change) TakeBack(r *Round, now time.Time) error {
	if err := c.CheckWritable(); err != nil {
		return err
	}
	if c.Turn != TurnAgent {
		return ErrUserTurn
	}
	if r == nil || r.Closed() {
		return ErrNoOpenRound
	}
	r.ClosedBy = ClosedByTakeBack
	c.Turn = TurnUser
	c.UpdatedAt = now
	return nil
}

// Close closes the change. Its threads stay, and may no longer change.
func (c *Change) Close(now time.Time) error {
	if c.State == StateClosed {
		return ErrChangeClosed
	}
	c.State = StateClosed
	c.UpdatedAt = now
	return nil
}

// UpdateDescription sets the title and the description (each only when given).
func (c *Change) UpdateDescription(title, body *string, now time.Time) error {
	if err := c.CheckDescribable(); err != nil {
		return err
	}
	if title != nil {
		if err := ValidateTitle(*title); err != nil {
			return err
		}
	}
	if body != nil {
		if err := ValidateDescription(*body); err != nil {
			return err
		}
	}
	if title != nil {
		c.Title = *title
	}
	if body != nil {
		c.Body = *body
	}
	c.UpdatedAt = now
	return nil
}

// Round is one hand-off to the agent and its end.
type Round struct {
	ChangeID     ChangeID
	Number       int
	HandedOffAt  time.Time
	HandedOffOID string
	RequestedAt  time.Time // zero until the agent requests a review
	RequestedOID string
	Message      string // the agent's summary
	ClosedBy     string // "", ClosedByRequest or ClosedByTakeBack
}

const (
	ClosedByRequest  = "request"
	ClosedByTakeBack = "take_back"
)

// Closed reports whether the round has ended.
func (r Round) Closed() bool { return r.ClosedBy != "" }

// Returned reports whether the round ended by itself, nothing awaiting the agent any more
// (ReturnTurn), with no request of the agent's since (AddRequest): it has no summary and no
// head asked to be reviewed. A request always writes its head, so the two are told apart by
// it, with no column of their own (openspec/changes/archive/2026-12-24-turn-return design.md 3.1).
func (r Round) Returned() bool { return r.ClosedBy == ClosedByRequest && r.RequestedOID == "" }

// The ids are a prefix and a ULID (Crockford's base32, 26 characters). The app makes them;
// the domain only checks their form.
const (
	PrefixChange  = "chg_"
	PrefixThread  = "th_"
	PrefixComment = "cm_"
	PrefixReply   = "rp_"
	PrefixMessage = "msg_"
	PrefixRequest = "req_"
)

var (
	ulidRE   = `[0-9A-HJKMNP-TV-Z]{26}`
	idRE     = map[string]*regexp.Regexp{}
	suffixRE = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{6}$`)
	oidRE    = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

func init() {
	for _, p := range []string{PrefixChange, PrefixThread, PrefixComment, PrefixReply, PrefixMessage, PrefixRequest} {
		idRE[p] = regexp.MustCompile(`^` + p + ulidRE + `$`)
	}
}

// ValidID reports whether s is an id with prefix (PrefixChange, …).
func ValidID(prefix, s string) bool {
	re, ok := idRE[prefix]
	return ok && re.MatchString(s)
}

// ValidSuffix reports whether s may be the last 6 characters of an id.
func ValidSuffix(s string) bool { return suffixRE.MatchString(s) }

// ValidOID reports whether s is a full object id (SHA-1 or SHA-256, lower case).
func ValidOID(s string) bool { return oidRE.MatchString(s) }
