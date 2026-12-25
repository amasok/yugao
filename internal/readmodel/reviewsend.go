package readmodel

import (
	"strings"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/termsafe"
)

// ReviewPreview is what the confirmation screen to send the review of another person's pull
// request shows (openspec/changes/archive/2026-12-06-review-others design-review.md 2 章): GitHub's values as
// the sync made when it opened read them (kept in memory), the body and the line comments
// drafted here. The screen changes only SendMode, Event and the Selected marks; the rest is
// what the approval is checked against. Event (the kind of review) is the user's to pick; an
// agent's proposal only makes the first choice.
type ReviewPreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name (shown only: Owner and Name are what is compared)
	Owner    string        `json:"owner"`
	Name     string        `json:"name"`
	Number   int           `json:"number"`
	PRNodeID string        `json:"pr_node_id"`
	Title    termsafe.Text `json:"title"`  // the author's (not trusted)
	Author   termsafe.Text `json:"author"` // the pull request's author's login
	Viewer   termsafe.Text `json:"viewer"`
	ViewerID string        `json:"viewer_id"`
	HeadOID  string        `json:"head_oid"` // GitHub's head (the change's)
	// SendMode is SendSubmit (made and submitted at once) or SendPending (stacked on the
	// viewer's pending review). The settings' at first; the screen's p changes it.
	SendMode string `json:"send_mode"`
	// Event is the kind of a submitted review: ReviewComment (at first), ReviewApprove or
	// ReviewRequestChanges. Not used when pending (it is chosen on GitHub's Submit).
	Event string `json:"event"`
	// PendingReview is the viewer's pending review GitHub had when the screen opened.
	PendingReview *RespondPending `json:"pending_review,omitempty"`
	Body          *ReviewItem     `json:"body,omitempty"` // the conversation's draft (nil: none)
	Lines         []ReviewItem    `json:"lines"`
	// Replies are the replies drafted to GitHub threads (design-review.md 4.3) and Resolves
	// the viewer's threads to resolve without a reply: GitHub's values as read when the
	// screen opened (Mine and CanResolve are GitHub's, never the store's).
	Replies   []RespondItem   `json:"replies"`
	Resolves  []RespondItem   `json:"resolves"`
	Warnings  []termsafe.Text `json:"warnings"`
	Reapprove bool            `json:"reapprove"`
	// Proposal is an agent's proposal of the kind and the way of sending (#168,
	// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 4 章), nil when there is none. It
	// made SendMode and Event at first only when Used.
	Proposal *ReviewProposalView `json:"proposal,omitempty"`
	// OldBody is set when the conversation's draft was written at an earlier head
	// (openspec/changes/archive/2026-12-23-review-parity design.md 3.5); Warnings says it in words.
	OldBody OldBody `json:"-"`
	// FromProposal is set while Event is ReviewApprove because an agent proposed it and the
	// user's setting [review] approve_proposal takes it (openspec/changes/archive/2026-12-23-approve-proposal
	// design.md 2 章): the user has not picked the kind. Whatever lets the user pick Event
	// clears it, also when the pick is ReviewApprove. While it is set, the approval goes
	// through only if Proposal is still what the store has (3 章).
	FromProposal bool `json:"-"`
	// EventPicked is set when the user picked Event (#419): ApproveAll asks that the agent's
	// proposal was seen while it is not, and Event is the proposal's. A screen approved alone
	// does not look at it.
	EventPicked bool `json:"-"`
	// ApproveProposalRefused says why approve_proposal is not used though an agent's
	// ReviewApprove is there to use ("" when it is used, or just not set). Only for the
	// user's screens (the TUI and the browser): never in what an agent reads.
	ApproveProposalRefused string `json:"-"`
	// WithdrawnTold are the drafts an agent withdrew that Warnings tells the number of
	// (#316): the approval is refused when another was withdrawn since.
	WithdrawnTold []string `json:"-"`
}

// AsProposed reports whether approving the screen would send at once an APPROVE that an
// agent proposed and the user has not picked.
func (p ReviewPreview) AsProposed() bool {
	return p.FromProposal && !p.IsPending() && p.Event == ReviewApprove
}

