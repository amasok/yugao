package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// WithdrawSuggestion is an agent's suggestion to withdraw a line draft the user accepted
// (#318, openspec/changes/archive/2026-12-24-withdraw-accepted), with the draft, as the
// agent tab and the screen to send show it. The TUI's only: it has no JSON, and no agent is
// given one (they read ReplyDraft.WithdrawSuggested).
type WithdrawSuggestion struct {
	ID        string // the reply's id
	ThreadID  string
	Body      termsafe.Text
	WrittenBy termsafe.Text
	Version   int
	// Memo: the user set the draft aside, not in what to send.
	Memo bool
	// Reason is the agent's own word, not checked by yugao.
	Reason      termsafe.Text
	SuggestedBy termsafe.Text
	Request     string // the request it was suggested in
	// Head and SuggestedHead are the change's heads when it was written and suggested, and
	// Moved is set when the change's is another since.
	Head, SuggestedHead string
	Moved               bool
	At                  time.Time // when it was suggested
}

// FromSuggestion shows s, which stands on draft r of change c.
func FromSuggestion(s review.WithdrawSuggestion, r review.GHReply, c review.Change) WithdrawSuggestion {
	return WithdrawSuggestion{ID: s.ReplyID, ThreadID: string(s.ThreadID), Body: termsafe.TextOf(r.Body),
		WrittenBy: termsafe.TextOf(string(r.WrittenBy)), Version: s.Version, Memo: r.Memo, Reason: termsafe.TextOf(s.Reason),
		SuggestedBy: termsafe.TextOf(string(s.SuggestedBy)), Request: s.Request, Head: r.HeadOID, SuggestedHead: s.Head,
		Moved: s.Head != c.HeadOID, At: s.At.UTC()}
}

// Seen is s as shown, for the user's answer to be of it.
func (s WithdrawSuggestion) Seen() review.SuggestionSeen {
	return review.SuggestionSeen{ReplyID: s.ID, Version: s.Version, Reason: s.Reason.String(), At: s.At}
}

// SuggestionsSeen are the suggestions the screen's line comments show, and picked how many of
// them are on those selected.
func (p ReviewPreview) SuggestionsSeen() (seen []review.SuggestionSeen, picked int) {
	for _, l := range p.Lines {
		if l.Suggested == nil {
			continue
		}
		seen = append(seen, l.Suggested.Seen())
		if l.Selected {
			picked++
		}
	}
	return seen, picked
}
