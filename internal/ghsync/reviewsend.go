package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// The review of another person's pull request (openspec/changes/archive/2026-12-06-review-others design-review.md
// 3 章): the look before each operation (the pull request, its head, the viewer's pending
// review and the viewer's reviews or line comments, design.md 3.3), the review made and
// submitted at once, and a line comment added to the pending review. What is sent is the
// operation's payload, whose signature the use case checked.

// LookReview reads what an operation of an approval to review is looked for in: for a line
// comment, the viewer's comments of the pull request's review threads and pending review;
// else the viewer's reviews. The pull request, its head and the pending review always.
func (s *Sender) LookReview(ctx context.Context, o outbox.Op) outbox.Seen {
	p, ok := refOf(o)
	if !ok || o.Review == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: "レビューの中身がありません"}
		return outbox.Seen{Failed: &r}
	}
	gh, err := s.gh(ctx)
	if err != nil {
		r := clientReport(err)
		return outbox.Seen{Failed: &r}
	}
	if o.Kind != outbox.KindReviewThread {
		return s.lookPending(ctx, gh, o)
	}
	got, err := gh.ReadThreadMarks(ctx, p.Owner, p.Name, p.Number)
	if err != nil {
		r := s.readFailed(err)
		return outbox.Seen{Failed: &r}
	}
	s.saw(got.Date)
	return seenOf(got.PendingRead, got.Comments, p)
}

func draftThread(l outbox.ReviewLine, token string) github.DraftThread {
	start := l.StartLine
	if start == l.Line {
		start = 0
	}
	return github.DraftThread{Path: l.Path, Side: l.Side, StartLine: start, Line: l.Line, Body: outbox.WithMarker(l.Body, token)}
}

// SubmitReview makes and submits submit_review o's review at once on the approved head: its
// event, its body and its line comments, each with o's marker at its end.
func (s *Sender) SubmitReview(ctx context.Context, o outbox.Op) outbox.Report {
	p := o.Review
	if p == nil || o.Kind != outbox.KindSubmitReview || p.IsPending() || !outbox.ValidEvent(p.Event) {
		return outbox.Report{Outcome: outbox.Refused, Message: "レビューの中身がありません"}
	}
	gh, err := s.gh(ctx)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	threads := make([]github.DraftThread, 0, len(p.Lines))
	for _, l := range p.Lines {
		threads = append(threads, draftThread(l, o.Marker))
	}
	made, err := gh.SubmitReview(ctx, p.PRNodeID, p.HeadOID, p.Event, outbox.WithMarker(p.Body, o.Marker), threads)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(made.Date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: made.ID,
		URL: review.CheckCommentURL(made.URL, p.Owner, p.Name, p.Number), At: made.Date.UTC()}}
}

// msgPendingOld is why a line comment is held when the pending review is of another commit
// (design-review.md 3.3: addPullRequestReviewThread reads its place on the review's commit).
const msgPendingOld = "GitHub の下書きのレビューが承認した head のものではありません。GitHub で Submit か削除をしてから、もう一度 S で"

// AddReviewThread adds review_thread o's line comment, with its marker, to the viewer's
// pending review as GitHub has it now: only when it is of the approved head.
func (s *Sender) AddReviewThread(ctx context.Context, o outbox.Op) outbox.Report {
	p := o.Review
	if p == nil || o.Kind != outbox.KindReviewThread || !p.IsPending() || p.Line == nil {
		return outbox.Report{Outcome: outbox.Refused, Message: "行のコメントの中身がありません"}
	}
	ref, _ := refOf(o)
	gh, err := s.gh(ctx)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	got, rep := s.readPending(ctx, gh, ref)
	switch {
	case rep != nil:
		return *rep
	case got.Pending == nil:
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
	case got.Pending.CommitOID != p.HeadOID:
		return outbox.Report{Outcome: outbox.Moved, Message: msgPendingOld}
	}
	made, err := gh.AddReviewThread(ctx, got.Pending.ID, draftThread(*p.Line, o.Marker))
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(made.Date)
	at := made.CreatedAt
	if at.IsZero() {
		at = made.Date
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: made.ID,
		URL: review.CheckCommentURL(made.URL, p.Owner, p.Name, p.Number), At: at.UTC()}}
}
