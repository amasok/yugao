package tui

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
)

// noAutoLink is what a fake of Options.Sync embeds: no change's head has a pull request to
// link without asking, which a change is looked at for when it is opened (auto_link.go).
type noAutoLink struct{ Syncer }

func (noAutoLink) AutoLink(context.Context, actor.Actor, string, bool) (app.AutoLinkResult, error) {
	return app.AutoLinkResult{}, nil
}
