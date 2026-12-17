package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// ReviewProposalResult is the result of propose_review (review propose), the same for the
// CLI's --json and the MCP tool (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md
// 5.3): the change and its proposal, null when it was taken away.
type ReviewProposalResult struct {
	ChangeID string              `json:"change_id"`
	Proposal *ReviewProposalItem `json:"proposal"`
	// BodyDrafted: the review's body given was written as the conversation's draft (a
	// proposal; list_drafts shows it).
	BodyDrafted bool `json:"body_drafted,omitempty"`
}

// ReviewProposalItem is an agent's proposal of the kind and the way of sending a review.
// Reason is the agent's text; ProposedBy the writer the entry point decided.
type ReviewProposalItem struct {
	Event      string        `json:"event,omitempty"`     // "" | ReviewComment | ReviewApprove | ReviewRequestChanges
	SendMode   string        `json:"send_mode,omitempty"` // "" | SendSubmit | SendPending
	Reason     termsafe.Text `json:"reason,omitempty"`
	ProposedBy termsafe.Text `json:"proposed_by"`
	ProposedAt time.Time     `json:"proposed_at"`
	HeadOID    string        `json:"head_oid"`
}

// ReviewProposalResultOf is the result of putting p.
func ReviewProposalResultOf(p review.ReviewProposal) ReviewProposalResult {
	return ReviewProposalResult{ChangeID: string(p.ChangeID), Proposal: &ReviewProposalItem{
		Event: p.Event, SendMode: p.SendMode, Reason: termsafe.TextOf(p.Reason),
		ProposedBy: termsafe.TextOf(string(p.ProposedBy)), ProposedAt: p.ProposedAt.UTC(), HeadOID: p.HeadOID}}
}

// ReviewProposalDiscarded is the result of taking change id's proposal away.
func ReviewProposalDiscarded(id string) ReviewProposalResult {
	return ReviewProposalResult{ChangeID: id}
}
