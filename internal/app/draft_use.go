package app

import "github.com/amasok/yugao/internal/i18n"

// DraftGiven is which inputs of a draft an agent gave (the MCP tool draft_reply, yugao thread
// draft-reply). What counts as given (a text left empty, a flag set to 0) is the entry's.
type DraftGiven struct {
	Thread, Body, Plan bool
	Place              bool // a line of the diff: a path, a line, a start line or a side
	Rewrite            bool // a new title, a new body or their base
	Discard            bool
	Reason, Request    bool
}

// DraftUse is the one thing the inputs of a draft ask for.
type DraftUse int

const (
	DraftUseNone     DraftUse = iota // refused
	DraftUseReply                    // a reply and a plan, or one of them (DraftReplyFor)
	DraftUsePlace                    // a line comment (DraftReplyAt)
	DraftUseRewrite                  // a rewrite of the title and body (DraftRewrite)
	DraftUseWithdraw                 // the draft taken back (WithdrawDraft)
)

// DraftRefusal is why the inputs of a draft are no use; the entries say it with the names
// of their own inputs.
type DraftRefusal int

const (
	DraftTaken          DraftRefusal = iota // not refused
	DraftReasonAlone                        // a reason without discard
	DraftDiscardAlone                       // discard with what writes a draft
	DraftDiscardNeeds                       // discard without the thread, the reason or the request
	DraftRewriteAlone                       // a rewrite with a body or a place
	DraftThreadAndPlace                     // a thread and a place
	DraftPlanAndPlace                       // a plan and a place: a plan is a thread's
)

var tDraftRefused = i18n.New("渡したものの組み合わせでは、下書きを作れません", "no draft can be made of the inputs given together")

// ErrDraftRefused is the refusal in the words of no entry: what an entry says to a
// DraftRefusal its own words do not have, so that it is refused all the same.
var ErrDraftRefused = i18n.Errorf(tDraftRefused)

// DraftUseOf is the use g asks for, or why it is none: the first of the refusals, in their
// order. But for discard, what is missing is not looked at: the use cases refuse it.
func DraftUseOf(g DraftGiven) (DraftUse, DraftRefusal) {
	switch {
	case g.Reason && !g.Discard:
		return DraftUseNone, DraftReasonAlone
	case g.Discard && (g.Body || g.Plan || g.Place || g.Rewrite):
		return DraftUseNone, DraftDiscardAlone
	case g.Discard && !(g.Thread && g.Reason && g.Request):
		return DraftUseNone, DraftDiscardNeeds
	case g.Discard:
		return DraftUseWithdraw, DraftTaken
	case g.Rewrite && (g.Body || g.Place):
		return DraftUseNone, DraftRewriteAlone
	case g.Rewrite:
		return DraftUseRewrite, DraftTaken
	case g.Place && g.Thread:
		return DraftUseNone, DraftThreadAndPlace
	case g.Place && g.Plan:
		return DraftUseNone, DraftPlanAndPlace
	case g.Place:
		return DraftUsePlace, DraftTaken
	}
	return DraftUseReply, DraftTaken
}
