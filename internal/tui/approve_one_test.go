package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
)

// The tests' approval of a pull request alone other than by S's list.

// approvePR approves the publishing of change through the TUI's services, as the user who
// looked at all of it.
func approvePR(t *testing.T, s *wire.Services, change string) {
	t.Helper()
	ctx := context.Background()
	pv, err := s.Publish.Prepare(ctx, me, change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := approveAlone(ctx, s.Publish, s.Review, pv); err != nil {
		t.Fatal(err)
	}
}

// approveAlone approves pv by ApproveAll, the one way the TUI has for a pull request alone,
// after marking seen what it says was not.
func approveAlone(ctx context.Context, p *app.Publish, seen SeenMarker, pv readmodel.PublishPreview) ([]outbox.Op, error) {
	sel := app.SendSelection{Screens: []readmodel.Screen{pv}}
	ops, err := p.ApproveAll(ctx, me, sel)
	var not *app.NotSeenError
	if !errors.As(err, &not) {
		return ops, err
	}
	for _, x := range not.Items {
		if err := seen.MarkSendSeen(ctx, me, string(x.Change), x.Item, x.Digest); err != nil {
			return nil, err
		}
	}
	return p.ApproveAll(ctx, me, sel)
}

// aloneToo is Options.Publish whose screen of several layers approves a pull request alone
// too, as its tests open it on one (pubScreen): no key of the user's does.
type aloneToo struct {
	*app.Publish
	seen SeenMarker
}

func (p aloneToo) ApproveLayers(ctx context.Context, by actor.Actor, in app.ApproveInput) ([]outbox.Op, error) {
	if len(in.Layers) > 0 {
		return p.Publish.ApproveLayers(ctx, by, in)
	}
	text := termsafe.TextOf
	return approveAlone(ctx, p.Publish, p.seen, readmodel.PublishPreview{ChangeID: in.Change, Repo: text(in.Repo), Head: text(in.Head),
		Base: text(in.Base), PushURL: text(in.PushURL), BaseOID: in.BaseOID, HeadOID: in.HeadOID, Title: text(in.Title), Body: text(in.Body),
		Draft: in.Draft, ViewerID: in.ViewerID, Viewer: text(in.Viewer), RepoID: in.RepoID, PushRunsOf: in.PushRuns,
		TaskLink: in.TaskLink, Reapprove: in.Again, Reviewers: in.Reviewers})
}
