package ghsync

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The viewer's pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 2・3 章):
// found or made by pending_review, read again before each operation stacked on it, and its
// body written by review_body. The id the store keeps is never used: what is stacked goes
// to the pending review GitHub gives now. An approval to respond and an approval to review
// (design-review.md 3.1) both stack on it.

const msgPendingNotThisPR = "GitHub の下書きのレビューの PR が承認したものと違います"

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
		return prRef{Owner: p.Owner, Name: p.Name, Number: p.Number, PRNodeID: p.PRNodeID, HeadOID: p.HeadOID, Body: p.Body,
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
	r := outbox.Report{Outcome: outbox.Retryable, Message: clip("GitHub の下書きのレビューを読めませんでした: " + err.Error())}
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
		return got, &outbox.Report{Outcome: outbox.Moved, Message: msgPendingNotThisPR}
	}
	return got, nil
}

// seenOf is a reading of the pull request as a look's Seen: the viewer's pending review and
// head, and comments (the viewer's submitted reviews, or the comments a look searches).
func seenOf(got github.PendingRead, comments []github.PostedComment, p prRef) outbox.Seen {
	out := outbox.Seen{Found: got.Found, PullRequestID: got.PullRequestID, Open: got.State == "OPEN" && !got.Locked,
		CanReply: true, At: got.Date, HeadOID: got.HeadOID}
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
// or makes one on the approved head (the push before it, if any, made it GitHub's): done,
// with its id. GitHub refusing it as one there already is read again.
func (s *Sender) EnsurePending(ctx context.Context, o outbox.Op) outbox.Report {
	p, ok := refOf(o)
	if !ok || o.Kind != outbox.KindPendingReview || !p.Pending {
		return outbox.Report{Outcome: outbox.Refused, Message: "下書きのレビューの中身がありません"}
	}
	gh, err := s.gh(ctx)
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
	id, date, err := gh.AddPendingReview(ctx, p.PRNodeID, p.HeadOID)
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

// ReviewBody puts the body of review body o, with its marker, on the viewer's pending
// review as GitHub has it now: only when its body is still empty (the look before said
// so; read again here, right before it is written).
func (s *Sender) ReviewBody(ctx context.Context, o outbox.Op) outbox.Report {
	p, ok := refOf(o)
	if !ok || o.Kind != outbox.KindReviewBody || !p.Pending {
		return outbox.Report{Outcome: outbox.Refused, Message: "下書きのレビューの本文の中身がありません"}
	}
	gh, err := s.gh(ctx)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	got, rep := s.readPending(ctx, gh, p)
	switch {
	case rep != nil:
		return *rep
	case got.Pending == nil:
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone}
	case strings.TrimSpace(got.Pending.Body) != "":
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingBody}
	}
	date, err := gh.UpdateReviewBody(ctx, got.Pending.ID, outbox.WithMarker(p.Body, o.Marker))
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: got.Pending.ID, At: date.UTC()}}
}
