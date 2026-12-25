package ghsync

import (
	"context"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// Responding to a review (openspec/changes/archive/2026-12-04-review-response design.md 6 章): the reads a
// reply, a comment and a resolve look at their target with, and the writes. Which to send,
// and whether what was approved is still what is there, app.Publish decides; what is sent
// is the operation's payload, whose signature the use case checked.

// WithWriteGap sets how long GitHub's writes are kept apart (1 second by default, ADR 0103
// の 6): the tests make it short.
func WithWriteGap(d time.Duration) Option {
	return func(s *Sender) { s.gap = d }
}

// pace waits until the last write is gap ago.
func (s *Sender) pace(ctx context.Context) error {
	s.mu.Lock()
	never, wait := s.wrote.IsZero(), s.gap-time.Since(s.wrote)
	s.mu.Unlock()
	if never || wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Sender) wroteNow() {
	s.mu.Lock()
	s.wrote = time.Now()
	s.mu.Unlock()
}

// respondOf is the payload a reply, a comment or a resolve is sent with: an approval to
// respond's, or a reply or a resolve of an approval to review's (openspec/changes/archive/2026-12-06-review-others
// design-review.md 4.3) as one (nil: neither).
func respondOf(o outbox.Op) *outbox.RespondPayload {
	switch {
	case o.Respond != nil:
		return o.Respond
	case o.Review != nil && o.ApprovalKind == outbox.ApprovalReview && (o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve):
		p := o.Review.AsRespond()
		return &p
	}
	return nil
}

// Look reads the target of reply, comment or resolve o on GitHub: the review thread of its
// payload (or the pull request, for a comment), with its latest comments (design.md 6.5 の 1).
func (s *Sender) Look(ctx context.Context, v outbox.Verified) outbox.Seen {
	o := v.Op()
	p := respondOf(o)
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: say(tNoReply)}
		return outbox.Seen{Failed: &r}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.Seen{Failed: &r}
	}
	if o.Kind == outbox.KindReviewBody {
		return s.lookPending(ctx, gh, o)
	}
	var got github.Recent
	if o.Kind == outbox.KindComment {
		got, err = gh.PRComments(ctx, p.Owner, p.Name, p.Number)
	} else {
		got, err = gh.ThreadComments(ctx, p.ThreadNodeID)
	}
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tThreadUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.Seen{Failed: &r}
	}
	s.saw(got.Date)
	out := outbox.Seen{Found: got.Found, PullRequestID: got.PullRequestID, Open: got.State == "OPEN" && !got.Locked,
		CanReply: got.CanReply && !got.Locked, Resolved: got.Resolved, At: got.Date, StarterID: got.StarterID,
		StarterCommentID: got.StarterCommentID, BaseBranch: got.BaseBranch}
	for _, c := range got.Comments {
		out.Comments = append(out.Comments, outbox.Posted{NodeID: c.ID, URL: review.CheckCommentURL(c.URL, p.Owner, p.Name, p.Number),
			AuthorID: c.AuthorID, Body: c.Body, CreatedAt: c.CreatedAt, State: c.State})
	}
	return out
}

// LookPR reads the pull request of o's payload alone, by its node id: whether it is there,
// open, and the name of its base now (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章).
// The look of the operations that have none of their own (a push, a review request, the
// pending review's making), so that none goes to a pull request whose base moved. The
// pending review's making reads the viewer's pending review with it: one there already
// reached GitHub (EnsurePending only finds it).
func (s *Sender) LookPR(ctx context.Context, v outbox.Verified) outbox.Seen {
	o := v.Op()
	p, ok := refOf(o)
	if !ok {
		r := outbox.Report{Outcome: outbox.Refused, Message: say(tNoReply)}
		return outbox.Seen{Failed: &r}
	}
	if o.Kind == outbox.KindPendingReview {
		gh, err := s.ghAs(ctx, o.Viewer)
		if err != nil {
			r := clientReport(err)
			return outbox.Seen{Failed: &r}
		}
		return s.lookPending(ctx, gh, o)
	}
	return s.lookPull(ctx, o.Viewer, p.PRNodeID)
}

