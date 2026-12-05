package ghsync

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The viewer's pending review (openspec/changes/review-others design-pending.md 2・3 章):
// found or made by pending_review, read again before each operation stacked on it, and its
// body written by review_body. The id the store keeps is never used: what is stacked goes
// to the pending review GitHub gives now.

const msgPendingNotThisPR = "GitHub の下書きのレビューの PR が承認したものと違います"

// readPending reads the viewer's pending review of the pull request of payload p. rep is
// the report to give when the reading failed, or when the pull request is not p's.
func (s *Sender) readPending(ctx context.Context, gh *github.Client, p *outbox.RespondPayload) (github.PendingRead, *outbox.Report) {
	got, err := gh.ReadPending(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: clip("GitHub の下書きのレビューを読めませんでした: " + err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return got, &r
	}
	s.saw(got.Date)
	if !got.Found || got.PullRequestID != p.PRNodeID {
		return got, &outbox.Report{Outcome: outbox.Moved, Message: msgPendingNotThisPR}
	}
	return got, nil
}

// lookPending is the look of review body o: the pull request, the viewer's pending review,
// and the bodies of the viewer's submitted reviews (design.md 3.3).
func (s *Sender) lookPending(ctx context.Context, gh *github.Client, o outbox.Op) outbox.Seen {
	p := o.Respond
	got, err := gh.ReadPending(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: clip("GitHub の下書きのレビューを読めませんでした: " + err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.Seen{Failed: &r}
	}
	s.saw(got.Date)
	out := outbox.Seen{Found: got.Found, PullRequestID: got.PullRequestID, Open: got.State == "OPEN" && !got.Locked,
		CanReply: true, At: got.Date}
	if got.Pending != nil {
		out.Pending = &outbox.PendingReview{ID: got.Pending.ID, Body: got.Pending.Body, CommitID: got.Pending.CommitOID,
			Comments: got.Pending.Comments}
	}
	for _, c := range got.Submitted {
		out.Comments = append(out.Comments, outbox.Posted{NodeID: c.ID, URL: review.CheckCommentURL(c.URL, p.Owner, p.Name, p.Number),
			AuthorID: c.AuthorID, Body: c.Body, CreatedAt: c.CreatedAt})
	}
	return out
}

// EnsurePending finds the viewer's pending review of the pull request of pending_review o,
// or makes one on the approved head (the push before it, if any, made it GitHub's): done,
// with its id. GitHub refusing it as one there already is read again.
func (s *Sender) EnsurePending(ctx context.Context, o outbox.Op) outbox.Report {
	p := o.Respond
	if p == nil || o.Kind != outbox.KindPendingReview || !p.IsPending() {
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
	p := o.Respond
	if p == nil || o.Kind != outbox.KindReviewBody || !p.IsPending() {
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
