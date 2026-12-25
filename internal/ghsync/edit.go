package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// Rewriting a pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 6 章):
// the read again before a rewrite is sent, and the rewrite. GitHub's title and body are
// compared here with the payload (NormalizeNL'd) and only what came of it is handed out, so
// that the raw text is never shown without termsafe. Whether to send app.Publish decides;
// what is sent is the operation's payload, whose signature the use case checked.

// editOf is o's rewrite (nil when o is not one).
func editOf(o outbox.Op) *outbox.EditPayload {
	if o.Kind != outbox.KindUpdatePR || o.ApprovalKind != outbox.ApprovalEdit {
		return nil
	}
	return o.Edit
}

// fieldSeen is GitHub's field s compared with a payload's before and after.
func fieldSeen(set bool, s, before, after string) outbox.FieldSeen {
	if !set {
		return outbox.FieldSeen{}
	}
	n := review.NormalizeNL(s)
	return outbox.FieldSeen{IsBefore: n == before, IsAfter: n == after}
}

// PullRequestText reads again the pull request of rewrite o: its node id, state, and
// whether its title and body are the approved before or after.
func (s *Sender) PullRequestText(ctx context.Context, v outbox.Verified) outbox.EditSeen {
	p := editOf(v.Op())
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: say(tNoEdit)}
		return outbox.EditSeen{Failed: &r}
	}
	gh, err := s.ghAs(ctx, v.Op().Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.EditSeen{Failed: &r}
	}
	got, err := gh.PullRequestText(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPRUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.EditSeen{Failed: &r}
	}
	s.saw(got.Date)
	return outbox.EditSeen{Found: got.Found, NodeID: got.ID, State: got.State, BaseBranch: got.BaseBranch,
		Title: fieldSeen(p.SetTitle, got.Title, p.BeforeTitle, p.AfterTitle),
		Body:  fieldSeen(p.SetBody, got.Body, p.BeforeBody, p.AfterBody), At: got.Date.UTC()}
}

// UpdatePullRequest sends rewrite o: only the fields it changes, to its pull request. An
// answer whose title and body are not the after is done all the same, with a warning only
// (sent again, it would be a back-and-forth): its text is not kept in the result.
func (s *Sender) UpdatePullRequest(ctx context.Context, v outbox.Verified) outbox.Report {
	p := editOf(v.Op())
	if p == nil || (!p.SetTitle && !p.SetBody) {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoEdit)}
	}
	gh, err := s.ghWrite(ctx, v.Op().Viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	var title, body *string
	if p.SetTitle {
		t := p.AfterTitle
		title = &t
	}
	if p.SetBody {
		b := p.AfterBody
		body = &b
	}
	got, err := gh.UpdatePullRequest(ctx, p.PRNodeID, title, body)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(got.Date)
	r := outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: got.Date.UTC()},
		Edited: &outbox.EditedText{Title: got.Title, Body: got.Body}}
	t, b := fieldSeen(p.SetTitle, got.Title, p.BeforeTitle, p.AfterTitle), fieldSeen(p.SetBody, got.Body, p.BeforeBody, p.AfterBody)
	if (p.SetTitle && !t.IsAfter) || (p.SetBody && !b.IsAfter) {
		r.Result.Warning = say(tEditAnswerOther)
	}
	return r
}
