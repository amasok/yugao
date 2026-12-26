package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The tests' approval of one screen in the TUI, by the way the TUI has: ApproveAll, after
// looking at each thing it says was not seen.

// approveScreen approves pv as the TUI's user who looked at all of it.
func (s *Services) approveScreen(ctx context.Context, by actor.Actor, pv readmodel.Screen) ([]outbox.Op, error) {
	sel := app.SendSelection{Screens: []readmodel.Screen{pv}}
	ops, err := s.Publish.ApproveAll(ctx, by, sel)
	var not *app.NotSeenError
	if !errors.As(err, &not) {
		return ops, err
	}
	for _, x := range not.Items {
		if err := s.Review.MarkSendSeen(ctx, by, string(x.Change), x.Item, x.Digest); err != nil {
			return nil, err
		}
	}
	return s.Publish.ApproveAll(ctx, by, sel)
}

// approvePublish approves the publishing of in: a pull request alone, in a stack or not, as
// approveScreen, the layers of several on their own screen.
func (s *Services) approvePublish(ctx context.Context, by actor.Actor, in app.ApproveInput) ([]outbox.Op, error) {
	if len(in.Layers) > 1 {
		return s.Publish.ApproveLayers(ctx, by, in)
	}
	if len(in.Layers) == 0 {
		return s.approveScreen(ctx, by, previewOf(in))
	}
	pv := previewOf(in.Layers[0])
	one := pv
	pv.Stack = &readmodel.PublishStack{Layers: []readmodel.PublishPreview{one}, Stack: in.Stack, CanStack: in.Stack, AddTo: in.AddTo, With: in.With}
	return s.approveScreen(ctx, by, pv)
}

// previewOf is the screen whose approval is in (app.ApproveInputOf turned back).
func previewOf(in app.ApproveInput) readmodel.PublishPreview {
	text := termsafe.TextOf
	return readmodel.PublishPreview{ChangeID: in.Change, Repo: text(in.Repo), Head: text(in.Head), Base: text(in.Base),
		PushURL: text(in.PushURL), BaseOID: in.BaseOID, HeadOID: in.HeadOID, Title: text(in.Title), Body: text(in.Body),
		Draft: in.Draft, ViewerID: in.ViewerID, Viewer: text(in.Viewer), RepoID: in.RepoID, PushRunsOf: in.PushRuns,
		TaskLink: in.TaskLink, Reapprove: in.Again, Reviewers: in.Reviewers}
}
