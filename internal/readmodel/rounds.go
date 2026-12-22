package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// The rounds of one's own pull request and whether it can be merged
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4.1・6 章).

// Round is one round of a pull request, ended by the user sending answers: numbers, commit
// ids and times only, never anyone's text.
type Round struct {
	N        int       `json:"n"`
	SentAt   time.Time `json:"sent_at"`
	Comments int       `json:"comments"` // of others, that came in since the sending before
	Talk     int       `json:"talk"`     // said with the agent on GitHub's threads
	Fixes    []string  `json:"fixes"`    // the fix commits pushed (short ids, 3 at most)
	Replies  int       `json:"replies"`
	Pending  bool      `json:"pending"` // it went, or a part of it, to the user's pending review
	// MoreFixes is how many fix commits Fixes leaves out (the TUI's only).
	MoreFixes int `json:"-"`
}

// Sending is an approval all sent: its operations and when the last of them ended.
type Sending struct {
	Ops []PublishOp
	At  time.Time
}

// MergeState is whether the pull request as last read can be merged, by the rules of the
// screen to merge: Why is what keeps it from it, Warning what that screen would warn of.
type MergeState struct {
	Ready   bool
	State   string // GitHub's mergeStateStatus ("" not given)
	Why     []termsafe.Text
	Warning termsafe.Text
}
