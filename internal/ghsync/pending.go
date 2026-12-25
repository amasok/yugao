package ghsync

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// The viewer's pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 2・3 章):
// found or made by pending_review, read again before each operation stacked on it, and its
// body written by review_body. The id the store keeps is never used: what is stacked goes
// to the pending review GitHub gives now. An approval to respond and an approval to review
// (design-review.md 3.1) both stack on it.

// prRef is what an operation stacked on the pending review is sent to, from its payload.
type prRef struct {
	Owner, Name string
	Number      int
	PRNodeID    string
	HeadOID     string // the head a pending review is made on
	Body        string
	Pending     bool // the approval stacks on the pending review
}

// refOf is o's prRef (false: o has no payload of an approval to respond or to review).
func refOf(o outbox.Op) (prRef, bool) {
	switch {
	case o.Respond != nil:
		p := o.Respond
		head := p.HeadOID
		if !p.Push {
			// The push may have been left out (#419): the local head is then one GitHub does
			// not have.
			head = p.GitHubOID
		}
		return prRef{Owner: p.Owner, Name: p.Name, Number: p.Number, PRNodeID: p.PRNodeID, HeadOID: head, Body: p.Body,
			Pending: p.IsPending()}, true
	case o.Review != nil:
		p := o.Review
		return prRef{Owner: p.Owner, Name: p.Name, Number: p.Number, PRNodeID: p.PRNodeID, HeadOID: p.HeadOID, Body: p.Body,
			Pending: p.IsPending()}, true
	}
	return prRef{}, false
}

// readFailed is a reading of the pending review that failed, as a report.
func (s *Sender) readFailed(err error) outbox.Report {
	s.forget(err)
	r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPendingUnreadable, err.Error())}
	if github.DeliveryOf(err) == github.NotReached {
		r.Outcome = outbox.NotSent
	}
	return r
}

// readPending reads the viewer's pending review of the pull request of p. rep is the report
// to give when the reading failed, or when the pull request is not p's.
func (s *Sender) readPending(ctx context.Context, gh *github.Client, p prRef) (github.PendingRead, *outbox.Report) {
	got, err := gh.ReadPending(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		r := s.readFailed(err)
		return got, &r
	}
	s.saw(got.Date)
	if !got.Found || got.PullRequestID != p.PRNodeID {
		return got, &outbox.Report{Outcome: outbox.Moved, Message: say(tPendingNotThisPR)}
	}
	return got, nil
}

// seenOf is a reading of the pull request as a look's Seen: the viewer's pending review and
// head, and comments (the viewer's submitted reviews, or the comments a look searches).
func seenOf(got github.PendingRead, comments []github.PostedComment, p prRef) outbox.Seen {
	out := outbox.Seen{Found: got.Found, PullRequestID: got.PullRequestID, Open: got.State == "OPEN" && !got.Locked,
		CanReply: true, At: got.Date, HeadOID: got.HeadOID, BaseBranch: got.BaseBranch}
	if got.Pending != nil {
		out.Pending = &outbox.PendingReview{ID: got.Pending.ID, Body: got.Pending.Body, CommitID: got.Pending.CommitOID,
			Comments: got.Pending.Comments}
	}
	for _, c := range comments {
		out.Comments = append(out.Comments, outbox.Posted{NodeID: c.ID, URL: review.CheckCommentURL(c.URL, p.Owner, p.Name, p.Number),
			AuthorID: c.AuthorID, Body: c.Body, CreatedAt: c.CreatedAt, State: c.State})
	}
	return out
}

// lookPending is the look of review body (or submitted review) o: the pull request, the
// viewer's pending review, and the bodies of the viewer's submitted reviews (design.md 3.3).
func (s *Sender) lookPending(ctx context.Context, gh *github.Client, o outbox.Op) outbox.Seen {
	p, _ := refOf(o)
	got, err := gh.ReadPending(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		r := s.readFailed(err)
		return outbox.Seen{Failed: &r}
	}
	s.saw(got.Date)
	return seenOf(got, got.Submitted, p)
}

// EnsurePending finds the viewer's pending review of the pull request of pending_review o,
// or makes one on the approved head (the push before it made it GitHub's; without a push,
// GitHub's when approved): done, with its id. GitHub refusing it as one there already is
// read again. body is the review body of the same approval to put on the review it makes
// (nil: none): GitHub lets a body be put on a pending review only as it is made, so the
// review_body after it finds the body by its marker. A pending review there already is used
// as it is (its body is not touched).
func (s *Sender) EnsurePending(ctx context.Context, v outbox.Verified, vbody *outbox.Verified) outbox.Report {
	o := v.Op()
	p, ok := refOf(o)
	if !ok || o.Kind != outbox.KindPendingReview || !p.Pending {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoPending)}
	}
	text := ""
	if vbody != nil {
		body := vbody.Op()
		b, ok := refOf(body)
		if !ok || body.Kind != outbox.KindReviewBody || body.ApprovalID != o.ApprovalID || !b.Pending ||
			b.PRNodeID != p.PRNodeID || b.Body == "" || body.Marker == "" {
			return outbox.Report{Outcome: outbox.Refused, Message: say(tNoPendingBody)}
		}
		text = outbox.WithMarker(b.Body, body.Marker)
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	got, rep := s.readPending(ctx, gh, p)
	if rep != nil {
		return *rep
	}
	if got.Pending != nil {
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: got.Pending.ID, At: got.Date.UTC()}, Found: true}
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	id, date, err := gh.AddPendingReview(ctx, p.PRNodeID, p.HeadOID, text)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		if github.IsPendingExists(err) {
			// Made meanwhile (in the browser, say): the one there is used.
			again, rep := s.readPending(ctx, gh, p)
			if rep == nil && again.Pending != nil {
				return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: again.Pending.ID, At: again.Date.UTC()}, Found: true}
			}
		}
		return writeReport(err)
	}
	s.saw(date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: id, At: date.UTC()}}
}

// ReviewBody is review body o, which writes nothing: GitHub refuses to put a body on a
// pending review made without one, so the body goes only with the pending review
// EnsurePending makes. It reads the viewer's pending review as GitHub has it now: done when
// its body ends with o's marker, else held (the review is gone, has no body, or has
// another).
func (s *Sender) ReviewBody(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p, ok := refOf(o)
	if !ok || o.Kind != outbox.KindReviewBody || !p.Pending {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoPendingBody)}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	got, rep := s.readPending(ctx, gh, p)
	switch {
	case rep != nil:
		return *rep
	case got.Pending == nil:
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
	}
	if tok, ok := outbox.MarkerAtEnd(got.Pending.Body); ok && tok == o.Marker {
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: got.Pending.ID, At: got.Date.UTC()}, Found: true}
	}
	if strings.TrimSpace(got.Pending.Body) != "" {
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingBody.In(i18n.Default())}
	}
	return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingNoBody.In(i18n.Default())}
}