// LookLinked reads pull request prID, the change's signed link, for the review request of
// an approval to publish (RequestPublished), whose payload names no pull request: as
// LookPR.
func (s *Sender) LookLinked(ctx context.Context, v outbox.Verified, prID string) outbox.Seen {
	o := v.Op()
	if o.Request == nil || o.Kind != outbox.KindRequest || !github.ValidNodeID(prID) {
		r := outbox.Report{Outcome: outbox.Refused, Message: say(tNoRequest)}
		return outbox.Seen{Failed: &r}
	}
	return s.lookPull(ctx, o.Viewer, prID)
}

// lookPull reads pull request id as viewer.
func (s *Sender) lookPull(ctx context.Context, viewer outbox.Viewer, id string) outbox.Seen {
	gh, err := s.ghAs(ctx, viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.Seen{Failed: &r}
	}
	got, err := gh.PullRequestState(ctx, id)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPRUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.Seen{Failed: &r}
	}
	s.saw(got.Date)
	return outbox.Seen{Found: got.Found, PullRequestID: got.ID, Open: got.State == "OPEN", CanReply: true, At: got.Date,
		HeadOID: got.HeadOID, BaseBranch: got.BaseBranch}
}

// writeReport is a failure of one of GitHub's writes as an outcome.
func writeReport(err error) outbox.Report {
	switch github.DeliveryOf(err) {
	case github.NotReached:
		return outbox.Report{Outcome: outbox.NotSent, Message: sayf(tNotReachedGH, err.Error())}
	case github.Unknown:
		return outbox.Report{Outcome: outbox.Unsure, Message: say(tUnsure)}
	}
	return outbox.Report{Outcome: outbox.Refused, Message: sayf(tRefusedGH, err.Error())}
}

// Reply sends reply or comment o: its payload's body with its marker at the end, to the
// thread of its payload (or the pull request).
func (s *Sender) Reply(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := respondOf(o)
	if p == nil || (o.Kind != outbox.KindReply && o.Kind != outbox.KindComment) {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoReply)}
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	// A reply stacked on the pending review goes to the viewer's pending review as GitHub
	// has it now, never to an id the store keeps (design-pending.md 2 章).
	reviewID := ""
	if o.Kind == outbox.KindReply && p.Pending {
		ref, _ := refOf(o)
		pr, rep := s.readPending(ctx, gh, ref)
		switch {
		case rep != nil:
			return *rep
		case pr.Pending == nil:
			return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
		}
		reviewID = pr.Pending.ID
	}
	body := outbox.WithMarker(p.Body, o.Marker)
	var made github.PostedComment
	if o.Kind == outbox.KindComment {
		made, err = gh.AddPRComment(ctx, p.PRNodeID, body)
	} else {
		made, err = gh.AddThreadReply(ctx, p.ThreadNodeID, body, reviewID)
	}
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
	// Sent at once while the viewer has a pending review (made in the browser after the
	// approval): GitHub added it to that review. It is stacked, not seen by others.
	stacked := o.Kind == outbox.KindReply && reviewID == "" && made.State == "PENDING"
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: made.ID,
		URL: review.CheckCommentURL(made.URL, p.Owner, p.Name, p.Number), At: at.UTC(), Pending: stacked}}
}

// Resolve resolves the thread of resolve o's payload.
func (s *Sender) Resolve(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := respondOf(o)
	if p == nil || o.Kind != outbox.KindResolve {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoResolve)}
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	date, err := gh.ResolveThread(ctx, p.ThreadNodeID)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		if github.IsAlreadyResolved(err) {
			return outbox.Report{Outcome: outbox.Sent}
		}
		return writeReport(err)
	}
	s.saw(date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: date.UTC()}}
}

