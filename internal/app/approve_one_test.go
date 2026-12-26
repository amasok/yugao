package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The tests' approval of one screen by the TUI's user: its plan, queued alone as the browser's
// is (approvalCore.queue), with what was seen left to approve_all_test.go and
// seen_proof_test.go. The TUI itself approves with ApproveAll.

// allShown is a proof that everything was seen.
func allShown(context.Context, ReadTx, []groupPlan, [][]outbox.Op) error { return nil }

func (p *Publish) approveOneOf(ctx context.Context, by actor.Actor, op actor.Op, plan func() (approvalPlan, error)) ([]outbox.Op, error) {
	if err := actor.Check(by, op); err != nil {
		return nil, err
	}
	pl, err := plan()
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, allShown, nil)
}

// planned is pl, or nil with err (never a nil *plan in an interface).
func planned[P approvalPlan](pl P, err error) (approvalPlan, error) {
	if err != nil {
		return nil, err
	}
	return pl, nil
}

func (p *Publish) Approve(ctx context.Context, by actor.Actor, in ApproveInput) ([]outbox.Op, error) {
	return p.approveOneOf(ctx, by, actor.OpApproveInTUI, func() (approvalPlan, error) {
		return p.planPublishing(ctx, in, planIn{now: p.now()})
	})
}

func (p *Publish) ApproveRespond(ctx context.Context, by actor.Actor, pv readmodel.RespondPreview) ([]outbox.Op, error) {
	return p.approveOneOf(ctx, by, actor.OpApproveInTUI, func() (approvalPlan, error) {
		return planned(p.planRespond(ctx, pv, planIn{now: p.now()}))
	})
}

func (p *Publish) ApproveReview(ctx context.Context, by actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	return p.approveOneOf(ctx, by, actor.OpApproveInTUI, func() (approvalPlan, error) {
		return planned(p.planReview(ctx, pv, planIn{now: p.now()}))
	})
}

func (p *Publish) ApproveEdit(ctx context.Context, by actor.Actor, pv readmodel.EditPreview) ([]outbox.Op, error) {
	return p.approveOneOf(ctx, by, actor.OpApproveInTUI, func() (approvalPlan, error) {
		return planned(p.planEdit(ctx, pv, planIn{now: p.now()}))
	})
}

func (p *Publish) ApproveArtifact(ctx context.Context, by actor.Actor, pv readmodel.ArtifactPreview) ([]outbox.Op, error) {
	return p.approveOneOf(ctx, by, actor.OpApproveArtifact, func() (approvalPlan, error) {
		return planned(p.planArtifact(ctx, pv, planIn{now: p.now()}))
	})
}
