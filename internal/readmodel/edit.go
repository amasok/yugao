package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// EditPreview is the confirmation screen of rewriting a published change's pull request's
// title and body (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 4 章, design-ui.md 1.2): GitHub's
// title and body as the screen read them (before), what is sent (after), and the
// proposal's writer. The befores were checked to be shown as they are (termsafe.Safe):
// what is approved is what is shown.
type EditPreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name (shown only: Owner and Name are what is compared)
	Owner    string        `json:"owner"`
	Name     string        `json:"name"`
	Number   int           `json:"number"`
	PRNodeID string        `json:"pr_node_id"`
	Viewer   termsafe.Text `json:"viewer"`
	ViewerID string        `json:"viewer_id"`
	// ReadAt is when GitHub's title and body were read (GitHub's clock).
	ReadAt time.Time `json:"read_at"`
	// The proposal (none: HasProposal false, the after is the before).
	HasProposal  bool          `json:"has_proposal"`
	ProposedBy   termsafe.Text `json:"proposed_by,omitempty"` // the store's writer (shown only, never trusted)
	ProposerKind string        `json:"proposer_kind,omitempty"`
	ProposedAt   time.Time     `json:"proposed_at,omitzero"`
	// The title and the body: Set* when the field changes (only those are sent).
	SetTitle    bool          `json:"set_title"`
	BeforeTitle termsafe.Text `json:"before_title"`
	AfterTitle  termsafe.Text `json:"after_title"`
	SetBody     bool          `json:"set_body"`
	BeforeBody  termsafe.Text `json:"before_body"`
	AfterBody   termsafe.Text `json:"after_body"`
	// BodyDiff is the body's lines from before to after (empty when it does not change);
	// Added and Removed count its "+" and "-" lines.
	BodyDiff []EditLine `json:"body_diff"`
	Added    int        `json:"added"`
	Removed  int        `json:"removed"`
	// Markers is how many of yugao's markers the after carries over from the before.
	Markers int `json:"markers"`
	// CRLF: GitHub's body has "\r\n", sent as "\n".
	CRLF bool `json:"crlf,omitempty"`
	// Unchanged: the after is the before (the screen opens; y is refused).
	Unchanged bool            `json:"unchanged"`
	Warnings  []termsafe.Text `json:"warnings"`
	// Reapprove: an earlier rewrite is held or failed (this approval discards it).
	Reapprove bool `json:"reapprove"`
	// BodyThreads is how many threads about the title or the body are not resolved, as
	// PublishPreview's: only told, never in what is approved.
	BodyThreads int `json:"-"`
}

// EditLine is one line of a body's diff: Op is " " (kept), "+" (added) or "-" (removed).
type EditLine struct {
	Op   string        `json:"op"`
	Text termsafe.Text `json:"text"`
}
