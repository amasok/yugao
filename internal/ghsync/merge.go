package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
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
		BaseBranch: got.BaseBranch, BaseRepo: got.BaseRepo, MergeCommit: got.MergeCommit, At: got.Date.UTC()}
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
	got, err := gh.MergePullRequest(ctx, p.PRNodeID, p.HeadOID, p.Method)
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return writeReport(err)
	}
	s.saw(got.Date)
	return outbox.Report{Outcome: outbox.Sent, MergeCommit: got.Commit, Result: outbox.Result{At: got.Date.UTC()}}
}

// DeleteBranch deletes GitHub's branch of the merge of o (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 4.1): GitHub is read right before, and the branch goes only while the pull
// request is merged at the approved head and nothing keeps the branch
// (outbox.DeleteBranchCheck); GitHub itself compares the branch with that head as it deletes
// it. A refusal is read again: a branch gone meanwhile (deleteBranchOnMerge) is done, one
// moved is kept.
func (s *Sender) DeleteBranch(ctx context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := o.Merge
	if p == nil || o.Kind != outbox.KindDeleteBranch {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err)
	}
	// Waited for first, so that what is read is as new as can be when it is acted on.
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	b, r, decided := s.readBranch(ctx, gh, *p)
	if decided {
		return r
	}
	date, err := gh.DeleteBranch(ctx, b.RepoID, p.Branch, p.HeadOID)
	s.wroteNow()
	if err == nil {
		s.saw(date)
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: date.UTC()}}
	}
	s.forget(err)
	rep := writeReport(err)
	if rep.Outcome != outbox.Refused {
		return rep
	}
	if _, again, decided := s.readBranch(ctx, gh, *p); decided && again.Outcome == outbox.Sent {
		return again
	}
	rep.Cleanup = review.FailedStep
	if github.IsProtected(err) {
		rep.Cleanup = review.KeptProtected
	}
	return rep
}

// readBranch reads the branch of merge p and what it says of its deletion (r, when decided).
func (s *Sender) readBranch(ctx context.Context, gh *github.Client, p outbox.MergePayload) (b review.GHBranch, r outbox.Report, decided bool) {
	got, err := gh.HeadBranch(ctx, p.PRNodeID, p.Branch)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPRUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return b, r, true
	}
	s.saw(got.Date)
	b = branchOf(got)
	r, decided = outbox.DeleteBranchCheck(p, b, got.Date.UTC())
	return b, r, decided
}

// branchOf is a branch as the client read it (each value of its form, or "").
func branchOf(s github.BranchState) review.GHBranch {
	return review.GHBranch{Found: s.Found, State: s.State, HeadOID: s.HeadOID, Head: s.HeadRef, Base: s.BaseRef, Fork: s.CrossRepository,
		Repo: s.BaseRepo, RepoID: s.RepoID, Default: s.DefaultBranch, AutoDelete: s.DeleteOnMerge, There: s.There, OID: s.OID,
		Used: s.OtherPulls, Protected: s.Protected}
}

// HeadBranch reads pull request prID's head branch on GitHub, for the screen to merge (it
// only reads: what may be deleted is looked at again by the sender).
func (i *Importer) HeadBranch(ctx context.Context, prID, branch string) (review.GHBranch, error) {
	if err := i.queryOK(ctx); err != nil {
		return review.GHBranch{}, err
	}
	gh, err := i.gh(ctx)
	if err != nil {
		return review.GHBranch{}, err
	}
	got, err := gh.HeadBranch(ctx, prID, branch)
	if err != nil {
		return review.GHBranch{}, i.failed(err)
	}
	i.saw(got.Date)
	return branchOf(got), nil
}
