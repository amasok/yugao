package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The conversation with the agent and the drafts and proposals (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 1・2 章, design.md 6 章): yugao agent messages|say, yugao draft list and the
// MCP tools list_messages・post_message・list_drafts show these.

// Message is one message of the conversation. Author is the writer the entry point
// recorded; AuthorKind is user, agent or auto (a request yugao made by the user's setting
// [agent] auto_request).
type Message struct {
	ID         string        `json:"id"`
	Author     termsafe.Text `json:"author"`
	AuthorKind string        `json:"author_kind"`
	// Kind is say, discarded (a proposal the user threw away), accepted, edited (a proposal
	// the user edited and so accepted: the agent's text) or request.
	Kind string        `json:"kind"`
	Body termsafe.Text `json:"body"`
	Path termsafe.Text `json:"path,omitempty"`
	Line int           `json:"line,omitempty"`
	// Side is LEFT when Line is of the file before the change (a question on a line
	// deleted), and not there otherwise (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.1).
	Side    string `json:"side,omitempty"`
	Thread  string `json:"thread,omitempty"`
	Request string `json:"request,omitempty"`
	// ProposalKind and ProposalVersion are, of a proposal's record, which proposal (reply
	// or plan) and its version (none for the records kept before them; openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 3 章).
	ProposalKind    string    `json:"proposal_kind,omitempty"`
	ProposalVersion int       `json:"proposal_version,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// MessageOf is m as shown.
func MessageOf(m review.Message) Message {
	out := Message{ID: m.ID, Author: termsafe.TextOf(string(m.Author)), AuthorKind: string(m.Author.Kind()),
		Kind: string(m.Kind), Body: termsafe.TextOf(m.Body), Path: termsafe.PathText(m.Path), Line: m.Line,
		Thread: string(m.ThreadID), Request: m.RequestID, ProposalKind: string(m.ProposalKind),
		ProposalVersion: m.ProposalVersion, CreatedAt: m.CreatedAt.UTC()}
	if m.Left {
		out.Side = string(anchor.Left)
	}
	return out
}

// OnLeft reports whether the message's line is of the file before the change.
func (m Message) OnLeft() bool { return m.Side == string(anchor.Left) }

// FromChrome reports whether the user wrote it from the Chrome extension: the screens tell
// it from what was written in the TUI.
func (m Message) FromChrome() bool { return actor.Actor(m.Author.String()).IsChrome() }

// Messages is a change's conversation in the order said.
type Messages struct {
	SchemaVersion int       `json:"schema_version"`
	ChangeID      string    `json:"change_id"`
	Messages      []Message `json:"messages"`
	// More: there are more after the last one, left out to keep the answer small; read them
	// with after = the last one's id.
	More bool `json:"more,omitempty"`
	// Hidden counts the messages left out for being on a thread the agent does not reach
	// (openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.1), in the range this read went
	// through: one after the last message shown is counted again by a next read from it.
	Hidden int `json:"hidden,omitempty"`
	// Status is how a wait for the user ended (MessagesSaid or MessagesTimeout); none when
	// the read did not wait (design-wait.md 2.3).
	Status string `json:"status,omitempty"`
	// Cursor is the after of a next wait: the last message returned, or (none returned) the
	// after the wait used (MessagesFromStart for the conversation's start). None when the
	// read did not wait.
	Cursor string `json:"cursor,omitempty"`
}

// How a wait for the user's message ends, and the after of the conversation's start.
const (
	MessagesSaid      = "said"
	MessagesTimeout   = "timeout"
	MessagesFromStart = "start"
)

// MessageResult is what saying something wrote.
type MessageResult struct {
	ChangeID string  `json:"change_id"`
	Message  Message `json:"message"`
}

// DraftItem is a draft to GitHub not sent, the user's or an agent's, or a thread's plan.
type DraftItem struct {
	Thread string `json:"thread"`
	// ReplyID is the reply draft's id ("" for a plan, which is the thread's).
	ReplyID string `json:"reply_id"`
	// Kind is thread_reply (to a GitHub thread), line (a line comment of the review of another
	// person's pull request), review_body (the conversation's: the review's body), memo
	// (a line memo of one's own pull request) or plan (the thread's plan, never sent;
	// openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章).
	Kind string `json:"kind"`
	// Version is the draft's or the plan's version (from 1): an agent's rewrite of its
	// proposal makes the next (design-thread.md 3 章).
	Version int           `json:"version"`
	Path    termsafe.Text `json:"path,omitempty"`
	Line    int           `json:"line,omitempty"`
	Body    termsafe.Text `json:"body"`
	// BodyOmitted: the body is left out to keep the answer small; the thread's reply_draft
	// (list_threads, yugao thread show) has it.
	BodyOmitted bool          `json:"body_omitted,omitempty"`
	WrittenBy   termsafe.Text `json:"written_by"`
	AuthorKind  string        `json:"author_kind"`
	// Proposal is waiting (an agent's, for the user to accept), accepted, or "" (the
	// user's own).
	Proposal string `json:"proposal,omitempty"`
	Picked   bool   `json:"picked"`
	Memo     bool   `json:"memo,omitempty"`
	// WithdrawSuggested is as ReplyDraft's: withdrawing the accepted draft is suggested and
	// the user has not answered.
	WithdrawSuggested bool `json:"withdraw_suggested,omitempty"`
	// AcceptedAt is when the user accepted the plan, and Fixes are the thread's fix commits
	// linked after it (a plan's only; design-thread.md 4.3). Fixes are left out with the body
	// (BodyOmitted).
	AcceptedAt *time.Time  `json:"accepted_at,omitempty"`
	Fixes      []FixCommit `json:"fixes,omitempty"`
	// Rewrite is what a plan on a thread about the title or the body changes of them (nil:
	// nothing, a plan of a note alone), without the texts.
	Rewrite *PlanRewrite `json:"rewrite,omitempty"`
	// Request is the request to the agents the draft answers ("" none).
	Request string `json:"request,omitempty"`
}

// SetPlanFixes shows of links (the thread's) those made after plan d was accepted.
func (d *DraftItem) SetPlanFixes(links []review.FixLink, subjects map[string]string) {
	d.Fixes = planFixes(d.Proposal, d.AcceptedAt, links, subjects)
}

// Drafts are a change's drafts. Hidden counts the drafts of threads an agent was not handed,
// which it is not shown.
type Drafts struct {
	SchemaVersion int         `json:"schema_version"`
	ChangeID      string      `json:"change_id"`
	Drafts        []DraftItem `json:"drafts"`
	Hidden        int         `json:"hidden,omitempty"`
}