// AsTheAgentSays reports whether approving the screen would submit the review as the kind an
// agent proposed, whichever it is, and the user has not picked it.
func (p ReviewPreview) AsTheAgentSays() bool {
	return !p.EventPicked && !p.IsPending() && p.Proposal.Used() && p.Proposal.Event == p.Event
}

// Same reports whether v and o are the same proposal, all its fields, as the screen shows
// it (false when either is nil).
func (v *ReviewProposalView) Same(o *ReviewProposalView) bool {
	if v == nil || o == nil || !v.At.Equal(o.At) {
		return false
	}
	a, b := *v, *o
	a.At, b.At = time.Time{}, time.Time{}
	return a == b
}

// OldBody is what the screen did with a body draft of an earlier head ("": there is none).
type OldBody string

const (
	OldBodyUnused OldBody = "unused" // an agent's proposal not taken: left out of the screen
	OldBodyKept   OldBody = "kept"   // the user's text, or one the user took: Body as it is
)

// ReviewProposalView is an agent's proposal of the review as the screen shows it. Its
// values are the agent's (not trusted): Reason went through termsafe.
type ReviewProposalView struct {
	Event    string        `json:"event,omitempty"`     // "" | ReviewComment | ReviewApprove | ReviewRequestChanges
	SendMode string        `json:"send_mode,omitempty"` // "" | SendSubmit | SendPending
	Reason   termsafe.Text `json:"reason,omitempty"`
	By       termsafe.Text `json:"by"` // agent:cli, agent:mcp:<name>: the store's column
	At       time.Time     `json:"at"`
	// Current is set when it is of the change's head (an author's push makes it old).
	Current bool `json:"current"`
	// SentAfter is set when a review of the change was approved after it was put (decision
	// 1 C): it is no longer the first choice.
	SentAfter bool `json:"sent_after"`
}

// Used reports whether the proposal is the screen's first choice: of the head, and no
// review was approved after it.
func (v *ReviewProposalView) Used() bool { return v != nil && v.Current && !v.SentAfter }

// ReasonToQuote is the reason as one line to put between quotation marks: no run of
// spaces (also those that only look like one) that would push what follows onto a line of
// its own, and none of the marks, so that it cannot close them and go on as yugao's words.
func (v *ReviewProposalView) ReasonToQuote() string {
	return strings.Join(strings.FieldsFunc(strings.Map(otherMark, v.Reason.String()), blank), " ")
}

// otherMark is r, a mark of a quotation (the corner brackets, the double quotes, and their
// half and full width forms) as one that does not close it.
func otherMark(r rune) rune {
	switch r {
	case '\u300c', '\uff62':
		return '\u300e'
	case '\u300d', '\uff63':
		return '\u300f'
	case '"', '\u201c', '\u201d', '\uff02':
		return '\''
	}
	return r
}

// blank reports whether r is a space or is drawn as one.
func blank(r rune) bool {
	switch r {
	case '\u2800', '\u3164', '\uffa0', '\u115f', '\u1160':
		return true
	}
	return unicode.IsSpace(r)
}

// UnpickBlocked puts out what cannot be stacked on the pending review as it is (the lines
// when the viewer's pending review is of another commit, the body when there is one). The
// screen's first choice and the TUI's p call it; calling it again changes nothing.
func (p *ReviewPreview) UnpickBlocked() {
	unpick := func(it *ReviewItem) {
		if it.Selected {
			it.Selected, it.Unpicked = false, true
		}
	}
	if p.LinesBlocked() {
		for i := range p.Lines {
			unpick(&p.Lines[i])
		}
	}
	if p.BodyBlocked() && p.Body != nil {
		unpick(p.Body)
	}
}

// RestoreUnpicked puts back what UnpickBlocked put out. The TUI calls it on a screen made
// again before it sets the way of sending the user chose and calls UnpickBlocked again, so
// that an agent's proposal of pending, put while the screen is open, does not take the
// user's picks away (#168 design.md 4・9 章).
func (p *ReviewPreview) RestoreUnpicked() {
	restore := func(it *ReviewItem) {
		if it.Unpicked {
			it.Selected, it.Unpicked = true, false
		}
	}
	for i := range p.Lines {
		restore(&p.Lines[i])
	}
	if p.Body != nil {
		restore(p.Body)
	}
}

