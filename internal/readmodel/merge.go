package readmodel

import (
	"slices"

	"github.com/amasok/yugao/internal/termsafe"
)

// MergePreview is what the confirmation screen to merge shows (openspec/changes/archive/
// 2026-12-04-review-response design.md 5.5): GitHub's values as the sync made when it opened read
// them (kept in memory: the store's copy is not what is approved, 6.2). The screen changes
// only Method; the rest is what the approval is checked against.
type MergePreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name (shown only: Owner and Name are what is compared)
	Owner    string        `json:"owner"`
	Name     string        `json:"name"`
	Number   int           `json:"number"`
	PRNodeID string        `json:"pr_node_id"`
	Viewer   termsafe.Text `json:"viewer"`
	ViewerID string        `json:"viewer_id"`
	Head     termsafe.Text `json:"head"`     // the head branch
	HeadOID  string        `json:"head_oid"` // the same on GitHub and here
	Base     termsafe.Text `json:"base"`     // the base branch
	BaseRepo termsafe.Text `json:"base_repo"`
	// Approvers are the logins whose latest review approves.
	Approvers      []termsafe.Text `json:"approvers"`
	ReviewDecision string          `json:"review_decision,omitempty"`
	ChecksState    string          `json:"checks_state,omitempty"` // "" when the head has no checks
	FailedChecks   []termsafe.Text `json:"failed_checks,omitempty"`
	MergeState     string          `json:"merge_state,omitempty"` // GitHub's mergeStateStatus ("" when not given)
	Mergeable      string          `json:"mergeable,omitempty"`
	// Methods are the methods the repository allows (MERGE, SQUASH, REBASE, in that order);
	// Method is the one chosen.
	Methods   []string        `json:"methods"`
	Method    string          `json:"method"`
	Warnings  []termsafe.Text `json:"warnings"`
	Notes     []termsafe.Text `json:"notes"` // what to know (the local threads, the branch kept)
	Reapprove bool            `json:"reapprove"`
	// Cleanup is what is removed on this computer after the merge (the TUI's, #258; nil:
	// nothing is). Never in JSON: it has local paths.
	Cleanup *CleanupPlan `json:"-"`
	// Stack is the merge of the layers of a GitHub stack (nil: of this pull request alone).
	// The TUI's and the page's of yugao web (WebChoices.Stack), never approval show's.
	Stack *MergeStack `json:"-"`
	// BaseFollowed is yugao having taken Base as the change's by itself, GitHub having
	// changed it (nil: it did not; of a stack, its lowest layer's): the TUI's screen warns of
	// it the first time (openspec/changes/archive/2026-12-26-send-all design-follow.md 6 章).
	BaseFollowed *AutoFollow `json:"-"`
}

// SetMerging has the n layers at the bottom go in, and what is cleaned up after them be
// theirs. The stack and the plan are copied: those another preview has stay as they are.
// false: n may not go in.
func (p *MergePreview) SetMerging(n int) bool {
	if p.Stack == nil || n < 1 || n > min(p.Stack.Max, len(p.Stack.Layers)) {
		return false
	}
	s := *p.Stack
	s.Merging = n
	p.Stack = &s
	if p.Cleanup != nil {
		c := *p.Cleanup
		c.Items, c.In = slices.Clone(c.Items), n
		p.Cleanup = &c
	}
	return true
}

// MergeStack is the merge of a GitHub stack's layers from the bottom up
// (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.1). The screen changes only Merging.
type MergeStack struct {
	Number int               // GitHub's number of the stack
	Layers []MergeStackLayer // the open ones, from the bottom
	// Merging is how many go in, from the bottom; Max how many may: those above it are not
	// ready, or are above one that is not.
	Merging, Max int
}

// MergeStackLayer is a pull request of the stack.
type MergeStackLayer struct {
	Number         int
	PRNodeID       string
	ChangeID       string // "" when it cannot go in
	Title, Author  termsafe.Text
	Head           termsafe.Text
	HeadOID        string
	Approvers      []termsafe.Text
	ReviewDecision string
	ChecksState    string
	FailedChecks   []termsafe.Text
	Warnings       []termsafe.Text
	Reapprove      bool          // a held or failed merge of it is thrown away
	Threads, Open  int           // the local threads, and those not resolved
	Why            termsafe.Text // why it cannot go in ("": it can)
}

// Allows reports whether the repository allows merge method m.
func (p MergePreview) Allows(m string) bool {
	for _, x := range p.Methods {
		if x == m {
			return true
		}
	}
	return false
}
