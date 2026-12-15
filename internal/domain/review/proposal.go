package review

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// An agent's proposal of the kind and the way of sending the review of another person's
// pull request (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2・3.2 章):
// one a change, put by an agent (actor.OpProposeReview). Nothing is sent: it is only the
// confirmation screen's first choice, while it is of the change's head; the user picks
// and approves (actor.OpApproveReview). The row is not trusted (it can be written from
// the sandbox): a row of a value out of the table is read as none.

// The kinds of a submitted review (GitHub's events) and the ways of sending it. The
// outbox's EventComment, ModeSubmit, … are these.
const (
	EventComment        = "COMMENT"
	EventApprove        = "APPROVE"
	EventRequestChanges = "REQUEST_CHANGES"
	SendModeSubmit      = "submit"
	SendModePending     = "pending"
)

// MaxProposalReason is the most bytes of a proposal's reason.
const MaxProposalReason = 1024

// ReviewProposal is a row of review_proposals.
type ReviewProposal struct {
	ChangeID   ChangeID
	Event      string // "" | EventComment | EventApprove | EventRequestChanges
	SendMode   string // "" | SendModeSubmit | SendModePending
	Reason     string // at most MaxProposalReason bytes
	HeadOID    string // the change's head when it was put
	ProposedBy actor.Actor
	ProposedAt time.Time
}

var (
	// ErrProposalEmpty is a proposal of neither a kind nor a way of sending.
	ErrProposalEmpty = i18n.Errorf(tProposalEmpty)
	// ErrProposalReason is a reason too long, not valid UTF-8 or with a NUL.
	ErrProposalReason = i18n.Errorf(tProposalReason, MaxProposalReason)
	// ErrProposalEvent is a kind that is none of the review's.
	ErrProposalEvent = i18n.Errorf(tProposalEvent)
	// ErrProposalSendMode is a way of sending that is none of the review's.
	ErrProposalSendMode = i18n.Errorf(tProposalSendMode)
	// ErrProposalNoHead is a proposal on a change without a head (it would always be of it).
	ErrProposalNoHead = i18n.Errorf(tProposalNoHead)
)

// ValidReviewEvent reports whether e is a kind a review may be submitted with.
func ValidReviewEvent(e string) bool {
	return e == EventComment || e == EventApprove || e == EventRequestChanges
}

// ValidSendMode reports whether m is a way of sending a review.
func ValidSendMode(m string) bool { return m == SendModeSubmit || m == SendModePending }

// ValidProposalReason reports whether s may be a proposal's reason: at most
// MaxProposalReason bytes of valid UTF-8 without NUL. A terminal's control characters are
// kept; they are taken away where it is shown (termsafe), as of every agent's text.
func ValidProposalReason(s string) bool {
	return len(s) <= MaxProposalReason && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// NewReviewProposal is by's proposal on c of the kind event and the way sendMode (either
// may be "", not both) with reason, bound to c's head. The writer is checked by the use
// case (actor.Check); the change's role and state too (CheckOp).
func NewReviewProposal(c Change, by actor.Actor, event, sendMode, reason string, now time.Time) (ReviewProposal, error) {
	switch {
	case !ValidOID(c.HeadOID):
		return ReviewProposal{}, ErrProposalNoHead
	case event == "" && sendMode == "":
		return ReviewProposal{}, ErrProposalEmpty
	case event != "" && !ValidReviewEvent(event):
		return ReviewProposal{}, ErrProposalEvent
	case sendMode != "" && !ValidSendMode(sendMode):
		return ReviewProposal{}, ErrProposalSendMode
	case !ValidProposalReason(reason):
		return ReviewProposal{}, ErrProposalReason
	}
	return ReviewProposal{ChangeID: c.ID, Event: event, SendMode: sendMode, Reason: reason, HeadOID: c.HeadOID,
		ProposedBy: by, ProposedAt: now}, nil
}

// Valid reports whether p is of a proposal's form (a row read back may not be): its kind
// and way in the table and not both empty, its reason, its head an oid, its writer an
// agent and its time set.
func (p ReviewProposal) Valid() bool {
	return (p.Event != "" || p.SendMode != "") &&
		(p.Event == "" || ValidReviewEvent(p.Event)) && (p.SendMode == "" || ValidSendMode(p.SendMode)) &&
		ValidProposalReason(p.Reason) && ValidOID(p.HeadOID) && p.ProposedBy.IsAgent() && !p.ProposedAt.IsZero()
}

// Current reports whether p is of c's head now (an author's push makes it old).
func (p ReviewProposal) Current(c Change) bool {
	return p.ChangeID == c.ID && ValidOID(p.HeadOID) && p.HeadOID == c.HeadOID
}
