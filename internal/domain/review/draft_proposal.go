package review

import (
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// An agent's proposals (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 2 章): a draft to
// GitHub an agent wrote (a line comment, a reply, the review's body) waits for the user,
// who accepts it as it is (a), edits and so accepts it (e, or r on its thread), or throws it
// away (x: its text is kept in the conversation and the row is removed, so that the
// thread's draft is free again). Only the user does any of these (actor.OpAcceptProposal,
// actor.OpDiscardProposal). An accepted draft keeps its writer (the agent; the screens show
// "agent → you") and an agent may no longer rewrite it.

// ProposalState is where a draft is as a proposal.
type ProposalState string

const (
	// ProposalNone: the user's own draft (or a memo, or one sent).
	ProposalNone ProposalState = ""
	// ProposalWaiting: an agent's draft not yet taken.
	ProposalWaiting ProposalState = "waiting"
	// ProposalAccepted: an agent's draft the user took (AcceptedAt).
	ProposalAccepted ProposalState = "accepted"
)

var (
	tAcceptedReply   = i18n.New("受け入れた下書きは書き換えられません", "an accepted draft cannot be rewritten")
	tNotProposal     = i18n.New("agent の受け入れ待ちの提案ではありません", "it is not an agent's proposal waiting to be accepted")
	tProposalChanged = i18n.New("提案が書き換えられました。読み直してから受け入れてください", "the proposal was rewritten: read it again before accepting it")

	// ErrAcceptedReply is an agent's rewrite of a draft the user accepted.
	ErrAcceptedReply = i18n.Errorf(tAcceptedReply)
	// ErrNotProposal is accepting or discarding a draft that is no proposal waiting.
	ErrNotProposal = i18n.Errorf(tNotProposal)
	// ErrProposalChanged is accepting a proposal the agent rewrote since the user saw it.
	ErrProposalChanged = i18n.Errorf(tProposalChanged)
)

// ProposalState is r's state as a proposal: waiting, accepted or none.
func (r GHReply) ProposalState() ProposalState {
	switch {
	case r.State != ReplyDraft || r.WrittenBy.IsUser():
		return ProposalNone
	case r.IsProposal():
		return ProposalWaiting
	case !r.AcceptedAt.IsZero():
		return ProposalAccepted
	}
	return ProposalNone
}

// Accept takes the proposal r, a draft of thread t of change c, as it is: accepted now and
// put in what to send. Its writer stays the agent's.
func (r *GHReply) Accept(t Thread, c Change, inFlight bool, now time.Time) error {
	if r.State != ReplyDraft || !r.IsProposal() {
		return ErrNotProposal
	}
	return r.SetPickedDraft(t, c, true, inFlight, now)
}

// CheckDiscardable is nil when the proposal r may be thrown away: a proposal waiting, not
// being sent.
func (r GHReply) CheckDiscardable(inFlight bool) error {
	if r.State != ReplyDraft || !r.IsProposal() {
		return ErrNotProposal
	}
	return r.CheckDeletable(inFlight)
}

// CheckEditable is nil when the user may edit and so accept the proposal r.
func (r GHReply) CheckEditable(inFlight bool) error {
	if r.State != ReplyDraft || !r.IsProposal() {
		return ErrNotProposal
	}
	if inFlight {
		return ErrReplySending
	}
	return nil
}
