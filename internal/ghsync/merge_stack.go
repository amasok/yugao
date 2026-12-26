package ghsync

import (
	"context"
	"errors"
	"net/http"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
)

// The merge of the pull requests of GitHub's stack (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3.3): one read, one asking and one asking after it, each a single call;
// app.Publish decides what follows from them.

// StackPulls reads the pull requests of ids, and the stack pull request of is in with all
// its pull requests, for the screen to merge. It reads only.
func (s *Sender) StackPulls(ctx context.Context, ids []string, of string) (outbox.StackState, error) {
	c, err := s.gh(ctx)
	if err != nil {
		return outbox.StackState{}, err
	}
	got, err := c.StackPulls(ctx, ids, of)
	if err != nil {
		s.forget(err)
		return outbox.StackState{}, loginErr(err)
	}
	s.saw(got.Date)
	return stackState(got), nil
}

func stackState(got github.StackPulls) outbox.StackState {
	return outbox.StackState{Asked: stackPulls(got.Asked), Number: got.Stack.Number, Size: got.Stack.Size, Base: got.Stack.Base, Pulls: stackPulls(got.Pulls),
		Whole: got.Whole, At: got.Date.UTC()}
}

func stackPulls(ps []github.StackPull) []outbox.StackPull {
	out := make([]outbox.StackPull, 0, len(ps))
	for _, p := range ps {
		out = append(out, outbox.StackPull{NodeID: p.ID, Number: p.Number, Title: p.Title, Author: p.Author, State: p.State, Draft: p.Draft,
			Mine: p.Mine, Queued: p.Queued, Branch: p.HeadBranch, HeadOID: p.HeadOID, BaseBranch: p.BaseBranch, BaseRepo: p.BaseRepo,
			MergeCommit: p.MergeCommit, Position: p.Position})
	}
	return out
}

// stackMergeOf is the payload of o, the merge of a stack (nil: it is none).
func stackMergeOf(o outbox.Op) *outbox.MergePayload {
	if o.Merge == nil || o.Kind != outbox.KindMerge || !o.Merge.IsStack() || len(o.Merge.Layers) == 0 {
		return nil
	}
	return o.Merge
}

// StackState reads again the layers of the stack's merge v, and the stack its top is in.
func (s *Sender) StackState(ctx context.Context, v outbox.Verified) outbox.StackState {
	o := v.Op()
	p := stackMergeOf(o)
	if p == nil {
		return outbox.StackState{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.StackState{Failed: &r}
	}
	ids := make([]string, len(p.Layers))
	for i, l := range p.Layers {
		ids[i] = l.PRNodeID
	}
	got, err := gh.StackPulls(ctx, ids, p.PRNodeID)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tPRUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.StackState{Failed: &r}
	}
	s.saw(got.Date)
	return stackState(got)
}

// AskMerge asks GitHub to merge the top of the stack's merge v with those under it, once,
// while the top's head is the approved one. A merge asked for already is taken over only when
// it is the very one of v (github.MergeInProgressError).
func (s *Sender) AskMerge(ctx context.Context, v outbox.Verified) outbox.AskedMerge {
	o := v.Op()
	p := stackMergeOf(o)
	if p == nil {
		return outbox.AskedMerge{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}}
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.AskedMerge{Failed: &r}
	}
	if err := s.pace(ctx); err != nil {
		return outbox.AskedMerge{Failed: &outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}}
	}
	got, err := gh.AskMerge(ctx, github.MergeAsk{Owner: p.Owner, Repo: p.Name, Number: p.Number, HeadOID: p.HeadOID, Method: p.Method})
	s.wroteNow()
	var in *github.MergeInProgressError
	switch {
	case errors.As(err, &in) && in.UUID != "":
		return outbox.AskedMerge{Status: outbox.AskPending, Ref: in.UUID}
	case errors.As(err, &in):
		return outbox.AskedMerge{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tOtherMerge)}}
	case err != nil:
		s.forget(err)
		r := writeReport(err)
		return outbox.AskedMerge{Failed: &r}
	}
	s.saw(got.Date)
	return askedMerge(got)
}

// AskedMerge reads what came of the merge GitHub was asked for as v (its RequestRef).
func (s *Sender) AskedMerge(ctx context.Context, v outbox.Verified) outbox.AskedMerge {
	o := v.Op()
	p := stackMergeOf(o)
	if p == nil {
		return outbox.AskedMerge{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoMerge)}}
	}
	if !github.ValidMergeUUID(o.RequestRef) { // the store's, not signed: one not of its form is no request
		return outbox.AskedMerge{Status: outbox.AskForgotten}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.AskedMerge{Failed: &r}
	}
	got, err := gh.AskedMerge(ctx, p.Owner, p.Name, p.Number, o.RequestRef)
	if err != nil {
		var ae *github.APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return outbox.AskedMerge{Status: outbox.AskForgotten}
		}
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: sayf(tMergeUnreadable, err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.AskedMerge{Failed: &r}
	}
	s.saw(got.Date)
	return askedMerge(got)
}

func askedMerge(got github.AsyncMerge) outbox.AskedMerge {
	out := outbox.AskedMerge{Ref: got.UUID, Message: got.Message}
	switch got.Status {
	case github.MergeMerged:
		out.Status = outbox.AskMerged
	case github.MergeEnqueued:
		out.Status = outbox.AskQueued
	case github.MergeFailed:
		out.Status = outbox.AskFailed
	}
	return out
}