// RequestReviews asks the reviewers (users and teams) of request o's payload, of an
// approval to respond, to review again.
func (s *Sender) RequestReviews(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := o.Respond
	if p == nil || o.Kind != outbox.KindRequest || len(p.Reviewers)+len(p.Teams) == 0 {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoRerequest)}
	}
	return s.requestReviews(ctx, p.PRNodeID, o.Viewer, p.Reviewers, p.Teams)
}

// RequestPublished asks the reviewers of request o of an approval to publish (its third
// operation, openspec/changes/archive/2026-12-05-request-reviewers design.md 5.2) to review pull request
// prID: the change's signed link, which the use case checked against the approval.
func (s *Sender) RequestPublished(ctx context.Context, v outbox.Verified, prID string) outbox.Report {
	o := v.Op()
	p := o.Request
	if p == nil || o.Kind != outbox.KindRequest || len(p.Users)+len(p.Teams) == 0 || !github.ValidNodeID(prID) {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoRequest)}
	}
	return s.requestReviews(ctx, prID, o.Viewer, p.Users, p.Teams)
}

func (s *Sender) requestReviews(ctx context.Context, prID string, viewer outbox.Viewer, users []outbox.Reviewer, teams []outbox.TeamReviewer) outbox.Report {
	viewerID := viewer.ID
	gh, err := s.ghWrite(ctx, viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	ids := make([]string, 0, len(users))
	for _, r := range users {
		ids = append(ids, r.ID)
	}
	var tids []string
	for _, t := range teams {
		tids = append(tids, t.ID)
	}
	res, err := gh.RequestReviews(ctx, prID, ids, tids)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(res.At)
	failed, msg, note := dropped(res.Missing, viewerID, users, teams)
	if failed {
		return outbox.Report{Outcome: outbox.Refused, Message: clip(msg), Dropped: true}
	}
	r := outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: res.At.UTC()}}
	if note != "" {
		r.Result.Warning = clip(note)
	}
	return r
}

// dropped says which of the reviewers asked GitHub left out of its answer (the node ids
// missing) and why (docs/github.md の requestReviews). A user missing was dropped without
// an error (not a collaborator of the repository, or the viewer: the pull request's
// author): the request failed, msg says who and why, and names the ones it did ask. A team
// missing is only noted (not checked on the real GitHub: a team's automatic assignment may
// put users in its place): note says which, and is in msg too when the request failed.
func dropped(missing []string, viewerID string, users []outbox.Reviewer, teams []outbox.TeamReviewer) (failed bool, msg, note string) {
	gone := map[string]bool{}
	for _, id := range missing {
		gone[id] = true
	}
	var outsiders, self, lost, asked []string
	for _, u := range users {
		name := "@" + u.Login
		switch {
		case !gone[u.ID]:
			asked = append(asked, name)
		case u.ID == viewerID:
			self = append(self, name)
		default:
			outsiders = append(outsiders, name)
		}
	}
	for _, t := range teams {
		if gone[t.ID] {
			lost = append(lost, "@"+t.Slug)
		} else {
			asked = append(asked, "@"+t.Slug)
		}
	}
	l := i18n.Default()
	sep := tListSep.In(l)
	if len(lost) > 0 {
		note = tLostTeams.N(l, len(lost), strings.Join(lost, sep))
	}
	if len(outsiders)+len(self) == 0 {
		return false, "", note
	}
	switch {
	case len(outsiders) > 0 && len(self) > 0:
		msg = tSentenceSep.F(l, tOutsiders.N(l, len(outsiders), strings.Join(outsiders, sep)), tSelfAsked.F(l, strings.Join(self, sep)))
	case len(outsiders) > 0:
		msg = tOutsiders.N(l, len(outsiders), strings.Join(outsiders, sep))
	default:
		msg = tSelfAsked.F(l, strings.Join(self, sep))
	}
	if len(asked) > 0 {
		msg = tAskedOthers.F(l, msg, strings.Join(asked, sep))
	}
	if note != "" {
		msg = tSentenceSep.F(l, msg, note)
	}
	return true, msg, note
}
