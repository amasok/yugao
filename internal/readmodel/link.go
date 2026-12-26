package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// LinkPreview is the confirmation screen link_pr (#169, openspec/changes/archive/2026-12-15-link-own-pr
// design.md 4.2): the pull request an agent proposed to link the change to, as GitHub was
// read again when the screen opened (never the proposal's row), and the fingerprint the
// approval is made on (4.3).
type LinkPreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name, GitHub's nameWithOwner
	Number   int           `json:"number"`
	PRNodeID string        `json:"pr_node_id"`
	// Title is the pull request's title (GitHub's, cut and made safe: shown only).
	Title termsafe.Text `json:"title"`
	Head  termsafe.Text `json:"head"` // branches of review.ValidRef's form
	Base  termsafe.Text `json:"base"`
	// HeadOID is the head's oid GitHub has now; ProposedOID the one when it was proposed.
	// Pushed is set when they differ (the screen says the head was pushed since).
	HeadOID     string `json:"head_oid"`
	ProposedOID string `json:"proposed_oid"`
	Pushed      bool   `json:"pushed"`
	// Author is the pull request's author's login ("" when not of a login's form).
	Author   termsafe.Text `json:"author"`
	Viewer   termsafe.Text `json:"viewer"`
	ViewerID string        `json:"viewer_id"`
	// ProposedBy and ProposedAt are the proposal's writer and time (the store's, shown
	// only, never trusted).
	ProposedBy termsafe.Text `json:"proposed_by"`
	ProposedAt time.Time     `json:"proposed_at"`
	// Fingerprint is review.LinkFingerprint of what was read (64 lower hex).
	Fingerprint string `json:"fingerprint"`
	// Undone: the user took this pull request off a change before (#419): the TUI says so.
	Undone bool `json:"-"`
}

// AutoLinked is a change's link to its pull request made without asking (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md 5 章), for the user's screens only: an agent's
// output does not have it.
type AutoLinked struct {
	Number int
	Title  termsafe.Text // as last synced ("" before the first sync)
	// Sent: something was sent to GitHub from the change (or may have been): the screens no
	// longer say that the link was made without asking, and it is not taken off.
	Sent bool
}
