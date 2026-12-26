package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// approveGroupPlain is ApproveVerifiedGroup without the browser and its proof: what the two
// share (groupMay, the plans, queueGroup), for the tests of the group's own rules.
func (p *Publish) approveGroupPlain(ctx context.Context, by actor.Actor, groupID string, rev int, previews []readmodel.Screen) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	if err := groupMay(by, previews, approvedIn{group: true}); err != nil {
		return nil, err
	}
	in := planIn{now: p.now()}
	plans := make([]groupPlan, len(previews))
	for i, preview := range previews {
		gp, err := p.planInTUI(ctx, by, preview, in)
		if err != nil {
			return nil, err
		}
		plans[i] = gp
	}
	ops, err := p.core().queueGroup(ctx, by, groupID, rev, plans, allShown, in.now)
	if err != nil {
		return nil, err
	}
	return ops, p.syncLinks(ctx, by, plans)
}
