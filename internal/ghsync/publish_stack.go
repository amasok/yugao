package ghsync

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
)

// The making of several pull requests by one approval (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 4.3): each layer's push, create, look and review request, as those of an
// approval of one pull request, and the stack of GitHub's at the end. Each is a single step;
// app.Publish decides the order and what follows. What is sent is always a layer of the
// verified operation (outbox.Op.PublishLayer), never one the caller hands in.

// PushLayer is Push of layer i of v.
func (s *Sender) PushLayer(ctx context.Context, v outbox.Verified, i int) outbox.Report {
	o, ok := v.Op().PublishLayer(i, outbox.KindPush)
	if !ok {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoLayer)}
	}
	return s.push(ctx, *o.Push)
}

// CreateLayer is Create of layer i of v.
func (s *Sender) CreateLayer(ctx context.Context, v outbox.Verified, i int, tokens []string) outbox.Report {
	o, ok := v.Op().PublishLayer(i, outbox.KindCreatePR)
	if !ok {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoLayer)}
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	r := s.create(ctx, o, tokens)
	s.wroteNow()
	return r
}

// FindLayer is Find of layer i of v.
func (s *Sender) FindLayer(ctx context.Context, v outbox.Verified, i int, tokens []string, firstSent time.Time) outbox.Lookup {
	o, ok := v.Op().PublishLayer(i, outbox.KindCreatePR)
	if !ok {
		return outbox.Lookup{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoLayer)}}
	}
	return s.find(ctx, o, tokens, firstSent)
}

// LookLayer reads pull request prID, the signed link of layer i's change, before its review
// request: as LookLinked.
func (s *Sender) LookLayer(ctx context.Context, v outbox.Verified, i int, prID string) outbox.Seen {
	o, ok := v.Op().PublishLayer(i, outbox.KindRequest)
	if !ok || !github.ValidNodeID(prID) {
		return outbox.Seen{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoRequest)}}
	}
	return s.lookPull(ctx, o.Viewer, prID)
}

// RequestLayer asks the reviewers of layer i of v to review pull request prID: as
// RequestPublished.
func (s *Sender) RequestLayer(ctx context.Context, v outbox.Verified, i int, prID string) outbox.Report {
	o, ok := v.Op().PublishLayer(i, outbox.KindRequest)
	if !ok || !github.ValidNodeID(prID) {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoRequest)}
	}
	return s.requestReviews(ctx, prID, o.Viewer, o.Request.Users, o.Request.Teams)
}

// LookLayers reads the pull requests ids, from the bottom, and the stack the lowest is in,
// as v's viewer.
func (s *Sender) LookLayers(ctx context.Context, v outbox.Verified, ids []string) outbox.StackState {
	o := v.Op()
	if o.Kind != outbox.KindPublishStack || len(ids) == 0 {
		return outbox.StackState{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoLayer)}}
	}
	gh, err := s.ghAs(ctx, o.Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.StackState{Failed: &r}
	}
	got, err := gh.StackPulls(ctx, ids, ids[0])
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

// MakeStack puts the pull requests made, one of each layer of v, in the stack v approves:
// on top of the stack AddTo, or in a new one with those of With under them. busy: GitHub is
// changing the stack for another request (409), and did nothing.
func (s *Sender) MakeStack(ctx context.Context, v outbox.Verified, made []int) (r outbox.Report, busy bool) {
	o := v.Op()
	p := o.PublishStack
	if o.Kind != outbox.KindPublishStack || p == nil || !p.Stack || len(made) != len(p.Layers) {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoLayer)}, false
	}
	gh, err := s.ghWrite(ctx, o.Viewer)
	if err != nil {
		return clientReport(err), false
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}, false
	}
	var date time.Time
	var all []int
	for i, w := range p.With {
		if i > 0 || p.AddTo == 0 { // (the first is the top of the stack added to)
			all = append(all, w.Number)
		}
	}
	all = append(all, made...)
	if p.AddTo > 0 {
		date, err = gh.AddToStack(ctx, p.Owner, p.Name, p.AddTo, all)
	} else {
		date, err = gh.MakeStack(ctx, p.Owner, p.Name, all)
	}
	s.wroteNow()
	if err != nil {
		s.forget(err)
		var ae *github.APIError
		return writeReport(err), errors.As(err, &ae) && ae.Status == http.StatusConflict
	}
	s.saw(date)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: date.UTC()}}, false
}
