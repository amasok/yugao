package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The line drafts an agent withdrew (#316, openspec/changes/archive/2026-12-24-withdraw-proposals).

// WithdrawnDraft is a draft an agent withdrew and the user did not put back, as the agent
// tab shows it. The TUI's only: it has no JSON, and no agent is given one.
type WithdrawnDraft struct {
	ID        string // the reply's id: what RestoreDraft puts back
	ThreadID  string
	Body      termsafe.Text
	WrittenBy termsafe.Text
	Version   int
	// Reason is the agent's own word, not checked by yugao.
	Reason      termsafe.Text
	WithdrawnBy termsafe.Text
	Request     string // the request it was withdrawn in
	// Head and WithdrawnHead are the change's heads when it was written and withdrawn.
	Head, WithdrawnHead string
	At                  time.Time // when it was withdrawn
	// ByUser: the user withdrew it, as WithdrawnBy suggested (#318).
	ByUser bool
}

// WithdrawnDrafts are a change's, the newest first, and how many there are in all.
type WithdrawnDrafts struct {
	Drafts []WithdrawnDraft
	Total  int
}

// FromWithdrawn shows ws, of total.
func FromWithdrawn(ws []review.WithdrawnDraft, total int) WithdrawnDrafts {
	out := WithdrawnDrafts{Total: total}
	for _, w := range ws {
		out.Drafts = append(out.Drafts, WithdrawnDraft{ID: w.ReplyID, ThreadID: string(w.ThreadID), Body: termsafe.TextOf(w.Body),
			WrittenBy: termsafe.TextOf(string(w.WrittenBy)), Version: w.Version, Reason: termsafe.TextOf(w.Reason),
			WithdrawnBy: termsafe.TextOf(string(w.WithdrawnBy)), Request: w.Request, Head: w.HeadOID, WithdrawnHead: w.Head,
			At: w.WithdrawnAt.UTC(), ByUser: w.ByUser})
	}
	return out
}

// OldDraft is where a proposal of the agent's written at an earlier head is, which it may
// withdraw in the review it took (take_request's old_drafts). Accepted: the user accepted it,
// and withdrawing it is only suggested to them (#318).
type OldDraft struct {
	Thread   string        `json:"thread"`
	Path     termsafe.Text `json:"path"`
	Side     string        `json:"side"`
	Line     int           `json:"line"`
	Accepted bool          `json:"accepted,omitempty"`
}

// OldDraftOf is the place of line thread th: where it is now, or was when it is outdated.
func OldDraftOf(th review.Thread) OldDraft {
	out := OldDraft{Thread: string(th.ID)}
	if a := th.Anchor; a != nil {
		out.Path, out.Side, out.Line = termsafe.PathText(a.Path), string(a.Side), a.Line
		if c := th.Current; c != nil && !th.Outdated {
			out.Path, out.Line = termsafe.PathText(c.Path), c.Line
		}
	}
	return out
}

// OldDraftsHint tells viewer what to do with its old drafts, in the words of its entry point.
func OldDraftsHint(l i18n.Lang, viewer actor.Actor) string {
	if viewer == actor.AgentCLI {
		return tOldDraftsCLI.In(l)
	}
	return tOldDrafts.In(l)
}
