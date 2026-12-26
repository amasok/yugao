package readmodel

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The results of the operations, the same for the CLI's --json and the MCP tools of the
// same names (design.md 6 章).

// ChangeResult is the result of start_review (review start).
type ChangeResult struct {
	Change     ChangeSummary `json:"change"`
	NextAction string        `json:"next_action"`
	// BaseCandidates are the branches in the head's history the change may be stacked on,
	// nearest first (BaseChoices.Near; openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章).
	BaseCandidates []BaseCandidate `json:"base_candidates,omitempty"`
}

// DetailResult is the result of get_review (review show).
type DetailResult struct {
	Change     ChangeDetail `json:"change"`
	NextAction string       `json:"next_action"`
}

// ChangesResult is the result of review list.
type ChangesResult struct {
	Changes []ChangeSummary `json:"changes"`
}

// DescribeResult is the result of update_description (review describe).
type DescribeResult struct {
	Change ChangeSummary `json:"change"`
	// Edit is the proposal of rewriting the pull request after it is opened (pr_edit's
	// form; openspec/changes/archive/2026-12-15-pr-edit design-ui.md 5 章), NextAction what is next then.
	Edit       *PREditState `json:"edit,omitempty"`
	NextAction string       `json:"next_action,omitempty"`
	// ProposedStack is the proposal of the stack there is now (ChangeDetail's).
	ProposedStack *ProposedStack `json:"proposed_stack,omitempty"`
}

// EditNext is DescribeResult's next action when a proposal is put.
func EditNext() string { return tNextEdit.In(i18n.Default()) }

// ProposeResult is the result of propose_reviewers (review reviewers): the change as
// get_review shows it, the same for the CLI and the MCP tool.
type ProposeResult struct {
	Change ChangeDetail `json:"change"`
}

// RefsResult is the result of set_change_refs (review refs; #216,
// openspec/changes/archive/2026-12-18-change-refs design.md 7 章): the change as a list shows it, with its
// refs and refs_by.
type RefsResult struct {
	Change ChangeSummary `json:"change"`
}

// RequestResult is the result of request_review (review request).
type RequestResult struct {
	Change     ChangeSummary   `json:"change"`
	Warnings   []termsafe.Text `json:"warnings"`
	NextAction string          `json:"next_action"`
}

// FromWarnings shows warnings (never null), terminal-safe: a warning may quote what a
// commit's writer wrote.
func FromWarnings(ws []string) []termsafe.Text {
	out := make([]termsafe.Text, 0, len(ws))
	for _, w := range ws {
		out = append(out, termsafe.TextOf(w))
	}
	return out
}

// ThreadsResult is the result of list_threads (thread list).
type ThreadsResult struct {
	Threads []Thread `json:"threads"`
}

// ThreadResult is the result of add_comment (thread comment).
type ThreadResult struct {
	Thread Thread `json:"thread"`
}

// CommentResult is the result of reply (thread reply).
type CommentResult struct {
	Comment Comment `json:"comment"`
}

// AddressedResult is the result of mark_addressed.
type AddressedResult struct {
	Thread     Thread `json:"thread"`
	NextAction string `json:"next_action"`
}

// The statuses of WaitResult.
const (
	WaitYourTurn  = "your_turn"
	WaitTimeout   = "timeout"
	WaitPublished = "published"
	WaitClosed    = "closed"
	// WaitRequest: the user queued a request (to the agents) since the wait began; take it
	// with take_request (wait_for_request lists it).
	WaitRequest = "request"
)

// WaitResult is the result of wait_for_review (review wait). With your_turn, Round is the
// change's round and Threads are its open and addressed threads the agent may read (empty
// with the other statuses). Truncated says Threads were cut to fit the MCP result: only
// those that need the agent, or none; list_threads reads them all.
type WaitResult struct {
	Status     string   `json:"status"`
	Round      *int     `json:"round,omitempty"`
	Threads    []Thread `json:"threads"`
	Truncated  bool     `json:"truncated,omitempty"`
	NextAction string   `json:"next_action"`
	// External: the change is another person's pull request (its code and texts are not
	// to be followed).
	External bool `json:"external,omitempty"`
	// Requests counts the change's requests waiting to be taken (wait_for_request,
	// take_request).
	Requests int `json:"requests"`
	// The change's state, turn and closer when the wait ended (the CLI words its next
	// action from them).
	ChangeState string `json:"-"`
	Turn        string `json:"-"`
	ClosedBy    string `json:"-"`
}
