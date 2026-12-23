package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
)

// The conversation with the agent of a change (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md
// 1 章, design-store.md 3 章): what the user and the agents say, in the order said, never
// sent to GitHub. The writer is the entry point's (user:tui, agent:mcp:<name>, agent:cli),
// never an argument. A message may point at a line of the diff (checked by the caller with
// anchor) or be about a thread.

// MessageKind is what a message is.
type MessageKind string

const (
	// MessageSay is something said.
	MessageSay MessageKind = "say"
	// MessageDiscarded is a proposal the user threw away: its text, by its agent.
	MessageDiscarded MessageKind = "discarded"
	// MessageAccepted is a proposal the user accepted (kept for the record).
	MessageAccepted MessageKind = "accepted"
	// MessageEdited is a proposal the user edited and so accepted: its text as the agent
	// wrote it, by the agent.
	MessageEdited MessageKind = "edited"
	// MessageRequest is what the user asked an agent (stage 10).
	MessageRequest MessageKind = "request"
)

// ValidMessageKind reports whether k is one of the kinds.
func ValidMessageKind(k MessageKind) bool {
	switch k {
	case MessageSay, MessageDiscarded, MessageAccepted, MessageEdited, MessageRequest:
		return true
	}
	return false
}

// The conversation's limits (design.md 7.3).
const (
	// MaxMessageBytes is the most a message may be.
	MaxMessageBytes = MaxCommentBytes
	// MaxMessagesPerChange is the most messages a change keeps: past it, the oldest said by
	// an agent goes (the user's and the requests stay); when there is none, it is refused.
	MaxMessagesPerChange = 2000
)

var (
	tTooManyMessages = i18n.New("会話が多すぎます (1 つの変更に 2,000 件まで)", "too many messages (at most 2,000 a change)")

	// ErrTooManyMessages is a message past MaxMessagesPerChange that no old one makes room for.
	ErrTooManyMessages = i18n.Errorf(tTooManyMessages)
	tNoMessage         = i18n.New("その id の発言がありません", "no message of that id")
	// ErrNoMessage is a message id (list_messages' after) the change has none of.
	ErrNoMessage = i18n.Errorf(tNoMessage)
	tMessageKind = i18n.New("会話の種類が違います", "not a kind of message")
	// ErrMessageKind is a message of no known kind.
	ErrMessageKind = i18n.Errorf(tMessageKind)
)

// Message is one message of the conversation of a change.
type Message struct {
	ID       string
	ChangeID ChangeID
	Author   actor.Actor
	Kind     MessageKind
	Body     string
	// Path and Line are the line of the diff it points at ("" and 0 for none).
	Path string
	Line int
	// Left: the line is of the file before the change (a line deleted), as its thread's is.
	// Not kept with the message: the use cases put it from the thread (OnSideOf), so that a
	// question on old line 9 does not read as one on new line 9.
	Left bool
	// ThreadID is the thread it is about ("" for none). Not a foreign key: a message
	// stays when its thread is removed.
	ThreadID ThreadID
	// RequestID is the request it is about ("" for none). Not a foreign key either: a
	// message stays when its request goes.
	RequestID string
	// ProposalKind and ProposalVersion are, of a proposal's record (discarded, accepted,
	// edited), which proposal it was and its version ("" and 0: none, or a record before
	// they were kept, read as a reply draft's; openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 3 章).
	ProposalKind    ProposalKind
	ProposalVersion int
	CreatedAt       time.Time
}

// NewMessage is a message by `by` (who must be a user or an agent) with a body checked as a
// comment's (1 to 64 KiB of UTF-8, not only white space). yugao's own (actor.UserAuto) is
// the record of its request only.
func NewMessage(id string, c ChangeID, by actor.Actor, kind MessageKind, body string, now time.Time) (Message, error) {
	auto := by == actor.UserAuto && kind == MessageRequest
	if !by.IsUser() && !by.IsAgent() && !auto {
		return Message{}, actor.ErrUnknownActor
	}
	if !ValidMessageKind(kind) {
		return Message{}, ErrMessageKind
	}
	if err := ValidateCommentBody(body); err != nil {
		return Message{}, err
	}
	return Message{ID: id, ChangeID: c, Author: by, Kind: kind, Body: body, CreatedAt: now}, nil
}

// OnSideOf puts in m which side of the diff its line is of: its thread th's.
func (m *Message) OnSideOf(th Thread) {
	m.Left = m.Line > 0 && m.ThreadID == th.ID && th.Anchor != nil && th.Anchor.Side == anchor.Left
}

// Removable reports whether m may go to make room for a new message: said by an agent.
func (m Message) Removable() bool {
	return m.Kind == MessageSay && !m.Author.IsUser() && m.Author != actor.UserAuto
}
