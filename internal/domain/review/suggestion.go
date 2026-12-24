package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// An agent's suggestion to withdraw a line draft of its own that the user accepted and did
// not send yet (#318, openspec/changes/archive/2026-12-24-withdraw-accepted design.md,
// ADR 0122): the draft stays as it is, in what to send, and the user (alone) withdraws or
// keeps it. An agent calls the same as for a proposal waiting (withdraw.go); which of the
// two it is, the draft as read in the writing transaction decides (Withdrawal.Suggests).

// SuggestionDecision is what the user decided on a suggestion ("": nothing yet).
type SuggestionDecision string

const (
	SuggestionKept  SuggestionDecision = "kept"  // the draft stays, never suggested again
	SuggestionTaken SuggestionDecision = "taken" // the draft was withdrawn as suggested
)

// WithdrawSuggestion is a row of withdraw_suggestions: why an agent suggests withdrawing the
// accepted draft ReplyID of Version, in which request, at which head and when.
type WithdrawSuggestion struct {
	ReplyID     string
	ChangeID    ChangeID
	ThreadID    ThreadID
	Version     int
	Reason      string // the agent's own word, not checked by yugao
	SuggestedBy actor.Actor
	Request     string
	Head        string // the change's head when it was suggested
	At          time.Time
	// Decided is set once the user answered (or the row says so in any way: such a row is
	// never one to answer).
	Decided bool
}

// Valid reports whether s is of a suggestion's form (a row read back may not be: it can be
// written from the sandbox).
func (s WithdrawSuggestion) Valid() bool {
	return ValidID(PrefixReply, s.ReplyID) && s.SuggestedBy.IsAgent() && s.Version >= 1 && ValidOID(s.Head) &&
		ValidID(PrefixRequest, s.Request) && !s.At.IsZero() && ValidateWithdrawReason(s.Reason) == nil
}

// SuggestionSeen is a suggestion as a screen showed it: what the user's answer is of.
type SuggestionSeen struct {
	ReplyID string
	Version int
	Reason  string
	At      time.Time
}

// Seen is s as a screen that shows it answers it.
func (s WithdrawSuggestion) Seen() SuggestionSeen {
	return SuggestionSeen{ReplyID: s.ReplyID, Version: s.Version, Reason: s.Reason, At: s.At}
}

// Same reports whether the suggestion seen is s, all of what was shown of it.
func (s WithdrawSuggestion) Same(seen SuggestionSeen) bool {
	return s.ReplyID == seen.ReplyID && s.Version == seen.Version && s.Reason == seen.Reason && s.At.Equal(seen.At)
}

// Withdrawn is draft r, tied to request replyRequest, as withdrawn by the user now as s
// suggests: the agent's reason, request and head are kept.
func (s WithdrawSuggestion) Withdrawn(r GHReply, replyRequest string, now time.Time) WithdrawnDraft {
	return WithdrawnDraft{ReplyID: r.ID, ChangeID: r.ChangeID, ThreadID: r.ThreadID, Body: r.Body, WrittenBy: r.WrittenBy,
		Version: max(r.Version, 1), HeadOID: r.HeadOID, RequestID: replyRequest, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Reason: s.Reason, WithdrawnBy: s.SuggestedBy, Request: s.Request, Head: s.Head, WithdrawnAt: now, ByUser: true}
}

// SuggestionStands reports whether s is a suggestion to show and to answer on draft r of
// thread t of change c: the one rule every reading goes through (design.md 3.2). The row
// is not trusted: it is of its form, not answered, and of r as it is now, an accepted draft
// still the suggesting agent's own text. hasWithdrawn is whether withdrawn_drafts has a row
// of r, of any form; r must also make one, so that one bad row does not refuse them all.
func SuggestionStands(s WithdrawSuggestion, r GHReply, t Thread, c Change, hasWithdrawn bool) bool {
	return s.Valid() && !s.Decided && !hasWithdrawn && r.acceptedOfAgent() && r.WrittenBy == s.SuggestedBy &&
		s.ReplyID == r.ID && s.Version == max(r.Version, 1) && s.ChangeID == r.ChangeID && s.ThreadID == r.ThreadID &&
		t.ID == r.ThreadID && t.State != ThreadResolved && t.IsLineDraftThread(c) &&
		ValidateReplyBody(r.Body) == nil && s.Withdrawn(r, "", s.At).Valid()
}

// acceptedOfAgent reports whether r is a draft not sent, the agent's text as it is, that the
// user took (put in what to send, or aside as a memo).
func (r GHReply) acceptedOfAgent() bool {
	return r.State == ReplyDraft && r.WrittenBy.IsAgent() && !r.IsProposal()
}

var (
	tSuggested = i18n.New("この案には、もう取り下げを提案しています", "withdrawing this draft is suggested already")
	tKept      = i18n.New("ユーザーが残すと決めた案です", "the user decided to keep this draft")
	tMoved     = i18n.New("提案か下書きが変わったので、何も取り下げていません",
		"the suggestions or the drafts changed: nothing was withdrawn")
	tSuggestResolved = i18n.New("解決済みのスレッドの案は取り下げられません", "the thread is resolved: its draft cannot be withdrawn")

	// ErrSuggested is a draft suggested once already, ErrSuggestionKept one the user decided
	// to keep (condition 10).
	ErrSuggested      = i18n.Errorf(tSuggested)
	ErrSuggestionKept = i18n.Errorf(tKept)
	// ErrSuggestResolved is an accepted draft on a resolved thread.
	ErrSuggestResolved = i18n.Errorf(tSuggestResolved)
	// ErrSuggestionMoved is the user's answer to a suggestion that is no longer as shown.
	ErrSuggestionMoved = i18n.Errorf(tMoved)
)

// Suggests reports whether withdrawing w's draft is only suggested to the user: an agent's
// text the user accepted.
func (w Withdrawal) Suggests() bool { return w.Reply != nil && w.Reply.acceptedOfAgent() }

// CheckSuggestable is nil when the agent w.By may suggest withdrawing the accepted draft
// w.Reply: the conditions of design.md 2 章, in their order. Unlike CheckWithdrawable's, no
// time is compared: accepting writes the draft's, and nothing the user has not read goes.
func CheckSuggestable(w Withdrawal) error {
	if err := w.checkPlace(); err != nil {
		return err
	}
	if w.Thread.State == ThreadResolved {
		return ErrSuggestResolved
	}
	if w.Reply == nil || w.Reply.State != ReplyDraft {
		return ErrWithdrawNone
	}
	if !w.Suggests() {
		return ErrWithdrawPicked
	}
	if err := w.checkWritten(); err != nil {
		return err
	}
	switch {
	case w.ReplyRequest == w.Request.ID:
		return ErrWithdrawSameRequest
	case w.HasWithdrawn:
		return ErrWithdrawRestored
	case w.Kept:
		return ErrSuggestionKept
	case w.Suggested:
		return ErrSuggested
	}
	return nil
}

// NewSuggestion is the suggestion to withdraw w's draft for reason, now (CheckSuggestable
// passed).
func NewSuggestion(w Withdrawal, reason string, now time.Time) WithdrawSuggestion {
	r := w.Reply
	return WithdrawSuggestion{ReplyID: r.ID, ChangeID: r.ChangeID, ThreadID: r.ThreadID, Version: max(r.Version, 1), Reason: reason,
		SuggestedBy: w.By, Request: w.Request.ID, Head: w.Change.HeadOID, At: now}
}