// The kinds of a submitted review (GitHub's events).
const (
	ReviewComment        = "COMMENT"
	ReviewApprove        = "APPROVE"
	ReviewRequestChanges = "REQUEST_CHANGES"
)

// NextEvent is the kind after e, in the order v goes through them.
func NextEvent(e string) string {
	switch e {
	case ReviewComment:
		return ReviewApprove
	case ReviewApprove:
		return ReviewRequestChanges
	}
	return ReviewComment
}

// ReviewItem is one draft of the review: a line comment, or the body.
type ReviewItem struct {
	SendItem // Label: "parser.go:120-122 (RIGHT)", "本文"
	// The place on the head's diff (a line comment's): StartLine 0 for one line. Path is
	// compared with the store's as it is, and looked up in the diff: Label is what is shown.
	Path      string `json:"path,omitempty"`
	Side      string `json:"side,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	Line      int    `json:"line,omitempty"`
	// Capped: a picked line left out to begin with only because a review takes
	// outbox.MaxReviewLines at most. Left so, it is not the user's leaving out: the
	// approval keeps it picked (it does not become a memo).
	Capped bool `json:"-"`
	// Suggested is the agent's suggestion to withdraw the draft (nil: none stands; a line
	// comment's only, #318): the approval is refused when another stands then. Never in what
	// an agent reads (approval show tells ApprovalSend.WithdrawSuggested alone).
	Suggested *WithdrawSuggestion `json:"-"`
	// Unpicked is set when UnpickBlocked put it out (the screen's memory only): a screen
	// made again whose way of sending the user kept puts it back (RestoreUnpicked).
	Unpicked bool `json:"-"`
}

// IsPending reports whether the screen stacks the review on the pending review.
func (p ReviewPreview) IsPending() bool { return p.SendMode == SendPending }

// LinesBlocked reports whether no line comment may be stacked: the viewer's pending review
// is of another commit than the head (design-review.md 3.3).
func (p ReviewPreview) LinesBlocked() bool {
	return p.IsPending() && p.PendingReview != nil && p.PendingReview.CommitOID != p.HeadOID
}

// BodyBlocked reports whether the body cannot be stacked: on a pending review there already
// (GitHub refuses to put a body on one made without it; one there is someone's writing).
func (p ReviewPreview) BodyBlocked() bool {
	return p.IsPending() && p.PendingReview != nil
}

// BodyWhy is why the body cannot be stacked ("" when it can).
func (p ReviewPreview) BodyWhy() string {
	if !p.BodyBlocked() {
		return ""
	}
	return PendingBodyWhy(p.PendingReview)
}

// SubmitBlocked reports whether the review cannot be made and submitted: the viewer has a
// pending review (GitHub allows one per person).
func (p ReviewPreview) SubmitBlocked() bool { return !p.IsPending() && p.PendingReview != nil }

// Picked are the line comments selected and whether the body is.
func (p ReviewPreview) Picked() (lines int, body bool) {
	for _, l := range p.Lines {
		if l.Selected {
			lines++
		}
	}
	return lines, p.Body != nil && p.Body.Selected
}

// PickedThreads are how many replies and resolves are selected (a reply's resolve counted).
func (p ReviewPreview) PickedThreads() (replies, resolves int) {
	for _, r := range p.Replies {
		if r.Selected {
			replies++
		}
		if r.Resolve && r.CanResolve {
			resolves++
		}
	}
	for _, r := range p.Resolves {
		if r.Selected {
			resolves++
		}
	}
	return replies, resolves
}

// HasReview reports whether the screen sends a review of its own (not only replies and
// resolves): a body, a line comment, or an approval when made and submitted.
func (p ReviewPreview) HasReview() bool {
	lines, body := p.Picked()
	return lines > 0 || body || (!p.IsPending() && p.Event == ReviewApprove)
}
