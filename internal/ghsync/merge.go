package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
)

// Merging the pull request (openspec/changes/archive/2026-12-04-review-response design.md 6.6): the read
// again before a merge is sent, and the merge. Whether to send it app.Publish decides; what
// is sent is the operation's payload, whose signature the use case checked.

// PullRequestState reads again the pull request of merge o: its state, head and base.
func (s *Sender) PullRequestState(ctx context.Context, v outbox.Verified) outbox.PRState {
	o := v.Op()
	p := o.Merge
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}
		return outbox.PRState{Failed: &r}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.PRState{Failed: &r}
	}
	got, err := gh.PullRequestState(ctx, p.PRNodeID)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPRUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.PRState{Failed: &r}
	}
	s.saw(got.Date)
	return outbox.PRState{Found: got.Found, NodeID: got.ID, State: got.State, HeadOID: got.HeadOID,
		BaseBranch: got.BaseBranch, BaseRepo: got.BaseRepo, At: got.Date.UTC()}
}

// Merge merges the pull request of merge o by its method, only while its head is the
// approved one (expectedHeadOid).
func (s *Sender) Merge(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := o.Merge
	if p == nil || o.Kind != outbox.KindMerge {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	date, err := gh.MergePullRequest(ctx, p.PRNodeID, p.HeadOID, p.Method)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: date.UTC()}}
}
