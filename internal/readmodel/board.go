package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// BoardItem is a change as the TUI's list and overview show it: the summary, with what
// the user needs to see whose turn it is and what waits to be handed off.
type BoardItem struct {
	ChangeSummary
	CreatedBy     termsafe.Text `json:"created_by"`
	CreatedByKind string        `json:"created_by_kind"`
	Drafts        int           `json:"drafts"`      // the viewer's drafts
	Unresolved    int           `json:"unresolved"`  // open and addressed threads
	NeedsAgent    int           `json:"needs_agent"` // threads waiting for the agent's answer
	PRNumber      int           `json:"pr_number,omitempty"`
	UpdatedAt     time.Time     `json:"updated_at"`
	HandedOffAt   time.Time     `json:"handed_off_at,omitzero"` // the open round's, while it is the agent's turn
	// Returned: it is the user's turn, and the round now came back by itself with no request
	// for review since (review.Round.Returned). The TUI's notice only.
	Returned bool `json:"-"`
	// GH is the pull request's side (published and closed changes with a pull request).
	GH *GHBoard `json:"github,omitempty"`
}

// Overview is one change with its description, the agent's last summary and its threads
// (the TUI's overview). The commits and files come from git apart from this, so that
// reading it again on every other process's write runs no git: so the threads' fix
// commits come without their subjects.
type Overview struct {
	BoardItem
	Body             termsafe.Text `json:"body"`
	LastRoundMessage termsafe.Text `json:"last_round_message,omitempty"`
	LastRound        int           `json:"last_round,omitempty"` // the round LastRoundMessage closed
	Threads          []Thread      `json:"threads"`
	// SentLines are the user's threads left out of Threads and of every count: the line
	// drafts sent whose comments were copied back from GitHub (openspec/changes/archive/2026-12-23-review-parity
	// design.md 3.2). The agent tab still finds the records of their proposals by them.
	SentLines []Thread `json:"-"`
	// Outbox is the latest approval's operations (push, then the pull request), none
	// before the first approval.
	Outbox []PublishOp `json:"outbox,omitempty"`
	// OutboxFingerprint is that approval's fingerprint (ApprovalFingerprint), as approval
	// show prints it: the overview shows its first 12 digits.
	OutboxFingerprint string `json:"outbox_fingerprint,omitempty"`
	// OutboxByWeb: that approval was made in the browser (user:web): the overview marks it.
	OutboxByWeb bool `json:"outbox_by_web,omitempty"`
	// Of one's own pull request (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4・6・7 章), the
	// TUI's only: the rounds sent, the last sending (nil: none), the head it left on GitHub
	// ("" none) and whether it can be merged (nil: nothing to merge).
	Rounds   []Round       `json:"-"`
	LastSent *Sending      `json:"-"`
	SentOID  string        `json:"-"`
	Merge    *MergeState   `json:"-"`
	PRURL    termsafe.Text `json:"pr_url,omitempty"`
	// PR is the pull request as the last sync read it (nil before the first).
	PR *PRState `json:"pr,omitempty"`
	// PREdit is the proposal of rewriting one's own published pull request's title and body
	// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 1.1: the overview's line), nil when none.
	PREdit *PREditState `json:"pr_edit,omitempty"`
	// Unread and AwaitingSince are the conversation's marks (ConvMarksOf), ReadAt where the
	// user read it (zero for none): the agent tab's line under its title and when it marks
	// what it shows read (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.2・11.3). Out of
	// JSON: a mark of what a person read, the TUI's.
	Unread        int        `json:"-"`
	AwaitingSince *time.Time `json:"-"`
	ReadAt        time.Time  `json:"-"`
	// UnreadAt is where the agents' newest word not read is (while Unread is not 0), and
	// LocalAwaiting since when the user waits an agent on one's own change before its pull
	// request (review.LocalAwaiting; nil: not waiting, or another change), as the dashboard's
	// local changes have them (openspec/changes/local-canvas design-review.md 1.2).
	UnreadAt      DashPlace  `json:"-"`
	LocalAwaiting *time.Time `json:"-"`
	// Withdrawn is how many line drafts of another person's pull request an agent withdrew
	// since the user last approved sending its review and the user did not put back, as the
	// screen to send counts them (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 5 章).
	Withdrawn int `json:"-"`
	// Suggested is how many drafts the user accepted, not set aside as memos, an agent
	// suggests withdrawing and the user has not answered (#318, openspec/changes/archive/
	// 2026-12-24-withdraw-accepted design.md 6 章), as the screen to send counts them.
	Suggested int `json:"-"`
	// ToSend counts what one's own pull request has to send (#419), the TUI's tabs' number.
	ToSend SendCount `json:"-"`
	// TextTitle, TextBody and TextBase are, of one's own change, the title and body its
	// threads about them are on (the proposal's of rewriting them, else GitHub's, else the
	// change's; openspec/changes/archive/2026-12-23-body-threads design.md 3.1) and their digest, of the same
	// reading as Threads. The TUI's only: the JSON has them where they come from.
	TextTitle termsafe.Text `json:"-"`
	TextBody  termsafe.Text `json:"-"`
	TextBase  string        `json:"-"`
	// Followed is what yugao moved here by itself to be as on GitHub, the newest first (#419,
	// openspec/changes/archive/2026-12-26-send-all design-follow.md 5 章): the TUI's only.
	Followed []AutoFollow `json:"-"`
	// StackAsk is the agent's proposal of the stack (nil: none): the TUI reads the list of
	// what to send again when it changes.
	StackAsk *ProposedStack `json:"-"`
}

// FromBoard shows c in the TUI's list.
func FromBoard(c review.Change, repo string, counts ThreadCounts) BoardItem {
	return BoardItem{
		ChangeSummary: FromChange(c, repo, counts),
		CreatedBy:     termsafe.TextOf(string(c.CreatedBy)),
		CreatedByKind: string(c.CreatedBy.Kind()),
		Unresolved:    counts.Open + counts.Addressed,
		PRNumber:      c.PRNumber,
		UpdatedAt:     c.UpdatedAt.UTC(),
	}
}

// CountDrafts is how many of comments are viewer's drafts.
func CountDrafts(comments []review.Comment, viewer actor.Actor) int {
	n := 0
	for _, c := range comments {
		if c.State == review.Draft && c.Author == viewer {
			n++
		}
	}
	return n
}
